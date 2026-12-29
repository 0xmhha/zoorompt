package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestPhase3AttestationReceiptsDAOAntiReplayAndAppendOnly(t *testing.T) {
	ctx := context.Background()
	st, err := OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	// Missing ID returns ErrNotFound; missing/empty nonce returns false.
	if _, err := st.GetAttestationReceipt(ctx, "nonexistent"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetAttestationReceipt(nonexistent): expected ErrNotFound, got %v", err)
	}
	if ok, err := st.HasAttestationNonce(ctx, ""); err != nil || ok {
		t.Fatalf("HasAttestationNonce(''): expected (false, nil), got (%v, %v)", ok, err)
	}
	if ok, err := st.HasAttestationNonce(ctx, "nonce-absent"); err != nil || ok {
		t.Fatalf("HasAttestationNonce(absent): expected (false, nil), got (%v, %v)", ok, err)
	}

	baseRec := func(nonce, sourceKind, runnerKind string, cls DataClass, createdAt string) AttestationReceiptRecord {
		return AttestationReceiptRecord{
			SourceKind:             sourceKind,
			SourceID:               "src-" + nonce,
			DataClass:              cls,
			RunnerKind:             runnerKind,
			EnvironmentHash:        HashBytes([]byte("env-" + nonce)),
			SaltedPromptCommitment: HashBytes([]byte("prompt-" + nonce)),
			ContextMerkleRoot:      HashBytes([]byte("ctx-" + nonce)),
			VerdictHash:            HashBytes([]byte("verdict-" + nonce)),
			MetricCommitment:       HashBytes([]byte("metric-" + nonce)),
			ReceiptNonce:           nonce,
			TimestampBucket:        "2026-12-29T12:00:00Z",
			LeafHash:               HashBytes([]byte("leaf-" + nonce)),
			PublicKeyHex:           strings.Repeat("ab", 32),
			PublicKeyFingerprint:   HashBytes([]byte("pk"))[:16],
			SignatureHex:           strings.Repeat("cd", 64),
			ReceiptJSON:            `{"version":"execution_receipt_v1","nonce":"` + nonce + `"}`,
			CreatedAt:              createdAt,
		}
	}

	// 1. Append shareable receipt with default schema_version & anchor_status.
	r1, err := st.AppendAttestationReceipt(ctx, baseRec("nonce-001", "experiment", "real_provider", ClassShareable, "2026-12-29T01:00:00Z"))
	if err != nil {
		t.Fatalf("AppendAttestationReceipt r1: %v", err)
	}
	if r1.ID == "" || r1.SchemaVersion != "execution_receipt_v1" || r1.AnchorStatus != "local_signed" {
		t.Fatalf("unexpected defaults on r1: %+v", r1)
	}

	// Verify camelCase JSON tags round-trip cleanly.
	encoded, err := json.Marshal(r1)
	if err != nil {
		t.Fatalf("json.Marshal(r1): %v", err)
	}
	for _, wantKey := range []string{
		`"id"`, `"schemaVersion"`, `"sourceKind"`, `"sourceId"`, `"dataClass"`, `"runnerKind"`,
		`"environmentHash"`, `"saltedPromptCommitment"`, `"contextMerkleRoot"`, `"verdictHash"`,
		`"metricCommitment"`, `"receiptNonce"`, `"timestampBucket"`, `"leafHash"`,
		`"publicKeyHex"`, `"publicKeyFingerprint"`, `"signatureHex"`, `"anchorStatus"`,
		`"merkleRoot"`, `"anchorTxHash"`, `"anchorChain"`, `"receiptJson"`, `"createdAt"`,
	} {
		if !strings.Contains(string(encoded), wantKey) {
			t.Fatalf("expected JSON key %s in marshaled AttestationReceiptRecord: %s", wantKey, string(encoded))
		}
	}

	// 2. Append redacted merkle_batched receipt.
	rec2 := baseRec("nonce-002", "challenge_attempt", "deterministic_local", ClassRedacted, "2026-12-29T02:00:00Z")
	rec2.AnchorStatus = "merkle_batched"
	rec2.MerkleRoot = HashBytes([]byte("batch-root-1"))
	r2, err := st.AppendAttestationReceipt(ctx, rec2)
	if err != nil {
		t.Fatalf("AppendAttestationReceipt r2: %v", err)
	}

	// 3. Append loopback l2_anchored placement_sweep receipt.
	rec3 := baseRec("nonce-003", "placement_sweep", "loopback", ClassShareable, "2026-12-29T03:00:00Z")
	rec3.AnchorStatus = "l2_anchored"
	rec3.MerkleRoot = HashBytes([]byte("batch-root-2"))
	rec3.AnchorTxHash = "0x" + HashBytes([]byte("tx-hash"))
	rec3.AnchorChain = "base-sepolia"
	r3, err := st.AppendAttestationReceipt(ctx, rec3)
	if err != nil {
		t.Fatalf("AppendAttestationReceipt r3: %v", err)
	}

	// GetAttestationReceipt retrieves exact persisted record.
	got2, err := st.GetAttestationReceipt(ctx, r2.ID)
	if err != nil {
		t.Fatalf("GetAttestationReceipt(r2): %v", err)
	}
	if got2 != r2 {
		t.Fatalf("GetAttestationReceipt mismatch:\n  got:  %+v\n  want: %+v", got2, r2)
	}

	// HasAttestationNonce returns true for persisted nonces and false for unseen nonces.
	for _, nonce := range []string{"nonce-001", "nonce-002", "nonce-003"} {
		ok, err := st.HasAttestationNonce(ctx, nonce)
		if err != nil || !ok {
			t.Fatalf("HasAttestationNonce(%s): got (%v, %v), want (true, nil)", nonce, ok, err)
		}
	}

	// ListAttestationReceipts returns newest-first and respects limit (default 100 when limit <= 0).
	all, err := st.ListAttestationReceipts(ctx, 0)
	if err != nil {
		t.Fatalf("ListAttestationReceipts(0): %v", err)
	}
	if len(all) != 3 || all[0] != r3 || all[1] != r2 || all[2] != r1 {
		t.Fatalf("expected [r3, r2, r1], got %+v", all)
	}
	limited, err := st.ListAttestationReceipts(ctx, 2)
	if err != nil || len(limited) != 2 || limited[0] != r3 || limited[1] != r2 {
		t.Fatalf("expected limited [r3, r2], got %+v err=%v", limited, err)
	}

	// Anti-replay: duplicate receipt_nonce MUST fail with ErrDuplicateAttestationNonce!
	replay := baseRec("nonce-001", "experiment", "real_provider", ClassShareable, "2026-12-29T04:00:00Z")
	_, err = st.AppendAttestationReceipt(ctx, replay)
	if err == nil {
		t.Fatalf("expected ErrDuplicateAttestationNonce on replayed receipt_nonce")
	}
	if !errors.Is(err, ErrDuplicateAttestationNonce) {
		t.Fatalf("expected errors.Is(err, ErrDuplicateAttestationNonce), got: %v", err)
	}

	// CHECK constraint MUST reject data_class = 'local-only'.
	badLocal := baseRec("nonce-bad-local", "experiment", "real_provider", ClassLocalOnly, "2026-12-29T05:00:00Z")
	if _, err := st.AppendAttestationReceipt(ctx, badLocal); err == nil {
		t.Fatalf("expected CHECK constraint failure for data_class = 'local-only'")
	} else if errors.Is(err, ErrDuplicateAttestationNonce) {
		t.Fatalf("data_class CHECK failure must not masquerade as ErrDuplicateAttestationNonce: %v", err)
	}

	// CHECK constraint MUST reject runner_kind = 'fake_runner'.
	badRunner := baseRec("nonce-bad-runner", "challenge_attempt", "fake_runner", ClassShareable, "2026-12-29T05:00:00Z")
	if _, err := st.AppendAttestationReceipt(ctx, badRunner); err == nil {
		t.Fatalf("expected CHECK constraint failure for runner_kind = 'fake_runner'")
	}

	// CHECK constraints MUST also reject invalid source_kind and anchor_status.
	badSource := baseRec("nonce-bad-source", "unknown_source", "real_provider", ClassShareable, "2026-12-29T05:00:00Z")
	if _, err := st.AppendAttestationReceipt(ctx, badSource); err == nil {
		t.Fatalf("expected CHECK constraint failure for invalid source_kind")
	}
	badAnchor := baseRec("nonce-bad-anchor", "experiment", "real_provider", ClassShareable, "2026-12-29T05:00:00Z")
	badAnchor.AnchorStatus = "untrusted_anchor"
	if _, err := st.AppendAttestationReceipt(ctx, badAnchor); err == nil {
		t.Fatalf("expected CHECK constraint failure for invalid anchor_status")
	}

	// Active SQL UPDATE MUST be aborted by trg_no_update_attestation_receipts (N-04, D-18).
	_, err = st.DB().ExecContext(ctx, `UPDATE attestation_receipts SET anchor_status = 'l2_anchored' WHERE id = ?`, r1.ID)
	if err == nil {
		t.Fatalf("expected BEFORE UPDATE trigger to abort UPDATE on attestation_receipts")
	}
	if !strings.Contains(err.Error(), "append-only") || !strings.Contains(err.Error(), "UPDATE") {
		t.Fatalf("unexpected UPDATE error on attestation_receipts: %v", err)
	}
}
