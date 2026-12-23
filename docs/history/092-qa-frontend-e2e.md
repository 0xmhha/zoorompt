# 092. Wave 5 QA-3 — Independent Frontend Build, Schema Contract, Design Parity & Single-Binary E2E Verification (`V-18`–`V-21`)

- **Role**: Independent Principal QA & CISO Verification Engineer (`QA-3`)
- **Date**: 2026-12-23
- **Branch**: `feat/phase1-foundation`
- **Scope**: `V-18` (TypeScript, Zod Contract & Production Build), `V-19` (Strict CSP `default-src 'self'` Asset Audit), `V-20` (`DESIGN.md` Senior Craft & `C-2` Brand Parity), `V-21` (Single-Binary Embedded E2E Smoke Test)
- **Governing Docs**: `docs/architecture/06-lld-frontend-and-verification.md`, `DESIGN.md`, `docs/design/brand/zoorompt-mark-{light,dark}.svg`, `docs/design/brand/zoorompt-stamp-verified.svg`, `docs/specs/05-api-contract.md`, `docs/specs/06-security-matrix-and-redteam.md`, `AGENTS.md`
- **Overall Verdict**: **GO** (**4 / 4 PASS** · **0 BLOCKER** · **0 MAJOR** · **4 MINOR / Informational observations**)

---

## 1. Executive Summary & Pass/Fail Matrix

| Check ID | Verification Domain | Status | Key Evidence |
|---|---|---|---|
| **V-18** | TypeScript, Zod Contract & Production Build | **PASS** | `npm run typecheck` (0 errors), `npm test` (30/30 passed across 2 suites), `npm run build` (87 modules -> `web/dist/`), `diff -rq web/dist internal/webui/dist` **100% byte-identical**, BOTH `web/src/api/schemas.test.ts` (17/17) and `internal/api/contract_test.go` (`TestContractGoldenSchemas`, 9/9 fixtures + 12/12 WS events) PASS |
| **V-19** | Strict CSP `default-src 'self'` Asset Audit | **PASS** | `internal/webui/dist/index.html` has **0** inline `<script>`/`<style>`/event-handlers and **0** remote URLs; `assets/*.css` has **0** `http(s):`/`@import`/`url()`; `assets/*.js` has **0** external asset fetches, `eval()`, or `new Function`; runtime server emits strict CSP + `no-store` + `nosniff` + `no-referrer` + zero CORS *(1 MINOR hardening note `M-QA3-01`)* |
| **V-20** | `DESIGN.md` Senior Craft & `C-2` Brand Parity | **PASS** | Exact OKLCH Light/Dark token parity (`prefers-color-scheme` + `data-theme`), exact 9-segment Context Ledger palette, monochrome primary buttons (`#141416`/`#F2F2F4`), 100% coordinate-identical `C-2` 4-toe pawprint + chevron SVG & byte-identical `favicon.svg`, `56px <-> 212px` Unified Rail (6 canonical items + Settings + `⌘\`), zero arm/version labels in `BlindVoteModal.tsx` *(3 MINOR craft notes `M-QA3-02`..`M-QA3-04`)* |
| **V-21** | Single-Binary Embedded E2E Smoke Test | **PASS** | `CGO_ENABLED=0 go build` pure-Go binary (`otool -L` Apple system libs only); `version`, `doctor`, `import`, `status` all exit 0; live `serve` binds `127.0.0.1:<random>`, `0600` `session.json` (cleaned on `SIGTERM`), serves byte-identical embedded SPA & `favicon.svg`, exchanges `#code` -> `HttpOnly; SameSite=Strict` cookie, passes **14/14 live REST + live WS `auth_ok` Zod contract checks**; `go test -race -count=1 -v ./cmd/zoorompt` **4/4 PASS**; all `/tmp` artifacts cleaned |

---

## 2. Detailed Check Evidence

### V-18 — TypeScript, Zod Contract & Production Build (**PASS**)

#### 2.1 Frontend Typecheck, Unit Tests & Production Build
Command:
```sh
cd web && npm run typecheck && npm test && npm run build
```
Observed results (exit code `0`):
- `tsc --noEmit`: **PASS** (0 diagnostics).
- `vitest run` (`v3.2.7`): **PASS** — **2 test files passed, 30 / 30 tests passed**:
  - `web/src/api/schemas.test.ts`: **17 / 17 PASS** (verifies all 9 golden fixtures in `api/schema/fixtures/`, strict `.strict()` negative security assertions on `BlindPairDTOSchema`, `WSEventEnvelopeSchema`, `UICardDTOSchema`, `PluginScanReportDTOSchema`, `ULIDSchema`, plus `ZooromptClient` `credentials: "same-origin"` and `ZooromptWSClient` ticket auth + `seq` resume).
  - `web/src/state/reducers.test.ts`: **13 / 13 PASS** (verifies synchronous `#code` fragment stripping, `bootReducer`, `workspaceReducer` state-aware entry, `INF-14` offline mode, `INF-04` emergency stop, `INF-05` Fisher power calc, `INF-10` noise filters, `RT-03` hostile `DeclarativeUICards` sanitizer, `N-10` opaque `<iframe sandbox="">`, `F-13` zero-arm-leak `BlindVoteModal`, and `V-20` `C-2` `BrandMark` & 7-destination `UnifiedNavRail`).
- `vite build` (`v6.4.6`): **PASS** (87 modules transformed in `1.46s`):
  - `dist/index.html` — `0.76 kB` (gzip `0.41 kB`)
  - `dist/assets/index-BIoOGELu.css` — `29.64 kB` (gzip `5.58 kB`)
  - `dist/assets/zod-CObnxPDW.js` — `55.68 kB` (gzip `12.75 kB`)
  - `dist/assets/index-CFaUbUv4.js` — `383.40 kB` (gzip `113.33 kB`)
  - `dist/assets/codemirror-DB4i-GUF.js` — `540.32 kB` (gzip `187.09 kB`)

#### 2.2 Embedded Bundle Byte-Identity Verification
Command:
```sh
diff -rq web/dist internal/webui/dist && echo "DIFF_IDENTICAL_OK"
```
Observed result: exit code `0`, zero diffs (`DIFF_IDENTICAL_OK`). All 6 embedded files match freshly compiled `web/dist/` byte-for-byte:
- `internal/webui/dist/index.html`
- `internal/webui/dist/favicon.svg`
- `internal/webui/dist/assets/index-BIoOGELu.css`
- `internal/webui/dist/assets/zod-CObnxPDW.js`
- `internal/webui/dist/assets/index-CFaUbUv4.js`
- `internal/webui/dist/assets/codemirror-DB4i-GUF.js`

#### 2.3 Go Side Golden Schema Contract Parity
Command:
```sh
go test -race -count=1 -v ./internal/api -run TestContractGoldenSchemas
```
Observed result: **PASS** (`1.714s`) — all 9 golden fixtures in `api/schema/fixtures/` verified with `json.Decoder.DisallowUnknownFields()` and exact round-trip JSON equality:
1. `auth_exchange.json` — PASS
2. `blind_pair.json` (+ negative leak guard for `arm`, `versionId`, `label`, `shownFirst`, `runId`) — PASS
3. `error_envelope.json` — PASS
4. `health.json` — PASS
5. `plugin_scan_report.json` — PASS
6. `rule_evidence.json` — PASS
7. `synced_diff_bundle.json` — PASS
8. `timeline_and_context.json` — PASS
9. `ws_events.json` (all 12 distinct event types decoded strictly) — PASS

---

### V-19 — Strict CSP `default-src 'self'` Asset Audit (**PASS**)

Audited every file in `internal/webui/dist/` plus `web/src/` and runtime HTTP headers in `internal/api/middleware.go`:

1. **`internal/webui/dist/index.html` (lines 1–18)**:
   - Inline `<script>` blocks: **0** (only `<script type="module" crossorigin src="/assets/index-CFaUbUv4.js"></script>`).
   - Inline `<style>` tags or `on*=` attributes: **0**.
   - External `http://` / `https://` `<link>`, `<script>`, `<img>`, or font CDN tags: **0**.
   - Sets `<meta name="referrer" content="no-referrer" />` and self-hosted relative paths only (`/favicon.svg`, `/assets/...`).
2. **`internal/webui/dist/favicon.svg` (lines 1–9)**:
   - Byte-identical to `docs/design/brand/zoorompt-mark-light.svg` (`diff -u` empty).
   - Only standard XML namespace `xmlns="http://www.w3.org/2000/svg"`; zero external URLs or `<script>` elements.
3. **`internal/webui/dist/assets/index-BIoOGELu.css`**:
   - Regex scan for `(https?:|@import|@font-face|url\()`: **0 matches** (`NONE`).
4. **`internal/webui/dist/assets/*.js` (`codemirror-*.js`, `index-*.js`, `zod-*.js`)**:
   - External CDN/font/script/image URLs (`fonts.googleapis`, `gstatic`, `unpkg`, `jsdelivr`, `cdnjs`): **0 matches**.
   - Dynamic code execution (`eval(`, `new Function`): **0 matches**.
   - All `http(s)://` substrings in built JS were manually inspected and confirmed to be **non-network static constants/regexes**:
     - `index-CFaUbUv4.js`: React 19 error message decoder URL string (`"https://react.dev/errors/"` inside `Error(...)`, never fetched) and W3C DOM namespace constants (`http://www.w3.org/2000/svg`, `http://www.w3.org/1998/Math/MathML`, `http://www.w3.org/1999/xlink`, `http://www.w3.org/XML/1998/namespace`).
     - `codemirror-DB4i-GUF.js`: Markdown URL autolink prefixing regex (`/^www\./.test(r)&&(r="https://"+r)`) and CodeMirror's built-in `.cm-highlightTab` `url('data:image/svg+xml,<svg xmlns="http://www.w3.org/2000/svg"...>')` inline data URI (no network request; permitted by `img-src 'self' data:`).
   - `web/src/` scan confirmed **0** `dangerouslySetInnerHTML`, **0** `eval()`, **0** `new Function`, **0** inline `style={{...}}`, and **0** `http(s)://` literals in production source (only synthetic XSS test strings inside `web/src/state/reducers.test.ts:249`).
5. **Runtime HTTP Security Headers (observed via live `curl -D -` against compiled binary)**:
   - `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self' ws://127.0.0.1:<port>; object-src 'none'; frame-ancestors 'none'; base-uri 'none'`
   - `Cache-Control: no-store`
   - `X-Content-Type-Options: nosniff`
   - `Referrer-Policy: no-referrer`
   - `Access-Control-Allow-*`: **absent** (zero CORS headers).
   - See MINOR observation `M-QA3-01` below regarding `style-src 'self' 'unsafe-inline'` (deliberate `B-06` CodeMirror 6 mitigation).

---

### V-20 — `DESIGN.md` Senior Craft & `C-2` Brand Parity (**PASS**)

Inspected `web/src/styles/tokens.css`, `web/src/styles/layout.css`, `web/src/components/BrandMark.tsx`, `web/src/components/UnifiedNavRail.tsx`, `web/src/components/TopBar.tsx`, `web/src/components/ContextLedgerPanel.tsx`, `web/src/App.tsx`, and `web/src/views/BlindVoteModal.tsx`:

1. **OKLCH Light & Dark Adaptive Palette (`web/src/styles/tokens.css`)**:
   - All 18 Light Mode and Dark Mode ground, surface, hairline, text, CTA, and semantic tokens match `DESIGN.md` §2 verbatim:
     - `--bg-canvas`: `oklch(0.972 0.004 80)` (Light) / `oklch(0.135 0.003 260)` (Dark)
     - `--bg-rail`: `oklch(0.952 0.005 80)` (Light) / `oklch(0.115 0.003 260)` (Dark)
     - `--bg-surface`: `oklch(1 0 0)` / `oklch(0.168 0.004 260)`
     - `--bg-elevated`: `oklch(1 0 0)` / `oklch(0.205 0.005 260)`
     - `--bg-hover`: `oklch(0.945 0.004 80)` / `oklch(0.235 0.005 260)`
     - `--border-hairline`: `rgba(18, 18, 20, 0.08)` / `rgba(255, 255, 255, 0.07)`
     - `--border-strong`: `rgba(18, 18, 20, 0.18)` / `rgba(255, 255, 255, 0.16)`
     - `--text-primary` / `--text-secondary` / `--text-muted`: exact OKLCH parity (`oklch(0.17 0.004 260)` / `oklch(0.935 0.003 260)`, avoiding pure `#FFF` OLED halation)
     - Monochrome primary buttons: `--action-primary-bg: #141416` (`#FAFAFA` fg) in Light Mode and `#F2F2F4` (`#0B0B0D` fg) in Dark Mode, with `inset 0 1px 0` top highlight (`tokens.css:79-82`, `144-147`, `210-213`).
     - Supports both OS `@media (prefers-color-scheme: dark)` (`:root:not([data-theme="light"])`) and explicit `html[data-theme="dark"]` / `html[data-theme="light"]` toggle (`App.tsx:114-121`).
2. **9-Segment Context Ledger Palette (`tokens.css:105-113`, `170-178`, `236-244`, `ContextLedgerPanel.tsx`)**:
   - Exact Light/Dark hex match for all 9 segments: `harness_system` (`#64748B`/`#7C8EA6`), `author_prompt` (`#2558B8`/`#6EA3F2`), `skill_body` (`#5B52A3`/`#9B94E3`), `tool_definitions` (`#1F7A7A`/`#56B4B4`), `harness_reminder` (`#B85D14`/`#E0A44B`), `user_input` (`#16794B`/`#4CC38A`), `assistant_history` (`#2B6B8F`/`#6BB0D6`), `tool_results` (`#7C4D8B`/`#B789C7`), `excluded_private` (outlined `#B82E28`/`#EC6A63` via `.ledger-swatch-private`).
   - Stacked bar renders in pure `<svg viewBox="0 0 1000 16">` without inline CSS `style` attributes.
3. **Canonical `C-2` 4-Toe Pawprint Brand Mark (`web/src/components/BrandMark.tsx`)**:
   - Exact SVG coordinate parity with `docs/design/brand/zoorompt-mark-light.svg` & `zoorompt-mark-dark.svg`: `viewBox="0 0 32 32"`, `rect x="1" y="1" width="30" height="30" rx="7.5"`, 4 rotated `ellipse` toes (`7.8,14.6@-18`, `13.1,9.6@-6`, `18.9,9.6@6`, `24.2,14.6@18`), central pad `path d="M10.2 21.8 ..."`, and carved `>` chevron `path d="M14.2 18.3 L17.9 20.5 L14.2 22.7" strokeWidth="2.1"`.
   - `VerifiedStamp` (`BrandMark.tsx:107-172`) matches `docs/design/brand/zoorompt-stamp-verified.svg` identically.
   - `internal/webui/dist/favicon.svg` is byte-identical (`FAVICON_EXACT_MATCH`) to `docs/design/brand/zoorompt-mark-light.svg`.
4. **Unified Collapsible Rail (`web/src/components/UnifiedNavRail.tsx`, `layout.css:379-473`)**:
   - Collapses/expands smoothly between `56px` (`--rail-width-collapsed`) and `212px` (`--rail-width-expanded`) in `150ms cubic-bezier(0.22, 1, 0.36, 1)`.
   - Exact 6 canonical lifecycle destinations in exact order: `Editor` (`⌘1`), `Playground` (`⌘2`), `Timeline` (`⌘3`), `Plugins` (`⌘4`), `Publish` (`⌘5`), `Tutorials` (`⌘6`).
   - Bottom utility group separated by `1px` hairline: `Settings` (`⌘,`) + Collapse/Expand toggle (`⌘\`, keyboard shortcut wired at `App.tsx:348-350`).
5. **Top Bar (`web/src/components/TopBar.tsx`)**:
   - Fixed `40px` (`--topbar-height`), `BrandLockup` (`22px`), project selector, monochrome `privacy-chip` with lock icon (`local-only`/`redacted`/`shareable`), conditional `Local / Keyless` chip (`INF-14`), runner/model switcher, `tabular-nums` cost/cap meter, `⌘K`, `⌘B`, `⌘I`, and Theme mode toggle (`auto`/`light`/`dark`).
6. **Blind Pairwise Modal (`web/src/views/BlindVoteModal.tsx`)**:
   - Strictly binds to `BlindPairDTO` (`pair.left`, `pair.right`). Renders `"Option Left"` (`1`) and `"Option Right"` (`2`), `Tie` (`T`), `Close (Esc)`.
   - Renders generated files exclusively inside `<SandboxedArtifactFrame sandbox="" referrerPolicy="no-referrer" />` (`N-10`, `RT-03`).
   - Verified **ZERO** arm labels (`Arm A`/`Arm B`), **ZERO** version IDs/labels (`v1`/`v2`), and **ZERO** `runId`/`shownFirst` strings anywhere in DOM or modal fetch path (`App.tsx:446-455`).

---

### V-21 — Single-Binary Embedded E2E Smoke Test (**PASS**)

#### 2.4 Pure-Go Build & Dynamic Library Audit
Commands:
```sh
CGO_ENABLED=0 go build -o /tmp/zoorompt-qa3 ./cmd/zoorompt
go version -m /tmp/zoorompt-qa3 | grep -E 'CGO_ENABLED|GOOS|GOARCH'
otool -L /tmp/zoorompt-qa3
```
Observed results:
- `build CGO_ENABLED=0`, `GOARCH=arm64`, `GOOS=darwin`.
- `otool -L` links ONLY macOS Apple system libraries (`/usr/lib/libSystem.B.dylib`, `/usr/lib/libresolv.9.dylib`, `CoreFoundation`, `Security`) — zero third-party or `libsqlite3` C linkage.

#### 2.5 CLI Subcommand Smoke Tests
Executed against isolated `/tmp/zoorompt-qa3-data`:
1. `/tmp/zoorompt-qa3 version` → `zoorompt 0.1.0 (darwin/arm64, go1.26.12)` (exit `0`).
2. `/tmp/zoorompt-qa3 doctor --data-dir /tmp/zoorompt-qa3-data --json` → `"ok": true` (`platform: PASS`, `data_dir_not_git: PASS`, `data_dir_mount: PASS`, `orphan_slots: PASS`) (exit `0`).
3. `/tmp/zoorompt-qa3 import --data-dir /tmp/zoorompt-qa3-data --project qa-smoke --class shareable --path testdata/fixtures/diff/v1 --label v1 --json` → exit `0`, created `projectId: "01MAGFT92A43MAPTDTT3QZK2AG"` and immutable skill `versionId: "3da8df217523537f893e08ca71711571b1495ff7941378bcfdcb8c77b4334099"` (`SKILL.md`, 610 B).
4. `/tmp/zoorompt-qa3 status --data-dir /tmp/zoorompt-qa3-data --json` → exit `0`, lists `qa-smoke` (`shareable`).

#### 2.6 Live Compiled Single-Binary `serve` E2E + Live Zod Contract Verification
Launched `/tmp/zoorompt-qa3 serve --data-dir /tmp/zoorompt-qa3-data --no-browser` (unsandboxed loopback):
- Bound ephemeral `127.0.0.1:52175` and emitted single-use `#code` bootstrap URL.
- Verified `/tmp/zoorompt-qa3-data/session.json` file permissions = `0600` (`N-03`, `RT-01`).
- `GET /` → HTTP `200`, body **byte-identical** to `internal/webui/dist/index.html`, strict CSP + `no-store` + `nosniff` + `no-referrer` + zero CORS.
- `GET /favicon.svg` → HTTP `200`, body **byte-identical** to `internal/webui/dist/favicon.svg`.
- `POST /api/auth/exchange` (with `Origin` + `Sec-Fetch-Site: same-origin`) → HTTP `200`, issued `Set-Cookie: zoorompt_sid=...; Path=/; HttpOnly; SameSite=Strict`.
- **14 / 14 live REST responses** from the compiled single binary (`/api/auth/exchange`, `/api/health`, `/api/projects` returning `qa-smoke`, `/api/projects/{id}/versions`, `/experiments`, `/cases`, `/scenarios`, `/releases`, `/api/runners`, `/api/secrets/status`, `/api/audit?limit=50`, `/api/plugins`, `/api/plugins/catalog`, `/api/tutorials`) returned HTTP `200` and passed strict `.strict()` Zod schema validation against `web/src/api/schemas.ts`.
- **Live WebSocket `/ws`** accepted `{"type":"auth","ticket":...}` and returned a valid `WSEventEnvelopeSchema` `auth_ok` frame (`{"type":"auth_ok","seq":0,"at":"...","payload":{"sessionId":"..."}}`).
- Clean `SIGTERM` teardown deleted `/tmp/zoorompt-qa3-data/session.json` (`SESSION_JSON_CLEANED_OK`).

#### 2.7 Go Race Test Suite (`cmd/zoorompt`)
Command (executed unsandboxed because macOS sandbox blocks loopback TCP dial):
```sh
go test -race -count=1 -v ./cmd/zoorompt
```
Observed results (`4.134s`, exit `0`):
- `TestCLI_Version` — **PASS** (`0.00s`)
- `TestCLI_DoctorCleanDirAndOrphanCleanup` — **PASS** (`0.09s`)
- `TestCLI_DoctorFailsInsideGitRepo` — **PASS** (`0.02s`)
- `TestCLI_ImportStatusAndUnifiedRuntimeEmbeddedWebUI` — **PASS** (`2.52s`)

#### 2.8 Temp Cleanup & Repo Hygiene (`N-07`, `N-08`)
- Executed `rm -rf /tmp/zoorompt-qa3 /tmp/zoorompt-qa3-data /tmp/zoorompt-qa3-*` and confirmed zero matching `/tmp/zoorompt-qa3*` files remain (`TMP_CLEAN_OK`).
- Repository tree scan confirmed **0** `*.db`, `*.db-wal`, `*.db-shm`, `blobs/`, `runs/`, `backups/`, or `session.json` artifacts inside the repo.
- Confirmed `diff -rq web/dist internal/webui/dist` remained 100% identical after all runs.

---

## 3. Findings Register (BLOCKER / MAJOR / MINOR)

- **BLOCKER**: None (`0`)
- **MAJOR**: None (`0`)
- **MINOR / Informational** (`4` non-blocking polish items):

| ID | Severity | Location | Finding | Recommended Follow-up |
|---|---|---|---|---|
| **M-QA3-01** | MINOR | `internal/api/middleware.go:59-64` | Main UI CSP uses `style-src 'self' 'unsafe-inline'; img-src 'self' data:` instead of bare `style-src 'self'` from `docs/specs/05-api-contract.md:22`. This was an intentional mitigation for pre-implementation Audit `B-06` (CodeMirror 6 `style-mod` dynamic stylesheet injection and `.cm-highlightTab` SVG data URI), and zero external origins are permitted (`script-src 'self'`, `font-src 'self'`, `connect-src 'self' ws://127.0.0.1:<port>`, `object-src 'none'`, `frame-ancestors 'none'`, `base-uri 'none'`). | Phase 2 hardening: optionally replace `'unsafe-inline'` with a per-request CSP nonce passed via `EditorView.cspNonce` if strict nonce-only CSS enforcement is desired. |
| **M-QA3-02** | MINOR | `web/src/styles/layout.css:32-34` | Dark-mode halation tracking lift (`letter-spacing: 0.005em`) only targets `html[data-theme="dark"] body`, so it is skipped when dark mode activates automatically via OS `@media (prefers-color-scheme: dark)` with `data-theme` unset (`auto`). | Mirror the rule inside `@media (prefers-color-scheme: dark) { :root:not([data-theme="light"]) body { letter-spacing: 0.005em; } }`. |
| **M-QA3-03** | MINOR | `web/src/components/BrandMark.tsx:25-31`, `web/src/styles/tokens.css:80` | In `variant="auto"` Light Mode, `BrandMark` uses `var(--action-primary-fg)` (`#FAFAFA`) for the paw fill rather than pure `#FFFFFF` as defined in `docs/design/brand/zoorompt-mark-light.svg` (2% lightness delta; Dark Mode `#0B0B0D` and `favicon.svg` are exact). | Optional: define `--brand-mark-fg: #FFFFFF` (Light) / `#0B0B0D` (Dark) if exact `#FFFFFF` parity is desired in `auto` mode. |
| **M-QA3-04** | MINOR | `web/src/styles/tokens.css:10-11` | `DESIGN.md` §3 mentions bundled self-hosted `.woff2` files under `web/src/assets/fonts/`, whereas `web/` uses a zero-remote local/system font stack (`Pretendard Variable`, `Geist Mono`, `JetBrains Mono`, `-apple-system`, `Apple SD Gothic Neo`, `SF Mono`, `ui-monospace`) matching `docs/architecture/06-lld-frontend-and-verification.md` §2.1 and keeping strict `font-src 'self'` with zero external requests and smaller binary size. | Acceptable for Phase 1; optionally bundle subsetted `.woff2` files in `web/src/assets/fonts/` in Phase 2 if guaranteed typography across fresh macOS installs without Pretendard/Geist Mono is prioritized over binary size. |

---

## 4. Final QA-3 Sign-Off

- **Checks Passed**: **4 / 4** (`V-18`, `V-19`, `V-20`, `V-21`)
- **Production/Test Files Modified**: **0** (strict QA read-only boundary preserved; only `docs/history/092-qa-frontend-e2e.md` written)
- **Verdict**: **GO**
