# 030. Wave 2.3 Track 3A — Experiment, Playground, Scenario & Tutorial Orchestrator (`internal/engine`)

- **Date**: 2026-12-23
- **Sub-Wave / Track**: Wave 2.3 / Track 3A
- **Owned Paths**: `internal/engine/`, `docs/history/030-wave3a-engine.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet` + `go test -race -count=1 -v ./internal/engine ./internal/review` + `CGO_ENABLED=0` 100% PASS)
- **Strict Import Boundary (`F-18`)**: Verified via `go list` and AST tests (`TestEngineIsolationFromReview` & `internal/review/TestReviewIsolationAST`) — imports ONLY Go stdlib + `internal/{osx,store,egress,capture,runners,trace,grade,plugins,diff}`. Zero imports of `internal/review` or `internal/api`; zero SQL `UPDATE` statements (`N-04`, `D-18`).

---

## 1. Task Received

Implement `internal/engine` per `docs/architecture/04-lld-core-backend.md` (§8) and `docs/specs/02-design.md` (§5.4, §6, §11):
1. `Engine` struct, startup orphan slot hygiene (`CleanupOrphanSlots`, `INF-04`), bounded `slot-0..slot-(N-1)` `SlotPool` sharing identical `slot-k` sequentially across Arm A and Arm B (`02-design.md` §5.4), active execution/PID registry (`activeMu`), `CancelExperiment`, and global panic kill switch `EmergencyStopAll` (`INF-04` `⌘.` + machine-local `audit` row).
2. Controlled A/B experiment lifecycle (`F-09`, `D-09`, `N-05`, `LE-01`, `LE-02`, `LE-03`, `INF-05`): `EstimateExperiment`, `CreateExperiment`, `StartExperiment`, `RunExperimentSync`, `ResumeExperiment` / `ResumeExperimentSync`, `(caseIdx + rep) % 2` interleaving, mid-experiment runner version & environment fingerprint drift (`F-08` -> `env_failed` / `fingerprint_mismatch`), cost cap pause/resume via append-only `experiment_event`, atomic 6-table run commit (`CommitRunAtomic`), post-grading `F-12` `ClassifyEnvFailure`, cleaned-only `event/run.completed` (`F-32`, `D-10a`), and terminal verdict persistence once (`AppendVerdict`).
3. Isolated playground exploratory runs (`RunExploratory`, `F-38`, `D-13`), multi-turn scenario save & promotion (`SaveScenarioFromRun`, `PromoteScenarioToCase`, `F-39`), and isolated tutorial grading checks (`RunTutorialCheck`, `D-15`) that NEVER alter formal experiment verdicts.

---

## 2. Files Created

| File | Purpose |
|---|---|
| `internal/engine/slots.go` | `Slot`, `SlotPool` (`NewSlotPool`, `Acquire`, `Release`, double-release guard, unread `private/` deletion per `F-10`), and `archiveAndResetSlot` (`02-design.md` §5.4, `N-12` `osx.ContainPath`). |
| `internal/engine/engine.go` | Sentinel errors (`ErrCriteriaRequired`, `ErrAPIKeyRequiredForControlled`, `ErrExperimentNotFound`, `ErrExperimentAlreadyRunning`, `ErrExperimentNotPaused`, `ErrCostCapNotIncreased`, `ErrInvalidExperimentState`, `ErrInvalidRequest`, `ErrRunnerNotFound`, `ErrAllowedToolsApprovalRequired`), `TelemetryHook` + `ExperimentStatusTelemetry` / `RunCompletedTelemetry`, `Config`, `Engine`, `New`, `CleanupOrphanSlots`, `AcquireSlot`/`ReleaseSlot`, `WaitExperiment`, `ActiveCount`, `CancelExperiment`, `EmergencyStopAll` (`INF-04` process-group kill + `audit` row). |
| `internal/engine/experiment.go` | `EnvironmentSpec`, `Criteria`, `JudgeOptions`, `ExperimentCaseSpec`, `EstimateRequest`/`EstimateResult`, `CreateExperimentRequest`, `ExperimentOutcome`, `EstimateExperiment` (historical mean or price table + `D-09` confound check + `INF-05` `grade.RequiredRepeatsForPower`), `CreateExperiment` (`F-09`, `D-09`, `F-39` mock consistency), `StartExperiment`, `RunExperimentSync`, `ResumeExperiment`, `ResumeExperimentSync`, `(i+r)%2` scheduler on shared `slot-k`, mid-experiment drift detection (`F-08`), `budgetTracker` cost-cap pause/resume (`LE-01`), grading + `F-12` `ClassifyEnvFailure` + `CommitRunAtomic` (`LE-03`) + cleaned-only plugin events + terminal `AppendVerdict` (`LE-02`). |
| `internal/engine/playground.go` | `ErrCostCapExceeded`, `ScenarioTurn`, `ExploratoryRequest`, `TutorialRunRequest`, `RunExploratory` (`F-38`, `D-13`), `SaveScenarioFromRun` & `PromoteScenarioToCase` (`F-39`), `RunTutorialCheck` (`D-15` with `ApproveAllowedTools` gate), and scenario turns / mock tools loaders. |
| `internal/engine/engine_test.go` | `TestExperimentCriteriaInterleaveCostCapResumeCancel` (6 subtests: empty criteria & `D-09`, `(i+r)%2` interleaving + shared `slot-k` + telemetry + cleaned plugin events + historical estimate, mid-experiment version drift -> `fingerprint_mismatch`, cost cap pause + `LE-01` resume + `LE-02` single verdict commit, `CancelExperiment` & `EmergencyStopAll` killing real child process groups + `audit` + `CleanupOrphanSlots`, and golden `env_fail_stream.jsonl` -> `denied_allowed_command:find`) + `TestEngineIsolationFromReview`. |
| `internal/engine/playground_test.go` | `TestPlaygroundScenariosAndTutorialVerdictIsolation` verifying `RunExploratory` (cost cap, `slot-k`, `private/` unread exclusion, full context/timeline, `experiment_id=NULL`), `SaveScenarioFromRun` + `PromoteScenarioToCase` (3-turn mocked scenario replay + `IsMockedEnvironment` fingerprint), `RunTutorialCheck` (`ApproveAllowedTools` gate, `run_kind=tutorial`), and strict verdict isolation (`D-13`, `D-15`). |

---

## 3. Key Types & Methods Exported

- **Core Orchestrator (`engine.go`, `slots.go`)**:
  - `New(cfg Config) (*Engine, error)`
  - `(*Engine).CleanupOrphanSlots() ([]string, error)`
  - `(*Engine).AcquireSlot(ctx) (Slot, error)` / `(*Engine).ReleaseSlot(slot Slot)`
  - `(*Engine).CancelExperiment(ctx, expID string) error`
  - `(*Engine).EmergencyStopAll(ctx) int`
  - `(*Engine).WaitExperiment(ctx, expID string) error` / `(*Engine).ActiveCount() int`
  - `TelemetryHook{OnExperimentStatus, OnContextTurn, OnTraceStep, OnRunCompleted, OnVerdictUpdated}`
- **Formal Experiments (`experiment.go`)**:
  - `(*Engine).EstimateExperiment(ctx, req EstimateRequest) (EstimateResult, error)`
  - `(*Engine).CreateExperiment(ctx, req CreateExperimentRequest) (store.Experiment, error)`
  - `(*Engine).StartExperiment(ctx, expID string) error` *(async; detaches from caller HTTP request context)*
  - `(*Engine).RunExperimentSync(ctx, expID string) (ExperimentOutcome, error)`
  - `(*Engine).ResumeExperiment(ctx, expID string, newCostCap float64) error` / `ResumeExperimentSync`
- **Playground, Scenarios & Tutorials (`playground.go`)**:
  - `(*Engine).RunExploratory(ctx, req ExploratoryRequest) (store.RunBundle, error)`
  - `(*Engine).SaveScenarioFromRun(ctx, projectID, runID, name string, turns []ScenarioTurn, mockedTools map[string]any) (store.Scenario, error)`
  - `(*Engine).PromoteScenarioToCase(ctx, projectID, scenarioID string, graders []grade.GraderSpec) (store.Case, error)`
  - `(*Engine).RunTutorialCheck(ctx, req TutorialRunRequest) (store.RunBundle, error)`

---

## 4. Tests Run & Results

- `go vet ./internal/engine` — **PASS**
- `go test -race -count=1 -v ./internal/engine ./internal/review` — **100% PASS**:
  - `internal/engine`:
    - `TestExperimentCriteriaInterleaveCostCapResumeCancel` (6/6 subtests PASS)
    - `TestEngineIsolationFromReview` — PASS
    - `TestPlaygroundScenariosAndTutorialVerdictIsolation` — PASS
  - `internal/review`:
    - `TestReviewIsolationAST` (all 3 subtests including `engine_never_imports_review_or_queries_review_tables`) — PASS
    - All 9 remaining `internal/review` suites — PASS
- `CGO_ENABLED=0 go test -count=1 ./internal/engine` — **PASS** (`N-06` Pure Go verified)
- `go list -f '{{.Imports}}' ./internal/engine` — verified strict `F-18` boundary (zero `internal/review` or `internal/api` imports).

---

## 5. Handoff Notes for Downstream Waves

1. **`internal/tutorial` (Wave 3.1 Track 3B-tut)**:
   - Call `eng.RunTutorialCheck(ctx, engine.TutorialRunRequest{..., ApproveAllowedTools: req.ApproveAllowedTools})` for `POST /api/tutorials/{workshopId}/steps/{stepId}/check`; it enforces the `D-15` `ErrAllowedToolsApprovalRequired` gate, runs on isolated `slot-k`, grades via `grade.EvaluateRun`, commits `run_kind="tutorial"` with `experiment_id=NULL`, and never modifies experiment verdicts.
2. **`internal/api` (Wave 3.2 Track 3C)**:
   - Wire `api.WSHub` callbacks directly into `engine.Config.Telemetry` (`OnExperimentStatus`, `OnContextTurn`, `OnTraceStep`, `OnRunCompleted`, `OnVerdictUpdated`).
   - Use `eng.StartExperiment(r.Context(), expID)` for `POST /api/experiments/{expId}/start` — it validates criteria and appends `experiment_event(running)` synchronously before detaching the background execution from `r.Context()` so returning HTTP 200 does not cancel the experiment.
   - Map `engine.ErrCriteriaRequired` -> `400 CRITERIA_REQUIRED`, `engine.ErrAPIKeyRequiredForControlled` -> `409 API_KEY_REQUIRED_FOR_CONTROLLED`, `engine.ErrExperimentNotFound` -> `404 NOT_FOUND`, `engine.ErrCostCapExceeded` -> `409 COST_CAP_PAUSED`.
   - Wire `POST /api/emergency-stop` (or `⌘.` WS/REST trigger) directly to `eng.EmergencyStopAll(ctx)`.
3. **`cmd/zoorompt` (Wave 4)**:
   - Call `eng.CleanupOrphanSlots()` once on startup right after `osx.EnsureDataDir` / `store.Open` (`INF-04`).
   - Adapt `runners.DirectModelClient` (`ClaudeAPIRunner` / `OllamaRunner` / `OpenAIRunner`) to `grade.LLMCompleter` and inject into `engine.Config.LLM` so `kind="llm"` case graders execute cleanly.
