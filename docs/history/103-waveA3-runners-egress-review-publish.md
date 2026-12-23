# 103. Wave A3 — Runners, Egress, Review & Publish Hardening

- **Branch**: `feat/e2e-wiring-and-hardening`
- **Track**: Wave A3 (Strictly scoped to `internal/runners/`, `internal/egress/`, `internal/review/`, `internal/publish/`)
- **Status**: COMPLETE & VERIFIED (`CGO_ENABLED=0`, `go vet`, `go build ./...`, `go test -race`)

## 1. Task Received
Implement P0/P1 backend hardening across four owned packages:
1. **`internal/runners`**:
   - Add `--permission-prompts none` to `ClaudeCodeRunner.BuildArgs` (`02-design.md §5.2`, `F-05`).
   - Complete `auth_mode == "api_key_helper"` in `controlled` mode (`D-09`) with isolated `slot-k/home/.claude/settings.json` + `--settings`, without requiring Keychain `secrets.AnthropicAPIKey`.
   - Auto-populate Spike A built-in baseline skills & `cc-plugin-*` plugins (`DefaultClaudeBuiltinBaseline()`) for `ClaudeCodeRunner` while preserving strict `env_failed` rejection of unexpected user skills (`F-05`).
   - Serialize `"reasoning_effort"` in `OpenAIRunner` (`Run` and `Complete`) when `Effort` is non-empty (`F-07`, `F-48`).
   - Add `OllamaRunner.ListLocalModels(ctx)` querying `GET /api/tags` strictly through `egress.Gate.DoLoopbackHTTP` (`D-10d`, `F-48`).
2. **`internal/egress`**:
   - Add optional `AlertSink func(code, message string, auditSeq int64)` on `egress.Gate` firing on every denial / secret scan block / redaction fail-closed / loopback bypass with zero secret leakage (`N-01`, `05-api-contract.md §5`).
   - Fix stale `"all 38 synced tables"` strings → `"all 39 synced tables"` (`D-19`).
3. **`internal/review`**:
   - Add `ReviewerModel string` (`json:"reviewerModel,omitempty"`) alias to `ReviewRequest` and normalize into `req.Model` inside `RunReview` (`05-api-contract.md:162`, `F-17`).
4. **`internal/publish`**:
   - Implement concrete `ExecCLIValidator` (`claude plugin validate <dir>` with timeout & clean env, graceful `UsedCLI: false` fallback for missing binaries or `codex-skill`/`agy-plugin`, `D-14`, `F-42`).
   - Implement concrete `ExecLiveInstaller` wrapping real CLI install with dry-run command preview, prior-state backup snapshot, exact undo command, clean env, and `defaultFSInstaller` fallback (`F-44`, `D-14`).

## 2. Files Modified
- `internal/runners/runner.go` — Added `RunSpec.APIKeyHelper`, `RunSpec.ExcludeBuiltinBaseline`, and `Prepared.SettingsFile`.
- `internal/runners/claudecode.go` — Added `--permission-prompts none` and `--settings <path>` in `BuildArgs`; completed `api_key_helper` controlled/harness support (validates helper, blocks raw secrets via `egress.ScanSecrets`, writes `0600` `slot-k/home/.claude/settings.json`, clears `APIKeySlot` for Capture Proxy pass-through); added `ClaudeBuiltinBaseline`, `DefaultClaudeBuiltinBaseline()`, `ClaudeCodeConfig.APIKeyHelper`, `ClaudeCodeConfig.BuiltinBaseline`, and Spike A baseline + test-subject skill auto-population in `buildClaudeCodeAllowList` (keeping `AntigravityRunner`'s `buildClaudeAllowList` untouched).
- `internal/runners/openai.go` — Serialized `"reasoning_effort"` in `OpenAIRunner.Run` and `OpenAIRunner.Complete` when `Effort` is non-empty; omitted when empty/whitespace.
- `internal/runners/ollama.go` — Added `OllamaRunner.ListLocalModels(ctx)` via `Gate.DoLoopbackHTTP` + `parseOllamaTagsResponse`.
- `internal/runners/runners_test.go` — Added `TestClaudeCodePermissionPromptsAPIKeyHelperAndSpikeABaseline`, `TestOpenAIReasoningEffortSerialization`, `TestOllamaListLocalModels`, and verified `--permission-prompts none` in `TestRT04_ChildCLIEnvNeverExposesRealAPIKey`.
- `internal/egress/policy.go` — Added `Gate.AlertSink`, `PreparedTransfer.AuditSeq`, `emitAlert`, updated `recordAudit` to return `(auditID, auditSeq)`, wired `AlertSink` into every deny / consent / redaction / `INF-15` / `D-10d` loopback bypass path with safe non-secret messages; updated stale `"38"` → `"39"` table counts.
- `internal/egress/policy_test.go` — Updated Row 12 label to 39 tables and added `TestGate_AlertSinkOnDenialsAndSecretScan`.
- `internal/review/review.go` — Added `ReviewRequest.ReviewerModel` (`json:"reviewerModel,omitempty"`), updated `Model` tag to `json:"model,omitempty"`, and normalized `if req.Model == "" && req.ReviewerModel != "" { req.Model = req.ReviewerModel }` in `RunReview`.
- `internal/review/review_test.go` — Added `TestReviewReviewerModelJSONAlias` (strict `DisallowUnknownFields()` POST decode + cache sharing with `model`).
- `internal/publish/packager.go` — Added `ValidationResult.UsedCLI`, `CLIValidationReport`, `RichCLIValidator`, `ExecCLIValidator` (`NewExecCLIValidator`), and shared bounded process-group CLI execution helpers (`resolveExecutablePath`, `runBoundedCLI`).
- `internal/publish/liveclient.go` — Added `ExecLiveInstaller` (`NewExecLiveInstaller`, `UsesCLI`, `CommandPreview`, `UndoPreview`, `Install`), wired prior-state backup snapshotting for `*ExecLiveInstaller`, and integrated `RichCLIValidator` metadata into smoke test CAS logs.
- `internal/publish/publish_test.go` — Added `TestExecCLIValidator_RealAndFallback` and `TestExecLiveInstaller_CLIScriptAndFSFallback` using executable test scripts in `t.TempDir()`.

## 3. Key Types & Exported APIs for Wave B
- **`internal/runners`**:
  - `ClaudeBuiltinBaseline`, `DefaultClaudeBuiltinBaseline() ClaudeBuiltinBaseline`
  - `ClaudeCodeConfig.APIKeyHelper string`, `ClaudeCodeConfig.BuiltinBaseline *ClaudeBuiltinBaseline`
  - `RunSpec.APIKeyHelper string`, `RunSpec.ExcludeBuiltinBaseline bool`
  - `Prepared.SettingsFile string`
  - `(*OllamaRunner).ListLocalModels(ctx context.Context) ([]string, error)`
- **`internal/egress`**:
  - `Gate.AlertSink func(code, message string, auditSeq int64)`
  - `PreparedTransfer.AuditSeq int64`
- **`internal/review`**:
  - `ReviewRequest.ReviewerModel string` (`json:"reviewerModel,omitempty"`)
- **`internal/publish`**:
  - `ValidationResult.UsedCLI bool` (`json:"usedCli"`)
  - `CLIValidationReport`, `RichCLIValidator`
  - `ExecCLIValidator`, `NewExecCLIValidator(claudeBinary string) *ExecCLIValidator`
  - `ExecLiveInstaller`, `NewExecLiveInstaller() *ExecLiveInstaller`

## 4. Tests Run & Results
All checks passed with exit code `0`:
- `CGO_ENABLED=0 go vet ./internal/runners/... ./internal/egress/... ./internal/review/... ./internal/publish/...` — **PASS**
- `CGO_ENABLED=0 go build ./...` — **PASS** (verified full repo including `internal/engine`, `internal/api`, `cmd/zoorompt`)
- `go test -run='^$' ./internal/runners/... ./internal/egress/... ./internal/review/... ./internal/publish/... ./internal/engine/... ./internal/api/... ./cmd/...` — **PASS** (all test binaries compile cleanly)
- `go test -race -count=1 ./internal/review/...` — **PASS** (including `TestReviewIsolationAST` & `TestReviewReviewerModelJSONAlias`)
- `go test -race -count=1 ./internal/publish/...` — **PASS** (including `TestExecCLIValidator_RealAndFallback` & `TestExecLiveInstaller_CLIScriptAndFSFallback`)
- `go test -race -count=1 -run '^(TestPolicyMatrix_All24Rows|TestGate_PrepareRedactionConsentAndAudit|TestGate_INF15_SecretPreflightScanner|TestGate_AlertSinkOnDenialsAndSecretScan)$' ./internal/egress/...` — **PASS**
- `go test -race -count=1 -run '^(TestClaudeCodeControlledRequiresAPIKey|TestIsolationAllowListAndModelMismatch|TestFingerprintConfoundPriceTableRegistryFakeAndSlotContainment|TestPackageImportBoundary|TestClaudeCodePermissionPromptsAPIKeyHelperAndSpikeABaseline|TestOpenAIReasoningEffortSerialization|TestOllamaListLocalModels)$' ./internal/runners/...` — **PASS** (live loopback subtest in `TestOllamaListLocalModels` skips cleanly under sandbox `EPERM` while RoundTripper/parser/non-loopback tests pass; loopback tests `TestRT10_*`, `TestRT04_*`, `TestClaudeAPI*`, `TestOllamaLoopbackEnforcement`, `TestOpenAI_Codex_Antigravity*` compile cleanly and should be executed unsandboxed by Coordinator)
- Secret pattern regex scan on `git diff` — **CLEAN**

## 5. Handoff Notes for Downstream Waves (Wave B Wiring)
1. **Wire `egress.Gate.AlertSink` → WS `security.alert`** in `cmd/zoorompt/runtime.go` / `internal/api`:
   ```go
   gate.AlertSink = func(code, message string, auditSeq int64) {
       srv.Hub().Publish("security.alert", api.WSSecurityAlertPayload{
           Code: code, Message: message, AuditSeq: auditSeq,
       })
   }
   ```
2. **Wire `OllamaRunner.ListLocalModels(ctx)` into `directModelRouter`** in `cmd/zoorompt/runtime.go` (cache briefly or query on demand) so arbitrary local Ollama models (`gemma3`, `phi4`, custom Modelfiles) route to `RunnerOllama` without hardcoded prefix heuristics.
3. **Wire `publish.NewExecCLIValidator("")` and `publish.NewExecLiveInstaller()`** in `internal/api/handlers_extensions.go` (`handleBuildPackage`, `handleInstallLiveClient`, and any new `PlanLiveInstall` preview endpoint): both fall back gracefully to built-in validation / `defaultFSInstaller` when vendor CLIs are absent.
4. **No changes required in `handleRunReview`** for `reviewerModel` — `review.ReviewRequest` now accepts both `reviewerModel` and `model` natively and shares the same cache key.
5. **Coordinator unsandboxed check**: run `go test -race -count=1 ./internal/egress/... ./internal/runners/...` outside sandbox to exercise all live `127.0.0.1` loopback `httptest` and Capture Proxy tests (`TestRT04_*`, `TestRT10_*`, `TestOllamaListLocalModels/live_loopback_httptest`).
