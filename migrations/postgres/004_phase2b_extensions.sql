-- zoorompt Postgres migration 004: Phase 2B append-only extensions (placement_sweeps, academy_progress, contribution_receipts).
-- Parity twin of migrations/sqlite/004_phase2b_extensions.sql with RLS enabled and append-only owner policies
-- (43 total tables, 42 synced RLS tables excluding machine-local audit, 43 BEFORE UPDATE triggers).

CREATE TABLE IF NOT EXISTS placement_sweeps (
    id                TEXT PRIMARY KEY,
    project_id        TEXT NOT NULL REFERENCES project(id),
    base_version_id   TEXT NOT NULL REFERENCES prompt_version(id),
    file_path         TEXT NOT NULL,
    target_block_id   TEXT NOT NULL,
    target_role       TEXT NOT NULL,
    arms_json         TEXT NOT NULL,
    status            TEXT NOT NULL CHECK (status IN ('created', 'running', 'completed', 'cancelled', 'failed')),
    sensitivity_score DOUBLE PRECISION NOT NULL DEFAULT 0,
    litm_delta        DOUBLE PRECISION NOT NULL DEFAULT 0,
    recommended_pos   TEXT NOT NULL DEFAULT '',
    report_json       TEXT NOT NULL DEFAULT '{}',
    created_at        TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS academy_progress (
    id             TEXT PRIMARY KEY,
    provider_track TEXT NOT NULL CHECK (provider_track IN ('common', 'anthropic', 'openai', 'google')),
    module_id      TEXT NOT NULL,
    step_id        TEXT NOT NULL,
    event_kind     TEXT NOT NULL CHECK (event_kind IN ('started', 'checked_pass', 'checked_fail', 'completed')),
    run_id         TEXT REFERENCES run(id),
    score          DOUBLE PRECISION NOT NULL DEFAULT 0,
    evidence_hash  TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS contribution_receipts (
    id                   TEXT PRIMARY KEY,
    source_kind          TEXT NOT NULL CHECK (source_kind IN ('experiment', 'placement_sweep', 'feedback', 'rule_evidence')),
    source_id            TEXT NOT NULL,
    data_class           TEXT NOT NULL CHECK (data_class IN ('shareable', 'redacted')),
    redactor_version     TEXT NOT NULL DEFAULT '',
    payload_sha256       TEXT NOT NULL,
    consent_confirmed_at TEXT NOT NULL,
    destination          TEXT NOT NULL CHECK (destination IN ('contribution', 'attestation')),
    remote_receipt_id    TEXT NOT NULL DEFAULT '',
    summary_json         TEXT NOT NULL DEFAULT '{}',
    created_at           TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_placement_sweeps_project ON placement_sweeps(project_id, created_at);
CREATE INDEX IF NOT EXISTS idx_academy_progress_track ON academy_progress(provider_track, module_id, created_at);
CREATE INDEX IF NOT EXISTS idx_contribution_receipts_src ON contribution_receipts(source_kind, source_id);

ALTER TABLE placement_sweeps ENABLE ROW LEVEL SECURITY;
ALTER TABLE academy_progress ENABLE ROW LEVEL SECURITY;
ALTER TABLE contribution_receipts ENABLE ROW LEVEL SECURITY;

-- Append-only BEFORE UPDATE triggers and explicit owner SELECT/INSERT RLS policies (N-04, D-18, F-27).
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['placement_sweeps', 'academy_progress', 'contribution_receipts']
    LOOP
        EXECUTE format('DROP TRIGGER IF EXISTS %I ON %I', 'trg_no_update_' || tbl, tbl);
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION zoorompt_forbid_update()', 'trg_no_update_' || tbl, tbl);
        EXECUTE format('DROP POLICY IF EXISTS zoorompt_owner_select ON %I', tbl);
        EXECUTE format('CREATE POLICY zoorompt_owner_select ON %I FOR SELECT TO CURRENT_USER USING (true)', tbl);
        EXECUTE format('DROP POLICY IF EXISTS zoorompt_owner_insert ON %I', tbl);
        EXECUTE format('CREATE POLICY zoorompt_owner_insert ON %I FOR INSERT TO CURRENT_USER WITH CHECK (true)', tbl);
    END LOOP;
END $$;
