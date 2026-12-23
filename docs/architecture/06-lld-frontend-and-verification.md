# 06. Low-Level Design (LLD) — Web UI (`web/`), Shared Schema (`api/schema/`) & Master Verification Plan

> **Scope**: Detailed frontend architecture implementing [`DESIGN.md`](../../DESIGN.md), [`PRODUCT.md`](../../PRODUCT.md), [`docs/specs/05-api-contract.md`](../specs/05-api-contract.md), and [`docs/design/prototype/index.html`](../design/prototype/index.html), plus the **Master Post-Implementation Verification Matrix** for independent QA subagents.

---

## 1. Shared Wire Contract (`api/schema/`, Wave 1E, `D-11`, ADR-003)

```text
api/schema/
├── contract.json                # JSON Schema 2020-12 definitions for REST & WS DTOs
└── fixtures/
    ├── auth_exchange.json       # Golden POST /api/auth/exchange response
    ├── synced_diff_bundle.json  # Golden GET /api/diffs/synchronized response
    ├── timeline_and_context.json# Golden GET /api/runs/{id}/timeline & /context
    ├── blind_pair.json          # Golden GET /api/experiments/{id}/blind-pairs/next
    ├── plugin_scan_report.json  # Golden POST /api/plugins/scan response
    └── ws_events.json           # Golden WS event discriminated union frames
```

Both Go (`internal/api/contract_test.go`) and TypeScript (`web/src/api/schemas.test.ts`) validate against the exact same `api/schema/fixtures/*.json` files so wire drift fails CI immediately.

---

## 2. Web UI Architecture (`web/`, Wave 3D)

### 2.1 Stack & Hard Constraints (`D-03`, `D-11`, `N-01`, `N-10`)
- **Build**: Vite + React 19 + TypeScript (strict) + CodeMirror 6 (`@codemirror/view`, `@codemirror/state`, `@codemirror/lang-markdown`, `@codemirror/merge`) + Zod (`zod`).
- **CSP `default-src 'self'` Compliance**:
  - ZERO Google Fonts / CDN `<link>` tags, ZERO external `<script>`/`<img>` URLs, ZERO inline `<script>` or `eval()` in built HTML/JS!
  - Local font stack in CSS uses self-hosted/system fallbacks (`Pretendard Variable`, `-apple-system`, `Geist Mono`, `JetBrains Mono`, `ui-monospace`) with zero remote `@import`.
  - Bundled SVGs (`C-2` Paw Brand Mark from `docs/design/brand/zoorompt-mark-{light,dark}.svg` & verified stamp) inlined as React SVG components (zero external fetches).
- **Theme Parity (`DESIGN.md`)**:
  - OKLCH adaptive Light & Dark tokens in `web/src/styles/tokens.css` honoring `prefers-color-scheme` automatically + explicit `data-theme="light" | "dark"` toggle in Top Bar.
  - Strictly enforces 90/8/2 chromatic budget, monochrome primary CTAs (`#141416` light / `#F2F2F4` dark), zero box-in-box borders, zero pill soup, `tabular-nums` on all metrics.

### 2.2 Frontend Directory Structure

```text
web/
├── package.json
├── tsconfig.json
├── vite.config.ts                     # Builds cleanly into ./dist (copied to ../internal/webui/dist in Wave 4 so W1.2 has ZERO overlap with W3.2!)
├── index.html                         # Zero inline scripts, strict CSP compatible, inline SVG C-2 favicon
└── src/
    ├── main.tsx                       # Extracts & strips #code BEFORE React mount (D-18)
    ├── App.tsx                        # Unified 4-Zone Chrome Shell + State-Aware Entry + ⌘K Palette + ⌘\ Rail + ⌘B/⌘I
    ├── styles/
    │   ├── tokens.css                 # Exact OKLCH Light/Dark + 9-segment Context Ledger tokens (DESIGN.md)
    │   └── layout.css                 # 40px Top Bar, 56px<->212px Collapsible Rail, 232px Explorer, 328px Inspector, 26px Strip
    ├── api/
    │   ├── schemas.ts                 # Zod schemas matching api/schema/contract.json
    │   ├── schemas.test.ts            # Contract validation against ../../api/schema/fixtures/
    │   ├── client.ts                  # Typed REST client (credentials: 'same-origin', no secrets in URL)
    │   └── ws.ts                      # 2s ticket handshake + unified {type,seq,at,payload} + seq resume reconnect
    ├── state/
    │   ├── bootReducer.ts             # Discriminated union: boot_extract_code -> exchanging -> ws_auth -> ready | auth_error
    │   ├── workspaceReducer.ts        # Active project, nav (editor|playground|timeline|plugins|publish|tutorials|settings), railCollapsed, explorerOpen, inspectorOpen, theme, cost/run telemetry
    │   └── reducers.test.ts           # Deterministic state machine unit tests
    ├── components/
    │   ├── BrandMark.tsx              # C-2 4-Toe Architectural Prompt Footprint (Light/Dark + Verified Stamp + wordmark)
    │   ├── TopBar.tsx                 # 40px: Brand / Project / DataClass Lock / Runner / Cost / ⌘K / Theme / Offline Chip
    │   ├── UnifiedNavRail.tsx         # 6 Lifecycle Items (⌘1–⌘6) + Bottom Settings (⌘,) + ⌘\ Collapse/Expand (56<->212px)
    │   ├── SecondaryExplorer.tsx      # 232px (⌘B): Files, Version Lineage, Cases/Scenarios, Experiments, Sentence Search (F-24)
    │   ├── RightInspector.tsx         # 328px (⌘I): Context Ledger (F-47), Step Detail Drawer, Layered Guide Review (F-16–F-19), Analyses/Claims/Rule Evidence (F-20–F-23, F-34), Declarative uiCards[]
    │   ├── BottomTelemetryStrip.tsx   # 26px: WS status, active slot/run progress, Emergency Stop (⌘.), Audit count
    │   ├── CommandPalette.tsx         # ⌘K quick navigation, sentence history search & actions (INF-13)
    │   ├── ContextLedgerPanel.tsx     # F-47: Turn 1..T 9-segment stacked bar, cache savings, private/ badge
    │   ├── SandboxedArtifactFrame.tsx # N-10: opaque <iframe sandbox=""> (NO allow-scripts / allow-same-origin)
    │   └── DeclarativeUICards.tsx     # F-41: script-free host renderer (callout, metric-table, key-value, markdown-sanitized)
    └── views/
        ├── EditorPlaygroundView.tsx   # ⌘1 Editor & ⌘2 Playground: CodeMirror 6 + LSP diagnostics + Cases/Experiments creator (INF-05 power calc) + Isolated Playground (F-03, F-37, F-38, F-39)
        ├── SyncedDiffTimelineView.tsx # ⌘3 Timeline & Diff: CodeMirror MergeView + Centre Change-Unit Spine + INF-10 noise filters + Cartographic Decision Timeline & Arm A/B First Divergence + Export CSV/JSON/HTML (F-14, F-15, F-40, F-47)
        ├── BlindVoteModal.tsx         # F-13: Server-masked Left vs Right comparison (1/2/T shortcuts, ZERO arm names!)
        ├── PluginsGuardView.tsx       # ⌘4 Plugins: Catalog + 3-Layer Risk Report + Trust Tiers + Review/Revoke + Rule Evidence (F-28, F-34, F-41, F-49)
        ├── PublishView.tsx            # ⌘5 Publish: Cross-vendor packager + Shareable GitHub PR/Tag + Live Client check (F-42, F-43, F-44)
        ├── TutorialsView.tsx          # ⌘6 Tutorials: Model-tagged workshop steps + graded check + answer diff + export + UI tour (F-45, F-46)
        └── SettingsSecurityView.tsx   # ⌘, Settings: N-08 Keychain status, Runners & Loopback Ollama, Backup/Sync RLS, Egress Audit, Emergency Stop (⌘.)
```

### 2.3 Key Frontend State Machines & Security Rules
1. **Boot & Auth (`bootReducer.ts`, `D-18`, `RT-01`)**:
   - `main.tsx` reads `window.location.hash`, extracts `#code=...`, IMMEDIATELY executes `window.history.replaceState(null, "", window.location.pathname + window.location.search)` BEFORE mounting React or sending any network call.
   - Calls `POST /api/auth/exchange` → receives `HttpOnly` cookie + `wsTicket` → connects WS `/ws` → sends `{"type":"auth","ticket":...}` → transitions to `ready`.
   - Zero project/run API calls fire while state is not `ready`.
2. **State-Aware Entry (`PRODUCT.md`, `08-features-and-ux-spec.md`)**:
   - Project with `<= 1` version and `0` experiments opens `EditorPlaygroundView` (`⌘1`).
   - Project with `>= 2` versions or completed experiments opens `SyncedDiffTimelineView` (`⌘3`) directly.
3. **Blind Pairwise Vote (`BlindVoteModal.tsx`, `F-13`)**:
   - Renders ONLY `left` and `right` payloads from `/blind-pairs/next` (never fetches experiment run arms while modal is open). Keyboard shortcuts `1` (Left), `2` (Right), `T` (Tie).
4. **Opaque Sandbox (`SandboxedArtifactFrame.tsx`, `N-10`, `RT-03`)**:
   - HTML/SVG artifacts render inside `<iframe sandbox="" referrerPolicy="no-referrer" srcDoc={...} />` with empty `sandbox` attribute (disables scripts, same-origin access, forms, popups, top navigation).
5. **Offline / Keyless Graceful Mode (`INF-14`)**:
   - Reads `/api/health` + `/api/secrets/status` capabilities; shows subtle `"Local / Keyless"` status chip and explains why external LLM buttons are disabled while keeping Editor, Diff, Timeline, History Search, and Ollama fully usable.

---

## 3. Master Post-Implementation Verification Plan (Executed by Independent QA Subagents in Wave 5)

Every QA subagent verifies implemented code strictly against these design docs (`docs/architecture/00`–`06`) and records results under `docs/history/`:

### 3.1 QA-1 — Backend Functional, Schema & Conformance Verification
| Check ID | Command / Inspection | Mandatory Pass Criteria |
|---|---|---|
| **V-01** | `go vet ./...` | 0 warnings/errors across all 18+ packages |
| **V-02** | `go test -race -count=1 ./...` | 100% PASS with race detector enabled across every package |
| **V-03** | Migration & Parity Check (`internal/store`) | 40 SQLite tables == 40 Postgres tables, 40 `BEFORE UPDATE` triggers, 39 Postgres RLS tables (`audit` excluded) |
| **V-04** | Golden Fixtures Replay (`diff`, `trace`, `capture`, `grade`) | Exact match on all 4 golden fixture suites in `testdata/fixtures/` |
| **V-05** | Cross-Language Plugin Conformance (`internal/plugins`) | Real Python 3 linter + redactor + formatter subprocesses pass JSON-RPC 2.0 `Content-Length` lifecycle |
| **V-06** | Compile-Time Review Isolation (`F-18`) | AST import check confirms `internal/runners` & `internal/engine` have zero dependency on `internal/review` |

### 3.2 QA-2 — CISO Red-Team (`RT-01`–`RT-12`) & Non-Functional Invariants (`N-01`–`N-12`)
| Check ID | Target Invariant / Red-Team | Mandatory Pass Criteria |
|---|---|---|
| **V-07** | `N-06` Pure-Go Build | `CGO_ENABLED=0 go build ./cmd/zoorompt` succeeds; `go version -m` shows `CGO_ENABLED=0`; `otool -L` shows Apple system libs only |
| **V-08** | `N-04` Append-Only SQL | Codebase grep confirms ZERO `UPDATE ` SQL statements in `internal/` or `migrations/` (outside trigger definitions/comments) |
| **V-09** | `N-07` / `N-08` Repo Hygiene | `git status` & tree scan confirm ZERO `*.db`, `blobs/`, `runs/`, `backups/`, or live secret tokens anywhere in repo |
| **V-10** | `RT-01` & `RT-02` Auth / CSRF / WS | Replay/expired `#code` → `401`; bad `Host`/`Origin`/`Sec-Fetch-Site` → `403`; zero CORS; WS unauth closes `4401` ≤ 2 s |
| **V-11** | `RT-03` XSS, Sandbox & `uiCards[]` | `xss_artifact.html` served with `Content-Disposition: attachment` + `CSP: sandbox; default-src 'none'`; UI uses opaque `<iframe sandbox="">`; hostile `uiCards[]` strip `<script>` and external `<img>` URLs |
| **V-12** | `RT-04` & `RT-05` Proxy / Key Injection | Child CLI env never sees real API key; wrong proxy secret or disallowed path → `403` + `audit`; zero auth headers in blobs/DB/logs |
| **V-13** | `RT-06` & `RT-07` Prompt Injection | Nonce-delimited zero-tool judge resists `judge_prompt_injection.json`; fix scanner flags `malicious_candidate_fix.json` |
| **V-14** | `RT-08` & `RT-09` Plugin Security Guard | All 6 `malicious_plugin_manifests.json` + `runtimeCheck`/inline-eval bypasses blocked; 1-byte tamper → `-32008` quarantine; raw trace `host/readBlob` → `-32003`; outside-request LLM → `-32006`; data-class switch restarts process |
| **V-15** | `RT-10` Loopback Hook | DNS rebind (`93.184.216.34`), dual-stack leak, and HTTP 302 redirect all rejected + audited |
| **V-16** | `RT-11` Path & Tar-Slip Containment | Symlink to `private/` refused; Tar-Slip `../../etc/evil` archive rejected with 0 files written outside temp root |
| **V-17** | `RT-12` RLS & `shareable`-Only GitHub | 1 disabled RLS table (out of 39 synced tables) aborts sync with 0 rows sent; `redacted` cited experiment blocks GitHub publish with `403 SHAREABLE_ONLY_REQUIRED` |
| **V-17b** | `N-01`, `N-02`, `N-05`, `N-09` Architecture Audit | All outbound HTTP dials pass through `internal/egress`; 24-row policy matrix 100% green; cost cap pauses experiments; OS code isolated in `internal/osx` |

### 3.3 QA-3 — Frontend Build, Schema Contract, Design Parity & Embedded Binary Smoke
| Check ID | Verification | Mandatory Pass Criteria |
|---|---|---|
| **V-18** | TypeScript & Unit Tests (`web/`) | `npm run typecheck`, `npm test` (Zod contract against `api/schema/fixtures/` + reducer tests), `npm run build` all pass |
| **V-19** | Strict CSP Asset Audit | Built `internal/webui/dist/` contains ZERO external `http://`/`https://` CDN font/script/image URLs and ZERO inline `<script>` tags |
| **V-20** | `DESIGN.md` Visual & Brand Parity | `tokens.css` matches OKLCH Light/Dark tokens; `BrandMark.tsx` uses canonical `C-2` 4-toe pawprint SVG; Unified Collapsible Rail (`56px <-> 212px`, 6 items + Settings) present |
| **V-21** | Single-Binary Smoke Test | Built `CGO_ENABLED=0` binary serves embedded UI on `127.0.0.1:<random>`, exchanges `#code`, responds to `/api/health`, `/api/projects`, and runs `zoorompt doctor` cleanly |
