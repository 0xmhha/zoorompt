package store

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestOpenCreates40TablesAndBlocksAllUpdates(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	tables, err := st.AllTableNames(ctx)
	if err != nil {
		t.Fatalf("AllTableNames: %v", err)
	}
	if len(tables) != 40 {
		t.Fatalf("expected 40 tables in SQLite, got %d: %v", len(tables), tables)
	}

	// Engine-level append-only immutability check (N-04, D-18).
	proj, err := st.CreateProject(ctx, "demo", ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if _, err := st.DB().ExecContext(ctx, `UPDATE project SET name = 'mutated' WHERE id = ?`, proj.ID); err == nil {
		t.Fatalf("expected BEFORE UPDATE trigger to forbid UPDATE on project")
	}
}

func TestBlobStoreDedupAndTamperDetection(t *testing.T) {
	bs, err := NewBlobStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("deterministic prompt bytes\n")
	h1, written1, err := bs.Put(data)
	if err != nil || !written1 {
		t.Fatalf("first Put: written=%v err=%v", written1, err)
	}
	h2, written2, err := bs.Put(data)
	if err != nil || written2 || h1 != h2 {
		t.Fatalf("second Put should deduplicate: h1=%s h2=%s written=%v err=%v", h1, h2, written2, err)
	}

	got, err := bs.Get(h1)
	if err != nil || string(got) != string(data) {
		t.Fatalf("Get mismatch: %q err=%v", got, err)
	}

	// Path traversal hash refused (N-12).
	if _, err := bs.Get("../../etc/passwd"); !errors.Is(err, ErrInvalidBlobHash) {
		t.Fatalf("expected ErrInvalidBlobHash, got %v", err)
	}

	// Tampering on disk detected on read.
	p := filepath.Join(bs.root, h1[:2], h1)
	if err := os.WriteFile(p, []byte("tampered"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := bs.Get(h1); !errors.Is(err, ErrBlobCorrupted) {
		t.Fatalf("expected ErrBlobCorrupted after tamper, got %v", err)
	}
}

func TestDataClassLatticeDerivationAndElevationGate(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	pShare, _ := st.CreateProject(ctx, "public-skill", ClassShareable)
	pLocal, _ := st.CreateProject(ctx, "internal-hr", ClassLocalOnly)

	manifestHash, _, err := st.Blobs().Put([]byte("SKILL.md\t0644\tdeadbeef\n"))
	if err != nil {
		t.Fatal(err)
	}
	vID := HashBytes([]byte("manifest-v1"))
	if err := st.PutPromptVersion(ctx, PromptVersion{ID: vID, Kind: "skill", ManifestBlob: manifestHash}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddProjectPrompt(ctx, pShare.ID, vID); err != nil {
		t.Fatal(err)
	}

	cls, err := st.EffectiveVersionClass(ctx, vID)
	if err != nil || cls != ClassShareable {
		t.Fatalf("expected shareable, got %s (%v)", cls, err)
	}

	// Importing the same content hash into a local-only project must flag elevation of pShare (D-10f).
	impact, err := st.CheckVersionClassElevation(ctx, pLocal.ID, vID)
	if err != nil {
		t.Fatal(err)
	}
	if !impact.WouldElevate || impact.CurrentClass != ClassShareable || impact.NewClass != ClassLocalOnly || len(impact.AffectedProjects) != 1 {
		t.Fatalf("unexpected elevation impact: %+v", impact)
	}

	// Once confirmed & linked, derived class rises automatically with zero UPDATEs.
	if err := st.AddProjectPrompt(ctx, pLocal.ID, vID); err != nil {
		t.Fatal(err)
	}
	cls, err = st.EffectiveVersionClass(ctx, vID)
	if err != nil || cls != ClassLocalOnly {
		t.Fatalf("expected local-only after link, got %s (%v)", cls, err)
	}

	// Version floor (F-23 suggestion derived from a redacted claim) elevates a shareable-only version.
	v2 := HashBytes([]byte("manifest-v2"))
	_ = st.PutPromptVersion(ctx, PromptVersion{ID: v2, Kind: "skill", ManifestBlob: manifestHash})
	_ = st.AddProjectPrompt(ctx, pShare.ID, v2)
	_ = st.AddVersionFloor(ctx, v2, "claim", "01JCLAIM", ClassRedacted)
	cls2, err := st.EffectiveVersionClass(ctx, v2)
	if err != nil || cls2 != ClassRedacted {
		t.Fatalf("expected redacted via version_floor, got %s (%v)", cls2, err)
	}

	// Wrapping a local-only scenario inside a shareable project's case never lowers class (D-10f, D-13).
	scID := HashBytes([]byte("scenario-1"))
	if err := st.PutScenario(ctx, Scenario{ID: scID, Name: "s1", TurnsBlob: manifestHash, InputsManifest: manifestHash}, pLocal.ID); err != nil {
		t.Fatal(err)
	}
	caseID := HashBytes([]byte("case-wraps-scenario"))
	if err := st.PutCase(ctx, Case{ID: caseID, Suite: "s", ScenarioID: scID, InputsManifest: manifestHash, GradersBlob: manifestHash}, pShare.ID); err != nil {
		t.Fatal(err)
	}
	caseCls, err := st.EffectiveCaseClass(ctx, caseID)
	if err != nil || caseCls != ClassLocalOnly {
		t.Fatalf("expected case wrapping local-only scenario to be local-only, got %s (%v)", caseCls, err)
	}
}

func TestExperimentLifecycleLE01LE02LE03AndCheckConstraints(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	proj, _ := st.CreateProject(ctx, "exp-proj", ClassShareable)
	blob, _, _ := st.Blobs().Put([]byte("hello"))

	vA := HashBytes([]byte("vA"))
	vB := HashBytes([]byte("vB"))
	_ = st.PutPromptVersion(ctx, PromptVersion{ID: vA, Kind: "skill", ManifestBlob: blob})
	_ = st.PutPromptVersion(ctx, PromptVersion{ID: vB, Kind: "skill", ManifestBlob: blob})
	_ = st.AddProjectPrompt(ctx, proj.ID, vA)
	_ = st.AddProjectPrompt(ctx, proj.ID, vB)

	// Append-only revert lineage (D-18): vA -> vB -> vA without PK collision or UPDATE.
	if _, err := st.AppendVersionLineage(ctx, VersionLineage{ProjectID: proj.ID, VersionID: vA, Label: "v1", OriginKind: "import"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendVersionLineage(ctx, VersionLineage{ProjectID: proj.ID, VersionID: vB, ParentVersionID: vA, Label: "v2", OriginKind: "edit"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.AppendVersionLineage(ctx, VersionLineage{ProjectID: proj.ID, VersionID: vA, ParentVersionID: vB, Label: "v3-revert", OriginKind: "edit"}); err != nil {
		t.Fatal(err)
	}

	caseID := HashBytes([]byte("case-1"))
	if err := st.PutCase(ctx, Case{ID: caseID, Suite: "main", MessageBlob: blob, InputsManifest: blob, GradersBlob: blob}, proj.ID); err != nil {
		t.Fatal(err)
	}
	// Case CHECK constraint: setting both message_blob and scenario_id must fail.
	if err := st.PutCase(ctx, Case{ID: "bad-case", MessageBlob: blob, ScenarioID: "sc", InputsManifest: blob, GradersBlob: blob}, proj.ID); err == nil {
		t.Fatalf("expected case XOR CHECK constraint failure")
	}

	chID := HashBytes([]byte(vA + vB))
	_ = st.PutChange(ctx, Change{ID: chID, AVersion: vA, BVersion: vB})
	envID := HashBytes([]byte("env-1"))
	_ = st.PutEnvironment(ctx, Environment{ID: envID, Runner: "claudecode", RunnerVersion: "2.1.354", Mode: "harness", AuthMode: "oauth", Model: "claude-sonnet-4-5", OS: "darwin"})

	exp, err := st.CreateExperiment(ctx, Experiment{
		ProjectID:     proj.ID,
		ChangeID:      chID,
		EnvironmentID: envID,
		CriteriaBlob:  blob,
		RunsPerCase:   3,
		CostCap:       2.00,
	}, []string{caseID})
	if err != nil {
		t.Fatalf("CreateExperiment: %v", err)
	}

	// LE-01: pause on cost cap, then resume with raised cost cap via experiment_event (zero UPDATEs).
	_, _ = st.AppendExperimentEvent(ctx, ExperimentEvent{ExperimentID: exp.ID, Status: "running", Reason: "started"})
	_, _ = st.AppendExperimentEvent(ctx, ExperimentEvent{ExperimentID: exp.ID, Status: "paused_cost_cap", Reason: "cap hit"})
	raised := 5.00
	_, _ = st.AppendExperimentEvent(ctx, ExperimentEvent{ExperimentID: exp.ID, Status: "running", CostCap: &raised, Reason: "author_raised_cap"})

	eff, err := st.GetEffectiveExperimentState(ctx, exp.ID)
	if err != nil {
		t.Fatal(err)
	}
	if eff.Status != "running" || eff.EffectiveCostCap != 5.00 {
		t.Fatalf("LE-01 failed: got %+v", eff)
	}

	// LE-03: CommitRunAtomic commits run + all child tables in one atomic FK-safe transaction.
	runID, err := st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{
			RunKind:              "experiment",
			ExperimentID:         exp.ID,
			CaseID:               caseID,
			Arm:                  "B",
			Repeat:               1,
			Slot:                 0,
			Order:                1,
			Status:               "passed",
			ContextCaptureStatus: "full",
			SystemPromptHash:     blob,
			ToolsHash:            blob,
			CostUSD:              0.04,
			TokensIn:             3100,
			TokensOut:            420,
			DurationMS:           1200,
		},
		Artifacts:       []RunArtifact{{Kind: "file", Path: "report.html", Blob: blob}, {Kind: "reply", Path: "", Blob: blob}},
		ContextTurns:    []RunContextTurn{{TurnSeq: 1, MessagesBlob: blob, SegmentsJSON: `{"author_prompt":480}`, TokensIn: 3100, TokensCached: 2400, TokensOut: 420}},
		TraceSteps:      []TraceStep{{StepSeq: 1, TurnSeq: 1, Kind: "context_loaded", Title: "Loaded", Summary: "OK"}},
		BehaviourEvents: []BehaviourEvent{{Seq: 1, Kind: "file_write", Subject: "report.html"}},
		GraderResults:   []GraderResult{{GraderID: "g1", Result: "pass", Reason: "ok"}},
	})
	if err != nil || runID == "" {
		t.Fatalf("CommitRunAtomic failed: %v", err)
	}

	// D-13 CHECK constraint: exploratory run missing project_id/version_id/environment_id must be rejected.
	if _, err := st.CommitRunAtomic(ctx, RunBundle{
		Run: Run{RunKind: "exploratory", Status: "passed", ContextCaptureStatus: "full"},
	}); err == nil {
		t.Fatalf("expected D-13 CHECK constraint failure for exploratory run missing metadata")
	}

	// LE-02: AppendVerdict MUST fail while experiment is still running, then succeed once completed.
	v := Verdict{ExperimentID: exp.ID, CaseID: caseID, GraderID: "", KA: 2, NA: 5, KB: 5, NB: 5, Result: "B_adopted", FisherP: 0.029}
	if err := st.AppendVerdict(ctx, v); !errors.Is(err, ErrExperimentNotTerminal) {
		t.Fatalf("expected ErrExperimentNotTerminal while running, got %v", err)
	}
	_, _ = st.AppendExperimentEvent(ctx, ExperimentEvent{ExperimentID: exp.ID, Status: "completed", Reason: "all runs done"})
	if err := st.AppendVerdict(ctx, v); err != nil {
		t.Fatalf("AppendVerdict after completion failed: %v", err)
	}
}

func TestAuditMonotonicConcurrency(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := st.AppendAudit(ctx, AuditEntry{
				Actor: "author", Action: "egress.authorize", Target: "run",
				Destination: "model_provider:anthropic", DataClass: "local-only", Outcome: "allow",
			}); err != nil {
				t.Errorf("AppendAudit: %v", err)
			}
		}()
	}
	wg.Wait()

	rows, err := st.QueryAudit(ctx, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 20 {
		t.Fatalf("expected 20 audit rows, got %d", len(rows))
	}
	for i, r := range rows {
		if r.Seq != int64(i+1) {
			t.Fatalf("non-monotonic audit seq at %d: got %d", i, r.Seq)
		}
	}
}
