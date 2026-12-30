// Package manager provides the unified AgentManager facade composing config.Store,
// client.Manager, and api.Manager as the single entry point for all AI Agent Client
// and LLM Model API operations (configuration, discovery, live verification,
// workspace validation, direct completion, and isolated CLI execution).
package manager

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	agentapi "github.com/0xmhha/zoorompt/internal/agent/api"
	"github.com/0xmhha/zoorompt/internal/agent/client"
	"github.com/0xmhha/zoorompt/internal/agent/config"
	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
)

// Options configures a new AgentManager instance.
type Options struct {
	DataDir string
	Runners *runners.Registry
	Gate    *egress.Gate
	Secrets *secrets.Store
	Clock   func() time.Time

	// Optional overrides for unit testing (when nil, constructed via canonical defaults).
	ConfigStore   *config.Store
	ClientManager *client.Manager
	APIManager    *agentapi.Manager
}

// ListProvidersOptions filters the items returned by ListProviders.
type ListProvidersOptions struct {
	Category     contracts.Category
	VerifiedOnly bool
}

// ProviderListResponse is the unified wire-friendly response returned by ListProviders.
type ProviderListResponse struct {
	Items         []contracts.ProviderStatusView `json:"items"`
	Config        config.AgentConfig             `json:"config"`
	VerifiedCount int                            `json:"verifiedCount"`
	ClientCount   int                            `json:"clientCount"`
	APICount      int                            `json:"apiCount"`
}

// TestConnectionRequest configures a live round-trip connection test against a provider.
type TestConnectionRequest struct {
	ProviderID      string `json:"providerId"`
	Model           string `json:"model,omitempty"`
	Effort          string `json:"effort,omitempty"`
	BinaryPath      string `json:"binaryPath,omitempty"`
	ClientConfigDir string `json:"clientConfigDir,omitempty"`
	BaseURL         string `json:"baseUrl,omitempty"`
	EndpointMode    string `json:"endpointMode,omitempty"`
	WorkspaceDir    string `json:"workspaceDir,omitempty"`
}

// ResolvedTarget describes the active default provider/model selected for execution.
type ResolvedTarget struct {
	ProviderID string             `json:"providerId"`
	Category   contracts.Category `json:"category"`
	Model      string             `json:"model"`
	Effort     string             `json:"effort"`
	Verified   bool               `json:"verified"`
}

// AgentManager is the unified single entry point composing config.Store, client.Manager,
// and api.Manager across all AI Agent Clients and LLM Model API Providers.
type AgentManager struct {
	mu          sync.Mutex
	configStore *config.Store
	clientMgr   *client.Manager
	apiMgr      *agentapi.Manager
	secrets     *secrets.Store
	clock       func() time.Time
}

// New constructs an AgentManager, applying any persisted CLI binary overrides to
// ClientManager immediately on startup.
func New(opts Options) *AgentManager {
	clock := opts.Clock
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}

	cfgStore := opts.ConfigStore
	if cfgStore == nil {
		cfgStore = config.NewStore(opts.DataDir, clock)
	}

	cliMgr := opts.ClientManager
	if cliMgr == nil {
		cliMgr = client.NewManager(opts.Runners)
	}

	apiMgr := opts.APIManager
	if apiMgr == nil {
		apiMgr = agentapi.NewManager(agentapi.ManagerConfig{
			Registry: opts.Runners,
			Gate:     opts.Gate,
			Secrets:  opts.Secrets,
		})
	}

	m := &AgentManager{
		configStore: cfgStore,
		clientMgr:   cliMgr,
		apiMgr:      apiMgr,
		secrets:     opts.Secrets,
		clock:       clock,
	}

	// Apply any persisted CLI binary overrides immediately so runners reflect saved config.
	cfg := m.configStore.Load()
	m.applyBinaryOverrides(cfg)

	return m
}

// Clients returns the underlying AgentClientManager.
func (m *AgentManager) Clients() *client.Manager {
	if m == nil {
		return nil
	}
	return m.clientMgr
}

// APIs returns the underlying AgentAPIManager.
func (m *AgentManager) APIs() *agentapi.Manager {
	if m == nil {
		return nil
	}
	return m.apiMgr
}

// ConfigStore returns the underlying AgentConfig Store.
func (m *AgentManager) ConfigStore() *config.Store {
	if m == nil {
		return nil
	}
	return m.configStore
}

// GetConfig returns the current persisted and normalized AgentConfig.
func (m *AgentManager) GetConfig() config.AgentConfig {
	if m == nil || m.configStore == nil {
		return config.DefaultConfig()
	}
	return m.configStore.Load()
}

// SaveConfig normalizes and persists cfg atomically, updates live CLI binary overrides
// on ClientManager, and returns the saved AgentConfig.
func (m *AgentManager) SaveConfig(cfg config.AgentConfig) (config.AgentConfig, error) {
	if m == nil || m.configStore == nil {
		return config.AgentConfig{}, fmt.Errorf("agent manager config store is not initialized")
	}
	normalizedInput := m.normalizeConfigAliases(cfg)

	m.mu.Lock()
	defer m.mu.Unlock()

	saved, err := m.configStore.Save(normalizedInput)
	if err != nil {
		return config.AgentConfig{}, err
	}
	m.applyBinaryOverrides(saved)
	return saved, nil
}

// InvalidateProvider removes any stored live verification record for providerID.
func (m *AgentManager) InvalidateProvider(providerID string) (config.AgentConfig, error) {
	if m == nil || m.configStore == nil {
		return config.AgentConfig{}, fmt.Errorf("agent manager config store is not initialized")
	}
	pid := NormalizeProviderID(providerID)
	if pid == "" {
		return m.configStore.Load(), nil
	}
	return m.configStore.InvalidateProvider(pid)
}

// InvalidateBySecretKey invalidates verification records for every ModelAPIProvider
// whose SecretKeyName matches secretKeyName (called whenever a Keychain API key/token
// is added, rotated, or deleted).
func (m *AgentManager) InvalidateBySecretKey(secretKeyName string) (config.AgentConfig, error) {
	if m == nil || m.configStore == nil {
		return config.AgentConfig{}, fmt.Errorf("agent manager config store is not initialized")
	}
	canonicalKey := normalizeSecretKeyName(secretKeyName)
	if canonicalKey == "" {
		return m.configStore.Load(), nil
	}

	var latest config.AgentConfig
	invalidated := false
	if m.apiMgr != nil {
		for _, p := range m.apiMgr.List() {
			if strings.EqualFold(strings.TrimSpace(p.SecretKeyName()), canonicalKey) {
				cfg, err := m.configStore.InvalidateProvider(p.ID())
				if err != nil {
					return config.AgentConfig{}, err
				}
				latest = cfg
				invalidated = true
			}
		}
	}
	if !invalidated {
		return m.configStore.Load(), nil
	}
	return latest, nil
}

// CheckWorkspace validates (and optionally creates) the user's prompt authoring workspace
// directory. When configuredPath is empty, it falls back to the saved cfg.WorkspaceDir
// (defaulting to ~/.zoorompt).
func (m *AgentManager) CheckWorkspace(configuredPath string, createIfMissing bool) (contracts.WorkspaceCheckResult, error) {
	target := strings.TrimSpace(configuredPath)
	if target == "" {
		cfg := m.GetConfig()
		target = strings.TrimSpace(cfg.WorkspaceDir)
	}
	return config.CheckWorkspace(target, createIfMissing)
}

// ResolveProvider looks up a registered AgentClient or ModelAPIProvider by canonical ID
// or supported alias ("agy" -> "antigravity", "anthropic" -> "claudeapi", "hf" -> "huggingface").
func (m *AgentManager) ResolveProvider(providerID string) (contracts.Provider, bool) {
	if m == nil {
		return nil, false
	}
	pid := NormalizeProviderID(providerID)
	if pid == "" {
		return nil, false
	}
	if m.clientMgr != nil {
		if c, ok := m.clientMgr.Get(pid); ok {
			return c, true
		}
	}
	if m.apiMgr != nil {
		if p, ok := m.apiMgr.Get(pid); ok {
			return p, true
		}
	}
	return nil, false
}

// ListProviders returns the unified, sorted status view across all registered providers,
// including live availability, ClientHome inspection, config fingerprint verification,
// and accurate total counts (VerifiedCount, ClientCount, APICount).
func (m *AgentManager) ListProviders(ctx context.Context, opts ListProvidersOptions) (ProviderListResponse, error) {
	cfg := m.GetConfig()
	all := m.allProvidersSorted()

	resp := ProviderListResponse{
		Items:  make([]contracts.ProviderStatusView, 0, len(all)),
		Config: cfg,
	}

	catFilter := contracts.Category(strings.ToLower(strings.TrimSpace(string(opts.Category))))

	for _, p := range all {
		switch p.Category() {
		case contracts.CategoryClient:
			resp.ClientCount++
		case contracts.CategoryAPI:
			resp.APICount++
		}

		rec, verified, fp, secretKeyName, secretConfigured := m.evaluateProviderVerification(ctx, cfg, p)
		if verified {
			resp.VerifiedCount++
		}

		if catFilter != "" && p.Category() != catFilter {
			continue
		}
		if opts.VerifiedOnly && !verified {
			continue
		}

		view := m.buildProviderViewWithEval(ctx, cfg, p, rec, verified, fp, secretKeyName, secretConfigured)
		resp.Items = append(resp.Items, view)
	}

	return resp, nil
}

// GetProvider returns the full ProviderStatusView for a single provider ID or alias.
func (m *AgentManager) GetProvider(ctx context.Context, providerID string) (contracts.ProviderStatusView, bool, error) {
	p, ok := m.ResolveProvider(providerID)
	if !ok {
		return contracts.ProviderStatusView{}, false, nil
	}
	cfg := m.GetConfig()
	rec, verified, fp, secretKeyName, secretConfigured := m.evaluateProviderVerification(ctx, cfg, p)
	view := m.buildProviderViewWithEval(ctx, cfg, p, rec, verified, fp, secretKeyName, secretConfigured)
	return view, true, nil
}

// TestConnection performs a live round-trip connection probe against the requested provider,
// persisting any inline non-secret overrides before probing and recording (or invalidating)
// the provider's VerifiedConnectionRecord keyed by its deterministic ConfigFingerprint.
func (m *AgentManager) TestConnection(ctx context.Context, req TestConnectionRequest) (contracts.ConnectionTestResult, error) {
	rawID := strings.TrimSpace(req.ProviderID)
	p, ok := m.ResolveProvider(rawID)
	if !ok {
		return contracts.ConnectionTestResult{
			OK:          false,
			ProviderID:  rawID,
			Error:       fmt.Sprintf("unknown provider %q", rawID),
			Remediation: "Choose a supported AI Agent Client (claudecode, antigravity, codex) or LLM API provider (claudeapi, openai, ollama, huggingface).",
		}, nil
	}

	pid := p.ID()
	cfg := m.GetConfig()
	saved := cfg.Providers[pid]

	// Merge any inline non-secret overrides and persist before probing so the verified
	// configFingerprint always matches saved agent_config.json state.
	hasOverride := false
	if v := strings.TrimSpace(req.BinaryPath); v != "" && saved.BinaryPath != v {
		saved.BinaryPath = v
		hasOverride = true
	}
	if v := strings.TrimSpace(req.ClientConfigDir); v != "" && saved.ClientConfigDir != v {
		saved.ClientConfigDir = v
		hasOverride = true
	}
	if v := strings.TrimSpace(req.BaseURL); v != "" && saved.BaseURL != v {
		saved.BaseURL = v
		hasOverride = true
	}
	if v := strings.TrimSpace(req.EndpointMode); v != "" && saved.EndpointMode != v {
		saved.EndpointMode = v
		hasOverride = true
	}

	effectiveWorkspaceDir := cfg.WorkspaceDir
	if v := strings.TrimSpace(req.WorkspaceDir); v != "" && cfg.WorkspaceDir != v {
		cfg.WorkspaceDir = v
		effectiveWorkspaceDir = v
		hasOverride = true
	}

	if hasOverride {
		if cfg.Providers == nil {
			cfg.Providers = map[string]contracts.ProviderSettings{}
		}
		cfg.Providers[pid] = saved
		// Preserve other providers' valid verifications while pruning changed ones cleanly.
		cfg.VerifiedConnections = nil
		persisted, err := m.SaveConfig(cfg)
		if err != nil {
			return contracts.ConnectionTestResult{}, fmt.Errorf("persist inline connection settings: %w", err)
		}
		cfg = persisted
		saved = cfg.Providers[pid]
		effectiveWorkspaceDir = cfg.WorkspaceDir
	}

	fpSettings := fingerprintSettingsForProvider(p, saved)
	callSettings := callSettingsForProvider(p, saved)

	// Non-destructive workspace check attached to every connection test result.
	wsResult, _ := config.CheckWorkspace(effectiveWorkspaceDir, false)

	var inspectedHome *contracts.ClientHomeInspection
	if ac, isClient := p.(contracts.AgentClient); isClient {
		home := ac.InspectClientHome(ctx, callSettings.ClientConfigDir)
		home.InstructionFiles = nonNilStrings(home.InstructionFiles)
		inspectedHome = &home
	}

	probeReq := contracts.ProbeRequest{
		Model:        strings.TrimSpace(req.Model),
		Effort:       strings.TrimSpace(req.Effort),
		Settings:     callSettings,
		WorkspaceDir: effectiveWorkspaceDir,
	}

	res, probeErr := p.ProbeConnection(ctx, probeReq)
	if probeErr != nil {
		res = contracts.ConnectionTestResult{
			OK:          false,
			ProviderID:  pid,
			Category:    p.Category(),
			Model:       firstNonEmpty(strings.TrimSpace(req.Model), saved.DefaultModel, p.Metadata().DefaultModel),
			Error:       probeErr.Error(),
			Remediation: "Verify provider configuration and connectivity, then retry Test Connection.",
		}
	}

	res.ProviderID = pid
	res.Category = p.Category()
	res.Workspace = &wsResult
	if inspectedHome != nil {
		if res.ClientHome == nil {
			res.ClientHome = inspectedHome
		} else {
			res.ClientHome.InstructionFiles = nonNilStrings(res.ClientHome.InstructionFiles)
		}
	}

	_, secretConfigured := m.isSecretConfigured(ctx, p)
	fp := config.ComputeConfigFingerprint(pid, fpSettings, secretConfigured, effectiveWorkspaceDir)

	if res.OK {
		nowStr := m.now().UTC().Format(time.RFC3339)
		res.Verified = true
		res.VerifiedAt = nowStr
		res.ConfigFingerprint = fp

		clientConfigDir := ""
		if _, isClient := p.(contracts.AgentClient); isClient {
			clientConfigDir = fpSettings.ClientConfigDir
		}

		rec := contracts.VerifiedConnectionRecord{
			ProviderID:        pid,
			Category:          p.Category(),
			Verified:          true,
			VerifiedAt:        nowStr,
			Model:             firstNonEmpty(res.Model, strings.TrimSpace(req.Model), saved.DefaultModel, p.Metadata().DefaultModel),
			AnsweredModel:     firstNonEmpty(res.AnsweredModel, res.Model, strings.TrimSpace(req.Model)),
			Version:           strings.TrimSpace(res.Version),
			LatencyMS:         res.LatencyMS,
			ReplyPreview:      res.ReplyPreview,
			ConfigFingerprint: fp,
			WorkspaceDir:      effectiveWorkspaceDir,
			ClientConfigDir:   clientConfigDir,
		}
		if _, err := m.configStore.RecordVerification(rec); err != nil {
			return res, fmt.Errorf("record verified connection: %w", err)
		}
	} else {
		res.Verified = false
		res.VerifiedAt = ""
		res.ConfigFingerprint = fp
		_, _ = m.configStore.InvalidateProvider(pid)
	}

	return res, nil
}

// Complete is the single unified entry point for direct single-turn completions across
// both AI Agent Clients and LLM Model API Providers.
func (m *AgentManager) Complete(ctx context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error) {
	pid := NormalizeProviderID(req.ProviderID)
	if pid == "" {
		target := m.ResolveDefaultTarget(ctx)
		pid = NormalizeProviderID(target.ProviderID)
		if strings.TrimSpace(req.Model) == "" && strings.TrimSpace(target.Model) != "" {
			req.Model = target.Model
		}
		if strings.TrimSpace(req.Effort) == "" && strings.TrimSpace(target.Effort) != "" {
			req.Effort = target.Effort
		}
	}

	p, ok := m.ResolveProvider(pid)
	if !ok {
		return contracts.CompleteResponse{}, fmt.Errorf("unknown agent provider %q", pid)
	}

	cfg := m.GetConfig()
	merged := mergeProviderSettings(cfg.Providers[p.ID()], req.Settings)
	req.ProviderID = p.ID()
	req.Settings = callSettingsForProvider(p, merged)

	if strings.TrimSpace(req.Model) == "" {
		req.Model = firstNonEmpty(merged.DefaultModel, p.Metadata().DefaultModel)
	}
	if strings.TrimSpace(req.Effort) == "" {
		req.Effort = cfg.DefaultEffort
	}

	return p.Complete(ctx, req)
}

// Execute runs an isolated CLI agent execution through the resolved contracts.AgentClient.
func (m *AgentManager) Execute(ctx context.Context, providerID string, req contracts.ExecuteRequest) (contracts.ExecuteResponse, error) {
	if m == nil || m.clientMgr == nil {
		return contracts.ExecuteResponse{}, fmt.Errorf("agent client manager is not initialized")
	}
	pid := NormalizeProviderID(providerID)
	c, ok := m.clientMgr.Get(pid)
	if !ok {
		return contracts.ExecuteResponse{}, fmt.Errorf("unknown agent client %q", strings.TrimSpace(providerID))
	}

	cfg := m.GetConfig()
	merged := mergeProviderSettings(cfg.Providers[c.ID()], req.Settings)
	req.Settings = callSettingsForProvider(c, merged)
	if strings.TrimSpace(req.WorkspaceDir) == "" {
		req.WorkspaceDir = cfg.WorkspaceDir
	}

	return c.Execute(ctx, req)
}

// ResolveDefaultTarget returns the active default provider/model target, preferring:
//  1. The configured DefaultProviderID when it is currently verified.
//  2. The highest-priority currently verified provider across Clients and APIs.
//  3. The configured DefaultProviderID with Verified == false when no provider is verified.
func (m *AgentManager) ResolveDefaultTarget(ctx context.Context) ResolvedTarget {
	cfg := m.GetConfig()

	if defProv, ok := m.ResolveProvider(cfg.DefaultProviderID); ok {
		if rec, verified, _, _, _ := m.evaluateProviderVerification(ctx, cfg, defProv); verified {
			return ResolvedTarget{
				ProviderID: defProv.ID(),
				Category:   defProv.Category(),
				Model:      firstNonEmpty(cfg.DefaultModel, cfg.Providers[defProv.ID()].DefaultModel, rec.Model, defProv.Metadata().DefaultModel),
				Effort:     cfg.DefaultEffort,
				Verified:   true,
			}
		}
	}

	for _, p := range m.allProvidersSorted() {
		if rec, verified, _, _, _ := m.evaluateProviderVerification(ctx, cfg, p); verified {
			return ResolvedTarget{
				ProviderID: p.ID(),
				Category:   p.Category(),
				Model:      firstNonEmpty(cfg.Providers[p.ID()].DefaultModel, rec.Model, p.Metadata().DefaultModel),
				Effort:     cfg.DefaultEffort,
				Verified:   true,
			}
		}
	}

	if defProv, ok := m.ResolveProvider(cfg.DefaultProviderID); ok {
		return ResolvedTarget{
			ProviderID: defProv.ID(),
			Category:   defProv.Category(),
			Model:      firstNonEmpty(cfg.DefaultModel, cfg.Providers[defProv.ID()].DefaultModel, defProv.Metadata().DefaultModel),
			Effort:     cfg.DefaultEffort,
			Verified:   false,
		}
	}

	return ResolvedTarget{
		ProviderID: NormalizeProviderID(cfg.DefaultProviderID),
		Category:   cfg.DefaultCategory,
		Model:      cfg.DefaultModel,
		Effort:     cfg.DefaultEffort,
		Verified:   false,
	}
}

// NormalizeProviderID canonicalizes user/API provider identifiers and aliases.
func NormalizeProviderID(providerID string) string {
	switch strings.ToLower(strings.TrimSpace(providerID)) {
	case "":
		return ""
	case "agy":
		return runners.RunnerAntigravity
	case "anthropic":
		return agentapi.ProviderAnthropic
	case "hf":
		return agentapi.ProviderHuggingFace
	default:
		return strings.ToLower(strings.TrimSpace(providerID))
	}
}

func normalizeSecretKeyName(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "":
		return ""
	case "anthropic", "claudeapi", string(secrets.AnthropicAPIKey):
		return string(secrets.AnthropicAPIKey)
	case "openai", string(secrets.OpenAIAPIKey):
		return string(secrets.OpenAIAPIKey)
	case "hf", "hf_token", "huggingface", string(secrets.HuggingFaceToken):
		return string(secrets.HuggingFaceToken)
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func (m *AgentManager) now() time.Time {
	if m != nil && m.clock != nil {
		return m.clock()
	}
	return time.Now().UTC()
}

func (m *AgentManager) allProvidersSorted() []contracts.Provider {
	if m == nil {
		return []contracts.Provider{}
	}
	var all []contracts.Provider
	if m.clientMgr != nil {
		for _, c := range m.clientMgr.List() {
			all = append(all, c)
		}
	}
	if m.apiMgr != nil {
		for _, p := range m.apiMgr.List() {
			all = append(all, p)
		}
	}
	sort.Slice(all, func(i, j int) bool {
		pi := all[i].Metadata().Priority
		pj := all[j].Metadata().Priority
		if pi != pj {
			return pi < pj
		}
		return all[i].ID() < all[j].ID()
	})
	return all
}

func (m *AgentManager) applyBinaryOverrides(cfg config.AgentConfig) {
	if m == nil || m.clientMgr == nil {
		return
	}
	applied := make(map[string]struct{})
	for _, c := range m.clientMgr.List() {
		id := c.ID()
		applied[id] = struct{}{}
		m.clientMgr.ApplyBinaryOverride(id, cfg.Providers[id].BinaryPath)
	}
	for id, ps := range cfg.Providers {
		nid := NormalizeProviderID(id)
		if _, seen := applied[nid]; seen {
			continue
		}
		if strings.TrimSpace(ps.BinaryPath) != "" {
			m.clientMgr.ApplyBinaryOverride(nid, ps.BinaryPath)
		}
	}
}

func (m *AgentManager) normalizeConfigAliases(cfg config.AgentConfig) config.AgentConfig {
	out := cfg
	if out.DefaultProviderID != "" {
		out.DefaultProviderID = NormalizeProviderID(out.DefaultProviderID)
	}
	if out.Providers != nil {
		normalized := make(map[string]contracts.ProviderSettings, len(out.Providers))
		for k, v := range out.Providers {
			nk := NormalizeProviderID(k)
			if nk == "" {
				continue
			}
			// Prefer exact canonical entry if both alias and canonical exist.
			if existing, exists := normalized[nk]; exists && strings.EqualFold(strings.TrimSpace(k), nk) {
				normalized[nk] = mergeProviderSettings(existing, v)
			} else if !exists {
				normalized[nk] = v
			}
		}
		out.Providers = normalized
	}
	if out.VerifiedConnections != nil {
		normalized := make(map[string]contracts.VerifiedConnectionRecord, len(out.VerifiedConnections))
		for k, v := range out.VerifiedConnections {
			nk := NormalizeProviderID(k)
			if nk == "" {
				nk = NormalizeProviderID(v.ProviderID)
			}
			if nk == "" {
				continue
			}
			v.ProviderID = nk
			normalized[nk] = v
		}
		out.VerifiedConnections = normalized
	}
	return out
}

func (m *AgentManager) isSecretConfigured(ctx context.Context, p contracts.Provider) (string, bool) {
	ap, ok := p.(contracts.ModelAPIProvider)
	if !ok {
		return "", false
	}
	keyName := strings.TrimSpace(ap.SecretKeyName())
	if keyName == "" {
		return "", false
	}
	if m == nil || m.secrets == nil {
		return keyName, false
	}
	val, err := m.secrets.Get(ctx, secrets.Key(keyName))
	if err != nil {
		return keyName, false
	}
	return keyName, len(val.Reveal()) > 0
}

func (m *AgentManager) evaluateProviderVerification(
	ctx context.Context,
	cfg config.AgentConfig,
	p contracts.Provider,
) (rec contracts.VerifiedConnectionRecord, verified bool, fp string, secretKeyName string, secretConfigured bool) {
	saved := cfg.Providers[p.ID()]
	fpSettings := fingerprintSettingsForProvider(p, saved)
	secretKeyName, secretConfigured = m.isSecretConfigured(ctx, p)
	fp = config.ComputeConfigFingerprint(p.ID(), fpSettings, secretConfigured, cfg.WorkspaceDir)
	rec, verified = m.configStore.IsVerified(cfg, p.ID(), fp)
	return rec, verified, fp, secretKeyName, secretConfigured
}

func (m *AgentManager) buildProviderViewWithEval(
	ctx context.Context,
	cfg config.AgentConfig,
	p contracts.Provider,
	rec contracts.VerifiedConnectionRecord,
	verified bool,
	fp string,
	secretKeyName string,
	secretConfigured bool,
) contracts.ProviderStatusView {
	meta := p.Metadata()
	caps := p.Capabilities()
	saved := cfg.Providers[p.ID()]
	fpSettings := fingerprintSettingsForProvider(p, saved)
	callSettings := callSettingsForProvider(p, saved)

	avail := p.CheckAvailability(ctx, callSettings)
	models, listErr := p.ListModels(ctx, callSettings)
	if listErr != nil || len(models) == 0 {
		models = cloneModelOptions(meta.RecommendedModels)
	}
	if models == nil {
		models = []contracts.ModelOption{}
	}

	view := contracts.ProviderStatusView{
		ID:                     p.ID(),
		Name:                   meta.Name,
		Category:               p.Category(),
		Priority:               meta.Priority,
		Description:            meta.Description,
		Available:              avail.Available,
		Version:                avail.Version,
		ResolvedPath:           avail.ResolvedPath,
		AuthReady:              avail.AuthReady,
		AuthKind:               contracts.AuthNone,
		AuthHint:               firstNonEmpty(avail.AuthHint, meta.AuthHint),
		AuthModes:              nonNilStrings(meta.AuthModes),
		SecretKeyName:          secretKeyName,
		SecretConfigured:       secretConfigured,
		DefaultModel:           firstNonEmpty(saved.DefaultModel, meta.DefaultModel),
		RecommendedModels:      models,
		SupportsHarness:        caps.SupportsHarness,
		SupportsControlled:     caps.SupportsControlled,
		SupportsCustomEndpoint: caps.SupportsCustomEndpoint,
		LoopbackOnly:           caps.LoopbackOnly,
		BinaryPath:             saved.BinaryPath,
		EndpointMode:           saved.EndpointMode,
		Verified:               verified,
		ConfigFingerprint:      fp,
		Remediation:            avail.Remediation,
	}

	if ac, isClient := p.(contracts.AgentClient); isClient {
		view.AuthKind = contracts.AuthCLISession
		view.DefaultBinary = strings.TrimSpace(ac.DefaultBinary())
		view.DefaultClientConfigDir = strings.TrimSpace(ac.DefaultClientConfigDir())
		view.ClientConfigDir = fpSettings.ClientConfigDir

		home := ac.InspectClientHome(ctx, callSettings.ClientConfigDir)
		home.InstructionFiles = nonNilStrings(home.InstructionFiles)
		view.ClientHome = &home
	}

	if ap, isAPI := p.(contracts.ModelAPIProvider); isAPI {
		view.AuthKind = ap.AuthKind()
		view.DefaultBaseURL = strings.TrimSpace(ap.DefaultBaseURL())
		view.BaseURL = firstNonEmpty(fpSettings.BaseURL, avail.EndpointURL)
		view.SupportsCustomEndpoint = ap.SupportsCustomEndpoint()
		view.LoopbackOnly = ap.IsLoopbackOnly(fpSettings.BaseURL)
	}

	if verified {
		view.VerifiedAt = rec.VerifiedAt
		view.VerifiedModel = firstNonEmpty(rec.AnsweredModel, rec.Model)
		view.VerifiedLatencyMS = rec.LatencyMS
	}

	return view
}

// fingerprintSettingsForProvider merges provider defaults (DefaultBinary, DefaultClientConfigDir,
// DefaultBaseURL) so empty overrides and explicit default values produce identical fingerprints.
func fingerprintSettingsForProvider(p contracts.Provider, saved contracts.ProviderSettings) contracts.ProviderSettings {
	eff := contracts.ProviderSettings{
		BinaryPath:      strings.TrimSpace(saved.BinaryPath),
		ClientConfigDir: strings.TrimSpace(saved.ClientConfigDir),
		BaseURL:         strings.TrimSpace(saved.BaseURL),
		DefaultModel:    strings.TrimSpace(saved.DefaultModel),
		EndpointMode:    strings.TrimSpace(saved.EndpointMode),
	}
	if ac, ok := p.(contracts.AgentClient); ok {
		if eff.BinaryPath == "" {
			eff.BinaryPath = strings.TrimSpace(ac.DefaultBinary())
		}
		if eff.ClientConfigDir == "" {
			eff.ClientConfigDir = strings.TrimSpace(ac.DefaultClientConfigDir())
		}
	}
	if ap, ok := p.(contracts.ModelAPIProvider); ok {
		if eff.BaseURL == "" {
			eff.BaseURL = strings.TrimSpace(ap.DefaultBaseURL())
		}
	}
	return eff
}

// callSettingsForProvider prepares ProviderSettings passed to provider methods:
// it preserves an empty BinaryPath as "no explicit override" so CLI runners keep their
// default lookup behavior, while filling ClientConfigDir and BaseURL defaults cleanly.
func callSettingsForProvider(p contracts.Provider, saved contracts.ProviderSettings) contracts.ProviderSettings {
	eff := contracts.ProviderSettings{
		BinaryPath:      strings.TrimSpace(saved.BinaryPath),
		ClientConfigDir: strings.TrimSpace(saved.ClientConfigDir),
		BaseURL:         strings.TrimSpace(saved.BaseURL),
		DefaultModel:    strings.TrimSpace(saved.DefaultModel),
		EndpointMode:    strings.TrimSpace(saved.EndpointMode),
	}
	if ac, ok := p.(contracts.AgentClient); ok {
		if eff.ClientConfigDir == "" {
			eff.ClientConfigDir = strings.TrimSpace(ac.DefaultClientConfigDir())
		}
	}
	if ap, ok := p.(contracts.ModelAPIProvider); ok {
		if eff.BaseURL == "" {
			eff.BaseURL = strings.TrimSpace(ap.DefaultBaseURL())
		}
	}
	return eff
}

func mergeProviderSettings(base, override contracts.ProviderSettings) contracts.ProviderSettings {
	out := contracts.ProviderSettings{
		BinaryPath:      strings.TrimSpace(base.BinaryPath),
		ClientConfigDir: strings.TrimSpace(base.ClientConfigDir),
		BaseURL:         strings.TrimSpace(base.BaseURL),
		DefaultModel:    strings.TrimSpace(base.DefaultModel),
		EndpointMode:    strings.TrimSpace(base.EndpointMode),
	}
	if v := strings.TrimSpace(override.BinaryPath); v != "" {
		out.BinaryPath = v
	}
	if v := strings.TrimSpace(override.ClientConfigDir); v != "" {
		out.ClientConfigDir = v
	}
	if v := strings.TrimSpace(override.BaseURL); v != "" {
		out.BaseURL = v
	}
	if v := strings.TrimSpace(override.DefaultModel); v != "" {
		out.DefaultModel = v
	}
	if v := strings.TrimSpace(override.EndpointMode); v != "" {
		out.EndpointMode = v
	}
	return out
}

func nonNilStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func cloneModelOptions(in []contracts.ModelOption) []contracts.ModelOption {
	if len(in) == 0 {
		return []contracts.ModelOption{}
	}
	out := make([]contracts.ModelOption, len(in))
	copy(out, in)
	return out
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
