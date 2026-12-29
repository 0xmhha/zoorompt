package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/api"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/tutorial"
)

func TestCLI_Version(t *testing.T) {
	var out, errBuf bytes.Buffer
	code := run([]string{"version"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("version exit code = %d, stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "zoorompt ") {
		t.Fatalf("unexpected version output: %q", out.String())
	}
}

func TestCLI_DoctorCleanDirAndOrphanCleanup(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "zoorompt-data")
	if err := os.MkdirAll(filepath.Join(dir, "runs", "slot-crashed", "work", "private"), 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatalf("chmod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "runs", "slot-crashed", "work", "private", "secret.txt"), []byte("do-not-read"), 0o600); err != nil {
		t.Fatalf("writeFile: %v", err)
	}

	var out, errBuf bytes.Buffer
	code := run([]string{"doctor", "--data-dir", dir, "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("doctor exit code = %d, out=%s stderr=%s", code, out.String(), errBuf.String())
	}
	var rep doctorReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal report: %v (raw=%s)", err, out.String())
	}
	if !rep.OK {
		t.Fatalf("expected report.OK=true, got %+v", rep)
	}
	foundWarn := false
	for _, c := range rep.Checks {
		if c.Name == "orphan_slots" && c.Status == statusWarn {
			foundWarn = true
		}
	}
	if !foundWarn {
		t.Fatalf("expected WARN on orphan_slots before cleanup, got %+v", rep.Checks)
	}

	out.Reset()
	errBuf.Reset()
	code = run([]string{"doctor", "--data-dir", dir, "--clean-slots", "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("doctor --clean-slots exit code = %d, stderr=%s", code, errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "runs", "slot-crashed")); !os.IsNotExist(err) {
		t.Fatalf("expected orphan slot to be removed, stat err=%v", err)
	}
}

func TestCLI_DoctorFailsInsideGitRepo(t *testing.T) {
	fakeRepo := t.TempDir()
	if err := os.Mkdir(filepath.Join(fakeRepo, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	badDataDir := filepath.Join(fakeRepo, "nested-data")

	var out, errBuf bytes.Buffer
	code := run([]string{"doctor", "--data-dir", badDataDir, "--json"}, &out, &errBuf)
	if code == 0 {
		t.Fatalf("expected non-zero exit code when data-dir is inside git repo (N-07), output=%s", out.String())
	}
	var rep doctorReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	if rep.OK {
		t.Fatalf("expected report.OK=false for git-tracked data dir")
	}
}

func TestCLI_ImportStatusAndUnifiedRuntimeEmbeddedWebUI(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "zoorompt-e2e")
	skillFixture := filepath.Join("..", "..", "testdata", "fixtures", "diff", "v1")

	// 1. CLI import command creates project + immutable prompt_version.
	var out, errBuf bytes.Buffer
	code := run([]string{
		"import",
		"--data-dir", dataDir,
		"--project", "demo-chart",
		"--class", "shareable",
		"--path", skillFixture,
		"--label", "v1",
		"--json",
	}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("import failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	var impResp struct {
		ProjectID string `json:"projectId"`
		Report    struct {
			VersionID string `json:"VersionID"`
		} `json:"report"`
	}
	if err := json.Unmarshal(out.Bytes(), &impResp); err != nil {
		t.Fatalf("decode import JSON: %v (raw=%s)", err, out.String())
	}
	if impResp.ProjectID == "" || impResp.Report.VersionID == "" {
		t.Fatalf("expected non-empty projectId and versionId, got %+v", impResp)
	}

	// 2. CLI status command lists the imported project.
	out.Reset()
	errBuf.Reset()
	code = run([]string{"status", "--data-dir", dataDir, "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("status failed (code=%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "demo-chart") {
		t.Fatalf("expected demo-chart in status output: %s", out.String())
	}

	// 3. Boot unified AppRuntime + API Server mounting embedded React SPA (V-21).
	ctx := context.Background()
	rt, err := NewAppRuntime(ctx, RuntimeOptions{
		DataDir:          dataDir,
		Concurrency:      2,
		Keychain:         secrets.NewMemoryKeychain(),
		DisableOSSandbox: true,
		StartProxy:       true,
	})
	if err != nil {
		t.Fatalf("NewAppRuntime: %v", err)
	}
	addr, bootstrapURL, err := rt.Server.Start(ctx)
	if err != nil {
		_ = rt.Close(ctx)
		t.Fatalf("Server.Start: %v", err)
	}
	defer func() {
		if err := rt.Close(ctx); err != nil {
			t.Errorf("runtime close: %v", err)
		}
		// Verify session.json was cleaned up on close.
		if _, err := os.Stat(filepath.Join(dataDir, "session.json")); !os.IsNotExist(err) {
			t.Errorf("expected session.json removed on close, stat err=%v", err)
		}
	}()

	// Verify session.json is mode 0600 (N-03, RT-01).
	sessInfo, err := os.Stat(filepath.Join(dataDir, "session.json"))
	if err != nil {
		t.Fatalf("stat session.json: %v", err)
	}
	if perm := sessInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected session.json mode 0600, got %#o", perm)
	}

	// Extract #code from bootstrapURL.
	idx := strings.Index(bootstrapURL, "#code=")
	if idx < 0 {
		t.Fatalf("expected #code= in bootstrapURL %q", bootstrapURL)
	}
	oneTimeCode := bootstrapURL[idx+len("#code="):]

	client := &http.Client{}

	// 3a. GET / serves embedded Vite React SPA with strict CSP and zero CORS.
	req, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/", nil)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("GET /: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / status = %d", resp.StatusCode)
	}
	if !strings.Contains(strings.ToLower(string(body)), "<!doctype html>") || !strings.Contains(string(body), "zoorompt") {
		t.Fatalf("expected embedded React HTML, got: %s", string(body))
	}
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("missing strict CSP on /: %q", csp)
	}
	if resp.Header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("CORS header must never be sent")
	}

	// 3b. Exchange single-use #code for HttpOnly cookie, then query /api/health & /api/projects.
	exBody := strings.NewReader(`{"code":"` + oneTimeCode + `"}`)
	exReq, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/api/auth/exchange", exBody)
	exReq.Header.Set("Content-Type", "application/json")
	exReq.Header.Set("Origin", "http://"+addr)
	exReq.Header.Set("Sec-Fetch-Site", "same-origin")
	exResp, err := client.Do(exReq)
	if err != nil {
		t.Fatalf("POST /api/auth/exchange: %v", err)
	}
	_ = exResp.Body.Close()
	if exResp.StatusCode != http.StatusOK {
		t.Fatalf("exchange status = %d", exResp.StatusCode)
	}
	cookies := exResp.Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected HttpOnly session cookie")
	}

	hReq, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/api/health", nil)
	hReq.AddCookie(cookies[0])
	hResp, err := client.Do(hReq)
	if err != nil {
		t.Fatalf("GET /api/health: %v", err)
	}
	hBody, _ := io.ReadAll(hResp.Body)
	_ = hResp.Body.Close()
	if hResp.StatusCode != http.StatusOK || !strings.Contains(string(hBody), `"ok":true`) {
		t.Fatalf("unexpected /api/health response (%d): %s", hResp.StatusCode, string(hBody))
	}

	pReq, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/api/projects", nil)
	pReq.AddCookie(cookies[0])
	pResp, err := client.Do(pReq)
	if err != nil {
		t.Fatalf("GET /api/projects: %v", err)
	}
	pBody, _ := io.ReadAll(pResp.Body)
	_ = pResp.Body.Close()
	if pResp.StatusCode != http.StatusOK || !strings.Contains(string(pBody), "demo-chart") {
		t.Fatalf("unexpected /api/projects response (%d): %s", pResp.StatusCode, string(pBody))
	}
}

func useMemoryKeychainForTest(t *testing.T, kc osx.Keychain) {
	t.Helper()
	orig := defaultKeychainFactory
	defaultKeychainFactory = func() (osx.Keychain, error) {
		return kc, nil
	}
	t.Cleanup(func() {
		defaultKeychainFactory = orig
	})
}

func TestRuntime_LiveWiringCatalogGitClonerRemoteBackupAndKeychainWarning(t *testing.T) {
	ctx := context.Background()
	dataDir := filepath.Join(t.TempDir(), "zoorompt-wiring")

	// Pre-seed persisted backup_config.json with useDrive=true so RemoteBackupActive is picked up dynamically at startup (D-10b).
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir dataDir: %v", err)
	}
	bCfgRaw, _ := json.Marshal(api.BackupConfigDTO{
		TargetPath:      filepath.Join(dataDir, "backups"),
		UseDrive:        true,
		IntervalMinutes: 0,
		RemoteActive:    true,
	})
	if err := osx.WriteFileAtomic0600(filepath.Join(dataDir, "backup_config.json"), bCfgRaw); err != nil {
		t.Fatalf("write backup_config.json: %v", err)
	}

	// Simulate macOS Keychain failure to verify explicit stderr fallback warning and KeychainFallback flag (N-08).
	origFactory := defaultKeychainFactory
	origGOOS := currentGOOS
	defaultKeychainFactory = func() (osx.Keychain, error) {
		return nil, errors.New("simulated keychain lock error")
	}
	currentGOOS = "darwin"
	t.Cleanup(func() {
		defaultKeychainFactory = origFactory
		currentGOOS = origGOOS
	})

	var warnBuf bytes.Buffer
	rt, err := NewAppRuntime(ctx, RuntimeOptions{
		DataDir:          dataDir,
		Concurrency:      2,
		DisableOSSandbox: true,
		StartProxy:       false,
		WarnWriter:       &warnBuf,
	})
	if err != nil {
		t.Fatalf("NewAppRuntime: %v", err)
	}
	defer func() {
		if err := rt.Close(ctx); err != nil {
			t.Errorf("rt.Close: %v", err)
		}
	}()

	// 1. Keychain fallback recorded & explicit warning emitted.
	if !rt.KeychainFallback {
		t.Fatalf("expected KeychainFallback=true when default keychain fails")
	}
	if !strings.Contains(warnBuf.String(), "WARNING: macOS Keychain unavailable, falling back to ephemeral in-memory keystore") {
		t.Fatalf("expected explicit macOS keychain fallback warning, got %q", warnBuf.String())
	}

	// 2. Tutorial GitCloner wired with concrete *tutorial.ExecGitCloner (F-45).
	if rt.Tutorial == nil || rt.Tutorial.GitCloner == nil {
		t.Fatalf("expected non-nil Tutorial.GitCloner")
	}
	if _, ok := rt.Tutorial.GitCloner.(*tutorial.ExecGitCloner); !ok {
		t.Fatalf("expected Tutorial.GitCloner to be *tutorial.ExecGitCloner, got %T", rt.Tutorial.GitCloner)
	}

	// 3. Plugin Catalog resolved & seeded with mode 0600, matching examples/plugins/catalog.json (9 plugins, F-41).
	if strings.TrimSpace(rt.CatalogPath) == "" {
		t.Fatalf("expected non-empty CatalogPath")
	}
	catInfo, err := os.Stat(rt.CatalogPath)
	if err != nil {
		t.Fatalf("stat CatalogPath %q: %v", rt.CatalogPath, err)
	}
	if filepath.Dir(rt.CatalogPath) == dataDir && catInfo.Mode().Perm() != 0o600 {
		t.Fatalf("expected seeded <DataDir>/catalog.json mode 0600, got %#o", catInfo.Mode().Perm())
	}
	entries, err := rt.Plugins.ListCatalog(rt.CatalogPath)
	if err != nil {
		t.Fatalf("ListCatalog(%s): %v", rt.CatalogPath, err)
	}
	if len(entries) != 13 {
		t.Fatalf("expected 13 reference plugins in catalog (9 core + 3 themes + 1 gdrive storage), got %d", len(entries))
	}
	repoCatalog, err := rt.Plugins.ListCatalog(filepath.Join("..", "..", "examples", "plugins", "catalog.json"))
	if err != nil {
		t.Fatalf("ListCatalog(examples/plugins/catalog.json): %v", err)
	}
	if len(repoCatalog) != len(entries) {
		t.Fatalf("bundled catalog count %d != examples/plugins/catalog.json count %d", len(entries), len(repoCatalog))
	}
	for i := range repoCatalog {
		if entries[i].ID != repoCatalog[i].ID || entries[i].CommitSHA != repoCatalog[i].CommitSHA {
			t.Fatalf("catalog drift at index %d: bundled=%s@%s repo=%s@%s",
				i, entries[i].ID, entries[i].CommitSHA, repoCatalog[i].ID, repoCatalog[i].CommitSHA)
		}
	}

	// 4. Explicit CatalogPath option overrides DataDir/repo resolution.
	explicitCat := filepath.Join(t.TempDir(), "custom-catalog.json")
	if err := os.WriteFile(explicitCat, defaultBundledCatalogJSON, 0o600); err != nil {
		t.Fatalf("write explicit catalog: %v", err)
	}
	resolved, err := resolveCatalogPath(explicitCat, dataDir)
	if err != nil || resolved != explicitCat {
		t.Fatalf("expected explicit catalog %q, got %q (err=%v)", explicitCat, resolved, err)
	}

	// 5. Dynamic RemoteBackupActive wired from persisted backup_config.json (D-10b).
	if !rt.RemoteBackupActive {
		t.Fatalf("expected RemoteBackupActive=true from backup_config.json")
	}

	// 6. Verify WS sinks were automatically wired by api.NewServer (egress.Gate.AlertSink -> WS security.alert).
	if rt.Gate.AlertSink == nil {
		t.Fatalf("expected egress.Gate.AlertSink to be wired by api.NewServer")
	}
	beforeSeq := rt.Server.Hub().LatestSeq()
	rt.Gate.AlertSink("TEST_EGRESS_BLOCK", "blocked test alert", 42)
	if rt.Server.Hub().LatestSeq() <= beforeSeq {
		t.Fatalf("expected Gate.AlertSink to publish security.alert frame on WSHub")
	}
}

func TestRuntime_BackgroundBackupSchedulerStartTriggerAndCleanShutdown(t *testing.T) {
	ctx := context.Background()
	dataDir := filepath.Join(t.TempDir(), "zoorompt-sched")
	backupTarget := filepath.Join(dataDir, "scheduled-backups")

	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatalf("mkdir dataDir: %v", err)
	}
	bCfgRaw, _ := json.Marshal(api.BackupConfigDTO{
		TargetPath:      backupTarget,
		UseDrive:        false,
		IntervalMinutes: 15,
		RemoteActive:    false,
	})
	if err := osx.WriteFileAtomic0600(filepath.Join(dataDir, "backup_config.json"), bCfgRaw); err != nil {
		t.Fatalf("write backup_config.json: %v", err)
	}

	// Boot runtime with short test BackupInterval so scheduler ticks quickly without sleeping minutes.
	rt, err := NewAppRuntime(ctx, RuntimeOptions{
		DataDir:          dataDir,
		Concurrency:      1,
		Keychain:         secrets.NewMemoryKeychain(),
		DisableOSSandbox: true,
		StartProxy:       false,
		BackupInterval:   40 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewAppRuntime: %v", err)
	}
	if !rt.BackupSchedulerRunning() {
		_ = rt.Close(ctx)
		t.Fatalf("expected BackupSchedulerRunning()=true after startup")
	}

	// Wait up to 3s for at least one scheduled backup archive and WS backup.progress event.
	deadline := time.Now().Add(3 * time.Second)
	var archiveFound bool
	for time.Now().Before(deadline) {
		entries, _ := os.ReadDir(backupTarget)
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".tar.zst.age") {
				archiveFound = true
				break
			}
		}
		if archiveFound && rt.Server.Hub().LatestSeq() > 0 {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}
	if !archiveFound {
		_ = rt.Close(ctx)
		t.Fatalf("expected background backup.Scheduler to create a .tar.zst.age archive in %s", backupTarget)
	}
	if rt.Server.Hub().LatestSeq() == 0 {
		_ = rt.Close(ctx)
		t.Fatalf("expected background backup.Scheduler to publish backup.progress onto Server.Hub()")
	}

	// Clean teardown stops scheduler goroutine cleanly without races.
	if err := rt.Close(ctx); err != nil {
		t.Fatalf("rt.Close: %v", err)
	}
	if rt.BackupSchedulerRunning() {
		t.Fatalf("expected BackupSchedulerRunning()=false after Close()")
	}

	// Verify StartProxy=true with persisted intervalMinutes>0 auto-starts the scheduler without BackupInterval override.
	rt2, err := NewAppRuntime(ctx, RuntimeOptions{
		DataDir:          dataDir,
		Concurrency:      1,
		Keychain:         secrets.NewMemoryKeychain(),
		DisableOSSandbox: true,
		StartProxy:       true,
	})
	if err != nil {
		t.Fatalf("NewAppRuntime(StartProxy=true): %v", err)
	}
	if !rt2.BackupSchedulerRunning() {
		_ = rt2.Close(ctx)
		t.Fatalf("expected StartProxy=true with persisted intervalMinutes>0 to auto-start BackupScheduler")
	}
	if err := rt2.Close(ctx); err != nil {
		t.Fatalf("rt2.Close: %v", err)
	}
	if rt2.BackupSchedulerRunning() {
		t.Fatalf("expected rt2 BackupSchedulerRunning()=false after Close()")
	}
}

type stubDirectRunner struct {
	name          string
	lastReqModel  string
	completeCalls int
}

func (s *stubDirectRunner) Name() string                      { return s.name }
func (s *stubDirectRunner) Capabilities() runners.Capabilities { return runners.Capabilities{} }
func (s *stubDirectRunner) Version(context.Context) (string, error) {
	return "stub-1.0", nil
}
func (s *stubDirectRunner) Prepare(context.Context, runners.RunSpec) (runners.Prepared, error) {
	return runners.Prepared{}, errors.New("unused")
}
func (s *stubDirectRunner) Run(context.Context, runners.Prepared, runners.EventSink) (runners.RunResult, error) {
	return runners.RunResult{}, errors.New("unused")
}
func (s *stubDirectRunner) Cleanup(context.Context, runners.Prepared) error { return nil }
func (s *stubDirectRunner) Complete(_ context.Context, req runners.DirectRequest) (runners.DirectResponse, error) {
	s.completeCalls++
	s.lastReqModel = req.Model
	return runners.DirectResponse{
		Text:          `{"ok":true}`,
		AnsweredModel: req.Model,
	}, nil
}

func TestDirectModelRouter_DynamicOllamaDiscoveryAndFallbacks(t *testing.T) {
	ctx := context.Background()
	reg := runners.NewRegistry()
	ollamaStub := &stubDirectRunner{name: runners.RunnerOllama}
	claudeStub := &stubDirectRunner{name: runners.RunnerClaudeAPI}
	openaiStub := &stubDirectRunner{name: runners.RunnerOpenAI}
	reg.Register(ollamaStub)
	reg.Register(claudeStub)
	reg.Register(openaiStub)

	var listCalls atomic.Int32
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	router := newDirectModelRouter(reg)
	router.clock = func() time.Time { return now }
	router.listLocalFn = func(context.Context) ([]string, error) {
		listCalls.Add(1)
		return []string{"gemma3:latest", "phi4:14b", "my-custom-modelfile:v1"}, nil
	}

	cases := []struct {
		name       string
		provider   string
		model      string
		wantRunner string
		wantModel  string
	}{
		{"explicit ollama prefix strips prefix", "", "ollama:custom", runners.RunnerOllama, "custom"},
		{"explicit ollama prefix preserves case", "", "ollama:MyCustom:v2", runners.RunnerOllama, "MyCustom:v2"},
		{"claude model routes to claudeapi", "", "claude-sonnet-4-6", runners.RunnerClaudeAPI, "claude-sonnet-4-6"},
		{"gpt-4o routes to openai", "", "gpt-4o", runners.RunnerOpenAI, "gpt-4o"},
		{"o3-mini routes to openai", "", "o3-mini", runners.RunnerOpenAI, "o3-mini"},
		{"o1-preview routes to openai", "", "o1-preview", runners.RunnerOpenAI, "o1-preview"},
		{"chatgpt routes to openai", "", "chatgpt-4o-latest", runners.RunnerOpenAI, "chatgpt-4o-latest"},
		{"installed gemma3:latest via ListLocalModels", "", "gemma3:latest", runners.RunnerOllama, "gemma3:latest"},
		{"installed tagless gemma3 via ListLocalModels", "", "gemma3", runners.RunnerOllama, "gemma3"},
		{"installed tagless phi4 via ListLocalModels", "", "phi4", runners.RunnerOllama, "phi4"},
		{"installed custom Modelfile exact match", "", "my-custom-modelfile:v1", runners.RunnerOllama, "my-custom-modelfile:v1"},
		{"installed custom Modelfile tagless match", "", "my-custom-modelfile", runners.RunnerOllama, "my-custom-modelfile"},
		{"unknown model falls back to claudeapi", "", "totally-unknown-model", runners.RunnerClaudeAPI, "totally-unknown-model"},
		{"explicit provider openai overrides local prefix", "openai", "llama3", runners.RunnerOpenAI, "llama3"},
		{"explicit provider ollama strips prefix", "ollama", "ollama:local-x", runners.RunnerOllama, "local-x"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotRunner, gotModel := router.resolveRunner(ctx, tc.provider, tc.model)
			if gotRunner != tc.wantRunner || gotModel != tc.wantModel {
				t.Fatalf("resolveRunner(%q, %q) = (%q, %q), want (%q, %q)",
					tc.provider, tc.model, gotRunner, gotModel, tc.wantRunner, tc.wantModel)
			}
		})
	}

	// Verify 30s TTL cache prevented redundant ListLocalModels calls.
	if got := listCalls.Load(); got != 1 {
		t.Fatalf("expected ListLocalModels to be cached (1 call within 30s), got %d calls", got)
	}

	// Advance clock past 30s TTL and simulate offline Ollama returning an error.
	now = now.Add(31 * time.Second)
	router.listLocalFn = func(context.Context) ([]string, error) {
		listCalls.Add(1)
		return nil, errors.New("connection refused")
	}
	for _, offlineLocal := range []string{"gemma3:latest", "phi4", "codellama:7b", "llama3.2", "qwen2.5", "mistral", "deepseek-r1", "nomic-embed-text", "mixtral:8x7b"} {
		gotRunner, _ := router.resolveRunner(ctx, "", offlineLocal)
		if gotRunner != runners.RunnerOllama {
			t.Fatalf("offline fallback for %q routed to %q, want %q", offlineLocal, gotRunner, runners.RunnerOllama)
		}
	}
	if got := listCalls.Load(); got != 2 {
		t.Fatalf("expected offline failure to be cached for TTL (total 2 calls), got %d", got)
	}

	// Verify complete() passes stripped model name to the selected runner.
	if _, err := router.complete(ctx, "", runners.DirectRequest{Model: "ollama:custom"}); err != nil {
		t.Fatalf("complete(ollama:custom): %v", err)
	}
	if ollamaStub.lastReqModel != "custom" {
		t.Fatalf("expected stripped model name %q passed to OllamaRunner, got %q", "custom", ollamaStub.lastReqModel)
	}
}

func TestCLI_BackupRunVerifyRestoreAndImportKeyNoArgvSecret(t *testing.T) {
	kc := secrets.NewMemoryKeychain()
	useMemoryKeychainForTest(t, kc)

	dataDir := filepath.Join(t.TempDir(), "zoorompt-bak-src")
	backupDir := filepath.Join(t.TempDir(), "zoorompt-bak-out")
	skillFixture := filepath.Join("..", "..", "testdata", "fixtures", "diff", "v1")
	agePrefix := "AGE-SECRET-" + "KEY-1"

	// Seed a real project + version so SQLite & CAS blobs are non-empty.
	var out, errBuf bytes.Buffer
	if code := run([]string{
		"import", "--data-dir", dataDir, "--project", "bak-demo", "--class", "shareable", "--path", skillFixture, "--json",
	}, &out, &errBuf); code != 0 {
		t.Fatalf("seed import failed (code=%d): %s", code, errBuf.String())
	}

	// 1. First `backup run` creates a new X25519 key and prints RecoveryCode ONCE.
	out.Reset()
	errBuf.Reset()
	code := run([]string{"backup", "run", "--data-dir", dataDir, "--target", backupDir, "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("first backup run failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	var firstResp struct {
		OK               bool   `json:"ok"`
		RecoveryCodeOnce string `json:"recoveryCodeOnce"`
		Summary          struct {
			ArchivePath   string `json:"archivePath"`
			CreatedNewKey bool   `json:"createdNewKey"`
			Verified      bool   `json:"verified"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(out.Bytes(), &firstResp); err != nil {
		t.Fatalf("decode first backup JSON: %v (raw=%s)", err, out.String())
	}
	if !firstResp.OK || !firstResp.Summary.CreatedNewKey {
		t.Fatalf("expected first backup ok=true createdNewKey=true, got %+v", firstResp)
	}
	if !strings.HasPrefix(firstResp.RecoveryCodeOnce, agePrefix) {
		t.Fatalf("expected one-time recovery code with age prefix on first run, got len=%d", len(firstResp.RecoveryCodeOnce))
	}
	if firstResp.Summary.ArchivePath == "" {
		t.Fatalf("expected non-empty archivePath")
	}
	if firstResp.Summary.Verified {
		t.Fatalf("backup must remain unverified until VerifyRestore runs")
	}
	recoveryCode := firstResp.RecoveryCodeOnce
	archivePath := firstResp.Summary.ArchivePath

	// 2. Second `backup run` MUST NOT print RecoveryCode again (CreatedNewKey == false).
	out.Reset()
	errBuf.Reset()
	code = run([]string{"backup", "run", "--data-dir", dataDir, "--target", backupDir, "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("second backup run failed (code=%d): stderr=%s", code, errBuf.String())
	}
	if strings.Contains(out.String(), agePrefix) || strings.Contains(errBuf.String(), agePrefix) {
		t.Fatalf("second backup run MUST NOT output any recovery code (02-design.md §14, N-08)")
	}
	var secondResp struct {
		OK               bool   `json:"ok"`
		RecoveryCodeOnce string `json:"recoveryCodeOnce"`
		Summary          struct {
			CreatedNewKey bool `json:"createdNewKey"`
		} `json:"summary"`
	}
	if err := json.Unmarshal(out.Bytes(), &secondResp); err != nil {
		t.Fatalf("decode second backup JSON: %v", err)
	}
	if secondResp.Summary.CreatedNewKey || secondResp.RecoveryCodeOnce != "" {
		t.Fatalf("expected createdNewKey=false and empty recoveryCodeOnce on second run, got %+v", secondResp)
	}

	// 3. `backup verify` decrypts & verifies archive in clean temp dir.
	out.Reset()
	errBuf.Reset()
	code = run([]string{"backup", "verify", "--data-dir", dataDir, "--archive", archivePath, "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("backup verify failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	var verifyResp struct {
		Verified         bool `json:"verified"`
		IntegrityCheckOK bool `json:"integrityCheckOk"`
		BlobsVerified    int  `json:"blobsVerified"`
	}
	if err := json.Unmarshal(out.Bytes(), &verifyResp); err != nil {
		t.Fatalf("decode verify JSON: %v", err)
	}
	if !verifyResp.Verified || !verifyResp.IntegrityCheckOK || verifyResp.BlobsVerified == 0 {
		t.Fatalf("unexpected verify report: %+v", verifyResp)
	}

	// 4. `backup restore` restores into a clean target dir outside git, and verifies restored DB via `status`.
	restoreDir := filepath.Join(t.TempDir(), "zoorompt-restored")
	out.Reset()
	errBuf.Reset()
	code = run([]string{"backup", "restore", "--data-dir", dataDir, "--archive", archivePath, "--target-dir", restoreDir, "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("backup restore failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	var restoreResp struct {
		Restored         bool `json:"restored"`
		IntegrityCheckOK bool `json:"integrityCheckOk"`
		BlobsRestored    int  `json:"blobsRestored"`
	}
	if err := json.Unmarshal(out.Bytes(), &restoreResp); err != nil {
		t.Fatalf("decode restore JSON: %v", err)
	}
	if !restoreResp.Restored || !restoreResp.IntegrityCheckOK || restoreResp.BlobsRestored == 0 {
		t.Fatalf("unexpected restore response: %+v", restoreResp)
	}

	out.Reset()
	errBuf.Reset()
	if code := run([]string{"status", "--data-dir", restoreDir, "--json"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "bak-demo") {
		t.Fatalf("expected restored data dir to contain project bak-demo (code=%d): out=%s stderr=%s", code, out.String(), errBuf.String())
	}

	// 4b. `backup restore` refuses a target inside a git repo (N-07).
	fakeGit := t.TempDir()
	if err := os.Mkdir(filepath.Join(fakeGit, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"backup", "restore", "--data-dir", dataDir, "--archive", archivePath, "--target-dir", filepath.Join(fakeGit, "bad-restore")}, &out, &errBuf); code == 0 {
		t.Fatalf("expected backup restore to fail inside git repo (N-07)")
	}

	// 5. `backup import-key` onto a fresh machine keychain strictly via stdin (NEVER argv per N-08!).
	freshKC := secrets.NewMemoryKeychain()
	useMemoryKeychainForTest(t, freshKC)

	// 5a. Positional argument MUST be refused (zero argv secret, N-08).
	out.Reset()
	errBuf.Reset()
	if code := runWithIO([]string{"backup", "import-key", recoveryCode}, strings.NewReader(""), &out, &errBuf); code != 2 {
		t.Fatalf("expected exit code 2 when passing recovery code via positional argv, got %d (stderr=%s)", code, errBuf.String())
	}

	// 5b. Stdin import succeeds and NEVER echoes the secret recovery code.
	out.Reset()
	errBuf.Reset()
	code = runWithIO([]string{"backup", "import-key", "--data-dir", restoreDir, "--json"}, strings.NewReader(recoveryCode+"\n"), &out, &errBuf)
	if code != 0 {
		t.Fatalf("backup import-key via stdin failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	if strings.Contains(out.String(), agePrefix) || strings.Contains(errBuf.String(), agePrefix) {
		t.Fatalf("backup import-key must NEVER echo the secret recovery code (N-08)")
	}
	if !strings.Contains(out.String(), `"age1`) {
		t.Fatalf("expected age1 recipientPublicKey in import-key output, got %s", out.String())
	}

	// 5c. Verify archive using the newly imported key in freshKC.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"backup", "verify", "--data-dir", restoreDir, "--archive", archivePath, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("backup verify after import-key failed (code=%d): stderr=%s", code, errBuf.String())
	}
}

func TestCLI_PluginListScanInstallDisableRevoke(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "zoorompt-plugins-cli")
	linterDir := filepath.Join("..", "..", "examples", "plugins", "linter-python")

	// 1. `plugin list --catalog --json` shows 0 installed and 9 commit-pinned catalog entries.
	var out, errBuf bytes.Buffer
	code := run([]string{"plugin", "list", "--data-dir", dataDir, "--catalog", "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("plugin list failed (code=%d): stderr=%s", code, errBuf.String())
	}
	var listResp struct {
		Installed []any `json:"installed"`
		Catalog   []any `json:"catalog"`
	}
	if err := json.Unmarshal(out.Bytes(), &listResp); err != nil {
		t.Fatalf("decode plugin list JSON: %v", err)
	}
	if len(listResp.Installed) != 0 || len(listResp.Catalog) != 13 {
		t.Fatalf("expected 0 installed & 13 catalog entries (9 core + 3 themes + 1 gdrive storage), got installed=%d catalog=%d", len(listResp.Installed), len(listResp.Catalog))
	}

	// 2. `plugin scan --dir` prints valid pass Risk Report.
	out.Reset()
	errBuf.Reset()
	code = run([]string{"plugin", "scan", "--data-dir", dataDir, "--dir", linterDir, "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("plugin scan failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	var scanResp struct {
		Report struct {
			Verdict    string `json:"verdict"`
			TreeSHA256 string `json:"treeSha256"`
		} `json:"report"`
	}
	if err := json.Unmarshal(out.Bytes(), &scanResp); err != nil {
		t.Fatalf("decode plugin scan JSON: %v", err)
	}
	if (scanResp.Report.Verdict != "pass" && scanResp.Report.Verdict != "warn") || len(scanResp.Report.TreeSHA256) != 64 {
		t.Fatalf("unexpected scan report: %+v", scanResp.Report)
	}

	// 3. `plugin install` WITHOUT `--approve` prints Risk Report and exits 2 without installing.
	out.Reset()
	errBuf.Reset()
	code = run([]string{"plugin", "install", "--data-dir", dataDir, "--dir", linterDir}, &out, &errBuf)
	if code != 2 {
		t.Fatalf("expected exit code 2 without --approve, got %d (out=%s stderr=%s)", code, out.String(), errBuf.String())
	}
	if !strings.Contains(out.String(), "Plugin Risk Report") {
		t.Fatalf("expected Risk Report printed before refusing unapproved install, got %q", out.String())
	}

	// 4. `plugin install --approve` installs plugin cleanly.
	out.Reset()
	errBuf.Reset()
	code = run([]string{"plugin", "install", "--data-dir", dataDir, "--dir", linterDir, "--approve", "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("plugin install --approve failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	var instResp struct {
		OK     bool `json:"ok"`
		Plugin struct {
			Install struct {
				InstallID string `json:"InstallID"`
			} `json:"Install"`
		} `json:"plugin"`
	}
	if err := json.Unmarshal(out.Bytes(), &instResp); err != nil {
		t.Fatalf("decode install JSON: %v (raw=%s)", err, out.String())
	}
	installID := instResp.Plugin.Install.InstallID
	if !instResp.OK || installID == "" {
		t.Fatalf("expected installed plugin installID, got %+v", instResp)
	}

	// 5. `plugin disable` and `plugin revoke` transition state cleanly.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"plugin", "disable", "--data-dir", dataDir, "--install-id", installID, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("plugin disable failed (code=%d): stderr=%s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"plugin", "revoke", "--data-dir", dataDir, "--install-id", installID, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("plugin revoke failed (code=%d): stderr=%s", code, errBuf.String())
	}
}

func TestCLI_TutorialListAndLocalImport(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "zoorompt-tut-cli")
	wsDir := filepath.Join(t.TempDir(), "sample-workshop")

	// Build a minimal valid local workshop fixture in t.TempDir().
	stepDir := filepath.Join(wsDir, "steps", "step-01")
	for _, sub := range []string{"starter", "answer", "cases"} {
		if err := os.MkdirAll(filepath.Join(stepDir, sub), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	configYML := `id: cli-workshop-01
name: CLI Prompt Clarity Workshop
description: Minimal local workshop fixture for CLI import tests
level: beginner
tags:
  - common
  - vendor/anthropic
steps:
  - id: step-01
    title: Tighten Ambiguous Prompt
    path: steps/step-01
    target_model: claude-sonnet-4-6
    cost_cap_usd: 0.25
    hints:
      - Specify exact output format
`
	if err := os.WriteFile(filepath.Join(wsDir, "config.yml"), []byte(configYML), 0o644); err != nil {
		t.Fatalf("write config.yml: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stepDir, "README.md"), []byte("# Step 1\nClarify output format.\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stepDir, "starter", "SKILL.md"), []byte("# Starter\nWrite something helpful.\n"), 0o644); err != nil {
		t.Fatalf("write starter: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stepDir, "answer", "SKILL.md"), []byte("# Answer\nReturn valid JSON with a summary field.\n"), 0o644); err != nil {
		t.Fatalf("write answer: %v", err)
	}
	casesJSON := `{"suite":"step-01","cases":[{"id":"c1","message":"Summarize input","graders":[{"id":"g1","kind":"regex","pattern":"summary"}]}]}`
	if err := os.WriteFile(filepath.Join(stepDir, "cases", "cases.json"), []byte(casesJSON), 0o644); err != nil {
		t.Fatalf("write cases.json: %v", err)
	}

	// 1. `tutorial list` starts empty.
	var out, errBuf bytes.Buffer
	if code := run([]string{"tutorial", "list", "--data-dir", dataDir, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("tutorial list failed (code=%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"workshops": []`) && !strings.Contains(out.String(), `"workshops": null`) {
		t.Fatalf("expected empty workshop list initially, got %s", out.String())
	}

	// 2. `tutorial import --dir` imports cleanly.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"tutorial", "import", "--data-dir", dataDir, "--dir", wsDir, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("tutorial import failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	if !strings.Contains(out.String(), "cli-workshop-01") {
		t.Fatalf("expected cli-workshop-01 in import output, got %s", out.String())
	}

	// 3. `tutorial list` now displays the imported workshop.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"tutorial", "list", "--data-dir", dataDir, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("tutorial list after import failed (code=%d): %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "cli-workshop-01") {
		t.Fatalf("expected cli-workshop-01 in tutorial list, got %s", out.String())
	}

	// 4. Unpinned `--git` URL is strictly rejected (D-15).
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"tutorial", "import", "--data-dir", dataDir, "--git", "https://github.com/example/workshop.git"}, &out, &errBuf); code == 0 {
		t.Fatalf("expected unpinned git URL to be rejected (D-15)")
	}
}

func TestCLI_CaseExperimentCreateAndPublishPackageLiveCheck(t *testing.T) {
	kc := secrets.NewMemoryKeychain()
	// Seed a non-live dummy test credential in ephemeral memory keychain so controlled-mode D-09 validation passes offline.
	if err := secrets.NewStore(kc, "").Set(context.Background(), secrets.AnthropicAPIKey, secrets.NewValue([]byte("unit-test-dummy-anthropic-cred"))); err != nil {
		t.Fatalf("seed memory keychain: %v", err)
	}
	useMemoryKeychainForTest(t, kc)

	dataDir := filepath.Join(t.TempDir(), "zoorompt-flow-cli")
	v1Dir := filepath.Join("..", "..", "testdata", "fixtures", "diff", "v1")
	v2Dir := filepath.Join("..", "..", "testdata", "fixtures", "diff", "v2")

	// 1. Import v1 and v2 into a shareable project.
	importVersion := func(path, label string) (string, string) {
		t.Helper()
		var out, errBuf bytes.Buffer
		code := run([]string{
			"import", "--data-dir", dataDir, "--project", "cli-flow", "--class", "shareable", "--path", path, "--label", label, "--json",
		}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("import %s failed (code=%d): stderr=%s", label, code, errBuf.String())
		}
		var resp struct {
			ProjectID string `json:"projectId"`
			Report    struct {
				VersionID string `json:"VersionID"`
			} `json:"report"`
		}
		if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
			t.Fatalf("decode import %s: %v", label, err)
		}
		return resp.ProjectID, resp.Report.VersionID
	}

	projID, verA := importVersion(v1Dir, "v1")
	_, verB := importVersion(v2Dir, "v2")

	// 2. `case create --message` creates a content-addressed case.
	var out, errBuf bytes.Buffer
	code := run([]string{
		"case", "create",
		"--data-dir", dataDir,
		"--project", projID,
		"--name", "smoke-suite",
		"--message", "Generate a clean chart explanation.",
		"--json",
	}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("case create --message failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	var caseResp struct {
		OK   bool       `json:"ok"`
		Case store.Case `json:"case"`
	}
	if err := json.Unmarshal(out.Bytes(), &caseResp); err != nil {
		t.Fatalf("decode case create JSON: %v", err)
	}
	if !caseResp.OK || len(caseResp.Case.ID) != 64 {
		t.Fatalf("expected 64-hex case ID, got %+v", caseResp)
	}

	// 2b. `case create --eval-dir` imports evals.json cleanly (F-04).
	evalDir := filepath.Join(t.TempDir(), "eval-suite")
	if err := os.MkdirAll(evalDir, 0o755); err != nil {
		t.Fatalf("mkdir evalDir: %v", err)
	}
	evalsJSON := `{"evals":[{"id":"e1","prompt":"Explain the table clearly.","assertions":["Contains clear summary"]}]}`
	if err := os.WriteFile(filepath.Join(evalDir, "evals.json"), []byte(evalsJSON), 0o644); err != nil {
		t.Fatalf("write evals.json: %v", err)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"case", "create", "--data-dir", dataDir, "--project", "cli-flow", "--eval-dir", evalDir, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("case create --eval-dir failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}

	// 3. `experiment create` creates a draft A/B experiment linked to project cases.
	out.Reset()
	errBuf.Reset()
	code = run([]string{
		"experiment", "create",
		"--data-dir", dataDir,
		"--project", "cli-flow",
		"--a", verA,
		"--b", verB,
		"--criteria", "Arm B passes at least 9/10 runs",
		"--runner", runners.RunnerClaudeAPI,
		"--model", "claude-sonnet-4-6",
		"--runs-per-case", "2",
		"--cost-cap", "2.50",
		"--json",
	}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("experiment create failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	var expResp struct {
		OK           bool   `json:"ok"`
		ExperimentID string `json:"experimentId"`
		CaseCount    int    `json:"caseCount"`
	}
	if err := json.Unmarshal(out.Bytes(), &expResp); err != nil {
		t.Fatalf("decode experiment create JSON: %v", err)
	}
	if !expResp.OK || expResp.ExperimentID == "" || expResp.CaseCount < 2 {
		t.Fatalf("unexpected experiment create response: %+v", expResp)
	}

	// Verify `status --experiment` reads the newly created experiment.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"status", "--data-dir", dataDir, "--experiment", expResp.ExperimentID, "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("status --experiment failed (code=%d): stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), expResp.ExperimentID) {
		t.Fatalf("expected experiment ID in status output, got %s", out.String())
	}

	// 4. `publish package` builds & validates a claude-plugin bundle and records a local release.
	pkgOut := filepath.Join(t.TempDir(), "packaged-claude-plugin")
	out.Reset()
	errBuf.Reset()
	code = run([]string{
		"publish", "package",
		"--data-dir", dataDir,
		"--project", "cli-flow",
		"--version", verB,
		"--target", "claude-plugin",
		"--out-dir", pkgOut,
		"--json",
	}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("publish package failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	var pkgResp struct {
		OK     bool `json:"ok"`
		Report struct {
			Validation struct {
				Valid bool `json:"valid"`
			} `json:"validation"`
			Files []any `json:"files"`
		} `json:"report"`
	}
	if err := json.Unmarshal(out.Bytes(), &pkgResp); err != nil {
		t.Fatalf("decode publish package JSON: %v (raw=%s)", err, out.String())
	}
	if !pkgResp.OK || !pkgResp.Report.Validation.Valid || len(pkgResp.Report.Files) == 0 {
		t.Fatalf("unexpected publish package response: %+v", pkgResp)
	}

	// 5. `publish live-check` inspects the packaged dir read-only (F-44).
	out.Reset()
	errBuf.Reset()
	code = run([]string{"publish", "live-check", "--client", "claude", "--target-dir", pkgOut, "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("publish live-check failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	if !strings.Contains(out.String(), `"installed": true`) || !strings.Contains(out.String(), `"readOnly": true`) {
		t.Fatalf("expected installed=true & readOnly=true from live-check, got %s", out.String())
	}
}

func TestCLI_HelpUsageAndSyncCredentialRedaction(t *testing.T) {
	// 1. `--help` documents all Phase 1–6 subcommands cleanly.
	var out, errBuf bytes.Buffer
	if code := run([]string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("--help exit code = %d", code)
	}
	helpText := out.String()
	for _, sub := range []string{"serve", "import", "case create", "experiment create", "run", "status", "verdict", "context", "review", "analyse", "plugin", "publish", "tutorial", "backup", "sync", "doctor"} {
		if !strings.Contains(helpText, sub) {
			t.Fatalf("expected --help to document %q, got:\n%s", sub, helpText)
		}
	}

	// 2. `sync run` refuses embedded credentials in --s3-endpoint and redacts secrets in stderr (N-08).
	out.Reset()
	errBuf.Reset()
	fakePass := "super-secret-" + "sync-pass-99"
	code := run([]string{
		"sync", "run",
		"--data-dir", filepath.Join(t.TempDir(), "sync-test"),
		"--s3-endpoint", "https://admin:" + fakePass + "@s3.example.com",
		"--s3-bucket", "zoorompt-test",
	}, &out, &errBuf)
	if code == 0 {
		t.Fatalf("expected sync run to reject embedded URL credentials")
	}
	if strings.Contains(errBuf.String(), fakePass) || strings.Contains(out.String(), fakePass) {
		t.Fatalf("sync run leaked credential into output! stderr=%s", errBuf.String())
	}

	// 3. `review` and `analyse` enforce required flags cleanly.
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"review"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected review with missing flags to exit 2, got %d", code)
	}
	out.Reset()
	errBuf.Reset()
	if code := run([]string{"analyse"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected analyse with missing flags to exit 2, got %d", code)
	}
}

func TestCLI_DoctorExcludesBrokenCmuxShim(t *testing.T) {
	shimDir := filepath.Join(t.TempDir(), "cmux-cli-shims", "test-id")
	if err := os.MkdirAll(shimDir, 0o755); err != nil {
		t.Fatalf("mkdir shimDir: %v", err)
	}
	brokenShim := filepath.Join(shimDir, "codex")
	if err := os.WriteFile(brokenShim, []byte("#!/bin/sh\necho 'Error: codex not found in PATH' >&2\nexit 127\n"), 0o755); err != nil {
		t.Fatalf("write broken shim: %v", err)
	}
	t.Setenv("PATH", shimDir)
	if got := resolveRealCLIBinary("codex"); got != "" {
		t.Fatalf("expected broken cmux-cli-shims wrapper to resolve empty, got %q", got)
	}
}

func TestCLI_OpenMintsFreshBootstrapURLFromRunningServer(t *testing.T) {
	ctx := context.Background()
	dataDir := filepath.Join(t.TempDir(), "open-data")
	rt, err := NewAppRuntime(ctx, RuntimeOptions{
		DataDir:     dataDir,
		Concurrency: 1,
		StartProxy:  false,
		Keychain:    secrets.NewMemoryKeychain(),
	})
	if err != nil {
		t.Fatalf("NewAppRuntime: %v", err)
	}
	defer func() { _ = rt.Close(ctx) }()

	addr, _, err := rt.Server.Start(ctx)
	if err != nil {
		t.Fatalf("Server.Start: %v", err)
	}

	var out, errBuf bytes.Buffer
	code := run([]string{"open", "--data-dir", dataDir, "--no-browser", "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("zoorompt open failed (code=%d): stderr=%s out=%s", code, errBuf.String(), out.String())
	}
	var res struct {
		BootstrapURL     string `json:"bootstrapUrl"`
		Code             string `json:"code"`
		ExpiresInSeconds int    `json:"expiresInSeconds"`
	}
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal open output: %v (raw=%s)", err, out.String())
	}
	if !strings.HasPrefix(res.BootstrapURL, "http://"+addr+"/#code=") || len(res.Code) < 32 {
		t.Fatalf("unexpected open result: %+v", res)
	}
}
