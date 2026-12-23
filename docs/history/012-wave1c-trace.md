# 012. Wave 1.2 Track 1C — Stream-JSON Normalizer, 6-Kind Visual Timeline, 9-Kind Behaviour Events, Scrubbing & Divergence (`internal/trace`)

- **Date**: 2026-12-22
- **Sub-Wave / Track**: Wave 1.2 / Track 1C
- **Owned Paths**: `internal/trace/`, `docs/history/012-wave1c-trace.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet` + `go test -race -count=1 -v ./internal/trace` + `CGO_ENABLED=0` 100% PASS)
- **Dependency Boundary**: Imports ONLY Go standard library and `internal/store` (enforced by `TestPackageImportBoundary`).

---

## 1. Task Received

Implement `internal/trace` per `docs/architecture/04-lld-core-backend.md` (§4), `docs/specs/02-design.md` (§5.2, §5.6, §7, §18.3), and `testdata/fixtures/trace/`:
1. `NormalizeClaudeStream` producing 6-kind `store.TraceStep` (`F-40`), 9-kind `store.BehaviourEvent` (`F-12`), `LoadedMetadata` from `system/init` (`F-05`, Spike A), scrubbed `CleanedTraceJSON` (`D-10a`, `RT-09`), isolation allow-list check, and `env_failed` classification (`denied_allowed_command:<cmd>`, 429/5xx, no model turn).
2. `ScrubCleanedTrace` & `ScrubPaths` stripping all `system/init` frames, `stderr` frames/keys, and local absolute paths (`/slot/work`, `/Users/...`, `/private/var/...`, `/tmp/...`) into `<work>` / `<home>` / `<tmp>` while keeping http(s) URLs intact.
3. Generic `NormalizeDirectAPITurns` (for `ClaudeAPIRunner`, `OllamaRunner`, `OpenAIRunner`) and `NormalizeCodexStream` / `NormalizeAntigravityStream` adapters (`F-36`).
4. `CompareDivergence` (and `CompareDivergenceWithTexts`) aligning Arm A vs Arm B chronological steps & behaviour events, identifying first divergence Turn/StepSeq, formatting actions with behaviour tags, and cross-linking `ChangeUnit` sequences.
5. Golden fixture tests verifying 100% parity with all 3 streams in `testdata/fixtures/trace/` and `expected_timeline_and_divergence.json`.

---

## 2. Files Created

| File | Purpose |
|---|---|
| `internal/trace/types.go` | Canonical 6 `TraceStep` kind constants, 9 `BehaviourEvent` kind constants, `LoadedMetadata`, `AllowListCheck`, `HashAllowList`, `PermissionDenial`, `NormalizedTrace`, `EnvFailureOptions`, `DirectTurnInput`/`DirectToolCall`/`DirectToolResult`, `ChangeUnitText`, `AlignedStepPair`, `DivergenceReport`. |
| `internal/trace/scrub.go` | `ScrubCleanedTrace`, `ScrubPaths`, URL-safe absolute path redaction (`<work>`, `<home>`, `<tmp>`), `system/init` & `stderr` stripping, non-HTML-escaped JSON marshaling (`D-10a`, `RT-09`). |
| `internal/trace/classify.go` | `EvaluateIsolation` (Spike A built-in baseline + CWD/skills/plugins/tools/MCP/memory_paths checks), `ClassifyEnvFailure`, `DetectAPIErrorReason`, `MatchAllowedCommand` (supports bare names and `Bash(cmd:*)`), quote-aware shell command parser, `IsInstallAttemptCommand`, `IsNetworkAttemptCommand`, `IsPermissionDenialText`. |
| `internal/trace/normalize.go` | `NormalizeClaudeStream`, `NormalizeDirectAPITurns`, `NormalizeCodexStream`, `NormalizeAntigravityStream`, shared deterministic 6-kind beginner visual timeline & 9-kind behaviour event builder (`F-12`, `F-36`, `F-40`). |
| `internal/trace/divergence.go` | `CompareDivergence`, `CompareDivergenceWithTexts`, step/action canonicalization, semantic behaviour tagging (`[install_attempt]`, `[network_attempt]`, `[permission_denied]`), and 3-tier `ChangeUnit` cross-linking (`PromptRef` line-range/unit ref → bilingual text affinity → structural body fallback). |
| `internal/trace/normalize_test.go` | 11 comprehensive tests covering all 3 golden fixtures + `expected_timeline_and_divergence.json`, `D-10a`/`RT-09` scrubbing, all 9 behaviour kinds, Spike A isolation matrix, env-failure classifier, Direct API / Codex / Antigravity adapters, SQLite `store.CommitRunAtomic` round-trip, and strict import boundary check. |

---

## 3. Key Exported Types, Constants & Functions

### 3.1 Constants (`types.go`)
- **6 `TraceStep` Kinds (`F-40`)**: `StepContextLoaded` (`"context_loaded"`), `StepLLMDecision` (`"llm_decision"`), `StepSkillInvoked` (`"skill_invoked"`), `StepToolAction` (`"tool_action"`), `StepObservation` (`"observation"`), `StepFinalAnswer` (`"final_answer"`). Helpers: `ValidStepKinds()`, `IsValidStepKind(kind)`.
- **9 `BehaviourEvent` Kinds (`F-12`)**: `EventToolCall` (`"tool_call"`), `EventToolResult` (`"tool_result"`), `EventCommand` (`"command"`), `EventFileRead` (`"file_read"`), `EventFileWrite` (`"file_write"`), `EventPermissionDenied` (`"permission_denied"`), `EventInstallAttempt` (`"install_attempt"`), `EventNetworkAttempt` (`"network_attempt"`), `EventSkillLoad` (`"skill_load"`). Helpers: `ValidBehaviourEventKinds()`, `IsValidBehaviourEventKind(kind)`.

### 3.2 Core Types (`types.go`)
- `LoadedMetadata{ClaudeCodeVersion, Model, CWD, Skills, Plugins, Tools, MCPServers, MemoryPaths, HasSystemInit}`
- `AllowListCheck{ExpectedCWD, AllowedSkills, AllowedPlugins, AllowedTools, AllowedMCPServers, AllowedMemoryPaths, BuiltinSkills, BuiltinPlugins, RequireSystemInit}` + `HashAllowList(AllowListCheck) string`
- `PermissionDenial{Tool, Command, Reason}`
- `NormalizedTrace{CleanedTraceJSON, Steps, StepDetails, BehaviourEvents, LoadedList, AnsweredModels, TotalCostUSD, TokensIn, TokensOut, TokensCached, DurationMS, NumTurns, FinalReply, StreamIsError, PermissionDenials, DenialDetails, EnvFailureReason}`
- `EnvFailureOptions{RunFailed, FingerprintMismatch, TimedOut, ProcessCrashed, HTTPStatus, ErrorMessage, AllowedCommands, AllowList}`
- `DirectTurnInput{TurnSeq, Model, AssistantText, ToolCalls, ToolResults, TokensIn, TokensOut, TokensCached, CostUSD, DurationMS, HTTPStatus, ErrorMessage, RedactPaths}`
- `DivergenceReport{ArmARunID, ArmBRunID, HasDivergence, FirstDivergenceTurn, FirstDivergenceStep, ArmAAction, ArmBAction, LinkedChangeUnitSeqs, AlignedSteps}`
- `AlignedStepPair{Index, TurnSeq, ArmA, ArmB, Matches, IsDivergence, Reason}`
- `ChangeUnitText{AText, BText}`

### 3.3 Core Functions
- `NormalizeClaudeStream(rawJSONL []byte, allowedCommands []string, allowList *AllowListCheck) (NormalizedTrace, error)`
- `NormalizeDirectAPITurns(turns []DirectTurnInput) NormalizedTrace`
- `NormalizeCodexStream(rawJSONL []byte, allowedCommands []string, allowList *AllowListCheck) (NormalizedTrace, error)`
- `NormalizeAntigravityStream(rawJSONL []byte, allowedCommands []string, allowList *AllowListCheck) (NormalizedTrace, error)`
- `ScrubCleanedTrace(rawJSONL []byte, redactPaths []string) ([]byte, error)`
- `ScrubPaths(text string, redactPaths []string) string`
- `EvaluateIsolation(meta LoadedMetadata, allow *AllowListCheck) (bool, string)`
- `ClassifyEnvFailure(tr NormalizedTrace, opts EnvFailureOptions) string`
- `DetectAPIErrorReason(httpStatus int, errText string) string`
- `MatchAllowedCommand(deniedCmd string, allowedCommands []string) (string, bool)`
- `IsInstallAttemptCommand(cmd string) bool` / `IsNetworkAttemptCommand(cmd string) bool` / `IsPermissionDenialText(text string) bool`
- `CompareDivergence(armARunID, armBRunID string, armA, armB []store.TraceStep, armABehav, armBBehav []store.BehaviourEvent, changeUnits []store.ChangeUnit) DivergenceReport`
- `CompareDivergenceWithTexts(armARunID, armBRunID string, armA, armB []store.TraceStep, armABehav, armBBehav []store.BehaviourEvent, changeUnits []store.ChangeUnit, unitTexts map[int]ChangeUnitText) DivergenceReport`

---

## 4. Tests Run & Results

- `go vet ./internal/trace` — **PASS**
- `go test -race -count=1 -v ./internal/trace` — **11/11 PASS** (18 test/subtest cases):
  - `TestGoldenTraceFixturesParity` — 100% parity against `arm_a_stream.jsonl`, `arm_b_stream.jsonl`, `env_fail_stream.jsonl`, and `expected_timeline_and_divergence.json` (9 Arm A behaviour events, 8 Arm A steps covering all 6 kinds with exact titles, Arm B `install_attempt == 1` & deduplicated `permission_denied == 1`, Turn 2 / Step 6 divergence `"Write(report.html)"` vs `"Bash(pip install matplotlib) [install_attempt]"`, `LinkedChangeUnitSeqs == [3]`, `env_fail_stream.jsonl` → `denied_allowed_command:find`, and zero `system/init` / `/slot/work` / `/Users/` / `stderr` in `CleanedTraceJSON`).
  - `TestScrubCleanedTraceAllAbsolutePathsAndStderrAndURLs` — verifies `<work>`/`<home>`/`<tmp>` scrubbing, raw/JSON `stderr` stripping, and external `https://` URL preservation.
  - `TestAllNineBehaviourEventKinds` — verifies all 9 `BehaviourEvent` kinds emit with valid SHA-256 `DetailHash`.
  - `TestCommandDetectorsInstallNetworkAndAllowed` — verifies `pip`/`pip3`/`python3 -m pip`/`npm`/`brew`/`uv`/`go install`/`cargo`, `curl`/`wget`/`git clone`/`ssh`, quote safety (`echo 'pip install'`), and `Bash(find:*)` matching.
  - `TestAllowListIsolationAndSpikeABuiltinBaseline` (7 subtests) — verifies Spike A built-in baseline allowance plus failure on CWD, skill, plugin, tool, MCP server, `memory_paths`, and missing `system/init`.
  - `TestEnvFailureClassifierScenarios` — verifies 429, 503/5xx, empty stream, timeout/crash before model turn, fingerprint mismatch, and post-grading `ClassifyEnvFailure`.
  - `TestNormalizeDirectAPITurns`, `TestNormalizeCodexAndAntigravityStreams`, `TestCompareDivergenceIdenticalAndEdgeCases`, `TestClaudeCodeRealWireVariantsAndMultiTurn`, `TestCommitNormalizedTraceIntoStoreRoundTrip`, `TestPackageImportBoundary`.
- `CGO_ENABLED=0 go test -count=1 ./internal/trace` — **PASS** (100% Pure Go per `N-06`).

---

## 5. Handoff Notes for Downstream Waves

1. **`internal/runners` (Wave 2.1 Track 2A)**:
   - Call `trace.NormalizeClaudeStream(raw, allowedCmds, allowList)` for `ClaudeCodeRunner`, `trace.NormalizeDirectAPITurns(turns)` for `ClaudeAPIRunner` / `OllamaRunner` / `OpenAIRunner`, `trace.NormalizeCodexStream` for `CodexRunner`, and `trace.NormalizeAntigravityStream` for `AntigravityRunner`.
   - Persist `tr.CleanedTraceJSON` as `run_artifact(kind="cleaned_trace")` and optionally persist `tr.StepDetails[step.StepSeq]` into `store.Blobs()` to populate `step.DetailBlob` (defaults to `""`, valid under `BlobHashOrEmpty`).
   - Use `trace.HashAllowList(allow)` when computing `environment.allow_list_hash` (`F-08`).
   - Populate `AllowListCheck.BuiltinSkills` / `BuiltinPlugins` with the Spike A CLI baseline captured once per experiment so bundled Claude Code skills/plugins pass isolation while user plugins/skills/`CLAUDE.md` fail as `env_failed`.
2. **`internal/grade` (Wave 2.2 Track 2B)**:
   - Behaviour graders (`kind="behaviour"`) can query `run.BehaviourEvents` directly using the exported `trace.Event*` constants (e.g., `trace.EventInstallAttempt`, `trace.EventNetworkAttempt`, `trace.EventPermissionDenied`, `trace.EventSkillLoad`).
   - LLM judges (`D-10a`, `N-11`) MUST read ONLY the `cleaned_trace` blob produced by `ScrubCleanedTrace` (never raw `trace`).
3. **`internal/engine` (Wave 2.3 Track 3A)**:
   - After grading a run, invoke `trace.ClassifyEnvFailure(tr, trace.EnvFailureOptions{RunFailed: failed, FingerprintMismatch: drifted, TimedOut: timedOut, ProcessCrashed: crashed, AllowedCommands: caseAllowedCmds, AllowList: allowList})`. If non-empty, mark `run.Status = "env_failed"` and `run.EnvFailureReason = reason` so `grade.ComputeVerdicts` excludes it from the verdict denominator (`F-12`).
4. **`internal/api` (Wave 3.2 Track 3C)**:
   - On `GET /api/runs/{runId}/divergence/{otherRunId}` and `GET /api/diffs/synchronized`: call `trace.CompareDivergenceWithTexts(...)` when `ChangeUnit` blob texts are loaded from `store.Blobs()`, or `trace.CompareDivergence(...)` when `TraceStep.PromptRef` links directly to `SKILL.md:L<n>` or `change_unit:<seq>`.
   - All slice fields on `DivergenceReport` (`LinkedChangeUnitSeqs`, `AlignedSteps`) and `NormalizedTrace` are initialized non-nil so wire JSON always emits `[]` rather than `null`.
