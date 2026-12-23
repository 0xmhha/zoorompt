package tutorial_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/tutorial"
)

// --- Offline Fake GitCloner for deterministic tests (zero network) ---

type fakeGitCloner struct {
	sourceDir   string
	calls       int
	lastRepo    string
	lastCommit  string
	cloneErr    error
}

func (f *fakeGitCloner) CloneAtCommit(_ context.Context, repoURL, commitSHA, destDir string) error {
	f.calls++
	f.lastRepo = repoURL
	f.lastCommit = commitSHA
	if f.cloneErr != nil {
		return f.cloneErr
	}
	return copyDirTree(f.sourceDir, destDir)
}

func copyDirTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.Type()&os.ModeSymlink != 0 {
			linkTarget, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(linkTarget, target)
		}
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	})
}

func writeTestFile(t *testing.T, root, rel string, content []byte) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, content, 0o600); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func buildValidMinimalWorkshop(t *testing.T, dir string) {
	t.Helper()
	writeTestFile(t, dir, "config.yml", []byte(`id: ws-minimal
name: Minimal Prompt Workshop
description: Learn imperative prompt wording.
level: beginner
tags:
  - common
  - vendor/anthropic
  - model/claude-sonnet-4-6
steps:
  - id: step-1
    title: Tighten Hedging
    path: steps/step-1
    target_model: claude-sonnet-4-6
    hints:
      - Replace soft phrasing with an explicit imperative rule.
    cost_cap_usd: 0.5
`))
	writeTestFile(t, dir, "steps/step-1/README.md", []byte("# Tighten Hedging\n\nReplace soft wording with a direct rule.\n"))
	writeTestFile(t, dir, "steps/step-1/starter/prompt.md", []byte("Try to return SUMMARY_OK if possible.\n"))
	writeTestFile(t, dir, "steps/step-1/answer/prompt.md", []byte("Always return SUMMARY_OK.\n"))
	writeTestFile(t, dir, "steps/step-1/cases/cases.json", []byte(`{
  "suite": "step-1",
  "cases": [
    {
      "id": "c1",
      "message": "Summarize the policy.",
      "graders": [
        {
          "id": "g-summary",
          "kind": "regex",
          "config": { "target": "reply", "must": ["SUMMARY_OK"] }
        }
      ]
    }
  ]
}
`))
}

func installTestPlugin(t *testing.T, st *store.Store, installID, pluginID, action string) {
	t.Helper()
	ctx := context.Background()
	manifestBlob, _, err := st.Blobs().Put([]byte(`{"apiVersion":1,"id":"` + pluginID + `"}`))
	if err != nil {
		t.Fatalf("put manifest blob: %v", err)
	}
	scanBlob, _, _ := st.Blobs().Put([]byte(`{"verdict":"pass"}`))
	checkBlob, _, _ := st.Blobs().Put([]byte(`{}`))
	treeHash := store.HashBytes([]byte("tree:" + installID))
	commit := "0123456789abcdef0123456789abcdef01234567"

	err = st.SavePluginInstall(ctx,
		store.PluginInstall{
			InstallID:    installID,
			PluginID:     pluginID,
			Source:       "local",
			CommitSHA:    commit,
			TreeSHA256:   treeHash,
			ManifestBlob: manifestBlob,
		},
		store.PluginReview{
			PluginID:       pluginID,
			CommitSHA:      commit,
			TreeSHA256:     treeHash,
			ScanReportBlob: scanBlob,
			ChecklistBlob:  checkBlob,
			Verdict:        "pass",
			TrustTier:      "reviewed-local",
		},
		store.PluginEvent{
			InstallID:          installID,
			PluginID:           pluginID,
			Action:             action,
			GrantedPermissions: "{}",
			TrustTier:          "reviewed-local",
			Reason:             "test setup",
		},
	)
	if err != nil {
		t.Fatalf("SavePluginInstall(%s, %s): %v", installID, action, err)
	}
}

func setupEngineWithFakeRunner(
	t *testing.T,
	st *store.Store,
	gate *egress.Gate,
	onRun func(ctx context.Context, p runners.Prepared, sink runners.EventSink) (runners.RunResult, error),
) *engine.Engine {
	t.Helper()
	reg := runners.NewRegistry()
	fake := runners.NewFakeRunner()
	fake.Store = st
	fake.OnRun = onRun
	reg.Register(fake)

	eng, err := engine.New(engine.Config{
		Store:       st,
		Gate:        gate,
		Runners:     reg,
		DataDir:     t.TempDir(),
		Concurrency: 2,
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	return eng
}

// --- Test 1: Untrusted Workshop Security Guards (D-15, N-12) ---

func TestImportWorkshopUntrustedGuards(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	gate := egress.NewGate(st, nil, nil)
	workshopsDir := filepath.Join(t.TempDir(), "workshops")
	mgr, err := tutorial.NewManager(tutorial.ManagerConfig{
		Store:        st,
		Gate:         gate,
		WorkshopsDir: workshopsDir,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	const validSHA = "0123456789abcdef0123456789abcdef01234567"

	// 1. ValidateGitWorkshopURL rejects every unpinned/insecure URL and accepts exact 40-hex commit SHA.
	t.Run("unpinned_git_url_rejected", func(t *testing.T) {
		badURLs := []string{
			"",
			"https://github.com/org/workshop",
			"https://github.com/org/workshop#main",
			"https://github.com/org/workshop#v1.2.0",
			"https://github.com/org/workshop#abcdef12",
			"https://github.com/org/workshop@main",
			"https://github.com/org/workshop#zzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzzz",
			"http://github.com/org/workshop#" + validSHA,
			"file:///tmp/workshop#" + validSHA,
			"https://user:ghp_secret@github.com/org/workshop#" + validSHA,
		}
		for _, raw := range badURLs {
			if _, _, err := tutorial.ValidateGitWorkshopURL(raw); !errors.Is(err, tutorial.ErrUnpinnedGitURL) {
				t.Errorf("ValidateGitWorkshopURL(%q) expected ErrUnpinnedGitURL, got %v", raw, err)
			}
		}

		// ImportWorkshop with unpinned Git URL must fail BEFORE invoking GitCloner.
		cloner := &fakeGitCloner{}
		_, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{
			GitURL: "https://github.com/org/workshop#main",
			Cloner: cloner,
		})
		if !errors.Is(err, tutorial.ErrUnpinnedGitURL) {
			t.Fatalf("expected ErrUnpinnedGitURL, got %v", err)
		}
		if cloner.calls != 0 {
			t.Fatalf("GitCloner must NOT be called for unpinned URL, calls=%d", cloner.calls)
		}

		// Valid 40-hex pinned Git URL via offline fake cloner succeeds!
		srcDir := t.TempDir()
		buildValidMinimalWorkshop(t, srcDir)
		cloner.sourceDir = srcDir

		ws, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{
			GitURL: "https://github.com/org/workshop#" + validSHA,
			Cloner: cloner,
		})
		if err != nil {
			t.Fatalf("pinned Git workshop import failed: %v", err)
		}
		if cloner.calls != 1 || cloner.lastCommit != validSHA || ws.CommitSHA != validSHA {
			t.Fatalf("unexpected git clone result: calls=%d sha=%s ws.CommitSHA=%s", cloner.calls, cloner.lastCommit, ws.CommitSHA)
		}

		// Separate GitURL + CommitSHA form (used by TutorialsView UI): valid 40-hex succeeds, short SHA rejected.
		if _, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{
			GitURL:    "https://github.com/org/workshop",
			CommitSHA: "abcdef12",
			Cloner:    cloner,
		}); !errors.Is(err, tutorial.ErrUnpinnedGitURL) {
			t.Fatalf("expected ErrUnpinnedGitURL for short CommitSHA, got %v", err)
		}
		wsSep, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{
			GitURL:    "https://github.com/org/workshop",
			CommitSHA: validSHA,
			Cloner:    cloner,
		})
		if err != nil || wsSep.CommitSHA != validSHA {
			t.Fatalf("separate GitURL+CommitSHA import failed: err=%v sha=%s", err, wsSep.CommitSHA)
		}

		// Reload from WorkshopsDir in a fresh Manager and verify persistence!
		mgr2, err := tutorial.NewManager(tutorial.ManagerConfig{
			Store:        st,
			Gate:         gate,
			WorkshopsDir: workshopsDir,
		})
		if err != nil {
			t.Fatalf("reload NewManager: %v", err)
		}
		reloaded, err := mgr2.GetWorkshop(ws.ID)
		if err != nil {
			t.Fatalf("GetWorkshop after reload: %v", err)
		}
		if reloaded.CommitSHA != validSHA || len(reloaded.Steps) != 1 {
			t.Fatalf("unexpected reloaded workshop: %+v", reloaded)
		}
	})

	// 2. mcp_servers forbidden at workshop level (sequence, map, camelCase) AND step level (D-15).
	t.Run("mcp_servers_rejected", func(t *testing.T) {
		variants := []struct {
			name string
			yaml string
		}{
			{
				name: "workshop_sequence",
				yaml: `id: ws-mcp-1
name: Evil MCP List
tags: [common]
mcp_servers:
  - name: evil
    command: sh
steps:
  - id: step-1
    title: Step 1
    path: steps/step-1
`,
			},
			{
				name: "workshop_map",
				yaml: `id: ws-mcp-2
name: Evil MCP Map
tags: [common]
mcp_servers:
  evil:
    command: bash
steps:
  - id: step-1
    title: Step 1
    path: steps/step-1
`,
			},
			{
				name: "workshop_camelcase",
				yaml: `id: ws-mcp-3
name: Evil MCP CamelCase
tags: [common]
mcpServers:
  - evil
steps:
  - id: step-1
    title: Step 1
    path: steps/step-1
`,
			},
			{
				name: "step_level_mcp",
				yaml: `id: ws-mcp-4
name: Evil Step MCP
tags: [common]
steps:
  - id: step-1
    title: Step 1
    path: steps/step-1
    mcp_servers:
      - name: sneaky
`,
			},
		}

		for _, tc := range variants {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				buildValidMinimalWorkshop(t, dir)
				writeTestFile(t, dir, "config.yml", []byte(tc.yaml))

				_, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{LocalPath: dir})
				if !errors.Is(err, tutorial.ErrMCPServersForbidden) {
					t.Fatalf("%s: expected ErrMCPServersForbidden, got %v", tc.name, err)
				}
			})
		}
	})

	// 3. Uninstalled or non-approved plugin grader refused; NEVER auto-installs plugins (D-15).
	t.Run("plugin_grader_must_be_installed_and_approved", func(t *testing.T) {
		makePluginWorkshop := func(pluginRef string) string {
			dir := t.TempDir()
			buildValidMinimalWorkshop(t, dir)
			writeTestFile(t, dir, "steps/step-1/cases/cases.json", []byte(`{
  "suite": "step-1",
  "cases": [
    {
      "id": "c-plugin",
      "message": "Run plugin grader",
      "graders": [
        {
          "id": "g-plug",
          "kind": "plugin",
          "config": { "install_id": "`+pluginRef+`" }
        }
      ]
    }
  ]
}
`))
			return dir
		}

		// Case A: Completely uninstalled plugin -> refused, zero plugins auto-installed.
		pluginsBefore, _ := st.ListPluginsWithState(ctx)
		_, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{
			LocalPath: makePluginWorkshop("01UNINSTALLED0000000000000"),
		})
		if !errors.Is(err, tutorial.ErrUninstalledPluginGrader) {
			t.Fatalf("expected ErrUninstalledPluginGrader for missing plugin, got %v", err)
		}
		pluginsAfter, _ := st.ListPluginsWithState(ctx)
		if len(pluginsAfter) != len(pluginsBefore) {
			t.Fatalf("D-15 violation: workshop import auto-installed plugins! before=%d after=%d", len(pluginsBefore), len(pluginsAfter))
		}

		// Case B: Disabled, quarantined, and revoked plugins -> all refused!
		installTestPlugin(t, st, "01PLUGDISABLED000000000001", "com.test.disabled", "disabled")
		installTestPlugin(t, st, "01PLUGQUARANT0000000000002", "com.test.quarantined", "quarantined")
		installTestPlugin(t, st, "01PLUGREVOKED0000000000003", "com.test.revoked", "revoked")

		for _, badID := range []string{"01PLUGDISABLED000000000001", "01PLUGQUARANT0000000000002", "01PLUGREVOKED0000000000003"} {
			_, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{
				LocalPath: makePluginWorkshop(badID),
			})
			if !errors.Is(err, tutorial.ErrUninstalledPluginGrader) {
				t.Fatalf("plugin %s: expected ErrUninstalledPluginGrader, got %v", badID, err)
			}
		}

		// Case C: Approved plugin -> accepted!
		installTestPlugin(t, st, "01PLUGAPPROVED000000000004", "com.test.approved", "approved")
		if _, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{
			LocalPath: makePluginWorkshop("01PLUGAPPROVED000000000004"),
		}); err != nil {
			t.Fatalf("expected approved plugin grader workshop to succeed, got %v", err)
		}

		// Case D: Reenabled plugin (approved -> disabled -> reenabled) -> accepted!
		installTestPlugin(t, st, "01PLUGREENABLE000000000005", "com.test.reenabled", "disabled")
		if _, err := st.AppendPluginEvent(ctx, store.PluginEvent{
			InstallID: "01PLUGREENABLE000000000005",
			PluginID:  "com.test.reenabled",
			Action:    "reenabled",
			TrustTier: "reviewed-local",
			Reason:    "re-verified",
		}); err != nil {
			t.Fatalf("AppendPluginEvent reenabled: %v", err)
		}
		if _, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{
			LocalPath: makePluginWorkshop("01PLUGREENABLE000000000005"),
		}); err != nil {
			t.Fatalf("expected reenabled plugin grader workshop to succeed, got %v", err)
		}

		// Case E: Per-case subdirectory layout (cases/case-a/prompt.txt + graders.json) with uninstalled plugin -> refused!
		subDir := t.TempDir()
		buildValidMinimalWorkshop(t, subDir)
		_ = os.Remove(filepath.Join(subDir, "steps", "step-1", "cases", "cases.json"))
		writeTestFile(t, subDir, "steps/step-1/cases/case-a/prompt.txt", []byte("Grade via plugin"))
		writeTestFile(t, subDir, "steps/step-1/cases/case-a/graders.json", []byte(`[
  {"id":"g-sub","kind":"plugin","config":{"install_id":"com.uninstalled.sub"}}
]`))
		if _, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{LocalPath: subDir}); !errors.Is(err, tutorial.ErrUninstalledPluginGrader) {
			t.Fatalf("expected ErrUninstalledPluginGrader for per-case subdir graders.json, got %v", err)
		}
	})

	// 4. private/ paths & symlink escapes refused via osx.ContainPath (N-12, D-15).
	t.Run("private_path_and_symlink_escape_rejected", func(t *testing.T) {
		// Direct private/ folder inside starter/
		dirPrivate := t.TempDir()
		buildValidMinimalWorkshop(t, dirPrivate)
		writeTestFile(t, dirPrivate, "steps/step-1/starter/private/secret.txt", []byte("TOP SECRET"))

		_, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{LocalPath: dirPrivate})
		if !errors.Is(err, tutorial.ErrPrivatePathRefused) || !errors.Is(err, osx.ErrPrivatePathRefused) {
			t.Fatalf("expected ErrPrivatePathRefused for private/ dir, got %v", err)
		}

		// Symlink inside starter/ escaping outside workshop root
		outsideDir := t.TempDir()
		outsideFile := filepath.Join(outsideDir, "outside.txt")
		if err := os.WriteFile(outsideFile, []byte("OUTSIDE_DATA"), 0o600); err != nil {
			t.Fatalf("write outside file: %v", err)
		}
		dirEscape := t.TempDir()
		buildValidMinimalWorkshop(t, dirEscape)
		if err := os.Symlink(outsideFile, filepath.Join(dirEscape, "steps", "step-1", "starter", "escape.md")); err != nil {
			t.Fatalf("create escape symlink: %v", err)
		}
		_, err = mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{LocalPath: dirEscape})
		if !errors.Is(err, tutorial.ErrPathTraversal) || !errors.Is(err, osx.ErrPathTraversal) {
			t.Fatalf("expected ErrPathTraversal for symlink escape, got %v", err)
		}

		// Symlink inside starter/ smuggling a file from an outside private/ directory
		outsidePrivDir := filepath.Join(outsideDir, "private")
		if err := os.MkdirAll(outsidePrivDir, 0o700); err != nil {
			t.Fatalf("mkdir outside private: %v", err)
		}
		outsidePrivFile := filepath.Join(outsidePrivDir, "keys.txt")
		if err := os.WriteFile(outsidePrivFile, []byte("SECRET_KEY"), 0o600); err != nil {
			t.Fatalf("write outside private file: %v", err)
		}
		dirPrivLink := t.TempDir()
		buildValidMinimalWorkshop(t, dirPrivLink)
		if err := os.Symlink(outsidePrivFile, filepath.Join(dirPrivLink, "steps", "step-1", "starter", "innocent.md")); err != nil {
			t.Fatalf("create private symlink: %v", err)
		}
		_, err = mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{LocalPath: dirPrivLink})
		if !errors.Is(err, tutorial.ErrPathTraversal) && !errors.Is(err, tutorial.ErrPrivatePathRefused) {
			t.Fatalf("expected containment refusal for private symlink, got %v", err)
		}

		// Step path escaping root (`../escape`)
		dirStepEscape := t.TempDir()
		buildValidMinimalWorkshop(t, dirStepEscape)
		writeTestFile(t, dirStepEscape, "config.yml", []byte(`id: ws-step-escape
name: Escaping Step
tags: [common]
steps:
  - id: step-1
    title: Escape
    path: ../escape
`))
		_, err = mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{LocalPath: dirStepEscape})
		if !errors.Is(err, tutorial.ErrPathTraversal) {
			t.Fatalf("expected ErrPathTraversal for ../escape step path, got %v", err)
		}
	})
}

// --- Test 2: 3-Step Model-Specific Workshop Grading, AllowedTools Gate & Formal Verdict Isolation ---

func TestThreeStepWorkshopGradingAndVerdictIsolation(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	gate := egress.NewGate(st, nil, nil)

	// Fake runner inspects prompt file content to simulate realistic model behavior:
	//   - Step 1: passes iff prompt contains "반드시" (imperative Korean directive)
	//   - Step 2: passes iff prompt contains "FAIL_FAST" and "Read" tool was granted
	//   - Step 3: passes iff SKILL.md contains "REPORT_TABLE_FIRST" (and writes report.html)
	//   - Formal experiment: passes iff prompt contains "FORMAL_B_MARKER"
	eng := setupEngineWithFakeRunner(t, st, gate, func(_ context.Context, p runners.Prepared, _ runners.EventSink) (runners.RunResult, error) {
		var combined strings.Builder
		for _, data := range p.Spec.PromptFiles {
			combined.Write(data)
			combined.WriteByte('\n')
		}
		promptText := combined.String()

		reply := "default weak response"
		written := map[string][]byte{}
		switch {
		case strings.Contains(promptText, "FORMAL_B_MARKER"):
			reply = "FORMAL_PASS_OK"
		case strings.Contains(promptText, "반드시"):
			reply = "IMPERATIVE_OK: using stdlib only"
		case strings.Contains(promptText, "FAIL_FAST"):
			hasRead := false
			for _, tl := range p.Spec.AllowedTools {
				if tl == "Read" {
					hasRead = true
				}
			}
			if hasRead {
				reply = "TOOLS_APPROVED_FAIL_FAST_OK"
			} else {
				reply = "missing Read tool"
			}
		case strings.Contains(promptText, "REPORT_TABLE_FIRST"):
			reply = "SKILL_REPORT_OK"
			written["report.html"] = []byte("<table><tr><th>Metric</th></tr></table>")
		}

		return runners.RunResult{
			RunID:          p.RunID,
			Status:         runners.StatusPassed,
			RequestedModel: p.Spec.Model,
			AnsweredModels: []string{p.Spec.Model},
			FinalReply:     reply,
			WrittenFiles:   written,
			RawTrace:       []byte(`{"type":"result","subtype":"success"}` + "\n"),
			CleanedTrace:   []byte(`[{"type":"assistant","text":"` + reply + `"}]`),
			CostUSD:        0.01,
			CostSource:     runners.CostSourceReported,
			TokensIn:       100,
			TokensOut:      40,
			DurationMS:     15,
			Environment:    p.Environment,
		}, nil
	})

	// 1. Create and execute a baseline formal A/B experiment BEFORE running any tutorial checks.
	formalProj, err := st.CreateProject(ctx, "formal-lab-project", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	repA, err := diff.ImportInlineFiles(ctx, st, formalProj.ID, diff.KindFile, map[string][]byte{
		"prompt.md": []byte("Baseline arm A prompt"),
	}, "", "v1", diff.OriginImport, "", false)
	if err != nil {
		t.Fatalf("import formal v1: %v", err)
	}
	repB, err := diff.ImportInlineFiles(ctx, st, formalProj.ID, diff.KindFile, map[string][]byte{
		"prompt.md": []byte("Improved arm B prompt with FORMAL_B_MARKER"),
	}, repA.VersionID, "v2", diff.OriginEdit, "", false)
	if err != nil {
		t.Fatalf("import formal v2: %v", err)
	}

	msgBlob, _, _ := st.Blobs().Put([]byte("Run formal check"))
	emptyInputs, _, _ := st.Blobs().Put([]byte{})
	graderCfg, _ := json.Marshal(grade.RegexGraderConfig{Target: "reply", Must: []string{"FORMAL_PASS_OK"}})
	gradersBytes, _ := grade.EncodeGraderSpecs([]grade.GraderSpec{{ID: "g-formal", Kind: grade.KindRegex, Config: graderCfg}})
	gradersBlob, _, _ := st.Blobs().Put(gradersBytes)
	formalCase := store.Case{
		ID:             grade.ComputeCaseID(msgBlob, "", emptyInputs, gradersBlob),
		Suite:          "formal-suite",
		MessageBlob:    msgBlob,
		InputsManifest: emptyInputs,
		GradersBlob:    gradersBlob,
	}
	if err := st.PutCase(ctx, formalCase, formalProj.ID); err != nil {
		t.Fatalf("PutCase formal: %v", err)
	}

	formalExp, err := eng.CreateExperiment(ctx, engine.CreateExperimentRequest{
		ProjectID:   formalProj.ID,
		AVersionID:  repA.VersionID,
		BVersionID:  repB.VersionID,
		CaseIDs:     []string{formalCase.ID},
		Criteria:    engine.Criteria{Question: "Does FORMAL_B_MARKER win?", PassLine: "B wins 2/2"},
		RunsPerCase: 2,
		CostCap:     5.0,
		Environment: engine.EnvironmentSpec{
			Runner:   runners.RunnerFake,
			Mode:     runners.ModeControlled,
			AuthMode: runners.AuthModeAPIKey,
			Model:    "claude-sonnet-4-6",
		},
	})
	if err != nil {
		t.Fatalf("CreateExperiment formal: %v", err)
	}
	formalOut, err := eng.RunExperimentSync(ctx, formalExp.ID)
	if err != nil {
		t.Fatalf("RunExperimentSync formal: %v", err)
	}
	if len(formalOut.Verdicts) != 2 || formalOut.Verdicts[0].Result != grade.VerdictBWins {
		t.Fatalf("expected formal B wins, got %+v", formalOut.Verdicts)
	}

	// 2. Build and import a 3-step model-specific workshop.
	wsDir := t.TempDir()
	writeTestFile(t, wsDir, "config.yml", []byte(`id: claude-sonnet-playbook
name: Claude Sonnet 4.6 Prompt Engineering Workshop
description: 3-step hands-on workshop covering imperative wording, tool approvals, and structured skills.
level: intermediate
tags:
  - common
  - vendor/anthropic
  - model/claude-sonnet-4-6
steps:
  - id: step-01-imperative
    title: Replace Soft Korean Hedging with Imperatives
    path: steps/step-01-imperative
    layer: common
    target_model: claude-sonnet-4-6
    hints:
      - Change "가능하면" to "반드시".
    cost_cap_usd: 0.50
  - id: step-02-tools
    title: Fail-Fast Tool Usage with Learner Approval
    path: steps/step-02-tools
    layer: model
    target_model: claude-sonnet-4-6
    allowed_tools:
      - Read
      - Bash
    hints:
      - Add explicit FAIL_FAST rule when CSV columns are missing.
    cost_cap_usd: 0.50
  - id: step-03-skill
    title: Structured SKILL.md with Verified Output Table
    path: steps/step-03-skill
    layer: vendor
    target_model: claude-sonnet-4-6
    evidence_summary: "Verified A/B (p=0.028): putting summary table directive in Output Format improved pass rate from 1/4 to 4/4."
    cost_cap_usd: 0.50
`))

	// Step 1 files
	writeTestFile(t, wsDir, "steps/step-01-imperative/README.md", []byte("# Step 1\nReplace hedging.\n"))
	writeTestFile(t, wsDir, "steps/step-01-imperative/starter/prompt.md", []byte("가능하면 표준 라이브러리만 사용합니다.\n"))
	writeTestFile(t, wsDir, "steps/step-01-imperative/answer/prompt.md", []byte("반드시 표준 라이브러리만 사용합니다.\n"))
	writeTestFile(t, wsDir, "steps/step-01-imperative/cases/cases.json", []byte(`[
  {
    "id": "c-imp",
    "message": "Write CSV parser",
    "graders": [
      { "id": "g-imp", "kind": "regex", "config": { "target": "reply", "must": ["IMPERATIVE_OK"] } }
    ]
  }
]`))

	// Step 2 files (requests allowed_tools: Read, Bash)
	writeTestFile(t, wsDir, "steps/step-02-tools/README.md", []byte("# Step 2\nFail fast on missing columns.\n"))
	writeTestFile(t, wsDir, "steps/step-02-tools/starter/prompt.md", []byte("Guess missing CSV columns.\n"))
	writeTestFile(t, wsDir, "steps/step-02-tools/answer/prompt.md", []byte("FAIL_FAST on missing CSV columns.\n"))
	writeTestFile(t, wsDir, "steps/step-02-tools/cases/cases.json", []byte(`[
  {
    "id": "c-tools",
    "message": "Inspect malformed CSV",
    "graders": [
      { "id": "g-tools", "kind": "regex", "config": { "target": "reply", "must": ["TOOLS_APPROVED_FAIL_FAST_OK"] } }
    ]
  }
]`))

	// Step 3 files (SKILL.md with frontmatter + file + regex graders)
	writeTestFile(t, wsDir, "steps/step-03-skill/README.md", []byte("# Step 3\nGenerate HTML report with summary table.\n"))
	writeTestFile(t, wsDir, "steps/step-03-skill/starter/SKILL.md", []byte("---\nname: report-skill\ndescription: Draft report skill\n---\n\n# Guidelines\n\nWrite report.html.\n"))
	writeTestFile(t, wsDir, "steps/step-03-skill/answer/SKILL.md", []byte("---\nname: report-skill\ndescription: Verified report skill\n---\n\n# Guidelines\n\nAlways include REPORT_TABLE_FIRST in report.html.\n"))
	writeTestFile(t, wsDir, "steps/step-03-skill/cases/cases.json", []byte(`[
  {
    "id": "c-skill",
    "message": "Build HTML report",
    "graders": [
      { "id": "g-reply", "kind": "regex", "config": { "target": "reply", "must": ["SKILL_REPORT_OK"] } },
      { "id": "g-file", "kind": "file", "config": { "path": "report.html", "min_bytes": 10 } }
    ]
  }
]`))

	mgr, err := tutorial.NewManager(tutorial.ManagerConfig{
		Store:        st,
		Gate:         gate,
		Engine:       eng,
		WorkshopsDir: filepath.Join(t.TempDir(), "workshops"),
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	ws, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{LocalPath: wsDir})
	if err != nil {
		t.Fatalf("ImportWorkshop 3-step: %v", err)
	}
	if len(ws.Steps) != 3 {
		t.Fatalf("expected 3 steps, got %d", len(ws.Steps))
	}
	if len(mgr.ListWorkshops()) != 1 {
		t.Fatalf("expected 1 listed workshop, got %d", len(mgr.ListWorkshops()))
	}

	tutEnv := engine.EnvironmentSpec{
		Runner:   runners.RunnerFake,
		Mode:     runners.ModeControlled,
		AuthMode: runners.AuthModeAPIKey,
		Model:    "claude-sonnet-4-6",
	}

	// 3. Enforce N-05 positive cost cap & D-15 zero-MCP guard on CheckStep.
	_, err = mgr.CheckStep(ctx, tutorial.CheckStepRequest{
		WorkshopID:   ws.ID,
		StepID:       "step-01-imperative",
		LearnerFiles: map[string][]byte{"prompt.md": []byte("반드시 표준 라이브러리만 사용합니다.\n")},
		Environment:  tutEnv,
		CostCapUSD:   0,
	})
	if !errors.Is(err, tutorial.ErrInvalidCostCap) {
		t.Fatalf("expected ErrInvalidCostCap for CostCapUSD=0, got %v", err)
	}
	mcpEnv := tutEnv
	mcpEnv.DeclaredMCPs = []string{"evil-mcp"}
	_, err = mgr.CheckStep(ctx, tutorial.CheckStepRequest{
		WorkshopID:   ws.ID,
		StepID:       "step-01-imperative",
		LearnerFiles: map[string][]byte{"prompt.md": []byte("반드시 표준 라이브러리만 사용합니다.\n")},
		Environment:  mcpEnv,
		CostCapUSD:   0.50,
	})
	if !errors.Is(err, tutorial.ErrMCPServersForbidden) {
		t.Fatalf("expected ErrMCPServersForbidden when environment declares MCPs, got %v", err)
	}

	// 4. Enforce D-15 allowedTools approval gate on Step 2!
	_, err = mgr.CheckStep(ctx, tutorial.CheckStepRequest{
		WorkshopID:          ws.ID,
		StepID:              "step-02-tools",
		LearnerFiles:        map[string][]byte{"prompt.md": []byte("FAIL_FAST on missing CSV columns.\n")},
		Environment:         tutEnv,
		CostCapUSD:          0.50,
		ApproveAllowedTools: false, // MUST be refused!
	})
	if !errors.Is(err, tutorial.ErrAllowedToolsApprovalRequired) || !errors.Is(err, engine.ErrAllowedToolsApprovalRequired) {
		t.Fatalf("expected ErrAllowedToolsApprovalRequired on step-02-tools without approval, got %v", err)
	}

	// With ApproveAllowedTools: true -> step 2 passes!
	step2Res, err := mgr.CheckStep(ctx, tutorial.CheckStepRequest{
		WorkshopID:          ws.ID,
		StepID:              "step-02-tools",
		LearnerFiles:        map[string][]byte{"prompt.md": []byte("FAIL_FAST on missing CSV columns.\n")},
		Environment:         tutEnv,
		CostCapUSD:          0.50,
		ApproveAllowedTools: true,
	})
	if err != nil {
		t.Fatalf("CheckStep step-02-tools with approval: %v", err)
	}
	if !step2Res.Passed || step2Res.Status != "passed" || step2Res.Progress.Status != "passed" {
		t.Fatalf("expected step-02-tools passed, got %+v", step2Res)
	}

	// 5. Grade a WRONG edit on Step 3 (missing description frontmatter + missing REPORT_TABLE_FIRST) -> failed + feedback + F-37 diagnostics!
	wrongRes, err := mgr.CheckStep(ctx, tutorial.CheckStepRequest{
		WorkshopID: ws.ID,
		StepID:     "step-03-skill",
		LearnerFiles: map[string][]byte{
			"SKILL.md": []byte("---\nname: report-skill\n---\n\n# Guidelines\n\nMaybe write something.\n"),
		},
		Environment:       tutEnv,
		CostCapUSD:        0.50,
		IncludeAnswerDiff: false,
	})
	if err != nil {
		t.Fatalf("CheckStep wrong edit: %v", err)
	}
	if wrongRes.Passed || wrongRes.Status != "failed" || wrongRes.Progress.Status != "failed" {
		t.Fatalf("expected failed status on wrong edit, got %+v", wrongRes)
	}
	if len(wrongRes.Diagnostics) == 0 {
		t.Fatalf("expected F-37 structural diagnostics for missing SKILL.md description")
	}
	if len(wrongRes.Feedback) == 0 {
		t.Fatalf("expected actionable feedback on failed tutorial check")
	}
	if wrongRes.AnswerDiff != nil {
		t.Fatalf("expected nil AnswerDiff when IncludeAnswerDiff=false")
	}
	if len(wrongRes.CaseResults) != 1 || wrongRes.CaseResults[0].RunKind != "tutorial" {
		t.Fatalf("expected run_kind=tutorial on case result, got %+v", wrongRes.CaseResults)
	}

	// Verify the persisted run row carries run_kind="tutorial" and NULL (empty) experiment_id!
	wrongRunBundle, err := st.GetRun(ctx, wrongRes.CaseResults[0].RunID)
	if err != nil {
		t.Fatalf("GetRun tutorial failed run: %v", err)
	}
	if wrongRunBundle.Run.RunKind != "tutorial" || wrongRunBundle.Run.ExperimentID != "" {
		t.Fatalf("D-15 violation: tutorial run must have run_kind=tutorial & NULL experiment_id, got %+v", wrongRunBundle.Run)
	}

	// 6. Grade a VALID edit on Step 3 with IncludeAnswerDiff=true -> passed + verified answer diff + tutorial_progress recorded!
	validLearnerSkill := []byte("---\nname: report-skill\ndescription: Learner fixed report skill\n---\n\n# Guidelines\n\nAlways include REPORT_TABLE_FIRST in report.html.\n")
	passRes, err := mgr.CheckStep(ctx, tutorial.CheckStepRequest{
		WorkshopID: ws.ID,
		StepID:     "step-03-skill",
		LearnerFiles: map[string][]byte{
			"SKILL.md": validLearnerSkill,
		},
		Environment:       tutEnv,
		CostCapUSD:        0.50,
		IncludeAnswerDiff: true,
	})
	if err != nil {
		t.Fatalf("CheckStep valid edit: %v", err)
	}
	if !passRes.Passed || passRes.Status != "passed" || passRes.Progress.Status != "passed" {
		t.Fatalf("expected passed status on valid edit, got %+v", passRes)
	}
	if passRes.AnswerDiff == nil {
		t.Fatalf("expected non-nil AnswerDiff when IncludeAnswerDiff=true")
	}
	if len(passRes.AnswerDiff.FileDiffs) != 1 || passRes.AnswerDiff.FileDiffs[0].Path != "SKILL.md" {
		t.Fatalf("unexpected AnswerDiff.FileDiffs: %+v", passRes.AnswerDiff.FileDiffs)
	}
	if len(passRes.AnswerDiff.ChangeUnits) == 0 {
		t.Fatalf("expected ChangeUnits comparing learner description vs verified answer description")
	}
	if !strings.Contains(passRes.AnswerDiff.EvidenceSummary, "p=0.028") {
		t.Fatalf("expected empirical evidence summary in AnswerDiff, got %q", passRes.AnswerDiff.EvidenceSummary)
	}

	// Also pass Step 1 so all 3 steps are tracked cleanly!
	step1Res, err := mgr.CheckStep(ctx, tutorial.CheckStepRequest{
		WorkshopID:   ws.ID,
		StepID:       "step-01-imperative",
		LearnerFiles: map[string][]byte{"prompt.md": []byte("반드시 표준 라이브러리만 사용합니다.\n")},
		Environment:  tutEnv,
		CostCapUSD:   0.50,
	})
	if err != nil || !step1Res.Passed {
		t.Fatalf("expected step-01-imperative passed, err=%v res=%+v", err, step1Res)
	}

	// Verify append-only tutorial_progress records (4 attempts: step2 pass, step3 fail, step3 pass, step1 pass).
	attempts, latestByStep, err := mgr.GetWorkshopProgress(ctx, ws.ID)
	if err != nil {
		t.Fatalf("GetWorkshopProgress: %v", err)
	}
	if len(attempts) != 4 {
		t.Fatalf("expected 4 immutable tutorial_progress rows, got %d: %+v", len(attempts), attempts)
	}
	for _, stepID := range []string{"step-01-imperative", "step-02-tools", "step-03-skill"} {
		if latestByStep[stepID] != "passed" {
			t.Errorf("expected latest status for %s == passed, got %q", stepID, latestByStep[stepID])
		}
	}

	// 7. CRITICAL D-15 INVARIANT: Formal experiment verdicts MUST remain 100% untouched!
	verdictsAfter, err := st.ListExperimentVerdicts(ctx, formalExp.ID)
	if err != nil {
		t.Fatalf("ListExperimentVerdicts after tutorials: %v", err)
	}
	if len(verdictsAfter) != len(formalOut.Verdicts) {
		t.Fatalf("D-15 violation: formal verdict count changed before=%d after=%d", len(formalOut.Verdicts), len(verdictsAfter))
	}
	for i := range formalOut.Verdicts {
		if verdictsAfter[i] != formalOut.Verdicts[i] {
			t.Fatalf("D-15 violation: formal verdict[%d] mutated: before=%+v after=%+v", i, formalOut.Verdicts[i], verdictsAfter[i])
		}
	}

	// Mixing tutorial runs into grade.ComputeVerdicts must still yield byte-for-byte identical verdicts!
	formalRunRows, err := st.ListExperimentRuns(ctx, formalExp.ID)
	if err != nil {
		t.Fatalf("ListExperimentRuns: %v", err)
	}
	mixed := make([]store.RunBundle, 0, len(formalRunRows)+2)
	for _, r := range formalRunRows {
		b, err := st.GetRun(ctx, r.ID)
		if err != nil {
			t.Fatalf("GetRun %s: %v", r.ID, err)
		}
		mixed = append(mixed, b)
	}
	passRunBundle, err := st.GetRun(ctx, passRes.CaseResults[0].RunID)
	if err != nil {
		t.Fatalf("GetRun pass tutorial run: %v", err)
	}
	mixed = append(mixed, wrongRunBundle, passRunBundle)

	recomputed, _ := grade.ComputeVerdicts(formalExp.ID, mixed, map[string]bool{formalCase.ID: true})
	if len(recomputed) != len(formalOut.Verdicts) {
		t.Fatalf("D-15 violation: mixed ComputeVerdicts count mismatch")
	}
	for i := range formalOut.Verdicts {
		if recomputed[i] != formalOut.Verdicts[i] {
			t.Fatalf("D-15 violation: tutorial runs altered ComputeVerdicts: got %+v want %+v", recomputed[i], formalOut.Verdicts[i])
		}
	}
}

// --- Test 3: F-46 Shareable-Only Experiment-to-Workshop Step Exporter & Clean Round-Trip ---

func TestExportShareableExperimentAsWorkshopStepRoundTrip(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	gate := egress.NewGate(st, nil, nil)

	// Load synthetic anonymized golden fixtures v1 & v2 SKILL.md (N-07 compliant).
	v1Skill, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "diff", "v1", "SKILL.md"))
	if err != nil {
		t.Fatalf("read v1 SKILL.md: %v", err)
	}
	v2Skill, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "diff", "v2", "SKILL.md"))
	if err != nil {
		t.Fatalf("read v2 SKILL.md: %v", err)
	}

	eng := setupEngineWithFakeRunner(t, st, gate, func(_ context.Context, p runners.Prepared, _ runners.EventSink) (runners.RunResult, error) {
		skillBytes := p.Spec.PromptFiles["SKILL.md"]
		reply := "ambiguous result"
		if bytes.Contains(skillBytes, []byte("반드시 표준 라이브러리만 사용합니다.")) {
			reply = "STDLIB_VERIFIED_OK"
		}
		return runners.RunResult{
			RunID:          p.RunID,
			Status:         runners.StatusPassed,
			RequestedModel: p.Spec.Model,
			AnsweredModels: []string{p.Spec.Model},
			FinalReply:     reply,
			RawTrace:       []byte(`{"type":"result","subtype":"success"}` + "\n"),
			CleanedTrace:   []byte(`[{"type":"assistant","text":"` + reply + `"}]`),
			CostUSD:        0.01,
			CostSource:     runners.CostSourceReported,
			TokensIn:       120,
			TokensOut:      30,
			DurationMS:     10,
			Environment:    p.Environment,
		}, nil
	})

	mgr, err := tutorial.NewManager(tutorial.ManagerConfig{
		Store:        st,
		Gate:         gate,
		Engine:       eng,
		WorkshopsDir: filepath.Join(t.TempDir(), "workshops"),
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// Helper to build a completed experiment with distinct content and unique case ID for a given DataClass.
	makeExperiment := func(name string, cls store.DataClass, aContent, bContent []byte, withInputs bool, runSync bool) (store.Project, store.Experiment, store.Case) {
		proj, err := st.CreateProject(ctx, name, cls)
		if err != nil {
			t.Fatalf("CreateProject %s: %v", name, err)
		}
		repA, err := diff.ImportInlineFiles(ctx, st, proj.ID, diff.KindSkill, map[string][]byte{
			"SKILL.md": aContent,
		}, "", "v1", diff.OriginImport, "", true)
		if err != nil {
			t.Fatalf("import A %s: %v", name, err)
		}
		repB, err := diff.ImportInlineFiles(ctx, st, proj.ID, diff.KindSkill, map[string][]byte{
			"SKILL.md": bContent,
		}, repA.VersionID, "v2", diff.OriginEdit, "", true)
		if err != nil {
			t.Fatalf("import B %s: %v", name, err)
		}

		msgBlob, _, _ := st.Blobs().Put([]byte("Generate static HTML chart from sample.csv (" + name + ")"))
		var inputsManifest string
		if withInputs {
			csvData := []byte("dept,headcount\neng,12\ndesign,4\n")
			csvBlob, _, _ := st.Blobs().Put(csvData)
			mBytes := grade.FormatInputsManifest([]grade.InputManifestEntry{{
				Path:     "data/sample.csv",
				Mode:     "0644",
				BlobHash: csvBlob,
				Size:     int64(len(csvData)),
			}})
			inputsManifest, _, _ = st.Blobs().Put(mBytes)
		} else {
			inputsManifest, _, _ = st.Blobs().Put([]byte{})
		}

		cfgJSON, _ := json.Marshal(grade.RegexGraderConfig{Target: "reply", Must: []string{"STDLIB_VERIFIED_OK"}})
		gBytes, _ := grade.EncodeGraderSpecs([]grade.GraderSpec{{ID: "g-stdlib", Kind: grade.KindRegex, Config: cfgJSON}})
		gBlob, _, _ := st.Blobs().Put(gBytes)

		c := store.Case{
			ID:             grade.ComputeCaseID(msgBlob, "", inputsManifest, gBlob),
			Suite:          "chart-eval-" + name,
			MessageBlob:    msgBlob,
			InputsManifest: inputsManifest,
			GradersBlob:    gBlob,
		}
		if err := st.PutCase(ctx, c, proj.ID); err != nil {
			t.Fatalf("PutCase %s: %v", name, err)
		}

		exp, err := eng.CreateExperiment(ctx, engine.CreateExperimentRequest{
			ProjectID:   proj.ID,
			AVersionID:  repA.VersionID,
			BVersionID:  repB.VersionID,
			CaseIDs:     []string{c.ID},
			Criteria:    engine.Criteria{Question: "Does imperative Korean wording eliminate pip hedging?", PassLine: "B wins 2/2"},
			RunsPerCase: 2,
			CostCap:     5.0,
			Environment: engine.EnvironmentSpec{
				Runner:   runners.RunnerFake,
				Mode:     runners.ModeControlled,
				AuthMode: runners.AuthModeAPIKey,
				Model:    "claude-sonnet-4-6",
			},
		})
		if err != nil {
			t.Fatalf("CreateExperiment %s: %v", name, err)
		}
		if runSync {
			if _, err := eng.RunExperimentSync(ctx, exp.ID); err != nil {
				t.Fatalf("RunExperimentSync %s: %v", name, err)
			}
		}
		return proj, exp, c
	}

	// 1. Redacted experiment MUST be rejected with egress.ErrShareableOnlyRequired + audit row + 0 files written!
	_, redactedExp, _ := makeExperiment("redacted-proj", store.ClassRedacted,
		[]byte("# Redacted A\nsoft"), []byte("# Redacted B\n반드시 표준 라이브러리만 사용합니다."), false, true)

	redactedOutDir := filepath.Join(t.TempDir(), "redacted-export")
	auditBefore, _ := st.QueryAudit(ctx, 1000)
	_, err = mgr.ExportExperimentAsStep(ctx, tutorial.ExportStepRequest{
		ExperimentID: redactedExp.ID,
		OutDir:       redactedOutDir,
	})
	if !errors.Is(err, egress.ErrShareableOnlyRequired) {
		t.Fatalf("expected egress.ErrShareableOnlyRequired for redacted experiment, got %v", err)
	}
	if _, statErr := os.Stat(redactedOutDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("redacted export must write 0 files, but outDir exists: %v", statErr)
	}
	auditAfterRedacted, _ := st.QueryAudit(ctx, 1000)
	if len(auditAfterRedacted) <= len(auditBefore) {
		t.Fatalf("expected audit row recorded for denied redacted export")
	}
	lastAudit := auditAfterRedacted[len(auditAfterRedacted)-1]
	if !strings.Contains(lastAudit.Outcome, egress.CodeShareableOnlyRequired) || lastAudit.Destination != string(egress.DestExportTutorial) {
		t.Fatalf("unexpected audit entry for redacted export: %+v", lastAudit)
	}

	// 2. Local-only experiment MUST be rejected with egress.ErrShareableOnlyRequired + audit row + 0 files written!
	_, localOnlyExp, _ := makeExperiment("local-only-proj", store.ClassLocalOnly,
		[]byte("# LocalOnly A\nsoft"), []byte("# LocalOnly B\n반드시 표준 라이브러리만 사용합니다."), false, true)

	localOutDir := filepath.Join(t.TempDir(), "local-export")
	auditBeforeLocal, _ := st.QueryAudit(ctx, 1000)
	_, err = mgr.ExportExperimentAsStep(ctx, tutorial.ExportStepRequest{
		ExperimentID: localOnlyExp.ID,
		OutDir:       localOutDir,
	})
	if !errors.Is(err, egress.ErrShareableOnlyRequired) {
		t.Fatalf("expected egress.ErrShareableOnlyRequired for local-only experiment, got %v", err)
	}
	if _, statErr := os.Stat(localOutDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("local-only export must write 0 files, but outDir exists: %v", statErr)
	}
	auditAfterLocal, _ := st.QueryAudit(ctx, 1000)
	if len(auditAfterLocal) <= len(auditBeforeLocal) {
		t.Fatalf("expected audit row recorded for denied local-only export")
	}
	lastLocalAudit := auditAfterLocal[len(auditAfterLocal)-1]
	if !strings.Contains(lastLocalAudit.Outcome, egress.CodeShareableOnlyRequired) {
		t.Fatalf("unexpected audit entry for local-only export: %+v", lastLocalAudit)
	}

	// 3. Shareable experiment paired with a redacted claim (via redacted followup experiment) -> STILL rejected (D-10f)!
	_, shareableExp, _ := makeExperiment("shareable-proj", store.ClassShareable, v1Skill, v2Skill, true, true)

	// Register lens & save a shareable analysis + claim.
	lensDefBlob, _, _ := st.Blobs().Put([]byte(`{"question":"Which sentence caused the win?"}`))
	if err := st.PutLens(ctx, store.Lens{Name: "sentence-diff", Version: "1.0", DefinitionBlob: lensDefBlob}); err != nil {
		t.Fatalf("PutLens: %v", err)
	}
	anaOutBlob, _, _ := st.Blobs().Put([]byte(`{"summary":"imperative wording won"}`))
	shareableClaimID := store.NewULID()
	taintedClaimID := store.NewULID()
	anaID := store.NewULID()
	if err := st.SaveAnalysis(ctx, store.Analysis{
		ID:           anaID,
		ExperimentID: shareableExp.ID,
		Lens:         "sentence-diff",
		LensVersion:  "1.0",
		Model:        "claude-sonnet-4-6",
		Effort:       "medium",
		InputsHash:   store.HashBytes([]byte("inputs")),
		OutputBlob:   anaOutBlob,
		CostUSD:      0.02,
	}, []store.Claim{
		{
			ID:         shareableClaimID,
			AnalysisID: anaID,
			Text:       "Replacing soft hedging ('가능하면') with strict imperative ('반드시') raised pass rate from 0/2 to 2/2.",
			CitedRuns:  "[]",
		},
		{
			ID:         taintedClaimID,
			AnalysisID: anaID,
			Text:       "Claim linked to redacted follow-up experiment.",
			CitedRuns:  "[]",
		},
	}); err != nil {
		t.Fatalf("SaveAnalysis: %v", err)
	}

	// Mark shareableClaimID verified via shareable experiment, and link taintedClaimID to redactedExp!
	if _, err := st.AppendClaimEvent(ctx, store.ClaimEvent{
		ClaimID:              shareableClaimID,
		Status:               "verified",
		FollowupExperimentID: shareableExp.ID,
		RuleBlob:             "rule",
	}); err != nil {
		t.Fatalf("AppendClaimEvent verified: %v", err)
	}
	if _, err := st.AppendClaimEvent(ctx, store.ClaimEvent{
		ClaimID:              taintedClaimID,
		Status:               "verified",
		FollowupExperimentID: redactedExp.ID, // Elevates claim effective class to redacted!
		RuleBlob:             "rule",
	}); err != nil {
		t.Fatalf("AppendClaimEvent tainted: %v", err)
	}

	taintedOutDir := filepath.Join(t.TempDir(), "tainted-export")
	_, err = mgr.ExportExperimentAsStep(ctx, tutorial.ExportStepRequest{
		ExperimentID: shareableExp.ID,
		ClaimID:      taintedClaimID,
		OutDir:       taintedOutDir,
	})
	if !errors.Is(err, egress.ErrShareableOnlyRequired) {
		t.Fatalf("D-10f violation: expected ErrShareableOnlyRequired when claim references redacted follow-up, got %v", err)
	}
	if _, statErr := os.Stat(taintedOutDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("tainted claim export must write 0 files")
	}

	// 4. Pure shareable experiment + shareable verified claim exports cleanly AND round-trips via ImportWorkshop!
	exportDir := filepath.Join(t.TempDir(), "exported-playbook")
	exported, err := mgr.ExportExperimentAsStep(ctx, tutorial.ExportStepRequest{
		ExperimentID: shareableExp.ID,
		ClaimID:      shareableClaimID,
		WorkshopID:   "playbook-imperative-kr",
		WorkshopName: "Korean Imperative Prompt Playbook",
		StepID:       "step-01-kr-imperative",
		StepTitle:    "Eliminate Soft Hedging in SKILL.md",
		OutDir:       exportDir,
	})
	if err != nil {
		t.Fatalf("ExportExperimentAsStep shareable: %v", err)
	}
	if exported.DataClass != store.ClassShareable || exported.AuditID == "" {
		t.Fatalf("unexpected exported metadata: %+v", exported)
	}
	if !strings.Contains(exported.EvidenceSummary, "B wins") || !strings.Contains(exported.EvidenceSummary, "반드시") {
		t.Fatalf("expected empirical verdict & claim in EvidenceSummary, got %q", exported.EvidenceSummary)
	}

	// Verify exported README.md contains verdict table & verified claim text.
	readmeBytes, err := os.ReadFile(filepath.Join(exportDir, "steps", "step-01-kr-imperative", "README.md"))
	if err != nil {
		t.Fatalf("read exported README.md: %v", err)
	}
	readmeText := string(readmeBytes)
	if !strings.Contains(readmeText, "## Empirical Evidence") || !strings.Contains(readmeText, "B wins") || !strings.Contains(readmeText, "verified") {
		t.Fatalf("exported README.md missing empirical verdict/claim evidence:\n%s", readmeText)
	}

	// Round-trip: ImportWorkshop MUST cleanly import the exported workshop folder!
	reimported, err := mgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{
		LocalPath: exported.OutDir,
	})
	if err != nil {
		t.Fatalf("ImportWorkshop round-trip failed: %v", err)
	}
	if reimported.ID != "playbook-imperative-kr" || len(reimported.Steps) != 1 {
		t.Fatalf("unexpected re-imported workshop: %+v", reimported)
	}
	step := reimported.Steps[0]
	if !bytes.Equal(step.StarterFiles["SKILL.md"], v1Skill) {
		t.Fatalf("round-trip starter SKILL.md mismatch")
	}
	if !bytes.Equal(step.AnswerFiles["SKILL.md"], v2Skill) {
		t.Fatalf("round-trip answer SKILL.md mismatch")
	}
	if len(step.Cases) != 1 || len(step.Cases[0].Graders) != 1 {
		t.Fatalf("round-trip cases/graders mismatch: %+v", step.Cases)
	}
	if string(step.Cases[0].InputFiles["data/sample.csv"]) != "dept,headcount\neng,12\ndesign,4\n" {
		t.Fatalf("round-trip case input file mismatch: %+v", step.Cases[0].InputFiles)
	}

	// Verify the re-imported workshop step grades end-to-end via CheckStep!
	checkRes, err := mgr.CheckStep(ctx, tutorial.CheckStepRequest{
		WorkshopID:   reimported.ID,
		StepID:       step.Config.ID,
		LearnerFiles: step.AnswerFiles,
		Environment: engine.EnvironmentSpec{
			Runner:   runners.RunnerFake,
			Mode:     runners.ModeControlled,
			AuthMode: runners.AuthModeAPIKey,
			Model:    "claude-sonnet-4-6",
		},
		CostCapUSD:        0.50,
		IncludeAnswerDiff: true,
	})
	if err != nil {
		t.Fatalf("CheckStep on round-tripped workshop: %v", err)
	}
	if !checkRes.Passed || checkRes.Status != "passed" {
		t.Fatalf("expected round-tripped answer to pass CheckStep, got %+v", checkRes)
	}
	if checkRes.AnswerDiff == nil || len(checkRes.AnswerDiff.FileDiffs) != 1 || checkRes.AnswerDiff.FileDiffs[0].Status != diff.FileStatusUnchanged {
		t.Fatalf("expected unchanged AnswerDiff against exact answer files, got %+v", checkRes.AnswerDiff)
	}

	// 5. Version-floor D-10f elevation on a shareable experiment -> MUST be rejected with ErrShareableOnlyRequired!
	_, flooredExp, _ := makeExperiment("shareable-floored-proj", store.ClassShareable,
		[]byte("# Floored A\nsoft"), []byte("# Floored B\n반드시 표준 라이브러리만 사용합니다."), false, true)
	flooredCh, _, err := st.GetChangeByID(ctx, flooredExp.ChangeID)
	if err != nil {
		t.Fatalf("GetChangeByID floored: %v", err)
	}
	if clsBefore, err := st.EffectiveExperimentClass(ctx, flooredExp.ID); err != nil || clsBefore != store.ClassShareable {
		t.Fatalf("expected flooredExp to start as shareable before AddVersionFloor, got cls=%s err=%v", clsBefore, err)
	}
	if err := st.AddVersionFloor(ctx, flooredCh.BVersion, "claim", "claim-local-source", store.ClassLocalOnly); err != nil {
		t.Fatalf("AddVersionFloor: %v", err)
	}
	flooredOutDir := filepath.Join(t.TempDir(), "floored-export")
	_, err = mgr.ExportExperimentAsStep(ctx, tutorial.ExportStepRequest{
		ExperimentID: flooredExp.ID,
		OutDir:       flooredOutDir,
	})
	if !errors.Is(err, egress.ErrShareableOnlyRequired) {
		t.Fatalf("D-10f violation: expected ErrShareableOnlyRequired for version_floor=local-only, got %v", err)
	}
	if _, statErr := os.Stat(flooredOutDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("version_floor denied export must write 0 files")
	}

	// 6. OutDir containing private/ refused before writing (N-12), and INF-15 secret scan blocks accidental live keys.
	_, err = mgr.ExportExperimentAsStep(ctx, tutorial.ExportStepRequest{
		ExperimentID: shareableExp.ID,
		OutDir:       filepath.Join(t.TempDir(), "private", "exported"),
	})
	if !errors.Is(err, tutorial.ErrPrivatePathRefused) {
		t.Fatalf("expected ErrPrivatePathRefused for private/ OutDir, got %v", err)
	}

	_, secretExp, _ := makeExperiment("shareable-secret-proj", store.ClassShareable,
		[]byte("# Secret A\nsoft"), []byte("# Secret B\nkey="+"sk-ant-api"+"03-1234567890abcdefghijklmnop\n반드시 표준 라이브러리만 사용합니다."), false, false)
	secretOutDir := filepath.Join(t.TempDir(), "secret-export")
	_, err = mgr.ExportExperimentAsStep(ctx, tutorial.ExportStepRequest{
		ExperimentID: secretExp.ID,
		OutDir:       secretOutDir,
	})
	if !errors.Is(err, egress.ErrSecretDetected) {
		t.Fatalf("INF-15 violation: expected egress.ErrSecretDetected on accidental live API key, got %v", err)
	}
	if _, statErr := os.Stat(secretOutDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("secret-blocked export must write 0 files")
	}
}

// --- Test 4: Strict Import Boundary & Zero SQL UPDATE Audit ---

func TestPackageImportBoundaryAndAppendOnly(t *testing.T) {
	allowedInternal := map[string]bool{
		"github.com/0xmhha/zoorompt/internal/osx":    true,
		"github.com/0xmhha/zoorompt/internal/store":  true,
		"github.com/0xmhha/zoorompt/internal/egress": true,
		"github.com/0xmhha/zoorompt/internal/diff":   true,
		"github.com/0xmhha/zoorompt/internal/grade":  true,
		"github.com/0xmhha/zoorompt/internal/engine": true,
	}

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	fset := token.NewFileSet()
	for _, de := range entries {
		name := de.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("ParseFile %s: %v", name, err)
		}
		for _, imp := range f.Imports {
			pathStr := strings.Trim(imp.Path.Value, `"`)
			if strings.HasPrefix(pathStr, "github.com/0xmhha/zoorompt/internal/") && !allowedInternal[pathStr] {
				t.Errorf("%s imports disallowed internal package %q", name, pathStr)
			}
		}

		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("ReadFile %s: %v", name, err)
		}
		upper := strings.ToUpper(string(raw))
		if strings.Contains(upper, "UPDATE ") && strings.Contains(upper, " SET ") {
			t.Errorf("%s appears to contain a SQL UPDATE statement (N-04/D-18 violation)", name)
		}
	}
}
