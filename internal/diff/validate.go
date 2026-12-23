package diff

import (
	"bytes"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var (
	// mdLinkRe matches Markdown links and images: [label](target) or ![alt](target).
	mdLinkRe = regexp.MustCompile(`!?\[[^\]]*\]\(([^)\n]+)\)`)
	// inlineCodeRe matches single-backtick inline code spans.
	inlineCodeRe = regexp.MustCompile("`([^`\n]+)`")
)

// knownResourceDirs lists conventional relative directories referenced inside skill markdown.
var knownResourceDirs = map[string]bool{
	"resources":  true,
	"scripts":    true,
	"references": true,
	"assets":     true,
	"templates":  true,
	"schemas":    true,
	"examples":   true,
	"docs":       true,
	"prompts":    true,
	"data":       true,
	"files":      true,
	"lib":        true,
	"src":        true,
	"private":    true,
}

// knownFileExts lists common file extensions used to identify backticked relative file paths
// without triggering false positives on prose slashes like `A/B` or `application/json`.
var knownFileExts = map[string]bool{
	".md":   true,
	".txt":  true,
	".json": true,
	".yaml": true,
	".yml":  true,
	".toml": true,
	".xml":  true,
	".csv":  true,
	".tsv":  true,
	".sql":  true,
	".html": true,
	".htm":  true,
	".css":  true,
	".svg":  true,
	".png":  true,
	".jpg":  true,
	".jpeg": true,
	".webp": true,
	".pdf":  true,
	".py":   true,
	".sh":   true,
	".bash": true,
	".zsh":  true,
	".js":   true,
	".mjs":  true,
	".cjs":  true,
	".ts":   true,
	".tsx":  true,
	".jsx":  true,
	".go":   true,
	".rs":   true,
	".rb":   true,
	".tmpl": true,
	".tpl":  true,
}

// ValidateSkillStructure executes Phase 1 zero-cost deterministic structural checks (F-37):
//  1. Parses SKILL.md YAML frontmatter verifying non-empty `name` and `description`.
//  2. Scans Markdown links `[text](relpath)` and backticked relative resource paths (e.g. `resources/...`)
//     across Markdown files verifying referenced files exist inside `files` and stay contained (N-12).
//  3. Emits warning diagnostics for excluded `private/` paths.
//
// Strictly local and zero LLM calls.
func ValidateSkillStructure(files map[string][]byte, excludedPrivate []string) []StructuralDiagnostic {
	diags := make([]StructuralDiagnostic, 0)

	// 1. Report excluded private/ paths as warnings.
	sortedPrivate := make([]string, 0, len(excludedPrivate))
	for _, p := range excludedPrivate {
		if hasPrivateSegment(p) {
			sortedPrivate = append(sortedPrivate, p)
		}
	}
	sort.Strings(sortedPrivate)
	seenPrivate := make(map[string]bool, len(sortedPrivate))
	for _, p := range sortedPrivate {
		if seenPrivate[p] {
			continue
		}
		seenPrivate[p] = true
		diags = append(diags, StructuralDiagnostic{
			File:     p,
			Line:     0,
			Severity: DiagWarning,
			Code:     "PRIVATE_PATH_EXCLUDED",
			Message:  fmt.Sprintf("excluded private path %q from version snapshot (F-01, N-12)", p),
		})
	}

	// Build normalized lookup sets for existing files and directories.
	fileSet := make(map[string]bool, len(files))
	dirSet := make(map[string]bool)
	mdPaths := make([]string, 0, len(files))
	for p := range files {
		norm := strings.TrimPrefix(path.Clean(strings.ReplaceAll(p, "\\", "/")), "./")
		fileSet[norm] = true
		// Register all ancestor directories so directory links resolve.
		for d := path.Dir(norm); d != "." && d != "/"; d = path.Dir(d) {
			dirSet[d] = true
		}
		if strings.HasSuffix(strings.ToLower(norm), ".md") {
			mdPaths = append(mdPaths, p)
		}
	}
	sort.Strings(mdPaths)

	for _, filePath := range mdPaths {
		raw := files[filePath]
		normPath := strings.TrimPrefix(path.Clean(strings.ReplaceAll(filePath, "\\", "/")), "./")
		base := path.Base(normPath)

		// 2. SKILL.md YAML frontmatter validation.
		if base == "SKILL.md" {
			diags = append(diags, validateSkillFrontmatter(normPath, raw)...)
		}

		// 3. Relative Markdown links and backticked resource path validation.
		diags = append(diags, validateMarkdownReferences(normPath, raw, fileSet, dirSet)...)
	}

	sort.Slice(diags, func(i, j int) bool {
		if diags[i].File != diags[j].File {
			return diags[i].File < diags[j].File
		}
		if diags[i].Line != diags[j].Line {
			return diags[i].Line < diags[j].Line
		}
		if diags[i].Code != diags[j].Code {
			return diags[i].Code < diags[j].Code
		}
		return diags[i].Message < diags[j].Message
	})
	return diags
}

func validateSkillFrontmatter(filePath string, raw []byte) []StructuralDiagnostic {
	content := stripUTF8BOM(raw)
	fmText, _, endLine, ok, unclosed := extractFrontmatterRaw(content)
	if unclosed {
		return []StructuralDiagnostic{{
			File:     filePath,
			Line:     1,
			Severity: DiagError,
			Code:     "FRONTMATTER_UNCLOSED",
			Message:  "SKILL.md YAML frontmatter opening '---' is missing a closing '---' delimiter",
		}}
	}
	if !ok {
		return []StructuralDiagnostic{{
			File:     filePath,
			Line:     1,
			Severity: DiagError,
			Code:     "FRONTMATTER_MISSING",
			Message:  "SKILL.md must begin with YAML frontmatter containing non-empty 'name' and 'description'",
		}}
	}

	var doc yaml.Node
	if err := yaml.Unmarshal([]byte(strings.ReplaceAll(fmText, "\r", "")), &doc); err != nil {
		return []StructuralDiagnostic{{
			File:     filePath,
			Line:     1,
			Severity: DiagError,
			Code:     "FRONTMATTER_INVALID_YAML",
			Message:  fmt.Sprintf("invalid YAML frontmatter: %v", err),
		}}
	}

	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 || doc.Content[0].Kind != yaml.MappingNode {
		return []StructuralDiagnostic{{
			File:     filePath,
			Line:     1,
			Severity: DiagError,
			Code:     "FRONTMATTER_INVALID_YAML",
			Message:  "SKILL.md YAML frontmatter must be a key-value mapping",
		}}
	}

	mapping := doc.Content[0]
	var (
		hasName, hasDesc   bool
		nameVal, descVal   string
		nameLine, descLine int
	)
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		kNode := mapping.Content[i]
		vNode := mapping.Content[i+1]
		switch kNode.Value {
		case "name":
			hasName = true
			nameLine = kNode.Line + 1 // +1 for opening '---' line
			if vNode.Kind == yaml.ScalarNode {
				nameVal = strings.TrimSpace(vNode.Value)
			}
		case "description":
			hasDesc = true
			descLine = kNode.Line + 1
			if vNode.Kind == yaml.ScalarNode {
				descVal = strings.TrimSpace(vNode.Value)
			}
		}
	}

	var out []StructuralDiagnostic
	if !hasName || nameVal == "" {
		line := nameLine
		if line == 0 {
			line = 1
		}
		out = append(out, StructuralDiagnostic{
			File:     filePath,
			Line:     line,
			Severity: DiagError,
			Code:     "FRONTMATTER_MISSING_NAME",
			Message:  "SKILL.md frontmatter requires a non-empty 'name' field",
		})
	}
	if !hasDesc || descVal == "" {
		line := descLine
		if line == 0 {
			line = minPositive(2, endLine)
		}
		out = append(out, StructuralDiagnostic{
			File:     filePath,
			Line:     line,
			Severity: DiagError,
			Code:     "FRONTMATTER_MISSING_DESCRIPTION",
			Message:  "SKILL.md frontmatter requires a non-empty 'description' field",
		})
	}
	return out
}

func validateMarkdownReferences(filePath string, raw []byte, fileSet, dirSet map[string]bool) []StructuralDiagnostic {
	content := string(stripUTF8BOM(raw))
	lines := splitLinesPreserveContent(content)
	baseDir := path.Dir(filePath)
	if baseDir == "." {
		baseDir = ""
	}

	// Skip YAML frontmatter lines if present.
	startIdx := 0
	if _, _, endLine, ok, _ := extractFrontmatterRaw(stripUTF8BOM(raw)); ok && endLine > 0 {
		startIdx = endLine // 1-based endLine is index of line right after closing ---
	}

	var (
		diags        []StructuralDiagnostic
		inFence      bool
		fenceMarker  byte
		fenceLen     int
		seenPerLine  = make(map[string]bool)
	)

	checkTarget := func(lineNum int, target string) {
		target = strings.TrimSpace(target)
		if target == "" {
			return
		}
		dedupKey := fmt.Sprintf("%d:%s", lineNum, target)
		if seenPerLine[dedupKey] {
			return
		}
		seenPerLine[dedupKey] = true

		if isExternalOrAnchorRef(target) {
			return
		}

		// Strip optional #fragment or ?query.
		cleanTarget := target
		if idx := strings.IndexAny(cleanTarget, "#?"); idx >= 0 {
			cleanTarget = cleanTarget[:idx]
		}
		cleanTarget = strings.TrimSpace(cleanTarget)
		if cleanTarget == "" {
			return
		}

		if strings.HasPrefix(cleanTarget, "/") || strings.Contains(cleanTarget, "\\") {
			// Absolute path or Windows-style path outside skill tree.
			if strings.HasPrefix(cleanTarget, "/") {
				diags = append(diags, StructuralDiagnostic{
					File:     filePath,
					Line:     lineNum,
					Severity: DiagError,
					Code:     "REF_PATH_TRAVERSAL",
					Message:  fmt.Sprintf("referenced path %q must be relative inside the version root (N-12)", target),
				})
				return
			}
			cleanTarget = strings.ReplaceAll(cleanTarget, "\\", "/")
		}

		if hasPrivateSegment(cleanTarget) {
			diags = append(diags, StructuralDiagnostic{
				File:     filePath,
				Line:     lineNum,
				Severity: DiagWarning,
				Code:     "REF_PRIVATE_PATH",
				Message:  fmt.Sprintf("referenced path %q targets an excluded private/ directory (F-01, N-12)", target),
			})
			return
		}

		joined := cleanTarget
		if baseDir != "" {
			joined = baseDir + "/" + cleanTarget
		}
		resolved := path.Clean(joined)
		if resolved == ".." || strings.HasPrefix(resolved, "../") || strings.HasPrefix(resolved, "/") {
			diags = append(diags, StructuralDiagnostic{
				File:     filePath,
				Line:     lineNum,
				Severity: DiagError,
				Code:     "REF_PATH_TRAVERSAL",
				Message:  fmt.Sprintf("referenced path %q escapes the version root directory (N-12)", target),
			})
			return
		}
		if hasPrivateSegment(resolved) {
			diags = append(diags, StructuralDiagnostic{
				File:     filePath,
				Line:     lineNum,
				Severity: DiagWarning,
				Code:     "REF_PRIVATE_PATH",
				Message:  fmt.Sprintf("referenced path %q resolves inside an excluded private/ directory (F-01, N-12)", target),
			})
			return
		}
		if resolved == "." {
			return
		}
		if fileSet[resolved] || dirSet[resolved] {
			return
		}
		diags = append(diags, StructuralDiagnostic{
			File:     filePath,
			Line:     lineNum,
			Severity: DiagError,
			Code:     "MISSING_REFERENCED_FILE",
			Message:  fmt.Sprintf("referenced file %q (resolved: %q) does not exist in version files", target, resolved),
		})
	}

	for i := startIdx; i < len(lines); i++ {
		line := lines[i]
		lineNum := i + 1

		if marker, mLen, ok := parseFenceDelimiter(line); ok {
			if !inFence {
				inFence = true
				fenceMarker = marker
				fenceLen = mLen
			} else if marker == fenceMarker && mLen >= fenceLen && strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), string(marker))) == "" {
				inFence = false
			}
			continue
		}
		if inFence {
			continue
		}

		// Scan Markdown links: [text](target "optional title").
		for _, m := range mdLinkRe.FindAllStringSubmatch(line, -1) {
			rawDest := strings.TrimSpace(m[1])
			rawDest = extractMarkdownLinkDest(rawDest)
			checkTarget(lineNum, rawDest)
		}

		// Scan inline backticked relative resource paths outside code fences.
		for _, m := range inlineCodeRe.FindAllStringSubmatch(line, -1) {
			span := strings.TrimSpace(m[1])
			if isBacktickedRelativePath(span) {
				checkTarget(lineNum, span)
			}
		}
	}

	return diags
}

func extractMarkdownLinkDest(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "<") {
		if end := strings.Index(raw, ">"); end > 1 {
			return strings.TrimSpace(raw[1:end])
		}
	}
	// Strip optional link title separated by whitespace.
	if fields := strings.Fields(raw); len(fields) > 0 {
		return fields[0]
	}
	return raw
}

func isExternalOrAnchorRef(target string) bool {
	if strings.HasPrefix(target, "#") {
		return true
	}
	lower := strings.ToLower(target)
	if strings.Contains(lower, "://") {
		return true
	}
	for _, scheme := range []string{"mailto:", "tel:", "data:", "javascript:"} {
		if strings.HasPrefix(lower, scheme) {
			return true
		}
	}
	return false
}

func isBacktickedRelativePath(span string) bool {
	if span == "" || strings.ContainsAny(span, " \t\r\n\"'$*{}<>|;=()") {
		return false
	}
	if isExternalOrAnchorRef(span) {
		return false
	}
	if strings.HasPrefix(span, "/") {
		return false
	}
	if !strings.Contains(span, "/") {
		return false
	}
	if strings.HasPrefix(span, "./") || strings.HasPrefix(span, "../") {
		return true
	}
	clean := strings.TrimSuffix(span, "/")
	segs := strings.Split(clean, "/")
	if len(segs) < 2 {
		return false
	}
	if knownResourceDirs[strings.ToLower(segs[0])] {
		return true
	}
	// Otherwise require a recognized file extension on the basename so prose pairs like
	// `A/B`, `system/init`, `application/json`, or `v1/v2` are never falsely flagged.
	last := segs[len(segs)-1]
	ext := strings.ToLower(path.Ext(last))
	return ext != "" && knownFileExts[ext]
}

// extractFrontmatterRaw extracts YAML frontmatter delimited by `---` on line 1 and a closing `---` line.
// Returns (yamlBody, startLine=2, closeLine, ok, unclosed).
func extractFrontmatterRaw(raw []byte) (yamlBody string, startLine int, closeLine int, ok bool, unclosed bool) {
	lines := splitLinesPreserveContent(string(raw))
	if len(lines) == 0 {
		return "", 0, 0, false, false
	}
	if strings.TrimRight(lines[0], "\r") != "---" {
		return "", 0, 0, false, false
	}
	for i := 1; i < len(lines); i++ {
		trimmed := strings.TrimRight(lines[i], "\r")
		if trimmed == "---" || trimmed == "..." {
			body := strings.Join(lines[1:i], "\n")
			return body, 2, i + 1, true, false
		}
	}
	return "", 0, 0, false, true
}

func stripUTF8BOM(b []byte) []byte {
	return bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
}

func parseFenceDelimiter(line string) (marker byte, length int, ok bool) {
	trimmed := strings.TrimRight(line, "\r")
	spaces := 0
	for spaces < len(trimmed) && spaces < 3 && trimmed[spaces] == ' ' {
		spaces++
	}
	rest := trimmed[spaces:]
	if len(rest) < 3 {
		return 0, 0, false
	}
	ch := rest[0]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	n := 0
	for n < len(rest) && rest[n] == ch {
		n++
	}
	if n < 3 {
		return 0, 0, false
	}
	// Info strings on backtick fences cannot contain backticks per CommonMark.
	if ch == '`' && strings.ContainsRune(rest[n:], '`') {
		return 0, 0, false
	}
	return ch, n, true
}

func splitLinesPreserveContent(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}

func hasPrivateSegment(p string) bool {
	p = strings.ReplaceAll(p, "\\", "/")
	for _, seg := range strings.Split(p, "/") {
		if strings.EqualFold(seg, "private") {
			return true
		}
	}
	return false
}

func minPositive(a, b int) int {
	if b <= 0 {
		return a
	}
	if a < b {
		return a
	}
	return b
}
