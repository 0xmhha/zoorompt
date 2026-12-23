# 00. Master Work Inventory & Zero-Omission Traceability Matrix

> **Purpose**: Single authoritative inventory of **every** product capability, security invariant, red-team defense, UI screen, infrastructure component, and verification gate across `zoorompt`. Used by the coordinator and all implementation/verification subagents to guarantee **zero omissions** and **conflict-free parallel execution**.
>
> **Upstream SSOT**: [`docs/specs/01-requirements.md`](../specs/01-requirements.md) · [`docs/specs/02-design.md`](../specs/02-design.md) · [`docs/specs/04-plugin-api.md`](../specs/04-plugin-api.md) · [`docs/specs/05-api-contract.md`](../specs/05-api-contract.md) · [`docs/specs/06-security-matrix-and-redteam.md`](../specs/06-security-matrix-and-redteam.md) · [`docs/specs/08-features-and-ux-spec.md`](../specs/08-features-and-ux-spec.md) · [`PRODUCT.md`](../../PRODUCT.md) · [`DESIGN.md`](../../DESIGN.md)

---

## 1. Execution Waves & Parallel Ownership Map

Every module in the repository is assigned to **exactly one** parallel wave with **zero file overlap** inside a wave:

| Wave | Status | Parallel Tracks (Strictly File- & Import-Disjoint Topological Sub-Waves) | Primary Deliverables |
|---|---|---|---|
| **Wave 0 / 0.5** | **Done (Baseline + Audit Patch)** | `go.mod` (all ADR-005 deps pre-pinned), `migrations/{sqlite,postgres}/{001,002}*.sql` (40 tables / 39 RLS / 40 triggers), `internal/osx` (`~/` expand, hex decode, `Setpgid`, `sandbox-exec`), `internal/secrets`, `internal/egress` (Row 23 fail-closed, Rows 14-16 encrypted check, 300s loopback timeout, `age`/PG secret scan), `.githooks/pre-commit`, `Makefile`, `.github/workflows/ci.yml` | Pure-Go `CGO_ENABLED=0` foundation, zero `go.mod` contention for downstream waves |
| **Wave 1.1** | **Ready** | **1A** `internal/store` (complete append-only DAO + `NormalizeBlobHash` + full `D-10f` derivations) · **1E** `api/schema/` (JSON Schema 2020-12 + shared Go/TS golden fixtures) | Frozen persistence API and frozen Go↔TS wire schema |
| **Wave 1.2** | **Ready after 1.1** | **1B** `internal/diff` · **1C** `internal/trace` · **1D** `internal/capture` · **3D** `web/` (outputs to `web/dist` only — zero collision with `internal/webui`) | 3-pass EN/KR Change Units + `F-37`, 6-step timeline + 9 events + divergence, hardened capture proxy + 9-segment ledger, full OKLCH React/Vite/CodeMirror 6/Zod SPA |
| **Wave 2.1** | **Ready after 1.2** | **2A** `internal/runners` · **2C** `internal/plugins` + `examples/plugins/` (consumer-owned `LLMCompleter`, zero `runners` import per `F-32`) · **2E-sync** `internal/sync` | 6 runners + FakeRunner, stdio JSON-RPC 2.0 host + 3-layer Guard + sample plugins (`linter`, `redactor`, `formatter`, `reviewer`, `snippet`, `guidePack`, `grader`, `lens`, `storage`), 39-table RLS Postgres/S3 sync |
| **Wave 2.2** | **Ready after 2.1** | **2B** `internal/grade` · **2D-rev** `internal/review` · **2E-bak** `internal/backup` | 5 grader kinds + anti-injection judge + 9-4/Fisher + `INF-05`, 3-layer guides + zero-tool isolated reviewer + citation/cache, `VACUUM INTO` + `zstd` + `age` Tar-Slip-safe backup |
| **Wave 2.3** | **Ready after 2.2** | **2D-ana** `internal/analyse` · **3A** `internal/engine` | Lenses + multi-model analysis + claims + scanned suggestions + `F-34` rule evidence, A/B interleaved scheduler + `slot-k` pool + cost cap/resume + Playground + Scenarios + `INF-04` panic stop |
| **Wave 3.1** | **Ready after 2.3** | **3B-pub** `internal/publish` · **3B-tut** `internal/tutorial` | Cross-vendor packager (`claude-plugin`/`codex-skill`/`agy-plugin`) + `shareable` GitHub PR/Tag + live client check/undo/smoke, untrusted 40-hex Git workshops + `F-46` export |
| **Wave 3.2** | **Ready after 3.1** | **3C** `internal/api` + `internal/webui` | Hardened `127.0.0.1` HTTP REST + WS (`#code`, `Bearer`-aware Fetch-Site, strict CSP + `sandbox; default-src 'none'`, blind vote, exports, `api/schema/` contract tests) |
| **Wave 4** | **Ready after 3.2** | **4A** `cmd/zoorompt` + copy `web/dist` → `internal/webui/dist` | Complete CLI (`serve`, `import`, `run`, `status`, `verdict`, `context`, `doctor`, `version`) + single `CGO_ENABLED=0` embedded binary |
| **Wave 5** | **Ready after 4** | **QA-1** Backend & Conformance · **QA-2** CISO Red-Team (`RT-01`–`RT-12`) & Invariants · **QA-3** Web Build, CSP, Schema Contract & Single-Binary Smoke | Independent QA verification reports in `docs/history/090..092` |

---

## 2. Complete Functional Work Inventory (`F-01`–`F-49`, Zero Omissions)

| Feature | Summary | Primary Module(s) | DB Tables | Protocol / API | Wave | Automated Verification |
|---|---|---|---|---|---|---|
| **F-01** | Content-addressed manifest SHA-256 import, lineage & label | `internal/diff`, `internal/store`, `internal/osx` | `prompt_version`, `project_prompt`, `version_lineage` | `POST /api/projects/{id}/versions/import` | W1 | `internal/diff/import_test.go` (exact bytes, 1-byte diff, `private/` exclusion) |
| **F-02** | 3-pass Change Unit parser (blocks, EN/KR sentences, <=3-word modify, reorder, format) | `internal/diff`, `internal/store` | `change`, `change_unit`, `sentence` | `POST /api/changes` | W1 | `internal/diff/changeunits_test.go` against `testdata/fixtures/diff/` |
| **F-03** | UI prompt/skill editor saving immutable child versions | `web/`, `internal/api`, `internal/diff` | `prompt_version`, `version_lineage` | `POST /api/projects/{id}/versions` | W3 | `web` reducer/editor test + API version creation test |
| **F-04** | Cases & graders definition + `claude plugin eval` folder importer | `internal/grade`, `internal/store` | `"case"`, `project_case` | `GET/POST /api/projects/{id}/cases` | W2 | `internal/grade/eval_import_test.go` |
| **F-05** | Fresh isolated session per run (`slot-k`, empty env, `system/init` allow-list) | `internal/runners`, `internal/engine`, `internal/trace` | `run`, `run_artifact`, `environment` | Runner `Prepare`/`Run` | W2–W3 | `internal/runners/isolation_test.go` |
| **F-06** | Dual harness modes (`harness` with Capture Proxy / `controlled` with `--bare`) | `internal/runners`, `internal/capture` | `environment`, `run`, `run_artifact` | Capture Proxy HTTP | W1–W2 | `internal/capture/proxy_test.go`, `internal/runners/claudecode_test.go` |
| **F-07** | Fixed model/effort, zero fallback, trace `answered_models` mismatch failure | `internal/runners`, `internal/trace`, `internal/engine` | `run` | `GET /api/runs/{id}` | W1–W3 | `internal/runners/model_verify_test.go` |
| **F-08** | Environment fingerprint (incl. `auth_mode`, CLI built-in baseline) | `internal/runners`, `internal/engine` | `environment`, `run` | `GET /api/environments` | W2–W3 | `internal/engine/fingerprint_test.go` |
| **F-09** | Formal A/B experiment lifecycle: criteria-first, `(i+r)%2` interleave, concurrency pool, cost estimate/cap pause/resume, process-group cancel | `internal/engine`, `internal/store` | `experiment`, `experiment_event`, `experiment_case`, `run` | `/api/experiments/*`, WS `experiment.status` | W3 | `internal/engine/experiment_test.go` |
| **F-10** | Full artifact collection per run (`private/` deleted unread) | `internal/runners`, `internal/osx`, `internal/store` | `run`, `run_artifact` | `GET /api/runs/{id}/artifacts` | W2 | `internal/runners/artifacts_test.go` |
| **F-11** | 9-4 verdict rule & two-sided Fisher exact test per case and per grader | `internal/grade`, `internal/store` | `verdict`, `grader_result` | `GET /api/experiments/{id}` | W2 | `internal/grade/verdict_test.go` (`hr-skill-lite` 0/3 vs 3/3) |
| **F-12** | 9 normalized behaviour events & `env_failed` denominator exclusion | `internal/trace`, `internal/grade` | `behaviour_event`, `run`, `verdict` | `GET /api/runs/{id}` | W1–W2 | `internal/trace/normalize_test.go` against `testdata/fixtures/trace/` |
| **F-13** | Server-masked blind pairwise vote (`shown_first`, zero arm leak) | `internal/api`, `internal/store`, `web/` | `vote` | `/api/experiments/{id}/blind-*` | W3 | `internal/api/blind_vote_test.go` (assert zero `arm`/`versionId` in response) |
| **F-14** | Results dashboard & synchronized `v1↔v2` prompt/output/context diff studio | `internal/diff`, `internal/api`, `web/` | `change`, `change_unit`, `run`, `run_context_turn`, `verdict` | `GET /api/diffs/synchronized` | W1, W3 | `internal/diff/syncdiff_test.go` + `web` Diff Studio tests |
| **F-15** | Experiment CSV & JSON export (plus `INF-16` static shareable HTML) with `D-12` redaction | `internal/api`, `internal/egress`, `web/` | `experiment`, `run`, `grader_result` | `GET /api/experiments/{id}/export` | W3 | `internal/api/export_test.go` |
| **F-16** | 3-layer guide library (`common`, `vendor/*`, `model/*`) & composition | `internal/review`, `internal/store` | `guide_entry`, `guide_set` | `GET/POST /api/guides`, `/guides/compose` | W2 | `internal/review/guides_test.go` |
| **F-17** | Guide-cited prompt review with strict span verification (`uncited` fallback) | `internal/review` | `review`, `review_finding` | `GET/POST /api/reviews` | W2 | `internal/review/review_test.go` |
| **F-18** | Review & runner complete session/table isolation | `internal/review`, `internal/runners` | `review` (inaccessible to `runners`) | Package boundary check | W2 | `internal/review/isolation_test.go` (AST import-graph test!) |
| **F-19** | Reviewer model/effort recording & per-project review cache | `internal/review`, `internal/store` | `review` | `POST /api/reviews` | W2 | `internal/review/review_test.go` (0 LLM calls on cache hit) |
| **F-20** | Data-driven versioned analysis `lens` registry | `internal/analyse`, `internal/store` | `lens` | `GET/POST /api/lenses` | W2 | `internal/analyse/analyse_test.go` |
| **F-21** | Multi-model side-by-side analysis (`local-only` strictly loopback Ollama) | `internal/analyse`, `internal/egress` | `analysis`, `claim` | `GET/POST /api/experiments/{id}/analyses` | W2 | `internal/analyse/analyse_test.go` |
| **F-22** | Claim lifecycle (`hypothesis → verified \| refuted`) linked via `claim_event` | `internal/analyse`, `internal/store` | `claim`, `claim_event` | `GET /api/projects/{id}/claims`, `POST /api/claims/{id}/link-experiment` | W2 | `internal/analyse/claims_test.go` |
| **F-23** | Security-scanned candidate suggestions saved as new `prompt_version` + `version_floor` | `internal/analyse`, `internal/plugins` (scanner), `internal/store` | `prompt_version`, `version_lineage`, `version_floor` | `POST /api/projects/{id}/versions` | W2 | `internal/analyse/suggestions_test.go` (`RT-07`) |
| **F-24** | Cross-experiment sentence, word, change-unit & model history search | `internal/store`, `internal/api`, `web/` | `sentence`, `change_unit`, `change`, `experiment`, `run` | `GET /api/search/history` | W1, W3 | `internal/store/search_test.go` |
| **F-25** | Local-first SQLite + SHA-256 CAS blob store | `internal/store` | All 40 tables + `blobs/` | Local store | W0–W1 | `internal/store/store_test.go` |
| **F-26** | Encrypted incremental backup (`VACUUM INTO`, `tar`, `zstd`, `age`) + Tar-Slip-safe restore verifier | `internal/backup`, `internal/osx`, `internal/egress` | Full snapshot + `audit` | `POST /api/backup/run`, `/verify` | W2 | `internal/backup/backup_test.go` (`RT-11`) |
| **F-27** | Postgres RLS-verified (39 synced tables) + S3 content-hash cloud sync | `internal/sync`, `internal/egress`, `internal/secrets` | 39 synced tables (excludes `audit`) | `POST /api/sync/run` | W2 | `internal/sync/sync_test.go` (`RT-12`) |
| **F-28** | Local folder / 40-hex commit-pinned Git plugin install + permission approval | `internal/plugins`, `internal/store` | `plugin`, `plugin_event`, `plugin_review` | `POST /api/plugins/scan`, `/install` | W2 | `internal/plugins/install_test.go` (`RT-08`) |
| **F-29** | Stdio JSON-RPC 2.0 (`Content-Length`) cross-language host & LSP diagnostics | `internal/plugins`, `examples/plugins/linter-python/` | `plugin`, `audit` | `POST /api/plugins/{installId}/invoke` | W2 | `internal/plugins/conformance_test.go` (Python 3 linter E2E) |
| **F-30** | 10 extension points (`linter`, `reviewer`, `formatter`, `snippet`, `guidePack`, `runner` core, `grader`, `lens`, `storage`, `redactor`) | `internal/plugins`, `examples/plugins/` | Per `04-plugin-api.md` §5 | JSON-RPC 2.0 methods | W2 | `internal/plugins/conformance_test.go` |
| **F-31** | Permission & data-class filtered event bus (7 events; `cleanedTraceBlob`-only `run.completed`) | `internal/plugins`, `internal/egress` | `audit` | JSON-RPC `event/*` notifications | W2 | `internal/plugins/events_test.go` (`RT-09`) |
| **F-32** | Runners compiled in core; zero mid-run plugin interference | `internal/runners`, `internal/plugins` | `run` | `EventSink` write-only | W2 | `internal/plugins/events_test.go` |
| **F-33** | Candidate-only formatter/linter/reviewer fixes with static security scan (`N-11`) | `internal/plugins`, `internal/api`, `web/` | `prompt_version`, `version_lineage` | `POST /api/projects/{id}/versions` | W2–W3 | `internal/plugins/fixscan_test.go` (`RT-07`) |
| **F-34** | Lint rule evidence links & host-computed levels (`guide-only`, `one-experiment`, `reproduced`) | `internal/store`, `internal/analyse`, `internal/api` | `rule_evidence` (`002_rule_evidence.sql`, ADR-002) | `GET/POST /api/rules/{ruleId}/evidence` | W1–W3 | `internal/analyse/rule_evidence_test.go` |
| **F-35** | Claude Code & Claude API core runners | `internal/runners` | `run`, `environment`, `run_context_turn` | `GET /api/runners` | W2 | `internal/runners/claudecode_test.go`, `claudeapi_test.go` |
| **F-36** | Codex & Antigravity runner implementations matching `Capabilities` | `internal/runners` | `run`, `environment` | `GET /api/runners` | W2 | `internal/runners/codex_test.go`, `antigravity_test.go` |
| **F-37** | Phase 1 zero-cost structural import checks (`SKILL.md`, refs, `private/`) + Phase 3 token/compat linter | `internal/diff`, `examples/plugins/linter-python/` | `prompt_version` | Import + `linter/check` | W1–W2 | `internal/diff/validate_test.go`, `examples/plugins/linter-python/` |
| **F-38** | Isolated exploratory Playground quick-run (`run_kind=exploratory`, excluded from verdicts) | `internal/engine`, `internal/api`, `web/` | `run`, `run_context_turn`, `trace_step` | `POST /api/playground/runs` | W3 | `internal/engine/playground_test.go` |
| **F-39** | Multi-turn scenario recorder & replay (mocked API/`controlled` flag separation + CLI stream-json) | `internal/engine`, `internal/store`, `internal/runners`, `web/` | `scenario`, `project_scenario`, `"case"` | `GET/POST /api/projects/{id}/scenarios` | W2–W3 | `internal/engine/scenario_test.go` |
| **F-40** | Beginner-friendly 6-step visual decision timeline & Arm A/B first-divergence debugger | `internal/trace`, `internal/api`, `web/` | `trace_step`, `behaviour_event`, `change_unit` | `GET /api/runs/{id}/timeline`, `/divergence/{other}` | W1, W3 | `internal/trace/normalize_test.go` + `web` Timeline tests |
| **F-41** | Commit-pinned plugin catalog & CSP-enforced script-free declarative `uiCards[]` | `internal/plugins`, `internal/api`, `web/` | `plugin` | `GET /api/plugins/catalog` | W2–W3 | `internal/plugins/uicards_test.go` (`RT-03`) |
| **F-42** | Cross-vendor release packager (Claude Code, Codex, Antigravity) | `internal/publish` | `release` | `POST /api/publish/package` | W3 | `internal/publish/package_test.go` |
| **F-43** | `shareable`-only GitHub PR/Tag/Release publisher with `shareable`-only provenance | `internal/publish`, `internal/egress`, `internal/secrets` | `release`, `audit` | `POST /api/publish/github` | W3 | `internal/publish/github_test.go` (`RT-12`) |
| **F-44** | Live agent client read-only check & opt-in install + prior state/undo + smoke test | `internal/publish`, `internal/store` | `deployment_smoke_test`, `release` | `GET/POST /api/publish/live-client` | W3 | `internal/publish/liveclient_test.go` |
| **F-45** | Declarative Git/local model-specific interactive workshops & isolated grading (`run_kind=tutorial`) | `internal/tutorial`, `internal/grade`, `internal/api`, `web/` | `tutorial_progress`, `run` | `/api/tutorials/*` | W3 | `internal/tutorial/tutorial_test.go` |
| **F-46** | Export verified `shareable` A/B experiment + claim as reusable tutorial step | `internal/tutorial`, `internal/egress` | `experiment`, `claim` | `POST /api/tutorials/export-step` | W3 | `internal/tutorial/export_test.go` |
| **F-47** | Per-turn LLM Session Context Inventory & Ledger (9 segments, token/cache, zero auth headers) | `internal/capture`, `internal/runners`, `internal/api`, `web/` | `run_context_turn`, `run_artifact` | `GET /api/runs/{id}/context`, WS `run.context_turn` | W1–W3 | `internal/capture/segments_test.go` against `testdata/fixtures/context/` |
| **F-48** | Local Loopback Ollama (`D-10d`) + OpenAI/ChatGPT API (`controlled`) runners | `internal/runners`, `internal/egress` | `run`, `environment`, `run_context_turn` | `GET /api/runners` | W2 | `internal/runners/ollama_test.go`, `openai_test.go` (`RT-10`) |
| **F-49** | 3-layer Plugin Security Guard (Install Guard scanner, Trust Tiers/`plugin_review`/revocation, pre-spawn `tree_sha256` `-32008` + `rlimit`/`-32009`) | `internal/plugins`, `internal/osx`, `internal/store`, `web/` | `plugin`, `plugin_event`, `plugin_review`, `audit` | `/api/plugins/scan`, `/install`, `/disable`, `/reenable`, `/revoke` | W2–W3 | `internal/plugins/guard_test.go` (`RT-08`, `RT-09`) |

---

## 3. Non-Functional, Red-Team & Inferred Primitive Coverage

- **NFRs (`N-01`–`N-12`)**: Every single NFR is mapped to compile-time/runtime enforcement and automated QA verification in [`06-lld-frontend-and-verification.md`](06-lld-frontend-and-verification.md) §3.
- **Red-Team Scenarios (`RT-01`–`RT-12`)**: Every scenario from `docs/specs/06-security-matrix-and-redteam.md` §2 has a dedicated automated Go or Web test verified independently by QA-2 in Wave 5.
- **Approved Additive Primitives (ADR-002)**:
  - `INF-04`: `osx.CleanupOrphanSlots` + `engine.EmergencyStopAll()` (`⌘.` global kill switch).
  - `INF-12`: `zoorompt doctor` CLI + `/api/health` readiness diagnostics.
  - `INF-15`: `egress.ScanSecrets` pre-flight credential leak detector.
  - `INF-05`: `grade.RequiredRepeatsForPower` pre-run Fisher power calculator.
  - `INF-10`: Frontend Change Unit noise filter chips (`Substantive`, `Word/Sentence`, `Structure`, `Hide Format`).
  - `INF-13`: Keyboard-first `⌘K` Command Palette + `⌘\` Collapsible Rail + `⌘1`–`⌘6`/`⌘,` navigation.
  - `INF-14`: Graceful offline/keyless degradation mode driven by `/api/health` + `/api/secrets/status`.
  - `INF-16`: Self-contained script-free `shareable` static HTML report export alongside CSV/JSON (`F-15`).
