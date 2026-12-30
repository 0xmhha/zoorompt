package api

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/0xmhha/zoorompt/internal/attest"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

type attestationTestHarness struct {
	dataDir string
	store   *store.Store
	secrets *secrets.Store
	server  *Server
	host    string
	token   string
	now     time.Time
}

func newAttestationTestHarness(t *testing.T, withSecrets bool) *attestationTestHarness {
	t.Helper()
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	var sec *secrets.Store
	if withSecrets {
		sec = secrets.NewStore(secrets.NewMemoryKeychain(), "zoorompt-api-attest-test")
	}

	gate := egress.NewGate(st, nil, nil)
	h := &attestationTestHarness{
		dataDir: dataDir,
		store:   st,
		secrets: sec,
		now:     time.Date(2026, 12, 29, 12, 43, 59, 0, time.UTC),
	}

	srv, err := NewServer(Dependencies{
		Store:   st,
		Gate:    gate,
		Secrets: sec,
		DataDir: dataDir,
		Version: "0.3.0-test",
		StaticFS: fstest.MapFS{
			"index.html": {Data: []byte("<html></html>")},
		},
		Clock: func() time.Time { return h.now },
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	// Configure loopback host & session token in-process so tests exercise the real
	// server.go route table + wrapSecurityMiddleware without opening any TCP sockets.
	const testPort = 18456
	const testToken = "fedcba9876543210fedcba9876543210fedcba9876543210fedcba9876543210"
	srv.mu.Lock()
	srv.port = testPort
	srv.addr = fmt.Sprintf("127.0.0.1:%d", testPort)
	srv.sessionTok = testToken
	srv.mu.Unlock()

	h.server = srv
	h.host = fmt.Sprintf("127.0.0.1:%d", testPort)
	h.token = testToken
	return h
}

func (h *attestationTestHarness) do(t *testing.T, method, target string, body any, authenticated bool) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		switch v := body.(type) {
		case string:
			buf.WriteString(v)
		default:
			if err := json.NewEncoder(&buf).Encode(v); err != nil {
				t.Fatalf("encode body: %v", err)
			}
		}
	}

	req := httptest.NewRequest(method, "http://"+h.host+target, &buf)
	req.Host = h.host
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if authenticated {
		req.Header.Set("Authorization", "Bearer "+h.token)
	}

	rec := httptest.NewRecorder()
	h.server.handler.ServeHTTP(rec, req)
	return rec
}

func (h *attestationTestHarness) enableContributionOptIn(t *testing.T) {
	t.Helper()
	tr := true
	rec := h.do(t, http.MethodPut, "/api/privacy/config", UpdatePrivacyConfigRequest{
		OptInContributionEnabled: &tr,
	}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/privacy/config status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func (h *attestationTestHarness) seedOfficialChallengeAttempt(t *testing.T, challengeID, runnerKind string) store.ChallengeAttemptRecord {
	t.Helper()
	refSol, ok := grade.ArenaReferenceSolution(challengeID)
	if !ok || strings.TrimSpace(refSol) == "" {
		t.Fatalf("missing arena reference solution for %q", challengeID)
	}
	res, err := grade.SubmitArenaChallenge(context.Background(), h.store, grade.ArenaSubmitRequest{
		ChallengeID:     challengeID,
		CandidatePrompt: refSol,
		RunnerKind:      runnerKind,
	})
	if err != nil {
		t.Fatalf("SubmitArenaChallenge(%q, %q): %v", challengeID, runnerKind, err)
	}
	return res.Attempt
}

func (h *attestationTestHarness) seedExperiment(t *testing.T, dataClass store.DataClass, runner string) store.Experiment {
	t.Helper()
	ctx := context.Background()

	proj, err := h.store.CreateProject(ctx, "Attest Project "+string(dataClass), dataClass)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	m1, _, err := h.store.Blobs().Put([]byte(`{"files":[{"path":"prompt.md"}]}`))
	if err != nil {
		t.Fatalf("Put manifest1: %v", err)
	}
	v1 := store.HashBytes([]byte("prompt-v1-" + proj.ID))
	if err := h.store.PutPromptVersion(ctx, store.PromptVersion{ID: v1, Kind: "file", ManifestBlob: m1}); err != nil {
		t.Fatalf("PutPromptVersion v1: %v", err)
	}
	if err := h.store.AddProjectPrompt(ctx, proj.ID, v1); err != nil {
		t.Fatalf("AddProjectPrompt v1: %v", err)
	}

	m2, _, err := h.store.Blobs().Put([]byte(`{"files":[{"path":"prompt.md","rev":2}]}`))
	if err != nil {
		t.Fatalf("Put manifest2: %v", err)
	}
	v2 := store.HashBytes([]byte("prompt-v2-" + proj.ID))
	if err := h.store.PutPromptVersion(ctx, store.PromptVersion{ID: v2, Kind: "file", ManifestBlob: m2}); err != nil {
		t.Fatalf("PutPromptVersion v2: %v", err)
	}
	if err := h.store.AddProjectPrompt(ctx, proj.ID, v2); err != nil {
		t.Fatalf("AddProjectPrompt v2: %v", err)
	}

	ch := store.Change{
		ID:       store.HashBytes([]byte(v1 + v2)),
		AVersion: v1,
		BVersion: v2,
	}
	if err := h.store.SaveChangeWithUnits(ctx, ch, nil, nil); err != nil {
		t.Fatalf("SaveChangeWithUnits: %v", err)
	}

	envID := "env-" + runner + "-" + store.NewULID()
	if err := h.store.PutEnvironment(ctx, store.Environment{
		ID:            envID,
		Runner:        runner,
		RunnerVersion: "1.0.0",
		Mode:          "controlled",
		AuthMode:      "local",
		Model:         "claude-sonnet-4-5",
		Effort:        "medium",
		Tools:         "[]",
		SettingsHash:  store.HashBytes([]byte("settings")),
		AllowListHash: store.HashBytes([]byte("allow")),
		OS:            "darwin",
	}); err != nil {
		t.Fatalf("PutEnvironment: %v", err)
	}

	criteriaHash, _, err := h.store.Blobs().Put([]byte(`{"graders":[]}`))
	if err != nil {
		t.Fatalf("Put criteria blob: %v", err)
	}
	exp, err := h.store.CreateExperimentWithCases(ctx, store.Experiment{
		ProjectID:     proj.ID,
		ChangeID:      ch.ID,
		EnvironmentID: envID,
		CriteriaBlob:  criteriaHash,
		RunsPerCase:   3,
		CostCap:       1.0,
	}, nil)
	if err != nil {
		t.Fatalf("CreateExperimentWithCases: %v", err)
	}
	return exp
}

func (h *attestationTestHarness) seedPlacementSweep(t *testing.T, dataClass store.DataClass) store.PlacementSweepRecord {
	t.Helper()
	ctx := context.Background()

	proj, err := h.store.CreateProject(ctx, "Sweep Project "+string(dataClass), dataClass)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	manifestHash, _, err := h.store.Blobs().Put([]byte(`{"files":[]}`))
	if err != nil {
		t.Fatalf("Put manifest blob: %v", err)
	}
	verID := store.HashBytes([]byte("sweep-ver-" + proj.ID))
	if err := h.store.PutPromptVersion(ctx, store.PromptVersion{ID: verID, Kind: "file", ManifestBlob: manifestHash}); err != nil {
		t.Fatalf("PutPromptVersion: %v", err)
	}
	if err := h.store.AddProjectPrompt(ctx, proj.ID, verID); err != nil {
		t.Fatalf("AddProjectPrompt: %v", err)
	}
	sweep, err := h.store.AppendPlacementSweep(ctx, store.PlacementSweepRecord{
		ProjectID:        proj.ID,
		BaseVersionID:    verID,
		FilePath:         "/Users/private/prompt.md",
		TargetBlockID:    "blk-constraint-1",
		TargetRole:       "constraint",
		ArmsJSON:         `["top","middle","bottom"]`,
		Status:           "completed",
		SensitivityScore: 0.78,
		LITMDelta:        -0.14,
		RecommendedPos:   "top",
		ReportJSON:       `{"winner":"top"}`,
	})
	if err != nil {
		t.Fatalf("AppendPlacementSweep: %v", err)
	}
	return sweep
}

func flipHexFirstByte(t *testing.T, hexStr string) string {
	t.Helper()
	b, err := hex.DecodeString(hexStr)
	if err != nil || len(b) == 0 {
		t.Fatalf("invalid hex %q: %v", hexStr, err)
	}
	b[0] ^= 0x01
	return hex.EncodeToString(b)
}

func TestAttestationHandlers_KeyLifecycleAndNeverExposesPrivateKey(t *testing.T) {
	// 1. Nil secrets store returns configured:false cleanly without 500.
	nilSecHarness := newAttestationTestHarness(t, false)
	nilRec := nilSecHarness.do(t, http.MethodGet, "/api/attestation/key", nil, true)
	if nilRec.Code != http.StatusOK {
		t.Fatalf("GET /api/attestation/key (nil secrets) status = %d, body = %s", nilRec.Code, nilRec.Body.String())
	}
	var nilID attest.SigningIdentity
	decodeStrict(t, nilRec.Body.Bytes(), &nilID)
	if nilID.Configured || nilID.Algorithm != attest.AlgorithmEd25519 || nilID.KeychainSlot != string(secrets.AttestationSigningKey) {
		t.Fatalf("unexpected nil-secrets identity: %+v", nilID)
	}

	// 2. Unauthenticated request blocked with 401 AUTH_REQUIRED by real middleware.
	h := newAttestationTestHarness(t, true)
	unauth := h.do(t, http.MethodGet, "/api/attestation/key", nil, false)
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", unauth.Code)
	}

	// 3. Before issuing any receipt, configured is false.
	beforeRec := h.do(t, http.MethodGet, "/api/attestation/key", nil, true)
	if beforeRec.Code != http.StatusOK {
		t.Fatalf("GET /api/attestation/key before issue status = %d, body = %s", beforeRec.Code, beforeRec.Body.String())
	}
	var beforeID attest.SigningIdentity
	decodeStrict(t, beforeRec.Body.Bytes(), &beforeID)
	if beforeID.Configured || beforeID.PublicKeyHex != "" || beforeID.PublicKeyFingerprint != "" {
		t.Fatalf("expected unconfigured identity before first issuance, got %+v", beforeID)
	}

	// 4. Issue a receipt -> creates Keychain Ed25519 signing key.
	att := h.seedOfficialChallengeAttempt(t, "bronze-01-constraint-clarity", grade.ArenaRunnerDeterministicLocal)
	issueRec := h.do(t, http.MethodPost, "/api/attestation/receipts", IssueAttestationReceiptRequest{
		SourceKind: "challenge_attempt",
		SourceID:   att.ID,
	}, true)
	if issueRec.Code != http.StatusCreated {
		t.Fatalf("POST /api/attestation/receipts status = %d, body = %s", issueRec.Code, issueRec.Body.String())
	}
	var issued AttestationReceiptDTO
	decodeStrict(t, issueRec.Body.Bytes(), &issued)

	// 5. After issuing, GET /api/attestation/key reports configured:true matching receipt key,
	// and NEVER contains the private seed stored in Keychain (N-08).
	afterRec := h.do(t, http.MethodGet, "/api/attestation/key", nil, true)
	if afterRec.Code != http.StatusOK {
		t.Fatalf("GET /api/attestation/key after issue status = %d, body = %s", afterRec.Code, afterRec.Body.String())
	}
	var afterID attest.SigningIdentity
	decodeStrict(t, afterRec.Body.Bytes(), &afterID)
	if !afterID.Configured {
		t.Fatalf("expected configured=true after receipt issuance")
	}
	if afterID.PublicKeyHex != issued.Receipt.PublicKeyHex || afterID.PublicKeyFingerprint != issued.Receipt.PublicKeyFingerprint {
		t.Fatalf("key identity mismatch: key=%+v receiptPub=%s receiptFP=%s",
			afterID, issued.Receipt.PublicKeyHex, issued.Receipt.PublicKeyFingerprint)
	}

	seedVal, err := h.secrets.Get(context.Background(), secrets.AttestationSigningKey)
	if err != nil {
		t.Fatalf("secrets.Get: %v", err)
	}
	rawSeed := string(seedVal.Reveal())
	if rawSeed == "" {
		t.Fatalf("expected non-empty seed in keychain")
	}
	if strings.Contains(afterRec.Body.String(), rawSeed) {
		t.Fatalf("GET /api/attestation/key leaked private seed bytes (N-08 violation)")
	}
	if strings.Contains(issueRec.Body.String(), rawSeed) {
		t.Fatalf("POST /api/attestation/receipts leaked private seed bytes (N-08 violation)")
	}
}

func TestAttestationHandlers_IssueReceiptsEnforcesPolicyAndSourceKinds(t *testing.T) {
	h := newAttestationTestHarness(t, true)

	// 1. Official challenge_attempt -> 201 Created
	passAtt := h.seedOfficialChallengeAttempt(t, "bronze-01-constraint-clarity", grade.ArenaRunnerDeterministicLocal)
	rec := h.do(t, http.MethodPost, "/api/attestation/receipts", IssueAttestationReceiptRequest{
		SourceKind: "challenge_attempt",
		SourceID:   passAtt.ID,
	}, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("official challenge_attempt status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var dto AttestationReceiptDTO
	decodeStrict(t, rec.Body.Bytes(), &dto)
	if dto.ID != dto.Receipt.ReceiptID {
		t.Fatalf("dto.ID (%q) != dto.Receipt.ReceiptID (%q)", dto.ID, dto.Receipt.ReceiptID)
	}
	if dto.SchemaVersion != attest.SchemaVersionV1 || dto.SourceKind != "challenge_attempt" || dto.SourceID != passAtt.ID {
		t.Fatalf("unexpected receipt DTO metadata: %+v", dto)
	}
	if dto.AnchorStatus != "local_signed" || dto.DataClass != string(store.ClassShareable) {
		t.Fatalf("unexpected anchorStatus/dataClass: %+v", dto)
	}
	if err := attest.VerifyExecutionReceipt(dto.Receipt); err != nil {
		t.Fatalf("issued receipt failed offline verification: %v", err)
	}

	// Verify audit row recorded attestation.issued without private key or raw prompt.
	audits, err := h.store.QueryAudit(context.Background(), 20)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	foundIssuedAudit := false
	for _, a := range audits {
		if a.Action == "attestation.issued" && strings.Contains(a.Target, dto.ID) && strings.Contains(a.Outcome, dto.Receipt.LeafHash) {
			foundIssuedAudit = true
			break
		}
	}
	if !foundIssuedAudit {
		t.Fatalf("expected attestation.issued audit entry for receipt %s, got %+v", dto.ID, audits)
	}

	// 2. fake_runner challenge_attempt -> 422 VALIDATION_ERROR
	fakeAtt := h.seedOfficialChallengeAttempt(t, "bronze-01-constraint-clarity", grade.ArenaRunnerFake)
	fakeRec := h.do(t, http.MethodPost, "/api/attestation/receipts", IssueAttestationReceiptRequest{
		SourceKind: "challenge_attempt",
		SourceID:   fakeAtt.ID,
	}, true)
	if fakeRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("fake_runner challenge_attempt status = %d, want 422; body=%s", fakeRec.Code, fakeRec.Body.String())
	}
	if code := decodeErrorEnvelope(t, fakeRec.Body.Bytes()).Error.Code; code != CodeValidationError {
		t.Fatalf("fake_runner error code = %q, want %q", code, CodeValidationError)
	}

	// 3. local-only project experiment -> 403 EGRESS_DENIED
	localExp := h.seedExperiment(t, store.ClassLocalOnly, "deterministic_local")
	localRec := h.do(t, http.MethodPost, "/api/attestation/receipts", IssueAttestationReceiptRequest{
		SourceKind: "experiment",
		SourceID:   localExp.ID,
	}, true)
	if localRec.Code != http.StatusForbidden {
		t.Fatalf("local-only experiment status = %d, want 403; body=%s", localRec.Code, localRec.Body.String())
	}
	if code := decodeErrorEnvelope(t, localRec.Body.Bytes()).Error.Code; code != CodeEgressDenied {
		t.Fatalf("local-only error code = %q, want %q", code, CodeEgressDenied)
	}

	// 4. fake_runner experiment -> 422 VALIDATION_ERROR
	fakeExp := h.seedExperiment(t, store.ClassShareable, "fake_runner")
	fakeExpRec := h.do(t, http.MethodPost, "/api/attestation/receipts", IssueAttestationReceiptRequest{
		SourceKind: "experiment",
		SourceID:   fakeExp.ID,
	}, true)
	if fakeExpRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("fake_runner experiment status = %d, want 422; body=%s", fakeExpRec.Code, fakeExpRec.Body.String())
	}

	// 5. shareable experiment -> 201 Created
	shareExp := h.seedExperiment(t, store.ClassShareable, "anthropic")
	shareExpRec := h.do(t, http.MethodPost, "/api/attestation/receipts", IssueAttestationReceiptRequest{
		SourceKind: "experiment",
		SourceID:   shareExp.ID,
	}, true)
	if shareExpRec.Code != http.StatusCreated {
		t.Fatalf("shareable experiment status = %d, want 201; body=%s", shareExpRec.Code, shareExpRec.Body.String())
	}
	var expDTO AttestationReceiptDTO
	decodeStrict(t, shareExpRec.Body.Bytes(), &expDTO)
	if expDTO.RunnerKind != "real_provider" {
		t.Fatalf("experiment runnerKind = %q, want real_provider", expDTO.RunnerKind)
	}

	// 6. shareable placement_sweep -> 201 Created; local-only placement_sweep -> 403 EGRESS_DENIED
	shareSweep := h.seedPlacementSweep(t, store.ClassShareable)
	sweepRec := h.do(t, http.MethodPost, "/api/attestation/receipts", IssueAttestationReceiptRequest{
		SourceKind: "placement_sweep",
		SourceID:   shareSweep.ID,
	}, true)
	if sweepRec.Code != http.StatusCreated {
		t.Fatalf("shareable placement_sweep status = %d, want 201; body=%s", sweepRec.Code, sweepRec.Body.String())
	}
	if strings.Contains(sweepRec.Body.String(), "/Users/private") {
		t.Fatalf("placement_sweep receipt leaked local filesystem path: %s", sweepRec.Body.String())
	}

	localSweep := h.seedPlacementSweep(t, store.ClassLocalOnly)
	localSweepRec := h.do(t, http.MethodPost, "/api/attestation/receipts", IssueAttestationReceiptRequest{
		SourceKind: "placement_sweep",
		SourceID:   localSweep.ID,
	}, true)
	if localSweepRec.Code != http.StatusForbidden {
		t.Fatalf("local-only placement_sweep status = %d, want 403; body=%s", localSweepRec.Code, localSweepRec.Body.String())
	}

	// 7. Invalid request & missing source -> 400 / 404
	badKind := h.do(t, http.MethodPost, "/api/attestation/receipts", IssueAttestationReceiptRequest{
		SourceKind: "unknown_kind",
		SourceID:   "abc",
	}, true)
	if badKind.Code != http.StatusBadRequest {
		t.Fatalf("invalid sourceKind status = %d, want 400", badKind.Code)
	}
	missingRec := h.do(t, http.MethodPost, "/api/attestation/receipts", IssueAttestationReceiptRequest{
		SourceKind: "challenge_attempt",
		SourceID:   "att_does_not_exist",
	}, true)
	if missingRec.Code != http.StatusNotFound {
		t.Fatalf("missing sourceId status = %d, want 404", missingRec.Code)
	}
}

func TestAttestationHandlers_ListReceiptsAndMerkleBatchAndVerify(t *testing.T) {
	h := newAttestationTestHarness(t, true)

	// 1. Empty list returns non-nil items: [], merkleRoot: "", leafCount: 0.
	emptyListRec := h.do(t, http.MethodGet, "/api/attestation/receipts", nil, true)
	if emptyListRec.Code != http.StatusOK {
		t.Fatalf("empty list status = %d, body = %s", emptyListRec.Code, emptyListRec.Body.String())
	}
	if !strings.Contains(emptyListRec.Body.String(), `"items":[]`) {
		t.Fatalf("expected non-nil empty items array, got %s", emptyListRec.Body.String())
	}
	var emptyList AttestationReceiptListResponseDTO
	decodeStrict(t, emptyListRec.Body.Bytes(), &emptyList)
	if emptyList.LeafCount != 0 || emptyList.MerkleRoot != "" {
		t.Fatalf("unexpected empty list metadata: %+v", emptyList)
	}

	// Empty merkle-batch -> 422 VALIDATION_ERROR.
	emptyBatchRec := h.do(t, http.MethodPost, "/api/attestation/merkle-batch", "{}", true)
	if emptyBatchRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty merkle-batch status = %d, want 422; body=%s", emptyBatchRec.Code, emptyBatchRec.Body.String())
	}

	// 2. Issue 3 distinct receipts (N >= 2, odd count exercises RFC 6962 odd-node promotion).
	var issued []AttestationReceiptDTO
	for i, chID := range []string{"bronze-01-constraint-clarity", "bronze-02-json-contract", "silver-01-xml-boundary"} {
		h.now = h.now.Add(time.Duration(i+1) * time.Second)
		att := h.seedOfficialChallengeAttempt(t, chID, grade.ArenaRunnerDeterministicLocal)
		rec := h.do(t, http.MethodPost, "/api/attestation/receipts", IssueAttestationReceiptRequest{
			SourceKind: "challenge_attempt",
			SourceID:   att.ID,
		}, true)
		if rec.Code != http.StatusCreated {
			t.Fatalf("issue receipt #%d status = %d, body = %s", i, rec.Code, rec.Body.String())
		}
		var dto AttestationReceiptDTO
		decodeStrict(t, rec.Body.Bytes(), &dto)
		issued = append(issued, dto)
	}

	// 3. GET /api/attestation/receipts returns all 3 items with non-empty MerkleRoot and LeafCount=3.
	listRec := h.do(t, http.MethodGet, "/api/attestation/receipts?limit=10", nil, true)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list receipts status = %d, body = %s", listRec.Code, listRec.Body.String())
	}
	var listResp AttestationReceiptListResponseDTO
	decodeStrict(t, listRec.Body.Bytes(), &listResp)
	if listResp.LeafCount != 3 || len(listResp.Items) != 3 {
		t.Fatalf("expected 3 receipts, got leafCount=%d len=%d", listResp.LeafCount, len(listResp.Items))
	}
	if len(listResp.MerkleRoot) != 64 {
		t.Fatalf("expected 64-hex merkleRoot, got %q", listResp.MerkleRoot)
	}

	// 4. POST /api/attestation/merkle-batch with empty body builds deterministic RFC 6962 proofs matching list MerkleRoot.
	batchRec := h.do(t, http.MethodPost, "/api/attestation/merkle-batch", "{}", true)
	if batchRec.Code != http.StatusOK {
		t.Fatalf("merkle-batch status = %d, body = %s", batchRec.Code, batchRec.Body.String())
	}
	var batch attest.MerkleBatch
	decodeStrict(t, batchRec.Body.Bytes(), &batch)
	if batch.LeafCount != 3 || len(batch.Proofs) != 3 {
		t.Fatalf("expected 3 proofs, got leafCount=%d len=%d", batch.LeafCount, len(batch.Proofs))
	}
	if batch.MerkleRoot != listResp.MerkleRoot {
		t.Fatalf("batch merkleRoot (%s) != list merkleRoot (%s)", batch.MerkleRoot, listResp.MerkleRoot)
	}

	// Verify explicit receiptIds subset also works.
	subBatchRec := h.do(t, http.MethodPost, "/api/attestation/merkle-batch", BuildAttestationMerkleBatchRequest{
		ReceiptIDs: []string{issued[0].ID, issued[1].ID},
	}, true)
	if subBatchRec.Code != http.StatusOK {
		t.Fatalf("explicit receiptIds merkle-batch status = %d, body = %s", subBatchRec.Code, subBatchRec.Body.String())
	}
	var subBatch attest.MerkleBatch
	decodeStrict(t, subBatchRec.Body.Bytes(), &subBatch)
	if subBatch.LeafCount != 2 || len(subBatch.Proofs) != 2 {
		t.Fatalf("expected 2 proofs for subset batch, got %+v", subBatch)
	}

	// Find proof matching issued[0].Receipt.LeafHash.
	var targetProof *attest.MerkleInclusionProof
	for i := range batch.Proofs {
		if batch.Proofs[i].LeafHash == issued[0].Receipt.LeafHash {
			p := batch.Proofs[i]
			targetProof = &p
			break
		}
	}
	if targetProof == nil {
		t.Fatalf("could not find inclusion proof for receipt[0] leaf %s", issued[0].Receipt.LeafHash)
	}

	// 5a. Authentic receipt + valid Merkle inclusion proof -> valid:true.
	okVerifyRec := h.do(t, http.MethodPost, "/api/attestation/verify", VerifyAttestationRequest{
		Receipt: issued[0].Receipt,
		Proof:   targetProof,
	}, true)
	if okVerifyRec.Code != http.StatusOK {
		t.Fatalf("verify valid status = %d, body = %s", okVerifyRec.Code, okVerifyRec.Body.String())
	}
	var okReport attest.VerificationReport
	decodeStrict(t, okVerifyRec.Body.Bytes(), &okReport)
	if !okReport.Valid || !okReport.SignatureValid || !okReport.HashOnlyValid || !okReport.MetricCommitmentValid || !okReport.LeafHashValid || !okReport.MerkleProofChecked || !okReport.MerkleProofValid || !okReport.ReplaySafe {
		t.Fatalf("expected all verification checks true, got %+v", okReport)
	}

	// 5b. 1-bit tampered verdictHash -> valid:false.
	tamperedVerdict := issued[0].Receipt
	tamperedVerdict.VerdictHash = flipHexFirstByte(t, tamperedVerdict.VerdictHash)
	badVerdictRec := h.do(t, http.MethodPost, "/api/attestation/verify", VerifyAttestationRequest{
		Receipt: tamperedVerdict,
		Proof:   targetProof,
	}, true)
	if badVerdictRec.Code != http.StatusOK {
		t.Fatalf("verify tampered verdictHash status = %d", badVerdictRec.Code)
	}
	var badVerdictReport attest.VerificationReport
	decodeStrict(t, badVerdictRec.Body.Bytes(), &badVerdictReport)
	if badVerdictReport.Valid || badVerdictReport.LeafHashValid || badVerdictReport.SignatureValid {
		t.Fatalf("expected 1-bit tampered verdictHash to fail verification, got %+v", badVerdictReport)
	}

	// 5c. 1-bit tampered signatureHex -> valid:false, signatureValid:false.
	tamperedSig := issued[0].Receipt
	tamperedSig.SignatureHex = flipHexFirstByte(t, tamperedSig.SignatureHex)
	badSigRec := h.do(t, http.MethodPost, "/api/attestation/verify", VerifyAttestationRequest{
		Receipt: tamperedSig,
	}, true)
	if badSigRec.Code != http.StatusOK {
		t.Fatalf("verify tampered signature status = %d", badSigRec.Code)
	}
	var badSigReport attest.VerificationReport
	decodeStrict(t, badSigRec.Body.Bytes(), &badSigReport)
	if badSigReport.Valid || badSigReport.SignatureValid {
		t.Fatalf("expected 1-bit tampered signatureHex to fail, got %+v", badSigReport)
	}

	// 5d. checkReplay:true on persisted receipt -> valid:false, replaySafe:false.
	replayRec := h.do(t, http.MethodPost, "/api/attestation/verify", VerifyAttestationRequest{
		Receipt:     issued[0].Receipt,
		CheckReplay: true,
	}, true)
	if replayRec.Code != http.StatusOK {
		t.Fatalf("verify replay status = %d", replayRec.Code)
	}
	var replayReport attest.VerificationReport
	decodeStrict(t, replayRec.Body.Bytes(), &replayReport)
	if replayReport.Valid || replayReport.ReplaySafe {
		t.Fatalf("expected checkReplay=true on persisted receipt to report valid=false, replaySafe=false; got %+v", replayReport)
	}

	// 5e. Matching L2 anchor commitment -> valid:true, anchorMatched:true.
	matchingAnchor := &attest.AnchorCommitment{
		AnchorID:    "anc_001",
		ChainName:   "base",
		Network:     "sepolia",
		MerkleRoot:  batch.MerkleRoot,
		LeafCount:   batch.LeafCount,
		BlockNumber: 12345678,
		TxHash:      "0x" + strings.Repeat("a", 64),
		AnchoredAt:  "2026-12-29T13:00:00Z",
	}
	matchAnchorRec := h.do(t, http.MethodPost, "/api/attestation/verify", VerifyAttestationRequest{
		Receipt: issued[0].Receipt,
		Proof:   targetProof,
		Anchor:  matchingAnchor,
	}, true)
	var matchAnchorReport attest.VerificationReport
	decodeStrict(t, matchAnchorRec.Body.Bytes(), &matchAnchorReport)
	if !matchAnchorReport.Valid || !matchAnchorReport.AnchorMatched {
		t.Fatalf("expected matching anchor to pass, got %+v", matchAnchorReport)
	}

	// 5f. Mismatched L2 anchor commitment -> valid:false, anchorMatched:false.
	mismatchedAnchor := *matchingAnchor
	mismatchedAnchor.MerkleRoot = flipHexFirstByte(t, batch.MerkleRoot)
	mismatchAnchorRec := h.do(t, http.MethodPost, "/api/attestation/verify", VerifyAttestationRequest{
		Receipt: issued[0].Receipt,
		Proof:   targetProof,
		Anchor:  &mismatchedAnchor,
	}, true)
	var mismatchAnchorReport attest.VerificationReport
	decodeStrict(t, mismatchAnchorRec.Body.Bytes(), &mismatchAnchorReport)
	if mismatchAnchorReport.Valid || mismatchAnchorReport.AnchorMatched {
		t.Fatalf("expected mismatched anchor to fail, got %+v", mismatchAnchorReport)
	}
}

func TestAttestationHandlers_SubmitEnforcesRow27OptInAndConsent(t *testing.T) {
	h := newAttestationTestHarness(t, true)

	att := h.seedOfficialChallengeAttempt(t, "bronze-01-constraint-clarity", grade.ArenaRunnerDeterministicLocal)
	issueRec := h.do(t, http.MethodPost, "/api/attestation/receipts", IssueAttestationReceiptRequest{
		SourceKind: "challenge_attempt",
		SourceID:   att.ID,
	}, true)
	if issueRec.Code != http.StatusCreated {
		t.Fatalf("issue receipt status = %d, body = %s", issueRec.Code, issueRec.Body.String())
	}
	var issued AttestationReceiptDTO
	decodeStrict(t, issueRec.Body.Bytes(), &issued)

	// 1. Default OFF (optInContributionEnabled: false) -> 403 CONTRIBUTION_DISABLED.
	offRec := h.do(t, http.MethodPost, "/api/attestation/submit", SubmitAttestationRequest{
		ReceiptID:              issued.ID,
		AuthorConfirmedConsent: true,
	}, true)
	if offRec.Code != http.StatusForbidden {
		t.Fatalf("submit with opt-in OFF status = %d, want 403; body=%s", offRec.Code, offRec.Body.String())
	}
	if code := decodeErrorEnvelope(t, offRec.Body.Bytes()).Error.Code; code != CodeContributionDisabled {
		t.Fatalf("opt-in OFF error code = %q, want %q", code, CodeContributionDisabled)
	}

	// 2. Enable opt-in, but authorConfirmedConsent: false -> 403 CONSENT_REQUIRED.
	h.enableContributionOptIn(t)
	noConsentRec := h.do(t, http.MethodPost, "/api/attestation/submit", SubmitAttestationRequest{
		ReceiptID:              issued.ID,
		AuthorConfirmedConsent: false,
	}, true)
	if noConsentRec.Code != http.StatusForbidden {
		t.Fatalf("submit without consent status = %d, want 403; body=%s", noConsentRec.Code, noConsentRec.Body.String())
	}
	if code := decodeErrorEnvelope(t, noConsentRec.Body.Bytes()).Error.Code; code != CodeConsentRequired {
		t.Fatalf("no-consent error code = %q, want %q", code, CodeConsentRequired)
	}

	// 3. Opt-in ON + authorConfirmedConsent: true -> 201 Created with destination="attestation"
	// and immutable row persisted in contribution_receipts (challenge_attempt mapped to rule_evidence).
	okSubRec := h.do(t, http.MethodPost, "/api/attestation/submit", SubmitAttestationRequest{
		ReceiptID:              issued.ID,
		AuthorConfirmedConsent: true,
	}, true)
	if okSubRec.Code != http.StatusCreated {
		t.Fatalf("submit with opt-in+consent status = %d, want 201; body=%s", okSubRec.Code, okSubRec.Body.String())
	}
	var contribDTO ContributionReceiptDTO
	decodeStrict(t, okSubRec.Body.Bytes(), &contribDTO)
	if contribDTO.Destination != "attestation" {
		t.Fatalf("destination = %q, want attestation", contribDTO.Destination)
	}
	if contribDTO.SourceKind != "rule_evidence" {
		t.Fatalf("sourceKind = %q, want rule_evidence (SQL CHECK mapped from challenge_attempt)", contribDTO.SourceKind)
	}
	if contribDTO.SourceID != issued.ID {
		t.Fatalf("sourceId = %q, want %q", contribDTO.SourceID, issued.ID)
	}
	if contribDTO.RedactorVersion != attestationRedactorVersion {
		t.Fatalf("redactorVersion = %q, want %q", contribDTO.RedactorVersion, attestationRedactorVersion)
	}
	if !strings.HasPrefix(contribDTO.RemoteReceiptID, "local-attestation-staged:") {
		t.Fatalf("remoteReceiptId = %q, want local-attestation-staged: prefix", contribDTO.RemoteReceiptID)
	}
	if len(contribDTO.PayloadSHA256) != 64 {
		t.Fatalf("payloadSha256 = %q, want 64-hex", contribDTO.PayloadSHA256)
	}

	// Verify immutable row exists in contribution_receipts.
	persisted, err := h.store.ListContributionReceipts(context.Background(), 10)
	if err != nil {
		t.Fatalf("ListContributionReceipts: %v", err)
	}
	if len(persisted) != 1 || persisted[0].ID != contribDTO.ID || persisted[0].Destination != "attestation" {
		t.Fatalf("unexpected persisted contribution_receipts: %+v", persisted)
	}

	// 4. Missing receiptId -> 404 NOT_FOUND.
	missingSub := h.do(t, http.MethodPost, "/api/attestation/submit", SubmitAttestationRequest{
		ReceiptID:              "att_missing_000",
		AuthorConfirmedConsent: true,
	}, true)
	if missingSub.Code != http.StatusNotFound {
		t.Fatalf("missing receiptId submit status = %d, want 404", missingSub.Code)
	}
}

func TestAttestationContractSchemaDefsPresent(t *testing.T) {
	contractPath := filepath.Join("..", "..", "api", "schema", "contract.json")
	raw, err := os.ReadFile(contractPath)
	if err != nil {
		t.Fatalf("read contract.json: %v", err)
	}
	var doc struct {
		Defs map[string]json.RawMessage `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse contract.json: %v", err)
	}

	// Verify PLAINTEXT_FORBIDDEN_IN_ATTESTATION is registered in $defs.ErrorCode.
	if !strings.Contains(string(doc.Defs["ErrorCode"]), CodePlaintextForbiddenInAttestation) {
		t.Fatalf("contract.json $defs.ErrorCode missing %q", CodePlaintextForbiddenInAttestation)
	}

	requiredPhase3Defs := []string{
		"AttestationSigningIdentityDTO",
		"AttestationExecutionMetricsDTO",
		"ExecutionReceiptV1DTO",
		"IssueAttestationReceiptRequestDTO",
		"AttestationReceiptDTO",
		"AttestationReceiptListResponseDTO",
		"BuildAttestationMerkleBatchRequestDTO",
		"MerkleInclusionProofDTO",
		"MerkleBatchDTO",
		"AnchorCommitmentDTO",
		"VerifyAttestationRequestDTO",
		"AttestationVerificationReportDTO",
		"SubmitAttestationRequestDTO",
	}
	for _, name := range requiredPhase3Defs {
		defRaw, ok := doc.Defs[name]
		if !ok {
			t.Fatalf("contract.json missing $defs.%s", name)
		}
		var obj struct {
			AdditionalProperties *bool `json:"additionalProperties"`
		}
		if err := json.Unmarshal(defRaw, &obj); err != nil {
			t.Fatalf("unmarshal $defs.%s: %v", name, err)
		}
		if obj.AdditionalProperties == nil || *obj.AdditionalProperties {
			t.Fatalf("contract.json $defs.%s must declare additionalProperties: false", name)
		}
	}
}
