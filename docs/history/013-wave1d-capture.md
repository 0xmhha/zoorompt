# 013. Wave 1.2 Track 1D — Hardened `127.0.0.1` Capture Proxy & 9-Segment Context Ledger (`internal/capture`)

- **Date**: 2026-12-22
- **Sub-Wave / Track**: Wave 1.2 / Track 1D
- **Owned Paths**: `internal/capture/`, `docs/history/013-wave1d-capture.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet` + `go test -race -count=1 -v ./internal/capture` + `CGO_ENABLED=0` 100% PASS)

---

## 1. Task Received

Implement `internal/capture` delivering:
1. Hardened IPv4 loopback (`127.0.0.1:0`) streaming capture proxy (`F-06`, `F-47`, `D-18`, `RT-05`, `M-03`) with constant-time 256-bit per-run path-secret verification, raw path-traversal rejection, strict provider `(method, path)` allow-list, 16 MiB body cap, `egress.Gate` Row 24 + `INF-15` enforcement, outbound Keychain API-key injection (`api_key`, `api_key_helper`, `oauth`), TLS >= 1.2 + proxy-env isolation + 3xx redirect refusal, zero-buffer `http.Flusher` SSE streaming, and incremental SSE/JSON usage token parsing.
2. Per-turn 9-segment context ledger classifier (`F-47`) for Anthropic (`/v1/messages`) and OpenAI (`/v1/chat/completions`, `/v1/responses`), matching the golden contract in `testdata/fixtures/context/sample_messages_request.json` -> `expected_context_segments.json` and `api/schema/contract.json`.
3. Comprehensive unit, golden-fixture, `RT-05`, `D-18`, progressive SSE streaming, store commit integration, and `-race` concurrency tests.

---

## 2. Files Created / Modified

| File | Action | Purpose |
|---|---|---|
| `internal/capture/segments.go` | Created | Canonical 9-kind context classifier (`ClassifyAnthropicRequest`, `ClassifyOpenAIRequest`), `ContextSegment`, JSON sanitization stripping auth/cookie keys and dummy tokens, and SHA-256 hashing of `system_prompt` & `tools_schema`. |
| `internal/capture/proxy.go` | Created | Hardened `127.0.0.1:0` capture `Proxy`, `RunProxyRegistration`, `GenerateRunSecret`, `GenerateDummyAPIKey`, constant-time secret lookup, raw path-traversal guard, provider allow-list (`M-03`), outbound Keychain injection (`D-18`), `egress.Gate` authorization + `INF-15`, zero-buffer `http.Flusher` SSE streaming, and incremental usage parsing. |
| `internal/capture/segments_test.go` | Created | Golden fixture verification (`sample_messages_request.json` -> `expected_context_segments.json`), all 9 canonical segment kinds, Anthropic string/fallback-frontmatter cases, OpenAI Chat Completions & Responses API, sanitization, and invalid JSON rejection. |
| `internal/capture/proxy_test.go` | Created | Full `RT-05`, `D-18`, `INF-15`, `M-03`, and `F-47` integration tests on real `127.0.0.1` loopback TCP: allow-lists, wrong secrets, raw TCP traversal (`..`, `%2e%2e`, `//`), disallowed endpoints, >16 MiB `413`, live secret detection, 302 redirect refusal, progressive unbuffered SSE chunk synchronization, zero auth/cookie leakage across CAS blobs/DB/turns, OAuth & `api_key_helper`, `store.CommitRunAtomic` round-trip, and concurrent `-race` stress test. |
| `docs/history/013-wave1d-capture.md` | Created | This handoff report. |

*(Strict file ownership observed: zero edits to `go.mod`, `go.sum`, `internal/store/`, `internal/egress/`, `internal/secrets/`, `docs/specs/`, or any sibling track.)*

---

## 3. Key Types, Constants & Functions Implemented

### 3.1 Context Classifier (`internal/capture/segments.go`)
- **Constants**:
  - 9 canonical segment kinds (aligned with `api/schema/contract.json` `ContextSegmentKind`): `SegmentHarnessSystem`, `SegmentAuthorPrompt`, `SegmentSkillBody`, `SegmentToolDefinitions`, `SegmentHarnessReminder`, `SegmentUserInput`, `SegmentAssistantHistory`, `SegmentToolResults`, `SegmentExcludedPrivate`.
  - 4 canonical roles (`ContextSegmentRole`): `RoleSystem`, `RoleUser`, `RoleAssistant`, `RoleTool`.
- **Types**:
  - `ContextSegment{Kind, SourcePath, Cached, BlockCount, ToolCount, Role, SkillName, Bytes, EstTokens}`
- **Functions**:
  - `ClassifyAnthropicRequest(body []byte, excludedPrivate []string) (segments []ContextSegment, sysHash, toolsHash string, sanitizedMessages []byte, err error)`
  - `ClassifyOpenAIRequest(body []byte, excludedPrivate []string) (segments []ContextSegment, sysHash, toolsHash string, sanitizedMessages []byte, err error)`

### 3.2 Hardened Capture Proxy (`internal/capture/proxy.go`)
- **Constants & Errors**:
  - `MaxRequestBodyBytes = 16 << 20` (16 MiB)
  - Providers: `ProviderAnthropic` (`"anthropic"`), `ProviderOpenAI` (`"openai"`)
  - Auth modes: `AuthModeAPIKey` (`"api_key"`), `AuthModeAPIKeyHelper` (`"api_key_helper"`), `AuthModeOAuth` (`"oauth"`)
  - Production upstreams: `AnthropicUpstreamBaseURL` (`"https://api.anthropic.com"`), `OpenAIUpstreamBaseURL` (`"https://api.openai.com"`)
  - Sentinel errors: `ErrProxyNotStarted`, `ErrProxyClosed`, `ErrUpstreamNotAllowlisted`, `ErrRedirectRefused`
- **Types**:
  - `RunProxyRegistration{RunID, Secret, Provider, UpstreamBaseURL, AuthMode, APIKeySlot, DataClass, ExcludedPrivate, Sink}`
  - `Proxy`
- **Functions & Methods**:
  - `NewProxy(st *store.Store, gate *egress.Gate, sec *secrets.Store, allowTestUpstream bool) (*Proxy, error)`
  - `(p *Proxy) Start() (addr string, err error)` — strictly `net.Listen("tcp4", "127.0.0.1:0")` with direct `http.Handler` (no `ServeMux` path auto-cleaning).
  - `(p *Proxy) Addr() string`
  - `(p *Proxy) Close(ctx context.Context) error`
  - `(p *Proxy) RegisterRun(reg RunProxyRegistration) (baseURL string, err error)`
  - `(p *Proxy) UnregisterRun(runID string) (turns []store.RunContextTurn, sysPromptHash, toolsHash string)`
  - `GenerateRunSecret() (string, error)` — 256-bit `crypto/rand` hex.
  - `GenerateDummyAPIKey(provider string) string` — `sk-ant-zoorompt-dummy-<hex>` / `sk-zoorompt-dummy-<hex>` (verified zero `INF-15` false positives).

---

## 4. Tests Run & Results

- `go vet ./internal/capture` — **PASS**
- `go test -race -count=1 -v ./internal/capture` *(run with `BypassSandbox: true` for real `127.0.0.1` loopback TCP)* — **14/14 PASS** (all subtests PASS):
  - `TestGenerateDummyAPIKeyDoesNotTriggerINF15`
  - `TestProxyBindsStrictlyIPv4LoopbackAndValidatesUpstreamAllowlist` (`production_allowlist_blocks_loopback_and_arbitrary_hosts`, `test_mode_only_allows_127_0_0_1_loopback`)
  - `TestRT05_WrongSecretPathTraversalDisallowedEndpointsAndRedirectRefusal`
  - `TestD18_OutboundKeychainInjectionZeroHeaderLeakAndSSEProgressiveStreaming`
  - `TestOpenAIKeychainInjectionAndResponsesEndpoint`
  - `TestOAuthAndAPIKeyHelperModes`
  - `TestProxyTransportHardeningAndStoreCommitIntegration`
  - `TestSSEUsageParserFragmentedChunks`
  - `TestConcurrentRunsIsolationAndRaceSafety`
  - `TestClassifyAnthropicGoldenFixture`
  - `TestClassifyAnthropicAllNineSegmentKinds`
  - `TestClassifyAnthropicStringSystemAndFallbackFrontmatter`
  - `TestClassifyOpenAIChatCompletionsAndResponses` (`chat_completions`, `responses_api`)
  - `TestSanitizeMessagesStripsAuthAndDummyKeys`
  - `TestClassifyRejectsInvalidJSON`
- `CGO_ENABLED=0 go test -count=1 ./internal/capture` — **PASS**
- Import boundary check (`go list -f '{{.Imports}}' ./internal/capture`) — ONLY stdlib + `internal/egress`, `internal/secrets`, `internal/store`.
- Repo cleanliness check (`N-07`) — zero `*.db`, `blobs/`, `runs/`, or `backups/` files created in repo.

---

## 5. Handoff Notes for Downstream Waves

1. **Wave 2A (`internal/runners` — `ClaudeCodeRunner`, `ClaudeAPIRunner`, `OpenAIRunner`)**:
   - Start a single shared `*capture.Proxy` (with `allowTestUpstream=false` in production; `true` in unit tests using mock `httptest.Server` on `127.0.0.1`).
   - For each run: call `baseURL, err := proxy.RegisterRun(capture.RunProxyRegistration{...})`, pass `ANTHROPIC_BASE_URL=baseURL` (or `OPENAI_BASE_URL=baseURL`) and `ANTHROPIC_API_KEY=capture.GenerateDummyAPIKey("anthropic")` (for `api_key` mode per `D-18`, `RT-04`) in the child CLI's clean `cmd.Env`.
   - For direct API runners (`ClaudeAPIRunner`, `OpenAIRunner`) that call provider HTTP APIs directly rather than via a child CLI, call `capture.ClassifyAnthropicRequest` / `capture.ClassifyOpenAIRequest` directly to populate `store.RunContextTurn` with identical 9-segment `segments_json` and CAS hashes.
   - Pass `reg.Sink` to forward live `store.RunContextTurn` summaries to `EventSink.EmitContextTurn` -> WS `run.context_turn`.
   - On run completion/cancellation, call `turns, sysHash, toolsHash := proxy.UnregisterRun(runID)` to revoke the secret immediately and feed `turns` + `sysHash` + `toolsHash` directly into `store.CommitRunAtomic`.
2. **Query Parameters on Allow-Listed Endpoints**:
   - Safe provider query parameters such as Claude Code CLI's `POST /v1/messages?beta=true` are forwarded cleanly, while sensitive query keys (`api_key`, `key`, `token`, `access_token`, `authorization`) are stripped automatically.
3. **Zero-Leak Invariant (`RT-05`, `N-08`)**:
   - `egress.Gate.Prepare(..., SkipSecretScan: false)` runs `INF-15` BEFORE persisting CAS blobs or dialing upstream, so a live secret accidentally pasted into a prompt is blocked (`403 SECRET_DETECTED`) without touching disk or network.
   - `Authorization`, `x-api-key`, `Cookie`, and `Set-Cookie` are stripped from both request/response persistence and proxied cookies; real Keychain keys are revealed solely into the outbound request header right before `client.Do`.
