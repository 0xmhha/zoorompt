package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"

	"github.com/0xmhha/zoorompt/internal/analyse"
	"github.com/0xmhha/zoorompt/internal/backup"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/publish"
	"github.com/0xmhha/zoorompt/internal/review"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
	zsync "github.com/0xmhha/zoorompt/internal/sync"
	"github.com/0xmhha/zoorompt/internal/tutorial"
)

// ============================================================================
// §4.6 Guides, Reviews, Lenses, Analyses, Claims, Rule Evidence & History Search
// ============================================================================

// GET /api/guides?layer=...
func (s *Server) handleListGuides(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[GuideEntryDTO]{Items: []GuideEntryDTO{}, NextCursor: nil})
		return
	}
	layer := strings.TrimSpace(r.URL.Query().Get("layer"))
	entries, err := s.deps.Store.ListGuideEntries(r.Context(), layer)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	dtos := make([]GuideEntryDTO, 0, len(entries))
	for _, g := range entries {
		dtos = append(dtos, toGuideEntryDTO(s.deps.Store, g, true))
	}
	page, nextCursor := paginateSlice(dtos, func(g GuideEntryDTO) string { return g.Hash }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[GuideEntryDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// POST /api/guides
func (s *Server) handleRegisterGuide(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	var in review.RegisterGuideInput
	if err := decodeJSON(r, &in, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid guide payload: "+err.Error(), nil)
		return
	}
	entry, err := review.RegisterGuideEntry(r.Context(), s.deps.Store, in)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toGuideEntryDTO(s.deps.Store, entry, true))
}

// GET /api/guides/compose?targetModel=...&vendor=...
func (s *Server) handleComposeGuideSet(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	targetModel := strings.TrimSpace(r.URL.Query().Get("targetModel"))
	vendor := strings.TrimSpace(r.URL.Query().Get("vendor"))
	if targetModel == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "targetModel query parameter is required", nil)
		return
	}
	gs, entries, err := review.ComposeGuideSet(r.Context(), s.deps.Store, targetModel, vendor)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	entryDTOs := make([]GuideEntryDTO, 0, len(entries))
	for _, g := range entries {
		entryDTOs = append(entryDTOs, toGuideEntryDTO(s.deps.Store, g, true))
	}
	writeJSON(w, http.StatusOK, GuideComposeResponseDTO{
		GuideSet: toGuideSetDTO(gs),
		Entries:  entryDTOs,
	})
}

// POST /api/guides/import-pack (F-30: import layered guide entries from a guidePack plugin)
func (s *Server) handleImportGuidePack(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	inv := s.pluginInvoker()
	if inv == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "plugin invoker is not configured", nil)
		return
	}
	var req struct {
		InstallID string  `json:"installId"`
		Since     *string `json:"since"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid guide-pack import payload: "+err.Error(), nil)
		return
	}
	req.InstallID = strings.TrimSpace(req.InstallID)
	if req.InstallID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "installId is required", nil)
		return
	}

	entries, err := review.ImportFromGuidePackSince(r.Context(), s.deps.Store, inv, req.InstallID, req.Since)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	entryDTOs := make([]GuideEntryDTO, 0, len(entries))
	for _, g := range entries {
		entryDTOs = append(entryDTOs, toGuideEntryDTO(s.deps.Store, g, true))
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":            true,
		"importedCount": len(entryDTOs),
		"entries":       entryDTOs,
	})
}

// GET /api/reviews?projectId=...&versionId=...
func (s *Server) handleListReviews(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[ReviewDTO]{Items: []ReviewDTO{}, NextCursor: nil})
		return
	}
	projectID := strings.TrimSpace(r.URL.Query().Get("projectId"))
	versionID := strings.TrimSpace(r.URL.Query().Get("versionId"))
	if projectID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "projectId query parameter is required", nil)
		return
	}
	revs, err := s.deps.Store.ListProjectReviews(r.Context(), projectID, versionID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	items := make([]ReviewDTO, 0, len(revs))
	for _, rev := range revs {
		items = append(items, s.hydrateReviewDTO(r.Context(), rev))
	}
	page, nextCursor := paginateSlice(items, func(rv ReviewDTO) string { return rv.ID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[ReviewDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

func (s *Server) hydrateReviewDTO(ctx context.Context, rev store.Review) ReviewDTO {
	effClass, err := s.deps.Store.EffectiveReviewClass(ctx, rev.ID)
	if err != nil {
		effClass = store.ClassLocalOnly
	}
	var gsPtr *GuideSetDTO
	if rev.GuideSetID != "" {
		if gs, gErr := s.deps.Store.GetGuideSet(ctx, rev.GuideSetID); gErr == nil {
			dto := toGuideSetDTO(gs)
			gsPtr = &dto
		}
	}

	dto := ReviewDTO{
		ID:               rev.ID,
		ProjectID:        rev.ProjectID,
		VersionID:        rev.VersionID,
		GuideSetID:       rev.GuideSetID,
		Model:            rev.Model,
		Effort:           rev.Effort,
		LensVersion:      rev.LensVersion,
		OutputBlob:       rev.OutputBlob,
		CostUSD:          rev.CostUSD,
		CreatedAt:        rev.CreatedAt,
		Cached:           true,
		EffectiveClass:   string(effClass),
		GuideSet:         gsPtr,
		Findings:         []ReviewFindingDTO{},
		SecurityFindings: []FixSecurityFindingDTO{},
	}

	// Hydrate persisted structured output blob when present so verified citations, candidateFixes,
	// securityFindings, summary, and uiCards are available on GET /api/reviews.
	if rev.OutputBlob != "" {
		if norm, nErr := store.NormalizeBlobHash(rev.OutputBlob); nErr == nil {
			if raw, rErr := s.deps.Store.Blobs().Get(norm); rErr == nil {
				var persisted struct {
					Summary          string                       `json:"summary"`
					VerifiedFindings []review.VerifiedFinding     `json:"verifiedFindings"`
					SecurityFindings []plugins.FixSecurityFinding `json:"securityFindings"`
					UICards          []plugins.UICard             `json:"uiCards"`
				}
				if json.Unmarshal(raw, &persisted) == nil {
					dto.Summary = persisted.Summary
					if len(persisted.VerifiedFindings) > 0 {
						dto.Findings = make([]ReviewFindingDTO, 0, len(persisted.VerifiedFindings))
						for _, vf := range persisted.VerifiedFindings {
							dto.Findings = append(dto.Findings, toReviewFindingDTOFromVerified(rev.ID, vf))
						}
					}
					if len(persisted.SecurityFindings) > 0 {
						dto.SecurityFindings = toFixSecurityFindingDTOs(persisted.SecurityFindings)
					}
					if len(persisted.UICards) > 0 {
						dto.UICards = toUICardDTOs(persisted.UICards)
					}
				}
			}
		}
	}

	if len(dto.Findings) == 0 {
		if dbFindings, fErr := s.deps.Store.GetReviewFindings(ctx, rev.ID); fErr == nil && len(dbFindings) > 0 {
			dto.Findings = make([]ReviewFindingDTO, 0, len(dbFindings))
			for _, f := range dbFindings {
				dto.Findings = append(dto.Findings, toReviewFindingDTOFromStore(f))
			}
		}
	}
	return dto
}

// POST /api/reviews
func (s *Server) handleRunReview(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil || s.deps.Gate == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store and egress gate are required", nil)
		return
	}
	var req review.ReviewRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid review payload: "+err.Error(), nil)
		return
	}
	if req.PluginInstallID != "" && req.PluginInvoker == nil {
		req.PluginInvoker = s.pluginInvoker()
	}
	res, err := review.RunReview(r.Context(), s.deps.Store, s.deps.Gate, s.deps.ReviewLLM, req)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toReviewDTOFromResult(res))
}

// GET /api/lenses
func (s *Server) handleListLenses(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[analyse.LensDefinition]{Items: []analyse.LensDefinition{}, NextCursor: nil})
		return
	}
	lenses, err := analyse.ListLensDefinitions(r.Context(), s.deps.Store)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	page, nextCursor := paginateSlice(lenses, func(l analyse.LensDefinition) string {
		return l.Name + "@" + l.Version
	}, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[analyse.LensDefinition]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// POST /api/lenses
func (s *Server) handleRegisterLens(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	var def analyse.LensDefinition
	if err := decodeJSON(r, &def, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid lens payload: "+err.Error(), nil)
		return
	}
	lensRow, err := analyse.RegisterLens(r.Context(), s.deps.Store, def)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"lens": LensRecordDTO{
			Name:           lensRow.Name,
			Version:        lensRow.Version,
			DefinitionBlob: lensRow.DefinitionBlob,
		},
		"definition": def,
	})
}

// GET /api/experiments/{expId}/analyses
func (s *Server) handleListAnalyses(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[AnalysisDTO]{Items: []AnalysisDTO{}, NextCursor: nil})
		return
	}
	expID := r.PathValue("expId")
	results, err := analyse.ListExperimentAnalysisResults(r.Context(), s.deps.Store, expID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	dtos := make([]AnalysisDTO, 0, len(results))
	for _, res := range results {
		dtos = append(dtos, toAnalysisDTO(res))
	}
	page, nextCursor := paginateSlice(dtos, func(a AnalysisDTO) string { return a.ID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[AnalysisDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// POST /api/experiments/{expId}/analyses
func (s *Server) handleRunAnalysis(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil || s.deps.Gate == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store and egress gate are required", nil)
		return
	}
	expID := r.PathValue("expId")
	var req analyse.AnalysisRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid analysis payload: "+err.Error(), nil)
		return
	}
	req.ExperimentID = expID
	if req.PluginInstallID != "" && req.PluginInvoker == nil {
		req.PluginInvoker = s.pluginInvoker()
	}

	res, err := analyse.RunAnalysis(r.Context(), s.deps.Store, s.deps.Gate, s.deps.AnalyseLLM, req)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	// Broadcast analysis.completed plugin event if plugin invoker is available.
	if inv := s.pluginInvoker(); inv != nil {
		claimIDs := make([]string, 0, len(res.Claims))
		for _, c := range res.Claims {
			claimIDs = append(claimIDs, c.ID)
		}
		_, _ = inv.BroadcastEvent(r.Context(), plugins.EventAnalysisCompleted, res.EffectiveClass, plugins.AnalysisCompletedEventPayload{
			AnalysisID:   res.Analysis.ID,
			ExperimentID: expID,
			Lens:         res.Analysis.Lens,
			LensVersion:  res.Analysis.LensVersion,
			ClaimIDs:     claimIDs,
		})
	}

	writeJSON(w, http.StatusCreated, toAnalysisDTO(res))
}

// GET /api/projects/{projectId}/claims
func (s *Server) handleListClaims(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[ClaimDTO]{Items: []ClaimDTO{}, NextCursor: nil})
		return
	}
	projectID := r.PathValue("projectId")
	if _, err := s.deps.Store.GetProject(r.Context(), projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}
	claims, err := s.deps.Store.ListProjectClaims(r.Context(), projectID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	// Hydrate parent analysis lens/model metadata per experiment so claims carry provenance cleanly.
	analysisByID := make(map[string]store.Analysis)
	loadedExp := make(map[string]bool)
	for _, cws := range claims {
		if cws.ExperimentID != "" && !loadedExp[cws.ExperimentID] {
			loadedExp[cws.ExperimentID] = true
			if list, aErr := s.deps.Store.ListExperimentAnalyses(r.Context(), cws.ExperimentID); aErr == nil {
				for _, a := range list {
					analysisByID[a.ID] = a
				}
			}
		}
	}

	dtos := make([]ClaimDTO, 0, len(claims))
	for _, cws := range claims {
		a := analysisByID[cws.Claim.AnalysisID]
		dtos = append(dtos, toClaimDTOFromWithStatus(cws, a.Lens, a.Model))
	}
	page, nextCursor := paginateSlice(dtos, func(c ClaimDTO) string { return c.ID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[ClaimDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// POST /api/claims/{claimId}/link-experiment
func (s *Server) handleLinkClaimExperiment(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	claimID := r.PathValue("claimId")
	var req struct {
		FollowupExperimentID string                `json:"followupExperimentId"`
		ExperimentID         string                `json:"experimentId"`
		Rule                 analyse.ClaimLinkRule `json:"rule"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid link-experiment payload: "+err.Error(), nil)
		return
	}
	expID := strings.TrimSpace(req.FollowupExperimentID)
	if expID == "" {
		expID = strings.TrimSpace(req.ExperimentID)
	}
	ev, err := analyse.LinkClaimFollowup(r.Context(), s.deps.Store, claimID, expID, req.Rule)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toClaimEventDTO(ev))
}

// GET /api/rule-evidence?pluginId=...&ruleId=... (F-34, Q-04, ADR-002)
func (s *Server) handleGetRuleEvidence(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	pluginID := strings.TrimSpace(r.URL.Query().Get("pluginId"))
	ruleID := strings.TrimSpace(r.URL.Query().Get("ruleId"))
	currentRef := strings.TrimSpace(r.URL.Query().Get("pluginVersionRef"))
	if pluginID == "" || ruleID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "pluginId and ruleId query parameters are required", nil)
		return
	}
	if currentRef == "" {
		if list, err := s.deps.Store.ListPluginsWithState(r.Context()); err == nil {
			for _, p := range list {
				if p.Install.PluginID == pluginID {
					if p.Install.CommitSHA != "" {
						currentRef = p.Install.CommitSHA
					} else {
						currentRef = p.Install.TreeSHA256
					}
				}
			}
		}
	}
	summary, err := analyse.ComputeRuleEvidenceLevel(r.Context(), s.deps.Store, pluginID, ruleID, currentRef)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// POST /api/rule-evidence (F-34, Q-04, ADR-002)
func (s *Server) handlePostRuleEvidence(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	var req analyse.LinkRuleEvidenceRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid rule-evidence payload: "+err.Error(), nil)
		return
	}
	ev, err := analyse.LinkRuleEvidence(r.Context(), s.deps.Store, req)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	summary, err := analyse.ComputeRuleEvidenceLevel(r.Context(), s.deps.Store, req.PluginID, req.RuleID, req.PluginVersionRef)
	evDTO := toRuleEvidenceRecordDTO(ev)
	if err != nil {
		writeJSON(w, http.StatusCreated, evDTO)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"evidence": evDTO,
		"summary":  summary,
	})
}

// GET /api/search/history?q=...&kind=...&model=...&projectId=...&includeTutorials=false (F-24)
func (s *Server) handleSearchHistory(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[HistorySearchItemDTO]{Items: []HistorySearchItemDTO{}, NextCursor: nil})
		return
	}
	q := r.URL.Query()
	filter := store.SearchHistoryFilter{
		Query:            strings.TrimSpace(q.Get("q")),
		TextHash:         strings.TrimSpace(q.Get("textHash")),
		ProjectID:        strings.TrimSpace(q.Get("projectId")),
		Kind:             strings.TrimSpace(q.Get("kind")),
		Scope:            strings.TrimSpace(q.Get("scope")),
		Model:            strings.TrimSpace(q.Get("model")),
		IncludeTutorials: strings.EqualFold(strings.TrimSpace(q.Get("includeTutorials")), "true"),
		Limit:            500,
	}
	hits, err := s.deps.Store.SearchSentenceHistory(r.Context(), filter)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	items := make([]HistorySearchItemDTO, 0, len(hits))
	for _, h := range hits {
		var aTxt, bTxt *string
		if h.AText != "" {
			v := h.AText
			aTxt = &v
		}
		if h.BText != "" {
			v := h.BText
			bTxt = &v
		}
		var verdictPtr *string
		if h.HasVerdict && h.VerdictResult != "" {
			v := h.VerdictResult
			verdictPtr = &v
		}
		items = append(items, HistorySearchItemDTO{
			ChangeUnitSeq: h.Seq,
			File:          h.File,
			Kind:          h.Kind,
			Scope:         h.Scope,
			AText:         aTxt,
			BText:         bTxt,
			ExperimentID:  strPtrOrNil(h.ExperimentID),
			Verdict:       verdictPtr,
			Model:         h.Model,
			CreatedAt:     h.CreatedAt,
		})
	}
	page, nextCursor := paginateSlice(items, func(h HistorySearchItemDTO) string {
		expID := ""
		if h.ExperimentID != nil {
			expID = *h.ExperimentID
		}
		return fmt.Sprintf("%s:%d:%s", expID, h.ChangeUnitSeq, h.File)
	}, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[HistorySearchItemDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// ============================================================================
// §4.7 Plugins, Security Guard, Publish, Tutorials, Backup & Sync
// ============================================================================

// GET /api/plugins
func (s *Server) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[InstalledPluginDTO]{Items: []InstalledPluginDTO{}, NextCursor: nil})
		return
	}
	list, err := s.deps.Store.ListPluginsWithState(r.Context())
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	items := make([]InstalledPluginDTO, 0, len(list))
	for _, pws := range list {
		items = append(items, s.pluginWithStateToDTO(pws))
	}
	page, nextCursor := paginateSlice(items, func(p InstalledPluginDTO) string { return p.InstallID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[InstalledPluginDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

func (s *Server) pluginWithStateToDTO(pws store.PluginWithState) InstalledPluginDTO {
	var manifest plugins.Manifest
	if pws.Install.ManifestBlob != "" && s.deps.Store != nil {
		if raw, err := s.deps.Store.Blobs().Get(pws.Install.ManifestBlob); err == nil {
			_ = json.Unmarshal(raw, &manifest)
		}
	}
	var granted plugins.Permissions
	if pws.GrantedPermissions != "" {
		_ = json.Unmarshal([]byte(pws.GrantedPermissions), &granted)
	}
	granted.Normalize()
	manifest.Normalize()

	name := manifest.Name
	if name == "" {
		name = pws.Install.PluginID
	}
	version := manifest.Version
	if version == "" {
		version = "0.0.0"
	}

	trustTier := mapStoreTrustTierToDTO(pws.TrustTier)
	status := mapPluginActionToDTO(pws.Action)

	var rules []PluginRuleManifestDTO
	if len(manifest.Rules) > 0 {
		rules = make([]PluginRuleManifestDTO, 0, len(manifest.Rules))
		for _, rm := range manifest.Rules {
			rules = append(rules, PluginRuleManifestDTO{
				ID:                   rm.ID,
				Title:                rm.Title,
				DefaultSeverity:      rm.DefaultSeverity,
				DefaultEvidenceLevel: rm.DefaultEvidenceLevel,
			})
		}
	}

	uiMeta := plugins.DeriveUIContribution(pws.Install.PluginID, name, manifest.ExtensionPoints)
	return InstalledPluginDTO{
		InstallID:       pws.Install.InstallID,
		PluginID:        pws.Install.PluginID,
		Name:            name,
		Version:         version,
		CommitSHA:       pws.Install.CommitSHA,
		TreeSHA256:      pws.Install.TreeSHA256,
		TrustTier:       trustTier,
		Status:          status,
		ExtensionPoints: manifest.ExtensionPoints,
		Permissions:     toPluginPermissionsDTO(granted),
		Rules:           rules,
		UI:              &uiMeta,
	}
}

func mapStoreTrustTierToDTO(t string) string {
	switch t {
	case plugins.TrustCore, plugins.TrustVerified, "official-signed":
		return "official-signed"
	case plugins.TrustReviewedLocal:
		return "reviewed-local"
	default:
		return "untrusted"
	}
}

func mapDTOTrustTierToHost(t string) string {
	switch strings.TrimSpace(t) {
	case "official-signed", plugins.TrustVerified:
		return plugins.TrustVerified
	case "untrusted", plugins.TrustUnverified:
		return plugins.TrustUnverified
	case "", plugins.TrustReviewedLocal:
		return plugins.TrustReviewedLocal
	default:
		return t
	}
}

func mapPluginActionToDTO(action string) string {
	switch action {
	case "disabled":
		return "disabled"
	case "quarantined":
		return "quarantined"
	case "revoked":
		return "revoked"
	default:
		return "approved"
	}
}

// POST /api/plugins/scan (F-49, D-17)
func (s *Server) handleScanPlugin(w http.ResponseWriter, r *http.Request) {
	var req struct {
		SourceDir string `json:"sourceDir"`
		LocalPath string `json:"localPath"`
		GitURL    string `json:"gitUrl"`
		CommitSHA string `json:"commitSha"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid scan payload: "+err.Error(), nil)
		return
	}
	srcDir := strings.TrimSpace(req.SourceDir)
	if srcDir == "" {
		srcDir = strings.TrimSpace(req.LocalPath)
	}
	gitURL := strings.TrimSpace(req.GitURL)
	if gitURL != "" && strings.TrimSpace(req.CommitSHA) != "" && !strings.Contains(gitURL, "#") {
		gitURL = gitURL + "#" + strings.TrimSpace(req.CommitSHA)
	}
	if srcDir == "" && gitURL == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "sourceDir/localPath or gitUrl is required", nil)
		return
	}

	var (
		report plugins.ScanReport
		err    error
	)
	if s.deps.Plugins != nil {
		report, err = s.deps.Plugins.ScanSource(r.Context(), srcDir, gitURL)
	} else {
		report, err = plugins.ScanPluginSource(srcDir, gitURL, "")
	}
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	// Cache scanned source by treeSha256 so UI install calls sending {treeSha256, approvedChecklist, trustTier} work seamlessly.
	if report.TreeSHA256 != "" {
		s.scanMu.Lock()
		s.scannedPlugins[report.TreeSHA256] = scannedPluginRecord{
			SourceDir: srcDir,
			GitURL:    gitURL,
			Report:    report,
			ScannedAt: s.clock().UTC(),
		}
		s.scanMu.Unlock()
	}

	writeJSON(w, http.StatusOK, toPluginScanReportDTO(report))
}

// POST /api/plugins/install (F-49, D-17, D-18)
func (s *Server) handleInstallPlugin(w http.ResponseWriter, r *http.Request) {
	if s.deps.Plugins == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "plugin host is not configured", nil)
		return
	}
	var req struct {
		SourceDir          string         `json:"sourceDir"`
		LocalPath          string         `json:"localPath"`
		GitURL             string         `json:"gitUrl"`
		CommitSHA          string         `json:"commitSha"`
		TreeSHA256         string         `json:"treeSha256"`
		TrustTier          string         `json:"trustTier"`
		Checklist          map[string]any `json:"checklist"`
		ApprovedChecklist  bool           `json:"approvedChecklist"`
		Reviewer           string         `json:"reviewer"`
		OverrideUnverified bool           `json:"overrideUnverified"`
		ApproveEscalation  bool           `json:"approveEscalation"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid install payload: "+err.Error(), nil)
		return
	}

	srcDir := strings.TrimSpace(req.SourceDir)
	if srcDir == "" {
		srcDir = strings.TrimSpace(req.LocalPath)
	}
	gitURL := strings.TrimSpace(req.GitURL)
	if gitURL != "" && strings.TrimSpace(req.CommitSHA) != "" && !strings.Contains(gitURL, "#") {
		gitURL = gitURL + "#" + strings.TrimSpace(req.CommitSHA)
	}
	if srcDir == "" && gitURL == "" && strings.TrimSpace(req.TreeSHA256) != "" {
		s.scanMu.Lock()
		if cached, ok := s.scannedPlugins[strings.TrimSpace(req.TreeSHA256)]; ok {
			srcDir = cached.SourceDir
			if gitURL == "" {
				gitURL = cached.GitURL
			}
		}
		s.scanMu.Unlock()
	}
	if srcDir == "" && gitURL == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "sourceDir/localPath, commit-pinned gitUrl, or previously scanned treeSha256 is required", nil)
		return
	}

	checklist := req.Checklist
	if checklist == nil && req.ApprovedChecklist {
		checklist = map[string]any{"approved": true}
	}

	pws, report, err := s.deps.Plugins.InstallPlugin(r.Context(), plugins.InstallPluginRequest{
		SourceDir:          srcDir,
		GitURL:             gitURL,
		TrustTier:          mapDTOTrustTierToHost(req.TrustTier),
		Checklist:          checklist,
		Reviewer:           req.Reviewer,
		OverrideUnverified: req.OverrideUnverified,
		ApproveEscalation:  req.ApproveEscalation,
	})
	if err != nil {
		mapDomainError(w, r, err, map[string]any{
			"verdict":  report.Verdict,
			"findings": report.Findings,
		})
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":      true,
		"plugin":  s.pluginWithStateToDTO(pws),
		"report":  toPluginScanReportDTO(report),
	})
}

// POST /api/plugins/{installId}/disable
func (s *Server) handleDisablePlugin(w http.ResponseWriter, r *http.Request) {
	if s.deps.Plugins == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "plugin host is not configured", nil)
		return
	}
	installID := r.PathValue("installId")
	var req struct {
		Reason string `json:"reason"`
	}
	_ = decodeJSON(r, &req, true)
	if err := s.deps.Plugins.DisablePlugin(r.Context(), installID, req.Reason); err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "installId": installID, "status": "disabled"})
}

// POST /api/plugins/{installId}/reenable
func (s *Server) handleReenablePlugin(w http.ResponseWriter, r *http.Request) {
	if s.deps.Plugins == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "plugin host is not configured", nil)
		return
	}
	installID := r.PathValue("installId")
	var req struct {
		Reason string `json:"reason"`
	}
	_ = decodeJSON(r, &req, true)
	if err := s.deps.Plugins.ReenablePlugin(r.Context(), installID, req.Reason); err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "installId": installID, "status": "approved"})
}

// POST /api/plugins/{installId}/revoke
func (s *Server) handleRevokePlugin(w http.ResponseWriter, r *http.Request) {
	if s.deps.Plugins == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "plugin host is not configured", nil)
		return
	}
	installID := r.PathValue("installId")
	var req struct {
		Reason string `json:"reason"`
	}
	_ = decodeJSON(r, &req, true)
	if err := s.deps.Plugins.RevokePlugin(r.Context(), installID, req.Reason); err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "installId": installID, "status": "revoked"})
}

// GET /api/plugins/catalog
func (s *Server) handleListPluginCatalog(w http.ResponseWriter, r *http.Request) {
	items := make([]CatalogPluginDTO, 0)
	if s.deps.Plugins != nil && strings.TrimSpace(s.deps.CatalogPath) != "" {
		entries, err := s.deps.Plugins.ListCatalog(s.deps.CatalogPath)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		for _, e := range entries {
			// Conservative trust-tier mapping while D-06 Ed25519 registry signature verification is deferred.
			tier := "reviewed-local"
			version := strings.TrimSpace(e.Version)
			if version == "" {
				version = "1.0.0"
			}
			ext := e.ExtensionPoints
			if ext == nil {
				ext = []string{}
			}
			uiMeta := plugins.DeriveUIContribution(e.ID, e.Name, ext)
			items = append(items, CatalogPluginDTO{
				ID:              e.ID,
				Name:            e.Name,
				Version:         version,
				Description:     e.Description,
				CommitSHA:       e.CommitSHA,
				LocalPath:       e.LocalPath,
				TrustTier:       tier,
				ExtensionPoints: ext,
				UI:              &uiMeta,
			})
		}
	}
	page, nextCursor := paginateSlice(items, func(c CatalogPluginDTO) string { return c.ID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[CatalogPluginDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// POST /api/plugins/{installId}/invoke
func (s *Server) handleInvokePlugin(w http.ResponseWriter, r *http.Request) {
	inv := s.pluginInvoker()
	if inv == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "plugin invoker is not configured", nil)
		return
	}
	installID := r.PathValue("installId")

	var req struct {
		Method     string                  `json:"method"`
		DataClass  string                  `json:"dataClass"`
		ProjectID  string                  `json:"projectId"`
		Params     json.RawMessage         `json:"params"`
		LLMContext *plugins.LLMCallContext `json:"llmContext"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid invoke payload: "+err.Error(), nil)
		return
	}
	dc := store.DataClass(strings.TrimSpace(req.DataClass))
	if dc == "" && req.ProjectID != "" && s.deps.Store != nil {
		if p, err := s.deps.Store.GetProject(r.Context(), req.ProjectID); err == nil {
			dc = p.DataClass
		}
	}
	if dc == "" {
		dc = store.ClassLocalOnly // fail-closed strictest class default
	}

	var llmCtxSlice []plugins.LLMCallContext
	if req.LLMContext != nil {
		llmCtxSlice = []plugins.LLMCallContext{*req.LLMContext}
	}

	switch strings.TrimSpace(req.Method) {
	case "linter/check":
		var params plugins.LinterCheckParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid linter/check params: "+err.Error(), nil)
			return
		}
		res, err := inv.InvokeLinter(r.Context(), installID, dc, params)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		diagDTOs := toDiagnosticDTOs(res.Diagnostics)
		cardDTOs := toUICardDTOs(res.UICards)
		if req.ProjectID != "" {
			file := ""
			if len(params.Files) > 0 {
				file = params.Files[0].Path
			}
			if file != "" {
				s.hub.Publish("plugin.diagnostics", WSPluginDiagnosticsPayload{
					ProjectID:   req.ProjectID,
					File:        file,
					Diagnostics: diagDTOs,
					UICards:     cardDTOs,
				})
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"diagnostics": diagDTOs,
			"uiCards":     cardDTOs,
		})

	case "formatter/format":
		var params plugins.FormatterParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid formatter/format params: "+err.Error(), nil)
			return
		}
		res, err := inv.InvokeFormatter(r.Context(), installID, dc, params)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, res)

	case "snippet/list":
		res, err := inv.InvokeSnippetList(r.Context(), installID, dc)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, res)

	case "snippet/expand":
		var params plugins.SnippetExpandParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid snippet/expand params: "+err.Error(), nil)
			return
		}
		res, err := inv.InvokeSnippetExpand(r.Context(), installID, dc, params)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, res)

	case "reviewer/review":
		var params plugins.ReviewerParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid reviewer/review params: "+err.Error(), nil)
			return
		}
		res, err := inv.InvokeReviewer(r.Context(), installID, dc, params, llmCtxSlice...)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"diagnostics": toDiagnosticDTOs(res.Diagnostics),
			"summary":     res.Summary,
			"costUsd":     res.CostUSD,
			"uiCards":     toUICardDTOs(res.UICards),
		})

	case "guidePack/export":
		var params plugins.GuidePackExportParams
		if len(strings.TrimSpace(string(req.Params))) > 0 && string(req.Params) != "null" {
			if err := json.Unmarshal(req.Params, &params); err != nil {
				writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid guidePack/export params: "+err.Error(), nil)
				return
			}
		}
		res, err := inv.InvokeGuidePack(r.Context(), installID, dc, params)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, res)

	case "grader/grade":
		var params plugins.GraderParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid grader/grade params: "+err.Error(), nil)
			return
		}
		res, err := inv.InvokeGrader(r.Context(), installID, dc, params, llmCtxSlice...)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"result":      res.Result,
			"reason":      res.Reason,
			"metrics":     res.Metrics,
			"judgeModel":  res.JudgeModel,
			"judgeEffort": res.JudgeEffort,
			"uiCards":     toUICardDTOs(res.UICards),
		})

	case "lens/analyse":
		var params plugins.LensParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid lens/analyse params: "+err.Error(), nil)
			return
		}
		res, err := inv.InvokeLens(r.Context(), installID, dc, params, llmCtxSlice...)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		output := res.Output
		if len(strings.TrimSpace(string(output))) == 0 {
			output = json.RawMessage("{}")
		}
		claims := res.Claims
		if claims == nil {
			claims = []plugins.LensClaim{}
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"summary":        res.Summary,
			"output":         output,
			"claims":         claims,
			"suggestedEdits": toCandidateFixDTOs(res.SuggestedEdits),
			"costUsd":        res.CostUSD,
			"uiCards":        toUICardDTOs(res.UICards),
		})

	case "storage/pull":
		var params plugins.StoragePullParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid storage/pull params: "+err.Error(), nil)
			return
		}
		res, err := inv.InvokeStoragePull(r.Context(), installID, dc, params)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, res)

	case "storage/list":
		res, err := inv.InvokeStorageList(r.Context(), installID, dc)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, res)

	case "redactor/redact":
		var params plugins.RedactorParams
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid redactor/redact params: "+err.Error(), nil)
			return
		}
		res, err := inv.InvokeRedactor(r.Context(), installID, params)
		if err != nil {
			mapDomainError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, res)

	case "theme/getTokens":
		tInv := s.themeInvoker()
		if tInv == nil {
			writeError(w, r, http.StatusInternalServerError, CodeInternalError, "theme plugin invoker is not configured", nil)
			return
		}
		res, err := tInv.InvokeThemeGetTokens(r.Context(), installID)
		if err != nil {
			if errors.Is(err, plugins.ErrInvalidThemeTokens) {
				writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), nil)
				return
			}
			mapDomainError(w, r, err)
			return
		}
		sanitized, err := plugins.SanitizeThemeTokens(res)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), nil)
			return
		}
		writeJSON(w, http.StatusOK, sanitized)

	default:
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "unsupported plugin invoke method", map[string]any{
			"method": req.Method,
		})
	}
}

// ============================================================================
// Publish: Releases, Cross-Vendor Package, GitHub, Live Client (F-42..F-44)
// ============================================================================

// GET /api/projects/{projectId}/releases
func (s *Server) handleListReleases(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[ReleaseDTO]{Items: []ReleaseDTO{}, NextCursor: nil})
		return
	}
	projectID := r.PathValue("projectId")
	if _, err := s.deps.Store.GetProject(r.Context(), projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}
	releases, err := s.deps.Store.ListProjectReleases(r.Context(), projectID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	items := make([]ReleaseDTO, 0, len(releases))
	for _, rel := range releases {
		smokes, _ := s.deps.Store.ListReleaseSmokeTests(r.Context(), rel.ID)
		smokePassed := false
		undoCmd := ""
		if len(smokes) > 0 {
			smokePassed = smokes[0].Status == "passed"
			undoCmd = smokes[0].UndoCommand
		}
		effClass, err := s.deps.Store.EffectiveVersionClass(r.Context(), rel.VersionID)
		if err != nil {
			effClass = store.ClassLocalOnly
		}
		target := rel.TargetFormat
		if rel.RepoURL != "" {
			target = "github"
		}
		tag := rel.GitRef
		if tag == "" {
			tag = rel.TargetFormat
		}
		items = append(items, ReleaseDTO{
			ID:          rel.ID,
			ProjectID:   rel.ProjectID,
			VersionID:   rel.VersionID,
			Target:      target,
			Tag:         tag,
			DataClass:   string(effClass),
			SmokePassed: smokePassed,
			UndoCommand: undoCmd,
			CreatedAt:   rel.PublishedAt,
		})
	}
	page, nextCursor := paginateSlice(items, func(rel ReleaseDTO) string { return rel.ID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[ReleaseDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// POST /api/publish/package (F-42)
func (s *Server) handlePublishPackage(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil || s.deps.Gate == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store and egress gate are required", nil)
		return
	}
	var req struct {
		ProjectID     string `json:"projectId"`
		VersionID     string `json:"versionId"`
		TargetFormat  string `json:"targetFormat"`
		Target        string `json:"target"`
		OutDir        string `json:"outDir"`
		SkillName     string `json:"skillName"`
		Description   string `json:"description"`
		SemVer        string `json:"semVer"`
		Publisher     string `json:"publisher"`
		DryRun        bool   `json:"dryRun"`
		RecordRelease bool   `json:"recordRelease"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid package payload: "+err.Error(), nil)
		return
	}
	format := strings.TrimSpace(req.TargetFormat)
	if format == "" {
		format = strings.TrimSpace(req.Target)
	}
	outDir := strings.TrimSpace(req.OutDir)
	dryRun := req.DryRun
	if outDir == "" {
		if s.deps.DataDir != "" {
			outDir = filepath.Join(s.deps.DataDir, "exports", "pkg-"+store.NewULID())
		} else {
			dryRun = true
		}
	}

	report, err := publish.BuildPackage(r.Context(), s.deps.Store, s.deps.Gate, publish.BuildPackageRequest{
		VersionID:    req.VersionID,
		TargetFormat: format,
		OutDir:       outDir,
		SkillName:    req.SkillName,
		Description:  req.Description,
		SemVer:       req.SemVer,
		Publisher:    req.Publisher,
		DryRun:       dryRun,
		CLIValidator: s.cliValidator(),
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	resp := map[string]any{
		"ok":     true,
		"report": report,
	}
	if req.RecordRelease && req.ProjectID != "" {
		rel, rErr := publish.RecordLocalRelease(r.Context(), s.deps.Store, req.ProjectID, report)
		if rErr != nil {
			mapDomainError(w, r, rErr)
			return
		}
		resp["release"] = toReleaseRecordDTO(rel)
	}
	writeJSON(w, http.StatusCreated, resp)
}

// POST /api/publish/github (F-43, D-14, RT-12)
func (s *Server) handlePublishGitHub(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil || s.deps.Gate == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store and egress gate are required", nil)
		return
	}
	var req struct {
		ProjectID                 string                 `json:"projectId"`
		VersionID                 string                 `json:"versionId"`
		TargetFormat              string                 `json:"targetFormat"`
		OwnerRepo                 string                 `json:"ownerRepo"`
		Mode                      string                 `json:"mode"`
		BaseBranch                string                 `json:"baseBranch"`
		Branch                    string                 `json:"branch"`
		Title                     string                 `json:"title"`
		Body                      string                 `json:"body"`
		CommitMsg                 string                 `json:"commitMsg"`
		TagName                   string                 `json:"tagName"`
		Tag                       string                 `json:"tag"`
		CommitSHA                 string                 `json:"commitSha"`
		ReleaseName               string                 `json:"releaseName"`
		Draft                     bool                   `json:"draft"`
		Prerelease                bool                   `json:"prerelease"`
		ForcePush                 bool                   `json:"forcePush"`
		DirectPush                bool                   `json:"directPush"`
		TriggeredByEvent          bool                   `json:"triggeredByEvent"`
		SkillName                 string                 `json:"skillName"`
		Description               string                 `json:"description"`
		SemVer                    string                 `json:"semVer"`
		Publisher                 string                 `json:"publisher"`
		Citations                 store.ReleaseCitations `json:"citations"`
		ExcludedNonShareableCount int                    `json:"excludedNonShareableCount"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid GitHub publish payload: "+err.Error(), nil)
		return
	}

	tagName := strings.TrimSpace(req.TagName)
	if tagName == "" {
		tagName = strings.TrimSpace(req.Tag)
	}
	targetFormat := strings.TrimSpace(req.TargetFormat)
	if targetFormat == "" {
		targetFormat = publish.TargetClaudePlugin
	}

	ghClient := s.deps.GitHubClient
	if ghClient == nil && s.deps.Secrets != nil {
		ghClient = publish.NewHTTPGitHubClient(s.deps.Secrets, "")
	}

	rel, err := publish.PublishGitHub(r.Context(), publish.GitHubPublishRequest{
		Store:                     s.deps.Store,
		Gate:                      s.deps.Gate,
		Client:                    ghClient,
		ProjectID:                 req.ProjectID,
		VersionID:                 req.VersionID,
		TargetFormat:              targetFormat,
		OwnerRepo:                 req.OwnerRepo,
		Mode:                      req.Mode,
		BaseBranch:                req.BaseBranch,
		Branch:                    req.Branch,
		Title:                     req.Title,
		Body:                      req.Body,
		CommitMsg:                 req.CommitMsg,
		TagName:                   tagName,
		CommitSHA:                 req.CommitSHA,
		ReleaseName:               req.ReleaseName,
		Draft:                     req.Draft,
		Prerelease:                req.Prerelease,
		ForcePush:                 req.ForcePush,
		DirectPush:                req.DirectPush,
		TriggeredByEvent:          req.TriggeredByEvent,
		SkillName:                 req.SkillName,
		Description:               req.Description,
		SemVer:                    req.SemVer,
		Publisher:                 req.Publisher,
		Citations:                 req.Citations,
		ExcludedNonShareableCount: req.ExcludedNonShareableCount,
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":      true,
		"release": toReleaseRecordDTO(rel),
	})
}

// GET /api/publish/live-client?client=...&targetDir=... (F-44 read-only default)
func (s *Server) handleCheckLiveClient(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	clientName := strings.TrimSpace(q.Get("client"))
	if clientName == "" {
		clientName = strings.TrimSpace(q.Get("clientName"))
	}
	targetDir := strings.TrimSpace(q.Get("targetDir"))
	status, err := publish.CheckLiveClient(r.Context(), clientName, targetDir)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// POST /api/publish/live-client/plan (F-44 read-only preview of installCommand, priorState, and undoCommand)
func (s *Server) handlePlanLiveClient(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ClientName string `json:"clientName"`
		Client     string `json:"client"`
		PackageDir string `json:"packageDir"`
		TargetDir  string `json:"targetDir"`
		BackupDir  string `json:"backupDir"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid live-client plan payload: "+err.Error(), nil)
		return
	}
	clientName := strings.TrimSpace(req.ClientName)
	if clientName == "" {
		clientName = strings.TrimSpace(req.Client)
	}
	plan, err := publish.PlanLiveInstall(r.Context(), publish.LiveInstallRequest{
		ClientName: clientName,
		PackageDir: req.PackageDir,
		TargetDir:  req.TargetDir,
		BackupDir:  req.BackupDir,
		Installer:  s.liveInstaller(),
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toLiveClientPlanDTO(plan))
}

// POST /api/publish/live-client (F-44 explicit opt-in with confirmCommand: true)
func (s *Server) handleInstallLiveClient(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	var req struct {
		ReleaseID        string `json:"releaseId"`
		ClientName       string `json:"clientName"`
		Client           string `json:"client"`
		ClientVersion    string `json:"clientVersion"`
		PackageDir       string `json:"packageDir"`
		TargetDir        string `json:"targetDir"`
		BackupDir        string `json:"backupDir"`
		ConfirmCommand   bool   `json:"confirmCommand"`
		TriggeredByEvent bool   `json:"triggeredByEvent"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid live-client payload: "+err.Error(), nil)
		return
	}
	clientName := strings.TrimSpace(req.ClientName)
	if clientName == "" {
		clientName = strings.TrimSpace(req.Client)
	}
	smoke, err := publish.InstallLiveClient(r.Context(), s.deps.Store, publish.LiveInstallRequest{
		ReleaseID:        req.ReleaseID,
		ClientName:       clientName,
		ClientVersion:    req.ClientVersion,
		PackageDir:       req.PackageDir,
		TargetDir:        req.TargetDir,
		BackupDir:        req.BackupDir,
		ConfirmCommand:   req.ConfirmCommand,
		TriggeredByEvent: req.TriggeredByEvent,
		Installer:        s.liveInstaller(),
		CLIValidator:     s.cliValidator(),
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":        true,
		"smokeTest": toDeploymentSmokeTestDTO(smoke),
	})
}

// ============================================================================
// Tutorials (F-45, F-46, D-15)
// ============================================================================

// GET /api/tutorials
func (s *Server) handleListTutorials(w http.ResponseWriter, r *http.Request) {
	if s.deps.Tutorial == nil {
		writeJSON(w, http.StatusOK, PaginatedResponse[WorkshopDTO]{Items: []WorkshopDTO{}, NextCursor: nil})
		return
	}
	list := s.deps.Tutorial.ListWorkshops()
	items := make([]WorkshopDTO, 0, len(list))
	for _, ws := range list {
		items = append(items, s.workshopToDTO(r.Context(), ws))
	}
	page, nextCursor := paginateSlice(items, func(ws WorkshopDTO) string { return ws.WorkshopID }, r, 50, 100)
	writeJSON(w, http.StatusOK, PaginatedResponse[WorkshopDTO]{
		Items:      page,
		NextCursor: nextCursor,
	})
}

// GET /api/tutorials/{workshopId}
func (s *Server) handleGetTutorial(w http.ResponseWriter, r *http.Request) {
	if s.deps.Tutorial == nil {
		writeError(w, r, http.StatusNotFound, CodeNotFound, "tutorial manager is not configured", nil)
		return
	}
	workshopID := r.PathValue("workshopId")
	ws, err := s.deps.Tutorial.GetWorkshop(workshopID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.workshopToDTO(r.Context(), ws))
}

// POST /api/tutorials/import
func (s *Server) handleImportTutorial(w http.ResponseWriter, r *http.Request) {
	if s.deps.Tutorial == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "tutorial manager is not configured", nil)
		return
	}
	var req tutorial.ImportWorkshopRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid tutorial import payload: "+err.Error(), nil)
		return
	}
	ws, err := s.deps.Tutorial.ImportWorkshop(r.Context(), req)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, s.workshopToDTO(r.Context(), ws))
}

// POST /api/tutorials/{workshopId}/steps/{stepId}/check
func (s *Server) handleCheckTutorialStep(w http.ResponseWriter, r *http.Request) {
	if s.deps.Tutorial == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "tutorial manager is not configured", nil)
		return
	}
	workshopID := r.PathValue("workshopId")
	stepID := r.PathValue("stepId")

	var req struct {
		ProjectID           string                  `json:"projectId"`
		Content             string                  `json:"content"`
		LearnerFiles        map[string]string       `json:"learnerFiles"`
		PromptKind          string                  `json:"promptKind"`
		Environment         *engine.EnvironmentSpec `json:"environment"`
		CostCapUSD          *float64                `json:"costCapUsd"`
		ApproveAllowedTools bool                    `json:"approveAllowedTools"`
		IncludeAnswerDiff   bool                    `json:"includeAnswerDiff"`
		ConfirmElevation    bool                    `json:"confirmElevation"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid step check payload: "+err.Error(), nil)
		return
	}

	files := make(map[string][]byte)
	for k, v := range req.LearnerFiles {
		files[k] = []byte(v)
	}
	if len(files) == 0 && strings.TrimSpace(req.Content) != "" {
		files["SKILL.md"] = []byte(req.Content)
	}

	envSpec := engine.EnvironmentSpec{}
	if req.Environment != nil {
		envSpec = *req.Environment
		if envSpec.Runner == "" {
			envSpec.Runner = runners.RunnerClaudeCode
		}
		if envSpec.Mode == "" {
			envSpec.Mode = defaultModeForRunner(envSpec.Runner)
		}
		if envSpec.AuthMode == "" {
			envSpec.AuthMode = defaultAuthModeForRunner(envSpec.Runner, envSpec.Mode)
		}
	} else {
		envSpec = engine.EnvironmentSpec{
			Runner:   runners.RunnerClaudeCode,
			Mode:     runners.ModeHarness,
			AuthMode: defaultAuthModeForRunner(runners.RunnerClaudeCode, runners.ModeHarness),
			Model:    "claude-sonnet-4-6",
		}
	}
	costCap := 0.50
	if req.CostCapUSD != nil {
		costCap = *req.CostCapUSD
	}

	res, err := s.deps.Tutorial.CheckStep(r.Context(), tutorial.CheckStepRequest{
		WorkshopID:          workshopID,
		StepID:              stepID,
		ProjectID:           req.ProjectID,
		LearnerFiles:        files,
		PromptKind:          req.PromptKind,
		Environment:         envSpec,
		CostCapUSD:          costCap,
		ApproveAllowedTools: req.ApproveAllowedTools,
		IncludeAnswerDiff:   req.IncludeAnswerDiff,
		ConfirmElevation:    req.ConfirmElevation,
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"result": toStepCheckResultDTO(res),
	})
}

// POST /api/tutorials/export-step (F-46 shareable-only)
func (s *Server) handleExportTutorialStep(w http.ResponseWriter, r *http.Request) {
	if s.deps.Tutorial == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "tutorial manager is not configured", nil)
		return
	}
	var req struct {
		ExperimentID string   `json:"experimentId"`
		ClaimID      string   `json:"claimId"`
		WorkshopID   string   `json:"workshopId"`
		WorkshopName string   `json:"workshopName"`
		Title        string   `json:"title"`
		Description  string   `json:"description"`
		StepID       string   `json:"stepId"`
		StepTitle    string   `json:"stepTitle"`
		Level        string   `json:"level"`
		Tags         []string `json:"tags"`
		Hints        []string `json:"hints"`
		OutDir       string   `json:"outDir"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid export-step payload: "+err.Error(), nil)
		return
	}
	stepTitle := strings.TrimSpace(req.StepTitle)
	if stepTitle == "" {
		stepTitle = strings.TrimSpace(req.Title)
	}
	outDir := strings.TrimSpace(req.OutDir)
	if outDir == "" && s.deps.DataDir != "" {
		outDir = filepath.Join(s.deps.DataDir, "exports", "tutorial-"+store.NewULID())
	}

	exp, err := s.deps.Tutorial.ExportExperimentAsStep(r.Context(), tutorial.ExportStepRequest{
		ExperimentID: req.ExperimentID,
		ClaimID:      req.ClaimID,
		WorkshopID:   req.WorkshopID,
		WorkshopName: req.WorkshopName,
		Description:  req.Description,
		StepID:       req.StepID,
		StepTitle:    stepTitle,
		Level:        req.Level,
		Tags:         req.Tags,
		Hints:        req.Hints,
		OutDir:       outDir,
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"ok":       true,
		"exported": exp,
	})
}

func (s *Server) workshopToDTO(ctx context.Context, ws tutorial.Workshop) WorkshopDTO {
	_, latestByStep, _ := s.deps.Tutorial.GetWorkshopProgress(ctx, ws.ID)
	layerSet := map[string]bool{}
	for _, t := range ws.Tags {
		switch {
		case t == "common":
			layerSet["common"] = true
		case strings.HasPrefix(t, "vendor/"):
			layerSet["vendor"] = true
		case strings.HasPrefix(t, "model/"):
			layerSet["model"] = true
		}
	}
	steps := make([]WorkshopStepDTO, 0, len(ws.Steps))
	for _, st := range ws.Steps {
		if st.Layer != "" {
			layerSet[st.Layer] = true
		}
		status := "not_started"
		switch latestByStep[st.Config.ID] {
		case "passed":
			status = "passed"
		case "failed":
			status = "failed"
		}
		tools := st.Config.AllowedTools
		if tools == nil {
			tools = []string{}
		}
		steps = append(steps, WorkshopStepDTO{
			StepID:         st.Config.ID,
			Title:          st.Config.Title,
			Layer:          st.Layer,
			TargetModel:    st.Config.TargetModel,
			Instructions:   st.Readme,
			StarterPrompt:  firstTextFile(st.StarterFiles),
			VerifiedAnswer: firstTextFile(st.AnswerFiles),
			ToolsRequested: tools,
			Hints:          append([]string(nil), st.Hints...),
			Status:         status,
		})
	}
	layerTags := make([]string, 0, len(layerSet))
	for _, k := range []string{"common", "vendor", "model"} {
		if layerSet[k] {
			layerTags = append(layerTags, k)
		}
	}
	return WorkshopDTO{
		WorkshopID: ws.ID,
		Name:       ws.Name,
		CommitSHA:  ws.CommitSHA,
		LayerTags:  layerTags,
		Steps:      steps,
	}
}

func firstTextFile(files map[string][]byte) string {
	if len(files) == 0 {
		return ""
	}
	if b, ok := files["SKILL.md"]; ok {
		return string(b)
	}
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return string(files[keys[0]])
}

// ============================================================================
// Backup & Cloud Sync (F-26, F-27, D-10b, RT-11, RT-12)
// ============================================================================

// GET /api/backup/config (non-secret backup target & schedule settings; ZERO secrets per N-08)
func (s *Server) handleGetBackupConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.loadBackupConfig())
}

// PUT /api/backup/config (persists non-secret backup_config.json with mode 0600 and updates D-10b remote gate dynamically)
func (s *Server) handlePutBackupConfig(w http.ResponseWriter, r *http.Request) {
	var cfg BackupConfigDTO
	if err := decodeJSON(r, &cfg, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid backup config payload: "+err.Error(), nil)
		return
	}
	cfg.TargetPath = strings.TrimSpace(cfg.TargetPath)
	cfg.DriveFolderID = strings.TrimSpace(cfg.DriveFolderID)
	if cfg.IntervalMinutes < 0 {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "intervalMinutes must be >= 0", nil)
		return
	}
	if err := s.saveBackupConfig(cfg); err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.loadBackupConfig())
}

// POST /api/backup/run
func (s *Server) handleRunBackup(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil || s.deps.Gate == nil || s.deps.Secrets == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store, egress gate, and secrets are required for backup", nil)
		return
	}
	var req struct {
		TargetPath                 string   `json:"targetPath"`
		PreviousBlobHashes         []string `json:"previousBlobHashes"`
		ConfirmedRemoteAndRecovery bool     `json:"confirmedRemoteAndRecovery"`
		StoragePluginInstallID     string   `json:"storagePluginInstallId"`
		DriveFolderID              string   `json:"driveFolderId"`
		UseDrive                   bool     `json:"useDrive"`
	}
	if err := decodeJSON(r, &req, true); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid backup payload: "+err.Error(), nil)
		return
	}

	savedCfg := s.loadBackupConfig()
	targetPath := strings.TrimSpace(req.TargetPath)
	if targetPath == "" {
		targetPath = strings.TrimSpace(savedCfg.TargetPath)
	}
	if targetPath == "" && s.deps.DataDir != "" {
		targetPath = filepath.Join(s.deps.DataDir, "backups")
	}
	useDrive := req.UseDrive
	driveFolderID := strings.TrimSpace(req.DriveFolderID)
	if !useDrive && savedCfg.UseDrive && strings.TrimSpace(req.TargetPath) == "" {
		useDrive = true
	}
	if driveFolderID == "" {
		driveFolderID = savedCfg.DriveFolderID
	}

	jobID := store.NewULID()
	s.PublishBackupProgress(jobID, "snapshot", nil, "")

	var driveUploader backup.DriveUploader
	if useDrive {
		if s.deps.DriveUploader != nil {
			driveUploader = s.deps.DriveUploader
		} else {
			du, duErr := backup.NewHTTPDriveUploader(s.deps.Gate, s.deps.Secrets, backup.HTTPDriveConfig{})
			if duErr != nil {
				s.PublishBackupProgress(jobID, "failed", nil, duErr.Error())
				mapDomainError(w, r, duErr)
				return
			}
			driveUploader = du
		}
	}

	blobDir := ""
	if s.deps.DataDir != "" {
		blobDir = filepath.Join(s.deps.DataDir, "blobs")
	}

	summary, err := backup.RunBackup(r.Context(), s.deps.Store, s.deps.Gate, s.deps.Secrets, backup.BackupRequest{
		Actor:                      "author",
		TargetPath:                 targetPath,
		DataDir:                    s.deps.DataDir,
		BlobDir:                    blobDir,
		PreviousBlobHashes:         req.PreviousBlobHashes,
		ConfirmedRemoteAndRecovery: req.ConfirmedRemoteAndRecovery,
		StoragePluginInstallID:     req.StoragePluginInstallID,
		PluginInvoker:              s.pluginInvoker(),
		DriveUploader:              driveUploader,
		DriveFolderID:              driveFolderID,
	})
	if err != nil {
		s.PublishBackupProgress(jobID, "failed", nil, err.Error())
		mapDomainError(w, r, err)
		return
	}

	verified := false
	s.PublishBackupProgress(jobID, "completed", &verified, "")

	// D-10b / N-08: expose recoveryCodeOnce ONLY ONCE when a brand-new age identity was created;
	// BackupSummary itself keeps RecoveryCode json:"-" and it is NEVER logged or persisted to disk.
	resp := BackupRunResponseDTO{
		OK:      true,
		JobID:   jobID,
		Summary: summary,
	}
	if summary.CreatedNewKey && summary.RecoveryCode != "" {
		resp.RecoveryCodeOnce = summary.RecoveryCode
	}
	writeJSON(w, http.StatusOK, resp)
}

// POST /api/backup/import-recovery-code (D-10b, N-08: imports recovery code into Keychain; never echoes secret)
func (s *Server) handleImportRecoveryCode(w http.ResponseWriter, r *http.Request) {
	if s.deps.Secrets == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "secrets store is required for recovery code import", nil)
		return
	}
	var req struct {
		RecoveryCode string `json:"recoveryCode"`
	}
	if err := decodeJSON(r, &req, false); err != nil || strings.TrimSpace(req.RecoveryCode) == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "recoveryCode is required", nil)
		return
	}
	id, err := backup.ImportRecoveryCode(r.Context(), s.deps.Secrets, req.RecoveryCode)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	if s.deps.Store != nil {
		_, _ = s.deps.Store.AppendAudit(r.Context(), store.AuditEntry{
			Actor:       "author",
			Action:      "backup.import_recovery_code",
			Target:      "backup_age_identity",
			Destination: "keychain",
			DataClass:   string(store.ClassLocalOnly),
			Outcome:     "allow:D-10b",
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                 true,
		"imported":           true,
		"recipientPublicKey": id.Recipient().String(),
	})
}

// POST /api/backup/restore (F-26, D-10b, N-07 git refusal, N-12 Tar-Slip safe restore)
func (s *Server) handleRestoreBackup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ArchivePath       string `json:"archivePath"`
		TargetDataDir     string `json:"targetDataDir"`
		Overwrite         bool   `json:"overwrite"`
		RecoveryCode      string `json:"recoveryCode"`
		ImportIdentity    bool   `json:"importIdentity"`
		BaseBlobDir       string `json:"baseBlobDir"`
		MaxRestoreBytes   int64  `json:"maxRestoreBytes"`
		MaxRestoreEntries int    `json:"maxRestoreEntries"`
	}
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid restore payload: "+err.Error(), nil)
		return
	}
	if strings.TrimSpace(req.ArchivePath) == "" || strings.TrimSpace(req.TargetDataDir) == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "archivePath and targetDataDir are required", nil)
		return
	}

	baseBlobDir := strings.TrimSpace(req.BaseBlobDir)
	if baseBlobDir == "" && s.deps.DataDir != "" {
		baseBlobDir = filepath.Join(s.deps.DataDir, "blobs")
	}

	jobID := store.NewULID()
	s.PublishBackupProgress(jobID, "verify", nil, "")

	res, err := backup.RestoreToDir(r.Context(), backup.RestoreRequest{
		ArchivePath:       strings.TrimSpace(req.ArchivePath),
		TargetDataDir:     strings.TrimSpace(req.TargetDataDir),
		Overwrite:         req.Overwrite,
		RecoveryCode:      req.RecoveryCode,
		Secrets:           s.deps.Secrets,
		ImportIdentity:    req.ImportIdentity,
		BaseBlobDir:       baseBlobDir,
		MaxRestoreBytes:   req.MaxRestoreBytes,
		MaxRestoreEntries: req.MaxRestoreEntries,
	})
	if err != nil {
		verified := false
		s.PublishBackupProgress(jobID, "failed", &verified, err.Error())
		mapDomainError(w, r, err)
		return
	}

	verified := true
	s.PublishBackupProgress(jobID, "completed", &verified, "")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"jobId":  jobID,
		"result": res,
	})
}

// POST /api/backup/verify
func (s *Server) handleVerifyBackup(w http.ResponseWriter, r *http.Request) {
	if s.deps.Secrets == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "secrets store is required for backup verification", nil)
		return
	}
	var req struct {
		ArchivePath string `json:"archivePath"`
		BaseBlobDir string `json:"baseBlobDir"`
	}
	if err := decodeJSON(r, &req, false); err != nil || strings.TrimSpace(req.ArchivePath) == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "archivePath is required", nil)
		return
	}

	identity, err := backup.LoadIdentity(r.Context(), s.deps.Secrets)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	baseBlobDir := strings.TrimSpace(req.BaseBlobDir)
	if baseBlobDir == "" && s.deps.DataDir != "" {
		baseBlobDir = filepath.Join(s.deps.DataDir, "blobs")
	}

	jobID := store.NewULID()
	s.PublishBackupProgress(jobID, "verify", nil, "")

	report, err := backup.VerifyRestore(r.Context(), req.ArchivePath, identity, baseBlobDir)
	if err != nil {
		verified := false
		s.PublishBackupProgress(jobID, "failed", &verified, err.Error())
		mapDomainError(w, r, err)
		return
	}

	verified := true
	s.PublishBackupProgress(jobID, "completed", &verified, "")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"jobId":    jobID,
		"verified": true,
		"report":   report,
	})
}

// GET /api/sync/config (non-secret S3 endpoint/bucket/region config; ZERO secrets per N-08)
func (s *Server) handleGetSyncConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.loadSyncConfig())
}

// PUT /api/sync/config (validates and persists non-secret sync_config.json with mode 0600)
func (s *Server) handlePutSyncConfig(w http.ResponseWriter, r *http.Request) {
	var cfg SyncConfigDTO
	if err := decodeJSON(r, &cfg, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid sync config payload: "+err.Error(), nil)
		return
	}
	cfg.S3Endpoint = strings.TrimSpace(cfg.S3Endpoint)
	cfg.S3Bucket = strings.TrimSpace(cfg.S3Bucket)
	cfg.S3Region = strings.TrimSpace(cfg.S3Region)

	if err := (zsync.SyncConfig{
		S3Endpoint: cfg.S3Endpoint,
		S3Bucket:   cfg.S3Bucket,
		S3Region:   cfg.S3Region,
	}).Validate(); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, zsync.RedactSyncError(err).Error(), nil)
		return
	}
	if err := s.saveSyncConfig(cfg); err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.loadSyncConfig())
}

// POST /api/sync/run (F-27, RT-12, N-08 error transparency with credential redaction)
func (s *Server) handleRunSync(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil || s.deps.Gate == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store and egress gate are required for sync", nil)
		return
	}
	var req struct {
		PushOnly   bool   `json:"pushOnly"`
		PullOnly   bool   `json:"pullOnly"`
		S3Endpoint string `json:"s3Endpoint"`
		S3Bucket   string `json:"s3Bucket"`
		S3Region   string `json:"s3Region"`
	}
	if err := decodeJSON(r, &req, true); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid sync payload: "+err.Error(), nil)
		return
	}
	if req.PushOnly && req.PullOnly {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "pushOnly and pullOnly cannot both be true", nil)
		return
	}

	// Merge request S3 settings with persisted non-secret sync_config.json (and persist when newly supplied).
	savedCfg := s.loadSyncConfig()
	s3Endpoint := strings.TrimSpace(req.S3Endpoint)
	s3Bucket := strings.TrimSpace(req.S3Bucket)
	s3Region := strings.TrimSpace(req.S3Region)
	suppliedS3 := s3Endpoint != "" || s3Bucket != "" || s3Region != ""
	if s3Endpoint == "" {
		s3Endpoint = savedCfg.S3Endpoint
	}
	if s3Bucket == "" {
		s3Bucket = savedCfg.S3Bucket
	}
	if s3Region == "" {
		s3Region = savedCfg.S3Region
	}
	if suppliedS3 && s3Endpoint != "" && s3Bucket != "" {
		if vErr := (zsync.SyncConfig{
			S3Endpoint: s3Endpoint,
			S3Bucket:   s3Bucket,
			S3Region:   s3Region,
		}).Validate(); vErr != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, zsync.RedactSyncError(vErr).Error(), nil)
			return
		}
		_ = s.saveSyncConfig(SyncConfigDTO{
			S3Endpoint: s3Endpoint,
			S3Bucket:   s3Bucket,
			S3Region:   s3Region,
		})
	}

	remote := s.deps.SyncRemote
	objects := s.deps.SyncObjects
	var pgCleanup func()

	if remote == nil {
		if s.deps.Secrets == nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "secrets store is required to connect to cloud Postgres (cloud_postgres_url)", nil)
			return
		}
		pg, pgErr := zsync.ConnectPGXFromSecrets(r.Context(), s.deps.Secrets)
		if pgErr != nil {
			if errors.Is(pgErr, osx.ErrSecretNotFound) {
				writeError(w, r, http.StatusBadRequest, CodeValidationError, "cloud_postgres_url is not configured in Keychain", nil)
				return
			}
			mapSyncError(w, r, pgErr)
			return
		}
		remote = pg
		pgCleanup = func() { _ = pg.Close(context.Background()) }
	}
	if pgCleanup != nil {
		defer pgCleanup()
	}

	if objects == nil {
		if s3Endpoint == "" || s3Bucket == "" {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "s3Endpoint and s3Bucket are required (configure via PUT /api/sync/config or request body)", nil)
			return
		}
		if vErr := (zsync.SyncConfig{
			S3Endpoint: s3Endpoint,
			S3Bucket:   s3Bucket,
			S3Region:   s3Region,
		}).Validate(); vErr != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, zsync.RedactSyncError(vErr).Error(), nil)
			return
		}
		if s.deps.Secrets == nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, "secrets store is required to access cloud S3 credentials (cloud_s3_access_key, cloud_s3_secret_key)", nil)
			return
		}
		s3Obj, s3Err := zsync.NewHTTPObjectStoreFromSecrets(r.Context(), zsync.HTTPObjectStoreConfig{
			Endpoint: s3Endpoint,
			Bucket:   s3Bucket,
			Region:   s3Region,
			Gate:     s.deps.Gate,
		}, s.deps.Secrets)
		if s3Err != nil {
			if errors.Is(s3Err, osx.ErrSecretNotFound) {
				writeError(w, r, http.StatusBadRequest, CodeValidationError, "cloud_s3_access_key or cloud_s3_secret_key is not configured in Keychain", nil)
				return
			}
			mapSyncError(w, r, s3Err)
			return
		}
		objects = s3Obj
	}

	jobID := store.NewULID()
	s.PublishSyncProgress(jobID, "rls_check", nil, "")

	report, err := zsync.RunSync(r.Context(), zsync.SyncRequest{
		Store:    s.deps.Store,
		Gate:     s.deps.Gate,
		Remote:   remote,
		Objects:  objects,
		Actor:    "author",
		PushOnly: req.PushOnly,
		PullOnly: req.PullOnly,
	})
	if err != nil {
		safeErr := zsync.RedactSyncError(err)
		verified := false
		s.PublishSyncProgress(jobID, "failed", &verified, safeErr.Error())
		mapSyncError(w, r, safeErr)
		return
	}

	verified := report.RLSVerified
	s.PublishSyncProgress(jobID, "completed", &verified, "")
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"jobId":  jobID,
		"report": toSyncReportDTO(report),
	})
}

// mapSyncError maps cloud sync errors transparently using zsync.RedactSyncError (N-08):
// - Missing keychain secret or invalid config -> 400 VALIDATION_ERROR
// - Policy / RLS / redaction / egress denials -> 403 canonical code
// - Redacted upstream network/connection failures -> 502 Bad Gateway
func mapSyncError(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	safeErr := zsync.RedactSyncError(err)
	msg := safeErr.Error()
	lower := strings.ToLower(msg)

	switch {
	case errors.Is(safeErr, zsync.ErrRLSDisabled):
		writeError(w, r, http.StatusForbidden, CodeRLSDisabled, msg, nil)
	case errors.Is(safeErr, zsync.ErrRedactionFailed), errors.Is(safeErr, egress.ErrRedactionFailed), errors.Is(safeErr, plugins.ErrRedactionFailed):
		writeError(w, r, http.StatusForbidden, CodeRedactionFailed, msg, nil)
	case errors.Is(safeErr, egress.ErrSecretDetected):
		writeError(w, r, http.StatusForbidden, CodeSecretDetected, msg, nil)
	case errors.Is(safeErr, egress.ErrShareableOnlyRequired):
		writeError(w, r, http.StatusForbidden, CodeShareableOnlyRequired, msg, nil)
	case errors.Is(safeErr, egress.ErrConsentRequired):
		writeError(w, r, http.StatusForbidden, CodeConsentRequired, msg, nil)
	case errors.Is(safeErr, egress.ErrEgressDenied):
		writeError(w, r, http.StatusForbidden, CodeEgressDenied, msg, nil)
	case errors.Is(err, osx.ErrSecretNotFound),
		errors.Is(safeErr, zsync.ErrInvalidBlobKey),
		errors.Is(safeErr, zsync.ErrUnsyncedTable),
		strings.Contains(lower, "sync configuration invalid"),
		strings.Contains(lower, "parse cloud postgres"),
		strings.Contains(lower, "sslmode"),
		strings.Contains(lower, "tls") && strings.Contains(lower, "required"),
		strings.Contains(lower, "must not embed credentials"),
		strings.Contains(lower, "must use https"):
		writeError(w, r, http.StatusBadRequest, CodeValidationError, msg, nil)
	default:
		writeError(w, r, http.StatusBadGateway, CodeInternalError, msg, nil)
	}
}
