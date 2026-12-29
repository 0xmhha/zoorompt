package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/0xmhha/zoorompt/internal/analyse"
	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

type recommendationTestEnv struct {
	dataDir string
	store   *store.Store
	gate    *egress.Gate
	server  *Server
	mux     *http.ServeMux
}

func newRecommendationTestEnv(t *testing.T) *recommendationTestEnv {
	t.Helper()
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	gate := egress.NewGate(st, nil, nil)
	fixedNow := time.Date(2026, 12, 29, 9, 30, 0, 0, time.UTC)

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
	mux.HandleFunc("GET /api/recommendations/bundle", srv.handleGetRecommendationBundle)
	mux.HandleFunc("POST /api/recommendations/match", srv.handleMatchRecommendations)
	mux.HandleFunc("POST /api/recommendations/refresh", srv.handleRefreshRecommendationFeed)

	return &recommendationTestEnv{
		dataDir: dataDir,
		store:   st,
		gate:    gate,
		server:  srv,
		mux:     mux,
	}
}

func (e *recommendationTestEnv) doJSON(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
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

func decodeRecStrict(t *testing.T, raw []byte, dst any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		t.Fatalf("strict JSON decode failed: %v\nbody: %s", err, string(raw))
	}
}

func TestRecommendationHandlers_GetBundleVerifiedAndFiltered(t *testing.T) {
	env := newRecommendationTestEnv(t)

	// 1. Default GET returns the verified built-in 12-pattern catalog (k >= 30).
	rec := env.doJSON(t, http.MethodGet, "/api/recommendations/bundle", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/recommendations/bundle status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var resp RecommendationBundleResponseDTO
	decodeRecStrict(t, rec.Body.Bytes(), &resp)

	if !resp.SignatureVerified {
		t.Fatalf("expected signatureVerified=true")
	}
	if resp.MinKAnonymity < analyse.RecommendationMinKAnonymity {
		t.Fatalf("minKAnonymity = %d, want >= %d", resp.MinKAnonymity, analyse.RecommendationMinKAnonymity)
	}
	if resp.Source != "builtin" {
		t.Fatalf("source = %q, want %q", resp.Source, "builtin")
	}
	if resp.PatternCount != 12 || len(resp.Patterns) != 12 {
		t.Fatalf("patternCount=%d len(patterns)=%d, want 12", resp.PatternCount, len(resp.Patterns))
	}
	if len(resp.PayloadSHA256) != 64 {
		t.Fatalf("payloadSha256 len = %d, want 64", len(resp.PayloadSHA256))
	}
	if resp.BundleVersion == "" || resp.Issuer == "" || resp.KeyID == "" {
		t.Fatalf("expected non-empty bundle metadata, got %+v", resp)
	}
	for _, p := range resp.Patterns {
		if p.SampleCount < analyse.RecommendationMinKAnonymity {
			t.Fatalf("pattern %q sampleCount=%d violates k >= %d", p.PatternID, p.SampleCount, analyse.RecommendationMinKAnonymity)
		}
	}

	// 2. ?modelFamily=claude filters accurately and preserves signatureVerified=true.
	rec = env.doJSON(t, http.MethodGet, "/api/recommendations/bundle?modelFamily=claude", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET ?modelFamily=claude status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var claudeResp RecommendationBundleResponseDTO
	decodeRecStrict(t, rec.Body.Bytes(), &claudeResp)
	if !claudeResp.SignatureVerified {
		t.Fatalf("expected signatureVerified=true for filtered response")
	}
	if claudeResp.PatternCount == 0 || claudeResp.PatternCount != len(claudeResp.Patterns) {
		t.Fatalf("unexpected filtered patternCount=%d len=%d", claudeResp.PatternCount, len(claudeResp.Patterns))
	}
	for _, p := range claudeResp.Patterns {
		found := false
		for _, mf := range p.ModelFamilies {
			if mf == "claude" || mf == "all" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("pattern %q should not match modelFamily=claude (families=%v)", p.PatternID, p.ModelFamilies)
		}
	}

	// 3. ?taskType=agent_skill filters accurately and includes pat-skill-frontmatter-trigger.
	rec = env.doJSON(t, http.MethodGet, "/api/recommendations/bundle?taskType=agent_skill", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET ?taskType=agent_skill status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var skillResp RecommendationBundleResponseDTO
	decodeRecStrict(t, rec.Body.Bytes(), &skillResp)
	if skillResp.PatternCount == 0 || skillResp.PatternCount >= 12 {
		t.Fatalf("expected filtered subset for agent_skill, got patternCount=%d", skillResp.PatternCount)
	}
	foundSkillPat := false
	for _, p := range skillResp.Patterns {
		matchedTask := false
		for _, tt := range p.TaskTypes {
			if tt == "agent_skill" {
				matchedTask = true
				break
			}
		}
		if !matchedTask {
			t.Fatalf("pattern %q should not match taskType=agent_skill (taskTypes=%v)", p.PatternID, p.TaskTypes)
		}
		if p.PatternID == "pat-skill-frontmatter-trigger" {
			foundSkillPat = true
		}
	}
	if !foundSkillPat {
		t.Fatalf("expected pat-skill-frontmatter-trigger in agent_skill filter results")
	}

	// 4. Invalid query slugs are rejected with 400 VALIDATION_ERROR.
	for _, badQuery := range []string{
		"/api/recommendations/bundle?modelFamily=invalid-model",
		"/api/recommendations/bundle?modelFamily=claude;drop",
		"/api/recommendations/bundle?taskType=unknown_task",
		"/api/recommendations/bundle?taskType=../etc/passwd",
	} {
		rec = env.doJSON(t, http.MethodGet, badQuery, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("GET %s status = %d, want 400 (body=%s)", badQuery, rec.Code, rec.Body.String())
		}
		errEnv := decodeErrorEnvelope(t, rec.Body.Bytes())
		if errEnv.Error.Code != CodeValidationError {
			t.Fatalf("GET %s code = %q, want %q", badQuery, errEnv.Error.Code, CodeValidationError)
		}
	}

	// 5. Tampered cached bundle fails safe back to the verified built-in catalog.
	cachePath := filepath.Join(env.dataDir, communityRecommendationsFileName)
	tampered := analyse.BuiltinSignedRecommendationBundle()
	tampered.Patterns[0].Title = "Tampered title without valid Ed25519 signature"
	tamperedBytes, err := json.MarshalIndent(tampered, "", "  ")
	if err != nil {
		t.Fatalf("marshal tampered bundle: %v", err)
	}
	if err := osx.WriteFileAtomic0600(cachePath, tamperedBytes); err != nil {
		t.Fatalf("write tampered cache: %v", err)
	}

	rec = env.doJSON(t, http.MethodGet, "/api/recommendations/bundle", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET with tampered cache status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var fallbackResp RecommendationBundleResponseDTO
	decodeRecStrict(t, rec.Body.Bytes(), &fallbackResp)
	if fallbackResp.Source != "builtin" || !fallbackResp.SignatureVerified || fallbackResp.PatternCount != 12 {
		t.Fatalf("expected fail-safe fallback to builtin bundle, got source=%q verified=%v count=%d",
			fallbackResp.Source, fallbackResp.SignatureVerified, fallbackResp.PatternCount)
	}

	// 6. Valid signed cached bundle is served with source="cached_feed".
	validCached := analyse.BuiltinSignedRecommendationBundle()
	validBytes, err := json.MarshalIndent(validCached, "", "  ")
	if err != nil {
		t.Fatalf("marshal valid cached bundle: %v", err)
	}
	if err := osx.WriteFileAtomic0600(cachePath, validBytes); err != nil {
		t.Fatalf("write valid cache: %v", err)
	}
	info, err := os.Stat(cachePath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 cache file, err=%v mode=%v", err, info.Mode().Perm())
	}

	rec = env.doJSON(t, http.MethodGet, "/api/recommendations/bundle", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET with valid cache status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var cachedResp RecommendationBundleResponseDTO
	decodeRecStrict(t, rec.Body.Bytes(), &cachedResp)
	if cachedResp.Source != "cached_feed" || !cachedResp.SignatureVerified || cachedResp.PatternCount != 12 {
		t.Fatalf("expected source=cached_feed verified=true count=12, got source=%q verified=%v count=%d",
			cachedResp.Source, cachedResp.SignatureVerified, cachedResp.PatternCount)
	}
}

func TestRecommendationHandlers_MatchInlineAndLocalOnlyProjectZeroEgress(t *testing.T) {
	env := newRecommendationTestEnv(t)
	ctx := context.Background()

	// 1. Inline hedging + preamble fluff prompt matches locally with zero egress.
	inlinePrompt := `안녕하세요! 당신은 20년 경력의 세계 최고 엔지니어입니다. 감사합니다.
가능하면 적당히 아래 문서 {{document}}를 요약해서 JSON 형태로 답해주시고, 웬만하면 추측은 피해주세요.
Maybe try to keep it concise if possible, and always think step by step.`

	rec := env.doJSON(t, http.MethodPost, "/api/recommendations/match", MatchRecommendationsRequest{
		Prompt:      inlinePrompt,
		ModelFamily: "claude",
		TaskType:    "extraction",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/recommendations/match (inline) status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var inlineReport analyse.RecommendationMatchReport
	decodeRecStrict(t, rec.Body.Bytes(), &inlineReport)

	if !inlineReport.ZeroEgressLocalMatch {
		t.Fatalf("expected zeroEgressLocalMatch=true")
	}
	if !inlineReport.SignatureVerified {
		t.Fatalf("expected signatureVerified=true")
	}
	if inlineReport.PromptTokens <= 0 {
		t.Fatalf("expected promptTokens > 0, got %d", inlineReport.PromptTokens)
	}
	if inlineReport.EstimatedTotalTokensSaved <= 0 {
		t.Fatalf("expected estimatedTotalTokensSaved > 0, got %d", inlineReport.EstimatedTotalTokensSaved)
	}
	if len(inlineReport.Matches) == 0 {
		t.Fatalf("expected at least 1 recommendation match for hedging prompt")
	}
	foundHedging := false
	for _, m := range inlineReport.Matches {
		if m.Pattern.PatternID == "pat-hedging-to-imperative" {
			foundHedging = true
			break
		}
	}
	if !foundHedging {
		t.Fatalf("expected pat-hedging-to-imperative match, got %+v", inlineReport.Matches)
	}

	// 2. Stored local-only project version (default SKILL.md) matches at ZERO network egress.
	localProj, err := env.store.CreateProject(ctx, "strict-local-only-skill", store.ClassLocalOnly)
	if err != nil {
		t.Fatalf("CreateProject(local-only): %v", err)
	}
	localSkillContent := `---
name: internal-audit
description: helps
---

# Internal Security Audit
안녕하세요! 감사합니다.
가능하면 적당히 {{document}} 내용을 검토하고 JSON으로 결과를 정리해 주세요.
Maybe try to avoid markdown, don't add prose, do not include code fences, and never use emojis.
`
	impReport, err := diff.ImportInlineFiles(
		ctx,
		env.store,
		localProj.ID,
		diff.KindSkill,
		map[string][]byte{"SKILL.md": []byte(localSkillContent)},
		"",
		"initial-local-only",
		diff.OriginImport,
		"",
		false,
	)
	if err != nil {
		t.Fatalf("ImportInlineFiles(local-only): %v", err)
	}

	rec = env.doJSON(t, http.MethodPost, "/api/recommendations/match", MatchRecommendationsRequest{
		ProjectID:   localProj.ID,
		VersionID:   impReport.VersionID,
		ModelFamily: "claude",
		TaskType:    "agent_skill",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/recommendations/match (local-only project) status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var localReport analyse.RecommendationMatchReport
	decodeRecStrict(t, rec.Body.Bytes(), &localReport)

	if !localReport.ZeroEgressLocalMatch {
		t.Fatalf("expected zeroEgressLocalMatch=true for local-only project")
	}
	if !localReport.SignatureVerified {
		t.Fatalf("expected signatureVerified=true for local-only project")
	}
	if localReport.EstimatedTotalTokensSaved <= 0 {
		t.Fatalf("expected estimatedTotalTokensSaved > 0 for local-only project, got %d", localReport.EstimatedTotalTokensSaved)
	}
	if len(localReport.Matches) == 0 {
		t.Fatalf("expected matches for local-only SKILL.md")
	}

	// Verify ZERO egress audit events were emitted (strict zero-egress guarantee).
	audits, err := env.store.QueryAudit(ctx, 50)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	for _, a := range audits {
		if strings.HasPrefix(a.Action, "egress.") || strings.Contains(a.Outcome, "deny") {
			t.Fatalf("unexpected egress audit row during 100%% local match: %+v", a)
		}
	}

	// 3. Empty prompt and missing projectId/versionId rejected with 400 VALIDATION_ERROR.
	rec = env.doJSON(t, http.MethodPost, "/api/recommendations/match", MatchRecommendationsRequest{
		Prompt: "   ",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST empty prompt status = %d, want 400", rec.Code)
	}
	if errEnv := decodeErrorEnvelope(t, rec.Body.Bytes()); errEnv.Error.Code != CodeValidationError {
		t.Fatalf("empty prompt code = %q, want %q", errEnv.Error.Code, CodeValidationError)
	}

	// 4. Unknown projectId/versionId returns 404 NOT_FOUND.
	rec = env.doJSON(t, http.MethodPost, "/api/recommendations/match", MatchRecommendationsRequest{
		ProjectID: "missing-proj",
		VersionID: "missing-ver",
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("POST missing project/version status = %d, want 404", rec.Code)
	}
	if errEnv := decodeErrorEnvelope(t, rec.Body.Bytes()); errEnv.Error.Code != CodeNotFound {
		t.Fatalf("missing project/version code = %q, want %q", errEnv.Error.Code, CodeNotFound)
	}
}

func TestRecommendationHandlers_RefreshRow26DefaultOFFAndConsentEnforcement(t *testing.T) {
	env := newRecommendationTestEnv(t)
	ctx := context.Background()

	// 1. Fresh <DataDir> defaults communityFeedEnabled=false -> 403 COMMUNITY_FEED_DISABLED (Row 26).
	rec := env.doJSON(t, http.MethodPost, "/api/recommendations/refresh", RefreshRecommendationsRequest{
		FeedURL:                "https://feed.zoorompt.example/recommendations.json",
		ModelFamily:            "claude",
		TaskType:               "coding",
		AuthorConfirmedConsent: true,
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /api/recommendations/refresh (default OFF) status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}
	errEnv := decodeErrorEnvelope(t, rec.Body.Bytes())
	if errEnv.Error.Code != CodeCommunityFeedDisabled {
		t.Fatalf("default OFF error code = %q, want %q", errEnv.Error.Code, CodeCommunityFeedDisabled)
	}

	// Verify Row 26 denial appended a machine-local audit record (N-01).
	audits, err := env.store.QueryAudit(ctx, 20)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	foundDenyAudit := false
	for _, a := range audits {
		if a.Destination == string(egress.DestCommunityFeed) && strings.Contains(a.Outcome, CodeCommunityFeedDisabled) {
			foundDenyAudit = true
			break
		}
	}
	if !foundDenyAudit {
		t.Fatalf("expected Row 26 %s audit entry, got %+v", CodeCommunityFeedDisabled, audits)
	}

	// 2. Enable communityFeedEnabled=true via PUT /api/privacy/config, then omit authorConfirmedConsent -> 403 CONSENT_REQUIRED.
	tr := true
	cfgRec := env.doJSON(t, http.MethodPut, "/api/privacy/config", UpdatePrivacyConfigRequest{
		CommunityFeedEnabled: &tr,
	})
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("PUT /api/privacy/config status = %d, body = %s", cfgRec.Code, cfgRec.Body.String())
	}

	rec = env.doJSON(t, http.MethodPost, "/api/recommendations/refresh", RefreshRecommendationsRequest{
		FeedURL:                "https://feed.zoorompt.example/recommendations.json",
		AuthorConfirmedConsent: false,
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST /api/recommendations/refresh (no consent) status = %d, want 403 (body=%s)", rec.Code, rec.Body.String())
	}
	errEnv = decodeErrorEnvelope(t, rec.Body.Bytes())
	if errEnv.Error.Code != CodeConsentRequired {
		t.Fatalf("no-consent error code = %q, want %q", errEnv.Error.Code, CodeConsentRequired)
	}

	// 3. With opt-in enabled + consent confirmed, insecure http:// URL is rejected with 400 VALIDATION_ERROR.
	rec = env.doJSON(t, http.MethodPost, "/api/recommendations/refresh", RefreshRecommendationsRequest{
		FeedURL:                "http://insecure.zoorompt.example/recommendations.json",
		AuthorConfirmedConsent: true,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/recommendations/refresh (http://) status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
	errEnv = decodeErrorEnvelope(t, rec.Body.Bytes())
	if errEnv.Error.Code != CodeValidationError {
		t.Fatalf("http:// URL error code = %q, want %q", errEnv.Error.Code, CodeValidationError)
	}

	// 4. Invalid query slug in refresh request is rejected with 400 VALIDATION_ERROR.
	rec = env.doJSON(t, http.MethodPost, "/api/recommendations/refresh", RefreshRecommendationsRequest{
		FeedURL:                "https://feed.zoorompt.example/recommendations.json",
		ModelFamily:            "BAD;SLUG",
		AuthorConfirmedConsent: true,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("POST /api/recommendations/refresh (invalid slug) status = %d, want 400 (body=%s)", rec.Code, rec.Body.String())
	}
	errEnv = decodeErrorEnvelope(t, rec.Body.Bytes())
	if errEnv.Error.Code != CodeValidationError {
		t.Fatalf("invalid slug error code = %q, want %q", errEnv.Error.Code, CodeValidationError)
	}

	// 5. Verify RT-12 integrity/safety sentinel errors map cleanly to 422 VALIDATION_ERROR.
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"invalid signature", analyse.ErrInvalidBundleSignature},
		{"unsafe content", analyse.ErrUnsafeRecommendationContent},
		{"k-anonymity", analyse.ErrInsufficientKAnonymity},
		{"redirect refused", analyse.ErrFeedRedirectRefused},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/recommendations/refresh", nil)
		mapRecommendationRefreshError(w, req, tc.err)
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%s: status = %d, want 422", tc.name, w.Code)
		}
		mappedEnv := decodeErrorEnvelope(t, w.Body.Bytes())
		if mappedEnv.Error.Code != CodeValidationError {
			t.Fatalf("%s: code = %q, want %q", tc.name, mappedEnv.Error.Code, CodeValidationError)
		}
	}
}
