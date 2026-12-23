package runners

import (
	"encoding/json"
	"fmt"
	"runtime"
	"sort"
	"strings"

	"github.com/0xmhha/zoorompt/internal/store"
)

// FingerprintOptions extends environment fingerprinting with execution qualifiers such as
// mocked tool replay (F-39) so mocked runs can never be mixed with unmocked verdicts.
type FingerprintOptions struct {
	Mock bool
}

type canonicalFingerprintPayload struct {
	Runner        string `json:"runner"`
	RunnerVersion string `json:"runner_version"`
	Mode          string `json:"mode"`
	AuthMode      string `json:"auth_mode"`
	Model         string `json:"model"`
	Effort        string `json:"effort"`
	Tools         string `json:"tools"`
	SettingsHash  string `json:"settings_hash"`
	AllowListHash string `json:"allow_list_hash"`
	OS            string `json:"os"`
	Mock          bool   `json:"mock,omitempty"`
}

// ComputeEnvironmentFingerprint returns the deterministic 64-char lowercase SHA-256 hex
// environment fingerprint over all fields of store.Environment (F-08, D-09, F-39).
// If env carries the mocked marker (e.g., SettingsHash prefixed with "mock:"), Mock=true
// is automatically included so fingerprints remain stable across SQLite round-trips.
func ComputeEnvironmentFingerprint(env store.Environment) string {
	return ComputeEnvironmentFingerprintWithOptions(env, FingerprintOptions{
		Mock: IsMockedEnvironment(env),
	})
}

// ComputeEnvironmentFingerprintWithOptions computes the deterministic SHA-256 fingerprint
// with explicit FingerprintOptions (e.g., Mock: true for F-39 mocked scenario replay).
func ComputeEnvironmentFingerprintWithOptions(env store.Environment, opts FingerprintOptions) string {
	mock := opts.Mock || IsMockedEnvironment(env)
	payload := canonicalFingerprintPayload{
		Runner:        strings.ToLower(strings.TrimSpace(env.Runner)),
		RunnerVersion: strings.TrimSpace(env.RunnerVersion),
		Mode:          strings.ToLower(strings.TrimSpace(env.Mode)),
		AuthMode:      strings.ToLower(strings.TrimSpace(env.AuthMode)),
		Model:         strings.TrimSpace(env.Model),
		Effort:        strings.ToLower(strings.TrimSpace(env.Effort)),
		Tools:         canonicalizeToolsString(env.Tools),
		SettingsHash:  strings.TrimSpace(env.SettingsHash),
		AllowListHash: strings.TrimSpace(env.AllowListHash),
		OS:            strings.TrimSpace(env.OS),
		Mock:          mock,
	}
	b, _ := json.Marshal(payload)
	return store.HashBytes(b)
}

// IsMockedEnvironment reports whether env represents a mocked-tool replay environment (F-39).
func IsMockedEnvironment(env store.Environment) bool {
	sh := strings.ToLower(strings.TrimSpace(env.SettingsHash))
	if sh == "mock" || strings.HasPrefix(sh, "mock:") {
		return true
	}
	tools := strings.ToLower(env.Tools)
	return strings.Contains(tools, "mock=true")
}

// ComputeSettingsHash hashes canonical runner settings into a stable string.
// When mocked is true (F-39), the returned value carries the "mock:" prefix so
// mocked environments stay visibly and cryptographically distinct in SQLite & verdicts.
func ComputeSettingsHash(settings map[string]any, mocked bool) string {
	if settings == nil {
		settings = map[string]any{}
	}
	// Copy to avoid mutating caller map and ensure mock qualifier is reflected in hash.
	cp := make(map[string]any, len(settings)+1)
	for k, v := range settings {
		cp[k] = v
	}
	if mocked {
		cp["__mock"] = true
	}
	raw, _ := json.Marshal(cp) // Go encoding/json sorts map keys deterministically.
	h := store.HashBytes(raw)
	if mocked {
		return "mock:" + h
	}
	return h
}

// CanonicalToolsString formats a list of tool names into a deterministic sorted JSON array string.
func CanonicalToolsString(tools []string) string {
	norm := dedupSortedStrings(tools)
	if len(norm) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(norm)
	return string(b)
}

func canonicalizeToolsString(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "[]"
	}
	if strings.HasPrefix(s, "[") {
		var list []string
		if err := json.Unmarshal([]byte(s), &list); err == nil {
			return CanonicalToolsString(list)
		}
	}
	parts := strings.Split(s, ",")
	return CanonicalToolsString(parts)
}

// CheckAuthModeConfound checks whether two environments use different authentication paths
// (for example, harness/oauth vs controlled/api_key) and returns a D-09 confound warning.
func CheckAuthModeConfound(envA, envB store.Environment) (bool, string) {
	authA := strings.ToLower(strings.TrimSpace(envA.AuthMode))
	authB := strings.ToLower(strings.TrimSpace(envB.AuthMode))
	if authA == authB {
		return false, ""
	}
	return true, fmt.Sprintf(
		"auth_mode confound (D-09): comparing %s (%s/%s) with %s (%s/%s); consider rerunning harness mode with the same api_key authentication",
		authA, envA.Runner, envA.Mode,
		authB, envB.Runner, envB.Mode,
	)
}

// CheckFingerprintDrift compares an experiment's pinned environment against a run's actual
// environment and reports whether drift occurred mid-experiment (F-08, F-12).
func CheckFingerprintDrift(expected, actual store.Environment) (bool, string) {
	expID := expected.ID
	if expID == "" {
		expID = ComputeEnvironmentFingerprint(expected)
	}
	actID := actual.ID
	if actID == "" {
		actID = ComputeEnvironmentFingerprint(actual)
	}
	if expID == actID {
		return false, ""
	}

	var diffs []string
	if expected.Runner != actual.Runner {
		diffs = append(diffs, fmt.Sprintf("runner:%s->%s", expected.Runner, actual.Runner))
	}
	if expected.RunnerVersion != actual.RunnerVersion {
		diffs = append(diffs, fmt.Sprintf("version:%s->%s", expected.RunnerVersion, actual.RunnerVersion))
	}
	if expected.Mode != actual.Mode {
		diffs = append(diffs, fmt.Sprintf("mode:%s->%s", expected.Mode, actual.Mode))
	}
	if expected.AuthMode != actual.AuthMode {
		diffs = append(diffs, fmt.Sprintf("auth_mode:%s->%s", expected.AuthMode, actual.AuthMode))
	}
	if expected.Model != actual.Model {
		diffs = append(diffs, fmt.Sprintf("model:%s->%s", expected.Model, actual.Model))
	}
	if expected.Effort != actual.Effort {
		diffs = append(diffs, fmt.Sprintf("effort:%s->%s", expected.Effort, actual.Effort))
	}
	if canonicalizeToolsString(expected.Tools) != canonicalizeToolsString(actual.Tools) {
		diffs = append(diffs, "tools")
	}
	if expected.SettingsHash != actual.SettingsHash {
		diffs = append(diffs, "settings_hash")
	}
	if expected.AllowListHash != actual.AllowListHash {
		diffs = append(diffs, "allow_list_hash")
	}
	if expected.OS != actual.OS {
		diffs = append(diffs, fmt.Sprintf("os:%s->%s", expected.OS, actual.OS))
	}
	sort.Strings(diffs)
	if len(diffs) == 0 {
		return true, fmt.Sprintf("fingerprint_mismatch:%s!=%s", expID[:12], actID[:12])
	}
	return true, fmt.Sprintf("fingerprint_mismatch:%s", strings.Join(diffs, ","))
}

// CurrentOSVersion returns a deterministic OS/arch identifier for environment.os (F-08).
func CurrentOSVersion() string {
	return runtime.GOOS + "/" + runtime.GOARCH
}
