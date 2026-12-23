# QA & Security Verification Report — `feat/e2e-wiring-and-hardening` (P0 & P1)

- **Branch**: `feat/e2e-wiring-and-hardening` (uncommitted working tree on top of `0212c48`)
- **Audit Basis**: `docs/PROGRESS_CHECKLIST.md` (P0 & P1), `docs/specs/00-decisions.md` (`D-01`–`D-21`), `docs/specs/05-api-contract.md`, `docs/specs/06-security-matrix-and-redteam.md`
- **Auditor Role**: Independent Principal QA & CISO Verification Engineer (read-only code audit + empirical command verification)
- **Date**: 2026-12-23
- **Verdict**: **GO** *(0 BLOCKER, 0 MAJOR, 2 MINOR non-blocking polish notes)*

---

## 1. Executive Verdict Summary

All P0 frontend live-wiring blockers, P0 backend/runtime `nil`-wiring gaps, and P1 security hardening items (`TrustVerified` spoofing block, child process `rlimit`, strict CSP nonce with zero `'unsafe-inline'`, Postgres append-only RLS `CREATE POLICY` across 39 tables, zero raw PascalCase `store.*` wire responses, `N-04` zero `UPDATE`, `N-07`/`N-08` hygiene) **PASS** direct code inspection and automated verification.

| Gate | Status | Evidence Summary |
|---|---|---|
| **P0 Frontend Live-Wiring & CSP Nonce** | **PASS** | 0 silent `DEMO_*` fallbacks, 0 swallowed mutation `.catch(() => undefined)`, all 4 previously broken payloads matched, all CM6 views wired with `EditorView.cspNonce.of(nonce)`, 13/13 golden fixtures validated, `web/dist` == `internal/webui/dist` |
| **P0/P1 Backend, API, Migrations & Security** | **PASS** | `TrustVerified` disabled/capped, child `rlimit` wired, 9/9 Python plugins + `catalog.json`, strict CSP nonce + `form-action 'none'`, 0 PascalCase `store.*` responses, 39 `SELECT`/`INSERT`-only RLS policies, full `runtime.go` DI wiring, `N-08` stdin/file-only `import-key` & `recoveryCodeOnce` gating, 0 SQL `UPDATE`, 0 forbidden files |
| **Build, Static Analysis & Test Suites** | **PASS** | `go vet ./...` PASS, `CGO_ENABLED=0` build + `otool -L` PASS, `go test -race ./...` 19/19 packages PASS, `web` `typecheck` + 40/40 Vitest tests + `diff -rq` PASS |

---

## 2. P0 Frontend Live-Wiring Audit (`web/src/`)

| Check ID | Verification Scope | Result | Direct Code Evidence |
|---|---|---|---|
| **FE-01** | Zero silent `DEMO_*` fallback injections across `App.tsx` & all views | **PASS** | `grep -rn 'DEMO_' web/src/` matches ONLY `web/src/state/demoFixtures.ts` and `web/src/state/reducers.test.ts`. `web/src/App.tsx:103-163` initializes every domain state empty. `App.tsx:58` imports only `V1_CONTENT`/`V2_CONTENT` text constants for the explicit user-clicked "Load Sample Project" button (`handleLoadSampleProject`, `App.tsx:785-816`), which invokes real backend `createProject`/`saveVersion`/`createCase` endpoints. |
| **FE-02** | Zero swallowed `.catch(() => undefined)` mutations in `App.tsx` or views | **PASS** | `grep -rn '\.catch(' web/src/` confirms 0 swallowed mutation catches. All mutations in `App.tsx` use `try/catch` forwarding errors to `handleApiError` (toast with HTTP status/error code) or explicit inline error state (`BlindVoteModal`). Remaining `.catch` blocks are strictly read-only resets (`App.tsx:484,576`, `CommandPalette.tsx:67`), keystroke-debounced lint (`App.tsx:1249`), or WS reconnect retry (`ws.ts:192`). |
| **FE-03** | All 4 previously broken payloads match `internal/api/handlers_extensions.go` | **PASS** | Verified field-for-field:<br>1. **`publishGitHub`**: `client.ts:1322-1342` & `PublishView.tsx:145-160` send `projectId`, `versionId`, `targetFormat`, `ownerRepo`, `mode`, `branch`, `baseBranch`, `commitSha`, `tagName`, `title`, `citations` ↔ `handlers_extensions.go:1265-1349`; response `{ ok, release }` matches `PublishGitHubResponseSchema`.<br>2. **`checkLiveClient` / `planLiveClient` / `installLiveClient`**: `client.ts:1344-1379` & `PublishView.tsx:164-216` call `GET /api/publish/live-client?client=&targetDir=`, `POST /api/publish/live-client/plan`, and `POST /api/publish/live-client` (`releaseId`, `client`, `packageDir`, `targetDir`, `backupDir?`, `confirmCommand: true`) ↔ `handlers_extensions.go:1352-1444`.<br>3. **`verifyBackup`**: `client.ts:1443-1455` & `SettingsSecurityView.tsx:241-251` send `{ archivePath, baseBlobDir? }` ↔ `handlers_extensions.go:1915-1956` (`{ ok, jobId, verified, report }`).<br>4. **`runCloudSync`**: `client.ts:1487-1500` & `SettingsSecurityView.tsx:287-300` send `{ pushOnly?, pullOnly?, s3Endpoint?, s3Bucket?, s3Region? }` ↔ `handlers_extensions.go:1992-2129` (`{ ok, jobId, report }`). |
| **FE-04** | Real Playground, Tutorial `/check`, SyncedDiff `/export`+`/divergence`+`/timeline`+`/context` & CM6 `cspNonce` | **PASS** | - `EditorPlaygroundView.tsx:419-468,1401-1474`: executes real `POST /api/playground/runs` (`confirmProvider: true`) and renders real `finalReply`, `status`, `costUsd`, `tokensIn`/`tokensOut`, `durationMs`, and `steps[]` (0 hardcoded steps).<br>- `TutorialsView.tsx:231-247,556-633`: calls real `POST /api/tutorials/{w}/steps/{s}/check` and renders server `StepCheckResultDTO` (`passed`, `status`, `feedback`, `diagnostics`, `caseResults`/`graderResults`; 0 hardcoded `"반드시"` check).<br>- `SyncedDiffTimelineView.tsx:179-226,480-564` + `App.tsx:565-620,1485-1502`: calls real `/export`, `/divergence`, `/timeline`, `/context`; dynamically derives `causalUnitSeq` (0 hardcoded `#3` or `DEMO_ARM_A_DIVERGENT_STEP`); blocks HTML export for non-`shareable` (`SyncedDiffTimelineView.tsx:194,327`).<br>- `EditorView.cspNonce.of(nonce)` (`web/src/utils/cspNonce.ts:31-34`) is applied via `...getCodeMirrorCSPExtensions()` in ALL CM6 mounts: `EditorPlaygroundView.tsx:297`, `SyncedDiffTimelineView.tsx:146`, `TutorialsView.tsx:177,206`. |
| **FE-05** | 13 golden fixtures coverage & `web/dist/` bundle security/parity | **PASS** | - `web/src/api/schemas.test.ts:32-177` asserts exact enumeration of all 13 files in `api/schema/fixtures/*.json` and strictly parses all 13 (matching Go `internal/api/contract_test.go:79-274` with `DisallowUnknownFields()`).<br>- `web/dist/index.html` has 0 inline `<script>`, 0 `<style>`, and 0 external CDN/font URLs. URL scan of `web/dist/` shows only XML/SVG namespaces (`www.w3.org`), React minified error doc string (`react.dev/errors/`), and the Settings placeholder string (`https://s3.us-east-1.amazonaws.com`).<br>- `diff -rq web/dist internal/webui/dist` returned 0 differences. |

---

## 3. P0/P1 Backend, API & Security Audit

| Check ID | Verification Scope | Result | Direct Code Evidence |
|---|---|---|---|
| **BE-01** | `TrustVerified` spoofing impossible, child `rlimit` wired, 9 Python 3 plugins + `catalog.json` | **PASS** | - `internal/plugins/host.go:443-485`: `TrustVerified` requests are capped at `TrustReviewedLocal` (with completed author review checklist) or `TrustUnverified` (with explicit override + unverified bounds), plus defense-in-depth fail-closed block at `host.go:481-484`. Covered by `TestTrustVerifiedSpoofingPrevented` (`guard_test.go:573`).<br>- `internal/osx/process_unix.go:45-115`: `BuildPluginRlimitCommand` applies `RLIMIT_NOFILE`, `RLIMIT_FSIZE` (empirically verified on macOS: `/bin/sh -c 'ulimit -f 1024; ...'` sets `1048576` B = 1024-byte blocks), and `RLIMIT_CPU` strictly inside child before `exec "$@"` without mutating parent limits; wired in `internal/plugins/host.go:1100-1109` via `osx.BuildPluginExecCommand`.<br>- All 9 reference plugins exist under `examples/plugins/` (`formatter-python`, `grader-python`, `guidepack-python`, `lens-python`, `linter-python`, `redactor-python`, `reviewer-python`, `snippet-python`, `storage-python`), syntax-valid under Python 3, and listed in `examples/plugins/catalog.json` (identical to `cmd/zoorompt/default_catalog.json`). |
| **BE-02** | Strict CSP without `'unsafe-inline'`, `style-src 'self' 'nonce-...'`, `form-action 'none'`, `<meta name="csp-nonce">` | **PASS** | - `internal/api/middleware.go:79-90`: emits `default-src 'self'; script-src 'self'; style-src 'self' 'nonce-<base64>'; img-src 'self' data:; font-src 'self'; connect-src 'self' ws://127.0.0.1:<port>; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'`. `grep 'unsafe-inline' internal/api/` confirms 0 occurrences in production code.<br>- `internal/api/server.go:778-815`: `handleStaticSPA` calls `injectCSPNonceMeta` to embed `<meta name="csp-nonce" content="<per-request-128bit-base64>" />` matching the header nonce on every request (`TestStrictCSPPerRequestNonceAndMetaInjection` & `TestRT03_RawArtifactSandboxCSPAndStaticSPA`). |
| **BE-03** | Zero raw untagged PascalCase `internal/store` structs returned by HTTP handlers | **PASS** | Audited every `writeJSON` call in `internal/api/handlers_{system,projects,experiments,extensions}.go`. All `store.*` records are explicitly converted to camelCase DTOs via `internal/api/dto.go` helpers (`toGuideEntryDTO`, `toGuideSetDTO`, `toReviewFindingDTOFromStore`, `toClaimEventDTO`, `toClaimDTOFromWithStatus`, `toRuleEvidenceRecordDTO`, `toExperimentCaseDTOs`, `toExperimentEventDTOs`, `toRunSummaryDTOs`, `toGraderResultDTOs`, `toBehaviourEventDTOs`, `toEnvironmentDTO`, `toReleaseRecordDTO`, `toDeploymentSmokeTestDTO`). All external structs serialized directly (`backup.*`, `publish.*`, `diff.StructuralDiagnostic`, `analyse.LensDefinition`, `analyse.RuleEvidenceSummary`) have explicit camelCase `json:"..."` tags. |
| **BE-04** | `migrations/postgres/003_rls_policies.sql` strictly `FOR SELECT` & `FOR INSERT` across all 39 RLS tables; 40/39/40 parity intact | **PASS** | - `migrations/postgres/003_rls_policies.sql:1-27` loops over all 39 synced tables (excluding `audit`) creating only `zoorompt_owner_select` (`FOR SELECT TO CURRENT_USER USING (true)`) and `zoorompt_owner_insert` (`FOR INSERT TO CURRENT_USER WITH CHECK (true)`). Zero `FOR UPDATE`, `FOR DELETE`, or `FOR ALL`.<br>- `migrations/sqlite/003_rls_policies.sql` maintains 1:1 numbered migration parity.<br>- `internal/store/migrations_parity_test.go` passes under `-race`, verifying 40 tables, 39 Postgres RLS tables, 40 `BEFORE UPDATE` abort triggers, and 39 append-only policy pairs. |
| **BE-05** | `cmd/zoorompt/runtime.go` full DI wiring | **PASS** | Verified directly in `cmd/zoorompt/runtime.go`:<br>- `tutorial.NewExecGitCloner()` (`runtime.go:258`)<br>- `resolveCatalogPath` with `//go:embed default_catalog.json` fallback seeded `0600` (`runtime.go:35-36, 118-144, 194`)<br>- Dynamic `RemoteBackupActive` from `backup_config.json` + `osx.IsRemoteOrSyncedPath` (`runtime.go:162-172, 200-201`; also dynamically re-evaluated in `internal/api/server.go:577-583`)<br>- Background `backup.Scheduler` lifecycle (`StartBackupScheduler` / `StopBackupScheduler`, `runtime.go:315-427`) with `BroadcastScheduledEvent: true` and WS `backup.progress`<br>- Dynamic `directModelRouter` querying Ollama `/api/tags` via `ListLocalModels` (`runtime.go:520-690`, 30s TTL cache, 1.5s timeout)<br>- WS sinks auto-wired in `api.NewServer` (`internal/api/server.go:180-198`): `gate.AlertSink` -> `security.alert`, `pluginHost.SetProgressSink` -> `plugin.progress`, `pluginHost.SetSecurityAlertSink` -> `security.alert`. |
| **BE-06** | `backup import-key` zero argv secrets (`N-08`), `BackupSummary.RecoveryCode` `json:"-"`, `recoveryCodeOnce` gated on `CreatedNewKey` | **PASS** | - `cmd/zoorompt/cli_extended.go:75-103, 395-439`: `runBackupImportKey` reads recovery code strictly from stdin or `--code-file` and rejects any positional CLI argument (`if fs.NArg() > 0` -> exit 2). Same argv guard enforced in `backup verify` (`L284`) and `backup restore` (`L346`).<br>- `internal/backup/backup.go:92`: `RecoveryCode string json:"-"`.<br>- `internal/api/handlers_extensions.go:1812-1820` & `cmd/zoorompt/cli_extended.go:244-254`: `recoveryCodeOnce` is set ONLY when `summary.CreatedNewKey && summary.RecoveryCode != ""`. |
| **BE-07** | Zero SQL `UPDATE ` statements (`N-04`) & zero forbidden files/secrets (`N-07`/`N-08`) | **PASS** | - Case-sensitive and case-insensitive `UPDATE ... SET` scans across `internal/`, `cmd/`, and `migrations/` (excluding `*_test.go`, trigger definitions, and comments): **0 matches**.<br>- Repo hygiene scan for `*.db`, `*.sqlite*`, `blobs/`, `runs/`, `.env`, `*.age`, `session.json`, and secret key regexes (`sk-ant-*`, `sk-*`, `ghp_*`, `AGE-SECRET-KEY-1*`, `AKIA*`): **0 matches**. |

---

## 4. Verification Command Evidence

All commands executed read-only on macOS (`arm64`) against the current branch working tree:

| Command | Exit | Key Output / Evidence |
|---|---:|---|
| `go vet ./...` | `0` | Clean (no warnings/errors) |
| `CGO_ENABLED=0 go build -o /tmp/zoorompt-qa-check ./cmd/zoorompt && go version -m /tmp/zoorompt-qa-check \| grep CGO_ENABLED=0 && otool -L /tmp/zoorompt-qa-check && rm -f /tmp/zoorompt-qa-check` | `0` | `build CGO_ENABLED=0`; linked strictly to macOS system libraries (`libSystem.B.dylib`, `libresolv.9.dylib`, `CoreFoundation`, `Security`); `/tmp/zoorompt-qa-check` removed (`TMP CLEAN`) |
| `go test -race ./...` *(14 sandbox packages + 5 loopback-TCP packages verified with host loopback enabled)* | `0` | **19/19 Go packages PASS with `-race`**: `cmd/zoorompt` (20.97s), `internal/analyse` (14.32s), `internal/api` (27.32s), `internal/backup` (30.12s), `internal/capture` (4.49s), `internal/diff` (8.12s), `internal/egress` (3.14s), `internal/engine` (14.50s), `internal/grade` (6.59s), `internal/osx` (4.56s), `internal/plugins` (19.98s), `internal/publish` (16.55s), `internal/review` (6.07s), `internal/runners` (12.35s), `internal/secrets` (1.23s), `internal/store` (3.89s), `internal/sync` (22.77s), `internal/trace` (2.55s), `internal/tutorial` (16.08s) |
| `cd web && npm run typecheck && npm test && diff -rq dist ../internal/webui/dist` | `0` | `tsc --noEmit` clean; Vitest `2 passed (2)` files, `40 passed (40)` tests (`schemas.test.ts` 25/25, `reducers.test.ts` 15/15); `diff -rq` 0 diffs |

---

## 5. Non-Blocking Findings (MINOR — Follow-Up Polish Only)

No **BLOCKER** or **MAJOR** issues were found. Two minor polish items were observed during independent line-by-line review:

1. **[MINOR-01] `WorkshopStepDTO` omits `Hints` in `GET /api/tutorials` serialization**
   - **Location**: `internal/api/dto.go:788-799`, `internal/api/handlers_extensions.go:1672-1683` vs `internal/tutorial/workshop.go:93`, `web/src/api/schemas.ts:1291`, `web/src/views/TutorialsView.tsx:249,405-425`
   - **Detail**: `StepConfig.Hints` is parsed on the backend and `TutorialsView.tsx` has progressive hint disclosure UI wired to `currentStep?.hints`, with `hints` marked optional in `WorkshopStepDTOSchema`. Adding `Hints []string` (`json:"hints,omitempty"`) to `WorkshopStepDTO` and populating it in `workshopToDTO` will expose imported workshop hints in the UI.
   - **Impact**: Non-breaking; zero contract failure or security impact.

2. **[MINOR-02] Explicit camelCase JSON tags on `store.ReleaseCitations` & TS `reviewIds` alignment**
   - **Location**: `internal/store/dataclass_derive.go:336-342` vs `internal/api/handlers_extensions.go:1292`, `web/src/api/client.ts:1335-1339`
   - **Detail**: `POST /api/publish/github` decodes `citations` into `store.ReleaseCitations` (`ExperimentIDs`, `ClaimIDs`, `CaseIDs`, `ScenarioIDs`, `RunIDs`), which works at runtime via Go `encoding/json` case-insensitive matching (`PublishView.tsx:157` sends `experimentIds`). Adding explicit camelCase `json:"..."` tags on `ReleaseCitations` (or a dedicated request struct) and aligning `client.ts` (`caseIds`/`scenarioIds`/`runIds` instead of unused `reviewIds`) will improve strict schema hygiene.
   - **Impact**: Non-breaking; `PublishView.tsx` currently sends valid `experimentIds` only.

---

## 6. Final Sign-Off

**VERDICT: GO**

All P0 & P1 security invariants (`D-06`, `D-07`, `D-09`, `D-10a`–`D-10f`, `D-11`–`D-21`, `N-01`–`N-12`), frontend live-wiring criteria, API contract golden fixtures, Postgres append-only RLS policies, and pure-Go `CGO_ENABLED=0` build/race tests are verified passing. Branch `feat/e2e-wiring-and-hardening` is cleared to commit and open PR.
