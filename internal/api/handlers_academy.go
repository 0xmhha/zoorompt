package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/tutorial"
)

// AcademyTracksResponseDTO is returned by GET /api/academy/tracks (F-57).
type AcademyTracksResponseDTO struct {
	Tracks         []tutorial.AcademyTrackSummary `json:"tracks"`
	CompletedSteps map[string]bool                `json:"completedSteps"`
	TotalModules   int                            `json:"totalModules"`
	TotalSteps     int                            `json:"totalSteps"`
	CompletedCount int                            `json:"completedCount"`
}

// AcademyCheckStepRequest is the request payload for
// POST /api/academy/modules/{moduleId}/steps/{stepId}/check (F-57).
type AcademyCheckStepRequest struct {
	Prompt string `json:"prompt"`
	RunID  string `json:"runId,omitempty"`
}

func isValidAcademyProvider(provider string) bool {
	switch provider {
	case "anthropic", "openai", "google":
		return true
	default:
		return false
	}
}

// GET /api/academy/tracks
func (s *Server) handleListAcademyTracks(w http.ResponseWriter, r *http.Request) {
	provider := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("provider")))
	if provider != "" && !isValidAcademyProvider(provider) {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			fmt.Sprintf("unsupported academy provider %q (expected anthropic, openai, or google)", provider),
			map[string]any{"provider": provider},
		)
		return
	}

	tracks, completedSteps, err := tutorial.ListAcademyTracksWithProgress(r.Context(), s.deps.Store)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	filteredTracks := make([]tutorial.AcademyTrackSummary, 0, len(tracks))
	for _, tr := range tracks {
		if provider != "" && tr.ProviderTrack != provider {
			continue
		}
		if tr.Modules == nil {
			tr.Modules = []tutorial.AcademyModule{}
		}
		filteredTracks = append(filteredTracks, tr)
	}

	filteredCompleted := make(map[string]bool)
	totalModules := 0
	totalSteps := 0
	completedCount := 0

	for _, tr := range filteredTracks {
		totalModules += len(tr.Modules)
		totalSteps += tr.TotalSteps
		completedCount += tr.CompletedSteps
		for _, mod := range tr.Modules {
			for _, step := range mod.Steps {
				key := mod.ModuleID + ":" + step.StepID
				if completedSteps[key] {
					filteredCompleted[key] = true
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, AcademyTracksResponseDTO{
		Tracks:         filteredTracks,
		CompletedSteps: filteredCompleted,
		TotalModules:   totalModules,
		TotalSteps:     totalSteps,
		CompletedCount: completedCount,
	})
}

// POST /api/academy/modules/{moduleId}/steps/{stepId}/check
func (s *Server) handleCheckAcademyStep(w http.ResponseWriter, r *http.Request) {
	moduleID := strings.TrimSpace(r.PathValue("moduleId"))
	stepID := strings.TrimSpace(r.PathValue("stepId"))
	if moduleID == "" || stepID == "" {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			"moduleId and stepId path parameters are required",
			map[string]any{
				"moduleId": moduleID,
				"stepId":   stepID,
			},
		)
		return
	}

	var req AcademyCheckStepRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid academy step check payload: "+err.Error(), nil)
		return
	}
	if strings.TrimSpace(req.Prompt) == "" {
		writeError(
			w,
			r,
			http.StatusBadRequest,
			CodeValidationError,
			"prompt is required and must not be empty",
			map[string]any{
				"moduleId": moduleID,
				"stepId":   stepID,
			},
		)
		return
	}

	runID := strings.TrimSpace(req.RunID)
	if runID != "" && s.deps.Store != nil {
		if _, err := s.deps.Store.GetRun(r.Context(), runID); err != nil {
			if errors.Is(err, store.ErrNotFound) {
				writeError(
					w,
					r,
					http.StatusBadRequest,
					CodeValidationError,
					fmt.Sprintf("referenced runId %q not found", runID),
					map[string]any{"runId": runID},
				)
				return
			}
			mapDomainError(w, r, err)
			return
		}
	}

	res, err := tutorial.EvaluateAcademyStep(
		r.Context(),
		s.deps.Store,
		moduleID,
		stepID,
		req.Prompt,
		runID,
	)
	if err != nil {
		if errors.Is(err, tutorial.ErrAcademyModuleNotFound) || errors.Is(err, tutorial.ErrAcademyStepNotFound) {
			writeError(
				w,
				r,
				http.StatusNotFound,
				CodeNotFound,
				err.Error(),
				map[string]any{
					"moduleId": moduleID,
					"stepId":   stepID,
				},
			)
			return
		}
		mapDomainError(w, r, err)
		return
	}
	if res.Checks == nil {
		res.Checks = []tutorial.AcademyCheckDetail{}
	}

	writeJSON(w, http.StatusOK, res)
}
