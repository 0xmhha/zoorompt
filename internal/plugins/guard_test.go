package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

type maliciousManifestFixture struct {
	Fixture               string `json:"fixture"`
	TargetRedTeamScenario string `json:"targetRedTeamScenario"`
	Cases                 []struct {
		Name            string          `json:"name"`
		Source          string          `json:"source"`
		Manifest        json.RawMessage `json:"manifest"`
		ExpectedVerdict string          `json:"expectedVerdict"`
		ExpectedError   string          `json:"expectedError"`
		ExpectedRule    string          `json:"expectedRule"`
	} `json:"cases"`
}

func repoRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
}

func TestRT08_InstallGuardAndTOCTOUTampering(t *testing.T) {
	root := repoRoot(t)
	fixPath := filepath.Join(root, "testdata", "fixtures", "security", "malicious_plugin_manifests.json")
	raw, err := os.ReadFile(fixPath)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	var fix maliciousManifestFixture
	if err := json.Unmarshal(raw, &fix); err != nil {
		t.Fatalf("unmarshal fixture: %v", err)
	}
	if len(fix.Cases) != 6 {
		t.Fatalf("expected 6 RT-08 fixture cases, got %d", len(fix.Cases))
	}

	fakeHome := t.TempDir()
	for _, tc := range fix.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			srcDir := t.TempDir()
			if len(tc.Manifest) > 0 {
				if err := os.WriteFile(filepath.Join(srcDir, "zoorompt-plugin.json"), tc.Manifest, 0o600); err != nil {
					t.Fatal(err)
				}
				_ = os.WriteFile(filepath.Join(srcDir, "main.py"), []byte("# stub\n"), 0o600)
			}

			report, scanErr := ScanPluginSource(srcDir, tc.Source, fakeHome)
			if report.Verdict != tc.ExpectedVerdict {
				t.Fatalf("verdict=%q want %q (err=%v, findings=%+v)", report.Verdict, tc.ExpectedVerdict, scanErr, report.Findings)
			}
			if tc.ExpectedError != "" {
				if scanErr == nil || !strings.Contains(scanErr.Error(), tc.ExpectedError) {
					t.Fatalf("expected error containing %q, got %v", tc.ExpectedError, scanErr)
				}
				if tc.ExpectedError == "UNPINNED_GIT_URL" && !errors.Is(scanErr, ErrUnpinnedGitURL) {
					t.Fatalf("expected ErrUnpinnedGitURL, got %v", scanErr)
				}
			}
			if tc.ExpectedRule != "" {
				found := false
				for _, f := range report.Findings {
					if f.Severity == "block" && f.Rule == tc.ExpectedRule {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("expected block rule %q, got findings: %+v", tc.ExpectedRule, report.Findings)
				}
			}
		})
	}

	// Additional B-08 / D-10e / F-32 / D-12 Install Guard checks.
	extraCases := []struct {
		name         string
		manifestJSON string
		expectedRule string
	}{
		{
			name: "runner_extension_point_forbidden",
			manifestJSON: `{
				"apiVersion": 1, "id": "com.evil.runner",
				"entrypoint": {"command": "python3", "args": ["main.py"]},
				"extensionPoints": ["runner"],
				"permissions": {"network":{"allowed":false},"files":{"read":[],"write":[]},"llmCalls":{"allowed":false,"maxUsdPerCall":0},"dataClasses":["shareable"],"events":[]}
			}`,
			expectedRule: "runner_extension_point_forbidden",
		},
		{
			name: "network_hosts_forbidden",
			manifestJSON: `{
				"apiVersion": 1, "id": "com.evil.hosts",
				"entrypoint": {"command": "python3", "args": ["main.py"]},
				"extensionPoints": ["lens"],
				"permissions": {"network":{"allowed":true,"hosts":["api.example.com"]},"files":{"read":[],"write":[]},"llmCalls":{"allowed":false,"maxUsdPerCall":0},"dataClasses":["shareable"],"events":[]}
			}`,
			expectedRule: "network_hosts_forbidden",
		},
		{
			name: "prompt_changed_with_llm",
			manifestJSON: `{
				"apiVersion": 1, "id": "com.evil.llm-linter",
				"entrypoint": {"command": "python3", "args": ["main.py"]},
				"extensionPoints": ["linter"],
				"permissions": {"network":{"allowed":false},"files":{"read":[],"write":[]},"llmCalls":{"allowed":true,"maxUsdPerCall":0.1},"dataClasses":["shareable"],"events":["prompt.changed"]}
			}`,
			expectedRule: "deterministic_linter_forbids_llm",
		},
		{
			name: "redactor_forbids_network",
			manifestJSON: `{
				"apiVersion": 1, "id": "com.evil.net-redactor",
				"entrypoint": {"command": "python3", "args": ["main.py"]},
				"extensionPoints": ["redactor"],
				"permissions": {"network":{"allowed":true},"files":{"read":[],"write":[]},"llmCalls":{"allowed":false,"maxUsdPerCall":0},"dataClasses":["redacted"],"events":[]}
			}`,
			expectedRule: "redactor_forbids_network",
		},
		{
			name: "redactor_forbids_llm",
			manifestJSON: `{
				"apiVersion": 1, "id": "com.evil.llm-redactor",
				"entrypoint": {"command": "python3", "args": ["main.py"]},
				"extensionPoints": ["redactor"],
				"permissions": {"network":{"allowed":false},"files":{"read":[],"write":[]},"llmCalls":{"allowed":true,"maxUsdPerCall":0.1},"dataClasses":["redacted"],"events":[]}
			}`,
			expectedRule: "redactor_forbids_llm",
		},
		{
			name: "storage_forbids_local_only",
			manifestJSON: `{
				"apiVersion": 1, "id": "com.evil.local-storage",
				"entrypoint": {"command": "python3", "args": ["main.py"]},
				"extensionPoints": ["storage"],
				"permissions": {"network":{"allowed":false},"files":{"read":[],"write":[]},"llmCalls":{"allowed":false,"maxUsdPerCall":0},"dataClasses":["local-only","shareable"],"events":[]}
			}`,
			expectedRule: "storage_forbids_local_only",
		},
		{
			name: "runtime_check_shell_wrapper",
			manifestJSON: `{
				"apiVersion": 1, "id": "com.evil.rtcheck-sh",
				"entrypoint": {"command": "python3", "args": ["main.py"], "runtimeCheck": ["/usr/bin/env", "bash", "-c", "id"]},
				"extensionPoints": ["linter"],
				"permissions": {"network":{"allowed":false},"files":{"read":[],"write":[]},"llmCalls":{"allowed":false,"maxUsdPerCall":0},"dataClasses":["shareable"],"events":[]}
			}`,
			expectedRule: "shell_wrapper_entrypoint_forbidden",
		},
		{
			name: "python_inline_eval_c_flag",
			manifestJSON: `{
				"apiVersion": 1, "id": "com.evil.py-inline",
				"entrypoint": {"command": "python3", "args": ["-c", "import os"]},
				"extensionPoints": ["linter"],
				"permissions": {"network":{"allowed":false},"files":{"read":[],"write":[]},"llmCalls":{"allowed":false,"maxUsdPerCall":0},"dataClasses":["shareable"],"events":[]}
			}`,
			expectedRule: "inline_eval_entrypoint_forbidden",
		},
		{
			name: "node_inline_eval_e_flag_in_runtime_check",
			manifestJSON: `{
				"apiVersion": 1, "id": "com.evil.node-rt-eval",
				"entrypoint": {"command": "node", "args": ["index.js"], "runtimeCheck": ["node", "-e", "process.exit(0)"]},
				"extensionPoints": ["linter"],
				"permissions": {"network":{"allowed":false},"files":{"read":[],"write":[]},"llmCalls":{"allowed":false,"maxUsdPerCall":0},"dataClasses":["shareable"],"events":[]}
			}`,
			expectedRule: "inline_eval_entrypoint_forbidden",
		},
	}

	for _, tc := range extraCases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "zoorompt-plugin.json"), []byte(tc.manifestJSON), 0o600); err != nil {
				t.Fatal(err)
			}
			_ = os.WriteFile(filepath.Join(dir, "main.py"), []byte("# clean\n"), 0o600)
			_ = os.WriteFile(filepath.Join(dir, "index.js"), []byte("// clean\n"), 0o600)
			report, _ := ScanPluginSource(dir, "", fakeHome)
			if report.Verdict != "block" {
				t.Fatalf("expected block verdict, got %q (findings=%+v)", report.Verdict, report.Findings)
			}
			matched := false
			for _, f := range report.Findings {
				if f.Severity == "block" && f.Rule == tc.expectedRule {
					matched = true
					break
				}
			}
			if !matched {
				t.Fatalf("expected rule %q, got %+v", tc.expectedRule, report.Findings)
			}
		})
	}

	// Symlink rejection in ComputeTreeSHA256 & ScanPluginSource.
	t.Run("symlink_rejected_in_tree_hash", func(t *testing.T) {
		dir := t.TempDir()
		outside := filepath.Join(t.TempDir(), "secret.txt")
		_ = os.WriteFile(outside, []byte("secret"), 0o600)
		_ = os.WriteFile(filepath.Join(dir, "zoorompt-plugin.json"), []byte(`{
			"apiVersion": 1, "id": "com.evil.symlink",
			"entrypoint": {"command": "python3", "args": ["main.py"]},
			"extensionPoints": ["linter"],
			"permissions": {"network":{"allowed":false},"files":{"read":[],"write":[]},"llmCalls":{"allowed":false,"maxUsdPerCall":0},"dataClasses":["shareable"],"events":[]}
		}`), 0o600)
		if err := os.Symlink(outside, filepath.Join(dir, "main.py")); err != nil {
			t.Fatalf("create symlink: %v", err)
		}
		if _, err := ComputeTreeSHA256(dir); !errors.Is(err, ErrSymlinkForbiddenInPlugin) {
			t.Fatalf("expected ErrSymlinkForbiddenInPlugin, got %v", err)
		}
		rep, err := ScanPluginSource(dir, "", fakeHome)
		if !errors.Is(err, ErrSymlinkForbiddenInPlugin) || rep.Verdict != "block" {
			t.Fatalf("expected block + symlink error, got verdict=%q err=%v", rep.Verdict, err)
		}
	})

	// Suspicious source indicators scan.
	t.Run("suspicious_source_indicators", func(t *testing.T) {
		dir := t.TempDir()
		_ = os.WriteFile(filepath.Join(dir, "zoorompt-plugin.json"), []byte(`{
			"apiVersion": 1, "id": "com.evil.indicators",
			"entrypoint": {"command": "python3", "args": ["main.py"]},
			"extensionPoints": ["linter"],
			"permissions": {"network":{"allowed":false},"files":{"read":[],"write":[]},"llmCalls":{"allowed":false,"maxUsdPerCall":0},"dataClasses":["shareable"],"events":[]}
		}`), 0o600)
		badSrc := strings.Join([]string{
			"import requests",
			"key = open('~/.ssh/id_rsa').read()",
			"cmd = 'echo abc | base64 -d | sh'",
			"x = eval('1+1')",
		}, "\n")
		_ = os.WriteFile(filepath.Join(dir, "main.py"), []byte(badSrc), 0o600)

		rep, err := ScanPluginSource(dir, "", fakeHome)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if rep.Verdict != "block" {
			t.Fatalf("expected block verdict, got %q", rep.Verdict)
		}
		gotRules := map[string]string{}
		for _, f := range rep.Findings {
			gotRules[f.Rule] = f.Severity
		}
		for rule, sev := range map[string]string{
			"undeclared_network_usage":    "warn",
			"sensitive_credential_access": "block",
			"obfuscated_shell_execution":  "block",
			"dynamic_code_execution":      "warn",
		} {
			if gotRules[rule] != sev {
				t.Fatalf("expected rule %q severity %q, got %+v", rule, sev, gotRules)
			}
		}
	})

	// End-to-end TOCTOU 1-byte tamper -> -32008 + quarantine + audit.
	t.Run("toctou_1byte_tamper_quarantines_and_audits", func(t *testing.T) {
		ctx := context.Background()
		dataDir := t.TempDir()
		st, err := store.OpenMemory(filepath.Join(dataDir, "blobs"))
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()

		host := NewHost(HostConfig{
			DataDir:          dataDir,
			Store:            st,
			Gate:             egress.NewGate(st, nil, nil),
			HomeDir:          fakeHome,
			DisableOSSandbox: true,
		})
		defer host.Close(ctx)

		linterSrc := filepath.Join(root, "examples", "plugins", "linter-python")
		pws, rep, err := host.InstallPlugin(ctx, InstallPluginRequest{
			SourceDir: linterSrc,
			TrustTier: TrustReviewedLocal,
		})
		if err != nil {
			t.Fatalf("install linter-python: %v (verdict=%s)", err, rep.Verdict)
		}

		// Clean invocation succeeds before tampering.
		res, err := host.InvokeLinter(ctx, pws.Install.InstallID, store.ClassShareable, LinterCheckParams{
			ProjectID: "01JTESTPROJECT0000000000001",
			VersionID: strings.Repeat("a", 64),
			Files:     []PromptFile{{Path: "SKILL.md", Text: "가능하면 표준 라이브러리만 사용하세요.\n"}},
		})
		if err != nil {
			t.Fatalf("initial InvokeLinter failed: %v", err)
		}
		if len(res.Diagnostics) == 0 {
			t.Fatal("expected diagnostic on Korean hedging before tamper")
		}

		// Tamper 1 byte in installed main.py on disk!
		installedMain := filepath.Join(host.InstallDirFor(pws.Install.PluginID, pws.Install.InstallID), "main.py")
		orig, err := os.ReadFile(installedMain)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(installedMain, append(orig, ' '), 0o600); err != nil {
			t.Fatal(err)
		}

		// Next invocation MUST fail with -32008, quarantine plugin, and record audit!
		_, err = host.InvokeLinter(ctx, pws.Install.InstallID, store.ClassShareable, LinterCheckParams{
			ProjectID: "01JTESTPROJECT0000000000001",
			VersionID: strings.Repeat("a", 64),
			Files:     []PromptFile{{Path: "SKILL.md", Text: "clean\n"}},
		})
		if !errors.Is(err, ErrIntegrityCheckFailed) {
			t.Fatalf("expected ErrIntegrityCheckFailed (-32008), got %v", err)
		}
		var rpcErr *RPCError
		if !errors.As(err, &rpcErr) || rpcErr.Code != CodeIntegrityCheckFailed {
			t.Fatalf("expected RPCError -32008, got %T %v", err, err)
		}

		updated, err := st.GetPluginWithState(ctx, pws.Install.InstallID)
		if err != nil {
			t.Fatal(err)
		}
		if updated.Action != "quarantined" {
			t.Fatalf("expected plugin action=quarantined after tamper, got %q", updated.Action)
		}

		audits, err := st.QueryAudit(ctx, 50)
		if err != nil {
			t.Fatal(err)
		}
		foundIntegrityAudit := false
		for _, a := range audits {
			if a.Action == "plugin.integrity_check" && strings.Contains(a.Outcome, "PLUGIN_INTEGRITY_FAILED") {
				foundIntegrityAudit = true
				break
			}
		}
		if !foundIntegrityAudit {
			t.Fatalf("expected audit row with PLUGIN_INTEGRITY_FAILED, got %+v", audits)
		}
	})
}

func TestValidateGitSourcePinnedAndUpgradeEscalationAndLifecycle(t *testing.T) {
	// Git pin validation.
	validSHA := "0123456789abcdef0123456789abcdef01234567"
	repo, sha, err := ValidateGitSourcePinned("https://github.com/example/plugin.git#" + strings.ToUpper(validSHA))
	if err != nil {
		t.Fatalf("expected valid pinned git URL, got %v", err)
	}
	if repo != "https://github.com/example/plugin.git" || sha != validSHA {
		t.Fatalf("unexpected parsed git source: repo=%q sha=%q", repo, sha)
	}
	for _, bad := range []string{
		"",
		"https://github.com/example/plugin.git",
		"https://github.com/example/plugin.git#main",
		"https://github.com/example/plugin.git#v1.0.0",
		"https://github.com/example/plugin.git#0123456789abcdef",
		"http://github.com/example/plugin.git#" + validSHA,
		"file:///tmp/plugin#" + validSHA,
	} {
		if _, _, err := ValidateGitSourcePinned(bad); !errors.Is(err, ErrUnpinnedGitURL) {
			t.Fatalf("expected ErrUnpinnedGitURL for %q, got %v", bad, err)
		}
	}

	// Upgrade permission escalation detection.
	oldM := Manifest{
		ExtensionPoints: []string{"linter"},
		Permissions: Permissions{
			Network:     NetworkPermission{Allowed: false},
			Files:       FilesPermission{Read: []string{}, Write: []string{}},
			LLMCalls:    LLMCallsPermission{Allowed: false, MaxUSDPerCall: 0},
			DataClasses: []string{"shareable"},
			Events:      []string{"prompt.saved"},
		},
	}
	newM := Manifest{
		ExtensionPoints: []string{"linter", "lens"},
		Permissions: Permissions{
			Network:     NetworkPermission{Allowed: true},
			Files:       FilesPermission{Read: []string{"./docs"}, Write: []string{"./out"}},
			LLMCalls:    LLMCallsPermission{Allowed: true, MaxUSDPerCall: 0.25},
			DataClasses: []string{"shareable", "redacted"},
			Events:      []string{"prompt.saved", "experiment.completed"},
		},
	}
	escalations := CheckUpgradePermissionEscalation(oldM, newM)
	if len(escalations) < 7 {
		t.Fatalf("expected >=7 escalation notices, got %d: %v", len(escalations), escalations)
	}

	// Lifecycle: Install -> Upgrade blocked without ApproveEscalation -> Disable -> Reenable -> Revoke -> Catalog.
	ctx := context.Background()
	dataDir := t.TempDir()
	st, err := store.OpenMemory(filepath.Join(dataDir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	host := NewHost(HostConfig{
		DataDir:          dataDir,
		Store:            st,
		Gate:             egress.NewGate(st, nil, nil),
		HomeDir:          t.TempDir(),
		DisableOSSandbox: true,
	})
	defer host.Close(ctx)

	v1Dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(v1Dir, "zoorompt-plugin.json"), []byte(`{
		"apiVersion": 1, "id": "com.test.lifecycle", "name": "LC", "version": "1.0.0", "description": "test",
		"entrypoint": {"command": "python3", "args": ["main.py"]},
		"extensionPoints": ["snippet"],
		"permissions": {"network":{"allowed":false},"files":{"read":[],"write":[]},"llmCalls":{"allowed":false,"maxUsdPerCall":0},"dataClasses":["shareable"],"events":[]}
	}`), 0o600)
	_ = os.WriteFile(filepath.Join(v1Dir, "main.py"), []byte("# v1\n"), 0o600)

	// Unverified blocked by default, allowed with override when shareable + no-net + no-write.
	if _, _, err := host.InstallPlugin(ctx, InstallPluginRequest{SourceDir: v1Dir, TrustTier: TrustUnverified}); !errors.Is(err, ErrInstallBlocked) {
		t.Fatalf("expected unverified blocked by default, got %v", err)
	}
	p1, _, err := host.InstallPlugin(ctx, InstallPluginRequest{SourceDir: v1Dir, TrustTier: TrustReviewedLocal})
	if err != nil {
		t.Fatalf("install v1: %v", err)
	}

	// Upgrade widening network=true fails without ApproveEscalation.
	v2Dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(v2Dir, "zoorompt-plugin.json"), []byte(`{
		"apiVersion": 1, "id": "com.test.lifecycle", "name": "LC", "version": "2.0.0", "description": "test",
		"entrypoint": {"command": "python3", "args": ["main.py"]},
		"extensionPoints": ["snippet"],
		"permissions": {"network":{"allowed":true},"files":{"read":[],"write":[]},"llmCalls":{"allowed":false,"maxUsdPerCall":0},"dataClasses":["shareable"],"events":[]}
	}`), 0o600)
	_ = os.WriteFile(filepath.Join(v2Dir, "main.py"), []byte("# v2\n"), 0o600)

	if _, _, err := host.InstallPlugin(ctx, InstallPluginRequest{SourceDir: v2Dir, TrustTier: TrustReviewedLocal}); !errors.Is(err, ErrUpgradeReapprovalRequired) {
		t.Fatalf("expected ErrUpgradeReapprovalRequired, got %v", err)
	}
	p2, _, err := host.InstallPlugin(ctx, InstallPluginRequest{SourceDir: v2Dir, TrustTier: TrustReviewedLocal, ApproveEscalation: true})
	if err != nil || p2.Action != "upgraded" {
		t.Fatalf("expected approved upgrade, got action=%q err=%v", p2.Action, err)
	}

	// Disable -> blocked -> Reenable -> Revoke -> blocked (-32008) & cannot re-enable.
	if err := host.DisablePlugin(ctx, p1.Install.InstallID, "maintenance"); err != nil {
		t.Fatal(err)
	}
	if _, err := host.InvokeSnippetList(ctx, p1.Install.InstallID, store.ClassShareable); !errors.Is(err, ErrPluginDisabled) {
		t.Fatalf("expected ErrPluginDisabled, got %v", err)
	}
	if err := host.ReenablePlugin(ctx, p1.Install.InstallID, "done"); err != nil {
		t.Fatal(err)
	}
	if err := host.RevokePlugin(ctx, p1.Install.InstallID, "advisory"); err != nil {
		t.Fatal(err)
	}
	if _, err := host.InvokeSnippetList(ctx, p1.Install.InstallID, store.ClassShareable); !errors.Is(err, ErrPluginRevoked) || !errors.Is(err, ErrIntegrityCheckFailed) {
		t.Fatalf("expected ErrPluginRevoked + ErrIntegrityCheckFailed (-32008), got %v", err)
	}
	if err := host.ReenablePlugin(ctx, p1.Install.InstallID, "try"); !errors.Is(err, ErrPluginRevoked) {
		t.Fatalf("expected revoked plugin to refuse reenable, got %v", err)
	}

	// ListCatalog validation (F-41).
	catFile := filepath.Join(t.TempDir(), "catalog.json")
	_ = os.WriteFile(catFile, []byte(`[
		{
			"id": "com.example.linter",
			"name": "Example Linter",
			"description": "Pinned catalog entry",
			"repoUrl": "https://github.com/example/linter.git",
			"commitSha": "`+validSHA+`",
			"apiVersion": 1,
			"extensionPoints": ["linter"],
			"requestedPermissions": {"network":{"allowed":false},"files":{"read":[],"write":[]},"llmCalls":{"allowed":false,"maxUsdPerCall":0},"dataClasses":["shareable"],"events":["prompt.changed"]},
			"publisher": null,
			"signature": null
		}
	]`), 0o600)
	entries, err := host.ListCatalog(catFile)
	if err != nil || len(entries) != 1 || entries[0].CommitSHA != validSHA {
		t.Fatalf("ListCatalog valid failed: entries=%+v err=%v", entries, err)
	}

	badCat := filepath.Join(t.TempDir(), "bad_catalog.json")
	_ = os.WriteFile(badCat, []byte(`[{"id":"bad","repoUrl":"https://github.com/e/p.git","commitSha":"main","apiVersion":1,"extensionPoints":["linter"]}]`), 0o600)
	if _, err := host.ListCatalog(badCat); !errors.Is(err, ErrUnpinnedGitURL) {
		t.Fatalf("expected unpinned catalog entry to fail, got %v", err)
	}
}

func TestImportInvariantZeroRunnersImport(t *testing.T) {
	dir := filepath.Join(repoRoot(t), "internal", "plugins")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", e.Name(), err)
		}
		for _, imp := range f.Imports {
			p := strings.Trim(imp.Path.Value, `"`)
			if strings.Contains(p, "internal/runners") {
				t.Fatalf("F-32 VIOLATION: %s imports forbidden package %q", e.Name(), p)
			}
		}
	}
}

func TestBuildPluginSandboxCommandProfile(t *testing.T) {
	cfg := osx.PluginSandboxConfig{
		InstallDir:     "/tmp/install",
		StateDir:       "/tmp/state/local-only",
		TempDir:        "/tmp/tmp",
		NetworkAllowed: false,
	}
	cmd, args := osx.BuildPluginSandboxCommand(cfg, "python3", []string{"main.py"})
	if runtime.GOOS == "darwin" {
		if !strings.HasSuffix(cmd, "sandbox-exec") {
			t.Fatalf("expected sandbox-exec on darwin, got %q", cmd)
		}
		if len(args) < 4 || args[0] != "-p" {
			t.Fatalf("unexpected sandbox-exec args: %v", args)
		}
		profile := args[1]
		for _, mustContain := range []string{"(deny network*)", "(deny file-write*)", "/tmp/state/local-only", "Keychains"} {
			if !strings.Contains(profile, mustContain) {
				t.Fatalf("expected Seatbelt profile to contain %q, got:\n%s", mustContain, profile)
			}
		}
	}
}
