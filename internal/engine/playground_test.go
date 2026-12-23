package engine

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
)

func TestPlaygroundScenariosAndTutorialVerdictIsolation(t *testing.T) {
	ctx := context.Background()
	h := newEngineTestHarness(t, store.ClassShareable)

	armAFixture, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "trace", "arm_a_stream.jsonl"))
	if err != nil {
		t.Fatalf("read arm_a_stream.jsonl: %v", err)
	}

	fake := runners.NewFakeRunner()
	fake.Store = h.st
	fake.OnRun = func(_ context.Context, p runners.Prepared, sink runners.EventSink) (runners.RunResult, error) {
		// Emit context turn and trace step for playground/tutorial/scenario inspection.
		msgsBytes, _ := json.Marshal([]map[string]any{
			{"role": "user", "content": p.Spec.Message},
		})
		msgsBlob, _, _ := h.st.Blobs().Put(msgsBytes)
		ct := store.RunContextTurn{
			TurnSeq:          1,
			SystemPromptHash: store.HashBytes([]byte("sys-prompt")),
			ToolsHash:        store.HashBytes([]byte("tools-schema")),
			MessagesBlob:     msgsBlob,
			SegmentsJSON:     `[{"kind":"author_prompt","bytes":64,"estTokens":16},{"kind":"user_input","bytes":24,"estTokens":6}]`,
			TokensIn:         150,
			TokensCached:     20,
			TokensOut:        45,
			RecordedAt:       store.NowRFC3339(),
		}
		sink.OnContextTurn(ct)

		// Also plant a private/secret.txt inside WorkDir to verify F-10 unread deletion & exclusion!
		if p.WorkDir != "" {
			privDir := filepath.Join(p.WorkDir, "private")
			_ = os.MkdirAll(privDir, 0o700)
			_ = os.WriteFile(filepath.Join(privDir, "secret.txt"), []byte("NEVER_COLLECT_ME"), 0o600)
			_ = os.WriteFile(filepath.Join(p.WorkDir, "report.html"), []byte("<h1>Safe Report</h1>"), 0o600)
		}
		written, excl, _ := runners.CollectWorkdirFiles(p.WorkDir)

		reply := "plain response"
		if p.Spec.PromptVersionID == h.verB {
			reply = "SUMMARY_OK multi-turn=" + strings.Join(turnTexts(p.Spec.ScenarioTurns), "|")
		}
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
			WrittenFiles:         written,
			ExcludedPrivate:      excl,
			RawTrace:             armAFixture,
			CleanedTrace:         []byte(`[{"type":"assistant","text":"cleaned"}]`),
			Steps:                []store.TraceStep{step},
			ContextTurns:         []store.RunContextTurn{ct},
			ContextCaptureStatus: runners.ContextCaptureFull,
			SystemPromptHash:     ct.SystemPromptHash,
			ToolsHash:            ct.ToolsHash,
			CostUSD:              0.015,
			CostSource:           runners.CostSourceReported,
			TokensIn:             150,
			TokensCached:         20,
			TokensOut:            45,
			DurationMS:           12,
			Environment:          p.Environment,
		}, nil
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

	// 1. Run a baseline formal A/B experiment first so we can verify exploratory/tutorial runs NEVER alter its verdicts.
	formalCase := createRegexCase(t, h.st, h.proj.ID, "formal-case", "formal prompt", "SUMMARY_OK")
	formalExp, err := eng.CreateExperiment(ctx, CreateExperimentRequest{
		ProjectID:   h.proj.ID,
		AVersionID:  h.verA,
		BVersionID:  h.verB,
		CaseIDs:     []string{formalCase.ID},
		Criteria:    Criteria{Question: "Baseline A/B?", PassLine: "B wins 2/2"},
		RunsPerCase: 2,
		CostCap:     5.0,
		Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
	})
	if err != nil {
		t.Fatalf("CreateExperiment formal: %v", err)
	}
	formalOut, err := eng.RunExperimentSync(ctx, formalExp.ID)
	if err != nil {
		t.Fatalf("RunExperimentSync formal: %v", err)
	}
	if len(formalOut.Verdicts) != 2 || formalOut.Verdicts[0].Result != grade.VerdictBWins {
		t.Fatalf("unexpected formal verdicts: %+v", formalOut.Verdicts)
	}

	// 2. Exploratory Playground run (F-38, D-13): enforces cost cap, runs on slot-k, excludes private/, full context/timeline.
	_, err = eng.RunExploratory(ctx, ExploratoryRequest{
		ProjectID:   h.proj.ID,
		VersionID:   h.verA,
		Message:     "should fail cost cap",
		CostCap:     0.0001, // strictly below $0.015 historical estimate
		Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
	})
	if !errors.Is(err, ErrCostCapExceeded) {
		t.Fatalf("expected ErrCostCapExceeded on low playground cost cap, got %v", err)
	}

	playBundle, err := eng.RunExploratory(ctx, ExploratoryRequest{
		ProjectID:   h.proj.ID,
		VersionID:   h.verB,
		Message:     "explore v2 quickly",
		CostCap:     1.0,
		Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
	})
	if err != nil {
		t.Fatalf("RunExploratory: %v", err)
	}
	if playBundle.Run.RunKind != "exploratory" {
		t.Fatalf("expected run_kind=exploratory, got %s", playBundle.Run.RunKind)
	}
	if playBundle.Run.ExperimentID != "" {
		t.Fatalf("D-13 violation: exploratory run must have empty/NULL experiment_id, got %q", playBundle.Run.ExperimentID)
	}
	if playBundle.Run.ProjectID != h.proj.ID || playBundle.Run.VersionID != h.verB || playBundle.Run.EnvironmentID == "" {
		t.Fatalf("D-13 violation: exploratory run must explicitly set project_id, version_id, environment_id: %+v", playBundle.Run)
	}
	if len(playBundle.ContextTurns) != 1 || len(playBundle.TraceSteps) != 1 {
		t.Fatalf("expected full context turns and timeline steps on exploratory run, got turns=%d steps=%d",
			len(playBundle.ContextTurns), len(playBundle.TraceSteps))
	}
	// Verify private/secret.txt was NEVER stored in run_artifact while report.html was collected (F-10).
	var sawReportHTML bool
	for _, a := range playBundle.Artifacts {
		if strings.Contains(a.Path, "private") || strings.Contains(a.Path, "secret.txt") {
			t.Fatalf("F-10 violation: private file leaked into exploratory artifacts: %+v", a)
		}
		if a.Kind == "file" && a.Path == "report.html" {
			sawReportHTML = true
		}
	}
	if !sawReportHTML {
		t.Fatalf("expected report.html collected from slot-k workdir")
	}

	// Verify exploratory run persisted in SQLite and round-trips via ListProjectExploratoryRuns.
	explRuns, err := h.st.ListProjectExploratoryRuns(ctx, h.proj.ID, 10)
	if err != nil {
		t.Fatalf("ListProjectExploratoryRuns: %v", err)
	}
	if len(explRuns) != 1 || explRuns[0].ID != playBundle.Run.ID {
		t.Fatalf("expected 1 exploratory run in store, got %+v", explRuns)
	}

	// 3. SaveScenarioFromRun + PromoteScenarioToCase (F-39, D-13): 3-turn mocked scenario replay.
	threeTurns := []ScenarioTurn{
		{UserMessage: "Turn 1: inspect policy"},
		{UserMessage: "Turn 2: draft summary"},
		{UserMessage: "Turn 3: confirm SUMMARY_OK"},
	}
	mockedTools := map[string]any{
		"read_policy": map[string]any{
			"content": "Policy v2: include SUMMARY_OK",
			"isError": false,
		},
	}
	sc, err := eng.SaveScenarioFromRun(ctx, h.proj.ID, playBundle.Run.ID, "three-turn-hr-flow", threeTurns, mockedTools)
	if err != nil {
		t.Fatalf("SaveScenarioFromRun: %v", err)
	}
	if sc.MockToolsBlob == "" {
		t.Fatalf("expected non-empty mock_tools_blob on saved scenario")
	}

	cfgJSON, _ := json.Marshal(grade.RegexGraderConfig{
		Target: "reply",
		Must:   []string{"SUMMARY_OK", "Turn 3: confirm SUMMARY_OK"},
	})
	promotedCase, err := eng.PromoteScenarioToCase(ctx, h.proj.ID, sc.ID, []grade.GraderSpec{{
		ID:     "g-3turn",
		Kind:   grade.KindRegex,
		Config: cfgJSON,
	}})
	if err != nil {
		t.Fatalf("PromoteScenarioToCase: %v", err)
	}
	if promotedCase.ScenarioID != sc.ID || promotedCase.MessageBlob != "" {
		t.Fatalf("promoted case must set scenario_id and NULL message_blob: %+v", promotedCase)
	}

	// Replay the 3-turn promoted scenario inside a formal experiment and verify all 3 turns + mock fingerprint!
	callsBefore := len(fake.RecordedCalls())
	scExp, err := eng.CreateExperiment(ctx, CreateExperimentRequest{
		ProjectID:   h.proj.ID,
		AVersionID:  h.verA,
		BVersionID:  h.verB,
		CaseIDs:     []string{promotedCase.ID},
		Criteria:    Criteria{Question: "Does 3-turn scenario replay cleanly?", PassLine: "B passes all 3 turns"},
		RunsPerCase: 1,
		CostCap:     5.0,
		Environment: EnvironmentSpec{Runner: runners.RunnerFake, Mode: runners.ModeControlled, AuthMode: runners.AuthModeAPIKey, Model: "claude-sonnet-4-6"},
	})
	if err != nil {
		t.Fatalf("CreateExperiment for promoted scenario: %v", err)
	}
	scEnv, err := h.st.GetEnvironment(ctx, scExp.EnvironmentID)
	if err != nil {
		t.Fatalf("GetEnvironment scenario exp: %v", err)
	}
	if !runners.IsMockedEnvironment(scEnv) {
		t.Fatalf("F-39 violation: mocked scenario experiment environment must carry mock flag, got %+v", scEnv)
	}
	if scEnv.ID == formalExp.EnvironmentID {
		t.Fatalf("F-39 violation: mocked environment fingerprint must differ from unmocked environment fingerprint")
	}

	scOut, err := eng.RunExperimentSync(ctx, scExp.ID)
	if err != nil {
		t.Fatalf("RunExperimentSync scenario exp: %v", err)
	}
	if scOut.Status != "completed" || len(scOut.Runs) != 2 {
		t.Fatalf("expected completed 2-run scenario experiment, got status=%s runs=%d", scOut.Status, len(scOut.Runs))
	}
	if len(scOut.Verdicts) == 0 || scOut.Verdicts[0].Result != grade.VerdictBWins {
		t.Fatalf("expected B wins on 3-turn scenario experiment, got %+v", scOut.Verdicts)
	}

	// Verify FakeRunner received all 3 ScenarioTurns and mocked tool definitions on replay.
	replayedCalls := fake.RecordedCalls()[callsBefore:]
	if len(replayedCalls) != 2 {
		t.Fatalf("expected 2 replayed calls, got %d", len(replayedCalls))
	}
	for _, rc := range replayedCalls {
		if len(rc.Spec.ScenarioTurns) != 3 {
			t.Fatalf("expected 3 scenario turns replayed, got %d: %+v", len(rc.Spec.ScenarioTurns), rc.Spec.ScenarioTurns)
		}
		if rc.Spec.ScenarioTurns[0].UserMessage != threeTurns[0].UserMessage ||
			rc.Spec.ScenarioTurns[1].UserMessage != threeTurns[1].UserMessage ||
			rc.Spec.ScenarioTurns[2].UserMessage != threeTurns[2].UserMessage {
			t.Errorf("scenario turns mismatch: %+v", rc.Spec.ScenarioTurns)
		}
		if len(rc.Spec.MockTools) != 1 || rc.Spec.MockTools[0].ToolName != "read_policy" {
			t.Errorf("expected read_policy mock tool on replay, got %+v", rc.Spec.MockTools)
		}
	}

	// 4. Tutorial Check run (D-15): enforces ApproveAllowedTools gate, grades cleanly, run_kind="tutorial", experiment_id=NULL.
	tutGraderCfg, _ := json.Marshal(grade.RegexGraderConfig{Target: "reply", Must: []string{"SUMMARY_OK"}})
	tutGraders := []grade.GraderSpec{{ID: "tut-check", Kind: grade.KindRegex, Config: tutGraderCfg}}

	_, err = eng.RunTutorialCheck(ctx, TutorialRunRequest{
		ProjectID:  h.proj.ID,
		VersionID:  h.verB,
		WorkshopID: "ws-01",
		StepID:     "step-1",
		Message:    "tutorial exercise",
		Graders:    tutGraders,
		Environment: EnvironmentSpec{
			Runner:       runners.RunnerFake,
			Mode:         runners.ModeControlled,
			AuthMode:     runners.AuthModeAPIKey,
			Model:        "claude-sonnet-4-6",
			AllowedTools: []string{"Bash"},
		},
		ApproveAllowedTools: false, // Must be rejected!
	})
	if !errors.Is(err, ErrAllowedToolsApprovalRequired) {
		t.Fatalf("D-15 violation: expected ErrAllowedToolsApprovalRequired without approval, got %v", err)
	}

	tutBundle, err := eng.RunTutorialCheck(ctx, TutorialRunRequest{
		ProjectID:  h.proj.ID,
		VersionID:  h.verB,
		WorkshopID: "ws-01",
		StepID:     "step-1",
		Message:    "tutorial exercise",
		Graders:    tutGraders,
		Environment: EnvironmentSpec{
			Runner:       runners.RunnerFake,
			Mode:         runners.ModeControlled,
			AuthMode:     runners.AuthModeAPIKey,
			Model:        "claude-sonnet-4-6",
			AllowedTools: []string{"Bash"},
		},
		ApproveAllowedTools: true,
	})
	if err != nil {
		t.Fatalf("RunTutorialCheck: %v", err)
	}
	if tutBundle.Run.RunKind != "tutorial" || tutBundle.Run.ExperimentID != "" {
		t.Fatalf("D-15 violation: expected run_kind=tutorial and empty experiment_id, got %+v", tutBundle.Run)
	}
	if tutBundle.Run.Status != runners.StatusPassed || len(tutBundle.GraderResults) != 1 || tutBundle.GraderResults[0].Result != grade.ResultPass {
		t.Fatalf("expected passing tutorial check, got status=%s graders=%+v", tutBundle.Run.Status, tutBundle.GraderResults)
	}

	// 5. Verify formal experiment verdicts are 100% isolated from exploratory & tutorial runs (D-13, D-15).
	persistedFormalVerdicts, err := h.st.ListExperimentVerdicts(ctx, formalExp.ID)
	if err != nil {
		t.Fatalf("ListExperimentVerdicts formal: %v", err)
	}
	if len(persistedFormalVerdicts) != len(formalOut.Verdicts) {
		t.Fatalf("formal verdict count changed: before=%d after=%d", len(formalOut.Verdicts), len(persistedFormalVerdicts))
	}
	for i := range formalOut.Verdicts {
		if persistedFormalVerdicts[i] != formalOut.Verdicts[i] {
			t.Errorf("formal verdict[%d] mutated: before=%+v after=%+v", i, formalOut.Verdicts[i], persistedFormalVerdicts[i])
		}
	}

	// Even if exploratory & tutorial RunBundles are mixed into ComputeVerdicts, verdict counts stay strictly identical!
	formalRunRows, err := h.st.ListExperimentRuns(ctx, formalExp.ID)
	if err != nil {
		t.Fatalf("ListExperimentRuns formal: %v", err)
	}
	mixedBundles := make([]store.RunBundle, 0, len(formalRunRows)+2)
	for _, r := range formalRunRows {
		b, err := h.st.GetRun(ctx, r.ID)
		if err != nil {
			t.Fatalf("GetRun %s: %v", r.ID, err)
		}
		mixedBundles = append(mixedBundles, b)
	}
	mixedBundles = append(mixedBundles, playBundle, tutBundle)
	recomputed, _ := grade.ComputeVerdicts(formalExp.ID, mixedBundles, map[string]bool{formalCase.ID: true})
	if len(recomputed) != len(formalOut.Verdicts) || recomputed[0] != formalOut.Verdicts[0] {
		t.Fatalf("D-13/D-15 violation: exploratory/tutorial runs affected ComputeVerdicts: got %+v vs %+v", recomputed, formalOut.Verdicts)
	}
}

func turnTexts(turns []runners.ScenarioTurn) []string {
	out := make([]string, len(turns))
	for i, t := range turns {
		out[i] = t.UserMessage
	}
	return out
}
