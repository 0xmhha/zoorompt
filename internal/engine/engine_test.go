package engine

import (
	"context"
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

// recordingPluginInvoker captures BroadcastEvent calls so tests can verify F-31/F-32/D-10a invariants.
type recordingPluginInvoker struct {
	mu     sync.Mutex
	events []recordedPluginEvent
}

type recordedPluginEvent struct {
	Name      string
	DataClass store.DataClass
	Payload   any
}

func (r *recordingPluginInvoker) InvokeLinter(context.Context, string, store.DataClass, plugins.LinterCheckParams) (plugins.LinterCheckResult, error) {
	return plugins.LinterCheckResult{}, nil
}
func (r *recordingPluginInvoker) InvokeFormatter(context.Context, string, store.DataClass, plugins.FormatterParams) (plugins.FormatterResult, error) {
	return plugins.FormatterResult{}, nil
}
func (r *recordingPluginInvoker) InvokeReviewer(context.Context, string, store.DataClass, plugins.ReviewerParams, ...plugins.LLMCallContext) (plugins.ReviewerResult, error) {
	return plugins.ReviewerResult{}, nil
}
func (r *recordingPluginInvoker) InvokeSnippetList(context.Context, string, store.DataClass) (plugins.SnippetListResult, error) {
	return plugins.SnippetListResult{}, nil
}
func (r *recordingPluginInvoker) InvokeSnippetExpand(context.Context, string, store.DataClass, plugins.SnippetExpandParams) (plugins.SnippetExpandResult, error) {
	return plugins.SnippetExpandResult{}, nil
}
func (r *recordingPluginInvoker) InvokeGuidePack(context.Context, string, store.DataClass, plugins.GuidePackExportParams) (plugins.GuidePackExportResult, error) {
	return plugins.GuidePackExportResult{}, nil
}
func (r *recordingPluginInvoker) InvokeGrader(context.Context, string, store.DataClass, plugins.GraderParams, ...plugins.LLMCallContext) (plugins.GraderResult, error) {
	return plugins.GraderResult{Result: "pass", Reason: "ok"}, nil
}
func (r *recordingPluginInvoker) InvokeLens(context.Context, string, store.DataClass, plugins.LensParams, ...plugins.LLMCallContext) (plugins.LensResult, error) {
	return plugins.LensResult{}, nil
}
func (r *recordingPluginInvoker) InvokeStoragePush(context.Context, string, store.DataClass, plugins.StoragePushParams, bool) (plugins.StoragePushResult, error) {
	return plugins.StoragePushResult{}, nil
}
func (r *recordingPluginInvoker) InvokeStoragePull(context.Context, string, store.DataClass, plugins.StoragePullParams) (plugins.StoragePullResult, error) {
	return plugins.StoragePullResult{}, nil
}
func (r *recordingPluginInvoker) InvokeStorageList(context.Context, string, store.DataClass) (plugins.StorageListResult, error) {
	return plugins.StorageListResult{}, nil
}
func (r *recordingPluginInvoker) InvokeRedactor(context.Context, string, plugins.RedactorParams) (plugins.RedactorResult, error) {
	return plugins.RedactorResult{}, nil
}
func (r *recordingPluginInvoker) BroadcastEvent(_ context.Context, eventName string, dataClass store.DataClass, payload any) ([]plugins.EventDispatchResult, error) {
	r.mu.Lock()
	r.events = append(r.events, recordedPluginEvent{
		Name:      eventName,
		DataClass: dataClass,
		Payload:   payload,
	})
	r.mu.Unlock()
	return nil, nil
}
func (r *recordingPluginInvoker) snapshot() []recordedPluginEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]recordedPluginEvent, len(r.events))
	copy(out, r.events)
	return out
}

type engineTestHarness struct {
	st      *store.Store
	gate    *egress.Gate
	reg     *runners.Registry
	dataDir string
	proj    store.Project
	verA    string
	verB    string
}

func newEngineTestHarness(t *testing.T, class store.DataClass) *engineTestHarness {
	t.Helper()
	ctx := context.Background()
	dataDir := t.TempDir()
	st, err := store.OpenMemory(filepath.Join(dataDir, "blobs"))
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	gate := &egress.Gate{Audit: st}
	proj, err := st.CreateProject(ctx, "test-project", class)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	repA, err := diff.ImportInlineFiles(ctx, st, proj.ID, diff.KindSkill, map[string][]byte{
		"SKILL.md": []byte("---\nname: demo-skill\ndescription: v1\n---\n\nAlways answer concisely.\n"),
	}, "", "v1", diff.OriginImport, "", false)
	if err != nil {
		t.Fatalf("ImportInlineFiles A: %v", err)
	}
	repB, err := diff.ImportInlineFiles(ctx, st, proj.ID, diff.KindSkill, map[string][]byte{
		"SKILL.md": []byte("---\nname: demo-skill\ndescription: v2\n---\n\nAlways answer concisely and include SUMMARY_OK.\n"),
	}, repA.VersionID, "v2", diff.OriginEdit, "", false)
	if err != nil {
		t.Fatalf("ImportInlineFiles B: %v", err)
	}

	return &engineTestHarness{
		st:      st,
		gate:    gate,
		reg:     runners.NewRegistry(),
		dataDir: dataDir,
		proj:    proj,
		verA:    repA.VersionID,
		verB:    repB.VersionID,
	}
}

func createRegexCase(t *testing.T, st *store.Store, projectID, suite, message, mustPattern string) store.Case {
	t.Helper()
	ctx := context.Background()
	msgBlob, _, err := st.Blobs().Put([]byte(message))
	if err != nil {
		t.Fatalf("put message blob: %v", err)
	}
	inputsBlob, _, err := st.Blobs().Put([]byte{})
	if err != nil {
		t.Fatalf("put inputs blob: %v", err)
	}
	cfgJSON, _ := json.Marshal(grade.RegexGraderConfig{
		Target: "reply",
		Must:   []string{mustPattern},
	})
	gradersBytes, err := grade.EncodeGraderSpecs([]grade.GraderSpec{{
		ID:     "g-regex",
		Kind:   grade.KindRegex,
		Config: cfgJSON,
	}})
	if err != nil {
		t.Fatalf("EncodeGraderSpecs: %v", err)
	}
	gradersBlob, _, err := st.Blobs().Put(gradersBytes)
	if err != nil {
		t.Fatalf("put graders blob: %v", err)
	}
	c := store.Case{
		ID:             grade.ComputeCaseID(msgBlob, "", inputsBlob, gradersBlob),
		Suite:          suite,
		MessageBlob:    msgBlob,
		InputsManifest: inputsBlob,
		GradersBlob:    gradersBlob,
	}
	if err := st.PutCase(ctx, c, projectID); err != nil {
		t.Fatalf("PutCase: %v", err)
	}
	return c
}

func TestExperimentCriteriaInterleaveCostCapResumeCancel(t *testing.T) {
	ctx := context.Background()

	t.Run("empty_criteria_and_d09_controlled_api_key_refused", func(t *testing.T) {
		h := newEngineTestHarness(t, store.ClassShareable)
		fake := runners.NewFakeRunner()
		h.reg.Register(fake)

		// Also register a real ClaudeAPIRunner with an empty MemoryKeychain to verify D-09 enforcement.
		emptySec := secrets.NewStore(secrets.NewMemoryKeychain(), "zoorompt-test")
		apiRunner := runners.NewClaudeAPIRunner(runners.ClaudeAPIConfig{
			Store:   h.st,
			Gate:    h.gate,
			Secrets: emptySec,
		})
		h.reg.Register(apiRunner)

		eng, err := New(Config{
			Store:       h.st,
			Gate:        h.gate,
			Runners:     h.reg,
			DataDir:     h.dataDir,
			Concurrency: 2,
		})
		if err != nil {
			t.Fatalf("New engine: %v", err)
		}

		c1 := createRegexCase(t, h.st, h.proj.ID, "suite-a", "check criteria", "OK")

		// 1. Completely empty criteria -> ErrCriteriaRequired (F-09).
		_, err = eng.CreateExperiment(ctx, CreateExperimentRequest{
			ProjectID:   h.proj.ID,
			AVersionID:  h.verA,
			BVersionID:  h.verB,
			CaseIDs:     []string{c1.ID},
			Criteria:    Criteria{},
			RunsPerCase: 1,
			CostCap:     5.0,
			Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
		})
		if !errors.Is(err, ErrCriteriaRequired) {
			t.Fatalf("expected ErrCriteriaRequired for empty criteria, got %v", err)
		}

		// 2. Question without PassLine -> ErrCriteriaRequired.
		_, err = eng.CreateExperiment(ctx, CreateExperimentRequest{
			ProjectID:   h.proj.ID,
			AVersionID:  h.verA,
			BVersionID:  h.verB,
			CaseIDs:     []string{c1.ID},
			Criteria:    Criteria{Question: "Does B improve formatting?"},
			RunsPerCase: 1,
			CostCap:     5.0,
			Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
		})
		if !errors.Is(err, ErrCriteriaRequired) {
			t.Fatalf("expected ErrCriteriaRequired when PassLine empty, got %v", err)
		}

		// 3. Controlled mode without API key on ClaudeAPIRunner -> ErrAPIKeyRequiredForControlled (D-09).
		_, err = eng.CreateExperiment(ctx, CreateExperimentRequest{
			ProjectID:   h.proj.ID,
			AVersionID:  h.verA,
			BVersionID:  h.verB,
			CaseIDs:     []string{c1.ID},
			Criteria:    Criteria{Question: "Does B pass?", PassLine: "B wins on c1"},
			RunsPerCase: 1,
			CostCap:     5.0,
			Environment: EnvironmentSpec{Runner: runners.RunnerClaudeAPI, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
		})
		if !errors.Is(err, ErrAPIKeyRequiredForControlled) {
			t.Fatalf("expected ErrAPIKeyRequiredForControlled (D-09) without API key, got %v", err)
		}

		// 4. Controlled mode with oauth explicitly -> ErrAPIKeyRequiredForControlled (D-09).
		_, err = eng.CreateExperiment(ctx, CreateExperimentRequest{
			ProjectID:   h.proj.ID,
			AVersionID:  h.verA,
			BVersionID:  h.verB,
			CaseIDs:     []string{c1.ID},
			Criteria:    Criteria{Question: "Does B pass?", PassLine: "B wins on c1"},
			RunsPerCase: 1,
			CostCap:     5.0,
			Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeOAuth, Model: "claude-sonnet-4-6"},
		})
		if !errors.Is(err, ErrAPIKeyRequiredForControlled) {
			t.Fatalf("expected ErrAPIKeyRequiredForControlled for controlled+oauth, got %v", err)
		}
	})

	t.Run("interleaving_order_shared_slot_telemetry_and_cleaned_plugin_events", func(t *testing.T) {
		h := newEngineTestHarness(t, store.ClassShareable)
		fake := runners.NewFakeRunner()
		fake.Store = h.st
		fake.OnRun = func(_ context.Context, p runners.Prepared, sink runners.EventSink) (runners.RunResult, error) {
			isArmB := p.Spec.PromptVersionID == h.verB
			reply := "plain output without token"
			if isArmB {
				reply = "SUMMARY_OK output from arm B"
			}
			ct := store.RunContextTurn{
				TurnSeq:          1,
				SystemPromptHash: store.HashBytes([]byte("sys")),
				ToolsHash:        store.HashBytes([]byte("tools")),
				MessagesBlob:     store.HashBytes([]byte("[]")),
				SegmentsJSON:     `[{"kind":"user_input","bytes":10,"estTokens":3}]`,
				TokensIn:         120,
				TokensOut:        30,
				RecordedAt:       store.NowRFC3339(),
			}
			sink.OnContextTurn(ct)
			step := store.TraceStep{
				StepSeq: 1,
				TurnSeq: 1,
				Kind:    "final_answer",
				Title:   "Final Answer",
				Summary: reply,
			}
			sink.OnTraceStep(step)

			return runners.RunResult{
				RunID:                p.RunID,
				Status:               runners.StatusPassed,
				RequestedModel:       p.Spec.Model,
				AnsweredModels:       []string{p.Spec.Model},
				FinalReply:           reply,
				RawTrace:             []byte(`{"type":"system","subtype":"init","cwd":"/Users/alice/secret"}` + "\n"),
				CleanedTrace:         []byte(`[{"type":"assistant","text":"clean"}]`),
				Stderr:               []byte("internal stderr debug"),
				WrittenFiles:         map[string][]byte{"report.txt": []byte("hello")},
				Steps:                []store.TraceStep{step},
				ContextTurns:         []store.RunContextTurn{ct},
				ContextCaptureStatus: runners.ContextCaptureFull,
				SystemPromptHash:     ct.SystemPromptHash,
				ToolsHash:            ct.ToolsHash,
				CostUSD:              0.02,
				CostSource:           runners.CostSourceReported,
				TokensIn:             120,
				TokensOut:            30,
				DurationMS:           5,
				Environment:          p.Environment,
			}, nil
		}
		h.reg.Register(fake)

		recPlugins := &recordingPluginInvoker{}
		var telMu sync.Mutex
		var statusEvs []ExperimentStatusTelemetry
		var contextTurns int
		var traceSteps int
		var runCompleteds int
		var verdictUpdates int

		eng, err := New(Config{
			Store:       h.st,
			Gate:        h.gate,
			Runners:     h.reg,
			Plugins:     recPlugins,
			DataDir:     h.dataDir,
			Concurrency: 2,
			Telemetry: TelemetryHook{
				OnExperimentStatus: func(ev ExperimentStatusTelemetry) {
					telMu.Lock()
					statusEvs = append(statusEvs, ev)
					telMu.Unlock()
				},
				OnContextTurn: func(string, string, store.RunContextTurn) {
					telMu.Lock()
					contextTurns++
					telMu.Unlock()
				},
				OnTraceStep: func(string, string, store.TraceStep) {
					telMu.Lock()
					traceSteps++
					telMu.Unlock()
				},
				OnRunCompleted: func(RunCompletedTelemetry) {
					telMu.Lock()
					runCompleteds++
					telMu.Unlock()
				},
				OnVerdictUpdated: func(string, []store.Verdict, bool) {
					telMu.Lock()
					verdictUpdates++
					telMu.Unlock()
				},
			},
		})
		if err != nil {
			t.Fatalf("New engine: %v", err)
		}

		c0 := createRegexCase(t, h.st, h.proj.ID, "case-0", "run case 0", "SUMMARY_OK")
		c1 := createRegexCase(t, h.st, h.proj.ID, "case-1", "run case 1", "SUMMARY_OK")
		caseIDs := []string{c0.ID, c1.ID}

		// Estimate pre-run with D-09 confound check against oauth baseline & INF-05 power.
		oauthBaseline := store.Environment{
			Runner:   runners.RunnerFake,
			Mode:     runners.ModeHarness,
			AuthMode: runners.AuthModeOAuth,
			Model:    "claude-sonnet-4-6",
		}
		est, err := eng.EstimateExperiment(ctx, EstimateRequest{
			ProjectID:          h.proj.ID,
			AVersionID:         h.verA,
			BVersionID:         h.verB,
			CaseIDs:            caseIDs,
			RunsPerCase:        3,
			Environment:        EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
			CompareEnvironment: &oauthBaseline,
		})
		if err != nil {
			t.Fatalf("EstimateExperiment: %v", err)
		}
		if est.TotalRuns != 12 {
			t.Fatalf("expected TotalRuns=12, got %d", est.TotalRuns)
		}
		if est.EstimateSource != runners.CostSourcePriceTable || est.TotalEstimateUSD <= 0 {
			t.Fatalf("expected positive price_table estimate, got source=%s total=%f", est.EstimateSource, est.TotalEstimateUSD)
		}
		if !est.AuthModeConfound || !strings.Contains(est.AuthModeConfoundWarning, "D-09") {
			t.Fatalf("expected D-09 cross-auth_mode confound warning, got confound=%v warn=%q", est.AuthModeConfound, est.AuthModeConfoundWarning)
		}
		if est.RecommendedRepeats <= 0 {
			t.Fatalf("expected INF-05 RecommendedRepeats > 0, got %d", est.RecommendedRepeats)
		}

		exp, err := eng.CreateExperiment(ctx, CreateExperimentRequest{
			ProjectID:   h.proj.ID,
			AVersionID:  h.verA,
			BVersionID:  h.verB,
			CaseIDs:     caseIDs,
			Criteria:    Criteria{Question: "Does v2 emit SUMMARY_OK?", PassLine: "B wins on all target cases"},
			RunsPerCase: 3,
			CostCap:     5.0,
			Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
		})
		if err != nil {
			t.Fatalf("CreateExperiment: %v", err)
		}

		outcome, err := eng.RunExperimentSync(ctx, exp.ID)
		if err != nil {
			t.Fatalf("RunExperimentSync: %v", err)
		}
		if outcome.Status != "completed" {
			t.Fatalf("expected status=completed, got %s", outcome.Status)
		}
		if len(outcome.Runs) != 12 {
			t.Fatalf("expected 12 runs, got %d", len(outcome.Runs))
		}
		if !outcome.AdoptionAllowed {
			t.Fatalf("expected adoptionAllowed=true when Arm B wins 3/3 vs 0/3 on both cases")
		}

		// Verify exact (caseIdx + rep) % 2 interleaving AND identical slot-k per pair (02-design.md §5.4/§6.2).
		_, _, expCases, err := h.st.GetExperiment(ctx, exp.ID)
		if err != nil {
			t.Fatalf("GetExperiment: %v", err)
		}
		caseIndexByID := make(map[string]int, len(expCases))
		for idx, ec := range expCases {
			caseIndexByID[ec.CaseID] = idx
		}

		callsByRunID := make(map[string]runners.FakeCall)
		for _, c := range fake.RecordedCalls() {
			callsByRunID[c.RunID] = c
		}

		type pairKey struct {
			caseID string
			rep    int
		}
		pairRuns := make(map[pairKey]map[string]store.Run)
		for _, r := range outcome.Runs {
			pk := pairKey{caseID: r.CaseID, rep: r.Repeat}
			if pairRuns[pk] == nil {
				pairRuns[pk] = make(map[string]store.Run)
			}
			pairRuns[pk][r.Arm] = r
		}

		for pk, arms := range pairRuns {
			rA, okA := arms["A"]
			rB, okB := arms["B"]
			if !okA || !okB {
				t.Fatalf("missing arm in pair %+v", pk)
			}
			// Identical slot & identical physical slot-k directory paths across arms A and B!
			if rA.Slot != rB.Slot {
				t.Errorf("pair %+v executed on different slots: A=%d B=%d", pk, rA.Slot, rB.Slot)
			}
			cA := callsByRunID[rA.ID]
			cB := callsByRunID[rB.ID]
			if cA.SlotDir != cB.SlotDir || cA.WorkDir != cB.WorkDir || !strings.Contains(cA.SlotDir, "slot-") {
				t.Errorf("pair %+v slot paths differed: A=(%s,%s) B=(%s,%s)", pk, cA.SlotDir, cA.WorkDir, cB.SlotDir, cB.WorkDir)
			}

			caseIdx := caseIndexByID[pk.caseID]
			if (caseIdx+pk.rep)%2 == 0 {
				if !(rA.Order < rB.Order) {
					t.Errorf("pair (caseIdx=%d, rep=%d) even sum expected A before B, got order A=%d B=%d", caseIdx, pk.rep, rA.Order, rB.Order)
				}
			} else {
				if !(rB.Order < rA.Order) {
					t.Errorf("pair (caseIdx=%d, rep=%d) odd sum expected B before A, got order A=%d B=%d", caseIdx, pk.rep, rA.Order, rB.Order)
				}
			}
		}

		// Verify telemetry hooks fired for status, turns, steps, run completions, and verdicts.
		telMu.Lock()
		if len(statusEvs) < 2 || contextTurns != 12 || traceSteps != 12 || runCompleteds != 12 || verdictUpdates != 1 {
			t.Errorf("unexpected telemetry counts: status=%d turns=%d steps=%d runs=%d verdicts=%d",
				len(statusEvs), contextTurns, traceSteps, runCompleteds, verdictUpdates)
		}
		telMu.Unlock()

		// Verify plugin events: 1 experiment.before, 12 run.completed (cleaned blobs only!), 1 experiment.completed.
		var beforeCnt, runDoneCnt, expDoneCnt int
		for _, ev := range recPlugins.snapshot() {
			switch ev.Name {
			case plugins.EventExperimentBefore:
				beforeCnt++
			case plugins.EventRunCompleted:
				runDoneCnt++
				p, ok := ev.Payload.(plugins.RunCompletedEventPayload)
				if !ok {
					t.Fatalf("expected typed RunCompletedEventPayload, got %T", ev.Payload)
				}
				if p.ReplyBlob == "" || p.CleanedTraceBlob == "" || len(p.WrittenFiles) != 1 {
					t.Errorf("expected cleaned artifacts in run.completed, got %+v", p)
				}
				rawPayload, _ := json.Marshal(p)
				rawStr := string(rawPayload)
				if strings.Contains(rawStr, "stderr") || strings.Contains(rawStr, "rawTrace") || strings.Contains(rawStr, "loadedList") {
					t.Errorf("F-32/D-10a violation: forbidden raw artifact key in run.completed payload: %s", rawStr)
				}
			case plugins.EventExperimentCompleted:
				expDoneCnt++
			}
		}
		if beforeCnt != 1 || runDoneCnt != 12 || expDoneCnt != 1 {
			t.Errorf("expected plugin events (before=1, run.completed=12, exp.completed=1), got (%d, %d, %d)",
				beforeCnt, runDoneCnt, expDoneCnt)
		}

		// Verify subsequent EstimateExperiment picks up historical mean ($0.02/run)!
		est2, err := eng.EstimateExperiment(ctx, EstimateRequest{
			ProjectID:   h.proj.ID,
			CaseIDs:     caseIDs,
			RunsPerCase: 1,
			Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
		})
		if err != nil {
			t.Fatalf("second EstimateExperiment: %v", err)
		}
		if est2.EstimateSource != "historical" || est2.HistoricalSampleCount != 12 {
			t.Fatalf("expected historical estimate with 12 samples, got source=%s count=%d", est2.EstimateSource, est2.HistoricalSampleCount)
		}
		if est2.PerRunEstimateUSD < 0.019 || est2.PerRunEstimateUSD > 0.021 {
			t.Fatalf("expected historical mean ~$0.02/run, got %f", est2.PerRunEstimateUSD)
		}
	})

	t.Run("mid_experiment_runner_version_drift_marks_env_failed_fingerprint_mismatch", func(t *testing.T) {
		h := newEngineTestHarness(t, store.ClassShareable)
		fake := runners.NewFakeRunner()
		fake.Store = h.st
		var callCount int
		var mu sync.Mutex
		fake.OnRun = func(_ context.Context, p runners.Prepared, _ runners.EventSink) (runners.RunResult, error) {
			mu.Lock()
			callCount++
			n := callCount
			mu.Unlock()
			// Simulate mid-experiment CLI update immediately after first run executes!
			if n == 1 {
				fake.SetVersion("fake-2.0.0")
			}
			return runners.RunResult{
				RunID:                p.RunID,
				Status:               runners.StatusPassed,
				RequestedModel:       p.Spec.Model,
				AnsweredModels:       []string{p.Spec.Model},
				FinalReply:           "SUMMARY_OK",
				ContextCaptureStatus: runners.ContextCaptureFull,
				CostUSD:              0.01,
				CostSource:           runners.CostSourceReported,
				Environment:          p.Environment,
			}, nil
		}
		h.reg.Register(fake)

		eng, err := New(Config{
			Store:       h.st,
			Gate:        h.gate,
			Runners:     h.reg,
			DataDir:     h.dataDir,
			Concurrency: 1,
		})
		if err != nil {
			t.Fatalf("New engine: %v", err)
		}

		c1 := createRegexCase(t, h.st, h.proj.ID, "drift-case", "check drift", "SUMMARY_OK")
		exp, err := eng.CreateExperiment(ctx, CreateExperimentRequest{
			ProjectID:   h.proj.ID,
			AVersionID:  h.verA,
			BVersionID:  h.verB,
			CaseIDs:     []string{c1.ID},
			Criteria:    Criteria{Question: "Detect version drift?", PassLine: "Drift is env_failed"},
			RunsPerCase: 2,
			CostCap:     5.0,
			Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
		})
		if err != nil {
			t.Fatalf("CreateExperiment: %v", err)
		}

		outcome, err := eng.RunExperimentSync(ctx, exp.ID)
		if err != nil {
			t.Fatalf("RunExperimentSync: %v", err)
		}
		if outcome.Status != "completed" {
			t.Fatalf("expected completed status, got %s", outcome.Status)
		}
		if len(outcome.Runs) != 4 {
			t.Fatalf("expected 4 runs, got %d", len(outcome.Runs))
		}
		if outcome.EnvFailures != 3 {
			t.Fatalf("expected 3 env_failed runs after version drift on run 1, got %d", outcome.EnvFailures)
		}
		for i := 1; i < len(outcome.Runs); i++ {
			r := outcome.Runs[i]
			if r.Status != runners.StatusEnvFailed {
				t.Errorf("run %d expected status=env_failed, got %s", i, r.Status)
			}
			if !strings.Contains(r.EnvFailureReason, "fingerprint_mismatch") {
				t.Errorf("run %d expected fingerprint_mismatch reason, got %q", i, r.EnvFailureReason)
			}
		}
		// Verdict denominator MUST exclude env_failed runs (nA=1, nB=0, env_failures=3).
		var foundCaseVerdict bool
		for _, v := range outcome.Verdicts {
			if v.GraderID == "" {
				foundCaseVerdict = true
				if v.EnvFailures != 3 || v.NA != 1 || v.NB != 0 {
					t.Errorf("expected case verdict (nA=1, nB=0, envFailures=3), got %+v", v)
				}
			}
		}
		if !foundCaseVerdict {
			t.Fatalf("expected case-level verdict persisted")
		}
	})

	t.Run("cost_cap_pause_and_resume_via_le01_zero_updates_and_le02_terminal_verdicts", func(t *testing.T) {
		h := newEngineTestHarness(t, store.ClassShareable)
		fake := runners.NewFakeRunner()
		fake.Store = h.st
		fake.OnRun = func(_ context.Context, p runners.Prepared, _ runners.EventSink) (runners.RunResult, error) {
			reply := "no"
			if p.Spec.PromptVersionID == h.verB {
				reply = "SUMMARY_OK"
			}
			return runners.RunResult{
				RunID:                p.RunID,
				Status:               runners.StatusPassed,
				RequestedModel:       p.Spec.Model,
				AnsweredModels:       []string{p.Spec.Model},
				FinalReply:           reply,
				ContextCaptureStatus: runners.ContextCaptureFull,
				CostUSD:              0.40,
				CostSource:           runners.CostSourceReported,
				Environment:          p.Environment,
			}, nil
		}
		h.reg.Register(fake)

		eng, err := New(Config{
			Store:       h.st,
			Gate:        h.gate,
			Runners:     h.reg,
			DataDir:     h.dataDir,
			Concurrency: 1,
		})
		if err != nil {
			t.Fatalf("New engine: %v", err)
		}

		c1 := createRegexCase(t, h.st, h.proj.ID, "cap-case", "check cap", "SUMMARY_OK")
		exp, err := eng.CreateExperiment(ctx, CreateExperimentRequest{
			ProjectID:   h.proj.ID,
			AVersionID:  h.verA,
			BVersionID:  h.verB,
			CaseIDs:     []string{c1.ID},
			Criteria:    Criteria{Question: "Does cost cap pause & resume?", PassLine: "B wins 2/2"},
			RunsPerCase: 2, // 2 pairs = 4 runs * $0.40 = $1.60 total
			CostCap:     0.90,
			Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
		})
		if err != nil {
			t.Fatalf("CreateExperiment: %v", err)
		}

		// First run executes Pair 0 ($0.80) and pauses cleanly before Pair 1 ($0.80 + $0.80 > $0.90).
		out1, err := eng.RunExperimentSync(ctx, exp.ID)
		if err != nil {
			t.Fatalf("RunExperimentSync: %v", err)
		}
		if out1.Status != "paused_cost_cap" {
			t.Fatalf("expected paused_cost_cap, got %s", out1.Status)
		}
		if len(out1.Runs) != 2 {
			t.Fatalf("expected 2 runs before pause, got %d", len(out1.Runs))
		}
		// LE-02: NO verdicts persisted while non-terminal.
		verdictsWhilePaused, err := h.st.ListExperimentVerdicts(ctx, exp.ID)
		if err != nil {
			t.Fatalf("ListExperimentVerdicts: %v", err)
		}
		if len(verdictsWhilePaused) != 0 {
			t.Fatalf("LE-02 violation: expected 0 verdicts while paused_cost_cap, got %d", len(verdictsWhilePaused))
		}

		// Resume with non-increased cap MUST fail.
		if err := eng.ResumeExperiment(ctx, exp.ID, 0.90); !errors.Is(err, ErrCostCapNotIncreased) {
			t.Fatalf("expected ErrCostCapNotIncreased, got %v", err)
		}

		// Resume with raised cap ($2.00) via LE-01 append-only experiment_event!
		if err := eng.ResumeExperiment(ctx, exp.ID, 2.00); err != nil {
			t.Fatalf("ResumeExperiment: %v", err)
		}

		state, err := h.st.GetEffectiveExperimentState(ctx, exp.ID)
		if err != nil {
			t.Fatalf("GetEffectiveExperimentState: %v", err)
		}
		if state.Status != "completed" || state.EffectiveCostCap != 2.00 {
			t.Fatalf("expected completed with effective cap 2.00, got %+v", state)
		}

		// Verify append-only event history (draft -> running -> paused_cost_cap -> running(2.00) -> completed).
		events, err := h.st.ListExperimentEvents(ctx, exp.ID)
		if err != nil {
			t.Fatalf("ListExperimentEvents: %v", err)
		}
		wantStatuses := []string{"draft", "running", "paused_cost_cap", "running", "completed"}
		if len(events) != len(wantStatuses) {
			t.Fatalf("expected %d events, got %d: %+v", len(wantStatuses), len(events), events)
		}
		for i, want := range wantStatuses {
			if events[i].Status != want {
				t.Errorf("event[%d] expected status=%s, got %s", i, want, events[i].Status)
			}
		}
		if events[3].CostCap == nil || *events[3].CostCap != 2.00 {
			t.Errorf("expected resume event cost_cap=2.00 (LE-01), got %+v", events[3].CostCap)
		}

		// Verify total committed runs == 4 (no duplicate Pair 0 execution) and Pair 1 ran [B, A].
		allRuns, err := h.st.ListExperimentRuns(ctx, exp.ID)
		if err != nil {
			t.Fatalf("ListExperimentRuns: %v", err)
		}
		if len(allRuns) != 4 {
			t.Fatalf("expected exactly 4 runs after resume, got %d", len(allRuns))
		}
		if allRuns[2].Arm != "B" || allRuns[3].Arm != "A" {
			t.Errorf("expected Pair 1 after resume to run [B, A], got [%s, %s]", allRuns[2].Arm, allRuns[3].Arm)
		}

		// Verify LE-02 terminal verdicts persisted once (1 case verdict + 1 grader verdict = 2 rows).
		finalVerdicts, err := h.st.ListExperimentVerdicts(ctx, exp.ID)
		if err != nil {
			t.Fatalf("ListExperimentVerdicts: %v", err)
		}
		if len(finalVerdicts) != 2 {
			t.Fatalf("expected 2 verdict rows (case + g-regex), got %d: %+v", len(finalVerdicts), finalVerdicts)
		}
		if finalVerdicts[0].GraderID != "" || finalVerdicts[0].Result != grade.VerdictBWins || finalVerdicts[0].KA != 0 || finalVerdicts[0].KB != 2 {
			t.Errorf("unexpected case verdict: %+v", finalVerdicts[0])
		}
	})

	t.Run("cancel_and_emergency_stop_kill_process_groups_and_audit_inf04", func(t *testing.T) {
		h := newEngineTestHarness(t, store.ClassShareable)

		// Helper creating a runner that spawns a real isolated sleep child process group (INF-04).
		spawnStarted := make(chan int, 4)
		fake := runners.NewFakeRunner()
		fake.Store = h.st
		fake.OnRun = func(runCtx context.Context, p runners.Prepared, sink runners.EventSink) (runners.RunResult, error) {
			cmd := exec.Command("/bin/sh", "-c", "sleep 30")
			osx.ConfigureProcessGroup(cmd)
			if err := cmd.Start(); err != nil {
				return runners.RunResult{}, err
			}
			pid := cmd.Process.Pid
			sink.OnProcessStart(pid)
			spawnStarted <- pid

			waitCh := make(chan error, 1)
			go func() { waitCh <- cmd.Wait() }()

			select {
			case <-runCtx.Done():
				_ = osx.KillProcessGroup(pid)
				<-waitCh
				return runners.RunResult{
					RunID:          p.RunID,
					Status:         runners.StatusCancelled,
					RequestedModel: p.Spec.Model,
					Environment:    p.Environment,
					Err:            runCtx.Err(),
				}, nil
			case err := <-waitCh:
				return runners.RunResult{
					RunID:          p.RunID,
					Status:         runners.StatusPassed,
					RequestedModel: p.Spec.Model,
					Environment:    p.Environment,
					Err:            err,
				}, nil
			}
		}
		h.reg.Register(fake)

		eng, err := New(Config{
			Store:       h.st,
			Gate:        h.gate,
			Runners:     h.reg,
			DataDir:     h.dataDir,
			Concurrency: 2,
		})
		if err != nil {
			t.Fatalf("New engine: %v", err)
		}

		c1 := createRegexCase(t, h.st, h.proj.ID, "cancel-case", "slow task", "OK")

		// 1. CancelExperiment kills active child process group and appends cancelled event.
		exp1, err := eng.CreateExperiment(ctx, CreateExperimentRequest{
			ProjectID:   h.proj.ID,
			AVersionID:  h.verA,
			BVersionID:  h.verB,
			CaseIDs:     []string{c1.ID},
			Criteria:    Criteria{Question: "Test cancel", PassLine: "Cancels cleanly"},
			RunsPerCase: 1,
			CostCap:     5.0,
			Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
		})
		if err != nil {
			t.Fatalf("CreateExperiment 1: %v", err)
		}
		if err := eng.StartExperiment(ctx, exp1.ID); err != nil {
			t.Fatalf("StartExperiment 1: %v", err)
		}
		pid1 := <-spawnStarted

		if err := eng.CancelExperiment(ctx, exp1.ID); err != nil {
			t.Fatalf("CancelExperiment: %v", err)
		}
		state1, err := h.st.GetEffectiveExperimentState(ctx, exp1.ID)
		if err != nil {
			t.Fatalf("GetEffectiveExperimentState 1: %v", err)
		}
		if state1.Status != "cancelled" {
			t.Fatalf("expected cancelled state, got %s", state1.Status)
		}
		// Confirm child process group is gone (signal 0 returns ESRCH).
		if err := syscall.Kill(-pid1, 0); !errors.Is(err, syscall.ESRCH) {
			t.Errorf("expected child process group %d to be killed, got err=%v", pid1, err)
		}

		// 2. EmergencyStopAll kills BOTH an active experiment AND an active exploratory run + audits!
		exp2, err := eng.CreateExperiment(ctx, CreateExperimentRequest{
			ProjectID:   h.proj.ID,
			AVersionID:  h.verA,
			BVersionID:  h.verB,
			CaseIDs:     []string{c1.ID},
			Criteria:    Criteria{Question: "Test emergency stop", PassLine: "Stops immediately"},
			RunsPerCase: 1,
			CostCap:     5.0,
			Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
		})
		if err != nil {
			t.Fatalf("CreateExperiment 2: %v", err)
		}
		if err := eng.StartExperiment(ctx, exp2.ID); err != nil {
			t.Fatalf("StartExperiment 2: %v", err)
		}

		playDone := make(chan error, 1)
		go func() {
			_, runErr := eng.RunExploratory(ctx, ExploratoryRequest{
				ProjectID:   h.proj.ID,
				VersionID:   h.verA,
				Message:     "slow playground run",
				Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
			})
			playDone <- runErr
		}()

		pidA := <-spawnStarted
		pidB := <-spawnStarted

		killedCount := eng.EmergencyStopAll(ctx)
		if killedCount != 2 {
			t.Fatalf("expected EmergencyStopAll to stop 2 active executions (experiment + exploratory), got %d", killedCount)
		}

		select {
		case <-playDone:
		case <-time.After(3 * time.Second):
			t.Fatalf("exploratory run did not exit after EmergencyStopAll")
		}

		if eng.ActiveCount() != 0 {
			t.Fatalf("expected 0 active executions after EmergencyStopAll, got %d", eng.ActiveCount())
		}
		for _, pid := range []int{pidA, pidB} {
			if err := syscall.Kill(-pid, 0); !errors.Is(err, syscall.ESRCH) {
				t.Errorf("expected process group %d killed by EmergencyStopAll, got err=%v", pid, err)
			}
		}

		// Verify machine-local audit row recorded emergency_stop_all (INF-04).
		audits, err := h.st.QueryAudit(ctx, 100)
		if err != nil {
			t.Fatalf("QueryAudit: %v", err)
		}
		var foundStopAudit bool
		for _, a := range audits {
			if a.Action == "emergency_stop_all" && a.Outcome == "stopped" {
				foundStopAudit = true
				break
			}
		}
		if !foundStopAudit {
			t.Fatalf("expected emergency_stop_all audit row, got %+v", audits)
		}

		// 3. Startup orphan slot cleanup (INF-04).
		orphanPriv := filepath.Join(h.dataDir, "runs", "slot-0", "work", "private")
		if err := os.MkdirAll(orphanPriv, 0o700); err != nil {
			t.Fatalf("mkdir orphan slot: %v", err)
		}
		if err := os.WriteFile(filepath.Join(orphanPriv, "secret.txt"), []byte("top-secret"), 0o600); err != nil {
			t.Fatalf("write orphan secret: %v", err)
		}
		cleaned, err := eng.CleanupOrphanSlots()
		if err != nil {
			t.Fatalf("CleanupOrphanSlots: %v", err)
		}
		if len(cleaned) != 1 || cleaned[0] != "slot-0" {
			t.Fatalf("expected slot-0 cleaned, got %v", cleaned)
		}
	})

	t.Run("golden_env_fail_stream_denied_allowed_command_find_f12", func(t *testing.T) {
		h := newEngineTestHarness(t, store.ClassShareable)
		envFailRaw, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "trace", "env_fail_stream.jsonl"))
		if err != nil {
			t.Fatalf("read env_fail_stream.jsonl fixture: %v", err)
		}
		fake := runners.NewFakeRunner(runners.FakeScript{
			StreamJSON: envFailRaw,
			CostUSD:    0.01,
		})
		fake.Store = h.st
		h.reg.Register(fake)

		eng, err := New(Config{
			Store:       h.st,
			Gate:        h.gate,
			Runners:     h.reg,
			DataDir:     h.dataDir,
			Concurrency: 1,
		})
		if err != nil {
			t.Fatalf("New engine: %v", err)
		}

		c1 := createRegexCase(t, h.st, h.proj.ID, "hr-j", "run find", "SUMMARY_OK")
		exp, err := eng.CreateExperiment(ctx, CreateExperimentRequest{
			ProjectID:   h.proj.ID,
			AVersionID:  h.verA,
			BVersionID:  h.verB,
			CaseIDs:     []string{c1.ID},
			Criteria:    Criteria{Question: "Does denied find classify env_failed?", PassLine: "Excluded from verdict denominator"},
			RunsPerCase: 1,
			CostCap:     5.0,
			Environment: EnvironmentSpec{
				Runner:          runners.RunnerFake,
				Mode:            runners.ModeControlled,
				AuthMode:        runners.AuthModeAPIKey,
				Model:           "claude-sonnet-4-6",
				AllowedCommands: []string{"find"},
				AllowList:       &trace.AllowListCheck{ExpectedCWD: "/slot/work"},
			},
		})
		if err != nil {
			t.Fatalf("CreateExperiment: %v", err)
		}

		outcome, err := eng.RunExperimentSync(ctx, exp.ID)
		if err != nil {
			t.Fatalf("RunExperimentSync: %v", err)
		}
		if outcome.EnvFailures != 2 {
			t.Fatalf("expected 2 env_failed runs from env_fail_stream.jsonl, got %d", outcome.EnvFailures)
		}
		for _, r := range outcome.Runs {
			if r.Status != runners.StatusEnvFailed || r.EnvFailureReason != "denied_allowed_command:find" {
				t.Errorf("expected env_failed/denied_allowed_command:find, got status=%s reason=%q", r.Status, r.EnvFailureReason)
			}
		}
	})
}

// TestEngineIsolationFromReview verifies F-18 & N-04/D-18 invariants directly on internal/engine:
//  1. ZERO imports of internal/review or internal/api.
//  2. ZERO SQL references to review / review_finding tables or review DAO methods.
//  3. ZERO SQL UPDATE statements anywhere in non-test files.
func TestEngineIsolationFromReview(t *testing.T) {
	reSQLReviewTable := regexp.MustCompile(`(?i)\b(FROM|JOIN|INTO|TABLE|UPDATE|DELETE\s+FROM)\s+["'` + "`" + `]?review["'` + "`" + `]?(\s|$|[,;(])`)
	reSQLReviewFindingTable := regexp.MustCompile(`(?i)\breview_finding\b`)
	reSQLUpdateStmt := regexp.MustCompile(`(?i)\bUPDATE\s+["'` + "`" + `]?[a-z_][a-z0-9_]*["'` + "`" + `]?\s+SET\b`)
	forbiddenSelectors := map[string]bool{
		"FindCachedReview":     true,
		"SaveReview":           true,
		"GetReviewFindings":    true,
		"ListProjectReviews":   true,
		"EffectiveReviewClass": true,
	}

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read internal/engine dir: %v", err)
	}
	fset := token.NewFileSet()
	parsed := 0
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".go") || strings.HasSuffix(ent.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, ent.Name(), nil, parser.AllErrors)
		if err != nil {
			t.Fatalf("parse %s: %v", ent.Name(), err)
		}
		parsed++

		for _, imp := range f.Imports {
			impPath, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatalf("unquote import in %s: %v", ent.Name(), err)
			}
			for _, bad := range []string{"/internal/review", "/internal/api"} {
				if strings.HasSuffix(impPath, bad) || strings.Contains(impPath, bad+"/") {
					t.Errorf("F-18 VIOLATION: %s imports forbidden package %q", ent.Name(), impPath)
				}
			}
		}

		ast.Inspect(f, func(n ast.Node) bool {
			switch node := n.(type) {
			case *ast.BasicLit:
				if node.Kind != token.STRING {
					return true
				}
				val, err := strconv.Unquote(node.Value)
				if err != nil {
					return true
				}
				if reSQLReviewFindingTable.MatchString(val) || reSQLReviewTable.MatchString(val) {
					pos := fset.Position(node.Pos())
					t.Errorf("F-18 VIOLATION: %s:%d references review SQL table: %q", pos.Filename, pos.Line, val)
				}
				if reSQLUpdateStmt.MatchString(val) {
					pos := fset.Position(node.Pos())
					t.Errorf("N-04/D-18 VIOLATION: SQL UPDATE literal in %s:%d: %q", pos.Filename, pos.Line, val)
				}
			case *ast.SelectorExpr:
				if forbiddenSelectors[node.Sel.Name] {
					pos := fset.Position(node.Pos())
					t.Errorf("F-18 VIOLATION: %s:%d calls forbidden review selector %q", pos.Filename, pos.Line, node.Sel.Name)
				}
			}
			return true
		})
	}
	if parsed == 0 {
		t.Fatalf("expected non-test .go files in internal/engine")
	}
}
