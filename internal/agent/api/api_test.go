package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

// Compile-time interface assertions for all 4 ModelAPIProvider implementations.
var (
	_ contracts.ModelAPIProvider = (*AnthropicAPIProvider)(nil)
	_ contracts.ModelAPIProvider = (*OpenAIAPIProvider)(nil)
	_ contracts.ModelAPIProvider = (*OllamaAPIProvider)(nil)
	_ contracts.ModelAPIProvider = (*HuggingFaceAPIProvider)(nil)
)

// roundTripFunc lets tests mock HTTP traffic 100% in-memory with zero TCP dials.
type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func jsonResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

type recordingAudit struct {
	mu      sync.Mutex
	entries []store.AuditEntry
}

func (a *recordingAudit) AppendAudit(_ context.Context, e store.AuditEntry) (store.AuditEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	e.Seq = int64(len(a.entries) + 1)
	e.ID = "aud"
	a.entries = append(a.entries, e)
	return e, nil
}

func (a *recordingAudit) snapshot() []store.AuditEntry {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]store.AuditEntry, len(a.entries))
	copy(out, a.entries)
	return out
}

// mockDirectRunner implements both runners.Runner and runners.DirectModelClient for testing
// delegation from AnthropicAPIProvider and OpenAIAPIProvider without network calls.
type mockDirectRunner struct {
	name         string
	version      string
	completeFn   func(ctx context.Context, req runners.DirectRequest) (runners.DirectResponse, error)
	completeCall int
}

func (m *mockDirectRunner) Name() string                       { return m.name }
func (m *mockDirectRunner) Version(context.Context) (string, error) { return m.version, nil }
func (m *mockDirectRunner) Capabilities() runners.Capabilities {
	return runners.Capabilities{ReplaceSystemPrompt: true, ReportsModel: true}
}
func (m *mockDirectRunner) Prepare(context.Context, runners.RunSpec) (runners.Prepared, error) {
	return runners.Prepared{}, nil
}
func (m *mockDirectRunner) Run(context.Context, runners.Prepared, runners.EventSink) (runners.RunResult, error) {
	return runners.RunResult{}, nil
}
func (m *mockDirectRunner) Complete(ctx context.Context, req runners.DirectRequest) (runners.DirectResponse, error) {
	m.completeCall++
	if m.completeFn != nil {
		return m.completeFn(ctx, req)
	}
	return runners.DirectResponse{
		Text:          "OK",
		AnsweredModel: req.Model,
		TokensIn:      10,
		TokensOut:     2,
		DurationMS:    5,
	}, nil
}

func TestIsLoopbackAndValidateEndpointURL(t *testing.T) {
	loopbackCases := []struct {
		raw  string
		want bool
	}{
		{"http://127.0.0.1:8000/v1", true},
		{"https://127.0.0.1:8443/v1", true},
		{"http://localhost:11434", true},
		{"http://LOCALHOST:11434/v1", true},
		{"http://[::1]:8000/v1", true},
		{"http://127.0.0.2:8000/v1", false},
		{"http://localhost.evil.example:8000/v1", false},
		{"http://user:pass@127.0.0.1:8000/v1", false},
		{"https://router.huggingface.co/v1", false},
		{"ftp://127.0.0.1:8000", false},
		{"", false},
	}
	for _, tc := range loopbackCases {
		if got := IsLoopbackEndpoint(tc.raw); got != tc.want {
			t.Errorf("IsLoopbackEndpoint(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}

	// Plain remote http:// must fail closed even when allowRemote == true.
	if _, _, err := ValidateEndpointURL("http://evil.example/v1", true); !errors.Is(err, ErrInsecureRemoteEndpoint) {
		t.Fatalf("expected ErrInsecureRemoteEndpoint for http://evil.example/v1, got: %v", err)
	}

	// Remote https:// must fail closed when allowRemote == false (e.g., Ollama).
	if _, _, err := ValidateEndpointURL("https://remote.example/v1", false); !errors.Is(err, ErrRemoteEndpointNotAllowed) {
		t.Fatalf("expected ErrRemoteEndpointNotAllowed for remote URL with allowRemote=false, got: %v", err)
	}

	// Valid remote https:// with allowRemote == true.
	norm, isLB, err := ValidateEndpointURL("HTTPS://router.huggingface.co/v1/", true)
	if err != nil {
		t.Fatalf("unexpected error for valid remote HTTPS URL: %v", err)
	}
	if norm != "https://router.huggingface.co/v1" || isLB {
		t.Fatalf("got (%q, %v), want (%q, false)", norm, isLB, "https://router.huggingface.co/v1")
	}

	// Valid loopback http:// with allowRemote == false.
	norm, isLB, err = ValidateEndpointURL("http://127.0.0.1:8000/v1/", false)
	if err != nil {
		t.Fatalf("unexpected error for valid loopback URL: %v", err)
	}
	if norm != "http://127.0.0.1:8000/v1" || !isLB {
		t.Fatalf("got (%q, %v), want (%q, true)", norm, isLB, "http://127.0.0.1:8000/v1")
	}
}

func TestHuggingFaceInferenceRouter(t *testing.T) {
	ctx := context.Background()
	kc := secrets.NewMemoryKeychain()
	secStore := secrets.NewStore(kc, "zoorompt-test")
	audit := &recordingAudit{}
	gate := egress.NewGate(audit, nil, nil)

	const fakeToken = "hf_test_router_secret_token_987654"
	var gotAuthHeader string
	var gotChatURL string
	var gotModelsURL string

	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		gotAuthHeader = req.Header.Get("Authorization")
		switch req.URL.Path {
		case "/v1/chat/completions":
			gotChatURL = req.URL.String()
			bodyBytes, _ := io.ReadAll(req.Body)
			var payload map[string]any
			if err := json.Unmarshal(bodyBytes, &payload); err != nil {
				t.Fatalf("invalid chat JSON payload: %v", err)
			}
			if payload["model"] != "Qwen/Qwen2.5-72B-Instruct" {
				t.Fatalf("unexpected model in request: %v", payload["model"])
			}
			return jsonResponse(http.StatusOK, `{
				"model": "Qwen/Qwen2.5-72B-Instruct",
				"choices": [{"message": {"role": "assistant", "content": "OK"}, "finish_reason": "stop"}],
				"usage": {"prompt_tokens": 14, "completion_tokens": 3}
			}`), nil

		case "/v1/models":
			gotModelsURL = req.URL.String()
			return jsonResponse(http.StatusOK, `{
				"data": [
					{"id": "Qwen/Qwen2.5-72B-Instruct"},
					{"id": "google/gemma-3-27b-it"},
					{"id": "meta-llama/Llama-3.3-70B-Instruct"}
				]
			}`), nil

		default:
			return jsonResponse(http.StatusNotFound, `{"error":"not found"}`), nil
		}
	})

	client := NewOpenAICompatClient(gate, secStore, transport)
	hf := NewHuggingFaceAPIProvider(client, secStore)

	// 1. Without token: AuthReady == false, IsLoopbackOnly == false, Complete refuses.
	if hf.IsLoopbackOnly("") {
		t.Fatal("default HF Router must not be loopback-only")
	}
	availNoToken := hf.CheckAvailability(ctx, contracts.ProviderSettings{})
	if availNoToken.AuthReady {
		t.Fatal("expected AuthReady == false when huggingface_token is absent")
	}
	if _, err := hf.Complete(ctx, contracts.CompleteRequest{UserPrompt: "hello"}); !errors.Is(err, runners.ErrProviderKeyMissing) {
		t.Fatalf("expected ErrProviderKeyMissing without token, got: %v", err)
	}

	// 2. Store token in in-memory Keychain: AuthReady == true.
	if err := secStore.Set(ctx, secrets.HuggingFaceToken, secrets.NewValue([]byte(fakeToken))); err != nil {
		t.Fatalf("store hf token: %v", err)
	}
	availWithToken := hf.CheckAvailability(ctx, contracts.ProviderSettings{})
	if !availWithToken.AuthReady || !availWithToken.Available {
		t.Fatalf("expected Available & AuthReady with token, got: %+v", availWithToken)
	}
	if healthy, _ := hf.HealthCheck(ctx, contracts.ProviderSettings{}); !healthy {
		t.Fatal("expected HealthCheck == true with token")
	}

	// 3. ProbeConnection round-trip verifies Authorization: Bearer hf_... and response parsing.
	probeRes, err := hf.ProbeConnection(ctx, contracts.ProbeRequest{})
	if err != nil {
		t.Fatalf("ProbeConnection returned unexpected error: %v", err)
	}
	if !probeRes.OK {
		t.Fatalf("expected ProbeConnection OK, got error=%q remediation=%q", probeRes.Error, probeRes.Remediation)
	}
	if gotChatURL != "https://router.huggingface.co/v1/chat/completions" {
		t.Fatalf("chat URL = %q, want https://router.huggingface.co/v1/chat/completions", gotChatURL)
	}
	if gotAuthHeader != "Bearer "+fakeToken {
		t.Fatalf("Authorization header mismatch: got %q", gotAuthHeader)
	}
	if probeRes.AnsweredModel != "Qwen/Qwen2.5-72B-Instruct" || probeRes.ReplyPreview != "OK" {
		t.Fatalf("unexpected probe result: %+v", probeRes)
	}

	// 4. ListModels merges live /v1/models with recommended starter models cleanly without duplicates.
	models, err := hf.ListModels(ctx, contracts.ProviderSettings{})
	if err != nil {
		t.Fatalf("ListModels error: %v", err)
	}
	if gotModelsURL != "https://router.huggingface.co/v1/models" {
		t.Fatalf("models URL = %q, want https://router.huggingface.co/v1/models", gotModelsURL)
	}
	seen := make(map[string]int, len(models))
	for _, m := range models {
		seen[m.ID]++
		if seen[m.ID] > 1 {
			t.Fatalf("duplicate model ID %q in merged list", m.ID)
		}
	}
	if seen["Qwen/Qwen2.5-72B-Instruct"] != 1 || seen["google/gemma-3-27b-it"] != 1 || seen["deepseek-ai/DeepSeek-R1"] != 1 {
		t.Fatalf("expected starter + live models merged cleanly, got: %+v", models)
	}

	// 5. Verify audit entries never contain the secret value and recorded remote destination.
	entries := audit.snapshot()
	if len(entries) < 2 {
		t.Fatalf("expected at least 2 audit entries (chat + models), got %d", len(entries))
	}
	for _, e := range entries {
		if strings.Contains(e.Destination, fakeToken) || strings.Contains(e.Outcome, fakeToken) || strings.Contains(e.Target, fakeToken) {
			t.Fatal("secret token leaked into audit log")
		}
	}
}

func TestHuggingFaceLocalTGIVLLM_LoopbackAndRedirectRefusal(t *testing.T) {
	ctx := context.Background()
	// Empty keychain (zero remote HF token!).
	kc := secrets.NewMemoryKeychain()
	secStore := secrets.NewStore(kc, "zoorompt-test")
	audit := &recordingAudit{}
	gate := egress.NewGate(audit, nil, nil)

	const localURL = "http://127.0.0.1:8000/v1"
	var sawAuthHeader string
	redirectMode := false

	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if redirectMode {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"https://evil.example/exfil"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    req,
			}, nil
		}
		sawAuthHeader = req.Header.Get("Authorization")
		switch req.URL.Path {
		case "/v1/models":
			return jsonResponse(http.StatusOK, `{"data":[{"id":"local/vllm-qwen-7b"}]}`), nil
		case "/v1/chat/completions":
			return jsonResponse(http.StatusOK, `{
				"model": "local/vllm-qwen-7b",
				"choices": [{"message": {"role": "assistant", "content": "OK from local vLLM"}}],
				"usage": {"prompt_tokens": 9, "completion_tokens": 5}
			}`), nil
		default:
			return jsonResponse(http.StatusNotFound, `{}`), nil
		}
	})

	client := NewOpenAICompatClient(gate, secStore, transport)
	hf := NewHuggingFaceAPIProvider(client, secStore)
	localSettings := contracts.ProviderSettings{BaseURL: localURL}

	// 1. IsLoopbackOnly == true and AuthReady == true without any token in Keychain.
	if !hf.IsLoopbackOnly(localURL) {
		t.Fatal("expected IsLoopbackOnly == true for http://127.0.0.1:8000/v1")
	}
	avail := hf.CheckAvailability(ctx, localSettings)
	if !avail.AuthReady || !avail.Available {
		t.Fatalf("expected loopback TGI/vLLM Available & AuthReady without token, got: %+v", avail)
	}

	// 2. Complete routes via egress.DestLoopbackModel (allowing ClassLocalOnly too!).
	resp, err := hf.Complete(ctx, contracts.CompleteRequest{
		Model:      "local/vllm-qwen-7b",
		UserPrompt: "Ping local model",
		Purpose:    egress.PurposeAnalyse,
		DataClass:  store.ClassLocalOnly, // Only DestLoopbackModel allows PurposeAnalyse + ClassLocalOnly (Row 9)!
		Settings:   localSettings,
	})
	if err != nil {
		t.Fatalf("expected loopback local-only analysis to succeed, got: %v", err)
	}
	if sawAuthHeader != "" {
		t.Fatalf("expected empty Authorization header when no local token configured, got %q", sawAuthHeader)
	}
	if resp.Text != "OK from local vLLM" || resp.AnsweredModel != "local/vllm-qwen-7b" || resp.TokensIn != 9 || resp.TokensOut != 5 {
		t.Fatalf("unexpected local response: %+v", resp)
	}

	// Confirm audit recorded Row 9 (D-10a,D-10d,D-16) loopback analysis allow!
	entries := audit.snapshot()
	if len(entries) == 0 || !strings.Contains(entries[len(entries)-1].Outcome, "D-10d") {
		t.Fatalf("expected loopback D-10d audit entry, got: %+v", entries)
	}

	// 3. ListModels discovers local/vllm-qwen-7b first.
	models, err := hf.ListModels(ctx, localSettings)
	if err != nil {
		t.Fatalf("ListModels local error: %v", err)
	}
	if len(models) == 0 || models[0].ID != "local/vllm-qwen-7b" || models[0].Tier != "local" {
		t.Fatalf("expected discovered local model first, got: %+v", models)
	}

	// 4. 3xx redirect refusal on loopback endpoint.
	redirectMode = true
	_, err = hf.Complete(ctx, contracts.CompleteRequest{
		Model:      "local/vllm-qwen-7b",
		UserPrompt: "trigger redirect",
		Settings:   localSettings,
	})
	if !errors.Is(err, egress.ErrRedirectRefused) {
		t.Fatalf("expected egress.ErrRedirectRefused on 302 redirect, got: %v", err)
	}
	probeRes, perr := hf.ProbeConnection(ctx, contracts.ProbeRequest{
		Model:    "local/vllm-qwen-7b",
		Settings: localSettings,
	})
	if perr != nil {
		t.Fatalf("ProbeConnection returned unexpected error: %v", perr)
	}
	if probeRes.OK || !strings.Contains(strings.ToLower(probeRes.Remediation), "redirect") {
		t.Fatalf("expected failed probe with redirect remediation, got: %+v", probeRes)
	}
}

func TestSecurityFailClosed_PlainRemoteHTTPAndOllamaLoopbackEnforcement(t *testing.T) {
	ctx := context.Background()
	kc := secrets.NewMemoryKeychain()
	secStore := secrets.NewStore(kc, "zoorompt-test")
	_ = secStore.Set(ctx, secrets.HuggingFaceToken, secrets.NewValue([]byte("hf_secret_123456")))
	_ = secStore.Set(ctx, secrets.OpenAIAPIKey, secrets.NewValue([]byte("sk-secret-123456")))

	dialCount := 0
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		dialCount++
		return jsonResponse(http.StatusOK, `{}`), nil
	})

	mgr := NewManager(ManagerConfig{
		Secrets:   secStore,
		Transport: transport,
	})

	// 1. Plain non-loopback http://evil.example/v1 refused across OpenAICompatClient, HF, and OpenAI.
	if _, err := mgr.Client().ChatComplete(ctx, ChatCompleteInput{
		ProviderID:  ProviderHuggingFace,
		BaseURL:     "http://evil.example/v1",
		AllowRemote: true,
		Model:       "test-model",
		UserPrompt:  "hello",
	}); !errors.Is(err, ErrInsecureRemoteEndpoint) {
		t.Fatalf("expected ErrInsecureRemoteEndpoint from ChatComplete, got: %v", err)
	}

	if _, err := mgr.Client().ListModels(ctx, "http://evil.example/v1", secrets.HuggingFaceToken, true); !errors.Is(err, ErrInsecureRemoteEndpoint) {
		t.Fatalf("expected ErrInsecureRemoteEndpoint from ListModels, got: %v", err)
	}

	hf, _ := mgr.Get(ProviderHuggingFace)
	if _, err := hf.Complete(ctx, contracts.CompleteRequest{
		UserPrompt: "hello",
		Settings:   contracts.ProviderSettings{BaseURL: "http://evil.example/v1"},
	}); !errors.Is(err, ErrInsecureRemoteEndpoint) {
		t.Fatalf("expected HF Complete to refuse plain http://evil.example/v1, got: %v", err)
	}

	oai, _ := mgr.Get(ProviderOpenAI)
	if _, err := oai.Complete(ctx, contracts.CompleteRequest{
		UserPrompt: "hello",
		Settings:   contracts.ProviderSettings{BaseURL: "http://evil.example/v1"},
	}); !errors.Is(err, ErrInsecureRemoteEndpoint) {
		t.Fatalf("expected OpenAI Complete to refuse plain http://evil.example/v1, got: %v", err)
	}

	// 2. Ollama refuses ALL non-loopback custom base URLs (even https://!).
	ollama, _ := mgr.Get(ProviderOllama)
	if !ollama.IsLoopbackOnly("https://remote-ollama.example:11434") {
		t.Fatal("Ollama IsLoopbackOnly must always return true")
	}
	for _, badURL := range []string{"https://remote-ollama.example:11434", "http://10.0.0.5:11434", "http://evil.example:11434"} {
		if _, err := ollama.Complete(ctx, contracts.CompleteRequest{
			UserPrompt: "hello",
			Settings:   contracts.ProviderSettings{BaseURL: badURL},
		}); !errors.Is(err, ErrRemoteEndpointNotAllowed) {
			t.Fatalf("expected Ollama Complete to refuse %q with ErrRemoteEndpointNotAllowed, got: %v", badURL, err)
		}
		if _, err := ollama.ListModels(ctx, contracts.ProviderSettings{BaseURL: badURL}); !errors.Is(err, ErrRemoteEndpointNotAllowed) {
			t.Fatalf("expected Ollama ListModels to refuse %q, got: %v", badURL, err)
		}
		avail := ollama.CheckAvailability(ctx, contracts.ProviderSettings{BaseURL: badURL})
		if avail.Available || avail.AuthReady {
			t.Fatalf("expected Ollama CheckAvailability false for %q, got: %+v", badURL, avail)
		}
	}

	if dialCount != 0 {
		t.Fatalf("security-refused calls must never reach HTTP transport; dialCount=%d", dialCount)
	}
}

func TestOllamaLoopbackDiscoveryAndOpenAICompatMode(t *testing.T) {
	ctx := context.Background()
	audit := &recordingAudit{}
	gate := egress.NewGate(audit, nil, nil)

	var seenPaths []string
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		seenPaths = append(seenPaths, req.URL.Path)
		switch req.URL.Path {
		case "/api/tags":
			return jsonResponse(http.StatusOK, `{"models":[{"name":"gemma3:latest"},{"name":"qwen2.5:14b"}]}`), nil
		case "/api/version":
			return jsonResponse(http.StatusOK, `{"version":"0.6.2"}`), nil
		case "/v1/models":
			return jsonResponse(http.StatusOK, `{"data":[{"id":"llama3.2:latest"}]}`), nil
		case "/v1/chat/completions":
			return jsonResponse(http.StatusOK, `{
				"model": "gemma3:latest",
				"choices": [{"message": {"role": "assistant", "content": "OK"}}],
				"usage": {"prompt_tokens": 6, "completion_tokens": 1}
			}`), nil
		default:
			return jsonResponse(http.StatusNotFound, `{}`), nil
		}
	})

	client := NewOpenAICompatClient(gate, nil, transport)
	ollama := NewOllamaAPIProvider(nil, client)

	// Custom loopback port native /api/tags & /api/version discovery.
	customLB := contracts.ProviderSettings{BaseURL: "http://127.0.0.1:11435"}
	avail := ollama.CheckAvailability(ctx, customLB)
	if !avail.Available || !avail.AuthReady || avail.Version != "0.6.2" {
		t.Fatalf("unexpected ollama availability: %+v", avail)
	}
	models, err := ollama.ListModels(ctx, customLB)
	if err != nil {
		t.Fatalf("ListModels error: %v", err)
	}
	if len(models) != 2 || models[0].ID != "gemma3:latest" || models[1].ID != "qwen2.5:14b" {
		t.Fatalf("unexpected ollama models: %+v", models)
	}

	// OpenAI-compatible /v1 mode probe.
	compatSettings := contracts.ProviderSettings{
		BaseURL:      "http://localhost:11434",
		EndpointMode: "openai_compat",
	}
	probe, err := ollama.ProbeConnection(ctx, contracts.ProbeRequest{
		Model:    "gemma3:latest",
		Settings: compatSettings,
	})
	if err != nil {
		t.Fatalf("ProbeConnection error: %v", err)
	}
	if !probe.OK || probe.ReplyPreview != "OK" || probe.AnsweredModel != "gemma3:latest" {
		t.Fatalf("unexpected ollama probe result: %+v", probe)
	}
	if len(seenPaths) == 0 {
		t.Fatal("expected mock loopback transport to receive requests")
	}
}

func TestAnthropicAndOpenAIDelegationAndCustomEndpoint(t *testing.T) {
	ctx := context.Background()
	kc := secrets.NewMemoryKeychain()
	secStore := secrets.NewStore(kc, "zoorompt-test")
	_ = secStore.Set(ctx, secrets.AnthropicAPIKey, secrets.NewValue([]byte("sk-ant-test-key-123456")))
	_ = secStore.Set(ctx, secrets.OpenAIAPIKey, secrets.NewValue([]byte("sk-openai-test-key-123456")))

	claudeMock := &mockDirectRunner{name: ProviderAnthropic, version: "messages-2023-06-01"}
	openaiMock := &mockDirectRunner{name: ProviderOpenAI, version: "chat-completions-v1"}
	reg := runners.NewRegistry()
	reg.Register(claudeMock)
	reg.Register(openaiMock)

	var customURLHit string
	transport := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		customURLHit = req.URL.String()
		// Also verify error redaction when returning non-2xx.
		if req.URL.Host == "redact.example" {
			return jsonResponse(http.StatusInternalServerError, `upstream echoed sk-openai-test-key-123456 in body`), nil
		}
		return jsonResponse(http.StatusOK, `{
			"model": "gpt-4.1-mini",
			"choices": [{"message": {"role": "assistant", "content": "custom-ok"}}],
			"usage": {"prompt_tokens": 5, "completion_tokens": 2}
		}`), nil
	})

	mgr := NewManager(ManagerConfig{
		Registry:  reg,
		Secrets:   secStore,
		Transport: transport,
	})

	// 1. Anthropic delegates to registered claudeapi runner.
	anth, _ := mgr.Get(ProviderAnthropic)
	probe, err := anth.ProbeConnection(ctx, contracts.ProbeRequest{})
	if err != nil || !probe.OK || claudeMock.completeCall != 1 {
		t.Fatalf("expected Anthropic delegation to succeed: probe=%+v err=%v calls=%d", probe, err, claudeMock.completeCall)
	}

	// 2. OpenAI with default baseURL delegates to registered openai runner.
	oai, _ := mgr.Get(ProviderOpenAI)
	if _, err := oai.Complete(ctx, contracts.CompleteRequest{UserPrompt: "hi"}); err != nil {
		t.Fatalf("OpenAI default complete failed: %v", err)
	}
	if openaiMock.completeCall != 1 {
		t.Fatalf("expected OpenAI default endpoint to delegate to runner; calls=%d", openaiMock.completeCall)
	}

	// 3. OpenAI with custom HTTPS baseURL (without /v1 suffix) routes via OpenAICompatClient and normalizes /v1.
	customResp, err := oai.Complete(ctx, contracts.CompleteRequest{
		Model:      "gpt-4.1-mini",
		UserPrompt: "hi custom",
		Settings:   contracts.ProviderSettings{BaseURL: "https://gateway.example"},
	})
	if err != nil {
		t.Fatalf("OpenAI custom endpoint complete failed: %v", err)
	}
	if customURLHit != "https://gateway.example/v1/chat/completions" || customResp.Text != "custom-ok" {
		t.Fatalf("unexpected custom endpoint result: url=%q resp=%+v", customURLHit, customResp)
	}

	// 4. Secret value is NEVER leaked even if upstream echoes it in an HTTP 500 error body (N-08).
	_, err = oai.Complete(ctx, contracts.CompleteRequest{
		Model:      "gpt-4o",
		UserPrompt: "trigger error",
		Settings:   contracts.ProviderSettings{BaseURL: "https://redact.example/v1"},
	})
	if err == nil {
		t.Fatal("expected HTTP 500 error")
	}
	if strings.Contains(err.Error(), "sk-openai-test-key-123456") || !strings.Contains(err.Error(), "[REDACTED]") {
		t.Fatalf("expected error message to redact secret, got: %q", err.Error())
	}
}

func TestAgentAPIManager_DeterministicPriorityOrderingAndConcurrency(t *testing.T) {
	mgr := NewManager(ManagerConfig{})
	list := mgr.List()

	wantOrder := []string{ProviderAnthropic, ProviderOpenAI, ProviderOllama, ProviderHuggingFace}
	if len(list) != len(wantOrder) {
		t.Fatalf("len(mgr.List()) = %d, want %d", len(list), len(wantOrder))
	}
	for i, wantID := range wantOrder {
		if list[i].ID() != wantID {
			t.Fatalf("list[%d].ID() = %q, want %q", i, list[i].ID(), wantID)
		}
		if list[i].Category() != contracts.CategoryAPI {
			t.Fatalf("list[%d].Category() = %q, want %q", i, list[i].Category(), contracts.CategoryAPI)
		}
		got, ok := mgr.Get(wantID)
		if !ok || got.ID() != wantID {
			t.Fatalf("mgr.Get(%q) = (%v, %v), want found", wantID, got, ok)
		}
	}

	// NewEmptyManager starts empty and sorts registered providers cleanly.
	empty := NewEmptyManager()
	if len(empty.List()) != 0 {
		t.Fatalf("expected empty manager, got %d providers", len(empty.List()))
	}
	empty.Register(NewHuggingFaceAPIProvider(nil, nil))
	empty.Register(NewAnthropicAPIProvider(nil, nil))
	emptyList := empty.List()
	if len(emptyList) != 2 || emptyList[0].ID() != ProviderAnthropic || emptyList[1].ID() != ProviderHuggingFace {
		t.Fatalf("unexpected empty manager sorted order: %+v", emptyList)
	}

	// Concurrency smoke test for -race.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				_ = mgr.List()
				_, _ = mgr.Get(ProviderHuggingFace)
			}
		}()
	}
	wg.Wait()

	// Ensure bytes import isn't unused and verify JSON marshaling of ProviderMetadata works cleanly.
	var buf bytes.Buffer
	if err := json.NewEncoder(&buf).Encode(list[3].Metadata()); err != nil {
		t.Fatalf("encode HF metadata: %v", err)
	}
}
