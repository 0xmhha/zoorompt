-- zoorompt SQLite migration 002: append-only rule_evidence table (F-34, Q-04, ADR-002).
-- Brings schema totals to 40 strictly append-only tables (39 cloud-synced + 1 machine-local audit).

CREATE TABLE IF NOT EXISTS rule_evidence (
    id                 TEXT PRIMARY KEY,
    plugin_id          TEXT NOT NULL,
    plugin_version_ref TEXT NOT NULL,
    rule_id            TEXT NOT NULL,
    experiment_id      TEXT NOT NULL REFERENCES experiment(id),
    claim_id           TEXT REFERENCES claim(id),
    supported_arm      TEXT NOT NULL CHECK (supported_arm IN ('A', 'B')),
    direction          TEXT NOT NULL CHECK (direction IN ('supports', 'contradicts', 'withdrawn')),
    created_at         TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_rule_evidence_plugin_rule ON rule_evidence(plugin_id, rule_id, id);

CREATE TRIGGER IF NOT EXISTS trg_no_update_rule_evidence
BEFORE UPDATE ON rule_evidence
BEGIN
    SELECT RAISE(ABORT, 'append-only table: UPDATE forbidden (N-04, D-18)');
END;
