# UI Alignment Stage 1 (P0) — Atomic Design Frame (`atoms`, `TopBar`, `SecondaryExplorer`) Design & Verification Spec

- **Status**: Author Approved (2026-12-30 — Approach B, Stage 1 of 2)
- **Branch**: `feat/ui-polish-stage1-frame`
- **Goal**: Close the visual craft, information-density, and atomic modularity gap between the 4 approved Light-Mode design previews (`Editor`, `A/B Lab`, `Timeline`, `Playbook`) and the live application frame (**TopBar** + **SecondaryExplorer**), while building reusable Atomic Design primitives ready for Stage 2 (Main Stage alignment).
- **Zero-Feature-Loss Guarantee (Author Constraint #3)**: Every existing control in `TopBar` (`selectedMode`, `selectedEffort`, `uiMode`, `layoutPreset`, `costMeter`, `DataClass` info, `Theme` mode/pack picker, `⌘K/⌘B/⌘I`) and `SecondaryExplorer` (`model filter`, `Include tutorials`, `Compare Base`, `+ Import`, `더 보기`) remains 100% accessible within 1 click via progressive disclosure popovers/collapsibles.
- **Security & Build Invariants**: `N-07` (zero raw data/DB in repo), `N-10` (strict CSP `style-src 'self' 'nonce-...'`, zero inline `style=` attributes), `D-21` (`web/dist` === `internal/webui/dist` 0 diff), `N-06` (`CGO_ENABLED=0` pure Go).

---

## 1. Atomic Design Component Hierarchy

```mermaid
flowchart TB
    subgraph Atoms["Layer 1: Shared Atomic Primitives (web/src/components/atoms/)"]
        SB["StatusBadge (neutral|info|pass|warn|fail|accent)"]
        UT["UnderlineTabs (blue|teal|rose accent — reused in Stage 2)"]
        SC["SidebarItemCard (bordered mini-card + 3px left accent bar + 2-line layout)"]
    end

    subgraph TopBarLayer["Layer 2: Atomic TopBar (web/src/components/topbar/)"]
        TB["TopBar.tsx (Clean 3-Zone Composer)"]
        PS["ProjectSwitcher (Brand + Project Select + New + Compact DataClass Pill)"]
        EP["ExecutionOptionsPopover (harness/controlled · effort · UI mode · Layout · Cost)"]
        TM["TopBarThemeMenu (Unified Light/Dark/Auto + Theme Swatches Popover)"]
        VS["VerifiedAgentSelector (existing atomic component)"]
    end

    subgraph ExplorerLayer["Layer 3: Atomic SecondaryExplorer (web/src/components/explorer/)"]
        SE["SecondaryExplorer.tsx (Tab-Scoped Composer)"]
        EH["ExplorerHeader (Title · Cmd+B · Close)"]
        EF["ExplorerFilesSection (File icon + size badge)"]
        EL["ExplorerLineageSection (2-line cards + 3px accent bar + Compare Base)"]
        EC["ExplorerCompareCompact (Non-truncated 2-row v1 -> v2 selector)"]
        ECS["ExplorerCasesSection (Mini-cards + case/2T StatusBadge)"]
        EE["ExplorerExperimentsSection (Mini-cards + Win/Tie/draft StatusBadge)"]
        EHS["ExplorerHistorySection (Search + kind + collapsible 상세 필터 + color-coded mini-cards)"]
    end

    TB --> PS & VS & EP & TM
    SE --> EH & EF & EL & EC & ECS & EE & EHS
    EF & EL & ECS & EE & EHS --> SC & SB
    PS & EP --> SB
```

---

## 2. Detailed Component Contracts

### 2.1 Layer 1 — Shared Atoms (`web/src/components/atoms/`)
1. **`StatusBadge.tsx`**:
   ```tsx
   export type StatusBadgeTone = "neutral" | "info" | "pass" | "warn" | "fail" | "accent";
   export interface StatusBadgeProps {
     children: React.ReactNode;
     tone?: StatusBadgeTone;
     mono?: boolean;
     dot?: boolean;
     title?: string;
     className?: string;
     testId?: string;
   }
   ```
   - Renders `<span className="atom-status-badge tone-${tone} ...">` with crisp semantic OKLCH pill tokens (blue `info` for `modify`/`v2-suggestion`, green `pass` for `add`/`Win B`/`shareable`, red `fail` for `remove`/`local-only`, amber `warn` for `reorder`/`draft`/`redacted`, neutral gray for `Tie`/`case`/`1T`).
2. **`UnderlineTabs.tsx`** (reusable across Stage 2 `A/B Lab`, `Timeline`, `Playbook`):
   ```tsx
   export interface UnderlineTabItem {
     id: string;
     label: string;
     badge?: React.ReactNode;
     testId?: string;
   }
   export interface UnderlineTabsProps {
     tabs: UnderlineTabItem[];
     activeId: string;
     onSelect: (id: string) => void;
     accent?: "blue" | "teal" | "rose";
     ariaLabel: string;
     className?: string;
   }
   ```
   - Renders clean underline tablist (`role="tablist"`) with native `<button>` resets (`appearance: none`) and a crisp 2px bottom accent indicator matching Previews 2, 3, and 4.
3. **`SidebarItemCard.tsx`**:
   ```tsx
   export interface SidebarItemCardProps {
     title: string;
     subtitle?: string;
     leading?: React.ReactNode;
     trailing?: React.ReactNode;
     active?: boolean;
     accentBar?: boolean;
     bordered?: boolean;
     titleAttr?: string;
     onClick: () => void;
     className?: string;
     testId?: string;
   }
   ```
   - Full native `<button>` reset (`appearance: none; -webkit-appearance: none;`).
   - Supports clean 1-line or 2-line hierarchy (`title` primary + `subtitle` mono secondary), optional `bordered` mini-card frame (used in `EXPERIMENTS` and `문장·단어 변경 이력`), and `accentBar` (renders a crisp 3px left accent bar + soft zone-tinted background when `active === true`, matching Preview 1 & Preview 2).

### 2.2 Layer 2 — Atomic 3-Zone TopBar (`web/src/components/topbar/`)
Backward-compatible re-export kept at `web/src/components/TopBar.tsx` (`export * from "./topbar/TopBar";`) with identical `TopBarProps` and `defaultModelForRunner` export!

- **Left Zone (`ProjectSwitcher.tsx`)**:
  - `BrandLockup` + Project `<select>` + `+ New` button.
  - Compact `StatusBadge` for active project's `dataClass` (`shareable` pass / `redacted` warn / `local-only` fail) with detailed hover `title` (removing the standalone `?` button from TopBar).
  - Compact `Local / Keyless` badge when `offlineMode === true`.
- **Center Zone (`TopBar.tsx` + `ExecutionOptionsPopover.tsx`)**:
  - Cohesive center pill containing:
    1. `VerifiedAgentSelector` (or legacy runner fallback when `agentProviders.length === 0`)
    2. Compact Model `<select>` (and inline custom model input when `Custom...` is active)
    3. **`ExecutionOptionsPopover` trigger** (`data-testid="topbar-exec-options-btn"`): displays compact summary (`harness · med` or `controlled · high`, plus compact spend pill when `spentUsd > 0`). Clicking opens a clean anchored popover (`data-testid="topbar-exec-options-popover"`, closes on `Esc` or outside click) exposing EVERY control with full Korean guidance:
       - Execution Mode (`harness` / `controlled`) `<select aria-label="Harness isolation mode">`
       - Reasoning Effort (`low` / `medium` / `high`) `<select aria-label="Reasoning effort level">`
       - UI Mode toggle (`간편` / `고급`, preserving `data-testid="topbar-ui-mode-toggle"`)
       - Workspace Layout Preset (`default` / `focus_writing` / `diff_analysis` / `timeline_fullscreen`)
       - Session Spend vs Cost Cap meter (`$0.000 / $1.00`)
    4. **`Agents`** button (`data-testid="topbar-agents-btn"`, green dot when verified count > 0, amber otherwise).
- **Right Zone (`TopBarThemeMenu.tsx` + Icon Utilities)**:
  - Clean 4-button cluster:
    1. Search (`⌘K`)
    2. Explorer Toggle (`⌘B`, `data-testid="topbar-toggle-explorer"`, disabled on utility tabs)
    3. Inspector Toggle (`⌘I`)
    4. **Unified `TopBarThemeMenu`**: single crisp theme trigger button (`data-testid="topbar-theme-picker-btn"`) showing current appearance icon + mini swatches; clicking opens the Theme Popover (`data-testid="topbar-theme-popover"`) containing:
       - Top row: 3-way Appearance segmented buttons (`Auto` / `Light` / `Dark`, plus keeping `data-testid="topbar-theme-mode-cycle"` / individual mode buttons so both users and tests can switch `light`/`dark`/`auto` in 1 click!)
       - Built-in Themes list (`Archival Stone`, `Studio Slate`, `High-Contrast Craft`)
       - Installed Theme Plugins list
       - `"외관 & 테마 설정 열기 →"` footer CTA.

### 2.3 Layer 3 — Atomic `SecondaryExplorer` (`web/src/components/explorer/`)
Backward-compatible re-export kept at `web/src/components/SecondaryExplorer.tsx` (`export * from "./explorer/SecondaryExplorer";`) preserving `getExplorerConfig`, `HISTORY_PREVIEW_LIMIT`, `HistorySearchQuery`, `SecondaryExplorerProps`, and ALL existing `data-testid`s!

- **Tab-Scoped Accent Attribute**: `<aside data-explorer-nav={activeNav}>` sets a CSS custom property `--explorer-accent` and `--explorer-accent-bg` per zone (`editor`/`playground`: crisp blue, `timeline`: crisp teal, `playbook`: crisp rose).
- **`ExplorerFilesSection.tsx`**: Uses `SidebarItemCard` with crisp file icon + filename + mono byte count (`776B`).
- **`ExplorerLineageSection.tsx`**: Uses `SidebarItemCard` with `accentBar={true}`, 2-line hierarchy (`title: label`, `subtitle: "v2 · suggestion"`), crisp `StatusBadge` for active/origin tags, `+ Import` in Editor, and `Compare Base (v1)` dropdown in A/B Lab.
- **`ExplorerCompareCompact.tsx`** (**Fixes Timeline Truncation Defect**):
  - Clean 2-row readable card (`data-testid="explorer-section-compare-compact"`):
    - Row 1: full-width base version `<select aria-label="Compare baseline version">` (zero clipping of `"v1 baseline (86f343)"`!)
    - Row 2: crisp arrow `→` + full-width active candidate badge (`v2 strict-constraints`) with full tooltip!
- **`ExplorerCasesSection.tsx`**: `SidebarItemCard` (`bordered`) with mono `StatusBadge` (`case`, `2T`).
- **`ExplorerExperimentsSection.tsx`**: `SidebarItemCard` (`bordered`, `accentBar`) with semantic verdict `StatusBadge` (`Win A`/`Win B` -> `pass`, `Tie` -> `neutral`, `draft`/`running` -> `warn`, `failed` -> `fail`).
- **`ExplorerHistorySection.tsx`**:
  - Collapsible header (`data-testid="explorer-history-toggle"`).
  - Primary filter row: Search input (`Search sentence or word...`) + inline `kind: all` `<select>` + `Search` button (exact Preview 3 cleanliness!).
  - **Progressive Disclosure Advanced Filters (Zero Feature Loss)**: Compact toggle button **`상세 필터 ⌄`** (`data-testid="explorer-history-adv-filter-toggle"`, collapsed by default; shows active dot if `modelFilter` or `includeTutorials` is set). Expanding reveals `model filter` input + `Include tutorials` checkbox!
  - History rows (`data-testid="explorer-history-row"`): Bordered `SidebarItemCard` (`bordered`) with semantic change-kind / verdict `StatusBadge` (`add` -> `pass` green, `modify` -> `info` blue, `remove` -> `fail` red, `reorder` -> `warn` amber, `Tie` -> `neutral`).
  - Strictly capped at `HISTORY_PREVIEW_LIMIT = 6` initially + `"더 보기 (N건)"` / `"간략히 보기"` (`data-testid="explorer-history-more-btn"`).

---

## 3. Parallel Disjoint Subagent Plan (Token-Efficient Carbon Tier)

| Wave | Subagent | Model | Strict File Ownership (Zero Overlap) |
|---|---|---|---|
| **Wave 1** | `P0-Atoms` | `Gemini Carbon (Medium)` | `web/src/components/atoms/{StatusBadge.tsx, UnderlineTabs.tsx, SidebarItemCard.tsx, index.ts, atoms.test.tsx}` |
| **Wave 2** | `P0-TopBar` | `Gemini Carbon (High)` | `web/src/components/topbar/{ProjectSwitcher.tsx, ExecutionOptionsPopover.tsx, TopBarThemeMenu.tsx, TopBar.tsx, TopBar.test.tsx}`, `web/src/components/TopBar.tsx` |
| **Wave 2** | `P0-Explorer` | `Gemini Carbon (High)` | `web/src/components/explorer/{ExplorerHeader.tsx, ExplorerFilesSection.tsx, ExplorerLineageSection.tsx, ExplorerCompareCompact.tsx, ExplorerCasesSection.tsx, ExplorerExperimentsSection.tsx, ExplorerHistorySection.tsx, SecondaryExplorer.tsx}`, `web/src/components/SecondaryExplorer.tsx`, `web/src/components/SecondaryExplorer.test.tsx` |
| **Wave 2** | `P0-CSS` | `Gemini Carbon (Medium)` | `web/src/styles/layout.css` |
| **Wave 3** | `P0-Audit` | `Gemini Carbon (High)` | Read-only repo audit + `/scratch/ui_stage1_e2e/run_stage1_e2e.mjs` (1440×900 Light Mode live E2E + zero-feature-loss popover/filter checks) |

---

## 4. Verification Matrix

- **`P0-UNIT-01`**: `atoms.test.tsx` tests all tones of `StatusBadge`, active tab indicators of `UnderlineTabs`, 2-line + `accentBar` + `bordered` modes of `SidebarItemCard`, and zero inline `style=` (`N-10`).
- **`P0-UNIT-02`**: `TopBar.test.tsx` verifies clean 3-zone structure, zero standalone `?` clutter on the resting bar, `ExecutionOptionsPopover` preserving every execution/UI-mode/layout/cost control, `TopBarThemeMenu` preserving mode + pack switching, and zero inline `style=`.
- **`P0-UNIT-03`**: `SecondaryExplorer.test.tsx` verifies all 4 tabs (`editor`, `playground`, `timeline`, `playbook`), 2-line version cards with `accentBar`, non-truncated `ExplorerCompareCompact`, collapsed-by-default `상세 필터` (zero feature loss), semantic change badges (`add`/`modify`/`remove`), 6-row cap + `더 보기`, and zero inline `style=`.
- **`P0-E2E-01..05`** (Live `./zoorompt serve`, Headless Chrome `1440×900` Light Mode):
  1. Resting TopBar shows clean 3-zone rhythm; clicking `[data-testid="topbar-exec-options-btn"]` opens `ExecutionOptionsPopover` with working `harness/controlled`, `effort`, `간편/고급`, and `cost` display; clicking `[data-testid="topbar-theme-picker-btn"]` switches Light/Dark cleanly.
  2. `Editor` sidebar matches Preview 1 (file icon card, 2-line `VERSION LINEAGE` with 3px blue left accent bar, footer hint).
  3. `A/B Lab` sidebar matches Preview 2 (bordered mini-cards + pills for `VERSION LINEAGE`, `CASES & SCENARIOS`, `EXPERIMENTS`).
  4. `Timeline` sidebar matches Preview 3 (non-truncated 2-row `COMPARE BASE`, bordered `EXPERIMENTS` cards, `문장·단어 변경 이력` with color-coded `modify`/`add` mini-cards, `상세 필터` collapsed by default and expanding cleanly on click to reveal `model filter` & `Include tutorials`!).
  5. `0px` horizontal overflow across all tabs + popovers, `0` inline `style=`, `0` console/page/CSP/5xx errors, and visual side-by-side comparison against Previews 1–4.
