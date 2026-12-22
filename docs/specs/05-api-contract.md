# zoorompt Local HTTP & WebSocket API Contract

Status: draft for review (2026-12-22).
Implements [`01-requirements.md`](01-requirements.md), [`02-design.md`](02-design.md) (§2, §11, §18),
and [`04-plugin-api.md`](04-plugin-api.md). Cites `D-03`, `D-09`–`D-18`, `N-03`, `N-10`.

---

## 1. Transport, Security Headers & Single-Schema Workflow (`D-03`, `D-11`, `D-18`)

- **Base URL**: `http://127.0.0.1:{randomPort}` (HTTP/1.1) and `ws://127.0.0.1:{randomPort}/ws` (WebSocket). Never `0.0.0.0`, never `localhost`.
- **Single Schema Source (`D-11`)**: All REST request/response payloads and WebSocket envelopes are defined in a single OpenAPI 3.1 / JSON Schema specification under `api/schema/` (finalized in Step 2.0). Go structs (`internal/api`) and TypeScript **Zod** validators (`web/src/api/schemas.ts`) validate against shared golden JSON fixtures in CI so Go↔TS wire drift breaks the build immediately.
- **Mandatory Request Guards (`N-03`, `N-10`)**:
  - `Host` MUST equal `127.0.0.1:{port}` (else `403 FORBIDDEN_HOST`).
  - `Origin`, if present, MUST equal `http://127.0.0.1:{port}` (else `403 FORBIDDEN_ORIGIN`).
  - State-changing HTTP methods (`POST`, `PUT`, `PATCH`, `DELETE`) MUST include `Sec-Fetch-Site: same-origin` (or `none` for CLI/Electron non-browser callers carrying `Authorization: Bearer`) — else `403 FORBIDDEN_FETCH_SITE`.
  - **Zero CORS headers** are ever emitted.
- **Mandatory Response Headers**:
  - `Cache-Control: no-store`
  - `X-Content-Type-Options: nosniff`
  - `Referrer-Policy: no-referrer`
  - `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self' ws://127.0.0.1:{port}; object-src 'none'; frame-ancestors 'none'; base-uri 'none'`
  - Raw artifact download endpoints (`/api/runs/{runId}/artifacts/raw?kind={kind}&path={relativePath}`) additionally send `Content-Disposition: attachment` and `Content-Security-Policy: sandbox`.

---

## 2. Authentication & Bootstrap Handshake (`N-03`, `N-10`, `D-18`)

### 2.1 Browser Single-Use Bootstrap Exchange

1. Go binary opens `http://127.0.0.1:{port}/#code={oneTimeCode}` (256-bit random hex, TTL 30 s, single-use).
2. React UI immediately strips the fragment (`window.history.replaceState(null, "", "/")`) before any rendering or network call.
3. UI sends `POST /api/auth/exchange` with `{ "code": "{oneTimeCode}" }`.
4. Server validates and atomically consumes `code`, sets `Set-Cookie: zoorompt_sid={sessionToken}; HttpOnly; SameSite=Strict; Path=/`, and returns:

```json
{
  "authenticated": true,
  "wsTicket": "01J...<256-bit-single-use>",
  "wsTicketExpiresAt": "2026-12-22T14:00:30Z",
  "serverVersion": "0.1.0",
  "capabilities": {
    "redactorInstalled": false,
    "localModelsAvailable": false
  }
}
```

- Replaying `{oneTimeCode}` returns `401 AUTH_CODE_INVALID`.
- **Electron / CLI callers**: Read `<data>/session.json` (`0600`) directly and send `Authorization: Bearer {sessionToken}` with zero URL fragment; request fresh WS tickets via `POST /api/auth/ws-ticket`.

### 2.2 WebSocket 2-Second Auth Frame

1. Client connects to `ws://127.0.0.1:{port}/ws` (with valid `Host` and `Origin`).
2. Within **2,000 ms**, client MUST send:
   ```json
   { "type": "auth", "ticket": "<wsTicket>" }
   ```
3. Server replies `{ "type": "auth_ok", "sessionId": "01J..." }` or closes immediately with WebSocket close code `4401` (`auth_timeout` / `auth_invalid`).
4. On reconnect, client fetches a new single-use ticket via `POST /api/auth/ws-ticket` (authenticated by the `HttpOnly` cookie or Bearer token).

---

## 3. Standard Error Envelope & Pagination

Every non-2xx HTTP response returns `application/json`:

```json
{
  "error": {
    "code": "EGRESS_DENIED",
    "message": "local-only project cannot be synced to cloud",
    "details": {
      "dataClass": "local-only",
      "destination": "cloud",
      "auditSeq": 412
    },
    "requestId": "01J..."
  }
}
```

| HTTP Status | Error Codes |
|---:|---|
| `400` | `VALIDATION_ERROR`, `CRITERIA_REQUIRED`, `PRIVATE_PATH_REFUSED`, `UNPINNED_GIT_URL`, `RESERVED_CONTENT_TYPE` |
| `401` | `AUTH_REQUIRED`, `AUTH_CODE_INVALID`, `AUTH_TOKEN_INVALID` |
| `403` | `FORBIDDEN_HOST`, `FORBIDDEN_ORIGIN`, `FORBIDDEN_FETCH_SITE`, `EGRESS_DENIED`, `REDACTION_FAILED`, `PLUGIN_INTEGRITY_FAILED`, `SHAREABLE_ONLY_REQUIRED`, `RLS_DISABLED` |
| `404` | `NOT_FOUND` |
| `409` | `CLASS_ELEVATION_CONFIRM_REQUIRED`, `REMOTE_BACKUP_CONSENT_REQUIRED`, `API_KEY_REQUIRED_FOR_CONTROLLED`, `COST_CAP_PAUSED` |
| `429` | `RATE_LIMIT_EXCEEDED` |
| `500` | `INTERNAL_ERROR` |

List endpoints use cursor pagination: `?cursor={ulid}&limit={1..100}` returning `{ "items": [...], "nextCursor": "..." | null }`.

---

## 4. REST Endpoint Catalog

### 4.1 System & Auth

| Method | Path | Purpose & Key Rules |
|---|---|---|
| `GET` | `/api/health` | Liveness + binary/CLI version info (requires auth after bootstrap) |
| `POST` | `/api/auth/exchange` | Single-use `#code` → `HttpOnly` cookie + `wsTicket` (`D-18`) |
| `POST` | `/api/auth/ws-ticket` | Issue fresh single-use WS ticket for reconnects |
| `GET` | `/api/audit` | Query machine-local `audit` rows (filter by `action`, `destination`, `outcome`) |
| `GET` | `/api/runners` | List compiled-in runners (`claudecode`, `claudeapi`, Ph4 `ollama`, Ph7 `openai`/`codex`/`agy`), detected CLI versions, capabilities, and loopback status (`F-35`, `F-36`, `F-48`) |
| `GET` | `/api/environments` | List saved `environment` fingerprints (`F-08`) |
| `GET` / `PUT` / `DELETE` | `/api/secrets/status` & `/api/secrets/{provider}` | `GET /api/secrets/status`: returns boolean `{ configured: true \| false }` ONLY (never returns secret values, `N-08`); `PUT`/`DELETE`: writes or removes key in non-synced `login.keychain-db` (`Spike D`) |

### 4.2 Projects, Prompt Versions, Lineage & Synchronized Diffs (`F-01`–`F-03`, `F-14`, `F-37`)

| Method | Path | Purpose & Key Rules |
|---|---|---|
| `GET` / `POST` | `/api/projects` | List or create project (`name`, `dataClass`). Creating `local-only` under an active remote backup target returns `409 REMOTE_BACKUP_CONSENT_REQUIRED` unless `confirmRemoteBackup: true` (`D-10b`) |
| `POST` | `/api/projects/{projectId}/versions/import` | Import file or skill/plugin folder; runs Phase 1 zero-cost structural checks (`F-37`), refuses/reports `private/`, returns `409 CLASS_ELEVATION_CONFIRM_REQUIRED` if existing content hash rises in class (`D-10f`). Appends `prompt_version` + `version_lineage` (`D-18`) |
| `POST` | `/api/projects/{projectId}/versions` | Save UI edit or accepted candidate fix as a new immutable `prompt_version` + `version_lineage` (`parentVersionId`, `label`, `originKind`) (`F-03`, `F-33`) |
| `GET` | `/api/projects/{projectId}/versions` | List versions & lineage graph with derived effective `dataClass` |
| `GET` | `/api/versions/{versionId}` | Fetch manifest, file contents (blobs), lineage edges, effective class, and `version_floor` provenance |
| `POST` | `/api/changes` | Compute or fetch `(aVersionId, bVersionId)` 3-pass `change_unit` list (`F-02`) |
| `GET` | `/api/diffs/synchronized` | Query `?a={v1}&b={v2}&experimentId={expId}` → **Synchronized Diff Bundle** (`F-14`, `F-40`, `F-47`): prompt/skill file diffs, `changeUnits[]`, paired reply/JSON/written-file diffs, `trace_step` first-divergence index, `run_context_turn` segment/token deltas, and verdict/metric deltas |

### 4.3 Cases, Scenarios, Playground & Formal Experiments (`F-04`–`F-12`, `F-38`, `F-39`, `F-47`)

| Method | Path | Purpose & Key Rules |
|---|---|---|
| `GET` / `POST` | `/api/projects/{projectId}/cases` | List cases (`project_case`) or create case (either `message` OR `scenarioId`, never both — `CHECK`) or import `claude plugin eval` folder (`F-04`) |
| `GET` / `POST` | `/api/projects/{projectId}/scenarios` | List scenarios (`project_scenario`) or save multi-turn scenario from a playground run (`F-39`, `D-13`) |
| `POST` | `/api/playground/runs` | Launch isolated `run_kind = exploratory` trial (`projectId`, `versionId`, `environment`, `message` or `scenarioId`, `costCap`, `confirmProvider: true`); excluded from verdicts (`F-38`, `D-13`) |
| `POST` | `/api/experiments/estimate` | Return pre-run cost estimate, environment fingerprint, and `D-09` cross-`auth_mode` check (`N-05`) |
| `GET` | `/api/projects/{projectId}/experiments` | List experiments for a project with latest `experiment_event` status, cost summary, and verdict rollup (`F-14`) |
| `POST` | `/api/experiments` | Create experiment (`criteria` required — else `400 CRITERIA_REQUIRED`; `controlled` without API key returns `409 API_KEY_REQUIRED_FOR_CONTROLLED`, `D-09`). Appends `experiment_event(draft)` |
| `POST` | `/api/experiments/{expId}/start` | Lock criteria immutable, authorize egress, start interleaved A/B runs (`experiment_event(running)`) |
| `POST` | `/api/experiments/{expId}/resume` | Resume from `paused_cost_cap` by appending `experiment_event(status='running', cost_cap=<raisedCap>)` (`D-18`, zero `UPDATE`s) |
| `POST` | `/api/experiments/{expId}/cancel` | Kill active process group, preserve collected artifacts (`experiment_event(cancelled)`) |
| `GET` | `/api/experiments/{expId}` | Experiment metadata, current status (derived from latest `experiment_event`), runs, verdicts (`9-4`, `fisher_p`, `env_failures`), confound warnings (`D-09`) |
| `GET` | `/api/experiments/{expId}/export` | `?format=csv\|json&target=local\|share` (`F-15`). Sharing/synced export of `redacted` invokes `redactor` or returns `403 REDACTION_FAILED` (`D-12`) |

### 4.4 Runs, Visual Decision Timeline, Context Ledger & Sandboxed Artifacts (`F-10`, `F-40`, `F-47`, `N-10`)

| Method | Path | Purpose & Key Rules |
|---|---|---|
| `GET` | `/api/runs/{runId}` | Run metadata, `contextCaptureStatus`, `systemPromptHash`, `toolsHash`, `answeredModels`, cost/tokens, `graderResults[]`, `behaviourEvents[]` |
| `GET` | `/api/runs/{runId}/timeline` | Ordered 6-kind `trace_step[]` nodes for the beginner-friendly visual decision diagram (`F-40`), each linking `turnSeq`, `promptRef`, plain-language `title`/`summary`, duration, tokens, `isError` |
| `GET` | `/api/runs/{runId}/context` | Ordered per-turn `run_context_turn[]` ledger (`F-47`): `segmentsJson` (system, skills, user, history, tools, excluded `private/`), token breakdown, cache metrics, and zero auth headers |
| `GET` | `/api/runs/{runId}/divergence/{otherRunId}` | Paired Arm A vs Arm B aligned `trace_step[]` + `firstDivergenceStep` + linked `changeUnits[]` (`F-40`) |
| `GET` | `/api/runs/{runId}/artifacts` | List all `run_artifact` records `(kind, path, blob, sizeBytes, contentType)` for a run (`F-10`) |
| `GET` | `/api/runs/{runId}/artifacts/raw` | Query `?kind={kind}&path={relativePath}` (disambiguates multiple `kind=file` outputs using PK `(run_id, kind, path)` with canonical path validation `N-12`); returns blob with `Content-Disposition: attachment`, `nosniff`, `CSP: sandbox` (`N-10`) |

### 4.5 Server-Masked Blind Pairwise Voting (`F-13`)

| Method | Path | Purpose & Key Rules |
|---|---|---|
| `GET` | `/api/experiments/{expId}/blind-pairs/next` | Server randomizes arm order (`shown_first`), strips `arm`, `versionId`, `label`, and any arm-identifying metadata, returning `{ "pairId", "caseId", "left": { "reply", "files", "timeline" }, "right": { ... } }` |
| `POST` | `/api/experiments/{expId}/blind-votes` | Submit `{ "pairId", "choice": "left" \| "right" \| "tie" }`; server resolves `shown_first` and appends `vote` row (`id` ULID) |

### 4.6 Guides, Isolated Review, Analyses, Claims & History Search (`F-16`–`F-24`)

| Method | Path | Purpose & Key Rules |
|---|---|---|
| `GET` / `POST` | `/api/guides` | List or register layered `guide_entry` records (`common`, `vendor`, `model`, `F-16`) |
| `GET` | `/api/guides/compose?targetModel={model}` | Return composed 3-layer `guide_set` (`common` + `vendor/*` + `model/*`, `F-16`) |
| `GET` / `POST` | `/api/reviews` | `GET ?projectId=...&versionId=...`: list cached reviews & `review_finding[]`; `POST`: author-initiated isolated zero-tool review (`projectId`, `versionId`, `targetModel`, `reviewerModel`, `effort`) returning cached review on `(projectId, versionId, guideSetId, model, effort, lensVersion)` hit (`F-17`–`F-19`) |
| `GET` / `POST` | `/api/lenses` | List or register versioned data-only `lens` definitions (`F-20`) |
| `GET` / `POST` | `/api/experiments/{expId}/analyses` | `GET`: list side-by-side multi-model analyses for an experiment; `POST`: run lens analysis (`local-only` enforced to loopback Ollama per `D-10a`/`D-10d`/`D-16`), returning `analysis`, `claims[]`, and security-scanned `suggestedEdits[]` (`F-21`, `F-23`, `N-11`) |
| `GET` | `/api/projects/{projectId}/claims` | List claims and latest `claim_event` status (`hypothesis`, `verified`, `refuted`) (`F-22`) |
| `POST` | `/api/claims/{claimId}/link-experiment` | Append `claim_event` linking follow-up experiment & verdict rule (`hypothesis → verified \| refuted`, `F-22`, `D-18`) |
| `GET` | `/api/search/history` | `?q=...&kind=...&model=...&includeTutorials=false` — sentence/word/change-unit cross-experiment search (`F-24`) |

### 4.7 Plugins, Security Guard, Publish, Tutorials, Backup & Sync (`F-26`–`F-34`, `F-41`–`F-46`, `F-49`)

| Method | Path | Purpose & Key Rules |
|---|---|---|
| `GET` | `/api/plugins` | List installed `plugin` records (`install_id`, `plugin_id`, `tree_sha256`), latest `plugin_event` status/permissions/trust tier, and `plugin_review` summary (`F-28`, `F-49`) |
| `POST` | `/api/plugins/scan` | Run Install Guard static scan on local path or 40-hex commit-pinned Git URL → returns `scanReport`, `treeSha256`, `requestedPermissions`, `verdict` (`pass`/`warn`/`block`) (`F-49`, `D-17`) |
| `POST` | `/api/plugins/install` | Author approves Risk Report + checklist → appends immutable `plugin` (`install_id`), `plugin_review`, `plugin_event(approved)` (`D-18`) |
| `POST` | `/api/plugins/{installId}/disable` | Append `plugin_event(disabled)` and cleanly shut down process (`shutdown` → `exit`) |
| `POST` | `/api/plugins/{installId}/reenable` | Manual author re-enable from `quarantined` or `disabled` after re-verifying `tree_sha256` (`04-plugin-api.md` §2.3; appends `plugin_event(reenabled)`) |
| `POST` | `/api/plugins/{installId}/revoke` | Append `plugin_event(revoked)` and terminate running process immediately |
| `GET` | `/api/plugins/catalog` | Browse commit-pinned catalog entries (`F-41`) |
| `POST` | `/api/plugins/{installId}/invoke` | Trigger `linter/check`, `formatter/format`, etc. on the active approved `installId`; returns diagnostics + security-scanned `candidateFixes[]` + sanitized `uiCards[]` (`F-29`, `F-33`, `F-41`) |
| `GET` | `/api/projects/{projectId}/releases` | List published `release` records and associated `deployment_smoke_test` history (`F-42`–`F-44`) |
| `POST` | `/api/publish/package` | Build cross-vendor bundle (`F-42`); local folder default |
| `POST` | `/api/publish/github` | Author-approved `shareable`-only GitHub PR / Tag / Release (`max(version, cited) == shareable`, else `403 SHAREABLE_ONLY_REQUIRED`, `F-43`, `D-14`) |
| `GET` / `POST` | `/api/publish/live-client` | `GET`: read-only check of installed live client version; `POST`: explicit opt-in install with `confirmCommand: true`, recording `prior_state`, `undo_command`, and `deployment_smoke_test` (`F-44`) |
| `GET` | `/api/tutorials` & `/api/tutorials/{workshopId}` | List imported workshops, step metadata (`common`/`vendor`/`model` tags), and append-only `tutorial_progress` attempts (`F-45`) |
| `POST` | `/api/tutorials/import` | Import 40-hex commit-pinned or local workshop (untrusted data rules: no `private/`, no `mcp_servers`, no plugin auto-install, `F-45`, `D-15`) |
| `POST` | `/api/tutorials/{workshopId}/steps/{stepId}/check` | Run isolated `run_kind = tutorial` grading (requires `approveAllowedTools` if tools requested) |
| `POST` | `/api/tutorials/export-step` | Export `shareable` experiment + claim into workshop step (`F-46`) |
| `POST` | `/api/backup/run` / `/api/backup/verify` | Trigger `VACUUM INTO` + `zstd` + `age` incremental backup and Tar-Slip-safe restore verification (`F-26`, `N-12`) |
| `POST` | `/api/sync/run` | Trigger `egress`-routed RLS check (38 tables) + conflict-free append-only Postgres/S3 sync (`F-27`) |

---

## 5. WebSocket Event Stream Contract (`ws://127.0.0.1:{port}/ws`)

All server-to-client messages share a discriminated union envelope validated by Zod (`D-11`):

```json
{
  "type": "run.timeline_step",
  "seq": 42,
  "at": "2026-12-22T14:01:12.340Z",
  "payload": {
    "runId": "01J...",
    "experimentId": "01J...",
    "step": {
      "stepSeq": 3,
      "turnSeq": 1,
      "kind": "tool_action",
      "title": "도구 실행: Bash 명령 호출",
      "summary": "차트 생성 스크립트 실행을 요청했습니다.",
      "isError": false
    }
  }
}
```

| Event `type` | Trigger | Key Payload Fields |
|---|---|---|
| `auth_ok` | WS ticket validated within 2 s | `{ sessionId }` |
| `experiment.status` | `experiment_event` appended | `{ experimentId, status, reason, completedRuns, totalRuns, spentUsd, costCap }` |
| `run.context_turn` | Capture Proxy / API runner records turn (`F-47`) | `{ runId, turnSeq, tokensIn, tokensCached, tokensOut, segmentSummary }` |
| `run.timeline_step` | Live `trace_step` emitted during playground/run (`F-38`, `F-40`) | `{ runId, experimentId?, step }` |
| `run.completed` | Run finished & isolation-checked | `{ runId, status, envFailureReason?, costUsd, graderSummary }` |
| `verdict.updated` | Experiment verdicts computed | `{ experimentId, verdicts[] }` |
| `plugin.progress` | Forwarded from plugin `$/progress` (`04-plugin-api.md` §2.2) | `{ pluginId, token, message, percentage?, spentUsd? }` |
| `plugin.diagnostics` | Debounced `prompt.changed` linter results | `{ projectId, file, diagnostics[], uiCards[] }` |
| `security.alert` | Integrity failure (`-32008`), egress block, or suspicious fix scan (`N-11`) | `{ code, pluginId?, message, auditSeq }` |
| `backup.progress` / `sync.progress` | Backup, restore verify, or RLS sync progress | `{ jobId, phase, verified?, error? }` |

- **Backpressure & Replay**: Each frame carries a monotonic session `seq`. On WS reconnect, the client sends `{ "type": "resume", "lastSeq": 42 }` (after `auth`); if the gap exceeds the server's ring buffer (1,000 events), the server sends `{ "type": "resync_required" }` prompting a REST refresh.
