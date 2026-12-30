package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	agentmanager "github.com/0xmhha/zoorompt/internal/agent/manager"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/review"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

// ============================================================================
// AI Agent Connection Center & Runner Extensions (GET /api/runners/details,
// POST /api/runners/test, GET/PUT /api/runners/config)
// ============================================================================

// RecommendedModelDTO describes one selectable model option for a runner.
type RecommendedModelDTO struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Tier        string `json:"tier"`
	Recommended bool   `json:"recommended"`
}

// RunnerDetailDTO provides rich connection-center diagnostics, auth readiness,
// recommended models, and custom binary overrides for each runner.
type RunnerDetailDTO struct {
	ID                 string                `json:"id"`
	Name               string                `json:"name"`
	Priority           int                   `json:"priority"`
	Available          bool                  `json:"available"`
	Version            string                `json:"version"`
	ResolvedPath       string                `json:"resolvedPath"`
	AuthReady          bool                  `json:"authReady"`
	AuthHint           string                `json:"authHint"`
	AuthModes          []string              `json:"authModes"`
	DefaultModel       string                `json:"defaultModel"`
	RecommendedModels  []RecommendedModelDTO `json:"recommendedModels"`
	SupportsHarness    bool                  `json:"supportsHarness"`
	SupportsControlled bool                  `json:"supportsControlled"`
	LoopbackOnly       bool                  `json:"loopbackOnly"`
	CustomBinaryPath   string                `json:"customBinaryPath"`
	Description        string                `json:"description"`
}

// RunnerConfigDTO holds non-secret persisted workbench runner defaults and binary overrides.
type RunnerConfigDTO struct {
	DefaultRunner   string            `json:"defaultRunner"`
	DefaultModel    string            `json:"defaultModel"`
	DefaultEffort   string            `json:"defaultEffort"`
	BinaryOverrides map[string]string `json:"binaryOverrides"`
}

// RunnerTestRequestDTO configures a live connection probe for POST /api/runners/test.
type RunnerTestRequestDTO struct {
	Runner string `json:"runner"`
	Model  string `json:"model"`
	Effort string `json:"effort,omitempty"`
}

// RunnerTestResultDTO reports structured pass/fail diagnostics for POST /api/runners/test.
type RunnerTestResultDTO struct {
	OK            bool   `json:"ok"`
	Runner        string `json:"runner"`
	Model         string `json:"model"`
	AnsweredModel string `json:"answeredModel"`
	Version       string `json:"version"`
	LatencyMS     int64  `json:"latencyMs"`
	ReplyPreview  string `json:"replyPreview"`
	Error         string `json:"error,omitempty"`
	Remediation   string `json:"remediation,omitempty"`
}

// RunnerModelLister is an optional interface that a runner registry may implement
// to advertise live discovered models per runner ID.
type RunnerModelLister interface {
	ListModels(ctx context.Context, runnerID string) ([]string, error)
}

type runnerOptionLister interface {
	ListModels(ctx context.Context, runnerName string) []runners.ModelOption
}

// RunnerBinaryOverrider is an optional interface that a runner registry may implement
// to apply custom CLI binary overrides without restarting the server.
type RunnerBinaryOverrider interface {
	SetBinaryOverride(runner, path string) error
}

type runnerBinaryOverriderNoErr interface {
	SetBinaryOverride(runner, path string)
}

type localModelLister interface {
	ListLocalModels(ctx context.Context) ([]string, error)
}

type perRunnerModelLister interface {
	ListModels(ctx context.Context) ([]string, error)
}

type perRunnerBinarySetter interface {
	SetBinaryPath(path string)
}

type perRunnerBinaryGetter interface {
	BinaryPath() string
}

type perRunnerResolvedPathGetter interface {
	ResolvedPath() string
}

// In-memory fallback store for runner_config.json when DataDir is empty (tests/ephemeral mode).
var (
	memRunnerCfgMu sync.RWMutex
	memRunnerCfgs  = make(map[string]RunnerConfigDTO)
)

func (s *Server) runnerConfigMemKey() string {
	return fmt.Sprintf("srv:%p", s)
}

func defaultRunnerConfig() RunnerConfigDTO {
	return RunnerConfigDTO{
		DefaultRunner:   runners.RunnerClaudeCode,
		DefaultModel:    "sonnet",
		DefaultEffort:   "medium",
		BinaryOverrides: map[string]string{},
	}
}

func normalizeRunnerConfig(cfg RunnerConfigDTO) RunnerConfigDTO {
	def := defaultRunnerConfig()
	cfg.DefaultRunner = strings.TrimSpace(cfg.DefaultRunner)
	if cfg.DefaultRunner == "" {
		cfg.DefaultRunner = def.DefaultRunner
	}
	cfg.DefaultModel = strings.TrimSpace(cfg.DefaultModel)
	if cfg.DefaultModel == "" {
		cfg.DefaultModel = defaultModelForRunner(cfg.DefaultRunner)
	}
	cfg.DefaultEffort = strings.TrimSpace(cfg.DefaultEffort)
	if cfg.DefaultEffort == "" {
		cfg.DefaultEffort = def.DefaultEffort
	}
	cleaned := make(map[string]string, len(cfg.BinaryOverrides))
	for k, v := range cfg.BinaryOverrides {
		nk := strings.TrimSpace(k)
		nv := strings.TrimSpace(v)
		if nk != "" && nv != "" {
			cleaned[nk] = nv
		}
	}
	cfg.BinaryOverrides = cleaned
	return cfg
}

func (s *Server) loadRunnerConfig() RunnerConfigDTO {
	if strings.TrimSpace(s.deps.DataDir) != "" {
		cfgPath := filepath.Join(s.deps.DataDir, "runner_config.json")
		if raw, err := os.ReadFile(cfgPath); err == nil {
			var cfg RunnerConfigDTO
			if json.Unmarshal(raw, &cfg) == nil {
				return normalizeRunnerConfig(cfg)
			}
		}
		return defaultRunnerConfig()
	}

	memRunnerCfgMu.RLock()
	cfg, ok := memRunnerCfgs[s.runnerConfigMemKey()]
	memRunnerCfgMu.RUnlock()
	if !ok {
		return defaultRunnerConfig()
	}
	return normalizeRunnerConfig(cfg)
}

func (s *Server) persistRunnerConfig(cfg RunnerConfigDTO) error {
	cfg = normalizeRunnerConfig(cfg)
	if strings.TrimSpace(s.deps.DataDir) != "" {
		raw, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}
		if err := osx.WriteFileAtomic0600(filepath.Join(s.deps.DataDir, "runner_config.json"), raw); err != nil {
			return err
		}
		return nil
	}
	memRunnerCfgMu.Lock()
	memRunnerCfgs[s.runnerConfigMemKey()] = cfg
	memRunnerCfgMu.Unlock()
	return nil
}

type runnerCatalogSpec struct {
	ID                 string
	Name               string
	Priority           int
	DefaultBinary      string
	DefaultModel       string
	RecommendedModels  []RecommendedModelDTO
	SupportsHarness    bool
	SupportsControlled bool
	LoopbackOnly       bool
	AuthModes          []string
	Description        string
}

func canonicalRunnerSpecs() []runnerCatalogSpec {
	return []runnerCatalogSpec{
		{
			ID:            runners.RunnerClaudeCode,
			Name:          "Claude Code CLI",
			Priority:      1,
			DefaultBinary: "claude",
			DefaultModel:  "sonnet",
			RecommendedModels: []RecommendedModelDTO{
				{ID: "opus", Label: "Claude Opus (Latest)", Tier: "flagship", Recommended: true},
				{ID: "sonnet", Label: "Claude Sonnet (Latest)", Tier: "balanced", Recommended: true},
				{ID: "haiku", Label: "Claude Haiku (Latest)", Tier: "fast", Recommended: true},
				{ID: "opusplan", Label: "Claude Opus Plan + Sonnet", Tier: "flagship", Recommended: false},
				{ID: "claude-opus-4-6", Label: "Claude Opus 4.6", Tier: "flagship", Recommended: false},
				{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6", Tier: "balanced", Recommended: false},
				{ID: "claude-opus-4-5", Label: "Claude Opus 4.5", Tier: "flagship", Recommended: false},
				{ID: "claude-sonnet-4-5", Label: "Claude Sonnet 4.5", Tier: "balanced", Recommended: false},
				{ID: "claude-haiku-4-5", Label: "Claude Haiku 4.5", Tier: "fast", Recommended: false},
			},
			SupportsHarness:    true,
			SupportsControlled: true,
			LoopbackOnly:       false,
			AuthModes:          []string{runners.AuthModeOAuth, runners.AuthModeAPIKey, runners.AuthModeAPIKeyHelper},
			Description:        "Isolated Claude Code CLI harness with full context capture, plugin-dir skill loading, and controlled mode.",
		},
		{
			ID:            runners.RunnerAntigravity,
			Name:          "Antigravity CLI (agy)",
			Priority:      2,
			DefaultBinary: "agy",
			DefaultModel:  "gemini-4-neon-high",
			RecommendedModels: []RecommendedModelDTO{
				{ID: "gemini-4-neon-high", Label: "Gemini Neon (High)", Tier: "flagship", Recommended: true},
				{ID: "gemini-4-neon-xhigh", Label: "Gemini Neon (XHigh)", Tier: "flagship", Recommended: false},
				{ID: "gemini-4-neon-medium", Label: "Gemini Neon (Medium)", Tier: "balanced", Recommended: false},
				{ID: "gemini-4-neon-low", Label: "Gemini Neon (Low)", Tier: "fast", Recommended: false},
				{ID: "gemini-4-carbon-high", Label: "Gemini Carbon (High)", Tier: "flagship", Recommended: true},
				{ID: "gemini-4-carbon-medium", Label: "Gemini Carbon (Medium)", Tier: "balanced", Recommended: false},
				{ID: "gemini-4-carbon-low", Label: "Gemini Carbon (Low)", Tier: "fast", Recommended: false},
				{ID: "gemini-4-helium-xhigh", Label: "Gemini Helium (XHigh)", Tier: "flagship", Recommended: false},
				{ID: "gemini-4-helium-high", Label: "Gemini Helium (High)", Tier: "balanced", Recommended: false},
				{ID: "gemini-4-helium-medium", Label: "Gemini Helium (Medium)", Tier: "balanced", Recommended: false},
				{ID: "gemini-4-helium-low", Label: "Gemini Helium (Low)", Tier: "fast", Recommended: false},
				{ID: "gemini-4-hydrogen-xhigh", Label: "Gemini Hydrogen (XHigh)", Tier: "balanced", Recommended: false},
				{ID: "gemini-4-hydrogen-high", Label: "Gemini Hydrogen (High)", Tier: "balanced", Recommended: true},
				{ID: "gemini-4-hydrogen-medium", Label: "Gemini Hydrogen (Medium)", Tier: "fast", Recommended: false},
				{ID: "gemini-4-hydrogen-low", Label: "Gemini Hydrogen (Low)", Tier: "fast", Recommended: false},
				{ID: "orchestrator-neon", Label: "Orchestrator (Neon)", Tier: "flagship", Recommended: false},
				{ID: "orchestrator-carbon", Label: "Orchestrator (Carbon)", Tier: "flagship", Recommended: false},
				{ID: "gemini-4-neon", Label: "Gemini 4 Neon (Explicit Effort)", Tier: "flagship", Recommended: false},
				{ID: "gemini-4-carbon", Label: "Gemini 4 Carbon (Explicit Effort)", Tier: "flagship", Recommended: false},
				{ID: "gemini-4-helium", Label: "Gemini 4 Helium (Explicit Effort)", Tier: "balanced", Recommended: false},
				{ID: "gemini-4-hydrogen", Label: "Gemini 4 Hydrogen (Explicit Effort)", Tier: "fast", Recommended: false},
			},
			SupportsHarness:    true,
			SupportsControlled: false,
			LoopbackOnly:       false,
			AuthModes:          []string{runners.AuthModeOAuth, runners.AuthModeAPIKey},
			Description:        "Isolated Antigravity CLI (agy) harness with home-install plugin isolation and stream-json trace capture.",
		},
		{
			ID:           runners.RunnerClaudeAPI,
			Name:         "Claude API",
			Priority:     3,
			DefaultModel: "claude-sonnet-4-6",
			RecommendedModels: []RecommendedModelDTO{
				{ID: "claude-opus-4-6", Label: "Claude Opus 4.6", Tier: "flagship", Recommended: true},
				{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6", Tier: "balanced", Recommended: true},
				{ID: "claude-opus-4-5", Label: "Claude Opus 4.5", Tier: "flagship", Recommended: false},
				{ID: "claude-sonnet-4-5", Label: "Claude Sonnet 4.5", Tier: "balanced", Recommended: false},
				{ID: "claude-haiku-4-5", Label: "Claude Haiku 4.5", Tier: "fast", Recommended: false},
			},
			SupportsHarness:    false,
			SupportsControlled: true,
			LoopbackOnly:       false,
			AuthModes:          []string{runners.AuthModeAPIKey},
			Description:        "Direct Anthropic Messages API for controlled zero-harness experiments, prompt optimization, and reviews.",
		},
		{
			ID:           runners.RunnerOllama,
			Name:         "Ollama (Local Loopback)",
			Priority:     4,
			DefaultModel: "llama3.2",
			RecommendedModels: []RecommendedModelDTO{
				{ID: "llama3.2", Label: "Llama 3.2 (Local)", Tier: "local", Recommended: true},
				{ID: "qwen2.5:14b", Label: "Qwen 2.5 14B (Local)", Tier: "local", Recommended: false},
				{ID: "gemma3:latest", Label: "Gemma 3 (Local)", Tier: "local", Recommended: false},
			},
			SupportsHarness:    false,
			SupportsControlled: true,
			LoopbackOnly:       true,
			AuthModes:          []string{runners.AuthModeLocal},
			Description:        "Dial-verified 127.0.0.1:11434 local inference with zero external egress for local-only projects.",
		},
		{
			ID:           runners.RunnerOpenAI,
			Name:         "OpenAI API",
			Priority:     5,
			DefaultModel: "gpt-4.1",
			RecommendedModels: []RecommendedModelDTO{
				{ID: "gpt-5.4", Label: "GPT-5.4", Tier: "flagship", Recommended: true},
				{ID: "gpt-5", Label: "GPT-5", Tier: "flagship", Recommended: true},
				{ID: "gpt-4.1", Label: "GPT-4.1", Tier: "balanced", Recommended: true},
				{ID: "gpt-4.1-mini", Label: "GPT-4.1 Mini", Tier: "fast", Recommended: false},
				{ID: "gpt-4o", Label: "GPT-4o", Tier: "balanced", Recommended: false},
				{ID: "o4-mini", Label: "o4-mini", Tier: "balanced", Recommended: false},
				{ID: "o3", Label: "o3", Tier: "flagship", Recommended: false},
			},
			SupportsHarness:    false,
			SupportsControlled: true,
			LoopbackOnly:       false,
			AuthModes:          []string{runners.AuthModeAPIKey},
			Description:        "Direct OpenAI API for controlled A/B runs, cross-vendor evaluation, and optimization.",
		},
		{
			ID:            runners.RunnerCodex,
			Name:          "Codex CLI",
			Priority:      6,
			DefaultBinary: "codex",
			DefaultModel:  "gpt-5",
			RecommendedModels: []RecommendedModelDTO{
				{ID: "gpt-5.4", Label: "GPT-5.4", Tier: "flagship", Recommended: true},
				{ID: "gpt-5.3-codex", Label: "GPT-5.3 Codex", Tier: "flagship", Recommended: true},
				{ID: "gpt-5.2-codex", Label: "GPT-5.2 Codex", Tier: "flagship", Recommended: false},
				{ID: "gpt-5.2", Label: "GPT-5.2", Tier: "balanced", Recommended: false},
				{ID: "gpt-5.1-codex", Label: "GPT-5.1 Codex", Tier: "balanced", Recommended: false},
				{ID: "gpt-5.1-codex-mini", Label: "GPT-5.1 Codex Mini", Tier: "fast", Recommended: false},
				{ID: "gpt-5", Label: "GPT-5", Tier: "flagship", Recommended: false},
				{ID: "o4-mini", Label: "o4-mini", Tier: "balanced", Recommended: true},
				{ID: "o3", Label: "o3", Tier: "flagship", Recommended: false},
				{ID: "codex-mini-latest", Label: "Codex Mini (Latest)", Tier: "fast", Recommended: false},
				{ID: "gpt-4.1", Label: "GPT-4.1", Tier: "balanced", Recommended: false},
			},
			SupportsHarness:    true,
			SupportsControlled: true,
			LoopbackOnly:       false,
			AuthModes:          []string{runners.AuthModeOAuth, runners.AuthModeAPIKey},
			Description:        "Isolated OpenAI Codex CLI harness with ephemeral workdir skill installation.",
		},
	}
}

func defaultModelForRunner(runnerID string) string {
	for _, sp := range canonicalRunnerSpecs() {
		if sp.ID == runnerID {
			return sp.DefaultModel
		}
	}
	return "sonnet"
}

// GET /api/runners/details
func (s *Server) handleListRunnerDetails(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg := s.loadRunnerConfig()

	infoByID := make(map[string]runners.RunnerInfo)
	if s.deps.Runners != nil {
		for _, ri := range s.deps.Runners.ListInfo(ctx) {
			infoByID[ri.Name] = ri
		}
	}

	var secretStatus map[secrets.Key]bool
	if s.deps.Secrets != nil {
		if st, err := s.deps.Secrets.Status(ctx); err == nil {
			secretStatus = st
		}
	}
	hasAnthropicKey := secretStatus[secrets.AnthropicAPIKey]
	hasOpenAIKey := secretStatus[secrets.OpenAIAPIKey]

	specs := canonicalRunnerSpecs()
	seen := make(map[string]bool, len(specs))
	items := make([]RunnerDetailDTO, 0, len(specs))

	for _, sp := range specs {
		seen[sp.ID] = true
		ri, hasInfo := infoByID[sp.ID]
		customPath := strings.TrimSpace(cfg.BinaryOverrides[sp.ID])

		resolvedPath := ""
		if hasInfo && strings.TrimSpace(ri.ResolvedPath) != "" {
			resolvedPath = strings.TrimSpace(ri.ResolvedPath)
		}
		if resolvedPath == "" {
			resolvedPath = resolveRunnerBinaryPath(s.deps.Runners, sp.ID, sp.DefaultBinary, customPath)
		}
		available := hasInfo && ri.Available
		version := ""
		if hasInfo {
			version = ri.Version
		}
		loopbackOnly := sp.LoopbackOnly
		if hasInfo {
			loopbackOnly = ri.Capabilities.LocalLoopbackOnly
		}

		models := make([]RecommendedModelDTO, len(sp.RecommendedModels))
		copy(models, sp.RecommendedModels)
		defaultModel := sp.DefaultModel

		// Discover live models via Registry.ListModels, RunnerModelLister, or Ollama ListLocalModels.
		if optModels := discoverRunnerModelOptions(ctx, s.deps.Runners, sp.ID, available); len(optModels) > 0 {
			models, defaultModel = mergeModelOptions(sp.ID, models, optModels)
		} else if liveModels := discoverRunnerModels(ctx, s.deps.Runners, sp.ID, available); len(liveModels) > 0 {
			models, defaultModel = mergeDiscoveredModels(sp.ID, models, liveModels)
		}

		authReady, authHint := evaluateRunnerAuth(sp.ID, available, hasAnthropicKey, hasOpenAIKey)

		authModes := sp.AuthModes
		if hasInfo {
			if derived := runnerAuthModes(ri); len(derived) > 0 {
				authModes = derived
			}
		}

		items = append(items, RunnerDetailDTO{
			ID:                 sp.ID,
			Name:               sp.Name,
			Priority:           sp.Priority,
			Available:          available,
			Version:            version,
			ResolvedPath:       resolvedPath,
			AuthReady:          authReady,
			AuthHint:           authHint,
			AuthModes:          authModes,
			DefaultModel:       defaultModel,
			RecommendedModels:  models,
			SupportsHarness:    sp.SupportsHarness,
			SupportsControlled: sp.SupportsControlled,
			LoopbackOnly:       loopbackOnly,
			CustomBinaryPath:   customPath,
			Description:        sp.Description,
		})
	}

	// Include any extra registered runners (e.g., fake in tests) deterministically after priority 6.
	extraIDs := make([]string, 0)
	for id := range infoByID {
		if !seen[id] {
			extraIDs = append(extraIDs, id)
		}
	}
	sort.Strings(extraIDs)
	for idx, id := range extraIDs {
		ri := infoByID[id]
		items = append(items, RunnerDetailDTO{
			ID:                 id,
			Name:               friendlyRunnerName(id),
			Priority:           100 + idx,
			Available:          ri.Available,
			Version:            ri.Version,
			ResolvedPath:       "",
			AuthReady:          ri.Available,
			AuthHint:           "Custom registered runner.",
			AuthModes:          runnerAuthModes(ri),
			DefaultModel:       "default",
			RecommendedModels:  []RecommendedModelDTO{},
			SupportsHarness:    true,
			SupportsControlled: ri.Capabilities.ReplaceSystemPrompt,
			LoopbackOnly:       ri.Capabilities.LocalLoopbackOnly,
			CustomBinaryPath:   strings.TrimSpace(cfg.BinaryOverrides[id]),
			Description:        "Registered custom runner.",
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}

func resolveRunnerBinaryPath(reg *runners.Registry, runnerID, defaultBinary, customPath string) string {
	if customPath != "" {
		if resolved, err := exec.LookPath(customPath); err == nil {
			return resolved
		}
		return customPath
	}
	if reg != nil {
		if rnr, ok := reg.Get(runnerID); ok {
			if rp, ok := any(rnr).(perRunnerResolvedPathGetter); ok {
				if p := strings.TrimSpace(rp.ResolvedPath()); p != "" {
					return p
				}
			}
			if getter, ok := any(rnr).(perRunnerBinaryGetter); ok {
				if bp := strings.TrimSpace(getter.BinaryPath()); bp != "" {
					if resolved, err := exec.LookPath(bp); err == nil {
						return resolved
					}
					return bp
				}
			}
		}
	}
	if defaultBinary != "" {
		if resolved, err := exec.LookPath(defaultBinary); err == nil {
			return resolved
		}
	}
	return ""
}

func discoverRunnerModelOptions(ctx context.Context, reg *runners.Registry, runnerID string, available bool) []RecommendedModelDTO {
	if reg == nil {
		return nil
	}
	// Registry.ListModels performs live discovery only for Antigravity (`agy models`) and Ollama (`GET /api/tags`);
	// other runners use canonicalRunnerSpecs() as their authoritative catalog.
	if runnerID != runners.RunnerAntigravity && runnerID != runners.RunnerOllama {
		return nil
	}
	if runnerID == runners.RunnerOllama && !available {
		return nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	if lister, ok := any(reg).(runnerOptionLister); ok {
		opts := lister.ListModels(probeCtx, runnerID)
		if len(opts) > 0 {
			out := make([]RecommendedModelDTO, 0, len(opts))
			for _, o := range opts {
				id := strings.TrimSpace(o.ID)
				if id == "" {
					continue
				}
				label := strings.TrimSpace(o.Label)
				if label == "" {
					label = id
				}
				tier := strings.TrimSpace(o.Tier)
				if tier == "" {
					tier = "balanced"
				}
				out = append(out, RecommendedModelDTO{
					ID:          id,
					Label:       label,
					Tier:        tier,
					Recommended: o.Recommended,
				})
			}
			return out
		}
	}
	return nil
}

func mergeModelOptions(runnerID string, existing, discovered []RecommendedModelDTO) ([]RecommendedModelDTO, string) {
	if len(discovered) == 0 {
		return existing, defaultModelForRunner(runnerID)
	}
	if runnerID == runners.RunnerOllama {
		return discovered, discovered[0].ID
	}
	// Preserve live discovered order first, then append any curated canonical models not already present
	// (deduplicated case-insensitively).
	seen := make(map[string]bool, len(discovered)+len(existing))
	out := make([]RecommendedModelDTO, 0, len(discovered)+len(existing))
	for _, m := range discovered {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		key := strings.ToLower(id)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, m)
	}
	for _, m := range existing {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		key := strings.ToLower(id)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, m)
	}
	defModel := defaultModelForRunner(runnerID)
	if defModel == "" && len(out) > 0 {
		defModel = out[0].ID
	}
	return out, defModel
}

func discoverRunnerModels(ctx context.Context, reg *runners.Registry, runnerID string, available bool) []string {
	if reg == nil {
		return nil
	}
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	// 1. Optional RunnerModelLister on Registry.
	if lister, ok := any(reg).(RunnerModelLister); ok {
		if models, err := lister.ListModels(probeCtx, runnerID); err == nil && len(models) > 0 {
			return models
		}
	}

	// 2. Per-runner model lister (e.g., OllamaRunner.ListLocalModels).
	if rnr, ok := reg.Get(runnerID); ok {
		if lm, ok := any(rnr).(localModelLister); ok && (available || runnerID == runners.RunnerOllama) {
			if models, err := lm.ListLocalModels(probeCtx); err == nil && len(models) > 0 {
				return models
			}
		}
		if pm, ok := any(rnr).(perRunnerModelLister); ok && available {
			if models, err := pm.ListModels(probeCtx); err == nil && len(models) > 0 {
				return models
			}
		}
	}
	return nil
}

func mergeDiscoveredModels(runnerID string, existing []RecommendedModelDTO, discovered []string) ([]RecommendedModelDTO, string) {
	if runnerID == runners.RunnerOllama {
		out := make([]RecommendedModelDTO, 0, len(discovered))
		for i, m := range discovered {
			m = strings.TrimSpace(m)
			if m == "" {
				continue
			}
			out = append(out, RecommendedModelDTO{
				ID:          m,
				Label:       m + " (Local)",
				Tier:        "local",
				Recommended: i < 2,
			})
		}
		if len(out) > 0 {
			return out, out[0].ID
		}
	}
	seen := make(map[string]bool, len(existing))
	for _, m := range existing {
		seen[m.ID] = true
	}
	out := append([]RecommendedModelDTO(nil), existing...)
	for _, m := range discovered {
		m = strings.TrimSpace(m)
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		out = append(out, RecommendedModelDTO{
			ID:          m,
			Label:       m,
			Tier:        "balanced",
			Recommended: false,
		})
	}
	defModel := defaultModelForRunner(runnerID)
	if len(out) > 0 && defModel == "" {
		defModel = out[0].ID
	}
	return out, defModel
}

func evaluateRunnerAuth(runnerID string, available, hasAnthropicKey, hasOpenAIKey bool) (bool, string) {
	switch runnerID {
	case runners.RunnerClaudeCode:
		if !available {
			return false, "Install Claude Code CLI (claude) or configure a custom binary path."
		}
		if hasAnthropicKey {
			return true, "Claude Code CLI ready; Anthropic API key configured in local Keychain for controlled mode."
		}
		return true, "Claude Code CLI ready (OAuth harness mode). Add an Anthropic API key in Secrets for controlled mode."
	case runners.RunnerAntigravity:
		if !available {
			return false, "Install Antigravity CLI (agy) or configure a custom binary path."
		}
		return true, "Antigravity CLI (agy) ready (OAuth harness mode)."
	case runners.RunnerClaudeAPI:
		if hasAnthropicKey {
			return true, "Anthropic API key configured in local non-synced Keychain."
		}
		return false, "Add an Anthropic API key in Secrets to enable Claude API."
	case runners.RunnerOllama:
		if available {
			return true, "Local 127.0.0.1:11434 Ollama endpoint verified (no API key required)."
		}
		return false, "Start Ollama listening on 127.0.0.1:11434 to enable local-only models."
	case runners.RunnerOpenAI:
		if hasOpenAIKey {
			return true, "OpenAI API key configured in local non-synced Keychain."
		}
		return false, "Add an OpenAI API key in Secrets to enable OpenAI API."
	case runners.RunnerCodex:
		if !available {
			return false, "Install Codex CLI (codex) or configure a custom binary path."
		}
		if hasOpenAIKey {
			return true, "Codex CLI ready; OpenAI API key configured in local Keychain."
		}
		return true, "Codex CLI ready (OAuth harness mode). Add an OpenAI API key in Secrets for controlled mode."
	default:
		if available {
			return true, "Runner available."
		}
		return false, "Runner is not currently available."
	}
}

// POST /api/runners/test
func (s *Server) handleTestRunner(w http.ResponseWriter, r *http.Request) {
	var req RunnerTestRequestDTO
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid runner test payload: "+err.Error(), nil)
		return
	}
	req.Runner = strings.TrimSpace(req.Runner)
	req.Model = strings.TrimSpace(req.Model)
	req.Effort = strings.TrimSpace(req.Effort)
	if req.Runner == "" {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "runner is required", nil)
		return
	}
	if req.Model == "" {
		req.Model = defaultModelForRunner(req.Runner)
	}

	probeCtx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()

	start := time.Now()
	res := RunnerTestResultDTO{
		Runner: req.Runner,
		Model:  req.Model,
	}

	var rnr runners.Runner
	if s.deps.Runners != nil {
		rnr, _ = s.deps.Runners.Get(req.Runner)
	}

	if rnr == nil {
		res.LatencyMS = time.Since(start).Milliseconds()
		res.Error = fmt.Sprintf("runner %q is not registered", req.Runner)
		res.Remediation = "Verify the runner ID is one of claudecode, antigravity, claudeapi, ollama, openai, or codex."
		writeJSON(w, http.StatusOK, res)
		return
	}

	// Capture runner version best-effort (bounded to 5s inside the 25s probe budget).
	verCtx, verCancel := context.WithTimeout(probeCtx, 5*time.Second)
	ver, verErr := rnr.Version(verCtx)
	verCancel()
	if verErr == nil {
		res.Version = strings.TrimSpace(ver)
	}

	// 1. Live completion probe if the runner implements runners.DirectModelClient.
	if dmc, ok := rnr.(runners.DirectModelClient); ok {
		resp, err := dmc.Complete(probeCtx, runners.DirectRequest{
			Model:                  req.Model,
			Effort:                 req.Effort,
			SystemPrompt:           "You are a connection health probe. Reply with OK only.",
			UserPrompt:             "Reply with OK only.",
			MaxTokens:              32,
			Purpose:                egress.PurposeReview,
			DataClass:              store.ClassShareable,
			Actor:                  "author",
			Target:                 "runner_probe:" + req.Runner,
			AuthorConfirmedConsent: true,
		})
		res.LatencyMS = time.Since(start).Milliseconds()
		if err != nil {
			res.OK = false
			res.Error = err.Error()
			res.Remediation = runnerProbeRemediation(req.Runner, err)
			writeJSON(w, http.StatusOK, res)
			return
		}
		res.OK = true
		res.AnsweredModel = strings.TrimSpace(resp.AnsweredModel)
		if res.AnsweredModel == "" {
			res.AnsweredModel = req.Model
		}
		res.ReplyPreview = truncatePreview(resp.Text, 120)
		writeJSON(w, http.StatusOK, res)
		return
	}

	// 2. Fallback for CLI runners without DirectModelClient: verify CLI Version probe (or ReviewLLM for API runners).
	if verErr != nil {
		res.LatencyMS = time.Since(start).Milliseconds()
		res.OK = false
		res.Error = verErr.Error()
		res.Remediation = runnerProbeRemediation(req.Runner, verErr)
		writeJSON(w, http.StatusOK, res)
		return
	}

	if s.deps.ReviewLLM != nil && (req.Runner == runners.RunnerClaudeAPI || req.Runner == runners.RunnerOpenAI) {
		llmResp, err := s.deps.ReviewLLM.Complete(probeCtx, review.LLMRequest{
			Provider:     req.Runner,
			Model:        req.Model,
			Effort:       req.Effort,
			SystemPrompt: "You are a connection health probe. Reply with OK only.",
			UserPrompt:   "Reply with OK only.",
			MaxTokens:    32,
			DataClass:    store.ClassShareable,
		})
		res.LatencyMS = time.Since(start).Milliseconds()
		if err != nil {
			res.OK = false
			res.Error = err.Error()
			res.Remediation = runnerProbeRemediation(req.Runner, err)
			writeJSON(w, http.StatusOK, res)
			return
		}
		res.OK = true
		res.AnsweredModel = strings.TrimSpace(llmResp.AnsweredModel)
		if res.AnsweredModel == "" {
			res.AnsweredModel = req.Model
		}
		res.ReplyPreview = truncatePreview(llmResp.Text, 120)
		writeJSON(w, http.StatusOK, res)
		return
	}

	res.LatencyMS = time.Since(start).Milliseconds()
	res.OK = true
	res.AnsweredModel = req.Model
	res.ReplyPreview = truncatePreview("CLI verified: "+res.Version, 120)
	writeJSON(w, http.StatusOK, res)
}

func truncatePreview(s string, maxRunes int) string {
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if maxRunes <= 0 {
		return ""
	}
	runes := []rune(cleaned)
	if len(runes) <= maxRunes {
		return cleaned
	}
	if maxRunes <= 3 {
		return string(runes[:maxRunes])
	}
	return string(runes[:maxRunes-3]) + "..."
}

func runnerProbeRemediation(runnerID string, err error) string {
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "deadline exceeded"):
		return "The connection probe timed out after 25s. Check network connectivity, CLI auth state, or try a faster model."
	case errors.Is(err, runners.ErrProviderKeyMissing) || strings.Contains(msg, "api key") || strings.Contains(msg, "401") || strings.Contains(msg, "unauthorized"):
		return "Configure a valid provider API key in Settings -> Secrets (stored in local non-synced Keychain)."
	case runnerID == runners.RunnerOllama:
		return "Start Ollama on 127.0.0.1:11434 and verify the selected model is pulled (`ollama list`)."
	case runnerID == runners.RunnerClaudeCode:
		return "Verify `claude` is installed and authenticated (`claude --version`), or configure a custom binary path."
	case runnerID == runners.RunnerAntigravity:
		return "Verify `agy` is installed and signed in (`agy --version`), or configure a custom binary path."
	case runnerID == runners.RunnerCodex:
		return "Verify `codex` is installed and authenticated (`codex --version`), or configure a custom binary path."
	default:
		return "Inspect the error message above, verify credentials/binary path, and retry the connection test."
	}
}

// GET /api/runners/config
func (s *Server) handleGetRunnerConfig(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.loadRunnerConfig())
}

// PUT /api/runners/config
func (s *Server) handleSaveRunnerConfig(w http.ResponseWriter, r *http.Request) {
	var req RunnerConfigDTO
	if err := decodeJSON(r, &req, false); err != nil {
		writeError(w, r, http.StatusBadRequest, CodeValidationError, "invalid runner config payload: "+err.Error(), nil)
		return
	}

	// Validate all non-empty binary overrides strictly before persisting.
	rawKeys := make([]string, 0, len(req.BinaryOverrides))
	validatedOverrides := make(map[string]string, len(req.BinaryOverrides))
	for runnerID, rawPath := range req.BinaryOverrides {
		rid := strings.TrimSpace(runnerID)
		if rid == "" {
			continue
		}
		rawKeys = append(rawKeys, rid)
		p := strings.TrimSpace(rawPath)
		if p == "" {
			continue
		}
		if err := validateExecutableOverridePath(p); err != nil {
			writeError(w, r, http.StatusBadRequest, CodeValidationError, fmt.Sprintf("invalid binary override for %q: %s", rid, err.Error()), map[string]any{
				"runner": rid,
				"path":   p,
			})
			return
		}
		validatedOverrides[rid] = p
	}
	req.BinaryOverrides = validatedOverrides
	cfg := normalizeRunnerConfig(req)

	if err := s.persistRunnerConfig(cfg); err != nil {
		mapDomainError(w, r, err)
		return
	}

	// Sync default runner/model/effort and binary overrides into unified AgentManager (if present).
	// AgentManager.SaveConfig applies live binary overrides to registered AgentClients once;
	// apply directly to s.deps.Runners only for runners not managed by AgentManager.Clients().
	handledByAgentMgr := make(map[string]bool, len(rawKeys))
	if s.agentManager != nil {
		agentCfg := s.agentManager.GetConfig()
		defID := agentmanager.NormalizeProviderID(cfg.DefaultRunner)
		if defID != "" {
			agentCfg.DefaultProviderID = defID
			if p, ok := s.agentManager.ResolveProvider(defID); ok {
				agentCfg.DefaultCategory = p.Category()
			}
		}
		agentCfg.DefaultModel = cfg.DefaultModel
		agentCfg.DefaultEffort = cfg.DefaultEffort
		if agentCfg.Providers == nil {
			agentCfg.Providers = map[string]contracts.ProviderSettings{}
		}
		for _, rid := range rawKeys {
			pid := agentmanager.NormalizeProviderID(rid)
			if pid == "" {
				continue
			}
			ps := agentCfg.Providers[pid]
			ps.BinaryPath = cfg.BinaryOverrides[rid]
			agentCfg.Providers[pid] = ps
			if s.agentManager.Clients() != nil {
				if _, ok := s.agentManager.Clients().Get(pid); ok {
					handledByAgentMgr[rid] = true
				}
			}
		}
		// Leave VerifiedConnections nil so Store.Save preserves unchanged verified records
		// while pruning records whose binaryPath changed.
		agentCfg.VerifiedConnections = nil
		_, _ = s.agentManager.SaveConfig(agentCfg)
	}

	// Apply overrides (including cleared empty overrides) live without server restart when supported.
	if s.deps.Runners != nil {
		for _, rid := range rawKeys {
			if handledByAgentMgr[rid] {
				continue
			}
			overridePath := cfg.BinaryOverrides[rid]
			if err := applyLiveBinaryOverride(s.deps.Runners, rid, overridePath); err != nil {
				writeError(w, r, http.StatusBadRequest, CodeValidationError, fmt.Sprintf("failed to apply binary override for %q: %s", rid, err.Error()), nil)
				return
			}
		}
	}

	writeJSON(w, http.StatusOK, cfg)
}

func validateExecutableOverridePath(p string) error {
	if containsShellMeta(p) {
		return errors.New("path contains forbidden shell metacharacters")
	}
	fi, err := os.Stat(p)
	if err != nil {
		return fmt.Errorf("path does not exist or cannot be accessed: %w", err)
	}
	if fi.IsDir() {
		return errors.New("path points to a directory, not an executable binary")
	}
	if fi.Mode().Perm()&0o111 == 0 {
		return errors.New("file is not executable")
	}
	return nil
}

func containsShellMeta(s string) bool {
	for _, ch := range s {
		switch ch {
		case ';', '|', '&', '$', '`', '(', ')', '<', '>', '\n', '\r', 0, '*', '?', '[', ']', '{', '}', '!', '\'', '"':
			return true
		}
	}
	return false
}

func applyLiveBinaryOverride(reg *runners.Registry, runnerID, path string) error {
	if reg == nil {
		return nil
	}
	if ov, ok := any(reg).(RunnerBinaryOverrider); ok {
		err := ov.SetBinaryOverride(runnerID, path)
		if errors.Is(err, runners.ErrRunnerNotFound) {
			return nil
		}
		return err
	}
	if ov, ok := any(reg).(runnerBinaryOverriderNoErr); ok {
		ov.SetBinaryOverride(runnerID, path)
		return nil
	}
	if rnr, ok := reg.Get(runnerID); ok {
		if setter, ok := any(rnr).(perRunnerBinarySetter); ok {
			setter.SetBinaryPath(path)
		}
	}
	return nil
}
