// Package attest implements pure-Go cryptographic proof-of-execution attestation (F-56, D-26).
//
// Security invariants enforced here:
//   - N-06: Pure Go stdlib cryptography only (Ed25519 + SHA-256 + RFC 6962 Merkle trees); zero CGo.
//   - N-08: Signing private seed lives strictly inside the non-synced OS keychain (secrets.AttestationSigningKey)
//     and is NEVER returned in SigningIdentity, receipts, logs, error messages, SQLite, or JSON.
//   - D-26 / RT-12: Receipts contain strictly hash-only commitments (never raw prompts, never secrets),
//     unconditionally reject local-only data and fake_runner executions, use a single-use random 32-byte
//     salt for irreversible prompt commitments, truncate timestamps to 15-minute UTC buckets, and enforce
//     Row 27 opt-in + author consent via internal/egress.
package attest

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	// SchemaVersionV1 is the canonical wire schema identifier for ExecutionReceiptV1.
	SchemaVersionV1 = "execution_receipt_v1"
	// AlgorithmEd25519 is the pure-Go signature algorithm used for execution receipts.
	AlgorithmEd25519 = "ed25519"

	signingSeedPrefix = "ed25519-seed-v1:"
	merkleLeafPrefix  = byte(0x00)
	merkleNodePrefix  = byte(0x01)
	maxSlugLength     = 80
	emptyContextTag   = "empty-context"
	timestampBucket   = 15 * time.Minute
)

var (
	// ErrInvalidAttestationPayload indicates malformed, tampered, or out-of-policy receipt fields.
	ErrInvalidAttestationPayload = errors.New("invalid attestation payload")
	// ErrInvalidAttestationSignature indicates an invalid Ed25519 signature or mismatched key fingerprint.
	ErrInvalidAttestationSignature = errors.New("invalid attestation signature")
	// ErrFakeRunnerForbidden indicates an attempt to attest or verify a synthetic fake_runner execution.
	ErrFakeRunnerForbidden = errors.New("fake_runner is forbidden for execution attestation")
	// ErrLocalOnlyForbidden indicates an attempt to attest or export a local-only data class object.
	ErrLocalOnlyForbidden = errors.New("local-only data class is forbidden for execution attestation")
	// ErrAttestationReplayDetected indicates a previously observed receiptNonce was replayed.
	ErrAttestationReplayDetected = errors.New("attestation replay detected")
	// ErrInvalidMerkleProof indicates a malformed or failing RFC 6962 Merkle inclusion proof.
	ErrInvalidMerkleProof = errors.New("invalid merkle inclusion proof")
	// ErrAnchorRootMismatch indicates a receipt proof root does not match the L2 anchor commitment.
	ErrAnchorRootMismatch = errors.New("merkle root does not match anchor commitment")
	// ErrPlaintextSecretDetected indicates INF-15 secret scanning matched a live credential in the receipt.
	ErrPlaintextSecretDetected = errors.New("potential live secret detected in attestation payload")
)

var signingKeyMu sync.Mutex

// SigningIdentity describes the public Ed25519 attestation signing key status.
// It NEVER holds or serializes private key material (N-08).
type SigningIdentity struct {
	Configured           bool   `json:"configured"`
	Algorithm            string `json:"algorithm"`
	KeychainSlot         string `json:"keychainSlot"`
	PublicKeyHex         string `json:"publicKeyHex"`
	PublicKeyFingerprint string `json:"publicKeyFingerprint"`
}

// ExecutionMetrics captures bounded, hash-committed evaluation statistics.
type ExecutionMetrics struct {
	Score         float64 `json:"score"`
	PassRate      float64 `json:"passRate"`
	TokenCount    int     `json:"tokenCount"`
	RunsCompleted int     `json:"runsCompleted"`
	CILow         float64 `json:"ciLow"`
	CIHigh        float64 `json:"ciHigh"`
}

// ReceiptInput carries local execution inputs used to construct a hash-only ExecutionReceiptV1.
// PromptBytes is never serialized and is committed strictly via a discarded random 32-byte salt.
type ReceiptInput struct {
	SourceKind           string           `json:"sourceKind"`
	SourceID             string           `json:"sourceId"`
	DataClass            store.DataClass  `json:"dataClass"`
	RunnerKind           string           `json:"runnerKind"`
	ModelFamily          string           `json:"modelFamily"`
	PromptBytes          []byte           `json:"-"`
	EnvironmentCanonical string           `json:"environmentCanonical,omitempty"`
	ContextTurnHashes    []string         `json:"contextTurnHashes,omitempty"`
	VerdictCanonical     string           `json:"verdictCanonical,omitempty"`
	Metrics              ExecutionMetrics `json:"metrics"`
	Now                  time.Time        `json:"-"`
}

// ExecutionReceiptV1 is a self-contained, hash-only, Ed25519-signed proof-of-execution commitment.
type ExecutionReceiptV1 struct {
	SchemaVersion          string           `json:"schemaVersion"`
	ReceiptID              string           `json:"receiptId"`
	SourceKind             string           `json:"sourceKind"`
	SourceID               string           `json:"sourceId"`
	DataClass              string           `json:"dataClass"`
	RunnerKind             string           `json:"runnerKind"`
	ModelFamily            string           `json:"modelFamily"`
	SaltedPromptCommitment string           `json:"saltedPromptCommitment"`
	EnvironmentHash        string           `json:"environmentHash"`
	ContextMerkleRoot      string           `json:"contextMerkleRoot"`
	VerdictHash            string           `json:"verdictHash"`
	MetricCommitment       string           `json:"metricCommitment"`
	Metrics                ExecutionMetrics `json:"metrics"`
	ReceiptNonce           string           `json:"receiptNonce"`
	TimestampBucket        string           `json:"timestampBucket"`
	LeafHash               string           `json:"leafHash"`
	PublicKeyHex           string           `json:"publicKeyHex"`
	PublicKeyFingerprint   string           `json:"publicKeyFingerprint"`
	SignatureHex           string           `json:"signatureHex"`
}

// canonicalReceiptBody is the exact deterministic JSON structure hashed into LeafHash
// and signed with Ed25519. Struct field order is fixed and contains no maps.
type canonicalReceiptBody struct {
	SchemaVersion          string           `json:"schemaVersion"`
	ReceiptID              string           `json:"receiptId"`
	SourceKind             string           `json:"sourceKind"`
	SourceID               string           `json:"sourceId"`
	DataClass              string           `json:"dataClass"`
	RunnerKind             string           `json:"runnerKind"`
	ModelFamily            string           `json:"modelFamily"`
	SaltedPromptCommitment string           `json:"saltedPromptCommitment"`
	EnvironmentHash        string           `json:"environmentHash"`
	ContextMerkleRoot      string           `json:"contextMerkleRoot"`
	VerdictHash            string           `json:"verdictHash"`
	MetricCommitment       string           `json:"metricCommitment"`
	Metrics                ExecutionMetrics `json:"metrics"`
	ReceiptNonce           string           `json:"receiptNonce"`
	TimestampBucket        string           `json:"timestampBucket"`
	PublicKeyHex           string           `json:"publicKeyHex"`
	PublicKeyFingerprint   string           `json:"publicKeyFingerprint"`
}

// MerkleInclusionProof proves membership of LeafHash in a Merkle batch root under RFC 6962 domain separation.
type MerkleInclusionProof struct {
	LeafHash      string   `json:"leafHash"`
	LeafIndex     int      `json:"leafIndex"`
	TreeSize      int      `json:"treeSize"`
	AuditPath     []string `json:"auditPath"`
	SiblingsRight []bool   `json:"siblingsRight"`
	MerkleRoot    string   `json:"merkleRoot"`
}

// MerkleBatch holds the computed root and per-leaf inclusion proofs for an ordered batch of leaf hashes.
type MerkleBatch struct {
	MerkleRoot string                 `json:"merkleRoot"`
	LeafCount  int                    `json:"leafCount"`
	ComputedAt string                 `json:"computedAt"`
	Proofs     []MerkleInclusionProof `json:"proofs"`
}

// AnchorCommitment records a server-batched 32-byte Merkle root anchored on a transparency log / L2 chain.
type AnchorCommitment struct {
	AnchorID    string `json:"anchorId"`
	ChainName   string `json:"chainName"`
	Network     string `json:"network"`
	MerkleRoot  string `json:"merkleRoot"`
	LeafCount   int    `json:"leafCount"`
	BlockNumber int64  `json:"blockNumber"`
	TxHash      string `json:"txHash"`
	AnchoredAt  string `json:"anchoredAt"`
}

// VerificationReport summarizes offline verification across signature, commitments, Merkle proof, anchor, and replay checks.
type VerificationReport struct {
	Valid                 bool   `json:"valid"`
	SignatureValid        bool   `json:"signatureValid"`
	HashOnlyValid         bool   `json:"hashOnlyValid"`
	MetricCommitmentValid bool   `json:"metricCommitmentValid"`
	LeafHashValid         bool   `json:"leafHashValid"`
	MerkleProofChecked    bool   `json:"merkleProofChecked"`
	MerkleProofValid      bool   `json:"merkleProofValid"`
	AnchorMatched         bool   `json:"anchorMatched"`
	ReplaySafe            bool   `json:"replaySafe"`
	PublicKeyFingerprint  string `json:"publicKeyFingerprint"`
	LeafHash              string `json:"leafHash"`
	Error                 string `json:"error,omitempty"`
}

// PublicKeyFingerprint returns the 16-hex prefix of SHA-256(pubKeyBytes).
func PublicKeyFingerprint(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8])
}

func identityFromPublicKey(pub ed25519.PublicKey) SigningIdentity {
	return SigningIdentity{
		Configured:           true,
		Algorithm:            AlgorithmEd25519,
		KeychainSlot:         string(secrets.AttestationSigningKey),
		PublicKeyHex:         hex.EncodeToString(pub),
		PublicKeyFingerprint: PublicKeyFingerprint(pub),
	}
}

func unconfiguredIdentity() SigningIdentity {
	return SigningIdentity{
		Configured:   false,
		Algorithm:    AlgorithmEd25519,
		KeychainSlot: string(secrets.AttestationSigningKey),
	}
}

func decodeEd25519Seed(raw []byte) ([]byte, error) {
	// Accept 32-byte raw seeds transparently (rescues legacy bare-hex seeds if macOS
	// `security find-generic-password -w` hex-decoding was triggered on pure-hex ASCII).
	if len(raw) == ed25519.SeedSize {
		seed := make([]byte, ed25519.SeedSize)
		copy(seed, raw)
		return seed, nil
	}
	trimmed := strings.ToLower(strings.TrimSpace(string(raw)))
	trimmed = strings.TrimPrefix(trimmed, signingSeedPrefix)
	if !isStrictLowerHex(trimmed, ed25519.SeedSize*2) {
		return nil, errors.New("stored attestation signing key seed is malformed")
	}
	seed, err := hex.DecodeString(trimmed)
	if err != nil || len(seed) != ed25519.SeedSize {
		return nil, errors.New("stored attestation signing key seed is malformed")
	}
	return seed, nil
}

// LoadSigningIdentity checks whether secrets.AttestationSigningKey exists in the non-synced keychain
// and returns its public identity metadata without ever exposing private key material (N-08).
func LoadSigningIdentity(ctx context.Context, sec *secrets.Store) (SigningIdentity, error) {
	if sec == nil {
		return unconfiguredIdentity(), errors.New("secrets store is required for attestation signing identity")
	}
	val, err := sec.Get(ctx, secrets.AttestationSigningKey)
	if err != nil {
		if errors.Is(err, osx.ErrSecretNotFound) {
			return unconfiguredIdentity(), nil
		}
		return unconfiguredIdentity(), fmt.Errorf("read attestation signing key from keychain: %w", err)
	}
	raw := val.Reveal()
	defer clear(raw)

	seed, err := decodeEd25519Seed(raw)
	if err != nil {
		return unconfiguredIdentity(), err
	}
	defer clear(seed)

	priv := ed25519.NewKeyFromSeed(seed)
	defer clear(priv)

	pub := make(ed25519.PublicKey, ed25519.PublicKeySize)
	copy(pub, priv.Public().(ed25519.PublicKey))
	return identityFromPublicKey(pub), nil
}

// LoadOrCreateSigningKey loads the Ed25519 32-byte seed from secrets.AttestationSigningKey in the
// non-synced OS keychain, or generates and persists a new cryptographic seed if none exists yet (N-08).
// Private key bytes are never written to disk, SQLite, or logs.
func LoadOrCreateSigningKey(ctx context.Context, sec *secrets.Store) (ed25519.PrivateKey, SigningIdentity, error) {
	if sec == nil {
		return nil, unconfiguredIdentity(), errors.New("secrets store is required for attestation signing key")
	}

	signingKeyMu.Lock()
	defer signingKeyMu.Unlock()

	val, getErr := sec.Get(ctx, secrets.AttestationSigningKey)
	if getErr == nil {
		raw := val.Reveal()
		defer clear(raw)

		seed, err := decodeEd25519Seed(raw)
		if err != nil {
			return nil, unconfiguredIdentity(), err
		}
		defer clear(seed)

		priv := ed25519.NewKeyFromSeed(seed)
		pub := priv.Public().(ed25519.PublicKey)
		return priv, identityFromPublicKey(pub), nil
	}
	if !errors.Is(getErr, osx.ErrSecretNotFound) {
		return nil, unconfiguredIdentity(), fmt.Errorf("read attestation signing key from keychain: %w", getErr)
	}

	seed := make([]byte, ed25519.SeedSize)
	if _, err := rand.Read(seed); err != nil {
		return nil, unconfiguredIdentity(), fmt.Errorf("generate ed25519 attestation seed: %w", err)
	}
	defer clear(seed)

	seedEncoded := []byte(signingSeedPrefix + hex.EncodeToString(seed))
	defer clear(seedEncoded)

	if err := sec.Set(ctx, secrets.AttestationSigningKey, secrets.NewValue(seedEncoded)); err != nil {
		return nil, unconfiguredIdentity(), fmt.Errorf("store attestation signing key in keychain: %w", err)
	}

	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	return priv, identityFromPublicKey(pub), nil
}

// HashMerkleLeaf computes the RFC 6962 domain-separated leaf hash SHA256(0x00 || data) as lowercase 64-hex.
func HashMerkleLeaf(data []byte) string {
	h := sha256.New()
	_, _ = h.Write([]byte{merkleLeafPrefix})
	_, _ = h.Write(data)
	return hex.EncodeToString(h.Sum(nil))
}

// HashMerkleNode computes the RFC 6962 domain-separated internal node hash SHA256(0x01 || left || right).
func HashMerkleNode(left, right []byte) []byte {
	h := sha256.New()
	_, _ = h.Write([]byte{merkleNodePrefix})
	_, _ = h.Write(left)
	_, _ = h.Write(right)
	return h.Sum(nil)
}

// ComputeMetricCommitment validates m and returns SHA256(canonicalMetricsJSON) as lowercase 64-hex.
func ComputeMetricCommitment(m ExecutionMetrics) (string, error) {
	if err := validateMetrics(m); err != nil {
		return "", err
	}
	norm := normalizeMetrics(m)
	b, err := json.Marshal(norm)
	if err != nil {
		return "", fmt.Errorf("%w: marshal metrics: %v", ErrInvalidAttestationPayload, err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// SignExecutionReceipt loads or creates the Keychain Ed25519 signing key and produces a signed hash-only ExecutionReceiptV1.
func SignExecutionReceipt(ctx context.Context, sec *secrets.Store, in ReceiptInput) (ExecutionReceiptV1, error) {
	priv, _, err := LoadOrCreateSigningKey(ctx, sec)
	if err != nil {
		return ExecutionReceiptV1{}, err
	}
	defer clear(priv)
	return SignExecutionReceiptWithKey(priv, in)
}

// SignExecutionReceiptWithKey signs an ExecutionReceiptV1 using an explicit Ed25519 private key.
// It enforces all hash-only, data-class, runner-kind, and secret-free invariants before returning.
func SignExecutionReceiptWithKey(priv ed25519.PrivateKey, in ReceiptInput) (ExecutionReceiptV1, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return ExecutionReceiptV1{}, fmt.Errorf("%w: invalid ed25519 private key size", ErrInvalidAttestationSignature)
	}
	if err := validateDataClass(string(in.DataClass)); err != nil {
		return ExecutionReceiptV1{}, err
	}
	if err := validateRunnerKind(in.RunnerKind); err != nil {
		return ExecutionReceiptV1{}, err
	}
	if !isAllowedSourceKind(in.SourceKind) {
		return ExecutionReceiptV1{}, fmt.Errorf("%w: unsupported sourceKind %q", ErrInvalidAttestationPayload, in.SourceKind)
	}
	if !isSafeBoundedSlug(in.SourceID, maxSlugLength) {
		return ExecutionReceiptV1{}, fmt.Errorf("%w: invalid sourceId", ErrInvalidAttestationPayload)
	}
	if !isSafeBoundedSlug(in.ModelFamily, maxSlugLength) {
		return ExecutionReceiptV1{}, fmt.Errorf("%w: invalid modelFamily", ErrInvalidAttestationPayload)
	}
	if err := validateMetrics(in.Metrics); err != nil {
		return ExecutionReceiptV1{}, err
	}

	normMetrics := normalizeMetrics(in.Metrics)
	metricCommitment, err := ComputeMetricCommitment(normMetrics)
	if err != nil {
		return ExecutionReceiptV1{}, err
	}

	// Single-use random 32-byte salt ensures irreversible prompt commitment even for low-entropy prompts.
	// Salt is discarded immediately and NEVER embedded in ExecutionReceiptV1.
	salt := make([]byte, 32)
	if _, err := rand.Read(salt); err != nil {
		return ExecutionReceiptV1{}, fmt.Errorf("generate prompt commitment salt: %w", err)
	}
	promptHasher := sha256.New()
	_, _ = promptHasher.Write(salt)
	_, _ = promptHasher.Write(in.PromptBytes)
	clear(salt)
	saltedPromptCommitment := hex.EncodeToString(promptHasher.Sum(nil))

	envSum := sha256.Sum256([]byte(in.EnvironmentCanonical))
	envHash := hex.EncodeToString(envSum[:])

	verdictSum := sha256.Sum256([]byte(in.VerdictCanonical))
	verdictHash := hex.EncodeToString(verdictSum[:])

	now := in.Now
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	tsBucket := now.Truncate(timestampBucket).Format(time.RFC3339)

	contextRoot, err := computeContextMerkleRoot(in.ContextTurnHashes, now)
	if err != nil {
		return ExecutionReceiptV1{}, err
	}

	receiptIDBytes := make([]byte, 16)
	if _, err := rand.Read(receiptIDBytes); err != nil {
		return ExecutionReceiptV1{}, fmt.Errorf("generate receipt id: %w", err)
	}
	receiptID := "att_" + hex.EncodeToString(receiptIDBytes)

	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return ExecutionReceiptV1{}, fmt.Errorf("generate receipt nonce: %w", err)
	}
	receiptNonce := hex.EncodeToString(nonceBytes)

	pub := priv.Public().(ed25519.PublicKey)
	pubHex := hex.EncodeToString(pub)
	pubFP := PublicKeyFingerprint(pub)

	body := canonicalReceiptBody{
		SchemaVersion:          SchemaVersionV1,
		ReceiptID:              receiptID,
		SourceKind:             in.SourceKind,
		SourceID:               in.SourceID,
		DataClass:              string(in.DataClass),
		RunnerKind:             in.RunnerKind,
		ModelFamily:            in.ModelFamily,
		SaltedPromptCommitment: saltedPromptCommitment,
		EnvironmentHash:        envHash,
		ContextMerkleRoot:      contextRoot,
		VerdictHash:            verdictHash,
		MetricCommitment:       metricCommitment,
		Metrics:                normMetrics,
		ReceiptNonce:           receiptNonce,
		TimestampBucket:        tsBucket,
		PublicKeyHex:           pubHex,
		PublicKeyFingerprint:   pubFP,
	}
	canonicalBodyBytes, err := json.Marshal(body)
	if err != nil {
		return ExecutionReceiptV1{}, fmt.Errorf("%w: marshal canonical body: %v", ErrInvalidAttestationPayload, err)
	}

	leafHash := HashMerkleLeaf(canonicalBodyBytes)
	sig := ed25519.Sign(priv, canonicalBodyBytes)

	receipt := ExecutionReceiptV1{
		SchemaVersion:          body.SchemaVersion,
		ReceiptID:              body.ReceiptID,
		SourceKind:             body.SourceKind,
		SourceID:               body.SourceID,
		DataClass:              body.DataClass,
		RunnerKind:             body.RunnerKind,
		ModelFamily:            body.ModelFamily,
		SaltedPromptCommitment: body.SaltedPromptCommitment,
		EnvironmentHash:        body.EnvironmentHash,
		ContextMerkleRoot:      body.ContextMerkleRoot,
		VerdictHash:            body.VerdictHash,
		MetricCommitment:       body.MetricCommitment,
		Metrics:                body.Metrics,
		ReceiptNonce:           body.ReceiptNonce,
		TimestampBucket:        body.TimestampBucket,
		LeafHash:               leafHash,
		PublicKeyHex:           body.PublicKeyHex,
		PublicKeyFingerprint:   body.PublicKeyFingerprint,
		SignatureHex:           hex.EncodeToString(sig),
	}

	if err := VerifyExecutionReceipt(receipt); err != nil {
		return ExecutionReceiptV1{}, err
	}
	return receipt, nil
}

// VerifyHashOnlyAttestationPayload validates all structural, policy, hash-only, commitment,
// and INF-15 secret-scan invariants on an ExecutionReceiptV1 without checking the signature.
func VerifyHashOnlyAttestationPayload(r ExecutionReceiptV1) error {
	if r.SchemaVersion != SchemaVersionV1 {
		return fmt.Errorf("%w: unsupported schemaVersion %q", ErrInvalidAttestationPayload, r.SchemaVersion)
	}
	if !isAllowedSourceKind(r.SourceKind) {
		return fmt.Errorf("%w: unsupported sourceKind %q", ErrInvalidAttestationPayload, r.SourceKind)
	}
	if err := validateDataClass(r.DataClass); err != nil {
		return err
	}
	if err := validateRunnerKind(r.RunnerKind); err != nil {
		return err
	}
	if !isSafeBoundedSlug(r.ReceiptID, maxSlugLength) {
		return fmt.Errorf("%w: invalid receiptId", ErrInvalidAttestationPayload)
	}
	if !isSafeBoundedSlug(r.SourceID, maxSlugLength) {
		return fmt.Errorf("%w: invalid sourceId", ErrInvalidAttestationPayload)
	}
	if !isSafeBoundedSlug(r.ModelFamily, maxSlugLength) {
		return fmt.Errorf("%w: invalid modelFamily", ErrInvalidAttestationPayload)
	}

	for name, val := range map[string]string{
		"saltedPromptCommitment": r.SaltedPromptCommitment,
		"environmentHash":        r.EnvironmentHash,
		"contextMerkleRoot":      r.ContextMerkleRoot,
		"verdictHash":            r.VerdictHash,
		"metricCommitment":       r.MetricCommitment,
		"leafHash":               r.LeafHash,
		"publicKeyHex":           r.PublicKeyHex,
	} {
		if !isStrictLowerHex(val, 64) {
			return fmt.Errorf("%w: %s must be 64 lowercase hex characters", ErrInvalidAttestationPayload, name)
		}
	}
	if !isStrictLowerHex(r.ReceiptNonce, 32) {
		return fmt.Errorf("%w: receiptNonce must be 32 lowercase hex characters", ErrInvalidAttestationPayload)
	}
	if !isStrictLowerHex(r.PublicKeyFingerprint, 16) {
		return fmt.Errorf("%w: publicKeyFingerprint must be 16 lowercase hex characters", ErrInvalidAttestationPayload)
	}
	if !isStrictLowerHex(r.SignatureHex, 128) {
		return fmt.Errorf("%w: signatureHex must be 128 lowercase hex characters", ErrInvalidAttestationPayload)
	}

	if err := validateTimestampBucket(r.TimestampBucket); err != nil {
		return err
	}

	expectedMetricCommitment, err := ComputeMetricCommitment(r.Metrics)
	if err != nil {
		return err
	}
	if !constantTimeEqualHex(expectedMetricCommitment, r.MetricCommitment) {
		return fmt.Errorf("%w: metricCommitment mismatch", ErrInvalidAttestationPayload)
	}

	canonicalJSON, err := json.Marshal(r)
	if err != nil {
		return fmt.Errorf("%w: marshal receipt: %v", ErrInvalidAttestationPayload, err)
	}
	if findings := egress.ScanSecrets(canonicalJSON); len(findings) > 0 {
		return fmt.Errorf("%w: INF-15 secret scan matched %d pattern(s)", ErrPlaintextSecretDetected, len(findings))
	}
	return nil
}

// VerifyExecutionReceipt performs full offline cryptographic verification of an ExecutionReceiptV1:
// hash-only validation, key fingerprint binding, canonical LeafHash check, and Ed25519 signature verification.
func VerifyExecutionReceipt(r ExecutionReceiptV1) error {
	if err := VerifyHashOnlyAttestationPayload(r); err != nil {
		return err
	}

	pubBytes, err := hex.DecodeString(r.PublicKeyHex)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: malformed public key", ErrInvalidAttestationSignature)
	}
	expectedFP := PublicKeyFingerprint(ed25519.PublicKey(pubBytes))
	if !constantTimeEqualHex(expectedFP, r.PublicKeyFingerprint) {
		return fmt.Errorf("%w: publicKeyFingerprint mismatch", ErrInvalidAttestationSignature)
	}

	canonicalBodyBytes, err := marshalCanonicalBody(r)
	if err != nil {
		return err
	}
	expectedLeaf := HashMerkleLeaf(canonicalBodyBytes)
	if !constantTimeEqualHex(expectedLeaf, r.LeafHash) {
		return fmt.Errorf("%w: leafHash mismatch", ErrInvalidAttestationPayload)
	}

	sigBytes, err := hex.DecodeString(r.SignatureHex)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return fmt.Errorf("%w: malformed signature", ErrInvalidAttestationSignature)
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), canonicalBodyBytes, sigBytes) {
		return ErrInvalidAttestationSignature
	}
	return nil
}

// BuildMerkleBatch constructs an RFC 6962 domain-separated, odd-promoted binary Merkle tree over leafHashes
// and generates a verifiable MerkleInclusionProof for every leaf index in [0, len(leafHashes)).
func BuildMerkleBatch(leafHashes []string, now time.Time) (MerkleBatch, error) {
	if len(leafHashes) == 0 {
		return MerkleBatch{}, fmt.Errorf("%w: at least one leaf hash is required", ErrInvalidMerkleProof)
	}

	treeSize := len(leafHashes)
	level0 := make([][]byte, treeSize)
	for i, h := range leafHashes {
		if !isStrictLowerHex(h, 64) {
			return MerkleBatch{}, fmt.Errorf("%w: leaf[%d] must be 64 lowercase hex characters", ErrInvalidMerkleProof, i)
		}
		raw, err := hex.DecodeString(h)
		if err != nil || len(raw) != sha256.Size {
			return MerkleBatch{}, fmt.Errorf("%w: leaf[%d] decode failed", ErrInvalidMerkleProof, i)
		}
		level0[i] = raw
	}

	levels := [][][]byte{level0}
	cur := level0
	for len(cur) > 1 {
		next := make([][]byte, 0, (len(cur)+1)/2)
		for i := 0; i < len(cur); i += 2 {
			if i+1 < len(cur) {
				next = append(next, HashMerkleNode(cur[i], cur[i+1]))
			} else {
				// Odd-node promotion (never duplicate tail node; immune to CVE-2012-2459).
				cp := make([]byte, len(cur[i]))
				copy(cp, cur[i])
				next = append(next, cp)
			}
		}
		levels = append(levels, next)
		cur = next
	}

	rootHex := hex.EncodeToString(cur[0])
	proofs := make([]MerkleInclusionProof, treeSize)

	for leafIdx := 0; leafIdx < treeSize; leafIdx++ {
		idx := leafIdx
		auditPath := []string{}
		siblingsRight := []bool{}

		for lvl := 0; lvl < len(levels)-1; lvl++ {
			nodes := levels[lvl]
			if idx%2 == 0 {
				if idx+1 < len(nodes) {
					auditPath = append(auditPath, hex.EncodeToString(nodes[idx+1]))
					siblingsRight = append(siblingsRight, true)
				}
			} else {
				auditPath = append(auditPath, hex.EncodeToString(nodes[idx-1]))
				siblingsRight = append(siblingsRight, false)
			}
			idx /= 2
		}

		proofs[leafIdx] = MerkleInclusionProof{
			LeafHash:      leafHashes[leafIdx],
			LeafIndex:     leafIdx,
			TreeSize:      treeSize,
			AuditPath:     auditPath,
			SiblingsRight: siblingsRight,
			MerkleRoot:    rootHex,
		}
	}

	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	return MerkleBatch{
		MerkleRoot: rootHex,
		LeafCount:  treeSize,
		ComputedAt: now.Format(time.RFC3339),
		Proofs:     proofs,
	}, nil
}

// VerifyMerkleInclusionProof verifies an RFC 6962 domain-separated, odd-promoted inclusion proof in constant time.
func VerifyMerkleInclusionProof(proof MerkleInclusionProof) error {
	if proof.TreeSize < 1 || proof.LeafIndex < 0 || proof.LeafIndex >= proof.TreeSize {
		return fmt.Errorf("%w: invalid leafIndex %d for treeSize %d", ErrInvalidMerkleProof, proof.LeafIndex, proof.TreeSize)
	}
	if !isStrictLowerHex(proof.LeafHash, 64) {
		return fmt.Errorf("%w: leafHash must be 64 lowercase hex characters", ErrInvalidMerkleProof)
	}
	if !isStrictLowerHex(proof.MerkleRoot, 64) {
		return fmt.Errorf("%w: merkleRoot must be 64 lowercase hex characters", ErrInvalidMerkleProof)
	}
	if len(proof.AuditPath) != len(proof.SiblingsRight) {
		return fmt.Errorf("%w: auditPath length mismatch", ErrInvalidMerkleProof)
	}

	// Verify exact path shape for (LeafIndex, TreeSize) under odd-node promotion.
	expectedRight := expectedSiblingDirections(proof.LeafIndex, proof.TreeSize)
	if len(proof.SiblingsRight) != len(expectedRight) {
		return fmt.Errorf("%w: proof depth %d does not match expected %d", ErrInvalidMerkleProof, len(proof.SiblingsRight), len(expectedRight))
	}
	for i := range expectedRight {
		if proof.SiblingsRight[i] != expectedRight[i] {
			return fmt.Errorf("%w: sibling direction mismatch at step %d", ErrInvalidMerkleProof, i)
		}
	}

	cur, err := hex.DecodeString(proof.LeafHash)
	if err != nil || len(cur) != sha256.Size {
		return fmt.Errorf("%w: decode leafHash", ErrInvalidMerkleProof)
	}
	expectedRoot, err := hex.DecodeString(proof.MerkleRoot)
	if err != nil || len(expectedRoot) != sha256.Size {
		return fmt.Errorf("%w: decode merkleRoot", ErrInvalidMerkleProof)
	}

	for i, sibHex := range proof.AuditPath {
		if !isStrictLowerHex(sibHex, 64) {
			return fmt.Errorf("%w: auditPath[%d] must be 64 lowercase hex characters", ErrInvalidMerkleProof, i)
		}
		sib, err := hex.DecodeString(sibHex)
		if err != nil || len(sib) != sha256.Size {
			return fmt.Errorf("%w: decode auditPath[%d]", ErrInvalidMerkleProof, i)
		}
		if proof.SiblingsRight[i] {
			cur = HashMerkleNode(cur, sib)
		} else {
			cur = HashMerkleNode(sib, cur)
		}
	}

	if subtle.ConstantTimeCompare(cur, expectedRoot) != 1 {
		return fmt.Errorf("%w: computed root does not match merkleRoot", ErrInvalidMerkleProof)
	}
	return nil
}

// VerifyFullAttestation executes complete offline verification over a receipt, optional Merkle inclusion proof,
// optional L2 anchor commitment, and optional replay-nonce checker.
func VerifyFullAttestation(
	receipt ExecutionReceiptV1,
	proof *MerkleInclusionProof,
	anchor *AnchorCommitment,
	isNonceReplayed func(string) bool,
) VerificationReport {
	report := VerificationReport{
		ReplaySafe:           true,
		PublicKeyFingerprint: receipt.PublicKeyFingerprint,
		LeafHash:             receipt.LeafHash,
	}

	setErr := func(err error) {
		if err != nil && report.Error == "" {
			report.Error = err.Error()
		}
	}

	if expectedMetric, err := ComputeMetricCommitment(receipt.Metrics); err == nil &&
		isStrictLowerHex(receipt.MetricCommitment, 64) &&
		constantTimeEqualHex(expectedMetric, receipt.MetricCommitment) {
		report.MetricCommitmentValid = true
	}

	if err := VerifyHashOnlyAttestationPayload(receipt); err != nil {
		setErr(err)
	} else {
		report.HashOnlyValid = true
	}

	canonicalBodyBytes, bodyErr := marshalCanonicalBody(receipt)
	if bodyErr == nil {
		expectedLeaf := HashMerkleLeaf(canonicalBodyBytes)
		if isStrictLowerHex(receipt.LeafHash, 64) && constantTimeEqualHex(expectedLeaf, receipt.LeafHash) {
			report.LeafHashValid = true
		} else {
			setErr(fmt.Errorf("%w: leafHash mismatch", ErrInvalidAttestationPayload))
		}

		if isStrictLowerHex(receipt.PublicKeyHex, 64) &&
			isStrictLowerHex(receipt.PublicKeyFingerprint, 16) &&
			isStrictLowerHex(receipt.SignatureHex, 128) {
			pubBytes, pubErr := hex.DecodeString(receipt.PublicKeyHex)
			sigBytes, sigErr := hex.DecodeString(receipt.SignatureHex)
			if pubErr == nil && len(pubBytes) == ed25519.PublicKeySize &&
				sigErr == nil && len(sigBytes) == ed25519.SignatureSize &&
				constantTimeEqualHex(PublicKeyFingerprint(ed25519.PublicKey(pubBytes)), receipt.PublicKeyFingerprint) &&
				ed25519.Verify(ed25519.PublicKey(pubBytes), canonicalBodyBytes, sigBytes) {
				report.SignatureValid = true
			} else {
				setErr(ErrInvalidAttestationSignature)
			}
		} else {
			setErr(ErrInvalidAttestationSignature)
		}
	} else {
		setErr(bodyErr)
	}

	if isNonceReplayed != nil && isNonceReplayed(receipt.ReceiptNonce) {
		report.ReplaySafe = false
		setErr(ErrAttestationReplayDetected)
	}

	if proof != nil {
		report.MerkleProofChecked = true
		if !isStrictLowerHex(receipt.LeafHash, 64) || !constantTimeEqualHex(proof.LeafHash, receipt.LeafHash) {
			setErr(fmt.Errorf("%w: proof leafHash does not match receipt leafHash", ErrInvalidMerkleProof))
		} else if err := VerifyMerkleInclusionProof(*proof); err != nil {
			setErr(err)
		} else {
			report.MerkleProofValid = true
		}
	}

	if anchor != nil {
		if proof == nil || !report.MerkleProofValid {
			setErr(fmt.Errorf("%w: valid Merkle inclusion proof required to match anchor", ErrAnchorRootMismatch))
		} else if !isStrictLowerHex(anchor.MerkleRoot, 64) ||
			!constantTimeEqualHex(proof.MerkleRoot, anchor.MerkleRoot) ||
			(anchor.LeafCount != 0 && anchor.LeafCount != proof.TreeSize) {
			setErr(ErrAnchorRootMismatch)
		} else {
			report.AnchorMatched = true
		}
	}

	report.Valid = report.HashOnlyValid &&
		report.MetricCommitmentValid &&
		report.LeafHashValid &&
		report.SignatureValid &&
		report.ReplaySafe &&
		(proof == nil || report.MerkleProofValid) &&
		(anchor == nil || report.AnchorMatched)
	if report.Valid {
		report.Error = ""
	}
	return report
}

// PrepareAttestationEgress enforces fail-closed offline verification of receipt and routes the
// canonical hash-only JSON payload through Row 27 (DestAttestation, PurposeAttest) of internal/egress.Gate.
func PrepareAttestationEgress(
	ctx context.Context,
	gate *egress.Gate,
	receipt ExecutionReceiptV1,
	optInEnabled, authorConfirmed bool,
) (egress.PreparedTransfer, error) {
	if gate == nil {
		return egress.PreparedTransfer{}, errors.New("egress gate is required for attestation egress")
	}
	if err := VerifyExecutionReceipt(receipt); err != nil {
		return egress.PreparedTransfer{}, err
	}

	rawBytes, err := json.Marshal(receipt)
	if err != nil {
		return egress.PreparedTransfer{}, fmt.Errorf("%w: marshal receipt: %v", ErrInvalidAttestationPayload, err)
	}
	sum := sha256.Sum256(rawBytes)
	payloadSha256 := hex.EncodeToString(sum[:])

	return gate.Prepare(ctx, egress.Request{
		Actor:                       "author",
		Target:                      "attestation:" + receipt.ReceiptID,
		Destination:                 "zoorompt-attestation",
		DestKind:                    egress.DestAttestation,
		Purpose:                     egress.PurposeAttest,
		DataClass:                   store.DataClass(receipt.DataClass),
		ContributionOptInEnabled:    optInEnabled,
		AuthorConfirmedConsent:      authorConfirmed,
		AttestationHashOnlyVerified: true,
		ConsentPayloadSHA256:        payloadSha256,
		ContentType:                 "application/json",
	}, rawBytes)
}

func computeContextMerkleRoot(turnHashes []string, now time.Time) (string, error) {
	if len(turnHashes) == 0 {
		return HashMerkleLeaf([]byte(emptyContextTag)), nil
	}
	leaves := make([]string, len(turnHashes))
	for i, turn := range turnHashes {
		leaves[i] = HashMerkleLeaf([]byte(turn))
	}
	batch, err := BuildMerkleBatch(leaves, now)
	if err != nil {
		return "", err
	}
	return batch.MerkleRoot, nil
}

func marshalCanonicalBody(r ExecutionReceiptV1) ([]byte, error) {
	if err := validateMetrics(r.Metrics); err != nil {
		return nil, err
	}
	body := canonicalReceiptBody{
		SchemaVersion:          r.SchemaVersion,
		ReceiptID:              r.ReceiptID,
		SourceKind:             r.SourceKind,
		SourceID:               r.SourceID,
		DataClass:              r.DataClass,
		RunnerKind:             r.RunnerKind,
		ModelFamily:            r.ModelFamily,
		SaltedPromptCommitment: r.SaltedPromptCommitment,
		EnvironmentHash:        r.EnvironmentHash,
		ContextMerkleRoot:      r.ContextMerkleRoot,
		VerdictHash:            r.VerdictHash,
		MetricCommitment:       r.MetricCommitment,
		Metrics:                normalizeMetrics(r.Metrics),
		ReceiptNonce:           r.ReceiptNonce,
		TimestampBucket:        r.TimestampBucket,
		PublicKeyHex:           r.PublicKeyHex,
		PublicKeyFingerprint:   r.PublicKeyFingerprint,
	}
	b, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("%w: marshal canonical body: %v", ErrInvalidAttestationPayload, err)
	}
	return b, nil
}

func expectedSiblingDirections(leafIndex, treeSize int) []bool {
	var dirs []bool
	idx := leafIndex
	width := treeSize
	for width > 1 {
		if idx%2 == 0 {
			if idx+1 < width {
				dirs = append(dirs, true)
			}
		} else {
			dirs = append(dirs, false)
		}
		idx /= 2
		width = (width + 1) / 2
	}
	return dirs
}

func isAllowedSourceKind(kind string) bool {
	switch kind {
	case "experiment", "challenge_attempt", "placement_sweep":
		return true
	default:
		return false
	}
}

func validateDataClass(cls string) error {
	switch store.DataClass(cls) {
	case store.ClassShareable, store.ClassRedacted:
		return nil
	case store.ClassLocalOnly:
		return ErrLocalOnlyForbidden
	default:
		return fmt.Errorf("%w: unsupported dataClass %q", ErrInvalidAttestationPayload, cls)
	}
}

func validateRunnerKind(kind string) error {
	switch kind {
	case "deterministic_local", "real_provider", "loopback":
		return nil
	case "fake_runner":
		return ErrFakeRunnerForbidden
	default:
		return fmt.Errorf("%w: unsupported runnerKind %q", ErrInvalidAttestationPayload, kind)
	}
}

func validateMetrics(m ExecutionMetrics) error {
	for name, v := range map[string]float64{
		"score":    m.Score,
		"passRate": m.PassRate,
		"ciLow":    m.CILow,
		"ciHigh":   m.CIHigh,
	} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("%w: metric %s must be finite", ErrInvalidAttestationPayload, name)
		}
	}
	if m.Score < 0 || m.Score > 100 {
		return fmt.Errorf("%w: score out of range [0, 100]", ErrInvalidAttestationPayload)
	}
	if m.PassRate < 0 || m.PassRate > 1 {
		return fmt.Errorf("%w: passRate out of range [0, 1]", ErrInvalidAttestationPayload)
	}
	if m.CILow < 0 || m.CILow > 1 || m.CIHigh < 0 || m.CIHigh > 1 || m.CILow > m.CIHigh {
		return fmt.Errorf("%w: invalid confidence interval [ciLow, ciHigh]", ErrInvalidAttestationPayload)
	}
	if m.TokenCount < 0 {
		return fmt.Errorf("%w: tokenCount must be non-negative", ErrInvalidAttestationPayload)
	}
	if m.RunsCompleted < 0 {
		return fmt.Errorf("%w: runsCompleted must be non-negative", ErrInvalidAttestationPayload)
	}
	return nil
}

func normalizeMetrics(m ExecutionMetrics) ExecutionMetrics {
	return ExecutionMetrics{
		Score:         normalizeZero(m.Score),
		PassRate:      normalizeZero(m.PassRate),
		TokenCount:    m.TokenCount,
		RunsCompleted: m.RunsCompleted,
		CILow:         normalizeZero(m.CILow),
		CIHigh:        normalizeZero(m.CIHigh),
	}
}

func normalizeZero(v float64) float64 {
	if v == 0 {
		return 0
	}
	return v
}

func validateTimestampBucket(ts string) error {
	parsed, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		return fmt.Errorf("%w: timestampBucket must be RFC3339 UTC", ErrInvalidAttestationPayload)
	}
	utc := parsed.UTC()
	if utc.Format(time.RFC3339) != ts {
		return fmt.Errorf("%w: timestampBucket must be canonical UTC RFC3339", ErrInvalidAttestationPayload)
	}
	if !utc.Truncate(timestampBucket).Equal(utc) {
		return fmt.Errorf("%w: timestampBucket must be truncated to 15-minute UTC boundary", ErrInvalidAttestationPayload)
	}
	return nil
}

func isSafeBoundedSlug(s string, maxLen int) bool {
	if len(s) == 0 || len(s) > maxLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		// Printable ASCII without whitespace, control chars, or HTML/script metacharacters.
		if c <= 0x20 || c >= 0x7f {
			return false
		}
		switch c {
		case '<', '>', '&', '"', '\'', '`', '\\', ';':
			return false
		}
	}
	return true
}

func isStrictLowerHex(s string, exactLen int) bool {
	if len(s) != exactLen {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func constantTimeEqualHex(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
