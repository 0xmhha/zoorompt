# 03. Inter-Module Protocols, Call Graphs & Data Processing Flows

> **Scope**: Defines the 5 communication protocols connecting all modules and external boundaries, derived directly from [`02-db-schema-and-data-access.md`](02-db-schema-and-data-access.md), plus end-to-end call graphs for all 9 Use Cases (`UC-01`–`UC-09`).

---

## 1. Protocol 1 — Internal Go Package Contracts

To keep modules loosely coupled, testable in isolation, and conflict-free during parallel implementation, cross-module boundaries use narrow Go interfaces:

| Boundary | Interface | Provider(s) | Consumer(s) |
|---|---|---|---|
| **OS Isolation** | `osx.Keychain` | `osx.NewDarwinKeychain()`, `secrets.MemoryKeychain` | `internal/secrets` |
| **Audit Logging** | `egress.AuditRecorder` (`AppendAudit`) | `*store.Store` | `internal/egress` |
| **Fail-Closed Redaction** | `egress.Redactor` (`Redact(ctx, contentType, payload) ([]byte, error)`) | `plugins.HostRedactorAdapter` | `internal/egress.Gate` |
| **Core Runners** | `runners.Runner` (`Name`, `Version`, `Capabilities`, `Prepare`, `Run`) | `ClaudeCodeRunner`, `ClaudeAPIRunner`, `OllamaRunner`, `OpenAIRunner`, `CodexRunner`, `AntigravityRunner`, `FakeRunner` | `internal/engine`, `internal/api` |
| **Direct Zero-Tool Inference** | Consumer-owned `LLMCompleter` (`Complete(ctx, req) (resp, error)`) — avoids `plugins->runners` (`F-32`) & `grade->runners` coupling | `ClaudeAPIRunner`, `OllamaRunner`, `OpenAIRunner` (wired via adapters in `api`/`cmd`) | `internal/grade` (LLM judge), `internal/review`, `internal/analyse`, `internal/plugins` (`host/requestLlmCall`) |
| **Live Run Telemetry** | `runners.EventSink` (`EmitContextTurn`, `EmitTraceStep`, `EmitLog`) | `engine.RunCoordinator` → `api.WSHub` | `internal/runners`, `internal/capture` |
| **Plugin Execution** | `plugins.PluginInvoker` (`InvokeLinter`, `InvokeFormatter`, `InvokeReviewer`, `InvokeSnippet`, `InvokeGuidePack`, `InvokeGrader`, `InvokeLens`, `InvokeStorage`, `InvokeRedactor`, `BroadcastEvent`) | `*plugins.Host` | `internal/engine`, `internal/grade`, `internal/review`, `internal/analyse`, `internal/backup`, `internal/api` |

---

## 2. Protocol 2 — Local HTTP REST & WebSocket Wire Protocol (`127.0.0.1`)

Full endpoint catalog is fixed in [`docs/specs/05-api-contract.md`](../specs/05-api-contract.md). Wire invariants enforced by `internal/api` middleware on EVERY request:

1. **Middleware Chain Order (Strict Fail-Closed — Audit-Fixed)**:
   ```text
   Request
     └─► 1. SecurityHeadersMiddleware (Cache-Control: no-store, nosniff, Referrer-Policy, strict CSP with per-request style nonce, ZERO CORS)
     └─► 2. HostOriginMiddleware (Host == 127.0.0.1:<port>; Origin == http://127.0.0.1:<port> if present)
     └─► 3. AuthAndFetchSiteMiddleware:
            - Identifies valid Authorization: Bearer <sessionToken> (constant-time compare, CLI/Electron non-browser callers) vs HttpOnly zoorompt_sid cookie (browser)
            - On browser sessions: rejects Sec-Fetch-Site: cross-site on ALL methods and requires Sec-Fetch-Site: same-origin on mutating methods (POST/PUT/PATCH/DELETE)
            - Allows GET / static assets & rate-limited POST /api/auth/exchange (429 on brute-force); all other /api/* require valid session
     └─► 4. RequestID & BodyLimitMiddleware (max 8 MiB JSON body, 50 MiB import payload)
     └─► 5. Route Handler → Domain Service → JSON Envelope (or ErrorEnvelope with canonical Code)
   ```
   - **Unified WebSocket Envelope**: ALL server-to-client WS messages (including `auth_ok` and `resync_required`) strictly use `{ "type", "seq", "at", "payload" }` so Go & Zod discriminated unions match 100%.
   - **Rule Evidence Route**: Uses query params `GET/POST /api/rule-evidence?pluginId=...&ruleId=...` (never path param `{ruleId}` which breaks on slash-containing IDs like `"ko-clarity/no-vague-hedging"`).
   - **Raw Artifact Sandbox**: `/api/runs/{runId}/artifacts/raw` MUST emit `Content-Disposition: attachment` AND `Content-Security-Policy: sandbox; default-src 'none'` (`RT-03` blocks `<img src="https://evil.example">` beacons).
2. **Bootstrap & WS State Machine**:
   - Launch: Go writes `<data>/session.json` (`0600`), generates single-use 256-bit `oneTimeCode` (TTL 30 s).
   - Browser opens `http://127.0.0.1:<port>/#code=<oneTimeCode>`.
   - UI clears fragment via `window.history.replaceState(null, "", "/")` BEFORE calling `POST /api/auth/exchange`.
   - Server consumes code atomically (second call → `401 AUTH_CODE_INVALID`), sets `Set-Cookie: zoorompt_sid=...; HttpOnly; SameSite=Strict; Path=/`, returns `{ authenticated, wsTicket, wsTicketExpiresAt, serverVersion, capabilities }`.
   - WS `/ws`: client MUST send `{"type":"auth","ticket":"<wsTicket>"}` within **2,000 ms**, else server closes with code `4401`. Optional `{"type":"resume","lastSeq":N}` replays missed events from 1,000-entry ring buffer or emits `{"type":"resync_required"}`.
3. **Single Schema Contract (`api/schema/contract.json`, `D-11`, ADR-003)**:
   - Shared JSON Schema definitions for all core wire DTOs (`ErrorEnvelope`, `AuthExchangeResponse`, `ProjectDTO`, `VersionDTO`, `ChangeUnitDTO`, `SyncedDiffBundleDTO`, `RunTimelineDTO`, `RunContextLedgerDTO`, `BlindPairDTO`, `PluginScanReportDTO`, `WSEventEnvelope`).
   - Verified in CI by BOTH Go contract tests (`internal/api/contract_test.go`) AND TypeScript Zod tests (`web/src/api/schemas.test.ts`) against shared golden JSON fixtures!

---

## 3. Protocol 3 — Hardened Capture Proxy & Runner Subprocess Protocol

```mermaid
sequenceDiagram
    participant Eng as internal/engine
    participant Cap as internal/capture (127.0.0.1)
    participant Egr as internal/egress
    participant Sec as internal/secrets (Keychain)
    participant CLI as claude -p (slot-k, clean env)
    participant Up as Anthropic HTTPS API

    Eng->>Egr: Authorize(model_provider, run, effectiveClass) -> audit row
    Eng->>Cap: RegisterRun(runID, secret256, provider="anthropic", authMode, effectiveClass)
    Eng->>CLI: spawn (ANTHROPIC_BASE_URL=http://127.0.0.1:P/{secret}, ANTHROPIC_API_KEY=sk-ant-zoorompt-dummy-...)
    loop Turn 1..T
        CLI->>Cap: POST /{secret}/v1/messages (x-api-key: dummy OR Authorization: OAuth)
        Cap->>Cap: Constant-time secret verify (wrong -> 403 + audit)
        Cap->>Cap: Strip Authorization/x-api-key/Cookie from copy; classify 9 segments_json
        Cap->>Cap: Persist system_prompt/tools/messages blobs to CAS; stage RunContextTurn
        Cap->>Egr: Prepare(DestCaptureProxy, PurposeProxyForward, CaptureSecretValid=true, CaptureHostAllowlisted=true)
        opt authMode == api_key (D-18, Spike C)
            Cap->>Sec: Get(KeyAnthropicAPI) -> inject real x-api-key outbound only
        end
        Cap->>Up: Forward HTTPS request (fixed allow-listed host, redirects refused)
        Up-->>Cap: Stream SSE response chunks (zero buffering)
        Cap-->>CLI: Relay SSE chunks verbatim
        Cap->>Eng: EventSink.EmitContextTurn(turnSummary) -> WS run.context_turn
    end
    CLI-->>Eng: stdout stream-json + exit code
    Eng->>Cap: UnregisterRun(runID) -> returns staged RunContextTurn[]
```

- **Security Guarantees**:
  - `RT-04`: Child CLI env NEVER contains real `ANTHROPIC_API_KEY` (only `sk-ant-zoorompt-dummy-<rand>`).
  - `RT-05`: Unknown secret path or path traversal (`/{secret}/../admin`) returns `403`, writes `audit`, and NEVER dials upstream. Auth headers NEVER enter blobs, DB, or logs.

---

## 4. Protocol 4 — Plugin Stdio JSON-RPC 2.0 Protocol (`04-plugin-api.md`)

- **Wire Framing**: `Content-Length: <bytes>\r\n\r\n<UTF-8 JSON-RPC 2.0>`, max frame **16 MiB**, fail-fast termination on any malformed frame or stray stdout byte.
- **Pre-Spawn Gate**:
  1. Query latest `plugin_event` → refuse if `revoked` or `quarantined` or `disabled`.
  2. Recompute canonical `tree_sha256` of `plugins/<id>/install/<install_id>/` → mismatch triggers `-32008 IntegrityCheckFailed`, appends `plugin_event(quarantined)` + `audit`, refuses spawn (`RT-08`).
  3. If process is running under a DIFFERENT `data_class`, run `shutdown` (3 s) → `exit` (2 s → `SIGTERM` → `SIGKILL`), then respawn with `ZOOROMPT_DATA_DIR=.../state/<new_data_class>` (`D-10e`, `RT-09`).
- **Reverse-RPC Guard**:
  - `host/readBlob`: normalizes optional `"sha256:"` prefix via `store.NormalizeBlobHash`, checks `activeTask.AllowedBlobHashes[hash]`; unknown hash (such as raw `trace` blob!) returns `-32003 BlobOutOfScope`.
  - `host/requestLlmCall`: refuses outside active request (`-32006 NoActiveRequest` via `egress` Row 23). Inside an active request, NEVER calls `egress` with `(DestPlugin, PurposePluginLLM)` (which is always denied fail-closed!); instead dispatches strictly through host-derived `(DestModelProvider | DestLoopbackModel, PurposeJudge | PurposeReview | PurposeAnalyse)` (Rows 3–11) so `D-10a`/`D-10d`/`D-12` are 100% enforced, checks `maxUsdPerCall` (`-32002`), rate-limits (`-32009`), and writes `audit`.

---

## 5. Protocol 5 — Backup, Cloud Sync & GitHub Release Protocols

1. **Backup Archive (`internal/backup`, `F-26`, `D-10b`, `N-12`)**:
   - `VACUUM INTO <temp>/zoorompt.db` → stream `zoorompt.db` + `manifest.json` + delta `blobs/<2hex>/<sha256>` into `tar` → compress with `zstd` → encrypt with `filippo.io/age` (X25519 recipient from Keychain identity).
   - Remote/synced target detection (`osx.IsRemoteOrSyncedPath`): if remote AND any `local-only` project exists, enforces `D-10b` consent + confirmed recovery code via `egress.Gate.Prepare(DestBackupRemote, PurposeBackup, ...)`.
   - Restore verifier (`RT-11`): decrypts & decompresses into clean `t.TempDir()`-style staging root, rejects ANY tar entry containing `..`, absolute path, `TypeSymlink`/`TypeLink`, device node, or `private/` segment BEFORE writing a single byte, then verifies per-table row counts + SHA-256 of every blob.
2. **Cloud Sync (`internal/sync`, `F-27`, `D-07`, `D-12`, `RT-12`)**:
   - **Preflight**: Routes through `egress` to query Postgres `pg_class.relrowsecurity` on ALL 39 synced tables (`001` 38 + `002` `rule_evidence`). If even 1 table has `relrowsecurity = false`, aborts with `403 RLS_DISABLED`, zero rows/blobs sent, and logs `audit` (Row 13).
   - **Push/Pull**: Computes effective `data_class` (`D-10f`) per row/blob. `local-only` skipped unconditionally (Row 12). `redacted` rows/blobs pass through local `Redactor` (`D-12` fail-closed) and upload as publish-only redacted snapshots (ADR-003). `shareable` rows insert with `ON CONFLICT DO NOTHING` (strictly append-only, conflict-free!).
3. **GitHub Release (`internal/publish`, `F-43`, `D-14`, `RT-12`)**:
   - Computes `effectiveClass = max(version, every cited experiment/claim/case)`. If `effectiveClass != shareable`, `egress` returns `403 SHAREABLE_ONLY_REQUIRED` (Row 17) and logs `audit`.
   - Authenticates via Keychain GitHub token (never in URL/argv), creates new branch + PR OR tag/Release on merged commit (refuses default-branch direct push & force push), records immutable `release` + `audit` rows.

---

## 6. End-to-End Call Graphs (All 9 Use Cases)

| Use Case | End-to-End Call Sequence |
|---|---|
| **UC-01 Author & Diff** | `UI/CLI` → `api` → `diff.ImportVersion` (`osx.ContainPath`, `F-37` checks, CAS blobs) → `store.CheckVersionClassElevation` (`D-10f`) → `store.PutPromptVersion` + `AppendVersionLineage` → `diff.ComputeChangeUnits` → `store.SaveChangeUnits` → `plugins.BroadcastEvent(prompt.saved)` |
| **UC-02 Playground & Scenario** | `UI` → `api` → `engine.RunExploratory` → `egress.Authorize` → `capture.RegisterRun` → `runner.Prepare(slot-k)` + `Run` → `trace.Normalize` → `store.CommitRunAtomic(run_kind=exploratory)` → WS `run.context_turn` & `run.timeline_step`; promote → `store.PutScenario` + `PutCase` |
| **UC-03 Controlled A/B** | `UI/CLI` → `api` → `engine.CreateExperiment` (`criteria` required, `D-09` API-key check) → `engine.StartExperiment` → for `(case_i, repeat_r)` allocate `slot-k` → run `(i+r)%2` pair (`A` then `B` or `B` then `A`) → isolation + model check → `trace.Normalize` → `grade.EvaluateRun` → `store.CommitRunAtomic` → cost cap check (`LE-01`) → terminal `experiment_event` → `grade.ComputeVerdicts` → `store.AppendVerdict` (`LE-02`) |
| **UC-04 Visual Debug & Blind Vote** | `UI` → `api.GetSynchronizedDiff` → `diff.BuildSyncedBundle` + `trace.CompareDivergence` + `store.GetRunContextTurns`; Blind Vote: `api.NextBlindPair` (strips arm/version, randomizes `shown_first`) → `api.SubmitBlindVote` → `store.AppendVote` |
| **UC-05 Guide Review & Analysis** | Review: `UI` → `api` → `review.RunReview` (check `review` cache `F-19` → `egress.Prepare(PurposeReview)` → `DirectModelClient` zero tools → verify citations/`uncited` → `store.SaveReview`). Analysis: `analyse.RunAnalysis` (`egress.Prepare(PurposeAnalyse)` → loopback Ollama for `local-only` → `store.SaveAnalysis` + `Claim` + scanned suggestions + `version_floor`) |
| **UC-06 Plugin Security & Run** | `UI` → `api` → `plugins.ScanInstall` (40-hex SHA, `D-10e`, containment, suspicious patterns, `tree_sha256`) → author approval → `store.SavePluginInstall` + `plugin_review` + `plugin_event(approved)` → invoke: pre-spawn `tree_sha256` → data-class check/restart → JSON-RPC → sanitize `uiCards[]` & scan `candidateFixes[]` (`N-11`) |
| **UC-07 Package & GitHub Publish** | `UI` → `api` → `publish.BuildPackage` (`F-42` cross-vendor layout + schema/CLI validator) → `publish.PublishGitHub` (`effectiveClass == shareable`, `egress` Row 17, Keychain token, PR/Tag only, `release` + `audit`) → `publish.CheckLiveClient` / opt-in `InstallLiveClient` (`deployment_smoke_test`) |
| **UC-08 Interactive Tutorials** | `UI` → `api` → `tutorial.ImportWorkshop` (40-hex SHA, `ContainPath`, reject `private/` & `mcp_servers` & unapproved plugins) → learner edit → `tutorial.CheckStep` (`run_kind=tutorial`, `approvedAllowedTools` gate, `grade`) → `store.AppendTutorialProgress`; export `shareable` → `tutorial.ExportStep` |
| **UC-09 Backup & Cloud Sync** | Backup: `backup.RunBackup` (`VACUUM INTO` + `zstd` + `age` + `osx.IsRemoteOrSyncedPath` + `egress` Row 14–16) → `backup.VerifyRestore` (Tar-Slip containment + row/hash check). Sync: `sync.RunSync` (`egress` Row 12–13 Postgres 39-table RLS check → push/pull non-`local-only` rows & S3 blobs) |
