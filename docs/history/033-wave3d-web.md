# 033. Wave 1.2 Track 3D — Local Web UI Workbench (`web/`)

- **Wave / Track**: Wave 1.2 / Track 3D (`web/`)
- **Date**: 2026-12-22
- **Governing Specs**: `DESIGN.md`, `PRODUCT.md`, `docs/architecture/06-lld-frontend-and-verification.md`, `docs/specs/05-api-contract.md`, `api/schema/contract.json`, `docs/history/014-wave1e-schema.md`, `docs/decision/ADR-002`, `docs/decision/ADR-004`

---

## 1. Task Received

Implement the complete local-first Web UI workbench under `web/` using Vite + React 19 + TypeScript (strict) + CodeMirror 6 (`@codemirror/merge`) + discriminated-union reducers + Zod validated against all 9 shared golden fixtures in `api/schema/fixtures/`, strictly obeying CSP `default-src 'self'` (`N-01`, `N-10`, `V-19`), `DESIGN.md` OKLCH adaptive Light/Dark craft & canonical `C-2` pawprint branding (`V-20`), `#code` fragment stripping before mount (`D-18`, `RT-01`), opaque `<iframe sandbox="">` & hostile `uiCards[]` sanitization (`RT-03`), server-masked Blind Pairwise Voting (`F-13`), and strict file ownership (`web/` + `docs/history/033-wave3d-web.md` only; `vite.config.ts` `build.outDir = "dist"`).

---

## 2. Files Created

### Toolchain & Build (`web/`)
- `web/package.json` — Exact pinned deps (`react@19.3.1`, `react-dom@19.3.1`, `zod@3.25.76`, `@codemirror/{view,state,lang-markdown,merge,language,commands}`) and devDeps (`vite@6.4.6`, `@vitejs/plugin-react@4.7.0`, `typescript@5.9.3`, `vitest@3.2.7`, `@types/{react,react-dom,node}`); scripts: `dev`, `build`, `typecheck`, `test`
- `web/package-lock.json` — Generated via `npm install --ignore-scripts` (`ADR-004`)
- `web/.gitignore` — Ignores `node_modules/`, `dist/`, `*.tsbuildinfo`
- `web/tsconfig.json` — Strict TypeScript ES2022 + bundler resolution
- `web/vite.config.ts` — Builds static hashed assets into `web/dist` (manual chunks for `codemirror` & `zod`, `assetsInlineLimit: 0`)
- `web/public/favicon.svg` — Canonical `C-2` 4-toe architectural prompt footprint favicon (self-hosted, zero `data:` needed)
- `web/index.html` — Zero inline `<script>`, zero external URLs, `referrer=no-referrer`

### Design System & Styles (`web/src/styles/`)
- `web/src/styles/tokens.css` — Exact `DESIGN.md` OKLCH Light & Dark palette (`prefers-color-scheme` + `data-theme="light"|"dark"` override), 9-segment Context Ledger palette (`F-47`), 6-step type scale, concentric radii (`12/8/6/4px`), monochrome primary CTAs (`#141416` / `#F2F2F4`), `150ms ease-out-quart` motion
- `web/src/styles/layout.css` — 4-Zone Chrome proportions (`40px` TopBar, `56px<->212px` NavRail, `232px` Explorer, `328px` Inspector, `26px` Strip), hairline tables, CodeMirror 6 + MergeView theming, Centre Change-Unit Spine, Cartographic Decision Timeline, zero box-in-box, zero inline `style` attributes in JSX

### Wire Contract, Auth & State Machines (`web/src/api/`, `web/src/state/`)
- `web/src/authBootstrap.ts` — Synchronous `extractAndStripAuthCode(location, history)` stripping `#code` via `history.replaceState` before mount/fetch (`D-18`, `RT-01`)
- `web/src/main.tsx` — Calls `extractAndStripAuthCode` synchronously before mounting `<App />`
- `web/src/api/schemas.ts` — Strict `.strict()` Zod schemas matching all `$defs` in `api/schema/contract.json`, including leak-proof `BlindPairDTOSchema` (`F-13`), conditional `UICardDTOSchema` (`RT-03`), and unified 12-event `WSEventEnvelopeSchema` (`{ type, seq, at, payload }`)
- `web/src/api/client.ts` — Typed REST `ZooromptClient` (`credentials: "same-origin"`, `cache: "no-store"`, zero URL tokens, Zod response parsing, typed `ApiError` handling `409`/`403`/`401` envelopes)
- `web/src/api/ws.ts` — `ZooromptWSClient` sending `{"type":"auth","ticket":...}` immediately on open, tracking monotonic `seq`, reconnecting with fresh `POST /api/auth/ws-ticket` + `{"type":"resume","lastSeq":N}`, and triggering REST refresh on `resync_required`
- `web/src/state/bootReducer.ts` — Exhaustive discriminated-union boot/auth state machine (`boot_extract_code` → `exchanging_cookie` → `ws_authenticating` → `ready` | `reconnecting` | `auth_error`) + `isWorkspaceAuthorized` gate
- `web/src/state/workspaceReducer.ts` — Discriminated-union workbench reducer: state-aware entry (`resolveInitialNav`: `<=1` version → `editor`, `>=2` versions or `>=1` experiment → `timeline`), 7 nav destinations, collapsible rail/explorer/inspector, theme, `⌘K` palette, blind modal, `INF-14` offline mode, live WS event & `INF-04` emergency stop telemetry
- `web/src/state/demoFixtures.ts` — Anonymized synthetic `sample-chart-skill` fixtures (`N-07`/`N-08` compliant, zero external URLs)

### 4-Zone Chrome & Security Components (`web/src/components/`)
- `web/src/components/BrandMark.tsx` — Exact canonical `C-2` 4-toe pawprint `BrandMark`, `VerifiedStamp`, and `BrandLockup`
- `web/src/components/Icons.tsx` — Self-hosted minimalist `1.5px` inline SVG icons
- `web/src/components/TopBar.tsx` — 40px top bar (Brand / Project / DataClass Lock / Runner / Cost / `⌘K` / `⌘B` / `⌘I` / Theme / `Local / Keyless` chip)
- `web/src/components/UnifiedNavRail.tsx` — Collapsible `56px <-> 212px` rail with canonical 6 lifecycle items (`⌘1`–`⌘6`) + bottom `Settings` (`⌘,`) + `⌘\` toggle
- `web/src/components/SecondaryExplorer.tsx` — 232px explorer (`⌘B`): files, immutable version lineage, cases/scenarios, experiments, `F-24` sentence history search
- `web/src/components/RightInspector.tsx` — 328px inspector (`⌘I`): Context Ledger (`F-47`), Step Detail drawer, Layered Guide Review (`F-16`–`F-19`), Claims & Rule Evidence (`F-20`–`F-23`, `F-34`), Declarative `uiCards[]` (`F-41`)
- `web/src/components/BottomTelemetryStrip.tsx` — 26px telemetry bar (WS state, `seq`, active slot, Emergency Stop `⌘.`, audit count)
- `web/src/components/CommandPalette.tsx` — `⌘K` command & `F-24` sentence history palette (`INF-13`)
- `web/src/components/ContextLedgerPanel.tsx` — `F-47` Turn `1..T` 9-segment SVG stacked bar, cache savings, `private/` exclusion badge, hash fingerprints
- `web/src/components/SandboxedArtifactFrame.tsx` — Opaque `<iframe sandbox="" referrerPolicy="no-referrer" srcDoc={...} />` (`N-10`, `RT-03`)
- `web/src/components/DeclarativeUICards.tsx` — Script-free host renderer with `sanitizeCardText` / `sanitizeUICard` / `parseSafeMarkdownInline` stripping `<script>`, `<img>`, event handlers, and external/executable URLs (`F-41`, `RT-03`)

### All 7 Workbench Views & Shell (`web/src/views/`, `web/src/App.tsx`)
- `web/src/views/EditorPlaygroundView.tsx` — `⌘1` Editor (real CodeMirror 6 Markdown + inline LSP diagnostics + immutable child version save `F-03` + Cases/Experiments creator with `INF-05` Fisher power calculator) & `⌘2` Isolated Playground (`F-38`, `F-39`)
- `web/src/views/SyncedDiffTimelineView.tsx` — `⌘3` real CodeMirror 6 `MergeView` (`@codemirror/merge`) + Centre Change-Unit Spine with `INF-10` noise filters + Cartographic 6-step Visual Decision Timeline with Arm A vs B First Divergence (`"여기서 달라짐"`) jump + synchronized Output/Context Diff + CSV/JSON/script-free HTML Export (`F-14`, `F-15`, `F-40`, `F-47`, `INF-16`)
- `web/src/views/BlindVoteModal.tsx` — `F-13` Server-masked Left vs Right modal (`1`/`2`/`T`/`Esc` shortcuts, zero arm/version labels in DOM)
- `web/src/views/PluginsGuardView.tsx` — `⌘4` Commit-pinned catalog, Install Guard scanner & Risk Report, Trust Tiers, approve/disable/reenable/revoke (`F-28`, `F-41`, `F-49`), Rule Evidence table (`F-34`)
- `web/src/views/PublishView.tsx` — `⌘5` Cross-vendor packager (`claude-plugin`, `codex-skill`, `agy-plugin`, `F-42`), `shareable`-only GitHub PR/Tag/Release (`F-43`) with `VerifiedStamp`, Live Client read-only check & opt-in install with undo preview (`F-44`)
- `web/src/views/TutorialsView.tsx` — `⌘6` Model-tagged Git workshop loader (`common`/`vendor`/`model`), starter editor, tool approval gate, isolated graded check, verified answer diff, `F-46` experiment-to-step export (`F-45`, `F-46`)
- `web/src/views/SettingsSecurityView.tsx` — `⌘,` Keychain boolean status & key update (`N-08`, clears input immediately, never echoes keys), Runners & Loopback Ollama (`F-48`), `INF-12` Doctor Checks, Backup/Restore Verify (`F-26`), Cloud RLS Sync (`F-27`), Egress Audit log, Emergency Stop (`INF-04`)
- `web/src/App.tsx` — Unified 4-Zone Chrome Shell, boot gate, keyboard shortcuts (`⌘1`–`⌘6`, `⌘,`, `⌘\`, `⌘B`, `⌘I`, `⌘K`, `⌘.`), WS event dispatch, and typed `409`/`403` error surfacing

### Automated Tests (`web/src/`)
- `web/src/api/schemas.test.ts` — 17 tests validating ALL 9 golden fixtures under `api/schema/fixtures/*.json`, strict negative leak assertions (`BlindPairDTOSchema`, `WSEventEnvelopeSchema`, `UICardDTOSchema`, `PluginScanReportDTOSchema`, `ULIDSchema`), REST `credentials: "same-origin"` + `403` envelope handling, and WS `auth` + `seq` + `resume` reconnect protocol
- `web/src/state/reducers.test.ts` — 13 tests validating `#code` fragment stripping, `bootReducer` transitions, state-aware entry (`<=1` vs `>=2` versions), rail/explorer/inspector/theme reducers, `INF-14` offline degradation, WS event & `INF-04` Emergency Stop updates, `INF-05` Fisher power calc, `INF-10` noise filters, `RT-03` hostile `DeclarativeUICards` sanitizer, `N-10` opaque `SandboxedArtifactFrame`, `F-13` zero-arm-leak `BlindVoteModal`, and `V-20` `C-2` `BrandMark` & 7-destination `UnifiedNavRail`

---

## 3. Key Types & Interfaces Implemented

- **Wire DTOs (`web/src/api/schemas.ts`)**: `ErrorEnvelope`, `AuthExchangeResponse`, `HealthResponse`, `ProjectDTO`, `VersionDTO`, `ChangeUnitDTO`, `SyncedDiffBundleDTO`, `TraceStepDTO`, `RunTimelineDTO`, `ContextSegmentDTO`, `RunContextTurnDTO`, `RunContextLedgerDTO`, `BlindPairDTO`, `PluginScanReportDTO`, `UICardDTO`, `RuleEvidenceSummaryDTO`, `WSEventEnvelope` (12-variant discriminated union), `WSClientMessage` (`auth` | `resume`).
- **State Machines**: `BootState` / `BootAction` (`web/src/state/bootReducer.ts`), `WorkspaceState` / `WorkspaceAction` / `NavDestination` / `ThemeMode` / `InspectorTab` (`web/src/state/workspaceReducer.ts`).
- **Security Primitives**: `extractAndStripAuthCode` (`authBootstrap.ts`), `sanitizeCardText` / `sanitizeUICard` (`DeclarativeUICards.tsx`), `SandboxedArtifactFrame` (`sandbox=""`).

---

## 4. Tests Run & Results

All commands executed in `/Users/wm-it-25_0220/Work/github/lab/zoorompt/web`:

1. `npm run typecheck` (`tsc --noEmit`) — **PASS** (0 errors)
2. `npm test` (`vitest run`) — **PASS** (2 test files, **30 / 30 tests passed** in 400ms)
   - `src/api/schemas.test.ts`: 17 passed (all 9 golden fixtures + negative security + REST/WS protocol tests)
   - `src/state/reducers.test.ts`: 13 passed (boot/workspace reducers, `#code` stripping, `RT-03` card sanitizer, `N-10` sandbox iframe, `F-13` blind modal, `V-20` brand/rail parity)
3. `npm run build` (`vite build`) — **PASS** (87 modules transformed in 811ms; output in `web/dist/`):
   - `dist/index.html` (`0.76 kB`)
   - `dist/favicon.svg` (`0.91 kB`)
   - `dist/assets/index-*.css` (`29.64 kB`)
   - `dist/assets/zod-*.js` (`55.68 kB`)
   - `dist/assets/index-*.js` (`383.40 kB`)
   - `dist/assets/codemirror-*.js` (`540.32 kB`)
4. **CSP & Source Hygiene Audit (`V-19`)**:
   - `web/dist/index.html`: **0** inline `<script>` tags, **0** external font/script/image URLs.
   - `web/dist/assets/*.css`: **0** `http://` or `https://` URLs.
   - `web/src/`: **0** `dangerouslySetInnerHTML`, **0** `eval()`, **0** `new Function`, **0** inline `style={...}` attributes.

---

## 5. Handoff Notes for Downstream Waves

- **Wave 3.2 (`internal/api` & `internal/webui`)**:
  - Match the exact REST paths and JSON wire shapes in `api/schema/contract.json` & `web/src/api/client.ts` (note: `POST /api/auth/ws-ticket` returns `{ wsTicket, wsTicketExpiresAt }`, `GET /api/secrets/status` returns `{ providers: [{ provider, configured, storage? }] }`, `POST /api/runs/emergency-stop` handles `INF-04` global cancellation, and list endpoints return `{ items: [...], nextCursor?: string | null }`).
  - Ensure CSP `style-src 'self'` allows CodeMirror 6's runtime `CSSStyleSheet` adoption (CodeMirror 6 uses `style-mod` which prefers `adoptedStyleSheets` when supported; if testing older WebKit fallback, verify CSP doesn't block dynamic `<style>` or add nonce if needed — our own app HTML/CSS has zero inline styles!).
- **Wave 4 (`cmd/zoorompt`)**:
  - Run `cd web && npm run build` (or copy the verified `web/dist/*` built here) into `internal/webui/dist/` before `CGO_ENABLED=0 go build ./cmd/zoorompt` so `//go:embed all:dist` packages the complete SPA into the single Go binary.
- **Wave 5 (`QA-3`)**:
  - Execute `V-18`, `V-19`, `V-20`, and `V-21` directly against `web/` (`npm run typecheck && npm test && npm run build`) and the embedded Go binary.
