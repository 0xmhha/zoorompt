# 004. Design Reconciliation & Wave 0.5 Patch Record

- **Actor**: Coordinator (Main Architect Agent)
- **Date**: 2026-12-22
- **Inputs**:
  - [`002-audit-schema-protocol.md`](002-audit-schema-protocol.md) (3 BLOCKER, 11 MAJOR, 8 MINOR)
  - [`003-audit-features-security-lld.md`](003-audit-features-security-lld.md) (8 BLOCKER, 7 MAJOR, 5 MINOR)
- **All Blockers & Major Findings Reconciled (Gate Flipped to GO)**:
  1. **Schema & CI (`002: B-01, B-02, M-01, M-03, M-04, M-05, M-06`, `003: B-02, B-05`)**:
     - Fixed `guide_entry.layer` CHECK in both `migrations/{sqlite,postgres}/001_initial.sql` to `(layer = 'common' OR layer LIKE 'vendor/%' OR layer LIKE 'model/%')`.
     - Added all 16 missing hot indexes and corrected `idx_version_lineage_project (project_id, id)` & `idx_run_experiment (experiment_id, "order")` in both SQLite and Postgres `001_initial.sql`.
     - Added dual `migrations/{sqlite,postgres}/002_rule_evidence.sql` with `trg_no_update_rule_evidence` & Postgres RLS (40 tables / 39 RLS / 40 triggers).
     - Fixed `.github/workflows/ci.yml` to loop `migrations/postgres/*.sql`, match `trg_no_update_%`, and assert `40/39/40`.
     - Aligned `environment.auth_mode` (`oauth|api_key|api_key_helper|local`) and `release.target_format` (`claude-plugin|codex-skill|agy-plugin`) across DB and LLD.
     - Pre-pinned all 5 pure-Go `ADR-005` dependencies in `go.mod` (`yaml.v3`, `age`, `klauspost/compress`, `coder/websocket`, `jackc/pgx/v5`) so zero parallel subagents contend on `go.mod`/`go.sum`.
  2. **Egress & OS Security Fixes (`002: B-03`, `003: B-04, B-07, M-04, m-04`)**:
     - `internal/egress/policy.go`: Row 23 (`DestPlugin` + `PurposePluginLLM`) now ALWAYS denies fail-closed so active-request `host/requestLlmCall` MUST dispatch via host-derived `(DestModelProvider|DestLoopbackModel, PurposeJudge|PurposeReview|PurposeAnalyse)` (Rows 3–11); Rows 14–16 now enforce `IsEncryptedArchive == true` (`D-10b`); fixed double audit row in `DoLoopbackHTTP`.
     - `internal/egress/loopback.go`: increased default timeout to 5 minutes (`300s`) for local Ollama inference (`D-16`).
     - `internal/egress/secretscan.go`: added `age_secret_key` and `postgres_credential_uri`.
     - `internal/osx`: expanded leading `~/` in `IsRemoteOrSyncedPath` (fixes `RT-08` Case 4!), implemented hex decoding in `DarwinKeychain.Get`, and added `ConfigureProcessGroup`/`KillProcessGroup` (`INF-04`) + `BuildPluginSandboxCommand` (`R-03`).
  3. **DAG-Topological Sub-Waves & Interface Decoupling (`003: B-01, B-03, B-06, B-08, M-01..M-07`)**:
     - Re-sliced waves into strictly topological, file- and import-disjoint sub-waves (`1.1 -> 1.2 -> 2.1 -> 2.2 -> 2.3 -> 3.1 -> 3.2 -> 4 -> 5`).
     - Decoupled `plugins`, `grade`, `review`, and `analyse` from `internal/runners` via consumer-owned `LLMCompleter` interfaces (`F-32` & `F-18` preserved at compile time).
     - Hardened raw artifact CSP to `sandbox; default-src 'none'` (`RT-03`), fixed middleware order for CLI Bearer vs browser `Sec-Fetch-Site`, unified WS envelope `{type, seq, at, payload}`, moved rule evidence route to `/api/rule-evidence?pluginId=...&ruleId=...`, strengthened Install Guard (`runtimeCheck`, `filepath.Base`, inline eval, symlink-free `tree_sha256`), and added complete 4-zone Web UI chrome (`SecondaryExplorer`, `RightInspector`, `BottomTelemetryStrip`) and all 9 external plugin extension point conformance targets.
- **Status**: Design FROZEN. Ready for Wave 1.1 parallel launch (`1A internal/store` + `1E api/schema/`).
