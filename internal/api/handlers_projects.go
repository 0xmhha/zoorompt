package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/0xmhha/zoorompt/internal/analyse"
	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

// GET /api/projects
func (s *Server) handleListProjects(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[ProjectDTO]{Items: []ProjectDTO{}, NextCursor: nil})
		return
	}
	projects, err := s.deps.Store.ListProjects(r.Context())
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	items := make([]ProjectDTO, 0, len(projects))
	for _, p := range projects {
		items = append(items, ProjectDTO{
			ID:        p.ID,
			Name:      p.Name,
			DataClass: string(p.DataClass),
			CreatedAt: p.CreatedAt,
		})
	}
	page, nextCursor := paginateSlice(items, func(p ProjectDTO) string { return p.ID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[ProjectDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// POST /api/projects
func (s *Server) handleCreateProject(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	var req struct {
		Name                string `json:"name"`
		DataClass           string `json:"dataClass"`
		ConfirmRemoteBackup bool   `json:"confirmRemoteBackup"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid project JSON payload: "+err.Error(), nil)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.DataClass = strings.TrimSpace(req.DataClass)
	if req.Name == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "project name is required", nil)
		return
	}
	switch store.DataClass(req.DataClass) {
	case store.ClassShareable, store.ClassRedacted, store.ClassLocalOnly:
	default:
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "dataClass must be shareable, redacted, or local-only", map[string]any{
			"dataClass": req.DataClass,
		})
		return
	}

	// D-10b: Creating a local-only project while a remote backup target is active requires explicit consent.
	if store.DataClass(req.DataClass) == store.ClassLocalOnly && s.isRemoteBackupActive() && !req.ConfirmRemoteBackup {
		writeError(w, r, http.StatusConflict, CodeRemoteBackupConsentReq, "remote backup target is active; confirmRemoteBackup=true is required to create a local-only project (D-10b)", map[string]any{
			"dataClass":          req.DataClass,
			"remoteBackupActive": true,
		})
		return
	}

	proj, err := s.deps.Store.CreateProject(r.Context(), req.Name, store.DataClass(req.DataClass))
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, ProjectDTO{
		ID:        proj.ID,
		Name:      proj.Name,
		DataClass: string(proj.DataClass),
		CreatedAt: proj.CreatedAt,
	})
}

// POST /api/projects/{projectId}/versions/import
func (s *Server) handleImportVersion(w http.ResponseWriter, r *http.Request) {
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
		Path             string          `json:"path"`
		LocalPath        string          `json:"localPath"`
		Kind             string          `json:"kind"`
		Files            json.RawMessage `json:"files"`
		ParentVersionID  string          `json:"parentVersionId"`
		Label            string          `json:"label"`
		OriginKind       string          `json:"originKind"`
		OriginID         string          `json:"originId"`
		ConfirmElevation bool            `json:"confirmElevation"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid import payload: "+err.Error(), nil)
		return
	}

	originKind := strings.TrimSpace(req.OriginKind)
	if originKind == "" {
		originKind = diff.OriginImport
	}

	srcPath := strings.TrimSpace(req.Path)
	if srcPath == "" {
		srcPath = strings.TrimSpace(req.LocalPath)
	}

	var (
		report diff.ImportReport
		err    error
	)
	if srcPath != "" {
		report, err = diff.ImportPath(r.Context(), s.deps.Store, projectID, srcPath, req.ParentVersionID, req.Label, originKind, req.ConfirmElevation)
	} else if len(req.Files) > 0 {
		filesMap, parseErr := parseFlexibleFiles(req.Files)
		if parseErr != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, parseErr.Error(), nil)
			return
		}
		report, err = diff.ImportInlineFiles(r.Context(), s.deps.Store, projectID, req.Kind, filesMap, req.ParentVersionID, req.Label, originKind, req.OriginID, req.ConfirmElevation)
	} else {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "either path/localPath or files is required", nil)
		return
	}

	if err != nil {
		if errors.Is(err, diff.ErrClassElevationConfirmRequired) {
			affected := make([]ProjectDTO, 0, len(report.ElevationImpact.AffectedProjects))
			for _, ap := range report.ElevationImpact.AffectedProjects {
				affected = append(affected, ProjectDTO{
					ID:        ap.ID,
					Name:      ap.Name,
					DataClass: string(ap.DataClass),
					CreatedAt: ap.CreatedAt,
				})
			}
			mapDomainError(w, r, err, map[string]any{
				"versionId":        report.VersionID,
				"currentClass":     string(report.ElevationImpact.CurrentClass),
				"newClass":         string(report.ElevationImpact.NewClass),
				"affectedProjects": affected,
			})
			return
		}
		mapDomainError(w, r, err)
		return
	}

	verDTO, err := s.buildVersionDTO(r.Context(), projectID, report.VersionID, true)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	s.broadcastPromptSaved(r.Context(), projectID, verDTO)

	writeJSON(w, http.StatusCreated, map[string]any{
		"version":       verDTO,
		"diagnostics":   report.Diagnostics,
		"excludedPaths": report.ExcludedPaths,
	})
}

// POST /api/projects/{projectId}/versions
func (s *Server) handleSaveVersion(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	projectID := r.PathValue("projectId")
	proj, err := s.deps.Store.GetProject(r.Context(), projectID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	var req struct {
		Kind                        string          `json:"kind"`
		ParentVersionID             *string         `json:"parentVersionId"`
		Label                       string          `json:"label"`
		OriginKind                  string          `json:"originKind"`
		OriginID                    string          `json:"originId"`
		Files                       json.RawMessage `json:"files"`
		ConfirmElevation            bool            `json:"confirmElevation"`
		AcknowledgeSecurityFindings bool            `json:"acknowledgeSecurityFindings"`
		FloorSourceKind             string          `json:"floorSourceKind"`
		FloorSourceID               string          `json:"floorSourceId"`
		FloorDataClass              string          `json:"floorDataClass"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid version payload: "+err.Error(), nil)
		return
	}
	filesMap, err := parseFlexibleFiles(req.Files)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), nil)
		return
	}
	originKind := strings.TrimSpace(req.OriginKind)
	if originKind == "" {
		originKind = diff.OriginEdit
	}
	parentID := ""
	if req.ParentVersionID != nil {
		parentID = strings.TrimSpace(*req.ParentVersionID)
	}

	// N-11 / RT-07: Statically scan candidate suggestion/fix edits BEFORE mutating storage.
	var scannedFindings []FixSecurityFindingDTO
	if originKind == diff.OriginSuggestion || originKind == diff.OriginFix {
		paths := make([]string, 0, len(filesMap))
		for p := range filesMap {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		edits := make([]plugins.TextEdit, 0, len(paths))
		for _, p := range paths {
			edits = append(edits, plugins.TextEdit{
				File: p,
				Range: plugins.LSPRange{
					Start: plugins.LSPPosition{Line: 1, Character: 0},
					End:   plugins.LSPPosition{Line: 1, Character: 0},
				},
				NewText: string(filesMap[p]),
			})
		}
		rawFindings := plugins.ScanCandidateFixes(edits)
		if len(rawFindings) > 0 {
			scannedFindings = toFixSecurityFindingDTOs(rawFindings)
			hasHigh := false
			for _, sf := range rawFindings {
				if strings.EqualFold(sf.Severity, "high") {
					hasHigh = true
					break
				}
			}
			outcome := "allow:acknowledged_security_findings"
			if hasHigh && !req.AcknowledgeSecurityFindings {
				outcome = "deny:SUSPICIOUS_CANDIDATE_FIX"
			}
			var auditSeq int64
			if auditRow, aErr := s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
				Actor:       "author",
				Action:      "security.candidate_fix_scan",
				Target:      projectID,
				Destination: "local",
				DataClass:   string(proj.DataClass),
				Outcome:     outcome,
			}); aErr == nil {
				auditSeq = auditRow.Seq
			}
			s.PublishSecurityAlert(
				"SUSPICIOUS_CANDIDATE_FIX",
				"",
				fmt.Sprintf("Candidate %s edit triggered %d static security finding(s) (N-11).", originKind, len(rawFindings)),
				auditSeq,
			)
			if hasHigh && !req.AcknowledgeSecurityFindings {
				mapDomainError(w, r, analyse.ErrSecurityScanFlagged, map[string]any{
					"securityFindings": scannedFindings,
					"auditSeq":         auditSeq,
				})
				return
			}
		}
	}

	report, err := diff.ImportInlineFiles(
		r.Context(),
		s.deps.Store,
		projectID,
		req.Kind,
		filesMap,
		parentID,
		req.Label,
		originKind,
		req.OriginID,
		req.ConfirmElevation,
	)
	if err != nil {
		if errors.Is(err, diff.ErrClassElevationConfirmRequired) {
			mapDomainError(w, r, err, map[string]any{
				"versionId":    report.VersionID,
				"currentClass": string(report.ElevationImpact.CurrentClass),
				"newClass":     string(report.ElevationImpact.NewClass),
			})
			return
		}
		mapDomainError(w, r, err)
		return
	}

	// QA1-m02 / QA1-R01 / D-10f: derive version_floor server-side for suggestion/fix origins so a client
	// can never downgrade a local-only claim, review, or parent version into shareable, while ALWAYS
	// emitting a valid version_floor.source_kind ('claim' | 'review' | 'suggestion' | 'analysis').
	floorKind := strings.TrimSpace(req.FloorSourceKind)
	floorID := strings.TrimSpace(req.FloorSourceID)
	var floorClasses []store.DataClass
	if req.FloorDataClass != "" {
		floorClasses = append(floorClasses, store.DataClass(req.FloorDataClass))
	}
	if originKind == diff.OriginSuggestion || originKind == diff.OriginFix {
		if floorID == "" {
			floorID = strings.TrimSpace(req.OriginID)
		}
		matchedKind := ""
		if floorID != "" {
			if cls, err := s.deps.Store.EffectiveClaimClass(r.Context(), floorID); err == nil {
				floorClasses = append(floorClasses, cls)
				matchedKind = "claim"
			} else if cls, err := s.deps.Store.EffectiveReviewClass(r.Context(), floorID); err == nil {
				floorClasses = append(floorClasses, cls)
				matchedKind = "review"
			} else if cls, err := s.deps.Store.EffectiveAnalysisClass(r.Context(), floorID); err == nil {
				floorClasses = append(floorClasses, cls)
				matchedKind = "analysis"
			}
		}
		if parentID != "" {
			if cls, err := s.deps.Store.EffectiveVersionClass(r.Context(), parentID); err == nil {
				floorClasses = append(floorClasses, cls)
			}
		}
		if matchedKind != "" {
			floorKind = matchedKind
		}
		// Normalize any empty or non-schema floorKind (e.g., originKind=="fix") to canonical "suggestion".
		switch floorKind {
		case "claim", "review", "suggestion", "analysis":
		default:
			floorKind = "suggestion"
		}
	}
	if floorKind != "" && floorID != "" && len(floorClasses) > 0 {
		derivedFloor := store.MaxClass(floorClasses...)
		if fErr := s.deps.Store.AddVersionFloor(r.Context(), report.VersionID, floorKind, floorID, derivedFloor); fErr != nil {
			mapDomainError(w, r, fErr)
			return
		}
	}

	verDTO, err := s.buildVersionDTO(r.Context(), projectID, report.VersionID, true)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	if len(scannedFindings) > 0 {
		verDTO.SecurityFindings = scannedFindings
	}

	s.broadcastPromptSaved(r.Context(), projectID, verDTO)
	writeJSON(w, http.StatusCreated, verDTO)
}

// POST /api/projects/{projectId}/prompt-changed (F-29, F-31: deterministic linters only + WS plugin.diagnostics)
func (s *Server) handlePromptChanged(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	projectID := r.PathValue("projectId")
	proj, err := s.deps.Store.GetProject(r.Context(), projectID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	var req struct {
		File          string `json:"file"`
		Content       string `json:"content"`
		BaseVersionID string `json:"baseVersionId"`
		TargetModel   string `json:"targetModel"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid prompt-changed payload: "+err.Error(), nil)
		return
	}
	cleanFile, pathErr := validateArtifactRelPath(strings.TrimSpace(req.File))
	if pathErr != nil || cleanFile == "" {
		if pathErr != nil && strings.Contains(pathErr.Error(), "private") {
			writeError(w, r, http.StatusBadRequest, CodePrivatePathRefused, pathErr.Error(), nil)
		} else {
			msg := "file is required"
			if pathErr != nil {
				msg = pathErr.Error()
			}
			writeError(w, r, http.StatusBadRequest, CodeValidationError, msg, nil)
		}
		return
	}

	effClass := proj.DataClass
	if baseID := strings.TrimSpace(req.BaseVersionID); baseID != "" {
		if vc, vErr := s.deps.Store.EffectiveVersionClass(r.Context(), baseID); vErr == nil {
			effClass = store.MaxClass(effClass, vc)
		}
	}

	allDiags := []DiagnosticDTO{}
	allCards := []UICardDTO{}

	if inv := s.pluginInvoker(); inv != nil {
		// 1. Broadcast F-31 prompt.changed event (Host strictly restricts delivery to deterministic plugins: network=false & llmCalls=false).
		_, _ = inv.BroadcastEvent(r.Context(), plugins.EventPromptChanged, effClass, plugins.PromptChangedEventPayload{
			ProjectID:     projectID,
			BaseVersionID: strings.TrimSpace(req.BaseVersionID),
			File:          cleanFile,
			Text:          req.Content,
		})

		// 2. Invoke active deterministic linter plugins to collect live LSP diagnostics and declarative UI cards.
		if installed, lErr := s.deps.Store.ListPluginsWithState(r.Context()); lErr == nil {
			for _, pws := range installed {
				if pws.Action != "approved" && pws.Action != "reenabled" && pws.Action != "upgraded" {
					continue
				}
				var manifest plugins.Manifest
				if pws.Install.ManifestBlob != "" {
					if raw, rErr := s.deps.Store.Blobs().Get(pws.Install.ManifestBlob); rErr == nil {
						_ = json.Unmarshal(raw, &manifest)
					}
				}
				hasLinter := false
				for _, ep := range manifest.ExtensionPoints {
					if ep == "linter" {
						hasLinter = true
						break
					}
				}
				if !hasLinter {
					continue
				}
				var granted plugins.Permissions
				if pws.GrantedPermissions != "" {
					_ = json.Unmarshal([]byte(pws.GrantedPermissions), &granted)
				} else {
					granted = manifest.Permissions
				}
				// F-31 strict deterministic linter rule: NEVER invoke networked or LLM plugins on keystroke edits.
				if granted.Network.Allowed || granted.LLMCalls.Allowed {
					continue
				}
				allowedClass := false
				for _, dc := range granted.DataClasses {
					if dc == string(effClass) {
						allowedClass = true
						break
					}
				}
				if !allowedClass {
					continue
				}

				res, iErr := inv.InvokeLinter(r.Context(), pws.Install.InstallID, effClass, plugins.LinterCheckParams{
					ProjectID:   projectID,
					VersionID:   strings.TrimSpace(req.BaseVersionID),
					TargetModel: strings.TrimSpace(req.TargetModel),
					Files: []plugins.PromptFile{
						{Path: cleanFile, Text: req.Content},
					},
				})
				if iErr != nil {
					continue
				}
				allDiags = append(allDiags, toDiagnosticDTOs(res.Diagnostics)...)
				allCards = append(allCards, toUICardDTOs(res.UICards)...)
			}
		}

		// 3. Publish aggregated live diagnostics over WebSocket.
		s.hub.Publish("plugin.diagnostics", WSPluginDiagnosticsPayload{
			ProjectID:   projectID,
			File:        cleanFile,
			Diagnostics: allDiags,
			UICards:     allCards,
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"projectId":   projectID,
		"file":        cleanFile,
		"diagnostics": allDiags,
		"uiCards":     allCards,
	})
}

// GET /api/projects/{projectId}/versions
func (s *Server) handleListVersions(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[VersionDTO]{Items: []VersionDTO{}, NextCursor: nil})
		return
	}
	projectID := r.PathValue("projectId")
	if _, err := s.deps.Store.GetProject(r.Context(), projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}
	list, err := s.deps.Store.ListProjectVersions(r.Context(), projectID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	items := make([]VersionDTO, 0, len(list))
	for _, vwl := range list {
		dto := s.versionWithLineageToDTO(vwl, true)
		items = append(items, dto)
	}
	page, nextCursor := paginateSlice(items, func(v VersionDTO) string { return v.ID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[VersionDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// GET /api/versions/{versionId}
func (s *Server) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	versionID := r.PathValue("versionId")
	projectID := strings.TrimSpace(r.URL.Query().Get("projectId"))

	dto, err := s.buildVersionDTO(r.Context(), projectID, versionID, true)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

// POST /api/changes
func (s *Server) handleComputeChanges(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	var req struct {
		AVersionID string `json:"aVersionId"`
		BVersionID string `json:"bVersionId"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid change request: "+err.Error(), nil)
		return
	}
	req.AVersionID = strings.TrimSpace(req.AVersionID)
	req.BVersionID = strings.TrimSpace(req.BVersionID)
	if req.AVersionID == "" || req.BVersionID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "aVersionId and bVersionId are required", nil)
		return
	}

	ch, units, err := diff.ComputeAndSaveChange(r.Context(), s.deps.Store, req.AVersionID, req.BVersionID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"changeId":    ch.ID,
		"aVersionId":  ch.AVersion,
		"bVersionId":  ch.BVersion,
		"createdAt":   ch.CreatedAt,
		"changeUnits": toChangeUnitDTOs(units),
	})
}

// GET /api/diffs/synchronized?a=&b=&experimentId=&caseId=&repeat=
func (s *Server) handleSyncedDiff(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	q := r.URL.Query()
	aVer := strings.TrimSpace(q.Get("a"))
	bVer := strings.TrimSpace(q.Get("b"))
	expID := strings.TrimSpace(q.Get("experimentId"))
	caseID := strings.TrimSpace(q.Get("caseId"))
	repeat := parseIntQuery(q.Get("repeat"), 0, 0, 10000)

	bundle, err := diff.BuildSyncedDiffBundle(r.Context(), s.deps.Store, aVer, bVer, expID, caseID, repeat)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	dto := SyncedDiffBundleDTO{
		AVersionID:          bundle.AVersionID,
		BVersionID:          bundle.BVersionID,
		ExperimentID:        bundle.ExperimentID,
		CaseID:              bundle.CaseID,
		FileDiffs:           toFileDiffDTOs(bundle.FileDiffs),
		ChangeUnits:         toChangeUnitDTOs(bundle.ChangeUnits),
		WrittenFileDiffs:    toFileDiffDTOs(bundle.WrittenFileDiffs),
		ContextDeltas:       toContextTurnDeltaDTOs(bundle.ContextDeltas),
		FirstDivergenceStep: bundle.FirstDivergenceStep,
	}
	if bundle.ExperimentID != "" {
		repVal := bundle.Repeat
		dto.Repeat = &repVal
	}
	if bundle.ReplyDiff != nil {
		dto.ReplyDiff = &TextDiffDTO{
			ARunID: bundle.ReplyDiff.ARunID,
			BRunID: bundle.ReplyDiff.BRunID,
			AText:  bundle.ReplyDiff.AText,
			BText:  bundle.ReplyDiff.BText,
			Hunks:  toDiffHunkDTOs(bundle.ReplyDiff.Hunks),
		}

		// Compute firstDivergenceStep via internal/trace across the paired Arm A & Arm B runs (F-40).
		if stepsA, errA := s.deps.Store.GetRunTraceSteps(r.Context(), bundle.ReplyDiff.ARunID); errA == nil {
			if stepsB, errB := s.deps.Store.GetRunTraceSteps(r.Context(), bundle.ReplyDiff.BRunID); errB == nil {
				behavA, _ := s.deps.Store.GetRunBehaviourEvents(r.Context(), bundle.ReplyDiff.ARunID)
				behavB, _ := s.deps.Store.GetRunBehaviourEvents(r.Context(), bundle.ReplyDiff.BRunID)
				storeUnits, unitTexts := toTraceChangeUnits(bundle.ChangeUnits)
				div := trace.CompareDivergenceWithTexts(
					bundle.ReplyDiff.ARunID,
					bundle.ReplyDiff.BRunID,
					stepsA,
					stepsB,
					behavA,
					behavB,
					storeUnits,
					unitTexts,
				)
				dto.FirstDivergenceStep = div.FirstDivergenceStep
			}
		}
	}

	// Attach verdict delta when experimentId is present (F-14).
	if bundle.ExperimentID != "" {
		verdicts, _ := s.deps.Store.ListExperimentVerdicts(r.Context(), bundle.ExperimentID)
		exp, _, expCases, expErr := s.deps.Store.GetExperiment(r.Context(), bundle.ExperimentID)
		targetSet := make(map[string]bool)
		if expErr == nil {
			for _, ec := range expCases {
				if ec.IsTarget {
					targetSet[ec.CaseID] = true
				}
			}
		}
		summaries := grade.ToVerdictSummaries(verdicts, computeAdoptionAllowed(verdicts, targetSet))
		vDTOs := make([]VerdictDTO, 0, len(summaries))
		for _, vs := range summaries {
			vDTOs = append(vDTOs, VerdictDTO{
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

		var costDelta float64
		var durDelta, tokInDelta, tokOutDelta int64
		if bundle.MetricDelta != nil {
			costDelta = anyToFloat64(bundle.MetricDelta["costDeltaUsd"])
			durDelta = anyToInt64(bundle.MetricDelta["durationDeltaMs"])
			tokInDelta = anyToInt64(bundle.MetricDelta["tokensInDelta"])
			tokOutDelta = anyToInt64(bundle.MetricDelta["tokensOutDelta"])
		}

		confounds := []string{}
		if expErr == nil && exp.EnvironmentID != "" {
			if envA, eErr := s.deps.Store.GetEnvironment(r.Context(), exp.EnvironmentID); eErr == nil {
				// Check whether any run in this experiment executed under a different auth_mode (D-09).
				if runs, rErr := s.deps.Store.ListExperimentRuns(r.Context(), bundle.ExperimentID); rErr == nil {
					seenEnv := map[string]bool{envA.ID: true}
					for _, run := range runs {
						if run.EnvironmentID != "" && !seenEnv[run.EnvironmentID] {
							seenEnv[run.EnvironmentID] = true
							if envB, eErr2 := s.deps.Store.GetEnvironment(r.Context(), run.EnvironmentID); eErr2 == nil {
								if isConf, warn := runners.CheckAuthModeConfound(envA, envB); isConf && warn != "" {
									confounds = append(confounds, warn)
								}
							}
						}
					}
				}
			}
		}

		dto.VerdictDelta = &VerdictDeltaDTO{
			Verdicts:         vDTOs,
			CostDeltaUSD:     costDelta,
			DurationDeltaMS:  durDelta,
			TokensInDelta:    tokInDelta,
			TokensOutDelta:   tokOutDelta,
			ConfoundWarnings: confounds,
		}
	}

	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) buildVersionDTO(ctx context.Context, projectID, versionID string, includeFiles bool) (VersionDTO, error) {
	pv, err := s.deps.Store.GetPromptVersion(ctx, versionID)
	if err != nil {
		return VersionDTO{}, err
	}
	effClass, err := s.deps.Store.EffectiveVersionClass(ctx, versionID)
	if err != nil {
		effClass = store.ClassLocalOnly
	}
	floors, err := s.deps.Store.GetVersionFloors(ctx, versionID)
	if err != nil {
		return VersionDTO{}, err
	}

	var lineage []store.VersionLineage
	if projectID != "" {
		allLin, err := s.deps.Store.GetVersionLineage(ctx, projectID)
		if err == nil {
			for _, l := range allLin {
				if l.VersionID == versionID {
					lineage = append(lineage, l)
				}
			}
		}
	} else {
		if projs, pErr := s.deps.Store.ListProjects(ctx); pErr == nil {
			for _, p := range projs {
				if allLin, lErr := s.deps.Store.GetVersionLineage(ctx, p.ID); lErr == nil {
					for _, l := range allLin {
						if l.VersionID == versionID {
							lineage = append(lineage, l)
						}
					}
				}
			}
		}
	}

	return s.versionWithLineageToDTO(store.VersionWithLineage{
		Version:        pv,
		EffectiveClass: effClass,
		Lineage:        lineage,
		Floors:         floors,
	}, includeFiles), nil
}

func (s *Server) versionWithLineageToDTO(vwl store.VersionWithLineage, includeFiles bool) VersionDTO {
	linDTOs := make([]VersionLineageDTO, 0, len(vwl.Lineage))
	for _, l := range vwl.Lineage {
		linDTOs = append(linDTOs, VersionLineageDTO{
			ID:              l.ID,
			ProjectID:       l.ProjectID,
			VersionID:       l.VersionID,
			ParentVersionID: strPtrOrNil(l.ParentVersionID),
			Label:           l.Label,
			OriginKind:      l.OriginKind,
			OriginID:        l.OriginID,
			CreatedAt:       l.CreatedAt,
		})
	}
	floorDTOs := make([]VersionFloorDTO, 0, len(vwl.Floors))
	for _, f := range vwl.Floors {
		floorDTOs = append(floorDTOs, VersionFloorDTO{
			VersionID:  f.VersionID,
			SourceKind: f.SourceKind,
			SourceID:   f.SourceID,
			DataClass:  string(f.DataClass),
			AddedAt:    f.AddedAt,
		})
	}

	var filesDTO []VersionFileDTO
	if includeFiles && s.deps.Store != nil && vwl.Version.ManifestBlob != "" {
		if rawFiles, entries, err := diff.ReadVersionFiles(s.deps.Store, vwl.Version.ManifestBlob); err == nil {
			filesDTO = make([]VersionFileDTO, 0, len(entries))
			for _, e := range entries {
				fd := VersionFileDTO{
					Path:      e.Path,
					Mode:      e.Mode,
					BlobHash:  e.BlobHash,
					SizeBytes: e.Size,
				}
				if b, ok := rawFiles[e.Path]; ok && utf8.Valid(b) {
					fd.Content = string(b)
				}
				filesDTO = append(filesDTO, fd)
			}
		}
	}

	return VersionDTO{
		ID:                 vwl.Version.ID,
		Kind:               vwl.Version.Kind,
		ManifestBlob:       vwl.Version.ManifestBlob,
		EffectiveDataClass: string(vwl.EffectiveClass),
		Lineage:            linDTOs,
		Floors:             floorDTOs,
		Files:              filesDTO,
		CreatedAt:          vwl.Version.CreatedAt,
	}
}

func (s *Server) broadcastPromptSaved(ctx context.Context, projectID string, ver VersionDTO) {
	inv := s.pluginInvoker()
	if inv == nil {
		return
	}
	parentID := ""
	if len(ver.Lineage) > 0 {
		last := ver.Lineage[len(ver.Lineage)-1]
		if last.ParentVersionID != nil {
			parentID = *last.ParentVersionID
		}
	}
	payload := plugins.PromptSavedEventPayload{
		ProjectID:    projectID,
		VersionID:    ver.ID,
		ParentID:     parentID,
		Kind:         ver.Kind,
		ManifestBlob: ver.ManifestBlob,
	}
	_, _ = inv.BroadcastEvent(ctx, plugins.EventPromptSaved, store.DataClass(ver.EffectiveDataClass), payload)
}

func parseFlexibleFiles(raw json.RawMessage) (map[string][]byte, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, errors.New("files is required")
	}
	out := make(map[string][]byte)
	if strings.HasPrefix(trimmed, "[") {
		var list []struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(raw, &list); err != nil {
			return nil, errors.New("invalid files array: " + err.Error())
		}
		for _, item := range list {
			if strings.TrimSpace(item.Path) == "" {
				return nil, errors.New("file entry path must not be empty")
			}
			out[item.Path] = []byte(item.Content)
		}
		return out, nil
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, errors.New("invalid files map: " + err.Error())
	}
	for k, v := range m {
		if strings.TrimSpace(k) == "" {
			return nil, errors.New("file path key must not be empty")
		}
		out[k] = []byte(v)
	}
	return out, nil
}

func toTraceChangeUnits(units []diff.ChangeUnitResult) ([]store.ChangeUnit, map[int]trace.ChangeUnitText) {
	storeUnits := make([]store.ChangeUnit, 0, len(units))
	texts := make(map[int]trace.ChangeUnitText, len(units))
	for _, u := range units {
		storeUnits = append(storeUnits, store.ChangeUnit{
			Seq:       u.Seq,
			Kind:      u.Kind,
			Scope:     u.Scope,
			File:      u.File,
			ARange:    u.ARange,
			BRange:    u.BRange,
			ATextHash: u.ATextHash,
			BTextHash: u.BTextHash,
		})
		texts[u.Seq] = trace.ChangeUnitText{AText: u.AText, BText: u.BText}
	}
	return storeUnits, texts
}

func anyToFloat64(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case float32:
		return float64(n)
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}

func anyToInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	default:
		return 0
	}
}
