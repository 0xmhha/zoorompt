# 106. Wave C1 — Frontend 100% Live API/WS Wiring, Strict CSP Nonce, 13-Fixture Contract & Missing UI Flows (`web/`)

- **Date**: 2026-12-23
- **Branch / Track**: `feat/e2e-wiring-and-hardening` / Track C1
- **Owned Paths**: `web/`, `docs/history/106-waveC1-frontend-live.md`
- **Status**: **COMPLETE & VERIFIED** (`npm run typecheck` 0 errors · `npm test` 40/40 PASS across all 13 golden fixtures · `npm run build` PASS · 0 external CDNs / 0 inline `<script>` / 0 inline `style=` attributes)

---

## 1. Task Received

Implement all P0 & P1 Frontend live API/WS wiring, strict per-request CSP style nonce integration, expanded 13-fixture Zod contract validation, missing UI flows, and UX craft improvements strictly inside `web/` (plus handoff log `docs/history/106-waveC1-frontend-live.md`), leaving `internal/webui/dist` for the Coordinator's Wave D copy step:
1. **CSP Style Nonce (`P1`, `N-03`)**: Read `<meta name="csp-nonce">` and wire `EditorView.cspNonce.of(nonce)` into every CodeMirror 6 `EditorView` and `@codemirror/merge` `MergeView` (`EditorPlaygroundView`, `SyncedDiffTimelineView`, `TutorialsView`), eliminating any reliance on `'unsafe-inline'`.
2. **Schema & REST Client Alignment (`P0`/`P1`, `D-11`)**: Expand `web/src/api/schemas.ts` & `schemas.test.ts` to strictly validate all 13 golden fixtures in `api/schema/fixtures/*.json` and match every Wave B1 camelCase DTO; expand `web/src/api/client.ts` to cover every single backend endpoint with zero dead methods or mismatched payloads.
3. **Zero Silent `DEMO_*` Fallbacks & Reactive Hydration (`P0`, `A2`, `08 §3.3`)**: Initialize all workspace domain lists empty with `spentUsd: 0`, `costCap: 0`, `auditCount: 0`; add reactive `useEffect` loaders for project/version/compare/experiment/run switches; implement WS `run.context_turn`, dual-sync `verdict.updated`, `plugin.progress`, and `INF-14` keyless detection from `secretsStatus` + `/api/health`; add `409` (`D-10f`, `D-10b`) & `403` (`N-11`) explicit confirmation modals and surface all server errors cleanly.
4. **Fix All Broken/Fake Views & Complete Missing Flows (`P0`/`P1`)**: Wire `TopBar`, `SecondaryExplorer`, `EditorPlaygroundView`, `SyncedDiffTimelineView`, `BlindVoteModal`, `RightInspector`, `ContextLedgerPanel`, `PluginsGuardView`, `PublishView`, `TutorialsView`, `SettingsSecurityView`, `CommandPalette`, and `BottomTelemetryStrip`.

---

## 2. Files Created / Modified

| File | Action | Summary |
|---|---|---|
| `web/src/utils/cspNonce.ts` | Created | `getCSPNonce()` + `getCodeMirrorCSPExtensions()` reading `<meta name="csp-nonce">` and emitting `EditorView.cspNonce.of(nonce)` safely in browser & SSR/Vitest. |
| `web/src/utils/textEdits.ts` | Created | `applyLSPTextEdits()` (0-indexed `(line, character)` multi-edit applier) and `parsePromptRef()` (`SKILL.md:L10` -> `{ file, line }`). |
| `web/src/components/ProjectModals.tsx` | Created | `ConfirmConsentModal` (`409 CLASS_ELEVATION_CONFIRM_REQUIRED`, `409 REMOTE_BACKUP_CONSENT_REQUIRED`, `403 N-11 securityFindings`), `CreateProjectModal`, and `ImportVersionModal` (`F-01`, `F-37`). |
| `web/src/api/schemas.ts` | Modified | Added all Wave B1 strict `.strict()` camelCase DTOs (`EnvironmentDTO`, `GuideEntryDTO`, `GuideSetDTO`, `GuideComposeResponseDTO`, `ReviewFindingDTO`, `ReviewDTO`, `LensDefinitionDTO`, `LensRecordDTO`, `ClaimEventDTO`, `ClaimDTO`, `AnalysisDTO`, `RuleEvidenceRecordDTO`, `ExperimentCaseDTO`, `ExperimentEventDTO`, `RunSummaryDTO`, `ExperimentDetailDTO`, `GraderResultDTO`, `BehaviourEventDTO`, `RunArtifactDTO`, `RunDetailDTO`, `DivergenceReportDTO`, `EstimateResultDTO`, `PlaygroundRunResponseDTO`, `ImportVersionResponseDTO`, `PromptChangedResponseDTO`, `ReleaseRecordDTO`, `DeploymentSmokeTestDTO`, `LiveClientStatusDTO`, `LiveClientPlanDTO`, `PackageReportDTO`, `StepCheckResultDTO`, `BackupRunResponseDTO`, `BackupConfigDTO`, `VerifyReportDTO`, `RestoreResultDTO`, `SyncConfigDTO`, `SyncReportDTO`), additive `VersionDTO.securityFindings` & `CatalogPluginDTO.localPath`, and 4 new composite fixture schemas. |
| `web/src/api/client.ts` | Modified | Full coverage of every Wave B1 backend REST route with pagination (`cursor`/`limit`), raw export download (`exportExperiment`), `confirmProvider: true` on `runPlayground`, `confirmCommand: true` on `installLiveClient`, `archivePath` on `verifyBackup`, `reviewerModel` on `runReview`, and exact camelCase payloads throughout. |
| `web/src/api/schemas.test.ts` | Modified | Expanded from 9 to all **13** golden fixtures in `api/schema/fixtures/*.json`, plus unit tests for `getCSPNonce`, `applyLSPTextEdits`, `parsePromptRef`, and strict client payload assertions. |
| `web/src/state/workspaceReducer.ts` | Modified | Zero fake defaults (`spentUsd: 0`, `costCap: 0`, `auditCount: 0`); added `selectedMode` (`harness`/`controlled`), `selectedEffort` (`low`/`medium`/`high`), `layoutPreset` (`INF-13`), `activeRunId`, `jumpTarget`, `pluginProgress`; fixed `INF-14` keyless detection via `computeKeylessOfflineMode(capabilities, secretsStatus)`; implemented WS `run.context_turn`, dual-sync `verdict.updated` (into both `experiments[]` and `syncedDiff.verdictDelta.verdicts`), and `plugin.progress`. |
| `web/src/state/demoFixtures.ts` | Modified | Updated `DEMO_REVIEW_FINDINGS` & `DEMO_CLAIMS` to canonical camelCase `ReviewFindingDTO` / `ClaimDTO` types (used exclusively by unit tests; `V1_CONTENT`/`V2_CONTENT` used only by explicit user-clicked "Load Sample Project" backend mutation). |
| `web/src/state/reducers.test.ts` | Modified | Updated & expanded reducer, `INF-10` (5 distinct chips), `INF-13`, `INF-14`, WS `run.context_turn` / `verdict.updated` / `plugin.progress`, and `BlindVoteModal` empty-queue unit tests. |
| `web/src/App.tsx` | Modified | Removed all silent `DEMO_*` fallbacks and swallowed `.catch(() => undefined)`; added reactive `useEffect` hydration for project, version, compareVersion, experiment, and run switches; wired `409`/`403` confirmation modals, live audit count, live Blind Vote queue, live exports, and explicit real-API "Load Sample Project". |
| `web/src/components/TopBar.tsx` | Modified | Live `GET /api/runners` dropdown + model input + `harness`/`controlled` mode + effort selector + `+ New Project` + `INF-13` workspace layout preset selector + accurate `INF-14` `Local / Keyless` badge. |
| `web/src/components/SecondaryExplorer.tsx` | Modified | Added `+ Import` version button, compare baseline (`v1`) version selector, clickable cases/scenarios/experiments, and `F-24` sentence history search with `kind`/`model`/`includeTutorials` filters + click-to-open hit. |
| `web/src/components/RightInspector.tsx` | Modified | Live Guide Library (`GET/POST /api/guides`, `compose`, `import-pack`), real isolated `POST /api/reviews` form & cache/uncited/citation display, live Lens registry (`GET/POST /api/lenses`), multi-model `POST /api/experiments/{id}/analyses` (highlighting Loopback Ollama for `local-only`), Claims Board + `link-experiment`, dynamic `rule-evidence` lookup/linker, and real `Jump to promptRef`. |
| `web/src/components/ContextLedgerPanel.tsx` | Modified | Clickable 9-segment drill-down showing `sourcePath`/bytes/tokens/role/cached/skillName + Run Artifacts list with `SandboxedArtifactFrame` preview and raw download links. |
| `web/src/components/CommandPalette.tsx` | Modified | Live debounced `apiClient.searchHistory` + `INF-13` workspace layout presets. |
| `web/src/components/BottomTelemetryStrip.tsx` | Modified | Displays live `plugin.progress` alongside WS state, sequence number, active run slot, Emergency Stop (`⌘.`), and real `auditCount`. |
| `web/src/views/EditorPlaygroundView.tsx` | Modified | CSP-nonce CM6 multi-file editor (file tabs + add file + jump-to-line), debounced `prompt-changed` linting, direct plugin linter/formatter invoke, real LSP `TextEdit.range` fix application + security findings banner, 100% live Playground (`F-38`) & multi-turn scenario recorder/replay (`F-39`), 5-kind grader builder + `evalFolder` importer (`F-04`), real `POST /api/experiments/estimate` + `Start`/`Resume`/`Cancel` experiment controls (`F-09`, `N-05`), and Teaching Empty State. |
| `web/src/views/SyncedDiffTimelineView.tsx` | Modified | Removed `DEMO_ARM_A_DIVERGENT_STEP` & hardcoded `#3` jump; CSP-nonce CM6 `MergeView` + multi-file diff picker; Dual-Lane Arm A vs Arm B Decision Timeline from `/divergence`; full case×grader Verdict Matrix + `envFailures` + `D-09` `confoundWarnings`; Runs & 9 Behaviour Events inspector; real server `GET /api/experiments/{id}/export` (blocking HTML for non-`shareable`); distinct 5-chip `INF-10` filter (`All`, `Substantive`, `Word/Sentence`, `Structure`, `Hide Format`). |
| `web/src/views/BlindVoteModal.tsx` | Modified | Removed `DEMO_BLIND_PAIR` fallback; added loading skeleton, clean empty-queue state on 404, error+retry banner, session vote counter, and auto-advance to next pair. |
| `web/src/views/PluginsGuardView.tsx` | Modified | Uses real catalog `localPath`/`commitSha`, wired 11-method JSON-RPC `/invoke` test runner, refreshes `listPlugins()` on install/disable/reenable/revoke, surfaces all errors, and adds dynamic `rule-evidence` viewer + `POST /api/rule-evidence` linker. |
| `web/src/views/PublishView.tsx` | Modified | Removed hardcoded `"installed v1.0.0"`; wired live `GET /api/publish/live-client`, `POST /api/publish/live-client/plan` preview before opt-in `POST /api/publish/live-client` (`releaseId`/`client`/`packageDir`/`targetDir`/`backupDir`/`confirmCommand: true`), full GitHub PR/Tag/Release form (`ownerRepo`, `mode`, `branch`, `baseBranch`, `commitSha`, `tagName`, `title`, `citations`), and real local package report display. |
| `web/src/views/TutorialsView.tsx` | Modified | Removed fake `"반드시"` local grader; renders real `POST /api/tutorials/{w}/steps/{s}/check` grader breakdown/diagnostics/feedback; mounts real CM6 editor + `@codemirror/merge` `MergeView` Verified Answer Diff (both with CSP nonce); added multi-workshop switcher, progressive `hints[]` disclosure, and Guided Onboarding UI Tour (`F-46`). |
| `web/src/views/SettingsSecurityView.tsx` | Modified | Wired `GET/PUT /api/backup/config`, one-time `recoveryCodeOnce` disclosure modal (`D-10b`), real `archivePath` on `verifyBackup`, `importRecoveryCode`, `restoreBackup`, `GET/PUT /api/sync/config` + `runCloudSync` (`s3Endpoint`/`s3Bucket`/`s3Region`/`pushOnly`/`pullOnly`), Doctor `remediation` & Refresh button (`INF-12`), pinned Environments table (`F-08`), real backend Keychain secret providers (`N-08`), and Audit Log filters (`action`/`destination`/`outcome`). |
| `web/src/styles/layout.css` | Modified | Added CSS classes for loading skeletons, Teaching Empty States, Dual-Lane timelines, consent/project modals, Guided Onboarding Tour banner, and clickable context segments (zero inline styles). |

---

## 3. Tests Run & Results

All verification checks exited `0`:
1. `cd web && npm run typecheck` (`tsc --noEmit`): **PASS (0 errors)**.
2. `cd web && npm test` (`vitest run`): **PASS — 2 test files, 40/40 tests passed**:
   - `src/api/schemas.test.ts` (25/25 PASS — strictly validates all **13/13** golden fixtures in `api/schema/fixtures/*.json`, negative security tests, CSP nonce helper, LSP text edits, promptRef parsing, and client payload/WS protocol tests).
   - `src/state/reducers.test.ts` (15/15 PASS — boot state machine, zero fake defaults, state-aware entry, `INF-13` presets, `INF-14` keyless detection from `secretsStatus`, WS `run.context_turn` / `verdict.updated` / `plugin.progress`, `INF-04` emergency stop, `INF-05` power calc, `INF-10` 5-chip noise filters, `RT-03` card sanitization, `N-10` opaque sandbox iframe, `F-13` blind vote zero-leak + empty queue, `V-20` C-2 brand mark & nav rail).
3. `cd web && npm run build` (`vite build`): **PASS** (`web/dist/` built cleanly: `index.html`, `index-*.css`, `zod-*.js`, `index-*.js`, `codemirror-*.js`).
4. **Strict CSP & Security Audit**:
   - External CDN/font URLs in `web/dist/`: **0 matches (CLEAN)**.
   - Inline `<script>` tags in `web/dist/index.html`: **0 matches (CLEAN)**.
   - Inline React `style={{...}}` attributes in `web/src/`: **0 matches (CLEAN)**.
   - Swallowed `.catch(() => undefined)` in `web/src/`: **0 matches (CLEAN)**.
   - Silent `DEMO_*` references outside `demoFixtures.ts`/`reducers.test.ts`: **0 matches (CLEAN)**.
   - `N-08` secret pattern scan in `web/src/`: **0 matches (CLEAN)**.

---

## 4. Handoff Notes for Downstream Waves (Wave D)

1. **Embed Copy (`web/dist` → `internal/webui/dist`)**: Freshly built production assets are ready in `web/dist/` (`index.html`, `favicon.svg`, `assets/`). Copy `web/dist/` to `internal/webui/dist/` in Wave D and re-run `CGO_ENABLED=0 go build ./cmd/zoorompt` + `go test -race ./...`.
2. **CSP Nonce Verification**: When `internal/api` injects `<meta name="csp-nonce" content="...">` into `index.html`, all three CodeMirror 6 views (`EditorPlaygroundView`, `SyncedDiffTimelineView`, `TutorialsView`) automatically apply `EditorView.cspNonce.of(nonce)` and `web/src/` contains zero inline `style=` attributes, passing strict `style-src 'self' 'nonce-...'` without `'unsafe-inline'`.
3. **Zero Out-of-Scope Modifications**: Strictly only files under `web/` and `docs/history/106-waveC1-frontend-live.md` were created or modified by Track C1.
