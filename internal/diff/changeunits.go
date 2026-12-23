package diff

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/0xmhha/zoorompt/internal/store"
	"gopkg.in/yaml.v3"
)

const blockMatchMinDice = 0.30

var (
	listBulletRe  = regexp.MustCompile(`^(\s*(?:[-*+]|\d+[.)])\s+)(.*)$`)
	headingRe     = regexp.MustCompile(`^(\s*)(#{1,6})(?:\s+(.*)|\s*)$`)
	urlProtectRe  = regexp.MustCompile(`https?://[^\s)\]>]+`)
	codeProtectRe = regexp.MustCompile("`[^`\n]+`")
	verProtectRe  = regexp.MustCompile(`\bv?\d+\.\d+(?:\.\d+)*\b`)
	abbrevRe      = regexp.MustCompile(`\b(?:e\.g\.|i\.e\.|etc\.|vs\.|Dr\.|Mr\.|Mrs\.|Ms\.|Prof\.|Inc\.|Ltd\.|St\.)`)
)

// ComputeChangeUnits computes deterministic 3-pass bilingual EN/KR Change Units (F-02)
// and normalized sentence records for F-24 cross-experiment search across two file maps.
func ComputeChangeUnits(aFiles, bFiles map[string][]byte) ([]ChangeUnitResult, []store.Sentence) {
	units, sentences, _ := computeChangeUnitsWithBlobs(aFiles, bFiles)
	return units, sentences
}

// ComputeAndSaveChange loads two prompt versions from st, computes their 3-pass Change Units,
// stores sentence text blobs in CAS, and persists (change, change_unit, sentence) idempotently
// via st.SaveChangeWithUnits (F-02, F-24, D-18).
func ComputeAndSaveChange(ctx context.Context, st *store.Store, aVersionID, bVersionID string) (store.Change, []ChangeUnitResult, error) {
	if st == nil {
		return store.Change{}, nil, errors.New("store is nil")
	}
	aVer, err := st.GetPromptVersion(ctx, aVersionID)
	if err != nil {
		return store.Change{}, nil, fmt.Errorf("get version A %s: %w", aVersionID, err)
	}
	bVer, err := st.GetPromptVersion(ctx, bVersionID)
	if err != nil {
		return store.Change{}, nil, fmt.Errorf("get version B %s: %w", bVersionID, err)
	}

	aFiles, _, err := ReadVersionFiles(st, aVer.ManifestBlob)
	if err != nil {
		return store.Change{}, nil, fmt.Errorf("read version A files: %w", err)
	}
	bFiles, _, err := ReadVersionFiles(st, bVer.ManifestBlob)
	if err != nil {
		return store.Change{}, nil, fmt.Errorf("read version B files: %w", err)
	}

	units, sentences, blobData := computeChangeUnitsWithBlobs(aFiles, bFiles)

	// Persist every indexed sentence text blob into CAS before saving DB rows.
	for _, sent := range sentences {
		if data, ok := blobData[sent.TextBlob]; ok {
			if _, _, err := st.Blobs().Put(data); err != nil {
				return store.Change{}, nil, fmt.Errorf("put sentence blob %s: %w", sent.TextBlob, err)
			}
		}
	}

	// Reuse existing change row if already computed for this exact (aVersionID, bVersionID) pair.
	var ch store.Change
	if existing, _, err := st.GetChange(ctx, aVersionID, bVersionID); err == nil {
		ch = existing
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.Change{}, nil, err
	} else {
		ch = store.Change{
			ID:        store.HashBytes([]byte(aVersionID + bVersionID)),
			AVersion:  aVersionID,
			BVersion:  bVersionID,
			CreatedAt: store.NowRFC3339(),
		}
	}

	dbUnits := make([]store.ChangeUnit, 0, len(units))
	for _, u := range units {
		dbUnits = append(dbUnits, store.ChangeUnit{
			ChangeID:  ch.ID,
			Seq:       u.Seq,
			Kind:      u.Kind,
			Scope:     u.Scope,
			File:      u.File,
			ARange:    u.ARange,
			BRange:    u.BRange,
			ATextHash: u.ATextHash,
			BTextHash: u.BTextHash,
		})
	}

	if err := st.SaveChangeWithUnits(ctx, ch, dbUnits, sentences); err != nil {
		return store.Change{}, nil, fmt.Errorf("save change with units: %w", err)
	}
	return ch, units, nil
}

func computeChangeUnitsWithBlobs(aFiles, bFiles map[string][]byte) ([]ChangeUnitResult, []store.Sentence, map[string][]byte) {
	pathSet := make(map[string]bool, len(aFiles)+len(bFiles))
	for p := range aFiles {
		pathSet[p] = true
	}
	for p := range bFiles {
		pathSet[p] = true
	}
	allPaths := make([]string, 0, len(pathSet))
	for p := range pathSet {
		allPaths = append(allPaths, p)
	}
	sort.Strings(allPaths)

	units := make([]ChangeUnitResult, 0)
	sentMap := make(map[string]store.Sentence)
	sentOrder := make([]string, 0)
	blobData := make(map[string][]byte)

	registerText := func(text string, rawHash bool) string {
		if text == "" {
			return ""
		}
		var textHash string
		if rawHash {
			textHash = store.HashBytes([]byte(text))
		} else {
			textHash = store.HashBytes([]byte(normalizeWS(text)))
		}
		textBlob := store.HashBytes([]byte(text))
		if _, exists := sentMap[textHash]; !exists {
			sentMap[textHash] = store.Sentence{
				TextHash: textHash,
				TextBlob: textBlob,
				Lang:     detectLang(text),
			}
			sentOrder = append(sentOrder, textHash)
		}
		if _, ok := blobData[textBlob]; !ok {
			blobData[textBlob] = []byte(text)
		}
		return textHash
	}

	emit := func(u ChangeUnitResult) {
		rawHash := u.Kind == ChangeFormat
		if u.AText != "" {
			u.ATextHash = registerText(u.AText, rawHash)
		}
		if u.BText != "" {
			u.BTextHash = registerText(u.BText, rawHash)
		}
		if u.Lang == "" {
			u.Lang = detectPairLang(u.AText, u.BText)
		}
		u.Seq = len(units) + 1
		units = append(units, u)
	}

	for _, filePath := range allPaths {
		aBytes, hasA := aFiles[filePath]
		bBytes, hasB := bFiles[filePath]
		if hasA && hasB && bytes.Equal(aBytes, bBytes) {
			continue
		}

		startCount := len(units)
		switch {
		case !hasA && hasB:
			docB := parseDocument(bBytes)
			emitAddedDocument(filePath, docB, emit)
		case hasA && !hasB:
			docA := parseDocument(aBytes)
			emitRemovedDocument(filePath, docA, emit)
		default:
			docA := parseDocument(aBytes)
			docB := parseDocument(bBytes)
			diffDocuments(filePath, docA, docB, emit)
			// If raw bytes differ (e.g., blank-line or trailing-newline-only difference)
			// and structural passes emitted zero units, emit a file-level format unit.
			if len(units) == startCount {
				aStr := string(aBytes)
				bStr := string(bBytes)
				emit(ChangeUnitResult{
					File:      filePath,
					Kind:      ChangeFormat,
					Scope:     ScopeStructure,
					BlockKind: BlockOther,
					Lang:      detectPairLang(aStr, bStr),
					ARange:    formatWholeFileRange(aStr),
					BRange:    formatWholeFileRange(bStr),
					AText:     aStr,
					BText:     bStr,
				})
			}
		}
	}

	sentences := make([]store.Sentence, 0, len(sentOrder))
	for _, h := range sentOrder {
		sentences = append(sentences, sentMap[h])
	}
	return units, sentences, blobData
}

// --- Document & Block Model ---

type docLine struct {
	Num  int    // 1-based line number in file
	Text string // line text without trailing '\n' (preserves '\r' if CRLF)
}

type fmEntry struct {
	Key       string
	RawText   string
	ValText   string
	StartLine int
	StartCol  int
	EndLine   int
	EndCol    int
}

func (e fmEntry) Range() string {
	return formatRange(e.StartLine, e.StartCol, e.EndLine, e.EndCol)
}

type mdBlock struct {
	Kind        string
	RawText     string // exact raw text (used for format comparisons and atomic blocks)
	Content     string // semantic text (e.g. list bullet stripped for list_item, trimmed for paragraph)
	NormContent string // whitespace-collapsed Content
	NormHash    string // SHA-256 of NormContent
	StartLine   int
	StartCol    int // 1-based col of RawText start
	ContentCol  int // 1-based col of Content start on StartLine
	EndLine     int
	EndCol      int // 1-based inclusive end col of RawText on EndLine
	Atomic      bool
}

func (b mdBlock) RawRange() string {
	return formatRange(b.StartLine, b.StartCol, b.EndLine, b.EndCol)
}

func (b mdBlock) ContentRange() string {
	endCol := b.ContentCol + runeLen(b.Content) - 1
	if b.EndLine > b.StartLine {
		endCol = b.EndCol
	}
	return formatRange(b.StartLine, b.ContentCol, b.EndLine, maxInt(b.ContentCol, endCol))
}

type mdSection struct {
	HeadingRaw   string
	HeadingNorm  string
	HeadingLine  int
	StartLine    int
	EndLine      int
	EndCol       int
	Blocks       []mdBlock
	BodyNormHash string
}

func (s mdSection) Range() string {
	return formatRange(s.StartLine, 1, s.EndLine, maxInt(1, s.EndCol))
}

func (s mdSection) HeadingRange() string {
	return formatRange(s.HeadingLine, 1, s.HeadingLine, maxInt(1, runeLen(s.HeadingRaw)))
}

type parsedDoc struct {
	HasFrontmatter bool
	Frontmatter    []fmEntry
	Preamble       []mdBlock
	Sections       []mdSection
}

func parseDocument(raw []byte) parsedDoc {
	text := string(stripUTF8BOM(raw))
	rawLines := splitLinesPreserveContent(text)
	lines := make([]docLine, len(rawLines))
	for i, l := range rawLines {
		lines[i] = docLine{Num: i + 1, Text: l}
	}

	var doc parsedDoc
	bodyStart := 0

	// 1. Optional YAML frontmatter at line 1.
	if fmBody, _, closeLine, ok, _ := extractFrontmatterRaw(stripUTF8BOM(raw)); ok {
		doc.HasFrontmatter = true
		doc.Frontmatter = parseFrontmatterEntries(fmBody, lines[1:closeLine-1])
		bodyStart = closeLine // 0-based index right after closing '---'
	}

	if bodyStart >= len(lines) {
		return doc
	}

	// 2. Partition body into preamble + level-2 (`## `) sections (ignoring fenced code blocks).
	bodyLines := lines[bodyStart:]
	var preambleLines []docLine
	type rawSection struct {
		heading docLine
		lines   []docLine
	}
	var rawSecs []rawSection
	inFence := false
	var fenceMarker byte
	fenceLen := 0

	for _, dl := range bodyLines {
		if marker, mLen, ok := parseFenceDelimiter(dl.Text); ok {
			if !inFence {
				inFence = true
				fenceMarker = marker
				fenceLen = mLen
			} else if marker == fenceMarker && mLen >= fenceLen && strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(dl.Text), string(marker))) == "" {
				inFence = false
			}
			if len(rawSecs) == 0 {
				preambleLines = append(preambleLines, dl)
			} else {
				rawSecs[len(rawSecs)-1].lines = append(rawSecs[len(rawSecs)-1].lines, dl)
			}
			continue
		}

		if !inFence && isLevel2Heading(dl.Text) {
			rawSecs = append(rawSecs, rawSection{heading: dl})
			continue
		}

		if len(rawSecs) == 0 {
			preambleLines = append(preambleLines, dl)
		} else {
			rawSecs[len(rawSecs)-1].lines = append(rawSecs[len(rawSecs)-1].lines, dl)
		}
	}

	doc.Preamble = parseBlocks(preambleLines)
	doc.Sections = make([]mdSection, 0, len(rawSecs))
	for _, rs := range rawSecs {
		blocks := parseBlocks(rs.lines)
		endLine := rs.heading.Num
		endCol := runeLen(rs.heading.Text)
		for _, dl := range rs.lines {
			if strings.TrimSpace(dl.Text) != "" {
				endLine = dl.Num
				endCol = runeLen(dl.Text)
			}
		}
		var bodyNormParts []string
		for _, b := range blocks {
			bodyNormParts = append(bodyNormParts, b.Kind+":"+b.NormContent)
		}
		doc.Sections = append(doc.Sections, mdSection{
			HeadingRaw:   rs.heading.Text,
			HeadingNorm:  normalizeWS(rs.heading.Text),
			HeadingLine:  rs.heading.Num,
			StartLine:    rs.heading.Num,
			EndLine:      endLine,
			EndCol:       endCol,
			Blocks:       blocks,
			BodyNormHash: store.HashBytes([]byte(strings.Join(bodyNormParts, "\n"))),
		})
	}
	return doc
}

func parseFrontmatterEntries(fmBody string, fmLines []docLine) []fmEntry {
	var yDoc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.ReplaceAll(fmBody, "\r", "")), &yDoc); err == nil &&
		yDoc.Kind == yaml.DocumentNode &&
		len(yDoc.Content) > 0 &&
		yDoc.Content[0].Kind == yaml.MappingNode {
		mapping := yDoc.Content[0]
		pairCount := len(mapping.Content) / 2
		entries := make([]fmEntry, 0, pairCount)
		for i := 0; i < pairCount; i++ {
			kNode := mapping.Content[2*i]
			vNode := mapping.Content[2*i+1]
			startIdx := kNode.Line - 1 // 0-based inside fmLines
			if startIdx < 0 {
				startIdx = 0
			}
			endIdx := maxYAMLNodeLine(vNode) - 1
			if endIdx < startIdx {
				endIdx = startIdx
			}
			if i+1 < pairCount {
				nextStart := mapping.Content[2*(i+1)].Line - 1
				if endIdx >= nextStart {
					endIdx = nextStart - 1
				}
			}
			if endIdx >= len(fmLines) {
				endIdx = len(fmLines) - 1
			}
			if startIdx >= len(fmLines) {
				continue
			}

			rawParts := make([]string, 0, endIdx-startIdx+1)
			for idx := startIdx; idx <= endIdx; idx++ {
				rawParts = append(rawParts, fmLines[idx].Text)
			}
			rawText := strings.Join(rawParts, "\n")
			valText := strings.TrimSpace(vNode.Value)
			if valText == "" {
				// Non-scalar YAML value (sequence/mapping): strip leading "key:".
				if colon := strings.Index(rawText, ":"); colon >= 0 {
					valText = strings.TrimSpace(rawText[colon+1:])
				}
			}
			entries = append(entries, fmEntry{
				Key:       kNode.Value,
				RawText:   rawText,
				ValText:   valText,
				StartLine: fmLines[startIdx].Num,
				StartCol:  1,
				EndLine:   fmLines[endIdx].Num,
				EndCol:    maxInt(1, runeLen(fmLines[endIdx].Text)),
			})
		}
		return entries
	}

	// Fallback if YAML frontmatter is malformed: treat each non-empty line as a raw key entry.
	var entries []fmEntry
	for idx, dl := range fmLines {
		if strings.TrimSpace(dl.Text) == "" {
			continue
		}
		key := fmt.Sprintf("__line_%d", idx+1)
		val := dl.Text
		if colon := strings.Index(dl.Text, ":"); colon > 0 {
			key = strings.TrimSpace(dl.Text[:colon])
			val = strings.TrimSpace(dl.Text[colon+1:])
		}
		entries = append(entries, fmEntry{
			Key:       key,
			RawText:   dl.Text,
			ValText:   val,
			StartLine: dl.Num,
			StartCol:  1,
			EndLine:   dl.Num,
			EndCol:    maxInt(1, runeLen(dl.Text)),
		})
	}
	return entries
}

func maxYAMLNodeLine(n *yaml.Node) int {
	if n == nil {
		return 0
	}
	m := n.Line
	for _, child := range n.Content {
		if cl := maxYAMLNodeLine(child); cl > m {
			m = cl
		}
	}
	return m
}

func isLevel2Heading(line string) bool {
	m := headingRe.FindStringSubmatch(strings.TrimRight(line, "\r"))
	return m != nil && len(m[2]) == 2
}

func isAnyHeading(line string) bool {
	return headingRe.MatchString(strings.TrimRight(line, "\r"))
}

func isTableRow(line string) bool {
	trimmed := strings.TrimSpace(line)
	return strings.HasPrefix(trimmed, "|") && strings.Count(trimmed, "|") >= 2
}

func parseBlocks(lines []docLine) []mdBlock {
	var blocks []mdBlock
	i := 0
	for i < len(lines) {
		dl := lines[i]
		if strings.TrimSpace(dl.Text) == "" {
			i++
			continue
		}

		// 1. Fenced code block (atomic — never split on dots).
		if marker, mLen, ok := parseFenceDelimiter(dl.Text); ok {
			start := i
			i++
			for i < len(lines) {
				if cm, cl, isDelim := parseFenceDelimiter(lines[i].Text); isDelim &&
					cm == marker && cl >= mLen &&
					strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(lines[i].Text), string(cm))) == "" {
					i++
					break
				}
				i++
			}
			raw := joinDocLines(lines[start:i])
			norm := normalizeWS(raw)
			blocks = append(blocks, mdBlock{
				Kind:        BlockCodeBlock,
				RawText:     raw,
				Content:     raw,
				NormContent: norm,
				NormHash:    store.HashBytes([]byte(norm)),
				StartLine:   lines[start].Num,
				StartCol:    1,
				ContentCol:  1,
				EndLine:     lines[i-1].Num,
				EndCol:      maxInt(1, runeLen(lines[i-1].Text)),
				Atomic:      true,
			})
			continue
		}

		// 2. Heading.
		if isAnyHeading(dl.Text) {
			content := strings.TrimSpace(dl.Text)
			norm := normalizeWS(content)
			lead := leadingSpacesRunes(dl.Text)
			blocks = append(blocks, mdBlock{
				Kind:        BlockHeading,
				RawText:     dl.Text,
				Content:     content,
				NormContent: norm,
				NormHash:    store.HashBytes([]byte(norm)),
				StartLine:   dl.Num,
				StartCol:    1,
				ContentCol:  lead + 1,
				EndLine:     dl.Num,
				EndCol:      maxInt(1, runeLen(dl.Text)),
			})
			i++
			continue
		}

		// 3. List item (with optional indented continuation lines).
		if m := listBulletRe.FindStringSubmatch(strings.TrimRight(dl.Text, "\r")); m != nil {
			start := i
			prefix := m[1]
			firstContent := strings.TrimSpace(m[2])
			contentParts := []string{firstContent}
			i++
			for i < len(lines) {
				next := lines[i].Text
				if strings.TrimSpace(next) == "" {
					break
				}
				if _, _, isFence := parseFenceDelimiter(next); isFence {
					break
				}
				if isAnyHeading(next) || isTableRow(next) || listBulletRe.MatchString(strings.TrimRight(next, "\r")) {
					break
				}
				// Indented continuation line belongs to this list item.
				if strings.HasPrefix(next, "  ") || strings.HasPrefix(next, "\t") {
					contentParts = append(contentParts, strings.TrimSpace(next))
					i++
					continue
				}
				break
			}
			raw := joinDocLines(lines[start:i])
			content := strings.TrimSpace(strings.Join(contentParts, " "))
			norm := normalizeWS(content)
			blocks = append(blocks, mdBlock{
				Kind:        BlockListItem,
				RawText:     raw,
				Content:     content,
				NormContent: norm,
				NormHash:    store.HashBytes([]byte(norm)),
				StartLine:   lines[start].Num,
				StartCol:    1,
				ContentCol:  runeLen(prefix) + 1,
				EndLine:     lines[i-1].Num,
				EndCol:      maxInt(1, runeLen(lines[i-1].Text)),
			})
			continue
		}

		// 4. Table row (atomic).
		if isTableRow(dl.Text) {
			content := strings.TrimSpace(dl.Text)
			norm := normalizeWS(content)
			blocks = append(blocks, mdBlock{
				Kind:        BlockTableRow,
				RawText:     dl.Text,
				Content:     content,
				NormContent: norm,
				NormHash:    store.HashBytes([]byte(norm)),
				StartLine:   dl.Num,
				StartCol:    1,
				ContentCol:  leadingSpacesRunes(dl.Text) + 1,
				EndLine:     dl.Num,
				EndCol:      maxInt(1, runeLen(dl.Text)),
				Atomic:      true,
			})
			i++
			continue
		}

		// 5. Paragraph (consecutive plain text lines).
		start := i
		i++
		for i < len(lines) {
			next := lines[i].Text
			if strings.TrimSpace(next) == "" {
				break
			}
			if _, _, isFence := parseFenceDelimiter(next); isFence {
				break
			}
			if isAnyHeading(next) || isTableRow(next) || listBulletRe.MatchString(strings.TrimRight(next, "\r")) {
				break
			}
			i++
		}
		raw := joinDocLines(lines[start:i])
		contentParts := make([]string, 0, i-start)
		for idx := start; idx < i; idx++ {
			contentParts = append(contentParts, strings.TrimSpace(lines[idx].Text))
		}
		content := strings.Join(contentParts, "\n")
		norm := normalizeWS(raw)
		blocks = append(blocks, mdBlock{
			Kind:        BlockParagraph,
			RawText:     raw,
			Content:     content,
			NormContent: norm,
			NormHash:    store.HashBytes([]byte(norm)),
			StartLine:   lines[start].Num,
			StartCol:    1,
			ContentCol:  leadingSpacesRunes(lines[start].Text) + 1,
			EndLine:     lines[i-1].Num,
			EndCol:      maxInt(1, runeLen(lines[i-1].Text)),
		})
	}
	return blocks
}

// --- Document Diffing (Passes 1, 2, 3) ---

func emitAddedDocument(filePath string, doc parsedDoc, emit func(ChangeUnitResult)) {
	for _, fm := range doc.Frontmatter {
		scope := ScopeSentence
		if len(tokenizeWords(fm.ValText)) <= 3 {
			scope = ScopeWord
		}
		emit(ChangeUnitResult{
			File:      filePath,
			Kind:      ChangeAdd,
			Scope:     scope,
			BlockKind: BlockFrontmatter,
			Lang:      detectLang(fm.RawText),
			BRange:    fm.Range(),
			BText:     fm.RawText,
		})
	}
	for _, b := range doc.Preamble {
		emitAddedBlock(filePath, b, emit)
	}
	for _, sec := range doc.Sections {
		emit(ChangeUnitResult{
			File:      filePath,
			Kind:      ChangeAdd,
			Scope:     ScopeStructure,
			BlockKind: BlockHeading,
			Lang:      detectLang(sec.HeadingRaw),
			BRange:    sec.HeadingRange(),
			BText:     sec.HeadingRaw,
		})
		for _, b := range sec.Blocks {
			emitAddedBlock(filePath, b, emit)
		}
	}
}

func emitRemovedDocument(filePath string, doc parsedDoc, emit func(ChangeUnitResult)) {
	for _, fm := range doc.Frontmatter {
		scope := ScopeSentence
		if len(tokenizeWords(fm.ValText)) <= 3 {
			scope = ScopeWord
		}
		emit(ChangeUnitResult{
			File:      filePath,
			Kind:      ChangeRemove,
			Scope:     scope,
			BlockKind: BlockFrontmatter,
			Lang:      detectLang(fm.RawText),
			ARange:    fm.Range(),
			AText:     fm.RawText,
		})
	}
	for _, b := range doc.Preamble {
		emitRemovedBlock(filePath, b, emit)
	}
	for _, sec := range doc.Sections {
		emit(ChangeUnitResult{
			File:      filePath,
			Kind:      ChangeRemove,
			Scope:     ScopeStructure,
			BlockKind: BlockHeading,
			Lang:      detectLang(sec.HeadingRaw),
			ARange:    sec.HeadingRange(),
			AText:     sec.HeadingRaw,
		})
		for _, b := range sec.Blocks {
			emitRemovedBlock(filePath, b, emit)
		}
	}
}

func diffDocuments(filePath string, docA, docB parsedDoc, emit func(ChangeUnitResult)) {
	// Pass 1A: Frontmatter key-level diff.
	if docA.HasFrontmatter || docB.HasFrontmatter {
		diffFrontmatter(filePath, docA.Frontmatter, docB.Frontmatter, emit)
	}
	// Pass 1B: Preamble blocks before first `## ` heading.
	diffBlocks(filePath, docA.Preamble, docB.Preamble, emit)
	// Pass 1C: Level-2 Markdown sections with reorder detection + inner block diffs.
	diffSections(filePath, docA.Sections, docB.Sections, emit)
}

func diffFrontmatter(filePath string, aEntries, bEntries []fmEntry, emit func(ChangeUnitResult)) {
	aByKey := make(map[string]int, len(aEntries))
	for i, e := range aEntries {
		aByKey[e.Key] = i
	}
	matchedA := make([]bool, len(aEntries))
	bMatchA := make([]int, len(bEntries))
	for j, e := range bEntries {
		if idx, ok := aByKey[e.Key]; ok && !matchedA[idx] {
			matchedA[idx] = true
			bMatchA[j] = idx
		} else {
			bMatchA[j] = -1
		}
	}

	nextUnmatchedA := 0
	flushRemovedBefore := func(limit int) {
		for nextUnmatchedA < limit {
			if !matchedA[nextUnmatchedA] {
				e := aEntries[nextUnmatchedA]
				scope := ScopeSentence
				if len(tokenizeWords(e.ValText)) <= 3 {
					scope = ScopeWord
				}
				emit(ChangeUnitResult{
					File:      filePath,
					Kind:      ChangeRemove,
					Scope:     scope,
					BlockKind: BlockFrontmatter,
					Lang:      detectLang(e.RawText),
					ARange:    e.Range(),
					AText:     e.RawText,
				})
			}
			nextUnmatchedA++
		}
	}

	for j, bEnt := range bEntries {
		aIdx := bMatchA[j]
		if aIdx < 0 {
			scope := ScopeSentence
			if len(tokenizeWords(bEnt.ValText)) <= 3 {
				scope = ScopeWord
			}
			emit(ChangeUnitResult{
				File:      filePath,
				Kind:      ChangeAdd,
				Scope:     scope,
				BlockKind: BlockFrontmatter,
				Lang:      detectLang(bEnt.RawText),
				BRange:    bEnt.Range(),
				BText:     bEnt.RawText,
			})
			continue
		}
		flushRemovedBefore(aIdx)
		aEnt := aEntries[aIdx]
		if aEnt.RawText == bEnt.RawText {
			continue
		}
		if normalizeWS(aEnt.RawText) == normalizeWS(bEnt.RawText) {
			emit(ChangeUnitResult{
				File:      filePath,
				Kind:      ChangeFormat,
				Scope:     ScopeStructure,
				BlockKind: BlockFrontmatter,
				Lang:      detectPairLang(aEnt.RawText, bEnt.RawText),
				ARange:    aEnt.Range(),
				BRange:    bEnt.Range(),
				AText:     aEnt.RawText,
				BText:     bEnt.RawText,
			})
			continue
		}
		cw := wordEditDistance(aEnt.RawText, bEnt.RawText)
		scope := ScopeSentence
		if cw <= 3 {
			scope = ScopeWord
		}
		emit(ChangeUnitResult{
			File:         filePath,
			Kind:         ChangeModify,
			Scope:        scope,
			BlockKind:    BlockFrontmatter,
			Lang:         detectPairLang(aEnt.RawText, bEnt.RawText),
			ChangedWords: cw,
			ARange:       aEnt.Range(),
			BRange:       bEnt.Range(),
			AText:        aEnt.RawText,
			BText:        bEnt.RawText,
		})
	}
	flushRemovedBefore(len(aEntries))
}

func diffSections(filePath string, aSecs, bSecs []mdSection, emit func(ChangeUnitResult)) {
	if len(aSecs) == 0 && len(bSecs) == 0 {
		return
	}

	bMatchA := make([]int, len(bSecs))
	for j := range bMatchA {
		bMatchA[j] = -1
	}
	matchedA := make([]bool, len(aSecs))

	// Phase 1: Match by exact normalized heading (preferring identical body hash on duplicate headings).
	for j, bSec := range bSecs {
		bestA := -1
		for i, aSec := range aSecs {
			if matchedA[i] || aSec.HeadingNorm != bSec.HeadingNorm {
				continue
			}
			if aSec.BodyNormHash == bSec.BodyNormHash {
				bestA = i
				break
			}
			if bestA < 0 {
				bestA = i
			}
		}
		if bestA >= 0 {
			matchedA[bestA] = true
			bMatchA[j] = bestA
		}
	}

	// Phase 2: Match still-unmatched non-empty sections by identical body hash (renamed headings).
	for j, bSec := range bSecs {
		if bMatchA[j] >= 0 || len(bSec.Blocks) == 0 {
			continue
		}
		for i, aSec := range aSecs {
			if matchedA[i] || len(aSec.Blocks) == 0 {
				continue
			}
			if aSec.BodyNormHash == bSec.BodyNormHash {
				matchedA[i] = true
				bMatchA[j] = i
				break
			}
		}
	}

	// Detect minimal reordered sections via tie-broken LIS over matched A indices in B order.
	type secMatch struct {
		bIdx          int
		aIdx          int
		bodyUnchanged bool
	}
	var matches []secMatch
	for j, aIdx := range bMatchA {
		if aIdx >= 0 {
			matches = append(matches, secMatch{
				bIdx:          j,
				aIdx:          aIdx,
				bodyUnchanged: aSecs[aIdx].BodyNormHash == bSecs[j].BodyNormHash,
			})
		}
	}
	reorderedB := make(map[int]bool)
	if len(matches) > 1 {
		aSeq := make([]int, len(matches))
		keepPriority := make([]int, len(matches))
		for k, m := range matches {
			aSeq[k] = m.aIdx
			// Prefer keeping body-changed sections as LIS anchors so cleanly relocated
			// identical sections (e.g., "## Output Format") are reported as reordered.
			if !m.bodyUnchanged {
				keepPriority[k] = 1
			}
		}
		inLIS := longestIncreasingSubseqMask(aSeq, keepPriority)
		for k, m := range matches {
			if !inLIS[k] {
				reorderedB[m.bIdx] = true
			}
		}
	}

	emittedRemovedA := make([]bool, len(aSecs))
	flushRemovedUpTo := func(aLimit int) {
		for i := 0; i < aLimit; i++ {
			if matchedA[i] || emittedRemovedA[i] {
				continue
			}
			emittedRemovedA[i] = true
			sec := aSecs[i]
			emit(ChangeUnitResult{
				File:      filePath,
				Kind:      ChangeRemove,
				Scope:     ScopeStructure,
				BlockKind: BlockHeading,
				Lang:      detectLang(sec.HeadingRaw),
				ARange:    sec.HeadingRange(),
				AText:     sec.HeadingRaw,
			})
			for _, b := range sec.Blocks {
				emitRemovedBlock(filePath, b, emit)
			}
		}
	}

	for j, bSec := range bSecs {
		aIdx := bMatchA[j]
		if aIdx < 0 {
			emit(ChangeUnitResult{
				File:      filePath,
				Kind:      ChangeAdd,
				Scope:     ScopeStructure,
				BlockKind: BlockHeading,
				Lang:      detectLang(bSec.HeadingRaw),
				BRange:    bSec.HeadingRange(),
				BText:     bSec.HeadingRaw,
			})
			for _, b := range bSec.Blocks {
				emitAddedBlock(filePath, b, emit)
			}
			continue
		}

		if !reorderedB[j] {
			flushRemovedUpTo(aIdx)
		}

		aSec := aSecs[aIdx]
		if reorderedB[j] {
			emit(ChangeUnitResult{
				File:      filePath,
				Kind:      ChangeReorder,
				Scope:     ScopeStructure,
				BlockKind: BlockSection,
				Lang:      detectPairLang(aSec.HeadingRaw, bSec.HeadingRaw),
				ARange:    aSec.Range(),
				BRange:    bSec.Range(),
				AText:     aSec.HeadingRaw,
				BText:     bSec.HeadingRaw,
			})
		}

		if aSec.HeadingRaw != bSec.HeadingRaw {
			if aSec.HeadingNorm == bSec.HeadingNorm {
				emit(ChangeUnitResult{
					File:      filePath,
					Kind:      ChangeFormat,
					Scope:     ScopeStructure,
					BlockKind: BlockHeading,
					Lang:      detectPairLang(aSec.HeadingRaw, bSec.HeadingRaw),
					ARange:    aSec.HeadingRange(),
					BRange:    bSec.HeadingRange(),
					AText:     aSec.HeadingRaw,
					BText:     bSec.HeadingRaw,
				})
			} else {
				cw := wordEditDistance(aSec.HeadingRaw, bSec.HeadingRaw)
				scope := ScopeSentence
				if cw <= 3 {
					scope = ScopeWord
				}
				emit(ChangeUnitResult{
					File:         filePath,
					Kind:         ChangeModify,
					Scope:        scope,
					BlockKind:    BlockHeading,
					Lang:         detectPairLang(aSec.HeadingRaw, bSec.HeadingRaw),
					ChangedWords: cw,
					ARange:       aSec.HeadingRange(),
					BRange:       bSec.HeadingRange(),
					AText:        aSec.HeadingRaw,
					BText:        bSec.HeadingRaw,
				})
			}
		}

		diffBlocks(filePath, aSec.Blocks, bSec.Blocks, emit)
	}
	flushRemovedUpTo(len(aSecs))
}

func diffBlocks(filePath string, aBlocks, bBlocks []mdBlock, emit func(ChangeUnitResult)) {
	if len(aBlocks) == 0 && len(bBlocks) == 0 {
		return
	}

	// Step 1: Align blocks by LCS on exact (Kind, NormHash).
	aKeys := make([]string, len(aBlocks))
	for i, b := range aBlocks {
		aKeys[i] = b.Kind + ":" + b.NormHash
	}
	bKeys := make([]string, len(bBlocks))
	for j, b := range bBlocks {
		bKeys[j] = b.Kind + ":" + b.NormHash
	}
	anchors := lcsIndexPairs(aKeys, bKeys)

	// Detect cross-gap exact-hash block reorders (blocks moved past an anchor).
	inAnchorA := make([]bool, len(aBlocks))
	inAnchorB := make([]bool, len(bBlocks))
	for _, p := range anchors {
		inAnchorA[p[0]] = true
		inAnchorB[p[1]] = true
	}
	reorderedA := make([]bool, len(aBlocks))
	reorderedB := make(map[int]int) // bIdx -> aIdx
	for j := range bBlocks {
		if inAnchorB[j] {
			continue
		}
		for i := range aBlocks {
			if inAnchorA[i] || reorderedA[i] {
				continue
			}
			if aKeys[i] == bKeys[j] {
				reorderedA[i] = true
				reorderedB[j] = i
				break
			}
		}
	}

	// Process gaps between LCS anchors in order.
	prevA, prevB := 0, 0
	processGap := func(endA, endB int) {
		var gapA []int
		for i := prevA; i < endA; i++ {
			if !reorderedA[i] {
				gapA = append(gapA, i)
			}
		}
		var gapB []int
		for j := prevB; j < endB; j++ {
			if _, isReord := reorderedB[j]; !isReord {
				gapB = append(gapB, j)
			}
		}
		diffBlockGap(filePath, aBlocks, bBlocks, gapA, gapB, prevB, endB, reorderedB, emit)
	}

	for _, anc := range anchors {
		processGap(anc[0], anc[1])
		aBlk := aBlocks[anc[0]]
		bBlk := bBlocks[anc[1]]
		if aBlk.RawText != bBlk.RawText {
			emit(ChangeUnitResult{
				File:      filePath,
				Kind:      ChangeFormat,
				Scope:     ScopeStructure,
				BlockKind: bBlk.Kind,
				Lang:      detectPairLang(aBlk.RawText, bBlk.RawText),
				ARange:    aBlk.RawRange(),
				BRange:    bBlk.RawRange(),
				AText:     aBlk.RawText,
				BText:     bBlk.RawText,
			})
		}
		prevA = anc[0] + 1
		prevB = anc[1] + 1
	}
	processGap(len(aBlocks), len(bBlocks))
}

func diffBlockGap(
	filePath string,
	aBlocks, bBlocks []mdBlock,
	gapA, gapB []int,
	bStart, bEnd int,
	reorderedB map[int]int,
	emit func(ChangeUnitResult),
) {
	reordCursor := bStart
	flushReorderedBefore := func(bLimit int) {
		for reordCursor < bLimit {
			if aIdx, ok := reorderedB[reordCursor]; ok {
				aBlk := aBlocks[aIdx]
				bBlk := bBlocks[reordCursor]
				emit(ChangeUnitResult{
					File:      filePath,
					Kind:      ChangeReorder,
					Scope:     ScopeStructure,
					BlockKind: bBlk.Kind,
					Lang:      detectPairLang(aBlk.Content, bBlk.Content),
					ARange:    aBlk.RawRange(),
					BRange:    bBlk.RawRange(),
					AText:     aBlk.Content,
					BText:     bBlk.Content,
				})
			}
			reordCursor++
		}
	}

	if len(gapA) == 0 {
		for _, j := range gapB {
			flushReorderedBefore(j)
			emitAddedBlock(filePath, bBlocks[j], emit)
		}
		flushReorderedBefore(bEnd)
		return
	}
	if len(gapB) == 0 {
		for _, i := range gapA {
			emitRemovedBlock(filePath, aBlocks[i], emit)
		}
		flushReorderedBefore(bEnd)
		return
	}

	// Optimal monotonic pairing of same-kind blocks whose token Dice similarity >= blockMatchMinDice.
	pairs := bestMonotonicPairs(len(gapA), len(gapB), func(ia, ib int) float64 {
		a := aBlocks[gapA[ia]]
		b := bBlocks[gapB[ib]]
		if a.Kind != b.Kind {
			return 0
		}
		sim := wordDiceSimilarity(a.Content, b.Content)
		if sim < blockMatchMinDice {
			return 0
		}
		return sim
	})

	prevIA, prevIB := 0, 0
	for _, p := range pairs {
		for ia := prevIA; ia < p[0]; ia++ {
			emitRemovedBlock(filePath, aBlocks[gapA[ia]], emit)
		}
		for ib := prevIB; ib < p[1]; ib++ {
			flushReorderedBefore(gapB[ib])
			emitAddedBlock(filePath, bBlocks[gapB[ib]], emit)
		}
		flushReorderedBefore(gapB[p[1]])
		diffPairedBlock(filePath, aBlocks[gapA[p[0]]], bBlocks[gapB[p[1]]], emit)
		prevIA = p[0] + 1
		prevIB = p[1] + 1
	}
	for ia := prevIA; ia < len(gapA); ia++ {
		emitRemovedBlock(filePath, aBlocks[gapA[ia]], emit)
	}
	for ib := prevIB; ib < len(gapB); ib++ {
		flushReorderedBefore(gapB[ib])
		emitAddedBlock(filePath, bBlocks[gapB[ib]], emit)
	}
	flushReorderedBefore(bEnd)
}

func emitRemovedBlock(filePath string, b mdBlock, emit func(ChangeUnitResult)) {
	if b.Atomic {
		emit(ChangeUnitResult{
			File:      filePath,
			Kind:      ChangeRemove,
			Scope:     ScopeStructure,
			BlockKind: b.Kind,
			Lang:      detectLang(b.RawText),
			ARange:    b.RawRange(),
			AText:     b.RawText,
		})
		return
	}
	sents := splitSentencesInBlock(b)
	for _, s := range sents {
		emit(ChangeUnitResult{
			File:      filePath,
			Kind:      ChangeRemove,
			Scope:     ScopeSentence,
			BlockKind: b.Kind,
			Lang:      detectLang(s.Text),
			ARange:    s.Range,
			AText:     s.Text,
		})
	}
}

func emitAddedBlock(filePath string, b mdBlock, emit func(ChangeUnitResult)) {
	if b.Atomic {
		emit(ChangeUnitResult{
			File:      filePath,
			Kind:      ChangeAdd,
			Scope:     ScopeStructure,
			BlockKind: b.Kind,
			Lang:      detectLang(b.RawText),
			BRange:    b.RawRange(),
			BText:     b.RawText,
		})
		return
	}
	sents := splitSentencesInBlock(b)
	for _, s := range sents {
		emit(ChangeUnitResult{
			File:      filePath,
			Kind:      ChangeAdd,
			Scope:     ScopeSentence,
			BlockKind: b.Kind,
			Lang:      detectLang(s.Text),
			BRange:    s.Range,
			BText:     s.Text,
		})
	}
}

func diffPairedBlock(filePath string, a, b mdBlock, emit func(ChangeUnitResult)) {
	if a.Atomic || b.Atomic {
		if a.RawText == b.RawText {
			return
		}
		if a.NormContent == b.NormContent {
			emit(ChangeUnitResult{
				File:      filePath,
				Kind:      ChangeFormat,
				Scope:     ScopeStructure,
				BlockKind: b.Kind,
				Lang:      detectPairLang(a.RawText, b.RawText),
				ARange:    a.RawRange(),
				BRange:    b.RawRange(),
				AText:     a.RawText,
				BText:     b.RawText,
			})
			return
		}
		emit(ChangeUnitResult{
			File:      filePath,
			Kind:      ChangeModify,
			Scope:     ScopeStructure,
			BlockKind: b.Kind,
			Lang:      detectPairLang(a.RawText, b.RawText),
			ARange:    a.RawRange(),
			BRange:    b.RawRange(),
			AText:     a.RawText,
			BText:     b.RawText,
		})
		return
	}

	// Pass 2: Bilingual EN/KR sentence split & alignment.
	sentsA := splitSentencesInBlock(a)
	sentsB := splitSentencesInBlock(b)

	aNorm := make([]string, len(sentsA))
	for i, s := range sentsA {
		aNorm[i] = normalizeWS(s.Text)
	}
	bNorm := make([]string, len(sentsB))
	for j, s := range sentsB {
		bNorm[j] = normalizeWS(s.Text)
	}
	anchors := lcsIndexPairs(aNorm, bNorm)

	prevA, prevB := 0, 0
	processSentenceGap := func(endA, endB int) {
		gA := sentsA[prevA:endA]
		gB := sentsB[prevB:endB]
		pairs := bestMonotonicPairs(len(gA), len(gB), func(ia, ib int) float64 {
			sim := wordDiceSimilarity(gA[ia].Text, gB[ib].Text)
			if sim < blockMatchMinDice {
				return 0
			}
			return sim
		})

		pIA, pIB := 0, 0
		for _, p := range pairs {
			for ia := pIA; ia < p[0]; ia++ {
				emit(ChangeUnitResult{
					File:      filePath,
					Kind:      ChangeRemove,
					Scope:     ScopeSentence,
					BlockKind: a.Kind,
					Lang:      detectLang(gA[ia].Text),
					ARange:    gA[ia].Range,
					AText:     gA[ia].Text,
				})
			}
			for ib := pIB; ib < p[1]; ib++ {
				emit(ChangeUnitResult{
					File:      filePath,
					Kind:      ChangeAdd,
					Scope:     ScopeSentence,
					BlockKind: b.Kind,
					Lang:      detectLang(gB[ib].Text),
					BRange:    gB[ib].Range,
					BText:     gB[ib].Text,
				})
			}
			// Pass 3: Word diff on aligned changed sentence pair.
			emitSentenceModify(filePath, b.Kind, gA[p[0]], gB[p[1]], emit)
			pIA = p[0] + 1
			pIB = p[1] + 1
		}
		for ia := pIA; ia < len(gA); ia++ {
			emit(ChangeUnitResult{
				File:      filePath,
				Kind:      ChangeRemove,
				Scope:     ScopeSentence,
				BlockKind: a.Kind,
				Lang:      detectLang(gA[ia].Text),
				ARange:    gA[ia].Range,
				AText:     gA[ia].Text,
			})
		}
		for ib := pIB; ib < len(gB); ib++ {
			emit(ChangeUnitResult{
				File:      filePath,
				Kind:      ChangeAdd,
				Scope:     ScopeSentence,
				BlockKind: b.Kind,
				Lang:      detectLang(gB[ib].Text),
				BRange:    gB[ib].Range,
				BText:     gB[ib].Text,
			})
		}
	}

	for _, anc := range anchors {
		processSentenceGap(anc[0], anc[1])
		sA := sentsA[anc[0]]
		sB := sentsB[anc[1]]
		if sA.Text != sB.Text {
			emit(ChangeUnitResult{
				File:      filePath,
				Kind:      ChangeFormat,
				Scope:     ScopeStructure,
				BlockKind: b.Kind,
				Lang:      detectPairLang(sA.Text, sB.Text),
				ARange:    sA.Range,
				BRange:    sB.Range,
				AText:     sA.Text,
				BText:     sB.Text,
			})
		}
		prevA = anc[0] + 1
		prevB = anc[1] + 1
	}
	processSentenceGap(len(sentsA), len(sentsB))
}

func emitSentenceModify(filePath, blockKind string, sA, sB sentenceSpan, emit func(ChangeUnitResult)) {
	if sA.Text == sB.Text {
		return
	}
	cw := wordEditDistance(sA.Text, sB.Text)
	if cw == 0 {
		emit(ChangeUnitResult{
			File:      filePath,
			Kind:      ChangeFormat,
			Scope:     ScopeStructure,
			BlockKind: blockKind,
			Lang:      detectPairLang(sA.Text, sB.Text),
			ARange:    sA.Range,
			BRange:    sB.Range,
			AText:     sA.Text,
			BText:     sB.Text,
		})
		return
	}
	scope := ScopeSentence
	if cw <= 3 {
		scope = ScopeWord
	}
	emit(ChangeUnitResult{
		File:         filePath,
		Kind:         ChangeModify,
		Scope:        scope,
		BlockKind:    blockKind,
		Lang:         detectPairLang(sA.Text, sB.Text),
		ChangedWords: cw,
		ARange:       sA.Range,
		BRange:       sB.Range,
		AText:        sA.Text,
		BText:        sB.Text,
	})
}

// --- Pass 2: Bilingual EN/KR Sentence Splitter with URL/Code/Version Protection ---

type sentenceSpan struct {
	Text  string
	Range string
}

func splitSentencesInBlock(b mdBlock) []sentenceSpan {
	rawSents := SplitSentences(b.Content)
	if len(rawSents) == 0 {
		return nil
	}
	if len(rawSents) == 1 {
		return []sentenceSpan{{
			Text:  rawSents[0],
			Range: b.ContentRange(),
		}}
	}

	// Compute approximate line/column spans inside multi-sentence blocks.
	blockLines := strings.Split(b.RawText, "\n")
	out := make([]sentenceSpan, 0, len(rawSents))
	searchLine := 0
	searchByte := 0
	for _, s := range rawSents {
		found := false
		for li := searchLine; li < len(blockLines); li++ {
			offset := 0
			if li == searchLine {
				offset = searchByte
			}
			if offset > len(blockLines[li]) {
				offset = len(blockLines[li])
			}
			// Match prefix of sentence if it spans lines.
			probe := s
			if nl := strings.IndexByte(probe, '\n'); nl >= 0 {
				probe = probe[:nl]
			}
			if idx := strings.Index(blockLines[li][offset:], probe); idx >= 0 {
				startByte := offset + idx
				startCol := utf8.RuneCountInString(blockLines[li][:startByte]) + 1
				endCol := startCol + runeLen(probe) - 1
				out = append(out, sentenceSpan{
					Text:  s,
					Range: formatRange(b.StartLine+li, startCol, b.StartLine+li, maxInt(startCol, endCol)),
				})
				searchLine = li
				searchByte = startByte + len(probe)
				found = true
				break
			}
		}
		if !found {
			out = append(out, sentenceSpan{
				Text:  s,
				Range: b.ContentRange(),
			})
		}
	}
	return out
}

// SplitSentences splits EN/KR text into sentences on `.`, `?`, `!`, Korean `다.`/`요.`,
// while strictly protecting URLs (`https://pypi.org/simple/v1.0/`), inline code spans
// (`` `report.html` ``), version numbers (`1.0.0`), and abbreviations (`e.g.`) from false splits.
func SplitSentences(text string) []string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}

	// Protect sensitive dot-bearing constructs with unique placeholders.
	placeholders := make([]string, 0)
	protect := func(s string, re *regexp.Regexp, trimTrailingPunct bool) string {
		return re.ReplaceAllStringFunc(s, func(match string) string {
			suffix := ""
			if trimTrailingPunct {
				for len(match) > 0 {
					last := match[len(match)-1]
					if last == '.' || last == ',' || last == ';' || last == '!' || last == '?' {
						suffix = string(last) + suffix
						match = match[:len(match)-1]
					} else {
						break
					}
				}
			}
			token := fmt.Sprintf("\x00PH%d\x00", len(placeholders))
			placeholders = append(placeholders, match)
			return token + suffix
		})
	}

	protected := trimmed
	protected = protect(protected, codeProtectRe, false)
	protected = protect(protected, urlProtectRe, true)
	protected = protect(protected, abbrevRe, false)
	protected = protect(protected, verProtectRe, false)

	// Walk runes and split on sentence terminators (`.`, `?`, `!`, Korean `다.` / `요.`).
	runes := []rune(protected)
	var parts []string
	start := 0
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r != '.' && r != '?' && r != '!' {
			continue
		}
		// Consume consecutive terminators (`...`, `?!`, `!!`) and closing quotes/parens.
		j := i
		for j+1 < len(runes) && (runes[j+1] == '.' || runes[j+1] == '?' || runes[j+1] == '!') {
			j++
		}
		for j+1 < len(runes) && (runes[j+1] == '"' || runes[j+1] == '\'' || runes[j+1] == ')' || runes[j+1] == ']' || runes[j+1] == '”' || runes[j+1] == '’') {
			j++
		}

		isKoreanEnding := r == '.' && i > 0 && (runes[i-1] == '다' || runes[i-1] == '요')
		atEnd := j+1 >= len(runes)
		followedBySpace := !atEnd && unicode.IsSpace(runes[j+1])

		if atEnd || followedBySpace || isKoreanEnding {
			seg := strings.TrimSpace(string(runes[start : j+1]))
			if seg != "" {
				parts = append(parts, seg)
			}
			i = j
			start = j + 1
			for start < len(runes) && unicode.IsSpace(runes[start]) {
				start++
			}
			if start > i {
				i = start - 1
			}
		}
	}
	if start < len(runes) {
		if tail := strings.TrimSpace(string(runes[start:])); tail != "" {
			parts = append(parts, tail)
		}
	}

	// Restore placeholders in reverse order (handles nested placeholders safely).
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		restored := p
		for idx := len(placeholders) - 1; idx >= 0; idx-- {
			token := fmt.Sprintf("\x00PH%d\x00", idx)
			restored = strings.ReplaceAll(restored, token, placeholders[idx])
		}
		// Collapse embedded line wraps inside one sentence cleanly.
		restored = strings.TrimSpace(strings.ReplaceAll(restored, "\n", " "))
		if restored != "" {
			out = append(out, restored)
		}
	}
	return out
}

// --- Pass 3: Word Tokenization, Edit Distance & Language Detection ---

func tokenizeWords(s string) []string {
	fields := strings.Fields(s)
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		tok := strings.Trim(f, ".,;:!?()[]{}\"'`“”‘’")
		if tok == "" {
			tok = f
		}
		out = append(out, tok)
	}
	return out
}

// wordEditDistance computes word-level Levenshtein distance (insert=1, delete=1, substitute=1).
// A 1-word substitution such as "가능하면" -> "반드시" or "1.0.0" -> "1.1.0" has distance 1.
func wordEditDistance(a, b string) int {
	toksA := tokenizeWords(a)
	toksB := tokenizeWords(b)
	n, m := len(toksA), len(toksB)
	if n == 0 {
		return m
	}
	if m == 0 {
		return n
	}
	prev := make([]int, m+1)
	curr := make([]int, m+1)
	for j := 0; j <= m; j++ {
		prev[j] = j
	}
	for i := 1; i <= n; i++ {
		curr[0] = i
		for j := 1; j <= m; j++ {
			cost := 1
			if toksA[i-1] == toksB[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			curr[j] = minInt3(del, ins, sub)
		}
		prev, curr = curr, prev
	}
	return prev[m]
}

// wordDiceSimilarity computes 2 * LCS(wordsA, wordsB) / (len(wordsA) + len(wordsB)).
func wordDiceSimilarity(a, b string) float64 {
	toksA := tokenizeWords(a)
	toksB := tokenizeWords(b)
	total := len(toksA) + len(toksB)
	if total == 0 {
		return 1.0
	}
	lcs := len(lcsIndexPairs(toksA, toksB))
	return (2.0 * float64(lcs)) / float64(total)
}

func detectLang(s string) string {
	for _, r := range s {
		if unicode.Is(unicode.Hangul, r) {
			return LangKO
		}
	}
	return LangEN
}

func detectPairLang(a, b string) string {
	if detectLang(b) == LangKO || detectLang(a) == LangKO {
		return LangKO
	}
	return LangEN
}

// --- Sequence Alignment Algorithms (LCS, Weighted Monotonic Pairing, Tie-Broken LIS) ---

func lcsIndexPairs(a, b []string) [][2]int {
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		return nil
	}
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var pairs [][2]int
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			pairs = append(pairs, [2]int{i, j})
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			i++
		} else {
			j++
		}
	}
	return pairs
}

func bestMonotonicPairs(n, m int, score func(i, j int) float64) [][2]int {
	if n == 0 || m == 0 {
		return nil
	}
	scores := make([][]float64, n)
	for i := 0; i < n; i++ {
		scores[i] = make([]float64, m)
		for j := 0; j < m; j++ {
			scores[i][j] = score(i, j)
		}
	}

	dp := make([][]float64, n+1)
	choice := make([][]uint8, n+1) // 1 = pair(i,j), 2 = skip i, 3 = skip j
	for i := range dp {
		dp[i] = make([]float64, m+1)
		choice[i] = make([]uint8, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			best := dp[i+1][j]
			ch := uint8(2)
			if dp[i][j+1] > best+1e-9 {
				best = dp[i][j+1]
				ch = 3
			}
			if scores[i][j] > 0 {
				cand := scores[i][j] + dp[i+1][j+1]
				if cand > best+1e-9 {
					best = cand
					ch = 1
				}
			}
			dp[i][j] = best
			choice[i][j] = ch
		}
	}

	var pairs [][2]int
	i, j := 0, 0
	for i < n && j < m {
		switch choice[i][j] {
		case 1:
			pairs = append(pairs, [2]int{i, j})
			i++
			j++
		case 2:
			i++
		default:
			j++
		}
	}
	return pairs
}

// longestIncreasingSubseqMask selects the best LIS of seq maximizing:
//  1. length,
//  2. sum of keepPriority (so modified sections remain anchors while cleanly relocated sections report reorder),
//  3. negative sum of seq values (so elements pulled up from later indices are reported as reordered).
func longestIncreasingSubseqMask(seq []int, keepPriority []int) []bool {
	n := len(seq)
	if n == 0 {
		return nil
	}
	bestLen := make([]int, n)
	bestPrio := make([]int, n)
	bestNegSum := make([]int, n)
	prev := make([]int, n)

	better := func(l1, p1, ns1, l2, p2, ns2 int) bool {
		if l1 != l2 {
			return l1 > l2
		}
		if p1 != p2 {
			return p1 > p2
		}
		return ns1 > ns2
	}

	bestEnd := 0
	for i := 0; i < n; i++ {
		bestLen[i] = 1
		bestPrio[i] = keepPriority[i]
		bestNegSum[i] = -seq[i]
		prev[i] = -1
		for k := 0; k < i; k++ {
			if seq[k] < seq[i] {
				candL := bestLen[k] + 1
				candP := bestPrio[k] + keepPriority[i]
				candNS := bestNegSum[k] - seq[i]
				if better(candL, candP, candNS, bestLen[i], bestPrio[i], bestNegSum[i]) {
					bestLen[i] = candL
					bestPrio[i] = candP
					bestNegSum[i] = candNS
					prev[i] = k
				}
			}
		}
		if better(bestLen[i], bestPrio[i], bestNegSum[i], bestLen[bestEnd], bestPrio[bestEnd], bestNegSum[bestEnd]) {
			bestEnd = i
		}
	}

	mask := make([]bool, n)
	for cur := bestEnd; cur >= 0; cur = prev[cur] {
		mask[cur] = true
	}
	return mask
}

// --- Small String & Formatting Helpers ---

func normalizeWS(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func joinDocLines(lines []docLine) string {
	parts := make([]string, len(lines))
	for i, dl := range lines {
		parts[i] = dl.Text
	}
	return strings.Join(parts, "\n")
}

func runeLen(s string) int {
	return utf8.RuneCountInString(s)
}

func leadingSpacesRunes(s string) int {
	n := 0
	for _, r := range s {
		if r == ' ' || r == '\t' {
			n++
		} else {
			break
		}
	}
	return n
}

func formatRange(startLine, startCol, endLine, endCol int) string {
	if startLine <= 0 {
		return ""
	}
	if startCol <= 0 {
		startCol = 1
	}
	if endLine < startLine {
		endLine = startLine
	}
	if endCol <= 0 {
		endCol = startCol
	}
	return fmt.Sprintf("L%d:C%d-L%d:C%d", startLine, startCol, endLine, endCol)
}

func formatWholeFileRange(s string) string {
	lines := splitLinesPreserveContent(s)
	if len(lines) == 0 {
		return "L1:C1-L1:C1"
	}
	lastCol := maxInt(1, runeLen(lines[len(lines)-1]))
	return formatRange(1, 1, len(lines), lastCol)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt3(a, b, c int) int {
	m := a
	if b < m {
		m = b
	}
	if c < m {
		m = c
	}
	return m
}
