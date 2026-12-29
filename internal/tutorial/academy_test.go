package tutorial_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/tutorial"
)

var reHex64Lower = regexp.MustCompile(`^[0-9a-f]{64}$`)

func TestBuiltinAcademyTracks_StructureCitationsAndDeepCopy(t *testing.T) {
	tracks := tutorial.BuiltinAcademyTracks()
	if len(tracks) != 3 {
		t.Fatalf("expected 3 provider tracks, got %d", len(tracks))
	}

	expectedTracks := []struct {
		provider    string
		officialURL string
		moduleIDs   []string
		runner      string
	}{
		{
			provider:    "anthropic",
			officialURL: "https://anthropic.skilljar.com/",
			moduleIDs:   []string{"anthropic-xml-structure", "anthropic-clarity-prefill", "anthropic-claude-skills"},
			runner:      "claudecode",
		},
		{
			provider:    "openai",
			officialURL: "https://academy.openai.com/",
			moduleIDs:   []string{"openai-instruction-hierarchy", "openai-structured-outputs", "openai-reasoning-economy"},
			runner:      "openai",
		},
		{
			provider:    "google",
			officialURL: "https://ai.google.dev/gemini-api/docs/prompting-strategies",
			moduleIDs:   []string{"google-long-context-anchoring", "google-fewshot-grounding", "google-antigravity-effort"},
			runner:      "antigravity",
		},
	}

	totalModules := 0
	totalSteps := 0
	seenKinds := make(map[string]int)

	for i, exp := range expectedTracks {
		tr := tracks[i]
		if tr.ProviderTrack != exp.provider {
			t.Errorf("track[%d]: want provider %q, got %q", i, exp.provider, tr.ProviderTrack)
		}
		if tr.OfficialURL != exp.officialURL {
			t.Errorf("track %q: want officialUrl %q, got %q", tr.ProviderTrack, exp.officialURL, tr.OfficialURL)
		}
		if !strings.HasPrefix(tr.OfficialURL, "https://") {
			t.Errorf("track %q: officialUrl must be https, got %q", tr.ProviderTrack, tr.OfficialURL)
		}
		if tr.TotalSteps != 6 {
			t.Errorf("track %q: want TotalSteps=6, got %d", tr.ProviderTrack, tr.TotalSteps)
		}
		if tr.CompletedSteps != 0 {
			t.Errorf("track %q: want CompletedSteps=0, got %d", tr.ProviderTrack, tr.CompletedSteps)
		}
		if len(tr.Modules) != 3 {
			t.Fatalf("track %q: want 3 modules, got %d", tr.ProviderTrack, len(tr.Modules))
		}

		for j, mod := range tr.Modules {
			totalModules++
			if mod.ModuleID != exp.moduleIDs[j] {
				t.Errorf("track %q module[%d]: want %q, got %q", tr.ProviderTrack, j, exp.moduleIDs[j], mod.ModuleID)
			}
			if mod.ProviderTrack != exp.provider {
				t.Errorf("module %q: want providerTrack %q, got %q", mod.ModuleID, exp.provider, mod.ProviderTrack)
			}
			if mod.Order != j+1 {
				t.Errorf("module %q: want order %d, got %d", mod.ModuleID, j+1, mod.Order)
			}
			if !strings.HasPrefix(mod.SourceURL, "https://") {
				t.Errorf("module %q: sourceUrl must start with https://, got %q", mod.ModuleID, mod.SourceURL)
			}
			if !reHex64Lower.MatchString(mod.CitationSHA256) {
				t.Errorf("module %q: invalid 64-hex CitationSHA256 %q", mod.ModuleID, mod.CitationSHA256)
			}
			canonical := mod.ProviderTrack + "|" + mod.SourceURL + "|" + mod.SourceTitle + "|" + strings.Join(mod.KeyTakeaways, ";")
			sum := sha256.Sum256([]byte(canonical))
			wantHash := hex.EncodeToString(sum[:])
			if mod.CitationSHA256 != wantHash {
				t.Errorf("module %q: CitationSHA256 mismatch: want %s, got %s", mod.ModuleID, wantHash, mod.CitationSHA256)
			}
			if len(mod.KeyTakeaways) == 0 {
				t.Errorf("module %q: expected non-empty keyTakeaways", mod.ModuleID)
			}
			if len(mod.Steps) != 2 {
				t.Fatalf("module %q: want 2 steps, got %d", mod.ModuleID, len(mod.Steps))
			}

			for _, stp := range mod.Steps {
				totalSteps++
				if !stp.KeylessReady {
					t.Errorf("step %s/%s: expected KeylessReady=true", mod.ModuleID, stp.StepID)
				}
				if stp.TargetRunner != exp.runner {
					t.Errorf("step %s/%s: want targetRunner %q, got %q", mod.ModuleID, stp.StepID, exp.runner, stp.TargetRunner)
				}
				if strings.TrimSpace(stp.LessonMarkdown) == "" ||
					strings.TrimSpace(stp.TaskInstruction) == "" ||
					strings.TrimSpace(stp.StarterPrompt) == "" ||
					strings.TrimSpace(stp.ReferencePrompt) == "" {
					t.Errorf("step %s/%s: required markdown/prompt fields must be non-empty", mod.ModuleID, stp.StepID)
				}
				if len(stp.Hints) == 0 {
					t.Errorf("step %s/%s: expected at least one hint", mod.ModuleID, stp.StepID)
				}
				if len(stp.Assertions) == 0 {
					t.Errorf("step %s/%s: expected at least one assertion", mod.ModuleID, stp.StepID)
				}
				for _, a := range stp.Assertions {
					seenKinds[a.Kind]++
				}
			}
		}
	}

	if totalModules != 9 {
		t.Fatalf("expected 9 total modules, got %d", totalModules)
	}
	if totalSteps != 18 {
		t.Fatalf("expected 18 total steps, got %d", totalSteps)
	}
	for _, kind := range []string{"must_contain", "must_not_contain", "must_match_regex", "max_tokens", "min_sections"} {
		if seenKinds[kind] == 0 {
			t.Errorf("expected curriculum to exercise assertion kind %q at least once", kind)
		}
	}

	// Verify deep copy isolation: mutating returned slice does not affect subsequent calls.
	tracks[0].DisplayName = "MUTATED"
	tracks[0].Modules[0].Title = "MUTATED"
	tracks[0].Modules[0].Steps[0].Title = "MUTATED"
	fresh := tutorial.BuiltinAcademyTracks()
	if fresh[0].DisplayName == "MUTATED" || fresh[0].Modules[0].Title == "MUTATED" || fresh[0].Modules[0].Steps[0].Title == "MUTATED" {
		t.Fatal("BuiltinAcademyTracks did not return an isolated deep copy")
	}
}

func TestEvaluateAcademyStep_All18StepsStarterFailsAndReferencePasses(t *testing.T) {
	ctx := context.Background()
	tracks := tutorial.BuiltinAcademyTracks()

	evaluated := 0
	for _, tr := range tracks {
		for _, mod := range tr.Modules {
			for _, step := range mod.Steps {
				evaluated++
				name := mod.ModuleID + "/" + step.StepID

				// 1. StarterPrompt MUST deterministically fail.
				starterRes, err := tutorial.EvaluateAcademyStep(ctx, nil, mod.ModuleID, step.StepID, step.StarterPrompt, "")
				if err != nil {
					t.Fatalf("%s starter evaluation error: %v", name, err)
				}
				if starterRes.Passed {
					t.Errorf("%s: expected StarterPrompt to FAIL, but got Passed=true (score=%.2f)", name, starterRes.Score)
				}
				if starterRes.Score >= 100.0 {
					t.Errorf("%s: expected StarterPrompt score < 100.0, got %.2f", name, starterRes.Score)
				}
				if starterRes.ProviderTrack != mod.ProviderTrack {
					t.Errorf("%s: want providerTrack %q, got %q", name, mod.ProviderTrack, starterRes.ProviderTrack)
				}
				if !reHex64Lower.MatchString(starterRes.EvidenceHash) {
					t.Errorf("%s: invalid starter EvidenceHash %q", name, starterRes.EvidenceHash)
				}
				if starterRes.ProgressID != "" {
					t.Errorf("%s: expected empty ProgressID when store is nil, got %q", name, starterRes.ProgressID)
				}
				failedChecks := 0
				for _, chk := range starterRes.Checks {
					if !chk.Passed {
						failedChecks++
						if strings.TrimSpace(chk.Feedback) == "" {
							t.Errorf("%s/%s: failed check missing actionable feedback", name, chk.AssertionID)
						}
					}
				}
				if failedChecks == 0 {
					t.Errorf("%s: starter prompt had 0 failed checks", name)
				}

				// 2. ReferencePrompt MUST deterministically pass with 100.0 score.
				refRes, err := tutorial.EvaluateAcademyStep(ctx, nil, mod.ModuleID, step.StepID, step.ReferencePrompt, "")
				if err != nil {
					t.Fatalf("%s reference evaluation error: %v", name, err)
				}
				if !refRes.Passed || refRes.Score != 100.0 {
					var failures []string
					for _, chk := range refRes.Checks {
						if !chk.Passed {
							failures = append(failures, chk.AssertionID+": "+chk.Feedback)
						}
					}
					t.Errorf("%s: expected ReferencePrompt to PASS with 100.0, got passed=%v score=%.2f failures=%v",
						name, refRes.Passed, refRes.Score, failures)
				}
				if refRes.TokenCount <= 0 {
					t.Errorf("%s: expected positive TokenCount for ReferencePrompt, got %d", name, refRes.TokenCount)
				}
				wantEvSum := sha256.Sum256([]byte(mod.ModuleID + ":" + step.StepID + ":" + step.ReferencePrompt))
				wantEvHash := hex.EncodeToString(wantEvSum[:])
				if refRes.EvidenceHash != wantEvHash {
					t.Errorf("%s: EvidenceHash mismatch: want %s, got %s", name, wantEvHash, refRes.EvidenceHash)
				}
			}
		}
	}

	if evaluated != 18 {
		t.Fatalf("expected to evaluate all 18 steps, evaluated %d", evaluated)
	}
}

func TestAcademyStoreIntegration_AppendOnlyProgressAndModuleCompletion(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("store.OpenMemory: %v", err)
	}
	defer st.Close()

	// Locate Anthropic Module 1 (2 steps).
	tracks := tutorial.BuiltinAcademyTracks()
	mod := tracks[0].Modules[0]
	step1 := mod.Steps[0]
	step2 := mod.Steps[1]

	// 1. Initial offline/DB progress is zeroed.
	hydrated, completedKeys, err := tutorial.ListAcademyTracksWithProgress(ctx, st)
	if err != nil {
		t.Fatalf("ListAcademyTracksWithProgress initial: %v", err)
	}
	if len(completedKeys) != 0 {
		t.Fatalf("expected 0 completed keys initially, got %d", len(completedKeys))
	}
	if hydrated[0].CompletedSteps != 0 || hydrated[0].TotalSteps != 6 {
		t.Fatalf("expected anthropic 0/6 initially, got %d/%d", hydrated[0].CompletedSteps, hydrated[0].TotalSteps)
	}

	// 2. Failing Step 1 appends checked_fail and does NOT mark step complete.
	failRes, err := tutorial.EvaluateAcademyStep(ctx, st, mod.ModuleID, step1.StepID, step1.StarterPrompt, "")
	if err != nil {
		t.Fatalf("EvaluateAcademyStep starter: %v", err)
	}
	if failRes.Passed || failRes.ProgressID == "" {
		t.Fatalf("expected failed result with non-empty ProgressID, got passed=%v id=%q", failRes.Passed, failRes.ProgressID)
	}
	hydrated, completedKeys, err = tutorial.ListAcademyTracksWithProgress(ctx, st)
	if err != nil {
		t.Fatalf("ListAcademyTracksWithProgress after fail: %v", err)
	}
	if hydrated[0].CompletedSteps != 0 || len(completedKeys) != 0 {
		t.Fatalf("failing attempt should not increment completed steps; got %d, keys=%v", hydrated[0].CompletedSteps, completedKeys)
	}

	// 3. Passing Step 1 appends checked_pass (no module completed event yet).
	pass1Res, err := tutorial.EvaluateAcademyStep(ctx, st, mod.ModuleID, step1.StepID, step1.ReferencePrompt, "")
	if err != nil {
		t.Fatalf("EvaluateAcademyStep step1 ref: %v", err)
	}
	if !pass1Res.Passed || pass1Res.Score != 100.0 || pass1Res.ProgressID == "" {
		t.Fatalf("expected step1 pass with ProgressID, got %+v", pass1Res)
	}
	hydrated, completedKeys, err = tutorial.ListAcademyTracksWithProgress(ctx, st)
	if err != nil {
		t.Fatalf("ListAcademyTracksWithProgress after step1: %v", err)
	}
	if hydrated[0].CompletedSteps != 1 {
		t.Fatalf("expected anthropic CompletedSteps=1, got %d", hydrated[0].CompletedSteps)
	}
	if !completedKeys[mod.ModuleID+":"+step1.StepID] {
		t.Fatalf("expected completed key for %s:%s", mod.ModuleID, step1.StepID)
	}

	rowsAfterStep1, err := st.ListAcademyProgress(ctx, mod.ProviderTrack, mod.ModuleID)
	if err != nil {
		t.Fatalf("ListAcademyProgress after step1: %v", err)
	}
	if len(rowsAfterStep1) != 2 {
		t.Fatalf("expected 2 append-only rows (checked_fail, checked_pass), got %d", len(rowsAfterStep1))
	}
	if rowsAfterStep1[0].EventKind != "checked_fail" || rowsAfterStep1[1].EventKind != "checked_pass" {
		t.Fatalf("unexpected event sequence after step1: %q, %q", rowsAfterStep1[0].EventKind, rowsAfterStep1[1].EventKind)
	}

	// 4. Passing Step 2 appends checked_pass AND module-level completed row.
	pass2Res, err := tutorial.EvaluateAcademyStep(ctx, st, mod.ModuleID, step2.StepID, step2.ReferencePrompt, "")
	if err != nil {
		t.Fatalf("EvaluateAcademyStep step2 ref: %v", err)
	}
	if !pass2Res.Passed || pass2Res.Score != 100.0 || pass2Res.ProgressID == "" {
		t.Fatalf("expected step2 pass with ProgressID, got %+v", pass2Res)
	}

	hydrated, completedKeys, err = tutorial.ListAcademyTracksWithProgress(ctx, st)
	if err != nil {
		t.Fatalf("ListAcademyTracksWithProgress after step2: %v", err)
	}
	if hydrated[0].CompletedSteps != 2 {
		t.Fatalf("expected anthropic CompletedSteps=2, got %d", hydrated[0].CompletedSteps)
	}
	if hydrated[1].CompletedSteps != 0 || hydrated[2].CompletedSteps != 0 {
		t.Fatalf("expected openai/google CompletedSteps=0, got %d / %d", hydrated[1].CompletedSteps, hydrated[2].CompletedSteps)
	}
	if !completedKeys[mod.ModuleID+":"+step1.StepID] || !completedKeys[mod.ModuleID+":"+step2.StepID] {
		t.Fatalf("expected both step keys completed, got %v", completedKeys)
	}

	rowsAfterStep2, err := st.ListAcademyProgress(ctx, mod.ProviderTrack, mod.ModuleID)
	if err != nil {
		t.Fatalf("ListAcademyProgress after step2: %v", err)
	}
	if len(rowsAfterStep2) != 4 {
		t.Fatalf("expected 4 append-only rows (checked_fail, checked_pass, checked_pass, completed), got %d", len(rowsAfterStep2))
	}
	wantKinds := []string{"checked_fail", "checked_pass", "checked_pass", "completed"}
	for i, want := range wantKinds {
		if rowsAfterStep2[i].EventKind != want {
			t.Errorf("row[%d]: want eventKind %q, got %q", i, want, rowsAfterStep2[i].EventKind)
		}
	}

	// 5. Re-passing Step 2 appends checked_pass without duplicating module completed.
	if _, err := tutorial.EvaluateAcademyStep(ctx, st, mod.ModuleID, step2.StepID, step2.ReferencePrompt, ""); err != nil {
		t.Fatalf("re-evaluate step2: %v", err)
	}
	rowsAfterReplay, err := st.ListAcademyProgress(ctx, mod.ProviderTrack, mod.ModuleID)
	if err != nil {
		t.Fatalf("ListAcademyProgress after replay: %v", err)
	}
	if len(rowsAfterReplay) != 5 {
		t.Fatalf("expected 5 append-only rows after replay (no duplicate completed), got %d", len(rowsAfterReplay))
	}
	if rowsAfterReplay[4].EventKind != "checked_pass" {
		t.Fatalf("expected final row to be checked_pass, got %q", rowsAfterReplay[4].EventKind)
	}
}

func TestEvaluateAcademyStep_ErrorsAndEdgeCases(t *testing.T) {
	ctx := context.Background()

	// Unknown module.
	if _, err := tutorial.EvaluateAcademyStep(ctx, nil, "no-such-module", "step1", "hello", ""); !errors.Is(err, tutorial.ErrAcademyModuleNotFound) {
		t.Fatalf("expected ErrAcademyModuleNotFound, got %v", err)
	}

	// Unknown step.
	if _, err := tutorial.EvaluateAcademyStep(ctx, nil, "anthropic-xml-structure", "no-such-step", "hello", ""); !errors.Is(err, tutorial.ErrAcademyStepNotFound) {
		t.Fatalf("expected ErrAcademyStepNotFound, got %v", err)
	}

	// Cancelled context.
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := tutorial.EvaluateAcademyStep(canceledCtx, nil, "anthropic-xml-structure", "xml-delimit-data", "hello", ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from EvaluateAcademyStep, got %v", err)
	}
	if _, _, err := tutorial.ListAcademyTracksWithProgress(canceledCtx, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from ListAcademyTracksWithProgress, got %v", err)
	}

	// Offline ListAcademyTracksWithProgress with nil store.
	tracks, completed, err := tutorial.ListAcademyTracksWithProgress(ctx, nil)
	if err != nil {
		t.Fatalf("ListAcademyTracksWithProgress(nil): %v", err)
	}
	if len(tracks) != 3 || len(completed) != 0 {
		t.Fatalf("expected 3 tracks and 0 completed offline, got %d / %d", len(tracks), len(completed))
	}

	// Empty prompt must fail max_tokens assertion too.
	emptyRes, err := tutorial.EvaluateAcademyStep(ctx, nil, "openai-reasoning-economy", "remove-verbose-cot", "   ", "")
	if err != nil {
		t.Fatalf("EvaluateAcademyStep empty: %v", err)
	}
	if emptyRes.Passed || emptyRes.TokenCount != 0 {
		t.Fatalf("expected empty prompt to fail with TokenCount=0, got passed=%v tokens=%d", emptyRes.Passed, emptyRes.TokenCount)
	}
	for _, chk := range emptyRes.Checks {
		if chk.AssertionID == "reason-max-tokens" && chk.Passed {
			t.Fatal("expected empty prompt to fail max_tokens check")
		}
	}
}
