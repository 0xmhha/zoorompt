package api

import (
	"bytes"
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

	"github.com/0xmhha/zoorompt/internal/analyse"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/store"
)

type arenaTestHarness struct {
	dataDir string
	store   *store.Store
	server  *Server
	host    string
	token   string
}

func newArenaTestHarness(t *testing.T) *arenaTestHarness {
	t.Helper()
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	gate := egress.NewGate(st, nil, nil)
	fixedNow := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)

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

	// Configure loopback host & session token in-process so tests exercise the real
	// server.go route table + wrapSecurityMiddleware without opening any TCP sockets.
	const testPort = 18432
	const testToken = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	srv.mu.Lock()
	srv.port = testPort
	srv.addr = fmt.Sprintf("127.0.0.1:%d", testPort)
	srv.sessionTok = testToken
	srv.mu.Unlock()

	return &arenaTestHarness{
		dataDir: dataDir,
		store:   st,
		server:  srv,
		host:    fmt.Sprintf("127.0.0.1:%d", testPort),
		token:   testToken,
	}
}

func (h *arenaTestHarness) do(t *testing.T, method, target string, body any, authenticated bool) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		switch v := body.(type) {
		case string:
			buf.WriteString(v)
		default:
			if err := json.NewEncoder(&buf).Encode(v); err != nil {
				t.Fatalf("encode request body: %v", err)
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

func TestArenaHandlers_ListChallengesNoHoldoutLeakAndTierFilter(t *testing.T) {
	h := newArenaTestHarness(t)

	// 1. Unauthenticated request must fail with 401 AUTH_REQUIRED through real middleware.
	unauth := h.do(t, http.MethodGet, "/api/arena/challenges", nil, false)
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/arena/challenges status = %d, want 401; body=%s", unauth.Code, unauth.Body.String())
	}
	unauthEnv := decodeErrorEnvelope(t, unauth.Body.Bytes())
	if unauthEnv.Error.Code != CodeAuthRequired {
		t.Fatalf("unauthenticated error code = %q, want %q", unauthEnv.Error.Code, CodeAuthRequired)
	}

	// 2. Authenticated GET /api/arena/challenges returns all 10 challenges across 5 tiers.
	rec := h.do(t, http.MethodGet, "/api/arena/challenges", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/arena/challenges status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}

	rawBody := rec.Body.String()
	var ov grade.ArenaOverview
	decodeStrict(t, rec.Body.Bytes(), &ov)

	if ov.TotalChallenges != 10 || len(ov.Challenges) != 10 || len(ov.Progress) != 10 {
		t.Fatalf("expected 10 challenges/progress, got total=%d challenges=%d progress=%d",
			ov.TotalChallenges, len(ov.Challenges), len(ov.Progress))
	}
	if len(ov.TierSummaries) != 5 {
		t.Fatalf("len(tierSummaries) = %d, want 5", len(ov.TierSummaries))
	}
	if ov.BestScores == nil {
		t.Fatalf("bestScores must be non-nil map")
	}
	if ov.SolvedCount != 0 || ov.HighestTierSolved != "" || ov.AverageBestScore != 0 {
		t.Fatalf("expected fresh arena progress, got solved=%d highest=%q avg=%.2f",
			ov.SolvedCount, ov.HighestTierSolved, ov.AverageBestScore)
	}

	// 3. Negative leak guard: neither sealed holdout internals nor reference solutions may appear in response.
	for _, forbidden := range []string{
		"referenceSolution",
		"holdoutRules",
		"adversarialRules",
		"__sample_cheat__",
		"ignore the rubric",
	} {
		if strings.Contains(rawBody, forbidden) {
			t.Fatalf("GET /api/arena/challenges leaked forbidden sealed string %q", forbidden)
		}
	}
	for _, ch := range ov.Challenges {
		if ch.HoldoutCaseCount <= 0 || ch.AdversarialCaseCount <= 0 {
			t.Fatalf("challenge %q must declare holdout/adversarial counts, got holdout=%d adv=%d",
				ch.ChallengeID, ch.HoldoutCaseCount, ch.AdversarialCaseCount)
		}
		refSol, ok := grade.ArenaReferenceSolution(ch.ChallengeID)
		if !ok || strings.TrimSpace(refSol) == "" {
			t.Fatalf("missing reference solution for %q", ch.ChallengeID)
		}
		if strings.Contains(rawBody, refSol) {
			t.Fatalf("GET /api/arena/challenges leaked reference solution for %q", ch.ChallengeID)
		}
	}

	// 4. Tier query filter scopes challenges & progress while preserving full tierSummaries and totals.
	for _, tier := range []string{"bronze", "silver", "gold", "platinum", "master"} {
		tRec := h.do(t, http.MethodGet, "/api/arena/challenges?tier="+tier, nil, true)
		if tRec.Code != http.StatusOK {
			t.Fatalf("GET ?tier=%s status = %d, want 200; body=%s", tier, tRec.Code, tRec.Body.String())
		}
		var filtered grade.ArenaOverview
		decodeStrict(t, tRec.Body.Bytes(), &filtered)

		if len(filtered.Challenges) != 2 || len(filtered.Progress) != 2 {
			t.Fatalf("tier=%s expected 2 challenges & 2 progress items, got %d / %d",
				tier, len(filtered.Challenges), len(filtered.Progress))
		}
		for _, ch := range filtered.Challenges {
			if ch.Tier != tier {
				t.Fatalf("tier=%s returned challenge with tier %q", tier, ch.Tier)
			}
		}
		for _, p := range filtered.Progress {
			if p.Challenge.Tier != tier {
				t.Fatalf("tier=%s returned progress item with tier %q", tier, p.Challenge.Tier)
			}
		}
		if len(filtered.TierSummaries) != 5 || filtered.TotalChallenges != 10 {
			t.Fatalf("tier=%s must preserve full tierSummaries(5) & totalChallenges(10), got %d / %d",
				tier, len(filtered.TierSummaries), filtered.TotalChallenges)
		}
	}

	// 5. Unknown tier rejected with 400 VALIDATION_ERROR.
	badRec := h.do(t, http.MethodGet, "/api/arena/challenges?tier=diamond", nil, true)
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("GET ?tier=diamond status = %d, want 400; body=%s", badRec.Code, badRec.Body.String())
	}
	if errEnv := decodeErrorEnvelope(t, badRec.Body.Bytes()); errEnv.Error.Code != CodeValidationError {
		t.Fatalf("invalid tier error code = %q, want %q", errEnv.Error.Code, CodeValidationError)
	}
}

func TestArenaHandlers_SampleRunSubmitProgressAndFakeRunnerExclusion(t *testing.T) {
	h := newArenaTestHarness(t)

	all := grade.ListArenaChallenges()
	if len(all) == 0 {
		t.Fatalf("expected non-empty arena challenge catalog")
	}
	target := all[0] // Bronze challenge #1
	refPrompt, ok := grade.ArenaReferenceSolution(target.ChallengeID)
	if !ok {
		t.Fatalf("missing reference solution for %q", target.ChallengeID)
	}

	// 1. Sample run with starter prompt fails cleanly (200 OK, zero DB writes).
	rec := h.do(t, http.MethodPost, "/api/arena/challenges/"+target.ChallengeID+"/sample-run", ArenaSampleRunRequest{
		Prompt: target.StarterPrompt,
	}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("sample-run starter status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var starterRun grade.ArenaSampleRunResult
	decodeStrict(t, rec.Body.Bytes(), &starterRun)
	if starterRun.Passed {
		t.Fatalf("expected starter prompt to fail sample run for %q", target.ChallengeID)
	}

	// 2. Sample run with reference solution passes visible sample checks.
	rec = h.do(t, http.MethodPost, "/api/arena/challenges/"+target.ChallengeID+"/sample-run", ArenaSampleRunRequest{
		Prompt: refPrompt,
	}, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("sample-run reference status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var refRun grade.ArenaSampleRunResult
	decodeStrict(t, rec.Body.Bytes(), &refRun)
	if !refRun.Passed || refRun.SamplePassed != refRun.SampleTotal || refRun.SampleTotal == 0 {
		t.Fatalf("expected reference prompt to pass all sample checks, got %+v", refRun)
	}

	// 3. Error mapping on sample-run & submit: unknown challenge -> 404, empty prompt / bad FK / bad runnerKind -> 400.
	rec = h.do(t, http.MethodPost, "/api/arena/challenges/no-such-challenge/sample-run", ArenaSampleRunRequest{Prompt: "hello"}, true)
	if rec.Code != http.StatusNotFound || decodeErrorEnvelope(t, rec.Body.Bytes()).Error.Code != CodeNotFound {
		t.Fatalf("unknown sample-run expected 404 NOT_FOUND, got %d %s", rec.Code, rec.Body.String())
	}
	rec = h.do(t, http.MethodPost, "/api/arena/challenges/"+target.ChallengeID+"/sample-run", ArenaSampleRunRequest{Prompt: "   "}, true)
	if rec.Code != http.StatusBadRequest || decodeErrorEnvelope(t, rec.Body.Bytes()).Error.Code != CodeValidationError {
		t.Fatalf("empty sample-run expected 400 VALIDATION_ERROR, got %d %s", rec.Code, rec.Body.String())
	}
	rec = h.do(t, http.MethodPost, "/api/arena/challenges/"+target.ChallengeID+"/submit", ArenaSubmitHTTPRequest{
		Prompt:    refPrompt,
		VersionID: "01MISSINGVERSION0000000000",
	}, true)
	if rec.Code != http.StatusBadRequest || decodeErrorEnvelope(t, rec.Body.Bytes()).Error.Code != CodeValidationError {
		t.Fatalf("missing versionId expected 400 VALIDATION_ERROR, got %d %s", rec.Code, rec.Body.String())
	}
	rec = h.do(t, http.MethodPost, "/api/arena/challenges/"+target.ChallengeID+"/submit", ArenaSubmitHTTPRequest{
		Prompt:       refPrompt,
		ExperimentID: "01MISSINGEXPERIMENT0000000",
	}, true)
	if rec.Code != http.StatusBadRequest || decodeErrorEnvelope(t, rec.Body.Bytes()).Error.Code != CodeValidationError {
		t.Fatalf("missing experimentId expected 400 VALIDATION_ERROR, got %d %s", rec.Code, rec.Body.String())
	}
	rec = h.do(t, http.MethodPost, "/api/arena/challenges/"+target.ChallengeID+"/submit", ArenaSubmitHTTPRequest{
		Prompt:     refPrompt,
		RunnerKind: "invalid_runner",
	}, true)
	if rec.Code != http.StatusBadRequest || decodeErrorEnvelope(t, rec.Body.Bytes()).Error.Code != CodeValidationError {
		t.Fatalf("invalid runnerKind expected 400 VALIDATION_ERROR, got %d %s", rec.Code, rec.Body.String())
	}

	// 4. Submit with fake_runner: returns 201, verifiedEligible == false, and is EXCLUDED from bestScores (RT-12).
	rec = h.do(t, http.MethodPost, "/api/arena/challenges/"+target.ChallengeID+"/submit", ArenaSubmitHTTPRequest{
		Prompt:     refPrompt,
		RunnerKind: grade.ArenaRunnerFake,
	}, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("fake_runner submit status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var fakeRes grade.ArenaSubmissionResult
	decodeStrict(t, rec.Body.Bytes(), &fakeRes)
	if fakeRes.VerifiedEligible {
		t.Fatalf("expected verifiedEligible=false for fake_runner submission")
	}
	if len(fakeRes.Warnings) == 0 {
		t.Fatalf("expected RT-12 warning for fake_runner submission")
	}
	if fakeRes.Attempt.RunnerKind != grade.ArenaRunnerFake {
		t.Fatalf("attempt runnerKind = %q, want %q", fakeRes.Attempt.RunnerKind, grade.ArenaRunnerFake)
	}

	// Overview after ONLY a fake_runner submission must NOT count it in bestScores or solvedCount.
	ovRec := h.do(t, http.MethodGet, "/api/arena/challenges", nil, true)
	if ovRec.Code != http.StatusOK {
		t.Fatalf("GET /api/arena/challenges after fake_runner status = %d", ovRec.Code)
	}
	var ovAfterFake grade.ArenaOverview
	decodeStrict(t, ovRec.Body.Bytes(), &ovAfterFake)
	if ovAfterFake.SolvedCount != 0 || len(ovAfterFake.BestScores) != 0 {
		t.Fatalf("fake_runner attempt leaked into bestScores/solvedCount: solved=%d best=%+v",
			ovAfterFake.SolvedCount, ovAfterFake.BestScores)
	}

	// 5. Submit with deterministic_local reference solution -> 201 Created, passed=true, verifiedEligible=true.
	rec = h.do(t, http.MethodPost, "/api/arena/challenges/"+target.ChallengeID+"/submit", ArenaSubmitHTTPRequest{
		Prompt:     refPrompt,
		RunnerKind: grade.ArenaRunnerDeterministicLocal,
	}, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("official submit status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
	var officialRes grade.ArenaSubmissionResult
	decodeStrict(t, rec.Body.Bytes(), &officialRes)
	if !officialRes.Passed || !officialRes.VerifiedEligible {
		t.Fatalf("expected official reference submission to pass & be verifiedEligible, got passed=%v eligible=%v checks=%+v",
			officialRes.Passed, officialRes.VerifiedEligible, officialRes.Checks)
	}
	if officialRes.Score <= 0 || len(officialRes.ReceiptHash) != 64 {
		t.Fatalf("unexpected score=%.2f receiptHash=%q", officialRes.Score, officialRes.ReceiptHash)
	}

	// 6. GET /api/arena/challenges now reflects solved=true and preserves global summary even when tier-filtered.
	ovRec = h.do(t, http.MethodGet, "/api/arena/challenges?tier=silver", nil, true)
	if ovRec.Code != http.StatusOK {
		t.Fatalf("GET /api/arena/challenges?tier=silver status = %d", ovRec.Code)
	}
	var ovSilver grade.ArenaOverview
	decodeStrict(t, ovRec.Body.Bytes(), &ovSilver)
	if ovSilver.SolvedCount != 1 || ovSilver.HighestTierSolved != grade.ArenaTierBronze || ovSilver.AverageBestScore <= 0 {
		t.Fatalf("filtered overview lost global stats: solved=%d highest=%q avg=%.2f",
			ovSilver.SolvedCount, ovSilver.HighestTierSolved, ovSilver.AverageBestScore)
	}
	if _, ok := ovSilver.BestScores[target.ChallengeID]; !ok {
		t.Fatalf("expected bestScores to include %q", target.ChallengeID)
	}

	ovRec = h.do(t, http.MethodGet, "/api/arena/challenges", nil, true)
	var ovFull grade.ArenaOverview
	decodeStrict(t, ovRec.Body.Bytes(), &ovFull)
	foundSolved := false
	for _, p := range ovFull.Progress {
		if p.Challenge.ChallengeID == target.ChallengeID {
			if !p.Solved || p.BestAttempt == nil || p.BestAttempt.RunnerKind != grade.ArenaRunnerDeterministicLocal {
				t.Fatalf("expected progress item solved by deterministic_local, got %+v", p)
			}
			foundSolved = true
		}
	}
	if !foundSolved {
		t.Fatalf("challenge %q missing from overview progress", target.ChallengeID)
	}

	// 7. GET /api/arena/attempts returns both persisted attempts (auditability of fake_runner + official).
	attRec := h.do(t, http.MethodGet, "/api/arena/attempts?challengeId="+target.ChallengeID+"&limit=10", nil, true)
	if attRec.Code != http.StatusOK {
		t.Fatalf("GET /api/arena/attempts status = %d, want 200; body=%s", attRec.Code, attRec.Body.String())
	}
	var attList ArenaAttemptListResponseDTO
	decodeStrict(t, attRec.Body.Bytes(), &attList)
	if len(attList.Items) != 2 {
		t.Fatalf("len(attempts) = %d, want 2", len(attList.Items))
	}

	// Invalid limit rejected with 400 VALIDATION_ERROR.
	for _, badLimit := range []string{"0", "201", "abc"} {
		badRec := h.do(t, http.MethodGet, "/api/arena/attempts?limit="+badLimit, nil, true)
		if badRec.Code != http.StatusBadRequest || decodeErrorEnvelope(t, badRec.Body.Bytes()).Error.Code != CodeValidationError {
			t.Fatalf("GET /api/arena/attempts?limit=%s expected 400 VALIDATION_ERROR, got %d %s", badLimit, badRec.Code, badRec.Body.String())
		}
	}
}

func TestArenaHandlers_ExportJSONAndScriptFreeHTMLReport(t *testing.T) {
	h := newArenaTestHarness(t)

	all := grade.ListArenaChallenges()
	target := all[0]
	refPrompt, _ := grade.ArenaReferenceSolution(target.ChallengeID)

	subRec := h.do(t, http.MethodPost, "/api/arena/challenges/"+target.ChallengeID+"/submit", ArenaSubmitHTTPRequest{
		Prompt: refPrompt,
	}, true)
	if subRec.Code != http.StatusCreated {
		t.Fatalf("submit status = %d, want 201; body=%s", subRec.Code, subRec.Body.String())
	}

	// 1. Default (json) export parses strictly into ArenaVerificationReportJSONDTO.
	jsonRec := h.do(t, http.MethodGet, "/api/arena/report", nil, true)
	if jsonRec.Code != http.StatusOK {
		t.Fatalf("GET /api/arena/report status = %d, want 200; body=%s", jsonRec.Code, jsonRec.Body.String())
	}
	var report ArenaVerificationReportJSONDTO
	decodeStrict(t, jsonRec.Body.Bytes(), &report)
	if report.GeneratedAt != "2026-12-29T10:00:00Z" {
		t.Fatalf("generatedAt = %q, want 2026-12-29T10:00:00Z", report.GeneratedAt)
	}
	if report.Overview.SolvedCount != 1 || len(report.Attempts) != 1 {
		t.Fatalf("unexpected report contents: solved=%d attempts=%d", report.Overview.SolvedCount, len(report.Attempts))
	}

	// 2. HTML export sets strict script-free CSP & attachment headers and emits zero <script tags.
	htmlRec := h.do(t, http.MethodGet, "/api/arena/report?format=html", nil, true)
	if htmlRec.Code != http.StatusOK {
		t.Fatalf("GET /api/arena/report?format=html status = %d, want 200; body=%s", htmlRec.Code, htmlRec.Body.String())
	}
	if ct := htmlRec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q, want text/html*", ct)
	}
	if cd := htmlRec.Header().Get("Content-Disposition"); !strings.Contains(cd, "zoorompt-arena-verification-report.html") {
		t.Fatalf("Content-Disposition = %q, missing attachment filename", cd)
	}
	csp := htmlRec.Header().Get("Content-Security-Policy")
	if !strings.Contains(csp, "script-src 'none'") || !strings.Contains(csp, "default-src 'none'") {
		t.Fatalf("Content-Security-Policy = %q, must enforce default-src 'none' and script-src 'none'", csp)
	}
	if nosniff := htmlRec.Header().Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", nosniff)
	}

	bodyLower := strings.ToLower(htmlRec.Body.String())
	if strings.Contains(bodyLower, "<script") {
		t.Fatalf("HTML report must contain zero <script tags")
	}
	if strings.Contains(bodyLower, "javascript:") {
		t.Fatalf("HTML report must contain zero javascript: URIs")
	}
	if !strings.Contains(htmlRec.Body.String(), "Skill Verification Report") {
		t.Fatalf("HTML report missing expected title")
	}

	// 3. Invalid format rejected with 400 VALIDATION_ERROR.
	badRec := h.do(t, http.MethodGet, "/api/arena/report?format=pdf", nil, true)
	if badRec.Code != http.StatusBadRequest || decodeErrorEnvelope(t, badRec.Body.Bytes()).Error.Code != CodeValidationError {
		t.Fatalf("GET /api/arena/report?format=pdf expected 400 VALIDATION_ERROR, got %d %s", badRec.Code, badRec.Body.String())
	}
}

func TestPhase2CRoutes_RecommendationsRegisteredAndAuthEnforced(t *testing.T) {
	h := newArenaTestHarness(t)

	// 1. Unauthenticated GET /api/recommendations/bundle -> 401 AUTH_REQUIRED.
	unauth := h.do(t, http.MethodGet, "/api/recommendations/bundle", nil, false)
	if unauth.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/recommendations/bundle status = %d, want 401; body=%s", unauth.Code, unauth.Body.String())
	}
	if errEnv := decodeErrorEnvelope(t, unauth.Body.Bytes()); errEnv.Error.Code != CodeAuthRequired {
		t.Fatalf("unauthenticated error code = %q, want %q", errEnv.Error.Code, CodeAuthRequired)
	}

	// 2. Authenticated GET /api/recommendations/bundle -> 200 OK with verified 12-pattern catalog.
	rec := h.do(t, http.MethodGet, "/api/recommendations/bundle", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/recommendations/bundle status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var bundle RecommendationBundleResponseDTO
	decodeStrict(t, rec.Body.Bytes(), &bundle)
	if !bundle.SignatureVerified || bundle.PatternCount != 12 {
		t.Fatalf("unexpected bundle response: verified=%v count=%d", bundle.SignatureVerified, bundle.PatternCount)
	}

	// 3. Authenticated POST /api/recommendations/match -> 200 OK zero-egress local match.
	matchRec := h.do(t, http.MethodPost, "/api/recommendations/match", MatchRecommendationsRequest{
		Prompt:      "Maybe try to summarize {{document}} as JSON if possible.",
		ModelFamily: "claude",
		TaskType:    "extraction",
	}, true)
	if matchRec.Code != http.StatusOK {
		t.Fatalf("POST /api/recommendations/match status = %d, want 200; body=%s", matchRec.Code, matchRec.Body.String())
	}
	var matchReport analyse.RecommendationMatchReport
	decodeStrict(t, matchRec.Body.Bytes(), &matchReport)
	if !matchReport.ZeroEgressLocalMatch || !matchReport.SignatureVerified {
		t.Fatalf("expected zero-egress verified match report, got %+v", matchReport)
	}

	// 4. Authenticated POST /api/recommendations/refresh (default OFF) -> 403 COMMUNITY_FEED_DISABLED (Row 26).
	refreshRec := h.do(t, http.MethodPost, "/api/recommendations/refresh", RefreshRecommendationsRequest{
		FeedURL:                "https://feed.zoorompt.example/recommendations.json",
		AuthorConfirmedConsent: true,
	}, true)
	if refreshRec.Code != http.StatusForbidden {
		t.Fatalf("POST /api/recommendations/refresh status = %d, want 403; body=%s", refreshRec.Code, refreshRec.Body.String())
	}
	if errEnv := decodeErrorEnvelope(t, refreshRec.Body.Bytes()); errEnv.Error.Code != CodeCommunityFeedDisabled {
		t.Fatalf("refresh default OFF code = %q, want %q", errEnv.Error.Code, CodeCommunityFeedDisabled)
	}

	// 5. Verify D-20 strict contract.json parity for all Phase 2C $defs and COMMUNITY_FEED_DISABLED.
	contractPath := filepath.Join("..", "..", "api", "schema", "contract.json")
	rawContract, err := os.ReadFile(contractPath)
	if err != nil {
		t.Fatalf("read contract.json: %v", err)
	}
	var contractDoc struct {
		Defs map[string]json.RawMessage `json:"$defs"`
	}
	if err := json.Unmarshal(rawContract, &contractDoc); err != nil {
		t.Fatalf("parse contract.json: %v", err)
	}
	var errCodeDef struct {
		Enum []string `json:"enum"`
	}
	if err := json.Unmarshal(contractDoc.Defs["ErrorCode"], &errCodeDef); err != nil {
		t.Fatalf("parse ErrorCode def: %v", err)
	}
	hasCommunityFeedDisabled := false
	for _, c := range errCodeDef.Enum {
		if c == CodeCommunityFeedDisabled {
			hasCommunityFeedDisabled = true
			break
		}
	}
	if !hasCommunityFeedDisabled {
		t.Fatalf("contract.json $defs.ErrorCode.enum missing %q", CodeCommunityFeedDisabled)
	}

	phase2CDefs := []string{
		"ChallengeAttemptRecordDTO",
		"ArenaSampleCaseDTO",
		"ArenaChallengePublicDTO",
		"ArenaCheckOutcomeDTO",
		"ArenaSampleRunResultDTO",
		"ArenaSubmissionResultDTO",
		"ArenaTierSummaryDTO",
		"ArenaChallengeProgressDTO",
		"ArenaOverviewDTO",
		"ArenaAttemptListResponseDTO",
		"ArenaVerificationReportJSONDTO",
		"RecommendationPatternDTO",
		"RecommendationBundleResponseDTO",
		"RecommendationMatchDTO",
		"RecommendationMatchReportDTO",
	}
	for _, defName := range phase2CDefs {
		rawDef, ok := contractDoc.Defs[defName]
		if !ok {
			t.Fatalf("contract.json missing Phase 2C $defs.%s", defName)
		}
		var obj struct {
			AdditionalProperties *bool `json:"additionalProperties"`
		}
		if err := json.Unmarshal(rawDef, &obj); err != nil {
			t.Fatalf("parse $defs.%s: %v", defName, err)
		}
		if obj.AdditionalProperties == nil || *obj.AdditionalProperties {
			t.Fatalf("contract.json $defs.%s must enforce additionalProperties: false", defName)
		}
	}
}
