package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// --- Phase 2B: Placement Sweeps (append-only, migration 004) ---

// PlacementSweepRecord represents one append-only placement sensitivity sweep event/snapshot.
type PlacementSweepRecord struct {
	ID               string  `json:"id"`
	ProjectID        string  `json:"projectId"`
	BaseVersionID    string  `json:"baseVersionId"`
	FilePath         string  `json:"filePath"`
	TargetBlockID    string  `json:"targetBlockId"`
	TargetRole       string  `json:"targetRole"`
	ArmsJSON         string  `json:"armsJson"`
	Status           string  `json:"status"` // created | running | completed | cancelled | failed
	SensitivityScore float64 `json:"sensitivityScore"`
	LITMDelta        float64 `json:"litmDelta"`
	RecommendedPos   string  `json:"recommendedPos"`
	ReportJSON       string  `json:"reportJson"`
	CreatedAt        string  `json:"createdAt"`
}

// AppendPlacementSweep inserts a new immutable row into placement_sweeps (N-04, D-18).
func (s *Store) AppendPlacementSweep(ctx context.Context, rec PlacementSweepRecord) (PlacementSweepRecord, error) {
	if rec.ID == "" {
		rec.ID = NewULID()
	}
	if rec.ArmsJSON == "" {
		rec.ArmsJSON = "[]"
	}
	if rec.ReportJSON == "" {
		rec.ReportJSON = "{}"
	}
	if rec.CreatedAt == "" {
		rec.CreatedAt = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO placement_sweeps (
			id, project_id, base_version_id, file_path,
			target_block_id, target_role, arms_json, status,
			sensitivity_score, litm_delta, recommended_pos, report_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.ID, rec.ProjectID, rec.BaseVersionID, rec.FilePath,
		rec.TargetBlockID, rec.TargetRole, rec.ArmsJSON, rec.Status,
		rec.SensitivityScore, rec.LITMDelta, rec.RecommendedPos, rec.ReportJSON, rec.CreatedAt,
	)
	if err != nil {
		return PlacementSweepRecord{}, err
	}
	return rec, nil
}

// GetPlacementSweep retrieves a single placement_sweeps row by ID.
func (s *Store) GetPlacementSweep(ctx context.Context, id string) (PlacementSweepRecord, error) {
	var rec PlacementSweepRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT
			id, project_id, base_version_id, file_path,
			target_block_id, target_role, arms_json, status,
			sensitivity_score, litm_delta, recommended_pos, report_json, created_at
		FROM placement_sweeps
		WHERE id = ?`, id,
	).Scan(
		&rec.ID, &rec.ProjectID, &rec.BaseVersionID, &rec.FilePath,
		&rec.TargetBlockID, &rec.TargetRole, &rec.ArmsJSON, &rec.Status,
		&rec.SensitivityScore, &rec.LITMDelta, &rec.RecommendedPos, &rec.ReportJSON, &rec.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return PlacementSweepRecord{}, ErrNotFound
	}
	if err != nil {
		return PlacementSweepRecord{}, err
	}
	return rec, nil
}

// ListPlacementSweepsByProject lists placement_sweeps rows for projectID (or all projects when empty),
// ordered newest-first up to limit (defaults to 100 when limit <= 0).
func (s *Store) ListPlacementSweepsByProject(ctx context.Context, projectID string, limit int) ([]PlacementSweepRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	var (
		rows *sql.Rows
		err  error
	)
	if projectID != "" {
		rows, err = s.db.QueryContext(ctx, `
			SELECT
				id, project_id, base_version_id, file_path,
				target_block_id, target_role, arms_json, status,
				sensitivity_score, litm_delta, recommended_pos, report_json, created_at
			FROM placement_sweeps
			WHERE project_id = ?
			ORDER BY created_at DESC, id DESC
			LIMIT ?`, projectID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT
				id, project_id, base_version_id, file_path,
				target_block_id, target_role, arms_json, status,
				sensitivity_score, litm_delta, recommended_pos, report_json, created_at
			FROM placement_sweeps
			ORDER BY created_at DESC, id DESC
			LIMIT ?`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PlacementSweepRecord
	for rows.Next() {
		var rec PlacementSweepRecord
		if err := rows.Scan(
			&rec.ID, &rec.ProjectID, &rec.BaseVersionID, &rec.FilePath,
			&rec.TargetBlockID, &rec.TargetRole, &rec.ArmsJSON, &rec.Status,
			&rec.SensitivityScore, &rec.LITMDelta, &rec.RecommendedPos, &rec.ReportJSON, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// --- Phase 2B: Academy Progress (append-only, migration 004) ---

// AcademyProgressRecord represents one append-only academy track learning event.
type AcademyProgressRecord struct {
	ID            string  `json:"id"`
	ProviderTrack string  `json:"providerTrack"` // common | anthropic | openai | google
	ModuleID      string  `json:"moduleId"`
	StepID        string  `json:"stepId"`
	EventKind     string  `json:"eventKind"` // started | checked_pass | checked_fail | completed
	RunID         string  `json:"runId,omitempty"`
	Score         float64 `json:"score"`
	EvidenceHash  string  `json:"evidenceHash"`
	CreatedAt     string  `json:"createdAt"`
}

// AppendAcademyProgress inserts a new immutable row into academy_progress (N-04, D-18).
func (s *Store) AppendAcademyProgress(ctx context.Context, rec AcademyProgressRecord) (AcademyProgressRecord, error) {
	if rec.ID == "" {
		rec.ID = NewULID()
	}
	if rec.CreatedAt == "" {
		rec.CreatedAt = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO academy_progress (
			id, provider_track, module_id, step_id, event_kind,
			run_id, score, evidence_hash, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.ID, rec.ProviderTrack, rec.ModuleID, rec.StepID, rec.EventKind,
		nullStr(rec.RunID), rec.Score, rec.EvidenceHash, rec.CreatedAt,
	)
	if err != nil {
		return AcademyProgressRecord{}, err
	}
	return rec, nil
}

// ListAcademyProgress returns academy_progress rows optionally filtered by providerTrack and/or moduleID,
// ordered chronologically ascending.
func (s *Store) ListAcademyProgress(ctx context.Context, providerTrack, moduleID string) ([]AcademyProgressRecord, error) {
	var (
		clauses []string
		args    []any
	)
	if providerTrack != "" {
		clauses = append(clauses, "provider_track = ?")
		args = append(args, providerTrack)
	}
	if moduleID != "" {
		clauses = append(clauses, "module_id = ?")
		args = append(args, moduleID)
	}

	query := `
		SELECT
			id, provider_track, module_id, step_id, event_kind,
			run_id, score, evidence_hash, created_at
		FROM academy_progress`
	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}
	query += " ORDER BY created_at ASC, id ASC"

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AcademyProgressRecord
	for rows.Next() {
		var rec AcademyProgressRecord
		var runID sql.NullString
		if err := rows.Scan(
			&rec.ID, &rec.ProviderTrack, &rec.ModuleID, &rec.StepID, &rec.EventKind,
			&runID, &rec.Score, &rec.EvidenceHash, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		if runID.Valid {
			rec.RunID = runID.String
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

// --- Phase 2B: Contribution Receipts (append-only, migration 004) ---

// ContributionReceiptRecord records an immutable consent-confirmed outbound contribution or attestation receipt.
type ContributionReceiptRecord struct {
	ID                 string    `json:"id"`
	SourceKind         string    `json:"sourceKind"` // experiment | placement_sweep | feedback | rule_evidence
	SourceID           string    `json:"sourceId"`
	DataClass          DataClass `json:"dataClass"` // shareable | redacted (local-only forbidden by CHECK)
	RedactorVersion    string    `json:"redactorVersion"`
	PayloadSHA256      string    `json:"payloadSha256"`
	ConsentConfirmedAt string    `json:"consentConfirmedAt"`
	Destination        string    `json:"destination"` // contribution | attestation
	RemoteReceiptID    string    `json:"remoteReceiptId"`
	SummaryJSON        string    `json:"summaryJson"`
	CreatedAt          string    `json:"createdAt"`
}

// AppendContributionReceipt inserts a new immutable row into contribution_receipts (N-04, D-18).
func (s *Store) AppendContributionReceipt(ctx context.Context, rec ContributionReceiptRecord) (ContributionReceiptRecord, error) {
	if rec.ID == "" {
		rec.ID = NewULID()
	}
	if rec.SummaryJSON == "" {
		rec.SummaryJSON = "{}"
	}
	if rec.CreatedAt == "" {
		rec.CreatedAt = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO contribution_receipts (
			id, source_kind, source_id, data_class, redactor_version,
			payload_sha256, consent_confirmed_at, destination,
			remote_receipt_id, summary_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.ID, rec.SourceKind, rec.SourceID, string(rec.DataClass), rec.RedactorVersion,
		rec.PayloadSHA256, rec.ConsentConfirmedAt, rec.Destination,
		rec.RemoteReceiptID, rec.SummaryJSON, rec.CreatedAt,
	)
	if err != nil {
		return ContributionReceiptRecord{}, err
	}
	return rec, nil
}

// ListContributionReceipts returns contribution_receipts ordered newest-first up to limit (defaults to 100 when limit <= 0).
func (s *Store) ListContributionReceipts(ctx context.Context, limit int) ([]ContributionReceiptRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			id, source_kind, source_id, data_class, redactor_version,
			payload_sha256, consent_confirmed_at, destination,
			remote_receipt_id, summary_json, created_at
		FROM contribution_receipts
		ORDER BY created_at DESC, id DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []ContributionReceiptRecord
	for rows.Next() {
		var rec ContributionReceiptRecord
		var cls string
		if err := rows.Scan(
			&rec.ID, &rec.SourceKind, &rec.SourceID, &cls, &rec.RedactorVersion,
			&rec.PayloadSHA256, &rec.ConsentConfirmedAt, &rec.Destination,
			&rec.RemoteReceiptID, &rec.SummaryJSON, &rec.CreatedAt,
		); err != nil {
			return nil, err
		}
		rec.DataClass = DataClass(cls)
		out = append(out, rec)
	}
	return out, rows.Err()
}
