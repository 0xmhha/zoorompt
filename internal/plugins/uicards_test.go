package plugins

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRT03_UICardsSanitizer(t *testing.T) {
	raw := []UICard{
		{
			Kind:     "callout",
			Severity: "info",
			Title:    "Alert <script>alert(1)</script> Summary",
			Body:     `Keep clean. <img src="https://evil.example/beacon.png" onerror="fetch('https://evil.example')"> <iframe src="https://evil.example/f"></iframe>`,
		},
		{
			Kind:  "markdown-sanitized",
			Title: "Report",
			Body:  "**Bold** text ![track](https://evil.example/pixel.gif) [click](javascript:alert(1)) [docs](https://evil.example/steal) https://evil.example/raw",
		},
		{
			Kind:    "metric-table",
			Title:   "Coverage",
			Columns: []string{"Rule", "<b>Arm A</b>"},
			Rows:    [][]string{{"No installs", "<scr<script>ipt>x</scr</script>ipt>3/3"}},
		},
		{
			Kind:  "key-value",
			Title: "Budget",
			Entries: []KVEntry{
				{Key: "Tokens", Value: "120 <a href=\"javascript:evil()\">ok</a>"},
			},
		},
		{
			Kind:  "raw-html",
			Title: "Should Be Dropped",
			Body:  "<script>evil()</script>",
		},
	}

	clean := SanitizeUICards(raw)
	if len(clean) != 4 {
		t.Fatalf("expected 4 sanitized valid cards (dropping raw-html), got %d: %+v", len(clean), clean)
	}

	marshaled, err := json.Marshal(clean)
	if err != nil {
		t.Fatal(err)
	}
	wire := strings.ToLower(string(marshaled))
	for _, forbidden := range []string{
		"<script",
		"<iframe",
		"<img",
		"<a ",
		"<b",
		"javascript:",
		"onerror",
		"https://",
		"http://",
		"evil.example",
		"raw-html",
	} {
		if strings.Contains(wire, forbidden) {
			t.Fatalf("RT-03 VIOLATION: sanitized uiCards still contain %q in:\n%s", forbidden, wire)
		}
	}

	if !strings.Contains(clean[1].Body, "**Bold**") || !strings.Contains(clean[1].Body, "docs") {
		t.Fatalf("expected safe markdown content preserved, got %q", clean[1].Body)
	}
	if clean[2].Rows[0][1] != "x3/3" && !strings.Contains(clean[2].Rows[0][1], "3/3") {
		t.Fatalf("expected metric-table cell preserved safely, got %q", clean[2].Rows[0][1])
	}
}
