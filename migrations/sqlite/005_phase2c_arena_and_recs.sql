-- zoorompt SQLite migration 005: Phase 2C append-only arena & challenge attempts (challenge_attempts).
-- Brings schema totals to 44 strictly append-only tables (43 cloud-synced + 1 machine-local audit).

CREATE TABLE IF NOT EXISTS challenge_attempts (
    id                 TEXT PRIMARY KEY,
    challenge_id       TEXT NOT NULL,
    tier               TEXT NOT NULL CHECK (tier IN ('bronze', 'silver', 'gold', 'platinum', 'master')),
    version_id         TEXT REFERENCES prompt_version(id),
    experiment_id      TEXT REFERENCES experiment(id),
    runner_kind        TEXT NOT NULL CHECK (runner_kind IN ('deterministic_local', 'real_provider', 'loopback', 'fake_runner')),
    environment_id     TEXT NOT NULL DEFAULT 'local:deterministic',
    passed             INTEGER NOT NULL CHECK (passed IN (0, 1)),
    score              REAL NOT NULL,
    accuracy_score     REAL NOT NULL DEFAULT 0,
    consistency_score  REAL NOT NULL DEFAULT 0,
    economy_score      REAL NOT NULL DEFAULT 0,
    token_count        INTEGER NOT NULL DEFAULT 0,
    ci_low             REAL NOT NULL DEFAULT 0,
    ci_high            REAL NOT NULL DEFAULT 0,
    receipt_hash       TEXT NOT NULL,
    details_json       TEXT NOT NULL DEFAULT '{}',
    created_at         TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_challenge_attempts_challenge ON challenge_attempts(challenge_id, created_at);
CREATE INDEX IF NOT EXISTS idx_challenge_attempts_tier      ON challenge_attempts(tier, passed, score);

CREATE TRIGGER IF NOT EXISTS trg_no_update_challenge_attempts
BEFORE UPDATE ON challenge_attempts
BEGIN
    SELECT RAISE(ABORT, 'append-only table: UPDATE forbidden (N-04, D-18)');
END;
