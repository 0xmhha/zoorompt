package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
)

// ErrCostCapExceeded is returned when an exploratory or tutorial run's pre-run estimate exceeds its cost cap (N-05).
var ErrCostCapExceeded = errors.New("COST_CAP_EXCEEDED: estimated cost exceeds run cost cap (N-05)")

// ScenarioTurn represents one user turn in a multi-turn interactive playground or replayable scenario (F-39).
type ScenarioTurn struct {
	UserMessage string `json:"userMessage"`
}

// ExploratoryRequest configures an isolated playground run (F-38, D-13).
// Exploratory runs carry run_kind="exploratory", experiment_id=NULL, and explicit
// project_id/version_id/environment_id so verdicts NEVER include them.
type ExploratoryRequest struct {
	ProjectID          string             `json:"projectId"`
	VersionID          string             `json:"versionId"`
	CaseID             string             `json:"caseId,omitempty"`
	ScenarioID         string             `json:"scenarioId,omitempty"`
	Message            string             `json:"message,omitempty"`
	Turns              []ScenarioTurn     `json:"turns,omitempty"`
	InputFiles         map[string][]byte  `json:"inputFiles,omitempty"`
	SystemPrompt       string             `json:"systemPrompt,omitempty"`
	Environment        EnvironmentSpec    `json:"environment"`
	Graders            []grade.GraderSpec `json:"graders,omitempty"`
	Judge              JudgeOptions       `json:"judge,omitempty"`
	CostCap            float64            `json:"costCap,omitempty"`
	EnforceZeroCostCap bool               `json:"enforceZeroCostCap,omitempty"`
}

// TutorialRunRequest configures an isolated workshop tutorial check run (D-15).
// Tutorial runs carry run_kind="tutorial", experiment_id=NULL, and NEVER alter formal experiment verdicts.
type TutorialRunRequest struct {
	ProjectID           string             `json:"projectId"`
	VersionID           string             `json:"versionId"`
	WorkshopID          string             `json:"workshopId,omitempty"`
	StepID              string             `json:"stepId,omitempty"`
	CaseID              string             `json:"caseId,omitempty"`
	ScenarioID          string             `json:"scenarioId,omitempty"`
	Message             string             `json:"message,omitempty"`
	Turns               []ScenarioTurn     `json:"turns,omitempty"`
	InputFiles          map[string][]byte  `json:"inputFiles,omitempty"`
	SystemPrompt        string             `json:"systemPrompt,omitempty"`
	Environment         EnvironmentSpec    `json:"environment"`
	Graders             []grade.GraderSpec `json:"graders,omitempty"`
	Judge               JudgeOptions       `json:"judge,omitempty"`
	CostCap             float64            `json:"costCap,omitempty"`
	EnforceZeroCostCap  bool               `json:"enforceZeroCostCap,omitempty"`
	ApproveAllowedTools bool               `json:"approveAllowedTools,omitempty"`
}

// RunExploratory executes an isolated playground trial on a bounded slot-k directory,
// enforces cost cap & egress rules (N-01, N-05), normalizes the trace/context ledger,
// and commits atomically with run_kind="exploratory" and experiment_id=NULL (F-38, D-13).
func (e *Engine) RunExploratory(ctx context.Context, req ExploratoryRequest) (store.RunBundle, error) {
	return e.executeStandaloneRun(ctx, standaloneRunParams{
		runKind:            "exploratory",
		projectID:          req.ProjectID,
		versionID:          req.VersionID,
		caseID:             req.CaseID,
		scenarioID:         req.ScenarioID,
		message:            req.Message,
		turns:              req.Turns,
		inputFiles:         req.InputFiles,
		systemPrompt:       req.SystemPrompt,
		environment:        req.Environment,
		graders:            req.Graders,
		judge:              req.Judge,
		costCap:            req.CostCap,
		enforceZeroCostCap: req.EnforceZeroCostCap,
		targetLabel:        "playground:" + req.ProjectID,
	})
}

// RunTutorialCheck executes an isolated workshop grading run on a bounded slot-k directory
// with run_kind="tutorial" and experiment_id=NULL, grading against workshop graders without
// ever writing to or altering formal experiment verdicts (D-15).
func (e *Engine) RunTutorialCheck(ctx context.Context, req TutorialRunRequest) (store.RunBundle, error) {
	if len(req.Environment.AllowedTools) > 0 && !req.ApproveAllowedTools {
		return store.RunBundle{}, ErrAllowedToolsApprovalRequired
	}
	target := "tutorial:" + req.ProjectID
	if req.WorkshopID != "" || req.StepID != "" {
		target = fmt.Sprintf("tutorial:%s/%s", req.WorkshopID, req.StepID)
	}
	return e.executeStandaloneRun(ctx, standaloneRunParams{
		runKind:            "tutorial",
		projectID:          req.ProjectID,
		versionID:          req.VersionID,
		caseID:             req.CaseID,
		scenarioID:         req.ScenarioID,
		message:            req.Message,
		turns:              req.Turns,
		inputFiles:         req.InputFiles,
		systemPrompt:       req.SystemPrompt,
		environment:        req.Environment,
		graders:            req.Graders,
		judge:              req.Judge,
		costCap:            req.CostCap,
		enforceZeroCostCap: req.EnforceZeroCostCap,
		targetLabel:        target,
	})
}

// SaveScenarioFromRun persists a replayable multi-turn scenario from a playground run (or explicit turns)
// into content-addressed CAS + scenario + project_scenario tables (F-39, D-13).
func (e *Engine) SaveScenarioFromRun(
	ctx context.Context,
	projectID, runID, name string,
	turns []ScenarioTurn,
	mockedTools map[string]any,
) (store.Scenario, error) {
	if e.Store == nil {
		return store.Scenario{}, fmt.Errorf("%w: store is required", ErrInvalidRequest)
	}
	if strings.TrimSpace(projectID) == "" {
		return store.Scenario{}, fmt.Errorf("%w: projectId is required", ErrInvalidRequest)
	}
	if _, err := e.Store.GetProject(ctx, projectID); err != nil {
		return store.Scenario{}, fmt.Errorf("project %s: %w", projectID, err)
	}

	var inputsManifest string
	var runBundle *store.RunBundle
	if strings.TrimSpace(runID) != "" {
		b, err := e.Store.GetRun(ctx, runID)
		if err != nil {
			return store.Scenario{}, fmt.Errorf("load run %s: %w", runID, err)
		}
		runBundle = &b
		if b.Run.ScenarioID != "" {
			if prevSc, err := e.Store.GetScenario(ctx, b.Run.ScenarioID); err == nil {
				inputsManifest = prevSc.InputsManifest
			}
		} else if b.Run.CaseID != "" {
			if prevCase, err := e.Store.GetCase(ctx, b.Run.CaseID); err == nil {
				inputsManifest = prevCase.InputsManifest
			}
		}
	}

	effectiveTurns := make([]ScenarioTurn, 0, len(turns))
	for _, t := range turns {
		if strings.TrimSpace(t.UserMessage) != "" {
			effectiveTurns = append(effectiveTurns, ScenarioTurn{UserMessage: t.UserMessage})
		}
	}
	if len(effectiveTurns) == 0 && runBundle != nil {
		effectiveTurns = e.extractUserTurnsFromRun(*runBundle)
	}
	if len(effectiveTurns) == 0 {
		return store.Scenario{}, fmt.Errorf("%w: at least one scenario turn is required", ErrInvalidRequest)
	}

	if inputsManifest == "" {
		h, _, err := e.Store.Blobs().Put([]byte{})
		if err != nil {
			return store.Scenario{}, fmt.Errorf("store empty inputs manifest: %w", err)
		}
		inputsManifest = h
	}

	turnsBytes, err := json.Marshal(effectiveTurns)
	if err != nil {
		return store.Scenario{}, fmt.Errorf("marshal scenario turns: %w", err)
	}
	turnsBlob, _, err := e.Store.Blobs().Put(turnsBytes)
	if err != nil {
		return store.Scenario{}, fmt.Errorf("store scenario turns blob: %w", err)
	}

	var mockToolsBlob string
	if len(mockedTools) > 0 {
		mockBytes, err := json.Marshal(mockedTools)
		if err != nil {
			return store.Scenario{}, fmt.Errorf("marshal scenario mocked tools: %w", err)
		}
		h, _, err := e.Store.Blobs().Put(mockBytes)
		if err != nil {
			return store.Scenario{}, fmt.Errorf("store scenario mocked tools blob: %w", err)
		}
		mockToolsBlob = h
	}

	scName := strings.TrimSpace(name)
	if scName == "" {
		scName = "scenario-" + store.NewULID()
	}

	scID := store.HashBytes([]byte(fmt.Sprintf("turns:%s\ninputs:%s\nmock:%s\n", turnsBlob, inputsManifest, mockToolsBlob)))
	sc := store.Scenario{
		ID:             scID,
		Name:           scName,
		TurnsBlob:      turnsBlob,
		InputsManifest: inputsManifest,
		MockToolsBlob:  mockToolsBlob,
		CreatedAt:      store.NowRFC3339(),
	}
	if err := e.Store.PutScenario(ctx, sc, projectID); err != nil {
		return store.Scenario{}, fmt.Errorf("persist scenario: %w", err)
	}
	return sc, nil
}

// PromoteScenarioToCase wraps a saved Scenario inside a formal Case with graders (F-39, D-13).
// The created case sets scenario_id (and NULL message_blob) and inherits inputs_manifest from the scenario.
func (e *Engine) PromoteScenarioToCase(
	ctx context.Context,
	projectID, scenarioID string,
	graders []grade.GraderSpec,
) (store.Case, error) {
	if e.Store == nil {
		return store.Case{}, fmt.Errorf("%w: store is required", ErrInvalidRequest)
	}
	if strings.TrimSpace(projectID) == "" {
		return store.Case{}, fmt.Errorf("%w: projectId is required", ErrInvalidRequest)
	}
	if _, err := e.Store.GetProject(ctx, projectID); err != nil {
		return store.Case{}, fmt.Errorf("project %s: %w", projectID, err)
	}
	sc, err := e.Store.GetScenario(ctx, scenarioID)
	if err != nil {
		return store.Case{}, fmt.Errorf("scenario %s: %w", scenarioID, err)
	}

	gradersBytes, err := grade.EncodeGraderSpecs(graders)
	if err != nil {
		return store.Case{}, fmt.Errorf("encode scenario case graders: %w", err)
	}
	gradersBlob, _, err := e.Store.Blobs().Put(gradersBytes)
	if err != nil {
		return store.Case{}, fmt.Errorf("store graders blob: %w", err)
	}

	inputsManifest := sc.InputsManifest
	if inputsManifest == "" {
		h, _, err := e.Store.Blobs().Put([]byte{})
		if err != nil {
			return store.Case{}, fmt.Errorf("store empty inputs manifest: %w", err)
		}
		inputsManifest = h
	}

	suite := sc.Name
	if strings.TrimSpace(suite) == "" {
		suite = "scenarios"
	}

	c := store.Case{
		ID:             grade.ComputeCaseID("", sc.ID, inputsManifest, gradersBlob),
		Suite:          suite,
		MessageBlob:    "", // NULL in DB so scenario_id CHECK constraint holds
		ScenarioID:     sc.ID,
		InputsManifest: inputsManifest,
		GradersBlob:    gradersBlob,
	}
	if err := e.Store.PutCase(ctx, c, projectID); err != nil {
		return store.Case{}, fmt.Errorf("persist promoted case: %w", err)
	}
	return c, nil
}

// --- Shared Standalone Isolated Run Execution (Exploratory & Tutorial) ---

type standaloneRunParams struct {
	runKind            string // "exploratory" | "tutorial"
	projectID          string
	versionID          string
	caseID             string
	scenarioID         string
	message            string
	turns              []ScenarioTurn
	inputFiles         map[string][]byte
	systemPrompt       string
	environment        EnvironmentSpec
	graders            []grade.GraderSpec
	judge              JudgeOptions
	costCap            float64
	enforceZeroCostCap bool
	targetLabel        string
}

func (e *Engine) executeStandaloneRun(ctx context.Context, p standaloneRunParams) (store.RunBundle, error) {
	if e.Store == nil || e.Runners == nil {
		return store.RunBundle{}, fmt.Errorf("%w: engine store and runners registry are required", ErrInvalidRequest)
	}
	if strings.TrimSpace(p.projectID) == "" {
		return store.RunBundle{}, fmt.Errorf("%w: projectId is required", ErrInvalidRequest)
	}
	if strings.TrimSpace(p.versionID) == "" {
		return store.RunBundle{}, fmt.Errorf("%w: versionId is required", ErrInvalidRequest)
	}
	if p.costCap < 0 {
		return store.RunBundle{}, fmt.Errorf("%w: costCap must be >= 0", ErrInvalidRequest)
	}
	if len(p.graders) > 0 {
		if err := grade.ValidateGraderSpecs(p.graders); err != nil {
			return store.RunBundle{}, err
		}
	}

	runner, ok := e.Runners.Get(p.environment.Runner)
	if !ok {
		return store.RunBundle{}, fmt.Errorf("%w: %s", ErrRunnerNotFound, p.environment.Runner)
	}

	proj, err := e.Store.GetProject(ctx, p.projectID)
	if err != nil {
		return store.RunBundle{}, fmt.Errorf("project %s: %w", p.projectID, err)
	}
	ver, err := e.Store.GetPromptVersion(ctx, p.versionID)
	if err != nil {
		return store.RunBundle{}, fmt.Errorf("prompt version %s: %w", p.versionID, err)
	}
	promptFiles, _, err := diff.ReadVersionFiles(e.Store, ver.ManifestBlob)
	if err != nil {
		return store.RunBundle{}, fmt.Errorf("read version files: %w", err)
	}

	// Derive D-10f effective data class: strictest of project, prompt version, and optional case/scenario.
	classes := []store.DataClass{proj.DataClass}
	if vc, err := e.Store.EffectiveVersionClass(ctx, ver.ID); err == nil {
		classes = append(classes, vc)
	}

	// Resolve message, multi-turn scenario, inputs, mock tools, and graders.
	message := p.message
	var scenarioTurns []runners.ScenarioTurn
	for _, t := range p.turns {
		if strings.TrimSpace(t.UserMessage) != "" {
			scenarioTurns = append(scenarioTurns, runners.ScenarioTurn{UserMessage: t.UserMessage})
		}
	}
	mockTools := append([]runners.MockToolResponse(nil), p.environment.MockTools...)
	inputFiles := copyBytesMap(p.inputFiles)
	graders := append([]grade.GraderSpec(nil), p.graders...)
	scenarioID := p.scenarioID

	if p.caseID != "" {
		lc, err := e.loadCaseData(ctx, p.caseID, true)
		if err != nil {
			return store.RunBundle{}, err
		}
		if cc, err := e.Store.EffectiveCaseClass(ctx, p.caseID); err == nil {
			classes = append(classes, cc)
		}
		if message == "" {
			message = lc.Message
		}
		if len(scenarioTurns) == 0 && len(lc.Turns) > 0 {
			scenarioTurns = lc.Turns
		}
		if len(mockTools) == 0 && len(lc.MockTools) > 0 {
			mockTools = lc.MockTools
		}
		if scenarioID == "" && lc.Scenario != nil {
			scenarioID = lc.Scenario.ID
		}
		if len(inputFiles) == 0 && len(lc.InputFiles) > 0 {
			inputFiles = lc.InputFiles
		}
		if len(graders) == 0 && len(lc.Graders) > 0 {
			graders = lc.Graders
		}
	}

	if scenarioID != "" && len(scenarioTurns) == 0 {
		sc, err := e.Store.GetScenario(ctx, scenarioID)
		if err != nil {
			return store.RunBundle{}, fmt.Errorf("scenario %s: %w", scenarioID, err)
		}
		if scc, err := e.Store.EffectiveScenarioClass(ctx, scenarioID); err == nil {
			classes = append(classes, scc)
		}
		turns, err := e.loadScenarioTurns(sc.TurnsBlob)
		if err != nil {
			return store.RunBundle{}, err
		}
		scenarioTurns = turns
		if message == "" && len(turns) > 0 {
			message = turns[0].UserMessage
		}
		if sc.MockToolsBlob != "" && len(mockTools) == 0 {
			mocks, err := e.loadScenarioMockTools(sc.MockToolsBlob)
			if err != nil {
				return store.RunBundle{}, err
			}
			mockTools = mocks
		}
		if len(inputFiles) == 0 && sc.InputsManifest != "" {
			if loaded, err := grade.LoadCaseInputs(e.Store, sc.InputsManifest); err == nil {
				inputFiles = loaded
			}
		}
	}

	if strings.TrimSpace(message) == "" && len(scenarioTurns) == 0 {
		return store.RunBundle{}, fmt.Errorf("%w: message, turns, scenarioId, or caseId is required", ErrInvalidRequest)
	}
	if strings.TrimSpace(message) == "" && len(scenarioTurns) > 0 {
		message = scenarioTurns[0].UserMessage
	}

	dataClass := store.MaxClass(classes...)

	// N-05 pre-run cost cap enforcement when configured.
	if p.costCap > 0 || p.enforceZeroCostCap {
		perRunEst, _, _ := e.estimatePerRunCost(ctx, p.projectID, runner, p.environment.Model, nil)
		if perRunEst > p.costCap+costEpsilon {
			return store.RunBundle{}, fmt.Errorf("%w: estimated $%.4f > cap $%.4f", ErrCostCapExceeded, perRunEst, p.costCap)
		}
	}

	// Acquire isolated slot-k (02-design.md §5.4, D-13, D-15).
	slot, err := e.AcquireSlot(ctx)
	if err != nil {
		return store.RunBundle{}, err
	}
	defer e.ReleaseSlot(slot)

	runID := store.NewULID()
	startedAt := store.NowRFC3339()

	runCtx, cancel := context.WithCancel(ctx)
	exec := e.registerActiveRun(runID, p.runKind, cancel)
	defer func() {
		cancel()
		e.unregisterActiveRun(runID, exec)
	}()

	mode := resolveMode(runner, p.environment.Mode)
	authMode := resolveAuthMode(runner, mode, p.environment.AuthMode)
	if mode == runners.ModeControlled && !runner.Capabilities().LocalLoopbackOnly && authMode == runners.AuthModeOAuth {
		return store.RunBundle{}, fmt.Errorf("%w: oauth cannot be used in controlled mode", ErrAPIKeyRequiredForControlled)
	}

	runSpec := runners.RunSpec{
		RunID:            runID,
		Slot:             slot.Index,
		SlotDir:          slot.Dir,
		DataClass:        dataClass,
		Actor:            "author",
		Target:           p.targetLabel,
		Mode:             mode,
		AuthMode:         authMode,
		Model:            p.environment.Model,
		Effort:           p.environment.Effort,
		MaxTokens:        p.environment.MaxTokens,
		MaxBudgetUSD:     p.costCap,
		Timeout:          p.environment.Timeout,
		DisableSlashCmds: p.environment.DisableSlashCmds,
		PromptVersionID:  ver.ID,
		PromptKind:       ver.Kind,
		PromptFiles:      promptFiles,
		SystemPrompt:     p.systemPrompt,
		Message:          message,
		ScenarioTurns:    scenarioTurns,
		MockTools:        mockTools,
		InputFiles:       inputFiles,
		AllowedTools:     p.environment.AllowedTools,
		AllowedCommands:  p.environment.AllowedCommands,
		ToolDefs:         p.environment.ToolDefs,
		MCPConfigJSON:    p.environment.MCPConfigJSON,
		DeclaredMCPs:     p.environment.DeclaredMCPs,
		AllowList:        cloneAllowList(p.environment.AllowList),
		TriggeredByEvent: false,
	}

	prepared, err := runner.Prepare(runCtx, runSpec)
	if err != nil {
		return store.RunBundle{}, err
	}

	// Normalize & persist environment fingerprint (includes F-39 mock flag when mockTools present).
	env := normalizeExperimentEnvironment(prepared.Environment, p.environment.AllowList, p.environment.DeclaredMCPs, prepared.Mocked)
	commitCtx := context.WithoutCancel(ctx)
	if err := e.Store.PutEnvironment(commitCtx, env); err != nil {
		return store.RunBundle{}, fmt.Errorf("persist environment: %w", err)
	}

	// Enforce egress Row 1/2 + INF-15 secret scan before invoking runner (N-01).
	if err := e.authorizeRunEgress(runCtx, runner, runID, dataClass, runSpec); err != nil {
		return store.RunBundle{}, err
	}

	// D-13 / D-15 CHECK constraint: experiment_id MUST be NULL (""), while project_id, version_id,
	// and environment_id MUST be explicitly populated.
	baseRun := store.Run{
		ID:                   runID,
		RunKind:              p.runKind,
		ExperimentID:         "", // NULL in SQLite/Postgres (D-13, D-15)
		ProjectID:            p.projectID,
		VersionID:            ver.ID,
		EnvironmentID:        env.ID,
		CaseID:               p.caseID,
		ScenarioID:           scenarioID,
		Arm:                  "", // NULL in SQLite/Postgres
		Repeat:               0,
		Slot:                 slot.Index,
		Order:                0,
		Status:               runners.StatusFailed,
		ContextCaptureStatus: runners.ContextCaptureUnknown,
		AnsweredModels:       "[]",
		CostSource:           runners.CostSourceReported,
		StartedAt:            startedAt,
	}

	bundle := e.invokeAndGradeRun(
		runCtx,
		exec,
		runner,
		prepared,
		baseRun,
		graders,
		p.environment.AllowedCommands,
		dataClass,
		env,
		p.judge,
	)

	// Atomic commit of standalone run + all child tables (LE-03).
	if _, err := e.Store.CommitRunAtomic(commitCtx, bundle); err != nil {
		return store.RunBundle{}, fmt.Errorf("commit %s run: %w", p.runKind, err)
	}

	archiveAndResetSlot(e.DataDir, slot, bundle.Run.ID)
	e.emitRunCompletedAndEvent(commitCtx, bundle, dataClass)

	return bundle, nil
}

// --- Scenario Decoding & Extraction Helpers ---

func (e *Engine) loadScenarioTurns(turnsBlob string) ([]runners.ScenarioTurn, error) {
	raw, err := e.Store.Blobs().Get(turnsBlob)
	if err != nil {
		return nil, fmt.Errorf("read scenario turns blob: %w", err)
	}
	var turns []runners.ScenarioTurn
	if err := json.Unmarshal(raw, &turns); err != nil {
		// Support plain string array fallback ["turn 1", "turn 2"].
		var plain []string
		if err2 := json.Unmarshal(raw, &plain); err2 != nil {
			return nil, fmt.Errorf("decode scenario turns: %w", err)
		}
		for _, s := range plain {
			turns = append(turns, runners.ScenarioTurn{UserMessage: s})
		}
	}
	return turns, nil
}

func (e *Engine) loadScenarioMockTools(mockBlob string) ([]runners.MockToolResponse, error) {
	raw, err := e.Store.Blobs().Get(mockBlob)
	if err != nil {
		return nil, fmt.Errorf("read scenario mock tools blob: %w", err)
	}

	// Form 1: JSON array of runners.MockToolResponse.
	var list []runners.MockToolResponse
	if err := json.Unmarshal(raw, &list); err == nil && len(list) > 0 {
		return list, nil
	}

	// Form 2: map[string]any saved by SaveScenarioFromRun (e.g. {"read_db": "rows"} or {"read_db": {"content": "...", "isError": false}}).
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("decode scenario mock tools: %w", err)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	out := make([]runners.MockToolResponse, 0, len(keys))
	for _, toolName := range keys {
		val := m[toolName]
		switch v := val.(type) {
		case string:
			out = append(out, runners.MockToolResponse{
				ToolName: toolName,
				Content:  v,
			})
		case map[string]any:
			resp := runners.MockToolResponse{ToolName: toolName}
			if c, ok := v["content"].(string); ok {
				resp.Content = c
			} else {
				b, _ := json.Marshal(v)
				resp.Content = string(b)
			}
			if match, ok := v["match"].(string); ok {
				resp.Match = match
			}
			if isErr, ok := v["isError"].(bool); ok {
				resp.IsError = isErr
			}
			out = append(out, resp)
		default:
			b, _ := json.Marshal(v)
			out = append(out, runners.MockToolResponse{
				ToolName: toolName,
				Content:  string(b),
			})
		}
	}
	return out, nil
}

func (e *Engine) extractUserTurnsFromRun(bundle store.RunBundle) []ScenarioTurn {
	if len(bundle.ContextTurns) == 0 {
		return nil
	}
	// Take the last context turn's messages_blob, which holds the cumulative conversation messages.
	last := bundle.ContextTurns[len(bundle.ContextTurns)-1]
	if last.MessagesBlob == "" {
		return nil
	}
	raw, err := e.Store.Blobs().Get(last.MessagesBlob)
	if err != nil {
		return nil
	}
	var msgs []struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
	}
	if err := json.Unmarshal(raw, &msgs); err != nil {
		return nil
	}
	var turns []ScenarioTurn
	for _, m := range msgs {
		if m.Role != "user" {
			continue
		}
		switch c := m.Content.(type) {
		case string:
			if strings.TrimSpace(c) != "" {
				turns = append(turns, ScenarioTurn{UserMessage: c})
			}
		case []any:
			var parts []string
			for _, item := range c {
				if obj, ok := item.(map[string]any); ok {
					if obj["type"] == "text" {
						if txt, ok := obj["text"].(string); ok && strings.TrimSpace(txt) != "" {
							parts = append(parts, txt)
						}
					}
				}
			}
			if len(parts) > 0 {
				turns = append(turns, ScenarioTurn{UserMessage: strings.Join(parts, "\n")})
			}
		}
	}
	return turns
}

func copyBytesMap(src map[string][]byte) map[string][]byte {
	if len(src) == 0 {
		return nil
	}
	dst := make(map[string][]byte, len(src))
	for k, v := range src {
		cp := make([]byte, len(v))
		copy(cp, v)
		dst[k] = cp
	}
	return dst
}
