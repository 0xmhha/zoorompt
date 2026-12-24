# QA-E2E Round 1: Independent Real-Browser User & UX Audit

- **Date**: 2026-12-24
- **Auditor**: Independent QA & Product UX Auditor (Headless Google Chrome via CDP, `1440×900`)
- **Target Binary**: `./zoorompt serve --no-browser --data-dir /tmp/zoorompt-e2e-round1-data-...` (isolated temporary data directory per N-07; cleaned up on exit)
- **Browser / Runtime**: Google Chrome (macOS, `--headless=new`, `1440×900`, DPR 1) driven via Node `v24.21.0` native `WebSocket` + `fetch` CDP harness
- **Screenshots Directory** (outside repo): `/Users/wm-it-25_0220/.gemini/antigravity-cli/brain/85590ebc-5b7d-47ec-bdcb-929434fef0ad/scratch/e2e_round1/`

---

## 1. Executive Summary & Telemetry Scorecard

| Metric | Observed Result | Verdict |
|---|---|---|
| Browser Console Errors (`Runtime.consoleAPICalled[error]`) | `0` | PASS |
| Browser Console Warnings | `0` | PASS |
| Uncaught Page Exceptions (`Runtime.exceptionThrown`) | `0` | PASS |
| HTTP `4xx` Responses | `0` | PASS |
| HTTP `5xx` Responses | **`1`** (`POST /api/playground/runs` → `500`) | **FAIL (P0-2)** |
| Browser Network Log Errors | **`1`** (linked to `500` above) | **FAIL (P0-2)** |
| Broken Images | `0` | PASS |
| Screenshots Captured & Visually Audited | `12 / 12` (`01`–`12`) | COMPLETE |
| **Defects Identified** | **3 P0 Blockers · 3 P1 Functional/UX · 6 P2 Polish** | **ACTION REQUIRED** |

### Overall Assessment
The core architecture — single-use bootstrap auth, live Claude Code CLI integration (`2.7s` live ping, `12.3s` live AI Optimize `v1 → v2` with structured Unified Diff), Remix/VS Code-style 3-Layer Security Guard plugin installation with Left Navigation Rail panels and zero-JSON Python Linter execution, Synced Diff Timeline (`@codemirror/merge`), Append-Only Knowledge Playbook, and OKLCH Light/Dark contrast — is remarkably solid.

However, real-browser end-to-end execution immediately uncovered **three P0 blockers** and **three P1 functional/UX bugs** that prevent a first-time desktop (`1440×900`) user from completing core journeys smoothly:
1. **P0-1**: Built-in Tutorials silently fail Zod validation (`workshopId: ULIDSchema` rejects slug IDs) and render `0` workshops.
2. **P0-2**: `POST /api/playground/runs` returns **HTTP 500** (`anthropic_api_key` missing) for OAuth-ready `claudecode` (`harness` mode) because backend defaults `AuthMode` to `api_key`.
3. **P0-3**: `.app-shell` + `.topbar` overflows horizontally to **`1803px–1937px`** at `1440×900`, pushing `Agents`, `간편 모드`, cost meter, `⌘K/⌘B/⌘I`, Theme toggle, stage header right edges, and the entire Right Inspector off-screen.

---

## 2. Journey-by-Journey Verification Matrix

| Journey | Scope | Status | Key Evidence | Screenshots |
|---|---|---|---|---|
| **J1: Auth & Welcome** | Bootstrap URL `#code` strip, auto-runner, welcome empty state | **PARTIAL FAIL** (P0-3, P1-2, P1-3) | `#code` stripped (`http://127.0.0.1:57511/`), `claudecode` (`sonnet`) auto-selected (NOT `[unavailable]`). **Bug**: booted into `Timeline` of `tutorial:zoorompt-quickstart` instead of Editor welcome state; TopBar overflowed to `1937px`. | `01_welcome_editor.png` |
| **J2: Agent Center & Live Tests** | Priority runners (`claudecode`, `antigravity`), live calls | **PARTIAL FAIL** (P1-1, P2-4) | All 6 runners detected. `claudecode` (`sonnet`) **PASS** (`claude-sonnet-5-6`, `2761ms`, `"OK"`). `antigravity` (`gemini-4-hydrogen-low`) **FAIL** (`--model gemini-4-hydrogen-low conflicts with --effort=medium`); re-test with `gemini-4-hydrogen-medium` **PASS** (`6654ms`, `"OK"`). | `02_agent_connect_modal.png`, `03_agent_live_tested.png` |
| **J3: Tutorials & Glossary** | 3 built-in workshops, starter grading, Glossary | **FAIL (P0-1)** · Glossary **PASS** (P2-3) | Raw `GET /api/tutorials` returned HTTP `200` with 3 workshops, but UI showed `0` workshops due to `ULIDSchema` rejection. Glossary rendered all 9 Korean cards cleanly (1 heading clipped). | `04_tutorials_workshop.png`, `05_tutorials_glossary.png` |
| **J4: Plugins & Left Rail Panel** | 1-click scan/install Linter + Snippets, Left Rail emerald dot, 1-click Linter run | **PASS** (P2-2) | Both plugins scanned (`warn` verdict, 3 security checkboxes, `tree_sha256` locked), immediately added to Left Rail with emerald dots. Linter panel executed Python subprocess (`PID 34979`) via 1-click action and rendered metric-table & key-value cards with zero raw JSON editing. | `06_plugins_manager_installed.png`, `07_plugin_left_rail_panel.png` |
| **J5: Optimize, Playground, Timeline** | Sample Skill, `<HelpTip>`, Live AI Optimize `v1→v2`, Playground run, Timeline diff | **PARTIAL FAIL** (P0-2, P1-2) | Sample Skill button unreachable (worked around via `+ New Project`). `<HelpTip>` positioned cleanly (`538,51 → 818,224`, zero clip). Live AI Optimize (`claudecode/claude-sonnet-5-6`, `12327ms`) rendered Summary, Rationale, 43-line Unified Diff & saved `v2-ai-opt`. **Playground Run failed HTTP 500**. Timeline rendered `v1 ↔ v2` `@codemirror/merge` (`32/32 units`) + 4 `<HelpTip>`s. | `08_editor_ai_optimize_diff.png`, `09_playground_live_run.png`, `10_timeline_diff_debug.png` |
| **J6: Playbook & Light/Dark Mode** | Append-only note, Evolution Ledger, OKLCH Light & Dark check | **PASS** | Saved `insight` note linked to `v2-ai-opt` alongside `Prompt Evolution Ledger (2)`. Light mode (`oklch(0.972 0.004 80)`) & Dark mode (`oklch(0.135 0.003 260)`) both have crisp, high-contrast typography with zero unreadable surfaces. | `11_playbook_light.png`, `12_workbench_dark.png` |

---

## 3. Detailed Defect Register

### P0 Blockers

#### P0-1: Built-in Tutorials Render `0` Workshops in UI Due to `WorkshopDTOSchema` Rejecting Non-ULID Workshop Slugs
- **Screenshots**: `04_tutorials_workshop.png`, `05_tutorials_glossary.png`
- **Repro Steps**:
  1. Launch `./zoorompt serve --no-browser --data-dir /tmp/...` and open the Bootstrap URL.
  2. Click **Tutorials (`⌘6`)** in the Left Navigation Rail.
  3. Observe `실습 워크숍 선택 (0)` and empty message: *"내장 워크숍을 불러오는 중이거나 등록된 워크숍이 없습니다."*
- **DOM / API Evidence**:
  - In-page `fetch("/api/tutorials?limit=100")` returned **HTTP 200** with `count: 3` and IDs: `["antigravity-neon-hydrogen-prompts", "claude-opus-sonnet-skills", "zoorompt-quickstart"]`.
  - DOM query `[data-testid^="workshop-card-"]` returned `0` elements; `[data-testid="tutorial-cm6-editor"]` never mounted.
- **Root Cause & Exact File Paths**:
  - `web/src/api/schemas.ts:1379`: `WorkshopDTOSchema` validates `workshopId: ULIDSchema`, whereas built-in workshops use slug IDs (`zoorompt-quickstart`, etc.).
  - `web/src/App.tsx:318,352`: `Promise.allSettled([..., apiClient.listTutorials({ limit: 100 })])` checks `if (tutRes.status === "fulfilled") setWorkshops(tutRes.value.items)` and silently discards the Zod validation rejection without logging or displaying a banner.
- **Recommended Fix**:
  - Change `workshopId: ULIDSchema` to `workshopId: z.string().min(1)` in `web/src/api/schemas.ts:1379` (matching `WorkshopStepDTOSchema.stepId` at line 1364 and `internal/api/dto.go:801`).
  - Surface or log rejected `Promise.allSettled` calls in `web/src/App.tsx` so schema drift is never silently swallowed.

---

#### P0-2: Playground Live Run (`POST /api/playground/runs`) Returns HTTP 500 `provider API key not configured in keychain: anthropic_api_key` for OAuth-Ready `claudecode` (`harness`)
- **Screenshot**: `09_playground_live_run.png`
- **Repro Steps**:
  1. Ensure `claudecode` (`sonnet`, `harness` mode) is selected (already verified OAuth-ready via live test in `2761ms` and live AI Optimize in `12327ms`).
  2. Navigate to **Playground (`⌘2`)**, enter a trial prompt in `#pg-input`, check `Confirm execution (claudecode)`, and click `Run Isolated Trial (sonnet)`.
  3. Observe red error toast: `Playground run failed — 500 INTERNAL_ERROR: provider API key not configured in keychain: anthropic_api_key`.
- **Network / Console Evidence**:
  - `POST http://127.0.0.1:57511/api/playground/runs` → **HTTP 500 Internal Server Error** (`http5xx: 1`, `browserLogErrors: 1`).
  - `[data-testid="playground-run-result"]` never appeared.
- **Root Cause & Exact File Paths**:
  - `internal/api/handlers_experiments.go:422-430` (`handlePlaygroundRun`): When `req.AuthMode == ""`, the handler defaults every non-Ollama runner to `runners.AuthModeAPIKey` instead of `runners.AuthModeOAuth` for CLI harness runners (`claudecode`, `antigravity`, `codex`).
  - The exact same defective default exists in:
    - `internal/api/handlers_experiments.go:593` (`handleCreateExperiment`)
    - `internal/api/handlers_extensions.go:1547` (`handleCheckTutorialStep`)
  - Contrast with `internal/api/handlers_optimize.go:855-862`, which correctly resolves `runners.AuthModeOAuth` when `runner` is a CLI harness runner in `harness` mode (which is why AI Optimize succeeded!).
  - Furthermore, `runners.ErrProviderKeyMissing` (`internal/runners/runner.go:103`) maps to HTTP `500 INTERNAL_ERROR` instead of an actionable `4xx` error.
- **Recommended Fix**:
  - Extract a shared `resolveDefaultAuthMode(runner, mode string) string` helper returning `AuthModeLocal` for `ollama`, `AuthModeOAuth` for `claudecode`/`antigravity`/`codex` when `mode == "harness"`, and `AuthModeAPIKey` otherwise; apply it in `handlePlaygroundRun`, `handleCreateExperiment`, `handleCheckTutorialStep`, and `handleOptimize`.
  - Map `runners.ErrProviderKeyMissing` to HTTP `400` or `422` (`AUTH_REQUIRED`) in `mapDomainError`.

---

#### P0-3: Severe Horizontal Overflow (`1803px–1937px`) at `1440×900` Pushes TopBar Controls (`Agents`, `간편 모드`, `Cost`, `⌘K/⌘B/⌘I`, `Theme`), Stage Headers, and Entire Right Inspector Off-Screen
- **Screenshots**: `01_welcome_editor.png`, `04_tutorials_workshop.png`, `05_tutorials_glossary.png`, `06_plugins_manager_installed.png`, `07_plugin_left_rail_panel.png`, `08_editor_ai_optimize_diff.png`, `09_playground_live_run.png`, `10_timeline_diff_debug.png`, `11_playbook_light.png`, `12_workbench_dark.png`
- **Repro Steps**:
  1. Open zoorompt in a `1440×900` desktop viewport.
  2. Look at the right edge of the TopBar and main content area across every view.
- **DOM / Geometry Evidence**:
  - On initial load (`01_welcome_editor.png`): `viewport.w = 1440`, `shellScrollWidth = 1937`, `headerWidth = 1937`, `topbar-agents-btn` bounding box `x = 1534.7, right = 1577` (`inViewport: false`), Theme toggle `right = 1925`!
  - On subsequent views (`05`–`12`, after keyless chip hides): `shellScrollWidth = 1803`, `headerWidth = 1803`, `agentsBtnRight = 1447`, `themeBtnRight = 1791`.
  - Visually confirmed clipped elements across screenshots: toast `Dismiss` (`Dismi`), `6단계 화면 투어 (F-4`, `dataClass: shareab`, `플러그인 관리로 이`, `에이전트 설`, `Save Child Version (1 file`, `새로고`, and the entire `RightInspector` pane (`Context / Step / Review / Analyse / Cards`) is completely invisible off the right edge!
- **Root Cause & Exact File Paths**:
  - `web/src/styles/layout.css:112-118`: `.app-shell` declares `display: grid; grid-template-rows: ...; width: 100vw;` **without** `grid-template-columns: minmax(0, 1fr); overflow: hidden;`. Because the implicit single column defaults to `auto` (min-content width), the unshrinking `.topbar` expands the grid column — and therefore `.workbench-body` — to `1803px–1937px`.
  - `web/src/components/TopBar.tsx:260-555`: Packs 15+ full-width controls into one `40px` bar, including verbose `<option>` labels like `sonnet — Claude Sonnet (Latest)` and long project names (`tutorial:zoorompt-quickstart`) with no `max-width` truncation.
- **Recommended Fix**:
  - Add `grid-template-columns: minmax(0, 1fr); overflow: hidden;` to `.app-shell` and `width: 100%; min-width: 0; overflow: visible;` (or compact flex shrinking) to `.topbar` in `web/src/styles/layout.css`.
  - Cap `<select>` widths in `.topbar` (`max-width: 160px` for project, `max-width: 150px` for model with compact labels like `sonnet` in the trigger), move secondary controls or collapse labels below `1440px` so `.topbar` naturally fits inside `<= 1280px` with zero clipping.

---

### P1 UX / Functional Bugs

#### P1-1: Antigravity (`agy`) Live Test & Runs Fail When Model ID Contains Effort Suffix (`-low`, `-high`, `-xhigh`)
- **Screenshot**: `03_agent_live_tested.png`
- **Repro Steps**:
  1. Open **AI Agent Connection Center** (`AgentConnectModal`), keep default effort (`medium`).
  2. Under `#2 Antigravity CLI (agy)`, select `gemini-4-hydrogen-low` (or default recommended `gemini-4-neon-high` / `gemini-4-hydrogen-high`) and click **연결 테스트 (Test Live)**.
  3. Observe FAIL banner:
     `FAIL · antigravity direct completion failed (exit 1): invalid model selection (--model "gemini-4-hydrogen-low" --effort "medium"): --model gemini-4-hydrogen-low conflicts with --effort=medium`.
  4. Select `gemini-4-hydrogen-medium` and click **연결 테스트 (Test Live)** → **PASS (`gemini-4-hydrogen-medium`, `6654ms`, `"OK"`)**.
- **Root Cause & Exact File Paths**:
  - `internal/runners/antigravity.go:241` (`Run`) and `internal/runners/antigravity.go:446` (`Complete`) unconditionally pass `--effort <effort>` alongside `--model <model>`, even though `agy` rejects `--effort` whenever the model ID already specifies an effort tier (`-low`, `-medium`, `-high`, `-xhigh`).
- **Recommended Fix**:
  - In `internal/runners/antigravity.go:241,446`, detect effort-suffixed model IDs (`-low`, `-medium`, `-high`, `-xhigh`) and omit `--effort` (or strip/align the suffix) before invoking `agy`. Update `internal/runners/runners_test.go:2272` accordingly.

---

#### P1-2: Brand-New User Lands on `Timeline` of Internal `tutorial:zoorompt-quickstart` Project; Welcome Empty State & `"샘플 스킬로 바로 체험하기"` Are Unreachable
- **Screenshot**: `01_welcome_editor.png`
- **Repro Steps**:
  1. Launch `./zoorompt serve --no-browser --data-dir /tmp/fresh-dir` with an empty SQLite database.
  2. Open Bootstrap URL in Chrome.
- **Evidence**:
  - Initial `activeNavItem` was `"Timeline"` (`Synced v1 ↔ v2 Diff & Decision Timeline`) with project `"tutorial:zoorompt-quickstart"` auto-selected (`projectCount: 3`, all internal `tutorial:*` projects).
  - `[data-testid="editor-empty-state"]` was `false`. Navigating to **Editor (`⌘1`)** opened `tutorial:zoorompt-quickstart`'s `SKILL.md` rather than the welcome screen, making `"샘플 스킬로 바로 체험하기"` (`handleLoadSampleProject`) completely unreachable anywhere in the UI.
- **Root Cause & Exact File Paths**:
  - Built-in tutorial bootstrap (`internal/tutorial/builtin.go`) seeds `tutorial:*` projects directly into the `projects` table returned by `GET /api/projects`.
  - `web/src/App.tsx:359-362` auto-selects `list[0]` (`tutorial:zoorompt-quickstart`).
  - `web/src/state/workspaceReducer.ts:313-315` calls `resolveInitialNav(versions.length, experiments.length)` which auto-switches `nav` to `"timeline"` when `versions.length >= 2`.
  - `handleLoadSampleProject` is only wired inside `editor-empty-state` (`web/src/views/EditorPlaygroundView.tsx:958`) and `playbook-empty-state` (`web/src/views/PlaybookView.tsx:348`).
- **Recommended Fix**:
  - Exclude `tutorial:*` internal projects from the default `GET /api/projects` user project list (or filter them out of the main project selector unless explicitly requested).
  - Keep first-boot navigation on `"editor"` so new users immediately see the Welcome card and `"샘플 스킬로 바로 체험하기"`, and also add a 1-click **"샘플 스킬 프로젝트 생성"** option inside `CreateProjectModal` (`web/src/components/ProjectModals.tsx`).

---

#### P1-3: Contradictory `Local / Keyless` Amber Warning Shown on Boot Alongside Healthy OAuth `claudecode` Runner
- **Screenshot**: `01_welcome_editor.png`
- **Evidence**: TopBar simultaneously showed green `● claudecode` (`sonnet`) and amber `● Local / Keyless` chip (`[data-testid="offline-keyless-chip"]`). After clicking `이 에이전트 사용 (Use Agent)` in `AgentConnectModal`, the amber chip vanished (`04`–`12`), confirming an initial-state mismatch.
- **Root Cause & Exact File Paths**:
  - `web/src/components/TopBar.tsx:297-305` / `web/src/state/workspaceReducer.ts`: Renders `Local / Keyless` when keychain API keys are empty without factoring in OAuth-ready local CLI runners (`claudecode`, `antigravity`) discovered via `/api/runners/details`.
- **Recommended Fix**: Suppress `Local / Keyless` when `activeAgentHealthy` is true via OAuth CLI (or show `OAuth CLI Ready` instead) unless explicit `offlineMode` is enabled.

---

### P2 Visual & Polish Issues

#### P2-1: TopBar `shareable` Badge + `<HelpTip>` Wraps Vertically and Clips Top Border
- **Screenshots**: `01_welcome_editor.png`, `04`–`12`
- **Evidence**: Right next to `+ New Project`, `shareable` sits above its `?` trigger inside the `40px` TopBar, clipping the top edge of the badge.
- **File**: `web/src/components/TopBar.tsx` (use a `flex-wrap: nowrap` container such as `row-inline` instead of wrapping `.row`).

#### P2-2: Collapsed Left Rail Plugin Label `"Prompt Linter"` Clips on Both Left & Right Edges (`rompt Linte`)
- **Screenshots**: `06_plugins_manager_installed.png`, `07_plugin_left_rail_panel.png`, `08`–`12`
- **Evidence**: Inside the `56px` collapsed rail, `"Prompt Linter"` overflows horizontally and is cut off on both ends (`rompt Linte`).
- **Files**:
  - `web/src/styles/layout.css` (`.nav-rail .nav-plugin-item .nav-label`: add `max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;`).
  - `internal/plugins/ui_meta.go` (shorten `sidebarLabel` from `"Prompt Linter"` to `"Linter"`).

#### P2-3: Workbench Glossary Card Heading `"9-4 Verdict & Fisher Exact p"` Truncated at Right Edge
- **Screenshot**: `05_tutorials_glossary.png`
- **Evidence**: Card #7 heading cuts off right after `p` (`9-4 Verdict & Fisher Exact p` instead of `p-value`).
- **Files**: `web/src/views/TutorialsView.tsx` & `web/src/styles/layout.css` (allow wrapping on glossary card headings or tighten font-size/text so it never clips).

#### P2-4: `AgentConnectModal` FAIL Banner Wraps Red Status Dot onto Its Own Line
- **Screenshot**: `03_agent_live_tested.png`
- **Evidence**: Inside `[data-testid="runner-test-result-antigravity"]`, `.dot-fail` renders alone on line 1 while `FAIL · antigravity...` wraps to line 2.
- **Files**: `web/src/components/AgentConnectModal.tsx:582-586` & `web/src/styles/layout.css` (use `flex-wrap: nowrap; align-items: flex-start;` and `flex-shrink: 0` on `.dot`).

#### P2-5: Single-Version Project Shows `v2·edit` Badge on First Version (`v1-baseline`)
- **Screenshots**: `07_plugin_left_rail_panel.png`, `08_editor_ai_optimize_diff.png`
- **Evidence**: With `VERSION LINEAGE (1)`, `v1-baseline` displays `v2·edit` on the right side.
- **File**: `web/src/components/SecondaryExplorer.tsx:185-186` (only emit `v2·` when `versions.length >= 2`; show `v1·` when `versions.length === 1`).

#### P2-6: Execution Runner `<select>` in TopBar Missing Explicit `aria-label`
- **Evidence**: DOM inspection in Journey 1 showed `aria-label: null` on the runner `<select>` (`value: "claudecode"`), unlike the adjacent `"Active project"`, `"Model preset"`, `"Harness isolation mode"`, and `"Reasoning effort level"` selects.
- **File**: `web/src/components/TopBar.tsx` (add `aria-label="Execution runner"`).

---

## 4. Verified Strengths (Passed Real-Browser Checks)

- **Zero JS Runtime Errors**: `0` console errors, `0` console warnings, `0` uncaught exceptions across all 6 journeys and 12 captured views.
- **Secure Bootstrap Auth**: Single-use `/#code=...` immediately exchanged and stripped from `location.href`; WebSocket connected (`ws:connected`); zero CSP violations.
- **Live AI Agent Execution (Claude Code & Antigravity)**:
  - `claudecode` (`sonnet` → answered `claude-sonnet-5-6`) passed live ping in **`2,761ms`** and completed live **AI Optimize (`v1 → v2`)** in **`12,327ms`**, producing structured Korean Summary, honest Rationale, Evidence Used, Expected Improvements, and a 43-line red/green Unified Diff, then saved immutable `v2-ai-opt` cleanly.
  - `antigravity` (`gemini-4-hydrogen-medium`) passed live ping in **`6,654ms`** (`"OK"`).
- **Remix / VS Code-Style Plugin Workflow**: 1-click scan → 3-Layer Security Guard review (`tree_sha256` lock + 3 mandatory checkboxes) → instant Left Navigation Rail icon buttons with emerald active dots → 1-click Python Linter subprocess execution (`PID 34979`) rendering structured Metric Table & Key-Value UI Cards with raw JSON tucked inside a collapsible `<details>` disclosure.
- **Accessible `<HelpTip>` Popover**: Verified rendered box (`left: 538, top: 51, right: 818, bottom: 224, zIndex: 60`) with zero clipping and clean `Escape` dismissal.
- **Synced Diff & Knowledge Playbook**: `@codemirror/merge` rendered `32/32` structured Change Units for `v1-baseline ↔ v2-ai-opt`; Playbook saved append-only `insight` notes linked to `v2-ai-opt` alongside the `Prompt Evolution Ledger`.
- **OKLCH Light & Dark Themes**: Both Light Mode (`11_playbook_light.png`, `oklch(0.972 0.004 80)`) and Dark Mode (`12_workbench_dark.png`, `oklch(0.135 0.003 260)`) rendered with high readability and zero contrast regressions.

---

## 5. Screenshot Artifact Index

All screenshots (`1440×900` PNG) saved outside the git repository in `/Users/wm-it-25_0220/.gemini/antigravity-cli/brain/85590ebc-5b7d-47ec-bdcb-929434fef0ad/scratch/e2e_round1/`:

1. `01_welcome_editor.png` — Initial load after bootstrap auth (shows P0-3 TopBar overflow, P1-2 landing on Timeline of `tutorial:zoorompt-quickstart`, P1-3 `Local / Keyless`, P2-1 `shareable` wrap)
2. `02_agent_connect_modal.png` — AI Agent Connection Center showing all priority runners & model chips
3. `03_agent_live_tested.png` — Live tests: `claudecode` PASS (`2761ms`) & `antigravity` `gemini-4-hydrogen-low` FAIL (`--effort` conflict, P1-1, P2-4)
4. `04_tutorials_workshop.png` — Tutorials view showing `0` workshops despite backend returning 3 (P0-1)
5. `05_tutorials_glossary.png` — Workbench Glossary open with 9 cards (shows P2-3 heading clip on card #7)
6. `06_plugins_manager_installed.png` — Plugins Manager with Linter & Snippets installed + emerald dots in Left Rail (shows P2-2 `rompt Linte` clip)
7. `07_plugin_left_rail_panel.png` — Left Rail Linter panel after 1-click Run Lint (structured UI cards, shows P2-5 `v2·edit` on single version)
8. `08_editor_ai_optimize_diff.png` — Live AI Optimize (`claudecode/claude-sonnet-5-6`, `12327ms`) Summary, Rationale, 43-line Unified Diff & Save `v2` CTA
9. `09_playground_live_run.png` — Playground with Quick Compare card + HTTP 500 `anthropic_api_key` error toast on Live Isolated Trial (P0-2)
10. `10_timeline_diff_debug.png` — Synced `v1 ↔ v2` Diff (`@codemirror/merge`, `32/32` units), Change-Unit Spine, Dual-Lane Timeline & HelpTips
11. `11_playbook_light.png` — Light Mode Playbook with persisted `insight` note linked to `v2-ai-opt` & Prompt Evolution Ledger
12. `12_workbench_dark.png` — Dark Mode Editor workbench confirming crisp OKLCH contrast across NavRail, Explorer, and CodeMirror 6
