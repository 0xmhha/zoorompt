package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	defaultOllamaBaseURL = "http://127.0.0.1:11434"
	defaultOllamaModel   = "llama3.2:latest"
)

var ollamaStarterModels = []contracts.ModelOption{
	{ID: "llama3.2:latest", Label: "Llama 3.2 (Local)", Tier: "local", Recommended: true},
	{ID: "qwen2.5:14b", Label: "Qwen 2.5 14B (Local)", Tier: "local", Recommended: true},
	{ID: "gemma3:latest", Label: "Gemma 3 (Local)", Tier: "local", Recommended: false},
}

// OllamaAPIProvider implements contracts.ModelAPIProvider for local loopback-only Ollama
// inference, supporting both native OllamaRunner and OpenAI-compatible `/v1` mode while
// unconditionally rejecting non-loopback custom base URLs (D-10d, D-16, RT-10).
type OllamaAPIProvider struct {
	registry *runners.Registry
	client   *OpenAICompatClient
}

var _ contracts.ModelAPIProvider = (*OllamaAPIProvider)(nil)

// NewOllamaAPIProvider constructs a strictly loopback-only OllamaAPIProvider.
func NewOllamaAPIProvider(registry *runners.Registry, client *OpenAICompatClient) *OllamaAPIProvider {
	if client == nil {
		client = NewOpenAICompatClient(nil, nil, nil)
	}
	return &OllamaAPIProvider{
		registry: registry,
		client:   client,
	}
}

func (p *OllamaAPIProvider) ID() string                   { return ProviderOllama }
func (p *OllamaAPIProvider) Category() contracts.Category { return contracts.CategoryAPI }
func (p *OllamaAPIProvider) DefaultBaseURL() string       { return defaultOllamaBaseURL }
func (p *OllamaAPIProvider) AuthKind() contracts.AuthKind { return contracts.AuthLoopback }
func (p *OllamaAPIProvider) SecretKeyName() string        { return "" }
func (p *OllamaAPIProvider) SupportsCustomEndpoint() bool { return true }
func (p *OllamaAPIProvider) IsLoopbackOnly(_ string) bool { return true }

func (p *OllamaAPIProvider) Metadata() contracts.ProviderMetadata {
	return contracts.ProviderMetadata{
		ID:                p.ID(),
		Name:              "Ollama (Local Loopback)",
		Category:          contracts.CategoryAPI,
		Priority:          6,
		Description:       "Local loopback-only Ollama runtime (127.0.0.1 / localhost / ::1) eligible for local-only prompt analysis with zero cloud egress.",
		DefaultModel:      defaultOllamaModel,
		RecommendedModels: cloneModelOptions(ollamaStarterModels),
		AuthModes:         []string{runners.AuthModeLocal},
		AuthHint:          "Local loopback only (no API key required). Start Ollama on 127.0.0.1:11434.",
	}
}

func (p *OllamaAPIProvider) Capabilities() contracts.ProviderCapabilities {
	return contracts.ProviderCapabilities{
		SupportsHarness:        false,
		SupportsControlled:     true,
		SupportsDirectComplete: true,
		SupportsCustomEndpoint: true,
		LoopbackOnly:           true,
	}
}

func (p *OllamaAPIProvider) ListModels(ctx context.Context, cfg contracts.ProviderSettings) ([]contracts.ModelOption, error) {
	effective := effectiveBaseURL(cfg.BaseURL, defaultOllamaBaseURL)
	normalized, _, err := ValidateEndpointURL(effective, false)
	if err != nil {
		return nil, err
	}

	probeCtx, cancel := context.WithTimeout(ctx, defaultModelListLimit)
	defer cancel()

	var discovered []string
	switch {
	case strings.EqualFold(strings.TrimSpace(cfg.EndpointMode), "openai_compat"):
		if p.client != nil {
			discovered, _ = p.client.ListModels(probeCtx, normalized, "", false)
		}
	case isDefaultOllamaBaseURL(normalized) && p.registry != nil && (p.client == nil || p.client.Transport == nil):
		if rnr, ok := p.registry.Get(ProviderOllama); ok {
			if or, ok := rnr.(*runners.OllamaRunner); ok {
				discovered, _ = or.ListLocalModels(probeCtx)
			}
		}
	default:
		if p.client != nil {
			discovered, _ = p.listLocalTagsViaLoopback(probeCtx, normalized)
		}
	}

	if len(discovered) == 0 {
		return cloneModelOptions(ollamaStarterModels), nil
	}

	opts := make([]contracts.ModelOption, 0, len(discovered))
	seen := make(map[string]struct{}, len(discovered))
	for _, m := range discovered {
		id := strings.TrimSpace(m)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		opts = append(opts, contracts.ModelOption{
			ID:          id,
			Label:       id + " (Local)",
			Tier:        "local",
			Recommended: len(opts) < 2,
		})
	}
	if len(opts) == 0 {
		return cloneModelOptions(ollamaStarterModels), nil
	}
	return opts, nil
}

func (p *OllamaAPIProvider) CheckAvailability(ctx context.Context, cfg contracts.ProviderSettings) contracts.AvailabilityStatus {
	effective := effectiveBaseURL(cfg.BaseURL, defaultOllamaBaseURL)
	normalized, _, err := ValidateEndpointURL(effective, false)
	if err != nil {
		return contracts.AvailabilityStatus{
			Available:   false,
			AuthReady:   false,
			EndpointURL: effective,
			AuthHint:    "Ollama strictly requires a loopback endpoint (127.0.0.1, localhost, or ::1).",
			Remediation: err.Error(),
		}
	}

	probeCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	available := false
	version := ""

	switch {
	case strings.EqualFold(strings.TrimSpace(cfg.EndpointMode), "openai_compat"):
		if p.client != nil {
			if _, lerr := p.client.ListModels(probeCtx, normalized, "", false); lerr == nil {
				available = true
				version = "ollama-openai-v1"
			}
		}
	case isDefaultOllamaBaseURL(normalized) && p.registry != nil && (p.client == nil || p.client.Transport == nil):
		if rnr, ok := p.registry.Get(ProviderOllama); ok {
			if ver, verr := rnr.Version(probeCtx); verr == nil && strings.TrimSpace(ver) != "" {
				available = true
				version = strings.TrimSpace(ver)
			}
		}
	default:
		if p.client != nil {
			if ver, verr := p.probeLoopbackVersion(probeCtx, normalized); verr == nil {
				available = true
				version = ver
			}
		}
	}

	status := contracts.AvailabilityStatus{
		Available:   available,
		Version:     version,
		AuthReady:   available,
		EndpointURL: normalized,
	}
	if available {
		status.AuthHint = fmt.Sprintf("Local loopback Ollama verified at %s (no API key required).", normalized)
	} else {
		status.AuthHint = fmt.Sprintf("Ollama not reachable at %s.", normalized)
		status.Remediation = "Start Ollama listening on 127.0.0.1:11434 and pull a model (`ollama pull llama3.2`)."
	}
	return status
}

func (p *OllamaAPIProvider) HealthCheck(ctx context.Context, cfg contracts.ProviderSettings) (bool, string) {
	avail := p.CheckAvailability(ctx, cfg)
	if !avail.Available {
		return false, firstNonEmpty(avail.Remediation, "Ollama not reachable on loopback")
	}
	return true, fmt.Sprintf("Ollama ready at %s (%s)", avail.EndpointURL, firstNonEmpty(avail.Version, "local"))
}

func (p *OllamaAPIProvider) Complete(ctx context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error) {
	effective := effectiveBaseURL(req.Settings.BaseURL, defaultOllamaBaseURL)
	normalized, _, err := ValidateEndpointURL(effective, false)
	if err != nil {
		return contracts.CompleteResponse{}, err
	}

	model := firstNonEmpty(req.Model, req.Settings.DefaultModel, defaultOllamaModel)
	purpose := req.Purpose
	if purpose == "" {
		purpose = egress.PurposeRun
	}
	dataClass := req.DataClass
	if dataClass == "" {
		dataClass = store.ClassShareable
	}

	useOpenAICompat := strings.EqualFold(strings.TrimSpace(req.Settings.EndpointMode), "openai_compat")
	if !useOpenAICompat && isDefaultOllamaBaseURL(normalized) && p.registry != nil && (p.client == nil || p.client.Transport == nil) {
		if rnr, ok := p.registry.Get(ProviderOllama); ok {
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
					Target:                 firstNonEmpty(req.Target, ProviderOllama+":"+model),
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

	// OpenAI-compatible `/v1` mode or custom loopback URL via shared OpenAICompatClient.
	return p.client.ChatComplete(ctx, ChatCompleteInput{
		ProviderID:             p.ID(),
		BaseURL:                normalized,
		AllowRemote:            false,
		Model:                  model,
		SystemPrompt:           req.SystemPrompt,
		UserPrompt:             req.UserPrompt,
		MaxTokens:              req.MaxTokens,
		JSONMode:               req.JSONMode,
		Purpose:                purpose,
		DataClass:              dataClass,
		Actor:                  firstNonEmpty(req.Actor, "host"),
		Target:                 firstNonEmpty(req.Target, ProviderOllama+":"+model),
		AuthorConfirmedConsent: req.AuthorConfirmedConsent,
		PreAuthorized:          req.PreAuthorized,
	})
}

func (p *OllamaAPIProvider) ProbeConnection(ctx context.Context, req contracts.ProbeRequest) (contracts.ConnectionTestResult, error) {
	effective := effectiveBaseURL(req.Settings.BaseURL, defaultOllamaBaseURL)
	if _, _, err := ValidateEndpointURL(effective, false); err != nil {
		return contracts.ConnectionTestResult{
			OK:          false,
			ProviderID:  p.ID(),
			Category:    contracts.CategoryAPI,
			Model:       firstNonEmpty(req.Model, req.Settings.DefaultModel, defaultOllamaModel),
			Error:       err.Error(),
			Remediation: ollamaRemediation(err),
		}, nil
	}

	timeout := req.Timeout
	if timeout <= 0 {
		timeout = defaultProbeTimeout
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	model := firstNonEmpty(req.Model, req.Settings.DefaultModel)
	if model == "" {
		if opts, lerr := p.ListModels(probeCtx, req.Settings); lerr == nil && len(opts) > 0 {
			model = opts[0].ID
		} else {
			model = defaultOllamaModel
		}
	}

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
		res.Remediation = ollamaRemediation(err)
		return res, nil
	}

	res.OK = true
	res.AnsweredModel = firstNonEmpty(resp.AnsweredModel, model)
	res.ReplyPreview = truncatePreview(resp.Text, 120)
	return res, nil
}

func (p *OllamaAPIProvider) listLocalTagsViaLoopback(ctx context.Context, normalizedBase string) ([]string, error) {
	body, status, err := p.client.DoLoopbackGET(ctx, normalizedBase+"/api/tags", "ollama:tags", 4<<20)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("ollama /api/tags HTTP %d", status)
	}
	var payload struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode ollama /api/tags: %w", err)
	}
	out := make([]string, 0, len(payload.Models))
	for _, m := range payload.Models {
		if id := firstNonEmpty(m.Name, m.Model); id != "" {
			out = append(out, id)
		}
	}
	return out, nil
}

func (p *OllamaAPIProvider) probeLoopbackVersion(ctx context.Context, normalizedBase string) (string, error) {
	body, status, err := p.client.DoLoopbackGET(ctx, normalizedBase+"/api/version", "ollama:version", 1<<20)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("ollama /api/version HTTP %d", status)
	}
	var payload struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(body, &payload); err == nil && strings.TrimSpace(payload.Version) != "" {
		return strings.TrimSpace(payload.Version), nil
	}
	return "ollama-local", nil
}

func isDefaultOllamaBaseURL(normalized string) bool {
	trimmed := strings.TrimRight(strings.ToLower(strings.TrimSpace(normalized)), "/")
	return trimmed == "" || trimmed == defaultOllamaBaseURL
}

func ollamaRemediation(err error) string {
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, ErrRemoteEndpointNotAllowed) || errors.Is(err, egress.ErrNonLoopbackAddress):
		return "Ollama is strictly loopback-only. Use http://127.0.0.1:11434, http://localhost:11434, or http://[::1]:11434."
	case errors.Is(err, egress.ErrRedirectRefused):
		return "HTTP redirects are refused on loopback clients (D-10d). Point directly to your local Ollama port."
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "deadline exceeded"):
		return "Local Ollama probe timed out. Ensure the model is loaded (`ollama list`) and retry."
	default:
		return "Start Ollama on 127.0.0.1:11434 and verify the selected model is pulled (`ollama pull llama3.2`)."
	}
}
