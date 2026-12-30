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
	defaultHuggingFaceBaseURL = "https://router.huggingface.co/v1"
	defaultHuggingFaceModel   = "Qwen/Qwen2.5-72B-Instruct"
)

var huggingFaceStarterModels = []contracts.ModelOption{
	{ID: "Qwen/Qwen2.5-72B-Instruct", Label: "Qwen 2.5 72B Instruct", Tier: "flagship", Recommended: true},
	{ID: "meta-llama/Llama-3.3-70B-Instruct", Label: "Llama 3.3 70B Instruct", Tier: "flagship", Recommended: true},
	{ID: "deepseek-ai/DeepSeek-R1", Label: "DeepSeek R1", Tier: "reasoning", Recommended: false},
	{ID: "mistralai/Mistral-Small-24B-Instruct-2501", Label: "Mistral Small 24B Instruct", Tier: "balanced", Recommended: false},
}

// HuggingFaceAPIProvider implements contracts.ModelAPIProvider as a first-class provider
// supporting both:
//  1. HuggingFace Inference Router (`https://router.huggingface.co/v1`, Keychain `huggingface_token`)
//  2. Self-hosted TGI / vLLM OpenAI-compatible endpoints (local loopback `http://127.0.0.1:8000/v1`
//     with zero token required, OR remote HTTPS endpoints with Keychain `huggingface_token`).
type HuggingFaceAPIProvider struct {
	client  *OpenAICompatClient
	secrets *secrets.Store
}

var _ contracts.ModelAPIProvider = (*HuggingFaceAPIProvider)(nil)

// NewHuggingFaceAPIProvider constructs a HuggingFaceAPIProvider backed by OpenAICompatClient.
func NewHuggingFaceAPIProvider(client *OpenAICompatClient, sec *secrets.Store) *HuggingFaceAPIProvider {
	if client == nil {
		client = NewOpenAICompatClient(nil, sec, nil)
	}
	return &HuggingFaceAPIProvider{
		client:  client,
		secrets: sec,
	}
}

func (p *HuggingFaceAPIProvider) ID() string                   { return ProviderHuggingFace }
func (p *HuggingFaceAPIProvider) Category() contracts.Category { return contracts.CategoryAPI }
func (p *HuggingFaceAPIProvider) DefaultBaseURL() string       { return defaultHuggingFaceBaseURL }
func (p *HuggingFaceAPIProvider) AuthKind() contracts.AuthKind { return contracts.AuthHFToken }
func (p *HuggingFaceAPIProvider) SecretKeyName() string        { return string(secrets.HuggingFaceToken) }
func (p *HuggingFaceAPIProvider) SupportsCustomEndpoint() bool { return true }

func (p *HuggingFaceAPIProvider) IsLoopbackOnly(baseURLOverride string) bool {
	return IsLoopbackEndpoint(effectiveBaseURL(baseURLOverride, defaultHuggingFaceBaseURL))
}

func (p *HuggingFaceAPIProvider) Metadata() contracts.ProviderMetadata {
	return contracts.ProviderMetadata{
		ID:                p.ID(),
		Name:              "HuggingFace / TGI·vLLM",
		Category:          contracts.CategoryAPI,
		Priority:          7,
		Description:       "HuggingFace Inference Router (https://router.huggingface.co/v1) or self-hosted OpenAI-compatible TGI/vLLM endpoints.",
		DefaultModel:      defaultHuggingFaceModel,
		RecommendedModels: cloneModelOptions(huggingFaceStarterModels),
		AuthModes:         []string{string(contracts.AuthHFToken), string(contracts.AuthLoopback)},
		AuthHint:          "Remote HF Router uses OS Keychain huggingface_token; local loopback TGI/vLLM requires no remote token.",
	}
}

func (p *HuggingFaceAPIProvider) Capabilities() contracts.ProviderCapabilities {
	return contracts.ProviderCapabilities{
		SupportsHarness:        false,
		SupportsControlled:     true,
		SupportsDirectComplete: true,
		SupportsCustomEndpoint: true,
		LoopbackOnly:           false,
	}
}

func (p *HuggingFaceAPIProvider) ListModels(ctx context.Context, cfg contracts.ProviderSettings) ([]contracts.ModelOption, error) {
	effective := effectiveBaseURL(cfg.BaseURL, defaultHuggingFaceBaseURL)
	normalized, isLoopback, err := ValidateEndpointURL(effective, true)
	if err != nil {
		return nil, err
	}

	starters := cloneModelOptions(huggingFaceStarterModels)
	if p.client == nil {
		return starters, nil
	}

	probeCtx, cancel := context.WithTimeout(ctx, defaultModelListLimit)
	liveIDs, listErr := p.client.ListModels(probeCtx, normalized, secrets.HuggingFaceToken, true)
	cancel()
	if listErr != nil || len(liveIDs) == 0 {
		return starters, nil
	}

	tier := "balanced"
	if isLoopback {
		tier = "local"
	}
	return mergeStarterAndLiveModels(starters, liveIDs, tier, isLoopback), nil
}

func (p *HuggingFaceAPIProvider) CheckAvailability(ctx context.Context, cfg contracts.ProviderSettings) contracts.AvailabilityStatus {
	effective := effectiveBaseURL(cfg.BaseURL, defaultHuggingFaceBaseURL)
	normalized, isLoopback, err := ValidateEndpointURL(effective, true)
	if err != nil {
		return contracts.AvailabilityStatus{
			Available:   false,
			AuthReady:   false,
			EndpointURL: effective,
			AuthHint:    "Invalid HuggingFace / TGI·vLLM endpoint URL.",
			Remediation: err.Error(),
		}
	}

	if isLoopback {
		return contracts.AvailabilityStatus{
			Available:   true,
			Version:     "tgi-vllm-local",
			AuthReady:   true,
			EndpointURL: normalized,
			AuthHint:    fmt.Sprintf("Local loopback TGI/vLLM endpoint (%s) — no remote HuggingFace token required.", normalized),
		}
	}

	authReady := hasSecret(ctx, p.secrets, secrets.HuggingFaceToken)
	status := contracts.AvailabilityStatus{
		Available:   true,
		Version:     "hf-router-v1",
		AuthReady:   authReady,
		EndpointURL: normalized,
	}
	if authReady {
		status.AuthHint = "HuggingFace access token configured in local non-synced OS Keychain."
	} else {
		status.AuthHint = "Add a HuggingFace access token (huggingface_token) in Settings -> Secrets, or point to a local loopback TGI/vLLM server."
		status.Remediation = "Configure huggingface_token in local non-synced OS Keychain (or switch endpoint to local 127.0.0.1 TGI/vLLM)."
	}
	return status
}

func (p *HuggingFaceAPIProvider) HealthCheck(ctx context.Context, cfg contracts.ProviderSettings) (bool, string) {
	avail := p.CheckAvailability(ctx, cfg)
	if !avail.Available {
		return false, firstNonEmpty(avail.Remediation, "HuggingFace endpoint invalid")
	}
	if !avail.AuthReady {
		return false, firstNonEmpty(avail.Remediation, "HuggingFace token missing")
	}
	return true, fmt.Sprintf("HuggingFace / TGI·vLLM ready (%s)", avail.EndpointURL)
}

func (p *HuggingFaceAPIProvider) Complete(ctx context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error) {
	effective := effectiveBaseURL(req.Settings.BaseURL, defaultHuggingFaceBaseURL)
	normalized, _, err := ValidateEndpointURL(effective, true)
	if err != nil {
		return contracts.CompleteResponse{}, err
	}

	model := firstNonEmpty(req.Model, req.Settings.DefaultModel, defaultHuggingFaceModel)
	purpose := req.Purpose
	if purpose == "" {
		purpose = egress.PurposeRun
	}
	dataClass := req.DataClass
	if dataClass == "" {
		dataClass = store.ClassShareable
	}

	return p.client.ChatComplete(ctx, ChatCompleteInput{
		ProviderID:             p.ID(),
		BaseURL:                normalized,
		AllowRemote:            true,
		SecretKey:              secrets.HuggingFaceToken,
		RequireSecretForRemote: true,
		Model:                  model,
		SystemPrompt:           req.SystemPrompt,
		UserPrompt:             req.UserPrompt,
		MaxTokens:              req.MaxTokens,
		JSONMode:               req.JSONMode,
		Purpose:                purpose,
		DataClass:              dataClass,
		Actor:                  firstNonEmpty(req.Actor, "host"),
		Target:                 firstNonEmpty(req.Target, ProviderHuggingFace+":"+model),
		AuthorConfirmedConsent: req.AuthorConfirmedConsent,
		PreAuthorized:          req.PreAuthorized,
	})
}

func (p *HuggingFaceAPIProvider) ProbeConnection(ctx context.Context, req contracts.ProbeRequest) (contracts.ConnectionTestResult, error) {
	effective := effectiveBaseURL(req.Settings.BaseURL, defaultHuggingFaceBaseURL)
	model := firstNonEmpty(req.Model, req.Settings.DefaultModel, defaultHuggingFaceModel)

	_, isLoopback, err := ValidateEndpointURL(effective, true)
	if err != nil {
		return contracts.ConnectionTestResult{
			OK:          false,
			ProviderID:  p.ID(),
			Category:    contracts.CategoryAPI,
			Model:       model,
			Error:       err.Error(),
			Remediation: hfRemediation(err, false),
		}, nil
	}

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
	resp, callErr := p.Complete(probeCtx, contracts.CompleteRequest{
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
	if callErr != nil {
		res.OK = false
		res.Error = callErr.Error()
		res.Remediation = hfRemediation(callErr, isLoopback)
		return res, nil
	}

	res.OK = true
	res.AnsweredModel = firstNonEmpty(resp.AnsweredModel, model)
	res.ReplyPreview = truncatePreview(resp.Text, 120)
	return res, nil
}

func mergeStarterAndLiveModels(starters []contracts.ModelOption, liveIDs []string, liveTier string, prioritizeLive bool) []contracts.ModelOption {
	seen := make(map[string]struct{}, len(starters)+len(liveIDs))
	out := make([]contracts.ModelOption, 0, len(starters)+len(liveIDs))

	if prioritizeLive {
		for idx, rawID := range liveIDs {
			id := strings.TrimSpace(rawID)
			if id == "" {
				continue
			}
			if _, dup := seen[id]; dup {
				continue
			}
			seen[id] = struct{}{}
			out = append(out, contracts.ModelOption{
				ID:          id,
				Label:       id,
				Tier:        liveTier,
				Recommended: idx == 0,
			})
		}
		for _, st := range starters {
			if _, dup := seen[st.ID]; dup {
				continue
			}
			seen[st.ID] = struct{}{}
			out = append(out, st)
		}
		return out
	}

	for _, st := range starters {
		if st.ID == "" {
			continue
		}
		seen[st.ID] = struct{}{}
		out = append(out, st)
	}
	for _, rawID := range liveIDs {
		id := strings.TrimSpace(rawID)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, contracts.ModelOption{
			ID:          id,
			Label:       id,
			Tier:        liveTier,
			Recommended: false,
		})
	}
	return out
}

func hfRemediation(err error, isLoopback bool) string {
	msg := strings.ToLower(err.Error())
	switch {
	case errors.Is(err, ErrInsecureRemoteEndpoint):
		return "Remote HuggingFace / TGI·vLLM endpoints must use https:// (plain http:// is permitted only for local loopback 127.0.0.1/localhost/::1)."
	case errors.Is(err, egress.ErrRedirectRefused):
		return "HTTP redirects are refused for security. Configure the direct canonical /v1 endpoint URL."
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "deadline exceeded"):
		return "HuggingFace / TGI·vLLM probe timed out. Check server load, endpoint URL, or try another model."
	case errors.Is(err, runners.ErrProviderKeyMissing) || strings.Contains(msg, "401") || strings.Contains(msg, "unauthorized"):
		if isLoopback {
			return "Your local TGI/vLLM endpoint rejected the request as unauthorized. Check server auth flags or store a token in huggingface_token."
		}
		return "Configure a valid HuggingFace access token (huggingface_token) in Settings -> Secrets (OS Keychain)."
	case isLoopback:
		return "Verify your local TGI or vLLM server is listening on the configured loopback port and serving /v1/chat/completions."
	default:
		return "Verify your HuggingFace token, endpoint URL (https://router.huggingface.co/v1), and model ID, then retry."
	}
}
