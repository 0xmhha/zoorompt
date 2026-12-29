package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	// DefaultSponsorshipURL is the static, allow-listed, tracker-free CoffeeWithMe URL (F-54).
	DefaultSponsorshipURL = "https://buymeacoffee.com/zoorompt"

	// CodeContributionDisabled is returned when opt-in contribution is disabled (D-24, Row 25).
	CodeContributionDisabled = egress.CodeContributionDisabled

	privacyConfigFileName    = "privacy_config.json"
	defaultRedactorVersion   = "local-redactor-v1"
	contributionSchemaVer    = "1"
	contributionDestination  = "zoorompt-contribution"
	defaultReceiptListLimit  = 100
	maxReceiptListLimit      = 500
)

var allowedSponsorshipHosts = map[string]bool{
	"buymeacoffee.com": true,
	"coff.ee":          true,
	"ko-fi.com":        true,
	"github.com":       true,
}

// PrivacyConfigDTO controls opt-in community features (F-53, D-24) and enterprise sponsorship hiding (F-54).
// Persisted atomically with mode 0600 to <DataDir>/privacy_config.json (never SQL UPDATE).
type PrivacyConfigDTO struct {
	OptInContributionEnabled bool   `json:"optInContributionEnabled"` // STRICTLY default: false (D-24)
	CommunityFeedEnabled     bool   `json:"communityFeedEnabled"`     // STRICTLY default: false
	HideSponsorshipLinks     bool   `json:"hideSponsorshipLinks"`     // F-54 enterprise toggle (default: false)
	SponsorshipURL           string `json:"sponsorshipUrl"`           // static allow-listed HTTPS CoffeeWithMe URL
	UpdatedAt                string `json:"updatedAt"`
}

// UpdatePrivacyConfigRequest updates one or more privacy/enterprise toggles.
type UpdatePrivacyConfigRequest struct {
	OptInContributionEnabled *bool `json:"optInContributionEnabled,omitempty"`
	CommunityFeedEnabled     *bool `json:"communityFeedEnabled,omitempty"`
	HideSponsorshipLinks     *bool `json:"hideSponsorshipLinks,omitempty"`
}

// ContributionPreviewRequest asks the host to build an anonymized, secret-scanned preview payload
// whose exact SHA-256 digest the author must explicitly confirm before submission (F-53, D-24, RT-11).
type ContributionPreviewRequest struct {
	SourceKind   string `json:"sourceKind"`            // "experiment" | "placement_sweep" | "feedback" | "rule_evidence"
	SourceID     string `json:"sourceId"`              // ID or "general" for feedback
	ProjectID    string `json:"projectId,omitempty"`   // optional project context for D-10f class derivation
	FeedbackNote string `json:"feedbackNote,omitempty"`
	Category     string `json:"category,omitempty"`    // "ux" | "bug" | "feature" | "benchmark"
}

// ContributionPreviewDTO contains the exact canonical payload bytes and SHA-256 digest to be consented.
type ContributionPreviewDTO struct {
	SourceKind       string `json:"sourceKind"`
	SourceID         string `json:"sourceId"`
	DataClass        string `json:"dataClass"`        // "shareable" | "redacted"
	Redacted         bool   `json:"redacted"`
	RedactorVersion  string `json:"redactorVersion,omitempty"`
	PayloadJSON      string `json:"payloadJson"`      // exact canonical bytes to be consented
	PayloadSHA256    string `json:"payloadSha256"`    // lowercase 64-hex SHA-256 of PayloadJSON
	ByteSize         int    `json:"byteSize"`
	SecretScanPassed bool   `json:"secretScanPassed"`
}

// ContributionSubmitRequest binds an explicit per-submission author confirmation to the exact
// previewed payload SHA-256 digest (RT-11 bait-and-switch defense).
type ContributionSubmitRequest struct {
	SourceKind             string `json:"sourceKind"`
	SourceID               string `json:"sourceId"`
	ProjectID              string `json:"projectId,omitempty"`
	FeedbackNote           string `json:"feedbackNote,omitempty"`
	Category               string `json:"category,omitempty"`
	AuthorConfirmedConsent bool   `json:"authorConfirmedConsent"`
	ConsentPayloadSHA256   string `json:"consentPayloadSha256"`
}

// ContributionReceiptDTO represents an immutable append-only receipt in contribution_receipts.
type ContributionReceiptDTO struct {
	ID                 string `json:"id"`
	SourceKind         string `json:"sourceKind"`
	SourceID           string `json:"sourceId"`
	DataClass          string `json:"dataClass"`
	RedactorVersion    string `json:"redactorVersion"`
	PayloadSHA256      string `json:"payloadSha256"`
	ConsentConfirmedAt string `json:"consentConfirmedAt"`
	Destination        string `json:"destination"`
	RemoteReceiptID    string `json:"remoteReceiptId"`
	SummaryJSON        string `json:"summaryJson"`
	CreatedAt          string `json:"createdAt"`
}

// ContributionReceiptListResponse wraps the list of append-only contribution receipts.
type ContributionReceiptListResponse struct {
	Items []ContributionReceiptDTO `json:"items"`
}

// ValidateSponsorshipURL enforces F-54 static allow-listed HTTPS sponsorship links with zero query trackers.
func ValidateSponsorshipURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return errors.New("sponsorship URL must not be empty")
	}
	if trimmed != raw || strings.ContainsAny(raw, " \t\r\n") {
		return errors.New("sponsorship URL must not contain whitespace")
	}
	if strings.Contains(raw, "?") || strings.Contains(raw, "#") {
		return errors.New("sponsorship URL must not contain query parameters or fragments")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid sponsorship URL: %w", err)
	}
	if strings.ToLower(u.Scheme) != "https" {
		return fmt.Errorf("sponsorship URL must use https scheme, got %q", u.Scheme)
	}
	if u.User != nil {
		return errors.New("sponsorship URL must not contain userinfo")
	}
	if u.Port() != "" {
		return errors.New("sponsorship URL must not specify an explicit port")
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return errors.New("sponsorship URL must not contain query parameters or fragments")
	}
	host := strings.ToLower(u.Hostname())
	if !allowedSponsorshipHosts[host] {
		return fmt.Errorf("sponsorship URL host %q is not allow-listed", host)
	}
	return nil
}

func defaultPrivacyConfig() PrivacyConfigDTO {
	return PrivacyConfigDTO{
		OptInContributionEnabled: false,
		CommunityFeedEnabled:     false,
		HideSponsorshipLinks:     false,
		SponsorshipURL:           DefaultSponsorshipURL,
		UpdatedAt:                "",
	}
}

// readPrivacyConfig loads <DataDir>/privacy_config.json and strictly defaults all opt-in flags to false (D-24).
func (s *Server) readPrivacyConfig() PrivacyConfigDTO {
	def := defaultPrivacyConfig()
	if strings.TrimSpace(s.deps.DataDir) == "" {
		return def
	}

	s.cfgMu.RLock()
	raw, err := os.ReadFile(filepath.Join(s.deps.DataDir, privacyConfigFileName))
	s.cfgMu.RUnlock()
	if err != nil {
		return def
	}

	var cfg PrivacyConfigDTO
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return def
	}
	if err := ValidateSponsorshipURL(cfg.SponsorshipURL); err != nil {
		cfg.SponsorshipURL = DefaultSponsorshipURL
	}
	return cfg
}

func (s *Server) writePrivacyConfig(cfg PrivacyConfigDTO) error {
	if err := ValidateSponsorshipURL(cfg.SponsorshipURL); err != nil {
		return err
	}
	if strings.TrimSpace(s.deps.DataDir) == "" {
		return nil
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	return osx.WriteFileAtomic0600(filepath.Join(s.deps.DataDir, privacyConfigFileName), raw)
}

func (s *Server) contributionNowRFC3339() string {
	if s.clock != nil {
		return s.clock().UTC().Format(time.RFC3339)
	}
	return time.Now().UTC().Format(time.RFC3339)
}

func (s *Server) contributionAppVersion() string {
	if strings.TrimSpace(s.deps.Version) != "" {
		return s.deps.Version
	}
	return defaultVersion
}

// GET /api/privacy/config
func (s *Server) handleGetPrivacyConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.readPrivacyConfig())
}

// PUT /api/privacy/config
func (s *Server) handlePutPrivacyConfig(w http.ResponseWriter, r *http.Request) {
	var req UpdatePrivacyConfigRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid privacy config payload: "+err.Error(), nil)
		return
	}

	cfg := s.readPrivacyConfig()
	if req.OptInContributionEnabled != nil {
		cfg.OptInContributionEnabled = *req.OptInContributionEnabled
	}
	if req.CommunityFeedEnabled != nil {
		cfg.CommunityFeedEnabled = *req.CommunityFeedEnabled
	}
	if req.HideSponsorshipLinks != nil {
		cfg.HideSponsorshipLinks = *req.HideSponsorshipLinks
	}
	cfg.SponsorshipURL = DefaultSponsorshipURL
	cfg.UpdatedAt = s.contributionNowRFC3339()

	if err := s.writePrivacyConfig(cfg); err != nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "failed to persist privacy config: "+err.Error(), nil)
		return
	}

	if s.deps.Store != nil {
		_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
			Actor:       "author",
			Action:      "privacy.config.update",
			Target:      "privacy_config",
			Destination: "local",
			DataClass:   string(store.ClassShareable),
			Outcome: fmt.Sprintf("updated:contribution=%t,feed=%t,hide_sponsorship=%t",
				cfg.OptInContributionEnabled, cfg.CommunityFeedEnabled, cfg.HideSponsorshipLinks),
		})
	}

	writeJSON(w, http.StatusOK, cfg)
}

type versionedRedactor interface {
	RedactorVersion() string
}

func redactorVersionOf(r egress.Redactor) string {
	if r == nil {
		return ""
	}
	if vr, ok := r.(versionedRedactor); ok {
		if v := strings.TrimSpace(vr.RedactorVersion()); v != "" {
			return v
		}
	}
	return defaultRedactorVersion
}

type normalizedContributionInput struct {
	SourceKind   string
	SourceID     string
	ProjectID    string
	FeedbackNote string
	Category     string
}

func normalizeContributionInput(sourceKind, sourceID, projectID, feedbackNote, category string) (normalizedContributionInput, error) {
	in := normalizedContributionInput{
		SourceKind:   strings.TrimSpace(sourceKind),
		SourceID:     strings.TrimSpace(sourceID),
		ProjectID:    strings.TrimSpace(projectID),
		FeedbackNote: strings.TrimSpace(feedbackNote),
		Category:     strings.TrimSpace(category),
	}

	switch in.SourceKind {
	case "experiment", "placement_sweep", "feedback", "rule_evidence":
	default:
		return normalizedContributionInput{}, fmt.Errorf("invalid sourceKind %q: must be one of experiment, placement_sweep, feedback, rule_evidence", in.SourceKind)
	}

	if in.SourceKind == "feedback" {
		if in.SourceID == "" {
			in.SourceID = "general"
		}
	} else if in.SourceID == "" {
		return normalizedContributionInput{}, fmt.Errorf("sourceId is required for sourceKind %q", in.SourceKind)
	}

	if in.Category != "" {
		switch in.Category {
		case "ux", "bug", "feature", "benchmark":
		default:
			return normalizedContributionInput{}, fmt.Errorf("invalid category %q: must be one of ux, bug, feature, benchmark", in.Category)
		}
	}

	return in, nil
}

type contributionFeedbackPayload struct {
	SchemaVersion string `json:"schemaVersion"`
	SourceKind    string `json:"sourceKind"`
	SourceID      string `json:"sourceId"`
	Category      string `json:"category,omitempty"`
	FeedbackNote  string `json:"feedbackNote,omitempty"`
	AppVersion    string `json:"appVersion"`
}

type contributionVerdictSummary struct {
	GraderID    string  `json:"graderId"`
	KA          int     `json:"kA"`
	NA          int     `json:"nA"`
	KB          int     `json:"kB"`
	NB          int     `json:"nB"`
	EnvFailures int     `json:"envFailures"`
	Result      string  `json:"result"`
	FisherP     float64 `json:"fisherP"`
}

type contributionExperimentPayload struct {
	SchemaVersion string                       `json:"schemaVersion"`
	SourceKind    string                       `json:"sourceKind"`
	SourceID      string                       `json:"sourceId"`
	Status        string                       `json:"status"`
	CaseCount     int                          `json:"caseCount"`
	RunsPerCase   int                          `json:"runsPerCase"`
	Verdicts      []contributionVerdictSummary `json:"verdicts"`
	Category      string                       `json:"category,omitempty"`
	FeedbackNote  string                       `json:"feedbackNote,omitempty"`
	AppVersion    string                       `json:"appVersion"`
}

type contributionPlacementSweepPayload struct {
	SchemaVersion    string  `json:"schemaVersion"`
	SourceKind       string  `json:"sourceKind"`
	SourceID         string  `json:"sourceId"`
	TargetRole       string  `json:"targetRole"`
	Status           string  `json:"status"`
	SensitivityScore float64 `json:"sensitivityScore"`
	LITMDelta        float64 `json:"litmDelta"`
	RecommendedPos   string  `json:"recommendedPos"`
	Category         string  `json:"category,omitempty"`
	FeedbackNote     string  `json:"feedbackNote,omitempty"`
	AppVersion       string  `json:"appVersion"`
}

type contributionRuleEvidencePayload struct {
	SchemaVersion    string `json:"schemaVersion"`
	SourceKind       string `json:"sourceKind"`
	SourceID         string `json:"sourceId"`
	PluginID         string `json:"pluginId"`
	PluginVersionRef string `json:"pluginVersionRef"`
	RuleID           string `json:"ruleId"`
	SupportedArm     string `json:"supportedArm"`
	Direction        string `json:"direction"`
	Category         string `json:"category,omitempty"`
	FeedbackNote     string `json:"feedbackNote,omitempty"`
	AppVersion       string `json:"appVersion"`
}

// resolveContribution derives the effective D-10f DataClass and builds the deterministic canonical
// anonymized JSON payload (zero local filesystem paths, zero raw secrets).
func (s *Server) resolveContribution(ctx context.Context, in normalizedContributionInput) (store.DataClass, []byte, error) {
	appVer := s.contributionAppVersion()

	switch in.SourceKind {
	case "feedback":
		effClass := store.ClassShareable
		if in.ProjectID != "" {
			if s.deps.Store == nil {
				return store.ClassLocalOnly, nil, errors.New("store unavailable for project data class derivation")
			}
			proj, err := s.deps.Store.GetProject(ctx, in.ProjectID)
			if err != nil {
				return store.ClassLocalOnly, nil, err
			}
			effClass = proj.DataClass
		}
		if effClass == store.ClassLocalOnly {
			return store.ClassLocalOnly, nil, nil
		}
		raw, err := json.Marshal(contributionFeedbackPayload{
			SchemaVersion: contributionSchemaVer,
			SourceKind:    in.SourceKind,
			SourceID:      in.SourceID,
			Category:      in.Category,
			FeedbackNote:  in.FeedbackNote,
			AppVersion:    appVer,
		})
		return effClass, raw, err

	case "experiment":
		if s.deps.Store == nil {
			return store.ClassLocalOnly, nil, errors.New("store unavailable for experiment contribution")
		}
		exp, state, cases, err := s.deps.Store.GetExperiment(ctx, in.SourceID)
		if err != nil {
			return store.ClassLocalOnly, nil, err
		}
		effClass, err := s.deps.Store.EffectiveExperimentClass(ctx, exp.ID)
		if err != nil {
			return store.ClassLocalOnly, nil, err
		}
		if in.ProjectID != "" && in.ProjectID != exp.ProjectID {
			proj, err := s.deps.Store.GetProject(ctx, in.ProjectID)
			if err != nil {
				return store.ClassLocalOnly, nil, err
			}
			effClass = store.MaxClass(effClass, proj.DataClass)
		}
		if effClass == store.ClassLocalOnly {
			return store.ClassLocalOnly, nil, nil
		}
		verdicts, err := s.deps.Store.ListExperimentVerdicts(ctx, exp.ID)
		if err != nil {
			return store.ClassLocalOnly, nil, err
		}
		vSummaries := make([]contributionVerdictSummary, 0, len(verdicts))
		for _, v := range verdicts {
			vSummaries = append(vSummaries, contributionVerdictSummary{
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
		raw, err := json.Marshal(contributionExperimentPayload{
			SchemaVersion: contributionSchemaVer,
			SourceKind:    in.SourceKind,
			SourceID:      exp.ID,
			Status:        state.Status,
			CaseCount:     len(cases),
			RunsPerCase:   exp.RunsPerCase,
			Verdicts:      vSummaries,
			Category:      in.Category,
			FeedbackNote:  in.FeedbackNote,
			AppVersion:    appVer,
		})
		return effClass, raw, err

	case "placement_sweep":
		if s.deps.Store == nil {
			return store.ClassLocalOnly, nil, errors.New("store unavailable for placement sweep contribution")
		}
		sweep, err := s.deps.Store.GetPlacementSweep(ctx, in.SourceID)
		if err != nil {
			return store.ClassLocalOnly, nil, err
		}
		proj, err := s.deps.Store.GetProject(ctx, sweep.ProjectID)
		if err != nil {
			return store.ClassLocalOnly, nil, err
		}
		verCls, err := s.deps.Store.EffectiveVersionClass(ctx, sweep.BaseVersionID)
		if err != nil {
			return store.ClassLocalOnly, nil, err
		}
		effClass := store.MaxClass(proj.DataClass, verCls)
		if in.ProjectID != "" && in.ProjectID != sweep.ProjectID {
			extraProj, err := s.deps.Store.GetProject(ctx, in.ProjectID)
			if err != nil {
				return store.ClassLocalOnly, nil, err
			}
			effClass = store.MaxClass(effClass, extraProj.DataClass)
		}
		if effClass == store.ClassLocalOnly {
			return store.ClassLocalOnly, nil, nil
		}
		raw, err := json.Marshal(contributionPlacementSweepPayload{
			SchemaVersion:    contributionSchemaVer,
			SourceKind:       in.SourceKind,
			SourceID:         sweep.ID,
			TargetRole:       sweep.TargetRole,
			Status:           sweep.Status,
			SensitivityScore: sweep.SensitivityScore,
			LITMDelta:        sweep.LITMDelta,
			RecommendedPos:   sweep.RecommendedPos,
			Category:         in.Category,
			FeedbackNote:     in.FeedbackNote,
			AppVersion:       appVer,
		})
		return effClass, raw, err

	case "rule_evidence":
		if s.deps.Store == nil {
			return store.ClassLocalOnly, nil, errors.New("store unavailable for rule evidence contribution")
		}
		ev, err := s.deps.Store.GetRuleEvidence(ctx, in.SourceID)
		if err != nil {
			return store.ClassLocalOnly, nil, err
		}
		effClass, err := s.deps.Store.EffectiveRuleEvidenceClass(ctx, ev.ID)
		if err != nil {
			return store.ClassLocalOnly, nil, err
		}
		if in.ProjectID != "" {
			proj, err := s.deps.Store.GetProject(ctx, in.ProjectID)
			if err != nil {
				return store.ClassLocalOnly, nil, err
			}
			effClass = store.MaxClass(effClass, proj.DataClass)
		}
		if effClass == store.ClassLocalOnly {
			return store.ClassLocalOnly, nil, nil
		}
		raw, err := json.Marshal(contributionRuleEvidencePayload{
			SchemaVersion:    contributionSchemaVer,
			SourceKind:       in.SourceKind,
			SourceID:         ev.ID,
			PluginID:         ev.PluginID,
			PluginVersionRef: ev.PluginVersionRef,
			RuleID:           ev.RuleID,
			SupportedArm:     ev.SupportedArm,
			Direction:        ev.Direction,
			Category:         in.Category,
			FeedbackNote:     in.FeedbackNote,
			AppVersion:       appVer,
		})
		return effClass, raw, err

	default:
		return store.ClassLocalOnly, nil, fmt.Errorf("unsupported sourceKind %q", in.SourceKind)
	}
}

func uniqueSecretRuleIDs(findings []egress.SecretFinding) []string {
	seen := make(map[string]struct{}, len(findings))
	ids := make([]string, 0, len(findings))
	for _, f := range findings {
		if _, ok := seen[f.RuleID]; ok {
			continue
		}
		seen[f.RuleID] = struct{}{}
		ids = append(ids, f.RuleID)
	}
	return ids
}

func sha256HexLower(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// POST /api/contributions/preview
func (s *Server) handlePreviewContribution(w http.ResponseWriter, r *http.Request) {
	var req ContributionPreviewRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid contribution preview payload: "+err.Error(), nil)
		return
	}

	in, err := normalizeContributionInput(req.SourceKind, req.SourceID, req.ProjectID, req.FeedbackNote, req.Category)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), nil)
		return
	}

	effClass, rawBytes, err := s.resolveContribution(r.Context(), in)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	target := in.SourceKind + ":" + in.SourceID

	// Hard-block local-only immediately with zero preview generated (D-10c, D-24, RT-11).
	if effClass == store.ClassLocalOnly {
		if s.deps.Store != nil {
			_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
				Actor:       "author",
				Action:      "contribution.preview",
				Target:      target,
				Destination: contributionDestination,
				DataClass:   string(effClass),
				Outcome:     "deny:" + CodeEgressDenied,
			})
		}
		writeError(w, r, http.StatusForbidden, CodeEgressDenied,
			"local-only data is unconditionally forbidden from contribution preview and submission (D-10c, D-24)", nil)
		return
	}

	finalBytes := rawBytes
	redacted := false
	redactorVersion := ""

	if effClass == store.ClassRedacted {
		if s.deps.Gate == nil || s.deps.Gate.Redactor == nil {
			if s.deps.Store != nil {
				_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
					Actor:       "author",
					Action:      "contribution.preview",
					Target:      target,
					Destination: contributionDestination,
					DataClass:   string(effClass),
					Outcome:     "deny:" + CodeRedactionFailed + ":no_redactor",
				})
			}
			writeError(w, r, http.StatusForbidden, CodeRedactionFailed,
				"redaction failed (fail-closed, D-12): no local redactor plugin configured", nil)
			return
		}
		redactedBytes, rErr := s.deps.Gate.Redactor.Redact(r.Context(), "application/json", rawBytes)
		if rErr != nil || len(redactedBytes) == 0 {
			if s.deps.Store != nil {
				_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
					Actor:       "author",
					Action:      "contribution.preview",
					Target:      target,
					Destination: contributionDestination,
					DataClass:   string(effClass),
					Outcome:     "deny:" + CodeRedactionFailed,
				})
			}
			writeError(w, r, http.StatusForbidden, CodeRedactionFailed,
				"redaction failed (fail-closed, D-12): local redactor rejected payload", nil)
			return
		}
		finalBytes = redactedBytes
		redacted = true
		redactorVersion = redactorVersionOf(s.deps.Gate.Redactor)
	}

	// INF-15 secret scan on final bytes — NEVER echo matched secret content (N-08).
	if findings := egress.ScanSecrets(finalBytes); len(findings) > 0 {
		ruleIDs := uniqueSecretRuleIDs(findings)
		if s.deps.Store != nil {
			_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
				Actor:       "author",
				Action:      "contribution.preview",
				Target:      target,
				Destination: contributionDestination,
				DataClass:   string(effClass),
				Outcome:     "deny:" + CodeSecretDetected + ":" + strings.Join(ruleIDs, ","),
			})
		}
		writeError(w, r, http.StatusForbidden, CodeSecretDetected,
			fmt.Sprintf("potential live secret detected in outbound payload (INF-15): matched rules [%s]", strings.Join(ruleIDs, ", ")),
			map[string]any{"matchedRules": ruleIDs},
		)
		return
	}

	writeJSON(w, http.StatusOK, ContributionPreviewDTO{
		SourceKind:       in.SourceKind,
		SourceID:         in.SourceID,
		DataClass:        string(effClass),
		Redacted:         redacted,
		RedactorVersion:  redactorVersion,
		PayloadJSON:      string(finalBytes),
		PayloadSHA256:    sha256HexLower(finalBytes),
		ByteSize:         len(finalBytes),
		SecretScanPassed: true,
	})
}

// POST /api/contributions/submit
func (s *Server) handleSubmitContribution(w http.ResponseWriter, r *http.Request) {
	var req ContributionSubmitRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid contribution submit payload: "+err.Error(), nil)
		return
	}

	in, err := normalizeContributionInput(req.SourceKind, req.SourceID, req.ProjectID, req.FeedbackNote, req.Category)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), nil)
		return
	}

	cfg := s.readPrivacyConfig()

	effClass, rawBytes, err := s.resolveContribution(r.Context(), in)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	gate := s.deps.Gate
	if gate == nil {
		gate = egress.NewGate(s.deps.Store, nil, nil)
	}

	consentSHA := strings.TrimSpace(req.ConsentPayloadSHA256)
	consentConfirmed := req.AuthorConfirmedConsent && consentSHA != ""

	prep, err := gate.Prepare(r.Context(), egress.Request{
		Actor:                    "author",
		Target:                   in.SourceKind + ":" + in.SourceID,
		Destination:              contributionDestination,
		DestKind:                 egress.DestContribution,
		Purpose:                  egress.PurposeContribute,
		DataClass:                effClass,
		ContributionOptInEnabled: cfg.OptInContributionEnabled,
		AuthorConfirmedConsent:   consentConfirmed,
		ConsentPayloadSHA256:     consentSHA,
		ContentType:              "application/json",
	}, rawBytes)
	if err != nil {
		switch {
		case errors.Is(err, egress.ErrContributionDisabled):
			writeError(w, r, http.StatusForbidden, CodeContributionDisabled, err.Error(), nil)
		case errors.Is(err, egress.ErrEgressDenied):
			writeError(w, r, http.StatusForbidden, CodeEgressDenied, err.Error(), nil)
		case errors.Is(err, egress.ErrRedactionFailed):
			writeError(w, r, http.StatusForbidden, CodeRedactionFailed, err.Error(), nil)
		case errors.Is(err, egress.ErrSecretDetected):
			writeError(w, r, http.StatusForbidden, CodeSecretDetected, err.Error(), nil)
		case errors.Is(err, egress.ErrConsentPayloadMismatch), errors.Is(err, egress.ErrConsentRequired):
			writeError(w, r, http.StatusForbidden, CodeConsentRequired, err.Error(), nil)
		default:
			mapDomainError(w, r, err)
		}
		return
	}

	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store unavailable for persisting contribution receipt", nil)
		return
	}

	receiptID := store.NewULID()
	prefix := receiptID
	if len(prefix) > 12 {
		prefix = prefix[:12]
	}
	now := s.contributionNowRFC3339()

	redactorVersion := ""
	if prep.Redacted {
		redactorVersion = redactorVersionOf(gate.Redactor)
	}

	rec, err := s.deps.Store.AppendContributionReceipt(r.Context(), store.ContributionReceiptRecord{
		ID:                 receiptID,
		SourceKind:         in.SourceKind,
		SourceID:           in.SourceID,
		DataClass:          effClass,
		RedactorVersion:    redactorVersion,
		PayloadSHA256:      sha256HexLower(prep.Payload),
		ConsentConfirmedAt: now,
		Destination:        string(egress.DestContribution),
		RemoteReceiptID:    "local-receipt:" + prefix,
		SummaryJSON:        string(prep.Payload),
		CreatedAt:          now,
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, contributionReceiptToDTO(rec))
}

// GET /api/contributions/receipts
func (s *Server) handleListContributionReceipts(w http.ResponseWriter, r *http.Request) {
	limit := defaultReceiptListLimit
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		n, err := strconv.Atoi(rawLimit)
		if err != nil || n <= 0 {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "limit must be a positive integer", nil)
			return
		}
		if n > maxReceiptListLimit {
			n = maxReceiptListLimit
		}
		limit = n
	}

	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, ContributionReceiptListResponse{Items: []ContributionReceiptDTO{}})
		return
	}

	recs, err := s.deps.Store.ListContributionReceipts(r.Context(), limit)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	items := make([]ContributionReceiptDTO, 0, len(recs))
	for _, rec := range recs {
		items = append(items, contributionReceiptToDTO(rec))
	}
	writeJSON(w, http.StatusOK, ContributionReceiptListResponse{Items: items})
}

func contributionReceiptToDTO(rec store.ContributionReceiptRecord) ContributionReceiptDTO {
	return ContributionReceiptDTO{
		ID:                 rec.ID,
		SourceKind:         rec.SourceKind,
		SourceID:           rec.SourceID,
		DataClass:          string(rec.DataClass),
		RedactorVersion:    rec.RedactorVersion,
		PayloadSHA256:      rec.PayloadSHA256,
		ConsentConfirmedAt: rec.ConsentConfirmedAt,
		Destination:        rec.Destination,
		RemoteReceiptID:    rec.RemoteReceiptID,
		SummaryJSON:        rec.SummaryJSON,
		CreatedAt:          rec.CreatedAt,
	}
}
