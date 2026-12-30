package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
)

var hex64Re = regexp.MustCompile(`^[0-9a-f]{64}$`)

func fixedClock(ts time.Time) func() time.Time {
	return func() time.Time { return ts }
}

func TestAMUnit01_DefaultConfigAndAtomic0600Persistence(t *testing.T) {
	def := DefaultConfig()
	if def.DefaultCategory != contracts.CategoryClient {
		t.Fatalf("DefaultCategory = %q, want %q", def.DefaultCategory, contracts.CategoryClient)
	}
	if def.DefaultProviderID != "claudecode" {
		t.Fatalf("DefaultProviderID = %q, want claudecode", def.DefaultProviderID)
	}
	if def.DefaultModel != "sonnet" {
		t.Fatalf("DefaultModel = %q, want sonnet", def.DefaultModel)
	}
	if def.DefaultEffort != "medium" {
		t.Fatalf("DefaultEffort = %q, want medium", def.DefaultEffort)
	}
	if DefaultWorkspaceDir != "~/.zoorompt" {
		t.Fatalf("DefaultWorkspaceDir = %q, want ~/.zoorompt", DefaultWorkspaceDir)
	}
	if def.WorkspaceDir != DefaultWorkspaceDir {
		t.Fatalf("WorkspaceDir = %q, want %q", def.WorkspaceDir, DefaultWorkspaceDir)
	}
	if def.Providers == nil || def.VerifiedConnections == nil {
		t.Fatalf("expected non-nil maps in DefaultConfig")
	}

	dataDir := t.TempDir()
	now := time.Date(2026, 12, 30, 1, 2, 3, 0, time.UTC)
	st := NewStore(dataDir, fixedClock(now))

	// First Load on empty dataDir returns defaults without creating files.
	loaded := st.Load()
	if loaded.WorkspaceDir != DefaultWorkspaceDir {
		t.Fatalf("initial Load WorkspaceDir = %q, want %q", loaded.WorkspaceDir, DefaultWorkspaceDir)
	}
	if _, err := os.Stat(filepath.Join(dataDir, ConfigFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("initial Load should not create agent_config.json, got err=%v", err)
	}

	// Save persists atomically with mode 0600 and strict camelCase JSON keys.
	loaded.DefaultCategory = contracts.CategoryAPI
	loaded.DefaultProviderID = "huggingface"
	loaded.DefaultModel = "Qwen/Qwen2.5-72B-Instruct"
	loaded.Providers["huggingface"] = contracts.ProviderSettings{
		BaseURL:      "https://router.huggingface.co/v1",
		DefaultModel: "Qwen/Qwen2.5-72B-Instruct",
		EndpointMode: "hf_router",
	}

	saved, err := st.Save(loaded)
	if err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	if saved.UpdatedAt != now.Format(time.RFC3339Nano) {
		t.Fatalf("UpdatedAt = %q, want %q", saved.UpdatedAt, now.Format(time.RFC3339Nano))
	}

	cfgPath := filepath.Join(dataDir, ConfigFileName)
	fi, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat %s: %v", cfgPath, err)
	}
	if perm := fi.Mode().Perm(); perm != 0o600 {
		t.Fatalf("agent_config.json perm = %04o, want 0600", perm)
	}

	// Verify camelCase JSON wire shape on disk.
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatalf("read %s: %v", cfgPath, err)
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatalf("unmarshal raw json: %v", err)
	}
	for _, key := range []string{
		"defaultCategory", "defaultProviderId", "defaultModel", "defaultEffort",
		"workspaceDir", "providers", "verifiedConnections", "updatedAt",
	} {
		if _, ok := generic[key]; !ok {
			t.Fatalf("expected JSON key %q in agent_config.json, got keys: %v", key, generic)
		}
	}

	// Reload from a brand new Store instance pointing at the same dataDir.
	st2 := NewStore(dataDir, fixedClock(now))
	reloaded := st2.Load()
	if reloaded.DefaultProviderID != "huggingface" || reloaded.DefaultCategory != contracts.CategoryAPI {
		t.Fatalf("reloaded mismatch: %+v", reloaded)
	}
	if reloaded.Providers["huggingface"].BaseURL != "https://router.huggingface.co/v1" {
		t.Fatalf("reloaded provider settings mismatch: %+v", reloaded.Providers["huggingface"])
	}
}

func TestAMUnit01_LegacyRunnerConfigMigration(t *testing.T) {
	t.Run("migrates CLI runner and binary overrides", func(t *testing.T) {
		dataDir := t.TempDir()
		legacyJSON := `{
  "defaultRunner": "codex",
  "defaultModel": "o4-mini",
  "defaultEffort": "high",
  "binaryOverrides": {
    "claudecode": "/opt/homebrew/bin/claude",
    "codex": "/usr/local/bin/codex"
  }
}`
		legacyPath := filepath.Join(dataDir, LegacyRunnerConfigFileName)
		if err := os.WriteFile(legacyPath, []byte(legacyJSON), 0o600); err != nil {
			t.Fatalf("write legacy runner_config.json: %v", err)
		}

		st := NewStore(dataDir, fixedClock(time.Date(2026, 12, 30, 2, 0, 0, 0, time.UTC)))
		cfg := st.Load()

		if cfg.DefaultCategory != contracts.CategoryClient {
			t.Fatalf("DefaultCategory = %q, want client", cfg.DefaultCategory)
		}
		if cfg.DefaultProviderID != "codex" {
			t.Fatalf("DefaultProviderID = %q, want codex", cfg.DefaultProviderID)
		}
		if cfg.DefaultModel != "o4-mini" {
			t.Fatalf("DefaultModel = %q, want o4-mini", cfg.DefaultModel)
		}
		if cfg.DefaultEffort != "high" {
			t.Fatalf("DefaultEffort = %q, want high", cfg.DefaultEffort)
		}
		if cfg.WorkspaceDir != DefaultWorkspaceDir {
			t.Fatalf("WorkspaceDir = %q, want %q", cfg.WorkspaceDir, DefaultWorkspaceDir)
		}
		if cfg.Providers["claudecode"].BinaryPath != "/opt/homebrew/bin/claude" {
			t.Fatalf("claudecode BinaryPath = %q", cfg.Providers["claudecode"].BinaryPath)
		}
		if cfg.Providers["codex"].BinaryPath != "/usr/local/bin/codex" {
			t.Fatalf("codex BinaryPath = %q", cfg.Providers["codex"].BinaryPath)
		}
		if len(cfg.VerifiedConnections) != 0 {
			t.Fatalf("expected zero verified connections after legacy migration, got %d", len(cfg.VerifiedConnections))
		}

		// Saving writes agent_config.json which takes precedence over legacy runner_config.json.
		cfg.DefaultProviderID = "antigravity"
		cfg.DefaultModel = "gemini-2.5-pro"
		if _, err := st.Save(cfg); err != nil {
			t.Fatalf("Save migrated config: %v", err)
		}
		reloaded := st.Load()
		if reloaded.DefaultProviderID != "antigravity" {
			t.Fatalf("expected agent_config.json to take precedence over runner_config.json, got %q", reloaded.DefaultProviderID)
		}
		// Legacy file remains untouched.
		if _, err := os.Stat(legacyPath); err != nil {
			t.Fatalf("legacy runner_config.json should remain intact: %v", err)
		}
	})

	t.Run("migrates API runner category automatically", func(t *testing.T) {
		dataDir := t.TempDir()
		legacyJSON := `{"defaultRunner":"openai","defaultModel":"gpt-4.1","defaultEffort":"low"}`
		if err := os.WriteFile(filepath.Join(dataDir, LegacyRunnerConfigFileName), []byte(legacyJSON), 0o600); err != nil {
			t.Fatalf("write legacy runner_config.json: %v", err)
		}
		st := NewStore(dataDir, nil)
		cfg := st.Load()
		if cfg.DefaultCategory != contracts.CategoryAPI {
			t.Fatalf("DefaultCategory = %q, want api", cfg.DefaultCategory)
		}
		if cfg.DefaultProviderID != "openai" || cfg.DefaultModel != "gpt-4.1" {
			t.Fatalf("unexpected migrated config: %+v", cfg)
		}
	})
}

func TestAMUnit01_ComputeConfigFingerprintAutoInvalidation(t *testing.T) {
	baseSettings := contracts.ProviderSettings{
		BinaryPath:      "/usr/local/bin/claude",
		ClientConfigDir: "~/.claude",
		BaseURL:         "https://api.example.com/v1",
		DefaultModel:    "sonnet",
		EndpointMode:    "default",
	}
	baseFP := ComputeConfigFingerprint("claudecode", baseSettings, true, "~/.zoorompt")
	if !hex64Re.MatchString(baseFP) {
		t.Fatalf("fingerprint %q is not 64-char lowercase hex", baseFP)
	}

	// Deterministic across whitespace/casing normalization and empty workspaceDir == DefaultWorkspaceDir.
	sameFP := ComputeConfigFingerprint("  ClaudeCode ", contracts.ProviderSettings{
		BinaryPath:      "  /usr/local/bin/claude ",
		ClientConfigDir: " ~/.claude ",
		BaseURL:         " https://api.example.com/v1 ",
		DefaultModel:    " sonnet ",
		EndpointMode:    " default ",
	}, true, "")
	if sameFP != baseFP {
		t.Fatalf("expected canonicalized inputs to produce identical fingerprint: got %s vs %s", sameFP, baseFP)
	}

	// Changing ANY single field MUST change the fingerprint.
	mutations := []struct {
		name      string
		provider  string
		settings  contracts.ProviderSettings
		secret    bool
		workspace string
	}{
		{
			name:      "providerID",
			provider:  "codex",
			settings:  baseSettings,
			secret:    true,
			workspace: "~/.zoorompt",
		},
		{
			name:     "binaryPath",
			provider: "claudecode",
			settings: func() contracts.ProviderSettings {
				s := baseSettings
				s.BinaryPath = "/opt/bin/claude"
				return s
			}(),
			secret:    true,
			workspace: "~/.zoorompt",
		},
		{
			name:     "clientConfigDir",
			provider: "claudecode",
			settings: func() contracts.ProviderSettings {
				s := baseSettings
				s.ClientConfigDir = "~/.claude-alt"
				return s
			}(),
			secret:    true,
			workspace: "~/.zoorompt",
		},
		{
			name:     "baseUrl",
			provider: "claudecode",
			settings: func() contracts.ProviderSettings {
				s := baseSettings
				s.BaseURL = "https://other.example.com/v1"
				return s
			}(),
			secret:    true,
			workspace: "~/.zoorompt",
		},
		{
			name:     "defaultModel",
			provider: "claudecode",
			settings: func() contracts.ProviderSettings {
				s := baseSettings
				s.DefaultModel = "opus"
				return s
			}(),
			secret:    true,
			workspace: "~/.zoorompt",
		},
		{
			name:     "endpointMode",
			provider: "claudecode",
			settings: func() contracts.ProviderSettings {
				s := baseSettings
				s.EndpointMode = "custom_local"
				return s
			}(),
			secret:    true,
			workspace: "~/.zoorompt",
		},
		{
			name:      "secretConfigured",
			provider:  "claudecode",
			settings:  baseSettings,
			secret:    false,
			workspace: "~/.zoorompt",
		},
		{
			name:      "workspaceDir",
			provider:  "claudecode",
			settings:  baseSettings,
			secret:    true,
			workspace: "/tmp/custom-workspace",
		},
	}

	st := NewStore("", fixedClock(time.Date(2026, 12, 30, 3, 0, 0, 0, time.UTC)))
	cfg, err := st.RecordVerification(contracts.VerifiedConnectionRecord{
		ProviderID:        "claudecode",
		Category:          contracts.CategoryClient,
		Verified:          true,
		Model:             "sonnet",
		AnsweredModel:     "claude-sonnet-4-6",
		Version:           "1.2.3",
		LatencyMS:         210,
		ReplyPreview:      "OK",
		ConfigFingerprint: baseFP,
		WorkspaceDir:      "~/.zoorompt",
		ClientConfigDir:   "~/.claude",
	})
	if err != nil {
		t.Fatalf("RecordVerification failed: %v", err)
	}

	// Exact match passes via both Store method and package function.
	if rec, ok := st.IsVerified(cfg, "claudecode", baseFP); !ok || rec.Model != "sonnet" {
		t.Fatalf("expected claudecode verified for baseFP, got ok=%v rec=%+v", ok, rec)
	}
	if _, ok := IsVerified(cfg, "claudecode", baseFP); !ok {
		t.Fatalf("package-level IsVerified returned false for matching fingerprint")
	}

	for _, tc := range mutations {
		t.Run("change_"+tc.name, func(t *testing.T) {
			fp := ComputeConfigFingerprint(tc.provider, tc.settings, tc.secret, tc.workspace)
			if fp == baseFP {
				t.Fatalf("mutating %s produced identical fingerprint %s", tc.name, fp)
			}
			if _, ok := st.IsVerified(cfg, "claudecode", fp); ok {
				t.Fatalf("expected IsVerified=false when %s changed", tc.name)
			}
		})
	}
}

func TestAMUnit01_VerificationLifecycleAndSavePruning(t *testing.T) {
	dataDir := t.TempDir()
	now := time.Date(2026, 12, 30, 4, 0, 0, 0, time.UTC)
	st := NewStore(dataDir, fixedClock(now))

	ccSettings := contracts.ProviderSettings{BinaryPath: "/usr/local/bin/claude", ClientConfigDir: "~/.claude"}
	hfSettings := contracts.ProviderSettings{BaseURL: "https://router.huggingface.co/v1", EndpointMode: "hf_router"}

	initCfg := DefaultConfig()
	initCfg.Providers["claudecode"] = ccSettings
	initCfg.Providers["huggingface"] = hfSettings
	if _, err := st.Save(initCfg); err != nil {
		t.Fatalf("initial Save: %v", err)
	}

	ccFP := ComputeConfigFingerprint("claudecode", ccSettings, false, DefaultWorkspaceDir)
	hfFP := ComputeConfigFingerprint("huggingface", hfSettings, true, DefaultWorkspaceDir)

	if _, err := st.RecordVerification(contracts.VerifiedConnectionRecord{
		ProviderID:        "claudecode",
		Verified:          true,
		Model:             "sonnet",
		ConfigFingerprint: ccFP,
	}); err != nil {
		t.Fatalf("RecordVerification claudecode: %v", err)
	}
	if _, err := st.RecordVerification(contracts.VerifiedConnectionRecord{
		ProviderID:        "huggingface",
		Verified:          true,
		Model:             "Qwen/Qwen2.5-72B-Instruct",
		ConfigFingerprint: hfFP,
	}); err != nil {
		t.Fatalf("RecordVerification huggingface: %v", err)
	}

	// Update huggingface BaseURL with VerifiedConnections == nil:
	// claudecode stays verified, huggingface is automatically pruned!
	updateCfg := st.Load()
	updateCfg.VerifiedConnections = nil
	updateCfg.Providers["huggingface"] = contracts.ProviderSettings{
		BaseURL:      "http://127.0.0.1:8000/v1",
		EndpointMode: "custom_local",
	}
	afterUpdate, err := st.Save(updateCfg)
	if err != nil {
		t.Fatalf("Save after huggingface update: %v", err)
	}
	if _, ok := st.IsVerified(afterUpdate, "claudecode", ccFP); !ok {
		t.Fatalf("expected unchanged claudecode verification to be preserved")
	}
	if _, exists := afterUpdate.VerifiedConnections["huggingface"]; exists {
		t.Fatalf("expected changed huggingface verification to be pruned on Save")
	}

	// Also verify pruning when caller echoes back stale VerifiedConnections while changing WorkspaceDir.
	wsCfg := st.Load()
	wsCfg.WorkspaceDir = filepath.Join(t.TempDir(), "new-workspace")
	afterWS, err := st.Save(wsCfg)
	if err != nil {
		t.Fatalf("Save workspace change: %v", err)
	}
	if len(afterWS.VerifiedConnections) != 0 {
		t.Fatalf("expected stale verifications pruned when workspaceDir changed, got %+v", afterWS.VerifiedConnections)
	}

	// Re-verify and explicitly invalidate via InvalidateProvider.
	newCCFP := ComputeConfigFingerprint("claudecode", ccSettings, false, afterWS.WorkspaceDir)
	reVerified, err := st.RecordVerification(contracts.VerifiedConnectionRecord{
		ProviderID:        "claudecode",
		Verified:          true,
		ConfigFingerprint: newCCFP,
	})
	if err != nil {
		t.Fatalf("re-verify claudecode: %v", err)
	}
	if _, ok := st.IsVerified(reVerified, "claudecode", newCCFP); !ok {
		t.Fatalf("expected claudecode re-verified")
	}
	invalidated, err := st.InvalidateProvider("claudecode")
	if err != nil {
		t.Fatalf("InvalidateProvider: %v", err)
	}
	if _, ok := st.IsVerified(invalidated, "claudecode", newCCFP); ok {
		t.Fatalf("expected claudecode unverified after InvalidateProvider")
	}
}

func TestAMUnit01_ExpandUserPathAndCheckWorkspace(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	t.Run("ExpandUserPath handles tilde and errors cleanly", func(t *testing.T) {
		p, err := ExpandUserPath("~")
		if err != nil || p != filepath.Clean(fakeHome) {
			t.Fatalf("ExpandUserPath(~) = (%q, %v), want %q", p, err, fakeHome)
		}
		p2, err := ExpandUserPath("~/.zoorompt")
		want := filepath.Join(fakeHome, ".zoorompt")
		if err != nil || p2 != want {
			t.Fatalf("ExpandUserPath(~/.zoorompt) = (%q, %v), want %q", p2, err, want)
		}
		if _, err := ExpandUserPath(""); err == nil {
			t.Fatalf("expected error on empty path")
		}
		if _, err := ExpandUserPath("~nobody/prompts"); err == nil {
			t.Fatalf("expected error on unsupported ~user expansion")
		}
	})

	t.Run("default empty workspace resolves to ~/.zoorompt and creates on demand", func(t *testing.T) {
		res, err := CheckWorkspace("", false)
		if err != nil {
			t.Fatalf("CheckWorkspace('', false) err = %v", err)
		}
		wantResolved := filepath.Join(fakeHome, ".zoorompt")
		if !res.IsDefault || res.ConfiguredPath != DefaultWorkspaceDir || res.ResolvedPath != wantResolved {
			t.Fatalf("unexpected default check result: %+v", res)
		}
		if res.Exists || res.Writable || res.Created {
			t.Fatalf("expected non-existent workspace before create, got %+v", res)
		}

		created, err := CheckWorkspace("", true)
		if err != nil {
			t.Fatalf("CheckWorkspace('', true) err = %v", err)
		}
		if !created.IsDefault || !created.Exists || !created.Created || !created.Writable {
			t.Fatalf("expected created+writable workspace, got %+v", created)
		}
		entries, err := os.ReadDir(wantResolved)
		if err != nil {
			t.Fatalf("ReadDir created workspace: %v", err)
		}
		if len(entries) != 0 {
			t.Fatalf("write-probe left unexpected files behind: %v", entries)
		}

		// Subsequent check reports Exists=true, Created=false, Writable=true.
		existing, err := CheckWorkspace("~/.zoorompt", false)
		if err != nil {
			t.Fatalf("CheckWorkspace existing err = %v", err)
		}
		if !existing.IsDefault || !existing.Exists || existing.Created || !existing.Writable {
			t.Fatalf("unexpected existing check result: %+v", existing)
		}
	})

	t.Run("rejects file path as non-directory", func(t *testing.T) {
		filePath := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(filePath, []byte("hello"), 0o600); err != nil {
			t.Fatalf("write file: %v", err)
		}
		res, err := CheckWorkspace(filePath, true)
		if !errors.Is(err, ErrWorkspaceNotDirectory) {
			t.Fatalf("expected ErrWorkspaceNotDirectory, got err=%v res=%+v", err, res)
		}
		if res.Writable {
			t.Fatalf("file path must not report Writable=true")
		}
	})

	t.Run("detects read-only directory cleanly", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root can write to 0500 directories")
		}
		roDir := filepath.Join(t.TempDir(), "readonly-ws")
		if err := os.MkdirAll(roDir, 0o500); err != nil {
			t.Fatalf("mkdir roDir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o700) })

		res, err := CheckWorkspace(roDir, false)
		if err != nil {
			t.Fatalf("CheckWorkspace roDir returned unexpected error: %v", err)
		}
		if !res.Exists || res.Writable {
			t.Fatalf("expected Exists=true, Writable=false for readonly dir, got %+v", res)
		}
	})

	t.Run("refuses dangerous system roots cleanly", func(t *testing.T) {
		forbidden := []string{
			"/",
			"/etc",
			"/etc/ssh",
			"/System",
			"/System/Library",
			"/usr",
			"/usr/local",
			"/bin",
			"/sbin",
			"/var",
			"/private/etc",
		}
		for _, p := range forbidden {
			res, err := CheckWorkspace(p, true)
			if !errors.Is(err, ErrForbiddenWorkspacePath) {
				t.Fatalf("CheckWorkspace(%q) err = %v, want ErrForbiddenWorkspacePath (res=%+v)", p, err, res)
			}
			if res.Created || res.Writable {
				t.Fatalf("forbidden path %q must never report Created/Writable: %+v", p, res)
			}
		}
	})
}

func TestAMUnit01_ConcurrentRaceSafety(t *testing.T) {
	for _, mode := range []string{"memory", "disk"} {
		t.Run(mode, func(t *testing.T) {
			dataDir := ""
			if mode == "disk" {
				dataDir = t.TempDir()
			}
			st := NewStore(dataDir, nil)

			var wg sync.WaitGroup
			for i := 0; i < 8; i++ {
				wg.Add(1)
				go func(worker int) {
					defer wg.Done()
					for j := 0; j < 20; j++ {
						cfg := st.Load()
						// Mutate returned map aggressively to verify clone isolation.
						cfg.Providers["claudecode"] = contracts.ProviderSettings{
							BinaryPath: "/usr/local/bin/claude",
						}
						if j%3 == 0 {
							_, _ = st.Save(cfg)
						} else if j%3 == 1 {
							fp := ComputeConfigFingerprint("claudecode", cfg.Providers["claudecode"], false, cfg.WorkspaceDir)
							updated, _ := st.RecordVerification(contracts.VerifiedConnectionRecord{
								ProviderID:        "claudecode",
								Verified:          true,
								ConfigFingerprint: fp,
							})
							_, _ = st.IsVerified(updated, "claudecode", fp)
						} else {
							_, _ = st.InvalidateProvider("claudecode")
						}
					}
				}(i)
			}
			wg.Wait()
		})
	}
}
