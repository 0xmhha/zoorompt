-- zoorompt Postgres migration 005: Phase 2C append-only arena & challenge attempts (challenge_attempts).
-- Parity twin of migrations/sqlite/005_phase2c_arena_and_recs.sql with RLS enabled and append-only owner policies
-- (44 total tables, 43 synced RLS tables excluding machine-local audit, 44 BEFORE UPDATE triggers).

CREATE TABLE IF NOT EXISTS challenge_attempts (
    id                 TEXT PRIMARY KEY,
    challenge_id       TEXT NOT NULL,
    tier               TEXT NOT NULL CHECK (tier IN ('bronze', 'silver', 'gold', 'platinum', 'master')),
    version_id         TEXT REFERENCES prompt_version(id),
    experiment_id      TEXT REFERENCES experiment(id),
    runner_kind        TEXT NOT NULL CHECK (runner_kind IN ('deterministic_local', 'real_provider', 'loopback', 'fake_runner')),
    environment_id     TEXT NOT NULL DEFAULT 'local:deterministic',
    passed             INTEGER NOT NULL CHECK (passed IN (0, 1)),
    score              DOUBLE PRECISION NOT NULL,
    accuracy_score     DOUBLE PRECISION NOT NULL DEFAULT 0,
    consistency_score  DOUBLE PRECISION NOT NULL DEFAULT 0,
    economy_score      DOUBLE PRECISION NOT NULL DEFAULT 0,
    token_count        INTEGER NOT NULL DEFAULT 0,
    ci_low             DOUBLE PRECISION NOT NULL DEFAULT 0,
    ci_high            DOUBLE PRECISION NOT NULL DEFAULT 0,
    receipt_hash       TEXT NOT NULL,
    details_json       TEXT NOT NULL DEFAULT '{}',
    created_at         TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_challenge_attempts_challenge ON challenge_attempts(challenge_id, created_at);
CREATE INDEX IF NOT EXISTS idx_challenge_attempts_tier      ON challenge_attempts(tier, passed, score);

ALTER TABLE challenge_attempts ENABLE ROW LEVEL SECURITY;

-- Append-only BEFORE UPDATE trigger and explicit owner SELECT/INSERT RLS policies (N-04, D-18, F-27).
DO $$
DECLARE
    tbl TEXT;
BEGIN
    FOREACH tbl IN ARRAY ARRAY['challenge_attempts']
    LOOP
        EXECUTE format('DROP TRIGGER IF EXISTS %I ON %I', 'trg_no_update_' || tbl, tbl);
        EXECUTE format('CREATE TRIGGER %I BEFORE UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION zoorompt_forbid_update()', 'trg_no_update_' || tbl, tbl);
        EXECUTE format('DROP POLICY IF EXISTS zoorompt_owner_select ON %I', tbl);
        EXECUTE format('CREATE POLICY zoorompt_owner_select ON %I FOR SELECT TO CURRENT_USER USING (true)', tbl);
        EXECUTE format('DROP POLICY IF EXISTS zoorompt_owner_insert ON %I', tbl);
        EXECUTE format('CREATE POLICY zoorompt_owner_insert ON %I FOR INSERT TO CURRENT_USER WITH CHECK (true)', tbl);
    END LOOP;
END $$;
