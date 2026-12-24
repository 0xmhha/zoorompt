# QA-E2E Round 4: Editor Studio vs. Playground A/B Lab & Plain-Prompt Audit

- **Date**: 2026-12-24
- **Auditor**: Independent QA & Product UX Auditor (Headless Google Chrome via CDP, `1440×900`)
- **Target Binary**: Rebuilt `./zoorompt serve --no-browser --data-dir /tmp/zoorompt-e2e-round4-data-...` (isolated temporary data directory per N-07; cleaned up on exit)
- **Browser / Runtime**: Google Chrome (macOS, `--headless=new`, `1440×900`, DPR 1) driven via Node `v24.21.0` native `WebSocket` + `fetch` CDP harness
- **Screenshots Directory** (outside repo): `/Users/wm-it-25_0220/.gemini/antigravity-cli/brain/85590ebc-5b7d-47ec-bdcb-929434fef0ad/scratch/e2e_round4/`

---

## 1. Executive Summary & Telemetry Scorecard

| Metric | Observed Result | Verdict |
|---|---|---|
| Browser Console Errors / Warnings | `0` / `0` | **PASS** |
| Uncaught Page Exceptions | `0` | **PASS** |
| HTTP `4xx` / `5xx` Responses | `0` / `0` | **PASS** |
| `CAPTURE_PROXY_FORBIDDEN` Alerts | `0` | **PASS** |
| Top-Level Shell Width (`1440×900`) | `1440px` exact (`3 / 3` screens) | **PASS** |
| `RightInspector` Visible inside `1440×900` | `3 / 3` screens | **PASS** |
| Screenshots Captured & Visually Audited | `3 / 3` | **COMPLETE** |

**Overall Verdict: PASS (with 1 minor P1 navigation polish & 1 tiny P2 CSS word-wrap polish).**
The new separation between **Editor (`⌘1`: Write, Immediate Test Run & AI Optimize)** and **Playground (`⌘2`: Dedicated A/B Compare & Debug Lab)** is a night-and-day UX upgrade, and plain prompts without YAML frontmatter now govern Claude Code cleanly on turn 1 via `--append-system-prompt-file` with seamless auto-save!

---

## 2. Focused Check Matrix

| Check | Requirement | Round 4 Live Evidence | Screenshot | Verdict |
|---|---|---|---|---|
| **1. Editor Studio Immediate Live Run** | `[data-testid="editor-run-console"]`, `[data-testid="editor-test-input"]`, `[data-testid="editor-run-btn"]` visible with zero blocking checkbox; live Claude Code run succeeds beside editor | `checkboxesInConsole: 0`, button `"▶ 지금 실행 (claudecode · sonnet)"`, quick chips visible. Live run returned **HTTP 201** (`2116ms`, `$0.0333`), activated `sample-chart-skill:sample-chart-skill`, displayed 3 trace steps + 3 next-step buttons (`AI 개선안 만들기`, `Playground에서 A/B 비교`, `플레이북에 저장`) right beside editor. *(Note R4-P1-1: clicking "샘플 스킬로 바로 체험하기" still landed on `Timeline` instead of staying on `Editor`.)* | `01_editor_studio_live_run.png` | **PASS** *(see R4-P1-1)* |
| **2. Plain Korean Prompt Auto-Save & Run** | Brand-new project (0 versions), plain prompt without YAML frontmatter → dirty badge + auto-save button label → click Run without manual Save → auto-saves `v1` & reply starts with `[ZOOROMPT-OK]` | Started at `VERSION LINEAGE (0)`. Typing `"모든 답변은 반드시 [ZOOROMPT-OK] 태그로 시작하고 한 줄로 답하세요."` showed `[data-testid="editor-dirty-badge"]` (`미저장 수정됨`) and changed button to `"▶ 현재 내용 저장 후 바로 실행 (claudecode · sonnet)"`. Clicking Run directly fired `POST /versions` (**201**) → `POST /playground/runs` (**201**, `1221ms`), auto-saved `v1-edit`, cleared dirty badge, and produced live reply: **`"[ZOOROMPT-OK] 안녕하세요, 지금 대화에는 위치 정보와 실시간 날씨 데이터가 없어 확답하기 어려우니, 지역을 알려주시면 웹 검색으로 확인해 드릴게요."`** | `02_editor_plain_prompt_autosave_run.png` | **PASS** *(see R4-P2-1)* |
| **3. Dedicated Playground A/B Compare Lab** | `[data-testid="playground-ab-lab"]` has zero duplicated CodeMirror editor, crisp Arm A vs Arm B selector, unmistakable `[data-testid="playground-start-ab-btn"]` with zero blocking checkbox, `scrollWidth <= 1440` | `cm6EditorCount: 0`, Arm A (`v1-baseline (d3e464)`) vs Arm B (`v2-strict-stdlib (a0cfdb)`), primary CTA `"▶ A/B 비교 실험 시작 (Arm A vs Arm B) → 타임라인 디버깅"` enabled (`startAbBtnDisabled: false`), `checkboxesInQuickCompare: 0`, `docScrollWidth: 1440`, `stageScrollOverflowX: false`. | `03_playground_ab_lab.png` | **PASS** |

---

## 3. Minor Findings Observed

### R4-P1-1 (Minor UX Navigation): `"샘플 스킬로 바로 체험하기"` Still Navigates to `Timeline` Instead of Staying in `Editor` (`⌘1`)
- **Evidence**: After clicking `"샘플 스킬로 바로 체험하기"` on the Welcome Editor (`editor-empty-state`), `activeNav` switched to `"Timeline"` (`Synced v1 ↔ v2 Diff & Decision Timeline`) instead of opening the new **Editor Studio** (`⌘1`).
- **Root Cause**: `APPEND_PROJECT` in `web/src/state/workspaceReducer.ts:375` sets `hasUserChosenNav: false`, so the subsequent `HYDRATE_PROJECT_CONTEXT` sees 2 seeded versions (`v1-baseline`, `v2-strict-stdlib`) and invokes `resolveInitialNav(2, 0)` → `"timeline"`.
- **Recommended Fix**: In `APPEND_PROJECT` (`web/src/state/workspaceReducer.ts:375`), keep `hasUserChosenNav: true` (or explicitly preserve `nav: "editor"` when creating/seeding a new project) so first-time users immediately land in the new Editor Studio with the 1-click Run Console ready.

### R4-P2-1 (Tiny CSS Overflow): Unbreakable `<sha256>:<sha256>` Skill Name in Trace Step `#1` Causes Minor Inner Horizontal Scroll
- **Screenshot**: `02_editor_plain_prompt_autosave_run.png`
- **Evidence**: For an unnamed plain prompt, `#1 1. 뇌에 입력됨` displays `c9e24caa05082ca759f916862133f566:c9e24caa05082...` without spaces, slightly overflowing the right edge of the trace step card (`stageScrollOverflowX: true`, while `docScrollWidth` and `shellScrollWidth` remain `1440`).
- **Recommended Fix**: Add `overflow-wrap: anywhere; word-break: break-word;` to trace step summary text in `web/src/styles/layout.css` (and optionally deduplicate icon + emoji on the 3 next-step action buttons in `EditorPlaygroundView.tsx`).

---

## 4. Round 4 Screenshot Artifact Index

All 3 screenshots (`1440×900` PNG) saved outside the git repository in `/Users/wm-it-25_0220/.gemini/antigravity-cli/brain/85590ebc-5b7d-47ec-bdcb-929434fef0ad/scratch/e2e_round4/`:

1. `01_editor_studio_live_run.png` — Redesigned Editor Studio with live `sample-chart-skill` execution (`2116ms`, 3 trace steps, 3 next-step buttons, zero blocking checkbox, full RightInspector Context Ledger + Run Artifacts)
2. `02_editor_plain_prompt_autosave_run.png` — Plain Korean prompt (no YAML frontmatter) auto-saved as `v1-edit` and executed in 1 click, returning `[ZOOROMPT-OK]` single-line reply on turn 1
3. `03_playground_ab_lab.png` — Dedicated Playground A/B Compare Lab with zero duplicated CM6 editor, Arm A vs Arm B selectors, unmistakable primary start button (zero blocking checkbox), and `1440px` crisp layout
