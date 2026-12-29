package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/store"
)

type mockContributionRedactor struct {
	version string
	fn      func(ctx context.Context, contentType string, payload []byte) ([]byte, error)
}

func (m *mockContributionRedactor) Redact(ctx context.Context, contentType string, payload []byte) ([]byte, error) {
	return m.fn(ctx, contentType, payload)
}

func (m *mockContributionRedactor) RedactorVersion() string {
	return m.version
}

type contributionTestEnv struct {
	dataDir string
	store   *store.Store
	gate    *egress.Gate
	server  *Server
	mux     *http.ServeMux
}

func newContributionTestEnv(t *testing.T, redactor egress.Redactor) *contributionTestEnv {
	t.Helper()
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	gate := egress.NewGate(st, redactor, nil)
	fixedNow := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)

	srv, err := NewServer(Dependencies{
		Store:   st,
		Gate:    gate,
		DataDir: dataDir,
		Version: "0.2.0-test",
		StaticFS: fstest.MapFS{
			"index.html": {Data: []byte("<html></html>")},
		},
		Clock: func() time.Time { return fixedNow },
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/privacy/config", srv.handleGetPrivacyConfig)
	mux.HandleFunc("PUT /api/privacy/config", srv.handlePutPrivacyConfig)
	mux.HandleFunc("POST /api/contributions/preview", srv.handlePreviewContribution)
	mux.HandleFunc("POST /api/contributions/submit", srv.handleSubmitContribution)
	mux.HandleFunc("GET /api/contributions/receipts", srv.handleListContributionReceipts)

	return &contributionTestEnv{
		dataDir: dataDir,
		store:   st,
		gate:    gate,
		server:  srv,
		mux:     mux,
	}
}

func (e *contributionTestEnv) doJSON(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return rec
}

func (e *contributionTestEnv) enableContributionOptIn(t *testing.T) {
	t.Helper()
	tr := true
	rec := e.doJSON(t, http.MethodPut, "/api/privacy/config", UpdatePrivacyConfigRequest{
		OptInContributionEnabled: &tr,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("enable opt-in status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func decodeErrorEnvelope(t *testing.T, raw []byte) ErrorEnvelope {
	t.Helper()
	var env ErrorEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("unmarshal ErrorEnvelope (%s): %v", string(raw), err)
	}
	return env
}

func TestPrivacyConfig_DefaultsStrictOFFAndPersists0600(t *testing.T) {
	env := newContributionTestEnv(t, nil)

	// 1. Default GET returns strictly OFF flags and static allow-listed SponsorshipURL.
	rec := env.doJSON(t, http.MethodGet, "/api/privacy/config", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/privacy/config status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var defCfg PrivacyConfigDTO
	decodeStrict(t, rec.Body.Bytes(), &defCfg)
	if defCfg.OptInContributionEnabled {
		t.Fatalf("OptInContributionEnabled default must be false (D-24)")
	}
	if defCfg.CommunityFeedEnabled {
		t.Fatalf("CommunityFeedEnabled default must be false")
	}
	if defCfg.HideSponsorshipLinks {
		t.Fatalf("HideSponsorshipLinks default must be false")
	}
	if defCfg.SponsorshipURL != DefaultSponsorshipURL {
		t.Fatalf("SponsorshipURL = %q, want %q", defCfg.SponsorshipURL, DefaultSponsorshipURL)
	}

	// 2. PUT updates toggles, persists 0600 file, and writes privacy.config.update audit row.
	tr := true
	rec = env.doJSON(t, http.MethodPut, "/api/privacy/config", UpdatePrivacyConfigRequest{
		OptInContributionEnabled: &tr,
		CommunityFeedEnabled:     &tr,
		HideSponsorshipLinks:     &tr,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /api/privacy/config status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var updated PrivacyConfigDTO
	decodeStrict(t, rec.Body.Bytes(), &updated)
	if !updated.OptInContributionEnabled || !updated.CommunityFeedEnabled || !updated.HideSponsorshipLinks {
		t.Fatalf("expected all toggles true after PUT, got %+v", updated)
	}
	if updated.UpdatedAt == "" {
		t.Fatalf("expected non-empty updatedAt")
	}
	if updated.SponsorshipURL != DefaultSponsorshipURL {
		t.Fatalf("SponsorshipURL = %q, want %q", updated.SponsorshipURL, DefaultSponsorshipURL)
	}

	cfgPath := filepath.Join(env.dataDir, "privacy_config.json")
	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat privacy_config.json: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("privacy_config.json mode = %o, want 0600", perm)
	}

	// Verify audit row recorded.
	audits, err := env.store.QueryAudit(context.Background(), 20)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	foundAudit := false
	for _, a := range audits {
		if a.Action == "privacy.config.update" {
			foundAudit = true
			break
		}
	}
	if !foundAudit {
		t.Fatalf("expected privacy.config.update audit row, got %+v", audits)
	}

	// 3. Fresh server instance reading same DataDir loads persisted flags.
	srv2, err := NewServer(Dependencies{
		Store:   env.store,
		DataDir: env.dataDir,
		StaticFS: fstest.MapFS{
			"index.html": {Data: []byte("<html></html>")},
		},
	})
	if err != nil {
		t.Fatalf("NewServer #2: %v", err)
	}
	reloaded := srv2.readPrivacyConfig()
	if !reloaded.OptInContributionEnabled || !reloaded.CommunityFeedEnabled || !reloaded.HideSponsorshipLinks {
		t.Fatalf("expected persisted toggles across restart, got %+v", reloaded)
	}

	// 4. ValidateSponsorshipURL allowlist and tracker rejection.
	validURLs := []string{
		DefaultSponsorshipURL,
		"https://coff.ee/zoorompt",
		"https://ko-fi.com/zoorompt",
		"https://github.com/sponsors/zoorompt",
	}
	for _, u := range validURLs {
		if err := ValidateSponsorshipURL(u); err != nil {
			t.Fatalf("ValidateSponsorshipURL(%q) unexpected error: %v", u, err)
		}
	}

	invalidURLs := []string{
		"",
		"http://buymeacoffee.com/zoorompt",
		"javascript:alert(1)",
		"https://buymeacoffee.com/zoorompt?utm_source=zoorompt",
		"https://buymeacoffee.com/zoorompt?ref=123",
		"https://buymeacoffee.com/zoorompt#fragment",
		"https://evil.example/zoorompt",
		"https://evil.buymeacoffee.com/zoorompt",
		"https://buymeacoffee.com.evil.com/zoorompt",
		"https://user:pass@buymeacoffee.com/zoorompt",
		"https://buymeacoffee.com:8443/zoorompt",
	}
	for _, u := range invalidURLs {
		if err := ValidateSponsorshipURL(u); err == nil {
			t.Fatalf("ValidateSponsorshipURL(%q) expected error, got nil", u)
		}
	}
}

func TestContribution_RT11_DefaultOFFBlocked(t *testing.T) {
	env := newContributionTestEnv(t, nil)

	// Preview works for shareable feedback to inspect payload,
	// but submit MUST fail with 403 CONTRIBUTION_DISABLED while opt-in is default OFF (D-24).
	prevRec := env.doJSON(t, http.MethodPost, "/api/contributions/preview", ContributionPreviewRequest{
		SourceKind:   "feedback",
		SourceID:     "general",
		Category:     "ux",
		FeedbackNote: "Clean timeline view",
	})
	if prevRec.Code != http.StatusOK {
		t.Fatalf("preview status = %d, body = %s", prevRec.Code, prevRec.Body.String())
	}
	var preview ContributionPreviewDTO
	decodeStrict(t, prevRec.Body.Bytes(), &preview)

	subRec := env.doJSON(t, http.MethodPost, "/api/contributions/submit", ContributionSubmitRequest{
		SourceKind:             "feedback",
		SourceID:               "general",
		Category:               "ux",
		FeedbackNote:           "Clean timeline view",
		AuthorConfirmedConsent: true,
		ConsentPayloadSHA256:   preview.PayloadSHA256,
	})
	if subRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 CONTRIBUTION_DISABLED, got %d (%s)", subRec.Code, subRec.Body.String())
	}
	errEnv := decodeErrorEnvelope(t, subRec.Body.Bytes())
	if errEnv.Error.Code != CodeContributionDisabled {
		t.Fatalf("error code = %q, want %q", errEnv.Error.Code, CodeContributionDisabled)
	}

	recs, err := env.store.ListContributionReceipts(context.Background(), 10)
	if err != nil {
		t.Fatalf("ListContributionReceipts: %v", err)
	}
	if len(recs) != 0 {
		t.Fatalf("expected 0 receipts when opt-in disabled, got %d", len(recs))
	}
}

func TestContribution_RT11_LocalOnlyHardBlocked(t *testing.T) {
	env := newContributionTestEnv(t, nil)
	env.enableContributionOptIn(t)

	proj, err := env.store.CreateProject(context.Background(), "Private Legal Prompts", store.ClassLocalOnly)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	// 1. Preview MUST hard-block local-only with 403 EGRESS_DENIED and zero preview payload.
	prevRec := env.doJSON(t, http.MethodPost, "/api/contributions/preview", ContributionPreviewRequest{
		SourceKind:   "feedback",
		SourceID:     "general",
		ProjectID:    proj.ID,
		FeedbackNote: "Should never preview",
	})
	if prevRec.Code != http.StatusForbidden {
		t.Fatalf("preview local-only status = %d, want 403 (%s)", prevRec.Code, prevRec.Body.String())
	}
	errEnv := decodeErrorEnvelope(t, prevRec.Body.Bytes())
	if errEnv.Error.Code != CodeEgressDenied {
		t.Fatalf("preview error code = %q, want %q", errEnv.Error.Code, CodeEgressDenied)
	}
	if strings.Contains(prevRec.Body.String(), "Should never preview") {
		t.Fatalf("local-only preview response leaked payload text: %s", prevRec.Body.String())
	}

	// 2. Submit MUST hard-block local-only with 403 EGRESS_DENIED even when opt-in ON & consent confirmed.
	subRec := env.doJSON(t, http.MethodPost, "/api/contributions/submit", ContributionSubmitRequest{
		SourceKind:             "feedback",
		SourceID:               "general",
		ProjectID:              proj.ID,
		FeedbackNote:           "Should never submit",
		AuthorConfirmedConsent: true,
		ConsentPayloadSHA256:   strings.Repeat("a", 64),
	})
	if subRec.Code != http.StatusForbidden {
		t.Fatalf("submit local-only status = %d, want 403 (%s)", subRec.Code, subRec.Body.String())
	}
	errEnv = decodeErrorEnvelope(t, subRec.Body.Bytes())
	if errEnv.Error.Code != CodeEgressDenied {
		t.Fatalf("submit error code = %q, want %q", errEnv.Error.Code, CodeEgressDenied)
	}

	recs, err := env.store.ListContributionReceipts(context.Background(), 10)
	if err != nil {
		t.Fatalf("ListContributionReceipts: %v", err)
	}
	if len(recs) != 0 {
		t.Fatalf("expected 0 receipts for local-only project, got %d", len(recs))
	}
}

func TestContribution_RT11_RedactedFailClosedAndSuccessWithMockRedactor(t *testing.T) {
	// Part A: Fail closed (403 REDACTION_FAILED) when no redactor is configured.
	envNoRedactor := newContributionTestEnv(t, nil)
	envNoRedactor.enableContributionOptIn(t)

	redProjA, err := envNoRedactor.store.CreateProject(context.Background(), "Customer Support Redacted", store.ClassRedacted)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	prevRec := envNoRedactor.doJSON(t, http.MethodPost, "/api/contributions/preview", ContributionPreviewRequest{
		SourceKind:   "feedback",
		SourceID:     "general",
		ProjectID:    redProjA.ID,
		FeedbackNote: "Mentions ACME-CORP internal ticket",
	})
	if prevRec.Code != http.StatusForbidden {
		t.Fatalf("preview without redactor status = %d, want 403 (%s)", prevRec.Code, prevRec.Body.String())
	}
	if code := decodeErrorEnvelope(t, prevRec.Body.Bytes()).Error.Code; code != CodeRedactionFailed {
		t.Fatalf("preview without redactor code = %q, want %q", code, CodeRedactionFailed)
	}

	subRec := envNoRedactor.doJSON(t, http.MethodPost, "/api/contributions/submit", ContributionSubmitRequest{
		SourceKind:             "feedback",
		SourceID:               "general",
		ProjectID:              redProjA.ID,
		FeedbackNote:           "Mentions ACME-CORP internal ticket",
		AuthorConfirmedConsent: true,
		ConsentPayloadSHA256:   strings.Repeat("b", 64),
	})
	if subRec.Code != http.StatusForbidden {
		t.Fatalf("submit without redactor status = %d, want 403 (%s)", subRec.Code, subRec.Body.String())
	}
	if code := decodeErrorEnvelope(t, subRec.Body.Bytes()).Error.Code; code != CodeRedactionFailed {
		t.Fatalf("submit without redactor code = %q, want %q", code, CodeRedactionFailed)
	}

	// Part B: Fail closed when redactor returns an error.
	envErrRedactor := newContributionTestEnv(t, &mockContributionRedactor{
		version: "broken-redactor-0.1",
		fn: func(_ context.Context, _ string, _ []byte) ([]byte, error) {
			return nil, errors.New("redactor crashed")
		},
	})
	envErrRedactor.enableContributionOptIn(t)
	redProjErr, err := envErrRedactor.store.CreateProject(context.Background(), "Redacted Error Case", store.ClassRedacted)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	errPrev := envErrRedactor.doJSON(t, http.MethodPost, "/api/contributions/preview", ContributionPreviewRequest{
		SourceKind:   "feedback",
		SourceID:     "general",
		ProjectID:    redProjErr.ID,
		FeedbackNote: "Any text",
	})
	if errPrev.Code != http.StatusForbidden || decodeErrorEnvelope(t, errPrev.Body.Bytes()).Error.Code != CodeRedactionFailed {
		t.Fatalf("expected 403 REDACTION_FAILED for erroring redactor, got %d (%s)", errPrev.Code, errPrev.Body.String())
	}

	// Part C: Succeeds with deterministic mock redactor + matching redacted SHA-256.
	envOK := newContributionTestEnv(t, &mockContributionRedactor{
		version: "mock-redactor-1.2",
		fn: func(_ context.Context, _ string, payload []byte) ([]byte, error) {
			return bytes.ReplaceAll(payload, []byte("ACME-CORP"), []byte("[REDACTED]")), nil
		},
	})
	envOK.enableContributionOptIn(t)
	redProjOK, err := envOK.store.CreateProject(context.Background(), "Redacted OK Project", store.ClassRedacted)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	okPrevRec := envOK.doJSON(t, http.MethodPost, "/api/contributions/preview", ContributionPreviewRequest{
		SourceKind:   "feedback",
		SourceID:     "general",
		ProjectID:    redProjOK.ID,
		Category:     "bug",
		FeedbackNote: "Issue seen with ACME-CORP prompt",
	})
	if okPrevRec.Code != http.StatusOK {
		t.Fatalf("preview with mock redactor status = %d, body = %s", okPrevRec.Code, okPrevRec.Body.String())
	}
	var preview ContributionPreviewDTO
	decodeStrict(t, okPrevRec.Body.Bytes(), &preview)
	if preview.DataClass != string(store.ClassRedacted) || !preview.Redacted {
		t.Fatalf("expected redacted preview, got %+v", preview)
	}
	if preview.RedactorVersion != "mock-redactor-1.2" {
		t.Fatalf("RedactorVersion = %q, want mock-redactor-1.2", preview.RedactorVersion)
	}
	if strings.Contains(preview.PayloadJSON, "ACME-CORP") || !strings.Contains(preview.PayloadJSON, "[REDACTED]") {
		t.Fatalf("expected redacted payload without ACME-CORP, got %s", preview.PayloadJSON)
	}

	okSubRec := envOK.doJSON(t, http.MethodPost, "/api/contributions/submit", ContributionSubmitRequest{
		SourceKind:             "feedback",
		SourceID:               "general",
		ProjectID:              redProjOK.ID,
		Category:               "bug",
		FeedbackNote:           "Issue seen with ACME-CORP prompt",
		AuthorConfirmedConsent: true,
		ConsentPayloadSHA256:   preview.PayloadSHA256,
	})
	if okSubRec.Code != http.StatusCreated {
		t.Fatalf("submit redacted status = %d, want 201 (%s)", okSubRec.Code, okSubRec.Body.String())
	}
	var receipt ContributionReceiptDTO
	decodeStrict(t, okSubRec.Body.Bytes(), &receipt)
	if receipt.DataClass != string(store.ClassRedacted) {
		t.Fatalf("receipt.DataClass = %q, want redacted", receipt.DataClass)
	}
	if receipt.RedactorVersion != "mock-redactor-1.2" {
		t.Fatalf("receipt.RedactorVersion = %q, want mock-redactor-1.2", receipt.RedactorVersion)
	}
	if receipt.PayloadSHA256 != preview.PayloadSHA256 {
		t.Fatalf("receipt.PayloadSHA256 = %q, want %q", receipt.PayloadSHA256, preview.PayloadSHA256)
	}
	if strings.Contains(receipt.SummaryJSON, "ACME-CORP") {
		t.Fatalf("receipt SummaryJSON leaked unredacted text: %s", receipt.SummaryJSON)
	}
}

func TestContribution_RT11_BaitAndSwitchSHA256MismatchRejected(t *testing.T) {
	env := newContributionTestEnv(t, nil)
	env.enableContributionOptIn(t)

	// 1. Preview payload A.
	prevRec := env.doJSON(t, http.MethodPost, "/api/contributions/preview", ContributionPreviewRequest{
		SourceKind:   "feedback",
		SourceID:     "general",
		Category:     "feature",
		FeedbackNote: "Payload A: author consented to this exact text",
	})
	if prevRec.Code != http.StatusOK {
		t.Fatalf("preview A status = %d, body = %s", prevRec.Code, prevRec.Body.String())
	}
	var previewA ContributionPreviewDTO
	decodeStrict(t, prevRec.Body.Bytes(), &previewA)

	// 2. Submit payload B with payload A's SHA-256 -> MUST be rejected with 403 CONSENT_REQUIRED.
	subRec := env.doJSON(t, http.MethodPost, "/api/contributions/submit", ContributionSubmitRequest{
		SourceKind:             "feedback",
		SourceID:               "general",
		Category:               "feature",
		FeedbackNote:           "Payload B: swapped after preview!",
		AuthorConfirmedConsent: true,
		ConsentPayloadSHA256:   previewA.PayloadSHA256,
	})
	if subRec.Code != http.StatusForbidden {
		t.Fatalf("bait-and-switch status = %d, want 403 (%s)", subRec.Code, subRec.Body.String())
	}
	if code := decodeErrorEnvelope(t, subRec.Body.Bytes()).Error.Code; code != CodeConsentRequired {
		t.Fatalf("bait-and-switch code = %q, want %q", code, CodeConsentRequired)
	}

	// 3. Submit without authorConfirmedConsent=true -> MUST be rejected with 403 CONSENT_REQUIRED.
	noConsentRec := env.doJSON(t, http.MethodPost, "/api/contributions/submit", ContributionSubmitRequest{
		SourceKind:             "feedback",
		SourceID:               "general",
		Category:               "feature",
		FeedbackNote:           "Payload A: author consented to this exact text",
		AuthorConfirmedConsent: false,
		ConsentPayloadSHA256:   previewA.PayloadSHA256,
	})
	if noConsentRec.Code != http.StatusForbidden {
		t.Fatalf("missing consent status = %d, want 403 (%s)", noConsentRec.Code, noConsentRec.Body.String())
	}
	if code := decodeErrorEnvelope(t, noConsentRec.Body.Bytes()).Error.Code; code != CodeConsentRequired {
		t.Fatalf("missing consent code = %q, want %q", code, CodeConsentRequired)
	}

	recs, err := env.store.ListContributionReceipts(context.Background(), 10)
	if err != nil {
		t.Fatalf("ListContributionReceipts: %v", err)
	}
	if len(recs) != 0 {
		t.Fatalf("expected 0 receipts after rejected submissions, got %d", len(recs))
	}
}

func TestContribution_RT11_INF15SecretScanBlocksLiveKeyWithoutEcho(t *testing.T) {
	env := newContributionTestEnv(t, nil)
	env.enableContributionOptIn(t)

	syntheticKey := "sk-ant-api03-TESTSYNTHETICKEY0123456789ABCDEF"
	noteWithSecret := "Accidental paste of key: " + syntheticKey

	// 1. Preview MUST reject with 403 SECRET_DETECTED and NEVER echo the secret.
	prevRec := env.doJSON(t, http.MethodPost, "/api/contributions/preview", ContributionPreviewRequest{
		SourceKind:   "feedback",
		SourceID:     "general",
		Category:     "bug",
		FeedbackNote: noteWithSecret,
	})
	if prevRec.Code != http.StatusForbidden {
		t.Fatalf("preview with secret status = %d, want 403 (%s)", prevRec.Code, prevRec.Body.String())
	}
	if code := decodeErrorEnvelope(t, prevRec.Body.Bytes()).Error.Code; code != CodeSecretDetected {
		t.Fatalf("preview secret code = %q, want %q", code, CodeSecretDetected)
	}
	if strings.Contains(prevRec.Body.String(), syntheticKey) || strings.Contains(prevRec.Body.String(), "sk-ant-api03") {
		t.Fatalf("preview error response echoed secret bytes (N-08 violation): %s", prevRec.Body.String())
	}

	// 2. Direct submit (even with exact precomputed SHA-256) MUST reject with 403 SECRET_DETECTED and NEVER echo secret.
	in, err := normalizeContributionInput("feedback", "general", "", noteWithSecret, "bug")
	if err != nil {
		t.Fatalf("normalizeContributionInput: %v", err)
	}
	_, rawBytes, err := env.server.resolveContribution(context.Background(), in)
	if err != nil {
		t.Fatalf("resolveContribution: %v", err)
	}
	exactSHA := sha256HexLower(rawBytes)

	subRec := env.doJSON(t, http.MethodPost, "/api/contributions/submit", ContributionSubmitRequest{
		SourceKind:             "feedback",
		SourceID:               "general",
		Category:               "bug",
		FeedbackNote:           noteWithSecret,
		AuthorConfirmedConsent: true,
		ConsentPayloadSHA256:   exactSHA,
	})
	if subRec.Code != http.StatusForbidden {
		t.Fatalf("submit with secret status = %d, want 403 (%s)", subRec.Code, subRec.Body.String())
	}
	if code := decodeErrorEnvelope(t, subRec.Body.Bytes()).Error.Code; code != CodeSecretDetected {
		t.Fatalf("submit secret code = %q, want %q", code, CodeSecretDetected)
	}
	if strings.Contains(subRec.Body.String(), syntheticKey) || strings.Contains(subRec.Body.String(), "sk-ant-api03") {
		t.Fatalf("submit error response echoed secret bytes (N-08 violation): %s", subRec.Body.String())
	}

	// 3. Audit log must also contain zero secret bytes (N-08).
	audits, err := env.store.QueryAudit(context.Background(), 50)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	for _, a := range audits {
		if strings.Contains(a.Outcome, syntheticKey) || strings.Contains(a.Target, syntheticKey) {
			t.Fatalf("audit entry leaked secret bytes (N-08 violation): %+v", a)
		}
	}

	recs, err := env.store.ListContributionReceipts(context.Background(), 10)
	if err != nil {
		t.Fatalf("ListContributionReceipts: %v", err)
	}
	if len(recs) != 0 {
		t.Fatalf("expected 0 receipts when secret detected, got %d", len(recs))
	}
}

func TestContribution_ShareablePreviewSubmitAndAppendOnlyReceipts(t *testing.T) {
	env := newContributionTestEnv(t, nil)

	// 1. Receipts list starts as empty JSON array (never null).
	emptyRec := env.doJSON(t, http.MethodGet, "/api/contributions/receipts", nil)
	if emptyRec.Code != http.StatusOK {
		t.Fatalf("GET /api/contributions/receipts status = %d, body = %s", emptyRec.Code, emptyRec.Body.String())
	}
	if !strings.Contains(emptyRec.Body.String(), `"items":[]`) {
		t.Fatalf("expected empty items array, got %s", emptyRec.Body.String())
	}

	env.enableContributionOptIn(t)

	// 2. Shareable feedback: preview -> submit -> receipt created.
	prevRec := env.doJSON(t, http.MethodPost, "/api/contributions/preview", ContributionPreviewRequest{
		SourceKind:   "feedback",
		SourceID:     "general",
		Category:     "benchmark",
		FeedbackNote: "Placement sensitivity heatmap was helpful",
	})
	if prevRec.Code != http.StatusOK {
		t.Fatalf("preview status = %d, body = %s", prevRec.Code, prevRec.Body.String())
	}
	var preview ContributionPreviewDTO
	decodeStrict(t, prevRec.Body.Bytes(), &preview)
	if preview.DataClass != string(store.ClassShareable) {
		t.Fatalf("DataClass = %q, want shareable", preview.DataClass)
	}
	if preview.Redacted || preview.RedactorVersion != "" {
		t.Fatalf("shareable preview should not be redacted: %+v", preview)
	}
	if !preview.SecretScanPassed {
		t.Fatalf("expected SecretScanPassed=true")
	}
	if preview.ByteSize != len(preview.PayloadJSON) {
		t.Fatalf("ByteSize = %d, want %d", preview.ByteSize, len(preview.PayloadJSON))
	}
	if preview.PayloadSHA256 != sha256HexLower([]byte(preview.PayloadJSON)) {
		t.Fatalf("PayloadSHA256 mismatch: got %q", preview.PayloadSHA256)
	}

	subRec := env.doJSON(t, http.MethodPost, "/api/contributions/submit", ContributionSubmitRequest{
		SourceKind:             "feedback",
		SourceID:               "general",
		Category:               "benchmark",
		FeedbackNote:           "Placement sensitivity heatmap was helpful",
		AuthorConfirmedConsent: true,
		ConsentPayloadSHA256:   preview.PayloadSHA256,
	})
	if subRec.Code != http.StatusCreated {
		t.Fatalf("submit status = %d, want 201 (%s)", subRec.Code, subRec.Body.String())
	}
	var receipt ContributionReceiptDTO
	decodeStrict(t, subRec.Body.Bytes(), &receipt)
	if receipt.ID == "" || receipt.SourceKind != "feedback" || receipt.SourceID != "general" {
		t.Fatalf("unexpected receipt metadata: %+v", receipt)
	}
	if receipt.DataClass != string(store.ClassShareable) {
		t.Fatalf("receipt.DataClass = %q, want shareable", receipt.DataClass)
	}
	if receipt.PayloadSHA256 != preview.PayloadSHA256 {
		t.Fatalf("receipt.PayloadSHA256 = %q, want %q", receipt.PayloadSHA256, preview.PayloadSHA256)
	}
	if receipt.Destination != string(egress.DestContribution) {
		t.Fatalf("receipt.Destination = %q, want %q", receipt.Destination, egress.DestContribution)
	}
	if !strings.HasPrefix(receipt.RemoteReceiptID, "local-receipt:") {
		t.Fatalf("receipt.RemoteReceiptID = %q, want local-receipt: prefix", receipt.RemoteReceiptID)
	}
	if receipt.SummaryJSON != preview.PayloadJSON {
		t.Fatalf("receipt.SummaryJSON = %s, want %s", receipt.SummaryJSON, preview.PayloadJSON)
	}

	// 3. Also test a shareable placement_sweep contribution (verifies D-10f sweep derivation & zero path leakage).
	ctx := context.Background()
	shareProj, err := env.store.CreateProject(ctx, "Open Benchmark Project", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	manifestHash, _, err := env.store.Blobs().Put([]byte(`{"files":[]}`))
	if err != nil {
		t.Fatalf("Put manifest blob: %v", err)
	}
	verID := store.HashBytes([]byte("shareable-version-v1"))
	if err := env.store.PutPromptVersion(ctx, store.PromptVersion{
		ID:           verID,
		Kind:         "file",
		ManifestBlob: manifestHash,
	}); err != nil {
		t.Fatalf("PutPromptVersion: %v", err)
	}
	if err := env.store.AddProjectPrompt(ctx, shareProj.ID, verID); err != nil {
		t.Fatalf("AddProjectPrompt: %v", err)
	}
	sweep, err := env.store.AppendPlacementSweep(ctx, store.PlacementSweepRecord{
		ProjectID:        shareProj.ID,
		BaseVersionID:    verID,
		FilePath:         "/Users/secretuser/private/prompt.md",
		TargetBlockID:    "blk-1",
		TargetRole:       "constraint",
		ArmsJSON:         `["top","middle","bottom"]`,
		Status:           "completed",
		SensitivityScore: 0.72,
		LITMDelta:        -0.18,
		RecommendedPos:   "top",
		ReportJSON:       `{"winner":"top"}`,
	})
	if err != nil {
		t.Fatalf("AppendPlacementSweep: %v", err)
	}

	sweepPrevRec := env.doJSON(t, http.MethodPost, "/api/contributions/preview", ContributionPreviewRequest{
		SourceKind: "placement_sweep",
		SourceID:   sweep.ID,
	})
	if sweepPrevRec.Code != http.StatusOK {
		t.Fatalf("placement_sweep preview status = %d, body = %s", sweepPrevRec.Code, sweepPrevRec.Body.String())
	}
	var sweepPreview ContributionPreviewDTO
	decodeStrict(t, sweepPrevRec.Body.Bytes(), &sweepPreview)
	if strings.Contains(sweepPreview.PayloadJSON, "/Users/secretuser") {
		t.Fatalf("placement_sweep payload leaked local filesystem path: %s", sweepPreview.PayloadJSON)
	}

	sweepSubRec := env.doJSON(t, http.MethodPost, "/api/contributions/submit", ContributionSubmitRequest{
		SourceKind:             "placement_sweep",
		SourceID:               sweep.ID,
		AuthorConfirmedConsent: true,
		ConsentPayloadSHA256:   sweepPreview.PayloadSHA256,
	})
	if sweepSubRec.Code != http.StatusCreated {
		t.Fatalf("placement_sweep submit status = %d, body = %s", sweepSubRec.Code, sweepSubRec.Body.String())
	}

	// 4. GET /api/contributions/receipts returns both persisted append-only receipts.
	listRec := env.doJSON(t, http.MethodGet, "/api/contributions/receipts", nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("GET /api/contributions/receipts status = %d, body = %s", listRec.Code, listRec.Body.String())
	}
	var listResp ContributionReceiptListResponse
	decodeStrict(t, listRec.Body.Bytes(), &listResp)
	if len(listResp.Items) != 2 {
		t.Fatalf("expected 2 contribution receipts, got %d (%+v)", len(listResp.Items), listResp.Items)
	}
	// Verify both IDs are present.
	foundFeedback := false
	foundSweep := false
	for _, it := range listResp.Items {
		if it.ID == receipt.ID && it.SourceKind == "feedback" {
			foundFeedback = true
		}
		if it.SourceKind == "placement_sweep" && it.SourceID == sweep.ID {
			foundSweep = true
		}
	}
	if !foundFeedback || !foundSweep {
		t.Fatalf("missing expected receipts in list: %+v", listResp.Items)
	}
}
