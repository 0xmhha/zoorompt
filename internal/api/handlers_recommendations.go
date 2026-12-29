package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/0xmhha/zoorompt/internal/analyse"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
)

// CodeCommunityFeedDisabled is returned when the opt-in community recommendation feed is disabled
// (default OFF, egress matrix Row 26, F-55, D-25).
const CodeCommunityFeedDisabled = egress.CodeCommunityFeedDisabled

const (
	communityRecommendationsFileName = "community_recommendations.json"
	recommendationSourceBuiltin      = "builtin"
	recommendationSourceCachedFeed   = "cached_feed"
)

// RecommendationBundleResponseDTO is the canonical wire payload returned by
// GET /api/recommendations/bundle and POST /api/recommendations/refresh (F-55).
type RecommendationBundleResponseDTO struct {
	BundleVersion     string                          `json:"bundleVersion"`
	PublishedAt       string                          `json:"publishedAt"`
	Issuer            string                          `json:"issuer"`
	KeyID             string                          `json:"keyId"`
	MinKAnonymity     int                             `json:"minKAnonymity"`
	SignatureVerified bool                            `json:"signatureVerified"`
	PayloadSHA256     string                          `json:"payloadSha256"`
	Source            string                          `json:"source"` // "builtin" | "cached_feed"
	PatternCount      int                             `json:"patternCount"`
	Patterns          []analyse.RecommendationPattern `json:"patterns"`
}

// MatchRecommendationsRequest requests 100% local, zero-egress prompt matching against
// the verified offline-cached recommendation bundle (F-55).
type MatchRecommendationsRequest struct {
	Prompt      string `json:"prompt,omitempty"`
	ProjectID   string `json:"projectId,omitempty"`
	VersionID   string `json:"versionId,omitempty"`
	FilePath    string `json:"filePath,omitempty"`
	ModelFamily string `json:"modelFamily,omitempty"`
	TaskType    string `json:"taskType,omitempty"`
}

// RefreshRecommendationsRequest requests an opt-in, Row 26 gated pull of a signed
// community recommendation bundle (F-55, D-25, RT-12).
type RefreshRecommendationsRequest struct {
	FeedURL                string `json:"feedUrl"`
	ModelFamily            string `json:"modelFamily,omitempty"`
	TaskType               string `json:"taskType,omitempty"`
	AuthorConfirmedConsent bool   `json:"authorConfirmedConsent"`
}

// loadVerifiedRecommendationBundle loads and cryptographically verifies a cached community
// recommendation bundle from <DataDir>/community_recommendations.json if present; if the
// cache is missing, malformed, or fails Ed25519/k-anonymity/safety verification, it fails
// safe to the verified built-in signed offline catalog.
func (s *Server) loadVerifiedRecommendationBundle() (analyse.SignedRecommendationBundle, string, error) {
	pubKey := analyse.BuiltinRecommendationPublicKey()

	if strings.TrimSpace(s.deps.DataDir) != "" {
		cachePath := filepath.Join(s.deps.DataDir, communityRecommendationsFileName)
		s.cfgMu.RLock()
		raw, err := os.ReadFile(cachePath)
		s.cfgMu.RUnlock()
		if err == nil && len(raw) > 0 {
			var cached analyse.SignedRecommendationBundle
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			if decErr := dec.Decode(&cached); decErr == nil {
				if eofErr := dec.Decode(&struct{}{}); eofErr == io.EOF {
					if verifyErr := analyse.VerifyRecommendationBundle(cached, pubKey); verifyErr == nil {
						return cached, recommendationSourceCachedFeed, nil
					}
				}
			}
		}
	}

	builtin := analyse.BuiltinSignedRecommendationBundle()
	if err := analyse.VerifyRecommendationBundle(builtin, pubKey); err != nil {
		return analyse.SignedRecommendationBundle{}, "", err
	}
	return builtin, recommendationSourceBuiltin, nil
}

// GET /api/recommendations/bundle
func (s *Server) handleGetRecommendationBundle(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			"invalid query parameters: "+err.Error(),
			nil,
		)
		return
	}

	modelFamily := strings.ToLower(strings.TrimSpace(query.Get("modelFamily")))
	if modelFamily != "" && !isValidRecommendationModelFamily(modelFamily) {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			fmt.Sprintf("invalid modelFamily %q: must be one of claude, openai, gemini, all", modelFamily),
			map[string]any{"modelFamily": modelFamily},
		)
		return
	}

	taskType := strings.ToLower(strings.TrimSpace(query.Get("taskType")))
	if taskType != "" && !isValidRecommendationTaskType(taskType) {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			fmt.Sprintf("invalid taskType %q: must be one of coding, extraction, review, agent_skill, general", taskType),
			map[string]any{"taskType": taskType},
		)
		return
	}

	bundle, source, err := s.loadVerifiedRecommendationBundle()
	if err != nil {
		writeError(
			w,
			r,
			http.StatusInternalServerError,
			CodeInternalError,
			"failed to verify recommendation bundle: "+err.Error(),
			nil,
		)
		return
	}

	filtered := filterRecommendationPatterns(bundle.Patterns, modelFamily, taskType)
	writeJSON(w, http.StatusOK, recommendationBundleToDTO(bundle, source, filtered))
}

// POST /api/recommendations/match
func (s *Server) handleMatchRecommendations(w http.ResponseWriter, r *http.Request) {
	var req MatchRecommendationsRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid recommendation match payload: "+err.Error(), nil)
		return
	}

	modelFamily := strings.ToLower(strings.TrimSpace(req.ModelFamily))
	if modelFamily != "" && !isValidRecommendationModelFamily(modelFamily) {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			fmt.Sprintf("invalid modelFamily %q: must be one of claude, openai, gemini, all", modelFamily),
			map[string]any{"modelFamily": modelFamily},
		)
		return
	}

	taskType := strings.ToLower(strings.TrimSpace(req.TaskType))
	if taskType != "" && taskType != "all" && !isValidRecommendationTaskType(taskType) {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			fmt.Sprintf("invalid taskType %q: must be one of coding, extraction, review, agent_skill, general", taskType),
			map[string]any{"taskType": taskType},
		)
		return
	}

	// Resolve prompt text locally (zero egress, works for local-only, redacted, and shareable projects).
	promptText := req.Prompt
	if strings.TrimSpace(promptText) == "" {
		projectID := strings.TrimSpace(req.ProjectID)
		versionID := strings.TrimSpace(req.VersionID)
		if projectID == "" || versionID == "" {
			writeError(
				w,
				r,
				http.StatusBadRequest,
				CodeValidationError,
				"prompt text is required, or provide both projectId and versionId",
				nil,
			)
			return
		}
		if s.deps.Store == nil {
			writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
			return
		}

		_, files, entries, err := s.loadProjectVersionFiles(r.Context(), projectID, versionID)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}

		_, resolvedText, err := resolveVersionFileText(files, entries, req.FilePath)
		if err != nil {
			if errors.Is(err, errPlacementInvalidInput) {
				writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), nil)
				return
			}
			mapDomainError(w, r, err)
			return
		}
		promptText = resolvedText
	}

	if strings.TrimSpace(promptText) == "" {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			"resolved prompt text must not be empty",
			nil,
		)
		return
	}

	bundle, _, err := s.loadVerifiedRecommendationBundle()
	if err != nil {
		writeError(
			w,
			r,
			http.StatusInternalServerError,
			CodeInternalError,
			"failed to verify recommendation bundle: "+err.Error(),
			nil,
		)
		return
	}

	report, err := analyse.MatchPromptRecommendations(
		bundle,
		analyse.BuiltinRecommendationPublicKey(),
		promptText,
		modelFamily,
		taskType,
	)
	if err != nil {
		writeError(
			w,
			r,
			http.StatusInternalServerError,
			CodeInternalError,
			"failed to match prompt recommendations: "+err.Error(),
			nil,
		)
		return
	}

	if report.Matches == nil {
		report.Matches = []analyse.RecommendationMatch{}
	}
	for i := range report.Matches {
		if report.Matches[i].MatchedSignals == nil {
			report.Matches[i].MatchedSignals = []string{}
		}
		if report.Matches[i].Pattern.ModelFamilies == nil {
			report.Matches[i].Pattern.ModelFamilies = []string{}
		}
		if report.Matches[i].Pattern.TaskTypes == nil {
			report.Matches[i].Pattern.TaskTypes = []string{}
		}
	}

	writeJSON(w, http.StatusOK, report)
}

// POST /api/recommendations/refresh
func (s *Server) handleRefreshRecommendationFeed(w http.ResponseWriter, r *http.Request) {
	var req RefreshRecommendationsRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid recommendation refresh payload: "+err.Error(), nil)
		return
	}

	cfg := s.readPrivacyConfig()

	gate := s.deps.Gate
	if gate == nil {
		gate = egress.NewGate(s.deps.Store, nil, nil)
	}

	pubKey := analyse.BuiltinRecommendationPublicKey()
	bundle, err := analyse.FetchOptInRecommendationFeed(r.Context(), gate, analyse.RecommendationFeedConfig{
		FeedURL:                req.FeedURL,
		ModelFamily:            req.ModelFamily,
		TaskType:               req.TaskType,
		OptInEnabled:           cfg.CommunityFeedEnabled,
		AuthorConfirmedConsent: req.AuthorConfirmedConsent,
		PublicKey:              pubKey,
	})
	if err != nil {
		mapRecommendationRefreshError(w, r, err)
		return
	}

	if strings.TrimSpace(s.deps.DataDir) != "" {
		raw, err := json.MarshalIndent(bundle, "", "  ")
		if err != nil {
			writeError(w, r, http.StatusInternalServerError, CodeInternalError, "failed to serialize verified recommendation bundle: "+err.Error(), nil)
			return
		}
		cachePath := filepath.Join(s.deps.DataDir, communityRecommendationsFileName)
		s.cfgMu.Lock()
		writeErr := osx.WriteFileAtomic0600(cachePath, raw)
		s.cfgMu.Unlock()
		if writeErr != nil {
			writeError(w, r, http.StatusInternalServerError, CodeInternalError, "failed to persist verified recommendation bundle: "+writeErr.Error(), nil)
			return
		}
	}

	writeJSON(w, http.StatusOK, recommendationBundleToDTO(bundle, recommendationSourceCachedFeed, bundle.Patterns))
}

func mapRecommendationRefreshError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, egress.ErrCommunityFeedDisabled):
		writeError(w, r, http.StatusForbidden, CodeCommunityFeedDisabled, err.Error(), nil)
	case errors.Is(err, egress.ErrConsentRequired):
		writeError(w, r, http.StatusForbidden, CodeConsentRequired, err.Error(), nil)
	case errors.Is(err, egress.ErrEgressDenied):
		writeError(w, r, http.StatusForbidden, CodeEgressDenied, err.Error(), nil)
	case errors.Is(err, analyse.ErrInvalidFeedURL), errors.Is(err, analyse.ErrInvalidFeedQueryParam):
		writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), nil)
	case errors.Is(err, analyse.ErrInvalidBundleSignature),
		errors.Is(err, analyse.ErrUnsafeRecommendationContent),
		errors.Is(err, analyse.ErrInsufficientKAnonymity),
		errors.Is(err, analyse.ErrFeedRedirectRefused),
		errors.Is(err, analyse.ErrFeedResponseTooLarge),
		errors.Is(err, analyse.ErrFeedDecodeFailed):
		writeError(w, r, http.StatusUnprocessableEntity, CodeValidationError, err.Error(), nil)
	case errors.Is(err, analyse.ErrFeedHTTPStatus):
		writeError(w, r, http.StatusBadGateway, CodeInternalError, err.Error(), nil)
	default:
		mapDomainError(w, r, err)
	}
}

func isValidRecommendationModelFamily(v string) bool {
	switch v {
	case "claude", "openai", "gemini", "all":
		return true
	default:
		return false
	}
}

func isValidRecommendationTaskType(v string) bool {
	switch v {
	case "coding", "extraction", "review", "agent_skill", "general":
		return true
	default:
		return false
	}
}

func filterRecommendationPatterns(
	patterns []analyse.RecommendationPattern,
	modelFamily string,
	taskType string,
) []analyse.RecommendationPattern {
	out := make([]analyse.RecommendationPattern, 0, len(patterns))
	for _, pat := range patterns {
		if modelFamily != "" && modelFamily != "all" {
			matchedModel := false
			for _, mf := range pat.ModelFamilies {
				norm := strings.ToLower(strings.TrimSpace(mf))
				if norm == "all" || norm == modelFamily {
					matchedModel = true
					break
				}
			}
			if !matchedModel {
				continue
			}
		}
		if taskType != "" {
			matchedTask := false
			for _, tt := range pat.TaskTypes {
				if strings.ToLower(strings.TrimSpace(tt)) == taskType {
					matchedTask = true
					break
				}
			}
			if !matchedTask {
				continue
			}
		}
		out = append(out, normalizeRecommendationPatternSlices(pat))
	}
	return out
}

func normalizeRecommendationPatternSlices(pat analyse.RecommendationPattern) analyse.RecommendationPattern {
	if pat.ModelFamilies == nil {
		pat.ModelFamilies = []string{}
	} else {
		pat.ModelFamilies = append([]string(nil), pat.ModelFamilies...)
	}
	if pat.TaskTypes == nil {
		pat.TaskTypes = []string{}
	} else {
		pat.TaskTypes = append([]string(nil), pat.TaskTypes...)
	}
	return pat
}

func recommendationBundleToDTO(
	bundle analyse.SignedRecommendationBundle,
	source string,
	patterns []analyse.RecommendationPattern,
) RecommendationBundleResponseDTO {
	normalized := make([]analyse.RecommendationPattern, 0, len(patterns))
	for _, p := range patterns {
		normalized = append(normalized, normalizeRecommendationPatternSlices(p))
	}
	return RecommendationBundleResponseDTO{
		BundleVersion:     bundle.BundleVersion,
		PublishedAt:       bundle.PublishedAt,
		Issuer:            bundle.Issuer,
		KeyID:             bundle.KeyID,
		MinKAnonymity:     bundle.MinKAnonymity,
		SignatureVerified: true,
		PayloadSHA256:     bundle.PayloadSHA256,
		Source:            source,
		PatternCount:      len(normalized),
		Patterns:          normalized,
	}
}
