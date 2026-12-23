package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/capture"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
)

// Canonical sentinel errors returned by internal/engine.
var (
	// ErrCriteriaRequired enforces F-09: experiments must declare question and pass line before creation/start.
	ErrCriteriaRequired = errors.New("CRITERIA_REQUIRED: experiment criteria (question and pass line) are required (F-09)")
	// ErrAPIKeyRequiredForControlled wraps runners.ErrAPIKeyRequiredForControlled (D-09).
	ErrAPIKeyRequiredForControlled = runners.ErrAPIKeyRequiredForControlled
	// ErrExperimentNotFound indicates the requested experiment ID does not exist.
	ErrExperimentNotFound = errors.New("experiment not found")
	// ErrExperimentAlreadyRunning indicates an experiment is already executing.
	ErrExperimentAlreadyRunning = errors.New("experiment is already running")
	// ErrExperimentNotPaused indicates ResumeExperiment was called on an experiment not in paused_cost_cap state.
	ErrExperimentNotPaused = errors.New("experiment is not in paused_cost_cap state")
	// ErrCostCapNotIncreased indicates ResumeExperiment was called with newCostCap <= current effective cap.
	ErrCostCapNotIncreased = errors.New("new cost cap must exceed current effective cost cap")
	// ErrInvalidExperimentState indicates an invalid lifecycle transition.
	ErrInvalidExperimentState = errors.New("invalid experiment lifecycle state")
	// ErrInvalidRequest indicates missing or malformed request parameters.
	ErrInvalidRequest = errors.New("invalid engine request")
	// ErrRunnerNotFound indicates an unknown runner name.
	ErrRunnerNotFound = runners.ErrRunnerNotFound
	// ErrAllowedToolsApprovalRequired enforces D-15: tutorial runs requesting tools require explicit author approval.
	ErrAllowedToolsApprovalRequired = errors.New("explicit approval required for tutorial allowed tools (D-15)")
)

// ExperimentStatusTelemetry carries live experiment lifecycle transitions for api.WSHub (05-api-contract.md §5).
type ExperimentStatusTelemetry struct {
	ExperimentID  string  `json:"experimentId"`
	Status        string  `json:"status"`
	Reason        string  `json:"reason"`
	CompletedRuns int     `json:"completedRuns"`
	TotalRuns     int     `json:"totalRuns"`
	SpentUSD      float64 `json:"spentUsd"`
	CostCap       float64 `json:"costCap"`
}

// RunCompletedTelemetry carries live per-run completion summaries for api.WSHub (05-api-contract.md §5).
type RunCompletedTelemetry struct {
	RunID            string               `json:"runId"`
	ExperimentID     string               `json:"experimentId,omitempty"`
	CaseID           string               `json:"caseId,omitempty"`
	Arm              string               `json:"arm,omitempty"`
	RunKind          string               `json:"runKind"`
	Status           string               `json:"status"`
	EnvFailureReason string               `json:"envFailureReason,omitempty"`
	CostUSD          float64              `json:"costUsd"`
	GraderResults    []store.GraderResult `json:"graderResults"`
}

// TelemetryHook exposes optional non-blocking callbacks wired to api.WSHub for live UI streaming.
type TelemetryHook struct {
	OnExperimentStatus func(ev ExperimentStatusTelemetry)
	OnContextTurn      func(runID, experimentID string, turn store.RunContextTurn)
	OnTraceStep        func(runID, experimentID string, step store.TraceStep)
	OnRunCompleted     func(ev RunCompletedTelemetry)
	OnVerdictUpdated   func(experimentID string, verdicts []store.Verdict, adoptionAllowed bool)
}

func (h TelemetryHook) emitExperimentStatus(ev ExperimentStatusTelemetry) {
	if h.OnExperimentStatus != nil {
		h.OnExperimentStatus(ev)
	}
}

func (h TelemetryHook) emitContextTurn(runID, experimentID string, turn store.RunContextTurn) {
	if h.OnContextTurn != nil {
		h.OnContextTurn(runID, experimentID, turn)
	}
}

func (h TelemetryHook) emitTraceStep(runID, experimentID string, step store.TraceStep) {
	if h.OnTraceStep != nil {
		h.OnTraceStep(runID, experimentID, step)
	}
}

func (h TelemetryHook) emitRunCompleted(ev RunCompletedTelemetry) {
	if h.OnRunCompleted != nil {
		h.OnRunCompleted(ev)
	}
}

func (h TelemetryHook) emitVerdictUpdated(experimentID string, verdicts []store.Verdict, adoptionAllowed bool) {
	if h.OnVerdictUpdated != nil {
		h.OnVerdictUpdated(experimentID, verdicts, adoptionAllowed)
	}
}

// Config configures a new Engine instance.
type Config struct {
	Store       *store.Store
	Gate        *egress.Gate
	Runners     *runners.Registry
	Proxy       *capture.Proxy        // optional
	Plugins     plugins.PluginInvoker // optional
	LLM         grade.LLMCompleter    // optional (for LLM judge graders)
	DataDir     string
	Concurrency int // defaults to 2
	Telemetry   TelemetryHook
}

// Engine coordinates controlled A/B experiments, isolated playground trials, multi-turn scenarios,
// tutorial grading runs, bounded slot pooling, and INF-04 process-group cancellation / emergency stop.
type Engine struct {
	Store         *store.Store
	Gate          *egress.Gate
	Runners       *runners.Registry
	Proxy         *capture.Proxy
	Plugins       plugins.PluginInvoker
	LLM           grade.LLMCompleter
	DataDir       string
	Concurrency   int
	TelemetryHook TelemetryHook

	initMu sync.Mutex
	slots  *SlotPool

	activeMu   sync.Mutex
	activeExps map[string]*activeExecution
	activeRuns map[string]*activeExecution

	expLockMu sync.Mutex
	expLocks  map[string]*sync.Mutex
}

type activeExecution struct {
	id     string
	kind   string // "experiment" | "exploratory" | "tutorial"
	cancel context.CancelFunc
	done   chan struct{}

	mu              sync.Mutex
	pids            map[int]struct{}
	cancelRequested bool
	cancelReason    string
}

func newActiveExecution(id, kind string, cancel context.CancelFunc) *activeExecution {
	return &activeExecution{
		id:     id,
		kind:   kind,
		cancel: cancel,
		done:   make(chan struct{}),
		pids:   make(map[int]struct{}),
	}
}

func (a *activeExecution) trackPID(pid int) {
	if a == nil || pid <= 0 {
		return
	}
	a.mu.Lock()
	alreadyCancelled := a.cancelRequested
	if !alreadyCancelled {
		a.pids[pid] = struct{}{}
	}
	a.mu.Unlock()

	// Close TOCTOU window: if cancel/emergency stop fired right before OnProcessStart, kill immediately.
	if alreadyCancelled {
		_ = osx.KillProcessGroup(pid)
	}
}

func (a *activeExecution) untrackPID(pid int) {
	if a == nil || pid <= 0 {
		return
	}
	a.mu.Lock()
	delete(a.pids, pid)
	a.mu.Unlock()
}

func (a *activeExecution) requestCancel(reason string) []int {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	a.cancelRequested = true
	if a.cancelReason == "" {
		a.cancelReason = reason
	}
	pids := make([]int, 0, len(a.pids))
	for pid := range a.pids {
		pids = append(pids, pid)
	}
	cancelFn := a.cancel
	a.mu.Unlock()

	if cancelFn != nil {
		cancelFn()
	}
	for _, pid := range pids {
		_ = osx.KillProcessGroup(pid)
	}
	return pids
}

func (a *activeExecution) isCancelled() (bool, string) {
	if a == nil {
		return false, ""
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cancelRequested, a.cancelReason
}

// New constructs an Engine with validated dependencies and an initialized bounded slot pool.
func New(cfg Config) (*Engine, error) {
	if cfg.Store == nil {
		return nil, fmt.Errorf("%w: store is required", ErrInvalidRequest)
	}
	if cfg.Runners == nil {
		return nil, fmt.Errorf("%w: runner registry is required", ErrInvalidRequest)
	}
	conc := cfg.Concurrency
	if conc <= 0 {
		conc = defaultConcurrency
	}
	e := &Engine{
		Store:         cfg.Store,
		Gate:          cfg.Gate,
		Runners:       cfg.Runners,
		Proxy:         cfg.Proxy,
		Plugins:       cfg.Plugins,
		LLM:           cfg.LLM,
		DataDir:       cfg.DataDir,
		Concurrency:   conc,
		TelemetryHook: cfg.Telemetry,
		slots:         NewSlotPool(cfg.DataDir, conc),
		activeExps:    make(map[string]*activeExecution),
		activeRuns:    make(map[string]*activeExecution),
		expLocks:      make(map[string]*sync.Mutex),
	}
	return e, nil
}

func (e *Engine) ensureInit() {
	e.initMu.Lock()
	defer e.initMu.Unlock()
	if e.Concurrency <= 0 {
		e.Concurrency = defaultConcurrency
	}
	if e.slots == nil {
		e.slots = NewSlotPool(e.DataDir, e.Concurrency)
	}
	if e.activeExps == nil {
		e.activeExps = make(map[string]*activeExecution)
	}
	if e.activeRuns == nil {
		e.activeRuns = make(map[string]*activeExecution)
	}
	if e.expLocks == nil {
		e.expLocks = make(map[string]*sync.Mutex)
	}
}

func (e *Engine) expLock(expID string) *sync.Mutex {
	e.ensureInit()
	e.expLockMu.Lock()
	defer e.expLockMu.Unlock()
	mu, ok := e.expLocks[expID]
	if !ok {
		mu = &sync.Mutex{}
		e.expLocks[expID] = mu
	}
	return mu
}

// CleanupOrphanSlots delegates to osx.CleanupOrphanSlots(e.DataDir) for startup crash-recovery hygiene (INF-04).
func (e *Engine) CleanupOrphanSlots() ([]string, error) {
	if strings.TrimSpace(e.DataDir) == "" {
		return nil, nil
	}
	return osx.CleanupOrphanSlots(e.DataDir)
}

// AcquireSlot blocks until one of the bounded slot-0..slot-(N-1) directories is available (02-design.md §5.4).
func (e *Engine) AcquireSlot(ctx context.Context) (Slot, error) {
	e.ensureInit()
	return e.slots.Acquire(ctx)
}

// ReleaseSlot sanitizes and returns a previously acquired slot to the pool.
func (e *Engine) ReleaseSlot(slot Slot) {
	e.ensureInit()
	e.slots.Release(slot)
}

func (e *Engine) registerActiveExp(expID string, cancel context.CancelFunc) (*activeExecution, error) {
	e.ensureInit()
	e.activeMu.Lock()
	defer e.activeMu.Unlock()
	if _, exists := e.activeExps[expID]; exists {
		return nil, fmt.Errorf("%w: %s", ErrExperimentAlreadyRunning, expID)
	}
	exec := newActiveExecution(expID, "experiment", cancel)
	e.activeExps[expID] = exec
	return exec, nil
}

func (e *Engine) unregisterActiveExp(expID string, exec *activeExecution) {
	e.activeMu.Lock()
	if cur, ok := e.activeExps[expID]; ok && cur == exec {
		delete(e.activeExps, expID)
	}
	e.activeMu.Unlock()
	if exec != nil {
		close(exec.done)
	}
}

func (e *Engine) registerActiveRun(runID, kind string, cancel context.CancelFunc) *activeExecution {
	e.ensureInit()
	exec := newActiveExecution(runID, kind, cancel)
	e.activeMu.Lock()
	e.activeRuns[runID] = exec
	e.activeMu.Unlock()
	return exec
}

func (e *Engine) unregisterActiveRun(runID string, exec *activeExecution) {
	e.activeMu.Lock()
	if cur, ok := e.activeRuns[runID]; ok && cur == exec {
		delete(e.activeRuns, runID)
	}
	e.activeMu.Unlock()
	if exec != nil {
		close(exec.done)
	}
}

// WaitExperiment blocks until an asynchronously started experiment completes/pauses/cancels or ctx expires.
func (e *Engine) WaitExperiment(ctx context.Context, expID string) error {
	e.ensureInit()
	e.activeMu.Lock()
	exec := e.activeExps[expID]
	e.activeMu.Unlock()
	if exec == nil {
		return nil
	}
	select {
	case <-exec.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ActiveCount returns the current number of active experiments and standalone runs (diagnostic/test helper).
func (e *Engine) ActiveCount() int {
	e.ensureInit()
	e.activeMu.Lock()
	defer e.activeMu.Unlock()
	return len(e.activeExps) + len(e.activeRuns)
}

// CancelExperiment cancels an active or paused experiment, kills every tracked child process group (INF-04),
// appends experiment_event(status="cancelled") (LE-01), and persists terminal verdicts once (LE-02).
func (e *Engine) CancelExperiment(ctx context.Context, expID string) error {
	if e.Store == nil {
		return fmt.Errorf("%w: store is required", ErrInvalidRequest)
	}
	if _, _, _, err := e.Store.GetExperiment(ctx, expID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return fmt.Errorf("%w: %s", ErrExperimentNotFound, expID)
		}
		return err
	}

	e.ensureInit()
	e.activeMu.Lock()
	exec := e.activeExps[expID]
	e.activeMu.Unlock()

	if exec != nil {
		exec.requestCancel("cancelled_by_author")
		select {
		case <-exec.done:
			// Active goroutine finished cleanly and already appended cancelled event + terminal verdicts.
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}

	// Experiment is not actively executing (e.g., draft or paused_cost_cap): transition to cancelled directly.
	_, err := e.finalizeExperimentTerminal(context.WithoutCancel(ctx), expID, "cancelled", "cancelled_by_author")
	return err
}

// EmergencyStopAll implements the INF-04 global panic kill switch (⌘.):
// immediately cancels ALL active experiments and playground/tutorial runs, kills every tracked
// child process group via osx.KillProcessGroup, waits briefly for clean teardown, and records
// a machine-local audit row. Returns the count of active executions stopped.
func (e *Engine) EmergencyStopAll(ctx context.Context) int {
	e.ensureInit()

	e.activeMu.Lock()
	stopped := make([]*activeExecution, 0, len(e.activeExps)+len(e.activeRuns))
	for _, ex := range e.activeExps {
		stopped = append(stopped, ex)
	}
	for _, ex := range e.activeRuns {
		stopped = append(stopped, ex)
	}
	e.activeMu.Unlock()

	var totalPIDs int
	for _, ex := range stopped {
		pids := ex.requestCancel("emergency_stop_all")
		totalPIDs += len(pids)
	}

	// Wait bounded grace period for all active goroutines to commit cancelled state & release slots.
	waitCtx, cancelWait := context.WithTimeout(ctx, 5*time.Second)
	defer cancelWait()
	for _, ex := range stopped {
		select {
		case <-ex.done:
		case <-waitCtx.Done():
		}
	}

	// Always record a machine-local audit entry (INF-04, N-01).
	if e.Store != nil {
		auditCtx := context.WithoutCancel(ctx)
		_, _ = e.Store.AppendAudit(auditCtx, store.AuditEntry{
			Actor:       "author",
			Action:      "emergency_stop_all",
			Target:      fmt.Sprintf("executions:%d,pids:%d", len(stopped), totalPIDs),
			Destination: "local",
			DataClass:   string(store.ClassLocalOnly),
			Outcome:     "stopped",
		})
	}

	return len(stopped)
}

func (e *Engine) makeProbeDir() (string, func(), error) {
	var base string
	if strings.TrimSpace(e.DataDir) != "" {
		base = filepath.Join(e.DataDir, "runs")
		if err := os.MkdirAll(base, 0o700); err != nil {
			return "", nil, fmt.Errorf("create probe parent dir: %w", err)
		}
	}
	dir, err := os.MkdirTemp(base, ".probe-*")
	if err != nil {
		return "", nil, fmt.Errorf("create probe dir: %w", err)
	}
	return dir, func() { _ = os.RemoveAll(dir) }, nil
}
