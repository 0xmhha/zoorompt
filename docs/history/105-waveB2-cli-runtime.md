# 105. Wave B2 — Live Runtime Wiring, Dynamic Ollama Routing, Background Backup Scheduler & Phase 2–6 CLI Subcommands (`cmd/zoorompt/`)

- **Date**: 2026-12-23
- **Branch / Track**: `feat/e2e-wiring-and-hardening` / Track B2
- **Owned Paths**: `cmd/zoorompt/`, `docs/history/105-waveB2-cli-runtime.md`
- **Status**: **COMPLETE & VERIFIED** (`CGO_ENABLED=0` darwin/linux/windows builds + `go vet` + `go test -race -count=1` on all non-loopback suites + exact pre-commit `N-08` scan 100% PASS)

---

## 1. Task Received

Implement all P0 & P1 runtime wiring and extended Phase 2–6 CLI subcommands strictly inside `cmd/zoorompt/`:
1. **Complete `cmd/zoorompt/runtime.go` live wiring**:
   - Wire concrete `tutorial.NewExecGitCloner()` into `tutorial.ManagerConfig` (`F-45`).
   - Resolve a real non-empty commit-pinned `CatalogPath` (`F-41`): (1) explicit `opts.CatalogPath`, (2) `<DataDir>/catalog.json`, (3) `./examples/plugins/catalog.json`, or (4) seed bundled `0600` `<DataDir>/catalog.json` mirroring all 9 reference plugins in `examples/plugins/catalog.json`.
   - Load persisted `<DataDir>/backup_config.json` at startup to accurately wire `RemoteBackupActive` (`D-10b`).
   - Start a background `backup.Scheduler` daemon (`F-26`, `F-31`) when `StartProxy`/`serve` runs with `intervalMinutes > 0` (emitting `event/backup.scheduled` to plugins and publishing `backup.progress` via `Server.PublishBackupProgress`, stopped cleanly in `AppRuntime.Close()`).
   - Emit an explicit macOS Keychain fallback warning to stderr when `osx.NewDefaultKeychain()` fails on `darwin` (`N-08`), recording `KeychainFallback bool` on `AppRuntime`.
   - Upgrade `directModelRouter` (`F-48`, `P1`) with `ollama:` prefix stripping, Anthropic/OpenAI matching, cached (30s TTL, 1.5s timeout) `OllamaRunner.ListLocalModels(ctx)` dynamic discovery, and expanded offline local-prefix fallbacks.
   - Confirm WS sinks (`egress.Gate.AlertSink`, `plugins.Host.SetProgressSink`/`SetSecurityAlertSink`) and wire `publish.NewExecCLIValidator("")` + `publish.NewExecLiveInstaller()` explicitly into `api.NewServer`.
2. **Add Phase 2–6 CLI subcommands (`cmd/zoorompt/cli_extended.go`) & update `printUsage()` (`cmd/zoorompt/main.go`)**:
   - `backup <run|verify|restore|import-key>`, `sync run`, `plugin <list|scan|install|disable|revoke>`, `publish <package|github|live-check>`, `tutorial <list|import|check|export-step>`, `review`, `analyse`, `case create`, `experiment create`.
3. **Add comprehensive unit/integration tests (`cmd/zoorompt/main_test.go`)** covering runtime wiring, background scheduler, `directModelRouter`, and extended CLI subcommands without any contiguous live-format secrets (`N-08`).

---

## 2. Files Created / Modified

| File | Action | Summary |
|---|---|---|
| `cmd/zoorompt/default_catalog.json` | Created | Embedded commit-pinned default plugin catalog mirroring all 9 reference Python 3 plugins from `examples/plugins/catalog.json` (`F-41`). |
| `cmd/zoorompt/runtime.go` | Modified | Wired `tutorial.NewExecGitCloner()`, 4-tier `resolveCatalogPath` with `0600` seeding, persisted `backup_config.json` -> `RemoteBackupActive`, background `backup.Scheduler` lifecycle (`StartBackupScheduler`, `StopBackupScheduler`, `BackupSchedulerRunning`, clean teardown in `Close()`), macOS Keychain fallback stderr warning + `KeychainFallback`, explicit `publish.NewExecCLIValidator`/`NewExecLiveInstaller` + `OfflineMode` DI wiring, and upgraded `directModelRouter` with 30s TTL / 1.5s timeout `OllamaRunner.ListLocalModels(ctx)` dynamic discovery. |
| `cmd/zoorompt/main.go` | Modified | Added `runWithIO` (preserving `run` compatibility) to inject `stdin` cleanly for secret-free CLI piping (`N-08`), dispatched all 9 new Phase 2–6 CLI command families, added optional `--offline` and `--catalog` flags on `serve`, and updated `printUsage()` to document all subcommands. |
| `cmd/zoorompt/cli_extended.go` | Created | Implemented full Phase 2–6 CLI subcommands (all supporting `--data-dir`, `--json`, and clear usage): `backup <run|verify|restore|import-key>`, `sync run`, `plugin <list|scan|install|disable|revoke>`, `publish <package|github|live-check>`, `tutorial <list|import|check|export-step>`, `review`, `analyse`, `case create`, and `experiment create`. |
| `cmd/zoorompt/main_test.go` | Modified | Added 7 new comprehensive unit/integration test suites covering runtime live wiring, background `backup.Scheduler` live ticks + teardown, `directModelRouter` (15 subtests + TTL cache + offline fallback), `backup` full round-trip + zero-argv-secret `import-key`, `plugin` full lifecycle, `tutorial` list/local import/unpinned git refusal, `case create` (`--message` & `--eval-dir`), `experiment create`, `publish package` & `live-check`, `--help`, and `sync run` credential redaction. |

---

## 3. Key Types, Helpers & CLI Subcommands Implemented

### Runtime Wiring (`cmd/zoorompt/runtime.go`)
- `RuntimeOptions` (additive fields): `CatalogPath string`, `OfflineMode bool`, `BackupInterval time.Duration`, `WarnWriter io.Writer`.
- `AppRuntime` (additive fields & methods):
  - `CatalogPath string`, `KeychainFallback bool`, `RemoteBackupActive bool`, `BackupScheduler *backup.Scheduler`
  - `(*AppRuntime).StartBackupScheduler(cfg api.BackupConfigDTO, interval time.Duration) error`
  - `(*AppRuntime).StopBackupScheduler(ctx context.Context)` (invoked first inside `AppRuntime.Close(ctx)` before closing Engine/Server/Plugins/Proxy/Store)
  - `(*AppRuntime).BackupSchedulerRunning() bool`
- `directModelRouter.resolveRunner(ctx, provider, model) (runnerName, normalizedModel string)`:
  1. Explicit `provider` (`ollama`/`local`, `openai`, `anthropic`/`claude`/`claudeapi`/`claude-api`).
  2. Explicit `ollama:` prefix -> `runners.RunnerOllama` (strips prefix while preserving model case).
  3. Known Anthropic (`claude*`) -> `runners.RunnerClaudeAPI`.
  4. Known OpenAI (`gpt-*`, `o1*`, `o3*`, `o4*`, `chatgpt-*`) -> `runners.RunnerOpenAI`.
  5. Cached `OllamaRunner.ListLocalModels(ctx)` (30s TTL cache, 1.5s timeout; matches exact `<name>:<tag>`, tagless base names, and `:latest`).
  6. Offline fallback known local prefixes (`llama`, `qwen`, `mistral`, `deepseek`, `gemma`, `phi`, `codellama`, `nomic`, `mixtral`) -> `runners.RunnerOllama`, else `runners.RunnerClaudeAPI`.

### Extended Phase 2–6 CLI Commands (`cmd/zoorompt/cli_extended.go`)
- **`zoorompt backup <run|verify|restore|import-key>`**:
  - `backup run`: emits one-time `RecoveryCode` to stdout (with `02-design.md §14` warning banner or `recoveryCodeOnce` JSON field) ONLY when `summary.CreatedNewKey == true`; subsequent runs emit zero recovery key material. Auto-creates non-`.age` target directories with mode `0700`.
  - `backup verify`: Tar-Slip-safe clean temp restore check (`backup.VerifyRestore`).
  - `backup restore`: verified restore into clean target dir outside git (`backup.RestoreToDir`, refuses git repos per `N-07`).
  - `backup import-key`: reads recovery code strictly from `stdin` or `--code-file` (explicitly refuses positional argv per `N-08`), stores in Keychain, prints only `recipientPublicKey` (`age1...`).
- **`zoorompt sync run`**: merges `--s3-endpoint`/`--s3-bucket`/`--s3-region` with persisted `sync_config.json`, validates `zsync.SyncConfig`, wires `HostRedactorAdapter`, and redacts all errors via `zsync.RedactSyncError` (`N-08`).
- **`zoorompt plugin <list|scan|install|disable|revoke>`**: supports `--dir` and commit-pinned `--git <url>#<40-hex-sha>`, prints full Layer 1 Risk Report, enforces explicit `--approve` gate on `install`, and supports `--catalog` inspection on `list`.
- **`zoorompt publish <package|github|live-check>`**: builds/validates cross-vendor packages using `ExecCLIValidator` (and records immutable local `store.Release` when `--project` is supplied), publishes `shareable`-only GitHub PR/Tag/Release with provenance citations, and inspects live clients strictly read-only (`F-44`).
- **`zoorompt tutorial <list|import|check|export-step>`**: wires `tutorial.NewExecGitCloner()`, imports local or 40-hex commit-pinned Git workshops, checks learner files in isolated `slot-k` runs, and exports `shareable` experiments as re-importable workshop steps.
- **`zoorompt review`** & **`zoorompt analyse`**: invoke isolated zero-tool `review.RunReview` and `analyse.RunAnalysis` with dynamic Ollama loopback detection and auto-resolved lens versions.
- **`zoorompt case create`** & **`zoorompt experiment create`**: support single-turn `--message` or `claude plugin eval` `--eval-dir` case creation and draft A/B experiment creation with `--criteria` validation.

---

## 4. Tests Run & Results

All verification commands exited `0`:
1. **Exact `.githooks/pre-commit` `N-08` secret regex scan** on `cmd/zoorompt/`: **CLEAN (0 matches)**.
2. **Pure-Go `CGO_ENABLED=0` builds**:
   - `CGO_ENABLED=0 go build ./...` (darwin/arm64) — **PASS**
   - `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /dev/null ./cmd/zoorompt` — **PASS**
   - `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o /dev/null ./cmd/zoorompt` — **PASS**
   - `go test -c -o /dev/null ./cmd/zoorompt` (full test binary incl. loopback test compiles cleanly) — **PASS**
3. **`go vet ./cmd/zoorompt/...`**: **PASS**.
4. **`go test -race -count=1 -v -run '^(TestCLI_Version|TestCLI_Doctor|TestRuntime_|TestDirectModelRouter_|TestCLI_Backup|TestCLI_Plugin|TestCLI_Tutorial|TestCLI_CaseExperiment|TestCLI_HelpUsage)' ./cmd/zoorompt/...`**: **11/11 PASS (5.12s, zero data races)**:
   - `TestCLI_Version` — **PASS**
   - `TestCLI_DoctorCleanDirAndOrphanCleanup` — **PASS**
   - `TestCLI_DoctorFailsInsideGitRepo` — **PASS**
   - `TestRuntime_LiveWiringCatalogGitClonerRemoteBackupAndKeychainWarning` — **PASS**
   - `TestRuntime_BackgroundBackupSchedulerStartTriggerAndCleanShutdown` — **PASS**
   - `TestDirectModelRouter_DynamicOllamaDiscoveryAndFallbacks` (15/15 subtests + TTL cache + offline fallbacks) — **PASS**
   - `TestCLI_BackupRunVerifyRestoreAndImportKeyNoArgvSecret` — **PASS**
   - `TestCLI_PluginListScanInstallDisableRevoke` — **PASS**
   - `TestCLI_TutorialListAndLocalImport` — **PASS**
   - `TestCLI_CaseExperimentCreateAndPublishPackageLiveCheck` — **PASS**
   - `TestCLI_HelpUsageAndSyncCredentialRedaction` — **PASS**
5. **Sandbox Note**: Existing loopback HTTP client test `TestCLI_ImportStatusAndUnifiedRuntimeEmbeddedWebUI` compiled cleanly and bound `127.0.0.1` + wrote `0600` `session.json`, but its `http.Client.Do` loopback `connect` returns `operation not permitted` inside the sandbox (identical to Waves A3 & B1). Run unsandboxed by Coordinator during final verification.

---

## 5. Handoff Notes for Downstream Waves / Coordinator

1. **Coordinator Unsandboxed Verification**: Run `go test -race -count=1 ./cmd/zoorompt/...` outside the sandbox to verify `TestCLI_ImportStatusAndUnifiedRuntimeEmbeddedWebUI` alongside all 11 new/existing test suites (12/12 total).
2. **Catalog Drift Guard**: `TestRuntime_LiveWiringCatalogGitClonerRemoteBackupAndKeychainWarning` asserts 1:1 parity between `cmd/zoorompt/default_catalog.json` and `examples/plugins/catalog.json`; keep them synced whenever catalog entries change.
3. **Zero Side-Effects Outside Ownership**: Only files under `cmd/zoorompt/` and `docs/history/105-waveB2-cli-runtime.md` were created or modified.
