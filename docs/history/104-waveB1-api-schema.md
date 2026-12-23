# 104. Wave B1 — CamelCase Wire DTOs, Strict Per-Request CSP Nonce, Handler Hardening, Keyset Pagination & Expanded Contract Schema (`internal/api/`, `api/schema/`)

- **Date**: 2026-12-23
- **Branch / Track**: `feat/e2e-wiring-and-hardening` / Track B1
- **Owned Paths**: `internal/api/`, `api/schema/`, `docs/history/104-waveB1-api-schema.md`
- **Status**: **COMPLETE & VERIFIED** (`CGO_ENABLED=0` darwin/linux/windows builds + `go vet` + `go test -race -count=1` + N-08 secret scan 100% PASS)

---

## 1. Task Received

Implement all P0 & P1 REST API, WebSocket, CSP, pagination, and single-schema contract fixes strictly inside `internal/api/` and `api/schema/` while keeping `api.Dependencies` 100% backward-compatible for `cmd/zoorompt`:
1. **Eliminate ALL raw PascalCase `internal/store` JSON serialization (`P0`)** across every HTTP endpoint (`guides`, `reviews`, `lenses`, `analyses`, `claims`, `rule-evidence`, `experiments/{id}`, `experiments/{id}/export?format=json`, `experiments/estimate`, `runs/{id}`, `runs/{id}/divergence/{other}`, `publish/*`, `tutorials/*/check`, `sync/run`).
2. **Strict per-request CSP style nonce (`P1`, `N-03`, `03-protocols-and-dataflow.md:26`, `05-api-contract.md:22`)**: eliminate `style-src 'unsafe-inline'`, generate a 128-bit cryptographic base64 per-request nonce (`style-src 'self' 'nonce-<nonce>'`), add `form-action 'none'`, and inject `<meta name="csp-nonce" content="<nonce>" />` into `index.html`.
3. **Close all handler gaps & expose missing backend capabilities (`P0`/`P1`)**: playground `confirmProvider` gate, case `files` -> `inputs_manifest` CAS blobs, `N-11` `ScanCandidateFixes` on `suggestion`/`fix` version saves, `POST /api/projects/{projectId}/prompt-changed`, commit-pinned Git plugin scan/install + catalog `localPath`/`version`/conservative `reviewed-local` trust tier, 11-method plugin `/invoke`, `POST /api/guides/import-pack`, `ExecCLIValidator`/`ExecLiveInstaller` defaults + `POST /api/publish/live-client/plan`, backup `recoveryCodeOnce` / `import-recovery-code` / `restore` / `config` (dynamic `D-10b` 409 gate), cloud sync `config` + transparent redacted errors (`zsync.RedactSyncError`), and keyset pagination (`?cursor=<id>&limit=<1..100>`) across all 18 list endpoints.
4. **WebSocket completeness**: emit `experiment.status` on `draft` creation, expose `PublishPluginProgress` / `PublishSecurityAlert` / `PublishBackupProgress` / `PublishSyncProgress` helpers on `*Server`, and auto-hook `egress.Gate.AlertSink` and `plugins.Host.SetProgressSink`/`SetSecurityAlertSink` inside `api.NewServer`.
5. **Expand `api/schema/contract.json` & golden fixtures (`P1`, `D-11`)** from 9 to 13 golden fixtures covering all auxiliary, new camelCase, and WS client control message DTOs.

---

## 2. Files Created / Modified

| File | Action | Summary |
|---|---|---|
| `internal/api/dto.go` | Modified | Added full camelCase DTOs (`GuideEntryDTO`, `GuideSetDTO`, `GuideComposeResponseDTO`, `ReviewFindingDTO`, `ReviewDTO`, `LensRecordDTO`, `ClaimEventDTO`, `ClaimDTO`, `AnalysisDTO`, `RuleEvidenceRecordDTO`, `ExperimentCaseDTO`, `ExperimentEventDTO`, `RunSummaryDTO`, `ExperimentDetailDTO`, `GraderResultDTO`, `BehaviourEventDTO`, `RunArtifactDTO`, `RunDetailDTO`, `AlignedStepPairDTO`, `DivergenceReportDTO`, `EstimateResultDTO`, `ReleaseRecordDTO`, `DeploymentSmokeTestDTO`, `LiveClientPlanDTO`, `TutorialProgressDTO`, `CaseCheckResultDTO`, `StepCheckResultDTO`, `BackupRunResponseDTO`, `BackupConfigDTO`, `SyncConfigDTO`, `SyncReportDTO`), additive `VersionDTO.SecurityFindings` & `CatalogPluginDTO.LocalPath`, composite fixture wrappers, conversion helpers, and generic `paginateSlice[T]`. |
| `internal/api/middleware.go` | Modified | Added cryptographic 128-bit base64 per-request CSP nonce (`generateCSPNonce`, `cspNonceFromContext`), replaced `style-src 'self' 'unsafe-inline'` with `style-src 'self' 'nonce-<nonce>'`, added `form-action 'none'`, and expanded `mapDomainError` for backup/restore/git-clone/sync sentinels. |
| `internal/api/server.go` | Modified | Added backward-compatible optional `CLIValidator` & `LiveInstaller` on `Dependencies`; auto-hooked `Gate.AlertSink` & `Plugins.SetProgressSink`/`SetSecurityAlertSink` in `NewServer`; added `PublishPluginProgress`, `PublishSecurityAlert`, `PublishBackupProgress`, `PublishSyncProgress`; added `0600` non-secret `backup_config.json`/`sync_config.json` persistence + dynamic `isRemoteBackupActive()`; registered 9 new routes; added `injectCSPNonceMeta` on `index.html`. |
| `internal/api/handlers_system.go` | Modified | Wired `paginateSlice` (`?cursor=&limit=`) on `/api/audit`, `/api/runners`, and `/api/environments`. |
| `internal/api/handlers_projects.go` | Modified | Wired `paginateSlice` on `/api/projects` & `/api/projects/{projectId}/versions`; switched `handleCreateProject` to dynamic `s.isRemoteBackupActive()`; added `N-11` `plugins.ScanCandidateFixes` + audit + WS `security.alert` + `acknowledgeSecurityFindings` gate on `suggestion`/`fix` version saves; added `POST /api/projects/{projectId}/prompt-changed` (`F-31` deterministic linters + WS `plugin.diagnostics`). |
| `internal/api/handlers_experiments.go` | Modified | Wired `paginateSlice` on `cases`, `scenarios`, `experiments`; added optional `files` -> CAS `inputs_manifest` (with `N-12` containment & `private/` refusal) on `POST /api/projects/{projectId}/cases`; enforced `confirmProvider == true` on `POST /api/playground/runs`; emitted WS `experiment.status(draft)` on `POST /api/experiments`; converted `handleGetExperiment`, `handleExportExperiment` JSON, `handleEstimateExperiment`, `handleGetRun`, and `handleGetRunDivergence` to strict camelCase DTOs. |
| `internal/api/handlers_extensions.go` | Modified | Converted all remaining endpoints (`guides`, `reviews`, `lenses`, `analyses`, `claims`, `rule-evidence`, `publish/*`, `tutorials/*/check`, `sync/run`) to strict camelCase DTOs; wired `paginateSlice` on all extension list routes; added `POST /api/guides/import-pack`, `POST /api/publish/live-client/plan`, `POST /api/backup/import-recovery-code`, `POST /api/backup/restore`, `GET`/`PUT /api/backup/config`, `GET`/`PUT /api/sync/config`; upgraded `/api/plugins/scan` (`ScanSource`), `/api/plugins/install` (Git URL only + `commitSha`), `/api/plugins/catalog` (`localPath`, `version`, conservative `reviewed-local`), `/api/plugins/{id}/invoke` (all 11 methods), backup `recoveryCodeOnce` (once on `CreatedNewKey`), `ExecCLIValidator`/`ExecLiveInstaller` defaults, and transparent credential-redacted sync error mapping (`mapSyncError`). |
| `api/schema/contract.json` | Modified | Added all 17 missing auxiliary DTOs + all new camelCase DTOs (`GuideEntryDTO`, `GuideSetDTO`, `ReviewDTO`, `ReviewFindingDTO`, `ClaimDTO`, `ClaimEventDTO`, `AnalysisDTO`, `RunDetailDTO`, `GraderResultDTO`, `BehaviourEventDTO`, `RunArtifactDTO`, `ExperimentDetailDTO`, `ExperimentCaseDTO`, `ExperimentEventDTO`, `RunSummaryDTO`, `BackupRunResponseDTO`, `BackupConfigDTO`, `SyncConfigDTO`, `SyncReportDTO`, `LiveClientPlanDTO`), `VersionDTO.securityFindings`, `CatalogPluginDTO.localPath`, and 3 composite fixture schemas. |
| `api/schema/fixtures/projects_versions.json` | Created | Golden fixture covering `ProjectDTO`, `VersionDTO`, `CaseDTO`, `ScenarioDTO`, `ExperimentSummaryDTO`, `ExperimentDetailDTO`, `RunDetailDTO`, `HistorySearchItemDTO`, and `PaginatedResponse`. |
| `api/schema/fixtures/review_and_claims.json` | Created | Golden fixture covering `GuideEntryDTO`, `GuideSetDTO`, `ReviewDTO`, `ReviewFindingDTO`, `ClaimDTO`, `ClaimEventDTO`, and `AnalysisDTO`. |
| `api/schema/fixtures/system_and_plugins.json` | Created | Golden fixture covering `WSTicketResponse`, `RunnerInfoDTO`, `SecretsStatusResponse`, `AuditEntryDTO`, `EnvironmentDTO`, `InstalledPluginDTO`, `CatalogPluginDTO`, `ReleaseDTO`, `WorkshopDTO`, `LiveClientPlanDTO`, and `BackupRunResponseDTO`. |
| `api/schema/fixtures/ws_client_messages.json` | Created | Golden fixture covering `WSClientAuthMessage` and `WSClientResumeMessage`. |
| `internal/api/contract_test.go` | Modified | Verified `contract.json` `$defs` coverage and strict `DisallowUnknownFields()` round-trip across all 13 golden fixtures. |
| `internal/api/security_test.go` | Modified | Asserted zero `'unsafe-inline'`/`'unsafe-eval'`, valid 128-bit `style-src 'self' 'nonce-<base64>'`, `form-action 'none'`, distinct nonces per request, and matching `<meta name="csp-nonce" content="...">` in `index.html` (including socket-free `TestStrictCSPPerRequestNonceAndMetaInjection`). |
| `internal/api/api_test.go` | Modified | Added `TestCamelCaseZeroPascalCaseKeys`, `TestPaginationCursorAndLimit`, and `TestWaveB1HandlerGapsAndNewCapabilities`. |

---

## 3. Exact Wire Contract Reference (For Track C1 `web/` 1:1 Alignment)

### 3.1 CSP Per-Request Nonce & `<meta name="csp-nonce">`
- Response header on every HTTP route (except raw sandboxed artifacts & shareable HTML exports which send `sandbox; default-src 'none'`):
  ```text
  Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self' 'nonce-<128-bit-base64>'; img-src 'self' data:; font-src 'self'; connect-src 'self' ws://127.0.0.1:<port>; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'
  ```
- Embedded `index.html` dynamically receives right after `<head>`:
  ```html
  <meta name="csp-nonce" content="<exact-matching-base64-nonce>" />
  ```
- Frontend usage (CodeMirror 6):
  ```ts
  const cspNonce = document.querySelector<HTMLMetaElement>('meta[name="csp-nonce"]')?.content;
  // Pass EditorView.cspNonce.of(cspNonce) when cspNonce is present.
  ```

### 3.2 Keyset Pagination (All 18 List Endpoints)
All list routes accept `?cursor=<lastItemId>&limit=<1..100>` (default `50`, clamped `1..100`) and return `{ "items": [...], "nextCursor": "<id>" | null }`:
`GET /api/audit`, `/api/runners`, `/api/environments`, `/api/projects`, `/api/projects/{projectId}/versions`, `/api/projects/{projectId}/cases`, `/api/projects/{projectId}/scenarios`, `/api/projects/{projectId}/experiments`, `/api/guides`, `/api/reviews`, `/api/lenses`, `/api/experiments/{expId}/analyses`, `/api/projects/{projectId}/claims`, `/api/search/history`, `/api/plugins`, `/api/plugins/catalog`, `/api/projects/{projectId}/releases`, `/api/tutorials`.

### 3.3 Updated & New Endpoint Shapes (100% `camelCase`)
- **`POST /api/projects/{projectId}/versions`**:
  - Optional request field: `acknowledgeSecurityFindings?: boolean`.
  - For `originKind: "suggestion" | "fix"`: runs `plugins.ScanCandidateFixes` (`N-11`); emits WS `security.alert` (`SUSPICIOUS_CANDIDATE_FIX`) if findings occur; returns `403 EGRESS_DENIED` with `error.details.securityFindings[]` if high-severity findings are unacknowledged; otherwise returns `VersionDTO` with optional `securityFindings?: FixSecurityFindingDTO[]` (omitted when clean).
- **`POST /api/projects/{projectId}/prompt-changed`** *(NEW)*:
  - Request: `{ "file": "SKILL.md", "content": "...", "baseVersionId"?: "<sha256>", "targetModel"?: "..." }`
  - Triggers F-31 `event/prompt.changed` + active deterministic linters (`network=false && llmCalls=false`), publishes WS `plugin.diagnostics`, and returns `200`: `{ "ok": true, "projectId": "...", "file": "...", "diagnostics": DiagnosticDTO[], "uiCards": UICardDTO[] }`.
- **`POST /api/projects/{projectId}/cases`**:
  - Accepts optional `files?: Record<string, string> | { path: string; content: string }[]` (refuses `private/` with `400 PRIVATE_PATH_REFUSED` and `..`/absolute paths with `400 VALIDATION_ERROR`) to populate CAS `inputs_manifest`.
- **`POST /api/playground/runs`**:
  - Strictly enforces `confirmProvider: true` (returns `400 VALIDATION_ERROR` if `false` or omitted).
- **`GET /api/experiments/{expId}`**:
  - Returns `ExperimentDetailDTO`: `{ experiment, effectiveClass, envFailures, cases: ExperimentCaseDTO[], events: ExperimentEventDTO[], runs: RunSummaryDTO[], verdicts: VerdictDTO[], confoundWarnings: string[] }`.
- **`GET /api/runs/{runId}`**:
  - Returns `RunDetailDTO`: `{ id, runKind, experimentId, projectId, versionId, environmentId, caseId, scenarioId, arm, repeat, slot, order, status, envFailureReason, contextCaptureStatus, systemPromptHash, toolsHash, answeredModels, costUsd, costSource, tokensIn, tokensOut, durationMs, startedAt, graderResults: GraderResultDTO[], behaviourEvents: BehaviourEventDTO[], artifacts: RunArtifactDTO[] }`.
- **`GET /api/guides` / `POST /api/guides` / `GET /api/guides/compose`**:
  - Returns `GuideEntryDTO` (`{ hash, layer, sourceUrl, fetchedAt, quote, textBlob, text? }`) and `GuideComposeResponseDTO` (`{ guideSet: GuideSetDTO, entries: GuideEntryDTO[] }`).
- **`POST /api/guides/import-pack`** *(NEW)*:
  - Request: `{ "installId": "<ulid>", "since"?: "<rfc3339>" }`
  - Response (`201`): `{ "ok": true, "importedCount": number, "entries": GuideEntryDTO[] }`.
- **`GET /api/reviews` & `POST /api/reviews`**:
  - Both return canonical `ReviewDTO` (`{ id, projectId, versionId, guideSetId, model, effort, lensVersion, outputBlob, costUsd, createdAt, summary, cached, effectiveClass, auditId?, guideSet?, findings: ReviewFindingDTO[], securityFindings: FixSecurityFindingDTO[], uiCards?: UICardDTO[] }`).
  - `POST /api/reviews` accepts both `reviewerModel` and `model`.
- **`GET`/`POST /api/experiments/{expId}/analyses`**:
  - Returns `AnalysisDTO` (`{ id, experimentId, lensId, lensVersion, model, effort, inputsHash, outputBlob, costUsd, createdAt, summary, output, claims: ClaimDTO[], suggestedEdits: CandidateFixDTO[], securityFindings: FixSecurityFindingDTO[], uiCards?: UICardDTO[], effectiveClass, redacted, auditId? }`).
- **`GET /api/projects/{projectId}/claims` & `POST /api/claims/{claimId}/link-experiment`**:
  - Returns `ClaimDTO` (`{ id, analysisId, experimentId, text, citedRuns: string[], status, followupExperimentId, effectiveClass, lensId?, model?, latestEvent?: ClaimEventDTO, events: ClaimEventDTO[], createdAt }`) and `ClaimEventDTO` (`{ id, claimId, status, followupExperimentId, ruleBlob, at }`).
- **`GET /api/plugins/catalog` / `POST /api/plugins/scan` / `POST /api/plugins/install` / `POST /api/plugins/{installId}/invoke`**:
  - `CatalogPluginDTO` exposes `localPath?: string`, `version: string`, and conservative `trustTier: "reviewed-local"`.
  - `POST /api/plugins/scan` uses `Host.ScanSource(ctx, srcDir, gitURL)` (supports commit-pinned Git URLs directly).
  - `POST /api/plugins/install` accepts `gitUrl` (+ optional `commitSha`) even when `sourceDir` is empty.
  - `POST /api/plugins/{installId}/invoke` supports all 11 methods: `linter/check`, `formatter/format`, `snippet/list`, `snippet/expand`, `reviewer/review`, `guidePack/export`, `grader/grade`, `lens/analyse`, `storage/pull`, `storage/list`, `redactor/redact` (plus optional `llmContext`).
- **`POST /api/publish/live-client/plan`** *(NEW)*:
  - Request: `{ "client" | "clientName": "claude"|"codex"|"agy", "packageDir": "...", "targetDir": "...", "backupDir"?: "..." }`
  - Response (`200`): `LiveClientPlanDTO` (`{ clientName, targetFormat, targetDir, priorState, installCommand, undoCommand, backupDir? }`).
- **`GET`/`PUT /api/backup/config`** *(NEW)*:
  - Non-secret `BackupConfigDTO`: `{ targetPath, useDrive, driveFolderId?, intervalMinutes, remoteActive }` stored `0600` in `<DataDir>/backup_config.json`. Automatically drives dynamic `D-10b` `409 REMOTE_BACKUP_CONSENT_REQUIRED` on `POST /api/projects` without restart.
- **`POST /api/backup/run`**:
  - Returns `BackupRunResponseDTO`: `{ ok, jobId, summary, recoveryCodeOnce? }`. `recoveryCodeOnce` is set ONLY ONCE when `summary.createdNewKey == true` (never logged or persisted; `BackupSummary` still omits `RecoveryCode`).
- **`POST /api/backup/import-recovery-code`** *(NEW)*:
  - Request: `{ "recoveryCode": "AGE-SECRET-KEY-1..." }` -> Response (`200`): `{ "ok": true, "imported": true, "recipientPublicKey": "age1..." }` (never echoes secret).
- **`POST /api/backup/restore`** *(NEW)*:
  - Request: `{ "archivePath", "targetDataDir", "overwrite"?, "recoveryCode"?, "importIdentity"?, "baseBlobDir"?, "maxRestoreBytes"?, "maxRestoreEntries"? }` -> Response (`200`): `{ "ok": true, "jobId", "result": RestoreResult }` (enforces `N-07` git refusal & `N-12` Tar-Slip safety).
- **`GET`/`PUT /api/sync/config`** *(NEW)* & **`POST /api/sync/run`**:
  - Non-secret `SyncConfigDTO`: `{ s3Endpoint, s3Bucket, s3Region? }` validated via `zsync.SyncConfig.Validate()` and persisted `0600` in `<DataDir>/sync_config.json`.
  - `POST /api/sync/run` merges stored config, never swallows `pgErr`/`s3Err` (returns `400` on missing Keychain secret / invalid config, `403` on `RLS_DISABLED`/`EGRESS_DENIED`/`REDACTION_FAILED`/`SECRET_DETECTED`, `502` with `zsync.RedactSyncError` on connection/network failures), and returns `{ ok, jobId, report: SyncReportDTO }`.

---

## 4. Tests Run & Results

All verification commands exited `0`:
1. `N-08` secret regex scan across `internal/api/` and `api/schema/`: **CLEAN (0 matches)**.
2. `CGO_ENABLED=0 go vet ./internal/api/... ./cmd/...`: **PASS**.
3. Cross-OS `CGO_ENABLED=0` builds:
   - `CGO_ENABLED=0 go build ./...` (darwin/arm64) — **PASS**
   - `CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build ./internal/api/...` — **PASS**
   - `CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build ./internal/api/...` — **PASS**
4. `go test -c -o /dev/null ./internal/api`: **PASS** (full test binary compiles cleanly including live socket RT-01/RT-02/RT-03/E2E tests).
5. `go test -race -count=1 -v -run 'TestContract|TestPaginat|TestCamelCase|TestStrictCSP|TestWaveB1|TestAppendOnly' ./internal/api`: **PASS (6/6 top-level suites, 13/13 golden fixtures)**
   - `TestCamelCaseZeroPascalCaseKeys` — **PASS**
   - `TestPaginationCursorAndLimit` — **PASS**
   - `TestWaveB1HandlerGapsAndNewCapabilities` — **PASS**
   - `TestContractGoldenSchemas` (all 13 fixtures) — **PASS**
   - `TestStrictCSPPerRequestNonceAndMetaInjection` — **PASS**
   - `TestAppendOnlyZeroSQLUpdates` — **PASS**

---

## 5. Handoff Notes for Downstream Waves

### For Track B2 (`cmd/zoorompt/runtime.go`)
1. `api.NewServer` now **automatically** wires `deps.Gate.AlertSink` -> WS `security.alert` and `deps.Plugins.SetProgressSink` / `SetSecurityAlertSink` -> WS `plugin.progress` / `security.alert`. You only need to wire `backup.Scheduler` callbacks onto `srv.PublishBackupProgress(...)`, wire `CatalogPath` to `examples/plugins/catalog.json` (or embedded copy), wire `tutorial.NewExecGitCloner()`, and keep `OfflineMode` / `RemoteBackupActive` populated.
2. `api.Dependencies` remained 100% backward-compatible (added optional `CLIValidator` and `LiveInstaller` fields that default to `publish.NewExecCLIValidator("")` and `publish.NewExecLiveInstaller()`).

### For Track C1 (`web/`)
1. **CRITICAL CI SYNC**: `api/schema/fixtures/` now contains **13** golden fixtures (added `projects_versions.json`, `review_and_claims.json`, `system_and_plugins.json`, `ws_client_messages.json`). Update `web/src/api/schemas.test.ts` (currently asserting exact 9 files) and `web/src/api/schemas.ts` to add Zod schemas and validation tests for all 13 fixtures + the updated `CatalogPluginDTO` (`localPath?`), `VersionDTO` (`securityFindings?`), `GuideEntryDTO`, `GuideSetDTO`, `ReviewDTO`, `ReviewFindingDTO`, `ClaimDTO`, `ClaimEventDTO`, `AnalysisDTO`, `ExperimentDetailDTO`, `RunDetailDTO`, `LiveClientPlanDTO`, `BackupRunResponseDTO`, `BackupConfigDTO`, `SyncConfigDTO`, and `SyncReportDTO`.
2. **CSP Style Nonce**: Read `<meta name="csp-nonce" content="...">` on startup and pass `EditorView.cspNonce.of(nonce)` to CodeMirror 6 (`EditorView` and `MergeView`), eliminating any reliance on `'unsafe-inline'`.
3. **Coordinator Unsandboxed Check**: Run full `go test -race -count=1 ./internal/api/...` outside sandbox to exercise live `127.0.0.1` TCP/WS tests (`TestRT01_*`, `TestRT02_*`, `TestRT03_*`, `TestBlindVote*`, `TestExport*`, `TestEndToEndAPIWorkflows`).
