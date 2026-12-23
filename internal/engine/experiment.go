package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

const (
	defaultEstTokensIn  int64   = 1500
	defaultEstTokensOut int64   = 500
	defaultPowerPA      float64 = 0.30
	defaultPowerPB      float64 = 0.85
	defaultPowerAlpha   float64 = 0.05
	defaultPowerTarget  float64 = 0.80
	costEpsilon         float64 = 1e-9
)

// EnvironmentSpec specifies the target runner, mode, auth path, model, tools, and isolation policy.
type EnvironmentSpec struct {
	Runner           string                     `json:"runner"`
	Mode             string                     `json:"mode"`     // "harness" | "controlled"
	AuthMode         string                     `json:"authMode"` // "oauth" | "api_key" | "api_key_helper" | "local"
	Model            string                     `json:"model"`
	Effort           string                     `json:"effort,omitempty"`
	AllowedTools     []string                   `json:"allowedTools,omitempty"`
	AllowedCommands  []string                   `json:"allowedCommands,omitempty"`
	ToolDefs         []runners.ToolDef          `json:"toolDefs,omitempty"`
	MCPConfigJSON    []byte                     `json:"mcpConfigJson,omitempty"`
	DeclaredMCPs     []string                   `json:"declaredMcps,omitempty"`
	AllowList        *trace.AllowListCheck      `json:"allowList,omitempty"`
	MaxTokens        int                        `json:"maxTokens,omitempty"`
	DisableSlashCmds bool                       `json:"disableSlashCmds,omitempty"`
	Timeout          time.Duration              `json:"timeout,omitempty"`
	MockTools        []runners.MockToolResponse `json:"mockTools,omitempty"`
}

// Criteria declares the pre-run experiment hypothesis, target cases, pass line, and decision rule (F-09).
// Criteria MUST be non-empty before experiment creation/start and become immutable once runs exist (N-04).
type Criteria struct {
	Question     string   `json:"question"`
	TargetCases  []string `json:"targetCases,omitempty"`
	PassLine     string   `json:"passLine"`
	DecisionRule string   `json:"decisionRule,omitempty"` // defaults to "9-4"
}

// Validate enforces F-09 non-empty criteria before creation or execution.
func (c Criteria) Validate() error {
	if strings.TrimSpace(c.Question) == "" || strings.TrimSpace(c.PassLine) == "" {
		return ErrCriteriaRequired
	}
	return nil
}

// JudgeOptions captures optional author-confirmed judge configuration persisted with experiment criteria (D-10a, D-09).
type JudgeOptions struct {
	Provider               string `json:"provider,omitempty"`
	AuthMode               string `json:"authMode,omitempty"`
	Model                  string `json:"model,omitempty"`
	Effort                 string `json:"effort,omitempty"`
	AuthorConfirmedConsent bool   `json:"authorConfirmedConsent,omitempty"`
}

// criteriaDocument is persisted into experiment.criteria_blob so restarts preserve full run/judge config.
type criteriaDocument struct {
	Criteria         Criteria              `json:"criteria"`
	AllowedCommands  []string              `json:"allowedCommands,omitempty"`
	DeclaredMCPs     []string              `json:"declaredMcps,omitempty"`
	MCPConfigJSON    string                `json:"mcpConfigJson,omitempty"`
	AllowList        *trace.AllowListCheck `json:"allowList,omitempty"`
	ToolDefs         []runners.ToolDef     `json:"toolDefs,omitempty"`
	MaxTokens        int                   `json:"maxTokens,omitempty"`
	DisableSlashCmds bool                  `json:"disableSlashCmds,omitempty"`
	TimeoutMS        int64                 `json:"timeoutMs,omitempty"`
	Judge            JudgeOptions          `json:"judge,omitempty"`
}

// ExperimentCaseSpec associates a case with an experiment and marks target vs regression role.
type ExperimentCaseSpec struct {
	CaseID   string `json:"caseId"`
	IsTarget bool   `json:"isTarget"`
}

// EstimateRequest configures a pre-run cost, fingerprint, confound (D-09), and statistical power (INF-05) estimate.
type EstimateRequest struct {
	ProjectID           string             `json:"projectId"`
	AVersionID          string             `json:"aVersionId,omitempty"`
	BVersionID          string             `json:"bVersionId,omitempty"`
	ChangeID            string             `json:"changeId,omitempty"`
	CaseIDs             []string           `json:"caseIds"`
	RunsPerCase         int                `json:"runsPerCase"`
	Environment         EnvironmentSpec    `json:"environment"`
	CompareEnvironment  *store.Environment `json:"compareEnvironment,omitempty"`
	CompareExperimentID string             `json:"compareExperimentId,omitempty"`
	ExpectedPA          float64            `json:"expectedPA,omitempty"`  // INF-05 (default 0.30)
	ExpectedPB          float64            `json:"expectedPB,omitempty"`  // INF-05 (default 0.85)
	Alpha               float64            `json:"alpha,omitempty"`       // INF-05 (default 0.05)
	TargetPower         float64            `json:"targetPower,omitempty"` // INF-05 (default 0.80)
}

// EstimateResult returns pre-run cost bounds, pinned environment fingerprint, D-09 confound check, and INF-05 power advice.
type EstimateResult struct {
	TotalRuns               int               `json:"totalRuns"`
	PerRunEstimateUSD       float64           `json:"perRunEstimateUsd"`
	PerPairEstimateUSD      float64           `json:"perPairEstimateUsd"`
	TotalEstimateUSD        float64           `json:"totalEstimateUsd"`
	EstimateSource          string            `json:"estimateSource"` // "historical" | "price_table" | "zero_local"
	HistoricalSampleCount   int               `json:"historicalSampleCount"`
	Environment             store.Environment `json:"environment"`
	AuthModeConfound        bool              `json:"authModeConfound"`
	AuthModeConfoundWarning string            `json:"authModeConfoundWarning,omitempty"`
	RecommendedRepeats      int               `json:"recommendedRepeats"`
	PowerAtRequestedRepeats float64           `json:"powerAtRequestedRepeats"`
}

// CreateExperimentRequest specifies all inputs to create an immutable draft experiment (F-09, D-09).
type CreateExperimentRequest struct {
	ProjectID   string               `json:"projectId"`
	ChangeID    string               `json:"changeId,omitempty"`
	AVersionID  string               `json:"aVersionId,omitempty"`
	BVersionID  string               `json:"bVersionId,omitempty"`
	Cases       []ExperimentCaseSpec `json:"cases,omitempty"`
	CaseIDs     []string             `json:"caseIds,omitempty"`
	Criteria    Criteria             `json:"criteria"`
	RunsPerCase int                  `json:"runsPerCase"`
	CostCap     float64              `json:"costCap"`
	Environment EnvironmentSpec      `json:"environment"`
	Judge       JudgeOptions         `json:"judge,omitempty"`
}

// ExperimentOutcome summarizes the result of a synchronous experiment run or resume.
type ExperimentOutcome struct {
	ExperimentID     string          `json:"experimentId"`
	Status           string          `json:"status"` // "completed" | "paused_cost_cap" | "cancelled"
	PausedReason     string          `json:"pausedReason,omitempty"`
	Runs             []store.Run     `json:"runs"`
	Verdicts         []store.Verdict `json:"verdicts"`
	AdoptionAllowed  bool            `json:"adoptionAllowed"`
	SpentUSD         float64         `json:"spentUsd"`
	CostCap          float64         `json:"costCap"`
	CompletedRuns    int             `json:"completedRuns"`
	TotalPlannedRuns int             `json:"totalPlannedRuns"`
	EnvFailures      int             `json:"envFailures"`
}

// EstimateExperiment computes pre-run cost bounds (historical mean or price table, N-05),
// environment fingerprint (F-08), D-09 cross-auth_mode confound warning, and INF-05 power recommendation.
func (e *Engine) EstimateExperiment(ctx context.Context, req EstimateRequest) (EstimateResult, error) {
	if e.Store == nil || e.Runners == nil {
		return EstimateResult{}, fmt.Errorf("%w: engine store and runners registry are required", ErrInvalidRequest)
	}
	runner, ok := e.Runners.Get(req.Environment.Runner)
	if !ok {
		return EstimateResult{}, fmt.Errorf("%w: %s", ErrRunnerNotFound, req.Environment.Runner)
	}

	runsPerCase := req.RunsPerCase
	if runsPerCase <= 0 {
		runsPerCase = 1
	}
	caseCount := len(req.CaseIDs)
	if caseCount == 0 {
		caseCount = 1
	}
	totalRuns := caseCount * runsPerCase * 2

	mocked := len(req.Environment.MockTools) > 0
	if !mocked && len(req.CaseIDs) > 0 {
		if m, err := e.casesHaveMockedTools(ctx, req.CaseIDs); err == nil && m {
			mocked = true
		}
	}

	env, err := e.buildEnvironmentForEstimate(ctx, runner, req.Environment, mocked)
	if err != nil {
		return EstimateResult{}, err
	}

	perRunEst, sampleCount, source := e.estimatePerRunCost(ctx, req.ProjectID, runner, env.Model, req.CaseIDs)
	perPairEst := perRunEst * 2.0
	totalEst := perRunEst * float64(totalRuns)

	// D-09 cross-auth_mode confound detection.
	var confound bool
	var confoundWarn string
	if compareEnv := e.resolveComparisonEnvironment(ctx, req); compareEnv != nil {
		confound, confoundWarn = runners.CheckAuthModeConfound(env, *compareEnv)
	}

	// INF-05 exact Fisher power recommendation.
	pA := req.ExpectedPA
	pB := req.ExpectedPB
	if pA <= 0 && pB <= 0 {
		pA = defaultPowerPA
		pB = defaultPowerPB
	}
	alpha := req.Alpha
	if alpha <= 0 || alpha >= 1 {
		alpha = defaultPowerAlpha
	}
	targetPower := req.TargetPower
	if targetPower <= 0 || targetPower >= 1 {
		targetPower = defaultPowerTarget
	}
	recRepeats := grade.RequiredRepeatsForPower(pA, pB, alpha, targetPower)
	powerAtReq := grade.ExactFisherPower(runsPerCase, pA, pB, alpha)

	return EstimateResult{
		TotalRuns:               totalRuns,
		PerRunEstimateUSD:       perRunEst,
		PerPairEstimateUSD:      perPairEst,
		TotalEstimateUSD:        totalEst,
		EstimateSource:          source,
		HistoricalSampleCount:   sampleCount,
		Environment:             env,
		AuthModeConfound:        confound,
		AuthModeConfoundWarning: confoundWarn,
		RecommendedRepeats:      recRepeats,
		PowerAtRequestedRepeats: powerAtReq,
	}, nil
}

// CreateExperiment validates criteria (F-09) and D-09 controlled API-key rules, persists the pinned
// environment fingerprint and criteria_blob, and creates the immutable draft experiment + cases.
func (e *Engine) CreateExperiment(ctx context.Context, req CreateExperimentRequest) (store.Experiment, error) {
	if e.Store == nil || e.Runners == nil {
		return store.Experiment{}, fmt.Errorf("%w: engine store and runners registry are required", ErrInvalidRequest)
	}
	// F-09: refuse empty criteria before creating any experiment.
	if err := req.Criteria.Validate(); err != nil {
		return store.Experiment{}, err
	}
	if strings.TrimSpace(req.ProjectID) == "" {
		return store.Experiment{}, fmt.Errorf("%w: projectId is required", ErrInvalidRequest)
	}
	if _, err := e.Store.GetProject(ctx, req.ProjectID); err != nil {
		return store.Experiment{}, fmt.Errorf("project %s: %w", req.ProjectID, err)
	}
	if req.RunsPerCase <= 0 {
		return store.Experiment{}, fmt.Errorf("%w: runsPerCase must be > 0", ErrInvalidRequest)
	}
	if req.CostCap < 0 {
		return store.Experiment{}, fmt.Errorf("%w: costCap must be >= 0", ErrInvalidRequest)
	}

	runner, ok := e.Runners.Get(req.Environment.Runner)
	if !ok {
		return store.Experiment{}, fmt.Errorf("%w: %s", ErrRunnerNotFound, req.Environment.Runner)
	}

	// Resolve cases and validate every case exists and mock consistency (F-39).
	expCases, caseIDs, err := e.resolveCreateExperimentCases(ctx, req)
	if err != nil {
		return store.Experiment{}, err
	}
	mocked, err := e.validateCaseMockConsistency(ctx, caseIDs, len(req.Environment.MockTools) > 0)
	if err != nil {
		return store.Experiment{}, err
	}

	// Resolve or create Change (a_version -> b_version).
	changeID, err := e.resolveOrCreateChange(ctx, req.ChangeID, req.AVersionID, req.BVersionID)
	if err != nil {
		return store.Experiment{}, err
	}

	// D-09 validation + canonical pinned environment fingerprint via runner probe.
	env, err := e.probeAndPinEnvironment(ctx, runner, req.Environment, mocked)
	if err != nil {
		return store.Experiment{}, err
	}
	if err := e.Store.PutEnvironment(ctx, env); err != nil {
		return store.Experiment{}, fmt.Errorf("persist environment: %w", err)
	}

	crit := req.Criteria
	if strings.TrimSpace(crit.DecisionRule) == "" {
		crit.DecisionRule = "9-4"
	}
	if len(crit.TargetCases) == 0 {
		for _, ec := range expCases {
			if ec.IsTarget {
				crit.TargetCases = append(crit.TargetCases, ec.CaseID)
			}
		}
	}

	doc := criteriaDocument{
		Criteria:         crit,
		AllowedCommands:  append([]string(nil), req.Environment.AllowedCommands...),
		DeclaredMCPs:     append([]string(nil), req.Environment.DeclaredMCPs...),
		MCPConfigJSON:    string(req.Environment.MCPConfigJSON),
		AllowList:        cloneAllowList(req.Environment.AllowList),
		ToolDefs:         append([]runners.ToolDef(nil), req.Environment.ToolDefs...),
		MaxTokens:        req.Environment.MaxTokens,
		DisableSlashCmds: req.Environment.DisableSlashCmds,
		TimeoutMS:        req.Environment.Timeout.Milliseconds(),
		Judge:            req.Judge,
	}
	docBytes, err := json.Marshal(doc)
	if err != nil {
		return store.Experiment{}, fmt.Errorf("marshal criteria: %w", err)
	}
	criteriaBlob, _, err := e.Store.Blobs().Put(docBytes)
	if err != nil {
		return store.Experiment{}, fmt.Errorf("store criteria_blob: %w", err)
	}

	exp, err := e.Store.CreateExperimentWithCases(ctx, store.Experiment{
		ProjectID:     req.ProjectID,
		ChangeID:      changeID,
		EnvironmentID: env.ID,
		CriteriaBlob:  criteriaBlob,
		RunsPerCase:   req.RunsPerCase,
		CostCap:       req.CostCap,
	}, expCases)
	if err != nil {
		return store.Experiment{}, fmt.Errorf("create experiment: %w", err)
	}

	return exp, nil
}

// StartExperiment validates criteria, locks the experiment into status="running" via experiment_event,
// and executes the interleaved A/B schedule asynchronously in the background.
// Background execution detaches from caller request ctx cancellation (stopped via CancelExperiment / EmergencyStopAll).
func (e *Engine) StartExperiment(ctx context.Context, expID string) error {
	runCtx, exec, plan, err := e.prepareExperimentExecution(ctx, expID, false, 0, true)
	if err != nil {
		return err
	}

	go func() {
		defer e.unregisterActiveExp(expID, exec)
		_, _ = e.executeExperimentPlan(runCtx, exec, plan)
	}()
	return nil
}

// RunExperimentSync validates criteria, appends experiment_event(status="running"), and synchronously
// runs the interleaved A/B experiment to completion, paused_cost_cap, or cancellation.
func (e *Engine) RunExperimentSync(ctx context.Context, expID string) (ExperimentOutcome, error) {
	runCtx, exec, plan, err := e.prepareExperimentExecution(ctx, expID, false, 0, false)
	if err != nil {
		return ExperimentOutcome{}, err
	}
	defer e.unregisterActiveExp(expID, exec)
	return e.executeExperimentPlan(runCtx, exec, plan)
}

// ResumeExperiment resumes a paused_cost_cap experiment by verifying newCostCap > currentCap,
// appending experiment_event(status="running", cost_cap=newCostCap) (LE-01, ZERO SQL UPDATEs),
// and executing all remaining unexecuted (case, repeat, arm) pairs cleanly.
func (e *Engine) ResumeExperiment(ctx context.Context, expID string, newCostCap float64) error {
	_, err := e.ResumeExperimentSync(ctx, expID, newCostCap)
	return err
}

// ResumeExperimentSync is the outcome-returning companion to ResumeExperiment.
func (e *Engine) ResumeExperimentSync(ctx context.Context, expID string, newCostCap float64) (ExperimentOutcome, error) {
	runCtx, exec, plan, err := e.prepareExperimentExecution(ctx, expID, true, newCostCap, false)
	if err != nil {
		return ExperimentOutcome{}, err
	}
	defer e.unregisterActiveExp(expID, exec)
	return e.executeExperimentPlan(runCtx, exec, plan)
}

// --- Execution Planning & Interleaved Pair Scheduling ---

type scheduledPair struct {
	caseIdx  int
	repeat   int
	caseItem loadedCase
	arms     []string // e.g. ["A", "B"] or ["B", "A"] (filtered to unexecuted arms on resume)
}

type loadedCase struct {
	Case       store.Case
	IsTarget   bool
	Message    string
	Scenario   *store.Scenario
	Turns      []runners.ScenarioTurn
	MockTools  []runners.MockToolResponse
	InputFiles map[string][]byte
	Graders    []grade.GraderSpec
}

type experimentPlan struct {
	exp            store.Experiment
	state          store.ExperimentState
	expCases       []store.ExperimentCase
	change         store.Change
	pinnedEnv      store.Environment
	runner         runners.Runner
	criteriaDoc    criteriaDocument
	dataClass      store.DataClass
	aVersion       store.PromptVersion
	bVersion       store.PromptVersion
	aFiles         map[string][]byte
	bFiles         map[string][]byte
	pairs          []scheduledPair
	totalPlanned   int
	existingRuns   []store.Run
	initialSpent   float64
	initialSamples int
	initialPerRun  float64
	startOrder     int64
	isResume       bool
}

func (e *Engine) prepareExperimentExecution(
	ctx context.Context,
	expID string,
	isResume bool,
	newCostCap float64,
	detachCallerCtx bool,
) (context.Context, *activeExecution, *experimentPlan, error) {
	if e.Store == nil || e.Runners == nil {
		return nil, nil, nil, fmt.Errorf("%w: engine store and runners registry are required", ErrInvalidRequest)
	}

	exp, state, expCases, err := e.Store.GetExperiment(ctx, expID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, nil, nil, fmt.Errorf("%w: %s", ErrExperimentNotFound, expID)
		}
		return nil, nil, nil, err
	}

	if isResume {
		if state.Status != "paused_cost_cap" {
			return nil, nil, nil, fmt.Errorf("%w: current status is %q", ErrExperimentNotPaused, state.Status)
		}
		if newCostCap <= state.EffectiveCostCap {
			return nil, nil, nil, fmt.Errorf("%w: new=%.4f <= current=%.4f", ErrCostCapNotIncreased, newCostCap, state.EffectiveCostCap)
		}
	} else {
		if state.Status != "draft" && state.Status != "ready" {
			return nil, nil, nil, fmt.Errorf("%w: cannot start experiment in status %q", ErrInvalidExperimentState, state.Status)
		}
	}

	// Defense-in-depth F-09 criteria check before locking running state.
	critDoc, err := e.loadCriteriaDocument(exp.CriteriaBlob)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := critDoc.Criteria.Validate(); err != nil {
		return nil, nil, nil, err
	}

	pinnedEnv, err := e.Store.GetEnvironment(ctx, exp.EnvironmentID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("load pinned environment: %w", err)
	}
	runner, ok := e.Runners.Get(pinnedEnv.Runner)
	if !ok {
		return nil, nil, nil, fmt.Errorf("%w: %s", ErrRunnerNotFound, pinnedEnv.Runner)
	}

	ch, _, err := e.Store.GetChangeByID(ctx, exp.ChangeID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("load change %s: %w", exp.ChangeID, err)
	}
	aVer, err := e.Store.GetPromptVersion(ctx, ch.AVersion)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("load version A %s: %w", ch.AVersion, err)
	}
	bVer, err := e.Store.GetPromptVersion(ctx, ch.BVersion)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("load version B %s: %w", ch.BVersion, err)
	}
	aFiles, _, err := diff.ReadVersionFiles(e.Store, aVer.ManifestBlob)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read version A files: %w", err)
	}
	bFiles, _, err := diff.ReadVersionFiles(e.Store, bVer.ManifestBlob)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("read version B files: %w", err)
	}

	loadedCases := make([]loadedCase, 0, len(expCases))
	caseIDs := make([]string, 0, len(expCases))
	for _, ec := range expCases {
		lc, err := e.loadCaseData(ctx, ec.CaseID, ec.IsTarget)
		if err != nil {
			return nil, nil, nil, err
		}
		loadedCases = append(loadedCases, lc)
		caseIDs = append(caseIDs, ec.CaseID)
	}
	if len(loadedCases) == 0 {
		return nil, nil, nil, fmt.Errorf("%w: experiment has no cases", ErrInvalidRequest)
	}

	dataClass, err := e.Store.EffectiveExperimentClass(ctx, expID)
	if err != nil {
		// Fail closed to local-only (D-10f).
		dataClass = store.ClassLocalOnly
	}

	existingRuns, err := e.Store.ListExperimentRuns(ctx, expID)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("list existing runs: %w", err)
	}

	type runSlotKey struct {
		caseID string
		repeat int
		arm    string
	}
	doneKeys := make(map[runSlotKey]bool, len(existingRuns))
	var initialSpent float64
	var initialSamples int
	var maxOrder int64
	for _, r := range existingRuns {
		if r.Status != runners.StatusCancelled {
			doneKeys[runSlotKey{caseID: r.CaseID, repeat: r.Repeat, arm: r.Arm}] = true
		}
		initialSpent += r.CostUSD
		if r.Status != runners.StatusEnvFailed {
			initialSamples++
		}
		if int64(r.Order) > maxOrder {
			maxOrder = int64(r.Order)
		}
	}

	// Build exact (caseIdx + rep) % 2 interleaved pair schedule (02-design.md §6.2).
	totalPlanned := len(loadedCases) * exp.RunsPerCase * 2
	pairs := make([]scheduledPair, 0, len(loadedCases)*exp.RunsPerCase)
	for caseIdx, lc := range loadedCases {
		for rep := 0; rep < exp.RunsPerCase; rep++ {
			var pairArms []string
			if (caseIdx+rep)%2 == 0 {
				pairArms = []string{"A", "B"}
			} else {
				pairArms = []string{"B", "A"}
			}
			var pending []string
			for _, arm := range pairArms {
				if !doneKeys[runSlotKey{caseID: lc.Case.ID, repeat: rep, arm: arm}] {
					pending = append(pending, arm)
				}
			}
			if len(pending) > 0 {
				pairs = append(pairs, scheduledPair{
					caseIdx:  caseIdx,
					repeat:   rep,
					caseItem: lc,
					arms:     pending,
				})
			}
		}
	}

	perRunEst, _, _ := e.estimatePerRunCost(ctx, exp.ProjectID, runner, pinnedEnv.Model, caseIDs)

	// Register active execution with cancelable context before appending running event.
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	exec, err := e.registerActiveExp(expID, cancel)
	if err != nil {
		cancel()
		return nil, nil, nil, err
	}

	// Append running event (LE-01: ResumeExperiment carries raised cost_cap with ZERO SQL UPDATEs).
	ev := store.ExperimentEvent{
		ExperimentID: expID,
		Status:       "running",
		Reason:       "started",
	}
	if isResume {
		capCopy := newCostCap
		ev.CostCap = &capCopy
		ev.Reason = "resumed_with_raised_cap"
	}
	if _, err := e.Store.AppendExperimentEvent(ctx, ev); err != nil {
		e.unregisterActiveExp(expID, exec)
		return nil, nil, nil, fmt.Errorf("append running experiment_event: %w", err)
	}

	updatedState, err := e.Store.GetEffectiveExperimentState(ctx, expID)
	if err != nil {
		e.unregisterActiveExp(expID, exec)
		return nil, nil, nil, err
	}

	e.TelemetryHook.emitExperimentStatus(ExperimentStatusTelemetry{
		ExperimentID:  expID,
		Status:        "running",
		Reason:        ev.Reason,
		CompletedRuns: len(existingRuns),
		TotalRuns:     totalPlanned,
		SpentUSD:      initialSpent,
		CostCap:       updatedState.EffectiveCostCap,
	})

	// Emit read-only event/experiment.before to subscribed plugins (F-31, F-32).
	if e.Plugins != nil && !isResume {
		_, _ = e.Plugins.BroadcastEvent(ctx, plugins.EventExperimentBefore, dataClass, plugins.ExperimentBeforeEventPayload{
			ExperimentID:  exp.ID,
			ProjectID:     exp.ProjectID,
			ChangeID:      exp.ChangeID,
			EnvironmentID: exp.EnvironmentID,
			CaseIDs:       caseIDs,
			RunsPerCase:   exp.RunsPerCase,
			CostCap:       updatedState.EffectiveCostCap,
		})
	}

	plan := &experimentPlan{
		exp:            exp,
		state:          updatedState,
		expCases:       expCases,
		change:         ch,
		pinnedEnv:      pinnedEnv,
		runner:         runner,
		criteriaDoc:    critDoc,
		dataClass:      dataClass,
		aVersion:       aVer,
		bVersion:       bVer,
		aFiles:         aFiles,
		bFiles:         bFiles,
		pairs:          pairs,
		totalPlanned:   totalPlanned,
		existingRuns:   existingRuns,
		initialSpent:   initialSpent,
		initialSamples: initialSamples,
		initialPerRun:  perRunEst,
		startOrder:     maxOrder,
		isResume:       isResume,
	}

	// For synchronous calls, propagate caller ctx cancellation into exec;
	// for async StartExperiment, detach so returning an HTTP response never cancels the background run.
	if !detachCallerCtx && ctx != nil && ctx.Done() != nil {
		go func() {
			select {
			case <-ctx.Done():
				select {
				case <-exec.done:
				default:
					exec.requestCancel("context_cancelled")
				}
			case <-exec.done:
			}
		}()
	}

	return runCtx, exec, plan, nil
}

type budgetTracker struct {
	mu             sync.Mutex
	spentUSD       float64
	inFlightEstUSD float64
	sampleCount    int
	initialPerRun  float64
	paused         bool
}

func (b *budgetTracker) perRunEstimateLocked() float64 {
	if b.sampleCount > 0 {
		obs := b.spentUSD / float64(b.sampleCount)
		if obs > 0 {
			return obs
		}
		// Observed zero-cost (e.g. local Ollama model).
		return 0
	}
	return b.initialPerRun
}

// tryReserve checks effective cost cap before starting a pair or arm and reserves estimated spend.
func (b *budgetTracker) tryReserve(effectiveCap float64, armsCount int) (reserved float64, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.paused {
		return 0, false
	}
	est := b.perRunEstimateLocked() * float64(armsCount)
	if b.spentUSD+b.inFlightEstUSD+est > effectiveCap+costEpsilon {
		b.paused = true
		return 0, false
	}
	b.inFlightEstUSD += est
	return est, true
}

func (b *budgetTracker) releaseReserve(reserved float64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.inFlightEstUSD -= reserved
	if b.inFlightEstUSD < 0 {
		b.inFlightEstUSD = 0
	}
}

func (b *budgetTracker) recordRunActual(actualUSD float64, counted bool) float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.spentUSD += actualUSD
	if counted {
		b.sampleCount++
	}
	return b.spentUSD
}

func (b *budgetTracker) checkNextRunWithinCap(effectiveCap float64, currentReserved float64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.paused {
		return false
	}
	// Release any remaining reservation of this pair for the check and test against updated perRunEstimate.
	otherInFlight := b.inFlightEstUSD - currentReserved
	if otherInFlight < 0 {
		otherInFlight = 0
	}
	nextEst := b.perRunEstimateLocked()
	if b.spentUSD+otherInFlight+nextEst > effectiveCap+costEpsilon {
		b.paused = true
		return false
	}
	return true
}

func (b *budgetTracker) snapshot() (spent float64, paused bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.spentUSD, b.paused
}

func (e *Engine) executeExperimentPlan(ctx context.Context, exec *activeExecution, plan *experimentPlan) (ExperimentOutcome, error) {
	budget := &budgetTracker{
		spentUSD:      plan.initialSpent,
		sampleCount:   plan.initialSamples,
		initialPerRun: plan.initialPerRun,
	}
	var orderSeq atomic.Int64
	orderSeq.Store(plan.startOrder)

	conc := e.Concurrency
	if conc <= 0 {
		conc = defaultConcurrency
	}
	if len(plan.pairs) < conc && len(plan.pairs) > 0 {
		conc = len(plan.pairs)
	}

	pairCh := make(chan scheduledPair, len(plan.pairs))
	for _, p := range plan.pairs {
		pairCh <- p
	}
	close(pairCh)

	var wg sync.WaitGroup
	for w := 0; w < conc; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for pair := range pairCh {
				if cancelled, _ := exec.isCancelled(); cancelled || ctx.Err() != nil {
					return
				}
				if _, paused := budget.snapshot(); paused {
					return
				}

				// Acquire ONE slot for the entire (case_i, repeat_r) pair so Arm A and Arm B share
				// identical slot-k/home and slot-k/work paths sequentially (02-design.md §5.4).
				slot, err := e.AcquireSlot(ctx)
				if err != nil {
					return
				}

				// Check fresh effective cost cap from append-only events (LE-01) before starting pair.
				st, stErr := e.Store.GetEffectiveExperimentState(context.WithoutCancel(ctx), plan.exp.ID)
				if stErr != nil {
					e.ReleaseSlot(slot)
					return
				}
				reserved, ok := budget.tryReserve(st.EffectiveCostCap, len(pair.arms))
				if !ok {
					e.ReleaseSlot(slot)
					return
				}

				e.executePairOnSlot(ctx, exec, plan, pair, slot, budget, reserved, &orderSeq)
				budget.releaseReserve(reserved)
				e.ReleaseSlot(slot)
			}
		}()
	}
	wg.Wait()

	commitCtx := context.WithoutCancel(ctx)
	_, pausedForCostCap := budget.snapshot()
	cancelled, cancelReason := exec.isCancelled()
	if !cancelled && ctx.Err() != nil {
		cancelled = true
		cancelReason = "cancelled"
	}

	if cancelled {
		if cancelReason == "" {
			cancelReason = "cancelled_by_author"
		}
		return e.finalizeExperimentTerminal(commitCtx, plan.exp.ID, "cancelled", cancelReason)
	}

	if pausedForCostCap {
		return e.finalizeExperimentPaused(commitCtx, plan.exp.ID, "cost_cap_exceeded")
	}

	return e.finalizeExperimentTerminal(commitCtx, plan.exp.ID, "completed", "all_runs_completed")
}

func (e *Engine) executePairOnSlot(
	ctx context.Context,
	exec *activeExecution,
	plan *experimentPlan,
	pair scheduledPair,
	slot Slot,
	budget *budgetTracker,
	pairReserved float64,
	orderSeq *atomic.Int64,
) {
	for armIdx, arm := range pair.arms {
		if cancelled, _ := exec.isCancelled(); cancelled || ctx.Err() != nil {
			return
		}

		// Before EVERY run: re-check effective cost cap from store (LE-01).
		if armIdx > 0 {
			st, err := e.Store.GetEffectiveExperimentState(context.WithoutCancel(ctx), plan.exp.ID)
			if err != nil {
				return
			}
			if !budget.checkNextRunWithinCap(st.EffectiveCostCap, pairReserved) {
				return
			}
		}

		orderNum := int(orderSeq.Add(1))
		bundle, invoked := e.executeExperimentArmRun(ctx, exec, plan, pair, arm, slot, orderNum)
		budget.recordRunActual(bundle.Run.CostUSD, invoked)

		// Archive sanitized files and wipe slot completely before the second arm runs on this slot (02-design.md §5.4).
		archiveAndResetSlot(e.DataDir, slot, bundle.Run.ID)
	}
}

func (e *Engine) executeExperimentArmRun(
	ctx context.Context,
	exec *activeExecution,
	plan *experimentPlan,
	pair scheduledPair,
	arm string,
	slot Slot,
	orderNum int,
) (store.RunBundle, bool) {
	runID := store.NewULID()
	startedAt := store.NowRFC3339()

	var version store.PromptVersion
	var promptFiles map[string][]byte
	if arm == "A" {
		version = plan.aVersion
		promptFiles = plan.aFiles
	} else {
		version = plan.bVersion
		promptFiles = plan.bFiles
	}

	caseItem := pair.caseItem
	var scenarioID string
	if caseItem.Scenario != nil {
		scenarioID = caseItem.Scenario.ID
	}

	baseRun := store.Run{
		ID:                   runID,
		RunKind:              "experiment",
		ExperimentID:         plan.exp.ID,
		ProjectID:            plan.exp.ProjectID,
		VersionID:            version.ID,
		EnvironmentID:        plan.exp.EnvironmentID,
		CaseID:               caseItem.Case.ID,
		ScenarioID:           scenarioID,
		Arm:                  arm,
		Repeat:               pair.repeat,
		Slot:                 slot.Index,
		Order:                orderNum,
		Status:               runners.StatusFailed,
		ContextCaptureStatus: runners.ContextCaptureUnknown,
		AnsweredModels:       "[]",
		CostSource:           runners.CostSourceReported,
		StartedAt:            startedAt,
	}

	commitCtx := context.WithoutCancel(ctx)

	// Step 1 (F-08): Re-check runner version BEFORE prepare/run to catch mid-experiment binary updates immediately.
	curVer, verErr := plan.runner.Version(ctx)
	if verErr != nil || strings.TrimSpace(curVer) != strings.TrimSpace(plan.pinnedEnv.RunnerVersion) {
		reason := fmt.Sprintf("fingerprint_mismatch:version:%s->%s", plan.pinnedEnv.RunnerVersion, strings.TrimSpace(curVer))
		if verErr != nil {
			reason = fmt.Sprintf("fingerprint_mismatch:version_probe_error:%v", verErr)
		}
		baseRun.Status = runners.StatusEnvFailed
		baseRun.EnvFailureReason = reason
		bundle := store.RunBundle{Run: baseRun}
		_, _ = e.Store.CommitRunAtomic(commitCtx, bundle)
		e.emitRunCompletedAndEvent(commitCtx, bundle, plan.dataClass)
		return bundle, false
	}

	// Step 2: Build RunSpec and prepare isolated slot.
	runSpec := e.buildExperimentRunSpec(runID, plan, caseItem, version, promptFiles, slot)
	prepared, prepErr := plan.runner.Prepare(ctx, runSpec)
	if prepErr != nil {
		if ctx.Err() != nil {
			baseRun.Status = runners.StatusCancelled
		} else {
			baseRun.Status = runners.StatusEnvFailed
			baseRun.EnvFailureReason = fmt.Sprintf("prepare_failed:%v", prepErr)
		}
		bundle := store.RunBundle{Run: baseRun}
		_, _ = e.Store.CommitRunAtomic(commitCtx, bundle)
		e.emitRunCompletedAndEvent(commitCtx, bundle, plan.dataClass)
		return bundle, false
	}

	// Step 3 (F-08): Re-check full normalized environment fingerprint against pinned experiment environment.
	actualEnv := normalizeExperimentEnvironment(prepared.Environment, plan.criteriaDoc.AllowList, plan.criteriaDoc.DeclaredMCPs, prepared.Mocked)
	if drifted, driftReason := runners.CheckFingerprintDrift(plan.pinnedEnv, actualEnv); drifted {
		baseRun.Status = runners.StatusEnvFailed
		baseRun.EnvFailureReason = driftReason
		bundle := store.RunBundle{Run: baseRun}
		_, _ = e.Store.CommitRunAtomic(commitCtx, bundle)
		e.emitRunCompletedAndEvent(commitCtx, bundle, plan.dataClass)
		return bundle, false
	}

	// Step 4 (N-01): Egress authorization gate (Row 1/2 + INF-15 secret scan + audit row).
	if err := e.authorizeRunEgress(ctx, plan.runner, runID, plan.dataClass, runSpec); err != nil {
		baseRun.Status = runners.StatusEnvFailed
		baseRun.EnvFailureReason = fmt.Sprintf("egress_denied:%v", err)
		bundle := store.RunBundle{Run: baseRun}
		_, _ = e.Store.CommitRunAtomic(commitCtx, bundle)
		e.emitRunCompletedAndEvent(commitCtx, bundle, plan.dataClass)
		return bundle, false
	}

	// Step 5: Execute runner with live telemetry & PID tracking (INF-04).
	bundle := e.invokeAndGradeRun(
		ctx,
		exec,
		plan.runner,
		prepared,
		baseRun,
		caseItem.Graders,
		plan.criteriaDoc.AllowedCommands,
		plan.dataClass,
		plan.pinnedEnv,
		plan.criteriaDoc.Judge,
	)

	// Step 6 (LE-03): Atomic commit of run + all 5 child tables.
	_, _ = e.Store.CommitRunAtomic(commitCtx, bundle)

	// Step 7: Live telemetry + post-run cleaned-artifact-only event/run.completed (F-32, D-10a).
	e.emitRunCompletedAndEvent(commitCtx, bundle, plan.dataClass)

	return bundle, bundle.Run.Status != runners.StatusEnvFailed
}

func (e *Engine) invokeAndGradeRun(
	ctx context.Context,
	exec *activeExecution,
	runner runners.Runner,
	prepared runners.Prepared,
	baseRun store.Run,
	graders []grade.GraderSpec,
	allowedCommands []string,
	dataClass store.DataClass,
	env store.Environment,
	judgeOpts JudgeOptions,
) store.RunBundle {
	var trackedMu sync.Mutex
	var trackedPIDs []int
	defer func() {
		trackedMu.Lock()
		pids := append([]int(nil), trackedPIDs...)
		trackedMu.Unlock()
		for _, pid := range pids {
			exec.untrackPID(pid)
		}
	}()

	sink := runners.FuncEventSink{
		ProcessStartFunc: func(pid int) {
			trackedMu.Lock()
			trackedPIDs = append(trackedPIDs, pid)
			trackedMu.Unlock()
			exec.trackPID(pid)
		},
		ContextTurnFunc: func(turn store.RunContextTurn) {
			e.TelemetryHook.emitContextTurn(baseRun.ID, baseRun.ExperimentID, turn)
		},
		TraceStepFunc: func(step store.TraceStep) {
			e.TelemetryHook.emitTraceStep(baseRun.ID, baseRun.ExperimentID, step)
		},
	}

	res, runErr := runner.Run(ctx, prepared, sink)

	// Ensure every run artifact (trace, cleaned_trace, reply, stderr, files, loaded_list) is stored in CAS.
	ensureRunArtifactsPersisted(e.Store, &res)

	r := baseRun
	r.Status = normalizeRunStatus(res.Status, runErr, ctx.Err())
	r.EnvFailureReason = res.EnvFailureReason
	r.ContextCaptureStatus = normalizeCaptureStatus(res.ContextCaptureStatus)
	r.SystemPromptHash = res.SystemPromptHash
	r.ToolsHash = res.ToolsHash
	r.AnsweredModels = encodeAnsweredModels(res.AnsweredModels)
	r.CostUSD = res.CostUSD
	if res.CostSource != "" {
		r.CostSource = res.CostSource
	}
	r.TokensIn = int(res.TokensIn)
	r.TokensOut = int(res.TokensOut)
	r.DurationMS = res.DurationMS

	// Handle runner errors that did not already produce a terminal status.
	if runErr != nil && r.Status != runners.StatusCancelled && r.Status != runners.StatusEnvFailed {
		normView := buildNormalizedTraceView(res, runErr)
		if reason := trace.ClassifyEnvFailure(normView, trace.EnvFailureOptions{
			RunFailed:       true,
			ProcessCrashed:  true,
			TimedOut:        errors.Is(runErr, context.DeadlineExceeded),
			ErrorMessage:    runErr.Error(),
			AllowedCommands: allowedCommands,
			AllowList:       prepared.AllowList,
		}); reason != "" {
			r.Status = runners.StatusEnvFailed
			r.EnvFailureReason = reason
		} else {
			r.Status = runners.StatusFailed
		}
	}

	bundle := store.RunBundle{
		Run:             r,
		Artifacts:       res.Artifacts,
		ContextTurns:    res.ContextTurns,
		TraceSteps:      res.Steps,
		BehaviourEvents: res.BehaviourEvents,
	}

	// Evaluate case graders when the run completed (neither cancelled nor env_failed).
	if r.Status != runners.StatusCancelled && r.Status != runners.StatusEnvFailed && len(graders) > 0 {
		gradeDeps := e.buildGradeDeps(dataClass, env, runner, judgeOpts)
		grs, gradeErr := grade.EvaluateRun(ctx, bundle, graders, gradeDeps)
		bundle.GraderResults = grs
		if r.Status == runners.StatusPassed {
			if gradeErr != nil || !grade.AllGradersPassed(grs) {
				bundle.Run.Status = runners.StatusFailed
			}
		}
	}

	// F-12 post-grading env_failed reclassification (e.g. denied_allowed_command:<cmd>).
	if bundle.Run.Status == runners.StatusFailed {
		normView := buildNormalizedTraceView(res, runErr)
		if reason := trace.ClassifyEnvFailure(normView, trace.EnvFailureOptions{
			RunFailed:       true,
			AllowedCommands: allowedCommands,
			AllowList:       prepared.AllowList,
		}); reason != "" {
			bundle.Run.Status = runners.StatusEnvFailed
			bundle.Run.EnvFailureReason = reason
		}
	}

	return bundle
}

func (e *Engine) finalizeExperimentPaused(ctx context.Context, expID, reason string) (ExperimentOutcome, error) {
	mu := e.expLock(expID)
	mu.Lock()
	defer mu.Unlock()

	exp, state, expCases, err := e.Store.GetExperiment(ctx, expID)
	if err != nil {
		return ExperimentOutcome{}, err
	}
	if state.Status == "running" {
		if _, err := e.Store.AppendExperimentEvent(ctx, store.ExperimentEvent{
			ExperimentID: expID,
			Status:       "paused_cost_cap",
			Reason:       reason,
		}); err != nil {
			return ExperimentOutcome{}, err
		}
		state.Status = "paused_cost_cap"
	}

	runs, err := e.Store.ListExperimentRuns(ctx, expID)
	if err != nil {
		return ExperimentOutcome{}, err
	}
	spent, envFails := summarizeRuns(runs)
	totalPlanned := len(expCases) * exp.RunsPerCase * 2

	e.TelemetryHook.emitExperimentStatus(ExperimentStatusTelemetry{
		ExperimentID:  expID,
		Status:        "paused_cost_cap",
		Reason:        reason,
		CompletedRuns: len(runs),
		TotalRuns:     totalPlanned,
		SpentUSD:      spent,
		CostCap:       state.EffectiveCostCap,
	})

	return ExperimentOutcome{
		ExperimentID:     expID,
		Status:           "paused_cost_cap",
		PausedReason:     reason,
		Runs:             runs,
		Verdicts:         nil, // LE-02: never persist verdicts while non-terminal
		SpentUSD:         spent,
		CostCap:          state.EffectiveCostCap,
		CompletedRuns:    len(runs),
		TotalPlannedRuns: totalPlanned,
		EnvFailures:      envFails,
	}, nil
}

func (e *Engine) finalizeExperimentTerminal(ctx context.Context, expID, terminalStatus, reason string) (ExperimentOutcome, error) {
	mu := e.expLock(expID)
	mu.Lock()
	defer mu.Unlock()

	exp, state, expCases, err := e.Store.GetExperiment(ctx, expID)
	if err != nil {
		return ExperimentOutcome{}, err
	}

	alreadyTerminal := state.Status == "completed" || state.Status == "cancelled"
	if !alreadyTerminal {
		if _, err := e.Store.AppendExperimentEvent(ctx, store.ExperimentEvent{
			ExperimentID: expID,
			Status:       terminalStatus,
			Reason:       reason,
		}); err != nil {
			return ExperimentOutcome{}, err
		}
		state.Status = terminalStatus
	}

	runs, err := e.Store.ListExperimentRuns(ctx, expID)
	if err != nil {
		return ExperimentOutcome{}, err
	}
	spent, envFails := summarizeRuns(runs)
	totalPlanned := len(expCases) * exp.RunsPerCase * 2

	// Load full RunBundles for verdict calculation.
	bundles := make([]store.RunBundle, 0, len(runs))
	for _, r := range runs {
		b, err := e.Store.GetRun(ctx, r.ID)
		if err != nil {
			return ExperimentOutcome{}, err
		}
		bundles = append(bundles, b)
	}

	targetCases := make(map[string]bool, len(expCases))
	for _, ec := range expCases {
		if ec.IsTarget {
			targetCases[ec.CaseID] = true
		}
	}

	computedVerdicts, adoptionAllowed := grade.ComputeVerdicts(expID, bundles, targetCases)

	// LE-02: Persist immutable verdicts ONCE after reaching terminal state.
	existingVerdicts, err := e.Store.ListExperimentVerdicts(ctx, expID)
	if err != nil {
		return ExperimentOutcome{}, err
	}
	persistedVerdicts := existingVerdicts
	if len(existingVerdicts) == 0 && len(computedVerdicts) > 0 {
		for _, v := range computedVerdicts {
			if err := e.Store.AppendVerdict(ctx, v); err != nil {
				return ExperimentOutcome{}, fmt.Errorf("append terminal verdict: %w", err)
			}
		}
		persistedVerdicts = computedVerdicts
	}

	if !alreadyTerminal {
		e.TelemetryHook.emitExperimentStatus(ExperimentStatusTelemetry{
			ExperimentID:  expID,
			Status:        state.Status,
			Reason:        reason,
			CompletedRuns: len(runs),
			TotalRuns:     totalPlanned,
			SpentUSD:      spent,
			CostCap:       state.EffectiveCostCap,
		})
		e.TelemetryHook.emitVerdictUpdated(expID, persistedVerdicts, adoptionAllowed)

		if e.Plugins != nil {
			dataClass, clsErr := e.Store.EffectiveExperimentClass(ctx, expID)
			if clsErr != nil {
				dataClass = store.ClassLocalOnly
			}
			summary := map[string]any{
				"adoptionAllowed": adoptionAllowed,
				"caseCount":       len(expCases),
				"verdictCount":    len(persistedVerdicts),
				"envFailures":     envFails,
			}
			_, _ = e.Plugins.BroadcastEvent(ctx, plugins.EventExperimentCompleted, dataClass, plugins.ExperimentCompletedEventPayload{
				ExperimentID:   expID,
				Status:         state.Status,
				VerdictSummary: summary,
				TotalCostUSD:   spent,
			})
		}
	}

	return ExperimentOutcome{
		ExperimentID:     expID,
		Status:           state.Status,
		Runs:             runs,
		Verdicts:         persistedVerdicts,
		AdoptionAllowed:  adoptionAllowed,
		SpentUSD:         spent,
		CostCap:          state.EffectiveCostCap,
		CompletedRuns:    len(runs),
		TotalPlannedRuns: totalPlanned,
		EnvFailures:      envFails,
	}, nil
}

// --- Helpers for Environment Pinning, Cost Estimation, Case Loading & Artifact Persistence ---

func (e *Engine) buildEnvironmentForEstimate(
	ctx context.Context,
	runner runners.Runner,
	spec EnvironmentSpec,
	mocked bool,
) (store.Environment, error) {
	// Try probing via Prepare when possible so settings_hash matches CreateExperiment exactly;
	// if key is not configured yet, fall back to deterministic fingerprint without blocking estimate.
	if env, err := e.probeAndPinEnvironment(ctx, runner, spec, mocked); err == nil {
		return env, nil
	} else if !errors.Is(err, runners.ErrAPIKeyRequiredForControlled) && !errors.Is(err, runners.ErrProviderKeyMissing) {
		return store.Environment{}, err
	}

	mode := resolveMode(runner, spec.Mode)
	authMode := resolveAuthMode(runner, mode, spec.AuthMode)
	ver, _ := runner.Version(ctx)

	tools := spec.AllowedTools
	if len(tools) == 0 && len(spec.ToolDefs) > 0 {
		for _, td := range spec.ToolDefs {
			if td.Name != "" {
				tools = append(tools, td.Name)
			}
		}
	}

	var allowHash string
	if runner.Capabilities().ReportsLoaded {
		al := slotIndependentAllowList(spec.AllowList, spec.DeclaredMCPs)
		allowHash = trace.HashAllowList(al)
	}
	settingsHash := runners.ComputeSettingsHash(map[string]any{
		"runner":     runner.Name(),
		"max_tokens": spec.MaxTokens,
		"mock_tools": len(spec.MockTools),
	}, mocked)

	env := store.Environment{
		Runner:        runner.Name(),
		RunnerVersion: strings.TrimSpace(ver),
		Mode:          mode,
		AuthMode:      authMode,
		Model:         strings.TrimSpace(spec.Model),
		Effort:        strings.TrimSpace(spec.Effort),
		Tools:         runners.CanonicalToolsString(tools),
		SettingsHash:  settingsHash,
		AllowListHash: allowHash,
		OS:            runners.CurrentOSVersion(),
	}
	env.ID = runners.ComputeEnvironmentFingerprintWithOptions(env, runners.FingerprintOptions{Mock: mocked})
	return env, nil
}

func (e *Engine) probeAndPinEnvironment(
	ctx context.Context,
	runner runners.Runner,
	spec EnvironmentSpec,
	mocked bool,
) (store.Environment, error) {
	mode := resolveMode(runner, spec.Mode)
	authMode := resolveAuthMode(runner, mode, spec.AuthMode)

	// Explicit D-09 guard: controlled mode on non-local runners never permits oauth.
	if mode == runners.ModeControlled && !runner.Capabilities().LocalLoopbackOnly && authMode == runners.AuthModeOAuth {
		return store.Environment{}, fmt.Errorf("%w: oauth cannot be used in controlled mode", ErrAPIKeyRequiredForControlled)
	}

	probeDir, cleanup, err := e.makeProbeDir()
	if err != nil {
		return store.Environment{}, err
	}
	defer cleanup()

	var mockTools []runners.MockToolResponse
	if mocked {
		if len(spec.MockTools) > 0 {
			mockTools = spec.MockTools
		} else {
			mockTools = []runners.MockToolResponse{{ToolName: "__mock__"}}
		}
	}

	probeSpec := runners.RunSpec{
		RunID:            "probe-" + store.NewULID(),
		Slot:             0,
		SlotDir:          probeDir,
		Mode:             mode,
		AuthMode:         authMode,
		Model:            spec.Model,
		Effort:           spec.Effort,
		MaxTokens:        spec.MaxTokens,
		DisableSlashCmds: spec.DisableSlashCmds,
		AllowedTools:     spec.AllowedTools,
		AllowedCommands:  spec.AllowedCommands,
		ToolDefs:         spec.ToolDefs,
		MCPConfigJSON:    spec.MCPConfigJSON,
		DeclaredMCPs:     spec.DeclaredMCPs,
		AllowList:        cloneAllowList(spec.AllowList),
		MockTools:        mockTools,
	}

	prepared, err := runner.Prepare(ctx, probeSpec)
	if err != nil {
		return store.Environment{}, err
	}
	return normalizeExperimentEnvironment(prepared.Environment, spec.AllowList, spec.DeclaredMCPs, mocked), nil
}

// normalizeExperimentEnvironment removes slot-specific ExpectedCWD from AllowListHash
// so slot-0 and slot-1 produce identical environment fingerprints during multi-slot execution (F-08).
func normalizeExperimentEnvironment(
	env store.Environment,
	baseAllowList *trace.AllowListCheck,
	declaredMCPs []string,
	mocked bool,
) store.Environment {
	if env.AllowListHash != "" {
		al := slotIndependentAllowList(baseAllowList, declaredMCPs)
		env.AllowListHash = trace.HashAllowList(al)
	}
	env.ID = runners.ComputeEnvironmentFingerprintWithOptions(env, runners.FingerprintOptions{Mock: mocked})
	return env
}

func slotIndependentAllowList(override *trace.AllowListCheck, declaredMCPs []string) trace.AllowListCheck {
	var al trace.AllowListCheck
	if override != nil {
		al = *override
		if len(override.AllowedSkills) > 0 {
			al.AllowedSkills = append([]string(nil), override.AllowedSkills...)
		}
		if len(override.AllowedPlugins) > 0 {
			al.AllowedPlugins = append([]string(nil), override.AllowedPlugins...)
		}
		if len(override.AllowedTools) > 0 {
			al.AllowedTools = append([]string(nil), override.AllowedTools...)
		}
		if len(override.AllowedMCPServers) > 0 {
			al.AllowedMCPServers = append([]string(nil), override.AllowedMCPServers...)
		}
		if len(override.AllowedMemoryPaths) > 0 {
			al.AllowedMemoryPaths = append([]string(nil), override.AllowedMemoryPaths...)
		}
		if len(override.BuiltinSkills) > 0 {
			al.BuiltinSkills = append([]string(nil), override.BuiltinSkills...)
		}
		if len(override.BuiltinPlugins) > 0 {
			al.BuiltinPlugins = append([]string(nil), override.BuiltinPlugins...)
		}
	}
	al.ExpectedCWD = ""
	if len(al.AllowedMCPServers) == 0 && len(declaredMCPs) > 0 {
		al.AllowedMCPServers = append([]string(nil), declaredMCPs...)
	}
	return al
}

func cloneAllowList(in *trace.AllowListCheck) *trace.AllowListCheck {
	if in == nil {
		return nil
	}
	cp := *in
	if len(in.AllowedSkills) > 0 {
		cp.AllowedSkills = append([]string(nil), in.AllowedSkills...)
	}
	if len(in.AllowedPlugins) > 0 {
		cp.AllowedPlugins = append([]string(nil), in.AllowedPlugins...)
	}
	if len(in.AllowedTools) > 0 {
		cp.AllowedTools = append([]string(nil), in.AllowedTools...)
	}
	if len(in.AllowedMCPServers) > 0 {
		cp.AllowedMCPServers = append([]string(nil), in.AllowedMCPServers...)
	}
	if len(in.AllowedMemoryPaths) > 0 {
		cp.AllowedMemoryPaths = append([]string(nil), in.AllowedMemoryPaths...)
	}
	if len(in.BuiltinSkills) > 0 {
		cp.BuiltinSkills = append([]string(nil), in.BuiltinSkills...)
	}
	if len(in.BuiltinPlugins) > 0 {
		cp.BuiltinPlugins = append([]string(nil), in.BuiltinPlugins...)
	}
	return &cp
}

func (e *Engine) estimatePerRunCost(
	ctx context.Context,
	projectID string,
	runner runners.Runner,
	model string,
	caseIDs []string,
) (perRunUSD float64, sampleCount int, source string) {
	if runner.Capabilities().LocalLoopbackOnly {
		return 0, 0, runners.CostSourceZeroLocal
	}

	if projectID != "" {
		caseSet := make(map[string]bool, len(caseIDs))
		for _, cid := range caseIDs {
			caseSet[cid] = true
		}
		if exps, err := e.Store.ListProjectExperiments(ctx, projectID); err == nil {
			var sum float64
			var cnt int
			for _, ex := range exps {
				env, err := e.Store.GetEnvironment(ctx, ex.Experiment.EnvironmentID)
				if err != nil {
					continue
				}
				if !strings.EqualFold(env.Runner, runner.Name()) || !strings.EqualFold(env.Model, model) {
					continue
				}
				runs, err := e.Store.ListExperimentRuns(ctx, ex.Experiment.ID)
				if err != nil {
					continue
				}
				for _, r := range runs {
					if r.Status == runners.StatusEnvFailed || r.Status == runners.StatusCancelled {
						continue
					}
					if len(caseSet) > 0 && !caseSet[r.CaseID] {
						continue
					}
					if r.CostUSD > 0 {
						sum += r.CostUSD
						cnt++
					}
				}
			}
			if cnt > 0 {
				return sum / float64(cnt), cnt, "historical"
			}
		}
	}

	return runners.EstimateTokenCostUSD(model, defaultEstTokensIn, defaultEstTokensOut), 0, runners.CostSourcePriceTable
}

func (e *Engine) resolveComparisonEnvironment(ctx context.Context, req EstimateRequest) *store.Environment {
	if req.CompareEnvironment != nil {
		cp := *req.CompareEnvironment
		return &cp
	}
	if req.CompareExperimentID != "" {
		if exp, _, _, err := e.Store.GetExperiment(ctx, req.CompareExperimentID); err == nil {
			if env, err := e.Store.GetEnvironment(ctx, exp.EnvironmentID); err == nil {
				return &env
			}
		}
	}
	if req.ProjectID != "" {
		changeID := req.ChangeID
		if changeID == "" && req.AVersionID != "" && req.BVersionID != "" {
			if ch, _, err := e.Store.GetChange(ctx, req.AVersionID, req.BVersionID); err == nil {
				changeID = ch.ID
			}
		}
		if changeID != "" {
			if exps, err := e.Store.ListProjectExperiments(ctx, req.ProjectID); err == nil {
				for _, ex := range exps {
					if ex.Experiment.ChangeID == changeID {
						if env, err := e.Store.GetEnvironment(ctx, ex.Experiment.EnvironmentID); err == nil {
							return &env
						}
					}
				}
			}
		}
	}
	return nil
}

func (e *Engine) resolveCreateExperimentCases(ctx context.Context, req CreateExperimentRequest) ([]store.ExperimentCase, []string, error) {
	seen := make(map[string]bool)
	var expCases []store.ExperimentCase
	var ids []string

	targetSet := make(map[string]bool, len(req.Criteria.TargetCases))
	for _, tc := range req.Criteria.TargetCases {
		targetSet[tc] = true
	}

	for _, cs := range req.Cases {
		cid := strings.TrimSpace(cs.CaseID)
		if cid == "" || seen[cid] {
			continue
		}
		if _, err := e.Store.GetCase(ctx, cid); err != nil {
			return nil, nil, fmt.Errorf("case %s: %w", cid, err)
		}
		seen[cid] = true
		expCases = append(expCases, store.ExperimentCase{CaseID: cid, IsTarget: cs.IsTarget})
		ids = append(ids, cid)
	}
	for _, cid := range req.CaseIDs {
		cid = strings.TrimSpace(cid)
		if cid == "" || seen[cid] {
			continue
		}
		if _, err := e.Store.GetCase(ctx, cid); err != nil {
			return nil, nil, fmt.Errorf("case %s: %w", cid, err)
		}
		seen[cid] = true
		isTarget := true
		if len(targetSet) > 0 {
			isTarget = targetSet[cid]
		}
		expCases = append(expCases, store.ExperimentCase{CaseID: cid, IsTarget: isTarget})
		ids = append(ids, cid)
	}
	if len(expCases) == 0 {
		return nil, nil, fmt.Errorf("%w: at least one case is required", ErrInvalidRequest)
	}
	return expCases, ids, nil
}

func (e *Engine) casesHaveMockedTools(ctx context.Context, caseIDs []string) (bool, error) {
	for _, cid := range caseIDs {
		c, err := e.Store.GetCase(ctx, cid)
		if err != nil {
			return false, err
		}
		if c.ScenarioID != "" {
			sc, err := e.Store.GetScenario(ctx, c.ScenarioID)
			if err != nil {
				return false, err
			}
			if sc.MockToolsBlob != "" {
				return true, nil
			}
		}
	}
	return false, nil
}

func (e *Engine) validateCaseMockConsistency(ctx context.Context, caseIDs []string, envMocked bool) (bool, error) {
	hasMocked := envMocked
	hasUnmocked := false
	for _, cid := range caseIDs {
		c, err := e.Store.GetCase(ctx, cid)
		if err != nil {
			return false, err
		}
		caseMocked := envMocked
		if c.ScenarioID != "" {
			sc, err := e.Store.GetScenario(ctx, c.ScenarioID)
			if err != nil {
				return false, err
			}
			if sc.MockToolsBlob != "" {
				caseMocked = true
			}
		}
		if caseMocked {
			hasMocked = true
		} else {
			hasUnmocked = true
		}
	}
	if hasMocked && hasUnmocked {
		return false, fmt.Errorf("%w: cannot mix mocked and unmocked cases in the same experiment (F-39)", ErrInvalidRequest)
	}
	return hasMocked, nil
}

func (e *Engine) resolveOrCreateChange(ctx context.Context, changeID, aVerID, bVerID string) (string, error) {
	if strings.TrimSpace(changeID) != "" {
		ch, _, err := e.Store.GetChangeByID(ctx, changeID)
		if err != nil {
			return "", fmt.Errorf("change %s: %w", changeID, err)
		}
		return ch.ID, nil
	}
	if strings.TrimSpace(aVerID) == "" || strings.TrimSpace(bVerID) == "" {
		return "", fmt.Errorf("%w: changeId or both aVersionId and bVersionId are required", ErrInvalidRequest)
	}
	if ch, _, err := e.Store.GetChange(ctx, aVerID, bVerID); err == nil {
		return ch.ID, nil
	}
	ch, _, err := diff.ComputeAndSaveChange(ctx, e.Store, aVerID, bVerID)
	if err != nil {
		return "", fmt.Errorf("compute and save change (%s -> %s): %w", aVerID, bVerID, err)
	}
	return ch.ID, nil
}

func (e *Engine) loadCriteriaDocument(criteriaBlob string) (criteriaDocument, error) {
	if strings.TrimSpace(criteriaBlob) == "" {
		return criteriaDocument{}, ErrCriteriaRequired
	}
	raw, err := e.Store.Blobs().Get(criteriaBlob)
	if err != nil {
		return criteriaDocument{}, fmt.Errorf("%w: read criteria_blob: %v", ErrCriteriaRequired, err)
	}
	var doc criteriaDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		// Backward compatibility: criteria_blob might hold plain Criteria JSON directly.
		var plain Criteria
		if err2 := json.Unmarshal(raw, &plain); err2 == nil && plain.Validate() == nil {
			return criteriaDocument{Criteria: plain}, nil
		}
		return criteriaDocument{}, fmt.Errorf("%w: invalid criteria json: %v", ErrCriteriaRequired, err)
	}
	if doc.Criteria.Validate() != nil {
		// Check if the JSON was top-level Criteria (question/passLine at root).
		var plain Criteria
		if err2 := json.Unmarshal(raw, &plain); err2 == nil && plain.Validate() == nil {
			doc.Criteria = plain
		}
	}
	return doc, nil
}

func (e *Engine) loadCaseData(ctx context.Context, caseID string, isTarget bool) (loadedCase, error) {
	c, err := e.Store.GetCase(ctx, caseID)
	if err != nil {
		return loadedCase{}, fmt.Errorf("load case %s: %w", caseID, err)
	}

	lc := loadedCase{
		Case:     c,
		IsTarget: isTarget,
	}

	if c.GradersBlob != "" {
		rawGraders, err := e.Store.Blobs().Get(c.GradersBlob)
		if err != nil {
			return loadedCase{}, fmt.Errorf("read graders blob for case %s: %w", caseID, err)
		}
		specs, err := grade.DecodeGraderSpecs(rawGraders)
		if err != nil {
			return loadedCase{}, fmt.Errorf("decode graders for case %s: %w", caseID, err)
		}
		lc.Graders = specs
	}

	if c.ScenarioID != "" {
		sc, err := e.Store.GetScenario(ctx, c.ScenarioID)
		if err != nil {
			return loadedCase{}, fmt.Errorf("load scenario %s for case %s: %w", c.ScenarioID, caseID, err)
		}
		lc.Scenario = &sc
		turns, err := e.loadScenarioTurns(sc.TurnsBlob)
		if err != nil {
			return loadedCase{}, err
		}
		lc.Turns = turns
		if len(turns) > 0 {
			lc.Message = turns[0].UserMessage
		}
		if sc.MockToolsBlob != "" {
			mocks, err := e.loadScenarioMockTools(sc.MockToolsBlob)
			if err != nil {
				return loadedCase{}, err
			}
			lc.MockTools = mocks
		}
		inputsHash := sc.InputsManifest
		if inputsHash == "" {
			inputsHash = c.InputsManifest
		}
		if inputsHash != "" {
			inputs, err := grade.LoadCaseInputs(e.Store, inputsHash)
			if err != nil {
				return loadedCase{}, fmt.Errorf("load scenario inputs %s: %w", sc.ID, err)
			}
			lc.InputFiles = inputs
		}
	} else {
		if c.MessageBlob != "" {
			rawMsg, err := e.Store.Blobs().Get(c.MessageBlob)
			if err != nil {
				return loadedCase{}, fmt.Errorf("read case message blob %s: %w", caseID, err)
			}
			lc.Message = string(rawMsg)
		}
		if c.InputsManifest != "" {
			inputs, err := grade.LoadCaseInputs(e.Store, c.InputsManifest)
			if err != nil {
				return loadedCase{}, fmt.Errorf("load case inputs %s: %w", caseID, err)
			}
			lc.InputFiles = inputs
		}
	}

	return lc, nil
}

func (e *Engine) buildExperimentRunSpec(
	runID string,
	plan *experimentPlan,
	lc loadedCase,
	ver store.PromptVersion,
	promptFiles map[string][]byte,
	slot Slot,
) runners.RunSpec {
	var allowedTools []string
	if plan.pinnedEnv.Tools != "" {
		_ = json.Unmarshal([]byte(plan.pinnedEnv.Tools), &allowedTools)
	}
	var timeout time.Duration
	if plan.criteriaDoc.TimeoutMS > 0 {
		timeout = time.Duration(plan.criteriaDoc.TimeoutMS) * time.Millisecond
	}
	var mcpBytes []byte
	if plan.criteriaDoc.MCPConfigJSON != "" {
		mcpBytes = []byte(plan.criteriaDoc.MCPConfigJSON)
	}

	return runners.RunSpec{
		RunID:            runID,
		Slot:             slot.Index,
		SlotDir:          slot.Dir,
		DataClass:        plan.dataClass,
		Actor:            "author",
		Target:           "experiment:" + plan.exp.ID,
		Mode:             plan.pinnedEnv.Mode,
		AuthMode:         plan.pinnedEnv.AuthMode,
		Model:            plan.pinnedEnv.Model,
		Effort:           plan.pinnedEnv.Effort,
		MaxTokens:        plan.criteriaDoc.MaxTokens,
		Timeout:          timeout,
		DisableSlashCmds: plan.criteriaDoc.DisableSlashCmds,
		PromptVersionID:  ver.ID,
		PromptKind:       ver.Kind,
		PromptFiles:      promptFiles,
		Message:          lc.Message,
		ScenarioTurns:    lc.Turns,
		MockTools:        lc.MockTools,
		InputFiles:       lc.InputFiles,
		AllowedTools:     allowedTools,
		AllowedCommands:  plan.criteriaDoc.AllowedCommands,
		ToolDefs:         plan.criteriaDoc.ToolDefs,
		MCPConfigJSON:    mcpBytes,
		DeclaredMCPs:     plan.criteriaDoc.DeclaredMCPs,
		AllowList:        cloneAllowList(plan.criteriaDoc.AllowList),
		TriggeredByEvent: false,
	}
}

func (e *Engine) authorizeRunEgress(
	ctx context.Context,
	runner runners.Runner,
	runID string,
	dataClass store.DataClass,
	spec runners.RunSpec,
) error {
	if e.Gate == nil {
		return nil
	}
	destKind := egress.DestModelProvider
	dest := "model_provider:" + providerFromRunner(runner.Name())
	if runner.Capabilities().LocalLoopbackOnly {
		destKind = egress.DestLoopbackModel
		dest = "loopback:" + runner.Name()
	}
	var sb strings.Builder
	sb.WriteString(spec.SystemPrompt)
	sb.WriteByte('\n')
	sb.WriteString(spec.Message)
	for _, t := range spec.ScenarioTurns {
		sb.WriteByte('\n')
		sb.WriteString(t.UserMessage)
	}
	_, err := e.Gate.Prepare(ctx, egress.Request{
		Actor:            "author",
		Target:           "run:" + runID,
		Destination:      dest,
		DestKind:         destKind,
		Purpose:          egress.PurposeRun,
		DataClass:        dataClass,
		TriggeredByEvent: spec.TriggeredByEvent,
		ContentType:      "text/plain",
	}, []byte(sb.String()))
	return err
}

func (e *Engine) buildGradeDeps(
	dataClass store.DataClass,
	env store.Environment,
	runner runners.Runner,
	judgeOpts JudgeOptions,
) grade.GradeDeps {
	runProv := providerFromRunner(env.Runner)
	judgeProv := judgeOpts.Provider
	if judgeProv == "" {
		judgeProv = runProv
	}
	judgeAuth := judgeOpts.AuthMode
	if judgeAuth == "" {
		judgeAuth = env.AuthMode
	}
	destKind := egress.DestModelProvider
	if runner.Capabilities().LocalLoopbackOnly || strings.EqualFold(judgeProv, "ollama") || strings.EqualFold(judgeProv, "local") {
		destKind = egress.DestLoopbackModel
	}
	return grade.GradeDeps{
		Store:                  e.Store,
		Gate:                   e.Gate,
		LLM:                    e.LLM,
		Plugins:                e.Plugins,
		DestKind:               destKind,
		DataClass:              dataClass,
		SameProvider:           strings.EqualFold(runProv, judgeProv),
		SameAuthMode:           strings.EqualFold(env.AuthMode, judgeAuth),
		AuthorConfirmedConsent: judgeOpts.AuthorConfirmedConsent,
		RunProvider:            runProv,
		RunAuthMode:            env.AuthMode,
		JudgeProvider:          judgeProv,
		JudgeAuthMode:          judgeAuth,
		JudgeModel:             judgeOpts.Model,
		JudgeEffort:            judgeOpts.Effort,
		Actor:                  "engine",
	}
}

func (e *Engine) emitRunCompletedAndEvent(ctx context.Context, bundle store.RunBundle, dataClass store.DataClass) {
	e.TelemetryHook.emitRunCompleted(RunCompletedTelemetry{
		RunID:            bundle.Run.ID,
		ExperimentID:     bundle.Run.ExperimentID,
		CaseID:           bundle.Run.CaseID,
		Arm:              bundle.Run.Arm,
		RunKind:          bundle.Run.RunKind,
		Status:           bundle.Run.Status,
		EnvFailureReason: bundle.Run.EnvFailureReason,
		CostUSD:          bundle.Run.CostUSD,
		GraderResults:    bundle.GraderResults,
	})

	if e.Plugins == nil {
		return
	}

	// F-32 / D-10a: event/run.completed exposes ONLY replyBlob, cleanedTraceBlob, and writtenFiles
	// (NEVER raw trace, stderr, or loaded_list).
	var replyBlob, cleanedTraceBlob string
	writtenFiles := make([]plugins.WrittenFileRef, 0)
	for _, a := range bundle.Artifacts {
		switch a.Kind {
		case "reply":
			replyBlob = a.Blob
		case "cleaned_trace":
			cleanedTraceBlob = a.Blob
		case "file":
			writtenFiles = append(writtenFiles, plugins.WrittenFileRef{
				Path: a.Path,
				Blob: a.Blob,
			})
		}
	}

	_, _ = e.Plugins.BroadcastEvent(ctx, plugins.EventRunCompleted, dataClass, plugins.RunCompletedEventPayload{
		RunID:               bundle.Run.ID,
		ExperimentID:        bundle.Run.ExperimentID,
		CaseID:              bundle.Run.CaseID,
		Arm:                 bundle.Run.Arm,
		Status:              bundle.Run.Status,
		ReplyBlob:           replyBlob,
		CleanedTraceBlob:    cleanedTraceBlob,
		WrittenFiles:        writtenFiles,
		BehaviourEventCount: len(bundle.BehaviourEvents),
	})
}

func ensureRunArtifactsPersisted(st *store.Store, res *runners.RunResult) {
	if st == nil || res == nil {
		return
	}
	blobs := st.Blobs()
	existing := make(map[string]bool, len(res.Artifacts))
	for _, a := range res.Artifacts {
		existing[a.Kind+"\x00"+a.Path] = true
	}
	add := func(kind, relPath string, data []byte) string {
		if len(data) == 0 {
			return ""
		}
		if existing[kind+"\x00"+relPath] {
			return ""
		}
		h, _, err := blobs.Put(data)
		if err != nil {
			return ""
		}
		existing[kind+"\x00"+relPath] = true
		res.Artifacts = append(res.Artifacts, store.RunArtifact{
			Kind: kind,
			Path: relPath,
			Blob: h,
		})
		return h
	}

	if len(res.RawTrace) > 0 && res.RawTraceBlob == "" {
		res.RawTraceBlob = add("trace", "trace.jsonl", res.RawTrace)
	}
	if len(res.CleanedTrace) > 0 && res.CleanedTraceBlob == "" {
		res.CleanedTraceBlob = add("cleaned_trace", "cleaned_trace.json", res.CleanedTrace)
	}
	if res.FinalReply != "" && res.ReplyBlob == "" {
		res.ReplyBlob = add("reply", "reply.txt", []byte(res.FinalReply))
	}
	if len(res.Stderr) > 0 && res.StderrBlob == "" {
		res.StderrBlob = add("stderr", "stderr.txt", res.Stderr)
	}
	if len(res.WrittenFiles) > 0 {
		paths := make([]string, 0, len(res.WrittenFiles))
		for p := range res.WrittenFiles {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			if hasPrivatePathSeg(p) {
				continue
			}
			add("file", p, res.WrittenFiles[p])
		}
	}
}

func hasPrivatePathSeg(p string) bool {
	for _, seg := range strings.Split(strings.ReplaceAll(p, "\\", "/"), "/") {
		if strings.EqualFold(seg, "private") {
			return true
		}
	}
	return false
}

func buildNormalizedTraceView(res runners.RunResult, runErr error) trace.NormalizedTrace {
	var denials []string
	var denialDetails []trace.PermissionDenial
	for _, be := range res.BehaviourEvents {
		if be.Kind == trace.EventPermissionDenied {
			denials = append(denials, be.Subject)
			denialDetails = append(denialDetails, trace.PermissionDenial{
				Tool:    "Bash",
				Command: be.Subject,
				Reason:  be.Subject,
			})
		}
	}
	return trace.NormalizedTrace{
		CleanedTraceJSON:  res.CleanedTrace,
		Steps:             res.Steps,
		BehaviourEvents:   res.BehaviourEvents,
		LoadedList:        res.LoadedList,
		AnsweredModels:    res.AnsweredModels,
		TotalCostUSD:      res.CostUSD,
		TokensIn:          res.TokensIn,
		TokensOut:         res.TokensOut,
		DurationMS:        res.DurationMS,
		NumTurns:          res.NumTurns,
		FinalReply:        res.FinalReply,
		StreamIsError:     runErr != nil,
		PermissionDenials: denials,
		DenialDetails:     denialDetails,
		EnvFailureReason:  res.EnvFailureReason,
	}
}

func normalizeRunStatus(status string, runErr, ctxErr error) string {
	switch status {
	case runners.StatusPassed, runners.StatusFailed, runners.StatusEnvFailed, runners.StatusCancelled:
		return status
	}
	if ctxErr != nil || errors.Is(runErr, context.Canceled) {
		return runners.StatusCancelled
	}
	if runErr != nil {
		return runners.StatusFailed
	}
	return runners.StatusPassed
}

func normalizeCaptureStatus(status string) string {
	switch status {
	case runners.ContextCaptureFull, runners.ContextCapturePartial, runners.ContextCaptureUnknown:
		return status
	default:
		return runners.ContextCaptureUnknown
	}
}

func encodeAnsweredModels(models []string) string {
	if len(models) == 0 {
		return "[]"
	}
	b, err := json.Marshal(models)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func summarizeRuns(runs []store.Run) (spentUSD float64, envFailures int) {
	for _, r := range runs {
		spentUSD += r.CostUSD
		if r.Status == runners.StatusEnvFailed {
			envFailures++
		}
	}
	return spentUSD, envFailures
}

func resolveMode(runner runners.Runner, requested string) string {
	m := strings.ToLower(strings.TrimSpace(requested))
	if m != "" {
		return m
	}
	if !runner.Capabilities().ReplaceSystemPrompt {
		return runners.ModeHarness
	}
	switch runner.Name() {
	case runners.RunnerClaudeCode, runners.RunnerCodex:
		return runners.ModeHarness
	default:
		return runners.ModeControlled
	}
}

func resolveAuthMode(runner runners.Runner, mode, requested string) string {
	a := strings.ToLower(strings.TrimSpace(requested))
	if a != "" {
		return a
	}
	if runner.Capabilities().LocalLoopbackOnly {
		return runners.AuthModeLocal
	}
	if mode == runners.ModeControlled {
		return runners.AuthModeAPIKey
	}
	return runners.AuthModeOAuth
}

func providerFromRunner(runnerName string) string {
	switch strings.ToLower(strings.TrimSpace(runnerName)) {
	case runners.RunnerClaudeCode, runners.RunnerClaudeAPI:
		return "anthropic"
	case runners.RunnerOpenAI, runners.RunnerCodex:
		return "openai"
	case runners.RunnerOllama:
		return "ollama"
	case runners.RunnerAntigravity:
		return "google"
	default:
		return strings.ToLower(strings.TrimSpace(runnerName))
	}
}
