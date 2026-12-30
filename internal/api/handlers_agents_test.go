package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	agentapi "github.com/0xmhha/zoorompt/internal/agent/api"
	agentclient "github.com/0xmhha/zoorompt/internal/agent/client"
	agentconfig "github.com/0xmhha/zoorompt/internal/agent/config"
	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	agentmanager "github.com/0xmhha/zoorompt/internal/agent/manager"
	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

// mockHuggingFaceProvider is a pure in-memory contracts.ModelAPIProvider for zero-socket tests.
type mockHuggingFaceProvider struct {
	mu          sync.Mutex
	secrets     *secrets.Store
	probeCalls  int
	completeFn  func(ctx context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error)
	probeReply  string
	probeModel  string
	baseURLSeen string
}

var _ contracts.ModelAPIProvider = (*mockHuggingFaceProvider)(nil)

func (m *mockHuggingFaceProvider) ID() string                   { return agentapi.ProviderHuggingFace }
func (m *mockHuggingFaceProvider) Category() contracts.Category { return contracts.CategoryAPI }
func (m *mockHuggingFaceProvider) DefaultBaseURL() string       { return "https://router.huggingface.co/v1" }
func (m *mockHuggingFaceProvider) AuthKind() contracts.AuthKind { return contracts.AuthHFToken }
func (m *mockHuggingFaceProvider) SecretKeyName() string        { return string(secrets.HuggingFaceToken) }
func (m *mockHuggingFaceProvider) SupportsCustomEndpoint() bool { return true }
func (m *mockHuggingFaceProvider) IsLoopbackOnly(baseURLOverride string) bool {
	return agentapi.IsLoopbackEndpoint(baseURLOverride)
}

func (m *mockHuggingFaceProvider) Metadata() contracts.ProviderMetadata {
	return contracts.ProviderMetadata{
		ID:           m.ID(),
		Name:         "HuggingFace / TGI·vLLM",
		Category:     contracts.CategoryAPI,
		Priority:     7,
		Description:  "Mock HuggingFace provider for API wiring tests",
		DefaultModel: "Qwen/Qwen2.5-72B-Instruct",
		RecommendedModels: []contracts.ModelOption{
			{ID: "Qwen/Qwen2.5-72B-Instruct", Label: "Qwen 2.5 72B Instruct", Tier: "flagship", Recommended: true},
		},
		AuthModes: []string{string(contracts.AuthHFToken), string(contracts.AuthLoopback)},
		AuthHint:  "Requires huggingface_token in local Keychain.",
	}
}

func (m *mockHuggingFaceProvider) Capabilities() contracts.ProviderCapabilities {
	return contracts.ProviderCapabilities{
		SupportsControlled:     true,
		SupportsDirectComplete: true,
		SupportsCustomEndpoint: true,
	}
}

func (m *mockHuggingFaceProvider) ListModels(_ context.Context, _ contracts.ProviderSettings) ([]contracts.ModelOption, error) {
	return m.Metadata().RecommendedModels, nil
}

func (m *mockHuggingFaceProvider) hasToken(ctx context.Context) bool {
	if m.secrets == nil {
		return false
	}
	v, err := m.secrets.Get(ctx, secrets.HuggingFaceToken)
	return err == nil && len(v.Reveal()) > 0
}

func (m *mockHuggingFaceProvider) CheckAvailability(ctx context.Context, cfg contracts.ProviderSettings) contracts.AvailabilityStatus {
	base := strings.TrimSpace(cfg.BaseURL)
	if base == "" {
		base = m.DefaultBaseURL()
	}
	ready := m.IsLoopbackOnly(base) || m.hasToken(ctx)
	return contracts.AvailabilityStatus{
		Available:   true,
		Version:     "hf-mock-v1",
		AuthReady:   ready,
		AuthHint:    "Mock HF provider",
		EndpointURL: base,
	}
}

func (m *mockHuggingFaceProvider) HealthCheck(ctx context.Context, cfg contracts.ProviderSettings) (bool, string) {
	st := m.CheckAvailability(ctx, cfg)
	return st.Available && st.AuthReady, "ok"
}

func (m *mockHuggingFaceProvider) ProbeConnection(ctx context.Context, req contracts.ProbeRequest) (contracts.ConnectionTestResult, error) {
	m.mu.Lock()
	m.probeCalls++
	m.baseURLSeen = req.Settings.BaseURL
	reply := m.probeReply
	if reply == "" {
		reply = "OK"
	}
	ansModel := m.probeModel
	if ansModel == "" {
		ansModel = req.Model
	}
	if ansModel == "" {
		ansModel = m.Metadata().DefaultModel
	}
	m.mu.Unlock()

	if !m.IsLoopbackOnly(req.Settings.BaseURL) && !m.hasToken(ctx) {
		return contracts.ConnectionTestResult{
			OK:          false,
			ProviderID:  m.ID(),
			Category:    contracts.CategoryAPI,
			Model:       ansModel,
			Error:       "huggingface_token is not configured",
			Remediation: "Save huggingface_token in Settings -> Secrets.",
		}, nil
	}

	return contracts.ConnectionTestResult{
		OK:            true,
		ProviderID:    m.ID(),
		Category:      contracts.CategoryAPI,
		Model:         ansModel,
		AnsweredModel: ansModel,
		Version:       "hf-mock-v1",
		LatencyMS:     12,
		ReplyPreview:  reply,
	}, nil
}

func (m *mockHuggingFaceProvider) Complete(ctx context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error) {
	m.mu.Lock()
	fn := m.completeFn
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx, req)
	}
	model := req.Model
	if model == "" {
		model = m.Metadata().DefaultModel
	}
	return contracts.CompleteResponse{
		ProviderID:    m.ID(),
		Text:          "OK",
		AnsweredModel: model,
		TokensIn:      10,
		TokensOut:     5,
		LatencyMS:     15,
	}, nil
}

func newAgentTestServer(t *testing.T, withMockHF *mockHuggingFaceProvider) (*Server, *store.Store, *secrets.Store, string) {
	t.Helper()
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	gate := egress.NewGate(st, nil, nil)
	sec := secrets.NewStore(secrets.NewMemoryKeychain(), "")
	reg := runners.NewRegistry()
	fixedNow := func() time.Time { return time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC) }

	var mgr *agentmanager.AgentManager
	if withMockHF != nil {
		withMockHF.secrets = sec
		apiMgr := agentapi.NewManager(agentapi.ManagerConfig{
			Registry: reg,
			Gate:     gate,
			Secrets:  sec,
		})
		apiMgr.Register(withMockHF)
		mgr = agentmanager.New(agentmanager.Options{
			DataDir:       dataDir,
			Runners:       reg,
			Gate:          gate,
			Secrets:       sec,
			Clock:         fixedNow,
			ClientManager: agentclient.NewManager(reg),
			APIManager:    apiMgr,
		})
	}

	srv := newWorkbenchTestServer(t, Dependencies{
		Store:        st,
		Gate:         gate,
		Secrets:      sec,
		Runners:      reg,
		AgentManager: mgr,
		DataDir:      dataDir,
		Clock:        fixedNow,
	})
	return srv, st, sec, dataDir
}

func invokeRawJSON(t *testing.T, method, target string, pathVals map[string]string, rawBody string, fn http.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if rawBody != "" {
		reader = bytes.NewBufferString(rawBody)
	}
	req := httptest.NewRequest(method, target, reader)
	if rawBody != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range pathVals {
		req.SetPathValue(k, v)
	}
	rec := httptest.NewRecorder()
	fn(rec, req)
	return rec
}

func TestAgentProviders_ListFilterAndVerifiedOnly(t *testing.T) {
	srv, _, _, _ := newAgentTestServer(t, nil)

	// 1. All providers (3 clients + 4 APIs, 0 verified initially).
	recAll := invokeHandlerJSON(t, http.MethodGet, "/api/agents/providers", nil, nil, srv.handleListAgentProviders)
	if recAll.Code != http.StatusOK {
		t.Fatalf("GET /api/agents/providers status=%d body=%s", recAll.Code, recAll.Body.String())
	}
	var allResp agentmanager.ProviderListResponse
	if err := json.Unmarshal(recAll.Body.Bytes(), &allResp); err != nil {
		t.Fatalf("unmarshal providers: %v", err)
	}
	if allResp.ClientCount != 3 || allResp.APICount != 4 || allResp.VerifiedCount != 0 {
		t.Fatalf("unexpected counts: client=%d api=%d verified=%d", allResp.ClientCount, allResp.APICount, allResp.VerifiedCount)
	}
	if len(allResp.Items) != 7 {
		t.Fatalf("expected 7 providers, got %d", len(allResp.Items))
	}

	seenIDs := make(map[string]contracts.Category, len(allResp.Items))
	for _, item := range allResp.Items {
		seenIDs[item.ID] = item.Category
	}
	for _, wantClient := range []string{"claudecode", "antigravity", "codex"} {
		if seenIDs[wantClient] != contracts.CategoryClient {
			t.Fatalf("expected client provider %q, got category %q", wantClient, seenIDs[wantClient])
		}
	}
	for _, wantAPI := range []string{"claudeapi", "openai", "ollama", "huggingface"} {
		if seenIDs[wantAPI] != contracts.CategoryAPI {
			t.Fatalf("expected api provider %q, got category %q", wantAPI, seenIDs[wantAPI])
		}
	}

	// 2. Category=api filter.
	recAPI := invokeHandlerJSON(t, http.MethodGet, "/api/agents/providers?category=api", nil, nil, srv.handleListAgentProviders)
	if recAPI.Code != http.StatusOK {
		t.Fatalf("category=api status=%d body=%s", recAPI.Code, recAPI.Body.String())
	}
	var apiResp agentmanager.ProviderListResponse
	if err := json.Unmarshal(recAPI.Body.Bytes(), &apiResp); err != nil {
		t.Fatalf("unmarshal api providers: %v", err)
	}
	if len(apiResp.Items) != 4 {
		t.Fatalf("expected 4 api providers, got %d", len(apiResp.Items))
	}
	for _, item := range apiResp.Items {
		if item.Category != contracts.CategoryAPI {
			t.Fatalf("expected only api category items, got %q (%s)", item.Category, item.ID)
		}
	}

	// 3. Invalid category -> 400 VALIDATION_ERROR.
	recBadCat := invokeHandlerJSON(t, http.MethodGet, "/api/agents/providers?category=bogus", nil, nil, srv.handleListAgentProviders)
	if recBadCat.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid category, got %d body=%s", recBadCat.Code, recBadCat.Body.String())
	}
	var errEnv ErrorEnvelope
	_ = json.Unmarshal(recBadCat.Body.Bytes(), &errEnv)
	if errEnv.Error.Code != CodeValidationError {
		t.Fatalf("error code = %q, want %q", errEnv.Error.Code, CodeValidationError)
	}

	// 4. verifiedOnly=true starts empty.
	recVerified := invokeHandlerJSON(t, http.MethodGet, "/api/agents/providers?verifiedOnly=true", nil, nil, srv.handleListAgentProviders)
	if recVerified.Code != http.StatusOK {
		t.Fatalf("verifiedOnly=true status=%d body=%s", recVerified.Code, recVerified.Body.String())
	}
	var verifiedResp agentmanager.ProviderListResponse
	if err := json.Unmarshal(recVerified.Body.Bytes(), &verifiedResp); err != nil {
		t.Fatalf("unmarshal verified providers: %v", err)
	}
	if verifiedResp.VerifiedCount != 0 || len(verifiedResp.Items) != 0 {
		t.Fatalf("expected 0 verified providers initially, got count=%d items=%d", verifiedResp.VerifiedCount, len(verifiedResp.Items))
	}
}

func TestAgentConfig_GetSaveStrictAndAudit(t *testing.T) {
	srv, st, _, dataDir := newAgentTestServer(t, nil)

	// 1. Default GET returns ~/.zoorompt workspaceDir.
	recGet := invokeHandlerJSON(t, http.MethodGet, "/api/agents/config", nil, nil, srv.handleGetAgentConfig)
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET /api/agents/config status=%d body=%s", recGet.Code, recGet.Body.String())
	}
	var defCfg agentconfig.AgentConfig
	if err := json.Unmarshal(recGet.Body.Bytes(), &defCfg); err != nil {
		t.Fatalf("unmarshal default config: %v", err)
	}
	if defCfg.WorkspaceDir != agentconfig.DefaultWorkspaceDir {
		t.Fatalf("default workspaceDir = %q, want %q", defCfg.WorkspaceDir, agentconfig.DefaultWorkspaceDir)
	}

	// 2. Reject unknown fields strictly.
	recUnknown := invokeRawJSON(t, http.MethodPut, "/api/agents/config", nil, `{"workspaceDir":"~/.zoorompt","unexpectedField":true}`, srv.handleSaveAgentConfig)
	if recUnknown.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for unknown field, got %d body=%s", recUnknown.Code, recUnknown.Body.String())
	}

	// 3. Reject invalid defaultCategory.
	recBadCat := invokeRawJSON(t, http.MethodPut, "/api/agents/config", nil, `{"defaultCategory":"invalid"}`, srv.handleSaveAgentConfig)
	if recBadCat.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid defaultCategory, got %d body=%s", recBadCat.Code, recBadCat.Body.String())
	}

	// 4. Save valid workspaceDir + per-provider baseUrl and clientConfigDir.
	customWS := filepath.Join(t.TempDir(), "my-prompts")
	customHome := filepath.Join(t.TempDir(), "custom-claude-home")
	updatePayload := agentconfig.AgentConfig{
		DefaultCategory:   contracts.CategoryAPI,
		DefaultProviderID: "huggingface",
		DefaultModel:      "Qwen/Qwen2.5-72B-Instruct",
		DefaultEffort:     "high",
		WorkspaceDir:      customWS,
		Providers: map[string]contracts.ProviderSettings{
			"huggingface": {BaseURL: "http://127.0.0.1:8000/v1", EndpointMode: "local_tgi"},
			"claudecode":  {ClientConfigDir: customHome},
		},
	}
	recPut := invokeHandlerJSON(t, http.MethodPut, "/api/agents/config", nil, updatePayload, srv.handleSaveAgentConfig)
	if recPut.Code != http.StatusOK {
		t.Fatalf("PUT /api/agents/config status=%d body=%s", recPut.Code, recPut.Body.String())
	}
	var saved agentconfig.AgentConfig
	if err := json.Unmarshal(recPut.Body.Bytes(), &saved); err != nil {
		t.Fatalf("unmarshal saved config: %v", err)
	}
	if saved.WorkspaceDir != customWS ||
		saved.Providers["huggingface"].BaseURL != "http://127.0.0.1:8000/v1" ||
		saved.Providers["claudecode"].ClientConfigDir != customHome {
		t.Fatalf("unexpected saved config: %+v", saved)
	}

	// Verify 0600 file persistence.
	fi, err := os.Stat(filepath.Join(dataDir, agentconfig.ConfigFileName))
	if err != nil {
		t.Fatalf("stat agent_config.json: %v", err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("agent_config.json mode = %o, want 0600", fi.Mode().Perm())
	}

	// Verify GET reflects persisted values.
	recGet2 := invokeHandlerJSON(t, http.MethodGet, "/api/agents/config", nil, nil, srv.handleGetAgentConfig)
	var reloaded agentconfig.AgentConfig
	_ = json.Unmarshal(recGet2.Body.Bytes(), &reloaded)
	if reloaded.WorkspaceDir != customWS || reloaded.Providers["huggingface"].BaseURL != "http://127.0.0.1:8000/v1" {
		t.Fatalf("reloaded config mismatch: %+v", reloaded)
	}

	// Verify non-secret audit entry recorded.
	rows, err := st.QueryAudit(context.Background(), 50)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	foundAudit := false
	for _, row := range rows {
		if row.Action == "agents.config_updated" && strings.Contains(row.Target, "defaultProviderId=huggingface") && strings.Contains(row.Target, customWS) {
			foundAudit = true
			break
		}
	}
	if !foundAudit {
		t.Fatalf("expected agents.config_updated audit entry with non-secret summary, got %+v", rows)
	}
}

func TestAgentConnectionTest_VerifyPersistAndSecretInvalidation(t *testing.T) {
	mockHF := &mockHuggingFaceProvider{
		probeReply: "OK",
		probeModel: "Qwen/Qwen2.5-72B-Instruct",
	}
	srv, st, _, _ := newAgentTestServer(t, mockHF)

	// 1. Missing providerId -> 400 VALIDATION_ERROR.
	recMissing := invokeHandlerJSON(t, http.MethodPost, "/api/agents/test", nil, agentmanager.TestConnectionRequest{}, srv.handleTestAgentConnection)
	if recMissing.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when providerId is empty, got %d body=%s", recMissing.Code, recMissing.Body.String())
	}

	// 2. Save huggingface_token via PUT /api/secrets/huggingface_token.
	recSetSec := invokeHandlerJSON(t, http.MethodPut, "/api/secrets/huggingface_token",
		map[string]string{"provider": "huggingface_token"},
		map[string]string{"value": "hf_test_token_placeholder_1234567890"},
		srv.handleSetSecret,
	)
	if recSetSec.Code != http.StatusOK {
		t.Fatalf("PUT /api/secrets/huggingface_token status=%d body=%s", recSetSec.Code, recSetSec.Body.String())
	}

	// 3. POST /api/agents/test passes and persists verifiedConnections.
	recTest := invokeHandlerJSON(t, http.MethodPost, "/api/agents/test", nil, agentmanager.TestConnectionRequest{
		ProviderID: "huggingface",
		Model:      "Qwen/Qwen2.5-72B-Instruct",
	}, srv.handleTestAgentConnection)
	if recTest.Code != http.StatusOK {
		t.Fatalf("POST /api/agents/test status=%d body=%s", recTest.Code, recTest.Body.String())
	}
	var testRes contracts.ConnectionTestResult
	if err := json.Unmarshal(recTest.Body.Bytes(), &testRes); err != nil {
		t.Fatalf("unmarshal test result: %v", err)
	}
	if !testRes.OK || !testRes.Verified || testRes.ProviderID != "huggingface" || testRes.ReplyPreview != "OK" || testRes.Workspace == nil {
		t.Fatalf("unexpected test result: %+v", testRes)
	}

	// Verify persisted in AgentConfig.
	cfgAfter := srv.AgentManager().GetConfig()
	if rec, ok := cfgAfter.VerifiedConnections["huggingface"]; !ok || !rec.Verified {
		t.Fatalf("expected verifiedConnections[huggingface] persisted, got %+v", cfgAfter.VerifiedConnections)
	}

	// Verify GET /api/agents/providers?verifiedOnly=true returns huggingface.
	recVerified := invokeHandlerJSON(t, http.MethodGet, "/api/agents/providers?verifiedOnly=true", nil, nil, srv.handleListAgentProviders)
	if recVerified.Code != http.StatusOK {
		t.Fatalf("GET verifiedOnly=true status=%d body=%s", recVerified.Code, recVerified.Body.String())
	}
	var verifiedResp agentmanager.ProviderListResponse
	if err := json.Unmarshal(recVerified.Body.Bytes(), &verifiedResp); err != nil {
		t.Fatalf("unmarshal verifiedOnly response: %v", err)
	}
	if verifiedResp.VerifiedCount != 1 || len(verifiedResp.Items) != 1 || verifiedResp.Items[0].ID != "huggingface" || !verifiedResp.Items[0].Verified {
		t.Fatalf("expected 1 verified huggingface provider, got %+v", verifiedResp)
	}

	// Verify audit row agents.connection_tested recorded with outcome "ok" and zero secrets.
	rows, err := st.QueryAudit(context.Background(), 50)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	foundTestAudit := false
	for _, row := range rows {
		if row.Action == "agents.connection_tested" && row.Target == "huggingface" && row.Outcome == "ok" {
			foundTestAudit = true
		}
		if strings.Contains(row.Target, "hf_test_token") {
			t.Fatalf("secret token leaked into audit log: %+v", row)
		}
	}
	if !foundTestAudit {
		t.Fatalf("expected agents.connection_tested audit row, got %+v", rows)
	}

	// 4. DELETE /api/secrets/huggingface_token immediately invalidates HuggingFace's verified status!
	recDelSec := invokeHandlerJSON(t, http.MethodDelete, "/api/secrets/huggingface_token",
		map[string]string{"provider": "huggingface_token"},
		nil,
		srv.handleDeleteSecret,
	)
	if recDelSec.Code != http.StatusOK {
		t.Fatalf("DELETE /api/secrets/huggingface_token status=%d body=%s", recDelSec.Code, recDelSec.Body.String())
	}

	recAfterDel := invokeHandlerJSON(t, http.MethodGet, "/api/agents/providers?verifiedOnly=true", nil, nil, srv.handleListAgentProviders)
	if recAfterDel.Code != http.StatusOK {
		t.Fatalf("GET verifiedOnly after delete status=%d body=%s", recAfterDel.Code, recAfterDel.Body.String())
	}
	var afterDelResp agentmanager.ProviderListResponse
	_ = json.Unmarshal(recAfterDel.Body.Bytes(), &afterDelResp)
	if afterDelResp.VerifiedCount != 0 || len(afterDelResp.Items) != 0 {
		t.Fatalf("expected HuggingFace verification invalidated after secret deletion, got count=%d items=%d", afterDelResp.VerifiedCount, len(afterDelResp.Items))
	}
}

func TestAgentWorkspaceCheck_CreateAndRefuseForbidden(t *testing.T) {
	srv, _, _, _ := newAgentTestServer(t, nil)

	// 1. Create and verify a temp workspace directory.
	wsPath := filepath.Join(t.TempDir(), "zoorompt-workspace")
	recOK := invokeHandlerJSON(t, http.MethodPost, "/api/agents/workspace/check", nil, AgentWorkspaceCheckRequestDTO{
		Path:            wsPath,
		CreateIfMissing: true,
	}, srv.handleCheckAgentWorkspace)
	if recOK.Code != http.StatusOK {
		t.Fatalf("POST /api/agents/workspace/check status=%d body=%s", recOK.Code, recOK.Body.String())
	}
	var wsRes contracts.WorkspaceCheckResult
	if err := json.Unmarshal(recOK.Body.Bytes(), &wsRes); err != nil {
		t.Fatalf("unmarshal workspace result: %v", err)
	}
	if !wsRes.Exists || !wsRes.Created || !wsRes.Writable {
		t.Fatalf("expected created writable workspace, got %+v", wsRes)
	}

	// 2. Refuse "/" with 403 PRIVATE_PATH_REFUSED.
	recRoot := invokeHandlerJSON(t, http.MethodPost, "/api/agents/workspace/check", nil, AgentWorkspaceCheckRequestDTO{
		Path: "/",
	}, srv.handleCheckAgentWorkspace)
	if recRoot.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for '/', got %d body=%s", recRoot.Code, recRoot.Body.String())
	}
	var rootErr ErrorEnvelope
	_ = json.Unmarshal(recRoot.Body.Bytes(), &rootErr)
	if rootErr.Error.Code != CodePrivatePathRefused {
		t.Fatalf("error code for '/' = %q, want %q", rootErr.Error.Code, CodePrivatePathRefused)
	}

	// 3. Refuse a regular file path with 422 VALIDATION_ERROR.
	notDir := filepath.Join(t.TempDir(), "regular-file.txt")
	if err := os.WriteFile(notDir, []byte("hello"), 0o600); err != nil {
		t.Fatalf("write regular file: %v", err)
	}
	recFile := invokeHandlerJSON(t, http.MethodPost, "/api/agents/workspace/check", nil, AgentWorkspaceCheckRequestDTO{
		Path: notDir,
	}, srv.handleCheckAgentWorkspace)
	if recFile.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for non-directory path, got %d body=%s", recFile.Code, recFile.Body.String())
	}
	var fileErr ErrorEnvelope
	_ = json.Unmarshal(recFile.Body.Bytes(), &fileErr)
	if fileErr.Error.Code != CodeValidationError {
		t.Fatalf("error code for file = %q, want %q", fileErr.Error.Code, CodeValidationError)
	}
}

func TestOptimizeVersion_RoutesThroughAgentManagerHuggingFace(t *testing.T) {
	ctx := context.Background()
	proposed := "---\nname: hf-skill\ndescription: Improved via HF\n---\n\n## Rules\n- Output strict JSON.\n"

	var calledProvider string
	var calledModel string
	mockHF := &mockHuggingFaceProvider{
		completeFn: func(_ context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error) {
			calledProvider = req.ProviderID
			calledModel = req.Model
			payload := `{"summary":"Tighten output format","rationale":"Route verified through AgentManager","proposedContent":` +
				mustJSON(t, proposed) +
				`,"expectedImprovements":["Deterministic JSON output"]}`
			return contracts.CompleteResponse{
				ProviderID:    agentapi.ProviderHuggingFace,
				Text:          payload,
				AnsweredModel: "Qwen/Qwen2.5-72B-Instruct",
			}, nil
		},
	}

	srv, st, sec, _ := newAgentTestServer(t, mockHF)
	if err := sec.Set(ctx, secrets.HuggingFaceToken, secrets.NewValue([]byte("hf_opt_test_token_123456"))); err != nil {
		t.Fatalf("secrets.Set: %v", err)
	}

	proj, err := st.CreateProject(ctx, "hf-opt-proj", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	orig := "---\nname: hf-skill\ndescription: Baseline\n---\n\n## Rules\n- Be helpful.\n"
	rep, err := diff.ImportInlineFiles(ctx, st, proj.ID, diff.KindSkill, map[string][]byte{
		"SKILL.md": []byte(orig),
	}, "", "v1", diff.OriginImport, "", true)
	if err != nil {
		t.Fatalf("ImportInlineFiles: %v", err)
	}

	rec := invokeHandlerJSON(t, http.MethodPost, "/api/projects/"+proj.ID+"/versions/"+rep.VersionID+"/optimize",
		map[string]string{"projectId": proj.ID, "versionId": rep.VersionID},
		OptimizeVersionRequestDTO{
			Goal:            "Enforce strict JSON output",
			Runner:          "huggingface",
			ConfirmProvider: true,
		},
		srv.handleOptimizeVersion,
	)
	if rec.Code != http.StatusOK {
		t.Fatalf("optimize via huggingface status=%d body=%s", rec.Code, rec.Body.String())
	}

	var out OptimizeVersionResponseDTO
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("unmarshal optimize response: %v", err)
	}
	if calledProvider != "huggingface" || calledModel != "Qwen/Qwen2.5-72B-Instruct" {
		t.Fatalf("expected AgentManager.Complete called for huggingface/Qwen, got provider=%q model=%q", calledProvider, calledModel)
	}
	if out.Runner != "huggingface" || out.Model != "Qwen/Qwen2.5-72B-Instruct" || out.ProposedContent != proposed {
		t.Fatalf("unexpected optimize output: %+v", out)
	}
	if len(out.DiffLines) == 0 {
		t.Fatalf("expected non-empty diffLines")
	}
}

func TestContractJSON_AgentManagerDefsPresent(t *testing.T) {
	contractPath := filepath.Join("..", "..", "api", "schema", "contract.json")
	raw, err := os.ReadFile(contractPath)
	if err != nil {
		t.Fatalf("read contract.json: %v", err)
	}
	var doc struct {
		Defs map[string]map[string]any `json:"$defs"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse contract.json: %v", err)
	}

	expectedDefs := []string{
		"AgentCategory",
		"AgentAuthKind",
		"AgentModelOptionDTO",
		"AgentProviderSettingsDTO",
		"ClientHomeInspectionDTO",
		"WorkspaceCheckResultDTO",
		"VerifiedConnectionRecordDTO",
		"AgentConfigDTO",
		"AgentProviderDTO",
		"AgentProviderListResponseDTO",
		"AgentTestConnectionRequestDTO",
		"AgentConnectionTestResultDTO",
		"AgentWorkspaceCheckRequestDTO",
	}
	for _, name := range expectedDefs {
		def, ok := doc.Defs[name]
		if !ok {
			t.Fatalf("contract.json missing $defs.%s", name)
		}
		if def["type"] == "object" {
			if ap, exists := def["additionalProperties"]; !exists || ap != false {
				t.Fatalf("contract.json $defs.%s must set additionalProperties=false, got %v", name, ap)
			}
		}
	}
}
