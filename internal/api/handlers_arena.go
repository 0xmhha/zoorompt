package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	arenaDefaultAttemptLimit = 50
	arenaMaxAttemptLimit     = 200
)

// ArenaSampleRunRequest is the request payload for
// POST /api/arena/challenges/{challengeId}/sample-run (F-58).
type ArenaSampleRunRequest struct {
	Prompt string `json:"prompt"`
}

// ArenaSubmitHTTPRequest is the request payload for
// POST /api/arena/challenges/{challengeId}/submit (F-58).
type ArenaSubmitHTTPRequest struct {
	Prompt        string `json:"prompt"`
	RunnerKind    string `json:"runnerKind,omitempty"`
	EnvironmentID string `json:"environmentId,omitempty"`
	VersionID     string `json:"versionId,omitempty"`
	ExperimentID  string `json:"experimentId,omitempty"`
}

// ArenaAttemptListResponseDTO is returned by GET /api/arena/attempts (F-58).
type ArenaAttemptListResponseDTO struct {
	Items []store.ChallengeAttemptRecord `json:"items"`
}

// ArenaVerificationReportJSONDTO is returned by GET /api/arena/report?format=json (F-58).
type ArenaVerificationReportJSONDTO struct {
	GeneratedAt string                         `json:"generatedAt"`
	Overview    grade.ArenaOverview            `json:"overview"`
	Attempts    []store.ChallengeAttemptRecord `json:"attempts"`
}

func isValidArenaTier(tier string) bool {
	switch tier {
	case grade.ArenaTierBronze,
		grade.ArenaTierSilver,
		grade.ArenaTierGold,
		grade.ArenaTierPlatinum,
		grade.ArenaTierMaster:
		return true
	default:
		return false
	}
}

func normalizeArenaChallengePublic(ch grade.ArenaChallengePublic) grade.ArenaChallengePublic {
	if ch.Hints == nil {
		ch.Hints = []string{}
	}
	if ch.SampleCases == nil {
		ch.SampleCases = []grade.ArenaSampleCase{}
	}
	return ch
}

func normalizeArenaOverview(ov grade.ArenaOverview) grade.ArenaOverview {
	if ov.Challenges == nil {
		ov.Challenges = []grade.ArenaChallengePublic{}
	} else {
		for i := range ov.Challenges {
			ov.Challenges[i] = normalizeArenaChallengePublic(ov.Challenges[i])
		}
	}
	if ov.Progress == nil {
		ov.Progress = []grade.ArenaChallengeProgress{}
	} else {
		for i := range ov.Progress {
			ov.Progress[i].Challenge = normalizeArenaChallengePublic(ov.Progress[i].Challenge)
		}
	}
	if ov.BestScores == nil {
		ov.BestScores = map[string]store.ChallengeAttemptRecord{}
	}
	if ov.TierSummaries == nil {
		ov.TierSummaries = []grade.ArenaTierSummary{}
	}
	return ov
}

// GET /api/arena/challenges
func (s *Server) handleListArenaChallenges(w http.ResponseWriter, r *http.Request) {
	tier := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("tier")))
	if tier != "" && !isValidArenaTier(tier) {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			fmt.Sprintf("unsupported arena tier %q (expected bronze, silver, gold, platinum, or master)", tier),
			map[string]any{"tier": tier},
		)
		return
	}

	overview, err := grade.ListArenaChallengesWithProgress(r.Context(), s.deps.Store)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	if tier != "" {
		filteredChallenges := make([]grade.ArenaChallengePublic, 0, len(overview.Challenges))
		for _, ch := range overview.Challenges {
			if ch.Tier == tier {
				filteredChallenges = append(filteredChallenges, ch)
			}
		}
		filteredProgress := make([]grade.ArenaChallengeProgress, 0, len(overview.Progress))
		for _, prog := range overview.Progress {
			if prog.Challenge.Tier == tier {
				filteredProgress = append(filteredProgress, prog)
			}
		}
		overview.Challenges = filteredChallenges
		overview.Progress = filteredProgress
	}

	writeJSON(w, http.StatusOK, normalizeArenaOverview(overview))
}

// POST /api/arena/challenges/{challengeId}/sample-run
func (s *Server) handleArenaSampleRun(w http.ResponseWriter, r *http.Request) {
	challengeID := strings.TrimSpace(r.PathValue("challengeId"))
	if challengeID == "" {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			"challengeId path parameter is required",
			nil,
		)
		return
	}

	var req ArenaSampleRunRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid arena sample-run payload: "+err.Error(), nil)
		return
	}

	res, err := grade.EvaluateArenaSampleRun(challengeID, req.Prompt)
	if err != nil {
		switch {
		case errors.Is(err, grade.ErrArenaChallengeNotFound):
			writeError(w, r, http.StatusNotFound, CodeNotFound, err.Error(), map[string]any{"challengeId": challengeID})
		case errors.Is(err, grade.ErrArenaEmptyPrompt):
			writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), map[string]any{"challengeId": challengeID})
		default:
			mapDomainError(w, r, err)
		}
		return
	}
	if res.Checks == nil {
		res.Checks = []grade.ArenaCheckOutcome{}
	}

	writeJSON(w, http.StatusOK, res)
}

// POST /api/arena/challenges/{challengeId}/submit
func (s *Server) handleArenaSubmit(w http.ResponseWriter, r *http.Request) {
	challengeID := strings.TrimSpace(r.PathValue("challengeId"))
	if challengeID == "" {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			"challengeId path parameter is required",
			nil,
		)
		return
	}

	var req ArenaSubmitHTTPRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid arena submission payload: "+err.Error(), nil)
		return
	}

	versionID := strings.TrimSpace(req.VersionID)
	if versionID != "" && s.deps.Store != nil {
		if _, err := s.deps.Store.GetPromptVersion(r.Context(), versionID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(
					w,
					r,
					http.StatusBadRequest,
					CodeValidationError,
					fmt.Sprintf("referenced versionId %q not found", versionID),
					map[string]any{"versionId": versionID},
				)
				return
			}
			mapDomainError(w, r, err)
			return
		}
	}

	experimentID := strings.TrimSpace(req.ExperimentID)
	if experimentID != "" && s.deps.Store != nil {
		if _, _, _, err := s.deps.Store.GetExperiment(r.Context(), experimentID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(
					w,
					r,
					http.StatusBadRequest,
					CodeValidationError,
					fmt.Sprintf("referenced experimentId %q not found", experimentID),
					map[string]any{"experimentId": experimentID},
				)
				return
			}
			mapDomainError(w, r, err)
			return
		}
	}

	res, err := grade.SubmitArenaChallenge(r.Context(), s.deps.Store, grade.ArenaSubmitRequest{
		ChallengeID:     challengeID,
		CandidatePrompt: req.Prompt,
		RunnerKind:      req.RunnerKind,
		EnvironmentID:   req.EnvironmentID,
		VersionID:       versionID,
		ExperimentID:    experimentID,
	})
	if err != nil {
		switch {
		case errors.Is(err, grade.ErrArenaChallengeNotFound):
			writeError(w, r, http.StatusNotFound, CodeNotFound, err.Error(), map[string]any{"challengeId": challengeID})
		case errors.Is(err, grade.ErrArenaEmptyPrompt), errors.Is(err, grade.ErrArenaInvalidRunnerKind):
			writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), map[string]any{"challengeId": challengeID})
		default:
			mapDomainError(w, r, err)
		}
		return
	}
	if res.Checks == nil {
		res.Checks = []grade.ArenaCheckOutcome{}
	}

	writeJSON(w, http.StatusCreated, res)
}

// GET /api/arena/attempts
func (s *Server) handleListArenaAttempts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	challengeID := strings.TrimSpace(q.Get("challengeId"))

	limit := arenaDefaultAttemptLimit
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed < 1 || parsed > arenaMaxAttemptLimit {
			writeError(
				w,
				r,
				http.StatusBadRequest,
				CodeValidationError,
				fmt.Sprintf("limit must be an integer between 1 and %d", arenaMaxAttemptLimit),
				map[string]any{"limit": rawLimit},
			)
			return
		}
		limit = parsed
	}

	items := []store.ChallengeAttemptRecord{}
	if s.deps.Store != nil {
		loaded, err := s.deps.Store.ListChallengeAttempts(r.Context(), challengeID, limit)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		if loaded != nil {
			items = loaded
		}
	}

	writeJSON(w, http.StatusOK, ArenaAttemptListResponseDTO{
		Items: items,
	})
}

// GET /api/arena/report
func (s *Server) handleExportArenaReport(w http.ResponseWriter, r *http.Request) {
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "json"
	}
	if format != "json" && format != "html" {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			fmt.Sprintf("unsupported report format %q (expected json or html)", format),
			map[string]any{"format": format},
		)
		return
	}

	overview, err := grade.ListArenaChallengesWithProgress(r.Context(), s.deps.Store)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	overview = normalizeArenaOverview(overview)

	attempts := []store.ChallengeAttemptRecord{}
	if s.deps.Store != nil {
		loaded, err := s.deps.Store.ListChallengeAttempts(r.Context(), "", arenaMaxAttemptLimit)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		if loaded != nil {
			attempts = loaded
		}
	}

	if format == "html" {
		htmlBody := grade.RenderArenaVerificationHTML(overview, attempts)
		h := w.Header()
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("Content-Disposition", `attachment; filename="zoorompt-arena-verification-report.html"`)
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src 'none'; script-src 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(htmlBody))
		return
	}

	now := time.Now
	if s.clock != nil {
		now = s.clock
	}
	writeJSON(w, http.StatusOK, ArenaVerificationReportJSONDTO{
		GeneratedAt: now().UTC().Format(time.RFC3339),
		Overview:    overview,
		Attempts:    attempts,
	})
}
