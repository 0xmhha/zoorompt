package tutorial_test

import (
	"context"
	"path/filepath"
	"sort"
	"testing"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/tutorial"
)

func newPromptEchoEngine(t *testing.T, st *store.Store, gate *egress.Gate) *engine.Engine {
	t.Helper()
	return setupEngineWithFakeRunner(t, st, gate, func(_ context.Context, p runners.Prepared, _ runners.EventSink) (runners.RunResult, error) {
		var keys []string
		for k := range p.Spec.PromptFiles {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var combined []byte
		for _, k := range keys {
			if len(combined) > 0 {
				combined = append(combined, '\n')
			}
			combined = append(combined, p.Spec.PromptFiles[k]...)
		}
		reply := string(combined)
		return runners.RunResult{
			RunID:          p.RunID,
			Status:         runners.StatusPassed,
			RequestedModel: p.Spec.Model,
			AnsweredModels: []string{p.Spec.Model},
			FinalReply:     reply,
			RawTrace:       []byte(`{"type":"result","subtype":"success"}` + "\n"),
			CleanedTrace:   []byte(`[{"type":"assistant","text":"checked"}]`),
			CostUSD:        0.001,
			CostSource:     runners.CostSourceReported,
			TokensIn:       64,
			TokensOut:      64,
			DurationMS:     5,
			Environment:    p.Environment,
		}, nil
	})
}

func TestEnsureBuiltinWorkshops_MetadataIdempotencyAndStarterVsSolutionGrading(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	gate := egress.NewGate(st, nil, nil)
	eng := newPromptEchoEngine(t, st, gate)
	workshopsDir := filepath.Join(t.TempDir(), "workshops")

	mgr, err := tutorial.NewManager(tutorial.ManagerConfig{
		Store:        st,
		Gate:         gate,
		Engine:       eng,
		WorkshopsDir: workshopsDir,
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// 1. Initial seeding imports all 3 built-in workshops.
	imported, err := tutorial.EnsureBuiltinWorkshops(ctx, mgr)
	if err != nil {
		t.Fatalf("EnsureBuiltinWorkshops first call: %v", err)
	}
	if imported != 3 {
		t.Fatalf("expected 3 imported built-in workshops, got %d", imported)
	}

	// 2. Second call is strictly idempotent (0 re-imports).
	importedAgain, err := tutorial.EnsureBuiltinWorkshops(ctx, mgr)
	if err != nil {
		t.Fatalf("EnsureBuiltinWorkshops second call: %v", err)
	}
	if importedAgain != 0 {
		t.Fatalf("expected 0 imported workshops on idempotent call, got %d", importedAgain)
	}

	// 3. Reloading a fresh Manager from the same WorkshopsDir also skips all 3.
	reloadedMgr, err := tutorial.NewManager(tutorial.ManagerConfig{
		Store:        st,
		Gate:         gate,
		Engine:       eng,
		WorkshopsDir: workshopsDir,
	})
	if err != nil {
		t.Fatalf("NewManager reload: %v", err)
	}
	importedAfterReload, err := tutorial.EnsureBuiltinWorkshops(ctx, reloadedMgr)
	if err != nil {
		t.Fatalf("EnsureBuiltinWorkshops after reload: %v", err)
	}
	if importedAfterReload != 0 {
		t.Fatalf("expected 0 imported workshops after reload, got %d", importedAfterReload)
	}

	// 4. Verify exact workshop metadata, layers, targets, step counts, and progressive hints.
	type expectedWorkshop struct {
		ID      string
		Name    string
		Layer   string
		Target  string
		StepIDs []string
	}
	expected := []expectedWorkshop{
		{
			ID:      tutorial.BuiltinWorkshopQuickstartID,
			Name:    "1. 프롬프트·스킬 디버깅 & A/B 최적화 첫걸음",
			Layer:   "common",
			Target:  "all",
			StepIDs: []string{"remove-hedging", "output-contract", "debug-and-verify"},
		},
		{
			ID:      tutorial.BuiltinWorkshopClaudeSkillsID,
			Name:    "2. Claude Code (Opus / Sonnet) SKILL.md 설계 & 하네스 제어",
			Layer:   "vendor",
			Target:  "anthropic:claude-code",
			StepIDs: []string{"skill-frontmatter-trigger", "harness-vs-controlled"},
		},
		{
			ID:      tutorial.BuiltinWorkshopAntigravityID,
			Name:    "3. Antigravity (Neon / Hydrogen) 구조화 프롬프트 & Effort 튜닝",
			Layer:   "model",
			Target:  "google:antigravity-neon-hydrogen",
			StepIDs: []string{"effort-and-verification", "tool-discipline"},
		},
	}

	tutEnv := engine.EnvironmentSpec{
		Runner:   runners.RunnerFake,
		Mode:     runners.ModeControlled,
		AuthMode: runners.AuthModeAPIKey,
		Model:    "claude-sonnet-4-6",
	}

	for _, exp := range expected {
		ws, err := mgr.GetWorkshop(exp.ID)
		if err != nil {
			t.Fatalf("GetWorkshop(%q): %v", exp.ID, err)
		}
		if ws.Name != exp.Name {
			t.Errorf("workshop %q Name = %q, want %q", exp.ID, ws.Name, exp.Name)
		}
		if ws.ProjectID == "" {
			t.Errorf("workshop %q expected non-empty tutorial ProjectID", exp.ID)
		}
		if len(ws.Steps) != len(exp.StepIDs) {
			t.Fatalf("workshop %q step count = %d, want %d", exp.ID, len(ws.Steps), len(exp.StepIDs))
		}

		for idx, wantStepID := range exp.StepIDs {
			step := ws.Steps[idx]
			if step.Config.ID != wantStepID {
				t.Fatalf("workshop %q step[%d].ID = %q, want %q", exp.ID, idx, step.Config.ID, wantStepID)
			}
			if step.Layer != exp.Layer {
				t.Errorf("step %s/%s Layer = %q, want %q", exp.ID, wantStepID, step.Layer, exp.Layer)
			}
			if step.Config.TargetModel != exp.Target {
				t.Errorf("step %s/%s TargetModel = %q, want %q", exp.ID, wantStepID, step.Config.TargetModel, exp.Target)
			}
			if len(step.Hints) < 2 {
				t.Errorf("step %s/%s expected >= 2 progressive hints, got %d", exp.ID, wantStepID, len(step.Hints))
			}
			if step.Readme == "" {
				t.Errorf("step %s/%s expected non-empty README", exp.ID, wantStepID)
			}
			if step.EvidenceSummary == "" {
				t.Errorf("step %s/%s expected non-empty EvidenceSummary", exp.ID, wantStepID)
			}
			if len(step.StarterFiles) == 0 || len(step.AnswerFiles) == 0 {
				t.Fatalf("step %s/%s missing starter or answer files", exp.ID, wantStepID)
			}
			if step.StarterVersionID == "" {
				t.Errorf("step %s/%s expected StarterVersionID persisted in store", exp.ID, wantStepID)
			}
			if len(step.Cases) == 0 {
				t.Fatalf("step %s/%s expected at least 1 grading case", exp.ID, wantStepID)
			}

			// Every step's verified solution MUST have zero F-37 structural warnings/errors.
			diags := diff.ValidateSkillStructure(step.AnswerFiles, nil)
			if len(diags) != 0 {
				t.Errorf("step %s/%s verified solution produced unexpected F-37 diagnostics: %+v", exp.ID, wantStepID, diags)
			}

			// 5a. Direct deterministic grade.EvaluateRun verification on starter vs solution.
			starterBlob, _, err := st.Blobs().Put(step.StarterFiles["SKILL.md"])
			if err != nil {
				t.Fatalf("put starter blob: %v", err)
			}
			answerBlob, _, err := st.Blobs().Put(step.AnswerFiles["SKILL.md"])
			if err != nil {
				t.Fatalf("put answer blob: %v", err)
			}

			for _, sc := range step.Cases {
				starterBundle := store.RunBundle{
					Run:       store.Run{ID: "starter-" + sc.ID, Status: runners.StatusPassed},
					Artifacts: []store.RunArtifact{{Kind: "reply", Blob: starterBlob}},
				}
				starterGr, err := grade.EvaluateRun(ctx, starterBundle, sc.Graders, grade.GradeDeps{Store: st})
				if err != nil {
					t.Fatalf("EvaluateRun starter %s/%s/%s: %v", exp.ID, wantStepID, sc.ID, err)
				}
				if grade.AllGradersPassed(starterGr) {
					t.Fatalf("starter MUST FAIL deterministic grader for %s/%s/%s, but passed: %+v",
						exp.ID, wantStepID, sc.ID, starterGr)
				}

				answerBundle := store.RunBundle{
					Run:       store.Run{ID: "answer-" + sc.ID, Status: runners.StatusPassed},
					Artifacts: []store.RunArtifact{{Kind: "reply", Blob: answerBlob}},
				}
				answerGr, err := grade.EvaluateRun(ctx, answerBundle, sc.Graders, grade.GradeDeps{Store: st})
				if err != nil {
					t.Fatalf("EvaluateRun solution %s/%s/%s: %v", exp.ID, wantStepID, sc.ID, err)
				}
				if !grade.AllGradersPassed(answerGr) {
					t.Fatalf("solution MUST PASS deterministic grader for %s/%s/%s, got: %+v",
						exp.ID, wantStepID, sc.ID, answerGr)
				}
			}

			// 5b. Full end-to-end Manager.CheckStep verification: starter FAILS, solution PASSES.
			starterCheck, err := mgr.CheckStep(ctx, tutorial.CheckStepRequest{
				WorkshopID:   exp.ID,
				StepID:       wantStepID,
				LearnerFiles: step.StarterFiles,
				Environment:  tutEnv,
				CostCapUSD:   0.25,
			})
			if err != nil {
				t.Fatalf("CheckStep starter %s/%s: %v", exp.ID, wantStepID, err)
			}
			if starterCheck.Passed || starterCheck.Status != "failed" {
				t.Fatalf("CheckStep starter %s/%s MUST FAIL, got status=%q passed=%v feedback=%v",
					exp.ID, wantStepID, starterCheck.Status, starterCheck.Passed, starterCheck.Feedback)
			}

			solutionCheck, err := mgr.CheckStep(ctx, tutorial.CheckStepRequest{
				WorkshopID:        exp.ID,
				StepID:            wantStepID,
				LearnerFiles:      step.AnswerFiles,
				Environment:       tutEnv,
				CostCapUSD:        0.25,
				IncludeAnswerDiff: true,
			})
			if err != nil {
				t.Fatalf("CheckStep solution %s/%s: %v", exp.ID, wantStepID, err)
			}
			if !solutionCheck.Passed || solutionCheck.Status != "passed" {
				t.Fatalf("CheckStep solution %s/%s MUST PASS, got status=%q passed=%v feedback=%v",
					exp.ID, wantStepID, solutionCheck.Status, solutionCheck.Passed, solutionCheck.Feedback)
			}
			if len(solutionCheck.Diagnostics) != 0 {
				t.Errorf("CheckStep solution %s/%s expected 0 diagnostics, got %+v",
					exp.ID, wantStepID, solutionCheck.Diagnostics)
			}
		}
	}
}

func TestEnsureBuiltinWorkshops_PartialPreexistingAndNilGuards(t *testing.T) {
	ctx := context.Background()

	if _, err := tutorial.EnsureBuiltinWorkshops(ctx, nil); err == nil {
		t.Fatalf("expected error when Manager is nil")
	}

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	memMgr, err := tutorial.NewManager(tutorial.ManagerConfig{})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}
	if _, err := tutorial.EnsureBuiltinWorkshops(canceledCtx, memMgr); err == nil {
		t.Fatalf("expected context cancellation error")
	}

	// Pre-populate 1 workshop sharing the BuiltinWorkshopQuickstartID so EnsureBuiltinWorkshops
	// skips it and imports only the remaining 2 built-in workshops.
	preDir := t.TempDir()
	writeTestFile(t, preDir, "config.yml", []byte(`id: zoorompt-quickstart
name: Custom Existing Quickstart
description: Already customized by user
level: beginner
tags:
  - common
steps:
  - id: custom-step
    title: Custom Step
    path: steps/custom-step
    target_model: all
`))
	writeTestFile(t, preDir, "steps/custom-step/README.md", []byte("# Custom\n"))
	writeTestFile(t, preDir, "steps/custom-step/starter/SKILL.md", []byte("---\nname: c\ndescription: d\n---\nstart\n"))
	writeTestFile(t, preDir, "steps/custom-step/answer/SKILL.md", []byte("---\nname: c\ndescription: d\n---\ndone\n"))
	writeTestFile(t, preDir, "steps/custom-step/cases/cases.json", []byte(`[{"id":"c1","message":"m","graders":[{"id":"g1","kind":"regex","config":{"must":["done"]}}]}]`))

	if _, err := memMgr.ImportWorkshop(ctx, tutorial.ImportWorkshopRequest{LocalPath: preDir}); err != nil {
		t.Fatalf("pre-import custom zoorompt-quickstart: %v", err)
	}

	imported, err := tutorial.EnsureBuiltinWorkshops(ctx, memMgr)
	if err != nil {
		t.Fatalf("EnsureBuiltinWorkshops partial: %v", err)
	}
	if imported != 2 {
		t.Fatalf("expected 2 missing built-in workshops imported, got %d", imported)
	}

	// Confirm the pre-existing custom workshop was NOT overwritten.
	kept, err := memMgr.GetWorkshop(tutorial.BuiltinWorkshopQuickstartID)
	if err != nil {
		t.Fatalf("GetWorkshop custom: %v", err)
	}
	if kept.Name != "Custom Existing Quickstart" {
		t.Fatalf("expected existing workshop to be preserved, got Name=%q", kept.Name)
	}
}
