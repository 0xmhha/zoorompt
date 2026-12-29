-- zoorompt Postgres migration 006: Phase 3 append-only cryptographic execution attestation receipts (attestation_receipts).
-- Parity twin of migrations/sqlite/006_phase3_attestation.sql with RLS enabled and append-only owner policies
-- (45 total tables, 44 synced RLS tables excluding machine-local audit, 45 BEFORE UPDATE triggers).

CREATE TABLE IF NOT EXISTS attestation_receipts (
    id                         TEXT PRIMARY KEY,
    schema_version             TEXT NOT NULL DEFAULT 'execution_receipt_v1',
    source_kind                TEXT NOT NULL CHECK (source_kind IN ('experiment', 'challenge_attempt', 'placement_sweep')),
    source_id                  TEXT NOT NULL,
    data_class                 TEXT NOT NULL CHECK (data_class IN ('shareable', 'redacted')),
    runner_kind                TEXT NOT NULL CHECK (runner_kind IN ('deterministic_local', 'real_provider', 'loopback')),
    environment_hash           TEXT NOT NULL,
    salted_prompt_commitment   TEXT NOT NULL,
    context_merkle_root        TEXT NOT NULL,
    verdict_hash               TEXT NOT NULL,
    metric_commitment          TEXT NOT NULL,
    receipt_nonce              TEXT NOT NULL UNIQUE,
    timestamp_bucket           TEXT NOT NULL,
    leaf_hash                  TEXT NOT NULL,
    public_key_hex             TEXT NOT NULL,
    public_key_fingerprint     TEXT NOT NULL,
    signature_hex              TEXT NOT NULL,
    anchor_status              TEXT NOT NULL CHECK (anchor_status IN ('local_signed', 'merkle_batched', 'l2_anchored')),
    merkle_root                TEXT NOT NULL DEFAULT '',
    anchor_tx_hash             TEXT NOT NULL DEFAULT '',
    anchor_chain               TEXT NOT NULL DEFAULT '',
    receipt_json               TEXT NOT NULL,
    created_at                 TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_attestation_receipts_source ON attestation_receipts(source_kind, source_id, created_at);
CREATE INDEX IF NOT EXISTS idx_attestation_receipts_leaf   ON attestation_receipts(leaf_hash);

ALTER TABLE attestation_receipts ENABLE ROW LEVEL SECURITY;

-- Append-only BEFORE UPDATE trigger and explicit owner SELECT/INSERT RLS policies (N-04, D-18, F-27).
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['attestation_receipts']
    LOOP
        EXECUTE format('DROP TRIGGER IF EXISTS %I ON %I', 'trg_no_update_' || tbl, tbl);
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION zoorompt_forbid_update()', 'trg_no_update_' || tbl, tbl);
        EXECUTE format('DROP POLICY IF EXISTS zoorompt_owner_select ON %I', tbl);
        EXECUTE format('CREATE POLICY zoorompt_owner_select ON %I FOR SELECT TO CURRENT_USER USING (true)', tbl);
        EXECUTE format('DROP POLICY IF EXISTS zoorompt_owner_insert ON %I', tbl);
        EXECUTE format('CREATE POLICY zoorompt_owner_insert ON %I FOR INSERT TO CURRENT_USER WITH CHECK (true)', tbl);
    END LOOP;
END $$;
