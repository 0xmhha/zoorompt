package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// --- Phase 3: Cryptographic Execution Attestation Receipts (append-only, migration 006) ---

// ErrDuplicateAttestationNonce is returned when inserting an attestation receipt whose
// receipt_nonce violates the UNIQUE anti-replay constraint.
var ErrDuplicateAttestationNonce = errors.New("duplicate attestation receipt nonce (anti-replay)")

// AttestationReceiptRecord represents one immutable cryptographic execution attestation receipt row.
type AttestationReceiptRecord struct {
	ID                     string    `json:"id"`
	SchemaVersion          string    `json:"schemaVersion"`
	SourceKind             string    `json:"sourceKind"` // experiment | challenge_attempt | placement_sweep
	SourceID               string    `json:"sourceId"`
	DataClass              DataClass `json:"dataClass"`  // shareable | redacted (local-only forbidden by CHECK)
	RunnerKind             string    `json:"runnerKind"` // deterministic_local | real_provider | loopback
	EnvironmentHash        string    `json:"environmentHash"`
	SaltedPromptCommitment string    `json:"saltedPromptCommitment"`
	ContextMerkleRoot      string    `json:"contextMerkleRoot"`
	VerdictHash            string    `json:"verdictHash"`
	MetricCommitment       string    `json:"metricCommitment"`
	ReceiptNonce           string    `json:"receiptNonce"`
	TimestampBucket        string    `json:"timestampBucket"`
	LeafHash               string    `json:"leafHash"`
	PublicKeyHex           string    `json:"publicKeyHex"`
	PublicKeyFingerprint   string    `json:"publicKeyFingerprint"`
	SignatureHex           string    `json:"signatureHex"`
	AnchorStatus           string    `json:"anchorStatus"` // local_signed | merkle_batched | l2_anchored
	MerkleRoot             string    `json:"merkleRoot"`
	AnchorTxHash           string    `json:"anchorTxHash"`
	AnchorChain            string    `json:"anchorChain"`
	ReceiptJSON            string    `json:"receiptJson"`
	CreatedAt              string    `json:"createdAt"`
}

// AppendAttestationReceipt inserts a new immutable row into attestation_receipts (N-04, D-18).
// Returns an error wrapping ErrDuplicateAttestationNonce when the receipt_nonce UNIQUE constraint trips.
func (s *Store) AppendAttestationReceipt(ctx context.Context, rec AttestationReceiptRecord) (AttestationReceiptRecord, error) {
	if rec.ID == "" {
		rec.ID = NewULID()
	}
	if rec.SchemaVersion == "" {
		rec.SchemaVersion = "execution_receipt_v1"
	}
	if rec.AnchorStatus == "" {
		rec.AnchorStatus = "local_signed"
	}
	if rec.ReceiptJSON == "" {
		rec.ReceiptJSON = "{}"
	}
	if rec.CreatedAt == "" {
		rec.CreatedAt = NowRFC3339()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO attestation_receipts (
			id, schema_version, source_kind, source_id, data_class, runner_kind,
			environment_hash, salted_prompt_commitment, context_merkle_root,
			verdict_hash, metric_commitment, receipt_nonce, timestamp_bucket,
			leaf_hash, public_key_hex, public_key_fingerprint, signature_hex,
			anchor_status, merkle_root, anchor_tx_hash, anchor_chain,
			receipt_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		rec.ID, rec.SchemaVersion, rec.SourceKind, rec.SourceID, string(rec.DataClass), rec.RunnerKind,
		rec.EnvironmentHash, rec.SaltedPromptCommitment, rec.ContextMerkleRoot,
		rec.VerdictHash, rec.MetricCommitment, rec.ReceiptNonce, rec.TimestampBucket,
		rec.LeafHash, rec.PublicKeyHex, rec.PublicKeyFingerprint, rec.SignatureHex,
		rec.AnchorStatus, rec.MerkleRoot, rec.AnchorTxHash, rec.AnchorChain,
		rec.ReceiptJSON, rec.CreatedAt,
	)
	if err != nil {
		if isDuplicateAttestationNonceErr(err) {
			return AttestationReceiptRecord{}, fmt.Errorf("%w: %v", ErrDuplicateAttestationNonce, err)
		}
		return AttestationReceiptRecord{}, err
	}
	return rec, nil
}

// GetAttestationReceipt retrieves a single attestation_receipts row by ID.
func (s *Store) GetAttestationReceipt(ctx context.Context, id string) (AttestationReceiptRecord, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT
			id, schema_version, source_kind, source_id, data_class, runner_kind,
			environment_hash, salted_prompt_commitment, context_merkle_root,
			verdict_hash, metric_commitment, receipt_nonce, timestamp_bucket,
			leaf_hash, public_key_hex, public_key_fingerprint, signature_hex,
			anchor_status, merkle_root, anchor_tx_hash, anchor_chain,
			receipt_json, created_at
		FROM attestation_receipts
		WHERE id = ?`, id)
	rec, err := scanAttestationReceipt(row)
	if errors.Is(err, sql.ErrNoRows) {
		return AttestationReceiptRecord{}, ErrNotFound
	}
	if err != nil {
		return AttestationReceiptRecord{}, err
	}
	return rec, nil
}

// HasAttestationNonce reports whether receipt_nonce has already been persisted (anti-replay check).
func (s *Store) HasAttestationNonce(ctx context.Context, nonce string) (bool, error) {
	if nonce == "" {
		return false, nil
	}
	var one int
	err := s.db.QueryRowContext(ctx, `SELECT 1 FROM attestation_receipts WHERE receipt_nonce = ? LIMIT 1`, nonce).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// ListAttestationReceipts lists attestation_receipts ordered newest-first up to limit
// (defaults to 100 when limit <= 0).
func (s *Store) ListAttestationReceipts(ctx context.Context, limit int) ([]AttestationReceiptRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT
			id, schema_version, source_kind, source_id, data_class, runner_kind,
			environment_hash, salted_prompt_commitment, context_merkle_root,
			verdict_hash, metric_commitment, receipt_nonce, timestamp_bucket,
			leaf_hash, public_key_hex, public_key_fingerprint, signature_hex,
			anchor_status, merkle_root, anchor_tx_hash, anchor_chain,
			receipt_json, created_at
		FROM attestation_receipts
		ORDER BY created_at DESC, id DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AttestationReceiptRecord
	for rows.Next() {
		rec, err := scanAttestationReceipt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

type attestationReceiptScanner interface {
	Scan(dest ...any) error
}

func scanAttestationReceipt(sc attestationReceiptScanner) (AttestationReceiptRecord, error) {
	var rec AttestationReceiptRecord
	var cls string
	if err := sc.Scan(
		&rec.ID, &rec.SchemaVersion, &rec.SourceKind, &rec.SourceID, &cls, &rec.RunnerKind,
		&rec.EnvironmentHash, &rec.SaltedPromptCommitment, &rec.ContextMerkleRoot,
		&rec.VerdictHash, &rec.MetricCommitment, &rec.ReceiptNonce, &rec.TimestampBucket,
		&rec.LeafHash, &rec.PublicKeyHex, &rec.PublicKeyFingerprint, &rec.SignatureHex,
		&rec.AnchorStatus, &rec.MerkleRoot, &rec.AnchorTxHash, &rec.AnchorChain,
		&rec.ReceiptJSON, &rec.CreatedAt,
	); err != nil {
		return AttestationReceiptRecord{}, err
	}
	rec.DataClass = DataClass(cls)
	return rec, nil
}

func isDuplicateAttestationNonceErr(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "receipt_nonce") &&
		(strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "duplicate key"))
}
