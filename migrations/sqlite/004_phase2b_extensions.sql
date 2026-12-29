-- zoorompt SQLite migration 004: Phase 2B append-only extensions (placement_sweeps, academy_progress, contribution_receipts).
-- Brings schema totals to 43 strictly append-only tables (42 cloud-synced + 1 machine-local audit).

CREATE TABLE IF NOT EXISTS placement_sweeps (
    id                TEXT PRIMARY KEY,
    project_id        TEXT NOT NULL REFERENCES project(id),
    base_version_id   TEXT NOT NULL REFERENCES prompt_version(id),
    file_path         TEXT NOT NULL,
    target_block_id   TEXT NOT NULL,
    target_role       TEXT NOT NULL,
    arms_json         TEXT NOT NULL,
    status            TEXT NOT NULL CHECK (status IN ('created', 'running', 'completed', 'cancelled', 'failed')),
    sensitivity_score REAL NOT NULL DEFAULT 0,
    litm_delta        REAL NOT NULL DEFAULT 0,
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
    score          REAL NOT NULL DEFAULT 0,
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

CREATE TRIGGER IF NOT EXISTS trg_no_update_placement_sweeps
BEFORE UPDATE ON placement_sweeps
BEGIN
    SELECT RAISE(ABORT, 'append-only table: UPDATE forbidden (N-04, D-18)');
END;

CREATE TRIGGER IF NOT EXISTS trg_no_update_academy_progress
BEFORE UPDATE ON academy_progress
BEGIN
    SELECT RAISE(ABORT, 'append-only table: UPDATE forbidden (N-04, D-18)');
END;

CREATE TRIGGER IF NOT EXISTS trg_no_update_contribution_receipts
BEFORE UPDATE ON contribution_receipts
BEGIN
    SELECT RAISE(ABORT, 'append-only table: UPDATE forbidden (N-04, D-18)');
END;
