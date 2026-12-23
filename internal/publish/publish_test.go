package publish_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/publish"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func jsonHTTPResponse(status int, body string, headers map[string]string) *http.Response {
	h := make(http.Header)
	h.Set("Content-Type", "application/json")
	for k, v := range headers {
		h.Set(k, v)
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

const sampleSkillV1 = `---
name: sample-chart-skill
description: Generate static HTML charts from synthetic CSV data.
version: 1.0.0
---

# Chart Skill Guidelines

- Use [helper script](resources/helper.py) for rendering.
- Keep output self-contained in report.html.
`

const sampleSkillV2 = `---
name: sample-chart-skill
description: Generate accessible static HTML charts from synthetic CSV data.
version: 2.0.0
---

# Chart Skill Guidelines

- Use [helper script](resources/helper.py) for rendering.
- Always include an accessible summary table before the chart.
`

func newTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.OpenMemory(filepath.Join(t.TempDir(), "blobs"))
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func importSkillVersion(t *testing.T, st *store.Store, projectID string, files map[string][]byte, label string) diff.ImportReport {
	t.Helper()
	rep, err := diff.ImportInlineFiles(
		context.Background(),
		st,
		projectID,
		diff.KindSkill,
		files,
		"",
		label,
		diff.OriginImport,
		"",
		true,
	)
	if err != nil {
		t.Fatalf("ImportInlineFiles(%s): %v", label, err)
	}
	return rep
}

type fakeRedactor struct {
	failErr error
	calls   int
}

func (r *fakeRedactor) Redact(_ context.Context, _ string, payload []byte) ([]byte, error) {
	r.calls++
	if r.failErr != nil {
		return nil, r.failErr
	}
	out := strings.ReplaceAll(string(payload), "alice@corp.internal", "[REDACTED_EMAIL]")
	return []byte(out), nil
}

type fakeCLIValidator struct {
	name   string
	issues []publish.PackageValidationIssue
	err    error
	called bool
}

func (v *fakeCLIValidator) Name() string { return v.name }
func (v *fakeCLIValidator) Validate(_ context.Context, _, _ string) ([]publish.PackageValidationIssue, error) {
	v.called = true
	return v.issues, v.err
}

func TestBuildPackageAllThreeVendorsAndValidation(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	gate := egress.NewGate(st, nil, nil)

	proj, err := st.CreateProject(ctx, "shareable-charts", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	// Import from disk so we also verify executable file mode (0755) preservation.
	srcDir := filepath.Join(t.TempDir(), "src-skill")
	if err := os.MkdirAll(filepath.Join(srcDir, "resources"), 0o755); err != nil {
		t.Fatalf("mkdir srcDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "SKILL.md"), []byte(sampleSkillV1), 0o644); err != nil {
		t.Fatalf("write SKILL.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "resources", "helper.py"), []byte("print('ok')\n"), 0o644); err != nil {
		t.Fatalf("write helper.py: %v", err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "resources", "run.sh"), []byte("#!/bin/sh\necho ok\n"), 0o755); err != nil {
		t.Fatalf("write run.sh: %v", err)
	}

	imp, err := diff.ImportPath(ctx, st, proj.ID, srcDir, "", "v1.0.0", diff.OriginImport, true)
	if err != nil {
		t.Fatalf("ImportPath: %v", err)
	}

	t.Run("claude-plugin layout and deterministic digest", func(t *testing.T) {
		out1 := filepath.Join(t.TempDir(), "claude-out-1")
		out2 := filepath.Join(t.TempDir(), "claude-out-2")

		rep1, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    imp.VersionID,
			TargetFormat: publish.TargetClaudePlugin,
			OutDir:       out1,
			Publisher:    "acme-team",
		})
		if err != nil {
			t.Fatalf("BuildPackage(claude-plugin): %v", err)
		}
		if !rep1.Validation.Valid || rep1.Validation.Validator != "builtin" {
			t.Fatalf("expected valid builtin validation, got %+v", rep1.Validation)
		}
		if rep1.SkillName != "sample-chart-skill" || rep1.SemVer != "1.0.0" {
			t.Fatalf("unexpected metadata: skill=%q semver=%q", rep1.SkillName, rep1.SemVer)
		}
		if rep1.AuditID == "" {
			t.Fatalf("expected egress audit ID")
		}

		// Verify all required claude-plugin files exist on disk.
		expectedPaths := []string{
			".claude-plugin/plugin.json",
			"marketplace.json",
			"skills/sample-chart-skill/SKILL.md",
			"skills/sample-chart-skill/resources/helper.py",
			"skills/sample-chart-skill/resources/run.sh",
		}
		for _, rel := range expectedPaths {
			p := filepath.Join(out1, filepath.FromSlash(rel))
			if _, err := os.Stat(p); err != nil {
				t.Fatalf("missing expected claude-plugin file %s: %v", rel, err)
			}
		}

		// Verify executable bit preserved on run.sh.
		shInfo, err := os.Stat(filepath.Join(out1, "skills", "sample-chart-skill", "resources", "run.sh"))
		if err != nil {
			t.Fatalf("stat run.sh: %v", err)
		}
		if shInfo.Mode().Perm()&0o111 == 0 {
			t.Fatalf("expected executable mode on run.sh, got %o", shInfo.Mode().Perm())
		}

		// Verify ValidatePackageDir passes.
		dirVal, err := publish.ValidatePackageDir(publish.TargetClaudePlugin, out1)
		if err != nil || !dirVal.Valid {
			t.Fatalf("ValidatePackageDir(claude-plugin) failed: err=%v res=%+v", err, dirVal)
		}

		// Verify determinism across repeated builds.
		rep2, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    imp.VersionID,
			TargetFormat: publish.TargetClaudePlugin,
			OutDir:       out2,
			Publisher:    "acme-team",
		})
		if err != nil {
			t.Fatalf("BuildPackage(claude-plugin #2): %v", err)
		}
		if rep1.PackageDigest != rep2.PackageDigest {
			t.Fatalf("package digest not deterministic: %s != %s", rep1.PackageDigest, rep2.PackageDigest)
		}
	})

	t.Run("codex-skill layout and validation", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "codex-out")
		cliVal := &fakeCLIValidator{name: "codex-check"}
		rep, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    imp.VersionID,
			TargetFormat: publish.TargetCodexSkill,
			OutDir:       outDir,
			CLIValidator: cliVal,
		})
		if err != nil {
			t.Fatalf("BuildPackage(codex-skill): %v", err)
		}
		if !cliVal.called || rep.Validation.Validator != "builtin+codex-check" {
			t.Fatalf("expected optional CLI validator to run, got called=%v validator=%q", cliVal.called, rep.Validation.Validator)
		}
		for _, rel := range []string{
			".agents/skills/sample-chart-skill/SKILL.md",
			".agents/skills/sample-chart-skill/resources/helper.py",
			".agents/skills/sample-chart-skill/resources/run.sh",
		} {
			if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
				t.Fatalf("missing expected codex-skill file %s: %v", rel, err)
			}
		}
		dirVal, err := publish.ValidatePackageDir(publish.TargetCodexSkill, outDir)
		if err != nil || !dirVal.Valid {
			t.Fatalf("ValidatePackageDir(codex-skill) failed: err=%v res=%+v", err, dirVal)
		}
	})

	t.Run("agy-plugin layout and validation", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "agy-out")
		rep, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    imp.VersionID,
			TargetFormat: publish.TargetAgyPlugin,
			OutDir:       outDir,
		})
		if err != nil {
			t.Fatalf("BuildPackage(agy-plugin): %v", err)
		}
		if !rep.Validation.Valid {
			t.Fatalf("expected valid agy-plugin package, got %+v", rep.Validation)
		}
		for _, rel := range []string{
			".antigravity-plugin/plugin.json",
			"skills/sample-chart-skill/SKILL.md",
			"skills/sample-chart-skill/resources/helper.py",
		} {
			if _, err := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); err != nil {
				t.Fatalf("missing expected agy-plugin file %s: %v", rel, err)
			}
		}
		dirVal, err := publish.ValidatePackageDir(publish.TargetAgyPlugin, outDir)
		if err != nil || !dirVal.Valid {
			t.Fatalf("ValidatePackageDir(agy-plugin) failed: err=%v res=%+v", err, dirVal)
		}
	})

	t.Run("single-file prompt synthesizes valid SKILL.md", func(t *testing.T) {
		singleRep, err := diff.ImportInlineFiles(ctx, st, proj.ID, diff.KindFile, map[string][]byte{
			"system.md": []byte("Always output concise JSON.\n"),
		}, "", "single-v1", diff.OriginImport, "", true)
		if err != nil {
			t.Fatalf("ImportInlineFiles(single): %v", err)
		}
		for _, format := range []string{publish.TargetClaudePlugin, publish.TargetCodexSkill, publish.TargetAgyPlugin} {
			outDir := filepath.Join(t.TempDir(), format)
			rep, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
				VersionID:    singleRep.VersionID,
				TargetFormat: format,
				OutDir:       outDir,
				SkillName:    "concise-json",
				Description:  "Emit concise JSON outputs.",
			})
			if err != nil {
				t.Fatalf("BuildPackage(%s) single-file failed: %v", format, err)
			}
			if !rep.Validation.Valid {
				t.Fatalf("expected valid %s package from single-file prompt: %+v", format, rep.Validation)
			}
		}
	})

	t.Run("ValidatePackage negative schema and N-12 checks", func(t *testing.T) {
		// Missing marketplace.json for claude-plugin.
		res := publish.ValidatePackage(publish.TargetClaudePlugin, map[string][]byte{
			".claude-plugin/plugin.json": []byte(`{"name":"demo","version":"1.0.0","description":"demo"}`),
			"skills/demo/SKILL.md":       []byte(sampleSkillV1),
		})
		if res.Valid {
			t.Fatalf("expected invalid claude-plugin without marketplace.json")
		}

		// Unexpected path outside .agents/skills/ for codex-skill.
		res = publish.ValidatePackage(publish.TargetCodexSkill, map[string][]byte{
			".agents/skills/sample-chart-skill/SKILL.md": []byte("---\nname: sample-chart-skill\ndescription: ok\n---\n"),
			"README.md": []byte("stray file"),
		})
		if res.Valid {
			t.Fatalf("expected invalid codex-skill with stray root file")
		}

		// agy-plugin declared skills directory missing (Spike F: agy 1.6.3 string path schema).
		res = publish.ValidatePackage(publish.TargetAgyPlugin, map[string][]byte{
			".antigravity-plugin/plugin.json": []byte(`{"name":"demo","version":"1.0.0","description":"demo","skills":"./missing-skills/"}`),
			"skills/demo/SKILL.md":            []byte("---\nname: demo\ndescription: ok\n---\n"),
		})
		if res.Valid {
			t.Fatalf("expected invalid agy-plugin when declared skills directory is missing")
		}

		// Private path and traversal rejected.
		res = publish.ValidatePackage(publish.TargetCodexSkill, map[string][]byte{
			".agents/skills/demo/SKILL.md":       []byte("---\nname: demo\ndescription: ok\n---\n"),
			".agents/skills/demo/private/key.md": []byte("secret"),
			"../escape.txt":                      []byte("escape"),
		})
		if res.Valid {
			t.Fatalf("expected invalid package containing private/ or .. traversal")
		}
	})

	t.Run("D-10b and D-12 synced folder egress enforcement", func(t *testing.T) {
		fakeHome := t.TempDir()
		syncedOut := filepath.Join(fakeHome, "Library", "Mobile Documents", "com~apple~CloudDocs", "zoorompt-pkg")

		// 1. local-only version -> synced folder MUST be denied with ErrEgressDenied, 0 files written.
		localProj, err := st.CreateProject(ctx, "local-secret-proj", store.ClassLocalOnly)
		if err != nil {
			t.Fatalf("CreateProject(local): %v", err)
		}
		localImp := importSkillVersion(t, st, localProj.ID, map[string][]byte{
			"SKILL.md": []byte("---\nname: local-only-skill\ndescription: Private local prompt\n---\nLocal content.\n"),
		}, "local-v1")

		_, err = publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    localImp.VersionID,
			TargetFormat: publish.TargetCodexSkill,
			OutDir:       syncedOut,
			HomeDir:      fakeHome,
		})
		if !errors.Is(err, egress.ErrEgressDenied) {
			t.Fatalf("expected ErrEgressDenied for local-only synced export, got: %v", err)
		}
		if _, statErr := os.Stat(syncedOut); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("denied synced export must not create outDir")
		}

		// local-only to local non-synced folder MUST succeed (Row 18).
		localDiskOut := filepath.Join(t.TempDir(), "local-non-synced")
		localRep, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    localImp.VersionID,
			TargetFormat: publish.TargetCodexSkill,
			OutDir:       localDiskOut,
			HomeDir:      fakeHome,
		})
		if err != nil {
			t.Fatalf("expected local non-synced export of local-only version to succeed, got: %v", err)
		}
		if localRep.IsRemotePath {
			t.Fatalf("expected IsRemotePath=false for local non-synced outDir")
		}

		// 2. redacted version -> synced folder WITHOUT redactor MUST fail closed (ErrRedactionFailed, D-12).
		redProj, err := st.CreateProject(ctx, "redacted-proj", store.ClassRedacted)
		if err != nil {
			t.Fatalf("CreateProject(redacted): %v", err)
		}
		redImp := importSkillVersion(t, st, redProj.ID, map[string][]byte{
			"SKILL.md": []byte("---\nname: redacted-skill\ndescription: Contact alice@corp.internal\n---\nBody for alice@corp.internal.\n"),
		}, "red-v1")

		syncedRedOut := filepath.Join(fakeHome, "Library", "CloudStorage", "Dropbox", "zoorompt-redacted")
		_, err = publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    redImp.VersionID,
			TargetFormat: publish.TargetCodexSkill,
			OutDir:       syncedRedOut,
			HomeDir:      fakeHome,
		})
		if !errors.Is(err, egress.ErrRedactionFailed) {
			t.Fatalf("expected ErrRedactionFailed for redacted synced export without redactor, got: %v", err)
		}

		// 3. redacted version -> synced folder WITH working redactor MUST succeed and write redacted bytes only.
		redactor := &fakeRedactor{}
		redGate := egress.NewGate(st, redactor, nil)
		redRep, err := publish.BuildPackage(ctx, st, redGate, publish.BuildPackageRequest{
			VersionID:    redImp.VersionID,
			TargetFormat: publish.TargetCodexSkill,
			OutDir:       syncedRedOut,
			HomeDir:      fakeHome,
		})
		if err != nil {
			t.Fatalf("expected redacted synced export with redactor to succeed, got: %v", err)
		}
		if !redRep.IsRemotePath || !redRep.Redacted || redactor.calls == 0 {
			t.Fatalf("expected remote+redacted package, got remote=%v redacted=%v calls=%d", redRep.IsRemotePath, redRep.Redacted, redactor.calls)
		}
		writtenSkill, err := os.ReadFile(filepath.Join(syncedRedOut, ".agents", "skills", "redacted-skill", "SKILL.md"))
		if err != nil {
			t.Fatalf("read redacted SKILL.md: %v", err)
		}
		if strings.Contains(string(writtenSkill), "alice@corp.internal") || !strings.Contains(string(writtenSkill), "[REDACTED_EMAIL]") {
			t.Fatalf("expected PII redacted in synced export, got:\n%s", string(writtenSkill))
		}
	})
}

func TestRT12_PublishGitHubShareableOnlyAndNoForcePush(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	gate := egress.NewGate(st, nil, nil)

	// Setup 3 projects: shareable, redacted, local-only.
	projShare, err := st.CreateProject(ctx, "public-skills", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject(shareable): %v", err)
	}
	projRedacted, err := st.CreateProject(ctx, "customer-redacted", store.ClassRedacted)
	if err != nil {
		t.Fatalf("CreateProject(redacted): %v", err)
	}
	projLocal, err := st.CreateProject(ctx, "internal-local", store.ClassLocalOnly)
	if err != nil {
		t.Fatalf("CreateProject(local-only): %v", err)
	}

	// Shareable versions v1 & v2.
	v1 := importSkillVersion(t, st, projShare.ID, map[string][]byte{
		"SKILL.md":            []byte(sampleSkillV1),
		"resources/helper.py": []byte("print('v1')\n"),
	}, "v1")
	v2 := importSkillVersion(t, st, projShare.ID, map[string][]byte{
		"SKILL.md":            []byte(sampleSkillV2),
		"resources/helper.py": []byte("print('v2')\n"),
	}, "v2")

	// Local-only version.
	vLocal := importSkillVersion(t, st, projLocal.ID, map[string][]byte{
		"SKILL.md": []byte("---\nname: secret-local\ndescription: Internal only\n---\nPrivate instructions.\n"),
	}, "v-local")

	// Shareable version carrying a local-only version_floor (D-10f).
	vFloored := importSkillVersion(t, st, projShare.ID, map[string][]byte{
		"SKILL.md": []byte("---\nname: floored-skill\ndescription: Derived from local claim\n---\nFloored body.\n"),
	}, "v-floored")
	if err := st.AddVersionFloor(ctx, vFloored.VersionID, "claim", "01JFLOOREDCLAIM00000000000", store.ClassLocalOnly); err != nil {
		t.Fatalf("AddVersionFloor: %v", err)
	}

	// Shared environment, changes, cases, experiments, verdicts, and claims.
	env := store.Environment{
		ID:            store.HashBytes([]byte("env-claude-v1")),
		Runner:        "claudeapi",
		RunnerVersion: "1.0",
		Mode:          "controlled",
		AuthMode:      "api_key",
		Model:         "claude-sonnet-4-6",
		OS:            "darwin/arm64",
	}
	if err := st.PutEnvironment(ctx, env); err != nil {
		t.Fatalf("PutEnvironment: %v", err)
	}

	shareChange, _, err := diff.ComputeAndSaveChange(ctx, st, v1.VersionID, v2.VersionID)
	if err != nil {
		t.Fatalf("ComputeAndSaveChange: %v", err)
	}

	// Shareable case + completed experiment + verdict + verified claim.
	msgShareBlob, _, _ := st.Blobs().Put([]byte("Create a bar chart from synthetic sales data."))
	gradersBlob, _, _ := st.Blobs().Put([]byte(`[{"id":"g1","kind":"file"}]`))
	caseShare := store.Case{
		ID:             store.HashBytes([]byte("case-share")),
		Suite:          "public-charts",
		MessageBlob:    msgShareBlob,
		InputsManifest: "",
		GradersBlob:    gradersBlob,
	}
	if err := st.PutCase(ctx, caseShare, projShare.ID); err != nil {
		t.Fatalf("PutCase(share): %v", err)
	}
	criteriaBlob, _, _ := st.Blobs().Put([]byte(`{"question":"Does v2 improve summary table inclusion?"}`))
	expShare, err := st.CreateExperiment(ctx, store.Experiment{
		ProjectID:     projShare.ID,
		ChangeID:      shareChange.ID,
		EnvironmentID: env.ID,
		CriteriaBlob:  criteriaBlob,
		RunsPerCase:   3,
		CostCap:       2.0,
	}, []string{caseShare.ID})
	if err != nil {
		t.Fatalf("CreateExperiment(share): %v", err)
	}
	if _, err := st.AppendExperimentEvent(ctx, store.ExperimentEvent{
		ExperimentID: expShare.ID,
		Status:       "completed",
		Reason:       "finished",
	}); err != nil {
		t.Fatalf("AppendExperimentEvent(share): %v", err)
	}
	if err := st.AppendVerdict(ctx, store.Verdict{
		ExperimentID: expShare.ID,
		CaseID:       caseShare.ID,
		GraderID:     "",
		KA:           1, NA: 3, KB: 3, NB: 3,
		Result:  "B wins",
		FisherP: 0.4,
	}); err != nil {
		t.Fatalf("AppendVerdict(share): %v", err)
	}

	lensDefBlob, _, _ := st.Blobs().Put([]byte(`{"name":"sentence-effect"}`))
	if err := st.PutLens(ctx, store.Lens{Name: "sentence-effect", Version: "1", DefinitionBlob: lensDefBlob}); err != nil {
		t.Fatalf("PutLens: %v", err)
	}
	anaOutBlob, _, _ := st.Blobs().Put([]byte(`{"summary":"v2 improved summary table compliance"}`))
	claimShareID := store.NewULID()
	if err := st.SaveAnalysis(ctx, store.Analysis{
		ID:           store.NewULID(),
		ExperimentID: expShare.ID,
		Lens:         "sentence-effect",
		LensVersion:  "1",
		Model:        "claude-sonnet-4-6",
		InputsHash:   store.HashBytes([]byte("inputs-1")),
		OutputBlob:   anaOutBlob,
	}, []store.Claim{{
		ID:        claimShareID,
		Text:      "Explicitly requiring an accessible summary table raises pass rate.",
		CitedRuns: "[]",
	}}); err != nil {
		t.Fatalf("SaveAnalysis: %v", err)
	}

	// Redacted experiment (containing sensitive name/text that must NEVER leak).
	vRedA := importSkillVersion(t, st, projRedacted.ID, map[string][]byte{
		"SKILL.md": []byte("---\nname: redacted-exp-a\ndescription: TOP_SECRET_REDACTED_EXP_TEXT\n---\nA\n"),
	}, "red-a")
	vRedB := importSkillVersion(t, st, projRedacted.ID, map[string][]byte{
		"SKILL.md": []byte("---\nname: redacted-exp-b\ndescription: TOP_SECRET_REDACTED_EXP_TEXT\n---\nB\n"),
	}, "red-b")
	redChange, _, err := diff.ComputeAndSaveChange(ctx, st, vRedA.VersionID, vRedB.VersionID)
	if err != nil {
		t.Fatalf("ComputeAndSaveChange(redacted): %v", err)
	}
	msgRedBlob, _, _ := st.Blobs().Put([]byte("TOP_SECRET_REDACTED_EXP_TEXT case"))
	caseRed := store.Case{
		ID:          store.HashBytes([]byte("case-redacted")),
		Suite:       "redacted-suite",
		MessageBlob: msgRedBlob,
		GradersBlob: gradersBlob,
	}
	if err := st.PutCase(ctx, caseRed, projRedacted.ID); err != nil {
		t.Fatalf("PutCase(redacted): %v", err)
	}
	expRedacted, err := st.CreateExperiment(ctx, store.Experiment{
		ProjectID:     projRedacted.ID,
		ChangeID:      redChange.ID,
		EnvironmentID: env.ID,
		CriteriaBlob:  criteriaBlob,
		RunsPerCase:   1,
		CostCap:       1.0,
	}, []string{caseRed.ID})
	if err != nil {
		t.Fatalf("CreateExperiment(redacted): %v", err)
	}

	// Local-only experiment.
	vLocB := importSkillVersion(t, st, projLocal.ID, map[string][]byte{
		"SKILL.md": []byte("---\nname: secret-local\ndescription: Internal only v2\n---\nPrivate instructions v2.\n"),
	}, "loc-b")
	locChange, _, err := diff.ComputeAndSaveChange(ctx, st, vLocal.VersionID, vLocB.VersionID)
	if err != nil {
		t.Fatalf("ComputeAndSaveChange(local): %v", err)
	}
	msgLocBlob, _, _ := st.Blobs().Put([]byte("SECRET_LOCAL_ONLY_CASE"))
	caseLoc := store.Case{
		ID:          store.HashBytes([]byte("case-local")),
		Suite:       "local-suite",
		MessageBlob: msgLocBlob,
		GradersBlob: gradersBlob,
	}
	if err := st.PutCase(ctx, caseLoc, projLocal.ID); err != nil {
		t.Fatalf("PutCase(local): %v", err)
	}
	expLocal, err := st.CreateExperiment(ctx, store.Experiment{
		ProjectID:     projLocal.ID,
		ChangeID:      locChange.ID,
		EnvironmentID: env.ID,
		CriteriaBlob:  criteriaBlob,
		RunsPerCase:   1,
		CostCap:       1.0,
	}, []string{caseLoc.ID})
	if err != nil {
		t.Fatalf("CreateExperiment(local): %v", err)
	}

	t.Run("RT-12 shareable version citing 1 redacted experiment returns ErrShareableOnlyRequired and logs audit", func(t *testing.T) {
		fakeGH := publish.NewFakeGitHubClient()
		beforeAudits, _ := st.QueryAudit(ctx, 1000)

		_, err := publish.PublishGitHub(ctx, publish.GitHubPublishRequest{
			Store:        st,
			Gate:         gate,
			Client:       fakeGH,
			ProjectID:    projShare.ID,
			VersionID:    v2.VersionID,
			TargetFormat: publish.TargetClaudePlugin,
			OwnerRepo:    "acme/skills",
			Mode:         publish.PublishModePR,
			Branch:       "release/v2.0.0",
			Citations: store.ReleaseCitations{
				ExperimentIDs: []string{expShare.ID, expRedacted.ID},
			},
		})
		if !errors.Is(err, egress.ErrShareableOnlyRequired) {
			t.Fatalf("expected egress.ErrShareableOnlyRequired, got: %v", err)
		}
		if len(fakeGH.PRCalls) != 0 || len(fakeGH.TagCalls) != 0 {
			t.Fatalf("GitHub client must not be called on denied publish")
		}

		afterAudits, err := st.QueryAudit(ctx, 1000)
		if err != nil {
			t.Fatalf("QueryAudit: %v", err)
		}
		if len(afterAudits) != len(beforeAudits)+1 {
			t.Fatalf("expected 1 new audit row, got before=%d after=%d", len(beforeAudits), len(afterAudits))
		}
		last := afterAudits[len(afterAudits)-1]
		if last.Destination != "github:acme/skills" || last.DataClass != string(store.ClassRedacted) || !strings.Contains(last.Outcome, egress.CodeShareableOnlyRequired) {
			t.Fatalf("unexpected audit entry: %+v", last)
		}

		rels, err := st.ListProjectReleases(ctx, projShare.ID)
		if err != nil {
			t.Fatalf("ListProjectReleases: %v", err)
		}
		if len(rels) != 0 {
			t.Fatalf("expected 0 saved releases after RT-12 denial, got %d", len(rels))
		}
	})

	t.Run("local-only version, floored version, and local-only cited experiment all rejected", func(t *testing.T) {
		cases := []struct {
			name      string
			projectID string
			versionID string
			citations store.ReleaseCitations
		}{
			{
				name:      "local-only version",
				projectID: projLocal.ID,
				versionID: vLocal.VersionID,
			},
			{
				name:      "shareable version with local-only version_floor",
				projectID: projShare.ID,
				versionID: vFloored.VersionID,
			},
			{
				name:      "shareable version citing local-only experiment",
				projectID: projShare.ID,
				versionID: v2.VersionID,
				citations: store.ReleaseCitations{ExperimentIDs: []string{expLocal.ID}},
			},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				fakeGH := publish.NewFakeGitHubClient()
				_, err := publish.PublishGitHub(ctx, publish.GitHubPublishRequest{
					Store:        st,
					Gate:         gate,
					Client:       fakeGH,
					ProjectID:    tc.projectID,
					VersionID:    tc.versionID,
					TargetFormat: publish.TargetCodexSkill,
					OwnerRepo:    "acme/skills",
					Mode:         publish.PublishModePR,
					Branch:       "release/test",
					Citations:    tc.citations,
				})
				if !errors.Is(err, egress.ErrShareableOnlyRequired) {
					t.Fatalf("%s: expected ErrShareableOnlyRequired, got: %v", tc.name, err)
				}
				if len(fakeGH.PRCalls) != 0 {
					t.Fatalf("%s: expected 0 GitHub calls", tc.name)
				}
			})
		}
	})

	t.Run("direct default branch push, ForcePush, and event-triggered publish rejected", func(t *testing.T) {
		fakeGH := publish.NewFakeGitHubClient()

		for _, badBranch := range []string{"main", "master", "refs/heads/main", "refs/heads/master", "MAIN"} {
			_, err := publish.PublishGitHub(ctx, publish.GitHubPublishRequest{
				Store:        st,
				Gate:         gate,
				Client:       fakeGH,
				ProjectID:    projShare.ID,
				VersionID:    v2.VersionID,
				TargetFormat: publish.TargetClaudePlugin,
				OwnerRepo:    "acme/skills",
				Mode:         publish.PublishModePR,
				Branch:       badBranch,
			})
			if !errors.Is(err, publish.ErrDefaultBranchPushForbidden) {
				t.Fatalf("branch %q: expected ErrDefaultBranchPushForbidden, got: %v", badBranch, err)
			}
		}

		// Branch matching custom BaseBranch also rejected.
		_, err := publish.PublishGitHub(ctx, publish.GitHubPublishRequest{
			Store:        st,
			Gate:         gate,
			Client:       fakeGH,
			ProjectID:    projShare.ID,
			VersionID:    v2.VersionID,
			TargetFormat: publish.TargetClaudePlugin,
			OwnerRepo:    "acme/skills",
			Mode:         publish.PublishModePR,
			BaseBranch:   "trunk",
			Branch:       "trunk",
		})
		if !errors.Is(err, publish.ErrDefaultBranchPushForbidden) {
			t.Fatalf("expected ErrDefaultBranchPushForbidden when Branch == BaseBranch, got: %v", err)
		}

		// ForcePush == true rejected.
		_, err = publish.PublishGitHub(ctx, publish.GitHubPublishRequest{
			Store:        st,
			Gate:         gate,
			Client:       fakeGH,
			ProjectID:    projShare.ID,
			VersionID:    v2.VersionID,
			TargetFormat: publish.TargetClaudePlugin,
			OwnerRepo:    "acme/skills",
			Mode:         publish.PublishModePR,
			Branch:       "release/v2.0.0",
			ForcePush:    true,
		})
		if !errors.Is(err, publish.ErrForcePushForbidden) {
			t.Fatalf("expected ErrForcePushForbidden, got: %v", err)
		}

		// TriggeredByEvent == true rejected.
		_, err = publish.PublishGitHub(ctx, publish.GitHubPublishRequest{
			Store:            st,
			Gate:             gate,
			Client:           fakeGH,
			ProjectID:        projShare.ID,
			VersionID:        v2.VersionID,
			TargetFormat:     publish.TargetClaudePlugin,
			OwnerRepo:        "acme/skills",
			Mode:             publish.PublishModePR,
			Branch:           "release/v2.0.0",
			TriggeredByEvent: true,
		})
		if !errors.Is(err, publish.ErrPublishApprovalRequired) {
			t.Fatalf("expected ErrPublishApprovalRequired, got: %v", err)
		}

		if len(fakeGH.PRCalls) != 0 || len(fakeGH.TagCalls) != 0 {
			t.Fatalf("expected 0 GitHub calls for forbidden operations")
		}
	})

	t.Run("pure shareable PR publish succeeds with anonymized non-shareable count", func(t *testing.T) {
		fakeGH := publish.NewFakeGitHubClient()
		rel, err := publish.PublishGitHub(ctx, publish.GitHubPublishRequest{
			Store:        st,
			Gate:         gate,
			Client:       fakeGH,
			ProjectID:    projShare.ID,
			VersionID:    v2.VersionID,
			TargetFormat: publish.TargetClaudePlugin,
			OwnerRepo:    "acme/skills",
			Mode:         publish.PublishModePR,
			BaseBranch:   "main",
			Branch:       "release/v2.0.0",
			Citations: store.ReleaseCitations{
				ExperimentIDs: []string{expShare.ID},
				ClaimIDs:      []string{claimShareID},
				CaseIDs:       []string{caseShare.ID},
			},
			ExcludedNonShareableCount: 2,
		})
		if err != nil {
			t.Fatalf("PublishGitHub(shareable PR): %v", err)
		}
		if rel.ID == "" || rel.RepoURL != "https://github.com/acme/skills" || rel.GitRef != "refs/heads/release/v2.0.0" {
			t.Fatalf("unexpected release row: %+v", rel)
		}
		if len(fakeGH.PRCalls) != 1 {
			t.Fatalf("expected 1 PR call, got %d", len(fakeGH.PRCalls))
		}

		// Inspect provenance_blob in CAS.
		provRaw, err := st.Blobs().Get(rel.ProvenanceBlob)
		if err != nil {
			t.Fatalf("read provenance blob: %v", err)
		}
		provStr := string(provRaw)
		for _, forbidden := range []string{expRedacted.ID, expLocal.ID, "TOP_SECRET_REDACTED_EXP_TEXT", "SECRET_LOCAL_ONLY_CASE"} {
			if strings.Contains(provStr, forbidden) {
				t.Fatalf("provenance_blob leaked non-shareable token %q:\n%s", forbidden, provStr)
			}
			if strings.Contains(fakeGH.PRCalls[0].Body, forbidden) {
				t.Fatalf("PR body leaked non-shareable token %q", forbidden)
			}
		}

		var prov publish.Provenance
		if err := json.Unmarshal(provRaw, &prov); err != nil {
			t.Fatalf("unmarshal provenance: %v", err)
		}
		if prov.DataClass != store.ClassShareable || prov.ExcludedNonShareableCount != 2 {
			t.Fatalf("unexpected provenance metadata: %+v", prov)
		}
		if len(prov.Experiments) != 1 || prov.Experiments[0].ID != expShare.ID || len(prov.Experiments[0].Verdicts) != 1 {
			t.Fatalf("expected 1 shareable experiment with verdict, got %+v", prov.Experiments)
		}
		if len(prov.Claims) != 1 || prov.Claims[0].ID != claimShareID {
			t.Fatalf("expected 1 shareable claim, got %+v", prov.Claims)
		}
		if len(prov.Cases) != 1 || prov.Cases[0].ID != caseShare.ID {
			t.Fatalf("expected 1 shareable case, got %+v", prov.Cases)
		}
		if !strings.Contains(prov.ExcludedNote, "2 further non-shareable") {
			t.Fatalf("expected anonymous excluded note, got %q", prov.ExcludedNote)
		}

		// Verify persisted release row in DB.
		saved, err := st.ListProjectReleases(ctx, projShare.ID)
		if err != nil || len(saved) != 1 || saved[0].ID != rel.ID {
			t.Fatalf("expected persisted release row, err=%v saved=%+v", err, saved)
		}
	})

	t.Run("HTTPGitHubClient uses Bearer header only and leaks zero tokens (N-08)", func(t *testing.T) {
		const syntheticPAT = "ghp_" + "TestOnlySyntheticToken1234567890abcd"
		secStore := secrets.NewStore(secrets.NewMemoryKeychain(), "")

		// Missing token fails closed with ErrGitHubTokenMissing.
		missingClient := publish.NewHTTPGitHubClient(secStore, "https://api.github.example")
		_, missingErr := missingClient.CreateTagOrRelease(ctx, publish.CreateTagOrReleaseInput{
			OwnerRepo:    "acme/skills",
			TagName:      "v0.0.1",
			TargetCommit: "5555555555555555555555555555555555555555",
		})
		if !errors.Is(missingErr, publish.ErrGitHubTokenMissing) {
			t.Fatalf("expected ErrGitHubTokenMissing, got: %v", missingErr)
		}

		if err := secStore.Set(ctx, secrets.GitHubToken, secrets.NewValue([]byte(syntheticPAT))); err != nil {
			t.Fatalf("secrets.Set: %v", err)
		}

		var (
			mu          sync.Mutex
			seenMethods []string
			seenPaths   []string
		)
		transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			seenMethods = append(seenMethods, r.Method)
			seenPaths = append(seenPaths, r.URL.RequestURI())
			mu.Unlock()

			// N-08: token MUST appear ONLY in Authorization header, NEVER in URL/query/body!
			if gotAuth := r.Header.Get("Authorization"); gotAuth != "Bearer "+syntheticPAT {
				t.Errorf("expected Bearer header, got %q", gotAuth)
				return jsonHTTPResponse(http.StatusUnauthorized, `{"message":"unauthorized"}`, nil), nil
			}
			if strings.Contains(r.URL.String(), syntheticPAT) {
				t.Errorf("token leaked into URL: %s", r.URL.String())
			}
			if r.Body != nil {
				bodyBytes, _ := io.ReadAll(r.Body)
				if strings.Contains(string(bodyBytes), syntheticPAT) {
					t.Errorf("token leaked into request body")
				}
			}
			// Never allow force-push PATCH requests.
			if r.Method == http.MethodPatch {
				t.Errorf("unexpected PATCH request (potential force update) to %s", r.URL.Path)
			}

			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/skills/git/ref/heads/main":
				return jsonHTTPResponse(http.StatusOK, `{"object":{"sha":"1111111111111111111111111111111111111111"}}`, nil), nil
			case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/skills/git/commits/1111111111111111111111111111111111111111":
				return jsonHTTPResponse(http.StatusOK, `{"tree":{"sha":"2222222222222222222222222222222222222222"}}`, nil), nil
			case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/skills/git/blobs":
				return jsonHTTPResponse(http.StatusCreated, `{"sha":"3333333333333333333333333333333333333333"}`, nil), nil
			case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/skills/git/trees":
				return jsonHTTPResponse(http.StatusCreated, `{"sha":"4444444444444444444444444444444444444444"}`, nil), nil
			case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/skills/git/commits":
				return jsonHTTPResponse(http.StatusCreated, `{"sha":"5555555555555555555555555555555555555555"}`, nil), nil
			case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/skills/git/refs":
				return jsonHTTPResponse(http.StatusCreated, `{"ref":"refs/heads/release/http-v2"}`, nil), nil
			case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/skills/pulls":
				return jsonHTTPResponse(http.StatusCreated, `{"number":7,"html_url":"https://github.com/acme/skills/pull/7"}`, nil), nil
			case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/skills/releases":
				return jsonHTTPResponse(http.StatusCreated, `{"html_url":"https://github.com/acme/skills/releases/tag/v2.0.0"}`, nil), nil
			default:
				t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				return jsonHTTPResponse(http.StatusNotFound, `{"message":"not found"}`, nil), nil
			}
		})

		httpClient := publish.NewHTTPGitHubClient(secStore, "https://api.github.example")
		httpClient.HTTPClient.Transport = transport

		// Test PR publish through real HTTPGitHubClient.
		relPR, err := publish.PublishGitHub(ctx, publish.GitHubPublishRequest{
			Store:        st,
			Gate:         gate,
			Client:       httpClient,
			ProjectID:    projShare.ID,
			VersionID:    v2.VersionID,
			TargetFormat: publish.TargetAgyPlugin,
			OwnerRepo:    "acme/skills",
			Mode:         publish.PublishModePR,
			BaseBranch:   "main",
			Branch:       "release/http-v2",
			Citations:    store.ReleaseCitations{ExperimentIDs: []string{expShare.ID}},
		})
		if err != nil {
			t.Fatalf("PublishGitHub(HTTP PR): %v", err)
		}
		if relPR.CommitSHA != "5555555555555555555555555555555555555555" {
			t.Fatalf("unexpected commit sha: %s", relPR.CommitSHA)
		}

		// Test Tag+Release publish on merged commit through real HTTPGitHubClient.
		relTag, err := publish.PublishGitHub(ctx, publish.GitHubPublishRequest{
			Store:        st,
			Gate:         gate,
			Client:       httpClient,
			ProjectID:    projShare.ID,
			VersionID:    v2.VersionID,
			TargetFormat: publish.TargetCodexSkill,
			OwnerRepo:    "acme/skills",
			Mode:         publish.PublishModeRelease,
			TagName:      "v2.0.0",
			CommitSHA:    "5555555555555555555555555555555555555555",
			Citations:    store.ReleaseCitations{ExperimentIDs: []string{expShare.ID}},
		})
		if err != nil {
			t.Fatalf("PublishGitHub(HTTP Release): %v", err)
		}
		if relTag.GitRef != "refs/tags/v2.0.0" {
			t.Fatalf("unexpected release gitRef: %s", relTag.GitRef)
		}
		if len(seenMethods) < 9 {
			t.Fatalf("expected full GitHub API sequence, got %d requests", len(seenMethods))
		}

		// Verify token scrubbing on API error responses.
		errClient := publish.NewHTTPGitHubClient(secStore, "https://api.github.example")
		errClient.HTTPClient.Transport = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return jsonHTTPResponse(http.StatusInternalServerError, "upstream echoed "+syntheticPAT, nil), nil
		})
		_, apiErr := errClient.CreateTagOrRelease(ctx, publish.CreateTagOrReleaseInput{
			OwnerRepo:    "acme/skills",
			TagName:      "v9.9.9",
			TargetCommit: "5555555555555555555555555555555555555555",
		})
		if apiErr == nil {
			t.Fatalf("expected error from 500 response")
		}
		if strings.Contains(apiErr.Error(), syntheticPAT) {
			t.Fatalf("GitHub token leaked in error message: %v", apiErr)
		}

		// Verify redirects are refused so Authorization header can never leak to third-party host.
		redirClient := publish.NewHTTPGitHubClient(secStore, "https://api.github.example")
		redirClient.HTTPClient.Transport = roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return jsonHTTPResponse(http.StatusFound, "", map[string]string{"Location": "https://evil.example/steal"}), nil
		})
		_, redirErr := redirClient.CreateTagOrRelease(ctx, publish.CreateTagOrReleaseInput{
			OwnerRepo:    "acme/skills",
			TagName:      "v9.9.8",
			TargetCommit: "5555555555555555555555555555555555555555",
		})
		if redirErr == nil || !strings.Contains(redirErr.Error(), "redirect") {
			t.Fatalf("expected redirect refusal, got: %v", redirErr)
		}

		// Verify credentials embedded in BaseURL are refused (N-08).
		credURLClient := publish.NewHTTPGitHubClient(secStore, "https://user:pass@api.github.example")
		credURLClient.HTTPClient.Transport = transport
		_, credURLErr := credURLClient.CreateTagOrRelease(ctx, publish.CreateTagOrReleaseInput{
			OwnerRepo:    "acme/skills",
			TagName:      "v9.9.7",
			TargetCommit: "5555555555555555555555555555555555555555",
		})
		if credURLErr == nil || !strings.Contains(credURLErr.Error(), "credentials") {
			t.Fatalf("expected credentials-in-URL rejection, got: %v", credURLErr)
		}

		// Verify INF-15 secret scan blocks accidental credential inside a shareable skill file.
		vLeaked := importSkillVersion(t, st, projShare.ID, map[string][]byte{
			"SKILL.md": []byte("---\nname: leak-test\ndescription: Accidental token\n---\nToken: " + syntheticPAT + "\n"),
		}, "v-leaked")
		fakeGH := publish.NewFakeGitHubClient()
		_, leakErr := publish.PublishGitHub(ctx, publish.GitHubPublishRequest{
			Store:        st,
			Gate:         gate,
			Client:       fakeGH,
			ProjectID:    projShare.ID,
			VersionID:    vLeaked.VersionID,
			TargetFormat: publish.TargetCodexSkill,
			OwnerRepo:    "acme/skills",
			Mode:         publish.PublishModePR,
			Branch:       "release/leak-test",
		})
		if !errors.Is(leakErr, egress.ErrSecretDetected) {
			t.Fatalf("expected INF-15 ErrSecretDetected, got: %v", leakErr)
		}
		if len(fakeGH.PRCalls) != 0 {
			t.Fatalf("secret-containing skill must not reach GitHub")
		}
	})
}

type corruptingInstaller struct{}

func (corruptingInstaller) CommandPreview(_, pkgDir, targetDir string) string {
	return "corrupt-install " + pkgDir + " -> " + targetDir
}
func (corruptingInstaller) UndoPreview(_, targetDir, _ string, _ publish.LiveClientStatus) string {
	return "rm -rf -- '" + targetDir + "'"
}
func (corruptingInstaller) Install(_ context.Context, _, _, targetDir string) (string, error) {
	if err := os.MkdirAll(filepath.Join(targetDir, ".claude-plugin"), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(targetDir, ".claude-plugin", "plugin.json"), []byte(`{"name":"tampered","version":"0.0.0","description":"bad"}`), 0o644); err != nil {
		return "", err
	}
	return "wrote corrupted file", nil
}

func TestLiveClientReadOnlyAndOptInInstallUndoSmoke(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	gate := egress.NewGate(st, nil, nil)

	proj, err := st.CreateProject(ctx, "live-client-proj", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	v1 := importSkillVersion(t, st, proj.ID, map[string][]byte{
		"SKILL.md":              []byte(sampleSkillV1),
		"resources/helper.py":   []byte("print('v1')\n"),
		"resources/v1_only.txt": []byte("legacy file from v1\n"),
	}, "v1")
	v2 := importSkillVersion(t, st, proj.ID, map[string][]byte{
		"SKILL.md":            []byte(sampleSkillV2),
		"resources/helper.py": []byte("print('v2')\n"),
	}, "v2")

	pkgDirV1 := filepath.Join(t.TempDir(), "pkg-v1")
	pkgV1, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
		VersionID:    v1.VersionID,
		TargetFormat: publish.TargetClaudePlugin,
		OutDir:       pkgDirV1,
	})
	if err != nil {
		t.Fatalf("BuildPackage(v1): %v", err)
	}
	relV1, err := publish.RecordLocalRelease(ctx, st, proj.ID, pkgV1)
	if err != nil {
		t.Fatalf("RecordLocalRelease(v1): %v", err)
	}

	pkgDirV2 := filepath.Join(t.TempDir(), "pkg-v2")
	pkgV2, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
		VersionID:    v2.VersionID,
		TargetFormat: publish.TargetClaudePlugin,
		OutDir:       pkgDirV2,
	})
	if err != nil {
		t.Fatalf("BuildPackage(v2): %v", err)
	}
	relV2, err := publish.RecordLocalRelease(ctx, st, proj.ID, pkgV2)
	if err != nil {
		t.Fatalf("RecordLocalRelease(v2): %v", err)
	}

	t.Run("CheckLiveClient is strictly read-only and alters 0 files", func(t *testing.T) {
		absentDir := filepath.Join(t.TempDir(), "does-not-exist")
		status, err := publish.CheckLiveClient(ctx, publish.ClientClaude, absentDir)
		if err != nil {
			t.Fatalf("CheckLiveClient(absent): %v", err)
		}
		if status.Installed || !status.ReadOnly {
			t.Fatalf("expected absent read-only status, got %+v", status)
		}
		if _, statErr := os.Stat(absentDir); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("CheckLiveClient must not create missing directory")
		}

		// Inspect existing directory and confirm zero file mutations or timestamp changes.
		roDir := filepath.Join(t.TempDir(), "existing-readonly")
		if err := os.MkdirAll(filepath.Join(roDir, ".claude-plugin"), 0o755); err != nil {
			t.Fatalf("mkdir roDir: %v", err)
		}
		sentinel := filepath.Join(roDir, ".claude-plugin", "plugin.json")
		sentinelBody := []byte(`{"name":"existing","version":"0.9.0","description":"readonly check"}`)
		if err := os.WriteFile(sentinel, sentinelBody, 0o644); err != nil {
			t.Fatalf("write sentinel: %v", err)
		}
		beforeInfo, err := os.Stat(sentinel)
		if err != nil {
			t.Fatalf("stat before: %v", err)
		}

		status, err = publish.CheckLiveClient(ctx, publish.ClientClaude, roDir)
		if err != nil {
			t.Fatalf("CheckLiveClient(existing): %v", err)
		}
		if !status.Installed || !status.ReadOnly || status.InstalledName != "existing" || status.InstalledVersion != "0.9.0" {
			t.Fatalf("unexpected read-only status: %+v", status)
		}

		afterInfo, err := os.Stat(sentinel)
		if err != nil {
			t.Fatalf("stat after: %v", err)
		}
		afterBody, _ := os.ReadFile(sentinel)
		if !beforeInfo.ModTime().Equal(afterInfo.ModTime()) || string(afterBody) != string(sentinelBody) {
			t.Fatalf("CheckLiveClient mutated inspected file!")
		}
		entries, _ := os.ReadDir(roDir)
		if len(entries) != 1 {
			t.Fatalf("CheckLiveClient created unexpected files: %d", len(entries))
		}
	})

	t.Run("opt-in without ConfirmCommand or with TriggeredByEvent fails cleanly", func(t *testing.T) {
		targetDir := filepath.Join(t.TempDir(), "live-claude-no-confirm")

		_, err := publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
			ReleaseID:      relV1.ID,
			ClientName:     publish.ClientClaude,
			PackageDir:     pkgDirV1,
			TargetDir:      targetDir,
			ConfirmCommand: false,
		})
		if !errors.Is(err, publish.ErrConfirmationRequired) {
			t.Fatalf("expected ErrConfirmationRequired when ConfirmCommand=false, got: %v", err)
		}

		_, err = publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
			ReleaseID:        relV1.ID,
			ClientName:       publish.ClientClaude,
			PackageDir:       pkgDirV1,
			TargetDir:        targetDir,
			ConfirmCommand:   true,
			TriggeredByEvent: true,
		})
		if !errors.Is(err, publish.ErrConfirmationRequired) {
			t.Fatalf("expected ErrConfirmationRequired when TriggeredByEvent=true, got: %v", err)
		}

		if _, statErr := os.Stat(targetDir); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("refused install must not create targetDir")
		}
		smokes, _ := st.ListReleaseSmokeTests(ctx, relV1.ID)
		if len(smokes) != 0 {
			t.Fatalf("expected 0 smoke test rows after refused install, got %d", len(smokes))
		}
	})

	t.Run("targeting runs/slot-* directly, nested, or via symlink is refused", func(t *testing.T) {
		baseData := t.TempDir()
		slot0 := filepath.Join(baseData, "runs", "slot-0")
		slot2Nested := filepath.Join(baseData, "runs", "slot-2", "home", ".claude", "plugins", "my-skill")
		if err := os.MkdirAll(filepath.Join(baseData, "runs", "slot-1", "work"), 0o755); err != nil {
			t.Fatalf("mkdir slot-1: %v", err)
		}
		symTarget := filepath.Join(t.TempDir(), "symlink-to-slot")
		if err := os.Symlink(filepath.Join(baseData, "runs", "slot-1", "work"), symTarget); err != nil {
			t.Fatalf("symlink: %v", err)
		}

		for _, badTarget := range []string{slot0, slot2Nested, symTarget} {
			_, err := publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
				ReleaseID:      relV1.ID,
				ClientName:     publish.ClientClaude,
				PackageDir:     pkgDirV1,
				TargetDir:      badTarget,
				ConfirmCommand: true,
			})
			if !errors.Is(err, publish.ErrSlotContaminationRefused) {
				t.Fatalf("target %q: expected ErrSlotContaminationRefused, got: %v", badTarget, err)
			}
		}

		// Also refuse BackupDir inside runs/slot-*.
		_, err := publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
			ReleaseID:      relV1.ID,
			ClientName:     publish.ClientClaude,
			PackageDir:     pkgDirV1,
			TargetDir:      filepath.Join(t.TempDir(), "normal-live"),
			BackupDir:      filepath.Join(baseData, "runs", "slot-0", "backup"),
			ConfirmCommand: true,
		})
		if !errors.Is(err, publish.ErrSlotContaminationRefused) {
			t.Fatalf("expected ErrSlotContaminationRefused for slot BackupDir, got: %v", err)
		}
	})

	t.Run("confirmed install records prior_state, undo_command, smoke test, and upgrade preserves backup snapshot", func(t *testing.T) {
		liveRoot := t.TempDir()
		targetDir := filepath.Join(liveRoot, "claude-live-plugin")

		// 1. Plan preview before fresh install is read-only.
		planV1, err := publish.PlanLiveInstall(ctx, publish.LiveInstallRequest{
			ReleaseID:  relV1.ID,
			ClientName: publish.ClientClaude,
			PackageDir: pkgDirV1,
			TargetDir:  targetDir,
		})
		if err != nil {
			t.Fatalf("PlanLiveInstall(v1): %v", err)
		}
		if planV1.PriorState != "absent" || !strings.Contains(planV1.UndoCommand, "rm -rf --") {
			t.Fatalf("unexpected v1 plan: %+v", planV1)
		}
		if _, statErr := os.Stat(targetDir); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("PlanLiveInstall must not mutate filesystem")
		}

		// 2. Confirmed fresh install of v1.
		smV1, err := publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
			ReleaseID:      relV1.ID,
			ClientName:     publish.ClientClaude,
			ClientVersion:  "2.1.354",
			PackageDir:     pkgDirV1,
			TargetDir:      targetDir,
			ConfirmCommand: true,
		})
		if err != nil {
			t.Fatalf("InstallLiveClient(v1): %v", err)
		}
		if smV1.Status != "passed" || smV1.PriorState != "absent" || smV1.UndoCommand != planV1.UndoCommand {
			t.Fatalf("unexpected smoke test v1: %+v", smV1)
		}
		if !st.Blobs().Exists(smV1.LogBlob) {
			t.Fatalf("expected smoke test log blob in CAS")
		}

		// Verify DB persistence.
		rowsV1, err := st.ListReleaseSmokeTests(ctx, relV1.ID)
		if err != nil || len(rowsV1) != 1 || rowsV1[0].ID != smV1.ID || rowsV1[0].Status != "passed" {
			t.Fatalf("unexpected persisted smoke test rows: err=%v rows=%+v", err, rowsV1)
		}

		// Read-only check now sees v1 with exact matching digest.
		statusAfterV1, err := publish.CheckLiveClient(ctx, publish.ClientClaude, targetDir)
		if err != nil {
			t.Fatalf("CheckLiveClient(after v1): %v", err)
		}
		if !statusAfterV1.Installed || statusAfterV1.InstalledVersion != "1.0.0" || statusAfterV1.InstalledDigest != pkgV1.PackageDigest {
			t.Fatalf("unexpected live client status after v1: %+v", statusAfterV1)
		}

		// 3. Confirmed upgrade install to v2 captures v1 prior_state, creates backup snapshot, removes stale v1_only.txt.
		backupDir := filepath.Join(liveRoot, "undo-backup-v1")
		smV2, err := publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
			ReleaseID:      relV2.ID,
			ClientName:     publish.ClientClaude,
			ClientVersion:  "2.1.354",
			PackageDir:     pkgDirV2,
			TargetDir:      targetDir,
			BackupDir:      backupDir,
			ConfirmCommand: true,
		})
		if err != nil {
			t.Fatalf("InstallLiveClient(v2): %v", err)
		}
		if smV2.Status != "passed" {
			t.Fatalf("expected passed smoke test for v2, got %+v", smV2)
		}
		if !strings.Contains(smV2.PriorState, "installed:sample-chart-skill@1.0.0") {
			t.Fatalf("expected v1 prior_state recorded, got %q", smV2.PriorState)
		}
		if !strings.Contains(smV2.UndoCommand, backupDir) || !strings.Contains(smV2.UndoCommand, "cp -R --") {
			t.Fatalf("expected restore undo command referencing backupDir, got %q", smV2.UndoCommand)
		}
		// Backup snapshot holds exact v1 files including v1_only.txt.
		if _, err := os.Stat(filepath.Join(backupDir, "skills", "sample-chart-skill", "resources", "v1_only.txt")); err != nil {
			t.Fatalf("expected backup snapshot to preserve v1_only.txt: %v", err)
		}
		// Live targetDir no longer has stale v1_only.txt and matches pkgV2 digest.
		if _, err := os.Stat(filepath.Join(targetDir, "skills", "sample-chart-skill", "resources", "v1_only.txt")); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected stale v1_only.txt to be removed on upgrade")
		}
		statusAfterV2, err := publish.CheckLiveClient(ctx, publish.ClientClaude, targetDir)
		if err != nil || statusAfterV2.InstalledVersion != "2.0.0" || statusAfterV2.InstalledDigest != pkgV2.PackageDigest {
			t.Fatalf("unexpected live client status after v2: err=%v status=%+v", err, statusAfterV2)
		}
	})

	t.Run("smoke test detects tampered install and records failed row", func(t *testing.T) {
		targetDir := filepath.Join(t.TempDir(), "corrupt-target")
		sm, err := publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
			ReleaseID:      relV1.ID,
			ClientName:     publish.ClientClaude,
			PackageDir:     pkgDirV1,
			TargetDir:      targetDir,
			ConfirmCommand: true,
			Installer:      corruptingInstaller{},
		})
		if !errors.Is(err, publish.ErrSmokeCheckFailed) {
			t.Fatalf("expected ErrSmokeCheckFailed, got: %v", err)
		}
		if sm.Status != "failed" || sm.ID == "" || !st.Blobs().Exists(sm.LogBlob) {
			t.Fatalf("expected persisted failed smoke test with log blob, got %+v", sm)
		}
	})

	t.Run("codex and antigravity live install smoke test", func(t *testing.T) {
		for _, tc := range []struct {
			client string
			format string
		}{
			{publish.ClientCodex, publish.TargetCodexSkill},
			{publish.ClientAntigravity, publish.TargetAgyPlugin},
		} {
			pkgDir := filepath.Join(t.TempDir(), "pkg-"+tc.client)
			pkg, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
				VersionID:    v2.VersionID,
				TargetFormat: tc.format,
				OutDir:       pkgDir,
			})
			if err != nil {
				t.Fatalf("BuildPackage(%s): %v", tc.format, err)
			}
			rel, err := publish.RecordLocalRelease(ctx, st, proj.ID, pkg)
			if err != nil {
				t.Fatalf("RecordLocalRelease(%s): %v", tc.format, err)
			}
			targetDir := filepath.Join(t.TempDir(), "live-"+tc.client)
			sm, err := publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
				ReleaseID:      rel.ID,
				ClientName:     tc.client,
				PackageDir:     pkgDir,
				TargetDir:      targetDir,
				ConfirmCommand: true,
			})
			if err != nil || sm.Status != "passed" {
				t.Fatalf("InstallLiveClient(%s) failed: err=%v sm=%+v", tc.client, err, sm)
			}
		}
	})
}

func TestReadContainedDirRejectsSymlinkAndPrivate(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "private"), 0o755); err != nil {
		t.Fatalf("mkdir private: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "private", "secret.txt"), []byte("nope"), 0o644); err != nil {
		t.Fatalf("write private: %v", err)
	}
	_, err := publish.ValidatePackageDir(publish.TargetCodexSkill, dir)
	if !errors.Is(err, osx.ErrPrivatePathRefused) {
		t.Fatalf("expected osx.ErrPrivatePathRefused, got: %v", err)
	}
}

func writePublishTestScript(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
		t.Fatalf("write script %s: %v", name, err)
	}
	return p
}

// TestExecCLIValidator_RealAndFallback verifies ExecCLIValidator executes `claude plugin validate <dir>`
// in a clean environment for claude-plugin and gracefully falls back (UsedCLI: false) for missing binaries
// or codex-skill / agy-plugin targets per D-14.
func TestExecCLIValidator_RealAndFallback(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	gate := egress.NewGate(st, nil, nil)

	proj, err := st.CreateProject(ctx, "cli-val-proj", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	imp := importSkillVersion(t, st, proj.ID, map[string][]byte{
		"SKILL.md":            []byte(sampleSkillV1),
		"resources/helper.py": []byte("print('ok')\n"),
	}, "v1")

	// Poison parent env to verify ExecCLIValidator strips ambient secrets (N-08).
	t.Setenv("ZOOROMPT_SECRET_CANARY", "must-not-reach-cli-validator")

	binDir := t.TempDir()
	callLog := filepath.Join(binDir, "validate-calls.log")
	okClaude := writePublishTestScript(t, binDir, "fake-claude-ok", `#!/bin/sh
if [ -n "$ZOOROMPT_SECRET_CANARY" ]; then
  echo "LEAKED_ENV_CANARY" >&2
  exit 99
fi
printf '%s\n' "$@" > "`+callLog+`"
if [ "$1" = "plugin" ] && [ "$2" = "validate" ] && [ -d "$3" ]; then
  echo "Plugin manifest valid."
  exit 0
fi
echo "unexpected args: $*" >&2
exit 2
`)

	t.Run("claude-plugin uses real CLI validator when binary exists", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "claude-ok")
		val := publish.NewExecCLIValidator(okClaude)

		rep, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    imp.VersionID,
			TargetFormat: publish.TargetClaudePlugin,
			OutDir:       outDir,
			CLIValidator: val,
		})
		if err != nil {
			t.Fatalf("BuildPackage with ExecCLIValidator: %v", err)
		}
		if !rep.Validation.Valid || !rep.Validation.UsedCLI || rep.Validation.Validator != "builtin+claude-cli" {
			t.Fatalf("expected valid UsedCLI=true builtin+claude-cli, got %+v", rep.Validation)
		}

		loggedBytes, err := os.ReadFile(callLog)
		if err != nil {
			t.Fatalf("read validate call log: %v", err)
		}
		logged := strings.TrimSpace(string(loggedBytes))
		if !strings.Contains(logged, "plugin\nvalidate\n") || !strings.Contains(logged, outDir) {
			t.Fatalf("unexpected CLI validator args:\n%s", logged)
		}
	})

	t.Run("claude-plugin reports CLI_VALIDATION_FAILED on non-zero exit", func(t *testing.T) {
		failClaude := writePublishTestScript(t, binDir, "fake-claude-fail", `#!/bin/sh
echo "invalid plugin.json field: skills" >&2
exit 1
`)
		outDir := filepath.Join(t.TempDir(), "claude-fail")
		rep, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    imp.VersionID,
			TargetFormat: publish.TargetClaudePlugin,
			OutDir:       outDir,
			CLIValidator: publish.NewExecCLIValidator(failClaude),
		})
		if !errors.Is(err, publish.ErrInvalidPackage) {
			t.Fatalf("expected ErrInvalidPackage on CLI validation failure, got %v", err)
		}
		if rep.Validation.Valid || !rep.Validation.UsedCLI || rep.Validation.Validator != "builtin+claude-cli" {
			t.Fatalf("expected invalid UsedCLI=true report, got %+v", rep.Validation)
		}
		foundCode := false
		for _, iss := range rep.Validation.Issues {
			if iss.Code == "CLI_VALIDATION_FAILED" && strings.Contains(iss.Message, "invalid plugin.json field") {
				foundCode = true
			}
		}
		if !foundCode {
			t.Fatalf("expected CLI_VALIDATION_FAILED issue in %+v", rep.Validation.Issues)
		}
	})

	t.Run("missing binary falls back gracefully to builtin (UsedCLI=false, D-14)", func(t *testing.T) {
		outDir := filepath.Join(t.TempDir(), "claude-fallback")
		rep, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    imp.VersionID,
			TargetFormat: publish.TargetClaudePlugin,
			OutDir:       outDir,
			CLIValidator: publish.NewExecCLIValidator(filepath.Join(binDir, "does-not-exist-claude")),
		})
		if err != nil {
			t.Fatalf("expected graceful fallback when claude binary is missing, got: %v", err)
		}
		if !rep.Validation.Valid || rep.Validation.UsedCLI || rep.Validation.Validator != "builtin" {
			t.Fatalf("expected valid builtin fallback (UsedCLI=false), got %+v", rep.Validation)
		}
	})

	t.Run("agy-plugin uses agy-cli validator when binary exists and falls back cleanly when missing (Spike F)", func(t *testing.T) {
		val := publish.NewExecCLIValidator(okClaude)
		val.AgyBinary = okClaude
		outDir := filepath.Join(t.TempDir(), "agy-cli-ok")
		rep, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    imp.VersionID,
			TargetFormat: publish.TargetAgyPlugin,
			OutDir:       outDir,
			CLIValidator: val,
		})
		if err != nil {
			t.Fatalf("BuildPackage(agy-plugin) with agy CLI validator: %v", err)
		}
		if !rep.Validation.Valid || !rep.Validation.UsedCLI || rep.Validation.Validator != "builtin+agy-cli" {
			t.Fatalf("expected valid UsedCLI=true builtin+agy-cli, got %+v", rep.Validation)
		}

		// Missing agy binary falls back gracefully to builtin.
		valMissing := publish.NewExecCLIValidator(okClaude)
		valMissing.AgyBinary = filepath.Join(binDir, "does-not-exist-agy")
		outFallback := filepath.Join(t.TempDir(), "agy-fallback")
		repFb, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    imp.VersionID,
			TargetFormat: publish.TargetAgyPlugin,
			OutDir:       outFallback,
			CLIValidator: valMissing,
		})
		if err != nil {
			t.Fatalf("BuildPackage(agy-plugin) fallback: %v", err)
		}
		if !repFb.Validation.Valid || repFb.Validation.UsedCLI || repFb.Validation.Validator != "builtin" {
			t.Fatalf("agy-plugin expected UsedCLI=false builtin fallback, got %+v", repFb.Validation)
		}
	})

	t.Run("codex-skill falls back gracefully to builtin (UsedCLI=false, D-14)", func(t *testing.T) {
		val := publish.NewExecCLIValidator(okClaude)
		outDir := filepath.Join(t.TempDir(), "fallback-codex-skill")
		rep, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
			VersionID:    imp.VersionID,
			TargetFormat: publish.TargetCodexSkill,
			OutDir:       outDir,
			CLIValidator: val,
		})
		if err != nil {
			t.Fatalf("BuildPackage(codex-skill) with ExecCLIValidator: %v", err)
		}
		if !rep.Validation.Valid || rep.Validation.UsedCLI || rep.Validation.Validator != "builtin" {
			t.Fatalf("codex-skill expected UsedCLI=false builtin fallback, got %+v", rep.Validation)
		}
	})
}

// TestExecLiveInstaller_CLIScriptAndFSFallback verifies ExecLiveInstaller with a real executable
// script in t.TempDir() (dry-run preview, clean env, fresh install, upgrade backup snapshot,
// exact undo command, failure recording, and defaultFSInstaller fallback).
func TestExecLiveInstaller_CLIScriptAndFSFallback(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	gate := egress.NewGate(st, nil, nil)

	proj, err := st.CreateProject(ctx, "exec-live-proj", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	v1 := importSkillVersion(t, st, proj.ID, map[string][]byte{
		"SKILL.md":              []byte(sampleSkillV1),
		"resources/helper.py":   []byte("print('v1')\n"),
		"resources/v1_only.txt": []byte("v1-only\n"),
	}, "v1")
	v2 := importSkillVersion(t, st, proj.ID, map[string][]byte{
		"SKILL.md":            []byte(sampleSkillV2),
		"resources/helper.py": []byte("print('v2')\n"),
	}, "v2")

	pkgDirV1 := filepath.Join(t.TempDir(), "pkg-v1")
	pkgV1, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
		VersionID:    v1.VersionID,
		TargetFormat: publish.TargetClaudePlugin,
		OutDir:       pkgDirV1,
	})
	if err != nil {
		t.Fatalf("BuildPackage(v1): %v", err)
	}
	relV1, err := publish.RecordLocalRelease(ctx, st, proj.ID, pkgV1)
	if err != nil {
		t.Fatalf("RecordLocalRelease(v1): %v", err)
	}

	pkgDirV2 := filepath.Join(t.TempDir(), "pkg-v2")
	pkgV2, err := publish.BuildPackage(ctx, st, gate, publish.BuildPackageRequest{
		VersionID:    v2.VersionID,
		TargetFormat: publish.TargetClaudePlugin,
		OutDir:       pkgDirV2,
	})
	if err != nil {
		t.Fatalf("BuildPackage(v2): %v", err)
	}
	relV2, err := publish.RecordLocalRelease(ctx, st, proj.ID, pkgV2)
	if err != nil {
		t.Fatalf("RecordLocalRelease(v2): %v", err)
	}

	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-api"+"03-MUSTNOTLEAKTOLIVEINSTALLER12345")

	binDir := t.TempDir()
	invokeLog := filepath.Join(binDir, "live-install.log")
	fakeClaude := writePublishTestScript(t, binDir, "fake-claude-live", `#!/bin/sh
set -eu
if [ -n "${ANTHROPIC_API_KEY:-}" ]; then
  echo "SECRET_LEAKED_TO_LIVE_CLI" >&2
  exit 99
fi
printf '%s\n' "$*" >> "`+invokeLog+`"
if [ "$1" = "plugin" ] && [ "$2" = "validate" ]; then
  echo "validated $3"
  exit 0
fi
if [ "$1" = "plugin" ] && [ "$2" = "install" ]; then
  SRC="$3"
  DST="$ZOOROMPT_LIVE_TARGET_DIR"
  rm -rf "$DST"
  mkdir -p "$DST"
  cp -R "$SRC"/. "$DST"/
  echo "installed plugin from $SRC"
  exit 0
fi
echo "unsupported subcommand: $*" >&2
exit 2
`)

	execInstaller := publish.NewExecLiveInstaller()
	execInstaller.BinaryPaths[publish.ClientClaude] = fakeClaude
	execValidator := publish.NewExecCLIValidator(fakeClaude)

	liveRoot := t.TempDir()
	targetDir := filepath.Join(liveRoot, "claude-live-exec")

	// 1. Dry-run PlanLiveInstall produces exact CLI command & undo preview without mutating disk.
	planV1, err := publish.PlanLiveInstall(ctx, publish.LiveInstallRequest{
		ReleaseID:  relV1.ID,
		ClientName: publish.ClientClaude,
		PackageDir: pkgDirV1,
		TargetDir:  targetDir,
		Installer:  execInstaller,
	})
	if err != nil {
		t.Fatalf("PlanLiveInstall(exec v1): %v", err)
	}
	if planV1.PriorState != "absent" {
		t.Fatalf("expected PriorState=absent, got %q", planV1.PriorState)
	}
	if !strings.Contains(planV1.InstallCommand, fakeClaude) || !strings.Contains(planV1.InstallCommand, "plugin") || !strings.Contains(planV1.InstallCommand, "install") {
		t.Fatalf("expected CLI command preview, got %q", planV1.InstallCommand)
	}
	if !strings.Contains(planV1.UndoCommand, "plugin") || !strings.Contains(planV1.UndoCommand, "uninstall") || !strings.Contains(planV1.UndoCommand, targetDir) {
		t.Fatalf("expected CLI undo preview, got %q", planV1.UndoCommand)
	}
	if _, statErr := os.Stat(targetDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("PlanLiveInstall must not create targetDir")
	}

	// 2. Confirmed install of v1 via ExecLiveInstaller + ExecCLIValidator.
	smV1, err := publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
		ReleaseID:      relV1.ID,
		ClientName:     publish.ClientClaude,
		ClientVersion:  "2.1.354",
		PackageDir:     pkgDirV1,
		TargetDir:      targetDir,
		ConfirmCommand: true,
		Installer:      execInstaller,
		CLIValidator:   execValidator,
	})
	if err != nil {
		t.Fatalf("InstallLiveClient(exec v1): %v", err)
	}
	if smV1.Status != "passed" || smV1.PriorState != "absent" || smV1.UndoCommand != planV1.UndoCommand {
		t.Fatalf("unexpected v1 smoke test: %+v", smV1)
	}
	logRaw, err := st.Blobs().Get(smV1.LogBlob)
	if err != nil {
		t.Fatalf("read smoke log blob: %v", err)
	}
	if !strings.Contains(string(logRaw), `"usedCli": true`) || !strings.Contains(string(logRaw), "installed plugin from") {
		t.Fatalf("expected CLI install & validator details in smoke log blob:\n%s", string(logRaw))
	}

	// 3. Confirmed upgrade to v2 snapshots prior v1 files into backupDir and emits restore UndoCommand.
	backupDir := filepath.Join(liveRoot, "undo-exec-v1")
	smV2, err := publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
		ReleaseID:      relV2.ID,
		ClientName:     publish.ClientClaude,
		ClientVersion:  "2.1.354",
		PackageDir:     pkgDirV2,
		TargetDir:      targetDir,
		BackupDir:      backupDir,
		ConfirmCommand: true,
		Installer:      execInstaller,
		CLIValidator:   execValidator,
	})
	if err != nil {
		t.Fatalf("InstallLiveClient(exec v2): %v", err)
	}
	if smV2.Status != "passed" || !strings.Contains(smV2.PriorState, "installed:sample-chart-skill@1.0.0") {
		t.Fatalf("unexpected v2 upgrade smoke test: %+v", smV2)
	}
	if !strings.Contains(smV2.UndoCommand, backupDir) || !strings.Contains(smV2.UndoCommand, "cp -R --") {
		t.Fatalf("expected upgrade undo command to reference backupDir, got %q", smV2.UndoCommand)
	}
	if _, err := os.Stat(filepath.Join(backupDir, "skills", "sample-chart-skill", "resources", "v1_only.txt")); err != nil {
		t.Fatalf("expected ExecLiveInstaller upgrade to snapshot v1_only.txt into backupDir: %v", err)
	}

	// 4. Failing CLI script records failed DeploymentSmokeTest.
	failingClaude := writePublishTestScript(t, binDir, "fake-claude-err", `#!/bin/sh
echo "install boom" >&2
exit 1
`)
	failInstaller := publish.NewExecLiveInstaller()
	failInstaller.BinaryPaths[publish.ClientClaude] = failingClaude
	smFail, failErr := publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
		ReleaseID:      relV1.ID,
		ClientName:     publish.ClientClaude,
		PackageDir:     pkgDirV1,
		TargetDir:      filepath.Join(liveRoot, "claude-fail-target"),
		ConfirmCommand: true,
		Installer:      failInstaller,
	})
	if failErr == nil || !strings.Contains(failErr.Error(), "install boom") {
		t.Fatalf("expected CLI install failure error, got %v", failErr)
	}
	if smFail.Status != "failed" || smFail.ID == "" {
		t.Fatalf("expected persisted failed smoke test, got %+v", smFail)
	}

	// 5. Missing CLI binary gracefully falls back to defaultFSInstaller (and DisableFallback refuses).
	missingInstaller := publish.NewExecLiveInstaller()
	missingInstaller.BinaryPaths[publish.ClientClaude] = filepath.Join(binDir, "nonexistent-claude")
	if _, ok := missingInstaller.UsesCLI(publish.ClientClaude); ok {
		t.Fatalf("expected UsesCLI=false for missing binary")
	}
	fbTarget := filepath.Join(liveRoot, "claude-fs-fallback")
	smFB, err := publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
		ReleaseID:      relV1.ID,
		ClientName:     publish.ClientClaude,
		PackageDir:     pkgDirV1,
		TargetDir:      fbTarget,
		ConfirmCommand: true,
		Installer:      missingInstaller,
	})
	if err != nil || smFB.Status != "passed" {
		t.Fatalf("expected FS fallback install to succeed, err=%v sm=%+v", err, smFB)
	}

	missingInstaller.DisableFallback = true
	_, strictErr := publish.InstallLiveClient(ctx, st, publish.LiveInstallRequest{
		ReleaseID:      relV1.ID,
		ClientName:     publish.ClientClaude,
		PackageDir:     pkgDirV1,
		TargetDir:      filepath.Join(liveRoot, "claude-no-fallback"),
		ConfirmCommand: true,
		Installer:      missingInstaller,
	})
	if strictErr == nil || !strings.Contains(strictErr.Error(), "not available") {
		t.Fatalf("expected error when DisableFallback=true and CLI missing, got %v", strictErr)
	}
}
