package plugins

import (
	"regexp"
	"strings"
)

var (
	reDangerousBlocks = regexp.MustCompile(`(?is)<\s*(script|style|iframe|object|embed|svg|math|form|noscript)\b[^>]*>.*?<\s*/\s*(script|style|iframe|object|embed|svg|math|form|noscript)\s*>`)
	reAnyHTMLTag      = regexp.MustCompile(`(?is)<\s*/?\s*[a-z!/?][^>]*>`)
	reMarkdownImage   = regexp.MustCompile(`!\[([^\]]*)\]\([^)]*\)`)
	reMarkdownLink    = regexp.MustCompile(`\[([^\]]+)\]\(\s*([^)]*)\s*\)`)
	reDangerousURI    = regexp.MustCompile(`(?i)\b(javascript|vbscript|data)\s*:[^\s)'"<>]*`)
	reRemoteURL       = regexp.MustCompile(`(?i)https?://[^\s)'"<>]+`)
	reProtocolRelURL  = regexp.MustCompile(`(?i)(^|[\s(])//[^\s)'"<>]+`)
)

// SanitizeUICards filters and sanitizes declarative plugin UI cards (F-41, N-10, RT-03).
//
// Rules enforced:
//   - Only kinds "callout", "metric-table", "key-value", and "markdown-sanitized" are permitted.
//   - Strips <script>, <iframe>, <img>, <svg>, <object>, <embed>, and ALL raw HTML tags.
//   - Strips javascript:/vbscript:/data: URIs, markdown images ![...](...), and remote http(s):// URLs.
//   - Enforces required per-kind fields matching api/schema/contract.json UICardDTO.
func SanitizeUICards(raw []UICard) []UICard {
	out := []UICard{}
	for _, card := range raw {
		title := sanitizeCardText(card.Title)
		if title == "" {
			continue
		}

		switch card.Kind {
		case "callout":
			body := sanitizeCardText(card.Body)
			if body == "" {
				continue
			}
			sev := card.Severity
			switch sev {
			case "info", "warn", "error", "success":
			default:
				sev = "info"
			}
			out = append(out, UICard{
				Kind:     "callout",
				Title:    title,
				Severity: sev,
				Body:     body,
			})

		case "markdown-sanitized":
			body := sanitizeCardText(card.Body)
			if body == "" {
				continue
			}
			out = append(out, UICard{
				Kind:  "markdown-sanitized",
				Title: title,
				Body:  body,
			})

		case "metric-table":
			cols := make([]string, 0, len(card.Columns))
			for _, col := range card.Columns {
				cols = append(cols, sanitizeCardText(col))
			}
			if len(cols) == 0 {
				continue
			}
			rows := make([][]string, 0, len(card.Rows))
			for _, row := range card.Rows {
				cleanRow := make([]string, len(row))
				for i, cell := range row {
					cleanRow[i] = sanitizeCardText(cell)
				}
				rows = append(rows, cleanRow)
			}
			out = append(out, UICard{
				Kind:    "metric-table",
				Title:   title,
				Columns: cols,
				Rows:    rows,
			})

		case "key-value":
			entries := make([]KVEntry, 0, len(card.Entries))
			for _, e := range card.Entries {
				k := sanitizeCardText(e.Key)
				if k == "" {
					continue
				}
				entries = append(entries, KVEntry{
					Key:   k,
					Value: sanitizeCardText(e.Value),
				})
			}
			if len(entries) == 0 {
				continue
			}
			out = append(out, UICard{
				Kind:    "key-value",
				Title:   title,
				Entries: entries,
			})

		default:
			// Unknown card kind dropped fail-closed.
			continue
		}
	}
	return out
}

func sanitizeCardText(in string) string {
	s := strings.ReplaceAll(in, "\x00", "")
	// Run to fixed point (bounded iterations) so nested tags like <scr<script>ipt> cannot survive.
	for i := 0; i < 4; i++ {
		prev := s
		s = reDangerousBlocks.ReplaceAllString(s, "")
		s = reAnyHTMLTag.ReplaceAllString(s, "")
		s = reMarkdownImage.ReplaceAllString(s, "")
		// Convert markdown links [label](url) into plain label without external/script URLs.
		s = reMarkdownLink.ReplaceAllString(s, "$1")
		s = reDangerousURI.ReplaceAllString(s, "")
		s = reRemoteURL.ReplaceAllString(s, "")
		s = reProtocolRelURL.ReplaceAllString(s, "$1")
		if s == prev {
			break
		}
	}
	// Strip stray angle brackets that might represent truncated/malformed HTML tags.
	s = strings.ReplaceAll(s, "<", "")
	s = strings.ReplaceAll(s, ">", "")
	return strings.TrimSpace(s)
}
