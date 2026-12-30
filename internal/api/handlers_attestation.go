package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/attest"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	// CodePlaintextForbiddenInAttestation is returned when an attestation payload fails hash-only verification (F-56, D-26).
	CodePlaintextForbiddenInAttestation = egress.CodePlaintextForbiddenInAttestation

	attestationDefaultListLimit = 100
	attestationMaxListLimit     = 500
	attestationAttemptScanLimit = 500
	attestationMaxContextTurns  = 512
	attestationRedactorVersion  = "attestation-hash-only-v1"
)

// IssueAttestationReceiptRequest requests issuance of an Ed25519-signed, hash-only ExecutionReceiptV1 (F-56, D-26).
type IssueAttestationReceiptRequest struct {
	SourceKind string `json:"sourceKind"` // "challenge_attempt" | "experiment" | "placement_sweep"
	SourceID   string `json:"sourceId"`
}

// AttestationReceiptDTO pairs an immutable attestation_receipts row with its canonical ExecutionReceiptV1.
type AttestationReceiptDTO struct {
	ID            string                    `json:"id"`
	SchemaVersion string                    `json:"schemaVersion"`
	SourceKind    string                    `json:"sourceKind"`
	SourceID      string                    `json:"sourceId"`
	DataClass     string                    `json:"dataClass"`
	RunnerKind    string                    `json:"runnerKind"`
	AnchorStatus  string                    `json:"anchorStatus"`
	MerkleRoot    string                    `json:"merkleRoot"`
	AnchorTxHash  string                    `json:"anchorTxHash"`
	AnchorChain   string                    `json:"anchorChain"`
	CreatedAt     string                    `json:"createdAt"`
	Receipt       attest.ExecutionReceiptV1 `json:"receipt"`
}

// AttestationReceiptListResponseDTO is returned by GET /api/attestation/receipts.
type AttestationReceiptListResponseDTO struct {
	Items      []AttestationReceiptDTO `json:"items"`
	MerkleRoot string                  `json:"merkleRoot"`
	LeafCount  int                     `json:"leafCount"`
}

// BuildAttestationMerkleBatchRequest requests an RFC 6962 Merkle batch over specified or all local receipts.
type BuildAttestationMerkleBatchRequest struct {
	ReceiptIDs []string `json:"receiptIds,omitempty"`
}

// VerifyAttestationRequest asks the server to run full offline cryptographic verification over a receipt,
// optional Merkle inclusion proof, optional L2 anchor commitment, and optional local replay check.
type VerifyAttestationRequest struct {
	Receipt     attest.ExecutionReceiptV1    `json:"receipt"`
	Proof       *attest.MerkleInclusionProof `json:"proof,omitempty"`
	Anchor      *attest.AnchorCommitment     `json:"anchor,omitempty"`
	CheckReplay bool                         `json:"checkReplay,omitempty"`
}

// SubmitAttestationRequest routes a previously signed hash-only attestation receipt through Row 27 egress.
type SubmitAttestationRequest struct {
	ReceiptID              string `json:"receiptId"`
	AuthorConfirmedConsent bool   `json:"authorConfirmedConsent"`
}

type attestationAttemptDetails struct {
	Trials      int `json:"trials"`
	TrialPasses int `json:"trialPasses"`
}

type attestationChallengeEnvCanonical struct {
	ChallengeID   string `json:"challengeId"`
	Tier          string `json:"tier"`
	RunnerKind    string `json:"runnerKind"`
	EnvironmentID string `json:"environmentId"`
}

type attestationChallengeVerdictCanonical struct {
	Passed           bool    `json:"passed"`
	Score            float64 `json:"score"`
	AccuracyScore    float64 `json:"accuracyScore"`
	ConsistencyScore float64 `json:"consistencyScore"`
	EconomyScore     float64 `json:"economyScore"`
}

type attestationExperimentEnvCanonical struct {
	ExperimentID  string `json:"experimentId"`
	EnvironmentID string `json:"environmentId"`
	Runner        string `json:"runner"`
	RunnerVersion string `json:"runnerVersion"`
	Mode          string `json:"mode"`
	Model         string `json:"model"`
	Effort        string `json:"effort"`
	SettingsHash  string `json:"settingsHash"`
	OS            string `json:"os"`
}

type attestationExperimentVerdictItem struct {
	CaseID      string  `json:"caseId"`
	GraderID    string  `json:"graderId"`
	KA          int     `json:"kA"`
	NA          int     `json:"nA"`
	KB          int     `json:"kB"`
	NB          int     `json:"nB"`
	EnvFailures int     `json:"envFailures"`
	Result      string  `json:"result"`
	FisherP     float64 `json:"fisherP"`
}

type attestationExperimentVerdictCanonical struct {
	ExperimentID  string                             `json:"experimentId"`
	Status        string                             `json:"status"`
	CaseCount     int                                `json:"caseCount"`
	RunsCompleted int                                `json:"runsCompleted"`
	PassedRuns    int                                `json:"passedRuns"`
	Verdicts      []attestationExperimentVerdictItem `json:"verdicts"`
}

type attestationSweepEnvCanonical struct {
	SweepID       string `json:"sweepId"`
	BaseVersionID string `json:"baseVersionId"`
	TargetRole    string `json:"targetRole"`
	ArmsCount     int    `json:"armsCount"`
}

type attestationSweepVerdictCanonical struct {
	Status           string  `json:"status"`
	SensitivityScore float64 `json:"sensitivityScore"`
	LITMDelta        float64 `json:"litmDelta"`
	RecommendedPos   string  `json:"recommendedPos"`
}

type attestationSubmitSummary struct {
	AttestationReceiptID string `json:"attestationReceiptId"`
	OriginalSourceKind   string `json:"originalSourceKind"`
	LeafHash             string `json:"leafHash"`
	PublicKeyFingerprint string `json:"publicKeyFingerprint"`
	SchemaVersion        string `json:"schemaVersion"`
}

func (s *Server) attestationNow() time.Time {
	if s.clock != nil {
		return s.clock().UTC()
	}
	return time.Now().UTC()
}

func (s *Server) attestationNowRFC3339() string {
	return s.attestationNow().Format(time.RFC3339)
}

// GET /api/attestation/key
func (s *Server) handleGetAttestationKey(w http.ResponseWriter, r *http.Request) {
	if s.deps.Secrets == nil {
		writeJSON(w, http.StatusOK, attest.SigningIdentity{
			Configured:           false,
			Algorithm:            attest.AlgorithmEd25519,
			KeychainSlot:         string(secrets.AttestationSigningKey),
			PublicKeyHex:         "",
			PublicKeyFingerprint: "",
		})
		return
	}

	id, err := attest.LoadSigningIdentity(r.Context(), s.deps.Secrets)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "failed to read attestation signing identity", nil)
		return
	}
	writeJSON(w, http.StatusOK, id)
}

// POST /api/attestation/receipts
func (s *Server) handleIssueAttestationReceipt(w http.ResponseWriter, r *http.Request) {
	var req IssueAttestationReceiptRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid attestation receipt request: "+err.Error(), nil)
		return
	}

	sourceKind := strings.TrimSpace(req.SourceKind)
	sourceID := strings.TrimSpace(req.SourceID)
	if !isValidAttestationSourceKind(sourceKind) || sourceID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError,
			"sourceKind must be one of challenge_attempt, experiment, placement_sweep and sourceId must be non-empty", nil)
		return
	}

	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store unavailable for attestation issuance", nil)
		return
	}
	if s.deps.Secrets == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "secrets store unavailable for attestation signing", nil)
		return
	}

	in, err := s.buildAttestationReceiptInput(r.Context(), sourceKind, sourceID)
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, r, http.StatusNotFound, CodeNotFound, err.Error(), map[string]any{
				"sourceKind": sourceKind,
				"sourceId":   sourceID,
			})
		case errors.Is(err, attest.ErrLocalOnlyForbidden):
			writeError(w, r, http.StatusForbidden, CodeEgressDenied, err.Error(), nil)
		case errors.Is(err, attest.ErrFakeRunnerForbidden):
			writeError(w, r, http.StatusUnprocessableEntity, CodeValidationError, err.Error(), nil)
		default:
			mapDomainError(w, r, err)
		}
		return
	}
	in.Now = s.attestationNow()

	receipt, err := attest.SignExecutionReceipt(r.Context(), s.deps.Secrets, in)
	if err != nil {
		s.writeAttestationSignError(w, r, err)
		return
	}

	receiptJSONBytes, err := json.Marshal(receipt)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "failed to marshal attestation receipt", nil)
		return
	}

	nowStr := s.attestationNowRFC3339()
	rec, err := s.deps.Store.AppendAttestationReceipt(r.Context(), store.AttestationReceiptRecord{
		ID:                     receipt.ReceiptID,
		SchemaVersion:          receipt.SchemaVersion,
		SourceKind:             receipt.SourceKind,
		SourceID:               receipt.SourceID,
		DataClass:              store.DataClass(receipt.DataClass),
		RunnerKind:             receipt.RunnerKind,
		EnvironmentHash:        receipt.EnvironmentHash,
		SaltedPromptCommitment: receipt.SaltedPromptCommitment,
		ContextMerkleRoot:      receipt.ContextMerkleRoot,
		VerdictHash:            receipt.VerdictHash,
		MetricCommitment:       receipt.MetricCommitment,
		ReceiptNonce:           receipt.ReceiptNonce,
		TimestampBucket:        receipt.TimestampBucket,
		LeafHash:               receipt.LeafHash,
		PublicKeyHex:           receipt.PublicKeyHex,
		PublicKeyFingerprint:   receipt.PublicKeyFingerprint,
		SignatureHex:           receipt.SignatureHex,
		AnchorStatus:           "local_signed",
		MerkleRoot:             "",
		AnchorTxHash:           "",
		AnchorChain:            "",
		ReceiptJSON:            string(receiptJSONBytes),
		CreatedAt:              nowStr,
	})
	if err != nil {
		if errors.Is(err, store.ErrDuplicateAttestationNonce) {
			writeError(w, r, http.StatusConflict, CodeValidationError, err.Error(), nil)
			return
		}
		mapDomainError(w, r, err)
		return
	}

	// Append local audit entry with hash-only metadata (zero raw prompt, zero private key material).
	_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
		Actor:       "author",
		Action:      "attestation.issued",
		Target:      fmt.Sprintf("receiptId=%s,sourceKind=%s,sourceId=%s", rec.ID, rec.SourceKind, rec.SourceID),
		Destination: "local",
		DataClass:   string(rec.DataClass),
		Outcome:     fmt.Sprintf("ok:leafHash=%s,publicKeyFingerprint=%s", rec.LeafHash, rec.PublicKeyFingerprint),
	})

	writeJSON(w, http.StatusCreated, attestationReceiptToDTO(rec, receipt))
}

// GET /api/attestation/receipts
func (s *Server) handleListAttestationReceipts(w http.ResponseWriter, r *http.Request) {
	limit := attestationDefaultListLimit
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		n, err := strconv.Atoi(rawLimit)
		if err != nil || n <= 0 {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "limit must be a positive integer", nil)
			return
		}
		if n > attestationMaxListLimit {
			n = attestationMaxListLimit
		}
		limit = n
	}

	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, AttestationReceiptListResponseDTO{
			Items:      []AttestationReceiptDTO{},
			MerkleRoot: "",
			LeafCount:  0,
		})
		return
	}

	recs, err := s.deps.Store.ListAttestationReceipts(r.Context(), limit)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	items := make([]AttestationReceiptDTO, 0, len(recs))
	for _, rec := range recs {
		var parsed attest.ExecutionReceiptV1
		if err := json.Unmarshal([]byte(rec.ReceiptJSON), &parsed); err != nil {
			writeError(w, r, http.StatusInternalServerError, CodeInternalError, "stored attestation receipt JSON is malformed", nil)
			return
		}
		items = append(items, attestationReceiptToDTO(rec, parsed))
	}

	merkleRoot := ""
	if len(recs) > 0 {
		// Build deterministic Merkle root in chronological oldest-first order (ListAttestationReceipts returns newest-first).
		leafHashes := make([]string, len(recs))
		for i := range recs {
			leafHashes[len(recs)-1-i] = recs[i].LeafHash
		}
		batch, err := attest.BuildMerkleBatch(leafHashes, s.attestationNow())
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, CodeInternalError, "failed to compute attestation Merkle root: "+err.Error(), nil)
			return
		}
		merkleRoot = batch.MerkleRoot
	}

	writeJSON(w, http.StatusOK, AttestationReceiptListResponseDTO{
		Items:      items,
		MerkleRoot: merkleRoot,
		LeafCount:  len(items),
	})
}

// POST /api/attestation/merkle-batch
func (s *Server) handleBuildAttestationMerkleBatch(w http.ResponseWriter, r *http.Request) {
	var req BuildAttestationMerkleBatchRequest
	if err := decodeJSON(r, &req, true); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid merkle-batch request: "+err.Error(), nil)
		return
	}

	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store unavailable for merkle batching", nil)
		return
	}

	var leafHashes []string
	if len(req.ReceiptIDs) > 0 {
		leafHashes = make([]string, 0, len(req.ReceiptIDs))
		for _, rawID := range req.ReceiptIDs {
			id := strings.TrimSpace(rawID)
			if id == "" {
				writeError(w, r, http.StatusBadRequest, CodeValidationError, "receiptIds entries must be non-empty", nil)
				return
			}
			rec, err := s.deps.Store.GetAttestationReceipt(r.Context(), id)
			if err != nil {
				if errors.Is(err, store.ErrNotFound) {
					writeError(w, r, http.StatusNotFound, CodeNotFound, fmt.Sprintf("attestation receipt %q not found", id), map[string]any{"receiptId": id})
					return
				}
				mapDomainError(w, r, err)
				return
			}
			leafHashes = append(leafHashes, rec.LeafHash)
		}
	} else {
		recs, err := s.deps.Store.ListAttestationReceipts(r.Context(), attestationMaxListLimit)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		leafHashes = make([]string, len(recs))
		for i := range recs {
			leafHashes[len(recs)-1-i] = recs[i].LeafHash
		}
	}

	if len(leafHashes) == 0 {
		writeError(w, r, http.StatusUnprocessableEntity, CodeValidationError, "no attestation receipts available to build a Merkle batch", nil)
		return
	}

	batch, err := attest.BuildMerkleBatch(leafHashes, s.attestationNow())
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, CodeValidationError, err.Error(), nil)
		return
	}
	if batch.Proofs == nil {
		batch.Proofs = []attest.MerkleInclusionProof{}
	}
	for i := range batch.Proofs {
		if batch.Proofs[i].AuditPath == nil {
			batch.Proofs[i].AuditPath = []string{}
		}
		if batch.Proofs[i].SiblingsRight == nil {
			batch.Proofs[i].SiblingsRight = []bool{}
		}
	}

	writeJSON(w, http.StatusOK, batch)
}

// POST /api/attestation/verify
func (s *Server) handleVerifyAttestation(w http.ResponseWriter, r *http.Request) {
	var req VerifyAttestationRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid attestation verify request: "+err.Error(), nil)
		return
	}

	var replayFn func(string) bool
	if req.CheckReplay && s.deps.Store != nil {
		ctx := r.Context()
		replayFn = func(nonce string) bool {
			seen, err := s.deps.Store.HasAttestationNonce(ctx, nonce)
			if err != nil {
				// Fail-closed: treat an unverifiable replay lookup as replayed.
				return true
			}
			return seen
		}
	}

	report := attest.VerifyFullAttestation(req.Receipt, req.Proof, req.Anchor, replayFn)
	writeJSON(w, http.StatusOK, report)
}

// POST /api/attestation/submit
func (s *Server) handleSubmitAttestation(w http.ResponseWriter, r *http.Request) {
	var req SubmitAttestationRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid attestation submit request: "+err.Error(), nil)
		return
	}

	receiptID := strings.TrimSpace(req.ReceiptID)
	if receiptID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "receiptId is required", nil)
		return
	}
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store unavailable for attestation submission", nil)
		return
	}

	rec, err := s.deps.Store.GetAttestationReceipt(r.Context(), receiptID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, r, http.StatusNotFound, CodeNotFound, fmt.Sprintf("attestation receipt %q not found", receiptID), map[string]any{"receiptId": receiptID})
			return
		}
		mapDomainError(w, r, err)
		return
	}

	var receipt attest.ExecutionReceiptV1
	if err := json.Unmarshal([]byte(rec.ReceiptJSON), &receipt); err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, CodePlaintextForbiddenInAttestation, "stored attestation receipt is malformed", nil)
		return
	}

	cfg := s.readPrivacyConfig()
	gate := s.deps.Gate
	if gate == nil {
		gate = egress.NewGate(s.deps.Store, nil, nil)
	}

	prepared, err := attest.PrepareAttestationEgress(
		r.Context(),
		gate,
		receipt,
		cfg.OptInContributionEnabled,
		req.AuthorConfirmedConsent,
	)
	if err != nil {
		s.writeAttestationSubmitError(w, r, err, cfg.OptInContributionEnabled, req.AuthorConfirmedConsent)
		return
	}

	contribSourceKind := mapAttestationToContributionSourceKind(rec.SourceKind)
	leafPrefix := rec.LeafHash
	if len(leafPrefix) > 16 {
		leafPrefix = leafPrefix[:16]
	}

	summaryBytes, err := json.Marshal(attestationSubmitSummary{
		AttestationReceiptID: rec.ID,
		OriginalSourceKind:   rec.SourceKind,
		LeafHash:             rec.LeafHash,
		PublicKeyFingerprint: rec.PublicKeyFingerprint,
		SchemaVersion:        rec.SchemaVersion,
	})
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "failed to encode attestation submission summary", nil)
		return
	}

	nowStr := s.contributionNowRFC3339()
	contribRec, err := s.deps.Store.AppendContributionReceipt(r.Context(), store.ContributionReceiptRecord{
		ID:                 store.NewULID(),
		SourceKind:         contribSourceKind,
		SourceID:           rec.ID,
		DataClass:          rec.DataClass,
		RedactorVersion:    attestationRedactorVersion,
		PayloadSHA256:      sha256HexLower(prepared.Payload),
		ConsentConfirmedAt: nowStr,
		Destination:        string(egress.DestAttestation),
		RemoteReceiptID:    "local-attestation-staged:" + leafPrefix,
		SummaryJSON:        string(summaryBytes),
		CreatedAt:          nowStr,
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, contributionReceiptToDTO(contribRec))
}

func (s *Server) buildAttestationReceiptInput(ctx context.Context, sourceKind, sourceID string) (attest.ReceiptInput, error) {
	switch sourceKind {
	case "challenge_attempt":
		return s.buildChallengeAttemptAttestationInput(ctx, sourceID)
	case "experiment":
		return s.buildExperimentAttestationInput(ctx, sourceID)
	case "placement_sweep":
		return s.buildPlacementSweepAttestationInput(ctx, sourceID)
	default:
		return attest.ReceiptInput{}, fmt.Errorf("unsupported sourceKind %q", sourceKind)
	}
}

func (s *Server) buildChallengeAttemptAttestationInput(ctx context.Context, attemptID string) (attest.ReceiptInput, error) {
	attempts, err := s.deps.Store.ListChallengeAttempts(ctx, "", attestationAttemptScanLimit)
	if err != nil {
		return attest.ReceiptInput{}, err
	}
	var (
		att   store.ChallengeAttemptRecord
		found bool
	)
	for _, item := range attempts {
		if item.ID == attemptID {
			att = item
			found = true
			break
		}
	}
	if !found {
		return attest.ReceiptInput{}, store.ErrNotFound
	}

	dataClass := store.ClassShareable
	if att.ExperimentID != "" {
		exp, _, _, expErr := s.deps.Store.GetExperiment(ctx, att.ExperimentID)
		if expErr == nil {
			if proj, projErr := s.deps.Store.GetProject(ctx, exp.ProjectID); projErr == nil {
				dataClass = store.MaxClass(dataClass, proj.DataClass)
			}
			if effCls, clsErr := s.deps.Store.EffectiveExperimentClass(ctx, exp.ID); clsErr == nil {
				dataClass = store.MaxClass(dataClass, effCls)
			}
		}
	}
	if att.VersionID != "" {
		if verCls, verErr := s.deps.Store.EffectiveVersionClass(ctx, att.VersionID); verErr == nil {
			dataClass = store.MaxClass(dataClass, verCls)
		}
	}
	if dataClass == store.ClassLocalOnly {
		return attest.ReceiptInput{}, attest.ErrLocalOnlyForbidden
	}

	if att.RunnerKind == "fake_runner" {
		return attest.ReceiptInput{}, attest.ErrFakeRunnerForbidden
	}

	envCanonical, err := json.Marshal(attestationChallengeEnvCanonical{
		ChallengeID:   att.ChallengeID,
		Tier:          att.Tier,
		RunnerKind:    att.RunnerKind,
		EnvironmentID: att.EnvironmentID,
	})
	if err != nil {
		return attest.ReceiptInput{}, err
	}

	verdictCanonical, err := json.Marshal(attestationChallengeVerdictCanonical{
		Passed:           att.Passed,
		Score:            att.Score,
		AccuracyScore:    att.AccuracyScore,
		ConsistencyScore: att.ConsistencyScore,
		EconomyScore:     att.EconomyScore,
	})
	if err != nil {
		return attest.ReceiptInput{}, err
	}

	// Arena scores are on [0, 1000] (AccuracyScore [0, 550], CILow/CIHigh [0, 1]).
	// ExecutionMetrics requires Score in [0, 100], PassRate in [0, 1], and 0 <= CILow <= CIHigh <= 1.
	normalizedScore := att.Score
	if normalizedScore > 100 {
		normalizedScore = normalizedScore / 10.0
	}
	normalizedScore = clampRange(normalizedScore, 0, 100)

	runsCompleted := 1
	passRate := clamp01(att.AccuracyScore / 550.0)
	if att.AccuracyScore <= 100 && att.Score <= 100 {
		passRate = clamp01(att.AccuracyScore / 100.0)
	}
	var details attestationAttemptDetails
	if err := json.Unmarshal([]byte(att.DetailsJSON), &details); err == nil && details.Trials > 0 {
		runsCompleted = details.Trials
		passRate = clamp01(float64(details.TrialPasses) / float64(details.Trials))
	}

	ciLow := clamp01(att.CILow)
	ciHigh := clamp01(att.CIHigh)
	if ciLow > ciHigh {
		ciLow = ciHigh
	}

	tokenCount := att.TokenCount
	if tokenCount < 0 {
		tokenCount = 0
	}

	return attest.ReceiptInput{
		SourceKind:           "challenge_attempt",
		SourceID:             att.ID,
		DataClass:            dataClass,
		RunnerKind:           att.RunnerKind,
		ModelFamily:          sanitizeAttestationSlug(att.ChallengeID, "arena-challenge"),
		PromptBytes:          []byte(att.ReceiptHash + ":" + att.ChallengeID),
		EnvironmentCanonical: string(envCanonical),
		VerdictCanonical:     string(verdictCanonical),
		Metrics: attest.ExecutionMetrics{
			Score:         normalizedScore,
			PassRate:      passRate,
			TokenCount:    tokenCount,
			RunsCompleted: runsCompleted,
			CILow:         ciLow,
			CIHigh:        ciHigh,
		},
	}, nil
}

func (s *Server) buildExperimentAttestationInput(ctx context.Context, expID string) (attest.ReceiptInput, error) {
	exp, state, cases, err := s.deps.Store.GetExperiment(ctx, expID)
	if err != nil {
		return attest.ReceiptInput{}, err
	}
	proj, err := s.deps.Store.GetProject(ctx, exp.ProjectID)
	if err != nil {
		return attest.ReceiptInput{}, err
	}

	dataClass := proj.DataClass
	if effCls, clsErr := s.deps.Store.EffectiveExperimentClass(ctx, exp.ID); clsErr == nil {
		dataClass = store.MaxClass(dataClass, effCls)
	}
	if dataClass == store.ClassLocalOnly {
		return attest.ReceiptInput{}, attest.ErrLocalOnlyForbidden
	}

	env, envErr := s.deps.Store.GetEnvironment(ctx, exp.EnvironmentID)
	runs, err := s.deps.Store.ListExperimentRuns(ctx, exp.ID)
	if err != nil {
		return attest.ReceiptInput{}, err
	}

	runnerKind := normalizeExperimentRunnerKind(env, envErr == nil, exp.EnvironmentID)
	if runnerKind == "fake_runner" {
		return attest.ReceiptInput{}, attest.ErrFakeRunnerForbidden
	}

	// Inspect every run and its environment for fake_runner disqualification (RT-12).
	checkedEnvs := map[string]bool{exp.EnvironmentID: true}
	contextTurnHashes := make([]string, 0)
	passedRuns := 0
	totalTokens := 0

	for _, run := range runs {
		if strings.Contains(strings.ToLower(run.AnsweredModels), "fake_runner") ||
			strings.Contains(strings.ToLower(run.EnvironmentID), "fake_runner") {
			return attest.ReceiptInput{}, attest.ErrFakeRunnerForbidden
		}
		if run.EnvironmentID != "" && !checkedEnvs[run.EnvironmentID] {
			checkedEnvs[run.EnvironmentID] = true
			if runEnv, err := s.deps.Store.GetEnvironment(ctx, run.EnvironmentID); err == nil {
				if normalizeExperimentRunnerKind(runEnv, true, run.EnvironmentID) == "fake_runner" {
					return attest.ReceiptInput{}, attest.ErrFakeRunnerForbidden
				}
			}
		}

		if run.Status == "passed" {
			passedRuns++
		}
		if run.TokensIn > 0 {
			totalTokens += run.TokensIn
		}
		if run.TokensOut > 0 {
			totalTokens += run.TokensOut
		}

		if len(contextTurnHashes) < attestationMaxContextTurns {
			if turns, tErr := s.deps.Store.GetRunContextTurns(ctx, run.ID); tErr == nil {
				for _, turn := range turns {
					if len(contextTurnHashes) >= attestationMaxContextTurns {
						break
					}
					if turn.MessagesBlob != "" {
						contextTurnHashes = append(contextTurnHashes, turn.MessagesBlob)
					} else if turn.SystemPromptHash != "" {
						contextTurnHashes = append(contextTurnHashes, turn.SystemPromptHash)
					}
				}
			}
		}
	}

	verdicts, err := s.deps.Store.ListExperimentVerdicts(ctx, exp.ID)
	if err != nil {
		return attest.ReceiptInput{}, err
	}

	verdictItems := make([]attestationExperimentVerdictItem, 0, len(verdicts))
	for _, v := range verdicts {
		verdictItems = append(verdictItems, attestationExperimentVerdictItem{
			CaseID:      v.CaseID,
			GraderID:    v.GraderID,
			KA:          v.KA,
			NA:          v.NA,
			KB:          v.KB,
			NB:          v.NB,
			EnvFailures: v.EnvFailures,
			Result:      v.Result,
			FisherP:     v.FisherP,
		})
	}

	promptSeed := exp.ID + ":" + exp.ChangeID
	if ch, _, chErr := s.deps.Store.GetChangeByID(ctx, exp.ChangeID); chErr == nil {
		promptSeed = ch.ID + ":" + ch.AVersion + ":" + ch.BVersion
		if pv, pvErr := s.deps.Store.GetPromptVersion(ctx, ch.BVersion); pvErr == nil && pv.ManifestBlob != "" {
			if blobBytes, bErr := s.deps.Store.Blobs().Get(pv.ManifestBlob); bErr == nil && len(blobBytes) > 0 {
				promptSeed = promptSeed + ":" + store.HashBytes(blobBytes)
			}
		}
	}

	envCanonical, err := json.Marshal(attestationExperimentEnvCanonical{
		ExperimentID:  exp.ID,
		EnvironmentID: exp.EnvironmentID,
		Runner:        env.Runner,
		RunnerVersion: env.RunnerVersion,
		Mode:          env.Mode,
		Model:         env.Model,
		Effort:        env.Effort,
		SettingsHash:  env.SettingsHash,
		OS:            env.OS,
	})
	if err != nil {
		return attest.ReceiptInput{}, err
	}

	verdictCanonical, err := json.Marshal(attestationExperimentVerdictCanonical{
		ExperimentID:  exp.ID,
		Status:        state.Status,
		CaseCount:     len(cases),
		RunsCompleted: len(runs),
		PassedRuns:    passedRuns,
		Verdicts:      verdictItems,
	})
	if err != nil {
		return attest.ReceiptInput{}, err
	}

	passRate := 0.0
	ciLow, ciHigh := 0.0, 0.0
	if len(runs) > 0 {
		passRate = clamp01(float64(passedRuns) / float64(len(runs)))
		ciLow, ciHigh = attestationWilsonCI95(passedRuns, len(runs))
	}
	score := clampRange(passRate*100.0, 0, 100)

	modelSlug := env.Model
	if strings.TrimSpace(modelSlug) == "" {
		modelSlug = env.Runner
	}

	return attest.ReceiptInput{
		SourceKind:           "experiment",
		SourceID:             exp.ID,
		DataClass:            dataClass,
		RunnerKind:           runnerKind,
		ModelFamily:          sanitizeAttestationSlug(modelSlug, "experiment-runner"),
		PromptBytes:          []byte(promptSeed),
		EnvironmentCanonical: string(envCanonical),
		ContextTurnHashes:    contextTurnHashes,
		VerdictCanonical:     string(verdictCanonical),
		Metrics: attest.ExecutionMetrics{
			Score:         score,
			PassRate:      passRate,
			TokenCount:    totalTokens,
			RunsCompleted: len(runs),
			CILow:         ciLow,
			CIHigh:        ciHigh,
		},
	}, nil
}

func (s *Server) buildPlacementSweepAttestationInput(ctx context.Context, sweepID string) (attest.ReceiptInput, error) {
	sweep, err := s.deps.Store.GetPlacementSweep(ctx, sweepID)
	if err != nil {
		return attest.ReceiptInput{}, err
	}
	proj, err := s.deps.Store.GetProject(ctx, sweep.ProjectID)
	if err != nil {
		return attest.ReceiptInput{}, err
	}

	dataClass := proj.DataClass
	if verCls, verErr := s.deps.Store.EffectiveVersionClass(ctx, sweep.BaseVersionID); verErr == nil {
		dataClass = store.MaxClass(dataClass, verCls)
	}
	if dataClass == store.ClassLocalOnly {
		return attest.ReceiptInput{}, attest.ErrLocalOnlyForbidden
	}

	var arms []json.RawMessage
	armsCount := 0
	if err := json.Unmarshal([]byte(sweep.ArmsJSON), &arms); err == nil {
		armsCount = len(arms)
	}
	if armsCount <= 0 {
		armsCount = 1
	}

	envCanonical, err := json.Marshal(attestationSweepEnvCanonical{
		SweepID:       sweep.ID,
		BaseVersionID: sweep.BaseVersionID,
		TargetRole:    sweep.TargetRole,
		ArmsCount:     armsCount,
	})
	if err != nil {
		return attest.ReceiptInput{}, err
	}

	verdictCanonical, err := json.Marshal(attestationSweepVerdictCanonical{
		Status:           sweep.Status,
		SensitivityScore: sweep.SensitivityScore,
		LITMDelta:        sweep.LITMDelta,
		RecommendedPos:   sweep.RecommendedPos,
	})
	if err != nil {
		return attest.ReceiptInput{}, err
	}

	score := sweep.SensitivityScore
	if score > 0 && score <= 1 {
		score = score * 100.0
	}
	score = clampRange(score, 0, 100)
	passRate := clamp01(1.0 - math.Abs(sweep.LITMDelta))

	return attest.ReceiptInput{
		SourceKind:           "placement_sweep",
		SourceID:             sweep.ID,
		DataClass:            dataClass,
		RunnerKind:           "deterministic_local",
		ModelFamily:          "placement-debugger",
		PromptBytes:          []byte(sweep.BaseVersionID + ":" + sweep.TargetBlockID + ":" + sweep.TargetRole),
		EnvironmentCanonical: string(envCanonical),
		VerdictCanonical:     string(verdictCanonical),
		Metrics: attest.ExecutionMetrics{
			Score:         score,
			PassRate:      passRate,
			TokenCount:    0,
			RunsCompleted: armsCount,
			CILow:         0,
			CIHigh:        passRate,
		},
	}, nil
}

func (s *Server) writeAttestationSignError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, attest.ErrLocalOnlyForbidden):
		writeError(w, r, http.StatusForbidden, CodeEgressDenied, err.Error(), nil)
	case errors.Is(err, attest.ErrFakeRunnerForbidden):
		writeError(w, r, http.StatusUnprocessableEntity, CodeValidationError, err.Error(), nil)
	case errors.Is(err, attest.ErrPlaintextSecretDetected):
		writeError(w, r, http.StatusUnprocessableEntity, CodeSecretDetected, err.Error(), nil)
	case errors.Is(err, attest.ErrInvalidAttestationPayload), errors.Is(err, attest.ErrInvalidAttestationSignature):
		writeError(w, r, http.StatusUnprocessableEntity, CodePlaintextForbiddenInAttestation, err.Error(), nil)
	default:
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "failed to sign execution receipt", nil)
	}
}

func (s *Server) writeAttestationSubmitError(w http.ResponseWriter, r *http.Request, err error, optInEnabled, authorConfirmed bool) {
	switch {
	case errors.Is(err, attest.ErrLocalOnlyForbidden):
		writeError(w, r, http.StatusForbidden, CodeEgressDenied, err.Error(), nil)
	case errors.Is(err, attest.ErrFakeRunnerForbidden):
		writeError(w, r, http.StatusUnprocessableEntity, CodeValidationError, err.Error(), nil)
	case errors.Is(err, attest.ErrPlaintextSecretDetected), errors.Is(err, egress.ErrSecretDetected):
		writeError(w, r, http.StatusUnprocessableEntity, CodeSecretDetected, err.Error(), nil)
	case errors.Is(err, attest.ErrInvalidAttestationPayload),
		errors.Is(err, attest.ErrInvalidAttestationSignature),
		errors.Is(err, egress.ErrPlaintextForbiddenInAttestation):
		writeError(w, r, http.StatusUnprocessableEntity, CodePlaintextForbiddenInAttestation, err.Error(), nil)
	case !optInEnabled, errors.Is(err, egress.ErrContributionDisabled), strings.Contains(err.Error(), egress.CodeContributionDisabled):
		writeError(w, r, http.StatusForbidden, CodeContributionDisabled, err.Error(), nil)
	case !authorConfirmed, errors.Is(err, egress.ErrConsentRequired), errors.Is(err, egress.ErrConsentPayloadMismatch), strings.Contains(err.Error(), egress.CodeConsentRequired):
		writeError(w, r, http.StatusForbidden, CodeConsentRequired, err.Error(), nil)
	case errors.Is(err, egress.ErrRedactionFailed):
		writeError(w, r, http.StatusForbidden, CodeRedactionFailed, err.Error(), nil)
	case errors.Is(err, egress.ErrEgressDenied), strings.Contains(err.Error(), egress.CodeEgressDenied):
		writeError(w, r, http.StatusForbidden, CodeEgressDenied, err.Error(), nil)
	default:
		writeError(w, r, http.StatusForbidden, CodeEgressDenied, err.Error(), nil)
	}
}

func attestationReceiptToDTO(rec store.AttestationReceiptRecord, parsed attest.ExecutionReceiptV1) AttestationReceiptDTO {
	return AttestationReceiptDTO{
		ID:            rec.ID,
		SchemaVersion: rec.SchemaVersion,
		SourceKind:    rec.SourceKind,
		SourceID:      rec.SourceID,
		DataClass:     string(rec.DataClass),
		RunnerKind:    rec.RunnerKind,
		AnchorStatus:  rec.AnchorStatus,
		MerkleRoot:    rec.MerkleRoot,
		AnchorTxHash:  rec.AnchorTxHash,
		AnchorChain:   rec.AnchorChain,
		CreatedAt:     rec.CreatedAt,
		Receipt:       parsed,
	}
}

func isValidAttestationSourceKind(kind string) bool {
	switch kind {
	case "challenge_attempt", "experiment", "placement_sweep":
		return true
	default:
		return false
	}
}

func mapAttestationToContributionSourceKind(sourceKind string) string {
	switch sourceKind {
	case "experiment":
		return "experiment"
	case "placement_sweep":
		return "placement_sweep"
	case "challenge_attempt":
		return "rule_evidence"
	default:
		return "rule_evidence"
	}
}

func normalizeExperimentRunnerKind(env store.Environment, hasEnv bool, envID string) string {
	envIDLower := strings.ToLower(strings.TrimSpace(envID))
	if strings.Contains(envIDLower, "fake_runner") {
		return "fake_runner"
	}
	if !hasEnv {
		if strings.Contains(envIDLower, "loopback") || strings.Contains(envIDLower, "ollama") {
			return "loopback"
		}
		return "deterministic_local"
	}

	runnerLower := strings.ToLower(strings.TrimSpace(env.Runner))
	modeLower := strings.ToLower(strings.TrimSpace(env.Mode))

	if runnerLower == "fake_runner" || runnerLower == "fake" || strings.Contains(runnerLower, "fake_runner") || modeLower == "fake_runner" {
		return "fake_runner"
	}
	switch runnerLower {
	case "", "deterministic_local", "deterministic", "local":
		return "deterministic_local"
	case "loopback", "ollama", "lmstudio", "vllm", "local_http", "openai_compatible_local":
		return "loopback"
	default:
		if strings.Contains(runnerLower, "loopback") || strings.Contains(modeLower, "loopback") {
			return "loopback"
		}
		return "real_provider"
	}
}

func sanitizeAttestationSlug(raw, fallback string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for i := 0; i < len(trimmed) && b.Len() < 80; i++ {
		c := trimmed[i]
		if c <= 0x20 || c >= 0x7f {
			b.WriteByte('-')
			continue
		}
		switch c {
		case '<', '>', '&', '"', '\'', '`', '\\', ';':
			b.WriteByte('-')
		default:
			b.WriteByte(c)
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return fallback
	}
	return out
}

func clamp01(v float64) float64 {
	return clampRange(v, 0, 1)
}

func clampRange(v, minVal, maxVal float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return minVal
	}
	if v < minVal {
		return minVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func attestationWilsonCI95(k, n int) (float64, float64) {
	if n <= 0 {
		return 0, 0
	}
	if k < 0 {
		k = 0
	}
	if k > n {
		k = n
	}
	const z = 1.959963984540054
	z2 := z * z
	nf := float64(n)
	p := float64(k) / nf
	denom := 1.0 + z2/nf
	center := (p + z2/(2.0*nf)) / denom
	margin := (z / denom) * math.Sqrt((p*(1.0-p)+z2/(4.0*nf))/nf)
	lo := clamp01(center - margin)
	hi := clamp01(center + margin)
	if lo > hi {
		lo = hi
	}
	return math.Round(lo*10000) / 10000, math.Round(hi*10000) / 10000
}
