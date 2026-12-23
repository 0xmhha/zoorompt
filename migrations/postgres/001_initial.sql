-- zoorompt Postgres schema v001 (39 strictly append-only tables, D-07, D-18, N-04)
-- Twin dialect: migrations/sqlite/001_initial.sql
-- Row Level Security (RLS) is enabled on all 38 synced tables; machine-local `audit` is excluded.

-- 1. Projects & D-10f membership tables
CREATE TABLE IF NOT EXISTS project (
    id          TEXT PRIMARY KEY,
    name        TEXT NOT NULL,
    data_class  TEXT NOT NULL CHECK (data_class IN ('shareable', 'redacted', 'local-only')),
    created_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS prompt_version (
    id            TEXT PRIMARY KEY,
    kind          TEXT NOT NULL CHECK (kind IN ('file', 'skill', 'plugin')),
    manifest_blob TEXT NOT NULL,
    created_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS project_prompt (
    project_id TEXT NOT NULL REFERENCES project(id),
    version_id TEXT NOT NULL REFERENCES prompt_version(id),
    added_at   TEXT NOT NULL,
    PRIMARY KEY (project_id, version_id)
);

CREATE TABLE IF NOT EXISTS scenario (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    turns_blob      TEXT NOT NULL,
    inputs_manifest TEXT NOT NULL,
    mock_tools_blob TEXT,
    created_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS project_scenario (
    project_id  TEXT NOT NULL REFERENCES project(id),
    scenario_id TEXT NOT NULL REFERENCES scenario(id),
    added_at    TEXT NOT NULL,
    PRIMARY KEY (project_id, scenario_id)
);

CREATE TABLE IF NOT EXISTS "case" (
    id              TEXT PRIMARY KEY,
    suite           TEXT NOT NULL DEFAULT '',
    message_blob    TEXT,
    scenario_id     TEXT REFERENCES scenario(id),
    inputs_manifest TEXT NOT NULL,
    graders_blob    TEXT NOT NULL,
    CHECK (
        (message_blob IS NOT NULL AND scenario_id IS NULL) OR
        (message_blob IS NULL AND scenario_id IS NOT NULL)
    )
);

CREATE TABLE IF NOT EXISTS project_case (
    project_id TEXT NOT NULL REFERENCES project(id),
    case_id    TEXT NOT NULL REFERENCES "case"(id),
    added_at   TEXT NOT NULL,
    PRIMARY KEY (project_id, case_id)
);

-- 2. Lineage, floor, changes, sentences
CREATE TABLE IF NOT EXISTS version_lineage (
    id                TEXT PRIMARY KEY,
    project_id        TEXT NOT NULL REFERENCES project(id),
    version_id        TEXT NOT NULL REFERENCES prompt_version(id),
    parent_version_id TEXT REFERENCES prompt_version(id),
    label             TEXT NOT NULL DEFAULT '',
    origin_kind       TEXT NOT NULL CHECK (origin_kind IN ('import', 'edit', 'suggestion', 'fix', 'tutorial')),
    origin_id         TEXT NOT NULL DEFAULT '',
    created_at        TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS version_floor (
    version_id  TEXT NOT NULL REFERENCES prompt_version(id),
    source_kind TEXT NOT NULL CHECK (source_kind IN ('claim', 'review', 'suggestion', 'analysis')),
    source_id   TEXT NOT NULL,
    data_class  TEXT NOT NULL CHECK (data_class IN ('shareable', 'redacted', 'local-only')),
    added_at    TEXT NOT NULL,
    PRIMARY KEY (version_id, source_kind, source_id)
);

CREATE TABLE IF NOT EXISTS change (
    id         TEXT PRIMARY KEY,
    a_version  TEXT NOT NULL REFERENCES prompt_version(id),
    b_version  TEXT NOT NULL REFERENCES prompt_version(id),
    created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS change_unit (
    change_id   TEXT NOT NULL REFERENCES change(id),
    seq         INTEGER NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('add', 'remove', 'modify', 'reorder', 'format')),
    scope       TEXT NOT NULL CHECK (scope IN ('word', 'sentence', 'structure')),
    file        TEXT NOT NULL,
    a_range     TEXT NOT NULL DEFAULT '',
    b_range     TEXT NOT NULL DEFAULT '',
    a_text_hash TEXT NOT NULL DEFAULT '',
    b_text_hash TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (change_id, seq)
);

CREATE TABLE IF NOT EXISTS sentence (
    text_hash TEXT PRIMARY KEY,
    text_blob TEXT NOT NULL,
    lang      TEXT NOT NULL
);

-- 3. Execution environment, experiments, runs, context ledger, trace, grading, verdicts, votes
CREATE TABLE IF NOT EXISTS environment (
    id              TEXT PRIMARY KEY,
    runner          TEXT NOT NULL,
    runner_version  TEXT NOT NULL,
    mode            TEXT NOT NULL CHECK (mode IN ('harness', 'controlled')),
    auth_mode       TEXT NOT NULL CHECK (auth_mode IN ('oauth', 'api_key', 'api_key_helper', 'local')),
    model           TEXT NOT NULL,
    effort          TEXT NOT NULL DEFAULT '',
    tools           TEXT NOT NULL DEFAULT '',
    settings_hash   TEXT NOT NULL DEFAULT '',
    allow_list_hash TEXT NOT NULL DEFAULT '',
    os              TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS experiment (
    id             TEXT PRIMARY KEY,
    project_id     TEXT NOT NULL REFERENCES project(id),
    change_id      TEXT NOT NULL REFERENCES change(id),
    environment_id TEXT NOT NULL REFERENCES environment(id),
    criteria_blob  TEXT NOT NULL,
    runs_per_case  INTEGER NOT NULL CHECK (runs_per_case > 0),
    cost_cap       DOUBLE PRECISION NOT NULL CHECK (cost_cap >= 0),
    created_at     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS experiment_event (
    id            TEXT PRIMARY KEY,
    experiment_id TEXT NOT NULL REFERENCES experiment(id),
    status        TEXT NOT NULL CHECK (status IN ('draft', 'ready', 'running', 'paused_cost_cap', 'completed', 'cancelled')),
    cost_cap      DOUBLE PRECISION CHECK (cost_cap IS NULL OR cost_cap >= 0),
    reason        TEXT NOT NULL DEFAULT '',
    at            TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS experiment_case (
    experiment_id TEXT NOT NULL REFERENCES experiment(id),
    case_id       TEXT NOT NULL REFERENCES "case"(id),
    is_target     INTEGER NOT NULL CHECK (is_target IN (0, 1)),
    PRIMARY KEY (experiment_id, case_id)
);

CREATE TABLE IF NOT EXISTS run (
    id                     TEXT PRIMARY KEY,
    run_kind               TEXT NOT NULL CHECK (run_kind IN ('experiment', 'exploratory', 'tutorial')),
    experiment_id          TEXT REFERENCES experiment(id),
    project_id             TEXT REFERENCES project(id),
    version_id             TEXT REFERENCES prompt_version(id),
    environment_id         TEXT REFERENCES environment(id),
    case_id                TEXT REFERENCES "case"(id),
    scenario_id            TEXT REFERENCES scenario(id),
    arm                    TEXT CHECK (arm IS NULL OR arm IN ('A', 'B')),
    repeat                 INTEGER NOT NULL DEFAULT 0,
    slot                   INTEGER NOT NULL DEFAULT 0,
    "order"                INTEGER NOT NULL DEFAULT 0,
    status                 TEXT NOT NULL CHECK (status IN ('passed', 'failed', 'env_failed', 'cancelled')),
    env_failure_reason     TEXT NOT NULL DEFAULT '',
    context_capture_status TEXT NOT NULL CHECK (context_capture_status IN ('full', 'partial', 'unknown')),
    system_prompt_hash     TEXT NOT NULL DEFAULT '',
    tools_hash             TEXT NOT NULL DEFAULT '',
    answered_models        TEXT NOT NULL DEFAULT '[]',
    cost_usd               DOUBLE PRECISION NOT NULL DEFAULT 0,
    cost_source            TEXT NOT NULL DEFAULT 'reported',
    tokens_in              INTEGER NOT NULL DEFAULT 0,
    tokens_out             INTEGER NOT NULL DEFAULT 0,
    duration_ms            BIGINT NOT NULL DEFAULT 0,
    started_at             TEXT NOT NULL,
    CHECK (
        (run_kind = 'experiment' AND experiment_id IS NOT NULL) OR
        (run_kind IN ('exploratory', 'tutorial') AND experiment_id IS NULL AND project_id IS NOT NULL AND version_id IS NOT NULL AND environment_id IS NOT NULL)
    )
);

CREATE TABLE IF NOT EXISTS run_artifact (
    run_id TEXT NOT NULL REFERENCES run(id),
    kind   TEXT NOT NULL CHECK (kind IN ('trace', 'cleaned_trace', 'reply', 'stderr', 'file', 'system_prompt', 'tools_schema', 'context_payload', 'loaded_list')),
    path   TEXT NOT NULL DEFAULT '',
    blob   TEXT NOT NULL,
    PRIMARY KEY (run_id, kind, path)
);

CREATE TABLE IF NOT EXISTS run_context_turn (
    run_id             TEXT NOT NULL REFERENCES run(id),
    turn_seq           INTEGER NOT NULL,
    system_prompt_hash TEXT NOT NULL DEFAULT '',
    tools_hash         TEXT NOT NULL DEFAULT '',
    messages_blob      TEXT NOT NULL,
    segments_json      TEXT NOT NULL,
    tokens_in          INTEGER NOT NULL DEFAULT 0,
    tokens_cached      INTEGER NOT NULL DEFAULT 0,
    tokens_out         INTEGER NOT NULL DEFAULT 0,
    recorded_at        TEXT NOT NULL,
    PRIMARY KEY (run_id, turn_seq)
);

CREATE TABLE IF NOT EXISTS trace_step (
    run_id      TEXT NOT NULL REFERENCES run(id),
    step_seq    INTEGER NOT NULL,
    turn_seq    INTEGER NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('context_loaded', 'llm_decision', 'skill_invoked', 'tool_action', 'observation', 'final_answer')),
    title       TEXT NOT NULL,
    summary     TEXT NOT NULL,
    detail_blob TEXT NOT NULL DEFAULT '',
    prompt_ref  TEXT NOT NULL DEFAULT '',
    duration_ms BIGINT NOT NULL DEFAULT 0,
    tokens      INTEGER NOT NULL DEFAULT 0,
    is_error    INTEGER NOT NULL DEFAULT 0 CHECK (is_error IN (0, 1)),
    PRIMARY KEY (run_id, step_seq)
);

CREATE TABLE IF NOT EXISTS grader_result (
    run_id       TEXT NOT NULL REFERENCES run(id),
    grader_id    TEXT NOT NULL,
    result       TEXT NOT NULL CHECK (result IN ('pass', 'fail', 'error')),
    reason       TEXT NOT NULL DEFAULT '',
    judge_model  TEXT NOT NULL DEFAULT '',
    judge_effort TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (run_id, grader_id)
);

CREATE TABLE IF NOT EXISTS behaviour_event (
    run_id      TEXT NOT NULL REFERENCES run(id),
    seq         INTEGER NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('tool_call', 'tool_result', 'command', 'file_read', 'file_write', 'permission_denied', 'install_attempt', 'network_attempt', 'skill_load')),
    subject     TEXT NOT NULL,
    detail_hash TEXT NOT NULL DEFAULT '',
    is_error    INTEGER NOT NULL DEFAULT 0 CHECK (is_error IN (0, 1)),
    PRIMARY KEY (run_id, seq)
);

CREATE TABLE IF NOT EXISTS verdict (
    experiment_id TEXT NOT NULL REFERENCES experiment(id),
    case_id       TEXT NOT NULL REFERENCES "case"(id),
    grader_id     TEXT NOT NULL DEFAULT '',
    k_a           INTEGER NOT NULL,
    n_a           INTEGER NOT NULL,
    k_b           INTEGER NOT NULL,
    n_b           INTEGER NOT NULL,
    env_failures  INTEGER NOT NULL DEFAULT 0,
    result        TEXT NOT NULL,
    fisher_p      DOUBLE PRECISION NOT NULL,
    PRIMARY KEY (experiment_id, case_id, grader_id)
);

CREATE TABLE IF NOT EXISTS vote (
    id            TEXT PRIMARY KEY,
    experiment_id TEXT NOT NULL REFERENCES experiment(id),
    case_id       TEXT NOT NULL REFERENCES "case"(id),
    pair          TEXT NOT NULL,
    shown_first   TEXT NOT NULL CHECK (shown_first IN ('A', 'B')),
    choice        TEXT NOT NULL CHECK (choice IN ('A', 'B', 'tie')),
    voter         TEXT NOT NULL DEFAULT 'author',
    at            TEXT NOT NULL
);

-- 4. Guides, reviews, lenses, analyses, claims
CREATE TABLE IF NOT EXISTS guide_entry (
    hash       TEXT PRIMARY KEY,
    layer      TEXT NOT NULL CHECK (layer = 'common' OR layer LIKE 'vendor/%' OR layer LIKE 'model/%'),
    source_url TEXT NOT NULL,
    fetched_at TEXT NOT NULL,
    quote      TEXT NOT NULL,
    text_blob  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS guide_set (
    id           TEXT PRIMARY KEY,
    target_model TEXT NOT NULL,
    entry_hashes TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS review (
    id           TEXT PRIMARY KEY,
    project_id   TEXT NOT NULL REFERENCES project(id),
    version_id   TEXT NOT NULL REFERENCES prompt_version(id),
    guide_set_id TEXT NOT NULL REFERENCES guide_set(id),
    model        TEXT NOT NULL,
    effort       TEXT NOT NULL DEFAULT '',
    lens_version TEXT NOT NULL DEFAULT '',
    output_blob  TEXT NOT NULL,
    cost_usd     DOUBLE PRECISION NOT NULL DEFAULT 0,
    created_at   TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS review_finding (
    review_id      TEXT NOT NULL REFERENCES review(id),
    seq            INTEGER NOT NULL,
    range          TEXT NOT NULL DEFAULT '',
    severity       TEXT NOT NULL CHECK (severity IN ('error', 'warning', 'info', 'hint')),
    entry_hash     TEXT NOT NULL,
    message        TEXT NOT NULL,
    fix_version_id TEXT REFERENCES prompt_version(id),
    PRIMARY KEY (review_id, seq)
);

CREATE TABLE IF NOT EXISTS lens (
    name            TEXT NOT NULL,
    version         TEXT NOT NULL,
    definition_blob TEXT NOT NULL,
    PRIMARY KEY (name, version)
);

CREATE TABLE IF NOT EXISTS analysis (
    id            TEXT PRIMARY KEY,
    experiment_id TEXT NOT NULL REFERENCES experiment(id),
    lens          TEXT NOT NULL,
    lens_version  TEXT NOT NULL,
    model         TEXT NOT NULL,
    effort        TEXT NOT NULL DEFAULT '',
    inputs_hash   TEXT NOT NULL,
    output_blob   TEXT NOT NULL,
    cost_usd      DOUBLE PRECISION NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL,
    FOREIGN KEY (lens, lens_version) REFERENCES lens(name, version)
);

CREATE TABLE IF NOT EXISTS claim (
    id          TEXT PRIMARY KEY,
    analysis_id TEXT NOT NULL REFERENCES analysis(id),
    text        TEXT NOT NULL,
    cited_runs  TEXT NOT NULL,
    created_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS claim_event (
    id                     TEXT PRIMARY KEY,
    claim_id               TEXT NOT NULL REFERENCES claim(id),
    status                 TEXT NOT NULL CHECK (status IN ('hypothesis', 'verified', 'refuted')),
    followup_experiment_id TEXT REFERENCES experiment(id),
    rule_blob              TEXT NOT NULL DEFAULT '',
    at                     TEXT NOT NULL
);

-- 5. Plugins, security reviews, releases, live smoke tests, tutorials, machine-local audit
CREATE TABLE IF NOT EXISTS plugin (
    install_id    TEXT PRIMARY KEY,
    plugin_id     TEXT NOT NULL,
    source        TEXT NOT NULL,
    commit_sha    TEXT NOT NULL,
    tree_sha256   TEXT NOT NULL,
    manifest_blob TEXT NOT NULL,
    installed_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS plugin_event (
    id                  TEXT PRIMARY KEY,
    install_id          TEXT NOT NULL REFERENCES plugin(install_id),
    plugin_id           TEXT NOT NULL,
    action              TEXT NOT NULL CHECK (action IN ('approved', 'upgraded', 'disabled', 'quarantined', 'reenabled', 'revoked')),
    granted_permissions TEXT NOT NULL DEFAULT '{}',
    trust_tier          TEXT NOT NULL CHECK (trust_tier IN ('core', 'verified', 'reviewed-local', 'unverified')),
    reason              TEXT NOT NULL DEFAULT '',
    at                  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS plugin_review (
    id               TEXT PRIMARY KEY,
    plugin_id        TEXT NOT NULL,
    commit_sha       TEXT NOT NULL,
    tree_sha256      TEXT NOT NULL,
    scan_report_blob TEXT NOT NULL,
    checklist_blob   TEXT NOT NULL,
    reviewer         TEXT NOT NULL DEFAULT 'author',
    verdict          TEXT NOT NULL CHECK (verdict IN ('pass', 'warn', 'block')),
    trust_tier       TEXT NOT NULL CHECK (trust_tier IN ('core', 'verified', 'reviewed-local', 'unverified')),
    signature        TEXT NOT NULL DEFAULT '',
    reviewed_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS release (
    id              TEXT PRIMARY KEY,
    project_id      TEXT NOT NULL REFERENCES project(id),
    version_id      TEXT NOT NULL REFERENCES prompt_version(id),
    target_format   TEXT NOT NULL CHECK (target_format IN ('claude-plugin', 'codex-skill', 'agy-plugin')),
    repo_url        TEXT NOT NULL DEFAULT '',
    git_ref         TEXT NOT NULL DEFAULT '',
    commit_sha      TEXT NOT NULL DEFAULT '',
    provenance_blob TEXT NOT NULL,
    published_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS deployment_smoke_test (
    id             TEXT PRIMARY KEY,
    release_id     TEXT NOT NULL REFERENCES release(id),
    client_name    TEXT NOT NULL,
    client_version TEXT NOT NULL,
    prior_state    TEXT NOT NULL,
    undo_command   TEXT NOT NULL,
    status         TEXT NOT NULL CHECK (status IN ('passed', 'failed')),
    log_blob       TEXT NOT NULL,
    tested_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS tutorial_progress (
    id          TEXT PRIMARY KEY,
    workshop_id TEXT NOT NULL,
    step_id     TEXT NOT NULL,
    version_id  TEXT NOT NULL REFERENCES prompt_version(id),
    run_id      TEXT NOT NULL REFERENCES run(id),
    status      TEXT NOT NULL CHECK (status IN ('in_progress', 'passed', 'failed')),
    recorded_at TEXT NOT NULL
);

-- Machine-local audit table (present for schema parity; excluded from cloud sync and RLS sync guard)
CREATE TABLE IF NOT EXISTS audit (
    id          TEXT PRIMARY KEY,
    seq         BIGINT NOT NULL UNIQUE,
    at          TEXT NOT NULL,
    actor       TEXT NOT NULL,
    action      TEXT NOT NULL,
    target      TEXT NOT NULL,
    destination TEXT NOT NULL,
    data_class  TEXT NOT NULL,
    outcome     TEXT NOT NULL
);

-- Indexes
CREATE INDEX IF NOT EXISTS idx_project_prompt_version ON project_prompt(version_id);
CREATE INDEX IF NOT EXISTS idx_project_case_case ON project_case(case_id);
CREATE INDEX IF NOT EXISTS idx_project_scenario_scenario ON project_scenario(scenario_id);
CREATE INDEX IF NOT EXISTS idx_version_lineage_project ON version_lineage(project_id, id);
CREATE INDEX IF NOT EXISTS idx_change_unit_a_hash ON change_unit(a_text_hash);
CREATE INDEX IF NOT EXISTS idx_change_unit_b_hash ON change_unit(b_text_hash);
CREATE INDEX IF NOT EXISTS idx_experiment_project ON experiment(project_id, id);
CREATE INDEX IF NOT EXISTS idx_experiment_change ON experiment(change_id);
CREATE INDEX IF NOT EXISTS idx_experiment_event_exp ON experiment_event(experiment_id, id);
CREATE INDEX IF NOT EXISTS idx_run_experiment ON run(experiment_id, "order");
CREATE INDEX IF NOT EXISTS idx_run_kind_project ON run(run_kind, project_id);
CREATE INDEX IF NOT EXISTS idx_vote_experiment ON vote(experiment_id, id);
CREATE INDEX IF NOT EXISTS idx_guide_entry_layer ON guide_entry(layer);
CREATE INDEX IF NOT EXISTS idx_review_cache ON review(project_id, version_id, guide_set_id, model, effort, lens_version);
CREATE INDEX IF NOT EXISTS idx_analysis_experiment ON analysis(experiment_id, id);
CREATE INDEX IF NOT EXISTS idx_claim_analysis ON claim(analysis_id, id);
CREATE INDEX IF NOT EXISTS idx_claim_event_claim ON claim_event(claim_id, id);
CREATE INDEX IF NOT EXISTS idx_plugin_id ON plugin(plugin_id, installed_at);
CREATE INDEX IF NOT EXISTS idx_plugin_event_install ON plugin_event(install_id, id);
CREATE INDEX IF NOT EXISTS idx_plugin_event_plugin ON plugin_event(plugin_id, id);
CREATE INDEX IF NOT EXISTS idx_plugin_review_plugin ON plugin_review(plugin_id, reviewed_at);
CREATE INDEX IF NOT EXISTS idx_release_project ON release(project_id, id);
CREATE INDEX IF NOT EXISTS idx_smoke_release ON deployment_smoke_test(release_id, id);
CREATE INDEX IF NOT EXISTS idx_tutorial_workshop ON tutorial_progress(workshop_id, step_id, id);

-- Enable Row Level Security (RLS) on all 38 synced tables (02-design.md §15; excludes machine-local audit)
ALTER TABLE project ENABLE ROW LEVEL SECURITY;
ALTER TABLE prompt_version ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_prompt ENABLE ROW LEVEL SECURITY;
ALTER TABLE scenario ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_scenario ENABLE ROW LEVEL SECURITY;
ALTER TABLE "case" ENABLE ROW LEVEL SECURITY;
ALTER TABLE project_case ENABLE ROW LEVEL SECURITY;
ALTER TABLE version_lineage ENABLE ROW LEVEL SECURITY;
ALTER TABLE version_floor ENABLE ROW LEVEL SECURITY;
ALTER TABLE change ENABLE ROW LEVEL SECURITY;
ALTER TABLE change_unit ENABLE ROW LEVEL SECURITY;
ALTER TABLE sentence ENABLE ROW LEVEL SECURITY;
ALTER TABLE environment ENABLE ROW LEVEL SECURITY;
ALTER TABLE experiment ENABLE ROW LEVEL SECURITY;
ALTER TABLE experiment_event ENABLE ROW LEVEL SECURITY;
ALTER TABLE experiment_case ENABLE ROW LEVEL SECURITY;
ALTER TABLE run ENABLE ROW LEVEL SECURITY;
ALTER TABLE run_artifact ENABLE ROW LEVEL SECURITY;
ALTER TABLE run_context_turn ENABLE ROW LEVEL SECURITY;
ALTER TABLE trace_step ENABLE ROW LEVEL SECURITY;
ALTER TABLE grader_result ENABLE ROW LEVEL SECURITY;
ALTER TABLE behaviour_event ENABLE ROW LEVEL SECURITY;
ALTER TABLE verdict ENABLE ROW LEVEL SECURITY;
ALTER TABLE vote ENABLE ROW LEVEL SECURITY;
ALTER TABLE guide_entry ENABLE ROW LEVEL SECURITY;
ALTER TABLE guide_set ENABLE ROW LEVEL SECURITY;
ALTER TABLE review ENABLE ROW LEVEL SECURITY;
ALTER TABLE review_finding ENABLE ROW LEVEL SECURITY;
ALTER TABLE lens ENABLE ROW LEVEL SECURITY;
ALTER TABLE analysis ENABLE ROW LEVEL SECURITY;
ALTER TABLE claim ENABLE ROW LEVEL SECURITY;
ALTER TABLE claim_event ENABLE ROW LEVEL SECURITY;
ALTER TABLE plugin ENABLE ROW LEVEL SECURITY;
ALTER TABLE plugin_event ENABLE ROW LEVEL SECURITY;
ALTER TABLE plugin_review ENABLE ROW LEVEL SECURITY;
ALTER TABLE release ENABLE ROW LEVEL SECURITY;
ALTER TABLE deployment_smoke_test ENABLE ROW LEVEL SECURITY;
ALTER TABLE tutorial_progress ENABLE ROW LEVEL SECURITY;

-- Append-only immutability enforcement in Postgres (N-04, D-18)
CREATE OR REPLACE FUNCTION zoorompt_forbid_update()
RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'append-only table: UPDATE forbidden (N-04, D-18)';
END;
$$ LANGUAGE plpgsql;

DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY[
        'project', 'prompt_version', 'project_prompt', 'scenario', 'project_scenario',
        'case', 'project_case', 'version_lineage', 'version_floor', 'change',
        'change_unit', 'sentence', 'environment', 'experiment', 'experiment_event',
        'experiment_case', 'run', 'run_artifact', 'run_context_turn', 'trace_step',
        'grader_result', 'behaviour_event', 'verdict', 'vote', 'guide_entry',
        'guide_set', 'review', 'review_finding', 'lens', 'analysis',
        'claim', 'claim_event', 'plugin', 'plugin_event', 'plugin_review',
        'release', 'deployment_smoke_test', 'tutorial_progress', 'audit'
    ]
    LOOP
        EXECUTE format('DROP TRIGGER IF EXISTS %I ON %I', 'trg_no_update_' || tbl, tbl);
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION zoorompt_forbid_update()', 'trg_no_update_' || tbl, tbl);
    END LOOP;
END $$;
