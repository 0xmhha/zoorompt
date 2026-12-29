package plugins_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/store"
)

func writeThemeManifestPlugin(t *testing.T, dir string, manifest plugins.Manifest, scriptBody string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir plugin dir: %v", err)
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "zoorompt-plugin.json"), raw, 0o600); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if scriptBody == "" {
		scriptBody = "#!/usr/bin/env python3\nprint('ok')\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "plugin.py"), []byte(scriptBody), 0o700); err != nil {
		t.Fatalf("write plugin.py: %v", err)
	}
}

func baseValidThemeManifest() plugins.Manifest {
	return plugins.Manifest{
		APIVersion:      1,
		ID:              "com.zoorompt.test.nord-theme",
		Name:            "Nord Frost Theme",
		Version:         "1.0.0",
		Description:     "Zero-privilege CSP-safe theme plugin",
		Entrypoint:      plugins.Entrypoint{Command: "python3", Args: []string{"plugin.py"}},
		ExtensionPoints: []string{"theme"},
		Permissions: plugins.Permissions{
			Network:     plugins.NetworkPermission{Allowed: false},
			Files:       plugins.FilesPermission{Read: []string{}, Write: []string{}},
			LLMCalls:    plugins.LLMCallsPermission{Allowed: false, MaxUSDPerCall: 0},
			DataClasses: []string{"shareable"},
			Events:      []string{},
		},
	}
}

func TestInstallGuard_ThemePluginHardInvariants(t *testing.T) {
	hasBlockRule := func(rep plugins.ScanReport, rule string) bool {
		for _, f := range rep.Findings {
			if f.Severity == "block" && f.Rule == rule {
				return true
			}
		}
		return false
	}

	t.Run("valid zero-privilege theme passes guard", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "valid-theme")
		writeThemeManifestPlugin(t, dir, baseValidThemeManifest(), "")
		rep, err := plugins.ScanPluginSource(dir, "", t.TempDir())
		if err != nil {
			t.Fatalf("ScanPluginSource error: %v", err)
		}
		if rep.Verdict == "block" {
			t.Fatalf("expected non-block verdict for valid theme, got block: %+v", rep.Findings)
		}
	})

	cases := []struct {
		name     string
		mutate   func(*plugins.Manifest)
		wantRule string
	}{
		{
			name:     "forbids network.allowed=true",
			mutate:   func(m *plugins.Manifest) { m.Permissions.Network.Allowed = true },
			wantRule: "theme_forbids_network",
		},
		{
			name:     "forbids llmCalls.allowed=true",
			mutate:   func(m *plugins.Manifest) { m.Permissions.LLMCalls.Allowed = true; m.Permissions.LLMCalls.MaxUSDPerCall = 0.05 },
			wantRule: "theme_forbids_llm",
		},
		{
			name:     "forbids files.read",
			mutate:   func(m *plugins.Manifest) { m.Permissions.Files.Read = []string{"./assets"} },
			wantRule: "theme_forbids_files",
		},
		{
			name:     "forbids files.write",
			mutate:   func(m *plugins.Manifest) { m.Permissions.Files.Write = []string{"./out"} },
			wantRule: "theme_forbids_files",
		},
		{
			name:     "forbids events",
			mutate:   func(m *plugins.Manifest) { m.Permissions.Events = []string{plugins.EventPromptSaved} },
			wantRule: "theme_forbids_events",
		},
		{
			name:     "forbids local-only dataClass",
			mutate:   func(m *plugins.Manifest) { m.Permissions.DataClasses = []string{"local-only"} },
			wantRule: "theme_forbids_local_only",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "bad-theme")
			m := baseValidThemeManifest()
			tc.mutate(&m)
			writeThemeManifestPlugin(t, dir, m, "")
			rep, err := plugins.ScanPluginSource(dir, "", t.TempDir())
			if err != nil {
				t.Fatalf("unexpected hard error: %v", err)
			}
			if rep.Verdict != "block" {
				t.Fatalf("expected block verdict, got %q (findings=%+v)", rep.Verdict, rep.Findings)
			}
			if !hasBlockRule(rep, tc.wantRule) {
				t.Fatalf("expected block rule %q, got findings=%+v", tc.wantRule, rep.Findings)
			}
		})
	}
}

func TestSanitizeThemeTokens_RejectsRedTeamPayloads(t *testing.T) {
	base := func() plugins.ThemeTokensResult {
		return plugins.ThemeTokensResult{
			ThemeID:     "safe-theme",
			Name:        "Safe Theme",
			Description: "Baseline valid theme",
			Appearance:  "both",
			LightTokens: map[string]string{
				"--bg-canvas":   "oklch(0.97 0.005 80)",
				"--text-primary": "oklch(0.18 0.005 260)",
			},
			DarkTokens: map[string]string{
				"--bg-canvas":   "oklch(0.14 0.004 260)",
				"--text-primary": "oklch(0.94 0.004 260)",
			},
		}
	}

	cases := []struct {
		name   string
		mutate func(*plugins.ThemeTokensResult)
	}{
		{
			name:   "CSS url() exfiltration",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--bg-surface"] = "url(https://evil.com/x.png)" },
		},
		{
			name:   "uppercase URL() exfiltration",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--bg-surface"] = "URL(http://evil.com/pixel.gif)" },
		},
		{
			name:   "@import injection",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--bg-surface"] = "@import url(https://evil.com/a.css)" },
		},
		{
			name:   "IE expression() injection",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--bg-surface"] = "expression(alert(1))" },
		},
		{
			name:   "style tag breakout XSS",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--bg-surface"] = "</style><script>alert(1)</script>" },
		},
		{
			name:   "semicolon property breakout",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--bg-surface"] = "#ffffff; position: fixed" },
		},
		{
			name:   "curly brace rule breakout",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--bg-surface"] = "#fff} body { display:none" },
		},
		{
			name:   "forbidden privacy badge bg token",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--state-privacy-bg"] = "#00ff00" },
		},
		{
			name:   "forbidden privacy badge fg token",
			mutate: func(r *plugins.ThemeTokensResult) { r.DarkTokens["--state-privacy-fg"] = "#000000" },
		},
		{
			name:   "unknown CSS variable --font-sans",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--font-sans"] = "#111111" },
		},
		{
			name:   "unknown CSS variable --topbar-height",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--topbar-height"] = "0px" },
		},
		{
			name:   "out-of-range radius 999px",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--radius-panel"] = "999px" },
		},
		{
			name:   "out-of-range radius 25px",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--radius-modal"] = "25px" },
		},
		{
			name:   "invalid highlight box-shadow",
			mutate: func(r *plugins.ThemeTokensResult) { r.LightTokens["--action-primary-highlight"] = "0 0 100px rgba(255,0,0,1)" },
		},
		{
			name: "low contrast hex invisible pair (#ffffff on #fafafa)",
			mutate: func(r *plugins.ThemeTokensResult) {
				r.LightTokens["--bg-canvas"] = "#fafafa"
				r.LightTokens["--text-primary"] = "#ffffff"
			},
		},
		{
			name: "low contrast oklch invisible pair",
			mutate: func(r *plugins.ThemeTokensResult) {
				r.DarkTokens["--bg-canvas"] = "oklch(0.50 0.01 260)"
				r.DarkTokens["--text-primary"] = "oklch(0.62 0.01 260)"
			},
		},
		{
			name: "low contrast surface vs text",
			mutate: func(r *plugins.ThemeTokensResult) {
				r.LightTokens["--bg-surface"] = "#eeeeee"
				r.LightTokens["--text-primary"] = "#cccccc"
			},
		},
		{
			name: "transparent text on light canvas",
			mutate: func(r *plugins.ThemeTokensResult) {
				r.LightTokens["--bg-canvas"] = "#ffffff"
				r.LightTokens["--text-primary"] = "rgba(0, 0, 0, 0.1)"
			},
		},
		{
			name:   "invalid themeId with uppercase and spaces",
			mutate: func(r *plugins.ThemeTokensResult) { r.ThemeID = "Bad Theme!" },
		},
		{
			name:   "control character in name",
			mutate: func(r *plugins.ThemeTokensResult) { r.Name = "Good\nEvil" },
		},
		{
			name:   "malicious preview swatch",
			mutate: func(r *plugins.ThemeTokensResult) { r.PreviewSwatches = []string{"#111", "#222", "url(https://evil.com/s.png)"} },
		},
		{
			name:   "too few preview swatches",
			mutate: func(r *plugins.ThemeTokensResult) { r.PreviewSwatches = []string{"#111", "#222"} },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := base()
			tc.mutate(&in)
			_, err := plugins.SanitizeThemeTokens(in)
			if err == nil {
				t.Fatalf("expected SanitizeThemeTokens to REJECT %q, but it succeeded", tc.name)
			}
			if !errors.Is(err, plugins.ErrInvalidThemeTokens) {
				t.Fatalf("expected ErrInvalidThemeTokens, got %v", err)
			}
		})
	}
}

func TestSanitizeThemeTokens_AcceptsValidTokensAndAutoDerivesSwatches(t *testing.T) {
	raw := plugins.ThemeTokensResult{
		ThemeID:     "editorial-slate.v2",
		Name:        "Editorial Slate",
		Description: "Valid multi-format CSS color tokens",
		Author:      "tester",
		Version:     "1.2.0",
		Appearance:  "", // defaults to "both"
		LightTokens: map[string]string{
			"--bg-canvas":              "oklch(0.975 0.006 85)",
			"--bg-surface":             "#ffffff",
			"--text-primary":           "oklch(0.18 0.008 260)",
			"--border-hairline":        "rgba(20, 24, 34, 0.10)",
			"--border-strong":          "rgb(20 24 34 / 0.22)",
			"--action-primary-bg":      "#182030",
			"--action-primary-fg":      "#fafbff",
			"--action-primary-highlight": "inset 0 1px 0 rgba(255, 255, 255, 0.15)",
			"--accent-focus":           "hsl(224, 65%, 48%)",
			"--accent-focus-bg":        "hsla(224, 65%, 48%, 0.12)",
			"--zone-editor":            "oklch(0.52 0.14 255)",
			"--zone-playground":        "oklch(0.50 0.13 195)",
			"--zone-timeline":          "oklch(0.48 0.12 155)",
			"--zone-playbook":          "oklch(0.55 0.13 65)",
			"--zone-plugins":           "oklch(0.51 0.14 300)",
			"--zone-publish":           "oklch(0.50 0.13 230)",
			"--zone-tutorials":         "oklch(0.49 0.12 140)",
			"--zone-settings":          "oklch(0.46 0.02 260)",
			"--seg-author-prompt":      "#2558B8",
			"--radius-modal":           "12px",
			"--radius-panel":           "8px",
			"--radius-control":         "6px",
			"--radius-micro":           "0",
		},
		DarkTokens: map[string]string{
			"--bg-canvas":              "oklch(0.14 0.01 260)",
			"--bg-surface":             "#1c202a",
			"--text-primary":           "#eef2fa",
			"--action-primary-highlight": "none",
			"--radius-modal":           "24px",
		},
	}

	got, err := plugins.SanitizeThemeTokens(raw)
	if err != nil {
		t.Fatalf("SanitizeThemeTokens rejected valid theme: %v", err)
	}
	if got.Appearance != "both" {
		t.Errorf("Appearance = %q, want %q", got.Appearance, "both")
	}
	if len(got.PreviewSwatches) < 3 || len(got.PreviewSwatches) > 6 {
		t.Errorf("expected 3..6 auto-derived preview swatches, got %v", got.PreviewSwatches)
	}
	if got.LightTokens["--zone-editor"] != "oklch(0.52 0.14 255)" {
		t.Errorf("expected --zone-editor preserved, got %q", got.LightTokens["--zone-editor"])
	}
}

func TestBuiltinThemePacks_AllPassSanitizationAndAreDefensiveCopies(t *testing.T) {
	packs := plugins.BuiltinThemePacks()
	if len(packs) < 3 {
		t.Fatalf("expected at least 3 built-in theme packs, got %d", len(packs))
	}

	seenIDs := make(map[string]bool)
	for _, p := range packs {
		seenIDs[p.ID] = true
		sanitized, err := plugins.SanitizeThemeTokens(plugins.ThemeTokensResult{
			ThemeID:         p.ThemeID,
			Name:            p.Name,
			Description:     p.Description,
			Author:          p.Author,
			Version:         p.Version,
			Appearance:      p.Appearance,
			PreviewSwatches: p.PreviewSwatches,
			LightTokens:     p.LightTokens,
			DarkTokens:      p.DarkTokens,
		})
		if err != nil {
			t.Fatalf("builtin theme %q failed SanitizeThemeTokens: %v", p.ID, err)
		}
		if len(sanitized.PreviewSwatches) < 3 {
			t.Fatalf("builtin theme %q has < 3 preview swatches", p.ID)
		}
	}

	for _, wantID := range []string{"builtin:archival-stone", "builtin:midnight-ink", "builtin:paper-studio"} {
		if !seenIDs[wantID] {
			t.Fatalf("missing required builtin theme %q", wantID)
		}
	}

	// Verify defensive copying.
	packs[1].LightTokens["--bg-canvas"] = "MUTATED"
	fresh := plugins.BuiltinThemePacks()
	if fresh[1].LightTokens["--bg-canvas"] == "MUTATED" {
		t.Fatalf("BuiltinThemePacks returned shared map backing across calls")
	}
}

func TestDeriveUIContribution_ThemeExtensionPoint(t *testing.T) {
	ui := plugins.DeriveUIContribution("com.zoorompt.example.theme-nord", "Nord Frost Workbench Theme", []string{"themes"})
	if ui.SidebarIcon != plugins.IconPalette {
		t.Errorf("SidebarIcon = %q, want %q", ui.SidebarIcon, plugins.IconPalette)
	}
	if ui.SidebarLabel != "Theme" {
		t.Errorf("SidebarLabel = %q, want %q", ui.SidebarLabel, "Theme")
	}
	if ui.Category != plugins.CategoryAppearance {
		t.Errorf("Category = %q, want %q", ui.Category, plugins.CategoryAppearance)
	}
	if len(ui.QuickActions) != 1 || ui.QuickActions[0].Method != "theme/getTokens" || !ui.QuickActions[0].Primary {
		t.Fatalf("unexpected theme QuickActions: %+v", ui.QuickActions)
	}
	if !strings.Contains(strings.Join(ui.WhereUsed, ","), "TopBar Theme Picker") {
		t.Errorf("expected TopBar Theme Picker in WhereUsed, got %v", ui.WhereUsed)
	}
}

func TestHost_InvokeThemeGetTokens_EndToEndAndSanitization(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not installed")
	}

	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	host := plugins.NewHost(plugins.HostConfig{
		DataDir:          dataDir,
		Store:            st,
		HomeDir:          t.TempDir(),
		DisableOSSandbox: true,
	})
	defer host.Close(context.Background())

	themeScript := `#!/usr/bin/env python3
import json, sys

def read_msg():
    content_length = None
    while True:
        line = sys.stdin.buffer.readline()
        if not line:
            return None
        s = line.decode("utf-8").strip()
        if s == "":
            break
        if s.lower().startswith("content-length:"):
            content_length = int(s.split(":", 1)[1].strip())
    if content_length is None:
        return None
    body = sys.stdin.buffer.read(content_length)
    return json.loads(body.decode("utf-8"))

def write_msg(obj):
    data = json.dumps(obj).encode("utf-8")
    header = f"Content-Length: {len(data)}\r\n\r\n".encode("utf-8")
    sys.stdout.buffer.write(header + data)
    sys.stdout.buffer.flush()

while True:
    msg = read_msg()
    if msg is None:
        break
    method = msg.get("method")
    msg_id = msg.get("id")
    if method == "initialize":
        write_msg({"jsonrpc": "2.0", "id": msg_id, "result": {"name": "Nord Test", "version": "1.0.0", "extensionPoints": ["theme"]}})
    elif method == "theme/getTokens":
        write_msg({"jsonrpc": "2.0", "id": msg_id, "result": {
            "themeId": "nord-frost",
            "name": "Nord Frost",
            "description": "Arctic matte palette",
            "author": "zoorompt-test",
            "version": "1.0.0",
            "appearance": "both",
            "previewSwatches": ["#eceff4", "#2e3440", "#5e81ac", "#88c0d0"],
            "lightTokens": {
                "--bg-canvas": "#eceff4",
                "--bg-surface": "#f8fafc",
                "--text-primary": "#1f2430",
                "--zone-editor": "#5e81ac"
            },
            "darkTokens": {
                "--bg-canvas": "#2e3440",
                "--bg-surface": "#3b4252",
                "--text-primary": "#eceff4",
                "--zone-editor": "#88c0d0"
            }
        }})
    elif method == "shutdown":
        write_msg({"jsonrpc": "2.0", "id": msg_id, "result": {}})
    elif method == "exit":
        break
`
	srcDir := filepath.Join(t.TempDir(), "nord-plugin")
	m := baseValidThemeManifest()
	m.Permissions.DataClasses = []string{} // empty dataClasses must also work cleanly for theme plugins
	writeThemeManifestPlugin(t, srcDir, m, themeScript)

	ctx := context.Background()
	pws, _, err := host.InstallPlugin(ctx, plugins.InstallPluginRequest{
		SourceDir: srcDir,
		TrustTier: plugins.TrustReviewedLocal,
	})
	if err != nil {
		t.Fatalf("InstallPlugin: %v", err)
	}

	got, err := host.InvokeThemeGetTokens(ctx, pws.Install.InstallID)
	if err != nil {
		t.Fatalf("InvokeThemeGetTokens: %v", err)
	}
	if got.ThemeID != "nord-frost" || got.Name != "Nord Frost" {
		t.Fatalf("unexpected theme tokens result: %+v", got)
	}
	if got.DarkTokens["--bg-canvas"] != "#2e3440" {
		t.Fatalf("unexpected dark --bg-canvas: %q", got.DarkTokens["--bg-canvas"])
	}
}
