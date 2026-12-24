# 209 — Round 1 Backend Bug Fixes (Fixer F1)

- **Branch**: `feat/usable-workbench-v1`
- **Source Audit**: `docs/history/208-qa-e2e-round1.md`

## Scope Received & Changes Applied

### 1. P0-2: OAuth Default AuthMode for CLI Harness Runners
- **Files**:
  - `internal/api/handlers_experiments.go`
  - `internal/api/handlers_extensions.go`
- **Change**:
  - Added shared helpers `defaultModeForRunner(runnerID string) string` and `defaultAuthModeForRunner(runnerID, mode string) string` in `internal/api/handlers_experiments.go`:
    - `ollama` → `runners.AuthModeLocal`
    - `claudeapi`, `openai` → `runners.AuthModeAPIKey`
    - `claudecode`, `antigravity`, `codex` → `runners.AuthModeAPIKey` when `mode == runners.ModeControlled` (strictly preserving D-09), otherwise `runners.AuthModeOAuth` when `mode == "" || mode == runners.ModeHarness`
    - fallback (e.g., `fake`) → `runners.AuthModeAPIKey`
  - Wired `defaultAuthModeForRunner` into `handlePlaygroundRun`, `handleEstimateExperiment`, `handleCreateExperiment`, and `handleCheckTutorialStep` (explicit caller `authMode` values such as `api_key` or `api_key_helper` remain untouched).
  - Aligned `handleCreateExperiment` and `handleCheckTutorialStep` default mode resolution via `defaultModeForRunner` so CLI harness runners (`claudecode`, `antigravity`, `codex`) default to `harness` mode when unspecified, matching `engine.resolveMode`.

### 2. P1-1: Antigravity `--effort` Flag Conflict on Effort-Suffixed Models
- **Files**:
  - `internal/runners/antigravity.go`
  - `internal/runners/runners_test.go`
- **Change**:
  - Added `antigravityModelHasEffortSuffix(model string) bool` matching lowercase suffixes `-low`, `-medium`, `-high`, `-xhigh`, `-max`, `-none`.
  - Updated both `AntigravityRunner.BuildArgs` and `AntigravityRunner.Complete` to emit `--effort <effort>` only when `effort != ""` and `!antigravityModelHasEffortSuffix(model)`.
  - Updated `TestCLIDirectModelClient` assertion for `gemini-4-neon-high` and added `TestAntigravityEffortSuffixOmission` covering both `BuildArgs` and `Complete` across all effort suffixes (`gemini-4-neon-high` + `effort="medium"` omits `--effort`; `gemini-4-neon` + `effort="high"` includes `--effort high`).

### 3. P0-1: Schema Alignment Check (`api/schema/contract.json`)
- **File Inspected**: `api/schema/contract.json`
- **Finding**: `WorkshopDTO.properties.workshopId` is already `{ "type": "string", "minLength": 1 }` (line 2367), and no `TutorialProgressDTO` definition exists in `contract.json`. No edit was required in `contract.json`; backend contract already matches non-ULID built-in workshop slug IDs.

### 4. P2-2: Compact Plugin `SidebarLabel` for 56px Collapsed Left Nav Rail
- **Files**:
  - `internal/plugins/ui_meta.go`
  - `internal/plugins/ui_meta_test.go`
- **Change**:
  - Tightened `maxConciseSidebarRunes` to `10` and shortened default role labels to prevent clipping inside the 56px collapsed Left Navigation Rail:
    - `linter` → `"Linter"`, `formatter` → `"Format"`, `reviewer` → `"Review"`, `snippet` → `"Snippets"`, `guidePack` → `"Guides"`, `grader` → `"Grader"`, `lens` → `"Lens"`, `redactor` → `"Redact"`, `storage` → `"Storage"`, `tutorialPack` → `"Tutorial"`, fallback → `"Plugin"`.
  - Updated `internal/plugins/ui_meta_test.go` expectations and max-rune check (`<= 10`).

## Verification

- `CGO_ENABLED=0 go vet ./...` → **PASS**
- `go test -race -count=1 ./internal/plugins ./internal/tutorial` (sandboxed) → **PASS** (`internal/plugins` 13.985s, `internal/tutorial` 15.403s)
- `go test -race -count=1 ./internal/runners ./internal/api` (loopback enabled for `httptest.NewServer`) → **PASS** (`internal/runners` 20.694s, `internal/api` 44.590s)
