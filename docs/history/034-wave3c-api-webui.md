# 034. Wave 3.2 Track 3C — Hardened `127.0.0.1` Local HTTP REST + WebSocket Server & Embedded Web UI Mounting (`internal/api`)

- **Date**: 2026-12-23
- **Sub-Wave / Track**: Wave 3.2 / Track 3C
- **Owned Paths**: `internal/api/`, `docs/history/034-wave3c-api-webui.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet ./internal/api` + `go test -race -count=1 -v ./internal/api` + `CGO_ENABLED=0 go test -count=1 ./internal/api` 100% PASS)

---

## 1. Task Received

Implement `internal/api` delivering:
1. Hardened IPv4 loopback-only (`127.0.0.1:0`) HTTP REST + WebSocket server (`N-03`, `N-10`, `D-18`, `RT-01`–`RT-03`) with atomic `0600` `<DataDir>/session.json` lifecycle, single-use 30 s `#code` bootstrap exchange, and embedded `internal/webui` (`webui.DistFS()`) SPA mounting.
2. Strict fail-closed security middleware chain (`RT-01`, `RT-02`, `RT-03`, `M-10`, `B-06`): mandatory security headers (`Cache-Control: no-store`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, strict CSP `default-src 'self'`), ZERO `Access-Control-Allow-*` headers ever, exact `Host` and `Origin` verification, Bearer-before-Fetch-Site auth ordering (`subtle.ConstantTimeCompare`), browser `Sec-Fetch-Site` CSRF enforcement, sliding-window brute-force rate limiter (`429 RATE_LIMIT_EXCEEDED`), and canonical JSON `ErrorEnvelope`.
3. Pure-Go `github.com/coder/websocket` hub (`ws.go`, `RT-02`, `M-09`) enforcing a 2,000 ms first-frame ticket authentication deadline closing with RFC 6455 close code **`4401`** on timeout/invalid/replayed tickets, unified `{ type, seq, at, payload }` envelopes across all 12 server events, 1,000-event ring buffer with `resume`/`resync_required`, and automatic `engine.TelemetryHook` live streaming.
4. ALL REST endpoints from `docs/specs/05-api-contract.md` §4.1–§4.7, plus `GET/POST /api/rule-evidence?pluginId=...&ruleId=...` (`F-34`), `POST /api/emergency-stop` & `POST /api/runs/emergency-stop` (`INF-04`), server-masked Blind Pairwise Voting (`F-13`), CSV/JSON/static script-free `shareable`-only HTML experiment exports (`F-15`, `INF-16`, `D-12`), and sandboxed raw artifact downloads (`RT-03`, `Content-Disposition: attachment` + `Content-Security-Policy: sandbox; default-src 'none'`).
5. Strict shared golden schema contract verification against all 9 fixtures in `api/schema/fixtures/*.json` (`D-11`).

Strict file ownership observed: ONLY files under `internal/api/` plus this report were created; zero edits to `go.mod`, `go.sum`, `internal/webui/`, `api/schema/`, `docs/specs/00-decisions.md`, or any lower package; zero SQL `UPDATE` statements (`N-04`/`D-18`); zero repo data artifacts (`N-07`/`N-08`).

---

## 2. Files Created

| File | Purpose |
|---|---|
| `internal/api/dto.go` | Complete camelCase wire DTO catalog matching `api/schema/contract.json`, all 9 golden fixtures, and `web/src/api/schemas.ts`, including strict leak-free `BlindPairDTO` (`F-13`), unified `WSEventEnvelope` + all 12 event payloads, canonical `ErrorCode` constants, and non-nil slice conversion helpers. |
| `internal/api/middleware.go` | Fail-closed security middleware chain (`SecurityHeaders`, exact `Host`/`Origin`, Bearer-before-Fetch-Site `M-10`, browser CSRF `Sec-Fetch-Site`, cookie/Bearer constant-time auth, 8 MiB / 50 MiB body caps), sliding-window brute-force limiter (`429`), `ErrorEnvelope` writer, and comprehensive `mapDomainError` mapper. |
| `internal/api/ws.go` | Pure-Go `WSHub` (`github.com/coder/websocket`): single-use 30 s WS tickets, timer-guarded 2,000 ms auth deadline sending genuine RFC 6455 close code **`4401`** before teardown, unified `auth_ok` / `resync_required` / live event envelopes, 1,000-event ring buffer replay, and `TelemetryHook() engine.TelemetryHook`. |
| `internal/api/server.go` | `Dependencies`, `SessionFile`, `Server`, `NewServer`, `Start` (`tcp4` `127.0.0.1:0`, atomic `0600` `session.json`, default lenses init, `#code` bootstrap URL), `Close`, `NewBootstrapCode`, `SessionToken`, complete route registration, and embedded `internal/webui` static SPA handler. |
| `internal/api/handlers_system.go` | §4.1 handlers: `GET /api/health` (`INF-12` doctor checks + `INF-14` capabilities), `POST /api/auth/exchange`, `POST /api/auth/ws-ticket`, `GET /api/audit`, `GET /api/runners`, `GET /api/environments`, `GET /api/secrets/status` (booleans ONLY, `N-08`), `PUT/DELETE /api/secrets/{provider}`, and `POST /api/emergency-stop` (+ `/api/runs/emergency-stop`, `INF-04`). |
| `internal/api/handlers_projects.go` | §4.2 handlers: `GET/POST /api/projects` (`409 REMOTE_BACKUP_CONSENT_REQUIRED`), `POST /api/projects/{projectId}/versions/import` (`409 CLASS_ELEVATION_CONFIRM_REQUIRED`), `POST/GET /api/projects/{projectId}/versions`, `GET /api/versions/{versionId}`, `POST /api/changes`, and `GET /api/diffs/synchronized` (combining `diff.BuildSyncedDiffBundle` + `trace.CompareDivergenceWithTexts` + verdict delta & `D-09` confounds). |
| `internal/api/handlers_experiments.go` | §4.3–§4.5 handlers: cases, scenarios, playground runs, experiment estimate/create/list/detail/start/resume/cancel, CSV/JSON/script-free `shareable`-only HTML exports (`F-15`, `INF-16`, `D-12`), runs/timeline/context/divergence/artifacts, sandboxed raw artifacts (`RT-03`), and server-masked single-use Blind Pairwise Voting (`F-13`). |
| `internal/api/handlers_extensions.go` | §4.6–§4.7 handlers: guides & 3-layer compose, isolated reviews, lenses, multi-model analyses, claims & follow-up linking, `GET/POST /api/rule-evidence` (query params supporting slash-containing rule IDs), `GET /api/search/history`, plugin scan/install/disable/reenable/revoke/catalog/invoke, publish package/GitHub/live-client, tutorial list/detail/import/check/export-step, backup run/verify, and cloud sync (`403 RLS_DISABLED`). |
| `internal/api/contract_test.go` | `TestContractGoldenSchemas` strictly decoding ALL 9 fixtures in `api/schema/fixtures/*.json` + all 12 WS event payloads with `DisallowUnknownFields()`, exact JSON round-trip equality, and negative `BlindPairDTO` leak assertions. |
| `internal/api/security_test.go` | `TestRT01_AuthBootstrapReplayExpiryRateLimitAndSession0600`, `TestRT02_DNSRebindingCSRFFetchSiteZeroCORSAndWS4401`, `TestRT03_RawArtifactSandboxCSPAndStaticSPA`, and `TestAppendOnlyZeroSQLUpdates`. |
| `internal/api/api_test.go` | `TestBlindVoteZeroArmLeakAndSingleUseReplay`, `TestExportCSVJSONAndShareableHTML`, and comprehensive `TestEndToEndAPIWorkflows`. |

---

## 3. Key Types & Interfaces Implemented

- **`Dependencies`**: wires `*store.Store`, `*egress.Gate`, `*secrets.Store`, `*runners.Registry`, `*engine.Engine`, `*plugins.Host` / `plugins.PluginInvoker`, `*tutorial.Manager`, `ReviewLLM`, `AnalyseLLM`, `GitHubClient`, `SyncRemote`, `SyncObjects`, `DriveUploader`, `CatalogPath`, `DataDir`, `Version`, `StaticFS`, `RemoteBackupActive`, `OfflineMode`, plus clock/TTL test hooks.
- **`Server`**:
  - `NewServer(deps Dependencies) (*Server, error)`
  - `(*Server).Start(ctx context.Context) (addr string, bootstrapURL string, err error)`
  - `(*Server).Close(ctx context.Context) error`
  - `(*Server).NewBootstrapCode() string` / `SessionToken() string` / `Addr() string` / `Port() int` / `Hub() *WSHub`
- **`WSHub`**:
  - `NewWSHub(sessionID string, authDeadline, ticketTTL time.Duration, clock func() time.Time) *WSHub`
  - `IssueTicket() (string, time.Time)` / `ConsumeTicket(string) bool`
  - `Publish(eventType string, payload any) WSEventEnvelope`
  - `TelemetryHook() engine.TelemetryHook`
  - `HandleWS(w http.ResponseWriter, r *http.Request, expectedHost string)` / `Close()`

---

## 4. Tests Run & Results

- `go vet ./internal/api` — **PASS**
- `go test -race -count=1 -v ./internal/api` *(executed with loopback TCP enabled)* — **100% PASS** (8/8 top-level suites, 17/17 with subtests):
  - `TestContractGoldenSchemas` (all 9 fixtures in `api/schema/fixtures/*.json` + all 12 WS event payloads + negative `F-13` leak checks) — **PASS**
  - `TestRT01_AuthBootstrapReplayExpiryRateLimitAndSession0600` (`0600` `session.json`, `#code` exchange, `HttpOnly; SameSite=Strict` cookie, replay -> `401`, expiry -> `401`, brute-force -> `429 RATE_LIMIT_EXCEEDED`, cleanup on `Close`) — **PASS**
  - `TestRT02_DNSRebindingCSRFFetchSiteZeroCORSAndWS4401` (bad `Host` -> `403`, foreign `Origin` -> `403`, `Sec-Fetch-Site: cross-site` & missing `same-origin` -> `403`, Bearer CLI without `Sec-Fetch-Site` -> `201`, zero CORS headers, WS timeout/bad-ticket/replayed-ticket close **`4401`**, unified `auth_ok`, live stream, `resume` replay, ring overflow -> unified `resync_required`) — **PASS**
  - `TestRT03_RawArtifactSandboxCSPAndStaticSPA` (`testdata/fixtures/security/xss_artifact.html` served with `Content-Disposition: attachment` + `Content-Security-Policy: sandbox; default-src 'none'`, traversal/`private/` refused, embedded `internal/webui` `GET /` & `/favicon.svg` with `default-src 'self'`) — **PASS**
  - `TestBlindVoteZeroArmLeakAndSingleUseReplay` (`F-13`: raw JSON verified zero `arm`/`versionId`/`shownFirst`/`runId`/`label`/secret labels, single-use replay rejected, server-side `shown_first` vote resolution) — **PASS**
  - `TestExportCSVJSONAndShareableHTML` (`F-15`, `INF-16`, `D-12`: shareable CSV/JSON/script-free HTML, redacted HTML -> `403 SHAREABLE_ONLY_REQUIRED`, redacted share without redactor -> `403 REDACTION_FAILED`, redacted share with redactor -> `200`, local-only share -> `403 EGRESS_DENIED`) — **PASS**
  - `TestEndToEndAPIWorkflows` (all major REST + live WS workflows across projects, `D-10b`/`D-10f` 409 gates, synced diff, cases/scenarios/playground/experiments, `F-09`/`D-09` gates, timeline/context/divergence, guides/reviews cache/analyses/claims/slash `rule-evidence`/history search, `N-08` boolean-only secrets, `INF-04` emergency stop, plugin scan/install/lifecycle, publish package/GitHub/live-client, backup/verify, cloud sync `403 RLS_DISABLED` -> `200`, tutorial export-step -> import) — **PASS**
  - `TestAppendOnlyZeroSQLUpdates` (`N-04`/`D-18`) — **PASS**
- `CGO_ENABLED=0 go test -count=1 ./internal/api` — **PASS** (`N-06` Pure Go verified)

---

## 5. Handoff Notes for Downstream Waves (`Wave 4 cmd/zoorompt` & `Wave 5 QA`)

1. **`cmd/zoorompt` (`serve` subcommand, Wave 4)**:
   - Construct `api.NewServer(api.Dependencies{...})` with `Store`, `Gate` (wired with `&plugins.HostRedactorAdapter{Host: pluginHost}` when a redactor is installed), `Secrets`, `Runners`, `Engine`, `Plugins`, `Tutorial`, `ReviewLLM` / `AnalyseLLM` adapters wrapping `runners.DirectModelClient`, `DataDir`, and `Version`.
   - Call `addr, bootstrapURL, err := srv.Start(ctx)`: `Server` automatically wires `srv.Hub().TelemetryHook()` into `Engine`, mounts `webui.DistFS()` at `/`, binds `127.0.0.1:0`, writes `0600` `<DataDir>/session.json`, and prints/opens `bootstrapURL`.
   - On `SIGINT`/`SIGTERM`, call `srv.Close(shutdownCtx)` so `session.json` is cleanly removed and all WS clients close cleanly.
2. **CLI / Electron Callers**:
   - Read `<DataDir>/session.json` (`0600`) and pass `Authorization: Bearer <token>` (without needing `Sec-Fetch-Site` headers, `M-10`).
   - Both `POST /api/emergency-stop` and `POST /api/runs/emergency-stop` are registered for CLI/UI interoperability (`INF-04`).
3. **Wave 5 QA Note**:
   - Real loopback `127.0.0.1` HTTP & WebSocket tests (`RT-01`–`RT-03`) require loopback socket connect permissions when run inside a restricted macOS sandbox.
   - `go.mod` still lists `github.com/coder/websocket` with `// indirect` since Wave 3C does not edit `go.mod`; Wave 4 (`cmd/zoorompt`) can run `go mod tidy` once the final binary imports all packages.
