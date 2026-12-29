package plugins_test

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/0xmhha/zoorompt/internal/plugins"
)

func TestDeriveUIContribution_AllNineCanonicalExtensionPoints(t *testing.T) {
	validIcons := map[string]bool{
		"lint": true, "format": true, "review": true, "snippet": true, "book": true,
		"grade": true, "lens": true, "shield": true, "storage": true, "palette": true, "puzzle": true,
	}
	validCategories := map[string]bool{
		"Editor Assistant": true,
		"Evaluation":       true,
		"Knowledge":        true,
		"Security & Data":  true,
		"Appearance":       true,
	}
	validInputModes := map[string]bool{
		"active_files":      true,
		"active_file_text":  true,
		"text_input":        true,
		"active_experiment": true,
		"none":              true,
	}

	cases := []struct {
		ext          string
		pluginID     string
		longName     string
		wantIcon     string
		wantLabel    string
		wantCategory string
		wantMethods  []string
		wantModes    []string
	}{
		{
			ext:          "linter",
			pluginID:     "com.zoorompt.example.linter-python",
			longName:     "Korean Clarity, Token Budget & Cross-Harness Linter",
			wantIcon:     "lint",
			wantLabel:    "Linter",
			wantCategory: "Editor Assistant",
			wantMethods:  []string{"linter/check"},
			wantModes:    []string{"active_files"},
		},
		{
			ext:          "formatter",
			pluginID:     "com.zoorompt.example.formatter-python",
			longName:     "Markdown & Frontmatter Candidate Formatter",
			wantIcon:     "format",
			wantLabel:    "Format",
			wantCategory: "Editor Assistant",
			wantMethods:  []string{"formatter/format"},
			wantModes:    []string{"active_files"},
		},
		{
			ext:          "reviewer",
			pluginID:     "com.zoorompt.example.reviewer-python",
			longName:     "Guide-Cited Prompt Reviewer With Declarative Cards",
			wantIcon:     "review",
			wantLabel:    "Review",
			wantCategory: "Editor Assistant",
			wantMethods:  []string{"reviewer/review"},
			wantModes:    []string{"active_files"},
		},
		{
			ext:          "snippet",
			pluginID:     "com.zoorompt.example.snippet-python",
			longName:     "Prompt & Skill Reusable Constraint Snippets Library",
			wantIcon:     "snippet",
			wantLabel:    "Snippets",
			wantCategory: "Knowledge",
			wantMethods:  []string{"snippet/list", "snippet/expand"},
			wantModes:    []string{"none", "text_input"},
		},
		{
			ext:          "guidePack",
			pluginID:     "com.zoorompt.example.guidepack-python",
			longName:     "Layered Prompt Engineering Guide Pack Exporter",
			wantIcon:     "book",
			wantLabel:    "Guides",
			wantCategory: "Knowledge",
			wantMethods:  []string{"guidePack/export"},
			wantModes:    []string{"none"},
		},
		{
			ext:          "grader",
			pluginID:     "com.zoorompt.example.grader-python",
			longName:     "Cleaned-Trace Deterministic Constraint Grader",
			wantIcon:     "grade",
			wantLabel:    "Grader",
			wantCategory: "Evaluation",
			wantMethods:  []string{"grader/grade"},
			wantModes:    []string{"active_experiment"},
		},
		{
			ext:          "lens",
			pluginID:     "com.zoorompt.example.lens-python",
			longName:     "Deterministic Arm Divergence & Cited Claim Lens",
			wantIcon:     "lens",
			wantLabel:    "Lens",
			wantCategory: "Evaluation",
			wantMethods:  []string{"lens/analyse"},
			wantModes:    []string{"active_experiment"},
		},
		{
			ext:          "redactor",
			pluginID:     "com.zoorompt.example.redactor-python",
			longName:     "Fail-Closed Local Deterministic PII Redactor",
			wantIcon:     "shield",
			wantLabel:    "Redact",
			wantCategory: "Security & Data",
			wantMethods:  []string{"redactor/redact"},
			wantModes:    []string{"active_file_text"},
		},
		{
			ext:          "storage",
			pluginID:     "com.zoorompt.example.storage-python",
			longName:     "Local Age-Encrypted Archive Storage Backend",
			wantIcon:     "storage",
			wantLabel:    "Storage",
			wantCategory: "Security & Data",
			wantMethods:  []string{"storage/list"},
			wantModes:    []string{"none"},
		},
		{
			ext:          "theme",
			pluginID:     "zoorompt.theme.nordic-slate",
			longName:     "Nordic Slate Pluggable Workbench Theme",
			wantIcon:     "palette",
			wantLabel:    "Theme",
			wantCategory: "Appearance",
			wantMethods:  []string{"theme/getTokens"},
			wantModes:    []string{"none"},
		},
	}

	if gotCanon := plugins.CanonicalExtensionPoints(); len(gotCanon) != 10 {
		t.Fatalf("CanonicalExtensionPoints len = %d, want 10", len(gotCanon))
	}

	seenRPCMethods := make(map[string]bool)

	for _, tc := range cases {
		t.Run(tc.ext, func(t *testing.T) {
			ui := plugins.DeriveUIContribution(tc.pluginID, tc.longName, []string{tc.ext})

			if !validIcons[ui.SidebarIcon] || ui.SidebarIcon != tc.wantIcon {
				t.Errorf("SidebarIcon = %q, want %q", ui.SidebarIcon, tc.wantIcon)
			}
			if ui.SidebarLabel != tc.wantLabel {
				t.Errorf("SidebarLabel = %q, want %q", ui.SidebarLabel, tc.wantLabel)
			}
			if utf8.RuneCountInString(ui.SidebarLabel) > 10 {
				t.Errorf("SidebarLabel %q too long for 56px collapsed Left Nav Rail (%d runes)", ui.SidebarLabel, utf8.RuneCountInString(ui.SidebarLabel))
			}
			if !validCategories[ui.Category] || ui.Category != tc.wantCategory {
				t.Errorf("Category = %q, want %q", ui.Category, tc.wantCategory)
			}
			if strings.TrimSpace(ui.Summary) == "" {
				t.Errorf("Summary must be non-empty")
			}
			if len(ui.WhereUsed) < 2 || ui.WhereUsed[0] != "Left Rail Panel" {
				t.Errorf("WhereUsed expected Left Rail Panel + contextual locations, got %v", ui.WhereUsed)
			}

			if len(ui.QuickActions) != len(tc.wantMethods) {
				t.Fatalf("QuickActions count = %d, want %d (%+v)", len(ui.QuickActions), len(tc.wantMethods), ui.QuickActions)
			}

			primaryCount := 0
			for i, act := range ui.QuickActions {
				if act.ID == "" || act.Label == "" || act.Description == "" {
					t.Errorf("QuickAction[%d] has empty metadata: %+v", i, act)
				}
				if act.Method != tc.wantMethods[i] {
					t.Errorf("QuickAction[%d].Method = %q, want %q", i, act.Method, tc.wantMethods[i])
				}
				if !validInputModes[act.InputMode] || act.InputMode != tc.wantModes[i] {
					t.Errorf("QuickAction[%d].InputMode = %q, want %q", i, act.InputMode, tc.wantModes[i])
				}
				if act.Primary {
					primaryCount++
				}
				seenRPCMethods[act.Method] = true
			}
			if primaryCount != 1 {
				t.Errorf("expected exactly 1 Primary quick action, got %d", primaryCount)
			}

			// Verify JSON contract field names and zero-null serialization.
			rawJSON, err := json.Marshal(ui)
			if err != nil {
				t.Fatalf("json.Marshal: %v", err)
			}
			var decoded map[string]any
			if err := json.Unmarshal(rawJSON, &decoded); err != nil {
				t.Fatalf("json.Unmarshal: %v", err)
			}
			for _, key := range []string{"sidebarIcon", "sidebarLabel", "category", "summary", "whereUsed", "quickActions"} {
				if _, ok := decoded[key]; !ok {
					t.Errorf("JSON payload missing required field %q: %s", key, string(rawJSON))
				}
			}
		})
	}

	// Confirm all 10 required JSON-RPC methods across the 9 extension points are covered.
	wantAllMethods := []string{
		"linter/check",
		"formatter/format",
		"reviewer/review",
		"snippet/list",
		"snippet/expand",
		"guidePack/export",
		"grader/grade",
		"lens/analyse",
		"redactor/redact",
		"storage/list",
	}
	for _, m := range wantAllMethods {
		if !seenRPCMethods[m] {
			t.Errorf("missing expected JSON-RPC quick action method %q", m)
		}
	}
}

func TestDeriveUIContribution_ConciseCustomLabelMultiExtensionAndFallbacks(t *testing.T) {
	// 1. Short custom plugin name is preserved verbatim as SidebarLabel.
	short := plugins.DeriveUIContribution("com.team.sql-lint", "SQL Guard", []string{"linter"})
	if short.SidebarLabel != "SQL Guard" {
		t.Errorf("expected concise custom SidebarLabel %q, got %q", "SQL Guard", short.SidebarLabel)
	}

	// 2. Case/delimiter normalization on guidePack alias.
	gp := plugins.DeriveUIContribution("com.team.gp", "", []string{"  guide-pack  "})
	if gp.SidebarIcon != "book" || len(gp.QuickActions) != 1 || gp.QuickActions[0].Method != "guidePack/export" {
		t.Errorf("unexpected guide-pack normalization result: %+v", gp)
	}

	// 3. Multi-extension-point plugin merges WhereUsed and QuickActions with only 1 Primary CTA.
	multi := plugins.DeriveUIContribution(
		"com.team.combo",
		"All-in-One Prompt Linter Formatter & Snippet Suite With Extra Long Name",
		[]string{"linter", "formatter", "linter", "snippet"},
	)
	if multi.SidebarIcon != "lint" {
		t.Errorf("expected primary icon 'lint', got %q", multi.SidebarIcon)
	}
	if len(multi.QuickActions) != 4 {
		t.Fatalf("expected 4 merged unique quick actions (linter/check, formatter/format, snippet/list, snippet/expand), got %d: %+v",
			len(multi.QuickActions), multi.QuickActions)
	}
	primaries := 0
	for i, act := range multi.QuickActions {
		if act.Primary {
			primaries++
			if i != 0 {
				t.Errorf("expected index 0 to be the sole Primary action, found at index %d (%s)", i, act.Method)
			}
		}
	}
	if primaries != 1 {
		t.Errorf("expected exactly 1 Primary quick action in multi-extension plugin, got %d", primaries)
	}
	if !strings.Contains(multi.Summary, "linter, formatter, snippet") {
		t.Errorf("expected multi-extension summary note, got %q", multi.Summary)
	}

	// 4. Unknown or empty extension points fall back to puzzle icon & non-nil empty quickActions[].
	unknown := plugins.DeriveUIContribution(
		"com.acme.experimental-custom-bridge",
		"Very Long Experimental Custom Bridge Plugin Name Exceeding Rail Width",
		[]string{"customExperimentalHook"},
	)
	if unknown.SidebarIcon != "puzzle" {
		t.Errorf("expected fallback icon 'puzzle', got %q", unknown.SidebarIcon)
	}
	if utf8.RuneCountInString(unknown.SidebarLabel) > 10 {
		t.Errorf("expected truncated fallback SidebarLabel <= 10 runes, got %q (%d)",
			unknown.SidebarLabel, utf8.RuneCountInString(unknown.SidebarLabel))
	}
	if unknown.QuickActions == nil || len(unknown.QuickActions) != 0 {
		t.Errorf("expected non-nil empty QuickActions slice on unknown extension, got %+v", unknown.QuickActions)
	}
	rawUnknown, err := json.Marshal(unknown)
	if err != nil {
		t.Fatalf("json.Marshal unknown: %v", err)
	}
	if strings.Contains(string(rawUnknown), `"quickActions":null`) {
		t.Errorf("quickActions must serialize as [], never null: %s", string(rawUnknown))
	}

	// 5. Completely empty inputs still return valid non-empty defaults.
	blank := plugins.DeriveUIContribution("", "", nil)
	if blank.SidebarIcon != "puzzle" || blank.SidebarLabel != "Plugin" || len(blank.WhereUsed) == 0 || blank.QuickActions == nil {
		t.Errorf("unexpected blank fallback contribution: %+v", blank)
	}

	// 6. Defensive copy isolation: mutating returned slices must not affect future calls.
	first := plugins.DeriveUIContribution("id-1", "", []string{"linter"})
	first.WhereUsed[0] = "MUTATED"
	first.QuickActions[0].Label = "MUTATED"
	second := plugins.DeriveUIContribution("id-1", "", []string{"linter"})
	if second.WhereUsed[0] == "MUTATED" || second.QuickActions[0].Label == "MUTATED" {
		t.Fatalf("DeriveUIContribution returned shared backing slices across calls")
	}
}
