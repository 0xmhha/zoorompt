package attest

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

type memoryAuditRecorder struct {
	mu      sync.Mutex
	entries []store.AuditEntry
}

func (m *memoryAuditRecorder) AppendAudit(_ context.Context, e store.AuditEntry) (store.AuditEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e.Seq = int64(len(m.entries) + 1)
	e.ID = fmt.Sprintf("aud_%04d", e.Seq)
	m.entries = append(m.entries, e)
	return e, nil
}

func (m *memoryAuditRecorder) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

func (m *memoryAuditRecorder) last() store.AuditEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.entries[len(m.entries)-1]
}

func sampleReceiptInput() ReceiptInput {
	return ReceiptInput{
		SourceKind:           "experiment",
		SourceID:             "exp_01JATTESTTEST00000000001",
		DataClass:            store.ClassShareable,
		RunnerKind:           "deterministic_local",
		ModelFamily:          "claude-sonnet-4-5",
		PromptBytes:          []byte("TOP_SECRET_RAW_PROMPT_BODY_DO_NOT_LEAK_EVER"),
		EnvironmentCanonical: `{"os":"darwin","runner":"deterministic_local","temp":0}`,
		ContextTurnHashes: []string{
			strings.Repeat("a", 64),
			strings.Repeat("b", 64),
			strings.Repeat("c", 64),
		},
		VerdictCanonical: `{"passed":true,"grader":"exact_json"}`,
		Metrics: ExecutionMetrics{
			Score:         0.94,
			PassRate:      0.95,
			TokenCount:    1280,
			RunsCompleted: 20,
			CILow:         0.76,
			CIHigh:        0.99,
		},
		Now: time.Date(2026, 12, 29, 12, 43, 59, 0, time.UTC),
	}
}

func flipFirstHexBit(h string) string {
	b, err := hex.DecodeString(h)
	if err != nil || len(b) == 0 {
		panic("invalid hex string")
	}
	b[0] ^= 0x01
	return hex.EncodeToString(b)
}

func TestSignAndVerifyExecutionReceipt_KeychainNoPrivateKeyLeak(t *testing.T) {
	ctx := context.Background()
	sec := secrets.NewStore(secrets.NewMemoryKeychain(), "zoorompt-attest-test")

	// Before first generation, LoadSigningIdentity reports Configured == false cleanly.
	beforeID, err := LoadSigningIdentity(ctx, sec)
	if err != nil {
		t.Fatalf("LoadSigningIdentity before init: %v", err)
	}
	if beforeID.Configured {
		t.Fatalf("expected Configured=false before key generation, got true")
	}
	if beforeID.Algorithm != AlgorithmEd25519 || beforeID.KeychainSlot != string(secrets.AttestationSigningKey) {
		t.Fatalf("unexpected unconfigured identity metadata: %+v", beforeID)
	}

	// First call creates the key in Keychain; second call reuses the exact same key.
	priv1, id1, err := LoadOrCreateSigningKey(ctx, sec)
	if err != nil {
		t.Fatalf("LoadOrCreateSigningKey #1: %v", err)
	}
	priv2, id2, err := LoadOrCreateSigningKey(ctx, sec)
	if err != nil {
		t.Fatalf("LoadOrCreateSigningKey #2: %v", err)
	}
	if !priv1.Equal(priv2) {
		t.Fatalf("expected LoadOrCreateSigningKey to reuse persisted keychain key")
	}
	if !id1.Configured || id1 != id2 {
		t.Fatalf("expected identical configured SigningIdentity, got %+v vs %+v", id1, id2)
	}

	// Confirm raw seed in Keychain uses non-hex domain prefix (immune to macOS security -w hex ambiguity)
	// and NEVER leaks in SigningIdentity JSON or receipt JSON.
	rawSeedVal, err := sec.Get(ctx, secrets.AttestationSigningKey)
	if err != nil {
		t.Fatalf("keychain Get: %v", err)
	}
	storedSeed := rawSeedVal.RevealString()
	if !strings.HasPrefix(storedSeed, signingSeedPrefix) {
		t.Fatalf("expected stored seed to carry prefix %q for macOS keychain ASCII safety", signingSeedPrefix)
	}
	seedHex := strings.TrimPrefix(storedSeed, signingSeedPrefix)
	privFullHex := hex.EncodeToString(priv1)

	// Verify backward/Darwin-hex-decoded 32-byte raw seed compatibility too.
	raw32, err := hex.DecodeString(seedHex)
	if err != nil {
		t.Fatalf("hex decode seed: %v", err)
	}
	if decodedRaw, err := decodeEd25519Seed(raw32); err != nil || hex.EncodeToString(decodedRaw) != seedHex {
		t.Fatalf("expected decodeEd25519Seed to accept raw 32-byte seed: err=%v", err)
	}
	if decodedBare, err := decodeEd25519Seed([]byte(seedHex)); err != nil || hex.EncodeToString(decodedBare) != seedHex {
		t.Fatalf("expected decodeEd25519Seed to accept bare 64-hex seed: err=%v", err)
	}
	if _, err := decodeEd25519Seed([]byte("not-a-valid-seed")); err == nil {
		t.Fatalf("expected decodeEd25519Seed to reject malformed seed")
	}

	loadedID, err := LoadSigningIdentity(ctx, sec)
	if err != nil {
		t.Fatalf("LoadSigningIdentity after init: %v", err)
	}
	if loadedID != id1 {
		t.Fatalf("LoadSigningIdentity mismatch: %+v vs %+v", loadedID, id1)
	}

	idJSON, err := json.Marshal(loadedID)
	if err != nil {
		t.Fatalf("marshal SigningIdentity: %v", err)
	}
	if strings.Contains(string(idJSON), storedSeed) || strings.Contains(string(idJSON), seedHex) || strings.Contains(string(idJSON), privFullHex) {
		t.Fatalf("private key/seed leaked into SigningIdentity JSON: %s", idJSON)
	}

	// Sign and verify two receipts with the Keychain key.
	in := sampleReceiptInput()
	r1, err := SignExecutionReceipt(ctx, sec, in)
	if err != nil {
		t.Fatalf("SignExecutionReceipt #1: %v", err)
	}
	r2, err := SignExecutionReceipt(ctx, sec, in)
	if err != nil {
		t.Fatalf("SignExecutionReceipt #2: %v", err)
	}

	if err := VerifyExecutionReceipt(r1); err != nil {
		t.Fatalf("VerifyExecutionReceipt(r1): %v", err)
	}
	if err := VerifyExecutionReceipt(r2); err != nil {
		t.Fatalf("VerifyExecutionReceipt(r2): %v", err)
	}

	// Irreversible per-receipt random salt & anti-replay nonce must differ across calls.
	if r1.SaltedPromptCommitment == r2.SaltedPromptCommitment {
		t.Fatalf("expected distinct saltedPromptCommitment per receipt (random 32-byte salt)")
	}
	if r1.ReceiptNonce == r2.ReceiptNonce {
		t.Fatalf("expected distinct receiptNonce per receipt")
	}
	if r1.TimestampBucket != "2026-12-29T12:30:00Z" {
		t.Fatalf("expected 15-minute UTC truncated timestampBucket 2026-12-29T12:30:00Z, got %q", r1.TimestampBucket)
	}

	rJSON, err := json.Marshal(r1)
	if err != nil {
		t.Fatalf("marshal receipt: %v", err)
	}
	if strings.Contains(string(rJSON), seedHex) || strings.Contains(string(rJSON), privFullHex) {
		t.Fatalf("private key/seed leaked into ExecutionReceiptV1 JSON")
	}

	// Empty context produces deterministic SHA256(0x00 || "empty-context").
	inEmptyCtx := sampleReceiptInput()
	inEmptyCtx.ContextTurnHashes = nil
	rEmpty, err := SignExecutionReceipt(ctx, sec, inEmptyCtx)
	if err != nil {
		t.Fatalf("SignExecutionReceipt empty context: %v", err)
	}
	expectedEmptyCtx := HashMerkleLeaf([]byte("empty-context"))
	if rEmpty.ContextMerkleRoot != expectedEmptyCtx {
		t.Fatalf("expected empty context root %s, got %s", expectedEmptyCtx, rEmpty.ContextMerkleRoot)
	}
	if err := VerifyExecutionReceipt(rEmpty); err != nil {
		t.Fatalf("VerifyExecutionReceipt empty context: %v", err)
	}
}

func TestVerifyExecutionReceipt_1BitFlipTamperRejected(t *testing.T) {
	seed := sha256.Sum256([]byte("deterministic-unit-test-seed-v1"))
	priv := ed25519.NewKeyFromSeed(seed[:])

	valid, err := SignExecutionReceiptWithKey(priv, sampleReceiptInput())
	if err != nil {
		t.Fatalf("SignExecutionReceiptWithKey: %v", err)
	}
	if err := VerifyExecutionReceipt(valid); err != nil {
		t.Fatalf("baseline VerifyExecutionReceipt failed: %v", err)
	}

	cases := []struct {
		name    string
		mutate  func(*ExecutionReceiptV1)
		wantErr error
	}{
		{
			name: "1-bit flip in Score",
			mutate: func(r *ExecutionReceiptV1) {
				bits := math.Float64bits(r.Metrics.Score)
				r.Metrics.Score = math.Float64frombits(bits ^ 1)
			},
			wantErr: ErrInvalidAttestationPayload,
		},
		{
			name: "1-bit flip in SaltedPromptCommitment",
			mutate: func(r *ExecutionReceiptV1) {
				r.SaltedPromptCommitment = flipFirstHexBit(r.SaltedPromptCommitment)
			},
			wantErr: ErrInvalidAttestationPayload,
		},
		{
			name: "1-bit flip in SignatureHex",
			mutate: func(r *ExecutionReceiptV1) {
				r.SignatureHex = flipFirstHexBit(r.SignatureHex)
			},
			wantErr: ErrInvalidAttestationSignature,
		},
		{
			name: "1-bit flip in LeafHash",
			mutate: func(r *ExecutionReceiptV1) {
				r.LeafHash = flipFirstHexBit(r.LeafHash)
			},
			wantErr: ErrInvalidAttestationPayload,
		},
		{
			name: "1-bit flip in MetricCommitment",
			mutate: func(r *ExecutionReceiptV1) {
				r.MetricCommitment = flipFirstHexBit(r.MetricCommitment)
			},
			wantErr: ErrInvalidAttestationPayload,
		},
		{
			name: "1-bit flip in PublicKeyFingerprint",
			mutate: func(r *ExecutionReceiptV1) {
				r.PublicKeyFingerprint = flipFirstHexBit(r.PublicKeyFingerprint)
			},
			wantErr: ErrInvalidAttestationSignature,
		},
		{
			name: "1-bit flip in PublicKeyHex",
			mutate: func(r *ExecutionReceiptV1) {
				r.PublicKeyHex = flipFirstHexBit(r.PublicKeyHex)
			},
			wantErr: ErrInvalidAttestationSignature,
		},
		{
			name: "non-bucketed TimestampBucket rejected",
			mutate: func(r *ExecutionReceiptV1) {
				r.TimestampBucket = "2026-12-29T12:43:59Z"
			},
			wantErr: ErrInvalidAttestationPayload,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tampered := valid
			tc.mutate(&tampered)
			err := VerifyExecutionReceipt(tampered)
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("expected errors.Is(..., %v), got %v", tc.wantErr, err)
			}
		})
	}
}

func TestSignExecutionReceipt_RT12_RejectsLocalOnlyAndFakeRunner(t *testing.T) {
	seed := sha256.Sum256([]byte("rt12-seed"))
	priv := ed25519.NewKeyFromSeed(seed[:])

	// 1. local-only -> ErrLocalOnlyForbidden
	inLocal := sampleReceiptInput()
	inLocal.DataClass = store.ClassLocalOnly
	if _, err := SignExecutionReceiptWithKey(priv, inLocal); !errors.Is(err, ErrLocalOnlyForbidden) {
		t.Fatalf("expected ErrLocalOnlyForbidden for local-only, got %v", err)
	}

	// 2. fake_runner -> ErrFakeRunnerForbidden
	inFake := sampleReceiptInput()
	inFake.RunnerKind = "fake_runner"
	if _, err := SignExecutionReceiptWithKey(priv, inFake); !errors.Is(err, ErrFakeRunnerForbidden) {
		t.Fatalf("expected ErrFakeRunnerForbidden for fake_runner, got %v", err)
	}

	// 3. INF-15 secret embedded inside a slug field -> ErrPlaintextSecretDetected
	inSecretSlug := sampleReceiptInput()
	inSecretSlug.SourceID = "sk-ant-api03-1234567890abcdefghij123456"
	if _, err := SignExecutionReceiptWithKey(priv, inSecretSlug); !errors.Is(err, ErrPlaintextSecretDetected) {
		t.Fatalf("expected ErrPlaintextSecretDetected for live API key in slug, got %v", err)
	}

	// 4. HTML/whitespace slug injection rejected
	inBadSlug := sampleReceiptInput()
	inBadSlug.ModelFamily = "<script>alert(1)</script>"
	if _, err := SignExecutionReceiptWithKey(priv, inBadSlug); !errors.Is(err, ErrInvalidAttestationPayload) {
		t.Fatalf("expected ErrInvalidAttestationPayload for HTML slug, got %v", err)
	}

	// 5. Prompt plaintext NEVER appears anywhere in serialized ExecutionReceiptV1 JSON.
	inValid := sampleReceiptInput()
	secretPrompt := "SENSITIVE_PROMPT_SHOULD_NEVER_APPEAR_IN_RECEIPT_JSON_998877"
	inValid.PromptBytes = []byte(secretPrompt)
	inValid.DataClass = store.ClassRedacted
	receipt, err := SignExecutionReceiptWithKey(priv, inValid)
	if err != nil {
		t.Fatalf("SignExecutionReceiptWithKey valid redacted: %v", err)
	}
	rawJSON, err := json.Marshal(receipt)
	if err != nil {
		t.Fatalf("marshal receipt: %v", err)
	}
	if strings.Contains(string(rawJSON), secretPrompt) || strings.Contains(string(rawJSON), "SENSITIVE_PROMPT") {
		t.Fatalf("raw prompt leaked into ExecutionReceiptV1 JSON: %s", rawJSON)
	}

	// 6. VerifyHashOnlyAttestationPayload also directly rejects local-only and fake_runner.
	tamperedLocal := receipt
	tamperedLocal.DataClass = string(store.ClassLocalOnly)
	if err := VerifyHashOnlyAttestationPayload(tamperedLocal); !errors.Is(err, ErrLocalOnlyForbidden) {
		t.Fatalf("VerifyHashOnlyAttestationPayload local-only: expected ErrLocalOnlyForbidden, got %v", err)
	}
	tamperedFake := receipt
	tamperedFake.RunnerKind = "fake_runner"
	if err := VerifyHashOnlyAttestationPayload(tamperedFake); !errors.Is(err, ErrFakeRunnerForbidden) {
		t.Fatalf("VerifyHashOnlyAttestationPayload fake_runner: expected ErrFakeRunnerForbidden, got %v", err)
	}
}

func TestMerkleBatchAndInclusionProof_AllTreeSizesAndSecondPreimageDefense(t *testing.T) {
	now := time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC)

	// Empty batch rejected.
	if _, err := BuildMerkleBatch(nil, now); !errors.Is(err, ErrInvalidMerkleProof) {
		t.Fatalf("expected ErrInvalidMerkleProof for empty batch, got %v", err)
	}

	// Test every critical tree size including odd, power-of-two, and larger sizes.
	for _, n := range []int{1, 2, 3, 4, 5, 7, 8, 13, 17} {
		t.Run(fmt.Sprintf("N=%d", n), func(t *testing.T) {
			leaves := make([]string, n)
			for i := 0; i < n; i++ {
				leaves[i] = HashMerkleLeaf([]byte(fmt.Sprintf("receipt-body-%d-%d", n, i)))
			}

			batch, err := BuildMerkleBatch(leaves, now)
			if err != nil {
				t.Fatalf("BuildMerkleBatch(N=%d): %v", n, err)
			}
			if batch.LeafCount != n || len(batch.Proofs) != n {
				t.Fatalf("unexpected batch counts: leafCount=%d proofs=%d", batch.LeafCount, len(batch.Proofs))
			}

			for i, proof := range batch.Proofs {
				if proof.LeafIndex != i || proof.TreeSize != n || proof.LeafHash != leaves[i] || proof.MerkleRoot != batch.MerkleRoot {
					t.Fatalf("proof[%d] metadata mismatch: %+v", i, proof)
				}
				if err := VerifyMerkleInclusionProof(proof); err != nil {
					t.Fatalf("VerifyMerkleInclusionProof(N=%d, idx=%d) failed: %v", n, i, err)
				}

				// Tampered LeafHash fails.
				badLeaf := proof
				badLeaf.LeafHash = flipFirstHexBit(badLeaf.LeafHash)
				if err := VerifyMerkleInclusionProof(badLeaf); !errors.Is(err, ErrInvalidMerkleProof) {
					t.Fatalf("expected ErrInvalidMerkleProof for tampered leaf (N=%d, idx=%d), got %v", n, i, err)
				}

				// Tampered MerkleRoot fails.
				badRoot := proof
				badRoot.MerkleRoot = flipFirstHexBit(badRoot.MerkleRoot)
				if err := VerifyMerkleInclusionProof(badRoot); !errors.Is(err, ErrInvalidMerkleProof) {
					t.Fatalf("expected ErrInvalidMerkleProof for tampered root (N=%d, idx=%d), got %v", n, i, err)
				}

				// Tampered sibling in AuditPath fails (for N > 1).
				if len(proof.AuditPath) > 0 {
					badSib := proof
					badSib.AuditPath = append([]string(nil), proof.AuditPath...)
					badSib.AuditPath[0] = flipFirstHexBit(badSib.AuditPath[0])
					if err := VerifyMerkleInclusionProof(badSib); !errors.Is(err, ErrInvalidMerkleProof) {
						t.Fatalf("expected ErrInvalidMerkleProof for tampered sibling (N=%d, idx=%d), got %v", n, i, err)
					}
				}
			}
		})
	}

	// RFC 6962 second-preimage defense: leaf domain byte 0x00 != internal node domain byte 0x01.
	leftRaw := sha256.Sum256([]byte("left-node"))
	rightRaw := sha256.Sum256([]byte("right-node"))
	concat := append(append([]byte(nil), leftRaw[:]...), rightRaw[:]...)

	leafDomainHash := HashMerkleLeaf(concat)                         // SHA256(0x00 || left || right)
	nodeDomainHash := hex.EncodeToString(HashMerkleNode(leftRaw[:], rightRaw[:])) // SHA256(0x01 || left || right)
	if leafDomainHash == nodeDomainHash {
		t.Fatalf("RFC 6962 domain separation violated: 0x00 leaf hash collided with 0x01 node hash")
	}

	// Trying to forge a 1-leaf tree containing the concatenation of two children cannot match the 2-leaf root.
	batch2, err := BuildMerkleBatch([]string{hex.EncodeToString(leftRaw[:]), hex.EncodeToString(rightRaw[:])}, now)
	if err != nil {
		t.Fatalf("BuildMerkleBatch(2): %v", err)
	}
	if batch2.MerkleRoot != nodeDomainHash {
		t.Fatalf("expected 2-leaf Merkle root to equal HashMerkleNode(left, right)")
	}
	if leafDomainHash == batch2.MerkleRoot {
		t.Fatalf("forged leaf hash matched internal node root")
	}
}

func TestVerifyFullAttestation_L2AnchorAndReplayRejection(t *testing.T) {
	seed := sha256.Sum256([]byte("anchor-replay-seed"))
	priv := ed25519.NewKeyFromSeed(seed[:])
	now := time.Date(2026, 12, 29, 14, 0, 0, 0, time.UTC)

	receipts := make([]ExecutionReceiptV1, 5)
	leaves := make([]string, 5)
	for i := range receipts {
		in := sampleReceiptInput()
		in.SourceID = fmt.Sprintf("exp_batch_%02d", i)
		in.Now = now
		r, err := SignExecutionReceiptWithKey(priv, in)
		if err != nil {
			t.Fatalf("sign receipt %d: %v", i, err)
		}
		receipts[i] = r
		leaves[i] = r.LeafHash
	}

	batch, err := BuildMerkleBatch(leaves, now)
	if err != nil {
		t.Fatalf("BuildMerkleBatch: %v", err)
	}

	targetIdx := 2
	targetReceipt := receipts[targetIdx]
	targetProof := batch.Proofs[targetIdx]

	validAnchor := AnchorCommitment{
		AnchorID:    "anc_01JTEST0001",
		ChainName:   "base",
		Network:     "sepolia",
		MerkleRoot:  batch.MerkleRoot,
		LeafCount:   batch.LeafCount,
		BlockNumber: 19283746,
		TxHash:      "0x" + strings.Repeat("d", 64),
		AnchoredAt:  now.Format(time.RFC3339),
	}

	// 1. Anchored receipt with fresh nonce -> full pass!
	seenNonces := map[string]bool{}
	report := VerifyFullAttestation(targetReceipt, &targetProof, &validAnchor, func(nonce string) bool {
		return seenNonces[nonce]
	})
	if !report.Valid || !report.SignatureValid || !report.HashOnlyValid || !report.MetricCommitmentValid ||
		!report.LeafHashValid || !report.MerkleProofChecked || !report.MerkleProofValid || !report.AnchorMatched || !report.ReplaySafe {
		t.Fatalf("expected full VerificationReport pass, got %+v", report)
	}
	if report.Error != "" {
		t.Fatalf("expected empty Error on valid report, got %q", report.Error)
	}

	// 2. Mismatched L2 anchor root -> AnchorMatched=false, Valid=false.
	badAnchor := validAnchor
	badAnchor.MerkleRoot = flipFirstHexBit(validAnchor.MerkleRoot)
	badAnchorReport := VerifyFullAttestation(targetReceipt, &targetProof, &badAnchor, nil)
	if badAnchorReport.Valid || badAnchorReport.AnchorMatched {
		t.Fatalf("expected AnchorMatched=false and Valid=false on mismatched root, got %+v", badAnchorReport)
	}
	if !badAnchorReport.SignatureValid || !badAnchorReport.MerkleProofValid {
		t.Fatalf("expected signature and proof to remain valid when only anchor root mismatches: %+v", badAnchorReport)
	}

	// 3. Replay detection -> ReplaySafe=false, Valid=false.
	seenNonces[targetReceipt.ReceiptNonce] = true
	replayReport := VerifyFullAttestation(targetReceipt, &targetProof, &validAnchor, func(nonce string) bool {
		return seenNonces[nonce]
	})
	if replayReport.Valid || replayReport.ReplaySafe {
		t.Fatalf("expected ReplaySafe=false and Valid=false on replayed nonce, got %+v", replayReport)
	}
	if !strings.Contains(replayReport.Error, ErrAttestationReplayDetected.Error()) {
		t.Fatalf("expected replay error in report, got %q", replayReport.Error)
	}

	// 4. Proof belonging to a different receipt leaf must be rejected.
	wrongProof := batch.Proofs[0]
	wrongProofReport := VerifyFullAttestation(targetReceipt, &wrongProof, &validAnchor, nil)
	if wrongProofReport.Valid || wrongProofReport.MerkleProofValid || wrongProofReport.AnchorMatched {
		t.Fatalf("expected mismatched leaf proof to fail verification, got %+v", wrongProofReport)
	}
}

func TestPrepareAttestationEgress_Row27DefaultOFFAndConsent(t *testing.T) {
	ctx := context.Background()
	audit := &memoryAuditRecorder{}
	gate := egress.NewGate(audit, nil, nil)

	seed := sha256.Sum256([]byte("egress-row27-seed"))
	priv := ed25519.NewKeyFromSeed(seed[:])
	receipt, err := SignExecutionReceiptWithKey(priv, sampleReceiptInput())
	if err != nil {
		t.Fatalf("SignExecutionReceiptWithKey: %v", err)
	}

	// 1. Default OFF (optInEnabled=false) -> ErrContributionDisabled + audit row.
	if _, err := PrepareAttestationEgress(ctx, gate, receipt, false, true); !errors.Is(err, egress.ErrContributionDisabled) {
		t.Fatalf("expected egress.ErrContributionDisabled when opt-in is OFF, got %v", err)
	}
	if audit.count() != 1 || !strings.HasPrefix(audit.last().Outcome, "deny:") {
		t.Fatalf("expected deny audit row for opt-in OFF, got count=%d last=%+v", audit.count(), audit.last())
	}

	// 2. Opt-in ON but missing explicit author confirmation -> ErrConsentRequired + audit row.
	if _, err := PrepareAttestationEgress(ctx, gate, receipt, true, false); !errors.Is(err, egress.ErrConsentRequired) {
		t.Fatalf("expected egress.ErrConsentRequired when authorConfirmed=false, got %v", err)
	}
	if audit.count() != 2 || !strings.HasPrefix(audit.last().Outcome, "deny:") {
		t.Fatalf("expected deny audit row for missing consent, got count=%d last=%+v", audit.count(), audit.last())
	}

	// 3. Tampered receipt rejected BEFORE reaching egress gate (fail closed).
	tampered := receipt
	tampered.SignatureHex = flipFirstHexBit(tampered.SignatureHex)
	if _, err := PrepareAttestationEgress(ctx, gate, tampered, true, true); !errors.Is(err, ErrInvalidAttestationSignature) {
		t.Fatalf("expected ErrInvalidAttestationSignature for tampered receipt, got %v", err)
	}
	if audit.count() != 2 {
		t.Fatalf("expected fail-closed pre-verification to reject before egress audit, got count=%d", audit.count())
	}

	// 4. Opt-in ON + explicit author confirmation -> Row 27 PASS + allow_consent audit row.
	prepared, err := PrepareAttestationEgress(ctx, gate, receipt, true, true)
	if err != nil {
		t.Fatalf("PrepareAttestationEgress valid: %v", err)
	}
	if prepared.Eval.Row != 27 || prepared.Eval.Decision != egress.DecisionAllowConsent {
		t.Fatalf("expected Row 27 DecisionAllowConsent, got %+v", prepared.Eval)
	}
	if prepared.AuditID == "" || prepared.AuditSeq != 3 || audit.count() != 3 {
		t.Fatalf("expected recorded audit entry seq=3, got id=%q seq=%d count=%d", prepared.AuditID, prepared.AuditSeq, audit.count())
	}
	if !strings.HasPrefix(audit.last().Outcome, "allow_consent:") {
		t.Fatalf("expected allow_consent audit outcome, got %q", audit.last().Outcome)
	}
	if audit.last().Destination != "zoorompt-attestation" || audit.last().Target != "attestation:"+receipt.ReceiptID {
		t.Fatalf("unexpected audit metadata: %+v", audit.last())
	}
}
