package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	defaultAnthropicBaseURL = "https://api.anthropic.com"
	defaultAnthropicModel   = "claude-sonnet-4-6"
)

var anthropicStarterModels = []contracts.ModelOption{
	{ID: "claude-opus-4-6", Label: "Claude Opus 4.6", Tier: "flagship", Recommended: true},
	{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6", Tier: "balanced", Recommended: true},
	{ID: "claude-opus-4-5", Label: "Claude Opus 4.5", Tier: "flagship", Recommended: false},
	{ID: "claude-sonnet-4-5", Label: "Claude Sonnet 4.5", Tier: "balanced", Recommended: false},
	{ID: "claude-haiku-4-5", Label: "Claude Haiku 4.5", Tier: "fast", Recommended: false},
}

// AnthropicAPIProvider implements contracts.ModelAPIProvider for Anthropic's Messages API
// by delegating direct completion and connection probes to the registered `claudeapi` runner.
type AnthropicAPIProvider struct {
	registry *runners.Registry
	secrets  *secrets.Store
}

var _ contracts.ModelAPIProvider = (*AnthropicAPIProvider)(nil)

// NewAnthropicAPIProvider constructs an AnthropicAPIProvider.
func NewAnthropicAPIProvider(registry *runners.Registry, sec *secrets.Store) *AnthropicAPIProvider {
	return &AnthropicAPIProvider{
		registry: registry,
		secrets:  sec,
	}
}

func (p *AnthropicAPIProvider) ID() string                    { return ProviderAnthropic }
func (p *AnthropicAPIProvider) Category() contracts.Category  { return contracts.CategoryAPI }
func (p *AnthropicAPIProvider) DefaultBaseURL() string        { return defaultAnthropicBaseURL }
func (p *AnthropicAPIProvider) AuthKind() contracts.AuthKind  { return contracts.AuthAPIKey }
func (p *AnthropicAPIProvider) SecretKeyName() string         { return string(secrets.AnthropicAPIKey) }
func (p *AnthropicAPIProvider) SupportsCustomEndpoint() bool  { return false }
func (p *AnthropicAPIProvider) IsLoopbackOnly(_ string) bool  { return false }

func (p *AnthropicAPIProvider) Metadata() contracts.ProviderMetadata {
	return contracts.ProviderMetadata{
		ID:                p.ID(),
		Name:              "Anthropic API (Claude)",
		Category:          contracts.CategoryAPI,
		Priority:          4,
		Description:       "Direct Anthropic Messages API for controlled runs, review, and prompt optimization.",
		DefaultModel:      defaultAnthropicModel,
		RecommendedModels: cloneModelOptions(anthropicStarterModels),
		AuthModes:         []string{runners.AuthModeAPIKey},
		AuthHint:          "Requires Anthropic API key stored in local non-synced OS Keychain (anthropic_api_key).",
	}
}

func (p *AnthropicAPIProvider) Capabilities() contracts.ProviderCapabilities {
	return contracts.ProviderCapabilities{
		SupportsHarness:        false,
		SupportsControlled:     true,
		SupportsDirectComplete: true,
		SupportsCustomEndpoint: false,
		LoopbackOnly:           false,
	}
}

func (p *AnthropicAPIProvider) ListModels(_ context.Context, _ contracts.ProviderSettings) ([]contracts.ModelOption, error) {
	return cloneModelOptions(anthropicStarterModels), nil
}

func (p *AnthropicAPIProvider) CheckAvailability(ctx context.Context, _ contracts.ProviderSettings) contracts.AvailabilityStatus {
	authReady := hasSecret(ctx, p.secrets, secrets.AnthropicAPIKey)
	version := ""
	available := false

	if p.registry != nil {
		if rnr, ok := p.registry.Get(ProviderAnthropic); ok {
			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			ver, err := rnr.Version(probeCtx)
			cancel()
			if err == nil && strings.TrimSpace(ver) != "" {
				version = strings.TrimSpace(ver)
				available = true
			}
		}
	}

	status := contracts.AvailabilityStatus{
		Available:   available,
		Version:     version,
		AuthReady:   authReady,
		EndpointURL: p.DefaultBaseURL(),
	}
	switch {
	case !available:
		status.AuthHint = "Anthropic API runner is not registered in this instance."
		status.Remediation = "Ensure the claudeapi runner is registered in runners.Registry."
	case !authReady:
		status.AuthHint = "Add an Anthropic API key (anthropic_api_key) in Settings -> Secrets."
		status.Remediation = "Configure anthropic_api_key in local non-synced OS Keychain."
	default:
		status.AuthHint = "Anthropic API key configured in local non-synced Keychain."
	}
	return status
}

func (p *AnthropicAPIProvider) HealthCheck(ctx context.Context, cfg contracts.ProviderSettings) (bool, string) {
	avail := p.CheckAvailability(ctx, cfg)
	if !avail.Available {
		return false, firstNonEmpty(avail.Remediation, "Anthropic API runner unavailable")
	}
	if !avail.AuthReady {
		return false, firstNonEmpty(avail.Remediation, "Anthropic API key missing")
	}
	return true, fmt.Sprintf("Anthropic API ready (%s)", firstNonEmpty(avail.Version, "messages"))
}

func (p *AnthropicAPIProvider) Complete(ctx context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error) {
	if p.registry == nil {
		return contracts.CompleteResponse{}, fmt.Errorf("%w: %s", runners.ErrRunnerNotFound, ProviderAnthropic)
	}
	rnr, ok := p.registry.Get(ProviderAnthropic)
	if !ok {
		return contracts.CompleteResponse{}, fmt.Errorf("%w: %s", runners.ErrRunnerNotFound, ProviderAnthropic)
	}
	dmc, ok := rnr.(runners.DirectModelClient)
	if !ok {
		return contracts.CompleteResponse{}, fmt.Errorf("runner %q does not implement DirectModelClient", ProviderAnthropic)
	}

	model := firstNonEmpty(req.Model, req.Settings.DefaultModel, defaultAnthropicModel)
	purpose := req.Purpose
	if purpose == "" {
		purpose = egress.PurposeRun
	}
	dataClass := req.DataClass
	if dataClass == "" {
		dataClass = store.ClassShareable
	}

	start := time.Now()
	resp, err := dmc.Complete(ctx, runners.DirectRequest{
		Model:                  model,
		Effort:                 req.Effort,
		SystemPrompt:           req.SystemPrompt,
		UserPrompt:             req.UserPrompt,
		MaxTokens:              req.MaxTokens,
		JSONMode:               req.JSONMode,
		Purpose:                purpose,
		DataClass:              dataClass,
		Actor:                  firstNonEmpty(req.Actor, "host"),
		Target:                 firstNonEmpty(req.Target, ProviderAnthropic+":"+model),
		AuthorConfirmedConsent: req.AuthorConfirmedConsent,
		PreAuthorized:          req.PreAuthorized,
	})
	if err != nil {
		return contracts.CompleteResponse{}, err
	}

	latencyMS := resp.DurationMS
	if latencyMS <= 0 {
		latencyMS = time.Since(start).Milliseconds()
	}
	return contracts.CompleteResponse{
		ProviderID:    p.ID(),
		Text:          resp.Text,
		AnsweredModel: firstNonEmpty(resp.AnsweredModel, model),
		TokensIn:      int(resp.TokensIn),
		TokensOut:     int(resp.TokensOut),
		LatencyMS:     latencyMS,
	}, nil
}

func (p *AnthropicAPIProvider) ProbeConnection(ctx context.Context, req contracts.ProbeRequest) (contracts.ConnectionTestResult, error) {
	model := firstNonEmpty(req.Model, req.Settings.DefaultModel, defaultAnthropicModel)
	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultProbeTimeout
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	avail := p.CheckAvailability(probeCtx, req.Settings)
	res := contracts.ConnectionTestResult{
		ProviderID: p.ID(),
		Category:   contracts.CategoryAPI,
		Model:      model,
		Version:    avail.Version,
	}

	start := time.Now()
	resp, err := p.Complete(probeCtx, contracts.CompleteRequest{
		ProviderID:   p.ID(),
		Model:        model,
		Effort:       req.Effort,
		SystemPrompt: probePromptSystem,
		UserPrompt:   probePromptUser,
		MaxTokens:    32,
		Purpose:      egress.PurposeRun,
		DataClass:    store.ClassShareable,
		Actor:        "host",
		Target:       "probe:" + p.ID(),
		Settings:     req.Settings,
	})
	res.LatencyMS = time.Since(start).Milliseconds()
	if err != nil {
		res.OK = false
		res.Error = err.Error()
		res.Remediation = anthropicRemediation(err)
		return res, nil
	}

	res.OK = true
	res.AnsweredModel = firstNonEmpty(resp.AnsweredModel, model)
	res.ReplyPreview = truncatePreview(resp.Text, 120)
	return res, nil
}

func anthropicRemediation(err error) string {
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "deadline exceeded"):
		return "Anthropic API probe timed out. Check network connectivity and retry."
	case errors.Is(err, runners.ErrProviderKeyMissing) || strings.Contains(msg, "api key") || strings.Contains(msg, "401") || strings.Contains(msg, "unauthorized"):
		return "Configure a valid anthropic_api_key in Settings -> Secrets (stored in local non-synced OS Keychain)."
	default:
		return "Verify your Anthropic API key, model ID, and outbound network connectivity, then retry."
	}
}
