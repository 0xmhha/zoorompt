package diff

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func loadPlacementFixture(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join("..", "..", "testdata", "fixtures", "placement", name)
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read fixture %s: %v", p, err)
	}
	return string(raw)
}

func nonBlankLineMultiset(s string) []string {
	lines := splitLinesPreserveContent(string(stripUTF8BOM([]byte(s))))
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if strings.TrimSpace(l) != "" {
			out = append(out, l)
		}
	}
	sort.Strings(out)
	return out
}

func TestAnalyzePromptBlocks_GoldenFixturesDeterministic(t *testing.T) {
	t.Run("en_multi_section_prompt", func(t *testing.T) {
		text := loadPlacementFixture(t, "en_multi_section_prompt.md")
		ast1 := AnalyzePromptBlocks("prompts/en_multi_section_prompt.md", text)
		ast2 := AnalyzePromptBlocks("prompts/en_multi_section_prompt.md", text)

		if !reflect.DeepEqual(ast1, ast2) {
			t.Fatalf("AnalyzePromptBlocks is not deterministic across repeated calls")
		}
		if ast1.Frontmatter != "" {
			t.Fatalf("expected empty frontmatter, got %q", ast1.Frontmatter)
		}
		if ast1.TotalTokens <= 0 || ast1.TotalLines <= 0 {
			t.Fatalf("expected positive totalTokens and totalLines, got tokens=%d lines=%d", ast1.TotalTokens, ast1.TotalLines)
		}

		wantRoles := []BlockRole{
			RoleHeader,
			RoleContext,
			RoleConstraints,
			RoleExamples,
			RoleOutputContract,
			RoleSafetyRules,
		}
		if len(ast1.Blocks) != len(wantRoles) {
			t.Fatalf("expected %d blocks, got %d", len(wantRoles), len(ast1.Blocks))
		}

		prevEndRatio := 0.0
		seenIDs := make(map[string]bool)
		for i, b := range ast1.Blocks {
			if b.Role != wantRoles[i] {
				t.Errorf("block[%d] heading=%q role=%q, want %q", i, b.Heading, b.Role, wantRoles[i])
			}
			if b.BlockKind != BlockSection {
				t.Errorf("block[%d] kind=%q, want %q", i, b.BlockKind, BlockSection)
			}
			if !b.Movable {
				t.Errorf("block[%d] expected Movable=true", i)
			}
			if b.RoleConfidence < 0.80 || b.RoleConfidence > 1.0 {
				t.Errorf("block[%d] roleConfidence=%v outside [0.80, 1.0]", i, b.RoleConfidence)
			}
			if len(b.BlockID) != 16 {
				t.Errorf("block[%d] blockId=%q length=%d, want 16", i, b.BlockID, len(b.BlockID))
			}
			if seenIDs[b.BlockID] {
				t.Errorf("duplicate blockId %q", b.BlockID)
			}
			seenIDs[b.BlockID] = true

			if b.StartLine < 1 || b.EndLine < b.StartLine || b.EndLine > ast1.TotalLines {
				t.Errorf("block[%d] invalid line span %d..%d (total=%d)", i, b.StartLine, b.EndLine, ast1.TotalLines)
			}
			if b.StartOffsetRatio < 0.0 || b.EndOffsetRatio > 1.0 || b.StartOffsetRatio > b.EndOffsetRatio {
				t.Errorf("block[%d] invalid offset ratios [%v, %v]", i, b.StartOffsetRatio, b.EndOffsetRatio)
			}
			if b.StartOffsetRatio+1e-5 < prevEndRatio {
				t.Errorf("block[%d] offset ratio decreased: start=%v < prevEnd=%v", i, b.StartOffsetRatio, prevEndRatio)
			}
			prevEndRatio = b.EndOffsetRatio
			if b.Zone != "primacy" && b.Zone != "middle" && b.Zone != "recency" {
				t.Errorf("block[%d] unexpected zone %q", i, b.Zone)
			}
		}
		if math.Abs(ast1.Blocks[len(ast1.Blocks)-1].EndOffsetRatio-1.0) > 1e-5 {
			t.Errorf("last block EndOffsetRatio=%v, want 1.0", ast1.Blocks[len(ast1.Blocks)-1].EndOffsetRatio)
		}
	})

	t.Run("ko_en_bilingual_skill", func(t *testing.T) {
		text := loadPlacementFixture(t, "ko_en_bilingual_skill.md")

		// Ensure the hand-made SKILL.md fixture also passes F-37 structural validation with zero errors.
		diags := ValidateSkillStructure(map[string][]byte{"SKILL.md": []byte(text)}, nil)
		for _, d := range diags {
			if d.Severity == DiagError {
				t.Fatalf("fixture SKILL.md failed structural validation: %+v", d)
			}
		}

		ast1 := AnalyzePromptBlocks("SKILL.md", text)
		ast2 := AnalyzePromptBlocks("SKILL.md", text)
		if !reflect.DeepEqual(ast1, ast2) {
			t.Fatalf("AnalyzePromptBlocks is not deterministic on ko_en_bilingual_skill.md")
		}
		if ast1.Frontmatter == "" {
			t.Fatalf("expected non-empty YAML frontmatter")
		}

		wantKinds := []string{
			BlockFrontmatter,
			BlockSection,
			BlockSection,
			BlockSection,
			BlockSection,
			BlockSection,
			BlockSection,
		}
		wantRoles := []BlockRole{
			RoleHeader,
			RoleHeader,
			RoleContext,
			RoleConstraints,
			RoleExamples,
			RoleOutputContract,
			RoleSafetyRules,
		}
		if len(ast1.Blocks) != len(wantRoles) {
			t.Fatalf("expected %d blocks, got %d", len(wantRoles), len(ast1.Blocks))
		}

		for i, b := range ast1.Blocks {
			if b.BlockKind != wantKinds[i] {
				t.Errorf("block[%d] kind=%q, want %q", i, b.BlockKind, wantKinds[i])
			}
			if b.Role != wantRoles[i] {
				t.Errorf("block[%d] heading=%q role=%q, want %q", i, b.Heading, b.Role, wantRoles[i])
			}
			wantMovable := i != 0
			if b.Movable != wantMovable {
				t.Errorf("block[%d] movable=%v, want %v", i, b.Movable, wantMovable)
			}
			if b.TokenEstimate <= 0 {
				t.Errorf("block[%d] expected positive tokenEstimate, got %d", i, b.TokenEstimate)
			}
			if b.StartOffsetRatio < 0.0 || b.EndOffsetRatio > 1.0 {
				t.Errorf("block[%d] offset ratios out of [0,1]: [%v, %v]", i, b.StartOffsetRatio, b.EndOffsetRatio)
			}
		}
		if ast1.Blocks[0].StartLine != 1 {
			t.Errorf("frontmatter StartLine=%d, want 1", ast1.Blocks[0].StartLine)
		}
	})
}

func TestGeneratePlacementVariants_ZeroLexicalDriftInvariant(t *testing.T) {
	fixtures := []struct {
		name           string
		filePath       string
		hasFrontmatter bool
	}{
		{name: "en_multi_section_prompt.md", filePath: "prompts/en_multi_section_prompt.md", hasFrontmatter: false},
		{name: "ko_en_bilingual_skill.md", filePath: "SKILL.md", hasFrontmatter: true},
	}

	for _, fx := range fixtures {
		t.Run(fx.name, func(t *testing.T) {
			text := loadPlacementFixture(t, fx.name)
			baseLines := nonBlankLineMultiset(text)
			ast := AnalyzePromptBlocks(fx.filePath, text)

			// Verify zero lexical drift for EVERY movable block in the fixture.
			for _, blk := range ast.Blocks {
				if !blk.Movable {
					continue
				}
				variants, err := GeneratePlacementVariants(fx.filePath, text, blk.BlockID)
				if err != nil {
					t.Fatalf("GeneratePlacementVariants(%s, role=%s) failed: %v", blk.BlockID, blk.Role, err)
				}
				if len(variants) != 4 {
					t.Fatalf("expected 4 variants, got %d", len(variants))
				}

				wantPositions := []PlacementPosition{PosTop, PosMiddle, PosBottom, PosInline}
				for vi, v := range variants {
					if v.Position != wantPositions[vi] {
						t.Errorf("variant[%d] position=%q, want %q", vi, v.Position, wantPositions[vi])
					}
					if !v.ZeroLexicalDrift {
						t.Errorf("block=%s pos=%s ZeroLexicalDrift=false", blk.Role, v.Position)
					}
					if v.SubstantiveChanges != 0 {
						t.Errorf("block=%s pos=%s SubstantiveChanges=%d, want 0", blk.Role, v.Position, v.SubstantiveChanges)
					}
					if v.TokenOffsetRatio < 0.0 || v.TokenOffsetRatio > 1.0 {
						t.Errorf("block=%s pos=%s invalid TokenOffsetRatio=%v", blk.Role, v.Position, v.TokenOffsetRatio)
					}
					if v.Zone != "primacy" && v.Zone != "middle" && v.Zone != "recency" {
						t.Errorf("block=%s pos=%s unexpected zone %q", blk.Role, v.Position, v.Zone)
					}

					// Frontmatter must remain pinned at line 1 verbatim.
					if fx.hasFrontmatter {
						if !strings.HasPrefix(v.Content, ast.Frontmatter) {
							t.Errorf("block=%s pos=%s did not pin YAML frontmatter at line 1", blk.Role, v.Position)
						}
						vAST := AnalyzePromptBlocks(fx.filePath, v.Content)
						if len(vAST.Blocks) == 0 || vAST.Blocks[0].BlockKind != BlockFrontmatter || vAST.Blocks[0].StartLine != 1 {
							t.Errorf("block=%s pos=%s frontmatter missing from block[0] at line 1", blk.Role, v.Position)
						}
					}

					// Exact multiset of non-blank lines must be 100% preserved.
					gotLines := nonBlankLineMultiset(v.Content)
					if !reflect.DeepEqual(gotLines, baseLines) {
						t.Errorf("block=%s pos=%s non-blank line multiset drifted", blk.Role, v.Position)
					}

					// Verify bottom places the block last and top places constraints right after header_role.
					if blk.Role == RoleConstraints {
						vAST := AnalyzePromptBlocks(fx.filePath, v.Content)
						if v.Position == PosBottom && v.TargetIndex != len(vAST.Blocks)-1 {
							t.Errorf("constraints bottom TargetIndex=%d, want %d", v.TargetIndex, len(vAST.Blocks)-1)
						}
						if v.Position == PosTop {
							wantTopIdx := 1 // after RoleHeader
							if fx.hasFrontmatter {
								wantTopIdx = 2 // after frontmatter + RoleHeader
							}
							if v.TargetIndex != wantTopIdx {
								t.Errorf("constraints top TargetIndex=%d, want %d", v.TargetIndex, wantTopIdx)
							}
						}
						if v.Position == PosInline {
							// Must be immediately adjacent to RoleOutputContract.
							adjacent := false
							if v.TargetIndex > 0 && vAST.Blocks[v.TargetIndex-1].Role == RoleOutputContract {
								adjacent = true
							}
							if v.TargetIndex+1 < len(vAST.Blocks) && vAST.Blocks[v.TargetIndex+1].Role == RoleOutputContract {
								adjacent = true
							}
							if !adjacent {
								t.Errorf("constraints inline TargetIndex=%d is not adjacent to output_contract", v.TargetIndex)
							}
						}
					}
				}
			}
		})
	}
}

func TestComputePlacementImpactReport_SyntheticLostInTheMiddle(t *testing.T) {
	divMid := 3
	arms := []PlacementArmInput{
		{
			Position:         PosMiddle,
			ExperimentID:     "exp_mid",
			VersionID:        "ver_mid",
			TokenOffsetRatio: 0.48,
			Zone:             "middle",
			RunsCompleted:    20,
			RunsPassed:       8, // 0.40
			AvgLatencyMs:     1420.5,
			AvgTokensIn:      1024,
			FirstDivergenceStep: &divMid,
			GraderPassRates: map[string]float64{
				"g_citation": 0.35,
				"g_json":     0.45,
			},
		},
		{
			Position:         PosBottom,
			ExperimentID:     "exp_bot",
			VersionID:        "ver_bot",
			TokenOffsetRatio: 0.91,
			Zone:             "recency",
			RunsCompleted:    20,
			RunsPassed:       18, // 0.90
			AvgLatencyMs:     1390.0,
			AvgTokensIn:      1024,
			GraderPassRates: map[string]float64{
				"g_citation": 0.90,
				"g_json":     0.90,
			},
		},
		{
			Position:         PosInline,
			ExperimentID:     "exp_inl",
			VersionID:        "ver_inl",
			TokenOffsetRatio: 0.72,
			Zone:             "middle",
			RunsCompleted:    20,
			RunsPassed:       17, // 0.85
			AvgLatencyMs:     1410.0,
			AvgTokensIn:      1024,
			GraderPassRates: map[string]float64{
				"g_citation": 0.80,
				"g_json":     0.90,
			},
		},
		{
			Position:         PosTop,
			ExperimentID:     "exp_top",
			VersionID:        "ver_top",
			TokenOffsetRatio: 0.14,
			Zone:             "primacy",
			RunsCompleted:    20,
			RunsPassed:       19, // 0.95
			AvgLatencyMs:     1350.0,
			AvgTokensIn:      1024,
			GraderPassRates: map[string]float64{
				"g_citation": 0.95,
				"g_json":     0.95,
			},
		},
	}

	report := ComputePlacementImpactReport(
		"sweep_01",
		"proj_01",
		"ver_base",
		"prompts/en_multi_section_prompt.md",
		"blk_constraints",
		RoleConstraints,
		"You MUST cite the exact file path...",
		arms,
	)

	if len(report.Arms) != 4 {
		t.Fatalf("expected 4 arms, got %d", len(report.Arms))
	}
	// Arms must be canonically ordered: top, middle, bottom, inline.
	wantOrder := []PlacementPosition{PosTop, PosMiddle, PosBottom, PosInline}
	for i, a := range report.Arms {
		if a.Position != wantOrder[i] {
			t.Errorf("arm[%d] position=%q, want %q", i, a.Position, wantOrder[i])
		}
		if a.CILow < 0.0 || a.CIHigh > 1.0 || a.CILow >= a.PassRate || a.CIHigh <= a.PassRate {
			t.Errorf("arm[%s] invalid Wilson CI: low=%v pass=%v high=%v", a.Position, a.CILow, a.PassRate, a.CIHigh)
		}
	}

	if math.Abs(report.PositionSensitivityScore-0.55) > 1e-6 {
		t.Errorf("PositionSensitivityScore=%v, want 0.55", report.PositionSensitivityScore)
	}
	if math.Abs(report.LostInTheMiddleDelta-0.525) > 1e-6 {
		t.Errorf("LostInTheMiddleDelta=%v, want 0.525", report.LostInTheMiddleDelta)
	}
	if !report.PositionSensitive {
		t.Errorf("PositionSensitive=false, want true")
	}
	if report.RecommendedPosition != PosTop {
		t.Errorf("RecommendedPosition=%q, want %q", report.RecommendedPosition, PosTop)
	}

	// Verify 4 arms * 2 graders = 8 deterministically sorted heatmap cells.
	if len(report.HeatmapCells) != 8 {
		t.Fatalf("expected 8 heatmap cells, got %d", len(report.HeatmapCells))
	}
	for i := 1; i < len(report.HeatmapCells); i++ {
		prev, cur := report.HeatmapCells[i-1], report.HeatmapCells[i]
		if cur.OffsetDecile < prev.OffsetDecile ||
			(cur.OffsetDecile == prev.OffsetDecile && cur.GraderID < prev.GraderID) {
			t.Errorf("heatmap cells not deterministically sorted at idx %d: prev=%+v cur=%+v", i, prev, cur)
		}
		if cur.OffsetDecile < 0 || cur.OffsetDecile > 9 {
			t.Errorf("invalid offsetDecile=%d", cur.OffsetDecile)
		}
	}
	// Top arm at 0.14 -> decile 1; bottom arm at 0.91 -> decile 9.
	if report.HeatmapCells[0].OffsetDecile != 1 || report.HeatmapCells[0].Position != PosTop {
		t.Errorf("first heatmap cell = %+v, want PosTop at decile 1", report.HeatmapCells[0])
	}
	lastCell := report.HeatmapCells[len(report.HeatmapCells)-1]
	if lastCell.OffsetDecile != 9 || lastCell.Position != PosBottom {
		t.Errorf("last heatmap cell = %+v, want PosBottom at decile 9", lastCell)
	}
}

func TestGeneratePlacementVariants_ErrorCases(t *testing.T) {
	skillText := loadPlacementFixture(t, "ko_en_bilingual_skill.md")
	ast := AnalyzePromptBlocks("SKILL.md", skillText)

	// 1. Non-movable YAML frontmatter must be rejected.
	if _, err := GeneratePlacementVariants("SKILL.md", skillText, ast.Blocks[0].BlockID); !errors.Is(err, ErrPlacementBlockNotMovable) {
		t.Fatalf("expected ErrPlacementBlockNotMovable for frontmatter, got %v", err)
	}

	// 2. Unknown block ID must be rejected.
	if _, err := GeneratePlacementVariants("SKILL.md", skillText, "0000000000000000"); !errors.Is(err, ErrPlacementBlockNotFound) {
		t.Fatalf("expected ErrPlacementBlockNotFound, got %v", err)
	}

	// 3. Single movable block (+ frontmatter) must be rejected with ErrPlacementInsufficientBlocks.
	singleMovable := "---\nname: tiny\ndescription: tiny skill\n---\n\n## Role\nYou are a helper.\n"
	singleAST := AnalyzePromptBlocks("SKILL.md", singleMovable)
	if len(singleAST.Blocks) != 2 {
		t.Fatalf("expected 2 blocks (frontmatter + 1 section), got %d", len(singleAST.Blocks))
	}
	if _, err := GeneratePlacementVariants("SKILL.md", singleMovable, singleAST.Blocks[1].BlockID); !errors.Is(err, ErrPlacementInsufficientBlocks) {
		t.Fatalf("expected ErrPlacementInsufficientBlocks, got %v", err)
	}
}

func TestAnalyzePromptBlocks_HeadinglessParagraphsAndCodeFence(t *testing.T) {
	text := strings.Join([]string{
		"You are a concise SQL auditor.",
		"",
		"MUST NEVER emit UPDATE or DELETE statements under any circumstances.",
		"",
		"```sql",
		"-- ## Not A Markdown Heading Inside Fence",
		"SELECT id, created_at FROM events;",
		"```",
		"",
		"Return ONLY valid JSON with a summary field.",
	}, "\n") + "\n"

	ast := AnalyzePromptBlocks("plain.md", text)
	if len(ast.Blocks) != 4 {
		t.Fatalf("expected 4 blocks, got %d", len(ast.Blocks))
	}
	if ast.Blocks[0].BlockKind != BlockParagraph || ast.Blocks[0].Role != RoleHeader {
		t.Errorf("block[0] = (%s, %s), want (paragraph, header_role)", ast.Blocks[0].BlockKind, ast.Blocks[0].Role)
	}
	if ast.Blocks[1].BlockKind != BlockParagraph || ast.Blocks[1].Role != RoleConstraints {
		t.Errorf("block[1] = (%s, %s), want (paragraph, constraints)", ast.Blocks[1].BlockKind, ast.Blocks[1].Role)
	}
	if ast.Blocks[2].BlockKind != BlockCodeBlock {
		t.Errorf("block[2] kind=%q, want %q", ast.Blocks[2].BlockKind, BlockCodeBlock)
	}
	if ast.Blocks[3].BlockKind != BlockParagraph || ast.Blocks[3].Role != RoleOutputContract {
		t.Errorf("block[3] = (%s, %s), want (paragraph, output_contract)", ast.Blocks[3].BlockKind, ast.Blocks[3].Role)
	}

	variants, err := GeneratePlacementVariants("plain.md", text, ast.Blocks[1].BlockID)
	if err != nil {
		t.Fatalf("GeneratePlacementVariants on headingless prompt failed: %v", err)
	}
	for _, v := range variants {
		if !v.ZeroLexicalDrift || v.SubstantiveChanges != 0 {
			t.Errorf("pos=%s drifted: zero=%v substantive=%d", v.Position, v.ZeroLexicalDrift, v.SubstantiveChanges)
		}
	}
}

func TestComputePlacementImpactReport_TieBreakingAndThreshold(t *testing.T) {
	// Identical pass rates (0.80) across arms -> PositionSensitive=false; tie broken by lowest AvgLatencyMs.
	arms := []PlacementArmInput{
		{Position: PosTop, TokenOffsetRatio: 0.10, RunsCompleted: 10, RunsPassed: 8, AvgLatencyMs: 500},
		{Position: PosMiddle, TokenOffsetRatio: 0.50, RunsCompleted: 10, RunsPassed: 8, AvgLatencyMs: 420},
		{Position: PosBottom, TokenOffsetRatio: 0.90, RunsCompleted: 10, RunsPassed: 8, AvgLatencyMs: 420},
	}
	report := ComputePlacementImpactReport("sw", "p", "v", "f.md", "b", RoleConstraints, "excerpt", arms)
	if report.PositionSensitive {
		t.Errorf("expected PositionSensitive=false for 0.0 spread")
	}
	if report.PositionSensitivityScore != 0.0 || report.LostInTheMiddleDelta != 0.0 {
		t.Errorf("expected 0 spread and 0 litm delta, got spread=%v litm=%v", report.PositionSensitivityScore, report.LostInTheMiddleDelta)
	}
	// Bottom and Middle tie on both PassRate (0.80) and AvgLatencyMs (420); Bottom wins by tie order top > bottom > inline > middle.
	if report.RecommendedPosition != PosBottom {
		t.Errorf("RecommendedPosition=%q, want %q", report.RecommendedPosition, PosBottom)
	}
	// Fallback overall heatmap cell should be emitted when GraderPassRates is omitted.
	if len(report.HeatmapCells) != 3 {
		t.Errorf("expected 3 fallback overall heatmap cells, got %d", len(report.HeatmapCells))
	}

	// Empty arms should return safe zero-value report with non-nil slices.
	empty := ComputePlacementImpactReport("sw", "p", "v", "f.md", "b", RoleConstraints, "excerpt", nil)
	if empty.Arms == nil || empty.HeatmapCells == nil {
		t.Errorf("expected non-nil Arms and HeatmapCells slices for empty input")
	}
	if empty.RecommendedPosition != "" || empty.PositionSensitive {
		t.Errorf("unexpected values on empty report: %+v", empty)
	}
}
