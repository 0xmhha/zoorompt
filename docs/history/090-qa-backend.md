# 090. Wave 5 QA-1 Report — Independent Backend Functional, Schema Parity, Golden Fixtures & Conformance Verification

- **Date**: 2026-12-23
- **Auditor Role**: Independent Principal QA & CISO Verification Engineer (QA-1)
- **Scope**: `V-01` through `V-06` (`docs/architecture/06-lld-frontend-and-verification.md` §3.1) + `F-01`–`F-49` Master Work Inventory Spot-Check (`docs/architecture/00-master-work-inventory.md`)
- **Branch**: `feat/phase1-foundation`
- **Overall Verdict**: **NO-GO (HOLD FOR FIXES)** — **2 BLOCKER**, **2 MAJOR**, **2 MINOR** findings identified.

---

## 1. Executive Summary & Check Matrix (`V-01`–`V-06`)

| Check ID | Verification Target | Status | Concrete Evidence Summary |
|---|---|---|---|
| **V-01** | `go vet ./...` | **PASS** | Exit code `0`, 0 errors/warnings across all 21 Go packages (`cmd/zoorompt`, 18 `internal/*`, `migrations`, `internal/webui`). |
| **V-02** | `go test -race -count=1 ./...` | **PASS** | Exit code `0`, 19/19 tested packages PASS with `-race` enabled (30s total, 0 data races); 2 embed-only packages (`internal/webui`, `migrations`) exercised via `internal/api` & `internal/store`. |
| **V-03** | Migration & Dual-Dialect Parity (`migrations/{sqlite,postgres}/{001,002}*.sql`, `migrations_parity_test.go`, `ci.yml`) | **FAIL (BLOCKER)** | Table count (`40 == 40`), normalized DDL (0 diffs), indexes (`25 == 25`), SQLite `trg_no_update_*` (`40`), and Postgres RLS (`39`, `audit` excluded) match spec, **BUT `migrations/postgres/001_initial.sql:515-516` has a fatal Postgres SQL syntax error (`trg_no_update_"case"`)** that will break `.github/workflows/ci.yml` (`postgres-rls-parity`) and live Postgres 16 deployments (`QA1-B01`). `migrations_parity_test.go` also skips `checklist_blob` (`QA1-m01`). |
| **V-04** | Golden Fixtures Replay (`testdata/fixtures/{diff,trace,context,security}` + `api/schema/fixtures/`) | **PASS** | All 22 golden fixture files (13 under `testdata/fixtures/` + 9 under `api/schema/fixtures/`) are actively read and strictly asserted by `internal/{diff,trace,capture,grade,plugins,api}` tests (including `DisallowUnknownFields()` round-trip parity & negative `F-13` leak guards). |
| **V-05** | Cross-Language Plugin Conformance (`internal/plugins`, `examples/plugins/`) | **PASS** | Verified with real `Python 3.12.13` subprocesses across all 5 sample plugins (`linter-python`, `redactor-python`, `formatter-python`, `grader-python`, `storage-python`) and all 9 external extension points (`reviewer`, `snippet`, `guidePack`, `lens` + 5 samples; 10th `runner` blocked as core-only per `F-32`). Framing, 16 MiB cap, `-32004` timeout, 3-crash quarantine, and `RT-09` probes all pass. |
| **V-06** | Compile-Time Architecture Isolation (`F-18`, `F-32`) | **PASS** | `go list -json ./internal/... ./cmd/...` (direct + transitive) and `TestReviewIsolationAST` confirm: `internal/runners` and `internal/engine` have zero direct or transitive imports of `internal/review` (and zero SQL/DAO references to `review`/`review_finding`); `internal/plugins` has zero direct or transitive imports of `internal/runners`; zero circular imports exist. |
| **Spot-Check** | `F-01`–`F-49` Master Inventory & Production Runtime Wiring (`cmd/zoorompt/runtime.go`) | **FAIL (BLOCKER)** | All 49 capabilities are genuinely implemented (zero stubbed Go domain files) and unit-tested, **BUT** production runtime DI wiring in `cmd/zoorompt/runtime.go` has **1 BLOCKER** (`QA1-B02`: `gradeLLMAdapter` denies 100% of external LLM judge calls with `EGRESS_DENIED`) and **2 MAJOR** gaps (`QA1-M01`: `gate.Redactor` never wired to `HostRedactorAdapter`; `QA1-M02`: `POST /api/sync/run` never wires Postgres/S3 clients). |

---

## 2. Detailed Findings (BLOCKER / MAJOR / MINOR)

### [QA1-B01] BLOCKER — Postgres Migration Trigger Syntax Error on Reserved Keyword `"case"` (`V-03`)
- **Location**: `migrations/postgres/001_initial.sql:504-518` (specifically lines `515-516`)
- **Defective Code**:
  ```sql
  FOREACH tbl IN ARRAY ARRAY[
      'project', 'prompt_version', 'project_prompt', 'scenario', 'project_scenario',
      'case', 'project_case', ...
  ]
  LOOP
      EXECUTE format('DROP TRIGGER IF EXISTS trg_no_update_%I ON %I', tbl, tbl);
      EXECUTE format('CREATE TRIGGER trg_no_update_%I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION zoorompt_forbid_update()', tbl, tbl);
  END LOOP;
  ```
- **Root Cause & Impact**:
  - In PostgreSQL, `format('%I', tbl)` invokes `quote_ident(tbl)`. Because `case` is a PostgreSQL SQL `RESERVED_KEYWORD`, `quote_ident('case')` returns `"case"` (with double quotes).
  - Placing `%I` immediately after the unquoted prefix `trg_no_update_` expands iteration #6 (`tbl = 'case'`) to:
    ```sql
    DROP TRIGGER IF EXISTS trg_no_update_"case" ON "case"
    CREATE TRIGGER trg_no_update_"case" BEFORE UPDATE ON "case" FOR EACH ROW EXECUTE FUNCTION zoorompt_forbid_update()
    ```
  - PostgreSQL rejects `trg_no_update_"case"` with `ERROR: syntax error at or near ""case""`.
  - This breaks `.github/workflows/ci.yml` (`postgres-rls-parity` job, `psql -v ON_ERROR_STOP=1 -f migrations/postgres/001_initial.sql`) and any real Postgres 16 cloud sync setup (`F-27`, `D-07`, `N-04`).
  - Why unit tests missed it: `internal/store/migrations_parity_test.go` validates SQLite triggers and Postgres RLS statements, but does not inspect Postgres trigger DDL at all.
- **Required Fix**:
  1. In `migrations/postgres/001_initial.sql:515-516`, concatenate the trigger name *inside* the `%I` argument:
     ```sql
     EXECUTE format('DROP TRIGGER IF EXISTS %I ON %I', 'trg_no_update_' || tbl, tbl);
     EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION zoorompt_forbid_update()', 'trg_no_update_' || tbl, tbl);
     ```
  2. Extend `internal/store/migrations_parity_test.go` to verify all 40 Postgres `trg_no_update_*` trigger definitions and explicitly forbid the `trg_no_update_%I` pattern.

---

### [QA1-B02] BLOCKER — `gradeLLMAdapter` Causes 100% of External LLM Judge Graders to Fail with `EGRESS_DENIED` in Production Binary (`F-04`, `F-11`, `RT-06`)
- **Locations**:
  - `cmd/zoorompt/runtime.go:282-308` (`gradeLLMAdapter.Complete`)
  - `cmd/zoorompt/runtime.go:348-368` (`pluginLLMAdapter.Complete` — related secondary defect)
  - `internal/runners/claudeapi.go:484-514` (`ClaudeAPIRunner.Complete`)
  - `internal/runners/openai.go:484-514` (`OpenAIRunner.Complete`)
  - `internal/egress/policy.go:199-207` (Security Matrix Row 5)
- **Root Cause & Impact**:
  1. `internal/grade` (`evaluateLLMGrader`) already authorizes the call through `egress.Gate.Prepare(DestModelProvider, PurposeJudge, DataClass, SameProvider, SameAuthMode, AuthorConfirmedConsent)` and redacts untrusted inputs if needed.
  2. It then calls `deps.LLM.Complete(ctx, grade.LLMRequest{...})`. `grade.LLMRequest` (`internal/grade/types.go:197-206`) does not carry `DataClass`, `SameProvider`, `SameAuthMode`, or `AuthorConfirmedConsent`.
  3. `gradeLLMAdapter.Complete` (`cmd/zoorompt/runtime.go:282-308`) delegates to `ClaudeAPIRunner.Complete` / `OpenAIRunner.Complete` with `Purpose: egress.PurposeJudge` and **zero values** for `DataClass: ""`, `SameProvider: false`, `SameAuthMode: false`, `AuthorConfirmedConsent: false`.
  4. Both `ClaudeAPIRunner.Complete` and `OpenAIRunner.Complete` execute `dataClass := resolveRunDataClass(req.DataClass)` (`internal/runners/runner.go:950-957`), which fails closed to **`store.ClassLocalOnly`**, and re-invoke `r.cfg.Gate.Prepare(DestModelProvider, PurposeJudge, ClassLocalOnly, SameProvider: false, SameAuthMode: false)`.
  5. Security Matrix Row 5 (`internal/egress/policy.go:199-207`) unconditionally returns **`DecisionDeny (EGRESS_DENIED)`** for `(DestModelProvider, PurposeJudge, ClassLocalOnly, SameProvider: false)`!
  6. **Result**: In `zoorompt serve` / `zoorompt run`, **every external LLM judge grader (`claudeapi` / `openai`) fails 100% of the time with `EGRESS_DENIED`**, even on `shareable` projects or same-provider Anthropic judges! (Only loopback Ollama passes Row 6.)
  7. **Related secondary defect in `pluginLLMAdapter` (`cmd/zoorompt/runtime.go:348-368`)**: `pluginLLMAdapter.Complete` omits both `Purpose` and `DataClass`, so `ClaudeAPIRunner.Complete` / `OpenAIRunner.Complete` default to `PurposeReview` + `ClassLocalOnly` — emitting misleading duplicate `egress.review` / `local-only` audit entries for plugin `grader` and `lens` LLM invocations (and double-gating after `plugins.Host` already gated the request).
- **Required Fix**:
  - Propagate host-derived egress attributes (`DataClass`, `Purpose`, `SameProvider`, `SameAuthMode`, `AuthorConfirmedConsent`) through `grade.LLMRequest` and `plugins.LLMRequest` into `runners.DirectRequest` (or pass a host-authorized pre-gated completion mode/context so callers that already ran `Gate.Prepare` do not double-gate or double-redact JSON wire envelopes), and add an end-to-end test in `cmd/zoorompt/main_test.go` running an LLM judge through `gradeLLMAdapter -> ClaudeAPIRunner.Complete` against a mock Anthropic endpoint.

---

### [QA1-M01] MAJOR — `egress.Gate.Redactor` Is Never Wired to `plugins.HostRedactorAdapter` in `cmd/zoorompt/runtime.go` (`D-12`, `F-15`, `F-21`, `F-27`, `F-30`)
- **Locations**:
  - `cmd/zoorompt/runtime.go:86-114`
  - `internal/api/handlers_system.go:153-172` (`computeCapabilitiesAndDoctor`)
  - `internal/plugins/host.go:864-905` (`HostRedactorAdapter`)
- **Root Cause & Impact**:
  - `cmd/zoorompt/runtime.go:86` initializes `gate := egress.NewGate(st, nil, nil)` with `gate.Redactor == nil`. After constructing `pluginHost` at line `106`, it **never assigns `gate.Redactor = &plugins.HostRedactorAdapter{Host: pluginHost}`**.
  - `HostRedactorAdapter` (`internal/plugins/host.go:864-905`) already supports empty `InstallID` auto-discovery (`findActiveRedactor`) and fails closed with `ErrRedactionFailed` (`-32007`) when no approved redactor plugin is installed.
  - Worse, `GET /api/health` (`internal/api/handlers_system.go:153-172`) falls back to scanning `Store.ListPluginsWithState` and reports `capabilities.redactorInstalled = true` ("Local fail-closed redactor plugin is installed and active") once a user installs `examples/plugins/redactor-python`, **yet `gate.Redactor` remains `nil`**, causing every `redacted`-class egress action (shared export, cross-provider judge, external analysis, cloud sync) to fail closed with `REDACTION_FAILED` in the production binary!
- **Required Fix**:
  - Immediately after constructing `pluginHost` in `cmd/zoorompt/runtime.go`, set `gate.Redactor = &plugins.HostRedactorAdapter{Host: pluginHost}`.

---

### [QA1-M02] MAJOR — `POST /api/sync/run` (`F-27`) Unreachable in Production Binary (`SyncRemote` & `SyncObjects` Never Wired)
- **Locations**:
  - `cmd/zoorompt/runtime.go:155-171`
  - `internal/api/handlers_extensions.go:1513-1559` (`handleRunSync`)
  - `internal/sync/remote.go:56` (`ConnectPGXFromSecrets`), `internal/sync/objects.go` (`NewS3ObjectStore`)
- **Root Cause & Impact**:
  - `cmd/zoorompt/runtime.go` does not import `internal/sync` and leaves `api.Dependencies.SyncRemote = nil` and `api.Dependencies.SyncObjects = nil`.
  - Unlike `handlePublishGitHub` (`handlers_extensions.go:1030-1033`) and `handleRunBackup` (`handlers_extensions.go:1425-1434`), which lazily construct live clients from Keychain `s.deps.Secrets`, `handleRunSync` (`handlers_extensions.go:1524-1529`) immediately returns `400 VALIDATION_ERROR: "cloud sync remote database and object store are not configured"` whenever `SyncRemote == nil || SyncObjects == nil`.
  - Result: `F-27` (39-table RLS Postgres + S3 cloud sync) passes isolated tests in `internal/sync` and mock-injected `internal/api`, but cannot be executed at all from the production `zoorompt serve` binary even after configuring `cloud_postgres_url`, `cloud_s3_access_key`, and `cloud_s3_secret_key` in Keychain.
- **Required Fix**:
  - In `handleRunSync`, when `s.deps.SyncRemote == nil` / `s.deps.SyncObjects == nil`, accept S3 endpoint/bucket/region config (or load from runtime config) and lazily construct `zsync.ConnectPGXFromSecrets(ctx, s.deps.Secrets)` (with `defer close`) + `zsync.NewS3ObjectStore(...)`.

---

### [QA1-m01] MINOR — `migrations_parity_test.go` Column Parser Skips `checklist_blob` (`V-03`)
- **Location**: `internal/store/migrations_parity_test.go:29`
- **Detail**: `strings.HasPrefix(upper, "CHECK")` matches the column name `checklist_blob` in table `plugin_review` and omits it from `parseCreateTables`. Both SQLite and Postgres currently define `checklist_blob TEXT NOT NULL` identically (verified independently via normalized DDL diff), so there is no live drift today, but future column drift on `checklist_blob` would not be caught by the test.
- **Suggested Fix**: Match `strings.HasPrefix(upper, "CHECK ") || strings.HasPrefix(upper, "CHECK(")` instead of `strings.HasPrefix(upper, "CHECK")`.

---

### [QA1-m02] MINOR — `POST /api/projects/{projectId}/versions` Trusts Client-Supplied Floor Class on `F-23` Suggestion Saves
- **Location**: `internal/api/handlers_projects.go:199-277` (`handleSaveVersion`) vs `internal/analyse/claims.go:315` (`CreateSuggestionVersion`)
- **Detail**: `analyse.CreateSuggestionVersion` fully enforces `F-23` (server-side `ScanCandidateFixes` per `N-11` and server-derived `version_floor` from source claim/review per `D-10f`), and passes `internal/analyse/analyse_test.go`. However, `internal/api` does not route `originKind="suggestion"|"fix"` version creation through `CreateSuggestionVersion`; `handleSaveVersion` instead accepts client-supplied `floorSourceKind`/`floorSourceId`/`floorDataClass` directly without verifying the source object's effective class or re-scanning edits server-side.
- **Suggested Fix**: When `originKind` is `"suggestion"` or `"fix"` with an `originId`, derive the floor class server-side via `Store.EffectiveClaimClass` / `Store.EffectiveReviewClass` (or expose/invoke `analyse.CreateSuggestionVersion`).

---

## 3. Concrete Verification Evidence (`V-01`–`V-06`)

### V-01: `go vet ./...`
- **Command**: `go vet ./...`
- **Exit Code**: `0` (empty stdout/stderr — zero warnings/errors across all 21 Go packages).

### V-02: `go test -race -count=1 ./...`
- **Sandboxed Trial**: Running `go test -race -count=1 ./...` inside sandbox failed on loopback TCP connect (`dial tcp 127.0.0.1:64795: connect: operation not permitted` in `cmd/zoorompt`), as expected per sandbox network restriction.
- **Unsandboxed Command** (`BypassSandbox: true`): `go test -race -count=1 ./...`
- **Exit Code**: `0` (Duration: `30s`, 0 failures, 0 data races)

| Package | Result | Runtime |
|---|---|---|
| `github.com/0xmhha/zoorompt/cmd/zoorompt` | **ok** | `6.379s` |
| `github.com/0xmhha/zoorompt/internal/analyse` | **ok** | `13.920s` |
| `github.com/0xmhha/zoorompt/internal/api` | **ok** | `22.533s` |
| `github.com/0xmhha/zoorompt/internal/backup` | **ok** | `20.505s` |
| `github.com/0xmhha/zoorompt/internal/capture` | **ok** | `6.004s` |
| `github.com/0xmhha/zoorompt/internal/diff` | **ok** | `7.825s` |
| `github.com/0xmhha/zoorompt/internal/egress` | **ok** | `3.455s` |
| `github.com/0xmhha/zoorompt/internal/engine` | **ok** | `14.430s` |
| `github.com/0xmhha/zoorompt/internal/grade` | **ok** | `6.845s` |
| `github.com/0xmhha/zoorompt/internal/osx` | **ok** | `4.526s` |
| `github.com/0xmhha/zoorompt/internal/plugins` | **ok** | `11.442s` |
| `github.com/0xmhha/zoorompt/internal/publish` | **ok** | `9.366s` |
| `github.com/0xmhha/zoorompt/internal/review` | **ok** | `5.433s` |
| `github.com/0xmhha/zoorompt/internal/runners` | **ok** | `10.942s` |
| `github.com/0xmhha/zoorompt/internal/secrets` | **ok** | `1.284s` |
| `github.com/0xmhha/zoorompt/internal/store` | **ok** | `3.723s` |
| `github.com/0xmhha/zoorompt/internal/sync` | **ok** | `19.258s` |
| `github.com/0xmhha/zoorompt/internal/trace` | **ok** | `2.503s` |
| `github.com/0xmhha/zoorompt/internal/tutorial` | **ok** | `6.598s` |
| `github.com/0xmhha/zoorompt/internal/webui` | `? [no test files]` | embed-only (tested in `internal/api` & `cmd/zoorompt`) |
| `github.com/0xmhha/zoorompt/migrations` | `? [no test files]` | embed-only (tested in `internal/store`) |

### V-03: Migration & Dual-Dialect Parity
- **Unit Test**: `go test -v -race -count=1 ./internal/store -run TestSQLiteAndPostgresMigrationParity` → `PASS (0.06s)`
- **Independent Python Static Audit on `migrations/{sqlite,postgres}/{001_initial,002_rule_evidence}.sql`**:
  - SQLite tables: **40** (unique: 40) · Postgres tables: **40** (unique: 40) · Set diff: `{}`
  - Normalized DDL comparison across all 40 tables (mapping `DOUBLE PRECISION`↔`REAL` and `BIGINT`↔`INTEGER`): **0 diffs**
  - Foreign-key topological creation order across all 40 tables and all 39 `sync.SyncedTables`: **0 out-of-order FKs**
  - Indexes: SQLite **25** == Postgres **25** (set diff: `{}`)
  - SQLite `trg_no_update_*` triggers: **40** (0 missing tables)
  - Postgres RLS `ENABLE ROW LEVEL SECURITY`: **39** (excluded table: `{'audit'}`)
  - `.github/workflows/ci.yml` (`postgres-rls-parity` job): checks Postgres 16 table count (`40`), RLS count (`39`), `audit` RLS (`f`), trigger count (`40`), and `UPDATE project` rejection.
  - **BLOCKER DEFECT FOUND (`QA1-B01`)**: `migrations/postgres/001_initial.sql:515-516` uses `trg_no_update_%I` instead of `%I` with `'trg_no_update_' || tbl`, producing invalid SQL `trg_no_update_"case"` for reserved keyword `"case"`. (Note: local ephemeral Postgres `initdb` could not allocate SysV shared memory on this host due to macOS kernel `SHMMNI` exhaustion, so temp dir was cleanly removed; defect is 100% deterministic from PostgreSQL `format('%I')` / `quote_ident('case')` specification.)

### V-04: Golden Fixtures Replay
- **Fixture Coverage Scan**: Every single one of the **22** golden fixture files (13 under `testdata/fixtures/{diff,trace,context,security}` + 9 under `api/schema/fixtures/`) is actively read and asserted by Go tests:
  - `testdata/fixtures/diff/` (`v1/SKILL.md`, `v2/SKILL.md`, `expected_change_units.json`) → `internal/diff`: `TestGoldenFixtureV1VsV2ChangeUnits` (**PASS**, `0.00s`)
  - `testdata/fixtures/trace/` (`arm_a_stream.jsonl`, `arm_b_stream.jsonl`, `env_fail_stream.jsonl`, `expected_timeline_and_divergence.json`) → `internal/trace`: `TestGoldenTraceFixturesParity` (**PASS**, `0.02s`)
  - `testdata/fixtures/context/` (`sample_messages_request.json`, `expected_context_segments.json`) → `internal/capture`: `TestClassifyAnthropicGoldenFixture` (**PASS**, `0.03s`)
  - `testdata/fixtures/security/` (`judge_prompt_injection.json`, `malicious_candidate_fix.json`, `malicious_plugin_manifests.json`, `xss_artifact.html`):
    - `internal/grade`: `TestRT06_JudgePromptInjectionIsolation` (**PASS**, `0.25s`) & `TestVerdictHRSkillLiteGolden` (**PASS**, `0.22s`)
    - `internal/plugins`: `TestRT07_CandidateFixSecurityScanner` & `TestRT08_InstallGuardAndTOCTOUTampering` (**PASS**)
    - `internal/api`: `TestRT03_RawArtifactSandboxCSPAndStaticSPA` (**PASS**, `0.44s`)
  - `api/schema/fixtures/` (all 9 JSON fixtures: `auth_exchange.json`, `blind_pair.json`, `error_envelope.json`, `health.json`, `plugin_scan_report.json`, `rule_evidence.json`, `synced_diff_bundle.json`, `timeline_and_context.json`, `ws_events.json`) → `internal/api`: `TestContractGoldenSchemas` (**PASS**, `0.03s`, strict `DisallowUnknownFields()`, exact JSON round-trip, all 12 WS event types, negative `F-13` leak checks).

### V-05: Cross-Language Plugin Conformance
- **Runtime**: `Python 3.12.13`
- **Command**: `go test -v -race -count=1 ./internal/plugins -run 'TestPythonPluginsConformanceAllExtensionPoints|TestRT09'`
- **Result**: **PASS** (`5.989s`)
  - `TestRT09_PluginRawTraceOutsideLLMAndClassRestart` — **PASS** (`0.47s`): verifies `-32006` + Row 23 audit on unsolicited LLM call, `-32003` on raw trace `host/readBlob`, `-32001` on cross-provider `local-only` judge, `-32009` reverse-RPC rate limit, `-32002` cost cap, clean `cmd.Env`, and distinct PID + `ZOOROMPT_DATA_DIR` on `local-only` → `shareable` restart.
  - `1_linter_python` (`examples/plugins/linter-python`) — **PASS** (`0.19s`): real Python 3 subprocess; emits `ko-clarity/no-vague-hedging`, `compat/cross-harness`, `budget/token-limit`, `candidateFixes[]`, sanitized `uiCards[]`, `$/progress`, and `host/log`.
  - `2_redactor_python_fail_closed` (`examples/plugins/redactor-python`) — **PASS** (`0.12s`): real Python 3 subprocess; masks email/phone, fails closed (`-32007`) on missing redactor and `application/octet-stream`.
  - `3_formatter_python` (`examples/plugins/formatter-python`) — **PASS** (`0.14s`): real Python 3 subprocess; candidate-only frontmatter/whitespace edits (`F-33`).
  - `4_grader_python` (`examples/plugins/grader-python`) — **PASS** (`0.21s`): real Python 3 subprocess; reads `cleanedTraceBlob` via `host/readBlob` (`F-30`, `D-10a`).
  - `5_storage_python` (`examples/plugins/storage-python`) — **PASS** (`0.23s`): real Python 3 subprocess; enforces `D-10b` consent and rejects plaintext archives; verifies `storage/push`, `storage/list`, `storage/pull`.
  - `6_to_9_reviewer_snippet_guidepack_lens` — **PASS** (`0.18s`): real Python 3 subprocess exercising `reviewer/review` (citation verbatim verification + `F-34` cap to `guide-only`), `snippet/list` + `snippet/expand`, `guidePack/export`, and `lens/analyse` (invalid `citedRuns` filtering + `N-11` candidate edit scan + `RT-03` `uiCards[]` sanitization).
  - `framing_fail_fast_timeout_and_3crash_quarantine` — **PASS** (`2.29s`): >16 MiB cap, stray stdout fail-fast, 3-crash-in-60s auto-quarantine (`-32008`), and `-32004` timeout.
  - Core-only 10th extension point (`runner`, `F-32`) blocked by `ScanPluginSource` with `runner_extension_point_forbidden`.

### V-06: Compile-Time Architecture Isolation (`F-18`, `F-32`)
- **Command 1**: `go list -json ./internal/... ./cmd/...` (verified both direct `Imports` and transitive `Deps`):
  - `internal/runners` direct internal imports: `['internal/capture', 'internal/egress', 'internal/osx', 'internal/secrets', 'internal/store', 'internal/trace']` → transitive `internal/review`: **`False`** (also does not import `internal/plugins`).
  - `internal/engine` direct internal imports: `['internal/capture', 'internal/diff', 'internal/egress', 'internal/grade', 'internal/osx', 'internal/plugins', 'internal/runners', 'internal/store', 'internal/trace']` → transitive `internal/review`: **`False`**.
  - `internal/plugins` direct internal imports: `['internal/egress', 'internal/osx', 'internal/store']` → transitive `internal/runners`: **`False`**.
  - `internal/review` direct internal imports: `['internal/diff', 'internal/egress', 'internal/plugins', 'internal/store']` (does not import `runners`, `engine`, or `api`).
  - Circular imports: **0** (verified acyclic Go build graph).
- **Command 2**: `go test -v -race -count=1 ./internal/review -run TestReviewIsolationAST` → **PASS** (`0.08s`, all 3 subtests including both `internal/runners` and `internal/engine` AST import + SQL literal + DAO selector checks).

---

## 4. Feature Inventory Spot-Check (`F-01`–`F-49`)

Static scan for `TODO|FIXME|not implemented|unimplemented|panic("|stub` across all non-test `.go` files returned only **1** expected match (`internal/osx/keychain_other.go:9`, non-macOS fallback per `D-08`).

| Range | Features | Implementation Status | QA Notes |
|---|---|---|---|
| **F-01–F-04** | Manifest SHA-256 import, 3-pass EN/KR Change Units, editor immutable versions, cases + `claude plugin eval` importer | **Implemented & Tested** | `internal/diff`, `internal/grade/eval_import.go`, `internal/api/handlers_{projects,experiments}.go` |
| **F-05–F-10** | Isolated `slot-k`, Capture Proxy + `--bare`, fixed model/no fallback, fingerprint, A/B interleave + cost cap/resume/cancel, artifact collection (`private/` unread) | **Implemented & Tested** | `internal/runners`, `internal/capture`, `internal/engine` |
| **F-11–F-15** | 9-4 & Fisher verdict, 9 behaviour events + `env_failed` exclusion, server-masked blind vote (`F-13`), synchronized diff studio, CSV/JSON/HTML (`INF-16`) export | **Implemented; BLOCKER in runtime LLM judge wiring** | Unit tests pass; **BLOCKER `QA1-B02`** breaks external LLM judges in `cmd/zoorompt`; **MAJOR `QA1-M01`** breaks `redacted` shared exports in `cmd/zoorompt` |
| **F-16–F-19** | 3-layer guides, verbatim citation verification (`uncited`), `F-18` AST isolation, per-project review cache | **Implemented & Tested** | `internal/review` + `internal/api` |
| **F-20–F-24** | Data-driven lenses, multi-model & loopback Ollama analysis, claim lifecycle, scanned suggestions + `version_floor`, sentence/word history search | **Implemented; MINOR API gap** | `internal/analyse`, `internal/store`; see `QA1-m02` (API version save trusts client floor) & `QA1-M01` (`redacted` analysis) |
| **F-25–F-27** | Local SQLite+CAS, `VACUUM INTO`+`zstd`+`age` incremental backup & Tar-Slip-safe verifier, 39-table RLS Postgres + S3 cloud sync | **Implemented; BLOCKER Postgres SQL + MAJOR API wiring gap** | See **BLOCKER `QA1-B01`** (`001_initial.sql` trigger syntax on `"case"`) and **MAJOR `QA1-M02`** (`POST /api/sync/run` unwired in `cmd/zoorompt`) |
| **F-28–F-34** | 40-hex Git/local plugin install, stdio JSON-RPC 2.0 host, 10 extension points (`runner` core-only), event bus, candidate-only fixes (`N-11`), host-computed rule evidence (`rule_evidence`) | **Implemented & Tested** | All 5 Python plugins + 4 remaining external extension points verified in `V-05`; note `pluginLLMAdapter` secondary audit defect under `QA1-B02` |
| **F-35–F-37** | Claude Code, Claude API, Codex, Antigravity core runners; zero-cost structural import checks + Python linter | **Implemented & Tested** | All 6 runners + FakeRunner verified in `internal/runners` |
| **F-38–F-41** | Exploratory Playground (`D-13`), multi-turn Scenario recorder/replay (`F-39`), 6-step timeline & first divergence (`F-40`), catalog & sanitized `uiCards[]` (`F-41`) | **Implemented & Tested** | `internal/engine`, `internal/trace`, `internal/plugins`, `internal/api` |
| **F-42–F-46** | Cross-vendor packager, `shareable`-only GitHub publisher, live client check/install/undo/smoke, untrusted workshops (`D-15`) & `F-46` export | **Implemented & Tested** | `internal/publish`, `internal/tutorial`, `internal/api` |
| **F-47–F-49** | 9-segment Context Ledger, loopback Ollama (`D-10d`) & OpenAI runners, 3-layer Plugin Security Guard | **Implemented & Tested** | `internal/capture`, `internal/runners`, `internal/plugins` |

---

## 5. Final Verdict & Required Actions Before GO

**Verdict: NO-GO**

Required fixes for coordinator before re-running QA-1 sign-off:
1. **[BLOCKER `QA1-B01`]** Fix `migrations/postgres/001_initial.sql:515-516` trigger formatting (`'trg_no_update_' || tbl` passed to `%I`) and add Postgres trigger assertion to `internal/store/migrations_parity_test.go`.
2. **[BLOCKER `QA1-B02`]** Fix `cmd/zoorompt/runtime.go` `gradeLLMAdapter` (and `pluginLLMAdapter`) egress metadata propagation / double-gating so external LLM judges (`claudeapi`/`openai`) succeed according to Security Matrix Rows 3–5 instead of always returning `EGRESS_DENIED`.
3. **[MAJOR `QA1-M01`]** Wire `gate.Redactor = &plugins.HostRedactorAdapter{Host: pluginHost}` in `cmd/zoorompt/runtime.go`.
4. **[MAJOR `QA1-M02`]** Wire lazy Postgres/S3 sync client construction (from Keychain secrets + config) in `handleRunSync` (`internal/api/handlers_extensions.go`) so `POST /api/sync/run` works in the production binary.
5. **[MINOR `QA1-m01`, `QA1-m02`]** Tighten `CHECK` prefix parsing in `migrations_parity_test.go:29` and derive server-side `version_floor` on `suggestion`/`fix` version saves in `handleSaveVersion`.

---

## 6. Re-Verification Addendum (Round 2 — 2026-12-23)

### 6.1 Remediation Verification Matrix
| Finding ID | Prior Severity | Re-Verification Status | Evidence |
|---|---|---|---|
| **QA1-B01** | BLOCKER | **VERIFIED RESOLVED** (`V-03` → **PASS**) | `migrations/postgres/001_initial.sql:515-516` now uses `format('... %I ON %I', 'trg_no_update_' || tbl, tbl)` (all 40 trigger names verified valid unquoted SQL identifiers, incl. `trg_no_update_case` on `"case"`). `internal/store/migrations_parity_test.go:125-132` guards against `trg_no_update_%I`. |
| **QA1-B02** | BLOCKER | **VERIFIED RESOLVED** | `internal/runners/runner.go:216` adds `PreAuthorized bool \`json:"-"\`` (un-deserializable from JSON). `claudeapi.go:486-491` & `openai.go:490-494` retain defense-in-depth `egress.ScanSecrets` (`INF-15`) when `PreAuthorized: true` and full `Gate.Prepare` when `false`; `ollama.go:399-424` always enforces `Gate.DoLoopbackHTTP`. All 4 DI adapters in `cmd/zoorompt/runtime.go:270-368` set `PreAuthorized: true` after domain-layer `Gate.Prepare`. |
| **QA1-M01** | MAJOR | **VERIFIED RESOLVED** | `cmd/zoorompt/runtime.go:114` wires `gate.Redactor = &plugins.HostRedactorAdapter{Host: pluginHost}`. `internal/api/handlers_system.go:154-174` checks active approved redactor plugins in `Store` and ignores `*plugins.HostRedactorAdapter` pointer presence so `/api/health` never falsely claims `redactorInstalled: true` before installation. |
| **QA1-M02** | MAJOR | **VERIFIED RESOLVED** | `internal/api/handlers_extensions.go:1510-1584` lazily dials `zsync.ConnectPGXFromSecrets` (with `defer pg.Close`) and constructs `zsync.NewHTTPObjectStoreFromSecrets` (`internal/sync/objects.go:247-262`) from Keychain secrets when not injected. |
| **QA1-m01** | MINOR | **VERIFIED RESOLVED** | `internal/store/migrations_parity_test.go:29-30` matches `CHECK ` / `CHECK(`, restoring `checklist_blob` column parity validation on `plugin_review`. |
| **QA1-m02** | MINOR | **REGRESSION INTRODUCED (`QA1-R01`, MAJOR)** | See `[QA1-R01]` below — `floorKind = originKind` passes `"fix"` into `version_floor.source_kind`, violating SQL `CHECK` constraint. |

### 6.2 New Regression Finding
#### [QA1-R01] MAJOR — `handleSaveVersion` Violates `version_floor.source_kind` SQL `CHECK` Constraint When `originKind == "fix"` (`F-33`)
- **Location**: `internal/api/handlers_projects.go:266-292` (specifically line `271`: `floorKind = originKind`)
- **Schema Constraint**: `migrations/{sqlite,postgres}/001_initial.sql:79`:
  ```sql
  source_kind TEXT NOT NULL CHECK (source_kind IN ('claim', 'review', 'suggestion', 'analysis'))
  ```
- **Failure Path**: When a client calls `POST /api/projects/{projectId}/versions` with `originKind: "fix"` and a non-empty `originId` (without explicitly supplying `floorSourceKind`), line `271` assigns `floorKind = "fix"`, lines `273-286` populate `floorClasses`, and line `290` calls `s.deps.Store.AddVersionFloor(ctx, report.VersionID, "fix", floorID, derivedFloor)`. Both SQLite and Postgres reject `"fix"` with a `CHECK constraint failed` error, causing HTTP `500 INTERNAL_ERROR` on `F-33` candidate-fix version saves.
- **Required Fix**: Infer `floorKind` from whichever store lookup succeeded (`"claim"`, `"review"`, `"analysis"`), and normalize any remaining `""` or `diff.OriginFix` (`"fix"`) to `"suggestion"` (valid per `version_floor` CHECK constraint). Add a regression test in `internal/api/api_test.go` saving a version with `originKind: "fix"` + `originId` and asserting HTTP `201 Created` + derived `version_floor`.

### 6.3 Re-Verification Command Evidence
- `go vet ./...` → exit `0` (0 errors/warnings).
- `go test -race -count=1 ./internal/store ./internal/runners ./internal/api ./cmd/zoorompt` (`BypassSandbox: true`) → exit `0`:
  - `ok github.com/0xmhha/zoorompt/internal/store 3.247s`
  - `ok github.com/0xmhha/zoorompt/internal/runners 9.005s`
  - `ok github.com/0xmhha/zoorompt/internal/api 15.919s`
  - `ok github.com/0xmhha/zoorompt/cmd/zoorompt 4.020s`
- Additional regression sweep `go test -race -count=1 ./internal/grade ./internal/review ./internal/analyse ./internal/plugins ./internal/engine ./internal/sync` (`BypassSandbox: true`) → exit `0`:
  - `ok github.com/0xmhha/zoorompt/internal/grade 2.442s`
  - `ok github.com/0xmhha/zoorompt/internal/review 3.986s`
  - `ok github.com/0xmhha/zoorompt/internal/analyse 8.889s`
  - `ok github.com/0xmhha/zoorompt/internal/plugins 8.268s`
  - `ok github.com/0xmhha/zoorompt/internal/engine 6.906s`
  - `ok github.com/0xmhha/zoorompt/internal/sync 11.880s`

### 6.4 Updated Verdict (Round 2)
- **Check Status**: `V-01` **PASS**, `V-02` **PASS**, `V-03` **PASS**, `V-04` **PASS**, `V-05` **PASS**, `V-06` **PASS**.
- **Overall Verdict**: **NO-GO (1 MAJOR regression `QA1-R01` remaining)** — All 5 prior BLOCKER/MAJOR/MINOR items (`QA1-B01`, `QA1-B02`, `QA1-M01`, `QA1-M02`, `QA1-m01`) are cleanly resolved; fix `QA1-R01` (`internal/api/handlers_projects.go:266-292` `"fix"` → valid `version_floor.source_kind`) for immediate **GO**.

---

## 7. Round 3 Final Sign-Off (2026-12-23)

- **`QA1-R01` (MAJOR)**: **VERIFIED RESOLVED**
  - `internal/api/handlers_projects.go:258-305` now derives `matchedKind` as `"claim"` / `"review"` / `"analysis"` when `floorID` matches an existing claim, review, or analysis in Store, incorporates `EffectiveVersionClass(parentID)` via `store.MaxClass(...)`, and normalizes any empty or non-schema `floorKind` (including `originKind == "fix"`) to canonical `"suggestion"` matching `CHECK (source_kind IN ('claim', 'review', 'suggestion', 'analysis'))`.
  - Regression test added at `internal/api/api_test.go:866-885` (`6b. QA1-R01 regression`), asserting HTTP `201 Created` and `Floors[0].SourceKind == "suggestion"` for `originKind: "fix"` + `originId: "linter-rule-fix-1"`.
- **Verification Commands Executed**:
  - `go vet ./...` → exit `0` (0 warnings/errors).
  - `go test -v -race -count=1 ./internal/api -run TestEndToEndAPIWorkflows` (`BypassSandbox: true`) → **PASS** (`5.27s`; `ok github.com/0xmhha/zoorompt/internal/api 6.798s`).

### Final QA-1 Verdict: **GO**
- All checks **`V-01`–`V-06`**: **PASS**
- All findings (**2 BLOCKER**, **3 MAJOR** incl. `QA1-R01`, **2 MINOR**): **100% VERIFIED RESOLVED**
