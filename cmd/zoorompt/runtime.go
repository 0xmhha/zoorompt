package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/analyse"
	"github.com/0xmhha/zoorompt/internal/api"
	"github.com/0xmhha/zoorompt/internal/backup"
	"github.com/0xmhha/zoorompt/internal/capture"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/grade"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/publish"
	"github.com/0xmhha/zoorompt/internal/review"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/tutorial"
	"github.com/0xmhha/zoorompt/internal/webui"
)

//go:embed default_catalog.json
var defaultBundledCatalogJSON []byte

const (
	defaultOllamaCacheTTL     = 30 * time.Second
	defaultOllamaQueryTimeout = 1500 * time.Millisecond
)

// Testable package hooks (always use production implementations outside tests).
var (
	defaultKeychainFactory = func() (osx.Keychain, error) {
		return osx.NewDefaultKeychain()
	}
	currentGOOS = runtime.GOOS
)

// RuntimeOptions configures the unified zoorompt local workbench DI container.
type RuntimeOptions struct {
	DataDir          string
	Concurrency      int
	Keychain         osx.Keychain  // optional override (e.g., secrets.NewMemoryKeychain in tests)
	DisableOSSandbox bool
	StartProxy       bool
	CatalogPath      string        // optional explicit plugin catalog JSON path (F-41)
	OfflineMode      bool          // optional offline/degraded mode (INF-14)
	BackupInterval   time.Duration // optional scheduler interval override (primarily for tests)
	WarnWriter       io.Writer     // optional warning sink (defaults to os.Stderr)
}

// AppRuntime owns all initialized layers (L1–L4) and provides clean lifecycle teardown.
type AppRuntime struct {
	DataDir            string
	CatalogPath        string
	Store              *store.Store
	Secrets            *secrets.Store
	Gate               *egress.Gate
	Proxy              *capture.Proxy
	Runners            *runners.Registry
	Plugins            *plugins.Host
	Engine             *engine.Engine
	Tutorial           *tutorial.Manager
	Server             *api.Server
	Cleaned            []string
	KeychainFallback   bool
	RemoteBackupActive bool
	BackupScheduler    *backup.Scheduler

	router          *directModelRouter
	schedulerMu     sync.Mutex
	schedulerCancel context.CancelFunc
	schedulerDone   chan struct{}
}

// openKeychain resolves the configured OS keychain or falls back to an ephemeral in-memory store
// with an explicit stderr warning on macOS (N-08).
func openKeychain(override osx.Keychain, warnOut io.Writer) (osx.Keychain, bool) {
	if override != nil {
		return override, false
	}
	if warnOut == nil {
		warnOut = os.Stderr
	}
	dkc, err := defaultKeychainFactory()
	if err == nil && dkc != nil {
		return dkc, false
	}
	if currentGOOS == "darwin" {
		if err != nil {
			fmt.Fprintf(warnOut, "WARNING: macOS Keychain unavailable, falling back to ephemeral in-memory keystore (%v)\n", err)
		} else {
			fmt.Fprintln(warnOut, "WARNING: macOS Keychain unavailable, falling back to ephemeral in-memory keystore")
		}
	}
	return secrets.NewMemoryKeychain(), true
}

// resolveCatalogPath resolves the commit-pinned plugin catalog JSON path (F-41):
//  1. explicit opts.CatalogPath if provided, else
//  2. <DataDir>/catalog.json if present, else
//  3. ./examples/plugins/catalog.json if present, else
//  4. seed bundled default <DataDir>/catalog.json with mode 0600 mirroring the 9 reference plugins.
func resolveCatalogPath(explicitPath, dataDir string) (string, error) {
	if trimmed := strings.TrimSpace(explicitPath); trimmed != "" {
		return trimmed, nil
	}
	if strings.TrimSpace(dataDir) != "" {
		dataCatalog := filepath.Join(dataDir, "catalog.json")
		if info, err := os.Stat(dataCatalog); err == nil && !info.IsDir() {
			return dataCatalog, nil
		}
	}
	repoCatalog := filepath.Join("examples", "plugins", "catalog.json")
	if info, err := os.Stat(repoCatalog); err == nil && !info.IsDir() {
		if abs, absErr := filepath.Abs(repoCatalog); absErr == nil {
			return abs, nil
		}
		return repoCatalog, nil
	}
	if strings.TrimSpace(dataDir) == "" {
		return "", fmt.Errorf("cannot seed default plugin catalog: data directory is empty")
	}
	seededPath := filepath.Join(dataDir, "catalog.json")
	if err := osx.WriteFileAtomic0600(seededPath, defaultBundledCatalogJSON); err != nil {
		return "", fmt.Errorf("seed default plugin catalog: %w", err)
	}
	return seededPath, nil
}

// loadPersistedBackupConfig reads the non-secret <DataDir>/backup_config.json shared with internal/api.
func loadPersistedBackupConfig(dataDir string) (api.BackupConfigDTO, bool) {
	if strings.TrimSpace(dataDir) == "" {
		return api.BackupConfigDTO{}, false
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, "backup_config.json"))
	if err != nil {
		return api.BackupConfigDTO{}, false
	}
	var cfg api.BackupConfigDTO
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return api.BackupConfigDTO{}, false
	}
	return cfg, true
}

func computeRemoteBackupActive(cfg api.BackupConfigDTO) bool {
	if cfg.RemoteActive || cfg.UseDrive {
		return true
	}
	if target := strings.TrimSpace(cfg.TargetPath); target != "" {
		if res, err := osx.IsRemoteOrSyncedPath(target, ""); err == nil && res.IsRemote {
			return true
		}
	}
	return false
}

// NewAppRuntime initializes the full local-first stack strictly outside git (N-07).
func NewAppRuntime(ctx context.Context, opts RuntimeOptions) (*AppRuntime, error) {
	if strings.TrimSpace(opts.DataDir) == "" {
		def, err := osx.DefaultDataDir()
		if err != nil {
			return nil, fmt.Errorf("resolve default data dir: %w", err)
		}
		opts.DataDir = def
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 2
	}

	st, err := store.Open(opts.DataDir)
	if err != nil {
		return nil, fmt.Errorf("open store: %w", err)
	}
	closeStore := true
	defer func() {
		if closeStore {
			_ = st.Close()
		}
	}()

	// INF-04 crash-recovery hygiene: clean any orphaned runs/slot-* unread on startup.
	cleaned, _ := osx.CleanupOrphanSlots(opts.DataDir)

	// Seed default data-only analysis lenses idempotently (F-20).
	_ = analyse.EnsureDefaultLenses(ctx, st)

	// Resolve real non-empty commit-pinned plugin catalog path (F-41).
	catalogPath, err := resolveCatalogPath(opts.CatalogPath, opts.DataDir)
	if err != nil {
		return nil, fmt.Errorf("resolve plugin catalog: %w", err)
	}

	// Read persisted non-secret backup_config.json to determine dynamic RemoteBackupActive (D-10b) & scheduler interval.
	backupCfg, _ := loadPersistedBackupConfig(opts.DataDir)
	remoteBackupActive := computeRemoteBackupActive(backupCfg)

	kc, keychainFallback := openKeychain(opts.Keychain, opts.WarnWriter)
	sec := secrets.NewStore(kc, "")
	gate := egress.NewGate(st, nil, nil)

	var proxy *capture.Proxy
	if opts.StartProxy {
		p, pErr := capture.NewProxy(st, gate, sec, false)
		if pErr != nil {
			return nil, fmt.Errorf("init capture proxy: %w", pErr)
		}
		if _, sErr := p.Start(); sErr != nil {
			return nil, fmt.Errorf("start capture proxy: %w", sErr)
		}
		proxy = p
	}

	reg := runners.NewDefaultRegistry(runners.DefaultRegistryConfig{
		Store:   st,
		Gate:    gate,
		Secrets: sec,
		Proxy:   proxy,
	})

	// Apply any persisted non-secret custom CLI binary overrides from <DataDir>/runner_config.json.
	if rawRC, rcErr := os.ReadFile(filepath.Join(opts.DataDir, "runner_config.json")); rcErr == nil {
		var rc struct {
			BinaryOverrides map[string]string `json:"binaryOverrides"`
		}
		if json.Unmarshal(rawRC, &rc) == nil {
			for rName, binPath := range rc.BinaryOverrides {
				if strings.TrimSpace(binPath) != "" {
					_ = reg.SetBinaryOverride(rName, binPath)
				}
			}
		}
	}

	router := newDirectModelRouter(reg)
	router.secrets = sec

	driveBroker, dbErr := backup.NewDriveBroker(gate, sec, backup.DriveBrokerConfig{})
	if dbErr != nil {
		if proxy != nil {
			_ = proxy.Close(ctx)
		}
		return nil, fmt.Errorf("init google drive broker: %w", dbErr)
	}

	pluginHost := plugins.NewHost(plugins.HostConfig{
		DataDir:          opts.DataDir,
		Store:            st,
		Gate:             gate,
		LLM:              pluginLLMAdapter{router: router},
		DriveBroker:      driveBroker,
		DisableOSSandbox: opts.DisableOSSandbox,
	})
	// Wire fail-closed local redactor plugin adapter into the single egress gate (D-12, QA1-M01, SEC-02).
	gate.Redactor = &plugins.HostRedactorAdapter{Host: pluginHost}

	eng, err := engine.New(engine.Config{
		Store:       st,
		Gate:        gate,
		Runners:     reg,
		Proxy:       proxy,
		Plugins:     pluginHost,
		LLM:         gradeLLMAdapter{router: router},
		DataDir:     opts.DataDir,
		Concurrency: opts.Concurrency,
	})
	if err != nil {
		_ = pluginHost.Close(ctx)
		if proxy != nil {
			_ = proxy.Close(ctx)
		}
		return nil, fmt.Errorf("init engine: %w", err)
	}

	tutMgr, err := tutorial.NewManager(tutorial.ManagerConfig{
		Store:        st,
		Gate:         gate,
		Engine:       eng,
		WorkshopsDir: filepath.Join(opts.DataDir, "workshops"),
		GitCloner:    tutorial.NewExecGitCloner(),
	})
	if err != nil {
		_ = pluginHost.Close(ctx)
		if proxy != nil {
			_ = proxy.Close(ctx)
		}
		return nil, fmt.Errorf("init tutorial manager: %w", err)
	}
	// Seed built-in interactive workshops idempotently so first-time users never see an empty Tutorials screen.
	_, _ = tutorial.EnsureBuiltinWorkshops(ctx, tutMgr)

	staticFS, err := webui.DistFS()
	if err != nil {
		_ = pluginHost.Close(ctx)
		if proxy != nil {
			_ = proxy.Close(ctx)
		}
		return nil, fmt.Errorf("mount embedded webui: %w", err)
	}

	ghClient := publish.NewHTTPGitHubClient(sec, "")

	// api.NewServer automatically hooks gate.AlertSink -> WS security.alert and
	// pluginHost.SetProgressSink/SetSecurityAlertSink -> WS plugin.progress / security.alert.
	srv, err := api.NewServer(api.Dependencies{
		Store:              st,
		Gate:               gate,
		Secrets:            sec,
		Runners:            reg,
		Engine:             eng,
		Plugins:            pluginHost,
		PluginInvoker:      pluginHost,
		Tutorial:           tutMgr,
		ReviewLLM:          reviewLLMAdapter{router: router},
		AnalyseLLM:         analyseLLMAdapter{router: router},
		GitHubClient:       ghClient,
		CLIValidator:       publish.NewExecCLIValidator(""),
		LiveInstaller:      publish.NewExecLiveInstaller(),
		CatalogPath:        catalogPath,
		DataDir:            opts.DataDir,
		Version:            Version,
		StaticFS:           staticFS,
		RemoteBackupActive: remoteBackupActive,
		OfflineMode:        opts.OfflineMode,
	})
	if err != nil {
		_ = pluginHost.Close(ctx)
		if proxy != nil {
			_ = proxy.Close(ctx)
		}
		return nil, fmt.Errorf("init api server: %w", err)
	}

	rt := &AppRuntime{
		DataDir:            opts.DataDir,
		CatalogPath:        catalogPath,
		Store:              st,
		Secrets:            sec,
		Gate:               gate,
		Proxy:              proxy,
		Runners:            reg,
		Plugins:            pluginHost,
		Engine:             eng,
		Tutorial:           tutMgr,
		Server:             srv,
		Cleaned:            cleaned,
		KeychainFallback:   keychainFallback,
		RemoteBackupActive: remoteBackupActive,
		router:             router,
	}

	// Start background backup.Scheduler daemon when serve/proxy is running and intervalMinutes > 0
	// (or when an explicit BackupInterval test override is configured).
	schedInterval := opts.BackupInterval
	if schedInterval <= 0 && opts.StartProxy && backupCfg.IntervalMinutes > 0 {
		schedInterval = time.Duration(backupCfg.IntervalMinutes) * time.Minute
	}
	if schedInterval > 0 {
		if err := rt.StartBackupScheduler(backupCfg, schedInterval); err != nil {
			_ = srv.Close(ctx)
			_ = pluginHost.Close(ctx)
			if proxy != nil {
				_ = proxy.Close(ctx)
			}
			return nil, fmt.Errorf("start backup scheduler: %w", err)
		}
	}

	closeStore = false
	return rt, nil
}

// StartBackupScheduler starts (or restarts) the background backup.Scheduler daemon (F-26, F-31).
// Each scheduled run emits event/backup.scheduled to subscribed plugins and publishes
// backup.progress events onto the API WebSocket hub.
func (r *AppRuntime) StartBackupScheduler(cfg api.BackupConfigDTO, interval time.Duration) error {
	if r == nil || r.Store == nil || r.Gate == nil || r.Secrets == nil {
		return fmt.Errorf("runtime not initialized for backup scheduler")
	}
	if interval <= 0 {
		return fmt.Errorf("backup scheduler interval must be positive")
	}

	// Stop any existing scheduler cleanly before starting a new one.
	r.StopBackupScheduler(context.Background())

	targetPath := strings.TrimSpace(cfg.TargetPath)
	if targetPath == "" && !cfg.UseDrive {
		targetPath = filepath.Join(r.DataDir, "backups")
	}
	if targetPath != "" && !strings.HasSuffix(strings.ToLower(targetPath), ".age") {
		if info, statErr := os.Stat(targetPath); os.IsNotExist(statErr) {
			if mkErr := os.MkdirAll(targetPath, 0o700); mkErr != nil {
				return fmt.Errorf("create backup target directory: %w", mkErr)
			}
		} else if statErr == nil && !info.IsDir() {
			// Existing file path; keep as-is.
		}
	}

	var driveUploader backup.DriveUploader
	if cfg.UseDrive {
		du, err := backup.NewHTTPDriveUploader(r.Gate, r.Secrets, backup.HTTPDriveConfig{})
		if err != nil {
			return fmt.Errorf("init scheduled Google Drive uploader: %w", err)
		}
		driveUploader = du
	}

	remoteActive := computeRemoteBackupActive(cfg)

	sched := backup.NewScheduler(backup.ScheduleConfig{
		Interval: interval,
		Store:    r.Store,
		Gate:     r.Gate,
		Secrets:  r.Secrets,
		BaseReq: backup.BackupRequest{
			Actor:                      "scheduler",
			TargetPath:                 targetPath,
			DataDir:                    r.DataDir,
			BlobDir:                    filepath.Join(r.DataDir, "blobs"),
			ConfirmedRemoteAndRecovery: remoteActive,
			PluginInvoker:              r.Plugins,
			DriveUploader:              driveUploader,
			DriveFolderID:              strings.TrimSpace(cfg.DriveFolderID),
			BroadcastScheduledEvent:    true,
		},
		OnComplete: func(summary backup.BackupSummary, runErr error) {
			if r.Server == nil {
				return
			}
			jobID := summary.BackupID
			if jobID == "" {
				jobID = store.NewULID()
			}
			if runErr != nil {
				verified := false
				r.Server.PublishBackupProgress(jobID, "failed", &verified, runErr.Error())
				return
			}
			verified := summary.Verified
			r.Server.PublishBackupProgress(jobID, "completed", &verified, "")
		},
	})

	schedCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})

	r.schedulerMu.Lock()
	r.BackupScheduler = sched
	r.schedulerCancel = cancel
	r.schedulerDone = done
	r.schedulerMu.Unlock()

	go func() {
		defer close(done)
		_ = sched.Run(schedCtx)
	}()
	return nil
}

// StopBackupScheduler cancels the background backup.Scheduler goroutine and waits for clean exit.
func (r *AppRuntime) StopBackupScheduler(ctx context.Context) {
	if r == nil {
		return
	}
	r.schedulerMu.Lock()
	cancel := r.schedulerCancel
	done := r.schedulerDone
	r.schedulerCancel = nil
	r.schedulerDone = nil
	r.schedulerMu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		if ctx == nil {
			<-done
			return
		}
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
}

// BackupSchedulerRunning reports whether the background backup.Scheduler goroutine is currently active.
func (r *AppRuntime) BackupSchedulerRunning() bool {
	if r == nil {
		return false
	}
	r.schedulerMu.Lock()
	done := r.schedulerDone
	r.schedulerMu.Unlock()
	if done == nil {
		return false
	}
	select {
	case <-done:
		return false
	default:
		return true
	}
}

// Close tears down background scheduler, active runs, API server, plugin host, capture proxy, and SQLite cleanly.
func (r *AppRuntime) Close(ctx context.Context) error {
	if r == nil {
		return nil
	}
	// Stop background scheduler first so no scheduled backup touches closing store/plugins.
	r.StopBackupScheduler(ctx)

	if r.Engine != nil {
		_ = r.Engine.EmergencyStopAll(ctx)
	}
	var firstErr error
	if r.Server != nil {
		if err := r.Server.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if r.Plugins != nil {
		if err := r.Plugins.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if r.Proxy != nil {
		if err := r.Proxy.Close(ctx); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if r.Store != nil {
		if err := r.Store.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// --- Thin DI Adapters Bridging runners.DirectModelClient to Consumer-Owned LLMCompleters ---

type ollamaModelLister interface {
	ListLocalModels(ctx context.Context) ([]string, error)
}

type directModelRouter struct {
	registry      *runners.Registry
	secrets       *secrets.Store
	ollamaTTL     time.Duration
	ollamaTimeout time.Duration
	clock         func() time.Time
	listLocalFn   func(ctx context.Context) ([]string, error) // optional test override

	cacheMu      sync.Mutex
	cachedModels []string
	cachedAt     time.Time
	cacheValid   bool
}

func newDirectModelRouter(reg *runners.Registry) *directModelRouter {
	return &directModelRouter{
		registry:      reg,
		ollamaTTL:     defaultOllamaCacheTTL,
		ollamaTimeout: defaultOllamaQueryTimeout,
		clock:         time.Now,
	}
}

func (d *directModelRouter) complete(ctx context.Context, provider string, req runners.DirectRequest) (runners.DirectResponse, error) {
	if d == nil || d.registry == nil {
		return runners.DirectResponse{}, fmt.Errorf("runner registry not configured")
	}
	name, normalizedModel := d.resolveRunner(ctx, provider, req.Model)
	req.Model = normalizedModel
	r, ok := d.registry.Get(name)
	if !ok {
		return runners.DirectResponse{}, fmt.Errorf("%w: %s", runners.ErrRunnerNotFound, name)
	}
	client, ok := r.(runners.DirectModelClient)
	if !ok {
		return runners.DirectResponse{}, fmt.Errorf("runner %q does not support direct zero-tool completions", name)
	}
	return client.Complete(ctx, req)
}

// resolveRunner maps (provider, model) to (runnerName, normalizedModel) with dynamic Ollama discovery (F-48):
//   - Explicit provider overrides model heuristics.
//   - When provider == "":
//     1. Explicit "ollama:" prefix -> ollama (prefix stripped)
//     2. Known Anthropic ("claude*") -> claudeapi
//     3. Known OpenAI ("gpt-*", "o1*", "o3*", "o4*", "chatgpt-*") -> openai
//     4. Installed local Ollama models via cached OllamaRunner.ListLocalModels(ctx) (30s TTL, 1.5s timeout) -> ollama
//     5. Fallback local prefixes (llama, qwen, mistral, deepseek, gemma, phi, codellama, nomic, mixtral) -> ollama, else claudeapi.
func (d *directModelRouter) resolveRunner(ctx context.Context, provider, model string) (string, string) {
	p := strings.ToLower(strings.TrimSpace(provider))
	trimmedModel := strings.TrimSpace(model)
	lowerModel := strings.ToLower(trimmedModel)

	if p != "" {
		switch p {
		case "ollama", "local":
			if strings.HasPrefix(lowerModel, "ollama:") {
				trimmedModel = strings.TrimSpace(trimmedModel[len("ollama:"):])
			}
			return runners.RunnerOllama, trimmedModel
		case "openai":
			return runners.RunnerOpenAI, trimmedModel
		case "claudecode", "claude-code":
			return runners.RunnerClaudeCode, trimmedModel
		case "antigravity", "agy", "google":
			return runners.RunnerAntigravity, trimmedModel
		case "anthropic", "claude", "claudeapi", "claude-api":
			if d.shouldUseClaudeCodeCLI(ctx) {
				return runners.RunnerClaudeCode, trimmedModel
			}
			return runners.RunnerClaudeAPI, trimmedModel
		}
	}

	// 1. Explicit ollama: prefix -> ollama (strip prefix).
	if strings.HasPrefix(lowerModel, "ollama:") {
		return runners.RunnerOllama, strings.TrimSpace(trimmedModel[len("ollama:"):])
	}

	// 2. Known Antigravity (Neon / Hydrogen / Carbon / Orchestrator) models -> antigravity.
	if isKnownAntigravityModel(lowerModel) {
		return runners.RunnerAntigravity, trimmedModel
	}

	// 3. Claude Code short aliases (opus/sonnet/haiku) -> claudecode CLI; full claude* -> claudeapi (or claudecode OAuth fallback when no API key is stored).
	if lowerModel == "opus" || lowerModel == "sonnet" || lowerModel == "haiku" {
		return runners.RunnerClaudeCode, trimmedModel
	}
	if strings.HasPrefix(lowerModel, "claude") {
		if d.shouldUseClaudeCodeCLI(ctx) {
			return runners.RunnerClaudeCode, trimmedModel
		}
		return runners.RunnerClaudeAPI, trimmedModel
	}

	// 3. Known OpenAI models -> openai.
	if isKnownOpenAIModel(lowerModel) {
		return runners.RunnerOpenAI, trimmedModel
	}

	// 4. Query locally installed Ollama models (30s TTL cache, 1.5s timeout so offline machines never hang).
	if d != nil && trimmedModel != "" {
		if installed := d.getLocalOllamaModels(ctx); matchLocalOllamaModel(trimmedModel, installed) {
			return runners.RunnerOllama, trimmedModel
		}
	}

	// 5. Fallback known local prefixes -> ollama, else claudeapi.
	if hasKnownLocalOllamaPrefix(lowerModel) {
		return runners.RunnerOllama, trimmedModel
	}
	return runners.RunnerClaudeAPI, trimmedModel
}

func (d *directModelRouter) getLocalOllamaModels(ctx context.Context) []string {
	nowFn := d.clock
	if nowFn == nil {
		nowFn = time.Now
	}
	ttl := d.ollamaTTL
	if ttl <= 0 {
		ttl = defaultOllamaCacheTTL
	}
	timeout := d.ollamaTimeout
	if timeout <= 0 {
		timeout = defaultOllamaQueryTimeout
	}

	now := nowFn()
	d.cacheMu.Lock()
	if d.cacheValid && now.Sub(d.cachedAt) < ttl {
		cached := append([]string(nil), d.cachedModels...)
		d.cacheMu.Unlock()
		return cached
	}
	d.cacheMu.Unlock()

	listFn := d.listLocalFn
	if listFn == nil && d.registry != nil {
		if r, ok := d.registry.Get(runners.RunnerOllama); ok {
			if lister, ok := r.(ollamaModelLister); ok {
				listFn = lister.ListLocalModels
			}
		}
	}
	if listFn == nil {
		return nil
	}

	if ctx == nil {
		ctx = context.Background()
	}
	qCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	models, err := listFn(qCtx)
	if err != nil {
		// If the caller's own context was already cancelled, don't poison the cache.
		if ctx.Err() != nil {
			return nil
		}
		models = nil
	}

	d.cacheMu.Lock()
	d.cachedModels = append([]string(nil), models...)
	d.cachedAt = nowFn()
	d.cacheValid = true
	d.cacheMu.Unlock()

	return models
}

func isKnownOpenAIModel(lowerModel string) bool {
	return strings.HasPrefix(lowerModel, "gpt-") ||
		strings.HasPrefix(lowerModel, "o1") ||
		strings.HasPrefix(lowerModel, "o3") ||
		strings.HasPrefix(lowerModel, "o4") ||
		strings.HasPrefix(lowerModel, "chatgpt-")
}

var fallbackLocalOllamaPrefixes = []string{
	"llama",
	"qwen",
	"mistral",
	"deepseek",
	"gemma",
	"phi",
	"codellama",
	"nomic",
	"mixtral",
}

func hasKnownLocalOllamaPrefix(lowerModel string) bool {
	for _, prefix := range fallbackLocalOllamaPrefixes {
		if strings.HasPrefix(lowerModel, prefix) {
			return true
		}
	}
	return false
}

func matchLocalOllamaModel(requested string, installed []string) bool {
	req := strings.ToLower(strings.TrimSpace(requested))
	if req == "" || len(installed) == 0 {
		return false
	}
	reqHasTag := strings.Contains(req, ":")
	for _, raw := range installed {
		inst := strings.ToLower(strings.TrimSpace(raw))
		if inst == "" {
			continue
		}
		if inst == req {
			return true
		}
		instBase := inst
		if idx := strings.Index(inst, ":"); idx >= 0 {
			instBase = inst[:idx]
		}
		// Tagless request (e.g. "gemma3" or "my-custom") matches "gemma3:latest" or "gemma3:12b".
		if !reqHasTag && instBase == req {
			return true
		}
		// "<name>:latest" matches an untagged "<name>" entry if Ollama returned base name.
		if req == inst+":latest" {
			return true
		}
	}
	return false
}

// resolveDirectRunnerName retains static resolution compatibility for callers without a router instance.
func resolveDirectRunnerName(provider, model string) string {
	var r *directModelRouter
	name, _ := r.resolveRunner(context.Background(), provider, model)
	return name
}

type gradeLLMAdapter struct{ router *directModelRouter }

func (a gradeLLMAdapter) Complete(ctx context.Context, req grade.LLMRequest) (grade.LLMResponse, error) {
	msgs := make([]runners.DirectMessage, 0, len(req.Messages))
	for _, m := range req.Messages {
		msgs = append(msgs, runners.DirectMessage{Role: m.Role, Content: m.Content})
	}
	resp, err := a.router.complete(ctx, req.Provider, runners.DirectRequest{
		Model:         req.Model,
		Effort:        req.Effort,
		SystemPrompt:  req.SystemPrompt,
		Messages:      msgs,
		MaxTokens:     req.MaxTokens,
		JSONMode:      req.JSONMode,
		Purpose:       egress.PurposeJudge,
		PreAuthorized: true, // internal/grade already enforced egress Rows 3-6 + D-12 + audit
	})
	if err != nil {
		return grade.LLMResponse{}, err
	}
	return grade.LLMResponse{
		Text:      resp.Text,
		Model:     resp.AnsweredModel,
		TokensIn:  int(resp.TokensIn),
		TokensOut: int(resp.TokensOut),
		CostUSD:   resp.CostUSD,
	}, nil
}

type reviewLLMAdapter struct{ router *directModelRouter }

func (a reviewLLMAdapter) Complete(ctx context.Context, req review.LLMRequest) (review.LLMResponse, error) {
	resp, err := a.router.complete(ctx, req.Provider, runners.DirectRequest{
		Model:         req.Model,
		Effort:        req.Effort,
		SystemPrompt:  req.SystemPrompt,
		UserPrompt:    req.UserPrompt,
		MaxTokens:     req.MaxTokens,
		JSONMode:      req.JSONMode,
		Purpose:       egress.PurposeReview,
		DataClass:     req.DataClass,
		MaxCostUSD:    req.MaxCostUSD,
		PreAuthorized: true, // internal/review already enforced egress Rows 7-8 + audit
	})
	if err != nil {
		return review.LLMResponse{}, err
	}
	return review.LLMResponse{
		Text:          resp.Text,
		AnsweredModel: resp.AnsweredModel,
		TokensIn:      resp.TokensIn,
		TokensOut:     resp.TokensOut,
		CostUSD:       resp.CostUSD,
	}, nil
}

type analyseLLMAdapter struct{ router *directModelRouter }

func (a analyseLLMAdapter) Complete(ctx context.Context, req analyse.LLMRequest) (analyse.LLMResponse, error) {
	resp, err := a.router.complete(ctx, req.Provider, runners.DirectRequest{
		Model:         req.Model,
		Effort:        req.Effort,
		SystemPrompt:  req.SystemPrompt,
		UserPrompt:    req.UserPrompt,
		MaxTokens:     req.MaxTokens,
		JSONMode:      req.JSONMode,
		Purpose:       egress.PurposeAnalyse,
		DataClass:     req.DataClass,
		MaxCostUSD:    req.MaxCostUSD,
		PreAuthorized: true, // internal/analyse already enforced egress Rows 9-10 + D-12 + audit
	})
	if err != nil {
		return analyse.LLMResponse{}, err
	}
	return analyse.LLMResponse{
		Text:          resp.Text,
		AnsweredModel: resp.AnsweredModel,
		TokensIn:      resp.TokensIn,
		TokensOut:     resp.TokensOut,
		CostUSD:       resp.CostUSD,
	}, nil
}

type pluginLLMAdapter struct{ router *directModelRouter }

func (a pluginLLMAdapter) Complete(ctx context.Context, req plugins.LLMRequest) (plugins.LLMResponse, error) {
	msgs := make([]runners.DirectMessage, 0, len(req.Messages))
	for _, m := range req.Messages {
		msgs = append(msgs, runners.DirectMessage{Role: m.Role, Content: m.Content})
	}
	resp, err := a.router.complete(ctx, req.Provider, runners.DirectRequest{
		Model:         req.Model,
		Effort:        req.Effort,
		Messages:      msgs,
		MaxTokens:     req.MaxTokens,
		PreAuthorized: true, // internal/plugins Host already enforced host-derived egress Rows 3-11 + audit
	})
	if err != nil {
		return plugins.LLMResponse{}, err
	}
	return plugins.LLMResponse{
		Text:      resp.Text,
		Model:     resp.AnsweredModel,
		TokensIn:  int(resp.TokensIn),
		TokensOut: int(resp.TokensOut),
		CostUSD:   resp.CostUSD,
	}, nil
}

func isKnownAntigravityModel(lowerModel string) bool {
	return lowerModel == "neon" ||
		lowerModel == "hydrogen" ||
		lowerModel == "carbon" ||
		strings.HasPrefix(lowerModel, "gemini-4-") ||
		strings.HasPrefix(lowerModel, "gemini-helium") ||
		strings.HasPrefix(lowerModel, "gemini-pro-orchestrator")
}

func (d *directModelRouter) shouldUseClaudeCodeCLI(ctx context.Context) bool {
	if d == nil || d.registry == nil {
		return false
	}
	// If an Anthropic API key is stored in Keychain, prefer direct Claude API.
	if d.secrets != nil {
		if status, err := d.secrets.Status(ctx); err == nil && status[secrets.AnthropicAPIKey] {
			return false
		}
	}
	if r, ok := d.registry.Get(runners.RunnerClaudeCode); ok {
		if _, err := r.Version(ctx); err == nil {
			return true
		}
	}
	return false
}
