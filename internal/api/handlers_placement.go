package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/store"
)

// Placement API error codes and execution modes (F-51).
const (
	CodePlacementInvalidRequest = "INVALID_REQUEST"
	CodeLexicalDriftDetected    = "LEXICAL_DRIFT_DETECTED"

	PlacementExecutionModeStructuralEstimate = "structural_estimate"
	PlacementExecutionModeRecordedMetrics    = "recorded_metrics"
)

// AnalyzePlacementBlocksRequest requests deterministic PromptAST block analysis
// for either inline text or a stored prompt version file (F-51).
type AnalyzePlacementBlocksRequest struct {
	VersionID string `json:"versionId,omitempty"`
	FilePath  string `json:"filePath,omitempty"`
	Text      string `json:"text,omitempty"`
}

// PreviewPlacementVariantsRequest requests 4 canonical zero-lexical-drift placement
// variants (top, middle, bottom, inline) for targetBlockId (F-51).
type PreviewPlacementVariantsRequest struct {
	VersionID     string `json:"versionId,omitempty"`
	FilePath      string `json:"filePath,omitempty"`
	Text          string `json:"text,omitempty"`
	TargetBlockID string `json:"targetBlockId"`
}

// PreviewPlacementVariantsResponse returns the analyzed AST, target block metadata,
// and the verified zero-lexical-drift placement variants.
type PreviewPlacementVariantsResponse struct {
	Ast         diff.PromptAST          `json:"ast"`
	TargetBlock diff.PromptBlock        `json:"targetBlock"`
	Variants    []diff.PlacementVariant `json:"variants"`
}

// RunPlacementSweepRequest creates immutable placement variant versions and records
// an append-only positional sensitivity sweep report (F-51).
type RunPlacementSweepRequest struct {
	VersionID     string                   `json:"versionId"`
	FilePath      string                   `json:"filePath"`
	TargetBlockID string                   `json:"targetBlockId"`
	Positions     []string                 `json:"positions,omitempty"`     // default ["top","middle","bottom","inline"]
	ExecutionMode string                   `json:"executionMode,omitempty"` // "structural_estimate" (default $0 offline) | "recorded_metrics"
	ArmMetrics    []diff.PlacementArmInput `json:"armMetrics,omitempty"`    // optional caller/test metrics
}

// PlacementSweepDTO is the canonical wire representation of a persisted placement sweep.
type PlacementSweepDTO struct {
	SweepID         string                     `json:"sweepId"`
	ProjectID       string                     `json:"projectId"`
	BaseVersionID   string                     `json:"baseVersionId"`
	FilePath        string                     `json:"filePath"`
	TargetBlockID   string                     `json:"targetBlockId"`
	TargetRole      string                     `json:"targetRole"`
	Status          string                     `json:"status"`
	ExecutionMode   string                     `json:"executionMode"`
	VariantVersions map[string]string          `json:"variantVersions"` // position -> created immutable prompt_version ID
	Report          diff.PlacementImpactReport `json:"report"`
	CreatedAt       string                     `json:"createdAt"`
}

// PlacementSweepListResponse wraps a list of placement sweeps (always non-nil items slice).
type PlacementSweepListResponse struct {
	Items []PlacementSweepDTO `json:"items"`
}

// storedPlacementArmsEnvelope is persisted inside placement_sweeps.arms_json so execution mode,
// variant version IDs, and arm inputs round-trip losslessly without schema changes.
type storedPlacementArmsEnvelope struct {
	ExecutionMode   string                   `json:"executionMode"`
	VariantVersions map[string]string        `json:"variantVersions"`
	Arms            []diff.PlacementArmInput `json:"arms"`
}

// POST /api/projects/{projectId}/placement/analyze-blocks
func (s *Server) handleAnalyzePlacementBlocks(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if _, err := s.deps.Store.GetProject(r.Context(), projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}

	var req AnalyzePlacementBlocksRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, "invalid analyze-blocks JSON payload: "+err.Error(), nil)
		return
	}

	filePath, text, err := s.resolvePlacementSourceText(r.Context(), projectID, req.VersionID, req.FilePath, req.Text)
	if err != nil {
		mapPlacementError(w, r, err)
		return
	}

	ast := diff.AnalyzePromptBlocks(filePath, text)
	writeJSON(w, http.StatusOK, ast)
}

// POST /api/projects/{projectId}/placement/preview-variants
func (s *Server) handlePreviewPlacementVariants(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if _, err := s.deps.Store.GetProject(r.Context(), projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}

	var req PreviewPlacementVariantsRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, "invalid preview-variants JSON payload: "+err.Error(), nil)
		return
	}
	req.TargetBlockID = strings.TrimSpace(req.TargetBlockID)
	if req.TargetBlockID == "" {
		writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, "targetBlockId is required", nil)
		return
	}

	filePath, text, err := s.resolvePlacementSourceText(r.Context(), projectID, req.VersionID, req.FilePath, req.Text)
	if err != nil {
		mapPlacementError(w, r, err)
		return
	}

	ast := diff.AnalyzePromptBlocks(filePath, text)
	variants, err := diff.GeneratePlacementVariants(filePath, text, req.TargetBlockID)
	if err != nil {
		mapPlacementError(w, r, err)
		return
	}

	targetBlock, ok := findPromptBlockByID(ast.Blocks, req.TargetBlockID)
	if !ok {
		writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, "targetBlockId not found in prompt AST", map[string]any{
			"targetBlockId": req.TargetBlockID,
		})
		return
	}

	writeJSON(w, http.StatusOK, PreviewPlacementVariantsResponse{
		Ast:         ast,
		TargetBlock: targetBlock,
		Variants:    variants,
	})
}

// POST /api/projects/{projectId}/placement/sweeps
func (s *Server) handleRunPlacementSweep(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if _, err := s.deps.Store.GetProject(r.Context(), projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}

	var req RunPlacementSweepRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, "invalid placement sweep JSON payload: "+err.Error(), nil)
		return
	}

	req.VersionID = strings.TrimSpace(req.VersionID)
	req.FilePath = strings.TrimSpace(req.FilePath)
	req.TargetBlockID = strings.TrimSpace(req.TargetBlockID)
	req.ExecutionMode = strings.TrimSpace(req.ExecutionMode)

	if req.VersionID == "" {
		writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, "versionId is required", nil)
		return
	}
	if req.TargetBlockID == "" {
		writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, "targetBlockId is required", nil)
		return
	}

	requestedPositions, err := normalizeRequestedPositions(req.Positions)
	if err != nil {
		writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, err.Error(), nil)
		return
	}

	executionMode, err := resolvePlacementExecutionMode(req.ExecutionMode, len(req.ArmMetrics))
	if err != nil {
		writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, err.Error(), nil)
		return
	}

	basePV, baseFiles, baseEntries, err := s.loadProjectVersionFiles(r.Context(), projectID, req.VersionID)
	if err != nil {
		mapPlacementError(w, r, err)
		return
	}

	filePath, baseText, err := resolveVersionFileText(baseFiles, baseEntries, req.FilePath)
	if err != nil {
		mapPlacementError(w, r, err)
		return
	}

	ast := diff.AnalyzePromptBlocks(filePath, baseText)
	allVariants, err := diff.GeneratePlacementVariants(filePath, baseText, req.TargetBlockID)
	if err != nil {
		mapPlacementError(w, r, err)
		return
	}

	targetBlock, ok := findPromptBlockByID(ast.Blocks, req.TargetBlockID)
	if !ok {
		writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, "targetBlockId not found in prompt AST", map[string]any{
			"targetBlockId": req.TargetBlockID,
		})
		return
	}

	variantByPos := make(map[diff.PlacementPosition]diff.PlacementVariant, len(allVariants))
	for _, v := range allVariants {
		variantByPos[v.Position] = v
	}

	selectedVariants := make([]diff.PlacementVariant, 0, len(requestedPositions))
	selectedPosSet := make(map[diff.PlacementPosition]bool, len(requestedPositions))
	for _, pos := range requestedPositions {
		v, exists := variantByPos[pos]
		if !exists {
			writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, fmt.Sprintf("placement variant for position %q unavailable", pos), nil)
			return
		}
		selectedVariants = append(selectedVariants, v)
		selectedPosSet[pos] = true
	}

	sweepID := store.NewULID()
	createdAt := s.placementNowRFC3339()

	// Create immutable content-addressed prompt_version + version_lineage rows for each requested position variant.
	variantVersions := make(map[string]string, len(selectedVariants))
	for _, v := range selectedVariants {
		variantFiles := cloneFileBytesMap(baseFiles)
		variantFiles[filePath] = []byte(v.Content)

		impReport, impErr := diff.ImportInlineFiles(
			r.Context(),
			s.deps.Store,
			projectID,
			basePV.Kind,
			variantFiles,
			basePV.ID,
			"placement:"+string(v.Position),
			diff.OriginEdit,
			sweepID,
			false,
		)
		if impErr != nil {
			if errors.Is(impErr, diff.ErrClassElevationConfirmRequired) {
				mapDomainError(w, r, impErr, map[string]any{
					"versionId":    impReport.VersionID,
					"currentClass": string(impReport.ElevationImpact.CurrentClass),
					"newClass":     string(impReport.ElevationImpact.NewClass),
				})
				return
			}
			mapPlacementError(w, r, impErr)
			return
		}
		variantVersions[string(v.Position)] = impReport.VersionID
	}

	var armInputs []diff.PlacementArmInput
	if executionMode == PlacementExecutionModeRecordedMetrics {
		armInputs, err = normalizeRecordedArmInputs(req.ArmMetrics, selectedPosSet, variantByPos, variantVersions, ast.TotalTokens)
		if err != nil {
			writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, err.Error(), nil)
			return
		}
	} else {
		armInputs = buildStructuralEstimateArmInputs(ast, targetBlock, selectedVariants, variantVersions)
	}

	report := diff.ComputePlacementImpactReport(
		sweepID,
		projectID,
		basePV.ID,
		filePath,
		targetBlock.BlockID,
		targetBlock.Role,
		buildPlacementExcerpt(targetBlock.Text, 160),
		armInputs,
	)

	armsEnvelope := storedPlacementArmsEnvelope{
		ExecutionMode:   executionMode,
		VariantVersions: variantVersions,
		Arms:            armInputs,
	}
	armsJSONBytes, err := json.Marshal(armsEnvelope)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "failed to encode placement sweep arms: "+err.Error(), nil)
		return
	}
	reportJSONBytes, err := json.Marshal(report)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "failed to encode placement impact report: "+err.Error(), nil)
		return
	}

	rec, err := s.deps.Store.AppendPlacementSweep(r.Context(), store.PlacementSweepRecord{
		ID:               sweepID,
		ProjectID:        projectID,
		BaseVersionID:    basePV.ID,
		FilePath:         filePath,
		TargetBlockID:    targetBlock.BlockID,
		TargetRole:       string(targetBlock.Role),
		ArmsJSON:         string(armsJSONBytes),
		Status:           "completed",
		SensitivityScore: report.PositionSensitivityScore,
		LITMDelta:        report.LostInTheMiddleDelta,
		RecommendedPos:   string(report.RecommendedPosition),
		ReportJSON:       string(reportJSONBytes),
		CreatedAt:        createdAt,
	})
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, PlacementSweepDTO{
		SweepID:         rec.ID,
		ProjectID:       rec.ProjectID,
		BaseVersionID:   rec.BaseVersionID,
		FilePath:        rec.FilePath,
		TargetBlockID:   rec.TargetBlockID,
		TargetRole:      rec.TargetRole,
		Status:          rec.Status,
		ExecutionMode:   executionMode,
		VariantVersions: variantVersions,
		Report:          report,
		CreatedAt:       rec.CreatedAt,
	})
}

// GET /api/projects/{projectId}/placement/sweeps
func (s *Server) handleListPlacementSweeps(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	projectID := strings.TrimSpace(r.PathValue("projectId"))
	if _, err := s.deps.Store.GetProject(r.Context(), projectID); err != nil {
		mapDomainError(w, r, err)
		return
	}

	limit := parseIntQuery(r.URL.Query().Get("limit"), 100, 1, 500)
	recs, err := s.deps.Store.ListPlacementSweepsByProject(r.Context(), projectID, limit)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}

	items := make([]PlacementSweepDTO, 0, len(recs))
	for _, rec := range recs {
		items = append(items, placementSweepRecordToDTO(rec))
	}
	writeJSON(w, http.StatusOK, PlacementSweepListResponse{
		Items: items,
	})
}

// GET /api/placement/sweeps/{sweepId}
func (s *Server) handleGetPlacementSweep(w http.ResponseWriter, r *http.Request) {
	if s.deps.Store == nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "store is not configured", nil)
		return
	}
	sweepID := strings.TrimSpace(r.PathValue("sweepId"))
	if sweepID == "" {
		writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, "sweepId is required", nil)
		return
	}

	rec, err := s.deps.Store.GetPlacementSweep(r.Context(), sweepID)
	if err != nil {
		mapDomainError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, placementSweepRecordToDTO(rec))
}

// --- Placement Handler Helpers ---

var errPlacementInvalidInput = errors.New("invalid placement request")

func (s *Server) placementNowRFC3339() string {
	if s.clock != nil {
		return s.clock().UTC().Format(time.RFC3339)
	}
	return store.NowRFC3339()
}

func (s *Server) loadProjectVersionFiles(
	ctx context.Context,
	projectID, versionID string,
) (store.PromptVersion, map[string][]byte, []diff.ManifestEntry, error) {
	versions, err := s.deps.Store.ListProjectVersions(ctx, projectID)
	if err != nil {
		return store.PromptVersion{}, nil, nil, err
	}
	var matched *store.PromptVersion
	for i := range versions {
		if versions[i].Version.ID == versionID {
			v := versions[i].Version
			matched = &v
			break
		}
	}
	if matched == nil {
		return store.PromptVersion{}, nil, nil, fmt.Errorf("%w: version %s in project %s", store.ErrNotFound, versionID, projectID)
	}
	files, entries, err := diff.ReadVersionFiles(s.deps.Store, matched.ManifestBlob)
	if err != nil {
		return store.PromptVersion{}, nil, nil, err
	}
	return *matched, files, entries, nil
}

func resolveVersionFileText(files map[string][]byte, entries []diff.ManifestEntry, requestedPath string) (string, string, error) {
	filePath := strings.TrimSpace(requestedPath)
	if filePath == "" {
		if _, ok := files["SKILL.md"]; ok {
			filePath = "SKILL.md"
		} else if len(entries) == 1 {
			filePath = entries[0].Path
		} else {
			return "", "", fmt.Errorf("%w: filePath is required for multi-file versions", errPlacementInvalidInput)
		}
	}
	raw, ok := files[filePath]
	if !ok {
		return "", "", fmt.Errorf("%w: file %q not found in version", store.ErrNotFound, filePath)
	}
	if !utf8.Valid(raw) {
		return "", "", fmt.Errorf("%w: file %q is not valid UTF-8 text", errPlacementInvalidInput, filePath)
	}
	return filePath, string(raw), nil
}

func (s *Server) resolvePlacementSourceText(
	ctx context.Context,
	projectID, versionID, filePath, inlineText string,
) (string, string, error) {
	if inlineText != "" {
		return strings.TrimSpace(filePath), inlineText, nil
	}
	versionID = strings.TrimSpace(versionID)
	if versionID == "" {
		return "", "", fmt.Errorf("%w: either text or versionId is required", errPlacementInvalidInput)
	}
	_, files, entries, err := s.loadProjectVersionFiles(ctx, projectID, versionID)
	if err != nil {
		return "", "", err
	}
	return resolveVersionFileText(files, entries, filePath)
}

func mapPlacementError(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		return
	}
	switch {
	case errors.Is(err, diff.ErrPlacementLexicalDrift):
		writeError(w, r, http.StatusUnprocessableEntity, CodeLexicalDriftDetected, err.Error(), nil)
	case errors.Is(err, diff.ErrPlacementBlockNotFound),
		errors.Is(err, diff.ErrPlacementBlockNotMovable),
		errors.Is(err, diff.ErrPlacementInsufficientBlocks),
		errors.Is(err, errPlacementInvalidInput):
		writeError(w, r, http.StatusBadRequest, CodePlacementInvalidRequest, err.Error(), nil)
	default:
		mapDomainError(w, r, err)
	}
}

func findPromptBlockByID(blocks []diff.PromptBlock, blockID string) (diff.PromptBlock, bool) {
	for _, b := range blocks {
		if b.BlockID == blockID {
			return b, true
		}
	}
	return diff.PromptBlock{}, false
}

func isValidPlacementPosition(pos diff.PlacementPosition) bool {
	switch pos {
	case diff.PosTop, diff.PosMiddle, diff.PosBottom, diff.PosInline:
		return true
	default:
		return false
	}
}

func normalizeRequestedPositions(raw []string) ([]diff.PlacementPosition, error) {
	if len(raw) == 0 {
		return []diff.PlacementPosition{
			diff.PosTop,
			diff.PosMiddle,
			diff.PosBottom,
			diff.PosInline,
		}, nil
	}
	seen := make(map[diff.PlacementPosition]bool, len(raw))
	out := make([]diff.PlacementPosition, 0, len(raw))
	for _, item := range raw {
		pos := diff.PlacementPosition(strings.ToLower(strings.TrimSpace(item)))
		if !isValidPlacementPosition(pos) {
			return nil, fmt.Errorf("invalid placement position %q: must be one of top, middle, bottom, inline", item)
		}
		if !seen[pos] {
			seen[pos] = true
			out = append(out, pos)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("at least one placement position is required")
	}
	return out, nil
}

func resolvePlacementExecutionMode(rawMode string, armMetricsCount int) (string, error) {
	mode := strings.ToLower(strings.TrimSpace(rawMode))
	if armMetricsCount > 0 {
		if mode == "" {
			return PlacementExecutionModeRecordedMetrics, nil
		}
		if mode != PlacementExecutionModeRecordedMetrics {
			return "", fmt.Errorf("executionMode must be %q when armMetrics are supplied", PlacementExecutionModeRecordedMetrics)
		}
		return mode, nil
	}
	if mode == "" {
		return PlacementExecutionModeStructuralEstimate, nil
	}
	if mode == PlacementExecutionModeRecordedMetrics {
		return "", fmt.Errorf("armMetrics are required when executionMode is %q", PlacementExecutionModeRecordedMetrics)
	}
	if mode != PlacementExecutionModeStructuralEstimate {
		return "", fmt.Errorf("invalid executionMode %q: must be %q or %q", rawMode, PlacementExecutionModeStructuralEstimate, PlacementExecutionModeRecordedMetrics)
	}
	return mode, nil
}

func normalizeRecordedArmInputs(
	rawArms []diff.PlacementArmInput,
	selectedPosSet map[diff.PlacementPosition]bool,
	variantByPos map[diff.PlacementPosition]diff.PlacementVariant,
	variantVersions map[string]string,
	totalTokens int,
) ([]diff.PlacementArmInput, error) {
	out := make([]diff.PlacementArmInput, 0, len(rawArms))
	for _, in := range rawArms {
		pos := diff.PlacementPosition(strings.ToLower(strings.TrimSpace(string(in.Position))))
		if !isValidPlacementPosition(pos) {
			return nil, fmt.Errorf("invalid armMetrics position %q", in.Position)
		}
		if !selectedPosSet[pos] {
			return nil, fmt.Errorf("armMetrics position %q is not included in requested sweep positions", pos)
		}
		cp := in
		cp.Position = pos
		if v, ok := variantByPos[pos]; ok {
			if cp.TokenOffsetRatio == 0 {
				cp.TokenOffsetRatio = v.TokenOffsetRatio
			}
			if cp.Zone == "" {
				cp.Zone = v.Zone
			}
		}
		if cp.VersionID == "" {
			cp.VersionID = variantVersions[string(pos)]
		}
		if cp.AvgTokensIn == 0 {
			cp.AvgTokensIn = totalTokens
		}
		out = append(out, cp)
	}
	return out, nil
}

// buildStructuralEstimateArmInputs computes deterministic $0 offline primacy/recency/middle-trough
// attention baseline estimates so users can inspect position-sensitivity and heatmaps before spending tokens.
func buildStructuralEstimateArmInputs(
	ast diff.PromptAST,
	target diff.PromptBlock,
	variants []diff.PlacementVariant,
	variantVersions map[string]string,
) []diff.PlacementArmInput {
	const syntheticRuns = 20

	troughDepth := 0.24
	roleAdherenceBias := 0.0
	switch target.Role {
	case diff.RoleConstraints, diff.RoleSafetyRules, diff.RoleOutputContract:
		troughDepth = 0.30
		roleAdherenceBias = -0.02
	case diff.RoleHeader:
		troughDepth = 0.26
		roleAdherenceBias = 0.01
	case diff.RoleExamples, diff.RoleContext, diff.RoleUnclassified:
		troughDepth = 0.22
		roleAdherenceBias = 0.02
	}

	// Modulate middle trough depth mildly with prompt length (bounded in [0.85, 1.15]).
	lenFactor := 0.85 + float64(ast.TotalTokens)/2000.0
	if lenFactor < 0.85 {
		lenFactor = 0.85
	}
	if lenFactor > 1.15 {
		lenFactor = 1.15
	}

	out := make([]diff.PlacementArmInput, 0, len(variants))
	for _, v := range variants {
		x := v.TokenOffsetRatio
		if x < 0 {
			x = 0
		}
		if x > 1 {
			x = 1
		}

		// U-shaped primacy/recency baseline with Gaussian middle trough centered at x = 0.50,
		// combined with structural slot bias (frontmatter/role preambles shift raw x of top slot).
		edgeBaseline := 0.94*(1.0-x) + 0.90*x
		dist := (x - 0.50) / 0.22
		middleTrough := math.Exp(-0.5 * dist * dist)

		slotBias := 0.0
		switch v.Position {
		case diff.PosTop:
			slotBias = 0.10
		case diff.PosBottom:
			slotBias = 0.04
		case diff.PosInline:
			slotBias = 0.05
		case diff.PosMiddle:
			slotBias = -0.10
		}

		estRate := edgeBaseline - troughDepth*lenFactor*middleTrough + slotBias
		estRate = clampPlacementRate(estRate, 0.25, 0.96)
		roleRate := clampPlacementRate(estRate+roleAdherenceBias, 0.20, 0.98)

		passed := int(math.Round(estRate * float64(syntheticRuns)))
		if passed < 0 {
			passed = 0
		}
		if passed > syntheticRuns {
			passed = syntheticRuns
		}

		out = append(out, diff.PlacementArmInput{
			Position:         v.Position,
			VersionID:        variantVersions[string(v.Position)],
			TokenOffsetRatio: v.TokenOffsetRatio,
			Zone:             v.Zone,
			RunsCompleted:    syntheticRuns,
			RunsPassed:       passed,
			AvgLatencyMs:     0, // $0 offline structural estimate
			AvgTokensIn:      ast.TotalTokens,
			GraderPassRates: map[string]float64{
				"structural_estimate:primacy_recency": math.Round(estRate*10000) / 10000,
				"structural_estimate:role_adherence":  math.Round(roleRate*10000) / 10000,
			},
		})
	}
	return out
}

func clampPlacementRate(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func buildPlacementExcerpt(text string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(text), " ")
	runes := []rune(collapsed)
	if len(runes) <= maxRunes {
		return collapsed
	}
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-3]) + "..."
}

func cloneFileBytesMap(src map[string][]byte) map[string][]byte {
	dst := make(map[string][]byte, len(src))
	for k, v := range src {
		cp := make([]byte, len(v))
		copy(cp, v)
		dst[k] = cp
	}
	return dst
}

func placementSweepRecordToDTO(rec store.PlacementSweepRecord) PlacementSweepDTO {
	var report diff.PlacementImpactReport
	if strings.TrimSpace(rec.ReportJSON) != "" {
		_ = json.Unmarshal([]byte(rec.ReportJSON), &report)
	}
	if report.SweepID == "" {
		report.SweepID = rec.ID
	}
	if report.ProjectID == "" {
		report.ProjectID = rec.ProjectID
	}
	if report.BaseVersionID == "" {
		report.BaseVersionID = rec.BaseVersionID
	}
	if report.FilePath == "" {
		report.FilePath = rec.FilePath
	}
	if report.TargetBlockID == "" {
		report.TargetBlockID = rec.TargetBlockID
	}
	if report.TargetRole == "" {
		report.TargetRole = diff.BlockRole(rec.TargetRole)
	}
	if report.Arms == nil {
		report.Arms = []diff.PlacementArmMetrics{}
	}
	if report.HeatmapCells == nil {
		report.HeatmapCells = []diff.PlacementHeatmapCell{}
	}

	var env storedPlacementArmsEnvelope
	if strings.TrimSpace(rec.ArmsJSON) != "" {
		_ = json.Unmarshal([]byte(rec.ArmsJSON), &env)
	}

	variantVersions := env.VariantVersions
	if variantVersions == nil {
		variantVersions = make(map[string]string)
		for _, arm := range report.Arms {
			if arm.VersionID != "" {
				variantVersions[string(arm.Position)] = arm.VersionID
			}
		}
	}

	executionMode := env.ExecutionMode
	if executionMode == "" {
		executionMode = PlacementExecutionModeStructuralEstimate
		for _, arm := range report.Arms {
			if arm.ExperimentID != "" || arm.AvgLatencyMs > 0 {
				executionMode = PlacementExecutionModeRecordedMetrics
				break
			}
		}
	}

	return PlacementSweepDTO{
		SweepID:         rec.ID,
		ProjectID:       rec.ProjectID,
		BaseVersionID:   rec.BaseVersionID,
		FilePath:        rec.FilePath,
		TargetBlockID:   rec.TargetBlockID,
		TargetRole:      rec.TargetRole,
		Status:          rec.Status,
		ExecutionMode:   executionMode,
		VariantVersions: variantVersions,
		Report:          report,
		CreatedAt:       rec.CreatedAt,
	}
}
