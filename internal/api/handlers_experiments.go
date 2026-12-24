package api

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"path"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

// ============================================================================
// §4.3 Cases, Scenarios, Playground & Formal Experiments
// ============================================================================

// defaultModeForRunner returns the default isolation mode when the client does not specify one.
// CLI harness runners (claudecode, antigravity, codex) default to harness mode; API/local/fake runners default to controlled.
func defaultModeForRunner(runnerID string) string {
	switch strings.ToLower(strings.TrimSpace(runnerID)) {
	case runners.RunnerClaudeCode, runners.RunnerAntigravity, runners.RunnerCodex:
		return runners.ModeHarness
	default:
		return runners.ModeControlled
	}
}

// defaultAuthModeForRunner selects the default auth_mode when the client omitted authMode:
//   - ollama -> local
//   - claudeapi / openai -> api_key
//   - claudecode / antigravity / codex:
//       * controlled mode -> api_key (strictly preserves D-09)
//       * harness or empty mode -> oauth
//   - other runners (e.g. fake) -> api_key
func defaultAuthModeForRunner(runnerID, mode string) string {
	r := strings.ToLower(strings.TrimSpace(runnerID))
	m := strings.ToLower(strings.TrimSpace(mode))
	switch r {
	case runners.RunnerOllama:
		return runners.AuthModeLocal
	case runners.RunnerClaudeAPI, runners.RunnerOpenAI:
		return runners.AuthModeAPIKey
	case runners.RunnerClaudeCode, runners.RunnerAntigravity, runners.RunnerCodex:
		if m == runners.ModeControlled {
			return runners.AuthModeAPIKey
		}
		return runners.AuthModeOAuth
	default:
		return runners.AuthModeAPIKey
	}
}

// GET /api/projects/{projectId}/cases
func (s *Server) handleListCases(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[CaseDTO]{Items: []CaseDTO{}, NextCursor: nil})
		return
	}
	projectID := r.PathValue("projectId")
	if _, err := s.deps.Store.GetProject(r.Context(), projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}
	cases, err := s.deps.Store.ListProjectCases(r.Context(), projectID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	items := make([]CaseDTO, 0, len(cases))
	for _, c := range cases {
		items = append(items, s.caseToDTO(c))
	}
	page, nextCursor := paginateSlice(items, func(c CaseDTO) string { return c.ID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[CaseDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// POST /api/projects/{projectId}/cases
func (s *Server) handleCreateCase(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	projectID := r.PathValue("projectId")
	if _, err := s.deps.Store.GetProject(r.Context(), projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}

	var req struct {
		Name       string             `json:"name"`
		Suite      string             `json:"suite"`
		Message    *string            `json:"message"`
		ScenarioID *string            `json:"scenarioId"`
		Graders    []grade.GraderSpec `json:"graders"`
		Files      json.RawMessage    `json:"files"`
		EvalFolder string             `json:"evalFolder"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid case payload: "+err.Error(), nil)
		return
	}

	// Optional F-04 claude plugin eval folder import.
	if strings.TrimSpace(req.EvalFolder) != "" {
		imported, err := grade.ImportClaudeEvalFolder(r.Context(), s.deps.Store, projectID, req.EvalFolder)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		items := make([]CaseDTO, 0, len(imported))
		for _, c := range imported {
			items = append(items, s.caseToDTO(c))
		}
		writeJSON(w, http.StatusCreated, PaginatedResponse[CaseDTO]{Items: items, NextCursor: nil})
		return
	}

	msg := ""
	if req.Message != nil {
		msg = strings.TrimSpace(*req.Message)
	}
	scID := ""
	if req.ScenarioID != nil {
		scID = strings.TrimSpace(*req.ScenarioID)
	}
	// CHECK constraint: either message OR scenarioId, never both and never neither.
	if (msg == "" && scID == "") || (msg != "" && scID != "") {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "case must specify exactly one of message or scenarioId", nil)
		return
	}

	suite := strings.TrimSpace(req.Suite)
	if suite == "" {
		suite = strings.TrimSpace(req.Name)
	}
	if suite == "" {
		suite = "default"
	}

	var msgBlob string
	if msg != "" {
		var err error
		msgBlob, _, err = s.deps.Store.Blobs().Put([]byte(msg))
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
	}

	gradersJSON, err := grade.EncodeGraderSpecs(req.Graders)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid graders: "+err.Error(), nil)
		return
	}
	gradersBlob, _, err := s.deps.Store.Blobs().Put(gradersJSON)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	// Optional attached case input files stored as CAS blobs and serialized into inputs_manifest (F-04, N-12).
	var manifestBytes []byte
	trimmedFiles := strings.TrimSpace(string(req.Files))
	if trimmedFiles != "" && trimmedFiles != "null" && trimmedFiles != "{}" && trimmedFiles != "[]" {
		filesMap, parseErr := parseFlexibleFiles(req.Files)
		if parseErr != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid case files: "+parseErr.Error(), nil)
			return
		}
		entries := make([]grade.InputManifestEntry, 0, len(filesMap))
		seen := make(map[string]bool, len(filesMap))
		for rawPath, data := range filesMap {
			cleanRel, pathErr := validateArtifactRelPath(strings.TrimSpace(rawPath))
			if pathErr != nil || cleanRel == "" {
				if pathErr != nil && strings.Contains(pathErr.Error(), "private") {
					writeError(w, r, http.StatusBadRequest, CodePrivatePathRefused, pathErr.Error(), nil)
				} else {
					msgErr := "invalid case file path"
					if pathErr != nil {
						msgErr = pathErr.Error()
					}
					writeError(w, r, http.StatusBadRequest, CodeValidationError, msgErr, nil)
				}
				return
			}
			if seen[cleanRel] {
				writeError(w, r, http.StatusBadRequest, CodeValidationError, "duplicate case input file path: "+cleanRel, nil)
				return
			}
			seen[cleanRel] = true
			blobHash, _, putErr := s.deps.Store.Blobs().Put(data)
			if putErr != nil {
				mapDomainError(w, r, putErr)
				return
			}
			entries = append(entries, grade.InputManifestEntry{
				Path:     cleanRel,
				Mode:     "0644",
				BlobHash: blobHash,
				Size:     int64(len(data)),
			})
		}
		manifestBytes = grade.FormatInputsManifest(entries)
	}
	inputsManifestBlob, _, err := s.deps.Store.Blobs().Put(manifestBytes)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	// Deterministic content-addressed case ID (64-hex SHA-256).
	h := sha256.Sum256([]byte(suite + "\x00" + msgBlob + "\x00" + scID + "\x00" + inputsManifestBlob + "\x00" + gradersBlob))
	caseID := hex.EncodeToString(h[:])

	c := store.Case{
		ID:             caseID,
		Suite:          suite,
		MessageBlob:    msgBlob,
		ScenarioID:     scID,
		InputsManifest: inputsManifestBlob,
		GradersBlob:    gradersBlob,
	}
	if err := s.deps.Store.PutCase(r.Context(), c, projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.caseToDTO(c))
}

func (s *Server) caseToDTO(c store.Case) CaseDTO {
	var msgPtr *string
	if c.MessageBlob != "" && s.deps.Store != nil {
		if raw, err := s.deps.Store.Blobs().Get(c.MessageBlob); err == nil {
			txt := string(raw)
			msgPtr = &txt
		}
	}
	name := c.Suite
	if name == "" {
		name = "case-" + c.ID[:8]
	}
	return CaseDTO{
		ID:         c.ID,
		Name:       name,
		Message:    msgPtr,
		ScenarioID: strPtrOrNil(c.ScenarioID),
		CreatedAt:  store.NowRFC3339(),
	}
}

// GET /api/projects/{projectId}/scenarios
func (s *Server) handleListScenarios(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[ScenarioDTO]{Items: []ScenarioDTO{}, NextCursor: nil})
		return
	}
	projectID := r.PathValue("projectId")
	if _, err := s.deps.Store.GetProject(r.Context(), projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}
	scenarios, err := s.deps.Store.ListProjectScenarios(r.Context(), projectID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	items := make([]ScenarioDTO, 0, len(scenarios))
	for _, sc := range scenarios {
		items = append(items, s.scenarioToDTO(sc))
	}
	page, nextCursor := paginateSlice(items, func(sc ScenarioDTO) string { return sc.ID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[ScenarioDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// POST /api/projects/{projectId}/scenarios
func (s *Server) handleCreateScenario(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	projectID := r.PathValue("projectId")
	if _, err := s.deps.Store.GetProject(r.Context(), projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}

	var req struct {
		Name        string            `json:"name"`
		RunID       string            `json:"runId"`
		Turns       []ScenarioTurnDTO `json:"turns"`
		MockedTools map[string]any    `json:"mockedTools"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid scenario payload: "+err.Error(), nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if req.Name == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "scenario name is required", nil)
		return
	}

	if strings.TrimSpace(req.RunID) != "" && s.deps.Engine != nil {
		engTurns := make([]engine.ScenarioTurn, 0, len(req.Turns))
		for _, t := range req.Turns {
			if strings.TrimSpace(t.Content) != "" {
				engTurns = append(engTurns, engine.ScenarioTurn{UserMessage: t.Content})
			}
		}
		sc, err := s.deps.Engine.SaveScenarioFromRun(r.Context(), projectID, req.RunID, req.Name, engTurns, req.MockedTools)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, s.scenarioToDTO(sc))
		return
	}

	if len(req.Turns) == 0 {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "scenario turns are required", nil)
		return
	}
	turnsBytes, err := json.Marshal(req.Turns)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	turnsBlob, _, err := s.deps.Store.Blobs().Put(turnsBytes)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	emptyManifest, _, err := s.deps.Store.Blobs().Put([]byte(""))
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	var mockBlob string
	if len(req.MockedTools) > 0 {
		mb, _ := json.Marshal(req.MockedTools)
		mockBlob, _, err = s.deps.Store.Blobs().Put(mb)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
	}
	sum := sha256.Sum256([]byte(req.Name + "\x00" + turnsBlob + "\x00" + emptyManifest + "\x00" + mockBlob))
	sc := store.Scenario{
		ID:             hex.EncodeToString(sum[:]),
		Name:           req.Name,
		TurnsBlob:      turnsBlob,
		InputsManifest: emptyManifest,
		MockToolsBlob:  mockBlob,
		CreatedAt:      store.NowRFC3339(),
	}
	if err := s.deps.Store.PutScenario(r.Context(), sc, projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.scenarioToDTO(sc))
}

func (s *Server) scenarioToDTO(sc store.Scenario) ScenarioDTO {
	turns := []ScenarioTurnDTO{}
	if sc.TurnsBlob != "" && s.deps.Store != nil {
		if raw, err := s.deps.Store.Blobs().Get(sc.TurnsBlob); err == nil {
			var parsed []ScenarioTurnDTO
			if err := json.Unmarshal(raw, &parsed); err == nil && len(parsed) > 0 && (parsed[0].Content != "" || parsed[0].Role != "") {
				turns = parsed
			} else {
				var engTurns []engine.ScenarioTurn
				if err := json.Unmarshal(raw, &engTurns); err == nil {
					for _, et := range engTurns {
						turns = append(turns, ScenarioTurnDTO{Role: "user", Content: et.UserMessage})
					}
				}
			}
		}
	}
	return ScenarioDTO{
		ID:        sc.ID,
		Name:      sc.Name,
		Turns:     turns,
		CreatedAt: sc.CreatedAt,
	}
}

// POST /api/playground/runs (F-38, D-13)
func (s *Server) handlePlaygroundRun(w http.ResponseWriter, r *http.Request) {
	if s.deps.Engine == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "execution engine is not configured", nil)
		return
	}
	var req struct {
		ProjectID       string                 `json:"projectId"`
		VersionID       string                 `json:"versionId"`
		CaseID          string                 `json:"caseId"`
		ScenarioID      string                 `json:"scenarioId"`
		Message         string                 `json:"message"`
		Turns           []engine.ScenarioTurn  `json:"turns"`
		Environment     *engine.EnvironmentSpec `json:"environment"`
		Runner          string                 `json:"runner"`
		Model           string                 `json:"model"`
		Mode            string                 `json:"mode"`
		AuthMode        string                 `json:"authMode"`
		CostCap         float64                `json:"costCap"`
		ConfirmProvider bool                   `json:"confirmProvider"`
		Graders         []grade.GraderSpec     `json:"graders"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid playground request: "+err.Error(), nil)
		return
	}
	if !req.ConfirmProvider {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "confirmProvider=true is required before launching a playground run (F-38, N-05)", nil)
		return
	}

	envSpec := engine.EnvironmentSpec{}
	if req.Environment != nil {
		envSpec = *req.Environment
	}
	if envSpec.Runner == "" {
		envSpec.Runner = req.Runner
	}
	if envSpec.Model == "" {
		envSpec.Model = req.Model
	}
	if envSpec.Mode == "" {
		envSpec.Mode = req.Mode
		if envSpec.Mode == "" {
			envSpec.Mode = runners.ModeHarness
		}
	}
	if envSpec.AuthMode == "" {
		envSpec.AuthMode = req.AuthMode
		if envSpec.AuthMode == "" {
			envSpec.AuthMode = defaultAuthModeForRunner(envSpec.Runner, envSpec.Mode)
		}
	}

	bundle, err := s.deps.Engine.RunExploratory(r.Context(), engine.ExploratoryRequest{
		ProjectID:   req.ProjectID,
		VersionID:   req.VersionID,
		CaseID:      req.CaseID,
		ScenarioID:  req.ScenarioID,
		Message:     req.Message,
		Turns:       req.Turns,
		Environment: envSpec,
		Graders:     req.Graders,
		CostCap:     req.CostCap,
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	replyText := s.readReplyFromArtifacts(bundle.Artifacts)
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":                   true,
		"runId":                bundle.Run.ID,
		"runKind":              bundle.Run.RunKind,
		"status":               bundle.Run.Status,
		"envFailureReason":     bundle.Run.EnvFailureReason,
		"finalReply":           replyText,
		"costUsd":              bundle.Run.CostUSD,
		"tokensIn":             bundle.Run.TokensIn,
		"tokensOut":            bundle.Run.TokensOut,
		"durationMs":           bundle.Run.DurationMS,
		"contextCaptureStatus": bundle.Run.ContextCaptureStatus,
		"steps":                toTraceStepDTOs(bundle.TraceSteps),
	})
}

// POST /api/experiments/estimate
func (s *Server) handleEstimateExperiment(w http.ResponseWriter, r *http.Request) {
	if s.deps.Engine == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "execution engine is not configured", nil)
		return
	}
	var req engine.EstimateRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid estimate payload: "+err.Error(), nil)
		return
	}
	if req.Environment.Runner != "" && req.Environment.AuthMode == "" {
		req.Environment.AuthMode = defaultAuthModeForRunner(req.Environment.Runner, req.Environment.Mode)
	}
	res, err := s.deps.Engine.EstimateExperiment(r.Context(), req)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toEstimateResultDTO(res))
}

// GET /api/projects/{projectId}/experiments
func (s *Server) handleListExperiments(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[ExperimentSummaryDTO]{Items: []ExperimentSummaryDTO{}, NextCursor: nil})
		return
	}
	projectID := r.PathValue("projectId")
	if _, err := s.deps.Store.GetProject(r.Context(), projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}
	summaries, err := s.deps.Store.ListProjectExperiments(r.Context(), projectID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	items := make([]ExperimentSummaryDTO, 0, len(summaries))
	for _, sm := range summaries {
		items = append(items, s.experimentSummaryToDTO(r.Context(), sm))
	}
	page, nextCursor := paginateSlice(items, func(e ExperimentSummaryDTO) string { return e.ID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[ExperimentSummaryDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// POST /api/experiments
func (s *Server) handleCreateExperiment(w http.ResponseWriter, r *http.Request) {
	if s.deps.Engine == nil || s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "engine and store are required", nil)
		return
	}

	var rawReq struct {
		ProjectID   string                      `json:"projectId"`
		Name        string                      `json:"name"`
		ChangeID    string                      `json:"changeId"`
		AVersionID  string                      `json:"aVersionId"`
		BVersionID  string                      `json:"bVersionId"`
		Cases       []engine.ExperimentCaseSpec `json:"cases"`
		CaseIDs     []string                    `json:"caseIds"`
		Criteria    json.RawMessage             `json:"criteria"`
		RunsPerCase int                         `json:"runsPerCase"`
		Repeats     int                         `json:"repeats"`
		CostCap     float64                     `json:"costCap"`
		Environment *engine.EnvironmentSpec     `json:"environment"`
		Runner      string                      `json:"runner"`
		Model       string                      `json:"model"`
		Mode        string                      `json:"mode"`
		AuthMode    string                      `json:"authMode"`
		Judge       engine.JudgeOptions         `json:"judge"`
	}
	if err := decodeJSON(r, &rawReq, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid experiment payload: "+err.Error(), nil)
		return
	}

	// Parse flexible criteria (either structured Criteria object or plain string from UI).
	var crit engine.Criteria
	trimmedCrit := strings.TrimSpace(string(rawReq.Criteria))
	if trimmedCrit != "" && trimmedCrit != "null" {
		if strings.HasPrefix(trimmedCrit, "\"") {
			var sCrit string
			if err := json.Unmarshal(rawReq.Criteria, &sCrit); err == nil && strings.TrimSpace(sCrit) != "" {
				q := strings.TrimSpace(rawReq.Name)
				if q == "" {
					q = strings.TrimSpace(sCrit)
				}
				crit = engine.Criteria{
					Question:     q,
					PassLine:     strings.TrimSpace(sCrit),
					DecisionRule: "9-4",
				}
			}
		} else {
			if err := json.Unmarshal(rawReq.Criteria, &crit); err != nil {
				writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid criteria object: "+err.Error(), nil)
				return
			}
		}
	}
	if err := crit.Validate(); err != nil {
		mapDomainError(w, r, err)
		return
	}

	envSpec := engine.EnvironmentSpec{}
	if rawReq.Environment != nil {
		envSpec = *rawReq.Environment
	}
	if envSpec.Runner == "" {
		envSpec.Runner = rawReq.Runner
	}
	if envSpec.Model == "" {
		envSpec.Model = rawReq.Model
	}
	if envSpec.Mode == "" {
		envSpec.Mode = rawReq.Mode
		if envSpec.Mode == "" {
			envSpec.Mode = defaultModeForRunner(envSpec.Runner)
		}
	}
	if envSpec.AuthMode == "" {
		envSpec.AuthMode = rawReq.AuthMode
		if envSpec.AuthMode == "" {
			envSpec.AuthMode = defaultAuthModeForRunner(envSpec.Runner, envSpec.Mode)
		}
	}

	runsPerCase := rawReq.RunsPerCase
	if runsPerCase <= 0 {
		runsPerCase = rawReq.Repeats
	}
	if runsPerCase <= 0 {
		runsPerCase = 1
	}

	caseIDs := rawReq.CaseIDs
	if len(rawReq.Cases) == 0 && len(caseIDs) == 0 && rawReq.ProjectID != "" {
		if projCases, err := s.deps.Store.ListProjectCases(r.Context(), rawReq.ProjectID); err == nil {
			for _, pc := range projCases {
				caseIDs = append(caseIDs, pc.ID)
			}
		}
	}

	exp, err := s.deps.Engine.CreateExperiment(r.Context(), engine.CreateExperimentRequest{
		ProjectID:   rawReq.ProjectID,
		ChangeID:    rawReq.ChangeID,
		AVersionID:  rawReq.AVersionID,
		BVersionID:  rawReq.BVersionID,
		Cases:       rawReq.Cases,
		CaseIDs:     caseIDs,
		Criteria:    crit,
		RunsPerCase: runsPerCase,
		CostCap:     rawReq.CostCap,
		Environment: envSpec,
		Judge:       rawReq.Judge,
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	expRow, state, expCases, err := s.deps.Store.GetExperiment(r.Context(), exp.ID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	effClass, _ := s.deps.Store.EffectiveExperimentClass(r.Context(), exp.ID)
	sm := store.ExperimentSummary{
		Experiment:     expRow,
		State:          state,
		EffectiveClass: effClass,
		CaseCount:      len(expCases),
		Verdicts:       []store.Verdict{},
	}
	expDTO := s.experimentSummaryToDTO(r.Context(), sm)
	s.hub.Publish("experiment.status", WSExperimentStatusPayload{
		ExperimentID:  expDTO.ID,
		Status:        expDTO.Status,
		Reason:        "created",
		CompletedRuns: expDTO.CompletedRuns,
		TotalRuns:     expDTO.TotalRuns,
		SpentUSD:      expDTO.SpentUSD,
		CostCap:       expDTO.CostCap,
	})
	writeJSON(w, http.StatusCreated, expDTO)
}

// POST /api/experiments/{expId}/start
func (s *Server) handleStartExperiment(w http.ResponseWriter, r *http.Request) {
	if s.deps.Engine == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "execution engine is not configured", nil)
		return
	}
	expID := r.PathValue("expId")
	if err := s.deps.Engine.StartExperiment(r.Context(), expID); err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"experimentId": expID,
		"status":       "running",
	})
}

// POST /api/experiments/{expId}/resume
func (s *Server) handleResumeExperiment(w http.ResponseWriter, r *http.Request) {
	if s.deps.Engine == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "execution engine is not configured", nil)
		return
	}
	expID := r.PathValue("expId")
	var req struct {
		CostCap    float64 `json:"costCap"`
		NewCostCap float64 `json:"newCostCap"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid resume payload: "+err.Error(), nil)
		return
	}
	newCap := req.NewCostCap
	if newCap <= 0 {
		newCap = req.CostCap
	}
	if err := s.deps.Engine.ResumeExperiment(r.Context(), expID, newCap); err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"experimentId": expID,
		"status":       "running",
		"costCap":      newCap,
	})
}

// POST /api/experiments/{expId}/cancel
func (s *Server) handleCancelExperiment(w http.ResponseWriter, r *http.Request) {
	if s.deps.Engine == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "execution engine is not configured", nil)
		return
	}
	expID := r.PathValue("expId")
	if err := s.deps.Engine.CancelExperiment(r.Context(), expID); err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"experimentId": expID,
		"status":       "cancelled",
	})
}

// GET /api/experiments/{expId}
func (s *Server) handleGetExperiment(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	expID := r.PathValue("expId")
	exp, state, expCases, err := s.deps.Store.GetExperiment(r.Context(), expID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	events, _ := s.deps.Store.ListExperimentEvents(r.Context(), expID)
	runs, _ := s.deps.Store.ListExperimentRuns(r.Context(), expID)
	verdicts, _ := s.deps.Store.ListExperimentVerdicts(r.Context(), expID)
	effClass, _ := s.deps.Store.EffectiveExperimentClass(r.Context(), expID)

	var completedRuns, envFailures int
	var spentUSD float64
	for _, run := range runs {
		if run.RunKind != "experiment" {
			continue
		}
		spentUSD += run.CostUSD
		switch run.Status {
		case "passed", "failed":
			completedRuns++
		case "env_failed":
			envFailures++
		}
	}

	sm := store.ExperimentSummary{
		Experiment:     exp,
		State:          state,
		EffectiveClass: effClass,
		CaseCount:      len(expCases),
		RunCount:       len(runs),
		CompletedRuns:  completedRuns,
		EnvFailures:    envFailures,
		SpentUSD:       spentUSD,
		Verdicts:       verdicts,
	}
	summaryDTO := s.experimentSummaryToDTO(r.Context(), sm)

	confoundWarnings := []string{}
	if envA, err := s.deps.Store.GetEnvironment(r.Context(), exp.EnvironmentID); err == nil {
		seenEnv := map[string]bool{envA.ID: true}
		for _, run := range runs {
			if run.EnvironmentID != "" && !seenEnv[run.EnvironmentID] {
				seenEnv[run.EnvironmentID] = true
				if envB, err2 := s.deps.Store.GetEnvironment(r.Context(), run.EnvironmentID); err2 == nil {
					if isConf, warn := runners.CheckAuthModeConfound(envA, envB); isConf && warn != "" {
						confoundWarnings = append(confoundWarnings, warn)
					}
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, ExperimentDetailDTO{
		Experiment:       summaryDTO,
		EffectiveClass:   string(effClass),
		EnvFailures:      envFailures,
		Cases:            toExperimentCaseDTOs(expCases),
		Events:           toExperimentEventDTOs(events),
		Runs:             toRunSummaryDTOs(runs),
		Verdicts:         summaryDTO.Verdicts,
		ConfoundWarnings: confoundWarnings,
	})
}

// GET /api/experiments/{expId}/export?format=csv|json|html&target=local|share (F-15, INF-16, D-12)
func (s *Server) handleExportExperiment(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	if s.deps.Gate == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "egress gate is not configured", nil)
		return
	}

	expID := r.PathValue("expId")
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "json"
	}
	if format != "csv" && format != "json" && format != "html" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "format must be csv, json, or html", nil)
		return
	}

	target := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("target")))
	if target == "" {
		target = "local"
	}
	if target != "local" && target != "share" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "target must be local or share", nil)
		return
	}

	exp, state, expCases, err := s.deps.Store.GetExperiment(r.Context(), expID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	effClass, err := s.deps.Store.EffectiveExperimentClass(r.Context(), expID)
	if err != nil {
		effClass = store.ClassLocalOnly
	}
	runs, err := s.deps.Store.ListExperimentRuns(r.Context(), expID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	verdicts, err := s.deps.Store.ListExperimentVerdicts(r.Context(), expID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	// INF-16: Static script-free HTML report export is strictly shareable-only!
	if format == "html" {
		if effClass != store.ClassShareable {
			_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
				Actor:       "author",
				Action:      "egress.export",
				Target:      "experiment:" + expID,
				Destination: "export:html_report",
				DataClass:   string(effClass),
				Outcome:     "deny:" + CodeShareableOnlyRequired,
			})
			writeError(w, r, http.StatusForbidden, CodeShareableOnlyRequired, "static HTML experiment report export requires shareable data class (INF-16)", map[string]any{
				"experimentId": expID,
				"dataClass":    string(effClass),
			})
			return
		}
		htmlBytes, hErr := renderStaticShareableHTMLReport(exp, state, runs, verdicts)
		if hErr != nil {
			mapDomainError(w, r, hErr)
			return
		}
		transfer, gErr := s.deps.Gate.Prepare(r.Context(), egress.Request{
			Actor:       "author",
			Target:      "experiment:" + expID,
			Destination: "export:html_report",
			DestKind:    egress.DestExportShare,
			Purpose:     egress.PurposeExport,
			DataClass:   effClass,
			ContentType: "text/html",
		}, htmlBytes)
		if gErr != nil {
			mapDomainError(w, r, gErr)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"experiment-%s.html\"", sanitizeFilename(expID)))
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(transfer.Payload)
		return
	}

	var rawPayload []byte
	var contentType, ext string
	if format == "csv" {
		rawPayload, err = renderExperimentCSV(runs)
		contentType = "text/csv"
		ext = "csv"
	} else {
		rawPayload, err = renderExperimentJSON(exp, state, effClass, expCases, runs, verdicts)
		contentType = "application/json"
		ext = "json"
	}
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	destKind := egress.DestExportLocal
	if target == "share" {
		destKind = egress.DestExportShare
	}
	transfer, gErr := s.deps.Gate.Prepare(r.Context(), egress.Request{
		Actor:       "author",
		Target:      "experiment:" + expID,
		Destination: string(destKind),
		DestKind:    destKind,
		Purpose:     egress.PurposeExport,
		DataClass:   effClass,
		ContentType: contentType,
	}, rawPayload)
	if gErr != nil {
		mapDomainError(w, r, gErr)
		return
	}

	w.Header().Set("Content-Type", contentType+"; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"experiment-%s.%s\"", sanitizeFilename(expID), ext))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(transfer.Payload)
}

func renderExperimentCSV(runs []store.Run) ([]byte, error) {
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	if err := cw.Write([]string{
		"run_id", "case_id", "arm", "repeat", "status",
		"env_failure_reason", "cost_usd", "tokens_in", "tokens_out", "duration_ms", "started_at",
	}); err != nil {
		return nil, err
	}
	for _, run := range runs {
		if err := cw.Write([]string{
			run.ID,
			run.CaseID,
			run.Arm,
			strconv.Itoa(run.Repeat),
			run.Status,
			run.EnvFailureReason,
			strconv.FormatFloat(run.CostUSD, 'f', 6, 64),
			strconv.Itoa(run.TokensIn),
			strconv.Itoa(run.TokensOut),
			strconv.FormatInt(run.DurationMS, 10),
			run.StartedAt,
		}); err != nil {
			return nil, err
		}
	}
	cw.Flush()
	return buf.Bytes(), cw.Error()
}

func renderExperimentJSON(
	exp store.Experiment,
	state store.ExperimentState,
	effClass store.DataClass,
	cases []store.ExperimentCase,
	runs []store.Run,
	verdicts []store.Verdict,
) ([]byte, error) {
	targetSet := make(map[string]bool, len(cases))
	for _, ec := range cases {
		if ec.IsTarget {
			targetSet[ec.CaseID] = true
		}
	}
	adoption := computeAdoptionAllowed(verdicts, targetSet)
	verdictDTOs := make([]VerdictDTO, 0, len(verdicts))
	for _, v := range verdicts {
		verdictDTOs = append(verdictDTOs, VerdictDTO{
			CaseID:          v.CaseID,
			GraderID:        v.GraderID,
			KA:              v.KA,
			NA:              v.NA,
			KB:              v.KB,
			NB:              v.NB,
			EnvFailures:     v.EnvFailures,
			Result:          v.Result,
			FisherP:         v.FisherP,
			AdoptionAllowed: adoption,
		})
	}
	doc := map[string]any{
		"experiment": map[string]any{
			"id":            exp.ID,
			"projectId":     exp.ProjectID,
			"changeId":      exp.ChangeID,
			"environmentId": exp.EnvironmentID,
			"runsPerCase":   exp.RunsPerCase,
			"status":        state.Status,
			"costCap":       state.EffectiveCostCap,
			"dataClass":     string(effClass),
			"createdAt":     exp.CreatedAt,
		},
		"cases":    toExperimentCaseDTOs(cases),
		"runs":     toRunSummaryDTOs(runs),
		"verdicts": verdictDTOs,
	}
	return json.MarshalIndent(doc, "", "  ")
}

// staticReportHTMLTmpl is a strictly script-free, zero-external-asset HTML template (INF-16, N-10).
var staticReportHTMLTmpl = template.Must(template.New("report").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="referrer" content="no-referrer">
<title>zoorompt Experiment Report — {{.ExperimentID}}</title>
<style>
body{font-family:-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;margin:2rem;color:#141416;background:#fafafa;line-height:1.5}
h1,h2{margin:0 0 .75rem 0}
table{border-collapse:collapse;width:100%;margin:1rem 0;background:#fff}
th,td{border:1px solid #d4d4d8;padding:.5rem .75rem;text-align:left;font-size:.875rem}
th{background:#f4f4f5;font-weight:600}
code{font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:.8125rem}
.meta{color:#52525b;font-size:.875rem;margin-bottom:1.5rem}
</style>
</head>
<body>
<h1>zoorompt Experiment Report</h1>
<div class="meta">
  Experiment: <code>{{.ExperimentID}}</code> &middot; Status: <strong>{{.Status}}</strong> &middot; Data Class: <code>shareable</code> &middot; Created: <code>{{.CreatedAt}}</code>
</div>
<h2>Verdicts</h2>
<table>
  <thead><tr><th>Case</th><th>Grader</th><th>Arm A</th><th>Arm B</th><th>Env Failures</th><th>Result</th><th>Fisher p</th></tr></thead>
  <tbody>
  {{range .Verdicts}}
    <tr><td><code>{{.CaseID}}</code></td><td><code>{{.GraderID}}</code></td><td>{{.KA}}/{{.NA}}</td><td>{{.KB}}/{{.NB}}</td><td>{{.EnvFailures}}</td><td><strong>{{.Result}}</strong></td><td>{{printf "%.4f" .FisherP}}</td></tr>
  {{else}}
    <tr><td colspan="7">No verdicts recorded yet.</td></tr>
  {{end}}
  </tbody>
</table>
<h2>Runs</h2>
<table>
  <thead><tr><th>Run ID</th><th>Case</th><th>Arm</th><th>Repeat</th><th>Status</th><th>Cost (USD)</th><th>Tokens (in/out)</th><th>Duration (ms)</th></tr></thead>
  <tbody>
  {{range .Runs}}
    <tr><td><code>{{.ID}}</code></td><td><code>{{.CaseID}}</code></td><td>{{.Arm}}</td><td>{{.Repeat}}</td><td>{{.Status}}</td><td>{{printf "%.4f" .CostUSD}}</td><td>{{.TokensIn}}/{{.TokensOut}}</td><td>{{.DurationMS}}</td></tr>
  {{else}}
    <tr><td colspan="8">No runs recorded.</td></tr>
  {{end}}
  </tbody>
</table>
</body>
</html>
`))

func renderStaticShareableHTMLReport(
	exp store.Experiment,
	state store.ExperimentState,
	runs []store.Run,
	verdicts []store.Verdict,
) ([]byte, error) {
	var buf bytes.Buffer
	data := struct {
		ExperimentID string
		Status       string
		CreatedAt    string
		Runs         []store.Run
		Verdicts     []store.Verdict
	}{
		ExperimentID: exp.ID,
		Status:       state.Status,
		CreatedAt:    exp.CreatedAt,
		Runs:         runs,
		Verdicts:     verdicts,
	}
	if err := staticReportHTMLTmpl.Execute(&buf, data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// ============================================================================
// §4.4 Runs, Visual Decision Timeline, Context Ledger & Sandboxed Artifacts
// ============================================================================

// GET /api/runs/{runId}
func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	runID := r.PathValue("runId")
	bundle, err := s.deps.Store.GetRun(r.Context(), runID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	var answeredModels []string
	if bundle.Run.AnsweredModels != "" {
		_ = json.Unmarshal([]byte(bundle.Run.AnsweredModels), &answeredModels)
	}
	if answeredModels == nil {
		answeredModels = []string{}
	}

	writeJSON(w, http.StatusOK, RunDetailDTO{
		ID:                   bundle.Run.ID,
		RunKind:              bundle.Run.RunKind,
		ExperimentID:         strPtrOrNil(bundle.Run.ExperimentID),
		ProjectID:            strPtrOrNil(bundle.Run.ProjectID),
		VersionID:            strPtrOrNil(bundle.Run.VersionID),
		EnvironmentID:        strPtrOrNil(bundle.Run.EnvironmentID),
		CaseID:               strPtrOrNil(bundle.Run.CaseID),
		ScenarioID:           strPtrOrNil(bundle.Run.ScenarioID),
		Arm:                  strPtrOrNil(bundle.Run.Arm),
		Repeat:               bundle.Run.Repeat,
		Slot:                 bundle.Run.Slot,
		Order:                bundle.Run.Order,
		Status:               bundle.Run.Status,
		EnvFailureReason:     bundle.Run.EnvFailureReason,
		ContextCaptureStatus: bundle.Run.ContextCaptureStatus,
		SystemPromptHash:     bundle.Run.SystemPromptHash,
		ToolsHash:            bundle.Run.ToolsHash,
		AnsweredModels:       answeredModels,
		CostUSD:              bundle.Run.CostUSD,
		CostSource:           bundle.Run.CostSource,
		TokensIn:             bundle.Run.TokensIn,
		TokensOut:            bundle.Run.TokensOut,
		DurationMS:           bundle.Run.DurationMS,
		StartedAt:            bundle.Run.StartedAt,
		GraderResults:        toGraderResultDTOs(bundle.GraderResults),
		BehaviourEvents:      toBehaviourEventDTOs(bundle.BehaviourEvents),
		Artifacts:            s.describeArtifactDTOs(bundle.Artifacts),
	})
}

// GET /api/runs/{runId}/timeline
func (s *Server) handleGetRunTimeline(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	runID := r.PathValue("runId")
	bundle, err := s.deps.Store.GetRun(r.Context(), runID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, RunTimelineDTO{
		RunID:  bundle.Run.ID,
		Status: bundle.Run.Status,
		Steps:  toTraceStepDTOs(bundle.TraceSteps),
	})
}

// GET /api/runs/{runId}/context
func (s *Server) handleGetRunContext(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	runID := r.PathValue("runId")
	bundle, err := s.deps.Store.GetRun(r.Context(), runID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	turns := make([]RunContextTurnDTO, 0, len(bundle.ContextTurns))
	for _, ct := range bundle.ContextTurns {
		turns = append(turns, RunContextTurnDTO{
			RunID:            bundle.Run.ID,
			TurnSeq:          ct.TurnSeq,
			SystemPromptHash: ct.SystemPromptHash,
			ToolsHash:        ct.ToolsHash,
			MessagesBlob:     ct.MessagesBlob,
			Segments:         parseContextSegments(ct.SegmentsJSON),
			TokensIn:         ct.TokensIn,
			TokensCached:     ct.TokensCached,
			TokensOut:        ct.TokensOut,
			RecordedAt:       ct.RecordedAt,
		})
	}
	status := bundle.Run.ContextCaptureStatus
	if status == "" {
		status = "unknown"
	}
	writeJSON(w, http.StatusOK, RunContextLedgerDTO{
		RunID:                bundle.Run.ID,
		ContextCaptureStatus: status,
		Turns:                turns,
	})
}

// GET /api/runs/{runId}/divergence/{otherRunId}
func (s *Server) handleGetRunDivergence(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	runA, err := s.deps.Store.GetRun(r.Context(), r.PathValue("runId"))
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	runB, err := s.deps.Store.GetRun(r.Context(), r.PathValue("otherRunId"))
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	var storeUnits []store.ChangeUnit
	unitTexts := map[int]trace.ChangeUnitText{}
	if runA.Run.ExperimentID != "" {
		if exp, _, _, err := s.deps.Store.GetExperiment(r.Context(), runA.Run.ExperimentID); err == nil && exp.ChangeID != "" {
			if _, units, err := s.deps.Store.GetChangeByID(r.Context(), exp.ChangeID); err == nil {
				storeUnits = units
				for _, u := range units {
					var aTxt, bTxt string
					if u.ATextHash != "" {
						if b, err := s.deps.Store.Blobs().Get(u.ATextHash); err == nil {
							aTxt = string(b)
						}
					}
					if u.BTextHash != "" {
						if b, err := s.deps.Store.Blobs().Get(u.BTextHash); err == nil {
							bTxt = string(b)
						}
					}
					unitTexts[u.Seq] = trace.ChangeUnitText{AText: aTxt, BText: bTxt}
				}
			}
		}
	}

	report := trace.CompareDivergenceWithTexts(
		runA.Run.ID,
		runB.Run.ID,
		runA.TraceSteps,
		runB.TraceSteps,
		runA.BehaviourEvents,
		runB.BehaviourEvents,
		storeUnits,
		unitTexts,
	)
	writeJSON(w, http.StatusOK, toDivergenceReportDTO(report))
}

// GET /api/runs/{runId}/artifacts
func (s *Server) handleListRunArtifacts(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	runID := r.PathValue("runId")
	bundle, err := s.deps.Store.GetRun(r.Context(), runID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runId":     bundle.Run.ID,
		"artifacts": s.describeArtifactDTOs(bundle.Artifacts),
	})
}

// GET /api/runs/{runId}/artifacts/raw?kind=...&path=... (RT-03, N-10, N-12)
func (s *Server) handleGetRunArtifactRaw(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	runID := r.PathValue("runId")
	kind := strings.TrimSpace(r.URL.Query().Get("kind"))
	relPath := r.URL.Query().Get("path")
	if kind == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "kind query parameter is required", nil)
		return
	}

	// Canonical relative path validation (N-12): reject traversal, absolute paths, and private/.
	cleanRel, pathErr := validateArtifactRelPath(relPath)
	if pathErr != nil {
		if strings.Contains(pathErr.Error(), "private") {
			writeError(w, r, http.StatusBadRequest, CodePrivatePathRefused, pathErr.Error(), nil)
		} else {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, pathErr.Error(), nil)
		}
		return
	}

	artifacts, err := s.deps.Store.GetRunArtifacts(r.Context(), runID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	var matched *store.RunArtifact
	for i := range artifacts {
		if artifacts[i].Kind == kind && artifacts[i].Path == cleanRel {
			matched = &artifacts[i]
			break
		}
	}
	if matched == nil {
		writeError(w, r, http.StatusNotFound, CodeNotFound, "run artifact not found", map[string]any{
			"runId": runID,
			"kind":  kind,
			"path":  cleanRel,
		})
		return
	}

	raw, err := s.deps.Store.Blobs().Get(matched.Blob)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	filename := kind
	if cleanRel != "" {
		filename = sanitizeFilename(path.Base(cleanRel))
	}
	ct := detectArtifactContentType(cleanRel, raw)

	// RT-03: Raw artifact responses MUST enforce sandboxed CSP blocking scripts AND external beacons,
	// alongside Content-Disposition: attachment and X-Content-Type-Options: nosniff.
	w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func validateArtifactRelPath(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if strings.ContainsRune(raw, 0) || strings.Contains(raw, "\\") {
		return "", fmt.Errorf("invalid artifact path characters")
	}
	if strings.HasPrefix(raw, "/") {
		return "", fmt.Errorf("absolute artifact path is forbidden")
	}
	for _, seg := range strings.Split(raw, "/") {
		if seg == ".." {
			return "", fmt.Errorf("path traversal is forbidden")
		}
		if strings.EqualFold(seg, "private") {
			return "", fmt.Errorf("private path is refused")
		}
	}
	cleaned := path.Clean(raw)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", fmt.Errorf("artifact path escapes root")
	}
	return cleaned, nil
}

// ============================================================================
// §4.5 Server-Masked Blind Pairwise Voting (F-13)
// ============================================================================

// GET /api/experiments/{expId}/blind-pairs/next
func (s *Server) handleNextBlindPair(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	expID := r.PathValue("expId")
	if _, _, _, err := s.deps.Store.GetExperiment(r.Context(), expID); err != nil {
		mapDomainError(w, r, err)
		return
	}
	runs, err := s.deps.Store.ListExperimentRuns(r.Context(), expID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	votes, err := s.deps.Store.ListExperimentVotes(r.Context(), expID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	type pairKey struct {
		caseID string
		pair   string
	}
	voted := make(map[pairKey]bool, len(votes))
	for _, v := range votes {
		voted[pairKey{caseID: v.CaseID, pair: v.Pair}] = true
	}

	type armPair struct {
		caseID string
		repeat int
		pair   string
		armA   *store.Run
		armB   *store.Run
	}
	byKey := make(map[pairKey]*armPair)
	for i := range runs {
		run := runs[i]
		if run.RunKind != "experiment" || (run.Status != "passed" && run.Status != "failed") {
			continue
		}
		if run.Arm != "A" && run.Arm != "B" {
			continue
		}
		pairStr := strconv.Itoa(run.Repeat)
		k := pairKey{caseID: run.CaseID, pair: pairStr}
		ap, ok := byKey[k]
		if !ok {
			ap = &armPair{caseID: run.CaseID, repeat: run.Repeat, pair: pairStr}
			byKey[k] = ap
		}
		cp := run
		if run.Arm == "A" {
			ap.armA = &cp
		} else {
			ap.armB = &cp
		}
	}

	candidates := make([]*armPair, 0, len(byKey))
	for k, ap := range byKey {
		if ap.armA != nil && ap.armB != nil && !voted[k] {
			candidates = append(candidates, ap)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].caseID != candidates[j].caseID {
			return candidates[i].caseID < candidates[j].caseID
		}
		return candidates[i].repeat < candidates[j].repeat
	})

	if len(candidates) == 0 {
		writeError(w, r, http.StatusNotFound, CodeNotFound, "no unvoted blind pairs remaining for this experiment", nil)
		return
	}

	chosen := candidates[0]
	viewA, err := s.buildBlindArmView(r.Context(), chosen.armA.ID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	viewB, err := s.buildBlindArmView(r.Context(), chosen.armB.ID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	// Server-side cryptographic randomization of shown_first (F-13).
	shownFirst := "A"
	leftView, rightView := viewA, viewB
	if cryptoRandBit() == 1 {
		shownFirst = "B"
		leftView, rightView = viewB, viewA
	}

	pairID := store.NewULID()
	s.blindMu.Lock()
	s.blindPairs[pairID] = blindPairRecord{
		ExpID:      expID,
		CaseID:     chosen.caseID,
		Pair:       chosen.pair,
		ShownFirst: shownFirst,
		ArmARunID:  chosen.armA.ID,
		ArmBRunID:  chosen.armB.ID,
		CreatedAt:  s.clock().UTC(),
	}
	s.blindMu.Unlock()

	// Strictly BlindPairDTO — ZERO arm, versionId, label, shownFirst, or runId fields!
	writeJSON(w, http.StatusOK, BlindPairDTO{
		PairID: pairID,
		CaseID: chosen.caseID,
		Left:   leftView,
		Right:  rightView,
	})
}

// POST /api/experiments/{expId}/blind-votes
func (s *Server) handleSubmitBlindVote(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	expID := r.PathValue("expId")

	var req BlindVoteRequestDTO
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid blind vote payload: "+err.Error(), nil)
		return
	}
	req.PairID = strings.TrimSpace(req.PairID)
	req.Choice = strings.ToLower(strings.TrimSpace(req.Choice))
	if req.PairID == "" || (req.Choice != "left" && req.Choice != "right" && req.Choice != "tie") {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "pairId and choice (left|right|tie) are required", nil)
		return
	}

	// Atomically consume single-use pairId (prevents vote replay).
	s.blindMu.Lock()
	if s.consumedBlindPairs[req.PairID] {
		s.blindMu.Unlock()
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "blind pairId has already been voted", nil)
		return
	}
	rec, ok := s.blindPairs[req.PairID]
	if !ok || rec.ExpID != expID {
		s.blindMu.Unlock()
		writeError(w, r, http.StatusNotFound, CodeNotFound, "blind pairId not found for this experiment", nil)
		return
	}
	delete(s.blindPairs, req.PairID)
	s.consumedBlindPairs[req.PairID] = true
	s.blindMu.Unlock()

	// Resolve masked choice ("left" | "right" | "tie") back to actual Arm ("A" | "B" | "tie").
	var resolvedChoice string
	switch req.Choice {
	case "tie":
		resolvedChoice = "tie"
	case "left":
		resolvedChoice = rec.ShownFirst
	case "right":
		if rec.ShownFirst == "A" {
			resolvedChoice = "B"
		} else {
			resolvedChoice = "A"
		}
	}

	vote, err := s.deps.Store.AppendVote(r.Context(), store.Vote{
		ExperimentID: expID,
		CaseID:       rec.CaseID,
		Pair:         rec.Pair,
		ShownFirst:   rec.ShownFirst,
		Choice:       resolvedChoice,
		Voter:        "author",
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":     true,
		"voteId": vote.ID,
	})
}

func (s *Server) buildBlindArmView(ctx context.Context, runID string) (BlindArmViewDTO, error) {
	bundle, err := s.deps.Store.GetRun(ctx, runID)
	if err != nil {
		return BlindArmViewDTO{}, err
	}
	reply := s.readReplyFromArtifacts(bundle.Artifacts)

	files := make([]BlindFileDTO, 0)
	for _, art := range bundle.Artifacts {
		if art.Kind != "file" {
			continue
		}
		raw, err := s.deps.Store.Blobs().Get(art.Blob)
		if err != nil {
			continue
		}
		content := ""
		if utf8.Valid(raw) {
			content = string(raw)
		}
		files = append(files, BlindFileDTO{
			Path:        art.Path,
			ContentType: detectArtifactContentType(art.Path, raw),
			SizeBytes:   int64(len(raw)),
			Content:     content,
		})
	}

	// Strip promptRef & detailBlob so timeline nodes cannot leak version or run identity (F-13).
	timeline := make([]TraceStepDTO, 0, len(bundle.TraceSteps))
	for _, stp := range bundle.TraceSteps {
		dto := toTraceStepDTO(stp)
		dto.PromptRef = ""
		dto.DetailBlob = ""
		timeline = append(timeline, dto)
	}

	return BlindArmViewDTO{
		Reply:    reply,
		Files:    files,
		Timeline: timeline,
	}, nil
}

func cryptoRandBit() int {
	var b [1]byte
	_, _ = rand.Read(b[:])
	return int(b[0] & 1)
}

// ============================================================================
// Shared Experiment / Run Helpers
// ============================================================================

func (s *Server) experimentSummaryToDTO(ctx context.Context, sm store.ExperimentSummary) ExperimentSummaryDTO {
	var aVer, bVer string
	if ch, _, err := s.deps.Store.GetChangeByID(ctx, sm.Experiment.ChangeID); err == nil {
		aVer = ch.AVersion
		bVer = ch.BVersion
	}
	var runnerName, modelName string
	if env, err := s.deps.Store.GetEnvironment(ctx, sm.Experiment.EnvironmentID); err == nil {
		runnerName = env.Runner
		modelName = env.Model
	}
	name := "Experiment " + sm.Experiment.ID
	criteriaStr := ""
	if sm.Experiment.CriteriaBlob != "" {
		if raw, err := s.deps.Store.Blobs().Get(sm.Experiment.CriteriaBlob); err == nil {
			var doc struct {
				Criteria engine.Criteria `json:"criteria"`
			}
			if err := json.Unmarshal(raw, &doc); err == nil && doc.Criteria.Question != "" {
				name = doc.Criteria.Question
				criteriaStr = doc.Criteria.PassLine
			} else {
				var direct engine.Criteria
				if err := json.Unmarshal(raw, &direct); err == nil && direct.Question != "" {
					name = direct.Question
					criteriaStr = direct.PassLine
				} else {
					criteriaStr = string(raw)
				}
			}
		}
	}

	// Build target-case map for adoptionAllowed computation.
	targetSet := map[string]bool{}
	if _, _, expCases, err := s.deps.Store.GetExperiment(ctx, sm.Experiment.ID); err == nil {
		for _, ec := range expCases {
			if ec.IsTarget {
				targetSet[ec.CaseID] = true
			}
		}
	}
	summaries := grade.ToVerdictSummaries(sm.Verdicts, computeAdoptionAllowed(sm.Verdicts, targetSet))
	verdictsDTO := make([]VerdictDTO, 0, len(summaries))
	for _, vs := range summaries {
		verdictsDTO = append(verdictsDTO, VerdictDTO{
			CaseID:          vs.CaseID,
			GraderID:        vs.GraderID,
			KA:              vs.KA,
			NA:              vs.NA,
			KB:              vs.KB,
			NB:              vs.NB,
			EnvFailures:     vs.EnvFailures,
			Result:          vs.Result,
			FisherP:         vs.FisherP,
			AdoptionAllowed: vs.AdoptionAllowed,
		})
	}

	totalRuns := sm.CaseCount * sm.Experiment.RunsPerCase * 2
	if totalRuns < sm.CompletedRuns {
		totalRuns = sm.CompletedRuns
	}
	repeats := sm.Experiment.RunsPerCase
	if repeats < 1 {
		repeats = 1
	}

	return ExperimentSummaryDTO{
		ID:            sm.Experiment.ID,
		ProjectID:     sm.Experiment.ProjectID,
		Name:          name,
		AVersionID:    aVer,
		BVersionID:    bVer,
		Status:        sm.State.Status,
		Runner:        runnerName,
		Model:         modelName,
		Repeats:       repeats,
		SpentUSD:      sm.SpentUSD,
		CostCap:       sm.State.EffectiveCostCap,
		CompletedRuns: sm.CompletedRuns,
		TotalRuns:     totalRuns,
		Criteria:      criteriaStr,
		Verdicts:      verdictsDTO,
		CreatedAt:     sm.Experiment.CreatedAt,
	}
}

func (s *Server) readReplyFromArtifacts(artifacts []store.RunArtifact) string {
	if s.deps.Store == nil {
		return ""
	}
	for _, art := range artifacts {
		if art.Kind == "reply" && art.Blob != "" {
			if raw, err := s.deps.Store.Blobs().Get(art.Blob); err == nil {
				return string(raw)
			}
		}
	}
	return ""
}

func (s *Server) describeArtifactDTOs(artifacts []store.RunArtifact) []RunArtifactDTO {
	out := make([]RunArtifactDTO, 0, len(artifacts))
	for _, art := range artifacts {
		var size int64
		ct := "application/octet-stream"
		if s.deps.Store != nil && art.Blob != "" {
			if raw, err := s.deps.Store.Blobs().Get(art.Blob); err == nil {
				size = int64(len(raw))
				ct = detectArtifactContentType(art.Path, raw)
			}
		}
		out = append(out, RunArtifactDTO{
			Kind:        art.Kind,
			Path:        art.Path,
			Blob:        art.Blob,
			SizeBytes:   size,
			ContentType: ct,
		})
	}
	return out
}

func detectArtifactContentType(filePath string, raw []byte) string {
	switch strings.ToLower(path.Ext(filePath)) {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".json", ".jsonl":
		return "application/json; charset=utf-8"
	case ".md", ".txt", ".log", ".csv":
		return "text/plain; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	default:
		if len(raw) == 0 {
			return "text/plain; charset=utf-8"
		}
		return http.DetectContentType(raw)
	}
}

func sanitizeFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	res := b.String()
	if res == "" || res == "." || res == ".." {
		return "artifact.bin"
	}
	return res
}

func nonNilSlice[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

func computeAdoptionAllowed(verdicts []store.Verdict, targetSet map[string]bool) bool {
	caseVerdicts := make(map[string]store.Verdict)
	for _, v := range verdicts {
		if v.GraderID == "" {
			caseVerdicts[v.CaseID] = v
		} else if v.Result == grade.VerdictAWins {
			return false
		}
	}
	if len(caseVerdicts) == 0 {
		return false
	}
	for _, cv := range caseVerdicts {
		if cv.Result == grade.VerdictAWins {
			return false
		}
	}
	isAcceptable := func(v store.Verdict) bool {
		if v.Result == grade.VerdictBWins {
			return true
		}
		return v.Result == grade.VerdictTie && v.NB > 0 && v.KB == v.NB
	}
	if len(targetSet) == 0 {
		for _, cv := range caseVerdicts {
			if !isAcceptable(cv) {
				return false
			}
		}
		return true
	}
	for cid := range targetSet {
		cv, ok := caseVerdicts[cid]
		if !ok || !isAcceptable(cv) {
			return false
		}
	}
	return true
}

// Keep unused diff import satisfied when syncing diff helpers if needed.
var _ = diff.KindFile
