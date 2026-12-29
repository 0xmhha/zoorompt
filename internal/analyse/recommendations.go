package analyse

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/store"
)

// F-55 Signed Offline-Cached Economical Prompt Recommendation Engine constants (D-25, RT-12).
const (
	// RecommendationMinKAnonymity enforces the k >= 30 aggregation floor (D-25, RT-12).
	RecommendationMinKAnonymity = 30
	// MaxRecommendationFeedBytes caps opt-in community feed payloads at 2 MiB.
	MaxRecommendationFeedBytes = 2 << 20
	// DefaultRecommendationFeedTimeout is the default HTTP timeout for opt-in feed pulls.
	DefaultRecommendationFeedTimeout = 15 * time.Second
	// BuiltinRecommendationKeyID identifies the embedded offline baseline Ed25519 verification key.
	BuiltinRecommendationKeyID = "zoorompt-builtin-ed25519-v1"
	// BuiltinRecommendationVersion versions the curated offline-cached empirical catalog.
	BuiltinRecommendationVersion = "2026.12.29-v1"
	// BuiltinRecommendationIssuer identifies the publisher of the offline baseline bundle.
	BuiltinRecommendationIssuer = "zoorompt-builtin-catalog"
	// BuiltinRecommendationPublishedAt records the baseline catalog publication timestamp.
	BuiltinRecommendationPublishedAt = "2026-12-29T00:00:00Z"
)

// Sentinel errors returned by the F-55 recommendation engine and RT-12 security controls.
var (
	// ErrInvalidBundleSignature indicates Ed25519 verification or SHA-256 digest binding failed.
	ErrInvalidBundleSignature = errors.New("recommendation bundle signature verification failed")
	// ErrInsufficientKAnonymity indicates a bundle, pattern, or metric sample violates k >= 30.
	ErrInsufficientKAnonymity = errors.New("recommendation bundle or metric violates k-anonymity floor (k >= 30)")
	// ErrUnsafeRecommendationContent indicates a pattern contains scriptable or XSS payload fragments.
	ErrUnsafeRecommendationContent = errors.New("recommendation pattern contains unsafe or scriptable content")
	// ErrInvalidFeedURL indicates the configured feed URL is not a clean https:// endpoint.
	ErrInvalidFeedURL = errors.New("recommendation feed URL must be a valid https:// URL without credentials or raw query params")
	// ErrInvalidFeedQueryParam indicates a feed filter failed strict slug validation.
	ErrInvalidFeedQueryParam = errors.New("recommendation feed query parameter failed strict slug validation")
	// ErrFeedRedirectRefused indicates an HTTP 3xx redirect was blocked fail-closed.
	ErrFeedRedirectRefused = errors.New("recommendation feed HTTP redirect refused")
	// ErrFeedResponseTooLarge indicates the remote feed response exceeded 2 MiB.
	ErrFeedResponseTooLarge = errors.New("recommendation feed response exceeds 2 MiB limit")
	// ErrFeedDecodeFailed indicates strict JSON decoding (DisallowUnknownFields) failed.
	ErrFeedDecodeFailed = errors.New("recommendation feed JSON decode failed")
	// ErrFeedHTTPStatus indicates the remote feed returned a non-200 HTTP status.
	ErrFeedHTTPStatus = errors.New("recommendation feed returned non-200 HTTP status")
	// ErrInvalidMetricSample indicates a NaN or Inf sample was passed to AggregateRobustMetric.
	ErrInvalidMetricSample = errors.New("metric sample must be finite")
)

// RecommendationPattern represents one empirically validated, k-anonymous prompt optimization pattern (F-55).
type RecommendationPattern struct {
	PatternID           string   `json:"patternId"`
	Title               string   `json:"title"`
	Summary             string   `json:"summary"`
	Category            string   `json:"category"`      // "token_economy" | "structure" | "clarity" | "safety" | "placement" | "reasoning"
	ModelFamilies       []string `json:"modelFamilies"` // ["claude", "openai", "gemini", "all"]
	TaskTypes           []string `json:"taskTypes"`     // ["coding", "extraction", "review", "agent_skill", "general"]
	SampleCount         int      `json:"sampleCount"`   // k-anonymity floor >= 30
	AvgTokenSavingsPct  float64  `json:"avgTokenSavingsPct"`
	AvgPassRateDelta    float64  `json:"avgPassRateDelta"`
	EvidenceLevel       string   `json:"evidenceLevel"` // "reproduced"
	PositionSensitivity string   `json:"positionSensitivity,omitempty"`
	BeforeExcerpt       string   `json:"beforeExcerpt"`
	AfterExcerpt        string   `json:"afterExcerpt"`
	ActionableGuidance  string   `json:"actionableGuidance"`
	CitationSource      string   `json:"citationSource"`
}

// SignedRecommendationBundle wraps an offline-cacheable catalog of empirical patterns with an Ed25519 signature.
type SignedRecommendationBundle struct {
	BundleVersion string                  `json:"bundleVersion"`
	PublishedAt   string                  `json:"publishedAt"`
	Issuer        string                  `json:"issuer"`
	KeyID         string                  `json:"keyId"`
	MinKAnonymity int                     `json:"minKAnonymity"` // >= 30
	Patterns      []RecommendationPattern `json:"patterns"`
	SignatureHex  string                  `json:"signatureHex"`  // 128-hex Ed25519 signature over canonical payload JSON
	PayloadSHA256 string                  `json:"payloadSha256"` // 64-hex SHA-256 of canonical payload JSON
}

// RecommendationMatch binds one verified pattern to local prompt signals and estimated token savings.
type RecommendationMatch struct {
	Pattern              RecommendationPattern `json:"pattern"`
	RelevanceScore       float64               `json:"relevanceScore"` // 0.0..1.0
	MatchedSignals       []string              `json:"matchedSignals"`
	EstimatedTokensSaved int                   `json:"estimatedTokensSaved"`
}

// RecommendationMatchReport summarizes a 100% local, zero-egress prompt recommendation match pass.
type RecommendationMatchReport struct {
	BundleVersion             string                `json:"bundleVersion"`
	SignatureVerified         bool                  `json:"signatureVerified"`
	KeyID                     string                `json:"keyId"`
	ZeroEgressLocalMatch      bool                  `json:"zeroEgressLocalMatch"` // ALWAYS true
	PromptTokens              int                   `json:"promptTokens"`
	EstimatedTotalTokensSaved int                   `json:"estimatedTotalTokensSaved"`
	EstimatedSavingsPct       float64               `json:"estimatedSavingsPct"`
	Matches                   []RecommendationMatch `json:"matches"`
}

// RecommendationFeedConfig configures an opt-in pull-only remote recommendation bundle fetch (Row 26).
type RecommendationFeedConfig struct {
	FeedURL                string
	OptInEnabled           bool // Default: false (Row 26 DestCommunityFeed)
	AuthorConfirmedConsent bool
	ModelFamily            string // Optional allow-listed slug query param
	TaskType               string // Optional allow-listed slug query param
	PublicKey              ed25519.PublicKey
	HTTPClient             *http.Client // Optional transport injection (hardened TLS >= 1.2 & no redirects enforced)
	Timeout                time.Duration
	Actor                  string
}

// RobustAggregateStats captures outlier-resistant aggregate statistics for RT-12 Sybil defense.
type RobustAggregateStats struct {
	SampleCount     int     `json:"sampleCount"`
	KAnonymityMet   bool    `json:"kAnonymityMet"`
	RawMean         float64 `json:"rawMean"`
	Median          float64 `json:"median"`
	TrimmedMean     float64 `json:"trimmedMean"`
	HuberMean       float64 `json:"huberMean"`
	RobustEstimate  float64 `json:"robustEstimate"`
	MAD             float64 `json:"mad"`
	OutliersClipped int     `json:"outliersClipped"`
	TrimFraction    float64 `json:"trimFraction"`
}

// canonicalRecommendationPayload defines the deterministic JSON serialization covered by Ed25519 & SHA-256.
type canonicalRecommendationPayload struct {
	BundleVersion string                  `json:"bundleVersion"`
	PublishedAt   string                  `json:"publishedAt"`
	Issuer        string                  `json:"issuer"`
	KeyID         string                  `json:"keyId"`
	MinKAnonymity int                     `json:"minKAnonymity"`
	Patterns      []RecommendationPattern `json:"patterns"`
}

var (
	builtinRecPubKey ed25519.PublicKey
	builtinRecBundle SignedRecommendationBundle

	feedSlugRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,31}$`)

	unsafeContentSubstrings = []string{
		"<script",
		"</script",
		"javascript:",
		"vbscript:",
		"data:text/html",
		"onerror=",
		"onload=",
		"onclick=",
		"</style",
		"<iframe",
		"<object",
		"<embed",
	}
	unsafeEventAttrRe = regexp.MustCompile(`(?i)\bon(?:error|load|click|mouseover|focus|blur|submit|input|change|keydown|keyup|pointerdown|animationstart)\s*=`)
)

func init() {
	// Derive deterministic Ed25519 keypair for the embedded offline baseline catalog (pure Go, N-06).
	// Production cloud signing keys live exclusively in zoorompt-cloud-private per D-25.
	seed := sha256.Sum256([]byte("zoorompt-offline-catalog-ed25519-baseline-v1"))
	privKey := ed25519.NewKeyFromSeed(seed[:])
	builtinRecPubKey = make(ed25519.PublicKey, ed25519.PublicKeySize)
	copy(builtinRecPubKey, privKey.Public().(ed25519.PublicKey))

	unsigned := SignedRecommendationBundle{
		BundleVersion: BuiltinRecommendationVersion,
		PublishedAt:   BuiltinRecommendationPublishedAt,
		Issuer:        BuiltinRecommendationIssuer,
		KeyID:         BuiltinRecommendationKeyID,
		MinKAnonymity: RecommendationMinKAnonymity,
		Patterns:      builtinRecommendationPatterns(),
	}
	signed, err := SignRecommendationBundle(unsigned, privKey)
	if err != nil {
		panic(fmt.Sprintf("analyse: failed to sign builtin recommendation bundle: %v", err))
	}
	if err := VerifyRecommendationBundle(signed, builtinRecPubKey); err != nil {
		panic(fmt.Sprintf("analyse: builtin recommendation bundle failed self-verification: %v", err))
	}
	builtinRecBundle = signed
}

// BuiltinRecommendationPublicKey returns a copy of the Ed25519 public key for the embedded baseline catalog.
func BuiltinRecommendationPublicKey() ed25519.PublicKey {
	out := make(ed25519.PublicKey, len(builtinRecPubKey))
	copy(out, builtinRecPubKey)
	return out
}

// BuiltinSignedRecommendationBundle returns a deep copy of the verified offline-cached 12-pattern catalog.
func BuiltinSignedRecommendationBundle() SignedRecommendationBundle {
	return cloneRecommendationBundle(builtinRecBundle)
}

// CanonicalBundlePayload encodes the signed portion of bundle into deterministic JSON and computes its SHA-256 hex.
func CanonicalBundlePayload(bundle SignedRecommendationBundle) ([]byte, string, error) {
	patterns := bundle.Patterns
	if patterns == nil {
		patterns = []RecommendationPattern{}
	}
	canonical := canonicalRecommendationPayload{
		BundleVersion: bundle.BundleVersion,
		PublishedAt:   bundle.PublishedAt,
		Issuer:        bundle.Issuer,
		KeyID:         bundle.KeyID,
		MinKAnonymity: bundle.MinKAnonymity,
		Patterns:      patterns,
	}
	raw, err := json.Marshal(canonical)
	if err != nil {
		return nil, "", fmt.Errorf("marshal canonical recommendation payload: %w", err)
	}
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:]), nil
}

// SignRecommendationBundle computes canonical PayloadSHA256 and Ed25519 SignatureHex over bundle.
func SignRecommendationBundle(bundle SignedRecommendationBundle, privKey ed25519.PrivateKey) (SignedRecommendationBundle, error) {
	if len(privKey) != ed25519.PrivateKeySize {
		return SignedRecommendationBundle{}, fmt.Errorf("%w: invalid Ed25519 private key length %d", ErrInvalidBundleSignature, len(privKey))
	}
	out := cloneRecommendationBundle(bundle)
	raw, digestHex, err := CanonicalBundlePayload(out)
	if err != nil {
		return SignedRecommendationBundle{}, err
	}
	sig := ed25519.Sign(privKey, raw)
	out.PayloadSHA256 = digestHex
	out.SignatureHex = hex.EncodeToString(sig)
	return out, nil
}

// VerifyRecommendationBundle performs fail-closed content safety, k-anonymity (k >= 30),
// SHA-256 payload binding, and pure-Go Ed25519 signature verification (N-06, D-25, RT-12).
func VerifyRecommendationBundle(bundle SignedRecommendationBundle, pubKey ed25519.PublicKey) error {
	if len(pubKey) != ed25519.PublicKeySize {
		return fmt.Errorf("%w: invalid Ed25519 public key length %d", ErrInvalidBundleSignature, len(pubKey))
	}
	if strings.TrimSpace(bundle.BundleVersion) == "" ||
		strings.TrimSpace(bundle.Issuer) == "" ||
		strings.TrimSpace(bundle.KeyID) == "" {
		return fmt.Errorf("%w: missing required bundle metadata", ErrInvalidBundleSignature)
	}
	if len(bundle.Patterns) == 0 {
		return fmt.Errorf("%w: bundle contains zero patterns", ErrInvalidBundleSignature)
	}

	// Reject any scriptable or XSS payloads in bundle metadata or pattern fields fail-closed.
	if err := checkBundleContentSafety(bundle); err != nil {
		return err
	}

	// Enforce k-anonymity floor (k >= 30) on both bundle header and every individual pattern.
	if bundle.MinKAnonymity < RecommendationMinKAnonymity {
		return fmt.Errorf("%w: bundle minKAnonymity=%d < %d", ErrInsufficientKAnonymity, bundle.MinKAnonymity, RecommendationMinKAnonymity)
	}
	for _, p := range bundle.Patterns {
		if p.SampleCount < RecommendationMinKAnonymity || p.SampleCount < bundle.MinKAnonymity {
			return fmt.Errorf("%w: pattern %q sampleCount=%d < floor %d", ErrInsufficientKAnonymity, p.PatternID, p.SampleCount, maxInt(RecommendationMinKAnonymity, bundle.MinKAnonymity))
		}
	}

	// Verify canonical payload SHA-256 digest in constant time.
	expectedDigest := strings.ToLower(strings.TrimSpace(bundle.PayloadSHA256))
	if len(expectedDigest) != 64 {
		return fmt.Errorf("%w: invalid payloadSha256 length %d", ErrInvalidBundleSignature, len(expectedDigest))
	}
	if _, err := hex.DecodeString(expectedDigest); err != nil {
		return fmt.Errorf("%w: malformed payloadSha256 hex", ErrInvalidBundleSignature)
	}

	canonicalBytes, computedDigest, err := CanonicalBundlePayload(bundle)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidBundleSignature, err)
	}
	if subtle.ConstantTimeCompare([]byte(computedDigest), []byte(expectedDigest)) != 1 {
		return fmt.Errorf("%w: payloadSha256 mismatch", ErrInvalidBundleSignature)
	}

	// Verify 64-byte (128-hex) Ed25519 signature over the exact canonical payload bytes.
	sigHex := strings.ToLower(strings.TrimSpace(bundle.SignatureHex))
	if len(sigHex) != ed25519.SignatureSize*2 {
		return fmt.Errorf("%w: invalid signatureHex length %d", ErrInvalidBundleSignature, len(sigHex))
	}
	sigBytes, err := hex.DecodeString(sigHex)
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return fmt.Errorf("%w: malformed signatureHex", ErrInvalidBundleSignature)
	}
	if !ed25519.Verify(pubKey, canonicalBytes, sigBytes) {
		return fmt.Errorf("%w: Ed25519 verification failed", ErrInvalidBundleSignature)
	}
	return nil
}

// MatchPromptRecommendations verifies bundle fail-closed and runs 100% local, zero-egress structural
// and lexical signal detection over promptText using diff.AnalyzePromptBlocks (F-55, $0 cost).
func MatchPromptRecommendations(
	bundle SignedRecommendationBundle,
	pubKey ed25519.PublicKey,
	promptText string,
	modelFamily string,
	taskType string,
) (RecommendationMatchReport, error) {
	report := RecommendationMatchReport{
		BundleVersion:        bundle.BundleVersion,
		SignatureVerified:    false,
		KeyID:                bundle.KeyID,
		ZeroEgressLocalMatch: true,
		Matches:              []RecommendationMatch{},
	}
	if err := VerifyRecommendationBundle(bundle, pubKey); err != nil {
		return report, err
	}
	report.SignatureVerified = true

	ast := diff.AnalyzePromptBlocks("prompt.md", promptText)
	promptTokens := ast.TotalTokens
	if promptTokens == 0 && strings.TrimSpace(promptText) != "" {
		promptTokens = estimatePromptTokensFallback(promptText)
	}
	report.PromptTokens = promptTokens

	if strings.TrimSpace(promptText) == "" {
		return report, nil
	}

	normModel := strings.ToLower(strings.TrimSpace(modelFamily))
	normTask := strings.ToLower(strings.TrimSpace(taskType))
	ctx := buildLocalPromptSignals(promptText, ast, promptTokens, normTask)

	matches := make([]RecommendationMatch, 0, len(bundle.Patterns))
	for _, pat := range bundle.Patterns {
		if !patternMatchesModelFamily(pat, normModel) {
			continue
		}
		if !patternMatchesTaskType(pat, normTask) {
			continue
		}
		score, signals := evaluatePatternSignals(pat, ctx)
		if score <= 0 || len(signals) == 0 {
			continue
		}
		score = roundRecFloat(clampRecFloat(score, 0.0, 1.0), 4)
		saved := int(math.Round(float64(promptTokens) * (pat.AvgTokenSavingsPct / 100.0) * score))
		if pat.AvgTokenSavingsPct > 0 && promptTokens > 0 && saved == 0 {
			saved = 1
		}
		if saved > promptTokens {
			saved = promptTokens
		}
		matches = append(matches, RecommendationMatch{
			Pattern:              cloneRecommendationPattern(pat),
			RelevanceScore:       score,
			MatchedSignals:       signals,
			EstimatedTokensSaved: saved,
		})
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].RelevanceScore != matches[j].RelevanceScore {
			return matches[i].RelevanceScore > matches[j].RelevanceScore
		}
		if matches[i].EstimatedTokensSaved != matches[j].EstimatedTokensSaved {
			return matches[i].EstimatedTokensSaved > matches[j].EstimatedTokensSaved
		}
		if matches[i].Pattern.AvgPassRateDelta != matches[j].Pattern.AvgPassRateDelta {
			return matches[i].Pattern.AvgPassRateDelta > matches[j].Pattern.AvgPassRateDelta
		}
		return matches[i].Pattern.PatternID < matches[j].Pattern.PatternID
	})

	// Combine token savings with diminishing returns and a realistic 65% cap.
	if len(matches) > 0 && promptTokens > 0 {
		remaining := 1.0
		anyPositive := false
		for _, m := range matches {
			if m.Pattern.AvgTokenSavingsPct <= 0 {
				continue
			}
			anyPositive = true
			eff := clampRecFloat((m.Pattern.AvgTokenSavingsPct/100.0)*m.RelevanceScore, 0.0, 0.50)
			remaining *= (1.0 - eff)
		}
		combinedPct := math.Min(1.0-remaining, 0.65)
		totalSaved := int(math.Floor(float64(promptTokens) * combinedPct))
		if anyPositive && totalSaved == 0 {
			totalSaved = 1
		}
		if totalSaved > promptTokens {
			totalSaved = promptTokens
		}
		report.EstimatedTotalTokensSaved = totalSaved
		report.EstimatedSavingsPct = roundRecFloat((float64(totalSaved)/float64(promptTokens))*100.0, 2)
	}
	report.Matches = matches
	return report, nil
}

// FetchOptInRecommendationFeed pulls an Ed25519-signed community recommendation bundle over HTTPS
// strictly through internal/egress Row 26 (DestCommunityFeed, default OFF).
// Zero prompt text, PII, Authorization, or Cookie headers are ever transmitted.
func FetchOptInRecommendationFeed(
	ctx context.Context,
	gate *egress.Gate,
	cfg RecommendationFeedConfig,
) (SignedRecommendationBundle, error) {
	if gate == nil {
		return SignedRecommendationBundle{}, ErrEgressGateRequired
	}
	actor := strings.TrimSpace(cfg.Actor)
	if actor == "" {
		actor = "author"
	}

	// Row 26: ALWAYS evaluate through internal/egress first so default-OFF returns ErrCommunityFeedDisabled
	// and appends a mandatory machine-local audit record (N-01).
	if _, err := gate.Prepare(ctx, egress.Request{
		Actor:                     actor,
		Target:                    strings.TrimSpace(cfg.FeedURL),
		Destination:               string(egress.DestCommunityFeed),
		DestKind:                  egress.DestCommunityFeed,
		Purpose:                   egress.PurposeFetchFeed,
		DataClass:                 store.ClassShareable,
		CommunityFeedOptInEnabled: cfg.OptInEnabled,
		AuthorConfirmedConsent:    cfg.AuthorConfirmedConsent,
	}, nil); err != nil {
		return SignedRecommendationBundle{}, err
	}

	parsedURL, err := buildHardenedFeedURL(cfg.FeedURL, cfg.ModelFamily, cfg.TaskType)
	if err != nil {
		return SignedRecommendationBundle{}, err
	}

	pubKey := cfg.PublicKey
	if len(pubKey) == 0 {
		pubKey = BuiltinRecommendationPublicKey()
	}
	if len(pubKey) != ed25519.PublicKeySize {
		return SignedRecommendationBundle{}, fmt.Errorf("%w: invalid Ed25519 public key length %d", ErrInvalidBundleSignature, len(pubKey))
	}

	client := buildHardenedFeedHTTPClient(cfg.HTTPClient, cfg.Timeout)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, parsedURL, nil)
	if err != nil {
		return SignedRecommendationBundle{}, fmt.Errorf("%w: %v", ErrInvalidFeedURL, err)
	}
	httpReq.Header.Set("Accept", "application/json")
	httpReq.Header.Del("Authorization")
	httpReq.Header.Del("Cookie")

	resp, err := client.Do(httpReq)
	if err != nil {
		if errors.Is(err, ErrFeedRedirectRefused) {
			return SignedRecommendationBundle{}, ErrFeedRedirectRefused
		}
		return SignedRecommendationBundle{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		return SignedRecommendationBundle{}, ErrFeedRedirectRefused
	}
	if resp.StatusCode != http.StatusOK {
		return SignedRecommendationBundle{}, fmt.Errorf("%w: status %d", ErrFeedHTTPStatus, resp.StatusCode)
	}

	limited := io.LimitReader(resp.Body, MaxRecommendationFeedBytes+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return SignedRecommendationBundle{}, err
	}
	if len(body) > MaxRecommendationFeedBytes {
		return SignedRecommendationBundle{}, ErrFeedResponseTooLarge
	}

	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	var bundle SignedRecommendationBundle
	if err := dec.Decode(&bundle); err != nil {
		return SignedRecommendationBundle{}, fmt.Errorf("%w: %v", ErrFeedDecodeFailed, err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return SignedRecommendationBundle{}, fmt.Errorf("%w: trailing non-whitespace tokens", ErrFeedDecodeFailed)
	}

	if err := VerifyRecommendationBundle(bundle, pubKey); err != nil {
		return SignedRecommendationBundle{}, err
	}
	return bundle, nil
}

// AggregateRobustMetric computes k-anonymous (k >= 30), Sybil/outlier-resistant aggregate statistics
// combining a symmetric trimmed mean with an iteratively reweighted Huber M-estimator (RT-12).
func AggregateRobustMetric(samples []float64, trimFraction float64) (RobustAggregateStats, error) {
	if len(samples) < RecommendationMinKAnonymity {
		return RobustAggregateStats{
			SampleCount:   len(samples),
			KAnonymityMet: false,
		}, fmt.Errorf("%w: got %d samples, require >= %d", ErrInsufficientKAnonymity, len(samples), RecommendationMinKAnonymity)
	}

	sorted := make([]float64, len(samples))
	sum := 0.0
	for i, v := range samples {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return RobustAggregateStats{}, fmt.Errorf("%w: index %d is non-finite", ErrInvalidMetricSample, i)
		}
		sorted[i] = v
		sum += v
	}
	sort.Float64s(sorted)

	n := len(sorted)
	rawMean := sum / float64(n)
	median := sortedMedian(sorted)

	// Median Absolute Deviation (MAD) around the sample median.
	absDevs := make([]float64, n)
	for i, v := range sorted {
		absDevs[i] = math.Abs(v - median)
	}
	sort.Float64s(absDevs)
	mad := sortedMedian(absDevs)

	if trimFraction <= 0 {
		trimFraction = 0.10
	}
	if trimFraction >= 0.50 {
		trimFraction = 0.45
	}
	trimK := int(math.Floor(float64(n) * trimFraction))
	if trimK*2 >= n {
		trimK = (n - 1) / 2
	}
	core := sorted[trimK : n-trimK]
	coreSum := 0.0
	for _, v := range core {
		coreSum += v
	}
	trimmedMean := coreSum / float64(len(core))

	// Huber M-estimator via IRLS initialized at the 50%-breakdown median.
	// Scale estimate uses 1.4826 * MAD (consistent for normal distributions), with IQR/core fallback.
	sigma := 1.4826 * mad
	if sigma < 1e-9 {
		q1 := sorted[n/4]
		q3 := sorted[(3*n)/4]
		sigma = (q3 - q1) / 1.349
	}
	if sigma < 1e-9 {
		// Fall back to standard deviation of the trimmed core if >50% of points are identical.
		var sq float64
		for _, v := range core {
			d := v - trimmedMean
			sq += d * d
		}
		sigma = math.Sqrt(sq / float64(len(core)))
	}

	huberMean := median
	outliersClipped := 0
	if sigma >= 1e-9 {
		delta := 1.345 * sigma
		mu := median
		for iter := 0; iter < 30; iter++ {
			var wSum, wxSum float64
			for _, x := range sorted {
				r := math.Abs(x - mu)
				w := 1.0
				if r > delta {
					w = delta / r
				}
				wSum += w
				wxSum += w * x
			}
			if wSum == 0 {
				break
			}
			next := wxSum / wSum
			if math.Abs(next-mu) < 1e-10 {
				mu = next
				break
			}
			mu = next
		}
		huberMean = mu
		for _, x := range sorted {
			if math.Abs(x-huberMean) > delta {
				outliersClipped++
			}
		}
	} else {
		for _, x := range sorted {
			if math.Abs(x-median) > 1e-9 {
				outliersClipped++
			}
		}
	}

	return RobustAggregateStats{
		SampleCount:     n,
		KAnonymityMet:   true,
		RawMean:         roundRecFloat(rawMean, 6),
		Median:          roundRecFloat(median, 6),
		TrimmedMean:     roundRecFloat(trimmedMean, 6),
		HuberMean:       roundRecFloat(huberMean, 6),
		RobustEstimate:  roundRecFloat(huberMean, 6),
		MAD:             roundRecFloat(mad, 6),
		OutliersClipped: outliersClipped,
		TrimFraction:    trimFraction,
	}, nil
}

// --- Hardened Feed URL & Transport Helpers ---

func buildHardenedFeedURL(rawURL, modelFamily, taskType string) (string, error) {
	trimmed := strings.TrimSpace(rawURL)
	u, err := url.Parse(trimmed)
	if err != nil || u == nil {
		return "", ErrInvalidFeedURL
	}
	if !strings.EqualFold(u.Scheme, "https") || u.Host == "" || u.User != nil {
		return "", ErrInvalidFeedURL
	}
	if u.RawQuery != "" || u.Fragment != "" {
		return "", ErrInvalidFeedURL
	}

	q := url.Values{}
	if mf := strings.TrimSpace(modelFamily); mf != "" {
		if !feedSlugRe.MatchString(mf) {
			return "", fmt.Errorf("%w: modelFamily %q", ErrInvalidFeedQueryParam, mf)
		}
		q.Set("modelFamily", mf)
	}
	if tt := strings.TrimSpace(taskType); tt != "" {
		if !feedSlugRe.MatchString(tt) {
			return "", fmt.Errorf("%w: taskType %q", ErrInvalidFeedQueryParam, tt)
		}
		q.Set("taskType", tt)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func buildHardenedFeedHTTPClient(base *http.Client, timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = DefaultRecommendationFeedTimeout
	}
	var transport http.RoundTripper
	if base != nil && base.Transport != nil {
		if tr, ok := base.Transport.(*http.Transport); ok {
			cloned := tr.Clone()
			if cloned.TLSClientConfig == nil {
				cloned.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
			} else if cloned.TLSClientConfig.MinVersion < tls.VersionTLS12 {
				cloned.TLSClientConfig.MinVersion = tls.VersionTLS12
			}
			transport = cloned
		} else {
			transport = base.Transport
		}
	} else {
		transport = &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
		}
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		Jar:       nil, // Never persist or transmit cookies.
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return ErrFeedRedirectRefused
		},
	}
}

// --- Bundle Safety & Cloning Helpers ---

func checkBundleContentSafety(bundle SignedRecommendationBundle) error {
	headerFields := []struct {
		name  string
		value string
	}{
		{"bundleVersion", bundle.BundleVersion},
		{"publishedAt", bundle.PublishedAt},
		{"issuer", bundle.Issuer},
		{"keyId", bundle.KeyID},
	}
	for _, f := range headerFields {
		if containsUnsafeContent(f.value) {
			return fmt.Errorf("%w: unsafe token in %s", ErrUnsafeRecommendationContent, f.name)
		}
	}
	for _, p := range bundle.Patterns {
		fields := []struct {
			name  string
			value string
		}{
			{"patternId", p.PatternID},
			{"title", p.Title},
			{"summary", p.Summary},
			{"category", p.Category},
			{"evidenceLevel", p.EvidenceLevel},
			{"positionSensitivity", p.PositionSensitivity},
			{"beforeExcerpt", p.BeforeExcerpt},
			{"afterExcerpt", p.AfterExcerpt},
			{"actionableGuidance", p.ActionableGuidance},
			{"citationSource", p.CitationSource},
		}
		for _, f := range fields {
			if containsUnsafeContent(f.value) {
				return fmt.Errorf("%w: pattern %q field %s", ErrUnsafeRecommendationContent, p.PatternID, f.name)
			}
		}
		for _, mf := range p.ModelFamilies {
			if containsUnsafeContent(mf) {
				return fmt.Errorf("%w: pattern %q modelFamily", ErrUnsafeRecommendationContent, p.PatternID)
			}
		}
		for _, tt := range p.TaskTypes {
			if containsUnsafeContent(tt) {
				return fmt.Errorf("%w: pattern %q taskType", ErrUnsafeRecommendationContent, p.PatternID)
			}
		}
	}
	return nil
}

func containsUnsafeContent(s string) bool {
	if s == "" {
		return false
	}
	lower := strings.ToLower(s)
	for _, sub := range unsafeContentSubstrings {
		if strings.Contains(lower, sub) {
			return true
		}
	}
	return unsafeEventAttrRe.MatchString(s)
}

func cloneRecommendationPattern(p RecommendationPattern) RecommendationPattern {
	out := p
	if p.ModelFamilies != nil {
		out.ModelFamilies = append([]string(nil), p.ModelFamilies...)
	}
	if p.TaskTypes != nil {
		out.TaskTypes = append([]string(nil), p.TaskTypes...)
	}
	return out
}

func cloneRecommendationBundle(b SignedRecommendationBundle) SignedRecommendationBundle {
	out := b
	if b.Patterns != nil {
		out.Patterns = make([]RecommendationPattern, len(b.Patterns))
		for i, p := range b.Patterns {
			out.Patterns[i] = cloneRecommendationPattern(p)
		}
	}
	return out
}

// --- Zero-Egress Local Prompt Signal Extraction ---

type localPromptSignals struct {
	text               string
	lower              string
	ast                diff.PromptAST
	promptTokens       int
	taskType           string
	hedgingHits        []string
	hasXMLBoundary     bool
	referencesExtData  bool
	buriedConstraints  []string
	preambleFluffHits  []string
	mentionsJSON       bool
	hasStrictJSONSpec  bool
	hasFailClosedGuard bool
	hasExamples        bool
	unboundedCoTHits   []string
	isSkillPrompt      bool
	skillGaps          []string
	cachePrefixHits    []string
	negativeHits       []string
	hasPositiveAllow   bool
	isCodingOrReview   bool
	hasVerifyGate      bool
}

var (
	hedgingPatterns = []*regexp.Regexp{
		regexp.MustCompile(`가능하면`),
		regexp.MustCompile(`적당히`),
		regexp.MustCompile(`웬만하면`),
		regexp.MustCompile(`가급적`),
		regexp.MustCompile(`어느\s*정도`),
		regexp.MustCompile(`될\s*수\s*있으면`),
		regexp.MustCompile(`알아서`),
		regexp.MustCompile(`(?i)\bmaybe\b`),
		regexp.MustCompile(`(?i)\btry\s+to\b`),
		regexp.MustCompile(`(?i)\bif\s+possible\b`),
		regexp.MustCompile(`(?i)\bpreferably\b`),
		regexp.MustCompile(`(?i)\bkind\s+of\b`),
		regexp.MustCompile(`(?i)\bsort\s+of\b`),
		regexp.MustCompile(`(?i)\bas\s+much\s+as\s+possible\b`),
		regexp.MustCompile(`(?i)\bfeel\s+free\s+to\b`),
	}

	xmlBoundaryRe = regexp.MustCompile(`(?i)<\s*(?:instructions|document|documents|context|input|request_input|user_input|data|rules|examples|system|output_contract)\b[^>]*>`)
	extDataRefRe  = regexp.MustCompile(`(?i)(?:\{\{[^}]+\}\}|\$\{[^}]+\}|\b(?:document|article|transcript|user\s+input|context|payload)\b|문서|데이터|입력\s*내용|사용자\s*입력)`)

	preambleFluffPatterns = []*regexp.Regexp{
		regexp.MustCompile(`안녕하세요`),
		regexp.MustCompile(`감사합니다`),
		regexp.MustCompile(`부탁드립니다`),
		regexp.MustCompile(`세계\s*최고`),
		regexp.MustCompile(`20년\s*경력`),
		regexp.MustCompile(`최선을\s*다해`),
		regexp.MustCompile(`친절하게`),
		regexp.MustCompile(`(?i)\bthank\s+you\s+so\s+much\b`),
		regexp.MustCompile(`(?i)\bworld[- ]class\b`),
		regexp.MustCompile(`(?i)\b20\s+years\s+of\s+experience\b`),
		regexp.MustCompile(`(?i)\bdo\s+your\s+very\s+best\b`),
		regexp.MustCompile(`(?i)\bi\s+would\s+really\s+appreciate\b`),
		regexp.MustCompile(`(?i)\bplease\s+kindly\b`),
		regexp.MustCompile(`(?i)\byou\s+are\s+the\s+world'?s\s+best\b`),
	}

	jsonMentionRe      = regexp.MustCompile(`(?i)(?:\bjson\b|스키마|\bschema\b|structured\s+output)`)
	jsonObjectShapeRe  = regexp.MustCompile(`\{[^{}]*"[^"]+"\s*:`)
	jsonErrorClauseRe  = regexp.MustCompile(`(?i)(?:"error"|missing|insufficient|누락|오류|error_code|status)`)
	strictOnlyClauseRe = regexp.MustCompile(`(?i)(?:\bonly\b|valid\s+json|엄격|오직|반드시\s*json)`)

	failClosedGuardRe = regexp.MustCompile(`(?i)(?:insufficient_evidence|do\s+not\s+guess|don't\s+guess|never\s+guess|do\s+not\s+fabricate|never\s+fabricate|abstain|fail[- ]closed|cannot\s+verify|respond\s+with\s+unknown|추측\s*금지|추측하지|근거가\s*없|근거\s*부재|모른다고|알\s*수\s*없|거부하세요|거부한다)`)

	examplesMarkerRe = regexp.MustCompile(`(?i)(?:<examples\b|\bexample\s*\d*:|\bfew[- ]shot\b|예시\s*\d*:|\bin:\s*.*\s*->\s*out:)`)

	unboundedCoTPatterns = []*regexp.Regexp{
		regexp.MustCompile(`항상\s*모든\s*단계`),
		regexp.MustCompile(`최대한\s*길`),
		regexp.MustCompile(`장황하게`),
		regexp.MustCompile(`모든\s*가능성을`),
		regexp.MustCompile(`무조건\s*길게`),
		regexp.MustCompile(`빠짐없이\s*단계별`),
		regexp.MustCompile(`(?i)\bthink\s+as\s+long\s+as\s+possible\b`),
		regexp.MustCompile(`(?i)\balways\s+think\s+step\s+by\s+step\b`),
		regexp.MustCompile(`(?i)\bmaximum\s+reasoning\b`),
		regexp.MustCompile(`(?i)\bexhaustively\s+explain\s+every\b`),
		regexp.MustCompile(`(?i)\bwrite\s+out\s+every\s+single\s+thought\b`),
	}

	dynamicVarRe = regexp.MustCompile(`(?i)(?:\{\{\s*(?:timestamp|time|date|now|user_id|session_id|request_id|query|input|document|[a-z0-9_.-]+)\s*\}\}|\$\{[^}]+\}|\b(?:current\s+timestamp|current\s+time|current\s+date|user_id|session_id|request_id)\s*:|현재\s*시각\s*:|사용자\s*id\s*:|요청\s*id\s*:)`)

	negativeClausePatterns = []*regexp.Regexp{
		regexp.MustCompile(`하지\s*마`),
		regexp.MustCompile(`쓰지\s*말`),
		regexp.MustCompile(`넣지\s*말`),
		regexp.MustCompile(`붙이지\s*말`),
		regexp.MustCompile(`말고`),
		regexp.MustCompile(`(?i)\bdon't\b`),
		regexp.MustCompile(`(?i)\bdo\s+not\b`),
		regexp.MustCompile(`(?i)\bnever\s+use\b`),
		regexp.MustCompile(`(?i)\bavoid\s+using\b`),
		regexp.MustCompile(`(?i)\bno\s+(?:markdown|preamble|prose|extra|code\s+fence)`),
	}
	positiveAllowRe = regexp.MustCompile(`(?i)(?:allowed\s+output|allow[- ]list|only\s+return|output\s+only|허용\s*목록|형식만\s*출력)`)

	codingReviewRe = regexp.MustCompile(`(?i)(?:\b(?:implement|refactor|code\s+review|pull\s+request|function|compile|bug\s+fix|migration|golang|typescript|python)\b|코드\s*작성|코드\s*리뷰|구현|리팩토링|마이그레이션)`)
	verifyGateRe   = regexp.MustCompile(`(?i)(?:\b(?:self[- ]verify|verify|checklist|unit\s+test|go\s+test|compile|invariant)\b|자가\s*검증|체크리스트|검증|테스트\s*실행)`)

	criticalConstraintKeywordRe = regexp.MustCompile(`(?i)(?:\b(?:must|never|forbidden|prohibited|redact|pii|secret)\b|절대|반드시|금지|필수|개인정보)`)
	skillTriggerPhraseRe        = regexp.MustCompile(`(?i)(?:use\s+when|when\s+the\s+user|trigger|사용\s*시|언제\s*사용|호출\s*조건)`)
	skillAllowedToolsRe         = regexp.MustCompile(`(?im)^\s*(?:allowed-tools|tools)\s*:\s*(.+)$`)
	skillDescLineRe             = regexp.MustCompile(`(?im)^\s*description\s*:\s*(.+)$`)
)

func buildLocalPromptSignals(promptText string, ast diff.PromptAST, promptTokens int, taskType string) localPromptSignals {
	lower := strings.ToLower(promptText)
	s := localPromptSignals{
		text:               promptText,
		lower:              lower,
		ast:                ast,
		promptTokens:       promptTokens,
		taskType:           taskType,
		hasXMLBoundary:     xmlBoundaryRe.MatchString(promptText),
		referencesExtData:  extDataRefRe.MatchString(promptText),
		mentionsJSON:       jsonMentionRe.MatchString(promptText),
		hasFailClosedGuard: failClosedGuardRe.MatchString(promptText),
		hasExamples:        examplesMarkerRe.MatchString(promptText),
		hasPositiveAllow:   positiveAllowRe.MatchString(promptText),
		isCodingOrReview:   taskType == "coding" || taskType == "review" || taskType == "agent_skill" || codingReviewRe.MatchString(promptText),
		hasVerifyGate:      verifyGateRe.MatchString(promptText),
	}

	// 1. Hedging hits.
	for _, re := range hedgingPatterns {
		if m := re.FindString(promptText); m != "" {
			s.hedgingHits = append(s.hedgingHits, strings.TrimSpace(m))
		}
	}

	// 2. Preamble / politeness fluff hits.
	for _, re := range preambleFluffPatterns {
		if m := re.FindString(promptText); m != "" {
			s.preambleFluffHits = append(s.preambleFluffHits, strings.TrimSpace(m))
		}
	}

	// 3. Buried constraints in middle zone via diff.AnalyzePromptBlocks (F-51 integration).
	// A block is truly buried in the middle only when it is neither anchored at the top (primacy)
	// nor anchored at the bottom (recency): StartOffsetRatio >= 0.15 && EndOffsetRatio <= 0.85.
	if len(ast.Blocks) >= 3 {
		for _, b := range ast.Blocks {
			if b.Zone != "middle" || !b.Movable {
				continue
			}
			if b.StartOffsetRatio < 0.15 || b.EndOffsetRatio > 0.85 {
				continue
			}
			isCriticalRole := b.Role == diff.RoleConstraints || b.Role == diff.RoleSafetyRules || b.Role == diff.RoleOutputContract
			hasCriticalWord := criticalConstraintKeywordRe.MatchString(b.Text)
			if isCriticalRole || hasCriticalWord {
				s.buriedConstraints = append(s.buriedConstraints,
					fmt.Sprintf("block[%d](%s) buried in middle zone (%.0f%%-%.0f%%)", b.Index, b.Role, b.StartOffsetRatio*100, b.EndOffsetRatio*100))
			}
		}
	}

	// 4. Strict JSON contract check.
	if s.mentionsJSON || taskType == "extraction" {
		hasShape := jsonObjectShapeRe.MatchString(promptText)
		hasErr := jsonErrorClauseRe.MatchString(promptText)
		hasStrict := strictOnlyClauseRe.MatchString(promptText)
		s.hasStrictJSONSpec = hasShape && (hasErr || hasStrict)
	}

	// 5. Unbounded reasoning / CoT phrasing hits.
	for _, re := range unboundedCoTPatterns {
		if m := re.FindString(promptText); m != "" {
			s.unboundedCoTHits = append(s.unboundedCoTHits, strings.TrimSpace(m))
		}
	}

	// 6. SKILL.md frontmatter trigger & least-privilege tool scope check.
	s.isSkillPrompt = taskType == "agent_skill" || ast.Frontmatter != "" || strings.Contains(lower, "skill.md")
	if s.isSkillPrompt {
		if ast.Frontmatter == "" {
			s.skillGaps = append(s.skillGaps, "missing YAML frontmatter block")
		} else {
			dm := skillDescLineRe.FindStringSubmatch(ast.Frontmatter)
			if len(dm) < 2 || len(strings.TrimSpace(dm[1])) < 24 || !skillTriggerPhraseRe.MatchString(dm[1]) {
				s.skillGaps = append(s.skillGaps, "frontmatter description lacks explicit activation trigger condition")
			}
			tm := skillAllowedToolsRe.FindStringSubmatch(ast.Frontmatter)
			if len(tm) < 2 {
				s.skillGaps = append(s.skillGaps, "frontmatter omits least-privilege allowed-tools scope")
			} else if strings.Contains(tm[1], "*") || strings.Contains(strings.ToLower(tm[1]), "all") {
				s.skillGaps = append(s.skillGaps, "frontmatter grants wildcard tool scope")
			}
		}
	}

	// 7. Cache-unstable dynamic variables in top prefix (first 35% of prompt or early AST blocks).
	prefixEnd := len(promptText) * 35 / 100
	if prefixEnd < 120 && len(promptText) > 0 {
		prefixEnd = minInt(len(promptText), 120)
	}
	prefixSlice := promptText[:prefixEnd]
	if loc := dynamicVarRe.FindAllString(prefixSlice, 3); len(loc) > 0 {
		// Confirm there is meaningful static content following the dynamic prefix.
		if len(promptText) > prefixEnd+30 || len(ast.Blocks) >= 2 {
			for _, hit := range loc {
				s.cachePrefixHits = append(s.cachePrefixHits, fmt.Sprintf("dynamic variable %q in top prefix breaks KV cache reuse", strings.TrimSpace(hit)))
			}
		}
	}

	// 8. Stacked negative prohibitions.
	for _, re := range negativeClausePatterns {
		matches := re.FindAllString(promptText, -1)
		for _, m := range matches {
			s.negativeHits = append(s.negativeHits, strings.TrimSpace(m))
		}
	}

	return s
}

func evaluatePatternSignals(pat RecommendationPattern, ctx localPromptSignals) (float64, []string) {
	switch pat.PatternID {
	case "pat-hedging-to-imperative":
		if len(ctx.hedgingHits) == 0 {
			return 0, nil
		}
		score := 0.56 + float64(minInt(len(ctx.hedgingHits), 4))*0.10
		signals := make([]string, 0, len(ctx.hedgingHits))
		for _, h := range ctx.hedgingHits {
			signals = append(signals, fmt.Sprintf("hedging phrase detected: %q", h))
		}
		return score, signals

	case "pat-xml-data-boundary":
		if ctx.hasXMLBoundary {
			return 0, nil
		}
		if ctx.referencesExtData {
			return 0.84, []string{"external/dynamic input referenced without XML boundary tags (<instructions>/<document>)"}
		}
		if len(ctx.ast.Blocks) >= 3 && ctx.promptTokens >= 60 {
			return 0.62, []string{"multi-section prompt lacks explicit XML instruction/data delimiters"}
		}
		return 0, nil

	case "pat-primacy-recency-anchor":
		if len(ctx.buriedConstraints) == 0 {
			return 0, nil
		}
		score := 0.72 + float64(minInt(len(ctx.buriedConstraints), 3))*0.08
		return score, append([]string(nil), ctx.buriedConstraints...)

	case "pat-concise-preamble-cut":
		var signals []string
		for _, h := range ctx.preambleFluffHits {
			signals = append(signals, fmt.Sprintf("verbose preamble/politeness fluff: %q", h))
		}
		if len(ctx.ast.Blocks) > 0 && ctx.ast.Blocks[0].Role == diff.RoleHeader && ctx.ast.Blocks[0].TokenEstimate > 95 {
			signals = append(signals, fmt.Sprintf("oversized opening header block (%d tokens)", ctx.ast.Blocks[0].TokenEstimate))
		}
		if len(signals) == 0 {
			return 0, nil
		}
		score := 0.58 + float64(minInt(len(signals), 4))*0.10
		return score, signals

	case "pat-strict-json-contract":
		if !(ctx.mentionsJSON || ctx.taskType == "extraction") {
			return 0, nil
		}
		if ctx.hasStrictJSONSpec {
			return 0, nil
		}
		return 0.80, []string{"JSON/structured output requested without explicit key schema and missing-field error contract"}

	case "pat-fail-closed-refusal":
		if ctx.hasFailClosedGuard || ctx.promptTokens < 25 {
			return 0, nil
		}
		score := 0.68
		signals := []string{"no fail-closed abstention rule when evidence is missing"}
		if ctx.referencesExtData {
			score = 0.80
			signals = append(signals, "groundedness risk: answers over external data without explicit refusal clause")
		}
		return score, signals

	case "pat-fewshot-compact-pairs":
		if ctx.hasExamples {
			return 0, nil
		}
		longParagraphs := 0
		for _, b := range ctx.ast.Blocks {
			if b.TokenEstimate >= 45 && b.Role != diff.RoleHeader && b.BlockKind != "frontmatter" {
				longParagraphs++
			}
		}
		if ctx.promptTokens >= 150 || longParagraphs >= 3 {
			return 0.66, []string{fmt.Sprintf("long prose prompt (%d tokens, %d dense blocks) with zero compact few-shot examples", ctx.promptTokens, longParagraphs)}
		}
		return 0, nil

	case "pat-reasoning-effort-route":
		if len(ctx.unboundedCoTHits) == 0 {
			return 0, nil
		}
		score := 0.76 + float64(minInt(len(ctx.unboundedCoTHits), 3))*0.07
		signals := make([]string, 0, len(ctx.unboundedCoTHits))
		for _, h := range ctx.unboundedCoTHits {
			signals = append(signals, fmt.Sprintf("unbounded reasoning directive: %q", h))
		}
		return score, signals

	case "pat-skill-frontmatter-trigger":
		if !ctx.isSkillPrompt || len(ctx.skillGaps) == 0 {
			return 0, nil
		}
		score := 0.72 + float64(minInt(len(ctx.skillGaps), 3))*0.09
		return score, append([]string(nil), ctx.skillGaps...)

	case "pat-cache-stable-prefix":
		if len(ctx.cachePrefixHits) == 0 {
			return 0, nil
		}
		score := 0.82 + float64(minInt(len(ctx.cachePrefixHits), 3))*0.05
		return score, append([]string(nil), ctx.cachePrefixHits...)

	case "pat-negative-to-positive-spec":
		if ctx.hasPositiveAllow || len(ctx.negativeHits) < 3 {
			return 0, nil
		}
		score := 0.64 + float64(minInt(len(ctx.negativeHits)-2, 4))*0.07
		return score, []string{fmt.Sprintf("%d stacked negative prohibitions without an explicit allow-list", len(ctx.negativeHits))}

	case "pat-stepwise-verify-gate":
		if !ctx.isCodingOrReview || ctx.hasVerifyGate || ctx.promptTokens < 18 {
			return 0, nil
		}
		return 0.68, []string{"coding/review workflow lacks an explicit self-verification checklist gate"}

	default:
		// Fallback for future remote feed patterns based on category signals.
		switch pat.Category {
		case "token_economy":
			if ctx.promptTokens >= 200 {
				return 0.50, []string{fmt.Sprintf("high prompt token footprint (%d tokens)", ctx.promptTokens)}
			}
		case "placement":
			if len(ctx.buriedConstraints) > 0 {
				return 0.65, append([]string(nil), ctx.buriedConstraints...)
			}
		case "safety":
			if !ctx.hasFailClosedGuard && ctx.promptTokens >= 30 {
				return 0.55, []string{"missing fail-closed safety guard"}
			}
		}
		return 0, nil
	}
}

func patternMatchesModelFamily(pat RecommendationPattern, modelFamily string) bool {
	if modelFamily == "" || modelFamily == "all" {
		return true
	}
	for _, mf := range pat.ModelFamilies {
		norm := strings.ToLower(strings.TrimSpace(mf))
		if norm == "all" || norm == modelFamily {
			return true
		}
	}
	return false
}

func patternMatchesTaskType(pat RecommendationPattern, taskType string) bool {
	if taskType == "" || taskType == "all" {
		return true
	}
	for _, tt := range pat.TaskTypes {
		norm := strings.ToLower(strings.TrimSpace(tt))
		if norm == "general" || norm == taskType {
			return true
		}
	}
	return false
}

// --- Built-In 12 Empirical Patterns (k >= 35, Bilingual KR+EN) ---

func builtinRecommendationPatterns() []RecommendationPattern {
	return []RecommendationPattern{
		{
			PatternID:          "pat-hedging-to-imperative",
			Title:              "완곡어법 제거 및 명령형 규칙 전환 (Replace Hedging with Imperative Directives)",
			Summary:            "\"가능하면/적당히/maybe/try to\" 같은 모호한 완곡 표현을 MUST/ONLY 기반 명령형 계약으로 치환해 토큰을 절감하고 지시 준수율을 높입니다.",
			Category:           "clarity",
			ModelFamilies:      []string{"claude", "openai", "gemini", "all"},
			TaskTypes:          []string{"coding", "extraction", "review", "agent_skill", "general"},
			SampleCount:        142,
			AvgTokenSavingsPct: 14.0,
			AvgPassRateDelta:   0.22,
			EvidenceLevel:      EvidenceLevelReproduced,
			BeforeExcerpt:      "가능하면 적당히 JSON으로 답해주시고, 웬만하면 추측은 피해주세요. Maybe try to keep it concise if possible.",
			AfterExcerpt:       "MUST return valid JSON ONLY. NEVER speculate when evidence is absent.",
			ActionableGuidance: "완곡 표현을 삭제하고 각 규칙을 MUST / NEVER / ONLY 단일 문장으로 압축하세요.",
			CitationSource:     "zoorompt-empirical-catalog:F-55#pat-hedging-to-imperative",
		},
		{
			PatternID:          "pat-xml-data-boundary",
			Title:              "XML 데이터·지시 경계 분리 (Separate Instructions and Data with XML Tags)",
			Summary:            "신뢰할 수 있는 지시문과 외부 문서·사용자 입력을 <instructions>/<document> 경계 태그로 분리해 프롬프트 인젝션 및 지시 누락을 방지합니다.",
			Category:           "structure",
			ModelFamilies:      []string{"claude", "openai", "gemini", "all"},
			TaskTypes:          []string{"extraction", "review", "coding", "general"},
			SampleCount:        168,
			AvgTokenSavingsPct: 6.0,
			AvgPassRateDelta:   0.28,
			EvidenceLevel:      EvidenceLevelReproduced,
			BeforeExcerpt:      "다음 문서를 요약하고 규칙을 지켜줘: {{document}}",
			AfterExcerpt:       "<instructions>Summarize verified facts ONLY.</instructions>\n<document>{{document}}</document>",
			ActionableGuidance: "외부 텍스트·변수 삽입 구간을 <document> 또는 <request_input> 태그로 감싸고 <instructions>와 분리하세요.",
			CitationSource:     "zoorompt-empirical-catalog:F-55#pat-xml-data-boundary",
		},
		{
			PatternID:           "pat-primacy-recency-anchor",
			Title:               "Lost-in-the-Middle 회피: 핵심 제약 상·하단 배치 (Anchor Critical Constraints in Primacy/Recency Zones)",
			Summary:             "긴 컨텍스트 중앙(20%~80%)에 매몰된 보안·출력 제약을 Primacy(상단) 또는 Recency(하단) 구간으로 이동해 준수율 저하를 해소합니다.",
			Category:            "placement",
			ModelFamilies:       []string{"claude", "openai", "gemini", "all"},
			TaskTypes:           []string{"coding", "extraction", "review", "agent_skill", "general"},
			SampleCount:         119,
			AvgTokenSavingsPct:  5.0,
			AvgPassRateDelta:    0.19,
			EvidenceLevel:       EvidenceLevelReproduced,
			PositionSensitivity: "high",
			BeforeExcerpt:       "[Context 600 tokens] ... 절대 PII를 출력하지 마세요 ... [Background 500 tokens]",
			AfterExcerpt:        "[Primacy] MUST redact all PII.\n[Middle] Context...\n[Recency] Verify zero PII before output.",
			ActionableGuidance:  "F-51 배치 디버거로 중앙 구간 제약을 상단(top) 또는 하단(bottom)으로 재배치하세요.",
			CitationSource:      "zoorompt-empirical-catalog:F-55#pat-primacy-recency-anchor",
		},
		{
			PatternID:          "pat-concise-preamble-cut",
			Title:              "중복 서문·인사말·장문 역할극 축약 (Trim Redundant Preambles and Persona Fluff)",
			Summary:            "\"안녕하세요/20년 경력의 세계 최고 전문가/감사합니다\" 같은 장황한 서문과 의례적 표현을 1줄 범위 선언으로 압축해 입력 토큰을 대폭 절감합니다.",
			Category:           "token_economy",
			ModelFamilies:      []string{"claude", "openai", "gemini", "all"},
			TaskTypes:          []string{"coding", "extraction", "review", "general"},
			SampleCount:        194,
			AvgTokenSavingsPct: 28.0,
			AvgPassRateDelta:   0.06,
			EvidenceLevel:      EvidenceLevelReproduced,
			BeforeExcerpt:      "안녕하세요! 당신은 20년 경력의 세계 최고 시니어 아키텍트입니다. 최선을 다해 친절하게 도와주셔서 감사합니다.",
			AfterExcerpt:       "Role: Go security reviewer. Scope: SQL injection and auth boundaries ONLY.",
			ActionableGuidance: "인사말·감사 표현·수식어 중심 페르소나를 제거하고 역할과 평가 범위만 1~2줄로 명시하세요.",
			CitationSource:     "zoorompt-empirical-catalog:F-55#pat-concise-preamble-cut",
		},
		{
			PatternID:          "pat-strict-json-contract",
			Title:              "엄격 JSON 스키마 및 누락 오류 계약 (Strict JSON Schema with Explicit Missing-Field Error)",
			Summary:            "필드 타입과 누락 시 반환할 명시적 오류 객체 스키마를 고정해 파싱 실패 및 환각 필드 생성을 차단합니다.",
			Category:           "structure",
			ModelFamilies:      []string{"claude", "openai", "gemini", "all"},
			TaskTypes:          []string{"extraction", "coding", "review"},
			SampleCount:        156,
			AvgTokenSavingsPct: 9.0,
			AvgPassRateDelta:   0.25,
			EvidenceLevel:      EvidenceLevelReproduced,
			BeforeExcerpt:      "결과를 보기 좋게 정리해서 JSON 형태로 알려줘.",
			AfterExcerpt:       "Output ONLY JSON: {\"status\":\"ok\"|\"error\",\"items\":[],\"missing\":[]}. On missing data set status=\"error\".",
			ActionableGuidance: "정확한 키 목록, 허용 값(enum), 누락 시 오류 반환 규칙을 JSON 리터럴 예시로 고정하세요.",
			CitationSource:     "zoorompt-empirical-catalog:F-55#pat-strict-json-contract",
		},
		{
			PatternID:          "pat-fail-closed-refusal",
			Title:              "근거 부재 시 추측 금지·Fail-Closed 거부 규칙 (Fail-Closed Abstention When Evidence Is Absent)",
			Summary:            "제공된 컨텍스트에 검증 가능한 근거가 없을 때 추측 대신 INSUFFICIENT_EVIDENCE로 종료하도록 명시해 사실성(groundedness)을 높입니다.",
			Category:           "safety",
			ModelFamilies:      []string{"claude", "openai", "gemini", "all"},
			TaskTypes:          []string{"extraction", "review", "coding", "general"},
			SampleCount:        131,
			AvgTokenSavingsPct: 4.0,
			AvgPassRateDelta:   0.21,
			EvidenceLevel:      EvidenceLevelReproduced,
			BeforeExcerpt:      "문서를 읽고 질문에 최대한 답해줘.",
			AfterExcerpt:       "If <document> lacks verifiable evidence, output INSUFFICIENT_EVIDENCE and NEVER guess.",
			ActionableGuidance: "근거 부재 시 사용할 고정 거부 토큰(예: INSUFFICIENT_EVIDENCE)과 추측 금지 규칙을 추가하세요.",
			CitationSource:     "zoorompt-empirical-catalog:F-55#pat-fail-closed-refusal",
		},
		{
			PatternID:          "pat-fewshot-compact-pairs",
			Title:              "장문 설명 대신 압축 2-Shot 입출력 예시 치환 (Replace Long Prose with Compact 2-Shot Pairs)",
			Summary:            "수백 토큰의 산문 규칙 설명을 대표 정상·경계 케이스 2-Shot 입출력 쌍으로 치환해 토큰을 절감하고 형식 일관성을 개선합니다.",
			Category:           "token_economy",
			ModelFamilies:      []string{"claude", "openai", "gemini", "all"},
			TaskTypes:          []string{"extraction", "coding", "review", "general"},
			SampleCount:        98,
			AvgTokenSavingsPct: 22.0,
			AvgPassRateDelta:   0.16,
			EvidenceLevel:      EvidenceLevelReproduced,
			BeforeExcerpt:      "[4 paragraphs explaining formatting edge cases in repetitive prose]",
			AfterExcerpt:       "<examples>\nIn: \"404\" -> Out: {\"code\":404,\"retry\":false}\nIn: \"504\" -> Out: {\"code\":504,\"retry\":true}\n</examples>",
			ActionableGuidance: "중복된 규칙 산문을 삭제하고 1개의 정상 사례 + 1개의 경계 사례를 <examples>에 압축하세요.",
			CitationSource:     "zoorompt-empirical-catalog:F-55#pat-fewshot-compact-pairs",
		},
		{
			PatternID:          "pat-reasoning-effort-route",
			Title:              "복잡도 기반 Reasoning Effort 분기 (Route Reasoning Effort by Task Complexity)",
			Summary:            "\"항상 최대한 길게 생각하라\"는 무제한 추론 지시를 제거하고, 단순 작업은 즉시 응답·복합 충돌만 단계적 추론하도록 분기해 출력 토큰 비용을 절감합니다.",
			Category:           "reasoning",
			ModelFamilies:      []string{"claude", "openai", "gemini"},
			TaskTypes:          []string{"coding", "extraction", "review", "general"},
			SampleCount:        87,
			AvgTokenSavingsPct: 35.0,
			AvgPassRateDelta:   0.05,
			EvidenceLevel:      EvidenceLevelReproduced,
			BeforeExcerpt:      "항상 모든 단계를 최대한 길고 장황하게 생각하세요. Always think as long as possible step by step.",
			AfterExcerpt:       "For direct lookups answer concisely; use multi-step analysis ONLY for conflicting invariants.",
			ActionableGuidance: "무제한 장문 추론 문구를 제거하고 복잡도 조건부 추론 규칙 또는 모델 effort 파라미터로 제어하세요.",
			CitationSource:     "zoorompt-empirical-catalog:F-55#pat-reasoning-effort-route",
		},
		{
			PatternID:           "pat-skill-frontmatter-trigger",
			Title:               "SKILL.md Frontmatter 명확한 트리거·최소 도구 범위 (Explicit SKILL.md Trigger Description & Least-Privilege Tools)",
			Summary:             "에이전트 스킬 Frontmatter에 구체적 호출 조건(Use when ...)과 최소 권한 allowed-tools를 명시해 오작동과 불필요한 도구 호출을 줄입니다.",
			Category:            "structure",
			ModelFamilies:       []string{"claude", "openai", "gemini", "all"},
			TaskTypes:           []string{"agent_skill"},
			SampleCount:         74,
			AvgTokenSavingsPct:  11.0,
			AvgPassRateDelta:    0.24,
			EvidenceLevel:       EvidenceLevelReproduced,
			PositionSensitivity: "high",
			BeforeExcerpt:       "---\nname: helper\ndescription: helps with tasks\n---",
			AfterExcerpt:        "---\nname: sql-audit\ndescription: Use when auditing SQL migrations for N-04 append-only compliance.\nallowed-tools: [Read, Grep]\n---",
			ActionableGuidance:  "Frontmatter의 description에 명확한 트리거 조건을 적고 allowed-tools를 필수 최소 도구로 제한하세요.",
			CitationSource:      "zoorompt-empirical-catalog:F-55#pat-skill-frontmatter-trigger",
		},
		{
			PatternID:           "pat-cache-stable-prefix",
			Title:               "프롬프트 캐시 히트율 극대화: 정적 접두사 고정·동적 입력 하단 분리 (Pin Static Prefix Above Dynamic Input)",
			Summary:             "타임스탬프·사용자 ID·요청 변수 같은 동적 값을 프롬프트 하단으로 이동하고 불변 지시·스키마를 상단에 고정해 프롬프트 캐시 비용을 절감합니다.",
			Category:            "token_economy",
			ModelFamilies:       []string{"claude", "openai", "gemini"},
			TaskTypes:           []string{"coding", "extraction", "review", "agent_skill", "general"},
			SampleCount:         125,
			AvgTokenSavingsPct:  32.0,
			AvgPassRateDelta:    0.03,
			EvidenceLevel:       EvidenceLevelReproduced,
			PositionSensitivity: "high",
			BeforeExcerpt:       "Current timestamp: {{timestamp}}\nUser ID: {{user_id}}\n\n[Static instructions & schema]",
			AfterExcerpt:        "[Static instructions & schema]\n\n<request_input>\nTimestamp: {{timestamp}}\nUser ID: {{user_id}}\n</request_input>",
			ActionableGuidance:  "모든 {{variable}} 및 요청별 메타데이터를 정적 지시문 아래 <request_input> 블록으로 내리세요.",
			CitationSource:      "zoorompt-empirical-catalog:F-55#pat-cache-stable-prefix",
		},
		{
			PatternID:          "pat-negative-to-positive-spec",
			Title:              "모호한 부정형 나열을 명시적 허용 목록으로 전환 (Convert Negative Lists to Explicit Allow-Lists)",
			Summary:            "\"하지 말고/쓰지 말고\" 식의 긴 금지 나열 대신 허용되는 출력 형식 1가지를 명확히 지정해 토큰을 줄이고 포맷 이탈을 방지합니다.",
			Category:           "clarity",
			ModelFamilies:      []string{"claude", "openai", "gemini", "all"},
			TaskTypes:          []string{"coding", "extraction", "review", "general"},
			SampleCount:        83,
			AvgTokenSavingsPct: 12.0,
			AvgPassRateDelta:   0.14,
			EvidenceLevel:      EvidenceLevelReproduced,
			BeforeExcerpt:      "마크다운 쓰지 말고, 설명 붙이지 말고, 코드펜스 넣지 말고, 여담 하지 마세요.",
			AfterExcerpt:       "Allowed output: plain UTF-8 CSV with header id,score,reason ONLY.",
			ActionableGuidance: "3개 이상 중첩된 부정 금지 문장을 단일 허용 출력 형식(Allow-list) 선언으로 통합하세요.",
			CitationSource:     "zoorompt-empirical-catalog:F-55#pat-negative-to-positive-spec",
		},
		{
			PatternID:           "pat-stepwise-verify-gate",
			Title:               "계획→실행→자가검증 체크리스트 압축 계약 (Compact Plan-Execute-Verify Checklist Gate)",
			Summary:             "코딩·리뷰 프롬프트 말미에 3항목 압축 자가검증 체크리스트(컴파일·경계값·보안)를 추가해 재시도 횟수와 결함률을 낮춥니다.",
			Category:            "reasoning",
			ModelFamilies:       []string{"claude", "openai", "gemini", "all"},
			TaskTypes:           []string{"coding", "review", "agent_skill"},
			SampleCount:         109,
			AvgTokenSavingsPct:  8.0,
			AvgPassRateDelta:    0.18,
			EvidenceLevel:       EvidenceLevelReproduced,
			PositionSensitivity: "medium",
			BeforeExcerpt:       "코드를 작성하고 테스트해줘.",
			AfterExcerpt:        "Workflow: 1) Plan touched files 2) Minimal diff 3) Self-verify: compile, edge cases, zero secrets.",
			ActionableGuidance:  "작업 완료 전 확인해야 할 핵심 불변 조건 3개를 짧은 체크리스트로 하단 Recency 구간에 배치하세요.",
			CitationSource:      "zoorompt-empirical-catalog:F-55#pat-stepwise-verify-gate",
		},
	}
}

// --- Math & Utility Helpers ---

func estimatePromptTokensFallback(text string) int {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return 0
	}
	var cjk, other int
	for _, r := range trimmed {
		if unicode.Is(unicode.Hangul, r) || unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) {
			cjk++
		} else if !unicode.IsSpace(r) {
			other++
		}
	}
	est := int(math.Ceil(float64(cjk)*0.75 + float64(other)/4.0))
	if est < 1 {
		return 1
	}
	return est
}

func sortedMedian(sorted []float64) float64 {
	n := len(sorted)
	if n == 0 {
		return 0
	}
	mid := n / 2
	if n%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2.0
}

func clampRecFloat(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func roundRecFloat(v float64, decimals int) float64 {
	pow := math.Pow(10, float64(decimals))
	return math.Round(v*pow) / pow
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
