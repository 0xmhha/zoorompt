# 203 — W1-C: Workbench APIs & Optimization/Playbook Backend

Date: 2026-12-24
Branch: `feat/usable-workbench-v1`
Agent: W1-C (Workbench APIs & Optimization/Playbook Backend Engineer)

## 1. Scope Received

Implement the new Wave 1 backend APIs strictly within owned files (zero edits to `server.go`, `dto.go`, `handlers_system.go`, or `handlers_extensions.go`), maintaining pure Go (`CGO_ENABLED=0`), zero raw data in git (`N-07`), zero secret leakage (`N-08`), zero SQL `UPDATE` statements (`N-04` / `D-18`), and strict egress/security gates (`D-10a`, `D-10f`, `D-12`, `N-11`):

1. **AI Agent Connection Center & Runner Extensions** (`internal/api/handlers_runners_ext.go`)
2. **One-Click AI Prompt/Skill Optimization, Quick A/B Compare & 1-Click Catalog Scan** (`internal/api/handlers_optimize.go`)
3. **Append-Only Knowledge Playbook & Project Notes** (`internal/api/handlers_notes.go`)
4. **Unit Tests** (`internal/api/optimize_test.go`)

## 2. Files Created

- `internal/api/handlers_runners_ext.go`
- `internal/api/handlers_optimize.go`
- `internal/api/handlers_notes.go`
- `internal/api/optimize_test.go`
- `docs/history/203-w1c-workbench-apis.md`

## 3. Exact Routes to Wire into `internal/api/server.go`

All project/version handlers accept either `{projectId}`/`{id}` and `{versionId}`/`{ver}` path parameters cleanly via `pathParam`.

```go
// --- AI Agent Connection Center & Runner Extensions (handlers_runners_ext.go) ---
mux.HandleFunc("GET /api/runners/details", s.handleListRunnerDetails)
mux.HandleFunc("POST /api/runners/test", s.handleTestRunner)
mux.HandleFunc("GET /api/runners/config", s.handleGetRunnerConfig)
mux.HandleFunc("PUT /api/runners/config", s.handleSaveRunnerConfig)

// --- One-Click AI Optimization, Quick A/B Compare & Catalog Scan (handlers_optimize.go) ---
mux.HandleFunc("POST /api/projects/{projectId}/versions/{versionId}/optimize", s.handleOptimizeVersion)
mux.HandleFunc("POST /api/projects/{projectId}/quick-compare", s.handleQuickCompare)
mux.HandleFunc("POST /api/plugins/catalog/scan", s.handleScanCatalogPlugin)

// --- Append-Only Knowledge Playbook & Project Notes (handlers_notes.go) ---
mux.HandleFunc("GET /api/projects/{projectId}/playbook", s.handleGetProjectPlaybook)
mux.HandleFunc("POST /api/projects/{projectId}/playbook/notes", s.handleAddPlaybookNote)
```

*(Note: `{id}` and `{ver}` work identically if preferred over `{projectId}` and `{versionId}`.)*

## 4. Exported Contracts & Key Behaviors

### `internal/api/handlers_runners_ext.go`
- **DTOs**: `RecommendedModelDTO`, `RunnerDetailDTO`, `RunnerConfigDTO`, `RunnerTestRequestDTO`, `RunnerTestResultDTO`
- **Optional Registry Interfaces**: `RunnerModelLister`, `RunnerBinaryOverrider` (plus seamless integration with W1-A's `Registry.ListModels(ctx, name) []runners.ModelOption`, `RunnerInfo.ResolvedPath`, `OllamaRunner.ListLocalModels`, and per-runner `SetBinaryPath`).
- **Priority Ordering**: `claudecode` (1) → `antigravity` (2) → `claudeapi` (3) → `ollama` (4) → `openai` (5) → `codex` (6).
- **Live Probe (`handleTestRunner`)**: 25s timeout; runs `"Reply with OK only."` against `runners.DirectModelClient` (with CLI `Version()` fallback and `ReviewLLM` API fallback), always returning structured HTTP 200 `{ ok, runner, model, answeredModel, version, latencyMs, replyPreview, error, remediation }`.
- **Config Persistence (`handleSaveRunnerConfig` / `handleGetRunnerConfig`)**: Atomic mode `0600` non-secret `<DataDir>/runner_config.json`; rejects shell metacharacters, non-existent paths, directories, and non-executable files; applies overrides live via `SetBinaryOverride` / `SetBinaryPath` without restart.

### `internal/api/handlers_optimize.go`
- **DTOs**: `OptimizeVersionRequestDTO`, `OptimizeVersionResponseDTO`, `QuickCompareRequestDTO`, `QuickCompareResponseDTO`
- **Prompt/Skill Optimization (`handleOptimizeVersion`)**:
  - Reads immutable version files via `diff.ReadVersionFiles`, never mutating stored versions (`N-04`).
  - Collects real execution evidence from `runId` (reply, stderr, trace steps, grader results), `experimentId` (arm A/B stats, verdicts, first divergence step), and `includeGuides` (`review.ComposeGuideSet` / `ListGuideEntries`).
  - Routes outbound prompt strictly through `s.deps.Gate.Prepare` (`D-10a`, `D-10f`, `D-12`, `INF-15`), applying redaction if required.
  - Invokes selected runner's `runners.DirectModelClient` (with `PreAuthorized: true`) or falls back to `s.deps.ReviewLLM`.
  - Resiliently parses JSON (direct, markdown-fenced, `{...}` extraction, and safe code-block fallback).
  - Scans `proposedContent` with `plugins.ScanCandidateFixes` (`N-11`), emitting audit + WS `security.alert` on suspicious findings.
  - Computes unified diff preview lines (`diff.ComputeLineDiffHunks`).
- **Quick A/B Compare (`handleQuickCompare`)**:
  - Validates distinct `aVersionId != bVersionId`, non-empty `promptMessage`, `criteria` (or `goal` fallback), and `confirmProvider == true`.
  - Creates append-only `case`, creates formal `experiment` (`repeats` 1..10 default 1, `costCap` default 1.00), starts immediately via `s.deps.Engine.StartExperiment`, publishes `experiment.status`, and returns HTTP `201`.
- **1-Click Catalog Scan (`handleScanCatalogPlugin`)**:
  - Looks up `pluginId` in `s.deps.CatalogPath`, resolves `localPath` cleanly (as-is, cwd, catalog dir, `<DataDir>/plugins-bundled/<basename>`, repo-root fallback, or commit-pinned `gitUrl`), runs `ScanSource`, and caches by `treeSha256` in `s.scannedPlugins` for immediate 1-click install.

### `internal/api/handlers_notes.go`
- **DTOs**: `PlaybookNoteDTO`, `PlaybookVersionSummaryDTO`, `PlaybookExperimentSummaryDTO`, `ProjectPlaybookDTO`, `AddPlaybookNoteRequestDTO`
- **Storage**: Strictly append-only `<DataDir>/playbook_notes.jsonl` (mode `0600`, mutex-protected; in-memory fallback keyed by server instance when `DataDir == ""`). Zero SQL mutations.
- **Aggregation (`handleGetProjectPlaybook`)**: Combines project notes, hydrated claims, guides, version lineage summaries, and recent experiments with Arm A / Arm B pass rates.
- **Append (`handleAddPlaybookNote`)**: Validates category (`insight` | `pitfall` | `rule` | `todo`), non-empty title/body, deduplicates tags, assigns ULID + RFC3339 timestamp, appends to JSONL, and returns HTTP `201`.

## 5. Verification Results

- `CGO_ENABLED=0 go build ./internal/api` → **PASS** (pure Go, zero CGo)
- `gofmt -l` on all 4 Go files → **clean (zero diff)**
- `go test -v -race -count=1 -run "TestHandle|TestAppendOnlyZeroSQLUpdates" ./internal/api` → **PASS (8/8)**
  - `TestHandleListRunnerDetails_PriorityAuthAndOverrides` — PASS
  - `TestHandleTestRunner_LiveProbePassAndFail` — PASS
  - `TestHandleRunnerConfig_SaveValidateAndGet` — PASS
  - `TestHandleOptimizeVersion_WithRunEvidenceGuidesAndN11Scan` — PASS
  - `TestHandleQuickCompare_CreatesCaseAndStartsExperiment` — PASS
  - `TestHandleScanCatalogPlugin_ResolvesAndCaches` — PASS
  - `TestHandlePlaybookNotesAndAggregation` — PASS
  - `TestAppendOnlyZeroSQLUpdates` — PASS
- `go test -race -count=1 ./internal/api` (full package suite) → **PASS (`ok github.com/0xmhha/zoorompt/internal/api 16.913s`)**
