# 207 — W2-D: Tutorials UX, Synced Diff / Timeline Help & Wave 2 Design System Styles

- **Date**: 2026-12-24
- **Branch**: `feat/usable-workbench-v1`
- **Track**: Wave 2 — W2-D (Tutorials UX, Timeline Help & Design System Styler)
- **Owned Files**:
  - `web/src/views/TutorialsView.tsx` (UPGRADED)
  - `web/src/views/SyncedDiffTimelineView.tsx` (UPGRADED)
  - `web/src/styles/layout.css` (APPENDED Wave 2 styles)
  - `docs/history/207-w2d-tutorials-timeline-styles.md` (NEW)

---

## 1. Scope Received

1. **`web/src/views/TutorialsView.tsx`**:
   - Auto-select `workshops[0]` and `workshops[0].steps[0]` via `useEffect` whenever `workshops` arrives from `/api/tutorials` (supporting the 3 auto-seeded built-in workshops: `zoorompt-quickstart`, `claude-opus-sonnet-skills`, `antigravity-neon-hydrogen-prompts`) and preload its `starterPrompt` into CodeMirror 6 immediately.
   - Render visual workshop selector cards (`.workshop-card-grid`, `.workshop-card`, `.workshop-card.active`) with layer badges (`Common`, `Claude Code`, `Antigravity`), step count, and live completion progress counter.
   - Add an interactive toggleable **"핵심 옵션 & 용어 가이드 (Workbench Glossary)"** panel (`.glossary-grid`, `.glossary-card`) explaining all 9 core options and concepts in plain Korean (`harness` vs `controlled` mode, `effort`, `local-only`/`redacted`/`shareable`, `Change Units`, `Decision Timeline & Divergence`, `Context Ledger`, `9-4 Verdict & Fisher Exact p`, `Blind Vote`, `Plugin Guard & Left Rail`) with category filters and 1-click navigation shortcuts.
   - Keep existing interactive CodeMirror 6 starter editor, progressive hints, deterministic Check Solution button, `@codemirror/merge` Verified Answer Diff, shareable experiment export, Guided UI Tour, and wrap custom Git/Local workshop import inside a collapsible `<details>`.

2. **`web/src/views/SyncedDiffTimelineView.tsx`**:
   - Preserve 100% backward compatibility on `SyncedDiffTimelineViewProps` and add optional callbacks:
     - `onQuickOptimizeFromExperiment?: (experimentId: string) => void`
     - `onSaveFindingToPlaybook?: (title: string, body: string, experimentId?: string) => void`
     - `onOpenPlaygroundCompare?: () => void`
   - Add accessible `<HelpTip>` popovers on `Synced Diff & Change Units`, `Dual-Lane Decision Timeline & Divergence`, `9-4 / Fisher Verdict`, and `Blind Pairwise Vote`.
   - Add 2 experiment header action buttons when `activeExperimentId` is active:
     - `<IconSparkles /> 이 실험 결과로 AI 최적화`
     - `<IconPlaybook /> 발견 사항 플레이북에 기록` (summarizing compared versions, 9-4 verdict, first divergence step, and selected change unit/trace step)
   - Upgrade the `!bundle` empty state (and zero-trace timeline empty state) with a clear 3-pillar debugging guide and a 1-click **"Playground에서 v1 vs v2 빠르게 비교하기"** CTA button (`onOpenPlaygroundCompare`).

3. **`web/src/styles/layout.css`**:
   - Append strict-CSP-compliant (zero inline `style={{}}`, zero remote URLs), OKLCH light+dark-adaptive styles for all Wave 2 components (`HelpTip`, AI Agent Connection Center `.agent-modal` & `.runner-card*`, TopBar `.guided-mode-pill` & `.agent-status-btn`, Left Nav Rail `.nav-plugins-scroll` & `.nav-plugin-dot`, Dedicated `.plugin-panel` & `.toggle-switch`, `.workflow-stepper`, `.optimize-panel` & `.quick-compare-card`, `.playbook-*` & `.evolution-row`, and Tutorials `.workshop-card*`, `.glossary-*`, `.details-disclosure`).

---

## 2. Exported Symbols & Contracts

### `web/src/views/TutorialsView.tsx`
- `export interface TutorialsViewProps` (unchanged, 100% backward-compatible)
- `export const TutorialsView: React.FC<TutorialsViewProps>`

### `web/src/views/SyncedDiffTimelineView.tsx`
- `export type DiffNoiseFilter` (unchanged)
- `export function filterChangeUnits(units: ChangeUnitDTO[], filter: DiffNoiseFilter): ChangeUnitDTO[]` (unchanged)
- `export interface SyncedDiffTimelineViewProps` (all existing props preserved + 3 optional props):
  - `onQuickOptimizeFromExperiment?: (experimentId: string) => void`
  - `onSaveFindingToPlaybook?: (title: string, body: string, experimentId?: string) => void`
  - `onOpenPlaygroundCompare?: () => void`
- `export const SyncedDiffTimelineView: React.FC<SyncedDiffTimelineViewProps>`

### `web/src/styles/layout.css`
Appended Wave 2 class families:
- Help popovers: `.help-tip-wrap`, `.help-tip-trigger`, `.help-tip-popover` (`.align-left`, `.align-right`, `.align-center`, `z-index: 60`, `max-width: 280px`), `.help-tip-title`, `.help-tip-body`, `.help-tip-impact`, `.help-tip-impact-label`
- Agent Connection Center: `.agent-modal`, `.runner-card-grid`, `.runner-card`, `.runner-card.active`, `.runner-card-head`, `.runner-model-chips`, `.runner-model-chip`, `.runner-model-chip.selected`, `.runner-test-result`, `.runner-test-result.ok`, `.runner-test-result.err`
- TopBar & Guided Mode: `.guided-mode-pill`, `.guided-mode-btn`, `.guided-mode-btn.active`, `.agent-status-btn`
- Left Nav Rail Plugins: `.nav-rail-divider`, `.nav-rail-section-label`, `.nav-plugins-scroll`, `.nav-plugin-item`, `.nav-plugin-icon-wrap`, `.nav-plugin-dot`
- Plugin Panel: `.plugin-panel`, `.plugin-panel-header`, `.plugin-action-bar`, `.plugin-result-card`, `.toggle-switch`, `.toggle-switch.on`, `.toggle-switch-knob`, `.where-used-pills`
- Workflow Stepper: `.workflow-stepper`, `.workflow-step`, `.workflow-step.active`, `.workflow-step.done`
- Optimize & Quick Compare: `.optimize-panel`, `.optimize-presets`, `.optimize-preset-chip`, `.optimize-diff-box`, `.optimize-diff-line` (`.op-add`, `.op-remove`, `.op-context`), `.quick-compare-card`
- Playbook: `.playbook-view`, `.playbook-grid`, `.playbook-note-card`, `.playbook-category-pill`, `.playbook-cat-insight`, `.playbook-cat-pitfall`, `.playbook-cat-rule`, `.playbook-cat-todo`, `.evolution-row`
- Tutorials & Glossary: `.workshop-card-grid`, `.workshop-card`, `.workshop-card.active`, `.glossary-grid`, `.glossary-card`, `.details-disclosure`, `.details-summary`, `.details-body`

---

## 3. Verification Results

- Inline style check (`grep -n "style=" web/src/views/TutorialsView.tsx web/src/views/SyncedDiffTimelineView.tsx`) → **ZERO inline styles** (strict CSP `style-src 'self' 'nonce-...'` respected)
- `npm --prefix web run typecheck` (`tsc --noEmit`) → **PASS**
- `npm --prefix web test` (`vitest run`) → **PASS** (`2/2` test files, `41/41` tests passing)
- `npx --prefix web vite build web --outDir <mktemp> --emptyOutDir` → **PASS** (clean CSS & TSX bundle build, zero raw/build artifacts written to repo per `N-07`)
