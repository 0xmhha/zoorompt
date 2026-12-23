# 011. Wave 1.2 Track 1B — Manifest Importer, F-37 Validator, 3-Pass Change Units & Synced Diff (`internal/diff`)

- **Date**: 2026-12-22
- **Sub-Wave / Track**: Wave 1.2 / Track 1B
- **Owned Paths**: `internal/diff/`, `docs/history/011-wave1b-diff.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet` + `go test -race -count=1 -v ./internal/diff` + `CGO_ENABLED=0` 100% PASS)

---

## 1. Task Received

Implement `internal/diff` covering:
1. Content-addressed Manifest SHA-256 Importer (`F-01`, `N-12`, `D-10f` cross-project class elevation confirmation gate) and reusable `ReadVersionFiles` helper.
2. Phase 1 zero-cost deterministic structural validator (`F-37`).
3. 3-pass bilingual EN/KR Change Unit parser (`F-02`) and persistent `ComputeAndSaveChange` (`F-24` sentence index hydration), verified 100% against `testdata/fixtures/diff/{v1,v2}/SKILL.md` and `expected_change_units.json`.
4. Synchronized Diff Builder (`F-14`, `F-47`) aligning prompt file diffs, change units, paired Arm A/Arm B reply diffs, written file diffs, and per-turn context ledger deltas.

Strict package boundary enforced: internal imports limited exclusively to `internal/osx` and `internal/store` (zero imports of `runners`, `egress`, `review`, `trace`, `grade`, or `api`); `go.mod`/`go.sum` untouched.

---

## 2. Files Created

| File | Purpose |
|---|---|
| `internal/diff/types.go` | Shared DTOs (`ManifestEntry`, `StructuralDiagnostic`, `ImportReport`, `ChangeUnitResult`, `DiffLine`, `DiffHunk`, `FileDiff`, `TextDiff`, `ContextSegmentDelta`, `ContextTurnDelta`, `SyncedDiffBundle`), canonical enum constants aligned with `api/schema/contract.json`, and sentinel errors (`ErrClassElevationConfirmRequired`, `ErrInvalidManifest`, `ErrInvalidKind`, `ErrInvalidOriginKind`, `ErrEmptyImport`). |
| `internal/diff/validate.go` | `ValidateSkillStructure` (`F-37`): parses `SKILL.md` YAML frontmatter via `gopkg.in/yaml.v3` checking non-empty `name` & `description`, validates Markdown `[text](relpath)` links and backticked relative resource paths (skipping fenced code blocks and avoiding false positives on URLs/output names/prose slashes), enforces root containment (`N-12`), and emits `PRIVATE_PATH_EXCLUDED` warnings with zero LLM calls. |
| `internal/diff/import.go` | `ImportPath`, `ImportInlineFiles`, `ReadVersionFiles`, `FormatManifest`, and `ParseManifest`: exact raw-byte SHA-256 hashing (zero CRLF normalization), sorted `path\tmode\tsha256(bytes)\n` manifest, `.git/` / `.DS_Store` / `private/` unread skip & report, symlink escape & `private/` smuggling rejection via `osx.ContainPath`, pre-write `D-10f` `CheckVersionClassElevation` confirmation gate (zero DB/blob mutation when blocked), and append-only persistence (`Blobs().Put` + `PutPromptVersion` + `AddProjectPrompt` + `AppendVersionLineage`). |
| `internal/diff/changeunits.go` | `ComputeChangeUnits`, `ComputeAndSaveChange`, and `SplitSentences`: 3-pass bilingual EN/KR parser (Pass 1: YAML frontmatter key diff, `##` section alignment & tie-broken LIS reorder detection, atomic fenced code blocks & table rows, whitespace/CRLF-only `format` detection; Pass 2: EN/KR sentence splitting on `.`, `?`, `!`, `다.`, `요.` with URL/code-span/version/abbreviation protection; Pass 3: word-level edit distance with `<=3` words → `modify`/`word`, `>3` words → `modify`/`sentence`, Hangul `ko`/`en` detection, normalized SHA-256 `store.Sentence` indexing & CAS blob persistence). |
| `internal/diff/syncdiff.go` | `BuildSyncedDiffBundle`, `ComputeFileDiff`, `ComputeTextDiff`, and `ComputeLineDiffHunks` (Myers O(ND) unified hunk diff): builds prompt `FileDiff[]`, `ChangeUnits[]`, paired Arm A/Arm B `ReplyDiff`, `WrittenFileDiffs[]` (`added`/`removed`/`modified`/`unchanged` with binary safety), per-turn `ContextDeltas[]` (from `store.GetRunContextTurns`, summing multi-segment kinds in canonical 9-kind order), and paired run `MetricDelta`. |
| `internal/diff/import_test.go` | Unit/integration tests for SHA-256 content addressing, 1-byte & CRLF sensitivity, `.git`/`.DS_Store`/`private/` unread exclusion, symlink escape & `private/` smuggling blocking, `D-10f` elevation confirmation gate (verifying zero DB mutation on rejection), `F-37` structural diagnostics, inline import traversal guards, and `ReadVersionFiles`. |
| `internal/diff/changeunits_test.go` | Golden fixture parity test against `testdata/fixtures/diff/{v1,v2}/SKILL.md` + `expected_change_units.json`, URL/code-block dot preservation under edits, 3-vs-4 word threshold, paragraph partial-sentence & list-item block reorder, multi-file/CRLF diffs, and end-to-end `ComputeAndSaveChange` + `store.SearchSentenceHistory` (`F-24`) integration test. |
| `internal/diff/syncdiff_test.go` | Pure & full-experiment `BuildSyncedDiffBundle` tests (prompt diffs, reply diffs, 4 written-file statuses, multi-turn `ContextDeltas`, `env_failed` fallback preference, `aVer`/`bVer` auto-resolution, non-null JSON arrays), binary file safety, multi-segment aggregation, and Myers hunk reconstruction round-trip tests. |

---

## 3. Exported API Reference for Downstream Waves

### Sentinel Errors & Enum Constants (`types.go`)
- Errors: `ErrClassElevationConfirmRequired`, `ErrInvalidManifest`, `ErrInvalidKind`, `ErrInvalidOriginKind`, `ErrEmptyImport`
- Kinds: `KindFile`, `KindSkill`, `KindPlugin`; Origins: `OriginImport`, `OriginEdit`, `OriginSuggestion`, `OriginFix`, `OriginTutorial`
- ChangeUnits: `ChangeAdd`/`Remove`/`Modify`/`Reorder`/`Format`, `ScopeWord`/`Sentence`/`Structure`, `BlockFrontmatter`/`Section`/`Heading`/`ListItem`/`Paragraph`/`CodeBlock`/`TableRow`/`Other`, `LangEN`/`KO`/`Mixed`/`Unknown`
- Diffs & Diagnostics: `FileStatusAdded`/`Removed`/`Modified`/`Unchanged`, `DiffOpContext`/`Add`/`Remove`, `DiagError`/`Warning`/`Info`

### Exported Functions
- **Importer (`import.go`)**:
  - `ImportPath(ctx context.Context, st *store.Store, projectID, srcPath, parentID, label, originKind string, confirmElevation bool) (ImportReport, error)`
  - `ImportInlineFiles(ctx context.Context, st *store.Store, projectID, kind string, files map[string][]byte, parentID, label, originKind, originID string, confirmElevation bool) (ImportReport, error)`
  - `ReadVersionFiles(st *store.Store, manifestBlob string) (map[string][]byte, []ManifestEntry, error)`
  - `FormatManifest(entries []ManifestEntry) []byte`
  - `ParseManifest(raw []byte) ([]ManifestEntry, error)`
- **Structural Validator (`validate.go`)**:
  - `ValidateSkillStructure(files map[string][]byte, excludedPrivate []string) []StructuralDiagnostic`
- **3-Pass Change Units (`changeunits.go`)**:
  - `ComputeChangeUnits(aFiles, bFiles map[string][]byte) ([]ChangeUnitResult, []store.Sentence)`
  - `ComputeAndSaveChange(ctx context.Context, st *store.Store, aVersionID, bVersionID string) (store.Change, []ChangeUnitResult, error)`
  - `SplitSentences(text string) []string`
- **Synchronized Diff (`syncdiff.go`)**:
  - `BuildSyncedDiffBundle(ctx context.Context, st *store.Store, aVer, bVer, expID, caseID string, repeat int) (SyncedDiffBundle, error)`
  - `ComputeFileDiff(filePath, aHash, bHash string, aBytes, bBytes []byte) FileDiff`
  - `ComputeTextDiff(aRunID, bRunID, aText, bText string) TextDiff`
  - `ComputeLineDiffHunks(aText, bText string, contextLines int) []DiffHunk`

---

## 4. Tests Run & Results

- `go vet ./internal/diff` — **PASS**
- `go test -race -count=1 -v ./internal/diff` — **16/16 top-level tests (24 subcases) PASS**
  - `TestGoldenFixtureV1VsV2ChangeUnits` — exact 6/6 parity with `testdata/fixtures/diff/expected_change_units.json`
  - `TestSplitSentences_ProtectsURLsCodeSpansVersionsAndKoreanEndings`
  - `TestComputeChangeUnits_CodeBlockAndURLModificationAtomic`
  - `TestComputeChangeUnits_WordVsSentenceScopeThreshold`
  - `TestComputeChangeUnits_ParagraphPartialSentenceModifyAndBlockReorder`
  - `TestComputeChangeUnits_MultiFileAddRemoveAndFormatCRLF`
  - `TestComputeAndSaveChange_PersistsAndIntegratesWithSentenceHistorySearch`
  - `TestImportPath_ContentAddressingAndByteSensitivity`
  - `TestImportPath_ExcludesGitDSStoreAndPrivateUnread`
  - `TestImportPath_SymlinkEscapeAndPrivateSmugglingBlocked`
  - `TestImport_D10fClassElevationConfirmationGate`
  - `TestValidateSkillStructure_F37ZeroCostChecks`
  - `TestImportInlineFiles_TraversalAndPluginKind`
  - `TestBuildSyncedDiffBundle_FullExperimentPair`
  - `TestComputeFileDiff_BinaryAndMultiSegmentAggregation`
  - `TestComputeLineDiffHunks_RoundTripReconstruction` (8 subtests)
- `CGO_ENABLED=0 go test -count=1 ./internal/diff` — **PASS**
- Import boundary verification (`go list -f '{{.Imports}}' ./internal/diff`): strictly stdlib + `gopkg.in/yaml.v3` + `internal/osx` + `internal/store`.

---

## 5. Handoff Notes for Downstream Waves

1. **`internal/review` (Wave 2.2), `internal/publish` (Wave 3.1), `internal/tutorial` (Wave 3.1), `internal/api` (Wave 3.2)**:
   - Use `diff.ReadVersionFiles(st, pv.ManifestBlob)` to materialize verified file bytes and `ManifestEntry[]` for any `prompt_version` without re-implementing manifest parsing or CAS integrity checks.
   - Use `diff.ImportPath` for disk imports and `diff.ImportInlineFiles` for UI editor saves, accepted suggestions (`OriginSuggestion`), accepted candidate fixes (`OriginFix`), and tutorial workshop steps (`OriginTutorial`).
2. **`internal/api` (`POST /api/projects/{projectId}/versions/import`, `POST /api/projects/{projectId}/versions`)**:
   - Check `errors.Is(err, diff.ErrClassElevationConfirmRequired)` and return HTTP `409 CLASS_ELEVATION_CONFIRM_REQUIRED` with `report.ElevationImpact` in `error.details`; zero DB rows are written until retried with `confirmElevation=true`.
   - Check `errors.Is(err, osx.ErrPrivatePathRefused)` / `errors.Is(err, osx.ErrPathTraversal)` and map to HTTP `400 PRIVATE_PATH_REFUSED` / `400 VALIDATION_ERROR`.
3. **`internal/api` (`GET /api/diffs/synchronized`)**:
   - Call `diff.BuildSyncedDiffBundle(ctx, st, aVer, bVer, expID, caseID, repeat)` for prompt `FileDiffs`, `ChangeUnits`, `ReplyDiff`, `WrittenFileDiffs`, and `ContextDeltas`, then enrich `FirstDivergenceStep` (via `internal/trace.CompareDivergence`) and `VerdictDelta` (via `internal/grade` / `store.ListExperimentVerdicts`).
   - When mapping `ChangeUnitResult` → `ChangeUnitDTO` (`api/schema/contract.json`), convert `AText == ""` (on `add`) and `BText == ""` (on `remove`) to `nil` `*string` pointers to match the strict schema contract.
4. **`internal/engine` / `internal/api` (`POST /api/changes`)**:
   - Call `diff.ComputeAndSaveChange(ctx, st, aVersionID, bVersionID)` which persists sentence text blobs to CAS before calling `st.SaveChangeWithUnits`, enabling `store.SearchSentenceHistory` (`F-24`) to hydrate full EN/KR sentence texts automatically.
