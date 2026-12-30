package client

import (
	"context"
	"sync"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/runners"
)

var _ contracts.AgentClient = (*CodexClient)(nil)

const (
	codexDefaultBinary    = "codex"
	codexDefaultConfigDir = "~/.codex"
	codexDefaultModel     = "o4-mini"
)

var (
	codexInstructionFiles = []string{"AGENTS.md", "config.toml"}
	codexSkillSubdirs     = []string{"skills"}
	codexPluginSubdirs    = []string{"plugins"}
)

// CodexClient is the atomic contracts.AgentClient adapter for OpenAI Codex CLI (`codex`).
type CodexClient struct {
	reg        *runners.Registry
	direct     runners.Runner
	mu         sync.RWMutex
	override   string
	overrideMu sync.Mutex
}

// NewCodexClient creates a CodexClient backed dynamically by reg.
func NewCodexClient(reg *runners.Registry) *CodexClient {
	return &CodexClient{reg: reg}
}

// NewCodexClientWithRunner creates a CodexClient bound directly to a specific Runner
// (for example, *runners.CodexRunner or a test stub).
func NewCodexClientWithRunner(r runners.Runner) *CodexClient {
	return &CodexClient{direct: r}
}

func (c *CodexClient) ID() string { return runners.RunnerCodex }

func (c *CodexClient) Category() contracts.Category { return contracts.CategoryClient }

func (c *CodexClient) DefaultBinary() string { return codexDefaultBinary }

func (c *CodexClient) DefaultClientConfigDir() string { return codexDefaultConfigDir }

func (c *CodexClient) InstructionFileNames() []string {
	out := make([]string, len(codexInstructionFiles))
	copy(out, codexInstructionFiles)
	return out
}

func (c *CodexClient) Metadata() contracts.ProviderMetadata {
	return contracts.ProviderMetadata{
		ID:                runners.RunnerCodex,
		Name:              "Codex CLI",
		Category:          contracts.CategoryClient,
		Priority:          3,
		Description:       "Isolated OpenAI Codex CLI harness with ephemeral workdir skill installation.",
		DefaultModel:      codexDefaultModel,
		RecommendedModels: codexModels(),
		AuthModes:         []string{runners.AuthModeOAuth, runners.AuthModeAPIKey},
		AuthHint:          "Codex CLI ready (OAuth harness mode). Add an OpenAI API key in Secrets for controlled mode.",
	}
}

func (c *CodexClient) Capabilities() contracts.ProviderCapabilities {
	_, supportsDirect := c.resolveRunner().(runners.DirectModelClient)
	return contracts.ProviderCapabilities{
		SupportsHarness:        true,
		SupportsControlled:     true,
		SupportsDirectComplete: supportsDirect,
		SupportsCustomEndpoint: false,
		LoopbackOnly:           false,
	}
}

func (c *CodexClient) ListModels(_ context.Context, _ contracts.ProviderSettings) ([]contracts.ModelOption, error) {
	return codexModels(), nil
}

func (c *CodexClient) ResolveBinary(override string) (string, bool) {
	eff := override
	if eff == "" {
		eff = c.currentOverride()
	}
	return resolveBinaryForClient(codexDefaultBinary, eff, c.resolveRunner())
}

func (c *CodexClient) InspectClientHome(_ context.Context, configDirOverride string) contracts.ClientHomeInspection {
	return InspectClientHome(
		configDirOverride,
		codexDefaultConfigDir,
		codexInstructionFiles,
		codexSkillSubdirs,
		codexPluginSubdirs,
	)
}

func (c *CodexClient) CheckAvailability(ctx context.Context, cfg contracts.ProviderSettings) contracts.AvailabilityStatus {
	return checkClientAvailability(ctx, c.runtime(), cfg)
}

func (c *CodexClient) ProbeConnection(ctx context.Context, req contracts.ProbeRequest) (contracts.ConnectionTestResult, error) {
	return probeClientConnection(ctx, c.runtime(), req)
}

func (c *CodexClient) Complete(ctx context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error) {
	return completeViaRunner(ctx, c.runtime(), req)
}

func (c *CodexClient) Execute(ctx context.Context, req contracts.ExecuteRequest) (contracts.ExecuteResponse, error) {
	return executeViaRunner(ctx, c.runtime(), req)
}

// SetBinaryPath updates the live binary override for CodexClient and its underlying runner.
func (c *CodexClient) SetBinaryPath(path string) {
	expanded := expandBinaryOverride(path)
	c.mu.Lock()
	c.override = expanded
	c.mu.Unlock()

	if c.reg != nil {
		_ = c.reg.SetBinaryOverride(runners.RunnerCodex, expanded)
	}
	if c.direct != nil {
		if setter, ok := c.direct.(binaryPathSetter); ok {
			setter.SetBinaryPath(expanded)
		}
	}
}

func (c *CodexClient) currentOverride() string {
	c.mu.RLock()
	ov := c.override
	c.mu.RUnlock()
	return ov
}

func (c *CodexClient) resolveRunner() runners.Runner {
	if c.direct != nil {
		return c.direct
	}
	if c.reg != nil {
		if r, ok := c.reg.Get(runners.RunnerCodex); ok {
			return r
		}
	}
	return nil
}

func (c *CodexClient) runtime() clientAdapterRuntime {
	return clientAdapterRuntime{
		client:          c,
		resolveRunner:   c.resolveRunner,
		currentOverride: c.currentOverride,
		applyOverride:   c.SetBinaryPath,
		overrideMu:      &c.overrideMu,
		readyHint:       "Codex CLI ready (OAuth harness mode). Add an OpenAI API key in Secrets for controlled mode.",
		missingHint:     "Install Codex CLI (codex) or configure a custom binary path.",
	}
}

func codexModels() []contracts.ModelOption {
	return []contracts.ModelOption{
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
	}
}
