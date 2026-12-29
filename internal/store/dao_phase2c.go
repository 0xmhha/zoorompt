package store

import (
	"context"
	"database/sql"
)

// --- Phase 2C: Arena Challenge Attempts (append-only, migration 005) ---

// ChallengeAttemptRecord represents one immutable arena challenge attempt row.
type ChallengeAttemptRecord struct {
	ID               string  `json:"id"`
	ChallengeID      string  `json:"challengeId"`
	Tier             string  `json:"tier"`
	VersionID        string  `json:"versionId,omitempty"`
	ExperimentID     string  `json:"experimentId,omitempty"`
	RunnerKind       string  `json:"runnerKind"`
	EnvironmentID    string  `json:"environmentId"`
	Passed           bool    `json:"passed"`
	Score            float64 `json:"score"`
	AccuracyScore    float64 `json:"accuracyScore"`
	ConsistencyScore float64 `json:"consistencyScore"`
	EconomyScore     float64 `json:"economyScore"`
	TokenCount       int     `json:"tokenCount"`
	CILow            float64 `json:"ciLow"`
	CIHigh           float64 `json:"ciHigh"`
	ReceiptHash      string  `json:"receiptHash"`
	DetailsJSON      string  `json:"detailsJson"`
	CreatedAt        string  `json:"createdAt"`
}

// AppendChallengeAttempt inserts a new immutable row into challenge_attempts (N-04, D-18).
// Empty VersionID and ExperimentID are persisted as SQL NULL.
func (s *Store) AppendChallengeAttempt(ctx context.Context, rec ChallengeAttemptRecord) (ChallengeAttemptRecord, error) {
	if rec.ID == "" {
		rec.ID = NewULID()
	}
	if rec.EnvironmentID == "" {
		rec.EnvironmentID = "local:deterministic"
	}
	if rec.DetailsJSON == "" {
		rec.DetailsJSON = "{}"
	}
	if rec.CreatedAt == "" {
		rec.CreatedAt = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO challenge_attempts (
			id, challenge_id, tier, version_id, experiment_id,
			runner_kind, environment_id, passed, score,
			accuracy_score, consistency_score, economy_score,
			token_count, ci_low, ci_high, receipt_hash,
			details_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.ID, rec.ChallengeID, rec.Tier, nullStr(rec.VersionID), nullStr(rec.ExperimentID),
		rec.RunnerKind, rec.EnvironmentID, boolInt(rec.Passed), rec.Score,
		rec.AccuracyScore, rec.ConsistencyScore, rec.EconomyScore,
		rec.TokenCount, rec.CILow, rec.CIHigh, rec.ReceiptHash,
		rec.DetailsJSON, rec.CreatedAt,
	)
	if err != nil {
		return ChallengeAttemptRecord{}, err
	}
	return rec, nil
}

// ListChallengeAttempts lists challenge_attempts ordered newest-first up to limit
// (defaults to 100 when limit <= 0), optionally filtered by challengeID.
func (s *Store) ListChallengeAttempts(ctx context.Context, challengeID string, limit int) ([]ChallengeAttemptRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	var (
		rows *sql.Rows
		err  error
	)
	if challengeID != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT
				id, challenge_id, tier, version_id, experiment_id,
				runner_kind, environment_id, passed, score,
				accuracy_score, consistency_score, economy_score,
				token_count, ci_low, ci_high, receipt_hash,
				details_json, created_at
			FROM challenge_attempts
			WHERE challenge_id = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?`, challengeID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT
				id, challenge_id, tier, version_id, experiment_id,
				runner_kind, environment_id, passed, score,
				accuracy_score, consistency_score, economy_score,
				token_count, ci_low, ci_high, receipt_hash,
				details_json, created_at
			FROM challenge_attempts
			ORDER BY created_at DESC, id DESC
			LIMIT ?`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ChallengeAttemptRecord
	for rows.Next() {
		rec, err := scanChallengeAttempt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// GetBestChallengeScores derives personal-best attempts per challenge_id across all
// non-fake_runner attempts via pure SELECT (zero UPDATEs, N-04).
// Passing attempts rank above non-passing attempts, then by highest score, then newest timestamp/ID.
func (s *Store) GetBestChallengeScores(ctx context.Context) (map[string]ChallengeAttemptRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			id, challenge_id, tier, version_id, experiment_id,
			runner_kind, environment_id, passed, score,
			accuracy_score, consistency_score, economy_score,
			token_count, ci_low, ci_high, receipt_hash,
			details_json, created_at
		FROM challenge_attempts
		WHERE runner_kind != 'fake_runner'
		ORDER BY challenge_id ASC, passed DESC, score DESC, created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	best := make(map[string]ChallengeAttemptRecord)
	for rows.Next() {
		rec, err := scanChallengeAttempt(rows)
		if err != nil {
			return nil, err
		}
		if _, exists := best[rec.ChallengeID]; !exists {
			best[rec.ChallengeID] = rec
		}
	}
	return best, rows.Err()
}

func scanChallengeAttempt(rows *sql.Rows) (ChallengeAttemptRecord, error) {
	var rec ChallengeAttemptRecord
	var versionID, experimentID sql.NullString
	var passed int
	if err := rows.Scan(
		&rec.ID, &rec.ChallengeID, &rec.Tier, &versionID, &experimentID,
		&rec.RunnerKind, &rec.EnvironmentID, &passed, &rec.Score,
		&rec.AccuracyScore, &rec.ConsistencyScore, &rec.EconomyScore,
		&rec.TokenCount, &rec.CILow, &rec.CIHigh, &rec.ReceiptHash,
		&rec.DetailsJSON, &rec.CreatedAt,
	); err != nil {
		return ChallengeAttemptRecord{}, err
	}
	if versionID.Valid {
		rec.VersionID = versionID.String
	}
	if experimentID.Valid {
		rec.ExperimentID = experimentID.String
	}
	rec.Passed = passed != 0
	return rec, nil
}
