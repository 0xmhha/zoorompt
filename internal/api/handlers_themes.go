package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/store"
)

type persistedThemeConfig struct {
	ActiveThemeID string `json:"activeThemeId"`
	UpdatedAt     string `json:"updatedAt"`
}

func (s *Server) themeInvoker() plugins.ThemePluginInvoker {
	if s.deps.Plugins != nil {
		return s.deps.Plugins
	}
	if s.deps.PluginInvoker != nil {
		if ti, ok := s.deps.PluginInvoker.(plugins.ThemePluginInvoker); ok {
			return ti
		}
	}
	return nil
}

func (s *Server) loadThemeConfig() persistedThemeConfig {
	s.cfgMu.RLock()
	if s.themeCfg != nil && strings.TrimSpace(s.themeCfg.ActiveThemeID) != "" {
		cp := *s.themeCfg
		s.cfgMu.RUnlock()
		return cp
	}
	s.cfgMu.RUnlock()

	if strings.TrimSpace(s.deps.DataDir) != "" {
		if raw, err := os.ReadFile(filepath.Join(s.deps.DataDir, "theme_config.json")); err == nil {
			var cfg persistedThemeConfig
			if json.Unmarshal(raw, &cfg) == nil && strings.TrimSpace(cfg.ActiveThemeID) != "" {
				s.cfgMu.Lock()
				s.themeCfg = &cfg
				s.cfgMu.Unlock()
				return cfg
			}
		}
	}

	return persistedThemeConfig{
		ActiveThemeID: plugins.DefaultThemeID,
		UpdatedAt:     "",
	}
}

func (s *Server) saveThemeConfig(cfg persistedThemeConfig) error {
	if strings.TrimSpace(s.deps.DataDir) != "" {
		raw, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}
		if err := osx.WriteFileAtomic0600(filepath.Join(s.deps.DataDir, "theme_config.json"), raw); err != nil {
			return err
		}
	}
	s.cfgMu.Lock()
	cp := cfg
	s.themeCfg = &cp
	s.cfgMu.Unlock()
	return nil
}

func themePackToDTO(pack plugins.ThemePack) ThemePackDTO {
	light := pack.LightTokens
	if light == nil {
		light = map[string]string{}
	}
	dark := pack.DarkTokens
	if dark == nil {
		dark = map[string]string{}
	}
	swatches := pack.PreviewSwatches
	if swatches == nil {
		swatches = []string{}
	}
	return ThemePackDTO{
		ID:              pack.ID,
		Source:          pack.Source,
		PluginInstallID: pack.PluginInstallID,
		PluginID:        pack.PluginID,
		Name:            pack.Name,
		Description:     pack.Description,
		Author:          pack.Author,
		Version:         pack.Version,
		Appearance:      pack.Appearance,
		PreviewSwatches: swatches,
		LightTokens:     light,
		DarkTokens:      dark,
	}
}

func builtinThemeDTOByID(id string) (ThemePackDTO, bool) {
	for _, pack := range plugins.BuiltinThemePacks() {
		if pack.ID == id {
			return themePackToDTO(pack), true
		}
	}
	return ThemePackDTO{}, false
}

func defaultThemeDTO() ThemePackDTO {
	if dto, ok := builtinThemeDTOByID(plugins.DefaultThemeID); ok {
		return dto
	}
	packs := plugins.BuiltinThemePacks()
	return themePackToDTO(packs[0])
}

func isActivePluginState(action string) bool {
	return action == "approved" || action == "upgraded" || action == "reenabled"
}

func (s *Server) loadPluginManifestForTheme(pws store.PluginWithState) (plugins.Manifest, bool) {
	if s.deps.Store == nil || pws.Install.ManifestBlob == "" {
		return plugins.Manifest{}, false
	}
	raw, err := s.deps.Store.Blobs().Get(pws.Install.ManifestBlob)
	if err != nil {
		return plugins.Manifest{}, false
	}
	var m plugins.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return plugins.Manifest{}, false
	}
	m.Normalize()
	for _, ep := range m.ExtensionPoints {
		if ep == plugins.ExtTheme {
			return m, true
		}
	}
	return plugins.Manifest{}, false
}

func (s *Server) buildPluginThemeDTO(ctx context.Context, inv plugins.ThemePluginInvoker, pws store.PluginWithState, manifest plugins.Manifest) (ThemePackDTO, error) {
	toks, err := inv.InvokeThemeGetTokens(ctx, pws.Install.InstallID)
	if err != nil {
		return ThemePackDTO{}, err
	}
	sanitized, err := plugins.SanitizeThemeTokens(toks)
	if err != nil {
		return ThemePackDTO{}, err
	}

	installID := pws.Install.InstallID
	pluginID := pws.Install.PluginID
	name := sanitized.Name
	if name == "" {
		name = manifest.Name
	}
	if name == "" {
		name = pluginID
	}
	desc := sanitized.Description
	if desc == "" {
		desc = manifest.Description
	}
	author := sanitized.Author
	if author == "" && manifest.Publisher != nil && strings.TrimSpace(*manifest.Publisher) != "" {
		author = strings.TrimSpace(*manifest.Publisher)
	}
	if author == "" {
		author = "plugin"
	}
	version := sanitized.Version
	if version == "" {
		version = manifest.Version
	}
	if version == "" {
		version = "1.0.0"
	}

	return ThemePackDTO{
		ID:              "plugin:" + installID,
		Source:          "plugin",
		PluginInstallID: &installID,
		PluginID:        &pluginID,
		Name:            name,
		Description:     desc,
		Author:          author,
		Version:         version,
		Appearance:      sanitized.Appearance,
		PreviewSwatches: sanitized.PreviewSwatches,
		LightTokens:     sanitized.LightTokens,
		DarkTokens:      sanitized.DarkTokens,
	}, nil
}

func (s *Server) collectThemes(ctx context.Context) ([]ThemePackDTO, []string) {
	builtins := plugins.BuiltinThemePacks()
	themes := make([]ThemePackDTO, 0, len(builtins))
	for _, pack := range builtins {
		themes = append(themes, themePackToDTO(pack))
	}
	warnings := make([]string, 0)

	inv := s.themeInvoker()
	if s.deps.Store == nil || inv == nil {
		return themes, warnings
	}

	list, err := s.deps.Store.ListPluginsWithState(ctx)
	if err != nil {
		warnings = append(warnings, fmt.Sprintf("failed to list installed plugins for themes: %v", err))
		return themes, warnings
	}

	for _, pws := range list {
		if !isActivePluginState(pws.Action) {
			continue
		}
		manifest, isTheme := s.loadPluginManifestForTheme(pws)
		if !isTheme {
			continue
		}
		dto, err := s.buildPluginThemeDTO(ctx, inv, pws, manifest)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("theme plugin %s (%s) unavailable: %v", pws.Install.PluginID, pws.Install.InstallID, err))
			continue
		}
		themes = append(themes, dto)
	}

	return themes, warnings
}

func (s *Server) resolveExactTheme(ctx context.Context, themeID string) (ThemePackDTO, error) {
	if strings.HasPrefix(themeID, "builtin:") {
		if dto, ok := builtinThemeDTOByID(themeID); ok {
			return dto, nil
		}
		return ThemePackDTO{}, store.ErrNotFound
	}
	if strings.HasPrefix(themeID, "plugin:") {
		installID := strings.TrimPrefix(themeID, "plugin:")
		if installID == "" || s.deps.Store == nil {
			return ThemePackDTO{}, store.ErrNotFound
		}
		inv := s.themeInvoker()
		if inv == nil {
			return ThemePackDTO{}, store.ErrNotFound
		}
		pws, err := s.deps.Store.GetPluginWithState(ctx, installID)
		if err != nil {
			return ThemePackDTO{}, store.ErrNotFound
		}
		if !isActivePluginState(pws.Action) {
			return ThemePackDTO{}, store.ErrNotFound
		}
		manifest, isTheme := s.loadPluginManifestForTheme(pws)
		if !isTheme {
			return ThemePackDTO{}, store.ErrNotFound
		}
		return s.buildPluginThemeDTO(ctx, inv, pws, manifest)
	}
	return ThemePackDTO{}, store.ErrNotFound
}

// GET /api/themes
func (s *Server) handleListThemes(w http.ResponseWriter, r *http.Request) {
	themes, warnings := s.collectThemes(r.Context())
	cfg := s.loadThemeConfig()

	activeID := cfg.ActiveThemeID
	found := false
	for _, th := range themes {
		if th.ID == activeID {
			found = true
			break
		}
	}
	if !found {
		if activeID != "" && activeID != plugins.DefaultThemeID {
			warnings = append(warnings, fmt.Sprintf("configured active theme %q is no longer available; falling back to %s", activeID, plugins.DefaultThemeID))
		}
		activeID = plugins.DefaultThemeID
	}

	writeJSON(w, http.StatusOK, ThemeListResponseDTO{
		ActiveThemeID: activeID,
		Themes:        themes,
		Warnings:      warnings,
	})
}

// GET /api/themes/active
func (s *Server) handleGetActiveTheme(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadThemeConfig()
	resolved, err := s.resolveExactTheme(r.Context(), cfg.ActiveThemeID)
	if err != nil {
		def := defaultThemeDTO()
		writeJSON(w, http.StatusOK, ActiveThemeConfigDTO{
			ActiveThemeID: def.ID,
			UpdatedAt:     cfg.UpdatedAt,
			Theme:         &def,
		})
		return
	}

	writeJSON(w, http.StatusOK, ActiveThemeConfigDTO{
		ActiveThemeID: resolved.ID,
		UpdatedAt:     cfg.UpdatedAt,
		Theme:         &resolved,
	})
}

// PUT /api/themes/active
func (s *Server) handleSetActiveTheme(w http.ResponseWriter, r *http.Request) {
	var req SetActiveThemeRequest
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid theme selection payload: "+err.Error(), nil)
		return
	}
	req.ActiveThemeID = strings.TrimSpace(req.ActiveThemeID)
	if req.ActiveThemeID == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "activeThemeId is required", nil)
		return
	}

	resolved, err := s.resolveExactTheme(r.Context(), req.ActiveThemeID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, r, http.StatusNotFound, CodeNotFound, fmt.Sprintf("theme %q not found or inactive", req.ActiveThemeID), map[string]any{
				"activeThemeId": req.ActiveThemeID,
			})
			return
		}
		if errors.Is(err, plugins.ErrInvalidThemeTokens) {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, err.Error(), map[string]any{
				"activeThemeId": req.ActiveThemeID,
			})
			return
		}
		mapDomainError(w, r, err)
		return
	}

	now := s.clock().UTC().Format(time.RFC3339)
	if err := s.saveThemeConfig(persistedThemeConfig{
		ActiveThemeID: resolved.ID,
		UpdatedAt:     now,
	}); err != nil {
		writeError(w, r, http.StatusInternalServerError, CodeInternalError, "failed to persist theme config: "+err.Error(), nil)
		return
	}

	writeJSON(w, http.StatusOK, ActiveThemeConfigDTO{
		ActiveThemeID: resolved.ID,
		UpdatedAt:     now,
		Theme:         &resolved,
	})
}
