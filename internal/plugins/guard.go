package plugins

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

var (
	validExtensionPoints = map[string]struct{}{
		"linter":       {},
		"reviewer":     {},
		"formatter":    {},
		"snippet":      {},
		"guidePack":    {},
		"grader":       {},
		"lens":         {},
		"storage":      {},
		"redactor":     {},
		"tutorialPack": {},
		"theme":        {},
	}

	validEventNames = map[string]struct{}{
		EventPromptChanged:       {},
		EventPromptSaved:         {},
		EventExperimentBefore:    {},
		EventRunCompleted:        {},
		EventExperimentCompleted: {},
		EventAnalysisCompleted:   {},
		EventBackupScheduled:     {},
	}

	forbiddenShellWrappers = map[string]struct{}{
		"sh":         {},
		"bash":       {},
		"zsh":        {},
		"dash":       {},
		"ash":        {},
		"ksh":        {},
		"csh":        {},
		"tcsh":       {},
		"fish":       {},
		"cmd":        {},
		"powershell": {},
		"pwsh":       {},
		"osascript":  {},
		"env":        {},
		"eval":       {},
		"xargs":      {},
		"nohup":      {},
		"exec":       {},
	}

	reHex40 = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

	// Suspicious source indicators scanned by Layer 1 Install Guard (F-49, RT-08).
	reSourceNetworkIndicators = regexp.MustCompile(
		`(?i)(\bimport\s+(urllib|requests|httpx|aiohttp|socket|http\.client)\b|` +
			`\bfrom\s+(urllib|requests|httpx|aiohttp|socket|http)\b|` +
			`"net/http"|"net"|net\.Dial\b|` +
			`\b(fetch|XMLHttpRequest|axios)\s*\(|` +
			`\b(curl|wget)\s+https?://)`,
	)
	reSourceSensitiveCreds = regexp.MustCompile(
		`(?i)(~/\.ssh|/\.ssh/|~/\.aws|/\.aws/credentials|~/\.claude|/\.claude/|Library/Keychains|` +
			`\bsecurity\s+(find-generic-password|find-internet-password|dump-keychain)\b)`,
	)
	reSourceObfuscatedShell = regexp.MustCompile(
		`(?i)(base64\s+(-d|-D|--decode)[^\n]*\|\s*(ba|z|da|a)?sh\b|` +
			`(curl|wget)\b[^\n]*\|\s*(ba|z|da|a)?sh\b)`,
	)
	reSourceDynamicExec = regexp.MustCompile(
		`(?i)(\beval\s*\(|\bexec\s*\(|\bos\.system\s*\(|\bsubprocess\.Popen\s*\(|\bnew\s+Function\s*\()`,
	)
)

// ValidateGitSourcePinned validates that rawURL is a git repository URL strictly pinned
// to an exact 40-character hexadecimal commit SHA via `#<40-hex-sha>` (F-28, D-06, RT-08).
func ValidateGitSourcePinned(rawURL string) (repoURL, commitSHA string, err error) {
	return ValidateGitSourcePinnedWithOptions(rawURL, false)
}

// ComputeTreeSHA256 deterministically hashes all regular files under dir (sorted relative paths +
// length-delimited contents) and strictly REJECTS any symlink or special file inside the snapshot (F-49, RT-08).
func ComputeTreeSHA256(dir string) (string, error) {
	if strings.TrimSpace(dir) == "" {
		return "", errors.New("plugin directory path is empty")
	}
	rootInfo, err := os.Lstat(dir)
	if err != nil {
		return "", fmt.Errorf("stat plugin dir: %w", err)
	}
	if rootInfo.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("%w: plugin root itself is a symlink", ErrSymlinkForbiddenInPlugin)
	}
	if !rootInfo.IsDir() {
		return "", fmt.Errorf("plugin source %q is not a directory", dir)
	}

	var files []string
	var walk func(curAbs, curRel string) error
	walk = func(curAbs, curRel string) error {
		entries, err := os.ReadDir(curAbs)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			full := filepath.Join(curAbs, name)
			rel := name
			if curRel != "" {
				rel = curRel + "/" + name
			}
			info, err := os.Lstat(full)
			if err != nil {
				return err
			}
			mode := info.Mode()
			if mode&os.ModeSymlink != 0 {
				return fmt.Errorf("%w: %s", ErrSymlinkForbiddenInPlugin, rel)
			}
			if info.IsDir() {
				if err := walk(full, rel); err != nil {
					return err
				}
				continue
			}
			if !mode.IsRegular() {
				return fmt.Errorf("unsupported non-regular file in plugin snapshot: %s", rel)
			}
			files = append(files, rel)
		}
		return nil
	}
	if err := walk(dir, ""); err != nil {
		return "", err
	}

	sort.Strings(files)
	h := sha256.New()
	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return "", fmt.Errorf("read %s: %w", rel, err)
		}
		_, _ = h.Write([]byte("file\x00"))
		_, _ = h.Write([]byte(rel))
		_, _ = h.Write([]byte("\x00"))
		_, _ = h.Write([]byte(strconv.Itoa(len(data))))
		_, _ = h.Write([]byte("\x00"))
		_, _ = h.Write(data)
		_, _ = h.Write([]byte("\n"))
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ScanPluginSource runs the Layer 1 Install Guard static security scanner on sourceDir (F-49, RT-08, B-08).
//
// If gitURL is non-empty, it must be pinned to an exact 40-hex commit SHA; otherwise ScanPluginSource
// returns a blocked ScanReport together with ErrUnpinnedGitURL.
// Manifest policy violations populate report.Findings with severity="block" and report.Verdict="block".
func ScanPluginSource(sourceDir, gitURL, homeDir string) (ScanReport, error) {
	report := ScanReport{
		Verdict:  "pass",
		Findings: []ScanFinding{},
	}
	report.RequestedPermissions.Normalize()
	report.Manifest.Normalize()

	if strings.TrimSpace(gitURL) != "" {
		if _, _, err := ValidateGitSourcePinned(gitURL); err != nil {
			report.Verdict = "block"
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "UNPINNED_GIT_URL",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  err.Error(),
			})
			return report, err
		}
	}

	if homeDir == "" {
		homeDir, _ = os.UserHomeDir()
	}

	manifestPath := filepath.Join(sourceDir, "zoorompt-plugin.json")
	mInfo, err := os.Lstat(manifestPath)
	if err != nil {
		report.Verdict = "block"
		report.Findings = append(report.Findings, ScanFinding{
			Severity: "block",
			Rule:     "manifest_missing",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  fmt.Sprintf("cannot read zoorompt-plugin.json: %v", err),
		})
		return report, fmt.Errorf("stat zoorompt-plugin.json: %w", err)
	}
	if mInfo.Mode()&os.ModeSymlink != 0 {
		report.Verdict = "block"
		report.Findings = append(report.Findings, ScanFinding{
			Severity: "block",
			Rule:     "symlink_forbidden_in_plugin",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  "zoorompt-plugin.json must not be a symlink",
		})
		return report, fmt.Errorf("%w: zoorompt-plugin.json", ErrSymlinkForbiddenInPlugin)
	}

	rawManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		report.Verdict = "block"
		return report, fmt.Errorf("read zoorompt-plugin.json: %w", err)
	}

	// Inspect raw JSON structure first to explicitly catch forbidden fields like network.hosts (D-10e).
	var rawObj map[string]json.RawMessage
	if err := json.Unmarshal(rawManifest, &rawObj); err != nil {
		report.Verdict = "block"
		report.Findings = append(report.Findings, ScanFinding{
			Severity: "block",
			Rule:     "manifest_invalid_json",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  fmt.Sprintf("invalid manifest JSON: %v", err),
		})
		return report, fmt.Errorf("parse zoorompt-plugin.json: %w", err)
	}
	if hasNetworkHostsKey(rawObj) {
		report.Findings = append(report.Findings, ScanFinding{
			Severity: "block",
			Rule:     "network_hosts_forbidden",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  "permissions.network.hosts allow-lists are forbidden in v1 (D-10e); use boolean network.allowed only",
		})
	}

	var manifest Manifest
	if err := json.Unmarshal(rawManifest, &manifest); err != nil {
		report.Verdict = "block"
		report.Findings = append(report.Findings, ScanFinding{
			Severity: "block",
			Rule:     "manifest_schema_error",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  fmt.Sprintf("manifest schema error: %v", err),
		})
		return report, fmt.Errorf("unmarshal manifest: %w", err)
	}
	manifest.Normalize()
	report.Manifest = manifest
	report.RequestedPermissions = manifest.Permissions

	// Basic schema validation.
	if manifest.APIVersion != 1 {
		report.Findings = append(report.Findings, ScanFinding{
			Severity: "block",
			Rule:     "unsupported_api_version",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  fmt.Sprintf("unsupported apiVersion %d (expected 1)", manifest.APIVersion),
		})
	}
	if strings.TrimSpace(manifest.ID) == "" {
		report.Findings = append(report.Findings, ScanFinding{
			Severity: "block",
			Rule:     "missing_plugin_id",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  "manifest id must not be empty",
		})
	}
	if len(manifest.ExtensionPoints) == 0 {
		report.Findings = append(report.Findings, ScanFinding{
			Severity: "block",
			Rule:     "missing_extension_points",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  "manifest must declare at least one extensionPoint",
		})
	}
	if manifest.Permissions.LLMCalls.MaxUSDPerCall < 0 {
		report.Findings = append(report.Findings, ScanFinding{
			Severity: "block",
			Rule:     "invalid_llm_cost_cap",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  "permissions.llmCalls.maxUsdPerCall must be >= 0",
		})
	}
	if manifest.Signature != nil {
		if strings.TrimSpace(manifest.Signature.Algorithm) == "" ||
			strings.TrimSpace(manifest.Signature.PublicKeyID) == "" ||
			strings.TrimSpace(manifest.Signature.Value) == "" {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "invalid_signature_block",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  "signature object must contain non-empty algorithm, publicKeyId, and value",
			})
		}
	}

	hasExt := make(map[string]bool, len(manifest.ExtensionPoints))
	for _, ep := range manifest.ExtensionPoints {
		if ep == "runner" {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "runner_extension_point_forbidden",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  "external plugins cannot register as 'runner' (F-32)",
			})
			continue
		}
		if _, ok := validExtensionPoints[ep]; !ok {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "invalid_extension_point",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  fmt.Sprintf("unknown extensionPoint %q", ep),
			})
			continue
		}
		hasExt[ep] = true
	}

	hasClass := make(map[string]bool, len(manifest.Permissions.DataClasses))
	for _, dc := range manifest.Permissions.DataClasses {
		if !store.DataClass(dc).Valid() {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "invalid_data_class",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  fmt.Sprintf("unknown dataClass %q", dc),
			})
			continue
		}
		hasClass[dc] = true
	}

	hasEvent := make(map[string]bool, len(manifest.Permissions.Events))
	for _, ev := range manifest.Permissions.Events {
		if _, ok := validEventNames[ev]; !ok {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "invalid_event_name",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  fmt.Sprintf("unknown event %q", ev),
			})
			continue
		}
		hasEvent[ev] = true
	}

	// --- §4.1 Hard Invariants ---

	// 1. prompt.changed subscriber forbids network=true and llmCalls=true (F-31).
	if hasEvent[EventPromptChanged] {
		if manifest.Permissions.Network.Allowed {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "deterministic_linter_forbids_network",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  "plugins subscribed to prompt.changed MUST declare network.allowed=false (F-31)",
			})
		}
		if manifest.Permissions.LLMCalls.Allowed {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "deterministic_linter_forbids_llm",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  "plugins subscribed to prompt.changed MUST declare llmCalls.allowed=false (F-31)",
			})
		}
	}

	// 2. local-only forbids network=true and synced files.write (D-10e).
	if hasClass[string(store.ClassLocalOnly)] {
		if manifest.Permissions.Network.Allowed {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "local_only_forbids_network",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  "manifests listing local-only in dataClasses MUST declare network.allowed=false (D-10e)",
			})
		}
		for _, wScope := range manifest.Permissions.Files.Write {
			res, err := osx.IsRemoteOrSyncedPath(wScope, homeDir)
			if err != nil || res.IsRemote {
				reason := res.Reason
				if err != nil {
					reason = err.Error()
				}
				report.Findings = append(report.Findings, ScanFinding{
					Severity: "block",
					Rule:     "local_only_forbids_synced_write",
					File:     "zoorompt-plugin.json",
					Line:     0,
					Message:  fmt.Sprintf("local-only plugin cannot declare synced/remote files.write scope %q (%s)", wScope, reason),
				})
			}
		}
	}

	// 3. redactor forbids network=true and llmCalls=true (D-12).
	if hasExt["redactor"] {
		if manifest.Permissions.Network.Allowed {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "redactor_forbids_network",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  "redactor plugins MUST declare network.allowed=false (D-12)",
			})
		}
		if manifest.Permissions.LLMCalls.Allowed {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "redactor_forbids_llm",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  "redactor plugins MUST declare llmCalls.allowed=false (D-12)",
			})
		}
	}

	// 4. storage forbids plaintext local-only in dataClasses (D-10b, D-10e).
	if hasExt["storage"] && hasClass[string(store.ClassLocalOnly)] {
		report.Findings = append(report.Findings, ScanFinding{
			Severity: "block",
			Rule:     "storage_forbids_local_only",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  "storage plugins MUST NOT list plaintext local-only in dataClasses (D-10b, D-10e)",
		})
	}

	// 5. theme plugins are strictly zero-privilege pure token providers (F-50, RT-10).
	if hasExt["theme"] {
		if manifest.Permissions.Network.Allowed {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "theme_forbids_network",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  "theme plugins MUST declare network.allowed=false (F-50, RT-10)",
			})
		}
		if manifest.Permissions.LLMCalls.Allowed {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "theme_forbids_llm",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  "theme plugins MUST declare llmCalls.allowed=false (F-50, RT-10)",
			})
		}
		if len(manifest.Permissions.Files.Read) > 0 || len(manifest.Permissions.Files.Write) > 0 {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "theme_forbids_files",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  "theme plugins MUST declare empty files.read and files.write (F-50, RT-10)",
			})
		}
		if len(manifest.Permissions.Events) > 0 {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "theme_forbids_events",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  "theme plugins MUST NOT subscribe to workbench events (F-50, RT-10)",
			})
		}
		if hasClass[string(store.ClassLocalOnly)] {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "theme_forbids_local_only",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  "theme plugins MUST NOT list local-only in dataClasses (F-50, RT-10)",
			})
		}
	}

	// --- Entrypoint & runtimeCheck validation (B-08, RT-08) ---
	report.Findings = append(report.Findings,
		validateCommandAndArgs(sourceDir, "entrypoint", manifest.Entrypoint.Command, manifest.Entrypoint.Args)...,
	)
	if len(manifest.Entrypoint.RuntimeCheck) > 0 {
		report.Findings = append(report.Findings,
			validateCommandAndArgs(sourceDir, "entrypoint.runtimeCheck", manifest.Entrypoint.RuntimeCheck[0], manifest.Entrypoint.RuntimeCheck[1:])...,
		)
	}

	// --- Integrity tree_sha256 & symlink rejection ---
	treeHash, treeErr := ComputeTreeSHA256(sourceDir)
	if treeErr != nil {
		if errors.Is(treeErr, ErrSymlinkForbiddenInPlugin) {
			report.Findings = append(report.Findings, ScanFinding{
				Severity: "block",
				Rule:     "symlink_forbidden_in_plugin",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  treeErr.Error(),
			})
			report.Verdict = "block"
			return report, treeErr
		}
		report.Verdict = "block"
		return report, treeErr
	}
	report.TreeSHA256 = treeHash

	// --- Static source indicator scan ---
	sourceFindings, err := scanSourceIndicators(sourceDir, manifest.Permissions.Network.Allowed)
	if err != nil {
		report.Verdict = "block"
		return report, err
	}
	report.Findings = append(report.Findings, sourceFindings...)

	// Signature & trust-tier advisory findings (F-49, D-06).
	if manifest.Publisher == nil || manifest.Signature == nil {
		report.Findings = append(report.Findings, ScanFinding{
			Severity: "warn",
			Rule:     "unsigned_local_plugin",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  "Plugin manifest has no publisher signature; requires author review checklist (trust tier: reviewed-local).",
		})
	}
	if manifest.Signature != nil {
		report.Findings = append(report.Findings, ScanFinding{
			Severity: "warn",
			Rule:     "signature_unverified_registry_deferred",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  "Cryptographic Ed25519 signature verification against a trusted registry is deferred (D-06); signed manifests are capped at reviewed-local after author review and never granted verified trust.",
		})
	}

	report.Verdict = computeScanVerdict(report.Findings)
	return report, nil
}

// CheckUpgradePermissionEscalation compares oldManifest against newManifest and returns
// every permission widening that requires explicit author re-approval (04-plugin-api.md §3.2).
func CheckUpgradePermissionEscalation(oldManifest, newManifest Manifest) []string {
	var escalations []string

	if !oldManifest.Permissions.Network.Allowed && newManifest.Permissions.Network.Allowed {
		escalations = append(escalations, "network.allowed escalated from false to true")
	}
	if !oldManifest.Permissions.LLMCalls.Allowed && newManifest.Permissions.LLMCalls.Allowed {
		escalations = append(escalations, "llmCalls.allowed escalated from false to true")
	}
	if newManifest.Permissions.LLMCalls.MaxUSDPerCall > oldManifest.Permissions.LLMCalls.MaxUSDPerCall {
		escalations = append(escalations, fmt.Sprintf(
			"llmCalls.maxUsdPerCall raised from %.4f to %.4f",
			oldManifest.Permissions.LLMCalls.MaxUSDPerCall,
			newManifest.Permissions.LLMCalls.MaxUSDPerCall,
		))
	}

	oldRead := stringSet(oldManifest.Permissions.Files.Read)
	for _, p := range newManifest.Permissions.Files.Read {
		if !oldRead[p] {
			escalations = append(escalations, "files.read widened: "+p)
		}
	}

	oldWrite := stringSet(oldManifest.Permissions.Files.Write)
	for _, p := range newManifest.Permissions.Files.Write {
		if !oldWrite[p] {
			escalations = append(escalations, "files.write widened: "+p)
		}
	}

	oldClasses := stringSet(oldManifest.Permissions.DataClasses)
	for _, c := range newManifest.Permissions.DataClasses {
		if !oldClasses[c] {
			escalations = append(escalations, "dataClasses widened: "+c)
		}
	}

	oldEvents := stringSet(oldManifest.Permissions.Events)
	for _, ev := range newManifest.Permissions.Events {
		if !oldEvents[ev] {
			escalations = append(escalations, "events widened: "+ev)
		}
	}

	oldExt := stringSet(oldManifest.ExtensionPoints)
	for _, ep := range newManifest.ExtensionPoints {
		if !oldExt[ep] {
			escalations = append(escalations, "extensionPoints widened: "+ep)
		}
	}

	sort.Strings(escalations)
	return escalations
}

func validateCommandAndArgs(sourceDir, fieldLabel, command string, args []string) []ScanFinding {
	var findings []ScanFinding
	cmd := strings.TrimSpace(command)
	if cmd == "" {
		return append(findings, ScanFinding{
			Severity: "block",
			Rule:     "missing_entrypoint_command",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  fmt.Sprintf("%s command must not be empty", fieldLabel),
		})
	}

	base := normalizeCommandBase(cmd)
	if _, forbidden := forbiddenShellWrappers[base]; forbidden {
		findings = append(findings, ScanFinding{
			Severity: "block",
			Rule:     "shell_wrapper_entrypoint_forbidden",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  fmt.Sprintf("%s command %q resolves to forbidden shell wrapper %q (B-08)", fieldLabel, cmd, base),
		})
	}

	// Reject traversal in command itself (e.g. "../../evil" or "./../evil").
	if containsTraversal(cmd) {
		findings = append(findings, ScanFinding{
			Severity: "block",
			Rule:     "entrypoint_path_escape",
			File:     "zoorompt-plugin.json",
			Line:     0,
			Message:  fmt.Sprintf("%s command %q contains path traversal", fieldLabel, cmd),
		})
	} else if !filepath.IsAbs(cmd) && (strings.Contains(cmd, "/") || strings.Contains(cmd, `\`)) {
		if err := verifyRelativePathContained(sourceDir, cmd); err != nil {
			findings = append(findings, ScanFinding{
				Severity: "block",
				Rule:     "entrypoint_path_escape",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  fmt.Sprintf("%s command %q escapes plugin root: %v", fieldLabel, cmd, err),
			})
		}
	}

	// Validate args for inline-eval flags and path escapes.
	for _, arg := range args {
		if isInlineEvalFlag(base, arg) {
			findings = append(findings, ScanFinding{
				Severity: "block",
				Rule:     "inline_eval_entrypoint_forbidden",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  fmt.Sprintf("%s passes forbidden inline-eval flag %q to %q (B-08)", fieldLabel, arg, base),
			})
		}

		if strings.HasPrefix(arg, "-") {
			// Check flag values like --script=../../outside.py.
			if eqIdx := strings.IndexByte(arg, '='); eqIdx >= 0 {
				val := arg[eqIdx+1:]
				if containsTraversal(val) || strings.HasPrefix(val, "/") || strings.HasPrefix(val, "~/") {
					findings = append(findings, ScanFinding{
						Severity: "block",
						Rule:     "entrypoint_path_escape",
						File:     "zoorompt-plugin.json",
						Line:     0,
						Message:  fmt.Sprintf("%s flag argument %q escapes plugin root", fieldLabel, arg),
					})
				}
			}
			continue
		}

		// Non-flag arguments: reject absolute paths, tilde paths, traversal, and symlink escapes.
		if containsTraversal(arg) || filepath.IsAbs(arg) || strings.HasPrefix(arg, "~/") || arg == "~" {
			findings = append(findings, ScanFinding{
				Severity: "block",
				Rule:     "entrypoint_path_escape",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  fmt.Sprintf("%s argument %q escapes plugin root", fieldLabel, arg),
			})
			continue
		}
		if err := verifyRelativePathContained(sourceDir, arg); err != nil {
			findings = append(findings, ScanFinding{
				Severity: "block",
				Rule:     "entrypoint_path_escape",
				File:     "zoorompt-plugin.json",
				Line:     0,
				Message:  fmt.Sprintf("%s argument %q fails containment check: %v", fieldLabel, arg, err),
			})
		}
	}

	return findings
}

func normalizeCommandBase(cmd string) string {
	slash := strings.ReplaceAll(cmd, `\`, "/")
	base := strings.ToLower(filepath.Base(slash))
	base = strings.TrimSuffix(base, ".exe")
	return base
}

func isInlineEvalFlag(cmdBase, arg string) bool {
	trimmed := strings.TrimSpace(arg)
	if !strings.HasPrefix(trimmed, "-") || trimmed == "-" || trimmed == "--" {
		return false
	}
	flagName := trimmed
	if eq := strings.IndexByte(flagName, '='); eq >= 0 {
		flagName = flagName[:eq]
	}

	switch {
	case strings.HasPrefix(cmdBase, "python"):
		if flagName == "-c" || flagName == "--command" {
			return true
		}
		// Short combined flags like -uc, -Bc, -Ic.
		if strings.HasPrefix(flagName, "-") && !strings.HasPrefix(flagName, "--") && strings.ContainsRune(flagName[1:], 'c') {
			return true
		}
	case cmdBase == "node" || cmdBase == "nodejs" || cmdBase == "deno" || cmdBase == "bun":
		if flagName == "-e" || flagName == "--eval" || flagName == "-p" || flagName == "--print" {
			return true
		}
		if strings.HasPrefix(flagName, "-") && !strings.HasPrefix(flagName, "--") &&
			(strings.ContainsRune(flagName[1:], 'e') || strings.ContainsRune(flagName[1:], 'p')) {
			return true
		}
	case strings.HasPrefix(cmdBase, "ruby") || strings.HasPrefix(cmdBase, "perl"):
		if flagName == "-e" || flagName == "-E" || flagName == "--eval" {
			return true
		}
		if strings.HasPrefix(flagName, "-") && !strings.HasPrefix(flagName, "--") &&
			(strings.ContainsRune(flagName[1:], 'e') || strings.ContainsRune(flagName[1:], 'E')) {
			return true
		}
	}
	return false
}

func containsTraversal(p string) bool {
	norm := strings.ReplaceAll(p, `\`, "/")
	for _, seg := range strings.Split(norm, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func verifyRelativePathContained(sourceDir, rel string) error {
	if _, err := osx.ContainPath(sourceDir, rel); err != nil {
		return err
	}
	// Also explicitly reject symlinks even when pointing inside sourceDir.
	if info, err := os.Lstat(filepath.Join(sourceDir, filepath.FromSlash(rel))); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: %s", ErrSymlinkForbiddenInPlugin, rel)
		}
	}
	return nil
}

func hasNetworkHostsKey(rawObj map[string]json.RawMessage) bool {
	permRaw, ok := rawObj["permissions"]
	if !ok {
		return false
	}
	var permMap map[string]json.RawMessage
	if err := json.Unmarshal(permRaw, &permMap); err != nil {
		return false
	}
	netRaw, ok := permMap["network"]
	if !ok {
		return false
	}
	var netMap map[string]json.RawMessage
	if err := json.Unmarshal(netRaw, &netMap); err != nil {
		return false
	}
	_, hasHosts := netMap["hosts"]
	return hasHosts
}

func scanSourceIndicators(sourceDir string, networkAllowed bool) ([]ScanFinding, error) {
	var findings []ScanFinding
	var relFiles []string

	err := filepath.WalkDir(sourceDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(sourceDir, path)
		if err != nil {
			return err
		}
		slashRel := filepath.ToSlash(rel)
		if slashRel == "zoorompt-plugin.json" {
			return nil
		}
		relFiles = append(relFiles, slashRel)
		return nil
	})
	if err != nil {
		return nil, err
	}

	sort.Strings(relFiles)
	const maxScanFileSize = 2 * 1024 * 1024

	for _, rel := range relFiles {
		full := filepath.Join(sourceDir, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil || info.Size() > maxScanFileSize {
			continue
		}
		data, err := os.ReadFile(full)
		if err != nil {
			continue
		}
		// Skip binary files containing NUL bytes.
		if bytes.IndexByte(data, 0) >= 0 {
			continue
		}

		lines := strings.Split(string(data), "\n")
		for idx, line := range lines {
			lineNum := idx + 1
			if reSourceObfuscatedShell.MatchString(line) {
				findings = append(findings, ScanFinding{
					Severity: "block",
					Rule:     "obfuscated_shell_execution",
					File:     rel,
					Line:     lineNum,
					Message:  "obfuscated or piped remote shell execution detected",
				})
			}
			if reSourceSensitiveCreds.MatchString(line) {
				findings = append(findings, ScanFinding{
					Severity: "block",
					Rule:     "sensitive_credential_access",
					File:     rel,
					Line:     lineNum,
					Message:  "suspicious access to sensitive credential path or OS keychain CLI detected",
				})
			}
			if !networkAllowed && reSourceNetworkIndicators.MatchString(line) {
				findings = append(findings, ScanFinding{
					Severity: "warn",
					Rule:     "undeclared_network_usage",
					File:     rel,
					Line:     lineNum,
					Message:  "network library or HTTP client usage detected while network.allowed=false",
				})
			}
			if reSourceDynamicExec.MatchString(line) {
				findings = append(findings, ScanFinding{
					Severity: "warn",
					Rule:     "dynamic_code_execution",
					File:     rel,
					Line:     lineNum,
					Message:  "dynamic code or shell execution primitive detected",
				})
			}
		}
	}

	return findings, nil
}

func computeScanVerdict(findings []ScanFinding) string {
	hasWarn := false
	for _, f := range findings {
		if f.Severity == "block" {
			return "block"
		}
		if f.Severity == "warn" {
			hasWarn = true
		}
	}
	if hasWarn {
		return "warn"
	}
	return "pass"
}

func stringSet(items []string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, item := range items {
		out[item] = true
	}
	return out
}
