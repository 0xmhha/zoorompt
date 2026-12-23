# 010. Wave 1.1 Track 1A — Complete Append-Only DAO Layer (`internal/store`)

- **Date**: 2026-12-22
- **Sub-Wave / Track**: Wave 1.1 / Track 1A
- **Owned Paths**: `internal/store/`, `docs/history/010-wave1a-store.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet` + `go test -race -v ./internal/store` + `CGO_ENABLED=0` 100% PASS)

---

## 1. Task Received

Complete the strictly append-only (`N-04`, `D-18`, ZERO SQL `UPDATE` statements) DAO layer in `internal/store/` covering all 40 tables (`001_initial.sql` + `002_rule_evidence.sql`), `NormalizeBlobHash`, full `D-10f` dynamic data-class derivations & cross-project elevation gates, `F-24` sentence history search, backup/sync verification helpers, and comprehensive race-tested unit/integration coverage.

---

## 2. Files Created / Modified

| File | Action | Purpose |
|---|---|---|
| `internal/store/blobs.go` | Modified | Added `NormalizeBlobHash(raw string) (string, error)` stripping optional `"sha256:"` prefix and validating bare 64-lowercase-hex via `ValidateHash`. |
| `internal/store/dao_content.go` | Created | Projects, prompt versions, lineage & floors, changes/change_units/sentences (`F-02`), `F-24` `SearchSentenceHistory`, cases, scenarios, environments, `ListAllTableCounts`, and `ListAllProjectClasses`. |
| `internal/store/dao_experiments.go` | Created | Experiments (`ExperimentState` alias, `ExperimentCase`, `ExperimentSummary`, `CreateExperimentWithCases`, `ListProjectExperiments`, `GetExperiment`, `ListExperimentEvents`), full `RunBundle` queries (`GetRun`, `ListExperimentRuns`, `ListProjectExploratoryRuns`, context turns, trace steps, artifacts, behaviour events, grader results), verdicts, and blind votes (`Vote`). |
| `internal/store/dao_extensions.go` | Created | Layered guides (`GuideEntry`, `GuideSet`), cached reviews & findings (`ReviewCacheKey`, `Review`, `ReviewFinding`), lenses (`Lens`), analyses/claims/claim events (`Analysis`, `Claim`, `ClaimEvent`, `ClaimWithStatus`), rule evidence (`RuleEvidence`, `002_rule_evidence.sql`), plugins (`PluginInstall`, `PluginEvent`, `PluginReview`, `PluginWithState`), releases & smoke tests (`Release`, `DeploymentSmokeTest`), and tutorials (`TutorialProgress`). |
| `internal/store/dataclass_derive.go` | Created | Complete `D-10f` dynamic derivations (`EffectiveScenarioClass`, `EffectiveChangeClass`, `EffectiveSentenceClass`, `EffectiveExperimentClass`, `EffectiveRunClass`, `EffectiveReviewClass`, `EffectiveAnalysisClass`, `EffectiveClaimClass`, `EffectiveRuleEvidenceClass`, `EffectiveReleaseClass`, `EffectiveSavedReleaseClass`, `EffectiveTutorialProgressClass`) and cross-project elevation gates (`CheckCaseClassElevation`, `CheckScenarioClassElevation`). |
| `internal/store/dao_test.go` | Created | Comprehensive unit/integration test suite covering all new DAO APIs, `NormalizeBlobHash`, `F-24` search, full `D-10f` derivations (including `claim_event.followup_experiment_id` and wrapped scenarios), `FindCachedReview`, plugin lifecycle transitions, `rule_evidence` immutability, releases/smoke tests, tutorials, votes, and 40-table row counts. |

---

## 3. Key Types & Method Signatures Added

### 3.1 Blob Hash Normalization (`blobs.go`)
- `NormalizeBlobHash(raw string) (string, error)`

### 3.2 Content, Lineage, Diffs & History (`dao_content.go`)
- **Types**:
  - `VersionFloor{VersionID, SourceKind, SourceID, DataClass, AddedAt}`
  - `VersionWithLineage{Version PromptVersion, EffectiveClass DataClass, LatestLineage *VersionLineage, Lineage []VersionLineage, Floors []VersionFloor}`
  - `ChangeUnit{ChangeID, Seq, Kind, Scope, File, ARange, BRange, ATextHash, BTextHash}`
  - `Sentence{TextHash, TextBlob, Lang}`
  - `SearchHistoryFilter{Query, TextHash, ProjectID, Kind, Scope, Model, IncludeTutorials, Limit}`
  - `HistoryHit{ChangeID, Seq, Kind, Scope, File, ARange, BRange, ATextHash, BTextHash, AText, BText, Lang, AVersion, BVersion, ExperimentID, ProjectID, Model, AnsweredModels, VerdictResult, FisherP, HasVerdict, RunCount, IsTutorial, CreatedAt}`
- **Methods on `*Store`**:
  - `ListProjects(ctx) ([]Project, error)`
  - `ListAllProjectClasses(ctx) (DataClass, error)` — returns strictest `DataClass` across all projects (`ClassShareable` if empty) for `D-10b` backup gate
  - `ListAllTableCounts(ctx) (map[string]int64, error)` — exact row counts for all 40 tables (safely quotes `"case"`)
  - `GetPromptVersion(ctx, versionID string) (PromptVersion, error)`
  - `GetVersionLineage(ctx, projectID string) ([]VersionLineage, error)`
  - `GetVersionFloors(ctx, versionID string) ([]VersionFloor, error)`
  - `ListProjectVersions(ctx, projectID string) ([]VersionWithLineage, error)`
  - `SaveChangeWithUnits(ctx, ch Change, units []ChangeUnit, sentences []Sentence) error` — single-tx, idempotent (`INSERT OR IGNORE`)
  - `GetChange(ctx, aVersion, bVersion string) (Change, []ChangeUnit, error)`
  - `GetChangeByID(ctx, changeID string) (Change, []ChangeUnit, error)`
  - `SearchSentenceHistory(ctx, filter SearchHistoryFilter) ([]HistoryHit, error)`
  - `AddProjectCase(ctx, projectID, caseID string) error`
  - `AddProjectScenario(ctx, projectID, scenarioID string) error`
  - `ListProjectCases(ctx, projectID string) ([]Case, error)` / `GetCase(ctx, caseID string) (Case, error)`
  - `ListProjectScenarios(ctx, projectID string) ([]Scenario, error)` / `GetScenario(ctx, scenarioID string) (Scenario, error)`
  - `ListEnvironments(ctx) ([]Environment, error)` / `GetEnvironment(ctx, envID string) (Environment, error)` (`PutEnvironment` already in `store.go`)

### 3.3 Experiments, Runs, Verdicts & Blind Votes (`dao_experiments.go`)
- **Types**:
  - `type ExperimentState = EffectiveExperimentState` (type alias so both names interoperate cleanly)
  - `ExperimentCase{ExperimentID, CaseID, IsTarget bool}`
  - `ExperimentSummary{Experiment, State ExperimentState, EffectiveClass DataClass, CaseCount, RunCount, CompletedRuns, EnvFailures int, SpentUSD float64, Verdicts []Verdict}`
  - `Vote{ID, ExperimentID, CaseID, Pair, ShownFirst, Choice, Voter, At}`
- **Methods on `*Store`**:
  - `CreateExperimentWithCases(ctx, exp Experiment, cases []ExperimentCase) (Experiment, error)`
  - `ListProjectExperiments(ctx, projectID string) ([]ExperimentSummary, error)`
  - `GetExperiment(ctx, expID string) (Experiment, ExperimentState, []ExperimentCase, error)`
  - `ListExperimentEvents(ctx, expID string) ([]ExperimentEvent, error)`
  - `GetRun(ctx, runID string) (RunBundle, error)`
  - `ListExperimentRuns(ctx, expID string) ([]Run, error)`
  - `ListProjectExploratoryRuns(ctx, projectID string, limit int) ([]Run, error)`
  - `GetRunContextTurns(ctx, runID string) ([]RunContextTurn, error)`
  - `GetRunTraceSteps(ctx, runID string) ([]TraceStep, error)`
  - `GetRunArtifacts(ctx, runID string) ([]RunArtifact, error)`
  - `GetRunBehaviourEvents(ctx, runID string) ([]BehaviourEvent, error)`
  - `GetRunGraderResults(ctx, runID string) ([]GraderResult, error)`
  - `ListExperimentVerdicts(ctx, expID string) ([]Verdict, error)`
  - `AppendVote(ctx, v Vote) (Vote, error)` / `ListExperimentVotes(ctx, expID string) ([]Vote, error)`

### 3.4 Guides, Reviews, Lenses, Analyses, Claims, Rule Evidence, Plugins, Releases & Tutorials (`dao_extensions.go`)
- **Types**:
  - `GuideEntry`, `GuideSet`
  - `ReviewCacheKey`, `Review`, `ReviewFinding`
  - `Lens`, `Analysis`, `Claim`, `ClaimEvent`, `ClaimWithStatus`
  - `RuleEvidence`
  - `PluginInstall`, `PluginEvent`, `PluginReview`, `PluginWithState`
  - `Release`, `DeploymentSmokeTest`, `TutorialProgress`
- **Methods on `*Store`**:
  - Guides: `PutGuideEntry`, `ListGuideEntries(ctx, layerPrefix)`, `PutGuideSet`, `GetGuideSet`
  - Reviews: `FindCachedReview`, `SaveReview`, `GetReviewFindings`, `ListProjectReviews`
  - Lenses: `PutLens`, `ListLenses`, `GetLens`
  - Analyses & Claims: `SaveAnalysis` *(atomically inserts `analysis`, `claim` rows, and initial `'hypothesis'` `claim_event` per claim)*, `ListExperimentAnalyses`, `AppendClaimEvent`, `ListClaimEvents`, `GetClaim`, `ListProjectClaims`
  - Rule Evidence: `AppendRuleEvidence`, `ListRuleEvidence`, `GetRuleEvidence`
  - Plugins: `SavePluginInstall` *(single tx: `plugin` + `plugin_review` + `plugin_event`)*, `AppendPluginEvent`, `ListPluginsWithState`, `GetPluginWithState`, `ListPluginReviews`
  - Releases & Smoke Tests: `SaveRelease`, `ListProjectReleases`, `SaveDeploymentSmokeTest`, `ListReleaseSmokeTests`
  - Tutorials: `AppendTutorialProgress`, `ListTutorialProgress`

### 3.5 Complete `D-10f` Derivations & Elevation Gates (`dataclass_derive.go`)
*(Alongside existing `EffectiveVersionClass`, `EffectiveCaseClass`, `CheckVersionClassElevation` in `store.go`)*
- **Types**:
  - `ReleaseCitations{ExperimentIDs, ClaimIDs, CaseIDs, ScenarioIDs, RunIDs []string}`
- **Methods on `*Store`** *(all fail closed to `ClassLocalOnly` on missing references or errors)*:
  - `EffectiveScenarioClass(ctx, scenarioID string) (DataClass, error)`
  - `EffectiveChangeClass(ctx, changeID string) (DataClass, error)`
  - `EffectiveSentenceClass(ctx, textHash string) (DataClass, error)`
  - `EffectiveExperimentClass(ctx, expID string) (DataClass, error)`
  - `EffectiveRunClass(ctx, runID string) (DataClass, error)`
  - `EffectiveReviewClass(ctx, reviewID string) (DataClass, error)`
  - `EffectiveAnalysisClass(ctx, analysisID string) (DataClass, error)`
  - `EffectiveClaimClass(ctx, claimID string) (DataClass, error)` *(includes all non-null `claim_event.followup_experiment_id`)*
  - `EffectiveRuleEvidenceClass(ctx, evidenceID string) (DataClass, error)`
  - `EffectiveReleaseClass(ctx, projectID, versionID string, cited ReleaseCitations) (DataClass, error)`
  - `EffectiveSavedReleaseClass(ctx, releaseID string, cited ReleaseCitations) (DataClass, error)`
  - `EffectiveTutorialProgressClass(ctx, progressID string) (DataClass, error)`
  - `CheckCaseClassElevation(ctx, targetProjectID, caseID string) (ClassElevationImpact, error)`
  - `CheckScenarioClassElevation(ctx, targetProjectID, scenarioID string) (ClassElevationImpact, error)` *(checks both direct `project_scenario` and indirect wrapping `project_case` projects)*

---

## 4. Tests Run & Results

- `go vet ./internal/store` — **PASS**
- `go test -race -v ./internal/store` — **13/13 PASS** (`TestNormalizeBlobHash`, `TestProjectsVersionsCasesScenariosEnvironments`, `TestSearchSentenceHistory`, `TestEffectiveExperimentAndCaseClassAndFullD10fDerivations`, `TestExperimentsRunsVerdictsAndVotes`, `TestGuidesReviewsLensesAnalysesClaimsAndRuleEvidence`, `TestPluginsReleasesSmokeTestsTutorialsAndTableCounts`, plus all 6 Wave 0/0.5 parity & immutability tests)
- `CGO_ENABLED=0 go test ./internal/store` — **PASS**
- Static check `grep -rn -i '\bUPDATE\b' internal/store/*.go | grep -v '_test.go'` — **0 matches** (strict `N-04`/`D-18` compliance)

---

## 5. Handoff Notes for Downstream Waves (1.2 – 3.2)

1. **ID Generation on `Save*` vs `Append*`**:
   - `Append*` methods (`AppendVote`, `AppendClaimEvent`, `AppendRuleEvidence`, `AppendPluginEvent`, `AppendTutorialProgress`) auto-generate ULIDs and return the populated struct `(T, error)`.
   - `Save*` methods (`SaveReview`, `SaveAnalysis`, `SavePluginInstall`, `SaveRelease`, `SaveDeploymentSmokeTest`) return `error` per LLD §2.2 and auto-generate a ULID if `ID` is empty; callers that need the generated ID (e.g. `internal/review`, `internal/analyse`, `internal/plugins`, `internal/publish`) should pre-assign `store.NewULID()` on the struct before calling `Save*`.
2. **`SaveAnalysis` Initial Claim Event**: `SaveAnalysis` automatically appends the initial `claim_event(status='hypothesis')` for every saved `Claim` inside the same transaction, so downstream `internal/analyse` only needs to call `AppendClaimEvent` on follow-up `verified`/`refuted` transitions.
3. **`OpenMemory` Single-Connection Safety**: All multi-query DAO methods close outer `*sql.Rows` before issuing follow-up queries, so downstream tests using `store.OpenMemory(t.TempDir())` (`MaxOpenConns(1)`) will never deadlock.
4. **D-10b / F-26 Backup (`internal/backup`)**: Use `st.ListAllProjectClasses(ctx)` for the remote backup consent gate and `st.ListAllTableCounts(ctx)` for manifest generation & restore verification across all 40 tables.
5. **F-27 Sync (`internal/sync`)**: Use the complete `Effective*Class` family (including `EffectiveSentenceClass`, `EffectiveClaimClass`, `EffectiveRuleEvidenceClass`, `EffectiveSavedReleaseClass`, `EffectiveTutorialProgressClass`) so zero `local-only` rows/blobs ever leave the machine.
6. **F-43 GitHub Publish & F-46 Tutorial Export (`internal/publish`, `internal/tutorial`)**: Populate `store.ReleaseCitations` and verify `st.EffectiveReleaseClass(...) == store.ClassShareable` before authorizing egress.
