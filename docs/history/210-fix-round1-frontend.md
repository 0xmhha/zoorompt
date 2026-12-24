# Fix Round 1 Frontend: Layout, Schema & UX Defect Resolution

- **Date**: 2026-12-24
- **Branch**: `feat/usable-workbench-v1`
- **Role**: Fixer F2 (Frontend Layout, Schema & UX Round 1 Bug Fixer)
- **Source Audit**: `docs/history/208-qa-e2e-round1.md`

---

## 1. Defects Resolved

| ID | Defect Summary | Root Cause & Fix | Files Touched |
|---|---|---|---|
| **P0-1** | Built-in Tutorials rendered `0` workshops in UI | `WorkshopDTOSchema.workshopId` used `ULIDSchema` instead of `z.string().min(1)`, rejecting canonical slug IDs (`zoorompt-quickstart`, etc.), and `refreshSystemState` silently ignored rejected `Promise.allSettled` calls. Updated `WorkshopDTOSchema` & `TutorialProgressDTOSchema` to `z.string().min(1)` and added `console.warn` logging for all rejected `Promise.allSettled` results in `refreshSystemState` and `refreshRunnerDetails`. | `web/src/api/schemas.ts`, `web/src/App.tsx` |
| **P0-3** | Horizontal overflow (`1803px–1937px`) at `1440×900` pushing TopBar right controls & RightInspector off-screen | Added `grid-template-columns: minmax(0, 1fr); max-width: 100vw; overflow: hidden;` on `.app-shell`; constrained `.workbench-body`, `.main-stage`, `.topbar`, and flex children with `min-width: 0; overflow-x: hidden;`; sized `.explorer-pane` (`clamp(200px, 16vw, 232px)`) and `.inspector-pane` (`clamp(260px, 21vw, 304px)`) alongside `flex: 1 1 0; min-width: 0;` `.main-stage`; compacted TopBar controls (`+ New`, compact model option labels `opus (Latest)` / `sonnet (Latest)` / `neon-high` / `hydrogen-high`, compact mode toggle `간편` / `고급`, cost meter hidden when `$0/$0` in guided mode, layout preset hidden in guided mode, capped `<select>` widths `150px` / `110px` / `145px`). | `web/src/styles/layout.css`, `web/src/components/TopBar.tsx` |
| **P1-2** | Fresh boot landed on `tutorial:zoorompt-quickstart` Timeline instead of clean Welcome Editor | Separated user projects (`!p.name.startsWith("tutorial:")`) from internal tutorial sandboxes in `refreshSystemState` so fresh boot with 0 user projects keeps `activeProjectId = null` (landing directly on Editor Welcome Empty State). Grouped tutorial sandboxes under `<optgroup label="Tutorial Sandboxes">` at the bottom of the TopBar project selector. | `web/src/App.tsx`, `web/src/components/TopBar.tsx` |
| **P1-3** | Contradictory `Local / Keyless` amber chip shown on boot alongside healthy OAuth `claudecode` | Started `refreshRunnerDetails()` in parallel at the start of `refreshSystemState` and computed `effectiveOfflineMode` to suppress offline/keyless mode while `runnerDetailsLoading` is in progress or whenever any OAuth/local runner (`claudecode`, `antigravity`, `ollama`) or selected runner is ready (`available && authReady`), unless `--offline` (`ws.capabilities.offlineMode`) is explicitly enabled. Also passed `effectiveOfflineMode` to `RightInspector`. | `web/src/App.tsx` |
| **P2-1** | TopBar `shareable` privacy chip + `<HelpTip>` wrapped vertically & clipped | Replaced wrapping `.row` wrapper with `.privacy-chip-group` (`display: inline-flex; align-items: center; gap: 3px; flex-shrink: 0; white-space: nowrap;`) and applied `.topbar-inline-group` to the mode toggle + `<HelpTip>`. | `web/src/components/TopBar.tsx`, `web/src/styles/layout.css` |
| **P2-2** | Collapsed Left Rail plugin label clipped (`rompt Linte`) | Constrained `.nav-rail:not(.expanded) .nav-item .nav-label` and `.nav-rail:not(.expanded) .nav-plugin-item .nav-label` to `max-width: 48px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 10px; text-align: center;`. | `web/src/styles/layout.css` |
| **P2-3** | Glossary heading truncated (`"9-4 Verdict & Fisher Exact p"`) | Updated glossary card title in `WORKBENCH_GLOSSARY_ITEMS` to `"9-4 판정 & Fisher Exact p-value"` and enabled clean wrapping (`overflow-wrap: anywhere; word-break: keep-all; white-space: normal;`) on `.glossary-card .type-heading`. | `web/src/views/TutorialsView.tsx`, `web/src/styles/layout.css` |
| **P2-4** | `AgentConnectModal` FAIL banner wrapped red `.dot-fail` onto its own line | Replaced wrapping `.row` on PASS/FAIL status headers with `.runner-test-status-row` (`display: flex; align-items: flex-start; flex-wrap: nowrap; gap: 6px;`) with non-shrinking `.dot` aligned to line 1 and wrapping `strong`. | `web/src/components/AgentConnectModal.tsx`, `web/src/styles/layout.css` |
| **P2-5** | `SecondaryExplorer` showed `v2·edit` on 1-version project | Updated version lineage badge numbering to 1-indexed `v${idx + 1}·${origin}` from oldest/root version so a 1-version project (`v1-baseline`) renders `v1·edit`. | `web/src/components/SecondaryExplorer.tsx` |
| **P2-6** | TopBar execution runner `<select>` missing `aria-label` | Added explicit `aria-label="Execution runner"` to `#topbar-runner-select`. | `web/src/components/TopBar.tsx` |

---

## 2. Verification Results

- **Strict CSP check**: `grep -n "style="` across all modified TSX files → **0 matches** (zero inline styles).
- **TypeScript typecheck**: `npm --prefix web run typecheck` (`tsc --noEmit`) → **PASS**.
- **Frontend unit tests**: `npm --prefix web test` (`vitest run`) → **41 / 41 PASS** (`src/api/schemas.test.ts` 25/25, `src/state/reducers.test.ts` 16/16).
- **Production Vite bundle**: `npm --prefix web run build` → **PASS** (`1.00s`, zero errors).
