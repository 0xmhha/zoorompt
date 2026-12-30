package client

import (
	"context"
	"sync"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/runners"
)

var _ contracts.AgentClient = (*ClaudeCodeClient)(nil)

const (
	claudeCodeDefaultBinary    = "claude"
	claudeCodeDefaultConfigDir = "~/.claude"
	claudeCodeDefaultModel     = "sonnet"
)

var (
	claudeCodeInstructionFiles = []string{"CLAUDE.md", "settings.json"}
	claudeCodeSkillSubdirs     = []string{"skills"}
	claudeCodePluginSubdirs    = []string{"plugins"}
)

// ClaudeCodeClient is the atomic contracts.AgentClient adapter for Claude Code CLI (`claude`).
type ClaudeCodeClient struct {
	reg        *runners.Registry
	direct     runners.Runner
	mu         sync.RWMutex
	override   string
	overrideMu sync.Mutex
}

// NewClaudeCodeClient creates a ClaudeCodeClient backed dynamically by reg.
func NewClaudeCodeClient(reg *runners.Registry) *ClaudeCodeClient {
	return &ClaudeCodeClient{reg: reg}
}

// NewClaudeCodeClientWithRunner creates a ClaudeCodeClient bound directly to a specific Runner
// (for example, *runners.ClaudeCodeRunner or a test stub).
func NewClaudeCodeClientWithRunner(r runners.Runner) *ClaudeCodeClient {
	return &ClaudeCodeClient{direct: r}
}

func (c *ClaudeCodeClient) ID() string { return runners.RunnerClaudeCode }

func (c *ClaudeCodeClient) Category() contracts.Category { return contracts.CategoryClient }

func (c *ClaudeCodeClient) DefaultBinary() string { return claudeCodeDefaultBinary }

func (c *ClaudeCodeClient) DefaultClientConfigDir() string { return claudeCodeDefaultConfigDir }

func (c *ClaudeCodeClient) InstructionFileNames() []string {
	out := make([]string, len(claudeCodeInstructionFiles))
	copy(out, claudeCodeInstructionFiles)
	return out
}

func (c *ClaudeCodeClient) Metadata() contracts.ProviderMetadata {
	return contracts.ProviderMetadata{
		ID:                runners.RunnerClaudeCode,
		Name:              "Claude Code CLI",
		Category:          contracts.CategoryClient,
		Priority:          1,
		Description:       "Isolated Claude Code CLI harness with full context capture, plugin-dir skill loading, and controlled mode.",
		DefaultModel:      claudeCodeDefaultModel,
		RecommendedModels: claudeCodeModels(),
		AuthModes:         []string{runners.AuthModeOAuth, runners.AuthModeAPIKey, runners.AuthModeAPIKeyHelper},
		AuthHint:          "Claude Code CLI ready (OAuth harness mode). Add an Anthropic API key in Secrets for controlled mode.",
	}
}

func (c *ClaudeCodeClient) Capabilities() contracts.ProviderCapabilities {
	return contracts.ProviderCapabilities{
		SupportsHarness:        true,
		SupportsControlled:     true,
		SupportsDirectComplete: true,
		SupportsCustomEndpoint: false,
		LoopbackOnly:           false,
	}
}

func (c *ClaudeCodeClient) ListModels(_ context.Context, _ contracts.ProviderSettings) ([]contracts.ModelOption, error) {
	return claudeCodeModels(), nil
}

func (c *ClaudeCodeClient) ResolveBinary(override string) (string, bool) {
	eff := override
	if eff == "" {
		eff = c.currentOverride()
	}
	return resolveBinaryForClient(claudeCodeDefaultBinary, eff, c.resolveRunner())
}

func (c *ClaudeCodeClient) InspectClientHome(_ context.Context, configDirOverride string) contracts.ClientHomeInspection {
	return InspectClientHome(
		configDirOverride,
		claudeCodeDefaultConfigDir,
		claudeCodeInstructionFiles,
		claudeCodeSkillSubdirs,
		claudeCodePluginSubdirs,
	)
}

func (c *ClaudeCodeClient) CheckAvailability(ctx context.Context, cfg contracts.ProviderSettings) contracts.AvailabilityStatus {
	return checkClientAvailability(ctx, c.runtime(), cfg)
}

func (c *ClaudeCodeClient) ProbeConnection(ctx context.Context, req contracts.ProbeRequest) (contracts.ConnectionTestResult, error) {
	return probeClientConnection(ctx, c.runtime(), req)
}

func (c *ClaudeCodeClient) Complete(ctx context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error) {
	return completeViaRunner(ctx, c.runtime(), req)
}

func (c *ClaudeCodeClient) Execute(ctx context.Context, req contracts.ExecuteRequest) (contracts.ExecuteResponse, error) {
	return executeViaRunner(ctx, c.runtime(), req)
}

// SetBinaryPath updates the live binary override for ClaudeCodeClient and its underlying runner.
func (c *ClaudeCodeClient) SetBinaryPath(path string) {
	expanded := expandBinaryOverride(path)
	c.mu.Lock()
	c.override = expanded
	c.mu.Unlock()

	if c.reg != nil {
		_ = c.reg.SetBinaryOverride(runners.RunnerClaudeCode, expanded)
	}
	if c.direct != nil {
		if setter, ok := c.direct.(binaryPathSetter); ok {
			setter.SetBinaryPath(expanded)
		}
	}
}

func (c *ClaudeCodeClient) currentOverride() string {
	c.mu.RLock()
	ov := c.override
	c.mu.RUnlock()
	return ov
}

func (c *ClaudeCodeClient) resolveRunner() runners.Runner {
	if c.direct != nil {
		return c.direct
	}
	if c.reg != nil {
		if r, ok := c.reg.Get(runners.RunnerClaudeCode); ok {
			return r
		}
	}
	return nil
}

func (c *ClaudeCodeClient) runtime() clientAdapterRuntime {
	return clientAdapterRuntime{
		client:          c,
		resolveRunner:   c.resolveRunner,
		currentOverride: c.currentOverride,
		applyOverride:   c.SetBinaryPath,
		overrideMu:      &c.overrideMu,
		readyHint:       "Claude Code CLI ready (OAuth harness mode). Add an Anthropic API key in Secrets for controlled mode.",
		missingHint:     "Install Claude Code CLI (claude) or configure a custom binary path.",
	}
}

func claudeCodeModels() []contracts.ModelOption {
	return []contracts.ModelOption{
		{ID: "opus", Label: "Claude Opus (Latest)", Tier: "flagship", Recommended: true},
		{ID: "sonnet", Label: "Claude Sonnet (Latest)", Tier: "balanced", Recommended: true},
		{ID: "haiku", Label: "Claude Haiku (Latest)", Tier: "fast", Recommended: true},
		{ID: "opusplan", Label: "Claude Opus Plan + Sonnet", Tier: "flagship", Recommended: false},
		{ID: "claude-opus-4-6", Label: "Claude Opus 4.6", Tier: "flagship", Recommended: false},
		{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6", Tier: "balanced", Recommended: false},
		{ID: "claude-opus-4-5", Label: "Claude Opus 4.5", Tier: "flagship", Recommended: false},
		{ID: "claude-sonnet-4-5", Label: "Claude Sonnet 4.5", Tier: "balanced", Recommended: false},
		{ID: "claude-haiku-4-5", Label: "Claude Haiku 4.5", Tier: "fast", Recommended: false},
	}
}
