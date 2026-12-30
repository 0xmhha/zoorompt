package manager

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	agentapi "github.com/0xmhha/zoorompt/internal/agent/api"
	"github.com/0xmhha/zoorompt/internal/agent/client"
	"github.com/0xmhha/zoorompt/internal/agent/config"
	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func jsonHTTPResponse(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

type noopAuditSink struct {
	mu  sync.Mutex
	seq int64
}

func (a *noopAuditSink) AppendAudit(_ context.Context, e store.AuditEntry) (store.AuditEntry, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.seq++
	e.Seq = a.seq
	e.ID = "audit-test"
	return e, nil
}

// mockAgentClient is an in-memory, race-safe contracts.AgentClient for unit tests.
type mockAgentClient struct {
	mu                     sync.RWMutex
	id                     string
	name                   string
	priority               int
	defaultBinary          string
	defaultClientConfigDir string
	defaultModel           string
	instructionFiles       []string
	appliedBinaryOverride  string
	probeOK                bool
	probeErr               error
	probeReply             string
	completeReply          string
	lastCompleteReq        contracts.CompleteRequest
	lastExecuteReq         contracts.ExecuteRequest
	nilSlicesMode          bool
}

var _ contracts.AgentClient = (*mockAgentClient)(nil)

func newMockClaudeCodeClient() *mockAgentClient {
	return &mockAgentClient{
		id:                     "claudecode",
		name:                   "Claude Code CLI",
		priority:               1,
		defaultBinary:          "claude",
		defaultClientConfigDir: "~/.claude",
		defaultModel:           "sonnet",
		instructionFiles:       []string{"CLAUDE.md", "settings.json"},
		probeOK:                true,
		probeReply:             "OK",
		completeReply:          "mock-claudecode-completion",
	}
}

func (c *mockAgentClient) ID() string                   { return c.id }
func (c *mockAgentClient) Category() contracts.Category { return contracts.CategoryClient }
func (c *mockAgentClient) DefaultBinary() string        { return c.defaultBinary }
func (c *mockAgentClient) DefaultClientConfigDir() string {
	return c.defaultClientConfigDir
}
func (c *mockAgentClient) InstructionFileNames() []string {
	if c.nilSlicesMode {
		return nil
	}
	out := make([]string, len(c.instructionFiles))
	copy(out, c.instructionFiles)
	return out
}

func (c *mockAgentClient) SetBinaryPath(path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.appliedBinaryOverride = path
}

func (c *mockAgentClient) getAppliedBinary() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.appliedBinaryOverride
}

func (c *mockAgentClient) setProbeOK(ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.probeOK = ok
}

func (c *mockAgentClient) Metadata() contracts.ProviderMetadata {
	var authModes []string
	var models []contracts.ModelOption
	if !c.nilSlicesMode {
		authModes = []string{"oauth", "api_key"}
		models = []contracts.ModelOption{
			{ID: c.defaultModel, Label: "Default " + c.defaultModel, Tier: "balanced", Recommended: true},
		}
	}
	return contracts.ProviderMetadata{
		ID:                c.id,
		Name:              c.name,
		Category:          contracts.CategoryClient,
		Priority:          c.priority,
		Description:       "Mock CLI agent client",
		DefaultModel:      c.defaultModel,
		RecommendedModels: models,
		AuthModes:         authModes,
		AuthHint:          "CLI session ready",
	}
}

func (c *mockAgentClient) Capabilities() contracts.ProviderCapabilities {
	return contracts.ProviderCapabilities{
		SupportsHarness:        true,
		SupportsControlled:     true,
		SupportsDirectComplete: true,
		SupportsCustomEndpoint: false,
		LoopbackOnly:           false,
	}
}

func (c *mockAgentClient) ListModels(_ context.Context, _ contracts.ProviderSettings) ([]contracts.ModelOption, error) {
	if c.nilSlicesMode {
		return nil, nil
	}
	return []contracts.ModelOption{
		{ID: c.defaultModel, Label: "Default " + c.defaultModel, Tier: "balanced", Recommended: true},
	}, nil
}

func (c *mockAgentClient) ResolveBinary(override string) (string, bool) {
	if strings.TrimSpace(override) != "" {
		return override, true
	}
	return "/mock/bin/" + c.defaultBinary, true
}

func (c *mockAgentClient) InspectClientHome(_ context.Context, configDirOverride string) contracts.ClientHomeInspection {
	if c.nilSlicesMode {
		return contracts.ClientHomeInspection{
			ConfiguredPath:   configDirOverride,
			ResolvedPath:     configDirOverride,
			Exists:           false,
			Readable:         false,
			InstructionFiles: nil,
			StatusNote:       "mock home absent",
		}
	}
	return client.InspectClientHome(
		configDirOverride,
		c.defaultClientConfigDir,
		c.instructionFiles,
		[]string{"skills"},
		[]string{"plugins"},
	)
}

func (c *mockAgentClient) CheckAvailability(_ context.Context, cfg contracts.ProviderSettings) contracts.AvailabilityStatus {
	resolved, _ := c.ResolveBinary(cfg.BinaryPath)
	return contracts.AvailabilityStatus{
		Available:    true,
		Version:      "2.1.0-mock",
		ResolvedPath: resolved,
		AuthReady:    true,
		AuthHint:     "Mock CLI ready",
	}
}

func (c *mockAgentClient) ProbeConnection(ctx context.Context, req contracts.ProbeRequest) (contracts.ConnectionTestResult, error) {
	c.mu.RLock()
	ok := c.probeOK
	probeErr := c.probeErr
	reply := c.probeReply
	c.mu.RUnlock()

	if probeErr != nil {
		return contracts.ConnectionTestResult{}, probeErr
	}

	home := c.InspectClientHome(ctx, req.Settings.ClientConfigDir)
	model := req.Model
	if model == "" {
		model = c.defaultModel
	}
	if !ok {
		return contracts.ConnectionTestResult{
			OK:          false,
			ProviderID:  c.id,
			Category:    contracts.CategoryClient,
			Model:       model,
			LatencyMS:   4,
			ClientHome:  &home,
			Error:       "mock cli probe failed",
			Remediation: "check mock cli login",
		}, nil
	}
	return contracts.ConnectionTestResult{
		OK:            true,
		ProviderID:    c.id,
		Category:      contracts.CategoryClient,
		Model:         model,
		AnsweredModel: model,
		Version:       "2.1.0-mock",
		LatencyMS:     7,
		ReplyPreview:  reply,
		ClientHome:    &home,
	}, nil
}

func (c *mockAgentClient) Complete(_ context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error) {
	c.mu.Lock()
	c.lastCompleteReq = req
	reply := c.completeReply
	c.mu.Unlock()

	return contracts.CompleteResponse{
		ProviderID:    c.id,
		Text:          reply,
		AnsweredModel: req.Model,
		TokensIn:      12,
		TokensOut:     6,
		LatencyMS:     9,
	}, nil
}

func (c *mockAgentClient) Execute(_ context.Context, req contracts.ExecuteRequest) (contracts.ExecuteResponse, error) {
	c.mu.Lock()
	c.lastExecuteReq = req
	c.mu.Unlock()

	return contracts.ExecuteResponse{
		Result: runners.RunResult{
			RunID:          req.Spec.RunID,
			Status:         runners.StatusPassed,
			ExitCode:       0,
			FinalReply:     "executed:" + c.id,
			RequestedModel: req.Spec.Model,
		},
	}, nil
}

// buildTestHarness constructs an isolated, pure in-memory AgentManager backed by t.TempDir()
// config persistence, a mock CLI AgentClient, and a real HuggingFaceAPIProvider with a mock http.RoundTripper.
func buildTestHarness(t *testing.T, dataDir string, now time.Time, hfTransport http.RoundTripper) (*AgentManager, *mockAgentClient, *secrets.Store) {
	t.Helper()

	kc := secrets.NewMemoryKeychain()
	secStore := secrets.NewStore(kc, "zoorompt-manager-test")
	gate := egress.NewGate(&noopAuditSink{}, nil, nil)

	cliMgr := client.NewEmptyManager()
	claudeMock := newMockClaudeCodeClient()
	cliMgr.Register(claudeMock)

	apiMgr := agentapi.NewEmptyManager()
	oaiClient := agentapi.NewOpenAICompatClient(gate, secStore, hfTransport)
	apiMgr.Register(agentapi.NewHuggingFaceAPIProvider(oaiClient, secStore))

	mgr := New(Options{
		DataDir:       dataDir,
		Gate:          gate,
		Secrets:       secStore,
		Clock:         func() time.Time { return now },
		ClientManager: cliMgr,
		APIManager:    apiMgr,
	})
	return mgr, claudeMock, secStore
}

func makeMockHFTransport(t *testing.T, failChat *bool, mu *sync.RWMutex) http.RoundTripper {
	t.Helper()
	return roundTripFunc(func(req *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/models"):
			return jsonHTTPResponse(http.StatusOK, `{"data":[{"id":"Qwen/Qwen2.5-72B-Instruct"}]}`), nil
		case strings.HasSuffix(req.URL.Path, "/chat/completions"):
			if failChat != nil && mu != nil {
				mu.RLock()
				shouldFail := *failChat
				mu.RUnlock()
				if shouldFail {
					return jsonHTTPResponse(http.StatusUnauthorized, `{"error":{"message":"invalid token"}}`), nil
				}
			}
			bodyBytes, _ := io.ReadAll(req.Body)
			var payload map[string]any
			_ = json.Unmarshal(bodyBytes, &payload)
			model, _ := payload["model"].(string)
			if model == "" {
				model = "Qwen/Qwen2.5-72B-Instruct"
			}
			respBody, _ := json.Marshal(map[string]any{
				"model": model,
				"choices": []map[string]any{
					{
						"message":       map[string]any{"role": "assistant", "content": "OK from HF mock"},
						"finish_reason": "stop",
					},
				},
				"usage": map[string]any{
					"prompt_tokens":     11,
					"completion_tokens": 4,
				},
			})
			return jsonHTTPResponse(http.StatusOK, string(respBody)), nil
		default:
			return jsonHTTPResponse(http.StatusNotFound, `{"error":"not found"}`), nil
		}
	})
}

func TestAgentManager_TestConnectionPersistsVerificationAndFingerprintInvalidation(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	workspaceDir := filepath.Join(t.TempDir(), "workspace")
	mockClientHome := filepath.Join(t.TempDir(), "mock-claude-home")
	if err := os.MkdirAll(filepath.Join(mockClientHome, "skills", "review-skill"), 0o750); err != nil {
		t.Fatalf("mkdir mock client home: %v", err)
	}
	if err := os.WriteFile(filepath.Join(mockClientHome, "CLAUDE.md"), []byte("# test instructions"), 0o600); err != nil {
		t.Fatalf("write CLAUDE.md: %v", err)
	}

	var failMu sync.RWMutex
	failChat := false
	fixedNow := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)

	hfTransport := makeMockHFTransport(t, &failChat, &failMu)
	mgr, claudeMock, secStore := buildTestHarness(t, dataDir, fixedNow, hfTransport)

	// Store a test HF token in the in-memory keychain (N-08: never written to disk).
	if err := secStore.Set(ctx, secrets.HuggingFaceToken, secrets.NewValue([]byte("hf_unit_test_dummy_token_000000"))); err != nil {
		t.Fatalf("set hf token: %v", err)
	}

	// 1. Before TestConnection: verified == false, verifiedCount == 0.
	initialList, err := mgr.ListProviders(ctx, ListProvidersOptions{})
	if err != nil {
		t.Fatalf("ListProviders initial: %v", err)
	}
	if initialList.VerifiedCount != 0 {
		t.Fatalf("initial VerifiedCount = %d, want 0", initialList.VerifiedCount)
	}
	for _, item := range initialList.Items {
		if item.Verified {
			t.Fatalf("provider %q unexpectedly verified before TestConnection", item.ID)
		}
	}

	// 2. TestConnection on claudecode with inline ClientConfigDir + BinaryPath + WorkspaceDir.
	cliRes, err := mgr.TestConnection(ctx, TestConnectionRequest{
		ProviderID:      "claudecode",
		Model:           "sonnet",
		BinaryPath:      "/custom/bin/claude",
		ClientConfigDir: mockClientHome,
		WorkspaceDir:    workspaceDir,
	})
	if err != nil {
		t.Fatalf("TestConnection(claudecode) error: %v", err)
	}
	if !cliRes.OK || !cliRes.Verified {
		t.Fatalf("expected claudecode OK & Verified, got: %+v", cliRes)
	}
	if cliRes.VerifiedAt != fixedNow.Format(time.RFC3339) {
		t.Fatalf("VerifiedAt = %q, want %q", cliRes.VerifiedAt, fixedNow.Format(time.RFC3339))
	}
	if cliRes.ConfigFingerprint == "" {
		t.Fatalf("expected non-empty ConfigFingerprint")
	}
	if cliRes.ClientHome == nil || !cliRes.ClientHome.Exists || cliRes.ClientHome.SkillsCount != 1 {
		t.Fatalf("expected inspected ClientHome with SkillsCount=1, got: %+v", cliRes.ClientHome)
	}
	if cliRes.Workspace == nil || cliRes.Workspace.ConfiguredPath != workspaceDir {
		t.Fatalf("expected Workspace attached for %q, got: %+v", workspaceDir, cliRes.Workspace)
	}
	if got := claudeMock.getAppliedBinary(); got != "/custom/bin/claude" {
		t.Fatalf("applied binary override = %q, want /custom/bin/claude", got)
	}

	// 3. TestConnection on HuggingFace via alias "hf" (real HuggingFaceAPIProvider + mock RoundTripper).
	hfRes, err := mgr.TestConnection(ctx, TestConnectionRequest{
		ProviderID: "hf",
		Model:      "Qwen/Qwen2.5-72B-Instruct",
	})
	if err != nil {
		t.Fatalf("TestConnection(hf) error: %v", err)
	}
	if !hfRes.OK || !hfRes.Verified || hfRes.ProviderID != "huggingface" {
		t.Fatalf("expected huggingface OK & Verified, got: %+v", hfRes)
	}
	if !strings.Contains(hfRes.ReplyPreview, "OK from HF mock") {
		t.Fatalf("unexpected ReplyPreview: %q", hfRes.ReplyPreview)
	}

	// Confirm agent_config.json was persisted under dataDir and does NOT contain secret value (N-08).
	rawCfg, err := os.ReadFile(filepath.Join(dataDir, config.ConfigFileName))
	if err != nil {
		t.Fatalf("read agent_config.json: %v", err)
	}
	if strings.Contains(string(rawCfg), "hf_unit_test_dummy_token") {
		t.Fatalf("secret token leaked into agent_config.json")
	}

	// 4. Reload a brand-new AgentManager against the exact same dataDir + keychain.
	reloadedClients := client.NewEmptyManager()
	reloadedClaudeMock := newMockClaudeCodeClient()
	reloadedClients.Register(reloadedClaudeMock)

	reloadedAPIs := agentapi.NewEmptyManager()
	reloadedGate := egress.NewGate(&noopAuditSink{}, nil, nil)
	reloadedOAI := agentapi.NewOpenAICompatClient(reloadedGate, secStore, hfTransport)
	reloadedAPIs.Register(agentapi.NewHuggingFaceAPIProvider(reloadedOAI, secStore))

	reloaded := New(Options{
		DataDir:       dataDir,
		Gate:          reloadedGate,
		Secrets:       secStore,
		Clock:         func() time.Time { return fixedNow },
		ClientManager: reloadedClients,
		APIManager:    reloadedAPIs,
	})

	// Persisted binary override must be applied immediately on New().
	if got := reloadedClaudeMock.getAppliedBinary(); got != "/custom/bin/claude" {
		t.Fatalf("reloaded manager did not apply persisted binary override: got %q", got)
	}

	reloadedList, err := reloaded.ListProviders(ctx, ListProvidersOptions{})
	if err != nil {
		t.Fatalf("reloaded ListProviders: %v", err)
	}
	if reloadedList.VerifiedCount != 2 {
		t.Fatalf("reloaded VerifiedCount = %d, want 2", reloadedList.VerifiedCount)
	}

	// 5a. Changing baseUrl on huggingface immediately invalidates verification via fingerprint mismatch.
	cfg := reloaded.GetConfig()
	hfSettings := cfg.Providers["huggingface"]
	hfSettings.BaseURL = "http://127.0.0.1:8000/v1"
	cfg.Providers["huggingface"] = hfSettings
	if _, err := reloaded.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig baseUrl change: %v", err)
	}

	hfView, ok, err := reloaded.GetProvider(ctx, "huggingface")
	if err != nil || !ok {
		t.Fatalf("GetProvider(huggingface): ok=%v err=%v", ok, err)
	}
	if hfView.Verified {
		t.Fatalf("expected huggingface verified=false immediately after baseUrl change")
	}
	if hfView.BaseURL != "http://127.0.0.1:8000/v1" || !hfView.LoopbackOnly {
		t.Fatalf("expected loopback baseUrl view, got baseUrl=%q loopbackOnly=%v", hfView.BaseURL, hfView.LoopbackOnly)
	}

	// Re-verify huggingface against remote HF Router via inline baseUrl override.
	hfReRes, err := reloaded.TestConnection(ctx, TestConnectionRequest{
		ProviderID: "huggingface",
		BaseURL:    "https://router.huggingface.co/v1",
	})
	if err != nil || !hfReRes.OK || !hfReRes.Verified {
		t.Fatalf("re-verify huggingface failed: res=%+v err=%v", hfReRes, err)
	}

	// 5b. Deleting the Keychain secret OR calling InvalidateBySecretKey flips verified to false immediately.
	if err := secStore.Delete(ctx, secrets.HuggingFaceToken); err != nil {
		t.Fatalf("delete hf token: %v", err)
	}
	hfAfterKeyDelete, ok, err := reloaded.GetProvider(ctx, "huggingface")
	if err != nil || !ok {
		t.Fatalf("GetProvider after key delete: ok=%v err=%v", ok, err)
	}
	if hfAfterKeyDelete.Verified {
		t.Fatalf("expected huggingface verified=false immediately after Keychain secret deletion (fingerprint mismatch)")
	}

	// Re-add key, re-verify, then test explicit InvalidateBySecretKey("huggingface_token").
	if err := secStore.Set(ctx, secrets.HuggingFaceToken, secrets.NewValue([]byte("hf_unit_test_rotated_token_111111"))); err != nil {
		t.Fatalf("re-set hf token: %v", err)
	}
	if res, err := reloaded.TestConnection(ctx, TestConnectionRequest{ProviderID: "huggingface"}); err != nil || !res.Verified {
		t.Fatalf("re-verify after re-adding key: res=%+v err=%v", res, err)
	}
	if _, err := reloaded.InvalidateBySecretKey(string(secrets.HuggingFaceToken)); err != nil {
		t.Fatalf("InvalidateBySecretKey: %v", err)
	}
	hfAfterExplicitInv, _, _ := reloaded.GetProvider(ctx, "huggingface")
	if hfAfterExplicitInv.Verified {
		t.Fatalf("expected huggingface verified=false after InvalidateBySecretKey")
	}

	// 5c. Changing clientConfigDir on claudecode immediately flips verified to false.
	cfg2 := reloaded.GetConfig()
	ccSettings := cfg2.Providers["claudecode"]
	ccSettings.ClientConfigDir = filepath.Join(t.TempDir(), "other-claude-home")
	cfg2.Providers["claudecode"] = ccSettings
	if _, err := reloaded.SaveConfig(cfg2); err != nil {
		t.Fatalf("SaveConfig clientConfigDir change: %v", err)
	}
	ccView, _, _ := reloaded.GetProvider(ctx, "claudecode")
	if ccView.Verified {
		t.Fatalf("expected claudecode verified=false after clientConfigDir change")
	}

	// 6. Failing TestConnection returns OK=false, Verified=false, and invalidates persisted record.
	reloadedClaudeMock.setProbeOK(true)
	if res, err := reloaded.TestConnection(ctx, TestConnectionRequest{ProviderID: "claudecode"}); err != nil || !res.Verified {
		t.Fatalf("expected claudecode verified before failure test: res=%+v err=%v", res, err)
	}
	reloadedClaudeMock.setProbeOK(false)
	failRes, err := reloaded.TestConnection(ctx, TestConnectionRequest{ProviderID: "claudecode"})
	if err != nil {
		t.Fatalf("failing TestConnection returned error: %v", err)
	}
	if failRes.OK || failRes.Verified {
		t.Fatalf("expected OK=false & Verified=false on failed probe, got: %+v", failRes)
	}
	ccAfterFail, _, _ := reloaded.GetProvider(ctx, "claudecode")
	if ccAfterFail.Verified {
		t.Fatalf("expected claudecode verification invalidated after failed probe")
	}

	// 7. Unknown provider returns structured OK=false with error & remediation.
	unkRes, err := reloaded.TestConnection(ctx, TestConnectionRequest{ProviderID: "nonexistent"})
	if err != nil {
		t.Fatalf("unknown provider TestConnection returned error: %v", err)
	}
	if unkRes.OK || unkRes.Error == "" || unkRes.Remediation == "" {
		t.Fatalf("expected structured error/remediation for unknown provider, got: %+v", unkRes)
	}
}

func TestAgentManager_ListProvidersCategoryFilterAndVerifiedOnly(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	mockHome := filepath.Join(t.TempDir(), "claude-home")
	if err := os.MkdirAll(filepath.Join(mockHome, "plugins", "p1"), 0o750); err != nil {
		t.Fatalf("mkdir mockHome: %v", err)
	}
	if err := os.WriteFile(filepath.Join(mockHome, "CLAUDE.md"), []byte("# claude"), 0o600); err != nil {
		t.Fatalf("write CLAUDE.md: %v", err)
	}

	kc := secrets.NewMemoryKeychain()
	secStore := secrets.NewStore(kc, "zoorompt-list-test")
	gate := egress.NewGate(&noopAuditSink{}, nil, nil)

	cliMgr := client.NewEmptyManager()
	claudeMock := newMockClaudeCodeClient()
	// Add a second mock client returning nil slices to assert non-nil slice guarantees.
	codexMock := &mockAgentClient{
		id:                     "codex",
		name:                   "Codex CLI",
		priority:               3,
		defaultBinary:          "codex",
		defaultClientConfigDir: "~/.codex",
		defaultModel:           "o4-mini",
		probeOK:                true,
		nilSlicesMode:          true,
	}
	cliMgr.Register(claudeMock)
	cliMgr.Register(codexMock)

	apiMgr := agentapi.NewEmptyManager()
	hfTransport := makeMockHFTransport(t, nil, nil)
	oaiClient := agentapi.NewOpenAICompatClient(gate, secStore, hfTransport)
	apiMgr.Register(agentapi.NewHuggingFaceAPIProvider(oaiClient, secStore))

	mgr := New(Options{
		DataDir:       dataDir,
		Gate:          gate,
		Secrets:       secStore,
		ClientManager: cliMgr,
		APIManager:    apiMgr,
	})

	// Verify only claudecode so VerifiedCount == 1 out of 3 total (2 clients, 1 api).
	res, err := mgr.TestConnection(ctx, TestConnectionRequest{
		ProviderID:      "claudecode",
		ClientConfigDir: mockHome,
	})
	if err != nil || !res.Verified {
		t.Fatalf("verify claudecode: res=%+v err=%v", res, err)
	}

	// All providers: sorted by priority (claudecode=1, codex=3, huggingface=7).
	allResp, err := mgr.ListProviders(ctx, ListProvidersOptions{})
	if err != nil {
		t.Fatalf("ListProviders all: %v", err)
	}
	if allResp.ClientCount != 2 || allResp.APICount != 1 || allResp.VerifiedCount != 1 {
		t.Fatalf("counts = (client:%d api:%d verified:%d), want (2, 1, 1)",
			allResp.ClientCount, allResp.APICount, allResp.VerifiedCount)
	}
	if len(allResp.Items) != 3 {
		t.Fatalf("len(Items) = %d, want 3", len(allResp.Items))
	}
	if allResp.Items[0].ID != "claudecode" || allResp.Items[1].ID != "codex" || allResp.Items[2].ID != "huggingface" {
		t.Fatalf("unexpected sort order: %s, %s, %s", allResp.Items[0].ID, allResp.Items[1].ID, allResp.Items[2].ID)
	}

	// Inspect non-nil slice guarantees and ClientHome metadata.
	for _, item := range allResp.Items {
		if item.AuthModes == nil {
			t.Fatalf("provider %q has nil AuthModes", item.ID)
		}
		if item.RecommendedModels == nil {
			t.Fatalf("provider %q has nil RecommendedModels", item.ID)
		}
		if item.Category == contracts.CategoryClient {
			if item.ClientHome == nil {
				t.Fatalf("client %q missing ClientHome", item.ID)
			}
			if item.ClientHome.InstructionFiles == nil {
				t.Fatalf("client %q has nil ClientHome.InstructionFiles", item.ID)
			}
		} else if item.ClientHome != nil {
			t.Fatalf("api provider %q unexpectedly has ClientHome", item.ID)
		}
	}
	if allResp.Items[0].ClientHome.PluginsCount != 1 || len(allResp.Items[0].ClientHome.InstructionFiles) != 1 {
		t.Fatalf("unexpected claudecode ClientHome: %+v", allResp.Items[0].ClientHome)
	}

	// Category filter: client only.
	clientResp, err := mgr.ListProviders(ctx, ListProvidersOptions{Category: contracts.CategoryClient})
	if err != nil {
		t.Fatalf("ListProviders client: %v", err)
	}
	if len(clientResp.Items) != 2 || clientResp.ClientCount != 2 || clientResp.APICount != 1 || clientResp.VerifiedCount != 1 {
		t.Fatalf("unexpected client-filtered response: len=%d counts=(%d,%d,%d)",
			len(clientResp.Items), clientResp.ClientCount, clientResp.APICount, clientResp.VerifiedCount)
	}

	// Category filter: api only.
	apiResp, err := mgr.ListProviders(ctx, ListProvidersOptions{Category: contracts.CategoryAPI})
	if err != nil {
		t.Fatalf("ListProviders api: %v", err)
	}
	if len(apiResp.Items) != 1 || apiResp.Items[0].ID != "huggingface" {
		t.Fatalf("unexpected api-filtered response: %+v", apiResp.Items)
	}

	// VerifiedOnly filter: returns only claudecode.
	verifiedResp, err := mgr.ListProviders(ctx, ListProvidersOptions{VerifiedOnly: true})
	if err != nil {
		t.Fatalf("ListProviders verifiedOnly: %v", err)
	}
	if len(verifiedResp.Items) != 1 || verifiedResp.Items[0].ID != "claudecode" {
		t.Fatalf("unexpected verifiedOnly items: %+v", verifiedResp.Items)
	}

	// VerifiedOnly + CategoryAPI: returns empty NON-NIL slice ([] not null in JSON).
	emptyVerifiedAPI, err := mgr.ListProviders(ctx, ListProvidersOptions{
		Category:     contracts.CategoryAPI,
		VerifiedOnly: true,
	})
	if err != nil {
		t.Fatalf("ListProviders api verifiedOnly: %v", err)
	}
	if emptyVerifiedAPI.Items == nil || len(emptyVerifiedAPI.Items) != 0 {
		t.Fatalf("expected non-nil empty Items slice, got: %#v", emptyVerifiedAPI.Items)
	}
	encoded, err := json.Marshal(emptyVerifiedAPI)
	if err != nil {
		t.Fatalf("marshal ProviderListResponse: %v", err)
	}
	if !strings.Contains(string(encoded), `"items":[]`) {
		t.Fatalf("expected JSON \"items\":[], got: %s", string(encoded))
	}
}

func TestAgentManager_CompleteSingleEntryPointAndResolveDefaultTarget(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()
	fixedNow := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

	hfTransport := makeMockHFTransport(t, nil, nil)
	mgr, claudeMock, secStore := buildTestHarness(t, dataDir, fixedNow, hfTransport)

	if err := secStore.Set(ctx, secrets.HuggingFaceToken, secrets.NewValue([]byte("hf_complete_test_token_123456"))); err != nil {
		t.Fatalf("set hf token: %v", err)
	}

	// 1. Before any verification, ResolveDefaultTarget returns default (claudecode) with Verified=false.
	t0 := mgr.ResolveDefaultTarget(ctx)
	if t0.ProviderID != "claudecode" || t0.Category != contracts.CategoryClient || t0.Verified {
		t.Fatalf("initial ResolveDefaultTarget = %+v, want unverified claudecode", t0)
	}

	// 2. Verify ONLY huggingface -> ResolveDefaultTarget must prefer verified huggingface!
	if res, err := mgr.TestConnection(ctx, TestConnectionRequest{ProviderID: "huggingface"}); err != nil || !res.Verified {
		t.Fatalf("verify huggingface: res=%+v err=%v", res, err)
	}
	t1 := mgr.ResolveDefaultTarget(ctx)
	if t1.ProviderID != "huggingface" || t1.Category != contracts.CategoryAPI || !t1.Verified {
		t.Fatalf("ResolveDefaultTarget with only HF verified = %+v, want verified huggingface", t1)
	}

	// Calling Complete with empty ProviderID routes automatically through the verified default target (huggingface)!
	autoResp, err := mgr.Complete(ctx, contracts.CompleteRequest{
		UserPrompt: "Summarize prompt clarity.",
	})
	if err != nil {
		t.Fatalf("Complete(default -> huggingface): %v", err)
	}
	if autoResp.ProviderID != "huggingface" || !strings.Contains(autoResp.Text, "OK from HF mock") {
		t.Fatalf("unexpected auto-routed Complete response: %+v", autoResp)
	}

	// 3. Explicit routing via alias "hf" and explicit "claudecode".
	hfResp, err := mgr.Complete(ctx, contracts.CompleteRequest{
		ProviderID: "hf",
		UserPrompt: "Hello HF",
	})
	if err != nil || hfResp.ProviderID != "huggingface" {
		t.Fatalf("Complete(hf): resp=%+v err=%v", hfResp, err)
	}

	// Now verify default claudecode -> ResolveDefaultTarget switches back to configured default (claudecode) with Verified=true.
	if res, err := mgr.TestConnection(ctx, TestConnectionRequest{ProviderID: "claudecode"}); err != nil || !res.Verified {
		t.Fatalf("verify claudecode: res=%+v err=%v", res, err)
	}
	t2 := mgr.ResolveDefaultTarget(ctx)
	if t2.ProviderID != "claudecode" || t2.Category != contracts.CategoryClient || !t2.Verified {
		t.Fatalf("ResolveDefaultTarget with default verified = %+v, want verified claudecode", t2)
	}

	ccResp, err := mgr.Complete(ctx, contracts.CompleteRequest{
		ProviderID: "claudecode",
		UserPrompt: "Hello Claude Code",
	})
	if err != nil {
		t.Fatalf("Complete(claudecode): %v", err)
	}
	if ccResp.ProviderID != "claudecode" || ccResp.Text != "mock-claudecode-completion" || ccResp.AnsweredModel != "sonnet" {
		t.Fatalf("unexpected claudecode Complete response: %+v", ccResp)
	}

	// 4. Execute dispatches cleanly to the AgentClient and populates WorkspaceDir from config.
	execResp, err := mgr.Execute(ctx, "claudecode", contracts.ExecuteRequest{
		Spec: runners.RunSpec{RunID: "run-123", Model: "sonnet"},
	})
	if err != nil {
		t.Fatalf("Execute(claudecode): %v", err)
	}
	if execResp.Result.FinalReply != "executed:claudecode" || execResp.Result.RunID != "run-123" || execResp.Result.Status != runners.StatusPassed {
		t.Fatalf("unexpected Execute result: %+v", execResp.Result)
	}
	claudeMock.mu.RLock()
	gotExecWS := claudeMock.lastExecuteReq.WorkspaceDir
	claudeMock.mu.RUnlock()
	if gotExecWS != config.DefaultWorkspaceDir {
		t.Fatalf("Execute WorkspaceDir = %q, want %q", gotExecWS, config.DefaultWorkspaceDir)
	}

	// 5. Unknown provider errors cleanly.
	if _, err := mgr.Complete(ctx, contracts.CompleteRequest{ProviderID: "does-not-exist", UserPrompt: "hi"}); err == nil {
		t.Fatalf("expected error for unknown provider in Complete")
	}
	if _, err := mgr.Execute(ctx, "huggingface", contracts.ExecuteRequest{}); err == nil {
		t.Fatalf("expected error when calling Execute on API provider")
	}
}

func TestAgentManager_CheckWorkspaceDefaultAndCustom(t *testing.T) {
	dataDir := t.TempDir()
	customWS := filepath.Join(t.TempDir(), "my-zoorompt-workspace")

	mgr, _, _ := buildTestHarness(t, dataDir, time.Now().UTC(), makeMockHFTransport(t, nil, nil))

	// Non-destructive check before creation.
	before, err := mgr.CheckWorkspace(customWS, false)
	if err != nil {
		t.Fatalf("CheckWorkspace(create=false): %v", err)
	}
	if before.Exists || before.Writable || before.Created {
		t.Fatalf("expected missing workspace before create, got: %+v", before)
	}

	// Create-if-missing in temp dir.
	created, err := mgr.CheckWorkspace(customWS, true)
	if err != nil {
		t.Fatalf("CheckWorkspace(create=true): %v", err)
	}
	if !created.Exists || !created.Writable || !created.Created || created.IsDefault {
		t.Fatalf("expected created writable custom workspace, got: %+v", created)
	}

	// Empty path defaults to saved cfg.WorkspaceDir.
	cfg := mgr.GetConfig()
	cfg.WorkspaceDir = customWS
	if _, err := mgr.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig workspaceDir: %v", err)
	}
	fromDefault, err := mgr.CheckWorkspace("", false)
	if err != nil {
		t.Fatalf("CheckWorkspace(empty -> saved default): %v", err)
	}
	if !fromDefault.Exists || !fromDefault.Writable || fromDefault.ConfiguredPath != customWS {
		t.Fatalf("expected saved workspace check to pass, got: %+v", fromDefault)
	}

	// Forbidden system root refusal.
	forbiddenRes, err := mgr.CheckWorkspace("/etc", false)
	if !errors.Is(err, config.ErrForbiddenWorkspacePath) {
		t.Fatalf("expected ErrForbiddenWorkspacePath for /etc, got res=%+v err=%v", forbiddenRes, err)
	}
	if _, err := mgr.CheckWorkspace("/", true); !errors.Is(err, config.ErrForbiddenWorkspacePath) {
		t.Fatalf("expected ErrForbiddenWorkspacePath for /, got err=%v", err)
	}
}

func TestAgentManager_ResolveProviderAliasesAndConcurrentAccess(t *testing.T) {
	ctx := context.Background()
	dataDir := t.TempDir()

	kc := secrets.NewMemoryKeychain()
	secStore := secrets.NewStore(kc, "zoorompt-alias-test")
	gate := egress.NewGate(&noopAuditSink{}, nil, nil)

	cliMgr := client.NewEmptyManager()
	cliMgr.Register(newMockClaudeCodeClient())
	cliMgr.Register(&mockAgentClient{
		id:                     "antigravity",
		name:                   "Antigravity CLI",
		priority:               2,
		defaultBinary:          "agy",
		defaultClientConfigDir: "~/.gemini",
		defaultModel:           "gemini-2.5-pro",
		probeOK:                true,
	})

	apiMgr := agentapi.NewEmptyManager()
	oaiClient := agentapi.NewOpenAICompatClient(gate, secStore, makeMockHFTransport(t, nil, nil))
	apiMgr.Register(agentapi.NewAnthropicAPIProvider(nil, secStore))
	apiMgr.Register(agentapi.NewHuggingFaceAPIProvider(oaiClient, secStore))

	mgr := New(Options{
		DataDir:       dataDir,
		Gate:          gate,
		Secrets:       secStore,
		ClientManager: cliMgr,
		APIManager:    apiMgr,
	})

	aliasCases := map[string]string{
		"agy":         "antigravity",
		"AGY":         "antigravity",
		"anthropic":   "claudeapi",
		"Anthropic":   "claudeapi",
		"hf":          "huggingface",
		"HF":          "huggingface",
		"claudecode":  "claudecode",
		"huggingface": "huggingface",
	}
	for input, wantID := range aliasCases {
		p, ok := mgr.ResolveProvider(input)
		if !ok || p.ID() != wantID {
			t.Fatalf("ResolveProvider(%q) = (%v, %v), want ID=%q", input, p, ok, wantID)
		}
	}
	if _, ok := mgr.ResolveProvider("unknown-id"); ok {
		t.Fatalf("expected unknown-id to not resolve")
	}

	// Verify accessor non-nil contracts.
	if mgr.Clients() != cliMgr || mgr.APIs() != apiMgr || mgr.ConfigStore() == nil {
		t.Fatalf("accessors did not return expected dependencies")
	}

	// Concurrent read/write/probe stress test under -race.
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, _ = mgr.ListProviders(ctx, ListProvidersOptions{})
			_ = mgr.ResolveDefaultTarget(ctx)
			if idx%2 == 0 {
				_, _ = mgr.TestConnection(ctx, TestConnectionRequest{ProviderID: "claudecode"})
			} else {
				_, _ = mgr.Complete(ctx, contracts.CompleteRequest{
					ProviderID: "claudecode",
					UserPrompt: "concurrent ping",
				})
			}
		}(i)
	}
	wg.Wait()
}
