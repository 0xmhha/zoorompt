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

func (c *AntigravityClient) ListModels(ctx context.Context, cfg contracts.ProviderSettings) ([]contracts.ModelOption, error) {
	r := c.resolveRunner()
	if ar, ok := r.(*runners.AntigravityRunner); ok {
		if _, found := c.ResolveBinary(cfg.BinaryPath); found {
			probeCtx, cancel := context.WithTimeout(ctx, defaultVersionProbeTimeout)
			discovered := ar.ListModels(probeCtx)
			cancel()
			if len(discovered) > 0 {
				out := make([]contracts.ModelOption, 0, len(discovered))
				for _, m := range discovered {
					id := strings.TrimSpace(m.ID)
					if id == "" {
						continue
					}
					label := strings.TrimSpace(m.Label)
					if label == "" {
						label = id
					}
					tier := strings.TrimSpace(m.Tier)
					if tier == "" {
						tier = "balanced"
					}
					out = append(out, contracts.ModelOption{
						ID:          id,
						Label:       label,
						Tier:        tier,
						Recommended: m.Recommended,
					})
				}
				if len(out) > 0 {
					return out, nil
				}
			}
		}
	}
	return antigravityModels(), nil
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
		{ID: "gemini-4-hydrogen-high", Label: "Gemini Hydrogen (High)", Tier: "balanced", Recommended: true},
		{ID: "gemini-4-hydrogen-medium", Label: "Gemini Hydrogen (Medium)", Tier: "fast", Recommended: false},
		{ID: "gemini-4-hydrogen-low", Label: "Gemini Hydrogen (Low)", Tier: "fast", Recommended: false},
	}
}
