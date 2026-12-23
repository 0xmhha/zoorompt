# 020. Wave 2.1 Track 2A — Trusted Core Runners, Environment Fingerprinting & `RT-04` Verification (`internal/runners`)

- **Date**: 2026-12-22
- **Sub-Wave / Track**: Wave 2.1 / Track 2A
- **Owned Paths**: `internal/runners/`, `docs/history/020-wave2a-runners.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet` + `go test -race -count=1 -v ./internal/runners` + `CGO_ENABLED=0` 100% PASS)
- **Strict Import Boundary (`F-18`, `F-32`)**: Imports ONLY Go stdlib + `internal/{osx,secrets,store,egress,capture,trace}` (statically verified by `TestPackageImportBoundary` and `go list`). Zero imports of `internal/review`, `internal/plugins`, `internal/engine`, or `internal/api`.

---

## 1. Task Received

Implement `internal/runners` per `docs/architecture/04-lld-core-backend.md` (§6) and `docs/specs/02-design.md` (§5.1–§5.6):
1. Trusted core `Runner` interface (`F-32`), `Capabilities`, write-only `EventSink`, `DirectModelClient` (`Complete(ctx, DirectRequest) (DirectResponse, error)`), `Registry` (`GET /api/runners`), `EstimateTokenCostUSD` price table (`N-05`), and isolated slot helpers (`PrepareSlot`, `CollectWorkdirFiles` with unread `private/` deletion per `F-10` and `osx.ContainPath` per `N-12`).
2. Environment fingerprint builder (`ComputeEnvironmentFingerprint`, `ComputeEnvironmentFingerprintWithOptions` supporting `F-39` `mock` flag, `CheckAuthModeConfound` per `D-09`, `CheckFingerprintDrift` per `F-08`).
3. All 6 compiled-in core runners:
   - `ClaudeCodeRunner` (`F-05`–`F-08`, `F-35`, `D-09`, `D-18`, `RT-04`, Spike A/B/C/E)
   - `ClaudeAPIRunner` (`F-35`, `F-39`, `F-47`)
   - `OllamaRunner` (`F-48`, `D-10d`, `D-16`, `RT-10` — strictly via `egress.Gate.DoLoopbackHTTP`)
   - `OpenAIRunner` (`F-48`, `D-16`)
   - `CodexRunner` (`F-36`: `CODEX_HOME`, `--ephemeral`, `--ignore-user-config`, `workdir-skills`, `ReportsModel=false`, `ReportsCost=false`)
   - `AntigravityRunner` (`F-36`: `agy -p --output-format stream-json`, `HOME` isolation, `ReplaceSystemPrompt=false`, `home-install`)
4. Deterministic `FakeRunner` for downstream `engine`, `tutorial`, and `api` test suites.
5. Comprehensive test suite covering `RT-04`, `D-09`, `F-05`, `F-07`, `F-10`, `F-12`, `F-36`, `F-39`, `F-47`, `F-48`, `RT-10`, `INF-04`, `N-12`, and `F-18`/`F-32` import boundary.

---

## 2. Files Created

| File | Purpose |
|---|---|
| `internal/runners/runner.go` | Core `Runner`, `Capabilities`, `EventSink` (`NopEventSink`, `FuncEventSink`), `DirectModelClient` (`DirectRequest`, `DirectResponse`, `DirectMessage`), `RunSpec`, `Prepared`, `RunResult`, `Registry` (`RunnerInfo`, `ListInfo`), `EstimateTokenCostUSD`/`EstimateCostWithCacheUSD`, `PrepareSlot`, `CollectWorkdirFiles` (unread `private/` deletion + `osx.ContainPath`), hardened HTTP client helper, model verification, and CAS artifact persistence. |
| `internal/runners/fingerprint.go` | `ComputeEnvironmentFingerprint`, `ComputeEnvironmentFingerprintWithOptions`, `IsMockedEnvironment`, `ComputeSettingsHash`, `CanonicalToolsString`, `CheckAuthModeConfound` (`D-09`), `CheckFingerprintDrift` (`F-08`), and `CurrentOSVersion`. |
| `internal/runners/claudecode.go` | `ClaudeCodeRunner`: strict `D-09` controlled API-key gate (never drops `--bare`), empty-slice `cmd.Env` with `capture.GenerateDummyAPIKey` (`D-18`, `RT-04`), Capture Proxy integration, exact `02-design.md` §5.2 flags + Spike E `--input-format stream-json` multi-turn, `osx.ConfigureProcessGroup` + `KillProcessGroup` (`INF-04`), Row 1/2 egress auth, `trace.NormalizeClaudeStream`, `F-05` isolation & `F-07` model verification, unread `private/` deletion (`F-10`). |
| `internal/runners/claudeapi.go` | `ClaudeAPIRunner`: controlled Messages API via `egress.Gate.Prepare` + Keychain `AnthropicAPIKey`, multi-turn scenarios with optional mocked tool replay (`F-39` `mock` fingerprint qualifier), direct `capture.ClassifyAnthropicRequest` 9-segment `RunContextTurn` capture (`F-47`), `F-07` model check, and zero-tool `Complete`. |
| `internal/runners/ollama.go` | `OllamaRunner`: `LocalLoopbackOnly=true`, native `/api/chat` and optional OpenAI-compat `/v1/chat/completions` routed STRICTLY via `egress.Gate.DoLoopbackHTTP` (dial-time loopback IP verification + 3xx redirect refusal, `D-10d`, `RT-10`), `auth_mode="local"`, zero cost (`zero_local`), implements `Runner` + `DirectModelClient` for `local-only` analysis (`D-16`, `F-48`). |
| `internal/runners/openai.go` | `OpenAIRunner`: controlled Chat Completions API via `egress.Gate.Prepare` + Keychain `OpenAIAPIKey`, direct `capture.ClassifyOpenAIRequest` context capture (`F-47`), `F-07` model check, and zero-tool `Complete`. |
| `internal/runners/codex.go` | `CodexRunner`: `codex exec --json --ephemeral --ignore-user-config`, isolated `CODEX_HOME`/`HOME`, `.agents/skills` install (`workdir-skills`), `ReportsModel=false` (marks `"unverified"`), `ReportsCost=false` (`cost_source="price_table"`), `trace.NormalizeCodexStream`, and unread `private/` deletion. |
| `internal/runners/antigravity.go` | `AntigravityRunner`: `agy -p --output-format stream-json`, isolated `HOME` plugin install (`home-install`), rejects `controlled` mode (`ReplaceSystemPrompt=false`), `trace.NormalizeAntigravityStream`, and unread `private/` deletion. |
| `internal/runners/fake.go` | Thread-safe deterministic `FakeRunner` supporting scripted replies, golden `stream-json` fixtures, written files with real `private/` deletion, context turns, latency + cancellation, model mismatch, env failure, `SetVersion` drift injection, and `Complete`. |
| `internal/runners/registry.go` | `DefaultRegistryConfig` & `NewDefaultRegistry` registering all 6 compiled-in core runners (`claudecode`, `claudeapi`, `ollama`, `openai`, `codex`, `antigravity`). |
| `internal/runners/runners_test.go` | Comprehensive unit & integration test suite verifying `RT-04`, `D-09`, `F-05`, `F-07`, `F-10`, `F-12`, `F-36`, `F-39`, `F-47`, `F-48`, `RT-10`, `INF-04`, `N-12`, `FakeRunner`, `Registry`, price table, and `F-18`/`F-32` import boundary. |

*(Strict file ownership observed: zero edits to `go.mod`, `go.sum`, `docs/specs/00-decisions.md`, or any other package.)*

---

## 3. Key Exported Types, Interfaces & Functions

### 3.1 Core Interfaces & Constants (`runner.go`)
- `Runner`: `Name()`, `Version(ctx)`, `Capabilities()`, `Prepare(ctx, RunSpec) (Prepared, error)`, `Run(ctx, Prepared, EventSink) (RunResult, error)`
- `DirectModelClient`: `Complete(ctx, DirectRequest) (DirectResponse, error)` — implemented by `*ClaudeAPIRunner`, `*OllamaRunner`, `*OpenAIRunner`, `*FakeRunner`
- `EventSink`: `OnContextTurn(store.RunContextTurn)`, `OnTraceStep(store.TraceStep)`, `OnProcessStart(pid int)` (plus `NopEventSink`, `FuncEventSink`)
- `Capabilities{ReplaceSystemPrompt, CaptureSystemPrompt, CaptureFullContext, NoPersistence, ReportsModel, ReportsCost, ReportsLoaded, LocalLoopbackOnly, SkillInstall}`
- `Registry`: `NewRegistry()`, `NewDefaultRegistry(DefaultRegistryConfig)`, `Register(Runner)`, `Get(name)`, `Names()`, `ListInfo(ctx) []RunnerInfo`
- Sentinel errors: `ErrAPIKeyRequiredForControlled`, `ErrProviderKeyMissing`, `ErrUnsupportedMode`, `ErrInvalidSpec`, `ErrRunnerNotFound`, `ErrModelMismatch`, `ErrRedirectRefused`
- Cost & Slot helpers: `EstimateTokenCostUSD(model, tokensIn, tokensOut)`, `EstimateCostWithCacheUSD(model, tokensIn, tokensCached, tokensOut)`, `PrepareSlot(slotDir, inputs) (SlotPaths, error)`, `CollectWorkdirFiles(workDir) (files map[string][]byte, excludedPrivate []string, err error)`

### 3.2 Fingerprinting (`fingerprint.go`)
- `ComputeEnvironmentFingerprint(env store.Environment) string`
- `ComputeEnvironmentFingerprintWithOptions(env store.Environment, opts FingerprintOptions) string`
- `IsMockedEnvironment(env store.Environment) bool`
- `ComputeSettingsHash(settings map[string]any, mocked bool) string`
- `CanonicalToolsString(tools []string) string`
- `CheckAuthModeConfound(envA, envB store.Environment) (bool, string)`
- `CheckFingerprintDrift(expected, actual store.Environment) (bool, string)`

### 3.3 Core Runners & FakeRunner
- `NewClaudeCodeRunner(ClaudeCodeConfig) *ClaudeCodeRunner` (also exports `BuildArgs`, `BuildEnv`)
- `NewClaudeAPIRunner(ClaudeAPIConfig) *ClaudeAPIRunner`
- `NewOllamaRunner(OllamaConfig) *OllamaRunner`
- `NewOpenAIRunner(OpenAIConfig) *OpenAIRunner`
- `NewCodexRunner(CodexConfig) *CodexRunner` (also exports `BuildArgs`, `BuildEnv`)
- `NewAntigravityRunner(AntigravityConfig) *AntigravityRunner` (also exports `BuildArgs`, `BuildEnv`)
- `NewFakeRunner(scripts ...FakeScript) *FakeRunner` (`SetVersion`, `RecordedCalls`, `RecordedDirectCalls`)

---

## 4. Tests Run & Results

- `go vet ./internal/runners` — **PASS**
- `go test -race -count=1 -v ./internal/runners` *(run with `BypassSandbox: true` for live `127.0.0.1` loopback TCP)* — **8/8 PASS** (13 total test/subtest cases):
  - `TestRT04_ChildCLIEnvNeverExposesRealAPIKey` — PASS (real `/bin/sh` child sees ONLY `sk-ant-zoorompt-dummy-*` & zero parent env vars; live `capture.Proxy` swaps real Keychain key outbound; zero secret bytes in env/trace/CAS blobs; `private/secret.txt` deleted unread & excluded; `output.txt` collected; `OnProcessStart`/`OnTraceStep`/`OnContextTurn` fired).
  - `TestClaudeCodeControlledRequiresAPIKey` — PASS (`D-09` missing key & `oauth` rejected with `ErrAPIKeyRequiredForControlled`; Spike E multi-turn `--input-format stream-json` verified; Row 2 event-triggered run denied).
  - `TestIsolationAllowListAndModelMismatch` (5 subtests) — PASS (`unexpected_skill_marks_env_failed`, `unexpected_memory_path_marks_env_failed`, `answered_model_mismatch_marks_failed`, `denied_allowed_command_fixture_marks_env_failed` with golden `env_fail_stream.jsonl`, `process_group_cancellation_INF04`).
  - `TestClaudeAPIAndMockedScenarioFingerprint` — PASS (`F-39` mocked tool replay loop + distinct mocked fingerprint surviving SQLite `PutEnvironment`/`GetEnvironment` round-trip; `F-47` full 9-segment `RunContextTurn` + CAS `system_prompt` blob; `F-07` model mismatch; zero-tool `Complete` + Row 8 block).
  - `TestOllamaLoopbackEnforcement` — PASS (`RT-10`: public IP, DNS-rebind resolver, and 302 redirect all refused with >=3 `LOOPBACK_BYPASS_DENIED` audit rows; valid `127.0.0.1` mock succeeds for `/api/version`, `/api/chat`, `/v1/chat/completions`, and `local-only` Row 9 analysis).
  - `TestOpenAI_Codex_AntigravityCapabilitiesAndRun` — PASS (`OpenAIRunner` Run/Complete/mismatch; `CodexRunner` `.agents/skills` install + `CODEX_HOME` + `unverified` model + `price_table` cost + unread `private/` deletion; `AntigravityRunner` `HOME` plugin install + `controlled` rejection + `NormalizeAntigravityStream` + unread `private/` deletion).
  - `TestFingerprintConfoundPriceTableRegistryFakeAndSlotContainment` — PASS (`F-08`, `D-09`, `N-05`, `N-12` symlink escape refusal, 6-runner `NewDefaultRegistry`, `FakeRunner` golden `arm_a_stream.jsonl` replay + drift + cancel + `Complete`).
  - `TestPackageImportBoundary` — PASS (`F-18`/`F-32` verified statically via `go/parser`).
- `CGO_ENABLED=0 go test -count=1 ./internal/runners` — **PASS** (`N-06` Pure Go verified).
- Repo cleanliness (`N-07`): zero `*.db`, `blobs/`, `runs/`, or `backups/` created in repo.

---

## 5. Handoff Notes for Downstream Waves

1. **`internal/engine` (Wave 2.3 Track 3A)**:
   - Use `runners.Registry` to resolve runners by name and `runners.CheckFingerprintDrift` after `Prepare` to classify mid-experiment CLI/environment updates as `env_failed` (`F-08`).
   - Use `runners.CheckAuthModeConfound(envA, envB)` on `/api/experiments/estimate` and experiment views (`D-09`).
   - `RunResult` directly populates `store.RunBundle` (`Artifacts`, `ContextTurns`, `Steps`, `BehaviourEvents`, `SystemPromptHash`, `ToolsHash`, `ContextCaptureStatus`, `AnsweredModels`, `CostUSD`, `CostSource`, `TokensIn`, `TokensOut`, `DurationMS`) ready for `store.CommitRunAtomic`.
   - Track active PIDs from `EventSink.OnProcessStart(pid)` and invoke `osx.KillProcessGroup(pid)` in `CancelExperiment` / `EmergencyStopAll` (`INF-04`).
   - `FakeRunner` supports golden stream-json fixtures, scripted cost/latency/mismatch/env-failure, and `SetVersion(...)` for testing every engine edge case without external binaries.
2. **`internal/grade`, `internal/review`, `internal/analyse`, `internal/plugins` (Waves 2.1–2.3)**:
   - Keep consumer-owned narrow `LLMCompleter` interfaces per `03-protocols-and-dataflow.md` §1 so those packages remain decoupled; `internal/api` / `cmd/zoorompt` will adapt `*runners.ClaudeAPIRunner`, `*runners.OllamaRunner`, `*runners.OpenAIRunner`, and `*runners.FakeRunner` directly via `DirectModelClient.Complete(ctx, DirectRequest)`.
   - Notice `DirectRequest` accepts host-derived `Purpose`, `DataClass`, `SameProvider`, `SameAuthMode`, `TriggeredByEvent`, and `AuthorConfirmedConsent` and automatically enforces `egress.Gate.Prepare` (or `DoLoopbackHTTP` on `OllamaRunner`) with zero tools (`N-11`).
3. **`internal/api` (Wave 3.2 Track 3C)**:
   - `GET /api/runners` can directly call `registry.ListInfo(ctx)` to return all 6 compiled-in runners with detected CLI versions, availability flags, and `Capabilities` JSON.
   - `environment.auth_mode` values emitted by all runners strictly obey SQLite/Postgres `CHECK (auth_mode IN ('oauth', 'api_key', 'api_key_helper', 'local'))`.
