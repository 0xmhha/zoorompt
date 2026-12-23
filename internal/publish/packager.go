// Package publish implements cross-vendor release packaging (F-42),
// shareable-only GitHub PR/Tag/Release publishing with provenance (F-43, D-14, RT-12),
// and read-only / opt-in live agent client verification & smoke testing (F-44, D-14).
package publish

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
	"gopkg.in/yaml.v3"
)

// Canonical release target formats matching SQL CHECK constraint on release.target_format.
const (
	TargetClaudePlugin = "claude-plugin"
	TargetCodexSkill   = "codex-skill"
	TargetAgyPlugin    = "agy-plugin"
)

var (
	// ErrUnsupportedTargetFormat is returned for target formats outside claude-plugin|codex-skill|agy-plugin.
	ErrUnsupportedTargetFormat = errors.New("unsupported release target format")
	// ErrInvalidPackage is returned when built-in or CLI schema validation finds errors in a packaged bundle.
	ErrInvalidPackage = errors.New("packaged release failed schema validation")
	// ErrInvalidSkillName is returned when a derived or explicit skill/plugin slug is unsafe or empty.
	ErrInvalidSkillName = errors.New("invalid skill/plugin slug name")
)

var skillSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// ValidTargetFormat reports whether format matches the canonical release.target_format DB CHECK set.
func ValidTargetFormat(format string) bool {
	switch format {
	case TargetClaudePlugin, TargetCodexSkill, TargetAgyPlugin:
		return true
	default:
		return false
	}
}

// CLIValidator optionally augments built-in deterministic schema validation when a vendor CLI validator is available (F-42).
type CLIValidator interface {
	Name() string
	Validate(ctx context.Context, targetFormat, packageDir string) ([]PackageValidationIssue, error)
}

// CLIValidationReport holds structured details from an external CLI validator invocation,
// including UsedCLI indicating whether an actual vendor CLI ran vs graceful built-in fallback (D-14).
type CLIValidationReport struct {
	UsedCLI       bool                     `json:"usedCli"`
	ValidatorName string                   `json:"validatorName,omitempty"`
	Command       string                   `json:"command,omitempty"`
	Output        string                   `json:"output,omitempty"`
	Issues        []PackageValidationIssue `json:"issues"`
}

// RichCLIValidator is an optional extension of CLIValidator that exposes whether an external
// vendor CLI actually executed (UsedCLI: true) or fell back gracefully to built-in schema checks (UsedCLI: false, D-14).
type RichCLIValidator interface {
	CLIValidator
	ValidateDetailed(ctx context.Context, targetFormat, packageDir string) (CLIValidationReport, error)
}

// BuildPackageRequest configures cross-vendor release packaging from an immutable prompt_version (F-42, D-14).
type BuildPackageRequest struct {
	VersionID    string       `json:"versionId"`
	TargetFormat string       `json:"targetFormat"` // claude-plugin | codex-skill | agy-plugin
	OutDir       string       `json:"outDir"`
	SkillName    string       `json:"skillName,omitempty"`
	Description  string       `json:"description,omitempty"`
	SemVer       string       `json:"semVer,omitempty"`
	Publisher    string       `json:"publisher,omitempty"`
	Actor        string       `json:"actor,omitempty"`
	HomeDir      string       `json:"homeDir,omitempty"` // optional home dir override for synced-path detection
	DryRun       bool         `json:"dryRun,omitempty"`  // when true, builds & validates without writing to OutDir
	CLIValidator CLIValidator `json:"-"`                 // optional vendor CLI validator; defaults to built-in checks
}

// PackagedFile describes one deterministic output file in a packaged bundle.
type PackagedFile struct {
	Path   string `json:"path"`
	Mode   string `json:"mode"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// PackageValidationIssue reports a single schema or structural validation issue.
type PackageValidationIssue struct {
	Code     string `json:"code"`
	Path     string `json:"path,omitempty"`
	Severity string `json:"severity"` // "error" | "warning"
	Message  string `json:"message"`
}

// ValidationResult summarizes deterministic schema (and optional CLI) validation of a packaged bundle.
type ValidationResult struct {
	Valid        bool                     `json:"valid"`
	TargetFormat string                   `json:"targetFormat"`
	Validator    string                   `json:"validator"`
	UsedCLI      bool                     `json:"usedCli"`
	Issues       []PackageValidationIssue `json:"issues"`
}

// PackageReport summarizes the output of BuildPackage.
type PackageReport struct {
	VersionID      string           `json:"versionId"`
	TargetFormat   string           `json:"targetFormat"`
	SkillName      string           `json:"skillName"`
	SemVer         string           `json:"semVer"`
	OutDir         string           `json:"outDir"`
	IsRemotePath   bool             `json:"isRemotePath"`
	RemoteReason   string           `json:"remoteReason"`
	EffectiveClass store.DataClass  `json:"effectiveClass"`
	Redacted       bool             `json:"redacted"`
	AuditID        string           `json:"auditId"`
	PackageDigest  string           `json:"packageDigest"`
	Files          []PackagedFile   `json:"files"`
	Validation     ValidationResult `json:"validation"`
}

// BuildPackage materializes a deterministic cross-vendor release layout from an immutable prompt_version (F-42, D-14).
//
// Security invariants enforced:
//   - Reads immutable version files from CAS via diff.ReadVersionFiles.
//   - Detects synced/remote destinations via osx.IsRemoteOrSyncedPath and enforces
//     egress.Gate.Prepare(DestExportLocal | DestExportShare, PurposeExport, effectiveClass) (D-10b, D-12).
//   - Enforces osx.ContainPath on every file written to disk (N-12; never writes private/ or ..).
//   - Validates output deterministically via ValidatePackage (and optional CLIValidator).
func BuildPackage(
	ctx context.Context,
	st *store.Store,
	gate *egress.Gate,
	req BuildPackageRequest,
) (PackageReport, error) {
	if st == nil {
		return PackageReport{}, errors.New("store is nil")
	}
	if strings.TrimSpace(req.VersionID) == "" {
		return PackageReport{}, errors.New("versionID is required")
	}
	if !ValidTargetFormat(req.TargetFormat) {
		return PackageReport{}, fmt.Errorf("%w: %q", ErrUnsupportedTargetFormat, req.TargetFormat)
	}
	if !req.DryRun && strings.TrimSpace(req.OutDir) == "" {
		return PackageReport{}, errors.New("outDir is required when dryRun is false")
	}
	if gate == nil {
		gate = egress.NewGate(st, nil, nil)
	}

	effectiveClass, err := st.EffectiveVersionClass(ctx, req.VersionID)
	if err != nil {
		return PackageReport{}, fmt.Errorf("derive effective version class: %w", err)
	}

	built, err := buildPackageInMemory(ctx, st, req)
	if err != nil {
		return PackageReport{}, err
	}

	// Detect synced/remote destination path (D-10b / D-12).
	destKind := egress.DestExportLocal
	destLabel := "export:local"
	var remoteRes osx.RemotePathResult
	if strings.TrimSpace(req.OutDir) != "" {
		remoteRes, err = osx.IsRemoteOrSyncedPath(req.OutDir, req.HomeDir)
		if err != nil {
			return PackageReport{}, fmt.Errorf("check destination sync status: %w", err)
		}
		if remoteRes.IsRemote {
			destKind = egress.DestExportShare
			destLabel = "export:synced:" + remoteRes.Reason
		}
	}

	actor := req.Actor
	if actor == "" {
		actor = "author"
	}

	// Enforce egress Gate (Rows 18 & 19) BEFORE creating or writing any file on disk.
	var (
		auditID  string
		redacted bool
	)
	if destKind == egress.DestExportShare && effectiveClass == store.ClassRedacted {
		// Fail-closed D-12 redaction on every packaged file for synced/shared redacted exports.
		paths := sortedKeys(built.files)
		for _, relPath := range paths {
			prep, prepErr := gate.Prepare(ctx, egress.Request{
				Actor:       actor,
				Target:      req.VersionID + ":" + relPath,
				Destination: destLabel,
				DestKind:    destKind,
				Purpose:     egress.PurposeExport,
				DataClass:   effectiveClass,
				ContentType: detectContentType(relPath, built.files[relPath]),
			}, built.files[relPath])
			if prepErr != nil {
				return PackageReport{}, prepErr
			}
			built.files[relPath] = prep.Payload
			if prep.Redacted {
				redacted = true
			}
			auditID = prep.AuditID
		}
	} else {
		combined := serializeFilesForEgressScan(built.files)
		prep, prepErr := gate.Prepare(ctx, egress.Request{
			Actor:       actor,
			Target:      req.VersionID,
			Destination: destLabel,
			DestKind:    destKind,
			Purpose:     egress.PurposeExport,
			DataClass:   effectiveClass,
			ContentType: "application/octet-stream",
		}, combined)
		if prepErr != nil {
			return PackageReport{}, prepErr
		}
		redacted = prep.Redacted
		auditID = prep.AuditID
	}

	// Run built-in deterministic schema validation before touching disk.
	valRes := ValidatePackage(req.TargetFormat, built.files)
	pkgFiles, pkgDigest := summarizePackagedFiles(built.files, built.modes)

	report := PackageReport{
		VersionID:      req.VersionID,
		TargetFormat:   req.TargetFormat,
		SkillName:      built.skillName,
		SemVer:         built.semVer,
		OutDir:         req.OutDir,
		IsRemotePath:   remoteRes.IsRemote,
		RemoteReason:   remoteRes.Reason,
		EffectiveClass: effectiveClass,
		Redacted:       redacted,
		AuditID:        auditID,
		PackageDigest:  pkgDigest,
		Files:          pkgFiles,
		Validation:     valRes,
	}

	if !valRes.Valid {
		return report, fmt.Errorf("%w: %s", ErrInvalidPackage, summarizeValidationErrors(valRes.Issues))
	}

	if req.DryRun {
		return report, nil
	}

	if err := writeContainedPackage(req.OutDir, built.files, built.modes); err != nil {
		return report, err
	}

	// Optional vendor CLI validator augmentation after writing output (F-42, D-14).
	if req.CLIValidator != nil {
		var (
			cliIssues     []PackageValidationIssue
			cliErr        error
			usedCLI       bool
			validatorName = req.CLIValidator.Name()
		)
		if rich, ok := req.CLIValidator.(RichCLIValidator); ok {
			cliRep, err := rich.ValidateDetailed(ctx, req.TargetFormat, req.OutDir)
			cliIssues = cliRep.Issues
			usedCLI = cliRep.UsedCLI
			if strings.TrimSpace(cliRep.ValidatorName) != "" {
				validatorName = cliRep.ValidatorName
			}
			cliErr = err
		} else {
			cliIssues, cliErr = req.CLIValidator.Validate(ctx, req.TargetFormat, req.OutDir)
			usedCLI = true
		}

		if cliErr != nil {
			report.Validation.Valid = false
			report.Validation.UsedCLI = usedCLI
			if usedCLI {
				report.Validation.Validator = "builtin+" + validatorName
			}
			report.Validation.Issues = append(report.Validation.Issues, PackageValidationIssue{
				Code:     "CLI_VALIDATOR_ERROR",
				Severity: "error",
				Message:  cliErr.Error(),
			})
			return report, fmt.Errorf("%w: cli validator %s failed: %v", ErrInvalidPackage, validatorName, cliErr)
		}
		if usedCLI {
			report.Validation.UsedCLI = true
			report.Validation.Validator = "builtin+" + validatorName
		}
		report.Validation.Issues = append(report.Validation.Issues, cliIssues...)
		for _, iss := range cliIssues {
			if iss.Severity == "error" {
				report.Validation.Valid = false
			}
		}
		if !report.Validation.Valid {
			return report, fmt.Errorf("%w: %s", ErrInvalidPackage, summarizeValidationErrors(report.Validation.Issues))
		}
	}

	return report, nil
}

// RecordLocalRelease persists an immutable store.Release row for a locally packaged version (repo_url = "").
func RecordLocalRelease(ctx context.Context, st *store.Store, projectID string, pkg PackageReport) (store.Release, error) {
	if st == nil {
		return store.Release{}, errors.New("store is nil")
	}
	if strings.TrimSpace(projectID) == "" {
		return store.Release{}, errors.New("projectID is required")
	}
	if !ValidTargetFormat(pkg.TargetFormat) {
		return store.Release{}, fmt.Errorf("%w: %q", ErrUnsupportedTargetFormat, pkg.TargetFormat)
	}
	prov := map[string]any{
		"schemaVersion": 1,
		"localOnly":     true,
		"projectId":     projectID,
		"versionId":     pkg.VersionID,
		"targetFormat":  pkg.TargetFormat,
		"skillName":     pkg.SkillName,
		"semVer":        pkg.SemVer,
		"packageDigest": pkg.PackageDigest,
		"dataClass":     pkg.EffectiveClass,
		"generatedAt":   store.NowRFC3339(),
	}
	provBytes, err := json.MarshalIndent(prov, "", "  ")
	if err != nil {
		return store.Release{}, err
	}
	provBlob, _, err := st.Blobs().Put(provBytes)
	if err != nil {
		return store.Release{}, fmt.Errorf("store local release provenance blob: %w", err)
	}
	rel := store.Release{
		ID:             store.NewULID(),
		ProjectID:      projectID,
		VersionID:      pkg.VersionID,
		TargetFormat:   pkg.TargetFormat,
		RepoURL:        "",
		GitRef:         "",
		CommitSHA:      "",
		ProvenanceBlob: provBlob,
		PublishedAt:    store.NowRFC3339(),
	}
	if err := st.SaveRelease(ctx, rel); err != nil {
		return store.Release{}, err
	}
	return rel, nil
}

type builtPackage struct {
	skillName   string
	description string
	semVer      string
	publisher   string
	files       map[string][]byte
	modes       map[string]string
}

func buildPackageInMemory(ctx context.Context, st *store.Store, req BuildPackageRequest) (builtPackage, error) {
	pv, err := st.GetPromptVersion(ctx, req.VersionID)
	if err != nil {
		return builtPackage{}, fmt.Errorf("load prompt_version %s: %w", req.VersionID, err)
	}
	rawFiles, entries, err := diff.ReadVersionFiles(st, pv.ManifestBlob)
	if err != nil {
		return builtPackage{}, fmt.Errorf("read version files: %w", err)
	}
	modeByPath := make(map[string]string, len(entries))
	for _, e := range entries {
		modeByPath[e.Path] = e.Mode
	}

	meta := extractSkillMeta(rawFiles, req)
	skillName, err := normalizeSkillSlug(meta.name, req.VersionID)
	if err != nil {
		return builtPackage{}, err
	}
	description := strings.TrimSpace(meta.description)
	if description == "" {
		shortID := req.VersionID
		if len(shortID) > 12 {
			shortID = shortID[:12]
		}
		description = fmt.Sprintf("Packaged zoorompt skill version %s", shortID)
	}
	semVer := strings.TrimSpace(meta.semVer)
	if semVer == "" {
		semVer = "0.1.0"
	}
	publisher := strings.TrimSpace(req.Publisher)
	if publisher == "" {
		publisher = "zoorompt-author"
	}

	skillFiles, skillModes, err := normalizeSkillTree(rawFiles, modeByPath, skillName, description, semVer)
	if err != nil {
		return builtPackage{}, err
	}

	outFiles := make(map[string][]byte, len(skillFiles)+3)
	outModes := make(map[string]string, len(skillFiles)+3)

	switch req.TargetFormat {
	case TargetClaudePlugin:
		// Spike F (Claude Code 2.1.357): omit non-standard top-level keys from .claude-plugin/plugin.json
		// so `claude plugin validate --strict` passes with zero errors and zero unknown-field warnings.
		pluginJSON, err := marshalCanonicalJSON(claudePluginManifest{
			Name:        skillName,
			Version:     semVer,
			Description: description,
			Author:      claudeAuthor{Name: publisher},
			Skills:      "./skills/",
		})
		if err != nil {
			return builtPackage{}, err
		}
		marketJSON, err := marshalCanonicalJSON(claudeMarketplaceManifest{
			Name:  skillName + "-marketplace",
			Owner: claudeAuthor{Name: publisher},
			Plugins: []claudeMarketplacePlugin{
				{
					Name:        skillName,
					Source:      "./",
					Description: description,
					Version:     semVer,
				},
			},
		})
		if err != nil {
			return builtPackage{}, err
		}
		outFiles[".claude-plugin/plugin.json"] = pluginJSON
		outModes[".claude-plugin/plugin.json"] = "0644"
		outFiles["marketplace.json"] = marketJSON
		outModes["marketplace.json"] = "0644"

		for rel, data := range skillFiles {
			dest := path.Join("skills", skillName, rel)
			outFiles[dest] = data
			outModes[dest] = skillModes[rel]
		}

	case TargetCodexSkill:
		for rel, data := range skillFiles {
			dest := path.Join(".agents", "skills", skillName, rel)
			outFiles[dest] = data
			outModes[dest] = skillModes[rel]
		}

	case TargetAgyPlugin:
		// Spike F (Antigravity CLI 1.6.3): `.antigravity-plugin/plugin.json` expects `"skills"` as a
		// relative directory string (e.g. `"./skills/"`) and zero non-standard top-level keys so
		// `agy plugin validate --strict --json` discovers skills with 0 errors and 0 warnings.
		agyJSON, err := marshalCanonicalJSON(agyPluginManifest{
			Name:        skillName,
			Version:     semVer,
			Description: description,
			Skills:      "./skills/",
		})
		if err != nil {
			return builtPackage{}, err
		}
		outFiles[".antigravity-plugin/plugin.json"] = agyJSON
		outModes[".antigravity-plugin/plugin.json"] = "0644"

		for rel, data := range skillFiles {
			dest := path.Join("skills", skillName, rel)
			outFiles[dest] = data
			outModes[dest] = skillModes[rel]
		}

	default:
		return builtPackage{}, fmt.Errorf("%w: %q", ErrUnsupportedTargetFormat, req.TargetFormat)
	}

	return builtPackage{
		skillName:   skillName,
		description: description,
		semVer:      semVer,
		publisher:   publisher,
		files:       outFiles,
		modes:       outModes,
	}, nil
}

// ValidatePackage performs built-in deterministic schema and containment validation
// for all 3 canonical vendor target formats (claude-plugin, codex-skill, agy-plugin).
func ValidatePackage(targetFormat string, files map[string][]byte) ValidationResult {
	res := ValidationResult{
		Valid:        true,
		TargetFormat: targetFormat,
		Validator:    "builtin",
		Issues:       make([]PackageValidationIssue, 0),
	}

	addIssue := func(severity, code, filePath, msg string) {
		res.Issues = append(res.Issues, PackageValidationIssue{
			Code:     code,
			Path:     filePath,
			Severity: severity,
			Message:  msg,
		})
		if severity == "error" {
			res.Valid = false
		}
	}

	if !ValidTargetFormat(targetFormat) {
		addIssue("error", "UNSUPPORTED_TARGET_FORMAT", "", fmt.Sprintf("unsupported target format %q", targetFormat))
		return res
	}
	if len(files) == 0 {
		addIssue("error", "EMPTY_PACKAGE", "", "package contains no files")
		return res
	}

	paths := sortedKeys(files)
	for _, p := range paths {
		if err := validateSafeRelPOSIXPath(p); err != nil {
			addIssue("error", "UNSAFE_PATH", p, err.Error())
		}
	}

	switch targetFormat {
	case TargetClaudePlugin:
		validateClaudePluginSchema(files, addIssue)
	case TargetCodexSkill:
		validateCodexSkillSchema(files, addIssue)
	case TargetAgyPlugin:
		validateAgyPluginSchema(files, addIssue)
	}

	// Deterministic issue sorting.
	sort.Slice(res.Issues, func(i, j int) bool {
		if res.Issues[i].Path != res.Issues[j].Path {
			return res.Issues[i].Path < res.Issues[j].Path
		}
		if res.Issues[i].Code != res.Issues[j].Code {
			return res.Issues[i].Code < res.Issues[j].Code
		}
		return res.Issues[i].Message < res.Issues[j].Message
	})
	return res
}

// ValidatePackageDir reads a packaged directory from disk with strict canonical containment (N-12)
// and executes ValidatePackage against its contents.
func ValidatePackageDir(targetFormat, dir string) (ValidationResult, error) {
	files, _, err := readContainedDir(dir)
	if err != nil {
		return ValidationResult{
			Valid:        false,
			TargetFormat: targetFormat,
			Validator:    "builtin",
			Issues: []PackageValidationIssue{{
				Code:     "READ_PACKAGE_ERROR",
				Severity: "error",
				Message:  err.Error(),
			}},
		}, err
	}
	return ValidatePackage(targetFormat, files), nil
}

func validateClaudePluginSchema(files map[string][]byte, addIssue func(sev, code, p, msg string)) {
	rawPlugin, ok := files[".claude-plugin/plugin.json"]
	var pluginName string
	if !ok {
		addIssue("error", "MISSING_PLUGIN_JSON", ".claude-plugin/plugin.json", "claude-plugin requires .claude-plugin/plugin.json")
	} else {
		var pm claudePluginManifest
		if err := json.Unmarshal(rawPlugin, &pm); err != nil {
			addIssue("error", "INVALID_PLUGIN_JSON", ".claude-plugin/plugin.json", fmt.Sprintf("invalid JSON: %v", err))
		} else {
			if strings.TrimSpace(pm.Name) == "" {
				addIssue("error", "MISSING_PLUGIN_NAME", ".claude-plugin/plugin.json", "plugin.json requires non-empty name")
			} else if !skillSlugRe.MatchString(pm.Name) || strings.EqualFold(pm.Name, "private") {
				addIssue("error", "INVALID_PLUGIN_NAME", ".claude-plugin/plugin.json", fmt.Sprintf("invalid plugin name %q", pm.Name))
			} else {
				pluginName = pm.Name
			}
			if strings.TrimSpace(pm.Version) == "" {
				addIssue("error", "MISSING_PLUGIN_VERSION", ".claude-plugin/plugin.json", "plugin.json requires non-empty version")
			}
			if strings.TrimSpace(pm.Description) == "" {
				addIssue("error", "MISSING_PLUGIN_DESCRIPTION", ".claude-plugin/plugin.json", "plugin.json requires non-empty description")
			}
		}
	}

	rawMarket, ok := files["marketplace.json"]
	if !ok {
		addIssue("error", "MISSING_MARKETPLACE_JSON", "marketplace.json", "claude-plugin requires marketplace.json")
	} else {
		var mm claudeMarketplaceManifest
		if err := json.Unmarshal(rawMarket, &mm); err != nil {
			addIssue("error", "INVALID_MARKETPLACE_JSON", "marketplace.json", fmt.Sprintf("invalid JSON: %v", err))
		} else {
			if strings.TrimSpace(mm.Name) == "" {
				addIssue("error", "MISSING_MARKETPLACE_NAME", "marketplace.json", "marketplace.json requires non-empty name")
			}
			if len(mm.Plugins) == 0 {
				addIssue("error", "EMPTY_MARKETPLACE_PLUGINS", "marketplace.json", "marketplace.json requires at least one plugin entry")
			} else {
				matched := false
				for _, p := range mm.Plugins {
					if strings.TrimSpace(p.Name) == "" || strings.TrimSpace(p.Source) == "" || strings.TrimSpace(p.Version) == "" {
						addIssue("error", "INVALID_MARKETPLACE_ENTRY", "marketplace.json", "marketplace plugin entry requires name, source, and version")
					}
					if pluginName != "" && p.Name == pluginName {
						matched = true
					}
				}
				if pluginName != "" && !matched {
					addIssue("error", "MARKETPLACE_PLUGIN_MISMATCH", "marketplace.json", fmt.Sprintf("marketplace.json does not list plugin %q", pluginName))
				}
			}
		}
	}

	skillDirs := collectSkillSubdirs(files, "skills/")
	if len(skillDirs) == 0 {
		addIssue("error", "MISSING_SKILL_FILE", "skills/", "claude-plugin requires at least one skills/<name>/SKILL.md file")
		return
	}
	if pluginName != "" {
		expectedSkill := path.Join("skills", pluginName, "SKILL.md")
		if _, exists := files[expectedSkill]; !exists {
			addIssue("error", "MISSING_PRIMARY_SKILL", expectedSkill, fmt.Sprintf("expected skill file at %s", expectedSkill))
		}
	}
	validateSkillSubtrees(files, "skills/", skillDirs, addIssue)
}

func validateCodexSkillSchema(files map[string][]byte, addIssue func(sev, code, p, msg string)) {
	for _, p := range sortedKeys(files) {
		if !strings.HasPrefix(p, ".agents/skills/") {
			addIssue("error", "UNEXPECTED_CODEX_PATH", p, "codex-skill files must reside under .agents/skills/<name>/")
		}
	}
	skillDirs := collectSkillSubdirs(files, ".agents/skills/")
	if len(skillDirs) == 0 {
		addIssue("error", "MISSING_SKILL_FILE", ".agents/skills/", "codex-skill requires at least one .agents/skills/<name>/SKILL.md file")
		return
	}
	validateSkillSubtrees(files, ".agents/skills/", skillDirs, addIssue)
}

func validateAgyPluginSchema(files map[string][]byte, addIssue func(sev, code, p, msg string)) {
	rawPlugin, ok := files[".antigravity-plugin/plugin.json"]
	var pluginName string
	if !ok {
		addIssue("error", "MISSING_AGY_PLUGIN_JSON", ".antigravity-plugin/plugin.json", "agy-plugin requires .antigravity-plugin/plugin.json")
	} else {
		var am agyPluginManifest
		if err := json.Unmarshal(rawPlugin, &am); err != nil {
			addIssue("error", "INVALID_AGY_PLUGIN_JSON", ".antigravity-plugin/plugin.json", fmt.Sprintf("invalid JSON: %v", err))
		} else {
			if strings.TrimSpace(am.Name) == "" {
				addIssue("error", "MISSING_PLUGIN_NAME", ".antigravity-plugin/plugin.json", "plugin.json requires non-empty name")
			} else if !skillSlugRe.MatchString(am.Name) || strings.EqualFold(am.Name, "private") {
				addIssue("error", "INVALID_PLUGIN_NAME", ".antigravity-plugin/plugin.json", fmt.Sprintf("invalid plugin name %q", am.Name))
			} else {
				pluginName = am.Name
			}
			if strings.TrimSpace(am.Version) == "" {
				addIssue("error", "MISSING_PLUGIN_VERSION", ".antigravity-plugin/plugin.json", "plugin.json requires non-empty version")
			}
			if strings.TrimSpace(am.Description) == "" {
				addIssue("error", "MISSING_PLUGIN_DESCRIPTION", ".antigravity-plugin/plugin.json", "plugin.json requires non-empty description")
			}
			if rawSkills := strings.TrimSpace(am.Skills); rawSkills != "" {
				cleanSkills := strings.TrimPrefix(path.Clean(rawSkills), "./")
				cleanSkills = strings.TrimSuffix(cleanSkills, "/")
				if err := validateSafeRelPOSIXPath(cleanSkills); err != nil {
					addIssue("error", "UNSAFE_DECLARED_SKILL_PATH", rawSkills, err.Error())
				} else if len(collectSkillSubdirs(files, cleanSkills+"/")) == 0 {
					addIssue("error", "MISSING_DECLARED_SKILL_FILE", rawSkills, fmt.Sprintf("declared skills directory %q contains no <name>/SKILL.md", rawSkills))
				}
			}
		}
	}

	skillDirs := collectSkillSubdirs(files, "skills/")
	if len(skillDirs) == 0 {
		addIssue("error", "MISSING_SKILL_FILE", "skills/", "agy-plugin requires at least one skills/<name>/SKILL.md file")
		return
	}
	if pluginName != "" {
		expectedSkill := path.Join("skills", pluginName, "SKILL.md")
		if _, exists := files[expectedSkill]; !exists {
			addIssue("error", "MISSING_PRIMARY_SKILL", expectedSkill, fmt.Sprintf("expected skill file at %s", expectedSkill))
		}
	}
	validateSkillSubtrees(files, "skills/", skillDirs, addIssue)
}

func collectSkillSubdirs(files map[string][]byte, prefix string) []string {
	seen := make(map[string]bool)
	for p := range files {
		if !strings.HasPrefix(p, prefix) {
			continue
		}
		rest := strings.TrimPrefix(p, prefix)
		parts := strings.Split(rest, "/")
		if len(parts) >= 2 && parts[1] == "SKILL.md" {
			seen[parts[0]] = true
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func validateSkillSubtrees(files map[string][]byte, prefix string, skillNames []string, addIssue func(sev, code, p, msg string)) {
	for _, name := range skillNames {
		if !skillSlugRe.MatchString(name) || strings.EqualFold(name, "private") {
			addIssue("error", "INVALID_SKILL_DIR_NAME", prefix+name, fmt.Sprintf("invalid skill directory name %q", name))
		}
		subPrefix := prefix + name + "/"
		subFiles := make(map[string][]byte)
		for p, data := range files {
			if strings.HasPrefix(p, subPrefix) {
				subFiles[strings.TrimPrefix(p, subPrefix)] = data
			}
		}
		for _, d := range diff.ValidateSkillStructure(subFiles, nil) {
			sev := "warning"
			if d.Severity == diff.DiagError {
				sev = "error"
			}
			addIssue(sev, d.Code, subPrefix+d.File, d.Message)
		}
	}
}

// --- JSON Manifest Structs ---

type claudeAuthor struct {
	Name string `json:"name"`
}

type zooromptReleaseMeta struct {
	VersionID    string `json:"versionId"`
	TargetFormat string `json:"targetFormat"`
}

type claudePluginManifest struct {
	Name        string               `json:"name"`
	Version     string               `json:"version"`
	Description string               `json:"description"`
	Author      claudeAuthor         `json:"author"`
	Skills      string               `json:"skills"`
	Zoorompt    *zooromptReleaseMeta `json:"zoorompt,omitempty"`
}

type claudeMarketplacePlugin struct {
	Name        string `json:"name"`
	Source      string `json:"source"`
	Description string `json:"description"`
	Version     string `json:"version"`
}

type claudeMarketplaceManifest struct {
	Name    string                    `json:"name"`
	Owner   claudeAuthor              `json:"owner"`
	Plugins []claudeMarketplacePlugin `json:"plugins"`
}

type agyPluginManifest struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Skills      string `json:"skills"`
}

// --- Skill Metadata & Normalization Helpers ---

type extractedMeta struct {
	name        string
	description string
	semVer      string
}

func extractSkillMeta(files map[string][]byte, req BuildPackageRequest) extractedMeta {
	var m extractedMeta

	// 1. Inspect SKILL.md frontmatter first (root SKILL.md preferred, else sorted first SKILL.md).
	var skillPaths []string
	for p := range files {
		if path.Base(p) == "SKILL.md" {
			skillPaths = append(skillPaths, p)
		}
	}
	sort.Slice(skillPaths, func(i, j int) bool {
		if skillPaths[i] == "SKILL.md" {
			return true
		}
		if skillPaths[j] == "SKILL.md" {
			return false
		}
		return skillPaths[i] < skillPaths[j]
	})
	if len(skillPaths) > 0 {
		fm := parseSkillFrontmatter(files[skillPaths[0]])
		m.name = fm.name
		m.description = fm.description
		m.semVer = fm.semVer
	}

	// 2. Fallback to any existing plugin.json metadata.
	for _, candidate := range []string{".claude-plugin/plugin.json", ".antigravity-plugin/plugin.json", "plugin.json"} {
		raw, ok := files[candidate]
		if !ok {
			continue
		}
		var obj struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Version     string `json:"version"`
		}
		if err := json.Unmarshal(raw, &obj); err == nil {
			if m.name == "" {
				m.name = strings.TrimSpace(obj.Name)
			}
			if m.description == "" {
				m.description = strings.TrimSpace(obj.Description)
			}
			if m.semVer == "" {
				m.semVer = strings.TrimSpace(obj.Version)
			}
		}
	}

	// 3. Apply explicit request overrides last.
	if strings.TrimSpace(req.SkillName) != "" {
		m.name = strings.TrimSpace(req.SkillName)
	}
	if strings.TrimSpace(req.Description) != "" {
		m.description = strings.TrimSpace(req.Description)
	}
	if strings.TrimSpace(req.SemVer) != "" {
		m.semVer = strings.TrimSpace(req.SemVer)
	}
	return m
}

func parseSkillFrontmatter(raw []byte) extractedMeta {
	content := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		return extractedMeta{}
	}
	closeIdx := -1
	for i := 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "---" || trimmed == "..." {
			closeIdx = i
			break
		}
	}
	if closeIdx < 0 {
		return extractedMeta{}
	}
	body := strings.Join(lines[1:closeIdx], "\n")
	var doc map[string]any
	if err := yaml.Unmarshal([]byte(body), &doc); err != nil {
		return extractedMeta{}
	}
	return extractedMeta{
		name:        strings.TrimSpace(fmtString(doc["name"])),
		description: strings.TrimSpace(fmtString(doc["description"])),
		semVer:      strings.TrimSpace(fmtString(doc["version"])),
	}
}

func fmtString(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

func normalizeSkillSlug(raw, versionID string) (string, error) {
	candidate := strings.TrimSpace(raw)
	if candidate == "" {
		short := versionID
		if len(short) > 8 {
			short = short[:8]
		}
		candidate = "skill-" + short
	}
	lower := strings.ToLower(candidate)
	var b strings.Builder
	prevDash := false
	for _, r := range lower {
		isAlnum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if isAlnum || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	slug := strings.Trim(b.String(), "-._")
	if len(slug) > 64 {
		slug = strings.TrimRight(slug[:64], "-._")
	}
	if slug == "" || strings.EqualFold(slug, "private") || !skillSlugRe.MatchString(slug) {
		return "", fmt.Errorf("%w: %q", ErrInvalidSkillName, raw)
	}
	return slug, nil
}

func normalizeSkillTree(
	rawFiles map[string][]byte,
	modes map[string]string,
	skillName, description, semVer string,
) (map[string][]byte, map[string]string, error) {
	outFiles := make(map[string][]byte, len(rawFiles)+1)
	outModes := make(map[string]string, len(rawFiles)+1)

	// Detect if input is already packaged under skills/<x>/ or .agents/skills/<x>/.
	stripPrefix := detectSingleSkillPrefix(rawFiles)

	for _, p := range sortedKeys(rawFiles) {
		if isVendorWrapperMetaPath(p) {
			continue
		}
		rel := p
		if stripPrefix != "" && strings.HasPrefix(p, stripPrefix) {
			rel = strings.TrimPrefix(p, stripPrefix)
		}
		if err := validateSafeRelPOSIXPath(rel); err != nil {
			return nil, nil, err
		}
		cp := make([]byte, len(rawFiles[p]))
		copy(cp, rawFiles[p])
		outFiles[rel] = cp
		mode := modes[p]
		if mode == "" {
			mode = "0644"
		}
		outModes[rel] = mode
	}

	// If this was a single-file prompt without SKILL.md, synthesize a valid SKILL.md wrapper.
	if _, hasSkillMD := outFiles["SKILL.md"]; !hasSkillMD {
		var body []byte
		if len(outFiles) == 1 {
			for k, v := range outFiles {
				body = v
				if strings.HasSuffix(strings.ToLower(k), ".md") || strings.HasSuffix(strings.ToLower(k), ".txt") {
					delete(outFiles, k)
					delete(outModes, k)
				}
			}
		}
		synth, err := synthesizeSkillMD(skillName, description, semVer, body)
		if err != nil {
			return nil, nil, err
		}
		outFiles["SKILL.md"] = synth
		outModes["SKILL.md"] = "0644"
	}

	return outFiles, outModes, nil
}

func detectSingleSkillPrefix(files map[string][]byte) string {
	if _, ok := files["SKILL.md"]; ok {
		return ""
	}
	var skillMDs []string
	for p := range files {
		if path.Base(p) == "SKILL.md" {
			skillMDs = append(skillMDs, p)
		}
	}
	if len(skillMDs) != 1 {
		return ""
	}
	dir := path.Dir(skillMDs[0])
	if dir == "." || dir == "" {
		return ""
	}
	if strings.HasPrefix(dir, "skills/") || strings.HasPrefix(dir, ".agents/skills/") {
		return dir + "/"
	}
	return ""
}

func isVendorWrapperMetaPath(p string) bool {
	switch p {
	case ".claude-plugin/plugin.json",
		".claude-plugin/marketplace.json",
		"marketplace.json",
		".antigravity-plugin/plugin.json",
		"plugin.json":
		return true
	default:
		return false
	}
}

func synthesizeSkillMD(name, description, semVer string, body []byte) ([]byte, error) {
	fm := struct {
		Name        string `yaml:"name"`
		Description string `yaml:"description"`
		Version     string `yaml:"version"`
	}{
		Name:        name,
		Description: description,
		Version:     semVer,
	}
	fmBytes, err := yaml.Marshal(fm)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	buf.WriteString("---\n")
	buf.Write(fmBytes)
	buf.WriteString("---\n\n")
	if len(body) > 0 {
		buf.Write(body)
		if body[len(body)-1] != '\n' {
			buf.WriteByte('\n')
		}
	} else {
		buf.WriteString("# " + name + "\n\n" + description + "\n")
	}
	return buf.Bytes(), nil
}

// --- Filesystem Containment & Utility Helpers ---

func writeContainedPackage(outDir string, files map[string][]byte, modes map[string]string) error {
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	paths := sortedKeys(files)
	// First pass: validate every target path stays strictly contained BEFORE writing any byte (N-12).
	targets := make(map[string]string, len(paths))
	for _, relPOSIX := range paths {
		if err := validateSafeRelPOSIXPath(relPOSIX); err != nil {
			return err
		}
		relOS := filepath.FromSlash(relPOSIX)
		canonTarget, err := osx.ContainPath(outDir, relOS)
		if err != nil {
			return fmt.Errorf("contain output path %s: %w", relPOSIX, err)
		}
		targets[relPOSIX] = canonTarget
	}

	// Second pass: create contained parent directories and write files atomically.
	for _, relPOSIX := range paths {
		canonTarget := targets[relPOSIX]
		parentRel := path.Dir(relPOSIX)
		if parentRel != "." && parentRel != "" {
			if _, err := osx.ContainPath(outDir, filepath.FromSlash(parentRel)); err != nil {
				return fmt.Errorf("contain parent directory %s: %w", parentRel, err)
			}
			if err := os.MkdirAll(filepath.Dir(canonTarget), 0o755); err != nil {
				return fmt.Errorf("mkdir %s: %w", parentRel, err)
			}
		}
		perm := fs.FileMode(0o644)
		if modes[relPOSIX] == "0755" {
			perm = 0o755
		}
		if err := writeFileAtomicWithPerm(canonTarget, files[relPOSIX], perm); err != nil {
			return fmt.Errorf("write %s: %w", relPOSIX, err)
		}
	}
	return nil
}

func writeFileAtomicWithPerm(destPath string, data []byte, perm fs.FileMode) error {
	dir := filepath.Dir(destPath)
	tmp, err := os.CreateTemp(dir, ".zoorompt-pkg-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func readContainedDir(rootDir string) (map[string][]byte, map[string]string, error) {
	info, err := os.Lstat(rootDir)
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() {
		return nil, nil, fmt.Errorf("path is not a directory: %s", rootDir)
	}

	files := make(map[string][]byte)
	modes := make(map[string]string)

	err = filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		if p == rootDir {
			return nil
		}
		relOS, err := filepath.Rel(rootDir, p)
		if err != nil {
			return err
		}
		relPOSIX := filepath.ToSlash(relOS)
		base := d.Name()

		if base == ".git" || base == ".DS_Store" {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if strings.EqualFold(base, "private") || hasPrivateSeg(relPOSIX) {
			return fmt.Errorf("%w: %s", osx.ErrPrivatePathRefused, relPOSIX)
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlink not allowed in package: %s", osx.ErrPathTraversal, relPOSIX)
		}

		canon, err := osx.ContainPath(rootDir, relOS)
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("non-regular file in package: %s", relPOSIX)
		}
		data, err := os.ReadFile(canon)
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		mode := "0644"
		if fi.Mode().Perm()&0o111 != 0 {
			mode = "0755"
		}
		files[relPOSIX] = data
		modes[relPOSIX] = mode
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return files, modes, nil
}

func validateSafeRelPOSIXPath(p string) error {
	if p == "" {
		return fmt.Errorf("%w: empty path", osx.ErrPathTraversal)
	}
	if strings.ContainsRune(p, 0) {
		return fmt.Errorf("%w: NUL byte in path", osx.ErrPathTraversal)
	}
	if strings.Contains(p, "\\") {
		return fmt.Errorf("%w: backslash not allowed: %s", osx.ErrPathTraversal, p)
	}
	if strings.HasPrefix(p, "/") {
		return fmt.Errorf("%w: absolute path not allowed: %s", osx.ErrPathTraversal, p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return fmt.Errorf("%w: parent traversal not allowed: %s", osx.ErrPathTraversal, p)
		}
		if strings.EqualFold(seg, "private") {
			return fmt.Errorf("%w: private segment not allowed: %s", osx.ErrPrivatePathRefused, p)
		}
		if seg == ".git" {
			return fmt.Errorf("%w: .git segment not allowed: %s", osx.ErrPathTraversal, p)
		}
	}
	cleaned := path.Clean(p)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return fmt.Errorf("%w: invalid relative path: %s", osx.ErrPathTraversal, p)
	}
	return nil
}

func hasPrivateSeg(relPOSIX string) bool {
	for _, seg := range strings.Split(relPOSIX, "/") {
		if strings.EqualFold(seg, "private") {
			return true
		}
	}
	return false
}

func summarizePackagedFiles(files map[string][]byte, modes map[string]string) ([]PackagedFile, string) {
	paths := sortedKeys(files)
	entries := make([]diff.ManifestEntry, 0, len(paths))
	out := make([]PackagedFile, 0, len(paths))
	for _, p := range paths {
		data := files[p]
		mode := modes[p]
		if mode == "" {
			mode = "0644"
		}
		h := store.HashBytes(data)
		entries = append(entries, diff.ManifestEntry{
			Path:     p,
			Mode:     mode,
			BlobHash: h,
			Size:     int64(len(data)),
		})
		out = append(out, PackagedFile{
			Path:   p,
			Mode:   mode,
			SHA256: h,
			Size:   int64(len(data)),
		})
	}
	manifest := diff.FormatManifest(entries)
	return out, store.HashBytes(manifest)
}

func serializeFilesForEgressScan(files map[string][]byte) []byte {
	var buf bytes.Buffer
	for _, p := range sortedKeys(files) {
		buf.WriteString("--- FILE: ")
		buf.WriteString(p)
		buf.WriteString(" ---\n")
		buf.Write(files[p])
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

func detectContentType(relPath string, data []byte) string {
	switch strings.ToLower(path.Ext(relPath)) {
	case ".md", ".markdown":
		return "text/markdown"
	case ".json":
		return "application/json"
	case ".yaml", ".yml":
		return "application/yaml"
	case ".txt", ".py", ".sh", ".js", ".ts", ".go", ".csv", ".html", ".css", ".sql":
		return "text/plain"
	default:
		if bytes.IndexByte(data, 0) >= 0 {
			return "application/octet-stream"
		}
		return "text/plain"
	}
}

func marshalCanonicalJSON(v any) ([]byte, error) {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func summarizeValidationErrors(issues []PackageValidationIssue) string {
	var parts []string
	for _, iss := range issues {
		if iss.Severity == "error" {
			parts = append(parts, fmt.Sprintf("%s(%s): %s", iss.Code, iss.Path, iss.Message))
		}
	}
	if len(parts) == 0 {
		return "unknown validation error"
	}
	return strings.Join(parts, "; ")
}

// --- Real Vendor CLI Validator (F-42, D-14) ---

const (
	defaultCLIValidatorTimeout = 30 * time.Second
	maxCLIOutputBytes          = 1 << 20 // 1 MiB cap for CLI stdout/stderr capture
)

// ExecCLIValidator implements CLIValidator and RichCLIValidator by probing for verified vendor
// CLI binaries (`claude` for claude-plugin and `agy` for agy-plugin, empirically verified in Spike F)
// and invoking `<cli> plugin validate <dir>` with a bounded timeout and clean minimal environment.
// When a target format has no verified CLI validator (`codex-skill`) or when the CLI binary is
// unavailable, it falls back gracefully (`UsedCLI: false`, nil error) so built-in schema checks
// govern per D-14.
type ExecCLIValidator struct {
	ClaudeBinary string        // defaults to "claude"
	AgyBinary    string        // defaults to "agy"
	Timeout      time.Duration // defaults to 30s
	PATH         string        // optional clean PATH override for child env
}

// NewExecCLIValidator constructs an ExecCLIValidator with sensible defaults.
func NewExecCLIValidator(claudeBinary string) *ExecCLIValidator {
	return &ExecCLIValidator{
		ClaudeBinary: strings.TrimSpace(claudeBinary),
		Timeout:      defaultCLIValidatorTimeout,
	}
}

func (v *ExecCLIValidator) Name() string { return "claude-cli" }

// Validate implements CLIValidator by delegating to ValidateDetailed.
func (v *ExecCLIValidator) Validate(ctx context.Context, targetFormat, packageDir string) ([]PackageValidationIssue, error) {
	rep, err := v.ValidateDetailed(ctx, targetFormat, packageDir)
	return rep.Issues, err
}

// ValidateDetailed executes `claude plugin validate <dir>` (for claude-plugin) or
// `agy plugin validate <dir>` (for agy-plugin) when the vendor binary is present, returning
// UsedCLI: false with nil error on graceful fallback (D-14, Spike F).
func (v *ExecCLIValidator) ValidateDetailed(ctx context.Context, targetFormat, packageDir string) (CLIValidationReport, error) {
	var (
		binName       string
		validatorName string
	)
	switch strings.ToLower(strings.TrimSpace(targetFormat)) {
	case TargetClaudePlugin, ClientClaude, "claude-code":
		binName = strings.TrimSpace(v.ClaudeBinary)
		if binName == "" {
			binName = "claude"
		}
		validatorName = "claude-cli"
	case TargetAgyPlugin, ClientAntigravity, "antigravity":
		binName = strings.TrimSpace(v.AgyBinary)
		if binName == "" {
			binName = "agy"
		}
		validatorName = "agy-cli"
	default:
		// Codex currently has no verified CLI validator -> graceful fallback (D-14).
		return CLIValidationReport{UsedCLI: false}, nil
	}

	binPath, found := resolveExecutablePath(binName)
	if !found {
		return CLIValidationReport{UsedCLI: false}, nil
	}

	if strings.TrimSpace(packageDir) == "" {
		return CLIValidationReport{UsedCLI: false}, errors.New("packageDir is required")
	}
	absDir, err := filepath.Abs(packageDir)
	if err != nil {
		return CLIValidationReport{UsedCLI: false}, fmt.Errorf("resolve packageDir: %w", err)
	}
	info, err := os.Stat(absDir)
	if err != nil || !info.IsDir() {
		return CLIValidationReport{UsedCLI: false}, fmt.Errorf("packageDir is not a readable directory: %s", absDir)
	}

	tmpHome, err := os.MkdirTemp("", "zoorompt-cli-val-*")
	if err != nil {
		return CLIValidationReport{UsedCLI: false}, fmt.Errorf("create isolated validator home: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpHome) }()

	claudeCfgDir := filepath.Join(tmpHome, ".claude")
	tmpDir := filepath.Join(tmpHome, "tmp")
	_ = os.MkdirAll(claudeCfgDir, 0o700)
	_ = os.MkdirAll(tmpDir, 0o700)

	args := []string{"plugin", "validate", absDir}
	cmdPreview := formatCommandPreview(binPath, args)
	env := []string{
		"PATH=" + publishSafePATH(v.PATH),
		"HOME=" + tmpHome,
		"CLAUDE_CONFIG_DIR=" + claudeCfgDir,
		"TMPDIR=" + tmpDir,
		"NO_COLOR=1",
	}

	timeout := v.Timeout
	if timeout <= 0 {
		timeout = defaultCLIValidatorTimeout
	}

	outStr, timedOut, cancelled, execErr := runBoundedCLI(ctx, timeout, binPath, args, env)
	rep := CLIValidationReport{
		UsedCLI:       true,
		ValidatorName: validatorName,
		Command:       cmdPreview,
		Output:        outStr,
	}

	if cancelled {
		return rep, fmt.Errorf("%s plugin validate cancelled: %w", validatorName, context.Canceled)
	}
	if timedOut {
		return rep, fmt.Errorf("%s plugin validate timed out after %s: %w", validatorName, timeout, context.DeadlineExceeded)
	}
	if execErr != nil {
		msg := strings.TrimSpace(outStr)
		if isShimMissingBinary(msg) {
			return CLIValidationReport{UsedCLI: false}, nil
		}
		if msg == "" {
			msg = execErr.Error()
		}
		rep.Issues = []PackageValidationIssue{{
			Code:     "CLI_VALIDATION_FAILED",
			Path:     absDir,
			Severity: "error",
			Message:  msg,
		}}
		return rep, nil
	}

	return rep, nil
}

// --- Shared Subprocess Helpers for ExecCLIValidator & ExecLiveInstaller ---

func resolveExecutablePath(binary string) (string, bool) {
	binary = strings.TrimSpace(binary)
	if binary == "" {
		return "", false
	}
	if strings.ContainsRune(binary, filepath.Separator) || strings.ContainsRune(binary, '/') {
		abs, err := filepath.Abs(binary)
		if err != nil {
			return "", false
		}
		info, err := os.Stat(abs)
		if err != nil || info.IsDir() {
			return "", false
		}
		if info.Mode().Perm()&0o111 == 0 {
			return "", false
		}
		return abs, true
	}
	// Prefer a non-shim executable if PATH starts with a terminal wrapper shim (e.g. cmux-cli-shims).
	if pathEnv := os.Getenv("PATH"); pathEnv != "" {
		var fallbackShim string
		for _, dir := range filepath.SplitList(pathEnv) {
			dir = strings.TrimSpace(dir)
			if dir == "" {
				continue
			}
			cand := filepath.Join(dir, binary)
			info, statErr := os.Stat(cand)
			if statErr != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 {
				continue
			}
			if strings.Contains(cand, "cmux-cli-shims") {
				if fallbackShim == "" {
					fallbackShim = cand
				}
				continue
			}
			return cand, true
		}
		if fallbackShim != "" {
			return fallbackShim, true
		}
	}
	found, err := exec.LookPath(binary)
	if err != nil || strings.TrimSpace(found) == "" {
		return "", false
	}
	return found, true
}

func isShimMissingBinary(output string) bool {
	lower := strings.ToLower(output)
	return strings.Contains(lower, "not found in path")
}

func publishSafePATH(override string) string {
	if s := strings.TrimSpace(override); s != "" {
		return s
	}
	defaults := []string{"/usr/local/bin", "/opt/homebrew/bin", "/usr/bin", "/bin"}
	var out []string
	seen := make(map[string]bool)
	addDir := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" || seen[d] {
			return
		}
		seen[d] = true
		out = append(out, d)
	}
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		addDir(d)
	}
	for _, d := range defaults {
		addDir(d)
	}
	return strings.Join(out, string(os.PathListSeparator))
}

func formatCommandPreview(binPath string, args []string) string {
	parts := make([]string, 0, len(args)+1)
	parts = append(parts, shellQuote(binPath))
	for _, a := range args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

type boundedBuf struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (b *boundedBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.limit - b.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			_, _ = b.buf.Write(p[:rem])
		} else {
			_, _ = b.buf.Write(p)
		}
	}
	return len(p), nil
}

func (b *boundedBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func runBoundedCLI(
	ctx context.Context,
	timeout time.Duration,
	binPath string,
	args []string,
	env []string,
) (output string, timedOut bool, cancelled bool, err error) {
	runCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	cmd := exec.Command(binPath, args...)
	cmd.Env = env
	outBuf := &boundedBuf{limit: maxCLIOutputBytes}
	cmd.Stdout = outBuf
	cmd.Stderr = outBuf

	// INF-04: isolate child into its own process group so timeout/cancel kills the entire tree cleanly.
	osx.ConfigureProcessGroup(cmd)

	if startErr := cmd.Start(); startErr != nil {
		return "", false, false, fmt.Errorf("start %s: %w", binPath, startErr)
	}

	pid := cmd.Process.Pid
	done := make(chan struct{})
	go func() {
		select {
		case <-runCtx.Done():
			_ = osx.KillProcessGroup(pid)
		case <-done:
		}
	}()

	waitErr := cmd.Wait()
	close(done)

	outStr := strings.TrimSpace(outBuf.String())
	if errors.Is(ctx.Err(), context.Canceled) {
		return outStr, false, true, context.Canceled
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return outStr, true, false, context.DeadlineExceeded
	}
	return outStr, false, false, waitErr
}
