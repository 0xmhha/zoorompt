# 032. Wave 3.1 Track 3B-tut — Interactive Model-Specific Workshops, Untrusted Guards & `shareable`-Only Playbook Exporter (`internal/tutorial`)

- **Date**: 2026-12-23
- **Sub-Wave / Track**: Wave 3.1 / Track 3B-tut
- **Owned Paths**: `internal/tutorial/`, `docs/history/032-wave3b-tutorial.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet` + `go test -race -count=1 -v ./internal/tutorial` + `CGO_ENABLED=0` 100% PASS)
- **Strict Package Boundary**: Verified via `go list` & AST test (`TestPackageImportBoundaryAndAppendOnly`) — imports ONLY Go stdlib + `gopkg.in/yaml.v3` + `internal/{osx,store,egress,diff,grade,engine}`. Zero SQL `UPDATE` statements (`N-04`/`D-18`), pure Go (`N-06`), zero repo-local data artifacts (`N-07`).

---

## 1. Task Received

Implement `internal/tutorial` per `docs/architecture/05-lld-extensions-and-infra.md` (§4.2) and `docs/specs/02-design.md` (§15.2):
1. Declarative Git/local workshop schema & untrusted loader (`workshop.go`, `F-45`, `D-15`, `N-12`): exact 40-hex commit SHA validation (`ValidateGitWorkshopURL`), pluggable offline `GitCloner`, YAML `config.yml` parsing with `F-16` layered tags (`common`, `vendor/*`, `model/*`), strict `D-15` refusal of `mcp_servers` (sequence/map/camelCase/alias at workshop & step levels), `osx.ContainPath` tree containment refusing `private/` & symlink escapes, `grade.DecodeGraderSpecs` parsing + `st.ListPluginsWithState` check refusing uninstalled/unapproved `plugin` graders (zero auto-install), and `Manager` with `WorkshopsDir` atomic persistence (`ListWorkshops`, `GetWorkshop`).
2. Isolated learner grading loop (`grade_step.go`, `F-45`, `D-15`, `N-05`): `CheckStep` enforcing positive `CostCapUSD`, `AllowedTools` learner approval gate (`ErrAllowedToolsApprovalRequired`), zero MCPs, immutable learner edit import via `diff.ImportInlineFiles(..., originKind="tutorial")` with `F-37` structural diagnostics, isolated `engine.RunTutorialCheck` (`run_kind="tutorial"`, `experiment_id=NULL`, 100% isolated from formal experiment verdicts), append-only `store.AppendTutorialProgress`, and optional verified answer diff (`diff.ComputeChangeUnits` + `diff.ComputeFileDiff` + empirical evidence summary).
3. Self-authored playbook exporter (`export.go`, `F-46`, `D-15`, `D-10f`): `ExportExperimentAsStep` computing `maxClass` across experiment, versions A & B (+ `version_floor`s), all cases/scenarios, and optional claim (+ follow-up experiments), authorizing through `egress.Gate.Prepare(DestExportTutorial, PurposeExport, maxClass)` (Row 20 `shareable` ONLY -> denies `redacted` & `local-only` with `egress.ErrShareableOnlyRequired` + `audit` row and runs `INF-15` secret scan before writing a single byte), writing a clean, `osx.ContainPath`-verified workshop folder guaranteed to round-trip cleanly through `ImportWorkshop`.

---

## 2. Files Created

| File | Purpose |
|---|---|
| `internal/tutorial/workshop.go` | Workshop YAML schema (`WorkshopConfig`, `StepConfig`), loaded models (`Workshop`, `WorkshopStep`, `StepCase`), sentinel errors, `ValidateGitWorkshopURL`, `ValidateTag`, `GitCloner` interface, `Manager` (`NewManager`, `ImportWorkshop`, `ListWorkshops`, `GetWorkshop`), full `D-15`/`N-12` untrusted tree & YAML/grader guards, and `WorkshopsDir` atomic persistence (`osx.WriteFileAtomic0600`, `N-07` git-repo check). |
| `internal/tutorial/grade_step.go` | `CheckStepRequest`, `CaseCheckResult`, `AnswerDiff`, `StepCheckResult`, `(*Manager).CheckStep`, and `(*Manager).GetWorkshopProgress`: `N-05` cost cap check, `D-15` `allowedTools` approval & zero-MCP checks, `diff.ImportInlineFiles(..., diff.OriginTutorial)` + `F-37` diagnostics, isolated `engine.RunTutorialCheck`, `store.AppendTutorialProgress`, and `diff.ComputeChangeUnits` + `diff.ComputeFileDiff` verified answer diff. |
| `internal/tutorial/export.go` | `ExportStepRequest`, `ExportedStep`, and `(*Manager).ExportExperimentAsStep`: full `D-10f` effective class derivation, `egress.Gate.Prepare` Row 20 (`DestExportTutorial`, `PurposeExport`) + `INF-15` secret scan over exact exported bytes prior to any disk write, `osx.ContainPath` atomic writer generating `config.yml`, `steps/<stepID>/README.md` (with empirical verdict table & verified claim evidence), `starter/` (version A), `answer/` (version B), and `cases/cases.json` (+ case inputs). |
| `internal/tutorial/tutorial_test.go` | Comprehensive race-tested suite (`package tutorial_test`): `TestImportWorkshopUntrustedGuards`, `TestThreeStepWorkshopGradingAndVerdictIsolation`, `TestExportShareableExperimentAsWorkshopStepRoundTrip`, and `TestPackageImportBoundaryAndAppendOnly`. |
| `docs/history/032-wave3b-tutorial.md` | This structured wave handoff report. |

---

## 3. Key Types, Sentinel Errors & Methods Implemented

### Sentinel Errors (`workshop.go`)
- `ErrUnpinnedGitURL` (maps to HTTP `400 UNPINNED_GIT_URL`)
- `ErrMCPServersForbidden` (`D-15`)
- `ErrUninstalledPluginGrader` (`D-15`)
- `ErrPrivatePathRefused = osx.ErrPrivatePathRefused` (`400 PRIVATE_PATH_REFUSED`, `N-12`)
- `ErrPathTraversal = osx.ErrPathTraversal` (`N-12`)
- `ErrAllowedToolsApprovalRequired = engine.ErrAllowedToolsApprovalRequired` (`D-15`)
- `ErrInvalidWorkshop`, `ErrWorkshopNotFound`, `ErrStepNotFound`, `ErrInvalidCostCap`, `ErrGitClonerNotConfigured`

### Core Types & API
- **Config & Models (`workshop.go`)**: `WorkshopConfig`, `StepConfig`, `StepCase`, `WorkshopStep`, `Workshop`, `GitCloner`, `ImportWorkshopRequest`, `ManagerConfig`, `Manager`
- **Functions & Methods**:
  - `ValidateGitWorkshopURL(rawURL string) (repoURL, commitSHA string, err error)`
  - `ValidateTag(tag string) error`
  - `NewManager(cfg ManagerConfig) (*Manager, error)`
  - `(*Manager).ImportWorkshop(ctx context.Context, req ImportWorkshopRequest) (Workshop, error)`
  - `(*Manager).ListWorkshops() []Workshop`
  - `(*Manager).GetWorkshop(workshopID string) (Workshop, error)`
  - `(*Manager).CheckStep(ctx context.Context, req CheckStepRequest) (StepCheckResult, error)`
  - `(*Manager).GetWorkshopProgress(ctx context.Context, workshopID string) ([]store.TutorialProgress, map[string]string, error)`
  - `(*Manager).ExportExperimentAsStep(ctx context.Context, req ExportStepRequest) (ExportedStep, error)`

---

## 4. Tests Run & Results

- `go vet ./internal/tutorial` — **PASS**
- `go test -race -count=1 -v ./internal/tutorial` — **100% PASS**:
  - `TestImportWorkshopUntrustedGuards` (all subtests: unpinned/branch/tag/short-SHA/http/credentialed Git URLs rejected before cloner, pinned `#<40-hex>` & separate `CommitSHA` succeed offline + persist across `NewManager` reload; workshop/step `mcp_servers` in list/map/camelCase forms rejected; uninstalled/disabled/quarantined/revoked `plugin` graders rejected across both `cases.json` and per-case `graders.json` with 0 plugins auto-installed while `approved`/`reenabled` succeed; direct `private/`, escaping symlinks, private-smuggling symlinks, and `../` step paths rejected).
  - `TestThreeStepWorkshopGradingAndVerdictIsolation`: 3-step `common`/`vendor/anthropic`/`model/claude-sonnet-4-6` workshop verifying `N-05` `CostCapUSD <= 0` rejection, `D-15` MCP & `allowedTools` approval gate, wrong edit -> `failed` + `F-37` structural diagnostics + feedback, valid edit -> `passed` + `AnswerDiff` (`ChangeUnits`, `FileDiffs`, empirical `EvidenceSummary`) + 4 append-only `tutorial_progress` rows, and 100% untouched formal experiment verdicts (both persisted and via `grade.ComputeVerdicts` with mixed runs).
  - `TestExportShareableExperimentAsWorkshopStepRoundTrip`: `redacted`, `local-only`, `shareable` + `redacted`-claim-followup, and `version_floor=local-only` experiments all rejected with `egress.ErrShareableOnlyRequired` + `audit` row + 0 files written; `private/` `OutDir` refused; `INF-15` blocks accidental live API key with `egress.ErrSecretDetected`; pure `shareable` experiment + verified claim exports cleanly (verdict table + claim in `README.md`, `starter/`, `answer/`, `cases/` + inputs), re-imports cleanly via `ImportWorkshop`, and passes `CheckStep` end-to-end.
  - `TestPackageImportBoundaryAndAppendOnly`: verifies production imports strictly within allowed 6 internal packages and zero SQL `UPDATE` statements.
- `CGO_ENABLED=0 go test -count=1 ./internal/tutorial` — **PASS**

---

## 5. Handoff Notes for Downstream Waves (`internal/api`, `cmd/zoorompt`, QA)

1. **`GET /api/tutorials` & `GET /api/tutorials/{workshopId}` (`internal/api`, Wave 3C)**:
   - Use `mgr.ListWorkshops()`, `mgr.GetWorkshop(workshopID)`, and `mgr.GetWorkshopProgress(ctx, workshopID)` to hydrate `WorkshopDTO` / `WorkshopStepDTO` (matching `web/src/api/schemas.ts`, including `step.Layer`, `step.Config.TargetModel`, `step.Config.AllowedTools`, `latestByStep[step.Config.ID]`).
2. **`POST /api/tutorials/import` (`internal/api`, Wave 3C)**:
   - Call `mgr.ImportWorkshop(ctx, req)` supporting both `{ localPath }` and `{ gitUrl, commitSha }` (matching `TutorialsView.tsx`).
   - Map errors cleanly:
     - `errors.Is(err, tutorial.ErrUnpinnedGitURL)` → `400 UNPINNED_GIT_URL`
     - `errors.Is(err, tutorial.ErrPrivatePathRefused)` → `400 PRIVATE_PATH_REFUSED`
     - `errors.Is(err, tutorial.ErrMCPServersForbidden)` / `ErrUninstalledPluginGrader` / `ErrPathTraversal` / `ErrInvalidWorkshop` → `400 VALIDATION_ERROR` (or `403 EGRESS_DENIED` where appropriate).
3. **`POST /api/tutorials/{workshopId}/steps/{stepId}/check` (`internal/api`, Wave 3C)**:
   - Call `mgr.CheckStep(ctx, req)` with explicit `CostCapUSD > 0` (`N-05`) and `ApproveAllowedTools` (`D-15`).
   - Map `tutorial.ErrAllowedToolsApprovalRequired` / `tutorial.ErrInvalidCostCap` → `400 VALIDATION_ERROR`, `tutorial.ErrWorkshopNotFound` / `tutorial.ErrStepNotFound` → `404 NOT_FOUND`, `engine.ErrCostCapExceeded` → `409 COST_CAP_PAUSED`.
4. **`POST /api/tutorials/export-step` (`internal/api`, Wave 3C)**:
   - Call `mgr.ExportExperimentAsStep(ctx, req)`.
   - Map `errors.Is(err, egress.ErrShareableOnlyRequired)` → `403 SHAREABLE_ONLY_REQUIRED`, `errors.Is(err, egress.ErrSecretDetected)` → `403 SECRET_DETECTED`, `errors.Is(err, tutorial.ErrPrivatePathRefused)` → `400 PRIVATE_PATH_REFUSED`.
5. **Wiring `WorkshopsDir` (`cmd/zoorompt`, Wave 4)**:
   - Initialize `tutorial.NewManager(tutorial.ManagerConfig{Store: st, Gate: gate, Engine: eng, WorkshopsDir: filepath.Join(dataDir, "workshops")})` after `osx.EnsureDataDir(dataDir)` (`N-07`).
