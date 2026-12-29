package analyse

import (
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/store"
)

func TestBuiltinSignedRecommendationBundle_VerifiesAndRejectsTamper(t *testing.T) {
	pubKey := BuiltinRecommendationPublicKey()
	bundle := BuiltinSignedRecommendationBundle()

	if len(bundle.Patterns) != 12 {
		t.Fatalf("expected 12 curated patterns, got %d", len(bundle.Patterns))
	}
	if bundle.MinKAnonymity < RecommendationMinKAnonymity {
		t.Fatalf("expected minKAnonymity >= %d, got %d", RecommendationMinKAnonymity, bundle.MinKAnonymity)
	}
	if len(bundle.PayloadSHA256) != 64 {
		t.Fatalf("expected 64-hex payloadSha256, got len=%d", len(bundle.PayloadSHA256))
	}
	if len(bundle.SignatureHex) != 128 {
		t.Fatalf("expected 128-hex signatureHex, got len=%d", len(bundle.SignatureHex))
	}

	seenIDs := make(map[string]bool, len(bundle.Patterns))
	for _, p := range bundle.Patterns {
		if seenIDs[p.PatternID] {
			t.Fatalf("duplicate patternId: %s", p.PatternID)
		}
		seenIDs[p.PatternID] = true
		if p.SampleCount < 35 {
			t.Fatalf("pattern %s sampleCount=%d < 35", p.PatternID, p.SampleCount)
		}
		if p.EvidenceLevel != EvidenceLevelReproduced {
			t.Fatalf("pattern %s evidenceLevel=%q, want %q", p.PatternID, p.EvidenceLevel, EvidenceLevelReproduced)
		}
	}

	// Genuine Ed25519 verification passes.
	if err := VerifyRecommendationBundle(bundle, pubKey); err != nil {
		t.Fatalf("builtin bundle failed verification: %v", err)
	}

	// Wrong public key fails closed.
	otherPub, otherPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	if err := VerifyRecommendationBundle(bundle, otherPub); !errors.Is(err, ErrInvalidBundleSignature) {
		t.Fatalf("expected ErrInvalidBundleSignature for wrong pubKey, got %v", err)
	}

	// 1-byte tamper inside a pattern text fails closed with ErrInvalidBundleSignature.
	tamperedPattern := BuiltinSignedRecommendationBundle()
	b := []byte(tamperedPattern.Patterns[0].Summary)
	b[0] ^= 0x01
	tamperedPattern.Patterns[0].Summary = string(b)
	if err := VerifyRecommendationBundle(tamperedPattern, pubKey); !errors.Is(err, ErrInvalidBundleSignature) {
		t.Fatalf("expected ErrInvalidBundleSignature for 1-byte pattern tamper, got %v", err)
	}

	// 1-byte flip in SignatureHex fails closed with ErrInvalidBundleSignature.
	tamperedSig := BuiltinSignedRecommendationBundle()
	sigChars := []byte(tamperedSig.SignatureHex)
	if sigChars[0] == 'a' {
		sigChars[0] = 'b'
	} else {
		sigChars[0] = 'a'
	}
	tamperedSig.SignatureHex = string(sigChars)
	if err := VerifyRecommendationBundle(tamperedSig, pubKey); !errors.Is(err, ErrInvalidBundleSignature) {
		t.Fatalf("expected ErrInvalidBundleSignature for 1-byte signature tamper, got %v", err)
	}

	// 1-byte flip in PayloadSHA256 fails closed with ErrInvalidBundleSignature.
	tamperedDigest := BuiltinSignedRecommendationBundle()
	digChars := []byte(tamperedDigest.PayloadSHA256)
	if digChars[0] == '0' {
		digChars[0] = '1'
	} else {
		digChars[0] = '0'
	}
	tamperedDigest.PayloadSHA256 = string(digChars)
	if err := VerifyRecommendationBundle(tamperedDigest, pubKey); !errors.Is(err, ErrInvalidBundleSignature) {
		t.Fatalf("expected ErrInvalidBundleSignature for 1-byte payloadSha256 tamper, got %v", err)
	}

	// XSS / scriptable payload rejected even when freshly signed with a valid key.
	xssPayloads := []string{
		"<script>alert(1)</script>",
		"click javascript:alert(1)",
		"<img src=x onerror=alert(1)>",
		"<body onload=steal()>",
		"foo</style><svg>",
	}
	for _, xss := range xssPayloads {
		bad := BuiltinSignedRecommendationBundle()
		bad.Patterns[1].ActionableGuidance = xss
		signedBad, err := SignRecommendationBundle(bad, otherPriv)
		if err != nil {
			t.Fatalf("sign bad bundle: %v", err)
		}
		if err := VerifyRecommendationBundle(signedBad, otherPub); !errors.Is(err, ErrUnsafeRecommendationContent) {
			t.Fatalf("expected ErrUnsafeRecommendationContent for %q, got %v", xss, err)
		}
	}

	// k-anonymity floor violation (< 30) rejected even when validly signed.
	lowK := BuiltinSignedRecommendationBundle()
	lowK.Patterns[0].SampleCount = 29
	signedLowK, err := SignRecommendationBundle(lowK, otherPriv)
	if err != nil {
		t.Fatalf("sign lowK bundle: %v", err)
	}
	if err := VerifyRecommendationBundle(signedLowK, otherPub); !errors.Is(err, ErrInsufficientKAnonymity) {
		t.Fatalf("expected ErrInsufficientKAnonymity for sampleCount=29, got %v", err)
	}

	lowHeaderK := BuiltinSignedRecommendationBundle()
	lowHeaderK.MinKAnonymity = 20
	signedLowHeaderK, err := SignRecommendationBundle(lowHeaderK, otherPriv)
	if err != nil {
		t.Fatalf("sign lowHeaderK bundle: %v", err)
	}
	if err := VerifyRecommendationBundle(signedLowHeaderK, otherPub); !errors.Is(err, ErrInsufficientKAnonymity) {
		t.Fatalf("expected ErrInsufficientKAnonymity for minKAnonymity=20, got %v", err)
	}
}

func TestMatchPromptRecommendations_ZeroEgressLocalSignals(t *testing.T) {
	pubKey := BuiltinRecommendationPublicKey()
	bundle := BuiltinSignedRecommendationBundle()

	// Flawed Korean+English prompt containing multiple structural & token-economy anti-patterns,
	// including a middle-zone buried constraint block for diff.AnalyzePromptBlocks detection.
	flawedPrompt := strings.Join([]string{
		"# Greeting and Request Metadata",
		"Current timestamp: {{timestamp}}",
		"User ID: {{user_id}}",
		"안녕하세요! 당신은 20년 경력의 세계 최고 시니어 아키텍트입니다. 정말 감사합니다. 최선을 다해 도와주세요.",
		"",
		"## Background Context Part 1",
		"This document describes a multi-region microservice deployment topology with queue workers, caches, schedulers, and ingress routing tables across staging and production clusters for quarterly capacity planning.",
		"",
		"## Rules and Security Constraints",
		"절대 PII를 출력하지 마세요. MUST redact all credentials and secrets before responding.",
		"마크다운 쓰지 말고, 설명 붙이지 말고, 코드펜스 넣지 말고, 여담 하지 마세요.",
		"",
		"## Analysis Instructions",
		"다음 문서를 읽고 가능하면 적당히 JSON 형태로 알려줘. Maybe try to keep it clean if possible.",
		"항상 모든 단계를 최대한 길고 장황하게 생각하세요. Always think as long as possible step by step.",
		"",
		"## Extra Notes",
		"Review the remaining deployment logs and summarize operational observations for the engineering leadership team.",
	}, "\n")

	report, err := MatchPromptRecommendations(bundle, pubKey, flawedPrompt, "claude", "review")
	if err != nil {
		t.Fatalf("MatchPromptRecommendations failed: %v", err)
	}
	if !report.ZeroEgressLocalMatch {
		t.Fatalf("expected ZeroEgressLocalMatch=true")
	}
	if !report.SignatureVerified {
		t.Fatalf("expected SignatureVerified=true")
	}
	if report.PromptTokens <= 0 {
		t.Fatalf("expected positive PromptTokens, got %d", report.PromptTokens)
	}
	if report.EstimatedTotalTokensSaved <= 0 || report.EstimatedSavingsPct <= 0 || report.EstimatedSavingsPct > 65.0 {
		t.Fatalf("unexpected token savings: saved=%d pct=%.2f", report.EstimatedTotalTokensSaved, report.EstimatedSavingsPct)
	}

	matchedIDs := make(map[string]RecommendationMatch, len(report.Matches))
	for _, m := range report.Matches {
		matchedIDs[m.Pattern.PatternID] = m
		if len(m.MatchedSignals) == 0 {
			t.Fatalf("match %s missing matchedSignals", m.Pattern.PatternID)
		}
		if m.RelevanceScore <= 0 || m.RelevanceScore > 1 {
			t.Fatalf("match %s out-of-range relevanceScore=%.4f", m.Pattern.PatternID, m.RelevanceScore)
		}
	}

	expectedIDs := []string{
		"pat-hedging-to-imperative",
		"pat-xml-data-boundary",
		"pat-primacy-recency-anchor",
		"pat-concise-preamble-cut",
		"pat-strict-json-contract",
		"pat-fail-closed-refusal",
		"pat-reasoning-effort-route",
		"pat-cache-stable-prefix",
		"pat-negative-to-positive-spec",
	}
	for _, id := range expectedIDs {
		if _, ok := matchedIDs[id]; !ok {
			t.Errorf("expected pattern %q to match flawed prompt; matched=%v", id, keysOfMatches(matchedIDs))
		}
	}

	// Clean, optimized prompt should trigger zero redundant warnings.
	cleanPrompt := strings.Join([]string{
		"<instructions>",
		"Role: Go security reviewer. Scope: SQL injection and auth boundaries ONLY.",
		"Output ONLY valid JSON: {\"status\":\"ok\"|\"error\",\"findings\":[],\"missing\":[]}.",
		"If <document> lacks verifiable evidence, output INSUFFICIENT_EVIDENCE and NEVER guess.",
		"Allowed output: strict JSON object ONLY.",
		"Workflow: 1) Plan 2) Audit 3) Self-verify: compile, invariants, zero secrets.",
		"</instructions>",
		"",
		"<examples>",
		"In: \"SELECT * FROM t WHERE id = ?\" -> Out: {\"status\":\"ok\",\"findings\":[],\"missing\":[]}",
		"</examples>",
		"",
		"<request_input>",
		"<document>{{document}}</document>",
		"Timestamp: {{timestamp}}",
		"</request_input>",
	}, "\n")

	cleanReport, err := MatchPromptRecommendations(bundle, pubKey, cleanPrompt, "claude", "review")
	if err != nil {
		t.Fatalf("clean prompt MatchPromptRecommendations failed: %v", err)
	}
	if !cleanReport.ZeroEgressLocalMatch || !cleanReport.SignatureVerified {
		t.Fatalf("expected verified zero-egress report for clean prompt")
	}
	if len(cleanReport.Matches) != 0 {
		t.Fatalf("expected 0 redundant warnings for clean optimized prompt, got %d: %+v", len(cleanReport.Matches), cleanReport.Matches)
	}

	// SKILL.md frontmatter trigger check: vague skill fails, crisp skill passes.
	vagueSkill := "---\nname: helper\ndescription: helps with stuff\n---\n\n<instructions>\nVerify SQL migrations. If evidence is absent respond INSUFFICIENT_EVIDENCE.\n</instructions>\n"
	skillReport, err := MatchPromptRecommendations(bundle, pubKey, vagueSkill, "claude", "agent_skill")
	if err != nil {
		t.Fatalf("vague skill match failed: %v", err)
	}
	foundSkillPat := false
	for _, m := range skillReport.Matches {
		if m.Pattern.PatternID == "pat-skill-frontmatter-trigger" {
			foundSkillPat = true
		}
	}
	if !foundSkillPat {
		t.Fatalf("expected pat-skill-frontmatter-trigger to match vague SKILL.md")
	}

	cleanSkill := "---\nname: sql-audit\ndescription: Use when auditing SQL migrations for N-04 append-only compliance.\nallowed-tools: [Read, Grep]\n---\n\n<instructions>\nVerify SQL migrations. Self-verify zero UPDATE statements. If evidence is absent respond INSUFFICIENT_EVIDENCE.\n</instructions>\n"
	cleanSkillReport, err := MatchPromptRecommendations(bundle, pubKey, cleanSkill, "claude", "agent_skill")
	if err != nil {
		t.Fatalf("clean skill match failed: %v", err)
	}
	for _, m := range cleanSkillReport.Matches {
		if m.Pattern.PatternID == "pat-skill-frontmatter-trigger" {
			t.Fatalf("did not expect pat-skill-frontmatter-trigger on clean SKILL.md: %+v", m.MatchedSignals)
		}
	}

	// Tampered bundle fails closed inside MatchPromptRecommendations.
	tampered := BuiltinSignedRecommendationBundle()
	tampered.Patterns[0].Title += "!"
	badReport, err := MatchPromptRecommendations(tampered, pubKey, flawedPrompt, "claude", "review")
	if !errors.Is(err, ErrInvalidBundleSignature) {
		t.Fatalf("expected ErrInvalidBundleSignature on tampered bundle, got %v", err)
	}
	if badReport.SignatureVerified {
		t.Fatalf("expected SignatureVerified=false on tampered bundle")
	}
	if !badReport.ZeroEgressLocalMatch {
		t.Fatalf("expected ZeroEgressLocalMatch=true even on verification failure")
	}
}

func TestFetchOptInRecommendationFeed_Row26DefaultOFFAndHardening(t *testing.T) {
	ctx := context.Background()
	audit := &recMockAuditRecorder{}
	gate := egress.NewGate(audit, nil, nil)

	pubKey, privKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate ed25519 key: %v", err)
	}
	validBundle, err := SignRecommendationBundle(BuiltinSignedRecommendationBundle(), privKey)
	if err != nil {
		t.Fatalf("sign feed bundle: %v", err)
	}
	validBytes, err := json.Marshal(validBundle)
	if err != nil {
		t.Fatalf("marshal valid bundle: %v", err)
	}

	var (
		hits          atomic.Int64
		mu            sync.Mutex
		lastQuery     string
		lastAuthHdr   string
		lastCookieHdr string
		lastTLSMin    uint16
		mode          string
	)

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		mu.Lock()
		curMode := mode
		lastQuery = r.URL.RawQuery
		lastAuthHdr = r.Header.Get("Authorization")
		lastCookieHdr = r.Header.Get("Cookie")
		if r.TLS != nil {
			lastTLSMin = r.TLS.Version
		}
		mu.Unlock()

		switch curMode {
		case "redirect":
			http.Redirect(w, r, "https://evil.example/feed.json", http.StatusFound)
		case "oversized":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			chunk := strings.Repeat("a", 64*1024)
			for written := 0; written <= MaxRecommendationFeedBytes+64*1024; written += len(chunk) {
				_, _ = w.Write([]byte(chunk))
			}
		case "unknown_field":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"bundleVersion":"v1","unknownInjectedField":true}`))
		case "tampered":
			tampered := cloneRecommendationBundle(validBundle)
			tampered.Patterns[0].Summary += " tampered"
			b, _ := json.Marshal(tampered)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(b)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(validBytes)
		}
	})

	client := newInMemoryTLS12PipeClient(t, "feed.zoorompt.test", handler)
	feedURL := "https://feed.zoorompt.test/v1/recommendations.json"

	// 1. Row 26 Default OFF -> MUST fail with egress.ErrCommunityFeedDisabled and ZERO network hits.
	_, err = FetchOptInRecommendationFeed(ctx, gate, RecommendationFeedConfig{
		FeedURL:                feedURL,
		OptInEnabled:           false,
		AuthorConfirmedConsent: true,
		PublicKey:              pubKey,
		HTTPClient:             client,
	})
	if !errors.Is(err, egress.ErrCommunityFeedDisabled) {
		t.Fatalf("expected egress.ErrCommunityFeedDisabled when default OFF, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 server hits when Row 26 is OFF, got %d", hits.Load())
	}
	if audit.count() == 0 || !strings.Contains(audit.lastOutcome(), egress.CodeCommunityFeedDisabled) {
		t.Fatalf("expected mandatory audit log containing %s, got %q", egress.CodeCommunityFeedDisabled, audit.lastOutcome())
	}

	// 2. Opt-in ON without explicit author confirmation -> ErrConsentRequired, 0 hits.
	_, err = FetchOptInRecommendationFeed(ctx, gate, RecommendationFeedConfig{
		FeedURL:                feedURL,
		OptInEnabled:           true,
		AuthorConfirmedConsent: false,
		PublicKey:              pubKey,
		HTTPClient:             client,
	})
	if !errors.Is(err, egress.ErrConsentRequired) {
		t.Fatalf("expected egress.ErrConsentRequired without consent, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 server hits without author consent, got %d", hits.Load())
	}

	// 3. Reject non-HTTPS, embedded query params, and non-slug query filters before dialing.
	if _, err := FetchOptInRecommendationFeed(ctx, gate, RecommendationFeedConfig{
		FeedURL:                "http://feed.zoorompt.test/v1/recommendations.json",
		OptInEnabled:           true,
		AuthorConfirmedConsent: true,
		PublicKey:              pubKey,
		HTTPClient:             client,
	}); !errors.Is(err, ErrInvalidFeedURL) {
		t.Fatalf("expected ErrInvalidFeedURL for http:// URL, got %v", err)
	}
	if _, err := FetchOptInRecommendationFeed(ctx, gate, RecommendationFeedConfig{
		FeedURL:                feedURL + "?prompt=leak",
		OptInEnabled:           true,
		AuthorConfirmedConsent: true,
		PublicKey:              pubKey,
		HTTPClient:             client,
	}); !errors.Is(err, ErrInvalidFeedURL) {
		t.Fatalf("expected ErrInvalidFeedURL for raw query params in FeedURL, got %v", err)
	}
	if _, err := FetchOptInRecommendationFeed(ctx, gate, RecommendationFeedConfig{
		FeedURL:                feedURL,
		OptInEnabled:           true,
		AuthorConfirmedConsent: true,
		ModelFamily:            "claude&prompt=secret",
		PublicKey:              pubKey,
		HTTPClient:             client,
	}); !errors.Is(err, ErrInvalidFeedQueryParam) {
		t.Fatalf("expected ErrInvalidFeedQueryParam for invalid slug, got %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 server hits for rejected URLs/params, got %d", hits.Load())
	}

	// 4. HTTP 302 redirect -> ErrFeedRedirectRefused.
	mu.Lock()
	mode = "redirect"
	mu.Unlock()
	if _, err := FetchOptInRecommendationFeed(ctx, gate, RecommendationFeedConfig{
		FeedURL:                feedURL,
		OptInEnabled:           true,
		AuthorConfirmedConsent: true,
		PublicKey:              pubKey,
		HTTPClient:             client,
	}); !errors.Is(err, ErrFeedRedirectRefused) {
		t.Fatalf("expected ErrFeedRedirectRefused on HTTP 302, got %v", err)
	}

	// 5. Oversized response (> 2 MiB) -> ErrFeedResponseTooLarge.
	mu.Lock()
	mode = "oversized"
	mu.Unlock()
	if _, err := FetchOptInRecommendationFeed(ctx, gate, RecommendationFeedConfig{
		FeedURL:                feedURL,
		OptInEnabled:           true,
		AuthorConfirmedConsent: true,
		PublicKey:              pubKey,
		HTTPClient:             client,
	}); !errors.Is(err, ErrFeedResponseTooLarge) {
		t.Fatalf("expected ErrFeedResponseTooLarge for >2 MiB body, got %v", err)
	}

	// 6. Strict DisallowUnknownFields JSON decoding -> ErrFeedDecodeFailed.
	mu.Lock()
	mode = "unknown_field"
	mu.Unlock()
	if _, err := FetchOptInRecommendationFeed(ctx, gate, RecommendationFeedConfig{
		FeedURL:                feedURL,
		OptInEnabled:           true,
		AuthorConfirmedConsent: true,
		PublicKey:              pubKey,
		HTTPClient:             client,
	}); !errors.Is(err, ErrFeedDecodeFailed) {
		t.Fatalf("expected ErrFeedDecodeFailed on unknown JSON field, got %v", err)
	}

	// 7. Tampered signature -> ErrInvalidBundleSignature.
	mu.Lock()
	mode = "tampered"
	mu.Unlock()
	if _, err := FetchOptInRecommendationFeed(ctx, gate, RecommendationFeedConfig{
		FeedURL:                feedURL,
		OptInEnabled:           true,
		AuthorConfirmedConsent: true,
		PublicKey:              pubKey,
		HTTPClient:             client,
	}); !errors.Is(err, ErrInvalidBundleSignature) {
		t.Fatalf("expected ErrInvalidBundleSignature on tampered feed payload, got %v", err)
	}

	// 8. Valid signed feed succeeds over TLS >= 1.2 with ZERO Authorization/Cookie headers
	// and ONLY allow-listed query parameters (modelFamily & taskType).
	mu.Lock()
	mode = "valid"
	mu.Unlock()
	got, err := FetchOptInRecommendationFeed(ctx, gate, RecommendationFeedConfig{
		FeedURL:                feedURL,
		OptInEnabled:           true,
		AuthorConfirmedConsent: true,
		ModelFamily:            "claude",
		TaskType:               "coding",
		PublicKey:              pubKey,
		HTTPClient:             client,
	})
	if err != nil {
		t.Fatalf("expected valid signed feed fetch to succeed, got %v", err)
	}
	if len(got.Patterns) != 12 || got.PayloadSHA256 != validBundle.PayloadSHA256 {
		t.Fatalf("fetched bundle mismatch: patterns=%d", len(got.Patterns))
	}

	mu.Lock()
	q, authHdr, cookieHdr, tlsVer := lastQuery, lastAuthHdr, lastCookieHdr, lastTLSMin
	mu.Unlock()

	if authHdr != "" {
		t.Fatalf("expected ZERO Authorization header, got %q", authHdr)
	}
	if cookieHdr != "" {
		t.Fatalf("expected ZERO Cookie header, got %q", cookieHdr)
	}
	if q != "modelFamily=claude&taskType=coding" {
		t.Fatalf("expected ONLY allowlisted query params modelFamily=claude&taskType=coding, got %q", q)
	}
	if tlsVer < tls.VersionTLS12 {
		t.Fatalf("expected TLS >= 1.2, got 0x%x", tlsVer)
	}
}

func TestAggregateRobustMetric_RT12_SybilOutlierResistance(t *testing.T) {
	// k-anonymity floor: 29 samples must fail closed.
	tooSmall := make([]float64, 29)
	for i := range tooSmall {
		tooSmall[i] = 0.62
	}
	if _, err := AggregateRobustMetric(tooSmall, 0.10); !errors.Is(err, ErrInsufficientKAnonymity) {
		t.Fatalf("expected ErrInsufficientKAnonymity for 29 samples, got %v", err)
	}

	// Non-finite sample fails closed.
	nanSamples := make([]float64, 30)
	nanSamples[5] = math.NaN()
	if _, err := AggregateRobustMetric(nanSamples, 0.10); !errors.Is(err, ErrInvalidMetricSample) {
		t.Fatalf("expected ErrInvalidMetricSample for NaN sample, got %v", err)
	}

	// Deterministic honest baseline centered at ~0.62 (1000 samples spread symmetrically in [0.56, 0.68]).
	honest := make([]float64, 1000)
	for i := range honest {
		offset := (float64(i%25) - 12.0) * 0.005 // [-0.06, +0.06], symmetric mean = 0
		honest[i] = 0.62 + offset
	}
	baseStats, err := AggregateRobustMetric(honest, 0.10)
	if err != nil {
		t.Fatalf("honest baseline AggregateRobustMetric failed: %v", err)
	}
	if !baseStats.KAnonymityMet || baseStats.SampleCount != 1000 {
		t.Fatalf("unexpected baseline stats: %+v", baseStats)
	}
	if math.Abs(baseStats.HuberMean-0.62) > 0.005 {
		t.Fatalf("expected honest HuberMean ~0.62, got %.6f", baseStats.HuberMean)
	}

	// Inject 200 synthetic Sybil 1.0 outliers against the honest baseline (RT-12).
	attacked := append([]float64(nil), honest...)
	for i := 0; i < 200; i++ {
		attacked = append(attacked, 1.0)
	}
	atkStats, err := AggregateRobustMetric(attacked, 0.10)
	if err != nil {
		t.Fatalf("attacked AggregateRobustMetric failed: %v", err)
	}
	if !atkStats.KAnonymityMet || atkStats.SampleCount != 1200 {
		t.Fatalf("unexpected attacked stats: %+v", atkStats)
	}
	if atkStats.OutliersClipped < 200 {
		t.Fatalf("expected all 200 Sybil outliers to be clipped by Huber M-estimator, clipped=%d", atkStats.OutliersClipped)
	}

	rawShift := math.Abs(atkStats.RawMean - baseStats.RawMean)
	huberShift := math.Abs(atkStats.HuberMean - baseStats.HuberMean)
	trimmedShift := math.Abs(atkStats.TrimmedMean - baseStats.TrimmedMean)
	medianShift := math.Abs(atkStats.Median - baseStats.Median)

	if rawShift < 0.05 {
		t.Fatalf("expected raw mean to shift significantly under 200 Sybil 1.0 injections, got rawShift=%.6f", rawShift)
	}
	if huberShift >= rawShift/2.0 || huberShift > 0.025 {
		t.Fatalf("expected Huber robust estimate to bound Sybil shift (huberShift=%.6f, rawShift=%.6f)", huberShift, rawShift)
	}
	if trimmedShift >= rawShift {
		t.Fatalf("expected trimmed mean shift (%.6f) < raw shift (%.6f)", trimmedShift, rawShift)
	}
	if medianShift > 0.02 {
		t.Fatalf("expected median shift <= 0.02, got %.6f", medianShift)
	}
}

// --- Test Helpers (Pure In-Memory TLS 1.2 net.Pipe Server, Zero Ports Bound) ---

type recMockAuditRecorder struct {
	mu      sync.Mutex
	entries []store.AuditEntry
}

func (m *recMockAuditRecorder) AppendAudit(_ context.Context, e store.AuditEntry) (store.AuditEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e.Seq = int64(len(m.entries) + 1)
	e.ID = "audit-test"
	m.entries = append(m.entries, e)
	return e, nil
}

func (m *recMockAuditRecorder) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.entries)
}

func (m *recMockAuditRecorder) lastOutcome() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.entries) == 0 {
		return ""
	}
	return m.entries[len(m.entries)-1].Outcome
}

type pipeAddr string

func (a pipeAddr) Network() string { return "pipe" }
func (a pipeAddr) String() string  { return string(a) }

type inMemPipeListener struct {
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func newInMemPipeListener() *inMemPipeListener {
	return &inMemPipeListener{
		conns:  make(chan net.Conn, 16),
		closed: make(chan struct{}),
	}
}

func (l *inMemPipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *inMemPipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *inMemPipeListener) Addr() net.Addr { return pipeAddr("in-memory-pipe") }

func (l *inMemPipeListener) Dial(ctx context.Context) (net.Conn, error) {
	clientConn, serverConn := net.Pipe()
	select {
	case l.conns <- serverConn:
		return clientConn, nil
	case <-l.closed:
		_ = clientConn.Close()
		_ = serverConn.Close()
		return nil, net.ErrClosed
	case <-ctx.Done():
		_ = clientConn.Close()
		_ = serverConn.Close()
		return nil, ctx.Err()
	}
}

func newInMemoryTLS12PipeClient(t *testing.T, serverName string, handler http.Handler) *http.Client {
	t.Helper()

	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate test ECDSA key: %v", err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: serverName},
		DNSNames:     []string{serverName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatalf("create self-signed cert: %v", err)
	}
	x509Cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatalf("parse test cert: %v", err)
	}
	certPool := x509.NewCertPool()
	certPool.AddCert(x509Cert)

	tlsCert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
		Leaf:        x509Cert,
	}

	pipeLn := newInMemPipeListener()
	tlsLn := tls.NewListener(pipeLn, &tls.Config{
		Certificates: []tls.Certificate{tlsCert},
		MinVersion:   tls.VersionTLS12,
	})
	srv := &http.Server{Handler: handler}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(tlsLn)
	}()

	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return pipeLn.Dial(ctx)
		},
		TLSClientConfig: &tls.Config{
			RootCAs:    certPool,
			ServerName: serverName,
			MinVersion: tls.VersionTLS12,
		},
	}

	t.Cleanup(func() {
		tr.CloseIdleConnections()
		_ = srv.Close()
		_ = pipeLn.Close()
		<-done
	})

	return &http.Client{Transport: tr}
}

func keysOfMatches(m map[string]RecommendationMatch) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
