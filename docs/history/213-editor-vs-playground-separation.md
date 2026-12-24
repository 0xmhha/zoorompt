# 213 — Editor vs Playground Separation & Immediate Execution UX Redesign

## Context & Request
User product feedback highlighted two major usability issues on `feat/usable-workbench-v1`:
1. `Editor` (`⌘1`) and `Playground` (`⌘2`) overlapped in purpose (both mounted CodeMirror 6 and mixed single-run exploration with A/B setup).
2. After writing or editing a prompt/skill, it was unclear which button to click to execute it and inspect live AI output.

## Changes Made

### 1. `web/src/views/EditorPlaygroundView.tsx`
- **Prop contract alignment (backward-compatible)**:
  - `onSaveChildVersion` now supports returning `Promise<VersionDTO | null | void>` so Editor can auto-save unsaved edits and immediately pass the newly saved `versionId` to execution.
  - `onLaunchPlayground` now accepts optional `versionId?: string`.
- **Editor (`mode === "editor"`, `⌘1`) — 프롬프트·스킬 작성 & 즉시 테스트 실행 스튜디오**:
  - Removed redundant internal `"Prompt & Skill Editor | Isolated Playground"` tab switcher; kept crisp 4-step workflow bar (`① Editor 작성·실행` → `② AI 최적화 (v1→v2)` → `③ Playground A/B 비교` → `④ Timeline 디버깅 & Playbook`) + contextual `"A/B 비교 실험실 (Playground) →"` button when `versions.length >= 2`.
  - Added compact Editor header with role badge (`Editor · 프롬프트/스킬 작성 & 즉시 실행`), dirty-state badge (`미저장 수정됨`), `✨ AI로 개선안 생성 (v1 → v2)`, `Import`, version label input, and `Save Version`.
  - Built 2-column `.editor-studio-grid` (`minmax(0, 1.15fr) minmax(300px, 0.85fr)`, stacking below `1120px`):
    - **Left**: File tabs + `+ Add File` + installed Linter/Formatter quick buttons, authoring format hint (plain prompt vs SKILL.md frontmatter), CodeMirror 6 (`data-testid="cm6-editor"`), collapsible AI Optimize (`v1 → v2`) diff panel, and compact Inline Diagnostics & Candidate Fixes.
    - **Right (`data-testid="editor-run-console"`)**: Active agent pill + `"변경"`, test message textarea (`data-testid="editor-test-input"`) with `⌘Enter`/`Ctrl+Enter` execution and quick-fill chips (smart context suggestion + saved cases), unmistakable primary Run button (`data-testid="editor-run-btn"`) with zero hidden blocking checkbox and auto-save-before-run when modified, compact cost cap (`$0.25`) + data class footer, and live result/trace panel (`data-testid="editor-run-result"`) with Agent Reply, clickable Trace Steps, 3 next-step CTAs (`✨ 이 결과로 AI 개선안 만들기`, `⚖️ Playground에서 A/B 비교`, `📌 플레이북에 저장`), multi-turn follow-up transcript, and `"멀티턴 시나리오로 저장"`.
- **Playground (`mode === "playground"`, `⌘2`) — A/B 비교 테스트 & 디버깅 실험실 (`data-testid="playground-ab-lab"`)**:
  - Removed duplicated CodeMirror 6 editor completely.
  - Added clear header + `<HelpTip>` explaining Editor vs Playground vs Timeline + `"← Editor에서 프롬프트 수정/단독 실행"`.
  - Added actionable guiding banner when `versions.length < 2` (`"Editor로 이동해서 v2 만들기 →"`).
  - Section 1 (`data-testid="playground-ab-runner"`): Side-by-side Arm A (`Base`) vs Arm B (`Candidate`) selectors with file summaries, test prompt with saved-case quick-fill chips, success criteria + `<HelpTip>`, repeats selector (`1회 빠른 비교`, `2회`, `3회`, `5회 통계 검증`) with live Fisher exact power badge, cost cap (`$1.00`), and unmistakable primary CTA (`data-testid="playground-start-ab-btn"`) with no extra checkbox lock.
  - Section 2 (`data-testid="playground-experiments-list"`): Rich A/B experiment cards showing Arm A vs Arm B version labels, runner/model, status, spent/cap USD, verdicts, Start/Resume/Cancel controls, and prominent `"🔍 타임라인 & Diff 심층 디버깅 열기 →"` CTA.
  - Section 3: 2-column layout for reusable Test Cases + deterministic 5-kind Graders + eval folder importer (left) and Multi-turn Scenarios + progressive-disclosure formal multi-case Experiment Builder & Server Cost Estimator (right).

### 2. `web/src/components/UnifiedNavRail.tsx`
- Updated navigation tooltips for `editor`, `playground`, and `timeline` to clearly differentiate their roles (`⌘1`, `⌘2`, `⌘3`).

### 3. `web/src/views/TutorialsView.tsx`
- Updated `ONBOARDING_TOUR_STEPS` steps 1 & 2 to reflect the separated Editor (author + immediate test run + AI optimize) and Playground (v1 vs v2 A/B comparison & debugging lab) workflows.

### 4. `web/src/styles/layout.css`
- Added OKLCH styles for `.editor-studio-grid`, `.editor-run-console`, `.editor-run-cta`, `.editor-dirty-badge`, `.quick-fill-chips`, `.ab-lab-header`, `.ab-experiment-card`, `.ab-arm-pair`, and updated `.split-2` to use `minmax(0, 1fr)` with `min-width: 0` children for zero horizontal overflow at `1440×900`.

## Verification
- `grep -n "style=" web/src/views/EditorPlaygroundView.tsx web/src/components/UnifiedNavRail.tsx web/src/views/TutorialsView.tsx` → **0 inline styles** (strict CSP preserved).
- `npm --prefix web run typecheck` → **0 errors across all owned files** (note: pre-existing missing `VersionDTO` import at `web/src/App.tsx:1128` flagged for orchestrator).
- `npm --prefix web test` → **41/41 PASS** (`schemas.test.ts` 25/25, `reducers.test.ts` 16/16).
