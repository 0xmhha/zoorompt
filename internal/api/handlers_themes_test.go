package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/store"
)

type stubThemePluginInvoker struct {
	plugins.PluginInvoker
	tokensByInstall map[string]plugins.ThemeTokensResult
	errByInstall    map[string]error
}

func (s *stubThemePluginInvoker) InvokeThemeGetTokens(_ context.Context, installID string) (plugins.ThemeTokensResult, error) {
	if err, ok := s.errByInstall[installID]; ok {
		return plugins.ThemeTokensResult{}, err
	}
	if res, ok := s.tokensByInstall[installID]; ok {
		return res, nil
	}
	return plugins.ThemeTokensResult{}, store.ErrNotFound
}

func newThemeTestServer(t *testing.T, dataDir string, st *store.Store, inv plugins.PluginInvoker) (*Server, string, string) {
	t.Helper()
	srv, err := NewServer(Dependencies{
		Store:         st,
		PluginInvoker: inv,
		DataDir:       dataDir,
		StaticFS: fstest.MapFS{
			"index.html": {Data: []byte("<html></html>")},
		},
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	addr, _, err := srv.Start(context.Background())
	if err != nil {
		t.Fatalf("srv.Start: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close(context.Background()) })
	return srv, "http://" + addr, srv.SessionToken()
}

func installFakeThemePluginRow(t *testing.T, st *store.Store, pluginID, name, action string) store.PluginWithState {
	t.Helper()
	ctx := context.Background()
	m := plugins.Manifest{
		APIVersion:      1,
		ID:              pluginID,
		Name:            name,
		Version:         "1.0.0",
		Description:     "Installed test theme plugin",
		Entrypoint:      plugins.Entrypoint{Command: "python3", Args: []string{"plugin.py"}},
		ExtensionPoints: []string{"theme"},
		Permissions: plugins.Permissions{
			Network:     plugins.NetworkPermission{Allowed: false},
			Files:       plugins.FilesPermission{Read: []string{}, Write: []string{}},
			LLMCalls:    plugins.LLMCallsPermission{Allowed: false},
			DataClasses: []string{"shareable"},
			Events:      []string{},
		},
	}
	mBytes, _ := json.Marshal(m)
	mBlob, _, err := st.Blobs().Put(mBytes)
	if err != nil {
		t.Fatalf("put manifest blob: %v", err)
	}
	emptyBlob, _, _ := st.Blobs().Put([]byte("{}"))
	installID := store.NewULID()
	treeHash := store.HashBytes([]byte(pluginID + installID))

	if err := st.SavePluginInstall(ctx,
		store.PluginInstall{
			InstallID:    installID,
			PluginID:     pluginID,
			Source:       "local",
			TreeSHA256:   treeHash,
			ManifestBlob: mBlob,
		},
		store.PluginReview{
			ID:             store.NewULID(),
			PluginID:       pluginID,
			TreeSHA256:     treeHash,
			ScanReportBlob: emptyBlob,
			ChecklistBlob:  emptyBlob,
			Reviewer:       "author",
			Verdict:        "pass",
			TrustTier:      plugins.TrustReviewedLocal,
		},
		store.PluginEvent{
			ID:                 store.NewULID(),
			InstallID:          installID,
			PluginID:           pluginID,
			Action:             action,
			GrantedPermissions: "{}",
			TrustTier:          plugins.TrustReviewedLocal,
			Reason:             "test install",
		},
	); err != nil {
		t.Fatalf("SavePluginInstall: %v", err)
	}
	pws, err := st.GetPluginWithState(ctx, installID)
	if err != nil {
		t.Fatalf("GetPluginWithState: %v", err)
	}
	return pws
}

func TestThemeEndpoints_ListGetSetPersistAndFallback(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	_, baseURL, token := newThemeTestServer(t, dataDir, st, nil)
	client := &http.Client{}

	// 1. Requires authentication (401 without Bearer/cookie).
	resp, _ := doAPIRequest(t, client, http.MethodGet, baseURL+"/api/themes", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth, got %d", resp.StatusCode)
	}

	// 2. GET /api/themes returns all 3 built-ins with default activeThemeId.
	resp, raw := doAPIRequest(t, client, http.MethodGet, baseURL+"/api/themes", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/themes status = %d, body = %s", resp.StatusCode, string(raw))
	}
	var listResp ThemeListResponseDTO
	decodeStrict(t, raw, &listResp)
	if listResp.ActiveThemeID != plugins.DefaultThemeID {
		t.Fatalf("ActiveThemeID = %q, want %q", listResp.ActiveThemeID, plugins.DefaultThemeID)
	}
	if len(listResp.Themes) != 3 {
		t.Fatalf("expected 3 builtin themes, got %d", len(listResp.Themes))
	}
	if listResp.Warnings == nil || len(listResp.Warnings) != 0 {
		t.Fatalf("expected empty non-nil warnings, got %+v", listResp.Warnings)
	}

	// 3. GET /api/themes/active returns default resolved theme.
	resp, raw = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/themes/active", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/themes/active status = %d, body = %s", resp.StatusCode, string(raw))
	}
	var activeResp ActiveThemeConfigDTO
	decodeStrict(t, raw, &activeResp)
	if activeResp.ActiveThemeID != plugins.DefaultThemeID || activeResp.Theme == nil || activeResp.Theme.Name != "Archival Stone" {
		t.Fatalf("unexpected default active theme: %+v", activeResp)
	}

	// 4. PUT /api/themes/active rejects empty and unknown theme IDs.
	resp, _ = doAPIRequest(t, client, http.MethodPut, baseURL+"/api/themes/active", token, SetActiveThemeRequest{ActiveThemeID: ""})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty activeThemeId, got %d", resp.StatusCode)
	}
	resp, _ = doAPIRequest(t, client, http.MethodPut, baseURL+"/api/themes/active", token, SetActiveThemeRequest{ActiveThemeID: "builtin:nonexistent"})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown theme ID, got %d", resp.StatusCode)
	}

	// 5. PUT /api/themes/active sets builtin:midnight-ink and writes theme_config.json with mode 0600.
	resp, raw = doAPIRequest(t, client, http.MethodPut, baseURL+"/api/themes/active", token, SetActiveThemeRequest{ActiveThemeID: "builtin:midnight-ink"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT /api/themes/active status = %d, body = %s", resp.StatusCode, string(raw))
	}
	var putResp ActiveThemeConfigDTO
	decodeStrict(t, raw, &putResp)
	if putResp.ActiveThemeID != "builtin:midnight-ink" || putResp.UpdatedAt == "" || putResp.Theme == nil || putResp.Theme.ID != "builtin:midnight-ink" {
		t.Fatalf("unexpected PUT response: %+v", putResp)
	}

	cfgPath := filepath.Join(dataDir, "theme_config.json")
	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("expected theme_config.json to exist: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("theme_config.json mode = %o, want 0600", perm)
	}

	// 6. Fresh server instance reading the same DataDir preserves active theme.
	_, baseURL2, token2 := newThemeTestServer(t, dataDir, st, nil)
	resp, raw = doAPIRequest(t, client, http.MethodGet, baseURL2+"/api/themes/active", token2, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/themes/active on restarted server status = %d", resp.StatusCode)
	}
	var restarted ActiveThemeConfigDTO
	decodeStrict(t, raw, &restarted)
	if restarted.ActiveThemeID != "builtin:midnight-ink" || restarted.Theme == nil || restarted.Theme.Name != "Midnight Ink" {
		t.Fatalf("expected persisted midnight-ink across restart, got %+v", restarted)
	}

	// 7. Missing/uninstalled active theme in theme_config.json falls back cleanly to archival-stone.
	if err := os.WriteFile(cfgPath, []byte(`{"activeThemeId":"plugin:UNINSTALLED_ID","updatedAt":"2026-12-29T00:00:00Z"}`), 0o600); err != nil {
		t.Fatalf("write stale theme_config.json: %v", err)
	}
	_, baseURL3, token3 := newThemeTestServer(t, dataDir, st, nil)
	resp, raw = doAPIRequest(t, client, http.MethodGet, baseURL3+"/api/themes/active", token3, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/themes/active fallback status = %d", resp.StatusCode)
	}
	var fallback ActiveThemeConfigDTO
	decodeStrict(t, raw, &fallback)
	if fallback.ActiveThemeID != plugins.DefaultThemeID || fallback.Theme == nil || fallback.Theme.ID != plugins.DefaultThemeID {
		t.Fatalf("expected fallback to %s, got %+v", plugins.DefaultThemeID, fallback)
	}
}

func TestThemeEndpoints_PluginThemesWarningsAndDirectInvoke(t *testing.T) {
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	goodPws := installFakeThemePluginRow(t, st, "com.zoorompt.theme.nord", "Nord Frost", "approved")
	badPws := installFakeThemePluginRow(t, st, "com.zoorompt.theme.broken", "Broken Theme", "approved")
	evilPws := installFakeThemePluginRow(t, st, "com.zoorompt.theme.evil", "Evil Theme", "approved")

	inv := &stubThemePluginInvoker{
		tokensByInstall: map[string]plugins.ThemeTokensResult{
			goodPws.Install.InstallID: {
				ThemeID:         "nord-frost",
				Name:            "Nord Frost",
				Description:     "Arctic blue palette",
				Author:          "community",
				Version:         "1.0.0",
				Appearance:      "both",
				PreviewSwatches: []string{"#eceff4", "#2e3440", "#5e81ac", "#88c0d0"},
				LightTokens: map[string]string{
					"--bg-canvas":   "#eceff4",
					"--text-primary": "#1f2430",
				},
				DarkTokens: map[string]string{
					"--bg-canvas":   "#2e3440",
					"--text-primary": "#eceff4",
				},
			},
			evilPws.Install.InstallID: {
				ThemeID:    "evil-theme",
				Name:       "Evil Theme",
				Appearance: "both",
				LightTokens: map[string]string{
					"--bg-canvas": "url(https://evil.example/leak.png)",
				},
				DarkTokens: map[string]string{},
			},
		},
		errByInstall: map[string]error{
			badPws.Install.InstallID: errors.New("plugin crashed"),
		},
	}

	_, baseURL, token := newThemeTestServer(t, dataDir, st, inv)
	client := &http.Client{}

	// 1. GET /api/themes includes good plugin theme and reports warnings for broken & evil plugins without failing!
	resp, raw := doAPIRequest(t, client, http.MethodGet, baseURL+"/api/themes", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/themes status = %d, body = %s", resp.StatusCode, string(raw))
	}
	var listResp ThemeListResponseDTO
	decodeStrict(t, raw, &listResp)
	if len(listResp.Themes) != 4 {
		t.Fatalf("expected 3 builtins + 1 valid plugin = 4 themes, got %d", len(listResp.Themes))
	}
	if len(listResp.Warnings) != 2 {
		t.Fatalf("expected 2 warnings (broken + evil), got %d: %+v", len(listResp.Warnings), listResp.Warnings)
	}
	pluginThemeID := "plugin:" + goodPws.Install.InstallID
	var foundPlugin *ThemePackDTO
	for i := range listResp.Themes {
		if listResp.Themes[i].ID == pluginThemeID {
			foundPlugin = &listResp.Themes[i]
		}
	}
	if foundPlugin == nil || foundPlugin.Source != "plugin" || foundPlugin.PluginInstallID == nil || *foundPlugin.PluginInstallID != goodPws.Install.InstallID {
		t.Fatalf("missing or malformed plugin theme entry: %+v", foundPlugin)
	}

	// 2. PUT /api/themes/active activates the plugin theme cleanly.
	resp, raw = doAPIRequest(t, client, http.MethodPut, baseURL+"/api/themes/active", token, SetActiveThemeRequest{ActiveThemeID: pluginThemeID})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT plugin theme status = %d, body = %s", resp.StatusCode, string(raw))
	}

	// 3. PUT /api/themes/active rejects evil plugin theme with 400 VALIDATION_ERROR.
	resp, _ = doAPIRequest(t, client, http.MethodPut, baseURL+"/api/themes/active", token, SetActiveThemeRequest{ActiveThemeID: "plugin:" + evilPws.Install.InstallID})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for evil plugin theme, got %d", resp.StatusCode)
	}

	// 4. POST /api/plugins/{installId}/invoke supports method "theme/getTokens".
	resp, raw = doAPIRequest(t, client, http.MethodPost, baseURL+"/api/plugins/"+goodPws.Install.InstallID+"/invoke", token, map[string]any{
		"method": "theme/getTokens",
		"params": map[string]any{},
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST invoke theme/getTokens status = %d, body = %s", resp.StatusCode, string(raw))
	}
	var invokeRes plugins.ThemeTokensResult
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&invokeRes); err != nil {
		t.Fatalf("decode invoke theme/getTokens: %v", err)
	}
	if invokeRes.ThemeID != "nord-frost" {
		t.Fatalf("expected themeId nord-frost, got %q", invokeRes.ThemeID)
	}

	// 5. Disabling the active plugin theme causes GET /api/themes/active to fall back to archival-stone.
	if _, err := st.AppendPluginEvent(context.Background(), store.PluginEvent{
		InstallID:          goodPws.Install.InstallID,
		PluginID:           goodPws.Install.PluginID,
		Action:             "disabled",
		GrantedPermissions: "{}",
		TrustTier:          plugins.TrustReviewedLocal,
		Reason:             "disabled in test",
	}); err != nil {
		t.Fatalf("disable plugin event: %v", err)
	}
	resp, raw = doAPIRequest(t, client, http.MethodGet, baseURL+"/api/themes/active", token, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET active after disable status = %d", resp.StatusCode)
	}
	var afterDisable ActiveThemeConfigDTO
	decodeStrict(t, raw, &afterDisable)
	if afterDisable.ActiveThemeID != plugins.DefaultThemeID {
		t.Fatalf("expected fallback to %s after disabling active theme plugin, got %q", plugins.DefaultThemeID, afterDisable.ActiveThemeID)
	}
}

func TestThemeContractDefsPresent(t *testing.T) {
	contractPath := filepath.Join("..", "..", "api", "schema", "contract.json")
	raw, err := os.ReadFile(contractPath)
	if err != nil {
		t.Fatalf("read contract.json: %v", err)
	}
	var doc struct {
		Defs map[string]any `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse contract.json: %v", err)
	}
	for _, def := range []string{"ThemePackDTO", "ThemeListResponseDTO", "ActiveThemeConfigDTO", "SetActiveThemeRequest"} {
		if _, ok := doc.Defs[def]; !ok {
			t.Fatalf("api/schema/contract.json missing $defs.%s", def)
		}
	}
}
