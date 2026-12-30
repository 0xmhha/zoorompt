package client

import (
	"context"
	"strings"
	"sync"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/runners"
)

var _ contracts.AgentClient = (*AntigravityClient)(nil)

const (
	antigravityDefaultBinary    = "agy"
	antigravityDefaultConfigDir = "~/.gemini"
	antigravityDefaultModel     = "gemini-4-neon-high"
)

var (
	antigravityInstructionFiles = []string{"GEMINI.md", "AGENTS.md"}
	antigravitySkillSubdirs     = []string{"skills", "antigravity-cli/builtin/skills"}
	antigravityPluginSubdirs    = []string{"config/plugins", "plugins"}
)

// AntigravityClient is the atomic contracts.AgentClient adapter for Antigravity CLI (`agy`).
type AntigravityClient struct {
	reg        *runners.Registry
	direct     runners.Runner
	mu         sync.RWMutex
	override   string
	overrideMu sync.Mutex
}

// NewAntigravityClient creates an AntigravityClient backed dynamically by reg.
func NewAntigravityClient(reg *runners.Registry) *AntigravityClient {
	return &AntigravityClient{reg: reg}
}

// NewAntigravityClientWithRunner creates an AntigravityClient bound directly to a specific Runner
// (for example, *runners.AntigravityRunner or a test stub).
func NewAntigravityClientWithRunner(r runners.Runner) *AntigravityClient {
	return &AntigravityClient{direct: r}
}

func (c *AntigravityClient) ID() string { return runners.RunnerAntigravity }

func (c *AntigravityClient) Category() contracts.Category { return contracts.CategoryClient }

func (c *AntigravityClient) DefaultBinary() string { return antigravityDefaultBinary }

func (c *AntigravityClient) DefaultClientConfigDir() string { return antigravityDefaultConfigDir }

func (c *AntigravityClient) InstructionFileNames() []string {
	out := make([]string, len(antigravityInstructionFiles))
	copy(out, antigravityInstructionFiles)
	return out
}

func (c *AntigravityClient) Metadata() contracts.ProviderMetadata {
	return contracts.ProviderMetadata{
		ID:                runners.RunnerAntigravity,
		Name:              "Antigravity CLI (agy)",
		Category:          contracts.CategoryClient,
		Priority:          2,
		Description:       "Isolated Antigravity CLI (agy) harness with home-install plugin isolation and stream-json trace capture.",
		DefaultModel:      antigravityDefaultModel,
		RecommendedModels: antigravityModels(),
		AuthModes:         []string{runners.AuthModeOAuth, runners.AuthModeAPIKey},
		AuthHint:          "Antigravity CLI (agy) ready (OAuth harness mode).",
	}
}

func (c *AntigravityClient) Capabilities() contracts.ProviderCapabilities {
	return contracts.ProviderCapabilities{
		SupportsHarness:        true,
		SupportsControlled:     false,
		SupportsDirectComplete: true,
		SupportsCustomEndpoint: false,
		LoopbackOnly:           false,
	}
}

type antigravityModelLister interface {
	ListModels(ctx context.Context) []runners.ModelOption
}

func (c *AntigravityClient) ListModels(ctx context.Context, cfg contracts.ProviderSettings) ([]contracts.ModelOption, error) {
	curated := antigravityModels()
	r := c.resolveRunner()
	if ar, ok := r.(antigravityModelLister); ok {
		if _, found := c.ResolveBinary(cfg.BinaryPath); found {
			probeCtx, cancel := context.WithTimeout(ctx, defaultVersionProbeTimeout)
			discovered := ar.ListModels(probeCtx)
			cancel()
			if len(discovered) > 0 {
				if merged := mergeAntigravityModels(discovered, curated); len(merged) > 0 {
					return merged, nil
				}
			}
		}
	}
	return curated, nil
}

func mergeAntigravityModels(discovered []runners.ModelOption, curated []contracts.ModelOption) []contracts.ModelOption {
	curatedByLower := make(map[string]contracts.ModelOption, len(curated))
	for _, c := range curated {
		if id := strings.TrimSpace(c.ID); id != "" {
			curatedByLower[strings.ToLower(id)] = c
		}
	}

	seen := make(map[string]struct{}, len(discovered)+len(curated))
	out := make([]contracts.ModelOption, 0, len(discovered)+len(curated))

	for _, m := range discovered {
		id := strings.TrimSpace(m.ID)
		if id == "" {
			continue
		}
		key := strings.ToLower(id)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}

		label := strings.TrimSpace(m.Label)
		if label == "" {
			if c, ok := curatedByLower[key]; ok && c.Label != "" {
				label = c.Label
			} else {
				label = id
			}
		}
		tier := strings.TrimSpace(m.Tier)
		if tier == "" {
			if c, ok := curatedByLower[key]; ok && c.Tier != "" {
				tier = c.Tier
			} else {
				tier = "balanced"
			}
		}
		out = append(out, contracts.ModelOption{
			ID:          id,
			Label:       label,
			Tier:        tier,
			Recommended: m.Recommended,
		})
	}

	for _, c := range curated {
		id := strings.TrimSpace(c.ID)
		if id == "" {
			continue
		}
		key := strings.ToLower(id)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, c)
	}

	return out
}

func (c *AntigravityClient) ResolveBinary(override string) (string, bool) {
	eff := override
	if eff == "" {
		eff = c.currentOverride()
	}
	return resolveBinaryForClient(antigravityDefaultBinary, eff, c.resolveRunner())
}

func (c *AntigravityClient) InspectClientHome(_ context.Context, configDirOverride string) contracts.ClientHomeInspection {
	return InspectClientHome(
		configDirOverride,
		antigravityDefaultConfigDir,
		antigravityInstructionFiles,
		antigravitySkillSubdirs,
		antigravityPluginSubdirs,
	)
}

func (c *AntigravityClient) CheckAvailability(ctx context.Context, cfg contracts.ProviderSettings) contracts.AvailabilityStatus {
	return checkClientAvailability(ctx, c.runtime(), cfg)
}

func (c *AntigravityClient) ProbeConnection(ctx context.Context, req contracts.ProbeRequest) (contracts.ConnectionTestResult, error) {
	return probeClientConnection(ctx, c.runtime(), req)
}

func (c *AntigravityClient) Complete(ctx context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error) {
	return completeViaRunner(ctx, c.runtime(), req)
}

func (c *AntigravityClient) Execute(ctx context.Context, req contracts.ExecuteRequest) (contracts.ExecuteResponse, error) {
	return executeViaRunner(ctx, c.runtime(), req)
}

// SetBinaryPath updates the live binary override for AntigravityClient and its underlying runner.
func (c *AntigravityClient) SetBinaryPath(path string) {
	expanded := expandBinaryOverride(path)
	c.mu.Lock()
	c.override = expanded
	c.mu.Unlock()

	if c.reg != nil {
		_ = c.reg.SetBinaryOverride(runners.RunnerAntigravity, expanded)
	}
	if c.direct != nil {
		if setter, ok := c.direct.(binaryPathSetter); ok {
			setter.SetBinaryPath(expanded)
		}
	}
}

func (c *AntigravityClient) currentOverride() string {
	c.mu.RLock()
	ov := c.override
	c.mu.RUnlock()
	return ov
}

func (c *AntigravityClient) resolveRunner() runners.Runner {
	if c.direct != nil {
		return c.direct
	}
	if c.reg != nil {
		if r, ok := c.reg.Get(runners.RunnerAntigravity); ok {
			return r
		}
	}
	return nil
}

func (c *AntigravityClient) runtime() clientAdapterRuntime {
	return clientAdapterRuntime{
		client:          c,
		resolveRunner:   c.resolveRunner,
		currentOverride: c.currentOverride,
		applyOverride:   c.SetBinaryPath,
		overrideMu:      &c.overrideMu,
		readyHint:       "Antigravity CLI (agy) ready (OAuth harness mode).",
		missingHint:     "Install Antigravity CLI (agy) or configure a custom binary path.",
	}
}

func antigravityModels() []contracts.ModelOption {
	return []contracts.ModelOption{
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
	}
}
