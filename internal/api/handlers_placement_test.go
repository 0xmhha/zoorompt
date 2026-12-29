package api

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/store"
)

const testPlacementSkillDoc = `---
name: placement-debugger-skill
description: Deterministic test prompt for F-51 placement handler tests
---

## Role
You are a senior prompt auditor reviewing structured instructions for deterministic compliance.

## Context
The repository contains immutable prompt versions stored in SQLite with content-addressed manifests.
Each section covers domain context, background documentation, and reference conventions used during evaluation.

## Constraints
- MUST never emit raw API keys, tokens, or private credentials in any output.
- MUST strictly preserve every section heading without introducing lexical drift.
- NEVER ignore required JSON schema keys.

## Output Format
Return only valid JSON matching the response schema with fields summary, score, and violations.

## Examples
Input: Check prompt layout
Output: {"summary":"ok","score":1.0,"violations":[]}
`

func newPlacementTestMux(t *testing.T, clockFn func() time.Time) (*Server, *http.ServeMux, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	if clockFn == nil {
		base := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
		clockFn = func() time.Time { return base }
	}
	srv := &Server{
		deps:  Dependencies{Store: st},
		clock: clockFn,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/projects/{projectId}/placement/analyze-blocks", srv.handleAnalyzePlacementBlocks)
	mux.HandleFunc("POST /api/projects/{projectId}/placement/preview-variants", srv.handlePreviewPlacementVariants)
	mux.HandleFunc("POST /api/projects/{projectId}/placement/sweeps", srv.handleRunPlacementSweep)
	mux.HandleFunc("GET /api/projects/{projectId}/placement/sweeps", srv.handleListPlacementSweeps)
	mux.HandleFunc("GET /api/placement/sweeps/{sweepId}", srv.handleGetPlacementSweep)
	return srv, mux, st
}

func seedPlacementProjectAndVersion(t *testing.T, st *store.Store, name, filePath, content string) (store.Project, string) {
	t.Helper()
	ctx := context.Background()
	proj, err := st.CreateProject(ctx, name, store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject(%s): %v", name, err)
	}
	rep, err := diff.ImportInlineFiles(
		ctx,
		st,
		proj.ID,
		diff.KindSkill,
		map[string][]byte{filePath: []byte(content)},
		"",
		"initial",
		diff.OriginImport,
		"",
		false,
	)
	if err != nil {
		t.Fatalf("ImportInlineFiles(%s): %v", name, err)
	}
	return proj, rep.VersionID
}

func doMuxJSONRequest(t *testing.T, mux *http.ServeMux, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode request body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func decodePlacementStrict(t *testing.T, raw []byte, dst any) {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		t.Fatalf("strict JSON decode failed: %v\nbody: %s", err, string(raw))
	}
}

func TestPlacementHandlers_AnalyzeBlocks_StoredAndInline(t *testing.T) {
	_, mux, st := newPlacementTestMux(t, nil)
	projA, verA := seedPlacementProjectAndVersion(t, st, "placement-proj-a", "SKILL.md", testPlacementSkillDoc)
	projB, _ := seedPlacementProjectAndVersion(t, st, "placement-proj-b", "SKILL.md", "# Separate Project\nDifferent content.\n")

	// 1. Analyze from stored versionId + filePath.
	rec := doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+projA.ID+"/placement/analyze-blocks", AnalyzePlacementBlocksRequest{
		VersionID: verA,
		FilePath:  "SKILL.md",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("analyze-blocks (stored) status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var ast diff.PromptAST
	decodePlacementStrict(t, rec.Body.Bytes(), &ast)
	if ast.File != "SKILL.md" {
		t.Fatalf("ast.File = %q, want SKILL.md", ast.File)
	}
	if ast.TotalTokens <= 0 || ast.TotalLines <= 0 {
		t.Fatalf("expected positive token/line counts, got tokens=%d lines=%d", ast.TotalTokens, ast.TotalLines)
	}
	if ast.Frontmatter == "" {
		t.Fatalf("expected frontmatter to be extracted")
	}
	if len(ast.Blocks) < 6 {
		t.Fatalf("expected at least 6 blocks (frontmatter + 5 sections), got %d", len(ast.Blocks))
	}
	if ast.Blocks[0].BlockKind != diff.BlockFrontmatter || ast.Blocks[0].Movable {
		t.Fatalf("expected block 0 to be non-movable frontmatter, got %+v", ast.Blocks[0])
	}

	roles := make(map[diff.BlockRole]bool)
	for _, b := range ast.Blocks {
		roles[b.Role] = true
	}
	for _, want := range []diff.BlockRole{diff.RoleHeader, diff.RoleContext, diff.RoleConstraints, diff.RoleOutputContract, diff.RoleExamples} {
		if !roles[want] {
			t.Fatalf("expected role %q in analyzed AST, got roles=%v", want, roles)
		}
	}

	// 2. Analyze directly from inline text (without versionId).
	inlineDoc := "# Role\nYou are an assistant.\n\n## Constraints\n- MUST always answer concisely.\n\n## Output Format\nReturn valid JSON.\n"
	rec = doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+projA.ID+"/placement/analyze-blocks", AnalyzePlacementBlocksRequest{
		FilePath: "inline.md",
		Text:     inlineDoc,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("analyze-blocks (inline) status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var inlineAST diff.PromptAST
	decodePlacementStrict(t, rec.Body.Bytes(), &inlineAST)
	if inlineAST.File != "inline.md" || len(inlineAST.Blocks) != 3 {
		t.Fatalf("unexpected inline AST: file=%q blocks=%d", inlineAST.File, len(inlineAST.Blocks))
	}

	// 3. Cross-project version access returns 404 NOT_FOUND.
	rec = doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+projB.ID+"/placement/analyze-blocks", AnalyzePlacementBlocksRequest{
		VersionID: verA,
		FilePath:  "SKILL.md",
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when version belongs to another project, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. Missing both text and versionId returns 400 INVALID_REQUEST.
	rec = doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+projA.ID+"/placement/analyze-blocks", AnalyzePlacementBlocksRequest{
		FilePath: "SKILL.md",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing text/versionId, got %d: %s", rec.Code, rec.Body.String())
	}
	var errEnv ErrorEnvelope
	decodePlacementStrict(t, rec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodePlacementInvalidRequest {
		t.Fatalf("error code = %q, want %q", errEnv.Error.Code, CodePlacementInvalidRequest)
	}
}

func TestPlacementHandlers_PreviewVariants_ZeroDriftAndValidation(t *testing.T) {
	_, mux, st := newPlacementTestMux(t, nil)
	proj, verID := seedPlacementProjectAndVersion(t, st, "preview-proj", "SKILL.md", testPlacementSkillDoc)

	ast := diff.AnalyzePromptBlocks("SKILL.md", testPlacementSkillDoc)
	var frontmatterID, constraintsID string
	for _, b := range ast.Blocks {
		if b.BlockKind == diff.BlockFrontmatter {
			frontmatterID = b.BlockID
		}
		if b.Role == diff.RoleConstraints {
			constraintsID = b.BlockID
		}
	}
	if frontmatterID == "" || constraintsID == "" {
		t.Fatalf("expected frontmatter and constraints blocks in fixture AST")
	}

	// 1. Valid preview for movable constraints block -> 4 variants with zeroLexicalDrift == true.
	rec := doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+proj.ID+"/placement/preview-variants", PreviewPlacementVariantsRequest{
		VersionID:     verID,
		FilePath:      "SKILL.md",
		TargetBlockID: constraintsID,
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("preview-variants status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var preview PreviewPlacementVariantsResponse
	decodePlacementStrict(t, rec.Body.Bytes(), &preview)
	if preview.TargetBlock.BlockID != constraintsID || preview.TargetBlock.Role != diff.RoleConstraints {
		t.Fatalf("unexpected targetBlock: %+v", preview.TargetBlock)
	}
	if len(preview.Variants) != 4 {
		t.Fatalf("expected 4 placement variants, got %d", len(preview.Variants))
	}
	seenPos := map[diff.PlacementPosition]bool{}
	for _, v := range preview.Variants {
		seenPos[v.Position] = true
		if !v.ZeroLexicalDrift {
			t.Fatalf("variant %s violated zeroLexicalDrift", v.Position)
		}
		if v.SubstantiveChanges != 0 {
			t.Fatalf("variant %s had substantiveChanges=%d, want 0", v.Position, v.SubstantiveChanges)
		}
		if !strings.HasPrefix(v.Content, "---\nname: placement-debugger-skill\n") {
			t.Fatalf("variant %s did not keep YAML frontmatter pinned at line 1", v.Position)
		}
	}
	for _, pos := range []diff.PlacementPosition{diff.PosTop, diff.PosMiddle, diff.PosBottom, diff.PosInline} {
		if !seenPos[pos] {
			t.Fatalf("missing canonical variant position %q", pos)
		}
	}

	// 2. Non-movable YAML frontmatter block -> 400 INVALID_REQUEST.
	rec = doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+proj.ID+"/placement/preview-variants", PreviewPlacementVariantsRequest{
		VersionID:     verID,
		FilePath:      "SKILL.md",
		TargetBlockID: frontmatterID,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for non-movable frontmatter, got %d: %s", rec.Code, rec.Body.String())
	}
	var errEnv ErrorEnvelope
	decodePlacementStrict(t, rec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodePlacementInvalidRequest {
		t.Fatalf("error code = %q, want %q", errEnv.Error.Code, CodePlacementInvalidRequest)
	}

	// 3. Unknown targetBlockId -> 400 INVALID_REQUEST.
	rec = doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+proj.ID+"/placement/preview-variants", PreviewPlacementVariantsRequest{
		VersionID:     verID,
		FilePath:      "SKILL.md",
		TargetBlockID: "deadbeef00000000",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown targetBlockId, got %d: %s", rec.Code, rec.Body.String())
	}
	decodePlacementStrict(t, rec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodePlacementInvalidRequest {
		t.Fatalf("error code = %q, want %q", errEnv.Error.Code, CodePlacementInvalidRequest)
	}

	// 4. Insufficient movable blocks (< 2) -> 400 INVALID_REQUEST.
	singleBlock := "## Only Section\nJust one movable block here.\n"
	singleAST := diff.AnalyzePromptBlocks("single.md", singleBlock)
	rec = doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+proj.ID+"/placement/preview-variants", PreviewPlacementVariantsRequest{
		FilePath:      "single.md",
		Text:          singleBlock,
		TargetBlockID: singleAST.Blocks[0].BlockID,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for insufficient movable blocks, got %d: %s", rec.Code, rec.Body.String())
	}
	decodePlacementStrict(t, rec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodePlacementInvalidRequest {
		t.Fatalf("error code = %q, want %q", errEnv.Error.Code, CodePlacementInvalidRequest)
	}
}

func TestPlacementHandlers_RunSweep_StructuralEstimateAndRecordedMetrics(t *testing.T) {
	tick := 0
	baseTime := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	_, mux, st := newPlacementTestMux(t, func() time.Time {
		tick++
		return baseTime.Add(time.Duration(tick) * time.Second)
	})

	proj, verID := seedPlacementProjectAndVersion(t, st, "sweep-proj", "SKILL.md", testPlacementSkillDoc)
	otherProj, _ := seedPlacementProjectAndVersion(t, st, "other-proj", "SKILL.md", "# Other Project\nDistinct content.\n")

	ast := diff.AnalyzePromptBlocks("SKILL.md", testPlacementSkillDoc)
	var constraintsID string
	for _, b := range ast.Blocks {
		if b.Role == diff.RoleConstraints {
			constraintsID = b.BlockID
			break
		}
	}
	if constraintsID == "" {
		t.Fatal("constraints block not found")
	}

	// 1. Default $0 offline structural_estimate sweep.
	rec := doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+proj.ID+"/placement/sweeps", RunPlacementSweepRequest{
		VersionID:     verID,
		FilePath:      "SKILL.md",
		TargetBlockID: constraintsID,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST sweep (structural_estimate) status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var estSweep PlacementSweepDTO
	decodePlacementStrict(t, rec.Body.Bytes(), &estSweep)

	if estSweep.SweepID == "" || estSweep.ProjectID != proj.ID || estSweep.BaseVersionID != verID {
		t.Fatalf("unexpected sweep identity: %+v", estSweep)
	}
	if estSweep.Status != "completed" {
		t.Fatalf("status = %q, want completed", estSweep.Status)
	}
	if estSweep.ExecutionMode != PlacementExecutionModeStructuralEstimate {
		t.Fatalf("executionMode = %q, want %q", estSweep.ExecutionMode, PlacementExecutionModeStructuralEstimate)
	}
	if estSweep.TargetRole != string(diff.RoleConstraints) {
		t.Fatalf("targetRole = %q, want %q", estSweep.TargetRole, diff.RoleConstraints)
	}
	if len(estSweep.VariantVersions) != 4 {
		t.Fatalf("expected 4 immutable variant versions, got %d: %+v", len(estSweep.VariantVersions), estSweep.VariantVersions)
	}
	if len(estSweep.Report.Arms) != 4 {
		t.Fatalf("expected 4 report arms, got %d", len(estSweep.Report.Arms))
	}
	if estSweep.Report.PositionSensitivityScore <= 0 {
		t.Fatalf("expected positive structural positionSensitivityScore, got %f", estSweep.Report.PositionSensitivityScore)
	}
	if estSweep.Report.LostInTheMiddleDelta <= 0 {
		t.Fatalf("expected positive structural lostInTheMiddleDelta, got %f", estSweep.Report.LostInTheMiddleDelta)
	}
	if estSweep.Report.RecommendedPosition == diff.PosMiddle {
		t.Fatalf("expected structural estimate not to recommend middle, got %q", estSweep.Report.RecommendedPosition)
	}
	if len(estSweep.Report.HeatmapCells) == 0 {
		t.Fatalf("expected non-empty heatmap cells for structural estimate")
	}
	for _, cell := range estSweep.Report.HeatmapCells {
		if !strings.HasPrefix(cell.GraderID, "structural_estimate:") {
			t.Fatalf("expected structural_estimate:* grader label, got %q", cell.GraderID)
		}
	}

	// Verify immutable prompt_version + version_lineage rows exist in store.
	ctx := context.Background()
	projVersions, err := st.ListProjectVersions(ctx, proj.ID)
	if err != nil {
		t.Fatalf("ListProjectVersions: %v", err)
	}
	verMap := make(map[string]store.VersionWithLineage, len(projVersions))
	for _, vwl := range projVersions {
		verMap[vwl.Version.ID] = vwl
	}
	for pos, vID := range estSweep.VariantVersions {
		vwl, ok := verMap[vID]
		if !ok {
			t.Fatalf("variant version %s for position %s not linked to project", vID, pos)
		}
		foundLineage := false
		for _, lin := range vwl.Lineage {
			if lin.OriginKind == diff.OriginEdit && lin.Label == "placement:"+pos && lin.ParentVersionID == verID && lin.OriginID == estSweep.SweepID {
				foundLineage = true
				break
			}
		}
		if !foundLineage {
			t.Fatalf("expected lineage (origin_kind=edit, label=placement:%s, parent=%s, origin_id=%s), got %+v", pos, verID, estSweep.SweepID, vwl.Lineage)
		}
	}

	// Verify append-only placement_sweeps row persisted.
	storedRec, err := st.GetPlacementSweep(ctx, estSweep.SweepID)
	if err != nil {
		t.Fatalf("GetPlacementSweep: %v", err)
	}
	if storedRec.SensitivityScore != estSweep.Report.PositionSensitivityScore || storedRec.LITMDelta != estSweep.Report.LostInTheMiddleDelta {
		t.Fatalf("persisted sweep metrics mismatch: stored=(%f,%f) dto=(%f,%f)",
			storedRec.SensitivityScore, storedRec.LITMDelta,
			estSweep.Report.PositionSensitivityScore, estSweep.Report.LostInTheMiddleDelta)
	}

	// 2. Recorded metrics sweep with synthetic pass rates (also exercises idempotent variant content hashes!).
	rec = doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+proj.ID+"/placement/sweeps", RunPlacementSweepRequest{
		VersionID:     verID,
		FilePath:      "SKILL.md",
		TargetBlockID: constraintsID,
		ExecutionMode: PlacementExecutionModeRecordedMetrics,
		ArmMetrics: []diff.PlacementArmInput{
			{
				Position:      diff.PosTop,
				RunsCompleted: 20,
				RunsPassed:    19, // 0.95
				AvgLatencyMs:  410,
				GraderPassRates: map[string]float64{
					"format_json":   1.0,
					"rule_adherence": 0.95,
				},
			},
			{
				Position:      diff.PosMiddle,
				RunsCompleted: 20,
				RunsPassed:    11, // 0.55
				AvgLatencyMs:  420,
				GraderPassRates: map[string]float64{
					"format_json":   0.70,
					"rule_adherence": 0.55,
				},
			},
			{
				Position:      diff.PosBottom,
				RunsCompleted: 20,
				RunsPassed:    18, // 0.90
				AvgLatencyMs:  405,
				GraderPassRates: map[string]float64{
					"format_json":   0.95,
					"rule_adherence": 0.90,
				},
			},
			{
				Position:      diff.PosInline,
				RunsCompleted: 20,
				RunsPassed:    17, // 0.85
				AvgLatencyMs:  415,
				GraderPassRates: map[string]float64{
					"format_json":   0.90,
					"rule_adherence": 0.85,
				},
			},
		},
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST sweep (recorded_metrics) status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var recSweep PlacementSweepDTO
	decodePlacementStrict(t, rec.Body.Bytes(), &recSweep)

	if recSweep.ExecutionMode != PlacementExecutionModeRecordedMetrics {
		t.Fatalf("executionMode = %q, want %q", recSweep.ExecutionMode, PlacementExecutionModeRecordedMetrics)
	}
	if recSweep.SweepID == estSweep.SweepID {
		t.Fatalf("expected second sweep to get a distinct append-only sweepId")
	}
	// Content-addressed variant version IDs must be identical across repeated sweeps (idempotent!).
	for pos, vID := range estSweep.VariantVersions {
		if recSweep.VariantVersions[pos] != vID {
			t.Fatalf("expected idempotent variant version for %s: first=%s second=%s", pos, vID, recSweep.VariantVersions[pos])
		}
	}
	// Exact metrics verification:
	// max=0.95 (top), min=0.55 (middle) -> sensitivity = 0.40
	// LITM = ((0.95 + 0.90) / 2) - 0.55 = 0.925 - 0.55 = 0.375
	if math.Abs(recSweep.Report.PositionSensitivityScore-0.40) > 1e-6 {
		t.Fatalf("PositionSensitivityScore = %f, want 0.40", recSweep.Report.PositionSensitivityScore)
	}
	if !recSweep.Report.PositionSensitive {
		t.Fatalf("expected PositionSensitive == true for score 0.40")
	}
	if math.Abs(recSweep.Report.LostInTheMiddleDelta-0.375) > 1e-6 {
		t.Fatalf("LostInTheMiddleDelta = %f, want 0.375", recSweep.Report.LostInTheMiddleDelta)
	}
	if recSweep.Report.RecommendedPosition != diff.PosTop {
		t.Fatalf("RecommendedPosition = %q, want top", recSweep.Report.RecommendedPosition)
	}
	if len(recSweep.Report.HeatmapCells) != 8 {
		t.Fatalf("expected 8 heatmap cells (4 arms x 2 graders), got %d", len(recSweep.Report.HeatmapCells))
	}

	// 3. Error cases: cross-project version -> 404, invalid position -> 400, recorded_metrics with empty armMetrics -> 400.
	rec = doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+otherProj.ID+"/placement/sweeps", RunPlacementSweepRequest{
		VersionID:     verID,
		FilePath:      "SKILL.md",
		TargetBlockID: constraintsID,
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for cross-project versionId, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+proj.ID+"/placement/sweeps", RunPlacementSweepRequest{
		VersionID:     verID,
		FilePath:      "SKILL.md",
		TargetBlockID: constraintsID,
		Positions:     []string{"top", "sideways"},
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid position, got %d: %s", rec.Code, rec.Body.String())
	}

	rec = doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+proj.ID+"/placement/sweeps", RunPlacementSweepRequest{
		VersionID:     verID,
		FilePath:      "SKILL.md",
		TargetBlockID: constraintsID,
		ExecutionMode: PlacementExecutionModeRecordedMetrics,
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for recorded_metrics without armMetrics, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestPlacementHandlers_ListAndGetSweeps(t *testing.T) {
	tick := 0
	baseTime := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	_, mux, st := newPlacementTestMux(t, func() time.Time {
		tick++
		return baseTime.Add(time.Duration(tick) * time.Second)
	})

	projA, verA := seedPlacementProjectAndVersion(t, st, "list-proj-a", "SKILL.md", testPlacementSkillDoc)
	projB, verB := seedPlacementProjectAndVersion(t, st, "list-proj-b", "SKILL.md", testPlacementSkillDoc)

	ast := diff.AnalyzePromptBlocks("SKILL.md", testPlacementSkillDoc)
	var constraintsID string
	for _, b := range ast.Blocks {
		if b.Role == diff.RoleConstraints {
			constraintsID = b.BlockID
			break
		}
	}

	// 1. Empty list returns {"items":[]} (never null).
	rec := doMuxJSONRequest(t, mux, http.MethodGet, "/api/projects/"+projA.ID+"/placement/sweeps", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET empty sweeps status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if strings.TrimSpace(rec.Body.String()) != `{"items":[]}` {
		t.Fatalf("expected exact empty items array JSON, got %s", rec.Body.String())
	}

	// 2. Create 2 sweeps on projA and 1 sweep on projB.
	rec1 := doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+projA.ID+"/placement/sweeps", RunPlacementSweepRequest{
		VersionID:     verA,
		FilePath:      "SKILL.md",
		TargetBlockID: constraintsID,
	})
	if rec1.Code != http.StatusCreated {
		t.Fatalf("create sweep 1 failed: %d %s", rec1.Code, rec1.Body.String())
	}
	var sw1 PlacementSweepDTO
	decodePlacementStrict(t, rec1.Body.Bytes(), &sw1)

	rec2 := doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+projA.ID+"/placement/sweeps", RunPlacementSweepRequest{
		VersionID:     verA,
		FilePath:      "SKILL.md",
		TargetBlockID: constraintsID,
		Positions:     []string{"top", "middle", "bottom"},
		ArmMetrics: []diff.PlacementArmInput{
			{Position: diff.PosTop, RunsCompleted: 10, RunsPassed: 10},
			{Position: diff.PosMiddle, RunsCompleted: 10, RunsPassed: 6},
			{Position: diff.PosBottom, RunsCompleted: 10, RunsPassed: 9},
		},
	})
	if rec2.Code != http.StatusCreated {
		t.Fatalf("create sweep 2 failed: %d %s", rec2.Code, rec2.Body.String())
	}
	var sw2 PlacementSweepDTO
	decodePlacementStrict(t, rec2.Body.Bytes(), &sw2)

	recB := doMuxJSONRequest(t, mux, http.MethodPost, "/api/projects/"+projB.ID+"/placement/sweeps", RunPlacementSweepRequest{
		VersionID:     verB,
		FilePath:      "SKILL.md",
		TargetBlockID: constraintsID,
	})
	if recB.Code != http.StatusCreated {
		t.Fatalf("create sweep B failed: %d %s", recB.Code, recB.Body.String())
	}

	// 3. List projA sweeps -> only projA's 2 sweeps, newest-first.
	rec = doMuxJSONRequest(t, mux, http.MethodGet, "/api/projects/"+projA.ID+"/placement/sweeps", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET projA sweeps status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var listResp PlacementSweepListResponse
	decodePlacementStrict(t, rec.Body.Bytes(), &listResp)
	if len(listResp.Items) != 2 {
		t.Fatalf("expected 2 sweeps for projA, got %d", len(listResp.Items))
	}
	if listResp.Items[0].SweepID != sw2.SweepID || listResp.Items[1].SweepID != sw1.SweepID {
		t.Fatalf("expected newest-first order [%s, %s], got [%s, %s]",
			sw2.SweepID, sw1.SweepID, listResp.Items[0].SweepID, listResp.Items[1].SweepID)
	}
	if listResp.Items[0].ExecutionMode != PlacementExecutionModeRecordedMetrics || len(listResp.Items[0].VariantVersions) != 3 {
		t.Fatalf("unexpected reconstructed sw2 in list: %+v", listResp.Items[0])
	}
	if listResp.Items[1].ExecutionMode != PlacementExecutionModeStructuralEstimate || len(listResp.Items[1].VariantVersions) != 4 {
		t.Fatalf("unexpected reconstructed sw1 in list: %+v", listResp.Items[1])
	}

	// 4. GET /api/placement/sweeps/{sweepId} roundtrips exact sweep details.
	rec = doMuxJSONRequest(t, mux, http.MethodGet, "/api/placement/sweeps/"+sw2.SweepID, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET sweep by id status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got PlacementSweepDTO
	decodePlacementStrict(t, rec.Body.Bytes(), &got)
	if got.SweepID != sw2.SweepID || got.ExecutionMode != PlacementExecutionModeRecordedMetrics {
		t.Fatalf("unexpected GET sweep response: %+v", got)
	}
	if math.Abs(got.Report.PositionSensitivityScore-sw2.Report.PositionSensitivityScore) > 1e-6 {
		t.Fatalf("report sensitivity mismatch: got=%f want=%f", got.Report.PositionSensitivityScore, sw2.Report.PositionSensitivityScore)
	}
	if len(got.VariantVersions) != 3 {
		t.Fatalf("expected 3 variant versions on sw2, got %+v", got.VariantVersions)
	}

	// 5. GET unknown sweepId -> 404 NOT_FOUND.
	rec = doMuxJSONRequest(t, mux, http.MethodGet, "/api/placement/sweeps/01ZZZZZZZZZZZZZZZZZZZZZZZZ", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown sweepId, got %d: %s", rec.Code, rec.Body.String())
	}
	var errEnv ErrorEnvelope
	decodePlacementStrict(t, rec.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodeNotFound {
		t.Fatalf("error code = %q, want %q", errEnv.Error.Code, CodeNotFound)
	}

	// 6. GET sweeps for unknown project -> 404 NOT_FOUND.
	rec = doMuxJSONRequest(t, mux, http.MethodGet, "/api/projects/01ZZZZZZZZZZZZZZZZZZZZZZZZ/placement/sweeps", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown projectId, got %d: %s", rec.Code, rec.Body.String())
	}
}
