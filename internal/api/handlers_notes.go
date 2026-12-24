package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/store"
)

// ============================================================================
// Append-Only Knowledge Playbook & Project Notes
// (GET /api/projects/{id}/playbook, POST /api/projects/{id}/playbook/notes)
// ============================================================================

// PlaybookNoteDTO represents one immutable append-only project note.
type PlaybookNoteDTO struct {
	ID           string   `json:"id"`
	ProjectID    string   `json:"projectId"`
	VersionID    string   `json:"versionId,omitempty"`
	ExperimentID string   `json:"experimentId,omitempty"`
	RunID        string   `json:"runId,omitempty"`
	Category     string   `json:"category"` // "insight" | "pitfall" | "rule" | "todo"
	Title        string   `json:"title"`
	Body         string   `json:"body"`
	Tags         []string `json:"tags"`
	CreatedAt    string   `json:"createdAt"`
}

// PlaybookVersionSummaryDTO summarizes one version node in the project's lineage.
type PlaybookVersionSummaryDTO struct {
	ID              string  `json:"id"`
	Label           string  `json:"label"`
	ParentVersionID *string `json:"parentVersionId"`
	OriginKind      string  `json:"originKind"`
	CreatedAt       string  `json:"createdAt"`
}

// PlaybookExperimentSummaryDTO summarizes a project experiment with Arm A / Arm B pass rates.
type PlaybookExperimentSummaryDTO struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	Status       string  `json:"status"`
	AVersionID   string  `json:"aVersionId"`
	BVersionID   string  `json:"bVersionId"`
	Runner       string  `json:"runner"`
	Model        string  `json:"model"`
	ArmAPassRate float64 `json:"armAPassRate"`
	ArmBPassRate float64 `json:"armBPassRate"`
	ArmARuns     int     `json:"armARuns"`
	ArmBRuns     int     `json:"armBRuns"`
	CreatedAt    string  `json:"createdAt"`
}

// ProjectPlaybookDTO aggregates notes, claims, guides, version lineage, and experiments for a project.
type ProjectPlaybookDTO struct {
	ProjectID   string                         `json:"projectId"`
	Notes       []PlaybookNoteDTO              `json:"notes"`
	Claims      []ClaimDTO                     `json:"claims"`
	Guides      []GuideEntryDTO                `json:"guides"`
	Versions    []PlaybookVersionSummaryDTO    `json:"versions"`
	Experiments []PlaybookExperimentSummaryDTO `json:"experiments"`
}

// AddPlaybookNoteRequestDTO is the request payload for POST /api/projects/{id}/playbook/notes.
type AddPlaybookNoteRequestDTO struct {
	VersionID    string   `json:"versionId,omitempty"`
	ExperimentID string   `json:"experimentId,omitempty"`
	RunID        string   `json:"runId,omitempty"`
	Category     string   `json:"category"`
	Title        string   `json:"title"`
	Body         string   `json:"body"`
	Tags         []string `json:"tags,omitempty"`
}

type playbookNoteStore struct {
	mu       sync.Mutex
	memNotes map[string][]PlaybookNoteDTO
}

var globalPlaybookNotes = &playbookNoteStore{
	memNotes: make(map[string][]PlaybookNoteDTO),
}

func (ps *playbookNoteStore) appendNote(dataDir, memKey string, note PlaybookNoteDTO) error {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	if strings.TrimSpace(dataDir) == "" {
		ps.memNotes[memKey] = append(ps.memNotes[memKey], note)
		return nil
	}

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return fmt.Errorf("ensure playbook data dir: %w", err)
	}
	notesPath := filepath.Join(dataDir, "playbook_notes.jsonl")
	raw, err := json.Marshal(note)
	if err != nil {
		return fmt.Errorf("marshal playbook note: %w", err)
	}
	raw = append(raw, '\n')

	f, err := os.OpenFile(notesPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open playbook notes file: %w", err)
	}
	defer f.Close()
	if err := f.Chmod(0o600); err != nil {
		return fmt.Errorf("chmod playbook notes file: %w", err)
	}
	if _, err := f.Write(raw); err != nil {
		return fmt.Errorf("append playbook note: %w", err)
	}
	return f.Sync()
}

func (ps *playbookNoteStore) listProjectNotes(dataDir, memKey, projectID string) ([]PlaybookNoteDTO, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	out := make([]PlaybookNoteDTO, 0)
	if strings.TrimSpace(dataDir) == "" {
		for _, n := range ps.memNotes[memKey] {
			if n.ProjectID == projectID {
				if n.Tags == nil {
					n.Tags = []string{}
				}
				out = append(out, n)
			}
		}
		return out, nil
	}

	notesPath := filepath.Join(dataDir, "playbook_notes.jsonl")
	f, err := os.Open(notesPath)
	if err != nil {
		if os.IsNotExist(err) {
			return out, nil
		}
		return nil, fmt.Errorf("open playbook notes file: %w", err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var n PlaybookNoteDTO
		if json.Unmarshal([]byte(line), &n) != nil {
			continue
		}
		if n.ProjectID != projectID {
			continue
		}
		if n.Tags == nil {
			n.Tags = []string{}
		}
		out = append(out, n)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read playbook notes file: %w", err)
	}
	return out, nil
}

func (s *Server) playbookMemKey() string {
	return fmt.Sprintf("mem:%p", s)
}

// GET /api/projects/{id}/playbook
func (s *Server) handleGetProjectPlaybook(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	ctx := r.Context()
	projectID := pathParam(r, "projectId", "id")
	if projectID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "project id is required", nil)
		return
	}
	if _, err := s.deps.Store.GetProject(ctx, projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}

	// 1. Append-only project notes.
	notes, err := globalPlaybookNotes.listProjectNotes(s.deps.DataDir, s.playbookMemKey(), projectID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	// 2. Project claims hydrated with parent analysis provenance.
	claimsDTO := make([]ClaimDTO, 0)
	if claims, cErr := s.deps.Store.ListProjectClaims(ctx, projectID); cErr == nil {
		analysisByID := make(map[string]store.Analysis)
		loadedExp := make(map[string]bool)
		for _, cws := range claims {
			if cws.ExperimentID != "" && !loadedExp[cws.ExperimentID] {
				loadedExp[cws.ExperimentID] = true
				if list, aErr := s.deps.Store.ListExperimentAnalyses(ctx, cws.ExperimentID); aErr == nil {
					for _, a := range list {
						analysisByID[a.ID] = a
					}
				}
			}
		}
		for _, cws := range claims {
			a := analysisByID[cws.Claim.AnalysisID]
			claimsDTO = append(claimsDTO, toClaimDTOFromWithStatus(cws, a.Lens, a.Model))
		}
	}

	// 3. Active prompt engineering guides.
	guidesDTO := make([]GuideEntryDTO, 0)
	if guides, gErr := s.deps.Store.ListGuideEntries(ctx, ""); gErr == nil {
		for _, g := range guides {
			guidesDTO = append(guidesDTO, toGuideEntryDTO(s.deps.Store, g, true))
		}
	}

	// 4. Version lineage summaries.
	versionsDTO := make([]PlaybookVersionSummaryDTO, 0)
	if versions, vErr := s.deps.Store.ListProjectVersions(ctx, projectID); vErr == nil {
		for _, vwl := range versions {
			var label, originKind, createdAt string
			var parentPtr *string
			createdAt = vwl.Version.CreatedAt
			for _, lin := range vwl.Lineage {
				if lin.ProjectID == projectID || label == "" {
					label = lin.Label
					originKind = lin.OriginKind
					parentPtr = strPtrOrNil(lin.ParentVersionID)
					if lin.CreatedAt != "" {
						createdAt = lin.CreatedAt
					}
					if lin.ProjectID == projectID {
						break
					}
				}
			}
			if label == "" {
				if len(vwl.Version.ID) >= 8 {
					label = vwl.Version.ID[:8]
				} else {
					label = vwl.Version.ID
				}
			}
			versionsDTO = append(versionsDTO, PlaybookVersionSummaryDTO{
				ID:              vwl.Version.ID,
				Label:           label,
				ParentVersionID: parentPtr,
				OriginKind:      originKind,
				CreatedAt:       createdAt,
			})
		}
	}

	// 5. Recent experiments with Arm A / Arm B pass rates.
	expsDTO := make([]PlaybookExperimentSummaryDTO, 0)
	if summaries, eErr := s.deps.Store.ListProjectExperiments(ctx, projectID); eErr == nil {
		for _, sm := range summaries {
			base := s.experimentSummaryToDTO(ctx, sm)
			armAPass, armATotal, armBPass, armBTotal := s.computeExperimentArmPassStats(ctx, sm)
			var rateA, rateB float64
			if armATotal > 0 {
				rateA = float64(armAPass) / float64(armATotal)
			}
			if armBTotal > 0 {
				rateB = float64(armBPass) / float64(armBTotal)
			}
			expsDTO = append(expsDTO, PlaybookExperimentSummaryDTO{
				ID:           base.ID,
				Name:         base.Name,
				Status:       base.Status,
				AVersionID:   base.AVersionID,
				BVersionID:   base.BVersionID,
				Runner:       base.Runner,
				Model:        base.Model,
				ArmAPassRate: rateA,
				ArmBPassRate: rateB,
				ArmARuns:     armATotal,
				ArmBRuns:     armBTotal,
				CreatedAt:    base.CreatedAt,
			})
		}
	}

	writeJSON(w, http.StatusOK, ProjectPlaybookDTO{
		ProjectID:   projectID,
		Notes:       notes,
		Claims:      claimsDTO,
		Guides:      guidesDTO,
		Versions:    versionsDTO,
		Experiments: expsDTO,
	})
}

func (s *Server) computeExperimentArmPassStats(ctx context.Context, sm store.ExperimentSummary) (aPass, aTotal, bPass, bTotal int) {
	// Prefer persisted verdict counts when present.
	if len(sm.Verdicts) > 0 {
		for _, v := range sm.Verdicts {
			aPass += v.KA
			aTotal += v.NA
			bPass += v.KB
			bTotal += v.NB
		}
		if aTotal > 0 || bTotal > 0 {
			return aPass, aTotal, bPass, bTotal
		}
	}
	// Fallback to formal experiment run statuses.
	runs, err := s.deps.Store.ListExperimentRuns(ctx, sm.Experiment.ID)
	if err != nil {
		return 0, 0, 0, 0
	}
	for _, run := range runs {
		if run.Status != "passed" && run.Status != "failed" {
			continue
		}
		switch run.Arm {
		case "A":
			aTotal++
			if run.Status == "passed" {
				aPass++
			}
		case "B":
			bTotal++
			if run.Status == "passed" {
				bPass++
			}
		}
	}
	return aPass, aTotal, bPass, bTotal
}

// POST /api/projects/{id}/playbook/notes
func (s *Server) handleAddPlaybookNote(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	ctx := r.Context()
	projectID := pathParam(r, "projectId", "id")
	if projectID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "project id is required", nil)
		return
	}
	if _, err := s.deps.Store.GetProject(ctx, projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}

	var req AddPlaybookNoteRequestDTO
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid playbook note payload: "+err.Error(), nil)
		return
	}

	category := strings.ToLower(strings.TrimSpace(req.Category))
	switch category {
	case "insight", "pitfall", "rule", "todo":
	default:
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "category must be one of insight, pitfall, rule, or todo", map[string]any{
			"category": req.Category,
		})
		return
	}

	title := strings.TrimSpace(req.Title)
	body := strings.TrimSpace(req.Body)
	if title == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "title is required", nil)
		return
	}
	if body == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "body is required", nil)
		return
	}

	tags := normalizeNoteTags(req.Tags)
	note := PlaybookNoteDTO{
		ID:           store.NewULID(),
		ProjectID:    projectID,
		VersionID:    strings.TrimSpace(req.VersionID),
		ExperimentID: strings.TrimSpace(req.ExperimentID),
		RunID:        strings.TrimSpace(req.RunID),
		Category:     category,
		Title:        title,
		Body:         body,
		Tags:         tags,
		CreatedAt:    s.clock().UTC().Format(time.RFC3339),
	}

	if err := globalPlaybookNotes.appendNote(s.deps.DataDir, s.playbookMemKey(), note); err != nil {
		mapDomainError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, note)
}

func normalizeNoteTags(raw []string) []string {
	out := make([]string, 0, len(raw))
	seen := make(map[string]bool, len(raw))
	for _, t := range raw {
		cleaned := strings.TrimSpace(t)
		if cleaned == "" {
			continue
		}
		key := strings.ToLower(cleaned)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, cleaned)
	}
	return out
}
