# 02. Backend DB Schema, CAS Storage & Data Access Design (Schema-First)

> **Philosophy**: Design the data schema, integrity constraints, and hot query paths FIRST so every protocol, Go struct, and UI view derives strictly from one consistent relational + content-addressed foundation.
>
> **Storage Invariants**:
> - **Strictly Append-Only (`N-04`, `D-18`)**: ZERO `UPDATE` statements across all core tables. Every table has a database-enforced `BEFORE UPDATE` abort trigger in both SQLite and Postgres.
> - **Dual SQLite + Postgres Parity (`D-07`)**: Every table, column, PK, FK, CHECK constraint, index, and trigger exists identically in `migrations/sqlite/` and `migrations/postgres/`.
> - **Row-Level Security (`02-design.md` §15)**: Every synced table (all tables except machine-local `audit`) has `ENABLE ROW LEVEL SECURITY` in Postgres.
> - **Unidirectional Data-Class Lattice (`D-10f`)**: `shareable (1) < redacted (2) < local-only (3)` is NEVER stored redundantly on content tables (`prompt_version`, `case`, `scenario`); it is dynamically computed as `MAX(project memberships, version_floor, wrapped objects)`.

---

## 1. Schema Evolution & Table Count Contract

| Migration | Tables Added | Cumulative Tables | Postgres RLS Tables | Machine-Local Tables | Governing Ref |
|---|---:|---:|---:|---:|---|
| `001_initial.sql` *(implemented in Wave 0)* | 39 | 39 | 38 | 1 (`audit`) | `02-design.md` §11, `D-18` |
| `002_rule_evidence.sql` *(Wave 1A, ADR-002)* | 1 (`rule_evidence`) | **40** | **39** | 1 (`audit`) | `F-34`, `02-design.md` §17 `Q-04` |

---

## 2. Domain-Grouped Entity Relationship Model (40 Append-Only Tables)

```mermaid
erDiagram
    project ||--o{ project_prompt : has
    project ||--o{ project_case : has
    project ||--o{ project_scenario : has
    project ||--o{ version_lineage : scopes
    project ||--o{ experiment : owns
    project ||--o{ review : caches
    project ||--o{ release : ships

    prompt_version ||--o{ project_prompt : member
    prompt_version ||--o{ version_lineage : evolves
    prompt_version ||--o{ version_floor : floored_by
    prompt_version ||--o{ change : a_or_b

    change ||--o{ change_unit : decomposes
    sentence ||--o{ change_unit : referenced_by

    scenario ||--o{ project_scenario : member
    scenario ||--o{ case : wrapped_by
    case ||--o{ project_case : member

    experiment ||--o{ experiment_event : lifecycle
    experiment ||--o{ experiment_case : includes
    experiment ||--o{ run : executes
    experiment ||--o{ verdict : summarizes
    experiment ||--o{ vote : blind_votes
    experiment ||--o{ analysis : analysed_by

    environment ||--o{ experiment : pins
    environment ||--o{ run : fingerprints

    run ||--o{ run_artifact : stores
    run ||--o{ run_context_turn : ledger
    run ||--o{ trace_step : timeline
    run ||--o{ behaviour_event : behaviours
    run ||--o{ grader_result : grades

    guide_entry }o--o{ guide_set : composes
    guide_set ||--o{ review : checks
    review ||--o{ review_finding : reports

    lens ||--o{ analysis : runs
    analysis ||--o{ claim : asserts
    claim ||--o{ claim_event : transitions

    plugin ||--o{ plugin_event : lifecycle
    plugin_review ||--o{ plugin : audits
    rule_evidence }o--|| experiment : cites

    release ||--o{ deployment_smoke_test : verifies
    run ||--o{ tutorial_progress : grades
```

### 2.1 Complete Table Inventory by Functional Group

#### Group A — Tenancy, Data Class & Content Lineage (7 tables)
1. `project (id PK, name, data_class CHECK IN ('shareable','redacted','local-only'), created_at)`
2. `project_prompt (project_id, version_id) PK, added_at`
3. `project_case (project_id, case_id) PK, added_at`
4. `project_scenario (project_id, scenario_id) PK, added_at`
5. `prompt_version (id PK [manifest sha256], kind CHECK IN ('file','skill','plugin'), manifest_blob, created_at)`
6. `version_lineage (id PK [ULID], project_id FK, version_id FK, parent_version_id FK NULL, label, origin_kind CHECK IN ('import','edit','suggestion','fix','tutorial'), origin_id, created_at)`
7. `version_floor (version_id, source_kind, source_id) PK, data_class, added_at`

#### Group B — Diff & Sentence History Search (3 tables)
8. `change (id PK [sha256(a||b)], a_version FK, b_version FK, created_at)`
9. `change_unit (change_id, seq) PK, kind CHECK IN ('add','remove','modify','reorder','format'), scope CHECK IN ('word','sentence','structure'), file, a_range, b_range, a_text_hash, b_text_hash`
10. `sentence (text_hash PK, text_blob, lang)`

#### Group C — Test Inputs & Environment Fingerprint (3 tables)
11. `scenario (id PK [sha256], name, turns_blob, inputs_manifest, mock_tools_blob, created_at)`
12. `"case" (id PK [sha256], suite, message_blob, scenario_id FK, inputs_manifest, graders_blob)` — **XOR CHECK**: `(message_blob IS NOT NULL AND scenario_id IS NULL) OR (message_blob IS NULL AND scenario_id IS NOT NULL)`
13. `environment (id PK [fingerprint sha256], runner, runner_version, mode CHECK IN ('harness','controlled'), auth_mode CHECK IN ('oauth','api_key','api_key_helper','local'), model, effort, tools, settings_hash, allow_list_hash, os)`

#### Group D — Experiments, Runs, Context Ledger, Visual Timeline & Verdicts (11 tables)
14. `experiment (id PK [ULID], project_id FK, change_id FK, environment_id FK, criteria_blob, runs_per_case, cost_cap, created_at)`
15. `experiment_event (id PK [ULID], experiment_id FK, status CHECK IN ('draft','ready','running','paused_cost_cap','completed','cancelled'), cost_cap NULL, reason, at)` — **Effective cap (`LE-01`)**: `COALESCE(latest non-null event.cost_cap, experiment.cost_cap)`.
16. `experiment_case (experiment_id, case_id) PK, is_target`
17. `run (id PK [ULID], run_kind CHECK IN ('experiment','exploratory','tutorial'), experiment_id FK NULL, project_id FK NULL, version_id FK NULL, environment_id FK NULL, case_id FK NULL, scenario_id FK NULL, arm, repeat, slot, "order", status CHECK IN ('passed','failed','env_failed','cancelled'), env_failure_reason, context_capture_status CHECK IN ('full','partial','unknown'), system_prompt_hash, tools_hash, answered_models, cost_usd, cost_source, tokens_in, tokens_out, duration_ms, started_at)` — **Boundary CHECK (`D-13`)**: `(run_kind = 'experiment' AND experiment_id IS NOT NULL) OR (run_kind IN ('exploratory','tutorial') AND experiment_id IS NULL AND project_id IS NOT NULL AND version_id IS NOT NULL AND environment_id IS NOT NULL)`
18. `run_artifact (run_id, kind, path) PK, blob` — `kind IN ('trace','cleaned_trace','reply','stderr','file','system_prompt','tools_schema','context_payload','loaded_list')`
19. `run_context_turn (run_id, turn_seq) PK, system_prompt_hash, tools_hash, messages_blob, segments_json, tokens_in, tokens_cached, tokens_out, recorded_at`
20. `trace_step (run_id, step_seq) PK, turn_seq, kind CHECK IN ('context_loaded','llm_decision','skill_invoked','tool_action','observation','final_answer'), title, summary, detail_blob, prompt_ref, duration_ms, tokens, is_error`
21. `grader_result (run_id, grader_id) PK, result CHECK IN ('pass','fail','error'), reason, judge_model, judge_effort`
22. `behaviour_event (run_id, seq) PK, kind CHECK IN ('tool_call','tool_result','command','file_read','file_write','permission_denied','install_attempt','network_attempt','skill_load'), subject, detail_hash, is_error`
23. `verdict (experiment_id, case_id, grader_id) PK, k_a, n_a, k_b, n_b, env_failures, result, fisher_p` — `grader_id NOT NULL DEFAULT ''` (never `NULL`, `D-07`); appended once ONLY after terminal `experiment_event` (`LE-02`).
24. `vote (id PK [ULID], experiment_id FK, case_id FK, pair, shown_first, choice, voter, at)`

#### Group E — Layered Guides, Isolated Review, Lenses, Claims & Rule Evidence (9 tables)
25. `guide_entry (hash PK, layer, source_url, fetched_at, quote, text_blob)`
26. `guide_set (id PK, target_model, entry_hashes)`
27. `review (id PK [ULID], project_id FK, version_id FK, guide_set_id FK, model, effort, lens_version, output_blob, cost_usd, created_at)`
28. `review_finding (review_id, seq) PK, range, severity, entry_hash, message, fix_version_id`
29. `lens (name, version) PK, definition_blob`
30. `analysis (id PK [ULID], experiment_id FK, lens, lens_version, model, effort, inputs_hash, output_blob, cost_usd, created_at)`
31. `claim (id PK [ULID], analysis_id FK, text, cited_runs, created_at)`
32. `claim_event (id PK [ULID], claim_id FK, status CHECK IN ('hypothesis','verified','refuted'), followup_experiment_id FK NULL, rule_blob, at)`
33. `rule_evidence (id PK [ULID], plugin_id, plugin_version_ref, rule_id, experiment_id FK, claim_id FK NULL, supported_arm CHECK IN ('A','B'), direction CHECK IN ('supports','contradicts','withdrawn'), created_at)` — **Added in `002_rule_evidence.sql` (`F-34`, `Q-04`, ADR-002)** with `BEFORE UPDATE` trigger & Postgres RLS!

#### Group F — Plugins, Releases, Tutorials & Local Audit (7 tables)
34. `plugin (install_id PK [ULID], plugin_id, source, commit_sha, tree_sha256, manifest_blob, installed_at)` *(Note: `commit_sha` replaces reserved SQL keyword `commit` from `02-design.md` §11 for clean dual SQLite/Postgres DDL)*
35. `plugin_event (id PK [ULID], install_id FK, plugin_id, action CHECK IN ('approved','upgraded','disabled','quarantined','reenabled','revoked'), granted_permissions, trust_tier, reason, at)`
36. `plugin_review (id PK [ULID], plugin_id, commit_sha, tree_sha256, scan_report_blob, checklist_blob, reviewer, verdict CHECK IN ('pass','warn','block'), trust_tier, signature, reviewed_at)`
37. `release (id PK [ULID], project_id FK, version_id FK, target_format CHECK IN ('claude-plugin','codex-skill','agy-plugin'), repo_url, git_ref, commit_sha, provenance_blob, published_at)`
38. `deployment_smoke_test (id PK [ULID], release_id FK, client_name, client_version, prior_state, undo_command, status, log_blob, tested_at)`
39. `tutorial_progress (id PK [ULID], workshop_id, step_id, version_id FK, run_id FK, status CHECK IN ('in_progress','passed','failed'), recorded_at)`
40. `audit (id PK [ULID], seq UNIQUE, at, actor, action, target, destination, data_class, outcome)` — **Machine-local ONLY; excluded from cloud sync (`relrowsecurity = false`)**.

---

## 3. Indexing & Hot Query Access Pattern Design

Every high-frequency UI/API query is backed by a dedicated index (zero full-table scans on growing run/event logs):

| Hot Query Path | SQL Access Pattern | Supporting Index | Complexity |
|---|---|---|---|
| **Effective `data_class` (`D-10f`)** | `project_prompt JOIN project` UNION `version_floor` | `idx_project_prompt_version (version_id)` + `version_floor` PK prefix `(version_id, ...)` | $O(\log N)$ |
| **Latest Experiment State & Effective Cap (`LE-01`)** | `SELECT ... FROM experiment_event WHERE experiment_id=? ORDER BY id DESC LIMIT 1` (ULID monotonic!) + `WHERE cost_cap IS NOT NULL ORDER BY id DESC LIMIT 1` | `idx_experiment_event_exp (experiment_id, id DESC)` | $O(\log N)$ |
| **Project Version Lineage Tree (`F-01`, `F-03`)** | `SELECT * FROM version_lineage WHERE project_id=? ORDER BY id ASC` | `idx_version_lineage_project (project_id, id)` | $O(\log N + K)$ |
| **Sentence History Search (`F-24`)** | `SELECT ... FROM change_unit JOIN change ... JOIN experiment ... WHERE a_text_hash=? OR b_text_hash=?` | `idx_change_unit_a_hash (a_text_hash)` + `idx_change_unit_b_hash (b_text_hash)` + `idx_experiment_change (change_id)` | $O(\log N + M)$ |
| **Experiment Runs & Live Verdicts (`F-11`, `F-14`)** | `SELECT * FROM run WHERE experiment_id=? AND run_kind='experiment' ORDER BY "order" ASC` | `idx_run_experiment (experiment_id, "order")` | $O(\log N + R)$ |
| **Review Cache Lookup (`F-19`)** | `SELECT * FROM review WHERE project_id=? AND version_id=? AND guide_set_id=? AND model=? AND effort=? AND lens_version=? ORDER BY id DESC LIMIT 1` | `idx_review_cache (project_id, version_id, guide_set_id, model, effort, lens_version)` | $O(\log N)$ |
| **Latest Claim Status (`F-22`)** | `SELECT * FROM claim_event WHERE claim_id=? ORDER BY id DESC LIMIT 1` | `idx_claim_event_claim (claim_id, id DESC)` | $O(\log N)$ |
| **Active Plugin State (`F-49`)** | `SELECT * FROM plugin_event WHERE install_id=? ORDER BY id DESC LIMIT 1` | `idx_plugin_event_install (install_id, id DESC)` + `idx_plugin_id (plugin_id, installed_at)` | $O(\log N)$ |
| **Rule Evidence Derivation (`F-34`, `Q-04`)** | `SELECT * FROM rule_evidence WHERE plugin_id=? AND rule_id=? ORDER BY id ASC` | `idx_rule_evidence_plugin_rule (plugin_id, rule_id, id)` (`002_rule_evidence.sql`) | $O(\log N + E)$ |
| **Audit Trail Pagination (`N-01`)** | `SELECT * FROM audit WHERE seq > ? ORDER BY seq ASC LIMIT ?` | `UNIQUE(seq)` on `audit` | $O(\log N + L)$ |

> **ULID Time-Order Advantage**: Because every event table (`version_lineage`, `experiment_event`, `claim_event`, `plugin_event`, `rule_evidence`, `tutorial_progress`, `audit`) uses strictly monotonic ULIDs (`store.NewULID()`), `ORDER BY id DESC LIMIT 1` gives deterministic total ordering even when two events occur within the same millisecond!

---

## 4. CAS Blob Store & Transaction Boundary Design (`LE-03`, `F-25`)

1. **Content-Addressed Blobs (`blobs/<first2hex>/<64-hex-sha256>`)**:
   - Written atomically via `WriteFileAtomic0600` (temp file in target shard → `0600` → `fsync` → `rename`).
   - Duplicate content short-circuits via `os.Stat` (idempotent, zero overwrite).
   - Every `Get(hash)` validates 64-lowercase-hex format (blocking path traversal) AND recomputes `sha256(bytes) == hash` (detecting disk corruption or tampering immediately!).
2. **Streaming Crash-Safety vs Atomic SQL Commit (`LE-03`)**:
   - While a run executes, `internal/capture` and `internal/runners` write turn blobs (`system_prompt`, `tools_schema`, `messages_blob`, `trace`, `reply`, `writtenFiles`) to `blobs/` immediately.
   - At run termination (`passed | failed | env_failed | cancelled`), `Store.CommitRunAtomic(ctx, RunBundle)` opens ONE SQL transaction inserting `run` + all `run_artifact`, `run_context_turn`, `trace_step`, `behaviour_event`, and `grader_result` rows together.
   - Result: Strict `FOREIGN KEY (run_id)` integrity, ZERO SQL `UPDATE`s, ZERO half-committed runs!
3. **Verdict Computation (`LE-02`)**:
   - While an experiment is `running` or `paused_cost_cap`, live verdicts are computed dynamically in memory from committed `run` (`run_kind='experiment'`, `status != 'env_failed'`) + `grader_result` rows.
   - Only when a terminal `experiment_event` (`completed` or `cancelled`) is appended does the engine append immutable rows to `verdict` via `Store.AppendVerdict` (which guards status before `INSERT`).
4. **Effective Data-Class Computation (`D-10f` — Complete Coverage)**:
   - `EffectiveVersionClass(versionID)` = `max(project.data_class via project_prompt, version_floor.data_class)`.
   - `EffectiveScenarioClass(scenarioID)` = `max(project.data_class via project_scenario)`.
   - `EffectiveCaseClass(caseID)` = `max(project.data_class via project_case, EffectiveScenarioClass(case.scenario_id) if wrapped)`.
   - `EffectiveChangeClass(changeID)` = `max(EffectiveVersionClass(change.a_version), EffectiveVersionClass(change.b_version))`.
   - `EffectiveExperimentClass(expID)` = `max(project.data_class, EffectiveChangeClass(change_id), max(EffectiveCaseClass(all experiment_cases)))`.
   - `EffectiveRunClass(runID)` = if `experiment`, `EffectiveExperimentClass(run.experiment_id)`; else `max(project.data_class, EffectiveVersionClass(run.version_id), EffectiveCaseClass/EffectiveScenarioClass)`.
   - `EffectiveReviewClass(reviewID)` = `max(project.data_class, EffectiveVersionClass(review.version_id))`.
   - `EffectiveAnalysisClass(analysisID)` = `EffectiveExperimentClass(analysis.experiment_id)`.
   - `EffectiveClaimClass(claimID)` = `max(EffectiveAnalysisClass(claim.analysis_id), max(EffectiveExperimentClass(ev.followup_experiment_id) for all claim_events with non-null followup))`.
   - `EffectiveRuleEvidenceClass(evID)` = `max(EffectiveExperimentClass(ev.experiment_id), EffectiveClaimClass(ev.claim_id) if non-null)`.
   - `EffectiveReleaseClass(projectID, versionID, citedObjectIDs)` = `max(project.data_class, EffectiveVersionClass(versionID), max(EffectiveExperimentClass / EffectiveClaimClass / EffectiveCaseClass of every cited object))` — MUST equal `shareable` for `F-43` GitHub publish and `F-46` tutorial export!
   - **Elevation Gates**: `CheckVersionClassElevation`, `CheckCaseClassElevation`, and `CheckScenarioClassElevation` check cross-project elevation before linking shared content-addressed objects into a stricter project.
   - **Blob Hash Normalization**: `store.NormalizeBlobHash(raw)` strips an optional `"sha256:"` prefix (used on plugin JSON-RPC wires per `04-plugin-api.md`) while persisting strictly bare 64-lowercase-hex hashes in SQLite/Postgres and `BlobStore`.
