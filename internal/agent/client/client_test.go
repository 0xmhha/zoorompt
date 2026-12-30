package client

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
)

// Compile-time interface satisfaction checks for all 3 atomic CLI agent clients.
var (
	_ contracts.AgentClient = (*ClaudeCodeClient)(nil)
	_ contracts.AgentClient = (*AntigravityClient)(nil)
	_ contracts.AgentClient = (*CodexClient)(nil)
)

// --- Pure-Go Stub Runners for Isolated Unit Tests ---

type stubDirectRunner struct {
	mu           sync.RWMutex
	name         string
	version      string
	versionErr   error
	binaryPath   string
	completeResp runners.DirectResponse
	completeErr  error
	lastDirect   runners.DirectRequest
	runResult    runners.RunResult
	runErr       error
	prepareErr   error
}

func (s *stubDirectRunner) Name() string { return s.name }

func (s *stubDirectRunner) Version(_ context.Context) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.version, s.versionErr
}

func (s *stubDirectRunner) Capabilities() runners.Capabilities {
	return runners.Capabilities{
		ReplaceSystemPrompt: true,
		ReportsModel:        true,
	}
}

func (s *stubDirectRunner) Prepare(_ context.Context, spec runners.RunSpec) (runners.Prepared, error) {
	s.mu.RLock()
	err := s.prepareErr
	s.mu.RUnlock()
	if err != nil {
		return runners.Prepared{}, err
	}
	return runners.Prepared{
		RunID:      spec.RunID,
		RunnerName: s.name,
		Spec:       spec,
	}, nil
}

func (s *stubDirectRunner) Run(_ context.Context, p runners.Prepared, _ runners.EventSink) (runners.RunResult, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	res := s.runResult
	if res.RunID == "" {
		res.RunID = p.RunID
	}
	return res, s.runErr
}

func (s *stubDirectRunner) Complete(_ context.Context, req runners.DirectRequest) (runners.DirectResponse, error) {
	s.mu.Lock()
	s.lastDirect = req
	resp := s.completeResp
	err := s.completeErr
	s.mu.Unlock()
	return resp, err
}

func (s *stubDirectRunner) SetBinaryPath(p string) {
	s.mu.Lock()
	s.binaryPath = p
	s.mu.Unlock()
}

func (s *stubDirectRunner) ResolvedPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.binaryPath
}

func (s *stubDirectRunner) LastDirectRequest() runners.DirectRequest {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.lastDirect
}

// stubVersionOnlyRunner implements runners.Runner without runners.DirectModelClient (like CodexRunner).
type stubVersionOnlyRunner struct {
	mu         sync.RWMutex
	name       string
	version    string
	versionErr error
	binaryPath string
}

func (s *stubVersionOnlyRunner) Name() string { return s.name }
func (s *stubVersionOnlyRunner) Version(_ context.Context) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.version, s.versionErr
}
func (s *stubVersionOnlyRunner) Capabilities() runners.Capabilities { return runners.Capabilities{} }
func (s *stubVersionOnlyRunner) Prepare(_ context.Context, spec runners.RunSpec) (runners.Prepared, error) {
	return runners.Prepared{RunID: spec.RunID, RunnerName: s.name, Spec: spec}, nil
}
func (s *stubVersionOnlyRunner) Run(_ context.Context, p runners.Prepared, _ runners.EventSink) (runners.RunResult, error) {
	return runners.RunResult{RunID: p.RunID, Status: runners.StatusPassed, FinalReply: "executed"}, nil
}
func (s *stubVersionOnlyRunner) SetBinaryPath(p string) {
	s.mu.Lock()
	s.binaryPath = p
	s.mu.Unlock()
}
func (s *stubVersionOnlyRunner) ResolvedPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.binaryPath
}

// mockAgentClient implements contracts.AgentClient for Manager unit tests.
type mockAgentClient struct {
	id         string
	priority   int
	probeRes   contracts.ConnectionTestResult
	probeErr   error
	completeFn func(ctx context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error)
}

func (m *mockAgentClient) ID() string                  { return m.id }
func (m *mockAgentClient) Category() contracts.Category { return contracts.CategoryClient }
func (m *mockAgentClient) Metadata() contracts.ProviderMetadata {
	return contracts.ProviderMetadata{
		ID:       m.id,
		Name:     "Mock " + m.id,
		Category: contracts.CategoryClient,
		Priority: m.priority,
	}
}
func (m *mockAgentClient) Capabilities() contracts.ProviderCapabilities {
	return contracts.ProviderCapabilities{SupportsDirectComplete: true}
}
func (m *mockAgentClient) ListModels(_ context.Context, _ contracts.ProviderSettings) ([]contracts.ModelOption, error) {
	return []contracts.ModelOption{{ID: "mock-model", Label: "Mock Model", Recommended: true}}, nil
}
func (m *mockAgentClient) CheckAvailability(_ context.Context, _ contracts.ProviderSettings) contracts.AvailabilityStatus {
	return contracts.AvailabilityStatus{Available: true, AuthReady: true}
}
func (m *mockAgentClient) ProbeConnection(_ context.Context, _ contracts.ProbeRequest) (contracts.ConnectionTestResult, error) {
	return m.probeRes, m.probeErr
}
func (m *mockAgentClient) Complete(ctx context.Context, req contracts.CompleteRequest) (contracts.CompleteResponse, error) {
	if m.completeFn != nil {
		return m.completeFn(ctx, req)
	}
	return contracts.CompleteResponse{ProviderID: m.id, Text: "mock-ok", AnsweredModel: req.Model}, nil
}
func (m *mockAgentClient) DefaultBinary() string          { return m.id }
func (m *mockAgentClient) DefaultClientConfigDir() string { return "~/." + m.id }
func (m *mockAgentClient) InstructionFileNames() []string { return []string{"AGENTS.md"} }
func (m *mockAgentClient) ResolveBinary(_ string) (string, bool) {
	return "/usr/local/bin/" + m.id, true
}
func (m *mockAgentClient) InspectClientHome(_ context.Context, override string) contracts.ClientHomeInspection {
	return contracts.ClientHomeInspection{ConfiguredPath: override, InstructionFiles: []string{}}
}
func (m *mockAgentClient) Execute(_ context.Context, req contracts.ExecuteRequest) (contracts.ExecuteResponse, error) {
	return contracts.ExecuteResponse{Result: runners.RunResult{RunID: req.Spec.RunID, Status: runners.StatusPassed}}, nil
}

func makeTempExecutable(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\necho ok\n"), 0o700); err != nil {
		t.Fatalf("create temp executable %s: %v", name, err)
	}
	return p
}

// --- InspectClientHome Tests ---

func TestInspectClientHome_ClaudeCodeAndDecoySecretNeverRead(t *testing.T) {
	home := t.TempDir()
	mustWriteFile(t, filepath.Join(home, "CLAUDE.md"), "# Claude instructions\n")
	mustWriteFile(t, filepath.Join(home, "settings.json"), "{}\n")
	mustMkdirAll(t, filepath.Join(home, "skills", "s1"))
	mustMkdirAll(t, filepath.Join(home, "skills", "s2"))
	mustWriteFile(t, filepath.Join(home, "skills", ".DS_Store"), "ignored")
	mustMkdirAll(t, filepath.Join(home, "plugins", "p1"))

	// Create a decoy secret.key with 0000 permissions AND sentinel text:
	// InspectClientHome must NEVER open/read secret.key or include it in results.
	secretPath := filepath.Join(home, "secret.key")
	mustWriteFile(t, secretPath, "TOP_SECRET_DECOY_VALUE_DO_NOT_READ")
	if err := os.Chmod(secretPath, 0o000); err != nil {
		t.Fatalf("chmod decoy secret: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(secretPath, 0o600) })

	cc := NewClaudeCodeClient(nil)
	res := cc.InspectClientHome(context.Background(), home)

	if !res.Exists || !res.Readable {
		t.Fatalf("expected Exists=true Readable=true, got %+v", res)
	}
	if res.ConfiguredPath != home || res.ResolvedPath != home {
		t.Fatalf("unexpected paths: configured=%q resolved=%q", res.ConfiguredPath, res.ResolvedPath)
	}
	wantFiles := []string{"CLAUDE.md", "settings.json"}
	if !reflect.DeepEqual(res.InstructionFiles, wantFiles) {
		t.Fatalf("InstructionFiles = %v, want %v", res.InstructionFiles, wantFiles)
	}
	if res.SkillsCount != 2 {
		t.Fatalf("SkillsCount = %d, want 2", res.SkillsCount)
	}
	if res.PluginsCount != 1 {
		t.Fatalf("PluginsCount = %d, want 1", res.PluginsCount)
	}
	if strings.Contains(res.StatusNote, "secret.key") || strings.Contains(res.StatusNote, "TOP_SECRET") {
		t.Fatalf("decoy secret leaked into StatusNote: %q", res.StatusNote)
	}
	if !strings.Contains(res.StatusNote, "CLAUDE.md") || !strings.Contains(res.StatusNote, "Skills 2") || !strings.Contains(res.StatusNote, "Plugins 1") {
		t.Fatalf("unexpected StatusNote: %q", res.StatusNote)
	}
}

func TestInspectClientHome_AntigravityAndCodexLayouts(t *testing.T) {
	geminiHome := t.TempDir()
	mustWriteFile(t, filepath.Join(geminiHome, "GEMINI.md"), "# Gemini\n")
	mustWriteFile(t, filepath.Join(geminiHome, "AGENTS.md"), "# Agents\n")
	mustMkdirAll(t, filepath.Join(geminiHome, "skills", "user-skill"))
	mustMkdirAll(t, filepath.Join(geminiHome, "antigravity-cli", "builtin", "skills", "builtin-1"))
	mustMkdirAll(t, filepath.Join(geminiHome, "antigravity-cli", "builtin", "skills", "builtin-2"))
	mustMkdirAll(t, filepath.Join(geminiHome, "config", "plugins", "plug-a"))
	mustMkdirAll(t, filepath.Join(geminiHome, "plugins", "plug-b"))

	ag := NewAntigravityClient(nil)
	agRes := ag.InspectClientHome(context.Background(), geminiHome)
	if !agRes.Exists || !agRes.Readable {
		t.Fatalf("antigravity home expected exists & readable, got %+v", agRes)
	}
	if !reflect.DeepEqual(agRes.InstructionFiles, []string{"GEMINI.md", "AGENTS.md"}) {
		t.Fatalf("antigravity InstructionFiles = %v", agRes.InstructionFiles)
	}
	if agRes.SkillsCount != 3 {
		t.Fatalf("antigravity SkillsCount = %d, want 3", agRes.SkillsCount)
	}
	if agRes.PluginsCount != 2 {
		t.Fatalf("antigravity PluginsCount = %d, want 2", agRes.PluginsCount)
	}

	codexHome := t.TempDir()
	mustWriteFile(t, filepath.Join(codexHome, "AGENTS.md"), "# Codex\n")
	mustWriteFile(t, filepath.Join(codexHome, "config.toml"), "model = \"o4-mini\"\n")
	mustMkdirAll(t, filepath.Join(codexHome, "skills", "code-review"))
	mustMkdirAll(t, filepath.Join(codexHome, "plugins", "ext-1"))

	cx := NewCodexClient(nil)
	cxRes := cx.InspectClientHome(context.Background(), codexHome)
	if !cxRes.Exists || !cxRes.Readable {
		t.Fatalf("codex home expected exists & readable, got %+v", cxRes)
	}
	if !reflect.DeepEqual(cxRes.InstructionFiles, []string{"AGENTS.md", "config.toml"}) {
		t.Fatalf("codex InstructionFiles = %v", cxRes.InstructionFiles)
	}
	if cxRes.SkillsCount != 1 || cxRes.PluginsCount != 1 {
		t.Fatalf("codex counts skills=%d plugins=%d, want 1/1", cxRes.SkillsCount, cxRes.PluginsCount)
	}
}

func TestInspectClientHome_MissingDirAndEntryCapAndTraversalGuard(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	res := InspectClientHome(missingDir, "~/.claude", []string{"CLAUDE.md"}, []string{"skills"}, []string{"plugins"})
	if res.Exists || res.Readable {
		t.Fatalf("missing dir should have Exists=false Readable=false, got %+v", res)
	}
	if res.InstructionFiles == nil || len(res.InstructionFiles) != 0 {
		t.Fatalf("InstructionFiles must be non-nil empty slice, got %#v", res.InstructionFiles)
	}
	if !strings.Contains(res.StatusNote, "존재하지 않습니다") {
		t.Fatalf("expected missing dir StatusNote, got %q", res.StatusNote)
	}

	// Non-directory file path.
	filePath := filepath.Join(t.TempDir(), "not-a-dir")
	mustWriteFile(t, filePath, "plain file")
	fileRes := InspectClientHome(filePath, "~/.claude", []string{"CLAUDE.md"}, nil, nil)
	if !fileRes.Exists || fileRes.Readable {
		t.Fatalf("non-dir expected Exists=true Readable=false, got %+v", fileRes)
	}

	// Safe cap of 256 entries + traversal rejection.
	parent := t.TempDir()
	mustWriteFile(t, filepath.Join(parent, "outside.md"), "outside")
	home := filepath.Join(parent, "home")
	skillsDir := filepath.Join(home, "skills")
	mustMkdirAll(t, skillsDir)
	for i := 0; i < 270; i++ {
		mustMkdirAll(t, filepath.Join(skillsDir, fmt.Sprintf("skill-%03d", i)))
	}
	capped := InspectClientHome(
		home,
		"~/.claude",
		[]string{"../outside.md", "/etc/passwd"},
		[]string{"skills", "../"},
		[]string{"plugins"},
	)
	if len(capped.InstructionFiles) != 0 {
		t.Fatalf("traversal instruction files must be rejected, got %v", capped.InstructionFiles)
	}
	if capped.SkillsCount != maxInspectDirEntries {
		t.Fatalf("SkillsCount = %d, want capped at %d", capped.SkillsCount, maxInspectDirEntries)
	}
}

// --- Manager Tests ---

func TestManager_DefaultRegistrationPriorityOrderAndLookup(t *testing.T) {
	reg := runners.NewRegistry()
	mgr := NewManager(reg)

	list := mgr.List()
	if len(list) != 3 {
		t.Fatalf("expected 3 default clients, got %d", len(list))
	}
	gotIDs := []string{list[0].ID(), list[1].ID(), list[2].ID()}
	wantIDs := []string{"claudecode", "antigravity", "codex"}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("List() order = %v, want %v", gotIDs, wantIDs)
	}

	// Lookup normalizes case/whitespace.
	c, ok := mgr.Get("  ClaudeCode ")
	if !ok || c.ID() != "claudecode" {
		t.Fatalf("expected claudecode lookup to succeed, got ok=%v c=%v", ok, c)
	}
	if _, ok := mgr.Get("unknown-client"); ok {
		t.Fatalf("expected unknown-client lookup to return false")
	}

	// Verify defaults for each client match spec.
	cc, _ := mgr.Get("claudecode")
	if cc.DefaultBinary() != "claude" || cc.DefaultClientConfigDir() != "~/.claude" || cc.Metadata().DefaultModel != "sonnet" {
		t.Fatalf("unexpected claudecode defaults: bin=%q dir=%q model=%q", cc.DefaultBinary(), cc.DefaultClientConfigDir(), cc.Metadata().DefaultModel)
	}
	ag, _ := mgr.Get("antigravity")
	if ag.DefaultBinary() != "agy" || ag.DefaultClientConfigDir() != "~/.gemini" || ag.Metadata().DefaultModel != "gemini-4-neon-high" {
		t.Fatalf("unexpected antigravity defaults: bin=%q dir=%q model=%q", ag.DefaultBinary(), ag.DefaultClientConfigDir(), ag.Metadata().DefaultModel)
	}
	cx, _ := mgr.Get("codex")
	if cx.DefaultBinary() != "codex" || cx.DefaultClientConfigDir() != "~/.codex" || cx.Metadata().DefaultModel != "o4-mini" {
		t.Fatalf("unexpected codex defaults: bin=%q dir=%q model=%q", cx.DefaultBinary(), cx.DefaultClientConfigDir(), cx.Metadata().DefaultModel)
	}
}

func TestManager_EmptyWithMockClientsAndConcurrency(t *testing.T) {
	mgr := NewEmptyManager()
	if len(mgr.List()) != 0 {
		t.Fatalf("expected empty manager list")
	}

	mockA := &mockAgentClient{
		id:       "zeta",
		priority: 10,
		probeRes: contracts.ConnectionTestResult{OK: true, ProviderID: "zeta", Category: contracts.CategoryClient, ReplyPreview: "OK"},
	}
	mockB := &mockAgentClient{
		id:       "alpha",
		priority: 10, // same priority -> tie-break by ID ascending
		probeRes: contracts.ConnectionTestResult{OK: true, ProviderID: "alpha", Category: contracts.CategoryClient, ReplyPreview: "OK"},
	}
	mockC := &mockAgentClient{
		id:       "first",
		priority: 1,
	}

	mgr.Register(mockA)
	mgr.Register(mockB)
	mgr.Register(mockC)

	list := mgr.List()
	gotIDs := []string{list[0].ID(), list[1].ID(), list[2].ID()}
	wantIDs := []string{"first", "alpha", "zeta"}
	if !reflect.DeepEqual(gotIDs, wantIDs) {
		t.Fatalf("sorted mock order = %v, want %v", gotIDs, wantIDs)
	}

	got, ok := mgr.Get("alpha")
	if !ok {
		t.Fatalf("expected alpha in manager")
	}
	probeRes, err := got.ProbeConnection(context.Background(), contracts.ProbeRequest{Model: "m1"})
	if err != nil || !probeRes.OK || probeRes.ReplyPreview != "OK" {
		t.Fatalf("unexpected mock probe: res=%+v err=%v", probeRes, err)
	}
	compRes, err := got.Complete(context.Background(), contracts.CompleteRequest{Model: "m1", UserPrompt: "hello"})
	if err != nil || compRes.Text != "mock-ok" || compRes.ProviderID != "alpha" {
		t.Fatalf("unexpected mock complete: res=%+v err=%v", compRes, err)
	}

	// Race-safety check across concurrent reads and writes.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			mgr.Register(&mockAgentClient{id: fmt.Sprintf("worker-%d", idx), priority: 20 + idx})
			_ = mgr.List()
			_, _ = mgr.Get("alpha")
		}(i)
	}
	wg.Wait()
}

// --- Client Adapter Delegation, ProbeConnection, Complete, Execute & Binary Override Tests ---

func TestClaudeCodeClient_ProbeCompleteExecuteAndBinaryOverride(t *testing.T) {
	ctx := context.Background()
	bin := makeTempExecutable(t, "fake-claude")
	home := t.TempDir()
	mustWriteFile(t, filepath.Join(home, "CLAUDE.md"), "# rules")

	stub := &stubDirectRunner{
		name:       runners.RunnerClaudeCode,
		version:    "2.1.357",
		binaryPath: bin,
		completeResp: runners.DirectResponse{
			Text:          "OK",
			AnsweredModel: "claude-sonnet-4-6",
			TokensIn:      12,
			TokensOut:     2,
			DurationMS:    42,
		},
		runResult: runners.RunResult{
			Status:     runners.StatusPassed,
			FinalReply: "harness reply",
		},
	}

	reg := runners.NewRegistry()
	reg.Register(stub)
	mgr := NewManager(reg)

	cc, ok := mgr.Get("claudecode")
	if !ok {
		t.Fatalf("claudecode not registered")
	}

	// Availability check
	avail := cc.CheckAvailability(ctx, contracts.ProviderSettings{})
	if !avail.Available || !avail.AuthReady || avail.Version != "2.1.357" || avail.ResolvedPath != bin {
		t.Fatalf("unexpected availability: %+v", avail)
	}

	// ProbeConnection checks ClientHome + exact DirectRequest contract
	probeRes, err := cc.ProbeConnection(ctx, contracts.ProbeRequest{
		Model:   "sonnet",
		Effort:  "low",
		Timeout: 5 * time.Second,
		Settings: contracts.ProviderSettings{
			ClientConfigDir: home,
		},
	})
	if err != nil {
		t.Fatalf("ProbeConnection returned error: %v", err)
	}
	if !probeRes.OK || probeRes.ProviderID != "claudecode" || probeRes.Category != contracts.CategoryClient {
		t.Fatalf("unexpected probe result: %+v", probeRes)
	}
	if probeRes.AnsweredModel != "claude-sonnet-4-6" || probeRes.ReplyPreview != "OK" || probeRes.Version != "2.1.357" {
		t.Fatalf("unexpected probe details: %+v", probeRes)
	}
	if probeRes.ClientHome == nil || !probeRes.ClientHome.Exists || !reflect.DeepEqual(probeRes.ClientHome.InstructionFiles, []string{"CLAUDE.md"}) {
		t.Fatalf("unexpected ClientHome on probe result: %+v", probeRes.ClientHome)
	}

	lastReq := stub.LastDirectRequest()
	if lastReq.UserPrompt != "Reply with exactly OK." ||
		lastReq.MaxTokens != 32 ||
		lastReq.Purpose != egress.PurposeReview ||
		lastReq.DataClass != store.ClassShareable ||
		!lastReq.AuthorConfirmedConsent ||
		!lastReq.PreAuthorized {
		t.Fatalf("probe DirectRequest mismatch: %+v", lastReq)
	}

	// Direct Complete delegation
	compRes, err := cc.Complete(ctx, contracts.CompleteRequest{
		Model:                  "opus",
		SystemPrompt:           "sys",
		UserPrompt:             "hello",
		MaxTokens:              128,
		Purpose:                egress.PurposeReview,
		DataClass:              store.ClassShareable,
		AuthorConfirmedConsent: true,
		PreAuthorized:          true,
	})
	if err != nil {
		t.Fatalf("Complete returned error: %v", err)
	}
	if compRes.ProviderID != "claudecode" || compRes.Text != "OK" || compRes.TokensIn != 12 || compRes.TokensOut != 2 || compRes.LatencyMS != 42 {
		t.Fatalf("unexpected CompleteResponse: %+v", compRes)
	}

	// Isolated Execute delegation
	execRes, err := cc.Execute(ctx, contracts.ExecuteRequest{
		Spec: runners.RunSpec{RunID: "run-123"},
	})
	if err != nil || execRes.Result.RunID != "run-123" || execRes.Result.FinalReply != "harness reply" {
		t.Fatalf("unexpected ExecuteResponse: res=%+v err=%v", execRes, err)
	}

	// Live binary override via Manager.ApplyBinaryOverride
	newBin := makeTempExecutable(t, "fake-claude-v2")
	mgr.ApplyBinaryOverride("claudecode", newBin)
	if stub.ResolvedPath() != newBin {
		t.Fatalf("expected stub binary path updated to %q, got %q", newBin, stub.ResolvedPath())
	}
	resolved, found := cc.ResolveBinary("")
	if !found || resolved != newBin {
		t.Fatalf("ResolveBinary(\"\") = (%q, %v), want (%q, true)", resolved, found, newBin)
	}

	// Probe failure returns actionable Remediation and ClientHome
	stub.completeErr = errors.New("401 unauthorized")
	failRes, err := cc.ProbeConnection(ctx, contracts.ProbeRequest{
		Settings: contracts.ProviderSettings{ClientConfigDir: home},
	})
	if err != nil {
		t.Fatalf("ProbeConnection failure should return structured result, got err=%v", err)
	}
	if failRes.OK || failRes.Error == "" || failRes.Remediation == "" || failRes.ClientHome == nil {
		t.Fatalf("expected structured failure with remediation and ClientHome, got %+v", failRes)
	}

	// Invalid one-off BinaryPath override fails fast without breaking existing override
	badRes, err := cc.ProbeConnection(ctx, contracts.ProbeRequest{
		Settings: contracts.ProviderSettings{
			BinaryPath:      filepath.Join(t.TempDir(), "nonexistent-claude"),
			ClientConfigDir: home,
		},
	})
	if err != nil || badRes.OK || !strings.Contains(badRes.Error, "not found") || badRes.Remediation == "" {
		t.Fatalf("expected fast binary-not-found failure, got res=%+v err=%v", badRes, err)
	}
}

func TestAntigravityClient_ModelsAndProbe(t *testing.T) {
	ctx := context.Background()
	bin := makeTempExecutable(t, "fake-agy")
	stub := &stubDirectRunner{
		name:       runners.RunnerAntigravity,
		version:    "1.6.3",
		binaryPath: bin,
		completeResp: runners.DirectResponse{
			Text:          "OK",
			AnsweredModel: "gemini-4-neon-high",
			DurationMS:    30,
		},
	}

	ag := NewAntigravityClientWithRunner(stub)
	models, err := ag.ListModels(ctx, contracts.ProviderSettings{})
	if err != nil || len(models) != 6 {
		t.Fatalf("expected 6 canonical antigravity models, got len=%d err=%v", len(models), err)
	}
	if models[0].ID != "gemini-4-neon-high" || !models[0].Recommended {
		t.Fatalf("unexpected default antigravity model: %+v", models[0])
	}

	res, err := ag.ProbeConnection(ctx, contracts.ProbeRequest{
		Settings: contracts.ProviderSettings{ClientConfigDir: t.TempDir()},
	})
	if err != nil || !res.OK || res.AnsweredModel != "gemini-4-neon-high" || res.Version != "1.6.3" {
		t.Fatalf("unexpected antigravity probe: res=%+v err=%v", res, err)
	}
}

func TestCodexClient_VersionFallbackProbeAndModels(t *testing.T) {
	ctx := context.Background()
	bin := makeTempExecutable(t, "fake-codex")
	stub := &stubVersionOnlyRunner{
		name:       runners.RunnerCodex,
		version:    "codex-cli 0.24.0",
		binaryPath: bin,
	}

	reg := runners.NewRegistry()
	reg.Register(stub)
	mgr := NewManager(reg)

	cx, ok := mgr.Get("codex")
	if !ok {
		t.Fatalf("codex not registered")
	}

	models, err := cx.ListModels(ctx, contracts.ProviderSettings{})
	if err != nil || len(models) != 3 {
		t.Fatalf("expected 3 codex models, got len=%d err=%v", len(models), err)
	}
	if models[0].ID != "o4-mini" || !models[0].Recommended {
		t.Fatalf("unexpected default codex model: %+v", models[0])
	}
	if cx.Capabilities().SupportsDirectComplete {
		t.Fatalf("expected SupportsDirectComplete=false for version-only codex runner")
	}

	// Probe succeeds via CLI version probe fallback
	res, err := cx.ProbeConnection(ctx, contracts.ProbeRequest{
		Settings: contracts.ProviderSettings{ClientConfigDir: t.TempDir()},
	})
	if err != nil || !res.OK || !strings.Contains(res.ReplyPreview, "CLI verified: codex-cli 0.24.0") {
		t.Fatalf("unexpected codex probe result: res=%+v err=%v", res, err)
	}

	// Direct Complete returns descriptive unsupported error
	if _, err := cx.Complete(ctx, contracts.CompleteRequest{UserPrompt: "hi"}); err == nil {
		t.Fatalf("expected Complete to fail when codex runner lacks DirectModelClient")
	}

	// Probe fails with actionable remediation when version check fails
	stub.versionErr = errors.New("executable file not found")
	failRes, err := cx.ProbeConnection(ctx, contracts.ProbeRequest{
		Settings: contracts.ProviderSettings{ClientConfigDir: t.TempDir()},
	})
	if err != nil || failRes.OK || failRes.Remediation == "" {
		t.Fatalf("expected codex probe failure with remediation, got res=%+v err=%v", failRes, err)
	}
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	mustMkdirAll(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write file %s: %v", path, err)
	}
}

func mustMkdirAll(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
}
