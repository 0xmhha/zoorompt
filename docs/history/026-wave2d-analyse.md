# 026. Wave 2.3 Track 2D-ana — Data-Driven Analysis Lenses, Multi-Model Analysis, Claim Lifecycle, Suggestion `version_floor` & Host-Computed Rule Evidence (`internal/analyse`)

- **Date**: 2026-12-23
- **Sub-Wave / Track**: Wave 2.3 / Track 2D-ana
- **Owned Paths**: `internal/analyse/`, `docs/history/026-wave2d-analyse.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet` + `go test -race -count=1 -v ./internal/analyse` + `CGO_ENABLED=0` 100% PASS)

---

## 1. Task Received

Implement `internal/analyse` covering:
1. Versioned Data-Driven Analysis Lenses (`F-20`): `LensDefinition`, `RegisterLens`, `LoadLensDefinition`, `ListLensDefinitions`, `EnsureDefaultLenses` (all 8 initial data-only lenses).
2. Multi-Model Side-by-Side Analysis (`F-21`, `D-10a`, `D-10d`, `D-12`, `D-16`, `N-11`): `RunAnalysis`, narrow consumer-owned zero-tool `LLMCompleter`, effective experiment `data_class` via `store.EffectiveExperimentClass`, `egress.Gate.Prepare` (Row 9 loopback Ollama vs Row 10 external provider + fail-closed `D-12` redaction), 128-bit `crypto/rand` nonce-delimited prompts using ONLY `change_unit`s, verdicts, sanitized behaviour events, and `cleaned_trace` blobs (NEVER raw trace), optional `plugins.PluginInvoker.InvokeLens`, strict `claim.cited_runs` membership verification rejecting fabricated run IDs, `plugins.ScanCandidateFixes` on every `suggestedEdit`, `plugins.SanitizeUICards`, and append-only CAS + SQLite persistence.
3. Claim Lifecycle & Candidate Suggestions with `version_floor` (`F-22`, `F-23`, `D-10f`, `N-11`/`RT-07`): `LinkClaimFollowup` (append-only `claim_event` transitions with zero SQL `UPDATE`s) and `CreateSuggestionVersion` (candidate-only preview/approval gate, static security scan, immutable copy via `diff.ReadVersionFiles` + `diff.ImportInlineFiles`, and mandatory `store.AddVersionFloor` carrying source claim/review/analysis `data_class`).
4. Host-Computed Lint Rule Evidence (`F-34`, `Q-04`, `ADR-002`): `LinkRuleEvidence` and `ComputeRuleEvidenceLevel` matching `api/schema/contract.json` (`RuleEvidenceSummaryDTO`, `RuleEvidenceLinkDTO`).

Strict boundaries enforced: ONLY created files under `internal/analyse/` + this report; internal imports strictly limited to `internal/{store,egress,plugins,diff,grade}` (zero imports of `runners`, `engine`, `review`, `api`); zero SQL `UPDATE` statements (`N-04`, `D-18`); `go.mod`/`go.sum` untouched.

---

## 2. Files Created

| File | Purpose |
|---|---|
| `internal/analyse/lenses.go` | `InputSelector`, `LensDefinition`, `ValidateLensDefinition`, `RegisterLens` (CAS + idempotent append-only `lens`, refuses silent mutation via `ErrLensVersionConflict`), `LoadLensDefinition`, `ListLensDefinitions`, `DefaultLenses`, and `EnsureDefaultLenses` registering all 8 initial data-only lenses (`sentence-added`, `sentence-removed`, `sentence-modified`, `word-replaced`, `reorder`, `format`, `behaviour-difference`, `env-failures`). |
| `internal/analyse/analyse.go` | Narrow zero-tool `LLMCompleter` (`LLMRequest`/`LLMResponse`), `AnalysisRequest`, `AnalysisResult`, `RunAnalysis` (D-10f class derivation, egress Row 9/Row 10 + fail-closed D-12 redaction, 128-bit nonce-delimited prompt with `cleaned_trace`-only artifacts, optional `InvokeLens` plugin path, strict `cited_runs` experiment verification returning `ErrFabricatedCitedRun`, `plugins.ScanCandidateFixes`, `plugins.SanitizeUICards`, CAS + `st.SaveAnalysis`), and `ListExperimentAnalysisResults` for multi-model side-by-side hydration. |
| `internal/analyse/claims.go` | `ClaimLinkRule`, `LinkClaimFollowup` (symmetrical 9-4 adoption & strict-win evaluation for `"B"` or `"A"`, CAS `rule_blob`, append-only `claim_event`), `SuggestionRequest`, `SuggestionVersionResult`, `CreateSuggestionVersion` (N-11 static scan, `DryRun` preview + `ErrAuthorApprovalRequired` + `ErrSecurityScanFlagged` gates, path-safe UTF-16 LSP `TextEdit` application onto a deep copy, `diff.ImportInlineFiles(..., originKind="suggestion")`, and D-10f `st.AddVersionFloor`). |
| `internal/analyse/rule_evidence.go` | `LinkRuleEvidenceRequest`, `RuleEvidenceLink`, `RuleEvidenceSummary` (contract-aligned JSON tags for `RuleEvidenceSummaryDTO`/`RuleEvidenceLinkDTO`), `LinkRuleEvidence`, and `ComputeRuleEvidenceLevel` (append-only latest-per-experiment withdrawal resolution, 9-4 adoption + strict-win check excluding all-ties, distinct verified `run.answered_models` excluding empty/`"unverified"`, `guide-only` / `one-experiment` / `reproduced`, `HasContradictions` warning without lowering level, and per-link + summary `Stale` detection). |
| `internal/analyse/analyse_test.go` | Comprehensive race-tested suite covering all required verification items, `testdata/fixtures/security/malicious_candidate_fix.json` (`RT-07`), Korean UTF-8 multi-edit & path containment (`N-12`), non-JSON hijack rejection (`N-11`), Arm A symmetry, and Go AST boundary/zero-`UPDATE` enforcement. |

---

## 3. Key Types & Interfaces Implemented

### 3.1 Lenses (`lenses.go`, `F-20`)
- Types: `InputSelector`, `LensDefinition`
- Constants: `DefaultLensVersion = "v1"`, `LensSentenceAdded`, `LensSentenceRemoved`, `LensSentenceModified`, `LensWordReplaced`, `LensReorder`, `LensFormat`, `LensBehaviourDifference`, `LensEnvFailures`
- Functions: `ValidateLensDefinition`, `RegisterLens`, `LoadLensDefinition`, `ListLensDefinitions`, `DefaultLenses`, `EnsureDefaultLenses`

### 3.2 Multi-Model Analysis (`analyse.go`, `F-21`, `D-10a`, `D-10d`, `D-12`, `D-16`, `N-11`)
- Narrow LLM boundary: `LLMCompleter { Complete(ctx context.Context, req LLMRequest) (LLMResponse, error) }`
- Types: `AnalysisRequest`, `AnalysisResult`
- Sentinels: `ErrInvalidAnalysisRequest`, `ErrEgressGateRequired`, `ErrLLMUnavailable`, `ErrInvalidAnalysisOutput`, `ErrFabricatedCitedRun`
- Functions: `RunAnalysis`, `ListExperimentAnalysisResults`

### 3.3 Claims & Suggestions (`claims.go`, `F-22`, `F-23`, `D-10f`, `RT-07`)
- Types: `ClaimLinkRule`, `SuggestionRequest`, `SuggestionVersionResult`
- Constants: `ClaimStatusHypothesis`, `ClaimStatusVerified`, `ClaimStatusRefuted`, `SourceKindClaim`, `SourceKindReview`, `SourceKindAnalysis`, `SourceKindSuggestion`
- Sentinels: `ErrInvalidClaimLinkRule`, `ErrInvalidSuggestionRequest`, `ErrAuthorApprovalRequired`, `ErrSecurityScanFlagged`, `ErrInvalidTextEdit`
- Functions: `LinkClaimFollowup`, `CreateSuggestionVersion`

### 3.4 Lint Rule Evidence (`rule_evidence.go`, `F-34`, `Q-04`, `ADR-002`)
- Types: `LinkRuleEvidenceRequest`, `RuleEvidenceLink`, `RuleEvidenceSummary`
- Constants: `EvidenceLevelGuideOnly`, `EvidenceLevelOneExperiment`, `EvidenceLevelReproduced`, `EvidenceDirectionSupports`, `EvidenceDirectionContradicts`, `EvidenceDirectionWithdrawn`
- Functions: `LinkRuleEvidence`, `ComputeRuleEvidenceLevel`

---

## 4. Tests Run & Results

- `go vet ./internal/analyse` — **PASS**
- `go test -race -count=1 -v ./internal/analyse` — **8/8 PASS**:
  - `TestRegisterDataOnlyLensesAndMultiModelSideBySide` — **PASS**
  - `TestLocalOnlyAnalysisBlocksExternalAllowsLoopback` — **PASS**
  - `TestRedactedAnalysisFailClosedAndRedacted` — **PASS**
  - `TestClaimLifecycleAndFollowupVerification` — **PASS**
  - `TestSuggestionInheritsVersionFloorAndScansMaliciousFixes` — **PASS**
  - `TestRuleEvidenceHostComputedLevelsAndStaleContradictions` — **PASS**
  - `TestAnalysePackageBoundariesAndZeroSQLUpdates` — **PASS**
  - `TestEdgeCasesSecurityAndSymmetry` — **PASS**
- `CGO_ENABLED=0 go test -count=1 ./internal/analyse` — **PASS**
- `go list -f '{{.Imports}}' ./internal/analyse` verified strictly stdlib + `internal/{diff,egress,grade,plugins,store}`.

---

## 5. Handoff Notes for Downstream Waves (3.1 – 4)

1. **Wave 3.2 & Wave 4 (`internal/api`, `cmd/zoorompt`)**:
   - Call `analyse.EnsureDefaultLenses(ctx, st)` on server/CLI startup so all 8 initial data-only lenses are registered before `POST /api/experiments/{expId}/analyses`.
   - Wire `GET/POST /api/lenses` to `analyse.ListLensDefinitions` / `analyse.RegisterLens`.
   - Wire `GET/POST /api/experiments/{expId}/analyses` to `analyse.ListExperimentAnalysisResults` / `analyse.RunAnalysis` (adapting `runners.DirectModelClient` to `analyse.LLMCompleter` inside `internal/api` or `cmd/zoorompt`; set `IsLocalLoopback: true` strictly when targeting verified loopback Ollama).
   - Wire `POST /api/claims/{claimId}/link-experiment` to `analyse.LinkClaimFollowup`, and candidate suggestion acceptance (`F-23`, `F-33`) to `analyse.CreateSuggestionVersion` (use `DryRun: true` for preview, require explicit author approval `AuthorApproved: true` to persist, and map `ErrSecurityScanFlagged` / `ErrAuthorApprovalRequired` / `diff.ErrClassElevationConfirmRequired` to clear HTTP responses).
   - Wire `GET/POST /api/rule-evidence` directly to `analyse.ComputeRuleEvidenceLevel` / `analyse.LinkRuleEvidence`: `RuleEvidenceSummary` JSON serialization aligns strictly with `api/schema/contract.json` (`RuleEvidenceSummaryDTO`, `additionalProperties: false`).
2. **Wave 3.1 (`internal/tutorial`) & Wave 3.1 (`internal/publish`)**:
   - Any suggestion version created via `CreateSuggestionVersion` from a `local-only` or `redacted` claim/review carries its `version_floor` row, so `st.EffectiveVersionClass` and `st.EffectiveReleaseClass` automatically prevent `F-43` GitHub publish or `F-46` tutorial export laundering (`D-10f`).
