# 014. Wave 1.1 Track 1E — Single Wire Schema Contract & Golden Fixtures (`api/schema/`)

- **Wave / Track**: Wave 1.1 / Track 1E (`api/schema/`)
- **Date**: 2026-12-22
- **Governing Specs**: `docs/specs/05-api-contract.md`, `docs/specs/04-plugin-api.md`, `docs/architecture/03-protocols-and-dataflow.md` (§2), `docs/architecture/05-lld-extensions-and-infra.md` (§5), `docs/architecture/06-lld-frontend-and-verification.md` (§1), `docs/decision/ADR-002`, `docs/decision/ADR-003`

---

## 1. Task Received

Create the single canonical JSON Schema 2020-12 wire contract (`api/schema/contract.json`) and 9 synthetic anonymized golden JSON fixtures (`api/schema/fixtures/*.json`, `N-07`/`N-08` compliant) defining exact camelCase REST & WebSocket DTOs shared between Go (`internal/api`) and TypeScript Zod (`web/src/api/schemas.ts`), with strict `additionalProperties: false` unknown-field rejection (especially zero arm/version/label leakage on `BlindPairDTO` per `F-13`) and a unified `{ type, seq, at, payload }` discriminated envelope across all 12 server-to-client WebSocket events.

---

## 2. Files Created

- `api/schema/contract.json` — JSON Schema 2020-12 (`$defs`: 118 definitions covering all 17 core DTOs, enums, sub-DTOs, request DTOs, and client/server WebSocket frames)
- `api/schema/fixtures/error_envelope.json` — Golden `ErrorEnvelope` (`EGRESS_DENIED`)
- `api/schema/fixtures/auth_exchange.json` — Golden `AuthExchangeResponse` (`D-18`, `INF-14`)
- `api/schema/fixtures/health.json` — Golden `HealthResponse` (`INF-12` `doctorChecks[]`, `INF-14` `capabilities`)
- `api/schema/fixtures/synced_diff_bundle.json` — Golden `SyncedDiffBundleDTO` (`F-02`, `F-14`, `F-40`, `F-47`; covers all 5 `ChangeUnitKind`s and 3 `ChangeUnitScope`s)
- `api/schema/fixtures/timeline_and_context.json` — Golden `TimelineAndContextFixture` (`{ timeline: RunTimelineDTO, context: RunContextLedgerDTO }`; covers all 6 `TraceStepKind`s and all 9 `ContextSegmentKind`s)
- `api/schema/fixtures/blind_pair.json` — Golden `BlindPairDTO` (`F-13`; zero `arm`/`versionId`/`label`/`shownFirst`/`runId`)
- `api/schema/fixtures/plugin_scan_report.json` — Golden `PluginScanReportDTO` (`F-49`, `D-17`)
- `api/schema/fixtures/rule_evidence.json` — Golden `RuleEvidenceSummaryDTO` (`F-34`, `Q-04`, `ADR-002`)
- `api/schema/fixtures/ws_events.json` — Golden `WSEventEnvelope[]` covering all 12 server-to-client WS event types and all 4 `UICardDTO` kinds
- `docs/history/014-wave1e-schema.md` — This handoff report

*(Strict file ownership observed: zero Go, web, migration, or spec files touched.)*

---

## 3. Key Types, Field Names & Enums Implemented (`api/schema/contract.json`)

### 3.1 Shared Primitives & Canonical Enums

| `$defs` Name | Type / Pattern / Enum Values |
|---|---|
| `DataClass` | `"shareable" \| "redacted" \| "local-only"` |
| `ULID` | `^[0-9A-HJKMNP-TV-Z]{26}$` (Crockford Base32; excludes `I, L, O, U`) |
| `SHA256Hex` | `^[0-9a-f]{64}$` (bare 64-lowercase-hex; `store.NormalizeBlobHash`) |
| `BlobHashOrEmpty` | `^([0-9a-f]{64})?$` |
| `RFC3339Timestamp` | `string` (`format: "date-time"`, UTC RFC 3339) |
| `ErrorCode` | `VALIDATION_ERROR`, `CRITERIA_REQUIRED`, `PRIVATE_PATH_REFUSED`, `UNPINNED_GIT_URL`, `RESERVED_CONTENT_TYPE`, `AUTH_REQUIRED`, `AUTH_CODE_INVALID`, `AUTH_TOKEN_INVALID`, `FORBIDDEN_HOST`, `FORBIDDEN_ORIGIN`, `FORBIDDEN_FETCH_SITE`, `EGRESS_DENIED`, `REDACTION_FAILED`, `PLUGIN_INTEGRITY_FAILED`, `SHAREABLE_ONLY_REQUIRED`, `RLS_DISABLED`, `SECRET_DETECTED`, `LOOPBACK_BYPASS_DENIED`, `CAPTURE_PROXY_FORBIDDEN`, `NOT_FOUND`, `CLASS_ELEVATION_CONFIRM_REQUIRED`, `REMOTE_BACKUP_CONSENT_REQUIRED`, `API_KEY_REQUIRED_FOR_CONTROLLED`, `COST_CAP_PAUSED`, `CONSENT_REQUIRED`, `RATE_LIMIT_EXCEEDED`, `INTERNAL_ERROR` |
| `CapabilitiesDTO` | `{ redactorInstalled, localModelsAvailable, keychainAvailable, offlineMode }` (all `bool`, required) |
| `DoctorCheckStatus` | `"pass" \| "warn" \| "fail"` |
| `VersionKind` | `"file" \| "skill" \| "plugin"` |
| `VersionOriginKind` | `"import" \| "edit" \| "suggestion" \| "fix" \| "tutorial"` |
| `VersionFloorSourceKind` | `"claim" \| "review" \| "suggestion" \| "analysis"` |
| `ChangeUnitKind` | `"add" \| "remove" \| "modify" \| "reorder" \| "format"` |
| `ChangeUnitScope` | `"word" \| "sentence" \| "structure"` |
| `ChangeUnitBlockKind` | `"frontmatter" \| "section" \| "heading" \| "list_item" \| "paragraph" \| "code_block" \| "table_row" \| "other"` |
| `ChangeUnitLang` | `"en" \| "ko" \| "mixed" \| "unknown"` |
| `DiffLineOp` | `"context" \| "add" \| "remove"` |
| `FileDiffStatus` | `"added" \| "removed" \| "modified" \| "unchanged"` |
| `TraceStepKind` (6) | `"context_loaded" \| "llm_decision" \| "skill_invoked" \| "tool_action" \| "observation" \| "final_answer"` |
| `RunStatus` (4) | `"passed" \| "failed" \| "env_failed" \| "cancelled"` |
| `ContextCaptureStatus` (3) | `"full" \| "partial" \| "unknown"` |
| `ContextSegmentKind` (9) | `"harness_system" \| "author_prompt" \| "skill_body" \| "tool_definitions" \| "harness_reminder" \| "user_input" \| "assistant_history" \| "tool_results" \| "excluded_private"` |
| `ContextSegmentRole` (4) | `"system" \| "user" \| "assistant" \| "tool"` |
| `VerdictResult` (5) | `"A wins" \| "B wins" \| "Tie" \| "Hold" \| "Tie, unstable"` |
| `ExperimentStatus` (6) | `"draft" \| "ready" \| "running" \| "paused_cost_cap" \| "completed" \| "cancelled"` |
| `PluginExtensionPoint` (10) | `"linter" \| "reviewer" \| "formatter" \| "snippet" \| "guidePack" \| "grader" \| "lens" \| "storage" \| "redactor" \| "tutorialPack"` *(core `runner` excluded)* |
| `PluginEventName` (7) | `"prompt.changed" \| "prompt.saved" \| "experiment.before" \| "run.completed" \| "experiment.completed" \| "analysis.completed" \| "backup.scheduled"` |
| `PluginScanVerdict` (3) | `"pass" \| "warn" \| "block"` |
| `PluginScanFindingSeverity` | `"block" \| "warn" \| "info"` |
| `UICardKind` (4) | `"callout" \| "metric-table" \| "key-value" \| "markdown-sanitized"` |
| `UICardSeverity` (4) | `"info" \| "warn" \| "error" \| "success"` |
| `RuleEvidenceLevel` (3) | `"guide-only" \| "one-experiment" \| "reproduced"` |
| `RuleEvidenceDirection` (3) | `"supports" \| "contradicts" \| "withdrawn"` |
| `BackupPhase` (7) | `"snapshot" \| "archive" \| "encrypt" \| "transfer" \| "verify" \| "completed" \| "failed"` |
| `SyncPhase` (8) | `"rls_check" \| "redact" \| "push_rows" \| "push_blobs" \| "pull_rows" \| "pull_blobs" \| "completed" \| "failed"` |

### 3.2 Exact Wire DTO Fields (All Objects Strictly `additionalProperties: false`)

1. **`ErrorEnvelope`**:
   - `error`: `{ code: ErrorCode, message: string, details?: Record<string, any>, requestId: ULID }`
2. **`AuthExchangeResponse`** *(request: `AuthExchangeRequestDTO { code }`)*:
   - `authenticated: bool`, `wsTicket: string`, `wsTicketExpiresAt: RFC3339`, `serverVersion: string`, `capabilities: CapabilitiesDTO`
3. **`HealthResponse`**:
   - `ok: bool`, `version: string`, `os: string`, `arch: string`, `capabilities: CapabilitiesDTO`, `doctorChecks: DoctorCheckDTO[]`
   - `DoctorCheckDTO`: `{ id, name, status, message, remediation? }`
4. **`ProjectDTO`**:
   - `id: ULID`, `name: string`, `dataClass: DataClass`, `createdAt: RFC3339`
5. **`VersionDTO`**:
   - `id: SHA256Hex`, `kind: VersionKind`, `manifestBlob: SHA256Hex`, `effectiveDataClass: DataClass`, `lineage: VersionLineageDTO[]`, `floors: VersionFloorDTO[]`, `files?: VersionFileDTO[]`, `createdAt: RFC3339`
   - `VersionLineageDTO`: `{ id, projectId, versionId, parentVersionId: SHA256Hex | null, label, originKind, originId, createdAt }`
   - `VersionFloorDTO`: `{ versionId, sourceKind, sourceId, dataClass, addedAt }`
   - `VersionFileDTO`: `{ path, mode, blobHash, sizeBytes, content? }`
6. **`ChangeUnitDTO`**:
   - `seq: int (>=1)`, `file: string`, `kind: ChangeUnitKind`, `scope: ChangeUnitScope`, `blockKind?: ChangeUnitBlockKind`, `lang?: ChangeUnitLang`, `changedWords?: int (>=0)`, `aRange: string`, `bRange: string`, `aText: string | null`, `bText: string | null`, `aTextHash: BlobHashOrEmpty`, `bTextHash: BlobHashOrEmpty`
7. **`SyncedDiffBundleDTO`**:
   - `aVersionId: SHA256Hex`, `bVersionId: SHA256Hex`, `experimentId?: ULID`, `caseId?: SHA256Hex`, `repeat?: int (>=0)`, `fileDiffs: FileDiffDTO[]`, `changeUnits: ChangeUnitDTO[]`, `replyDiff?: TextDiffDTO | null`, `writtenFileDiffs: FileDiffDTO[]`, `contextDeltas: ContextTurnDeltaDTO[]`, `firstDivergenceStep: int (>=0)`, `verdictDelta?: VerdictDeltaDTO | null`
   - `FileDiffDTO`: `{ path, status, aBlobHash, bBlobHash, aContent: string | null, bContent: string | null, hunks: DiffHunkDTO[] }`
   - `DiffHunkDTO`: `{ aStart, aLines, bStart, bLines, lines: { op, text }[] }`
   - `TextDiffDTO`: `{ aRunId, bRunId, aText, bText, hunks }`
   - `ContextTurnDeltaDTO`: `{ turnSeq, aTokensIn, bTokensIn, deltaTokensIn, aTokensCached, bTokensCached, deltaTokensCached, aTokensOut, bTokensOut, deltaTokensOut, systemPromptChanged, toolsChanged, segmentDeltas: ContextSegmentDeltaDTO[] }`
   - `ContextSegmentDeltaDTO`: `{ kind, aBytes, bBytes, deltaBytes, aEstTokens, bEstTokens, deltaEstTokens }`
   - `VerdictDeltaDTO`: `{ verdicts: VerdictDTO[], costDeltaUsd, durationDeltaMs, tokensInDelta, tokensOutDelta, confoundWarnings: string[] }`
   - `VerdictDTO`: `{ caseId, graderId, kA, nA, kB, nB, envFailures, result, fisherP, adoptionAllowed }`
8. **`TraceStepDTO`**:
   - `stepSeq: int (>=1)`, `turnSeq: int (>=1)`, `kind: TraceStepKind`, `title: string`, `summary: string`, `detailBlob: BlobHashOrEmpty`, `promptRef: string`, `durationMs: int (>=0)`, `tokens: int (>=0)`, `isError: bool`
9. **`RunTimelineDTO`**:
   - `runId: ULID`, `status: RunStatus`, `steps: TraceStepDTO[]`
10. **`ContextSegmentDTO`**:
    - `kind: ContextSegmentKind`, `sourcePath: string`, `cached?: bool`, `blockCount?: int`, `toolCount?: int`, `role?: ContextSegmentRole`, `skillName?: string`, `bytes: int (>=0)`, `estTokens: int (>=0)`
11. **`RunContextTurnDTO`**:
    - `runId: ULID`, `turnSeq: int (>=1)`, `systemPromptHash: BlobHashOrEmpty`, `toolsHash: BlobHashOrEmpty`, `messagesBlob: SHA256Hex`, `segments: ContextSegmentDTO[]`, `tokensIn: int`, `tokensCached: int`, `tokensOut: int`, `recordedAt: RFC3339`
12. **`RunContextLedgerDTO`**:
    - `runId: ULID`, `contextCaptureStatus: ContextCaptureStatus`, `turns: RunContextTurnDTO[]`
13. **`BlindPairDTO`** *(strict `F-13` leak barrier — `additionalProperties: false` at all 4 nesting levels; vote request: `BlindVoteRequestDTO { pairId, choice: "left"|"right"|"tie" }`)*:
    - `pairId: ULID`, `caseId: SHA256Hex`, `left: BlindArmViewDTO`, `right: BlindArmViewDTO`
    - `BlindArmViewDTO`: `{ reply: string, files: BlindFileDTO[], timeline: TraceStepDTO[] }`
    - `BlindFileDTO`: `{ path, contentType, sizeBytes, content }` *(NO `runId`, NO `arm`, NO `versionId`, NO `label`, NO `shownFirst`)*
14. **`PluginScanReportDTO`**:
    - `verdict: PluginScanVerdict`, `treeSha256: SHA256Hex`, `findings: PluginScanFindingDTO[]`, `requestedPermissions: PluginPermissionsDTO`, `manifest: PluginManifestDTO`
    - `PluginScanFindingDTO`: `{ severity, rule, file, line, message }`
    - `PluginPermissionsDTO`: `{ network: { allowed }, files: { read, write }, llmCalls: { allowed, maxUsdPerCall }, dataClasses, events }`
    - `PluginManifestDTO`: `{ $schema?, apiVersion: 1, id, name, version, description, license?, homepage?, publisher?, signature?, entrypoint: { command, args, runtimeCheck? }, extensionPoints, permissions, rules? }`
15. **`UICardDTO`**:
    - `kind: UICardKind`, `title: string`, `severity?: UICardSeverity`, `body?: string`, `columns?: string[]`, `rows?: string[][]`, `entries?: { key, value }[]`
    - Conditional requirements enforced via `allOf`: `callout` & `markdown-sanitized` require `body`; `metric-table` requires `columns` + `rows`; `key-value` requires `entries`.
16. **`RuleEvidenceSummaryDTO`**:
    - `pluginId: string`, `ruleId: string`, `level: RuleEvidenceLevel`, `stale: bool`, `hasContradictions: bool`, `links: RuleEvidenceLinkDTO[]`
    - `RuleEvidenceLinkDTO`: `{ id, pluginId, pluginVersionRef, ruleId, experimentId, claimId: ULID | null, supportedArm: "A"|"B", direction, answeredModels: string[], stale: bool, createdAt }`
17. **`WSEventEnvelope`** *(UNIFIED `{ type, seq, at, payload }` across ALL 12 server-to-client events; client-to-server control frames in `WSClientMessage`: `{ type: "auth", ticket }` | `{ type: "resume", lastSeq }`)*:
    - `auth_ok`: `{ sessionId }`
    - `resync_required`: `{ reason, oldestAvailableSeq, latestSeq }`
    - `experiment.status`: `{ experimentId, status, reason, completedRuns, totalRuns, spentUsd, costCap }`
    - `run.context_turn`: `{ runId, turnSeq, tokensIn, tokensCached, tokensOut, segmentSummary: { kind, bytes, estTokens }[] }`
    - `run.timeline_step`: `{ runId, experimentId?: ULID | null, step: TraceStepDTO }`
    - `run.completed`: `{ runId, status, envFailureReason?, costUsd, graderSummary: { passed, failed, errored } }`
    - `verdict.updated`: `{ experimentId, verdicts: VerdictDTO[] }`
    - `plugin.progress`: `{ pluginId, token, message, percentage?, spentUsd? }`
    - `plugin.diagnostics`: `{ projectId, file, diagnostics: DiagnosticDTO[], uiCards: UICardDTO[] }`
    - `security.alert`: `{ code, pluginId?, message, auditSeq }`
    - `backup.progress`: `{ jobId, phase: BackupPhase, verified?, error? }`
    - `sync.progress`: `{ jobId, phase: SyncPhase, verified?, error? }`

---

## 4. Tests Run & Results

1. **JSON Syntax (`python3 -m json.tool`)**: All 10 files (`api/schema/contract.json` + 9 `api/schema/fixtures/*.json`) parsed with exit code `0`.
2. **Duplicate Key Audit (`object_pairs_hook`)**: 0 duplicate keys across all 10 JSON files.
3. **JSON Schema 2020-12 Validation & Reference Integrity**:
   - All 118 `$defs` verified with 0 broken `$ref` pointers.
   - All 9 golden fixtures validated cleanly against their exact target `$defs`.
   - Auxiliary DTOs (`ProjectDTO`, `VersionDTO`, `WSClientMessage`, `BlindVoteRequestDTO`, `AuthExchangeRequestDTO`) validated cleanly.
4. **Enum Coverage Audit**:
   - All 12 `WSEventEnvelope` event types + all 4 `UICardDTO` kinds covered in `ws_events.json`.
   - All 6 `TraceStepKind` values + all 9 `ContextSegmentKind` values covered in `timeline_and_context.json`.
   - All 5 `ChangeUnitKind` values + all 3 `ChangeUnitScope` values covered in `synced_diff_bundle.json`.
5. **Negative / Red-Team Assertions**:
   - `BlindPairDTO`: injecting `arm`, `versionId`, `label`, `shownFirst`, or `runId` at root, `left`, `left.files[0]`, or `left.timeline[0]` was REJECTED (`F-13`).
   - `WSEventEnvelope`: legacy non-unified `{"type":"auth_ok","sessionId":...}` and `{"type":"resync_required"}` were REJECTED.
   - `UICardDTO`: missing kind-required fields (`columns`/`rows`, `entries`, `body`) and unknown keys (`html`) were REJECTED (`RT-03`).
   - `PluginScanReportDTO`: `"runner"` in `extensionPoints` and `network.hosts` were REJECTED (`F-32`, `D-10e`).
   - `ULID`: Crockford-excluded letters (`I`, `L`, `O`, `U`) were REJECTED.
6. **`N-07` / `N-08` Secret Pattern Scan**: 0 live-secret pattern matches across `api/schema/`.

---

## 5. Handoff Notes for Downstream Waves

- **Wave 1.2 (`web/src/api/schemas.ts` & `schemas.test.ts`)**:
  - Define every Zod object with `.strict()` so unknown properties fail parse immediately (especially `BlindPairSchema` per `F-13`).
  - Model `WSEventEnvelopeSchema` using `z.discriminatedUnion("type", [...])` over all 12 event schemas with identical `{ type, seq, at, payload }` wrapper.
  - Validate every file in `../../api/schema/fixtures/*.json` in `web/src/api/schemas.test.ts` (note: `timeline_and_context.json` wraps `{ timeline, context }` so parse `fixture.timeline` with `RunTimelineSchema` and `fixture.context` with `RunContextLedgerSchema`; `ws_events.json` is an array of `WSEventEnvelopeSchema`).
- **Wave 1.2 (`internal/diff`, `internal/trace`, `internal/capture`)**:
  - Align Go enum string constants directly with §3.1 (`ChangeUnitKind`, `ChangeUnitScope`, `ChangeUnitBlockKind`, `ChangeUnitLang`, `TraceStepKind`, `ContextSegmentKind`, `ContextSegmentRole`).
- **Wave 3.2 (`internal/api` & `internal/api/contract_test.go`)**:
  - Use `dec := json.NewDecoder(...); dec.DisallowUnknownFields()` when round-tripping all 9 files in `api/schema/fixtures/*.json` against Go DTO structs so any field/tag drift breaks `go test -race ./internal/api/...`.
  - Initialize all JSON slice fields to non-nil empty slices (`[]T{}`) before `json.Marshal` so wire arrays serialize as `[]` rather than `null`.
  - Keep `ChangeUnitDTO.AText`/`BText`, `FileDiffDTO.AContent`/`BContent`, `VersionLineageDTO.ParentVersionID`, `RuleEvidenceLinkDTO.ClaimID`, `SyncedDiffBundleDTO.ReplyDiff`/`VerdictDelta`, and `WSRunTimelineStepPayload.ExperimentID` as pointer fields (`*string` / `*T`) where `null` is part of the schema contract.
  - On `GET /api/experiments/{expId}/blind-pairs/next`, populate `BlindPairDTO` strictly via dedicated struct types that contain ZERO `arm`/`versionId`/`label`/`shownFirst`/`runId` fields.
