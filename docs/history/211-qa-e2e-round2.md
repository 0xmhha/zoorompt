# QA-E2E Round 2: Post-Fix Regression & Live End-to-End Verification Audit

- **Date**: 2026-12-24
- **Auditor**: Independent QA & Product UX Auditor (Headless Google Chrome via CDP, `1440×900`)
- **Target Binary**: Rebuilt `./zoorompt serve --no-browser --data-dir /tmp/zoorompt-e2e-round2-data-...` (isolated temporary data directory per N-07; cleaned up on exit)
- **Browser / Runtime**: Google Chrome (macOS, `--headless=new`, `1440×900`, DPR 1) driven via Node `v24.21.0` native `WebSocket` + `fetch` CDP harness
- **Screenshots Directory** (outside repo): `/Users/wm-it-25_0220/.gemini/antigravity-cli/brain/85590ebc-5b7d-47ec-bdcb-929434fef0ad/scratch/e2e_round2/`

---

## 1. Executive Summary & Telemetry Scorecard

| Metric | Round 1 | Round 2 | Verdict |
|---|---|---|---|
| Browser Console Errors | `0` | **`0`** | **PASS** |
| Browser Console Warnings | `0` | **`0`** | **PASS** |
| Uncaught Page Exceptions | `0` | **`0`** | **PASS** |
| Browser Network Log Errors | `1` | **`0`** | **PASS** |
| HTTP `4xx` Responses | `0` | **`0`** | **PASS** |
| HTTP `5xx` Responses | `1` (`POST /api/playground/runs`) | **`0`** | **PASS** |
| Horizontal Overflow at `1440×900` | FAIL (`1803–1937px`) | **`0 / 9` screens (`1440px` exact)** | **PASS** |
| `RightInspector` Visible inside `1440×900` | FAIL (off-screen) | **`9 / 9` screens (`x=1138..1440`)** | **PASS** |
| Broken Images | `0` | **`0`** | **PASS** |
| Screenshots Captured & Visually Audited | `12 / 12` | **`9 / 9`** | **COMPLETE** |

### Verdict on All 12 Round 1 Findings
**ALL 12 Round 1 defects (P0-1, P0-2, P0-3, P1-1, P1-2, P1-3, P2-1..P2-6) are VERIFIED FIXED** in real headless Chrome!

During deeper live execution unlocked by the Round 1 fixes (actually grading Tutorials with live `claudecode` and running live Quick A/B Compare `v1 vs v2` → Timeline), Round 2 surfaced **3 new P1 functional findings** and **2 minor P2 visual polish items** (zero P0 blockers, zero 5xx, zero console errors).

---

## 2. Round 1 Regression Verification Matrix

| R1 ID | Original Defect | Round 2 Evidence | Status |
|---|---|---|---|
| **P0-1** | Tutorials rendered `0` workshops (`ULIDSchema` rejected slugs) | All 3 built-in workshops (`zoorompt-quickstart`, `claude-opus-sonnet-skills`, `antigravity-neon-hydrogen-prompts`) auto-loaded cleanly (`03_tutorials_loaded_checked.png`). | **VERIFIED FIXED** |
| **P0-2** | `POST /api/playground/runs` returned HTTP `500` (`anthropic_api_key` missing) | Live Playground Quick Run with `claudecode/sonnet` returned **HTTP 201**, `status: passed`, `1800ms`, `$0.0207`, 2 trace steps, 4 Run Artifacts, and Outbound Context Ledger (`06_playground_live_success.png`). Quick A/B Compare returned **HTTP 201** (`07_timeline_live_ab_debug.png`). Zero `5xx`. | **VERIFIED FIXED** |
| **P0-3** | `1440×900` horizontal overflow (`1803–1937px`) clipped TopBar & hid RightInspector | Every single screen (`01`–`09`) measured `docScrollWidth = 1440`, `shellScrollWidth = 1440`, `headerScrollWidth = 1440`. `Agents` (`right: 996–1105`), `간편`, Theme (`right: 1432`), and `RightInspector` (`left: 1138, right: 1440, width: 302`) are 100% visible on every screen. | **VERIFIED FIXED** |
| **P1-1** | Antigravity `--effort` conflict on effort-suffixed models | Live `claudecode` (`sonnet`) **PASS** (`claude-sonnet-5-6`, `1913ms`, `"OK"`), live `antigravity` (`gemini-4-hydrogen-low` w/ default `effort=medium`) **PASS** (`4755ms`, `"OK"`), AND bonus live `antigravity` (`gemini-4-neon-high` w/ default `effort=medium`) **PASS** (`6094ms`, `"OK"`) (`02_agent_both_pass.png`). | **VERIFIED FIXED** |
| **P1-2** | Boot landed on `Timeline` of `tutorial:zoorompt-quickstart`; Sample Skill unreachable | Fresh boot landed directly on `Editor` (`editor-empty-state`) with `"샘플 스킬로 바로 체험하기"` visible (`01_welcome_editor_clean.png`). Clicking it seeded `sample-chart-skill` (`v1-baseline`, `v2-strict-stdlib`, `quarterly-revenue-chart`). | **VERIFIED FIXED** |
| **P1-3** | Contradictory `Local / Keyless` amber chip on boot | `offlineChip: null` on fresh boot alongside green `claudecode` (`01_welcome_editor_clean.png`). | **VERIFIED FIXED** |
| **P2-1** | TopBar `shareable` + `?` wrapped vertically & clipped top | `shareableBadgeTop: 8`, `shareableTipTop: 10`, `shareableNotWrapped: true` (`05`–`09`). | **VERIFIED FIXED** |
| **P2-2** | Left Rail `"Prompt Linter"` clipped as `rompt Linte` | Left Rail shows crisp `Linter` (`clipped: false`, `hasDot: true`) and `Snippets` (`clipped: false`, `hasDot: true`) (`05_plugin_rail_and_panel.png`). | **VERIFIED FIXED** |
| **P2-3** | Glossary card #7 heading truncated (`...Fisher Exact p`) | Rendered full `"9-4 판정 & Fisher Exact p-value"` with `clipped: false` (`scrollW: 350, clientW: 350`, `anyClipped: false`) (`04_tutorials_glossary_clean.png`). | **VERIFIED FIXED** |
| **P2-4** | `AgentConnectModal` status dot wrapped onto separate line | Status dots stay inline on PASS/FAIL result lines (`02_agent_both_pass.png`). | **VERIFIED FIXED** |
| **P2-5** | Single-version project showed `v2·edit` on `v1-baseline` | Sample skill lineage shows clean `v1-baseline (v1·import)` and `↳ v2-strict-stdlib (v2·edit)` (`05`–`09`). | **VERIFIED FIXED** |
| **P2-6** | Runner `<select>` missing `aria-label` | Confirmed `aria-label="Execution runner"` (`runnerSelectHasAriaLabel: true`). | **VERIFIED FIXED** |

---

## 3. Newly Discovered Round 2 Findings (Unlocked by Live Execution)

### P0 Blockers
- **None (`0`)**.

### P1 Functional / UX Bugs (3)

#### R2-P1-1: Tutorial Step Grading Fails with `isolation_unexpected_skill:<plugin>:<skill>` Even on Verified Answer under Claude Code CLI
- **Screenshot**: `03_tutorials_loaded_checked.png`
- **Repro Steps**:
  1. Navigate to **Tutorials (`⌘6`)**, select `zoorompt-quickstart` step 1 (`remove-hedging`).
  2. Click **답안 채점하기 (Check Solution)** on starter prompt → fails with `[ENV_FAILED] case c-remove-hedging: isolation_unexpected_skill:pr-defect-finder:pr-defect-finder` (`$0.0490`).
  3. Replace the CodeMirror editor contents with the exact `verifiedAnswer` and click **답안 채점하기 (Check Solution)** → **still fails with `env_failed`**: `[ENV_FAILED] case c-remove-hedging: isolation_unexpected_skill:pr-defect-finder:pr-defect-finder` (`$0.0541`).
- **Root Cause & File Path**:
  - `internal/trace/classify.go:36-43` (`EvaluateIsolation`): Checks `if _, ok := allowed[sk]; !ok` verbatim against `meta.Skills`.
  - Claude Code `2.1.357` reports `--plugin-dir` loaded skills with a `<plugin>:<skill>` namespace prefix (`pr-defect-finder:pr-defect-finder`), whereas `allow.AllowedSkills` only contains the un-namespaced skill name (`pr-defect-finder`).
- **Recommended Fix**:
  - In `internal/trace/classify.go:36-43`, allow `sk` when either `allowed[sk]` is true OR `sk` has the form `<plugin>:<skill>` where `<skill>` is in `allow.AllowedSkills` (and `<plugin>` is in `allow.AllowedPlugins` or matches `<skill>`).

---

#### R2-P1-2: Timeline Synced Diff (`@codemirror/merge`) Renders Blank & Verdict Matrix Tab Badge Stays `(0)` After Live Quick A/B Compare Redirect
- **Screenshot**: `07_timeline_live_ab_debug.png`
- **Repro Steps**:
  1. Load `sample-chart-skill` (`v1-baseline` + `v2-strict-stdlib`).
  2. In **Playground (`⌘2`)**, fill the Quick Compare card (`1회` repeat), click **v1 vs v2 비교 실행 → 타임라인 디버깅**.
  3. Wait for the 2-run experiment to complete (`EXPERIMENTS (1)` in the left sidebar updates to `Tie` and `$0.031 / $1.00`, and `Dual-Lane Arm A vs Arm B Decision Timeline` renders live trace steps + RightInspector Context Ledger renders `18,911 tok`).
- **Visual & DOM Evidence (`07_timeline_live_ab_debug.png`)**:
  - The `@codemirror/merge` diff box to the left of `CHANGE-UNIT SPINE (4)` is **completely blank** (solid dark rectangle with 0 visible lines), even though `CHANGE-UNIT SPINE (4)` lists `#1`, `#4`, `#5`, `#6` right next to it and `cm6-merge-view` rendered properly prior to the A/B redirect.
  - Although the experiment completed (`Tie` badge in sidebar), `Verdict Matrix (0)` and `Runs & Behaviour (0)` tab labels remained `(0)` and `[data-testid="dual-lane-timeline"]` was not mounted (single-arm linear timeline rendered instead).
- **Suspected Root Cause & File Path**:
  - `web/src/views/SyncedDiffTimelineView.tsx` & `web/src/App.tsx`: When navigating from Quick Compare (`POST /api/projects/{id}/quick-compare`) and receiving WebSocket `experiment.completed` events, `SyncedDiffTimelineView` does not re-fetch `GET /api/experiments/{id}` + `GET /api/experiments/{id}/verdicts` + `GET /api/projects/{id}/synced-diff` (or `MergeView` fails to re-measure/remount when `syncedDiff` updates after mount).
- **Recommended Fix**:
  - Re-hydrate experiment verdicts, dual-lane divergence runs, and synced-diff bundle when `experiment.completed` arrives over WS, and ensure `MergeView` initializes/updates cleanly with non-empty `v1`/`v2` text.

---

#### R2-P1-3: Sample Project `sample-chart-skill` Missing `description:` in Frontmatter, Causing Claude Code Harness to Ignore the Skill During Live Playground Run
- **Screenshot**: `06_playground_live_success.png`, `09_dark_mode_full.png`
- **Visual Evidence**:
  - In `09_dark_mode_full.png`, `sample-chart-skill/SKILL.md` frontmatter contains only `name: sample-chart-skill` and `version: 1.1.0` (no `description:`).
  - In `06_playground_live_success.png`, Claude Code's `#1 1. 뇌에 입력됨` trace step lists 20 built-in skills (`deep-research, design-sync, ...`) without `sample-chart-skill`, and the model replies: *"I can't tell which skill you mean, because no skill file or text came with your message and none has been loaded in this conversation."*
  - Also note in `07_timeline_live_ab_debug.png`: a red security banner `Security Alert [CAPTURE_PROXY_FORBIDDEN]: egress denied ... (403)` appeared during the A/B run (verify whether a benign Claude Code telemetry host was blocked by the capture proxy allowlist or expected).
- **File Path**: `web/src/App.tsx` (`V1_CONTENT` / `V2_CONTENT` constants used by `handleLoadSampleProject`).
- **Recommended Fix**: Add a proper `description:` field to `V1_CONTENT` and `V2_CONTENT` frontmatter so Claude Code CLI's `--plugin-dir` loader registers `sample-chart-skill` as an active skill during Playground and Quick Compare trials.

---

### P2 Visual & Polish Issues (2)

#### R2-P2-1: Tutorials Split Layout Shows Large Empty Left Column & Bottom Horizontal Scrollbar
- **Screenshots**: `03_tutorials_loaded_checked.png`, `04_tutorials_glossary_clean.png`
- **Evidence**: When scrolling down to the check result card in `TutorialsView`, the left half of the split grid is a tall blank dark area, and a horizontal scrollbar appears at the bottom edge of `.stage-scroll` inside Tutorials (`web/src/views/TutorialsView.tsx` / `web/src/styles/layout.css`).

#### R2-P2-2: Playbook Tag Badges Wrap Mid-Tag (`#ab-\nverified`, `#stdlib-\nonly`) & Collapsed Rail Shows `Playgro...`
- **Screenshots**: `08_playbook_and_evolution.png`, `01_welcome_editor_clean.png`
- **Evidence**:
  - In `08_playbook_and_evolution.png`, tag chips inside `.playbook-note-card` wrap onto 2 lines (`#ab-` / `verified`). Adding `white-space: nowrap; flex-wrap: wrap;` on the tag chip / container in `web/src/styles/layout.css` keeps tags single-line.
  - In `01`–`09`, collapsed Left Rail truncates `"Playground"` to `"Playgro..."` (acceptable with clean ellipsis, or could use `"Run"` / `9.5px` label to avoid truncation).

---

## 4. Round 2 Screenshot Artifact Index

All 9 screenshots (`1440×900` PNG) saved outside the git repository in `/Users/wm-it-25_0220/.gemini/antigravity-cli/brain/85590ebc-5b7d-47ec-bdcb-929434fef0ad/scratch/e2e_round2/`:

1. `01_welcome_editor_clean.png` — Fresh boot directly on Welcome Editor (`1440px` exact, RightInspector visible, zero `Local / Keyless` chip)
2. `02_agent_both_pass.png` — `AgentConnectModal` with `claudecode` (`sonnet`, `1913ms`) AND `antigravity` (`gemini-4-hydrogen-low` w/ `effort=medium`, `4755ms`) both PASS (plus `gemini-4-neon-high` PASS `6094ms`)
3. `03_tutorials_loaded_checked.png` — Built-in workshops loaded + live grading exposing `R2-P1-1` (`isolation_unexpected_skill:pr-defect-finder:pr-defect-finder`) and `R2-P2-1`
4. `04_tutorials_glossary_clean.png` — Workbench Glossary open at `1440×900` with untruncated `"9-4 판정 & Fisher Exact p-value"` + live Outbound Context Ledger in RightInspector
5. `05_plugin_rail_and_panel.png` — Crisp `Linter` / `Snippets` Left Rail labels (zero clipping), `shareable ?` aligned inline, `v1·import` / `v2·edit` badges, and 1-click Linter structured results
6. `06_playground_live_success.png` — Live Playground Quick Run **HTTP 201** (`passed`, `1800ms`, `$0.0207`, 2 trace steps, 4 Run Artifacts, full Outbound Context Ledger)
7. `07_timeline_live_ab_debug.png` — Live Quick A/B Compare (`Tie`, `$0.031 / $1.00`, live trace steps + Context Ledger), exposing `R2-P1-2` (blank MergeView & `(0)` Verdict Matrix badge)
8. `08_playbook_and_evolution.png` — Light Mode Playbook with persisted Timeline & Playbook notes linked to `v2-strict-stdlib` & live A/B experiment + Evolution Ledger
9. `09_dark_mode_full.png` — Dark Mode Editor at `1440×900` confirming zero horizontal overflow, full RightInspector, crisp OKLCH contrast across all 4 zones
