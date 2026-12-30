// Package api implements the atomic LLM Model API layer for Unified AgentManager:
// a shared OpenAI-compatible HTTP client (OpenAICompatClient), four isolated
// ModelAPIProvider implementations (Anthropic, OpenAI, Ollama, HuggingFace / TGI·vLLM),
// and AgentAPIManager (Manager).
//
// Security invariants:
//   - N-06: Pure Go stdlib only (CGO_ENABLED=0).
//   - N-08: API keys/tokens are fetched from OS Keychain strictly inside HTTP header
//     construction and NEVER logged, echoed in errors, or serialized.
//   - D-10a / D-10d / RT-10: Every outbound call routes through egress.Gate.Prepare
//     (DestLoopbackModel for loopback, DestModelProvider for HTTPS remote), uses
//     egress.NewLoopbackHTTPClient for loopback dialing, refuses ALL 3xx redirects,
//     and rejects plain http:// non-loopback endpoints fail-closed.
package api

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	// Canonical LLM API provider identifiers.
	ProviderAnthropic   = runners.RunnerClaudeAPI // "claudeapi"
	ProviderOpenAI      = runners.RunnerOpenAI    // "openai"
	ProviderOllama      = runners.RunnerOllama    // "ollama"
	ProviderHuggingFace = "huggingface"

	defaultHTTPTimeout    = 60 * time.Second
	defaultProbeTimeout   = 25 * time.Second
	defaultModelListLimit = 4 * time.Second
	maxAPIResponseBytes   = 16 << 20 // 16 MiB cap

	probePromptSystem = "You are a connection health probe. Reply with OK only."
	probePromptUser   = "Reply with OK only."
)

var (
	// ErrInvalidEndpointURL is returned when a configured API base URL is malformed or uses an unsupported scheme.
	ErrInvalidEndpointURL = errors.New("invalid API endpoint URL")
	// ErrInsecureRemoteEndpoint is returned fail-closed when a non-loopback endpoint uses plain http:// instead of https://.
	ErrInsecureRemoteEndpoint = errors.New("non-loopback endpoint must use https:// (fail-closed)")
	// ErrRemoteEndpointNotAllowed is returned when a loopback-only provider (e.g. Ollama) is given a non-loopback URL.
	ErrRemoteEndpointNotAllowed = errors.New("non-loopback endpoint is not allowed for this loopback-only provider")
)

// IsLoopbackEndpoint reports whether rawURL parses to an http(s) URL whose host is
// strictly one of 127.0.0.1, localhost, or ::1 (with no embedded userinfo).
func IsLoopbackEndpoint(rawURL string) bool {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return false
	}
	if u.User != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

// ValidateEndpointURL validates and normalizes an API endpoint URL fail-closed:
//   - Loopback hosts (127.0.0.1, localhost, ::1) allow http:// or https://.
//   - Remote non-loopback hosts require allowRemote == true AND strictly https://.
//   - Embedded URL userinfo (user:pass@host) is unconditionally refused.
func ValidateEndpointURL(rawURL string, allowRemote bool) (normalized string, isLoopback bool, err error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", false, fmt.Errorf("%w: empty URL", ErrInvalidEndpointURL)
	}
	u, parseErr := url.Parse(trimmed)
	if parseErr != nil {
		return "", false, fmt.Errorf("%w: %v", ErrInvalidEndpointURL, parseErr)
	}
	if u.User != nil {
		return "", false, fmt.Errorf("%w: userinfo is not permitted in endpoint URL", ErrInvalidEndpointURL)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return "", false, fmt.Errorf("%w: unsupported scheme %q", ErrInvalidEndpointURL, u.Scheme)
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return "", false, fmt.Errorf("%w: missing host", ErrInvalidEndpointURL)
	}

	u.Scheme = scheme
	normalized = strings.TrimRight(u.String(), "/")
	isLoopback = host == "127.0.0.1" || host == "localhost" || host == "::1"

	if !isLoopback {
		if !allowRemote {
			return "", false, fmt.Errorf("%w (%w): %q", ErrRemoteEndpointNotAllowed, egress.ErrNonLoopbackAddress, host)
		}
		if scheme != "https" {
			return "", false, fmt.Errorf("%w: %q", ErrInsecureRemoteEndpoint, host)
		}
	}

	return normalized, isLoopback, nil
}

// OpenAICompatClient is a shared, pure-Go HTTP client for OpenAI-compatible
// `/v1/chat/completions` and `/v1/models` endpoints (OpenAI, Ollama /v1,
// HuggingFace Inference Router, and self-hosted TGI/vLLM).
type OpenAICompatClient struct {
	Gate      *egress.Gate
	Secrets   *secrets.Store
	Transport http.RoundTripper // optional injectable RoundTripper for offline tests
	Timeout   time.Duration     // optional default timeout (defaults to 60s)
}

// NewOpenAICompatClient constructs a shared OpenAICompatClient.
func NewOpenAICompatClient(gate *egress.Gate, sec *secrets.Store, transport http.RoundTripper) *OpenAICompatClient {
	return &OpenAICompatClient{
		Gate:      gate,
		Secrets:   sec,
		Transport: transport,
		Timeout:   defaultHTTPTimeout,
	}
}

// ChatCompleteInput configures a single-turn OpenAI-compatible chat completion call.
type ChatCompleteInput struct {
	ProviderID             string
	BaseURL                string
	AllowRemote            bool
	SecretKey              secrets.Key
	RequireSecretForRemote bool
	Model                  string
	SystemPrompt           string
	UserPrompt             string
	MaxTokens              int
	Temperature            *float64
	JSONMode               bool
	Purpose                egress.Purpose
	DataClass              store.DataClass
	Actor                  string
	Target                 string
	AuthorConfirmedConsent bool
	PreAuthorized          bool
	Timeout                time.Duration
}

// ChatComplete executes a single-turn POST to `<baseURL>/chat/completions` (normalizing `/v1`)
// with mandatory endpoint validation, egress.Gate authorization, redirect refusal, and zero-leak
// Keychain Bearer token injection.
func (c *OpenAICompatClient) ChatComplete(ctx context.Context, in ChatCompleteInput) (contracts.CompleteResponse, error) {
	if c == nil {
		return contracts.CompleteResponse{}, errors.New("openai-compat client is nil")
	}
	normalized, isLoopback, err := ValidateEndpointURL(in.BaseURL, in.AllowRemote)
	if err != nil {
		return contracts.CompleteResponse{}, err
	}
	model := strings.TrimSpace(in.Model)
	if model == "" {
		return contracts.CompleteResponse{}, fmt.Errorf("%w: model is required", runners.ErrInvalidSpec)
	}

	messages := make([]map[string]string, 0, 2)
	if strings.TrimSpace(in.SystemPrompt) != "" {
		messages = append(messages, map[string]string{
			"role":    "system",
			"content": in.SystemPrompt,
		})
	}
	if strings.TrimSpace(in.UserPrompt) != "" {
		messages = append(messages, map[string]string{
			"role":    "user",
			"content": in.UserPrompt,
		})
	}
	if len(messages) == 0 {
		return contracts.CompleteResponse{}, fmt.Errorf("%w: userPrompt is required", runners.ErrInvalidSpec)
	}

	bodyMap := map[string]any{
		"model":    model,
		"messages": messages,
		"stream":   false,
	}
	if in.MaxTokens > 0 {
		bodyMap["max_tokens"] = in.MaxTokens
	}
	if in.Temperature != nil {
		bodyMap["temperature"] = *in.Temperature
	}
	if in.JSONMode {
		bodyMap["response_format"] = map[string]any{"type": "json_object"}
	}

	payload, err := json.Marshal(bodyMap)
	if err != nil {
		return contracts.CompleteResponse{}, fmt.Errorf("marshal chat completion request: %w", err)
	}

	endpoint := chatCompletionsEndpoint(normalized)

	// Load optional Bearer secret from Keychain (strictly for Authorization header; never logged).
	var secretVal secrets.Value
	hasToken := false
	if in.SecretKey != "" {
		if c.Secrets != nil {
			if val, gerr := c.Secrets.Get(ctx, in.SecretKey); gerr == nil {
				secretVal = val
				hasToken = true
			}
		}
		if !hasToken && !isLoopback && in.RequireSecretForRemote {
			return contracts.CompleteResponse{}, fmt.Errorf("%w: %s", runners.ErrProviderKeyMissing, in.SecretKey)
		}
	}

	// Enforce egress.Gate.Prepare unless caller explicitly pre-authorized.
	if c.Gate != nil && !in.PreAuthorized {
		destKind := egress.DestModelProvider
		if isLoopback {
			destKind = egress.DestLoopbackModel
		}
		purpose := in.Purpose
		if purpose == "" {
			purpose = egress.PurposeRun
		}
		dataClass := in.DataClass
		if dataClass == "" {
			dataClass = store.ClassShareable
		}
		actor := strings.TrimSpace(in.Actor)
		if actor == "" {
			actor = "host"
		}
		target := strings.TrimSpace(in.Target)
		if target == "" {
			target = firstNonEmpty(in.ProviderID, "openai-compat") + ":" + model
		}

		prepared, perr := c.Gate.Prepare(ctx, egress.Request{
			Actor:                  actor,
			Target:                 target,
			Destination:            endpoint,
			DestKind:               destKind,
			Purpose:                purpose,
			DataClass:              dataClass,
			AuthorConfirmedConsent: in.AuthorConfirmedConsent,
			ContentType:            "application/json",
		}, payload)
		if perr != nil {
			return contracts.CompleteResponse{}, perr
		}
		payload = prepared.Payload
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return contracts.CompleteResponse{}, fmt.Errorf("build chat completion request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if hasToken {
		httpReq.Header.Set("Authorization", "Bearer "+secretVal.RevealString())
	}

	httpClient := c.httpClient(isLoopback, in.Timeout)
	start := time.Now()
	resp, err := httpClient.Do(httpReq)
	latencyMS := time.Since(start).Milliseconds()
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return contracts.CompleteResponse{}, c.redactErr(err, secretVal, hasToken)
	}

	rawBody, err := readBoundedBody(resp.Body, maxAPIResponseBytes)
	if err != nil {
		return contracts.CompleteResponse{}, fmt.Errorf("read chat completion response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := strings.TrimSpace(string(rawBody))
		if hasToken {
			msg = secrets.RedactText(msg, []secrets.Value{secretVal})
		}
		if len(msg) > 512 {
			msg = msg[:512] + "..."
		}
		return contracts.CompleteResponse{}, fmt.Errorf("endpoint HTTP %d: %s", resp.StatusCode, msg)
	}

	var parsed struct {
		Model   string `json:"model"`
		Choices []struct {
			Message struct {
				Role             string `json:"role"`
				Content          string `json:"content"`
				ReasoningContent string `json:"reasoning_content"`
			} `json:"message"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error,omitempty"`
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return contracts.CompleteResponse{}, fmt.Errorf("decode chat completion response: %w", err)
	}
	if parsed.Error != nil && strings.TrimSpace(parsed.Error.Message) != "" {
		errMsg := strings.TrimSpace(parsed.Error.Message)
		if hasToken {
			errMsg = secrets.RedactText(errMsg, []secrets.Value{secretVal})
		}
		return contracts.CompleteResponse{}, fmt.Errorf("provider error: %s", errMsg)
	}

	var text string
	if len(parsed.Choices) > 0 {
		text = parsed.Choices[0].Message.Content
		if strings.TrimSpace(text) == "" && strings.TrimSpace(parsed.Choices[0].Message.ReasoningContent) != "" {
			text = parsed.Choices[0].Message.ReasoningContent
		}
	}

	answeredModel := strings.TrimSpace(parsed.Model)
	if answeredModel == "" {
		answeredModel = model
	}

	return contracts.CompleteResponse{
		ProviderID:    in.ProviderID,
		Text:          text,
		AnsweredModel: answeredModel,
		TokensIn:      parsed.Usage.PromptTokens,
		TokensOut:     parsed.Usage.CompletionTokens,
		LatencyMS:     latencyMS,
	}, nil
}

// ListModels queries GET `<baseURL>/models` (normalizing `/v1`) and returns deduplicated,
// lexicographically sorted model IDs.
func (c *OpenAICompatClient) ListModels(ctx context.Context, baseURL string, secretKey secrets.Key, allowRemote bool) ([]string, error) {
	if c == nil {
		return nil, errors.New("openai-compat client is nil")
	}
	normalized, isLoopback, err := ValidateEndpointURL(baseURL, allowRemote)
	if err != nil {
		return nil, err
	}
	endpoint := modelsEndpoint(normalized)

	var secretVal secrets.Value
	hasToken := false
	if secretKey != "" && c.Secrets != nil {
		if val, gerr := c.Secrets.Get(ctx, secretKey); gerr == nil {
			secretVal = val
			hasToken = true
		}
	}

	if c.Gate != nil {
		destKind := egress.DestModelProvider
		if isLoopback {
			destKind = egress.DestLoopbackModel
		}
		if _, perr := c.Gate.Prepare(ctx, egress.Request{
			Actor:       "host",
			Target:      "models:list",
			Destination: endpoint,
			DestKind:    destKind,
			Purpose:     egress.PurposeRun,
			DataClass:   store.ClassShareable,
		}, nil); perr != nil {
			return nil, perr
		}
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build models list request: %w", err)
	}
	httpReq.Header.Set("Accept", "application/json")
	if hasToken {
		httpReq.Header.Set("Authorization", "Bearer "+secretVal.RevealString())
	}

	httpClient := c.httpClient(isLoopback, 10*time.Second)
	resp, err := httpClient.Do(httpReq)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return nil, c.redactErr(err, secretVal, hasToken)
	}

	rawBody, err := readBoundedBody(resp.Body, 4<<20)
	if err != nil {
		return nil, fmt.Errorf("read models list response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("models endpoint HTTP %d", resp.StatusCode)
	}

	return parseOpenAIModelIDs(rawBody)
}

// DoLoopbackGET executes a strictly loopback-only HTTP GET request (used by Ollama
// native `/api/tags` and `/api/version` endpoints when using custom loopback URLs or mock transports).
func (c *OpenAICompatClient) DoLoopbackGET(ctx context.Context, rawURL, target string, maxBytes int64) ([]byte, int, error) {
	if c == nil {
		return nil, 0, errors.New("openai-compat client is nil")
	}
	normalized, _, err := ValidateEndpointURL(rawURL, false)
	if err != nil {
		return nil, 0, err
	}
	if c.Gate != nil {
		if _, perr := c.Gate.Prepare(ctx, egress.Request{
			Actor:       "host",
			Target:      firstNonEmpty(target, "loopback:get"),
			Destination: normalized,
			DestKind:    egress.DestLoopbackModel,
			Purpose:     egress.PurposeRun,
			DataClass:   store.ClassShareable,
		}, nil); perr != nil {
			return nil, 0, perr
		}
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, normalized, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("build loopback GET request: %w", err)
	}
	httpReq.Header.Set("Accept", "application/json")

	httpClient := c.httpClient(true, 10*time.Second)
	resp, err := httpClient.Do(httpReq)
	if resp != nil && resp.Body != nil {
		defer resp.Body.Close()
	}
	if err != nil {
		return nil, 0, err
	}
	if maxBytes <= 0 {
		maxBytes = 4 << 20
	}
	body, err := readBoundedBody(resp.Body, maxBytes)
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return body, resp.StatusCode, nil
}

func (c *OpenAICompatClient) httpClient(isLoopback bool, overrideTimeout time.Duration) *http.Client {
	timeout := overrideTimeout
	if timeout <= 0 {
		timeout = c.Timeout
	}
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}

	refuseRedirects := func(req *http.Request, _ []*http.Request) error {
		return fmt.Errorf("%w: attempted redirect to %s", egress.ErrRedirectRefused, req.URL.Redacted())
	}

	if c.Transport != nil {
		return &http.Client{
			Timeout:       timeout,
			Transport:     c.Transport,
			CheckRedirect: refuseRedirects,
		}
	}
	if isLoopback {
		return egress.NewLoopbackHTTPClient(timeout, nil)
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy: http.ProxyFromEnvironment,
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
			MaxIdleConns:        8,
			IdleConnTimeout:     60 * time.Second,
			TLSHandshakeTimeout: 10 * time.Second,
		},
		CheckRedirect: refuseRedirects,
	}
}

func (c *OpenAICompatClient) redactErr(err error, secretVal secrets.Value, hasToken bool) error {
	if err == nil || !hasToken {
		return err
	}
	// Preserve sentinel unwrapping (e.g., egress.ErrRedirectRefused) while ensuring
	// raw secrets can never leak through error strings.
	raw := secretVal.RevealString()
	if len(raw) >= 6 && strings.Contains(err.Error(), raw) {
		return errors.New(secrets.RedactText(err.Error(), []secrets.Value{secretVal}))
	}
	return err
}

func chatCompletionsEndpoint(normalizedBase string) string {
	base := strings.TrimRight(strings.TrimSpace(normalizedBase), "/")
	if strings.HasSuffix(base, "/chat/completions") {
		return base
	}
	if strings.HasSuffix(base, "/v1") {
		return base + "/chat/completions"
	}
	return base + "/v1/chat/completions"
}

func modelsEndpoint(normalizedBase string) string {
	base := strings.TrimRight(strings.TrimSpace(normalizedBase), "/")
	if strings.HasSuffix(base, "/models") {
		return base
	}
	if strings.HasSuffix(base, "/v1") {
		return base + "/models"
	}
	return base + "/v1/models"
}

func parseOpenAIModelIDs(raw []byte) ([]string, error) {
	seen := make(map[string]struct{})
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" {
			seen[id] = struct{}{}
		}
	}

	var envelope struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		Models []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &envelope); err == nil {
		for _, item := range envelope.Data {
			add(item.ID)
		}
		for _, item := range envelope.Models {
			add(firstNonEmpty(item.ID, item.Name))
		}
	} else {
		var bare []struct {
			ID string `json:"id"`
		}
		if err2 := json.Unmarshal(raw, &bare); err2 != nil {
			return nil, fmt.Errorf("decode models list response: %w", err)
		}
		for _, item := range bare {
			add(item.ID)
		}
	}

	ids := make([]string, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids, nil
}

func readBoundedBody(r io.Reader, limit int64) ([]byte, error) {
	if limit <= 0 {
		limit = maxAPIResponseBytes
	}
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("response body exceeded %d byte limit", limit)
	}
	return data, nil
}

func hasSecret(ctx context.Context, sec *secrets.Store, key secrets.Key) bool {
	if sec == nil || key == "" {
		return false
	}
	st, err := sec.Status(ctx)
	if err != nil {
		return false
	}
	return st[key]
}

func effectiveBaseURL(override, defaultURL string) string {
	if trimmed := strings.TrimSpace(override); trimmed != "" {
		return trimmed
	}
	return strings.TrimSpace(defaultURL)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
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

func cloneModelOptions(src []contracts.ModelOption) []contracts.ModelOption {
	out := make([]contracts.ModelOption, len(src))
	copy(out, src)
	return out
}
