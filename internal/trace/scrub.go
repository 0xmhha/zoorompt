package trace

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

var (
	// urlProtectRE protects http(s) URLs from local absolute-path scrubbing while still allowing file:// paths to be scrubbed.
	urlProtectRE = regexp.MustCompile(`https?://[^\s"'<>)\]}]+`)

	// Ordered from most specific to least specific so slot workdirs become <work> before /Users/... becomes <home>.
	slotWorkPathRE    = regexp.MustCompile(`(?:/[^\s"'<>|;,)}\]]*?)?/runs/slot-\d+/work\b`)
	slotHomePathRE    = regexp.MustCompile(`(?:/[^\s"'<>|;,)}\]]*?)?/runs/slot-\d+/home\b`)
	literalSlotWorkRE = regexp.MustCompile(`/slot/work\b`)
	literalSlotHomeRE = regexp.MustCompile(`/slot/home\b`)
	privateVarFoldRE  = regexp.MustCompile(`/private/var/folders/[^\s"'<>|;,)}\]]+`)
	varFoldRE         = regexp.MustCompile(`/var/folders/[^\s"'<>|;,)}\]]+`)
	privateVarRE      = regexp.MustCompile(`/private/var/[^\s"'<>|;,)}\]]*`)
	privateTmpPathRE  = regexp.MustCompile(`/private/tmp(?:/[^\s"'<>|;,)}\]]*)?`)
	tmpPathRE         = regexp.MustCompile(`/tmp/[^\s"'<>|;,)}\]]+`)
	bareTmpRE         = regexp.MustCompile(`(^|[\s"'(=:,\[])/tmp(\b|$)`)
	macosUsersPathRE  = regexp.MustCompile(`/Users/[^/\s"'<>|;,)}\]]+`)
	macosUsersBareRE  = regexp.MustCompile(`/Users/`)
	linuxHomePathRE   = regexp.MustCompile(`/home/[^/\s"'<>|;,)}\]]+`)
	linuxHomeBareRE   = regexp.MustCompile(`/home/`)
)

// ScrubCleanedTrace removes all system/init records, all stderr records/fields, and local absolute paths
// from rawJSONL, returning a valid scrubbed JSON array suitable for cleaned_trace blobs (D-10a, RT-09).
// Non-JSON noise lines (such as interleaved CLI stderr) are discarded silently.
func ScrubCleanedTrace(rawJSONL []byte, redactPaths []string) ([]byte, error) {
	kept := make([]any, 0)

	scanner := bufio.NewScanner(bytes.NewReader(rawJSONL))
	// Support large trace lines (e.g., large tool outputs) up to 16 MiB.
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		if line[0] != '{' {
			// Raw stderr or non-JSON log line — drop per D-10a.
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal(line, &obj); err != nil {
			// Malformed/truncated stderr noise line — drop safely.
			continue
		}
		if shouldDropFrameFromCleanedTrace(obj) {
			continue
		}
		cleaned := scrubJSONValue(obj, redactPaths)
		kept = append(kept, cleaned)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan raw trace jsonl: %w", err)
	}

	out, err := marshalJSONNoEscape(kept)
	if err != nil {
		return nil, fmt.Errorf("marshal cleaned trace: %w", err)
	}
	return out, nil
}

func marshalJSONNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

// shouldDropFrameFromCleanedTrace implements D-10a / RT-09 frame filtering.
func shouldDropFrameFromCleanedTrace(obj map[string]any) bool {
	typ := strings.ToLower(stringField(obj, "type"))
	subtype := strings.ToLower(stringField(obj, "subtype"))
	stream := strings.ToLower(stringField(obj, "stream"))
	ev := strings.ToLower(stringField(obj, "event"))

	// Strip ALL system/init and system environment frames (including agy 1.6.3 event:"init").
	if typ == "system" || typ == "init" || typ == "thread.started" || ev == "init" {
		return true
	}
	if subtype == "init" {
		return true
	}
	// Strip ALL stderr frames.
	if typ == "stderr" || stream == "stderr" {
		return true
	}
	// Strip any frame that carries init-only host fields even if untyped.
	if _, hasVer := obj["claude_code_version"]; hasVer {
		return true
	}
	if _, hasMem := obj["memory_paths"]; hasMem {
		return true
	}
	return false
}

func scrubJSONValue(v any, redactPaths []string) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, elem := range val {
			lk := strings.ToLower(k)
			// Never expose stderr or host init keys inside nested cleaned_trace objects (D-10a).
			if lk == "stderr" || lk == "memory_paths" || lk == "claude_code_version" || lk == "cwd" {
				continue
			}
			out[k] = scrubJSONValue(elem, redactPaths)
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, elem := range val {
			out[i] = scrubJSONValue(elem, redactPaths)
		}
		return out
	case string:
		return ScrubPaths(val, redactPaths)
	default:
		return v
	}
}

// ScrubPaths replaces caller-provided local paths and standard macOS/Linux/slot absolute paths
// with deterministic <work>, <home>, or <tmp> placeholders while preserving http(s) URLs (D-10a, RT-09).
func ScrubPaths(text string, redactPaths []string) string {
	if text == "" {
		return ""
	}

	// Temporarily protect http(s) URLs so path regexes never corrupt external URLs.
	var savedURLs []string
	protected := urlProtectRE.ReplaceAllStringFunc(text, func(u string) string {
		idx := len(savedURLs)
		savedURLs = append(savedURLs, u)
		return fmt.Sprintf("\x00ZOOROMPT_URL_%d\x00", idx)
	})

	// 1. Apply caller-supplied redactPaths longest-first.
	if len(redactPaths) > 0 {
		sorted := make([]string, 0, len(redactPaths))
		for _, p := range redactPaths {
			p = strings.TrimSpace(p)
			if p == "" || p == "/" {
				continue
			}
			sorted = append(sorted, strings.TrimRight(p, "/"))
		}
		sort.Slice(sorted, func(i, j int) bool {
			if len(sorted[i]) != len(sorted[j]) {
				return len(sorted[i]) > len(sorted[j])
			}
			return sorted[i] < sorted[j]
		})
		for _, p := range sorted {
			placeholder := placeholderForPath(p)
			protected = strings.ReplaceAll(protected, p, placeholder)
		}
	}

	// 2. Apply built-in canonical absolute path scrubbers.
	protected = slotWorkPathRE.ReplaceAllString(protected, "<work>")
	protected = slotHomePathRE.ReplaceAllString(protected, "<home>")
	protected = literalSlotWorkRE.ReplaceAllString(protected, "<work>")
	protected = literalSlotHomeRE.ReplaceAllString(protected, "<home>")
	protected = privateVarFoldRE.ReplaceAllString(protected, "<tmp>")
	protected = varFoldRE.ReplaceAllString(protected, "<tmp>")
	protected = privateVarRE.ReplaceAllString(protected, "<tmp>")
	protected = privateTmpPathRE.ReplaceAllString(protected, "<tmp>")
	protected = tmpPathRE.ReplaceAllString(protected, "<tmp>")
	protected = bareTmpRE.ReplaceAllString(protected, "${1}<tmp>${2}")
	protected = macosUsersPathRE.ReplaceAllString(protected, "<home>")
	protected = macosUsersBareRE.ReplaceAllString(protected, "<home>/")
	protected = linuxHomePathRE.ReplaceAllString(protected, "<home>")
	protected = linuxHomeBareRE.ReplaceAllString(protected, "<home>/")

	// 3. Restore protected http(s) URLs.
	for i, u := range savedURLs {
		protected = strings.ReplaceAll(protected, fmt.Sprintf("\x00ZOOROMPT_URL_%d\x00", i), u)
	}
	return protected
}

func placeholderForPath(p string) string {
	lp := strings.ToLower(p)
	switch {
	case strings.HasSuffix(lp, "/home") || strings.Contains(lp, "/slot-") && strings.Contains(lp, "/home"):
		return "<home>"
	case strings.HasSuffix(lp, "/work") || strings.Contains(lp, "/slot"):
		return "<work>"
	case strings.HasPrefix(lp, "/tmp") || strings.HasPrefix(lp, "/private/tmp") || strings.HasPrefix(lp, "/private/var") || strings.HasPrefix(lp, "/var/folders"):
		return "<tmp>"
	case strings.HasPrefix(lp, "/users/") || strings.HasPrefix(lp, "/home/"):
		return "<home>"
	default:
		return "<work>"
	}
}

// normalizeRelativePath strips slot/workdir prefixes so file_read/file_write subjects remain clean relative paths.
func normalizeRelativePath(p string, workdir string, redactPaths []string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	if workdir != "" {
		wd := strings.TrimRight(workdir, "/")
		if wd != "" && strings.HasPrefix(p, wd+"/") {
			return strings.TrimPrefix(p, wd+"/")
		}
	}
	if strings.HasPrefix(p, "/slot/work/") {
		return strings.TrimPrefix(p, "/slot/work/")
	}
	if strings.HasPrefix(p, "./") {
		return strings.TrimPrefix(p, "./")
	}
	return ScrubPaths(p, redactPaths)
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, ok := m[key]
	if !ok || v == nil {
		return ""
	}
	s, _ := v.(string)
	return s
}
