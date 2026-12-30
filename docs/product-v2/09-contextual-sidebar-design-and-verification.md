# Phase 3.1 UX Refinement — Context-Aware Secondary Sidebar (`SecondaryExplorer`) Design & Verification Spec

- **Status**: Author Approved (2026-12-30, 4-screen Light-mode preview suite approved)
- **Branch**: `feat/contextual-sidebar-ux`
- **Design Principle**: Miller's Law & Progressive Disclosure (matching Remix IDE / VS Code Activity Bar → Context-Specific Primary Side Bar behavior; eliminating cross-tab sidebar clutter and double-sidebar collisions)
- **Security & Build Invariants**: `N-07` (zero raw data/DB files in repo), `N-10` (strict CSP `style-src 'self' 'nonce-...'`, zero inline `style=` attributes), `D-21` (`web/dist` === `internal/webui/dist` 0 diff), `N-06` (`CGO_ENABLED=0` pure Go).

---

## 1. Problem Statement & Root Cause

Previously, `web/src/components/SecondaryExplorer.tsx` was rendered as a static, nav-unaware drawer displaying all 5 sections simultaneously (`FILES`, `VERSION LINEAGE`, `CASES & SCENARIOS`, `EXPERIMENTS`, and a 20-row `문장·단어 변경 이력` search list):

1. Switching across `editor`, `playground` (`A/B Lab`), `timeline`, and `playbook` kept identical widgets visible regardless of the active task, causing severe visual clutter and high cognitive load.
2. Once a user pressed `⌘B` (`TOGGLE_EXPLORER`), `userPinnedExplorer = true` caused the sidebar to bleed into utility views (`plugins`, `publish`, `tutorials`, `settings`, `plugin_panel`), colliding with their own 2-column layouts (double sidebar).
3. `문장·단어 변경 이력` rendered up to 20 rows unconditionally below a multi-row filter form, dominating over half of vertical screen height even in `Editor` and `A/B Lab`.

---

## 2. Target Architecture & Tab-by-Tab Widget Matrix

```mermaid
flowchart LR
    Rail["UnifiedNavRail (ws.nav)"] --> Gate{"navSupportsExplorer(nav)?"}
    Gate -- "false (plugins, publish, tutorials, settings, plugin_panel)" --> Hidden["Explorer Hidden (Zero Double-Sidebar)"]
    Gate -- "true (editor, playground, timeline, playbook)" --> Auto{"navAutoOpensExplorer(nav)?"}
    Auto -- "true (editor, playground, timeline)" --> Open["Open by default when projects > 0 (respects workspace pin)"]
    Auto -- "false (playbook)" --> AutoHide["Auto-collapsed full-stage (openable on demand via Cmd+B or Playbook pill)"]
    Open --> Config["getExplorerConfig(activeNav)"]
    AutoHide -- "user toggles Cmd+B" --> Config
```

### 2.1 Pure State Helpers (`web/src/state/workspaceReducer.ts`)

| Helper | Input (`NavDestination`) | Output | Rationale |
|---|---|---|---|
| `navSupportsExplorer(nav)` | `editor` \| `playground` \| `timeline` \| `playbook` | `true` | Core prompt-workbench zones with project-contextual navigation |
| `navSupportsExplorer(nav)` | `plugins` \| `publish` \| `tutorials` \| `settings` \| `plugin_panel` | `false` | Independent full-stage / internal 2-column views — **never** mount `SecondaryExplorer` |
| `navAutoOpensExplorer(nav)` | `editor` \| `playground` \| `timeline` | `true` | Auto-opens when `projects.length > 0` (unless user pinned workspace explorer closed) |
| `navAutoOpensExplorer(nav)` | `playbook` (and utility views) | `false` | Opens in spacious full-stage by default; user can explicitly toggle open on `playbook` via `⌘B` or Playbook header pill |

### 2.2 Workspace Pin & Navigation Invariants (`workspaceReducer.ts`)

Add `pinnedExplorerValue: boolean` (initial `false`) alongside existing `userPinnedExplorer: boolean`:

1. **`TOGGLE_EXPLORER`**:
   - If `!navSupportsExplorer(state.nav)`: **no-op** (never opens a stale sidebar on utility screens).
   - Otherwise: flips `explorerOpen = !state.explorerOpen`, sets `userPinnedExplorer = true`, `pinnedExplorerValue = !state.explorerOpen`, and `layoutPreset = "default"`.
2. **`SET_NAV` (`action.nav`)**:
   - If `!navSupportsExplorer(action.nav)` (utility nav): `explorerOpen = false` **unconditionally** (even when `userPinnedExplorer === true`, preventing pin bleed). `userPinnedExplorer` and `pinnedExplorerValue` are preserved for when the user returns to workspace tabs.
   - Else if `action.nav === "playbook"`:
     - Auto-collapses to `explorerOpen = false` on tab switch so Playbook always opens cleanly in full-stage (Preview 4); the user may open Playbook's evidence/history sidebar explicitly via `⌘B` or the `"사이드바 자동 숨김 (⌘B로 이력 열기)"` pill while on Playbook.
   - Else (`editor`, `playground`, `timeline`):
     - If `state.userPinnedExplorer`: `explorerOpen = state.pinnedExplorerValue`.
     - Else: `explorerOpen = state.projects.length > 0`.
3. **`OPEN_PLUGIN_PANEL`**:
   - Always sets `explorerOpen = false` (`!navSupportsExplorer("plugin_panel")`).
4. **`HYDRATE_PROJECT_CONTEXT`**:
   - Computes `nextExplorerOpen` using `navSupportsExplorer(nextNav)` and `navAutoOpensExplorer(nextNav)` (respecting `userPinnedExplorer ? pinnedExplorerValue : ...` only on `navAutoOpensExplorer(nextNav)` tabs, and `false` on `playbook`/utility/empty projects).
5. **`APPLY_LAYOUT_PRESET`**:
   - `focus_writing` (`editor`): `explorerOpen: false, inspectorOpen: false`.
   - `diff_analysis` (`timeline`): `explorerOpen: true, inspectorOpen: true`.
   - `timeline_fullscreen` (`timeline`): `explorerOpen: false, inspectorOpen: false`.
   - `default`: `explorerOpen: navSupportsExplorer(state.nav) && navAutoOpensExplorer(state.nav)`.

### 2.3 Contextual Sidebar Widget Matrix (`web/src/components/SecondaryExplorer.tsx`)

Export a pure configuration function `getExplorerConfig(nav: NavDestination): ExplorerTabConfig`:

| `activeNav` | Sidebar Header Title | `FILES` | `VERSION LINEAGE` | `Compare Base (v1)` | `CASES & SCENARIOS` | `EXPERIMENTS` | `문장·단어 변경 이력` | Footer Hint |
|---|---|---|---|---|---|---|---|---|
| **`editor`** | `Editor · 파일 및 버전` | **ON** | **ON** (`+ Import`) | OFF | OFF | OFF | OFF | `"편집 및 버전 관리 항목만 표시됩니다"` |
| **`playground`** | `A/B Lab · 테스트 & 실험` | OFF | **ON** (no `+ Import`) | **ON** (inside Lineage) | **ON** | **ON** | OFF | — |
| **`timeline`** | `Timeline · 실험 & 변경 이력` | OFF | OFF (compact Compare Base card instead) | **ON** (compact `v1 → v2` card) | OFF | **ON** | **ON** (collapsible, 6-row preview + `더 보기`) | — |
| **`playbook`** | `Playbook · 근거 실험 & 이력` | OFF | OFF | OFF | OFF | **ON** | **ON** (collapsible, 6-row preview + `더 보기`) | `"Playbook 근거 빠른 탐색"` |
| Utility tabs | Not rendered | — | — | — | — | — | — | — |

### 2.4 UX & Visual Polish Details
- **Contextual Header (`.explorer-context-head`)**: Displays active tab title (`data-testid="explorer-context-title"`), subtle `⌘B` shortcut badge, and close button (`×`, `data-testid="explorer-close-btn"`, calling `onClose`).
- **Timeline Compact Compare Base (`.explorer-compare-compact`)**: Shows `COMPARE BASE (v1 → v2)` with inline base version `<select>` + `→ <activeVersionLabel>` pill so `Timeline` users can switch baseline without repeating the full lineage list.
- **Collapsible & Bounded Change History (`문장·단어 변경 이력`)**:
  - Toggleable chevron button (`▾` / `▸`, `data-testid="explorer-history-toggle"`, default expanded).
  - Compact search box + `kind` select + `Search` button (with optional compact model filter & `Include tutorials` row).
  - Renders at most **6 items initially** (`HISTORY_PREVIEW_LIMIT = 6`), with a clean `"더 보기 (${remaining}건)"` / `"간략히 보기"` button (`data-testid="explorer-history-more-btn"`) when `historyItems.length > 6`.
- **TopBar `⌘B` Button (`web/src/components/TopBar.tsx`)**:
  - Receives `explorerSupported?: boolean` (default `true`).
  - When `!explorerSupported`, disables the `⌘B` button with `aria-disabled="true"` and descriptive tooltip `"현재 화면은 자체 레이아웃을 사용합니다"`.
- **Playbook Auto-Hidden Pill (`web/src/views/PlaybookView.tsx`)**:
  - Receives optional `explorerOpen?: boolean` and `onToggleExplorer?: () => void`.
  - When `!explorerOpen && onToggleExplorer`, displays a crisp pill button (`data-testid="playbook-open-sidebar-btn"`) reading `"사이드바 자동 숨김 (⌘B로 이력 열기)"` in the header right slot (matching Preview 4).
- **Strict CSP (`N-10`) & Native Button Resets**:
  - Zero inline `style=` attributes anywhere in TSX.
  - Every custom `<button>` uses explicit `appearance: none; -webkit-appearance: none; background: transparent; border: none; color: inherit; font: inherit;` and semantic OKLCH custom properties compatible with Light, Dark, and High-Contrast themes.

---

## 3. Parallel Zero-Conflict Subagent Ownership

| Subagent | Strict File Ownership (Zero Overlap) | Responsibilities |
|---|---|---|
| **`CS-State`** | `web/src/state/workspaceReducer.ts`, `web/src/state/reducers.test.ts` | Pure `navSupportsExplorer` / `navAutoOpensExplorer` helpers, `pinnedExplorerValue` non-bleed reducer state machine, Playbook auto-hide, full unit test updates & additions |
| **`CS-Explorer`** | `web/src/components/SecondaryExplorer.tsx`, `web/src/components/SecondaryExplorer.test.tsx` (NEW) | `getExplorerConfig(activeNav)`, contextual header, 4-tab conditional widget rendering, Timeline compact compare card, collapsible 6-row + `더 보기` history, SSR unit tests for every tab |
| **`CS-WireCSS`** | `web/src/App.tsx`, `web/src/components/TopBar.tsx`, `web/src/views/PlaybookView.tsx`, `web/src/styles/layout.css` | Wire `activeNav`, `onClose`, `explorerSupported`, Playbook auto-hidden pill, and OKLCH contextual sidebar CSS rules |
| **`CS-Audit`** (Wave 2 Inspector) | Read-only repo + `/scratch/contextual_sidebar_e2e/` | Independent code/CSP/diff review + Live Headless Chrome `1440×900` Light-mode E2E across all 5 nav states + screenshot visual audit |

---

## 4. Verification Matrix

### 4.1 Deterministic Unit & Build Checks
- **`CS-UNIT-01`**: `navSupportsExplorer` returns `true` iff `nav ∈ {editor, playground, timeline, playbook}` and `false` for all 5 utility navs.
- **`CS-UNIT-02`**: `navAutoOpensExplorer` returns `true` for `{editor, playground, timeline}` and `false` for `playbook` and utility navs.
- **`CS-UNIT-03`**: Pinning explorer OPEN in `editor` and navigating to `tutorials` / `settings` / `plugins` / `publish` / `plugin_panel` sets `explorerOpen === false` (zero double-sidebar bleed); `TOGGLE_EXPLORER` on a utility nav is a no-op; returning to `editor` restores the pin.
- **`CS-UNIT-04`**: Navigating to `playbook` auto-collapses `explorerOpen === false`; pressing `TOGGLE_EXPLORER` while on `playbook` opens it cleanly.
- **`CS-UNIT-05`**: `SecondaryExplorer` SSR tests (`SecondaryExplorer.test.tsx`) verify exact DOM presence/absence for each tab:
  - `editor`: has `FILES` + `VERSION LINEAGE` + `+ Import` + footer hint; absent: `Compare Base`, `CASES & SCENARIOS`, `EXPERIMENTS`, `문장·단어 변경 이력`.
  - `playground`: has `VERSION LINEAGE` + `Compare Base` + `CASES & SCENARIOS` + `EXPERIMENTS`; absent: `FILES`, `+ Import`, `문장·단어 변경 이력`.
  - `timeline`: has `COMPARE BASE (v1 → v2)` + `EXPERIMENTS` + `문장·단어 변경 이력` (initially renders 6 of 20 items + `더 보기 (14건)` button); absent: `FILES`, `CASES & SCENARIOS`.
  - `playbook`: has `EXPERIMENTS` + `문장·단어 변경 이력`; absent: `FILES`, `VERSION LINEAGE`, `CASES & SCENARIOS`.
- **`CS-UNIT-06`**: Full build & codebase health: `tsc --noEmit` (0 errors), `vitest run` (100% pass), `vite build` + `diff -rq web/dist internal/webui/dist` (0 diff), `go vet ./...`, `make check-cgo` (`CGO_ENABLED=0`), `go test -race -count=1 ./internal/api/...`.

### 4.2 Live Headless Chrome E2E & Visual QA (`1440×900`, Light Mode + Dark Mode check)
- **`E2E-CS-01`**: Create project with 2 versions, 1 case, 1 experiment -> switch to **`Editor`**: verify sidebar header `Editor · 파일 및 버전`, ONLY `FILES` + `VERSION LINEAGE` visible, capture live screenshot.
- **`E2E-CS-02`**: Switch to **`A/B Lab`**: verify sidebar header `A/B Lab · 테스트 & 실험`, ONLY `VERSION LINEAGE (Compare Base)` + `CASES & SCENARIOS` + `EXPERIMENTS` visible (`FILES` & `문장·단어 변경 이력` absent), capture live screenshot.
- **`E2E-CS-03`**: Switch to **`Timeline`**: verify sidebar header `Timeline · 실험 & 변경 이력`, `COMPARE BASE (v1 → v2)` + `EXPERIMENTS` + collapsible `문장·단어 변경 이력` (<= 6 visible items initially), click collapse toggle and verify list collapses, capture live screenshot.
- **`E2E-CS-04`**: Switch to **`Playbook`**: verify sidebar is **auto-hidden** (`[data-testid="secondary-explorer"]` absent), Playbook pill `[data-testid="playbook-open-sidebar-btn"]` visible; click pill -> verify Playbook contextual sidebar opens (`Playbook · 근거 실험 & 이력`) with ONLY `EXPERIMENTS` + `문장·단어 변경 이력`, capture live screenshot.
- **`E2E-CS-05`**: With explorer pinned OPEN, click **`Tutorials`** and **`Settings`**: verify `[data-testid="secondary-explorer"]` is **NOT rendered** (zero double-sidebar bleed) and TopBar `⌘B` button is disabled; return to `Editor` and verify sidebar restores.
- **`E2E-CS-06`**: Zero console errors, zero pageerrors, zero CSP violations, zero inline `style=` attributes on `SecondaryExplorer`, zero horizontal overflow (`scrollWidth <= innerWidth`) across all 5 states.
