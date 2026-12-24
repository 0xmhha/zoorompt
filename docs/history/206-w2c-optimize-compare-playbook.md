# 206 — W2-C: Prompt Optimize, Quick A/B & Knowledge Playbook UI

Date: 2026-12-24
Branch: `feat/usable-workbench-v1`
Agent: W2-C (Prompt Optimize, Quick A/B & Knowledge Playbook Engineer)

## 1. Scope Received

Deliver the usable prompt-engineering iteration loop strictly within owned files, adhering to strict CSP (`style-src 'self' 'nonce-...'` — zero inline `style={{...}}` attributes) and full backward compatibility with `App.tsx`:

1. **Create `web/src/views/PlaybookView.tsx`** — Append-only Knowledge Playbook & Prompt Learning Hub (`Prompt Knowledge Playbook`).
2. **Upgrade `web/src/views/EditorPlaygroundView.tsx`** — Guided 4-step workflow strip, inviting welcome empty state, built-in AI Optimize (`v1 → v2`) assistant panel with color-coded Unified Diff & N-11 security scan display, streamlined 1-Click Quick A/B Compare (`v1 vs v2`), enhanced Playground run results with 1-click Optimize & Playbook save follow-ups, progressive disclosure (`uiMode: "guided" | "advanced"`), and inline Korean `<HelpTip>` explanations.
3. **Document results in `docs/history/206-w2c-optimize-compare-playbook.md`**.

## 2. Files Created / Modified

- `web/src/views/PlaybookView.tsx` (NEW)
- `web/src/views/EditorPlaygroundView.tsx` (UPGRADED)
- `docs/history/206-w2c-optimize-compare-playbook.md` (NEW)

## 3. Exported Symbols & Contracts

### `web/src/views/PlaybookView.tsx`
- **`PlaybookViewProps`**:
  - `project: ProjectDTO | null`
  - `activeVersion: VersionDTO | null`
  - `activeExperimentId: string | null`
  - `activeRunId: string | null`
  - `playbook: ProjectPlaybookDTO | null`
  - `loading?: boolean`
  - `onRefresh: () => Promise<void>`
  - `onAddNote: (input: { versionId?: string; experimentId?: string; runId?: string; category: PlaybookNoteCategory; title: string; body: string; tags?: string[] }) => Promise<void>`
  - `onOpenVersion?: (versionId: string) => void`
  - `onOpenExperiment?: (experimentId: string) => void`
  - `onOpenCreateProject: () => void`
  - `onLoadSampleProject?: () => Promise<void>` *(optional convenience CTA for empty state)*
- **`PlaybookView`** (`React.FC<PlaybookViewProps>`):
  - Empty state (`data-testid="playbook-empty-state"`) when no project is selected.
  - Header with `<IconPlaybook />`, `<HelpTip>`, aggregate counts, and Refresh action.
  - Quick Capture Card ("새 인사이트 / 배운 규칙 기록"): category selector pills (`insight`, `pitfall`, `rule`, `todo`), title, body, comma-separated tags, active version/experiment/run context link checkbox, and append-only save action.
  - Filterable Knowledge Feed: category filter pills with counts, full-text + tag search input, clickable `#tag` chips, and clickable linked version/experiment buttons.
  - Two-Column Evidence Grid:
    - Left: Prompt Evolution Ledger (`v1 → v2 → v3`) + A/B Experiment Win Rates with Arm A vs Arm B pass rate deltas (`%p`).
    - Right: Experiment-Verified Claims (`verified` / `refuted` / `hypothesis`) + Active Layered Guides (`common` / `vendor` / `model`, safe `http(s)://` links only).

### `web/src/views/EditorPlaygroundView.tsx`
- Preserves **100% of existing props and behavior** (CodeMirror 6 Markdown editor with strict CSP nonce, multi-file tabs, child version save, plugin linter/formatter invoke, inline LSP diagnostics & candidate fixes, 5-kind grader builder, `claude plugin eval` importer, formal interleaved A/B experiment creator with INF-05 Fisher power & N-05 server estimate & D-09 confound warnings, experiment start/resume/cancel controls, and isolated Playground single/multi-turn execution + Scenario recorder).
- Preserves **`computeFisherPowerEstimate(repeats: number)`**.
- Adds **backward-compatible optional props** to `EditorPlaygroundViewProps`:
  - `uiMode?: UIExperienceMode` (default `"guided"`)
  - `latestPlaygroundRun?: PlaygroundRunResponseDTO | null` (default `null`)
  - `onOpenAgentCenter?: () => void`
  - `onOpenTutorials?: () => void`
  - `onOptimizeVersion?: (input: { goal: string; targetFile: string; runId?: string; experimentId?: string; includeGuides?: boolean }) => Promise<OptimizeVersionResponseDTO | null>`
  - `onQuickCompare?: (input: { aVersionId: string; bVersionId: string; promptMessage: string; criteria: string; repeats: number; costCap: number }) => Promise<QuickCompareResponseDTO | null>`
  - `onNavigateToExperiment?: (experimentId: string) => void`
  - `onQuickSavePlaybookNote?: (input: { category: PlaybookNoteCategory; title: string; body: string; versionId?: string; runId?: string }) => Promise<void>`
- **Key UX Additions**:
  - **Guided 4-Step Workflow Strip** (`data-testid="guided-workflow-strip"`): `① 작성/가져오기` → `② AI 실행·디버깅` → `③ AI 최적화 (v1→v2)` → `④ v1 vs v2 비교 & 플레이북 축적` with direct navigation and active agent indicator.
  - **Welcome Empty State**: 4 clear CTAs ("샘플 스킬로 바로 체험하기", "+ 새 프로젝트 만들기", "인터랙티브 튜토리얼 열기", "AI Agent 연결 설정").
  - **AI Optimize Panel (`.optimize-panel`)**: Agent/Model display + "에이전트 변경", 4 quick-goal preset chips, goal textarea, execution trace/guide evidence toggle, loading skeleton, Summary/Rationale/Evidence/Expected Improvements, N-11 security scan alert, color-coded Unified Diff Viewer (`.optimize-diff-lines`, `.diff-add`, `.diff-remove`), 1-click "이 개선안으로 새 버전(v2) 저장" (`originKind: "suggestion"`), and post-save "비교 화면(v1 vs v2)으로 이동 →" CTA.
  - **Quick A/B Compare Card (`.quick-compare-card`)**: Arm A / Arm B selectors (auto-targeted to previous vs latest version), editable default Test Prompt & Criteria, repeat selector (`1`, `2`, `3`, `5`), Cost Cap, explicit provider consent checkbox, and "v1 vs v2 비교 실행 → 타임라인 디버깅" button navigating via `onNavigateToExperiment`.
  - **Playground Result Follow-ups**: Clear Agent Final Reply, Model/Tokens/Latency/Cost summary, Trace Steps, plus "이 실행 결과로 AI 개선안 만들기" (attaches `runId` and opens Optimize in Editor) and "인사이트를 플레이북에 저장" (inline quick-capture form).
  - **Progressive Disclosure & HelpTips**: Inline Korean `<HelpTip>` popovers on Cost Cap, Repeats/Fisher Power, Criteria, Harness vs Controlled, and Plugin Linter/Formatter; collapses formal multi-grader/experiment creator into `<details className="guided-disclosure">` when `uiMode === "guided"` and expands directly when `uiMode === "advanced"`.

## 4. Verification Results

- `npm --prefix web run typecheck` → **PASS** (`tsc --noEmit`, 0 errors)
- `npm --prefix web test` → **PASS** (`2 passed (2)`, `41 passed (41)`)
- Strict CSP inline-style audit (`grep -n "style=" web/src/views/PlaybookView.tsx web/src/views/EditorPlaygroundView.tsx`) → **PASS** (`0 matches`, zero inline styles)
