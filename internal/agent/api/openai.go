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
	defaultOpenAIBaseURL = "https://api.openai.com/v1"
	defaultOpenAIModel   = "gpt-4o"
)

var openaiStarterModels = []contracts.ModelOption{
	{ID: "gpt-5.4", Label: "GPT-5.4", Tier: "flagship", Recommended: true},
	{ID: "gpt-5", Label: "GPT-5", Tier: "flagship", Recommended: true},
	{ID: "gpt-4.1", Label: "GPT-4.1", Tier: "balanced", Recommended: false},
	{ID: "gpt-4.1-mini", Label: "GPT-4.1 mini", Tier: "fast", Recommended: false},
	{ID: "gpt-4o", Label: "GPT-4o", Tier: "balanced", Recommended: true},
	{ID: "o4-mini", Label: "o4-mini", Tier: "reasoning", Recommended: false},
	{ID: "o3", Label: "o3", Tier: "flagship", Recommended: false},
}

// OpenAIAPIProvider implements contracts.ModelAPIProvider for OpenAI API and custom
// HTTPS / loopback OpenAI-compatible endpoints.
type OpenAIAPIProvider struct {
	registry *runners.Registry
	client   *OpenAICompatClient
	secrets  *secrets.Store
}

var _ contracts.ModelAPIProvider = (*OpenAIAPIProvider)(nil)

// NewOpenAIAPIProvider constructs an OpenAIAPIProvider backed by the registered `openai`
// runner (for default endpoint) and shared OpenAICompatClient (for custom endpoints or fallback).
func NewOpenAIAPIProvider(registry *runners.Registry, client *OpenAICompatClient, sec *secrets.Store) *OpenAIAPIProvider {
	if client == nil {
		client = NewOpenAICompatClient(nil, sec, nil)
	}
	return &OpenAIAPIProvider{
		registry: registry,
		client:   client,
		secrets:  sec,
	}
}

func (p *OpenAIAPIProvider) ID() string                   { return ProviderOpenAI }
func (p *OpenAIAPIProvider) Category() contracts.Category { return contracts.CategoryAPI }
func (p *OpenAIAPIProvider) DefaultBaseURL() string       { return defaultOpenAIBaseURL }
func (p *OpenAIAPIProvider) AuthKind() contracts.AuthKind { return contracts.AuthAPIKey }
func (p *OpenAIAPIProvider) SecretKeyName() string        { return string(secrets.OpenAIAPIKey) }
func (p *OpenAIAPIProvider) SupportsCustomEndpoint() bool { return true }

func (p *OpenAIAPIProvider) IsLoopbackOnly(baseURLOverride string) bool {
	return IsLoopbackEndpoint(effectiveBaseURL(baseURLOverride, defaultOpenAIBaseURL))
}

func (p *OpenAIAPIProvider) Metadata() contracts.ProviderMetadata {
	return contracts.ProviderMetadata{
		ID:                p.ID(),
		Name:              "OpenAI API",
		Category:          contracts.CategoryAPI,
		Priority:          5,
		Description:       "Direct OpenAI Chat Completions API with optional custom HTTPS or loopback OpenAI-compatible endpoint.",
		DefaultModel:      defaultOpenAIModel,
		RecommendedModels: cloneModelOptions(openaiStarterModels),
		AuthModes:         []string{runners.AuthModeAPIKey},
		AuthHint:          "Requires OpenAI API key stored in local non-synced OS Keychain (openai_api_key).",
	}
}

func (p *OpenAIAPIProvider) Capabilities() contracts.ProviderCapabilities {
	return contracts.ProviderCapabilities{
		SupportsHarness:        false,
		SupportsControlled:     true,
		SupportsDirectComplete: true,
		SupportsCustomEndpoint: true,
		LoopbackOnly:           false,
	}
}

func (p *OpenAIAPIProvider) ListModels(ctx context.Context, cfg contracts.ProviderSettings) ([]contracts.ModelOption, error) {
	effective := effectiveBaseURL(cfg.BaseURL, defaultOpenAIBaseURL)
	normalized, _, err := ValidateEndpointURL(effective, true)
	if err != nil {
		return nil, err
	}

	opts := cloneModelOptions(openaiStarterModels)
	if !isDefaultOpenAIBaseURL(cfg.BaseURL) && p.client != nil {
		probeCtx, cancel := context.WithTimeout(ctx, defaultModelListLimit)
		liveIDs, listErr := p.client.ListModels(probeCtx, normalized, secrets.OpenAIAPIKey, true)
		cancel()
		if listErr == nil && len(liveIDs) > 0 {
			opts = mergeStarterAndLiveModels(opts, liveIDs, "balanced", false)
		}
	}
	return opts, nil
}

func (p *OpenAIAPIProvider) CheckAvailability(ctx context.Context, cfg contracts.ProviderSettings) contracts.AvailabilityStatus {
	effective := effectiveBaseURL(cfg.BaseURL, defaultOpenAIBaseURL)
	normalized, isLoopback, err := ValidateEndpointURL(effective, true)
	if err != nil {
		return contracts.AvailabilityStatus{
			Available:   false,
			AuthReady:   false,
			EndpointURL: effective,
			AuthHint:    "Invalid OpenAI endpoint URL.",
			Remediation: err.Error(),
		}
	}

	version := "openai-compat-v1"
	if isDefaultOpenAIBaseURL(cfg.BaseURL) && p.registry != nil {
		if rnr, ok := p.registry.Get(ProviderOpenAI); ok {
			probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			ver, verr := rnr.Version(probeCtx)
			cancel()
			if verr == nil && strings.TrimSpace(ver) != "" {
				version = strings.TrimSpace(ver)
			}
		}
	}

	authReady := isLoopback || hasSecret(ctx, p.secrets, secrets.OpenAIAPIKey)
	status := contracts.AvailabilityStatus{
		Available:   true,
		Version:     version,
		AuthReady:   authReady,
		EndpointURL: normalized,
	}
	switch {
	case isLoopback:
		status.AuthHint = fmt.Sprintf("Local loopback OpenAI-compatible endpoint (%s).", normalized)
	case authReady:
		status.AuthHint = "OpenAI API key configured in local non-synced Keychain."
	default:
		status.AuthHint = "Add an OpenAI API key (openai_api_key) in Settings -> Secrets."
		status.Remediation = "Configure openai_api_key in local non-synced OS Keychain."
	}
	return status
}

func (p *OpenAIAPIProvider) HealthCheck(ctx context.Context, cfg contracts.ProviderSettings) (bool, string) {
	avail := p.CheckAvailability(ctx, cfg)
	if !avail.Available {
		return false, firstNonEmpty(avail.Remediation, "OpenAI API endpoint unavailable")
	}
	if !avail.AuthReady {
		return false, firstNonEmpty(avail.Remediation, "OpenAI API key missing")
	}
	return true, fmt.Sprintf("OpenAI API ready (%s)", avail.EndpointURL)
}

func (p *OpenAIAPIProvider) Complete(ctx context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error) {
	effective := effectiveBaseURL(req.Settings.BaseURL, defaultOpenAIBaseURL)
	normalized, _, err := ValidateEndpointURL(effective, true)
	if err != nil {
		return contracts.CompleteResponse{}, err
	}

	model := firstNonEmpty(req.Model, req.Settings.DefaultModel, defaultOpenAIModel)
	purpose := req.Purpose
	if purpose == "" {
		purpose = egress.PurposeRun
	}
	dataClass := req.DataClass
	if dataClass == "" {
		dataClass = store.ClassShareable
	}

	// Delegate to the registered OpenAIRunner when using the default endpoint.
	if isDefaultOpenAIBaseURL(req.Settings.BaseURL) && p.registry != nil {
		if rnr, ok := p.registry.Get(ProviderOpenAI); ok {
			if dmc, ok := rnr.(runners.DirectModelClient); ok {
				start := time.Now()
				resp, derr := dmc.Complete(ctx, runners.DirectRequest{
					Model:                  model,
					Effort:                 req.Effort,
					SystemPrompt:           req.SystemPrompt,
					UserPrompt:             req.UserPrompt,
					MaxTokens:              req.MaxTokens,
					JSONMode:               req.JSONMode,
					Purpose:                purpose,
					DataClass:              dataClass,
					Actor:                  firstNonEmpty(req.Actor, "host"),
					Target:                 firstNonEmpty(req.Target, ProviderOpenAI+":"+model),
					AuthorConfirmedConsent: req.AuthorConfirmedConsent,
					PreAuthorized:          req.PreAuthorized,
				})
				if derr != nil {
					return contracts.CompleteResponse{}, derr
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
		}
	}

	// Custom endpoint or clean fallback via shared OpenAICompatClient.
	return p.client.ChatComplete(ctx, ChatCompleteInput{
		ProviderID:             p.ID(),
		BaseURL:                normalized,
		AllowRemote:            true,
		SecretKey:              secrets.OpenAIAPIKey,
		RequireSecretForRemote: true,
		Model:                  model,
		SystemPrompt:           req.SystemPrompt,
		UserPrompt:             req.UserPrompt,
		MaxTokens:              req.MaxTokens,
		JSONMode:               req.JSONMode,
		Purpose:                purpose,
		DataClass:              dataClass,
		Actor:                  firstNonEmpty(req.Actor, "host"),
		Target:                 firstNonEmpty(req.Target, ProviderOpenAI+":"+model),
		AuthorConfirmedConsent: req.AuthorConfirmedConsent,
		PreAuthorized:          req.PreAuthorized,
	})
}

func (p *OpenAIAPIProvider) ProbeConnection(ctx context.Context, req contracts.ProbeRequest) (contracts.ConnectionTestResult, error) {
	model := firstNonEmpty(req.Model, req.Settings.DefaultModel, defaultOpenAIModel)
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
		res.Remediation = openaiRemediation(err)
		return res, nil
	}

	res.OK = true
	res.AnsweredModel = firstNonEmpty(resp.AnsweredModel, model)
	res.ReplyPreview = truncatePreview(resp.Text, 120)
	return res, nil
}

func isDefaultOpenAIBaseURL(raw string) bool {
	trimmed := strings.TrimRight(strings.ToLower(strings.TrimSpace(raw)), "/")
	return trimmed == "" || trimmed == "https://api.openai.com" || trimmed == "https://api.openai.com/v1"
}

func openaiRemediation(err error) string {
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, ErrInsecureRemoteEndpoint):
		return "Remote custom endpoints must use https:// (plain http:// is only allowed for local loopback 127.0.0.1/localhost/::1)."
	case errors.Is(err, egress.ErrRedirectRefused):
		return "HTTP redirects are refused for security. Configure the canonical target endpoint URL directly."
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "deadline exceeded"):
		return "OpenAI API probe timed out. Check network connectivity or endpoint URL and retry."
	case errors.Is(err, runners.ErrProviderKeyMissing) || strings.Contains(msg, "api key") || strings.Contains(msg, "401") || strings.Contains(msg, "unauthorized"):
		return "Configure a valid openai_api_key in Settings -> Secrets (stored in local non-synced OS Keychain)."
	default:
		return "Verify your OpenAI API key, endpoint URL, and model ID, then retry."
	}
}
