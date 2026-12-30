# Product v2 — Comprehensive UX Overhaul: Complete Models & Effort, Zoo Mascot Runner, Responsive Breakpoints, Colab Output Stage & VS Code Extensions Plugins

> **Status**: Authoritative Architecture & Verification Spec (Coordinator-authored, pre-implementation)
> **Scope**: Incorporates the 9-point UX & Product Overhaul into Approach B (two clean, healthy-basecode PRs: **PR #15 = Stage 1 Complete Frame** on `feat/ui-polish-stage1-frame`, **PR #16 = Stage 2 Decluttered Main Stages & VS Code Plugins** on `feat/ui-polish-stage2-views`).
> **Companion Docs**:
> - [`docs/product-v2/11-ui-polish-stage1-atomic-frame.md`](./11-ui-polish-stage1-atomic-frame.md) (Stage 1A P0 Atomic Frame)
> - [`docs/guides/theme-plugin-authoring.md`](../guides/theme-plugin-authoring.md) (Custom Theme Plugin Color Rules & Authoring Guide)

---

## 1. Requirements Traceability Matrix

| # | User Requirement | Target PR | Atomic Module / Deliverable |
| :-: | :--- | :---: | :--- |
| 1 | PC · Tablet · Mobile responsive viewport adaptation | **PR #15** (Shell/Frame) + **PR #16** (Views) | `layout.css` breakpoints (`>=1200px`, `768–1199px`, `<=767px`), slide-over drawers, mobile bottom dock |
| 2 | Custom Theme Plugin color rules & creator documentation | **PR #15** | [`docs/guides/theme-plugin-authoring.md`](../guides/theme-plugin-authoring.md) + Settings Appearance quick-reference card |
| 3 | Complete model catalog + direct reasoning `effort` selector for Claude Code, Codex, and Antigravity | **PR #15** | Go `internal/agent/client/*`, `internal/runners/antigravity.go`, `internal/api/handlers_runners_ext.go`; TS `effortCatalog.ts`, `TopBar.tsx`, `ExecutionOptionsPopover.tsx` |
| 4 | Google Colab-inspired top-right animated Zoo Mascot (`lion-cub` default, speed linked to run load, configurable presets + custom animal in Settings) | **PR #15** | `web/src/utils/mascotRegistry.ts`, `web/src/components/topbar/ZooMascotRunner.tsx`, `web/src/components/settings/ZooMascotSettingsCard.tsx` |
| 5 | Tab-by-tab core-purpose decluttering: remove `1 -> 2 -> 3 -> 4` stepper bar across all tabs; reduce repetitive `v1→v2` text walls; group same-domain controls into selects/tabs/popovers without losing any feature | **PR #16** | Atomic `web/src/views/editor/*`, `web/src/views/playground/*`, `web/src/views/timeline/*`, `web/src/views/PlaybookView.tsx` |
| 6 | Generous Colab-inspired Execution Output / Result Stage (resizable / expandable / fullscreen) | **PR #16** | `web/src/views/editor/ColabOutputStage.tsx` (`normal` / `expanded` / `fullscreen` modes + latency/tokens/cost pill) |
| 7 | VS Code Extensions 3-Pane standard for Plugins tab (matching attached VS Code screenshot) | **PR #16** | Atomic `web/src/views/plugins/*` (`PluginsSidebar`, `PluginDetailHeader`, `PluginDetailTabs`, `PluginMetadataRail`, `PluginScanModal`) |

---

## 2. Stage 1B Detailed Design (PR #15 — `feat/ui-polish-stage1-frame`)

### 2.1 Complete Model Catalogs & Direct Reasoning Effort Control (`S1B-Models-Effort`)

#### Backend Model Catalog Expansion (Zero Breaking Schema Changes)
Verified: `effort` is `TEXT NOT NULL DEFAULT ''` in SQLite/Postgres migrations and `{"type": "string"}` in `api/schema/contract.json` & Zod (`web/src/api/schemas.ts`). Expanding `EffortLevel` preserves 100% `D-20` parity.

1. **Claude Code (`internal/agent/client/claudecode.go` + `internal/api/handlers_runners_ext.go`)**:
   - `opus` (`Claude Opus (Latest)`, flagship, recommended)
   - `sonnet` (`Claude Sonnet (Latest)`, balanced, recommended)
   - `haiku` (`Claude Haiku (Latest)`, fast, recommended)
   - `opusplan` (`Claude Opus Plan + Sonnet`, flagship, false)
   - `claude-opus-4-6` (`Claude Opus 4.6`, flagship, false)
   - `claude-sonnet-4-6` (`Claude Sonnet 4.6`, balanced, false)
   - `claude-opus-4-5` (`Claude Opus 4.5`, flagship, false)
   - `claude-sonnet-4-5` (`Claude Sonnet 4.5`, balanced, false)
   - `claude-haiku-4-5` (`Claude Haiku 4.5`, fast, false)
2. **Codex CLI (`internal/agent/client/codex.go` + `internal/api/handlers_runners_ext.go`)**:
   - `gpt-5.4` (`GPT-5.4`, flagship, recommended)
   - `gpt-5.3-codex` (`GPT-5.3 Codex`, flagship, recommended)
   - `gpt-5.2-codex` (`GPT-5.2 Codex`, flagship, false)
   - `gpt-5.2` (`GPT-5.2`, balanced, false)
   - `gpt-5.1-codex` (`GPT-5.1 Codex`, balanced, false)
   - `gpt-5.1-codex-mini` (`GPT-5.1 Codex Mini`, fast, false)
   - `gpt-5` (`GPT-5`, flagship, false)
   - `o4-mini` (`o4-mini`, balanced, recommended)
   - `o3` (`o3`, flagship, false)
   - `codex-mini-latest` (`Codex Mini (Latest)`, fast, false)
   - `gpt-4.1` (`GPT-4.1`, balanced, false)
3. **Antigravity CLI (`internal/agent/client/antigravity.go` + `internal/runners/antigravity.go` + `internal/api/handlers_runners_ext.go`)**:
   - Live `agy models` discovery remains primary when CLI responds; curated fallback & merged baseline ensures ALL Gemini 4 / Orchestrator tiers are selectable:
     - `gemini-4-neon-xhigh`, `gemini-4-neon-high` (default, rec), `gemini-4-neon-medium`, `gemini-4-neon-low`
     - `gemini-4-carbon-high` (rec), `gemini-4-carbon-medium`, `gemini-4-carbon-low`
     - `gemini-4-helium-xhigh`, `gemini-4-helium-high`, `gemini-4-helium-medium`, `gemini-4-helium-low`
     - `gemini-4-hydrogen-xhigh`, `gemini-4-hydrogen-high` (rec), `gemini-4-hydrogen-medium`, `gemini-4-hydrogen-low`
     - `orchestrator-neon`, `orchestrator-carbon`
     - Base family aliases for explicit `--effort`: `gemini-4-neon`, `gemini-4-carbon`, `gemini-4-helium`, `gemini-4-hydrogen`
   - **Smart Antigravity Effort↔Model Sync**: In `web/src/utils/effortCatalog.ts`, provide pure helper `resolveModelForEffortChange(runnerId, currentModel, nextEffort, availableModels)`:
     - When `runnerId === "antigravity" || runnerId === "agy"` and `currentModel` ends with `-(low|medium|high|xhigh|max|none)` (e.g. `gemini-4-neon-high`), changing effort to `xhigh` automatically resolves sibling `gemini-4-neon-xhigh` if present in `availableModels` (or falls back cleanly to base family `gemini-4-neon` if present, otherwise keeps `currentModel`), ensuring changing Effort ALWAYS affects real execution!
     - Conversely, `inferEffortFromModel(runnerId, modelId)` detects suffixed Antigravity models (`gemini-4-neon-xhigh` → `xhigh`) so selecting a suffixed model keeps the Effort dropdown visually truthful!

#### Atomic Frontend Effort Catalog & Direct TopBar Selector
- **New atomic module**: `web/src/utils/effortCatalog.ts` (+ `web/src/utils/effortCatalog.test.ts`):
  - `EffortLevel = "minimal" | "low" | "medium" | "high" | "xhigh" | "max"` (exported from `workspaceReducer.ts` too).
  - `getSupportedEffortsForRunner(runnerId: string): EffortOption[]`:
    - `claudecode` / `claudeapi`: `low`, `medium`, `high`, `max`
    - `codex` / `openai`: `minimal`, `low`, `medium`, `high`, `xhigh`
    - `antigravity` / `agy`: `low`, `medium`, `high`, `xhigh`, `max`
    - `ollama` / `huggingface` / default: `low`, `medium`, `high`
  - `normalizeEffortForRunner(runnerId: string, effort: EffortLevel): EffortLevel` (maps e.g. `xhigh` → `max` on Claude Code, `max` → `xhigh` on Codex, `minimal` → `low` on Claude/Antigravity, `xhigh`/`max` → `high` on Ollama).
  - `formatShortEffort(effort: EffortLevel): string` (`min` / `low` / `med` / `high` / `xhigh` / `max`).
- **TopBar Center Pill UX Upgrade (`web/src/components/topbar/TopBar.tsx`)**:
  - Place a compact, crisp **direct Effort `<select id="topbar-effort-select">`** directly beside `#topbar-model-select` inside `.topbar-center-pill` (`E: med`, `E: high`, `E: xhigh`, `E: max`) so reasoning depth is **1-click visible & switchable** at all times, while `ExecutionOptionsPopover` also stays synced with the full runner-aware effort list and explanatory guidance!

---

### 2.2 Zoo Mascot Runner — Colab-Inspired Top-Right Animation (`S1B-ZooMascot`)

#### Security & CSP Invariants (`N-10`)
- **ZERO** inline `style=` attributes.
- **ZERO** external image/GIF URLs or `<script>` / `<foreignObject>` / event-handler attributes.
- **100% pure-CSS keyframe animation** keyed solely by semantic HTML data attributes:
  - `data-mascot="lion-cub" | "rabbit" | "corgi" | "horse" | "tiger-cub" | "custom" | "off"`
  - `data-pace="idle" | "active" | "turbo"`
- **Strict Custom SVG Path Sanitizer** (`validateCustomMascot`):
  - Only accepts a single safe JSON config: `{ name: string (1..32 chars), bodyPath: string, legFrontPath?: string, legBackPath?: string, tailPath?: string, accentColor?: safe hex/oklch validated by isSafeColorSwatch }`.
  - Every SVG path string is strictly validated against `/^[MmLlHhVvCcSsQqTtAaZz0-9.,\s+-]{4,2048}$/` (no quotes, angle brackets, colons, URLs, or scripts possible).
  - `viewBox` is fixed at `"0 0 40 24"` so custom silhouettes never overflow or deform the 40px TopBar.
- **Accessibility**: `@media (prefers-reduced-motion: reduce)` freezes stride keyframes cleanly while still displaying the mascot silhouette; `aria-label` describes current mascot & pace cleanly.

#### Built-in Zoo Presets (`web/src/utils/mascotRegistry.ts`)
1. **`lion-cub` (아기 사자 — Default!)**: Playful fluffy mane + tufted tail + bounding cub legs.
2. **`rabbit` (아기 토끼)**: Tall bouncing ears + cotton tail + quick hop stride.
3. **`corgi` (웰시 코기)**: Pointed ears + stubby fast-pattering Colab-tribute legs.
4. **`horse` (조랑말)**: Flowing mane + galloping hooves.
5. **`tiger-cub` (아기 호랑이)**: Striped prowling cub + curved tail.
6. **`off` (숨기기)**: Disables top-right mascot cleanly for minimalists.
7. **`custom` (커스텀 동물)**: User-provided sanitized JSON/SVG path silhouette persisted in `localStorage` (`zoorompt_mascot_v1`).

#### Execution Load → Running Speed Mapping (`computeMascotPace`)
In `web/src/App.tsx`:
- **`turbo`** (fast sprint `0.48s` cycle + energetic dust puff): `ws.activeRun` has `totalRuns > 1` (multi-run A/B experiment / placement sweep actively executing), OR both `ws.activeRun` and `ws.pluginProgress` active.
- **`active`** (brisk run `0.92s` cycle): Single `ws.activeRun` active, OR `ws.pluginProgress` active, OR `projectLoading` / `diffLoading` / `playbookLoading` / `agentProvidersLoading` / `runnerDetailsLoading`.
- **`idle`** (relaxed trotting patrol `2.4s` cycle): Workbench resting cleanly.

#### Settings UI (`web/src/components/settings/ZooMascotSettingsCard.tsx`)
Mounted inside `SettingsSecurityView.tsx` Tab 1 (`외관 & 테마 (Appearance)`):
- Visual preset picker grid (each card shows live animated SVG preview + Korean/English label + active badge).
- Interactive speed preview pill (`Idle` / `Active` / `Turbo`) so the user can test how their selected animal runs at every load tier right inside Settings!
- Collapsible **Custom Animal JSON/SVG-Path Importer** with 1-click "예시 JSON 채우기 (Load Sample)" + live validation feedback + "기본값으로 복원".
- Compact **Custom Theme Plugin Authoring Guide Card** summarizing the 59-token OKLCH allow-list, `|L1-L2| >= 0.42` / WCAG `4.5:1` rule, forbidden `--state-privacy-*` rule, and exact guide path `docs/guides/theme-plugin-authoring.md`.

---

### 2.3 Responsive Layout Architecture — PC · Tablet · Mobile (`S1B-Responsive-CSS`)

| Viewport Tier | Breakpoint | Shell Layout Behavior | Overflow Target |
| :--- | :--- | :--- | :---: |
| **PC (Desktop)** | `>= 1200px` | Full 4-zone grid (`TopBar 40px`, `NavRail 64px/212px`, `SecondaryExplorer 232px`, `MainStage flex:1`, `RightInspector 328px`, `StatusBar 26px`). | `0px` |
| **Tablet** | `768px – 1199px` | `TopBar` compacts gracefully (hides `.kbd` & `Agents` label text, keeps icons + runner/model/effort + mascot + theme). `NavRail` stays `56px` collapsed strip. `SecondaryExplorer` & `RightInspector` float as crisp `position: fixed` slide-over drawers (`top: var(--topbar-height); bottom: var(--statusbar-height); z-index: 40; box-shadow: var(--shadow-elevated)`) so `MainStage` keeps full width! | `0px` |
| **Mobile** | `<= 767px` | `TopBar` expands to auto-height 2-row compact header (Row 1: Brand + Project + Mascot + Theme; Row 2: Agent + Model + Effort + Exec Options + `⌘B`/`⌘I`). `NavRail` docks horizontally at the **bottom** (`height: 52px`, scrollable icon+micro-label strip, hides collapse toggle). `SecondaryExplorer` & `RightInspector` open as `100vw` max-`340px` slide-over sheets. `BottomTelemetryStrip` stays compact 1-line. | `0px` |

---

## 3. Stage 2 Detailed Design (PR #16 — `feat/ui-polish-stage2-views`)

### 3.1 Ruthless Decluttering Across Tabs (Zero Feature Loss)
- **REMOVE the `1 -> 2 -> 3 -> 4` Workflow Stepper Bar** completely from both Editor and Playground (`EditorPlaygroundView.tsx`).
- **Eliminate excessive instructional text walls & redundant `v1→v2` history chips**:
  - Replace verbose multi-line helper banners with crisp 1-line labels or hover tooltips/popovers.
  - Consolidate same-domain action clusters (e.g., Import/Save/Variant actions, Case/Scenario/Eval-Folder builders, Advanced Statistical/Judge options) into clean `<select>` dropdowns, `UnderlineTabs`, or collapsible disclosures — keeping **100% of APIs and capabilities reachable**.

### 3.2 Editor + Google Colab-Inspired Generous Execution Output Stage (`S2-Editor-Colab`)
Decompose Editor out of the 3,427-line `EditorPlaygroundView.tsx` into atomic `web/src/views/editor/*`:
- `EditorTopActionBar.tsx`: Crisp 1-line header (`SKILL.md` · version pill · `+ New File` / file switcher select · `AI 개선`, `저장`, `▶ 실행`).
- `EditorCanvasPane.tsx`: Full-width distraction-free CodeMirror surface with diagnostics gutter and unobtrusive AI Diff preview overlay.
- `ColabOutputStage.tsx`: **Generous, expandable Execution Output Panel** inspired by Google Colab's cell output UX:
  - 3 explicit height/viewport states toggled by crisp icon buttons (pure CSS class/data-attribute, ZERO inline styles!):
    - `compact` (36% split below editor — default when idle)
    - `expanded` (62% generous reading stage — auto-expands when a run completes!)
    - `fullscreen` (covers entire MainStage cleanly with 1-click Escape / Restore button!)
  - Top Colab-style runtime bar: Status dot + Runner/Model/Effort badge + Latency (`ms`) + Tokens (`in/out`) + Cost (`$`) + Copy Output + Expand/Fullscreen toggle.
  - Inner `UnderlineTabs`: `실행 결과 (Output)` | `스텝 트레이스 (Trace)` | `플레이북 저장 (Save Note)` + Quick Test Prompt input cleanly docked in a sleek 1-line command bar above output.

### 3.3 A/B Lab / Playground (`S2-ABLab`)
Decompose Playground into atomic `web/src/views/playground/*`:
- Top `UnderlineTabs` (`Quick A/B 비교` | `다중 케이스 & 시나리오`):
  - **Quick A/B 비교**: Clean Version A vs Version B selector row (`compareVersion` vs `activeVersion`), single clean test input box, prominent `A/B 실행` button, and **spacious side-by-side `Arm A` vs `Arm B` Output & Metrics Cards** (Pass/Latency/Tokens/Cost + expandable full response!).
  - **다중 케이스 & 시나리오**: Grouped domain selector (`Case 추가` / `Multi-Turn Scenario` / `Eval Folder Import` via compact mode tabs/modal instead of stacking 4 huge forms vertically!) + clean experiment run launcher.

### 3.4 Synced Diff & Timeline + Playbook (`S2-Timeline-Playbook`)
- **Timeline (`SyncedDiffTimelineView.tsx`)**:
  - Top `UnderlineTabs`: `Synced Diff` | `Execution Timeline` | `Placement Debugger`
  - Replace noisy underlined diff spans with soft translucent OKLCH row & word highlights (`--diff-add-bg` / `--diff-del-bg`).
  - Make `Change-Unit Spine` a toggleable side drawer so the Synced Diff canvas breathes at full width.
  - Trim repeated `v1→v2` text badges to a single crisp version-pair pill in the header.
- **Playbook (`PlaybookView.tsx`)**:
  - Clean rose `UnderlineTabs` (`규칙 & 추천` | `리뷰 & 근거` | `가이드 & 클레임`) so cards breathe in a clean 2-column responsive grid instead of stacking every sub-panel vertically!

### 3.5 VS Code Extensions 3-Pane Standard for Plugins (`S2-Plugins-VSCode`)
Decompose `PluginsGuardView.tsx` (1,194 lines) into atomic `web/src/views/plugins/*` matching the attached VS Code Extensions layout:
1. **`PluginsSidebar.tsx` (Left Pane, `272px` desktop, collapsible on mobile/tablet)**:
   - Sticky search bar + compact category/sort filter icon menu (`All`, `Appearance`, `Linter`, `Provider`, `Storage`, `Evaluator`).
   - Collapsible **`INSTALLED (N)`** section at top: compact cards with icon + name + publisher + status dot (`approved` / `pending` / `disabled`) + quick gear/action trigger.
   - Collapsible **`RECOMMENDED / CATALOG (N)`** section at bottom: compact cards with icon + name + short 1-line summary + inline `Install` button!
2. **`PluginDetailHeader.tsx` (Center Pane Top Hero)**:
   - Large 56px rounded icon badge + Plugin Name + Publisher + Version pill + Trust/Scan tier badge (`verified` / `sandboxed` / `pending`).
   - 1-line description.
   - Crisp primary action button bar: `Install` / `Approve & Enable` / `Disable` / `Revoke` / `Open Panel` / `Re-Scan Guard` + `Local Folder Install...` modal button.
3. **`PluginDetailTabs.tsx` (Center Pane Body)**:
   - Clean `UnderlineTabs`:
     - **`DETAILS`**: Overview, extension points, usage instructions, quick invoke sandbox (for approved plugins).
     - **`PERMISSIONS & SECURITY`**: Complete 3-layer Guard Scan report, permission matrix (`filesystem`, `network`, `secrets`, `egress`), consent & isolation invariants (`RT-10`).
     - **`METHODS & EVIDENCE`**: Live RPC method invocation & Rule Evidence ledger (`getRuleEvidence` / `postRuleEvidence`).
4. **`PluginMetadataRail.tsx` (Right Pane, `224px` desktop, folds cleanly below Details on `<1120px`)**:
   - **Plugin Info** table: `Identifier`, `Version`, `Runtime`, `Status`, `Manifest Hash`.
   - **Categories**: Clean tag pills (`Appearance`, `Linter`, etc.).
   - **Capabilities**: Declared permissions & extension points list.
   - **Resources**: Repository / Guide / Local Path actions.
5. **`PluginLocalInstallModal.tsx`**: Clean popup modal for installing a plugin from a local directory path or custom manifest (declutters the main view while preserving 100% of local install & 3-layer scan workflows!).

---

## 4. Verification Matrix

### Stage 1B Verification Gate (Before PR #15)
| Check ID | Scope | Exact Command / Evidence |
| :--- | :--- | :--- |
| `V1B-GO` | Go agent clients, Antigravity runner, runner details API | `go test -race ./internal/agent/... ./internal/runners/... ./internal/api/...` |
| `V1B-TS` | TypeScript compilation & atomic unit tests (`effortCatalog`, `mascotRegistry`, `TopBar`, `SecondaryExplorer`, `atoms`) | `cd web && npx tsc --noEmit && npx vitest run` |
| `V1B-CSP` | Zero inline `style=`, zero raw hex in new CSS, brace balance | Independent Carbon audit script + `grep` verification |
| `V1B-BUILD` | Production bundle + `internal/webui/dist` 1:1 sync + `CGO_ENABLED=0` binary | `cd web && npm run build`, `diff -rq web/dist internal/webui/dist`, `CGO_ENABLED=0 go build ./cmd/zoorompt` |
| `V1B-E2E` | Live Headless Chrome E2E across **3 viewports**: `1440×900` (PC), `1024×768` (Tablet), `390×844` (Mobile) | Verify: 0px horizontal overflow across all 3 viewports; Claude/Codex/Antigravity complete models + direct `#topbar-effort-select`; Zoo Mascot (`lion-cub` default) visible in TopBar right + switchable to `rabbit`/`corgi`/`custom` in Settings Appearance; 0 console/CSP/5xx errors; visual screenshot inspection! |

### Stage 2 Verification Gate (Before PR #16)
| Check ID | Scope | Exact Command / Evidence |
| :--- | :--- | :--- |
| `V2-TS` | All new atomic view modules (`editor/*`, `playground/*`, `plugins/*`) + unit tests | `cd web && npx tsc --noEmit && npx vitest run` |
| `V2-BUILD` | Bundle sync + `CGO_ENABLED=0` binary + `go test -race ./...` | Full Go + Web green build |
| `V2-E2E` | Live Headless Chrome E2E across Editor (with Colab Output `compact`/`expanded`/`fullscreen`), A/B Lab, Timeline, Playbook, and VS Code 3-Pane Plugins at `1440×900`, `1024×768`, `390×844` | Verify: ZERO `1->2->3->4` stepper present; Colab output expands generously; VS Code 3-pane Plugins renders Installed/Recommended + Details/Permissions/Methods + Metadata rail; 0px overflow; 0 console/CSP/5xx errors; visual screenshot inspection! |
