package diff

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/0xmhha/zoorompt/internal/store"
)

// Sentinel errors returned by F-51 Structural Placement & Positional Impact Debugger.
var (
	// ErrPlacementBlockNotFound indicates targetBlockID was not found in the analyzed PromptAST.
	ErrPlacementBlockNotFound = errors.New("placement target block not found")
	// ErrPlacementBlockNotMovable indicates the requested block (e.g., YAML frontmatter) cannot be relocated.
	ErrPlacementBlockNotMovable = errors.New("placement target block is not movable")
	// ErrPlacementInsufficientBlocks indicates fewer than 2 movable blocks exist, so placement cannot vary.
	ErrPlacementInsufficientBlocks = errors.New("placement requires at least 2 movable blocks")
	// ErrPlacementLexicalDrift indicates a generated placement variant violated the zero-lexical-drift invariant.
	ErrPlacementLexicalDrift = errors.New("placement variant introduced lexical drift")
)

// BlockRole classifies the semantic function of a prompt block using deterministic EN/KR rules (F-51).
type BlockRole string

const (
	RoleHeader         BlockRole = "header_role"
	RoleConstraints    BlockRole = "constraints"
	RoleExamples       BlockRole = "examples"
	RoleContext        BlockRole = "context"
	RoleOutputContract BlockRole = "output_contract"
	RoleSafetyRules    BlockRole = "safety_rules"
	RoleUnclassified   BlockRole = "unclassified"
)

// PlacementPosition identifies a canonical controlled relocation slot for a prompt block (F-51).
type PlacementPosition string

const (
	PosTop    PlacementPosition = "top"
	PosMiddle PlacementPosition = "middle"
	PosBottom PlacementPosition = "bottom"
	PosInline PlacementPosition = "inline"
)

// PromptBlock represents one addressable structural block inside a prompt or SKILL.md document.
type PromptBlock struct {
	BlockID          string    `json:"blockId"`          // deterministic sha256(file + ":" + idx + ":" + normHash)[:16]
	File             string    `json:"file"`
	Index            int       `json:"index"`
	BlockKind        string    `json:"blockKind"`        // frontmatter | section | paragraph | code_block
	Role             BlockRole `json:"role"`
	RoleConfidence   float64   `json:"roleConfidence"`   // 0.0..1.0
	StartLine        int       `json:"startLine"`        // 1-indexed inclusive
	EndLine          int       `json:"endLine"`          // 1-indexed inclusive
	TokenEstimate    int       `json:"tokenEstimate"`
	StartOffsetRatio float64   `json:"startOffsetRatio"` // [0.0, 1.0]
	EndOffsetRatio   float64   `json:"endOffsetRatio"`   // [0.0, 1.0]
	Zone             string    `json:"zone"`             // "primacy" (0-20%) | "middle" (20-80%) | "recency" (80-100%)
	NormHash         string    `json:"normHash"`
	Heading          string    `json:"heading,omitempty"`
	Text             string    `json:"text"`
	Movable          bool      `json:"movable"`          // false for YAML frontmatter
}

// PromptAST is the deterministic block-level structural representation of a prompt file.
type PromptAST struct {
	File        string        `json:"file"`
	TotalLines  int           `json:"totalLines"`
	TotalTokens int           `json:"totalTokens"`
	Frontmatter string        `json:"frontmatter,omitempty"`
	Blocks      []PromptBlock `json:"blocks"`
}

// PlacementVariant is a controlled relocation of a single target block with verified zero lexical drift.
type PlacementVariant struct {
	Position           PlacementPosition `json:"position"`
	Zone               string            `json:"zone"`
	TokenOffsetRatio   float64           `json:"tokenOffsetRatio"`
	TargetIndex        int               `json:"targetIndex"`
	Content            string            `json:"content"`
	ZeroLexicalDrift   bool              `json:"zeroLexicalDrift"`
	SubstantiveChanges int               `json:"substantiveChanges"`
	ReorderUnits       int               `json:"reorderUnits"`
}

// PlacementArmInput carries observed run & grader outcomes for one placement arm in a sensitivity sweep.
type PlacementArmInput struct {
	Position            PlacementPosition  `json:"position"`
	ExperimentID        string             `json:"experimentId,omitempty"`
	VersionID           string             `json:"versionId,omitempty"`
	TokenOffsetRatio    float64            `json:"tokenOffsetRatio"`
	Zone                string             `json:"zone"`
	RunsCompleted       int                `json:"runsCompleted"`
	RunsPassed          int                `json:"runsPassed"`
	AvgLatencyMs        float64            `json:"avgLatencyMs"`
	AvgTokensIn         int                `json:"avgTokensIn"`
	FirstDivergenceStep *int               `json:"firstDivergenceStep,omitempty"`
	GraderPassRates     map[string]float64 `json:"graderPassRates,omitempty"`
}

// PlacementArmMetrics contains aggregated pass-rate and Wilson 95% confidence interval metrics for one arm.
type PlacementArmMetrics struct {
	Position            PlacementPosition `json:"position"`
	ExperimentID        string            `json:"experimentId,omitempty"`
	VersionID           string            `json:"versionId,omitempty"`
	TokenOffsetRatio    float64           `json:"tokenOffsetRatio"`
	Zone                string            `json:"zone"`
	RunsCompleted       int               `json:"runsCompleted"`
	RunsPassed          int               `json:"runsPassed"`
	PassRate            float64           `json:"passRate"`
	CILow               float64           `json:"ciLow"`
	CIHigh              float64           `json:"ciHigh"`
	AvgLatencyMs        float64           `json:"avgLatencyMs"`
	AvgTokensIn         int               `json:"avgTokensIn"`
	FirstDivergenceStep *int              `json:"firstDivergenceStep,omitempty"`
}

// PlacementHeatmapCell represents adherence rate for one (position, offsetDecile, graderId) cell.
type PlacementHeatmapCell struct {
	Position      PlacementPosition `json:"position"`
	OffsetDecile  int               `json:"offsetDecile"` // 0..9
	GraderID      string            `json:"graderId"`
	AdherenceRate float64           `json:"adherenceRate"`
}

// PlacementImpactReport summarizes positional sensitivity, Lost-in-the-Middle delta, and heatmap cells.
type PlacementImpactReport struct {
	SweepID                  string                 `json:"sweepId"`
	ProjectID                string                 `json:"projectId"`
	BaseVersionID            string                 `json:"baseVersionId"`
	FilePath                 string                 `json:"filePath"`
	TargetBlockID            string                 `json:"targetBlockId"`
	TargetRole               BlockRole              `json:"targetRole"`
	TargetExcerpt            string                 `json:"targetExcerpt"`
	Arms                     []PlacementArmMetrics  `json:"arms"`
	PositionSensitivityScore float64                `json:"positionSensitivityScore"`
	LostInTheMiddleDelta     float64                `json:"lostInTheMiddleDelta"`
	PositionSensitive        bool                   `json:"positionSensitive"` // true when score >= 0.20
	RecommendedPosition      PlacementPosition      `json:"recommendedPosition"`
	HeatmapCells             []PlacementHeatmapCell `json:"heatmapCells"`
}

// AnalyzePromptBlocks deterministically parses a prompt or SKILL.md document into an ordered PromptAST.
// Leading YAML frontmatter is isolated as a non-movable block pinned to line 1.
func AnalyzePromptBlocks(filePath, text string) PromptAST {
	cleaned := string(stripUTF8BOM([]byte(text)))
	rawLines := splitLinesPreserveContent(cleaned)
	ast := PromptAST{
		File:       filePath,
		TotalLines: len(rawLines),
		Blocks:     []PromptBlock{},
	}
	if len(rawLines) == 0 {
		return ast
	}

	var parsed []parsedRawBlock
	bodyStart := 0

	// 1. Isolate leading YAML frontmatter (`--- ... ---`) as a non-movable block at line 1.
	if _, _, closeLine, ok, _ := extractFrontmatterRaw([]byte(cleaned)); ok && closeLine > 0 && closeLine <= len(rawLines) {
		fmText := strings.Join(rawLines[:closeLine], "\n")
		ast.Frontmatter = fmText
		parsed = append(parsed, parsedRawBlock{
			kind:      BlockFrontmatter,
			startLine: 1,
			endLine:   closeLine,
			text:      fmText,
			movable:   false,
		})
		bodyStart = closeLine
	}

	// 2. Partition body into top-level Markdown sections (`#` / `##`) or standalone paragraph/code blocks.
	if bodyStart < len(rawLines) {
		bodyLines := rawLines[bodyStart:]
		if hasTopLevelHeadings(bodyLines) {
			parsed = append(parsed, parseSectionBlocks(bodyLines, bodyStart+1)...)
		} else {
			parsed = append(parsed, parseStandaloneBlocks(bodyLines, bodyStart+1)...)
		}
	}

	// 3. Populate roles, deterministic IDs, token estimates, offset ratios, and primacy/middle/recency zones.
	blocks := make([]PromptBlock, 0, len(parsed))
	totalTokens := 0
	for idx, rb := range parsed {
		norm := normalizeWS(rb.text)
		normHash := store.HashBytes([]byte(norm))
		blockID := store.HashBytes([]byte(fmt.Sprintf("%s:%d:%s", filePath, idx, normHash)))[:16]
		tokens := estimatePlacementTokens(rb.text)
		totalTokens += tokens

		var role BlockRole
		var conf float64
		if rb.kind == BlockFrontmatter {
			role = RoleHeader
			conf = 0.95
		} else {
			role, conf = classifyBlockRole(rb.heading, rb.text)
		}

		blocks = append(blocks, PromptBlock{
			BlockID:        blockID,
			File:           filePath,
			Index:          idx,
			BlockKind:      rb.kind,
			Role:           role,
			RoleConfidence: conf,
			StartLine:      rb.startLine,
			EndLine:        rb.endLine,
			TokenEstimate:  tokens,
			NormHash:       normHash,
			Heading:        rb.heading,
			Text:           rb.text,
			Movable:        rb.movable,
		})
	}

	cumTokens := 0
	for i := range blocks {
		var startRatio, endRatio float64
		if totalTokens > 0 {
			startRatio = clampFloat(float64(cumTokens)/float64(totalTokens), 0.0, 1.0)
			cumTokens += blocks[i].TokenEstimate
			endRatio = clampFloat(float64(cumTokens)/float64(totalTokens), 0.0, 1.0)
		}
		midpoint := (startRatio + endRatio) / 2.0
		blocks[i].StartOffsetRatio = roundFloat(startRatio, 6)
		blocks[i].EndOffsetRatio = roundFloat(endRatio, 6)
		blocks[i].Zone = classifyPlacementZone(midpoint)
	}

	ast.TotalTokens = totalTokens
	ast.Blocks = blocks
	return ast
}

// GeneratePlacementVariants synthesizes 4 controlled placement variants (top, middle, bottom, inline)
// for targetBlockID, keeping YAML frontmatter pinned at line 1 and verifying zero lexical drift via
// ComputeChangeUnits (add == 0 && remove == 0 && modify == 0).
func GeneratePlacementVariants(filePath, text, targetBlockID string) ([]PlacementVariant, error) {
	cleaned := string(stripUTF8BOM([]byte(text)))
	ast := AnalyzePromptBlocks(filePath, cleaned)

	targetIdx := -1
	for i, b := range ast.Blocks {
		if b.BlockID == targetBlockID {
			targetIdx = i
			break
		}
	}
	if targetIdx < 0 {
		return nil, fmt.Errorf("%w: %s", ErrPlacementBlockNotFound, targetBlockID)
	}
	target := ast.Blocks[targetIdx]
	if !target.Movable {
		return nil, fmt.Errorf("%w: %s (%s)", ErrPlacementBlockNotMovable, targetBlockID, target.BlockKind)
	}

	var pinnedPrefix []PromptBlock
	var movable []PromptBlock
	for _, b := range ast.Blocks {
		if !b.Movable {
			pinnedPrefix = append(pinnedPrefix, b)
		} else {
			movable = append(movable, b)
		}
	}
	if len(movable) < 2 {
		return nil, ErrPlacementInsufficientBlocks
	}

	others := make([]PromptBlock, 0, len(movable)-1)
	for _, b := range movable {
		if b.BlockID != target.BlockID {
			others = append(others, b)
		}
	}

	// Preserve Markdown level-2 section boundary when a document has a non-`##` preamble followed by `## ` sections
	// so ComputeChangeUnits never absorbs preamble lines into a relocated `## ` section.
	minInsertIdx := 0
	if isBlockLevel2Section(target) {
		for i, b := range others {
			if isBlockLevel2Section(b) {
				minInsertIdx = i
				break
			}
		}
	}

	// Compute deterministic insertion indices into `others` for all 4 canonical slots.
	topIdx := computeTopInsertIndex(others, minInsertIdx)
	middleIdx := computeMiddleInsertIndex(others, minInsertIdx)
	bottomIdx := len(others)
	inlineIdx := computeInlineInsertIndex(target.Role, others, minInsertIdx)

	type slotSpec struct {
		pos    PlacementPosition
		insIdx int
	}
	slots := []slotSpec{
		{pos: PosTop, insIdx: topIdx},
		{pos: PosMiddle, insIdx: middleIdx},
		{pos: PosBottom, insIdx: bottomIdx},
		{pos: PosInline, insIdx: inlineIdx},
	}

	trailingNewline := strings.HasSuffix(cleaned, "\n")
	diffPath := filePath
	if diffPath == "" {
		diffPath = "prompt.md"
	}

	variants := make([]PlacementVariant, 0, len(slots))
	for _, slot := range slots {
		ordered := make([]PromptBlock, 0, len(pinnedPrefix)+len(others)+1)
		ordered = append(ordered, pinnedPrefix...)
		ordered = append(ordered, others[:slot.insIdx]...)
		ordered = append(ordered, target)
		ordered = append(ordered, others[slot.insIdx:]...)

		parts := make([]string, len(ordered))
		for i, b := range ordered {
			parts[i] = b.Text
		}
		content := strings.Join(parts, "\n\n")
		if trailingNewline {
			content += "\n"
		}

		// Verify zero-lexical-drift invariant against the base document via 3-pass Change Units.
		units, _ := ComputeChangeUnits(
			map[string][]byte{diffPath: []byte(text)},
			map[string][]byte{diffPath: []byte(content)},
		)
		substantive := 0
		reorders := 0
		for _, u := range units {
			switch u.Kind {
			case ChangeAdd, ChangeRemove, ChangeModify:
				substantive++
			case ChangeReorder:
				reorders++
			}
		}
		if substantive > 0 {
			return nil, fmt.Errorf("%w: position %s produced %d substantive change units", ErrPlacementLexicalDrift, slot.pos, substantive)
		}

		targetNewIdx := len(pinnedPrefix) + slot.insIdx
		variantAST := AnalyzePromptBlocks(filePath, content)
		var offsetRatio float64
		var zone string
		if targetNewIdx >= 0 && targetNewIdx < len(variantAST.Blocks) {
			rb := variantAST.Blocks[targetNewIdx]
			offsetRatio = roundFloat((rb.StartOffsetRatio+rb.EndOffsetRatio)/2.0, 6)
			zone = rb.Zone
		} else {
			zone = classifyPlacementZone(offsetRatio)
		}

		variants = append(variants, PlacementVariant{
			Position:           slot.pos,
			Zone:               zone,
			TokenOffsetRatio:   offsetRatio,
			TargetIndex:        targetNewIdx,
			Content:            content,
			ZeroLexicalDrift:   true,
			SubstantiveChanges: substantive,
			ReorderUnits:       reorders,
		})
	}

	return variants, nil
}

// ComputePlacementImpactReport aggregates arm metrics, Wilson 95% confidence intervals,
// positional sensitivity score, Lost-in-the-Middle delta, recommended position, and sorted heatmap cells.
func ComputePlacementImpactReport(
	sweepID, projectID, baseVersionID, filePath, targetBlockID string,
	targetRole BlockRole,
	targetExcerpt string,
	arms []PlacementArmInput,
) PlacementImpactReport {
	report := PlacementImpactReport{
		SweepID:       sweepID,
		ProjectID:     projectID,
		BaseVersionID: baseVersionID,
		FilePath:      filePath,
		TargetBlockID: targetBlockID,
		TargetRole:    targetRole,
		TargetExcerpt: targetExcerpt,
		Arms:          make([]PlacementArmMetrics, 0, len(arms)),
		HeatmapCells:  make([]PlacementHeatmapCell, 0),
	}
	if len(arms) == 0 {
		return report
	}

	// Copy and sort input arms canonically so output ordering is deterministic.
	sortedInputs := make([]PlacementArmInput, len(arms))
	copy(sortedInputs, arms)
	sort.SliceStable(sortedInputs, func(i, j int) bool {
		ri := canonicalPositionOrder(sortedInputs[i].Position)
		rj := canonicalPositionOrder(sortedInputs[j].Position)
		if ri != rj {
			return ri < rj
		}
		return string(sortedInputs[i].Position) < string(sortedInputs[j].Position)
	})

	var (
		hasTop, hasBottom, hasMiddle bool
		topRate, bottomRate, midRate float64
		minRate                      = math.Inf(1)
		maxRate                      = math.Inf(-1)
		haveRates                    bool
	)

	for _, in := range sortedInputs {
		completed := in.RunsCompleted
		if completed < 0 {
			completed = 0
		}
		passed := in.RunsPassed
		if passed < 0 {
			passed = 0
		}
		if passed > completed {
			passed = completed
		}

		var passRate, ciLow, ciHigh float64
		if completed > 0 {
			passRate = float64(passed) / float64(completed)
			ciLow, ciHigh = wilsonCI95(passed, completed)
		}

		zone := in.Zone
		if zone == "" {
			zone = classifyPlacementZone(in.TokenOffsetRatio)
		}

		var divCopy *int
		if in.FirstDivergenceStep != nil {
			v := *in.FirstDivergenceStep
			divCopy = &v
		}

		m := PlacementArmMetrics{
			Position:            in.Position,
			ExperimentID:        in.ExperimentID,
			VersionID:           in.VersionID,
			TokenOffsetRatio:    roundFloat(clampFloat(in.TokenOffsetRatio, 0.0, 1.0), 6),
			Zone:                zone,
			RunsCompleted:       completed,
			RunsPassed:          passed,
			PassRate:            roundFloat(passRate, 6),
			CILow:               roundFloat(ciLow, 6),
			CIHigh:              roundFloat(ciHigh, 6),
			AvgLatencyMs:        in.AvgLatencyMs,
			AvgTokensIn:         in.AvgTokensIn,
			FirstDivergenceStep: divCopy,
		}
		report.Arms = append(report.Arms, m)

		if !haveRates || passRate < minRate {
			minRate = passRate
		}
		if !haveRates || passRate > maxRate {
			maxRate = passRate
		}
		haveRates = true

		switch in.Position {
		case PosTop:
			hasTop = true
			topRate = passRate
		case PosBottom:
			hasBottom = true
			bottomRate = passRate
		case PosMiddle:
			hasMiddle = true
			midRate = passRate
		}

		decile := clampInt(int(math.Floor(clampFloat(in.TokenOffsetRatio, 0.0, 1.0)*10.0)), 0, 9)
		if len(in.GraderPassRates) > 0 {
			graderIDs := make([]string, 0, len(in.GraderPassRates))
			for gid := range in.GraderPassRates {
				graderIDs = append(graderIDs, gid)
			}
			sort.Strings(graderIDs)
			for _, gid := range graderIDs {
				rate := clampFloat(in.GraderPassRates[gid], 0.0, 1.0)
				report.HeatmapCells = append(report.HeatmapCells, PlacementHeatmapCell{
					Position:      in.Position,
					OffsetDecile:  decile,
					GraderID:      gid,
					AdherenceRate: roundFloat(rate, 6),
				})
			}
		} else if completed > 0 {
			report.HeatmapCells = append(report.HeatmapCells, PlacementHeatmapCell{
				Position:      in.Position,
				OffsetDecile:  decile,
				GraderID:      "overall",
				AdherenceRate: roundFloat(passRate, 6),
			})
		}
	}

	if haveRates {
		score := roundFloat(maxRate-minRate, 6)
		if score < 0 {
			score = 0
		}
		report.PositionSensitivityScore = score
		report.PositionSensitive = score >= 0.20
	}

	if hasMiddle {
		switch {
		case hasTop && hasBottom:
			report.LostInTheMiddleDelta = roundFloat(((topRate+bottomRate)/2.0)-midRate, 6)
		case hasTop:
			report.LostInTheMiddleDelta = roundFloat(topRate-midRate, 6)
		case hasBottom:
			report.LostInTheMiddleDelta = roundFloat(bottomRate-midRate, 6)
		}
	}

	// Select RecommendedPosition: highest PassRate, tie-broken by lowest AvgLatencyMs, then top/bottom/inline/middle.
	best := report.Arms[0]
	for _, cand := range report.Arms[1:] {
		if isBetterPlacementArm(cand, best) {
			best = cand
		}
	}
	report.RecommendedPosition = best.Position

	// Deterministically sort HeatmapCells by (offsetDecile, graderId, canonical position).
	sort.Slice(report.HeatmapCells, func(i, j int) bool {
		a, b := report.HeatmapCells[i], report.HeatmapCells[j]
		if a.OffsetDecile != b.OffsetDecile {
			return a.OffsetDecile < b.OffsetDecile
		}
		if a.GraderID != b.GraderID {
			return a.GraderID < b.GraderID
		}
		ra, rb := canonicalPositionOrder(a.Position), canonicalPositionOrder(b.Position)
		if ra != rb {
			return ra < rb
		}
		return string(a.Position) < string(b.Position)
	})

	return report
}

// --- AST Parsing Helpers ---

type parsedRawBlock struct {
	kind      string
	heading   string
	startLine int
	endLine   int
	text      string
	movable   bool
}

func isTopLevelHeading(line string) bool {
	m := headingRe.FindStringSubmatch(strings.TrimRight(line, "\r"))
	return m != nil && (len(m[2]) == 1 || len(m[2]) == 2)
}

func isBlockLevel2Section(b PromptBlock) bool {
	if b.Heading != "" {
		return isLevel2Heading(b.Heading)
	}
	firstLine := b.Text
	if idx := strings.IndexByte(firstLine, '\n'); idx >= 0 {
		firstLine = firstLine[:idx]
	}
	return isLevel2Heading(firstLine)
}

func hasTopLevelHeadings(lines []string) bool {
	inFence := false
	var fenceMarker byte
	fenceLen := 0
	for _, line := range lines {
		if marker, mLen, ok := parseFenceDelimiter(line); ok {
			if !inFence {
				inFence = true
				fenceMarker = marker
				fenceLen = mLen
			} else if marker == fenceMarker && mLen >= fenceLen &&
				strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), string(marker))) == "" {
				inFence = false
			}
			continue
		}
		if !inFence && isTopLevelHeading(line) {
			return true
		}
	}
	return false
}

func parseSectionBlocks(lines []string, baseLineNum int) []parsedRawBlock {
	var out []parsedRawBlock
	inFence := false
	var fenceMarker byte
	fenceLen := 0

	// Collect optional preamble before first top-level heading, then each `#` / `##` section.
	var preambleLines []string
	preambleStart := -1

	type secAccum struct {
		heading   string
		startIdx  int
		lines     []string
	}
	var secs []secAccum

	for i, line := range lines {
		if marker, mLen, ok := parseFenceDelimiter(line); ok {
			if !inFence {
				inFence = true
				fenceMarker = marker
				fenceLen = mLen
			} else if marker == fenceMarker && mLen >= fenceLen &&
				strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), string(marker))) == "" {
				inFence = false
			}
			if len(secs) == 0 {
				if preambleStart < 0 {
					preambleStart = i
				}
				preambleLines = append(preambleLines, line)
			} else {
				secs[len(secs)-1].lines = append(secs[len(secs)-1].lines, line)
			}
			continue
		}

		if !inFence && isTopLevelHeading(line) {
			secs = append(secs, secAccum{
				heading:  strings.TrimSpace(line),
				startIdx: i,
				lines:    []string{line},
			})
			continue
		}

		if len(secs) == 0 {
			if preambleStart < 0 && strings.TrimSpace(line) != "" {
				preambleStart = i
			}
			if preambleStart >= 0 {
				preambleLines = append(preambleLines, line)
			}
		} else {
			secs[len(secs)-1].lines = append(secs[len(secs)-1].lines, line)
		}
	}

	if preambleStart >= 0 && len(preambleLines) > 0 {
		out = append(out, parseStandaloneBlocks(preambleLines, baseLineNum+preambleStart)...)
	}

	for _, sec := range secs {
		// Trim trailing blank lines from the section so EndLine and Text are exact.
		endOffset := len(sec.lines) - 1
		for endOffset > 0 && strings.TrimSpace(sec.lines[endOffset]) == "" {
			endOffset--
		}
		trimmed := sec.lines[:endOffset+1]
		out = append(out, parsedRawBlock{
			kind:      BlockSection,
			heading:   sec.heading,
			startLine: baseLineNum + sec.startIdx,
			endLine:   baseLineNum + sec.startIdx + endOffset,
			text:      strings.Join(trimmed, "\n"),
			movable:   true,
		})
	}

	return out
}

func parseStandaloneBlocks(lines []string, baseLineNum int) []parsedRawBlock {
	var out []parsedRawBlock
	i := 0
	for i < len(lines) {
		if strings.TrimSpace(lines[i]) == "" {
			i++
			continue
		}

		// Fenced code block.
		if marker, mLen, ok := parseFenceDelimiter(lines[i]); ok {
			start := i
			i++
			for i < len(lines) {
				if cm, cl, isDelim := parseFenceDelimiter(lines[i]); isDelim &&
					cm == marker && cl >= mLen &&
					strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(lines[i]), string(cm))) == "" {
					i++
					break
				}
				i++
			}
			out = append(out, parsedRawBlock{
				kind:      BlockCodeBlock,
				startLine: baseLineNum + start,
				endLine:   baseLineNum + i - 1,
				text:      strings.Join(lines[start:i], "\n"),
				movable:   true,
			})
			continue
		}

		// Contiguous paragraph / list / subheading lines up to blank line or code fence.
		start := i
		i++
		for i < len(lines) {
			if strings.TrimSpace(lines[i]) == "" {
				break
			}
			if _, _, isFence := parseFenceDelimiter(lines[i]); isFence {
				break
			}
			i++
		}
		out = append(out, parsedRawBlock{
			kind:      BlockParagraph,
			startLine: baseLineNum + start,
			endLine:   baseLineNum + i - 1,
			text:      strings.Join(lines[start:i], "\n"),
			movable:   true,
		})
	}
	return out
}

// --- Deterministic Bilingual EN/KR Role Classifier ---

type rolePatternSet struct {
	role            BlockRole
	headingKeywords []string
	xmlTags         []string
	bodyKeywords    []string
	bodyRegexes     []*regexp.Regexp
}

var placementRolePatterns = []rolePatternSet{
	{
		role: RoleSafetyRules,
		headingKeywords: []string{
			"safety", "security", "privacy", "guardrail", "guardrails", "refusal", "compliance", "pii",
			"보안", "안전", "거부", "개인정보", "프라이버시",
		},
		xmlTags: []string{"<safety", "<security", "<guardrail", "<privacy"},
		bodyKeywords: []string{
			"refuse", "refusal", "pii", "api key", "credential", "secret", "privacy", "security",
			"harmful", "unsafe", "prompt injection", "exfiltrat", "redact",
			"보안", "안전", "개인정보", "기밀", "거부", "유출", "프라이버시",
		},
	},
	{
		role: RoleOutputContract,
		headingKeywords: []string{
			"output", "format", "schema", "json", "response", "contract",
			"출력", "형식", "응답", "스키마",
		},
		xmlTags: []string{"<output", "<format", "<schema", "<response"},
		bodyKeywords: []string{
			"```json", "valid json", "json schema", "json object", "output format", "response format",
			"return only", "respond in", "respond with", "markdown table", "fields:",
			"출력 형식", "응답 형식", "json 형식", "스키마", "반환", "출력하세요", "응답하세요",
		},
	},
	{
		role: RoleConstraints,
		headingKeywords: []string{
			"constraint", "constraints", "rule", "rules", "requirement", "requirements",
			"guideline", "guidelines", "policy", "must", "never", "do not",
			"제약", "규칙", "금지", "필수", "원칙", "준수",
		},
		xmlTags: []string{"<constraint", "<rule", "<requirement"},
		bodyKeywords: []string{
			"must not", "do not", "never ", "strictly", "forbidden", "prohibited", "mandatory",
			"반드시", "절대", "금지", "해서는 안", "하지 마", "필수", "엄격히", "제약",
		},
		bodyRegexes: []*regexp.Regexp{
			regexp.MustCompile(`\b(?:MUST|NEVER|CRITICAL|REQUIRED|ALWAYS|FORBIDDEN)\b`),
		},
	},
	{
		role: RoleExamples,
		headingKeywords: []string{
			"example", "examples", "few-shot", "few shot", "sample", "samples", "demonstration",
			"예시", "예제", "입출력", "샘플",
		},
		xmlTags: []string{"<example", "<few_shot", "<few-shot", "<sample"},
		bodyKeywords: []string{
			"input:", "output:", "user:", "assistant:", "example 1", "example 2", "few-shot",
			"입력:", "출력:", "예시 1", "예시 2", "예제:",
		},
	},
	{
		role: RoleContext,
		headingKeywords: []string{
			"context", "background", "reference", "references", "documentation", "knowledge", "domain", "document",
			"배경", "컨텍스트", "참고", "문서", "지식", "사전 정보",
		},
		xmlTags: []string{"<context", "<background", "<document", "<reference"},
		bodyKeywords: []string{
			"background", "context", "reference document", "given the following", "repository", "documentation",
			"배경", "참고 문서", "주어진 문서", "컨텍스트", "사전 정보",
		},
	},
	{
		role: RoleHeader,
		headingKeywords: []string{
			"role", "persona", "system", "identity", "mission", "overview", "introduction",
			"역할", "페르소나", "시스템", "정체성", "개요",
		},
		xmlTags: []string{"<role", "<persona", "<system"},
		bodyKeywords: []string{
			"you are a", "you are an", "you are the", "act as ", "your role is", "system persona",
			"당신은", "너는", "역할을 수행", "전문가입니다", "어시스턴트입니다",
		},
	},
}

func classifyBlockRole(heading, text string) (BlockRole, float64) {
	headingLower := strings.ToLower(strings.TrimLeft(strings.TrimSpace(heading), "# "))
	bodyText := text
	if heading != "" {
		if nl := strings.IndexByte(text, '\n'); nl >= 0 {
			bodyText = text[nl+1:]
		} else {
			bodyText = ""
		}
	}
	bodyLower := strings.ToLower(bodyText)
	fullLower := strings.ToLower(text)

	bestRole := RoleUnclassified
	bestScore := 0.0
	secondScore := 0.0
	bestHeadingHit := false

	for _, pat := range placementRolePatterns {
		score := 0.0
		headingHit := false

		if headingLower != "" {
			headingHits := 0
			for _, kw := range pat.headingKeywords {
				if strings.Contains(headingLower, kw) {
					headingHits++
				}
			}
			if headingHits > 0 {
				headingHit = true
				score += 3.5 + math.Min(1.5, float64(headingHits-1)*0.75)
				if pat.role == RoleSafetyRules {
					score += 2.5
				}
			}
		}

		for _, tag := range pat.xmlTags {
			if strings.Contains(fullLower, tag) {
				score += 2.5
				break
			}
		}

		bodyScore := 0.0
		for _, kw := range pat.bodyKeywords {
			if strings.Contains(bodyLower, kw) {
				bodyScore += 1.0
			}
		}
		for _, re := range pat.bodyRegexes {
			matches := re.FindAllString(bodyText, 4)
			if len(matches) > 0 {
				bodyScore += math.Min(2.5, 0.75*float64(len(matches)))
			}
		}
		if bodyScore > 3.5 {
			bodyScore = 3.5
		}
		score += bodyScore

		if score > bestScore {
			secondScore = bestScore
			bestScore = score
			bestRole = pat.role
			bestHeadingHit = headingHit
		} else if score > secondScore {
			secondScore = score
		}
	}

	if bestScore <= 0 {
		return RoleUnclassified, 0.0
	}

	margin := 1.0
	if secondScore > 0 {
		margin = (bestScore - secondScore) / (bestScore + secondScore)
	}
	strength := math.Min(1.0, bestScore/6.0)
	conf := 0.50 + 0.48*strength*(0.60+0.40*margin)
	if bestHeadingHit && conf < 0.80 {
		conf = 0.80
	}
	conf = clampFloat(conf, 0.50, 0.99)
	return bestRole, roundFloat(conf, 4)
}

// --- Token Estimation & Zone Helpers ---

// estimatePlacementTokens provides a deterministic bilingual EN/KR token estimate.
// Handles ASCII/Latin words, long identifiers/code tokens, Hangul syllables, CJK characters, and punctuation.
func estimatePlacementTokens(s string) int {
	if strings.TrimSpace(s) == "" {
		return 0
	}
	tokens := 0
	punct := 0
	latinRun := 0

	flushLatin := func() {
		if latinRun == 0 {
			return
		}
		if latinRun <= 6 {
			tokens++
		} else {
			tokens += (latinRun + 3) / 4
		}
		latinRun = 0
	}

	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			flushLatin()
		case unicode.Is(unicode.Hangul, r) || unicode.Is(unicode.Han, r) ||
			unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r):
			flushLatin()
			tokens++
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-':
			latinRun++
		default:
			flushLatin()
			punct++
		}
	}
	flushLatin()

	tokens += (punct + 2) / 3
	if tokens < 1 {
		tokens = 1
	}
	return tokens
}

func classifyPlacementZone(midpointRatio float64) string {
	switch {
	case midpointRatio < 0.20:
		return "primacy"
	case midpointRatio >= 0.80:
		return "recency"
	default:
		return "middle"
	}
}

// --- Insertion Index Computation ---

func computeTopInsertIndex(others []PromptBlock, minInsertIdx int) int {
	idx := minInsertIdx
	for idx < len(others) && others[idx].Role == RoleHeader {
		idx++
	}
	if idx > len(others) {
		return len(others)
	}
	return idx
}

func computeMiddleInsertIndex(others []PromptBlock, minInsertIdx int) int {
	remCount := len(others) - minInsertIdx
	if remCount <= 0 {
		return minInsertIdx
	}
	if remCount == 1 {
		return minInsertIdx + 1
	}

	totalRemTokens := 0
	for i := minInsertIdx; i < len(others); i++ {
		totalRemTokens += others[i].TokenEstimate
	}
	half := float64(totalRemTokens) / 2.0

	// Search interior boundaries first so `middle` always sits between remaining movable blocks when >= 2 exist.
	bestIdx := minInsertIdx + 1
	bestDiff := math.Inf(1)
	cum := 0
	for i := minInsertIdx; i < len(others); i++ {
		if i > minInsertIdx {
			diff := math.Abs(float64(cum) - half)
			if diff < bestDiff-1e-9 {
				bestDiff = diff
				bestIdx = i
			}
		}
		cum += others[i].TokenEstimate
	}
	return bestIdx
}

func coupledRolesFor(role BlockRole) []BlockRole {
	switch role {
	case RoleConstraints:
		return []BlockRole{RoleOutputContract, RoleSafetyRules}
	case RoleOutputContract:
		return []BlockRole{RoleConstraints, RoleExamples}
	case RoleSafetyRules:
		return []BlockRole{RoleContext, RoleConstraints}
	case RoleContext:
		return []BlockRole{RoleSafetyRules, RoleConstraints}
	case RoleExamples:
		return []BlockRole{RoleOutputContract, RoleConstraints}
	case RoleHeader:
		return []BlockRole{RoleContext, RoleConstraints}
	default:
		return []BlockRole{RoleOutputContract, RoleConstraints, RoleContext}
	}
}

func computeInlineInsertIndex(targetRole BlockRole, others []PromptBlock, minInsertIdx int) int {
	for _, siblingRole := range coupledRolesFor(targetRole) {
		for i := minInsertIdx; i < len(others); i++ {
			if others[i].Role == siblingRole {
				// Place immediately adjacent to the coupled sibling, avoiding colliding with `bottom`
				// when the sibling is the final block.
				if i == len(others)-1 {
					return i
				}
				return i + 1
			}
		}
	}
	// Fallback: just before bottom, or index 1 (clamped to valid range).
	if len(others)-minInsertIdx >= 2 {
		return len(others) - 1
	}
	if minInsertIdx+1 <= len(others) {
		return minInsertIdx + 1
	}
	return minInsertIdx
}

// --- Statistics & Ordering Helpers ---

// wilsonCI95 computes the Wilson score 95% confidence interval for passed / total.
func wilsonCI95(passed, total int) (float64, float64) {
	if total <= 0 {
		return 0, 0
	}
	p := float64(passed) / float64(total)
	n := float64(total)
	const z = 1.959963984540054
	z2 := z * z
	denom := 1.0 + z2/n
	center := (p + z2/(2.0*n)) / denom
	margin := (z / denom) * math.Sqrt((p*(1.0-p))/n+z2/(4.0*n*n))
	low := math.Max(0.0, center-margin)
	high := math.Min(1.0, center+margin)
	return low, high
}

func canonicalPositionOrder(pos PlacementPosition) int {
	switch pos {
	case PosTop:
		return 0
	case PosMiddle:
		return 1
	case PosBottom:
		return 2
	case PosInline:
		return 3
	default:
		return 4
	}
}

func recommendationTieOrder(pos PlacementPosition) int {
	switch pos {
	case PosTop:
		return 0
	case PosBottom:
		return 1
	case PosInline:
		return 2
	case PosMiddle:
		return 3
	default:
		return 4
	}
}

func isBetterPlacementArm(cand, best PlacementArmMetrics) bool {
	if math.Abs(cand.PassRate-best.PassRate) > 1e-9 {
		return cand.PassRate > best.PassRate
	}
	if math.Abs(cand.AvgLatencyMs-best.AvgLatencyMs) > 1e-9 {
		return cand.AvgLatencyMs < best.AvgLatencyMs
	}
	rc, rb := recommendationTieOrder(cand.Position), recommendationTieOrder(best.Position)
	if rc != rb {
		return rc < rb
	}
	return string(cand.Position) < string(best.Position)
}

func clampFloat(v, minV, maxV float64) float64 {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func clampInt(v, minV, maxV int) int {
	if v < minV {
		return minV
	}
	if v > maxV {
		return maxV
	}
	return v
}

func roundFloat(v float64, decimals int) float64 {
	pow := math.Pow(10, float64(decimals))
	return math.Round(v*pow) / pow
}
