package api

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	agentclient "github.com/0xmhha/zoorompt/internal/agent/client"
	agentmanager "github.com/0xmhha/zoorompt/internal/agent/manager"
	"github.com/0xmhha/zoorompt/internal/analyse"
	"github.com/0xmhha/zoorompt/internal/backup"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/engine"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/publish"
	"github.com/0xmhha/zoorompt/internal/review"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
	zsync "github.com/0xmhha/zoorompt/internal/sync"
	"github.com/0xmhha/zoorompt/internal/tutorial"
	"github.com/0xmhha/zoorompt/internal/webui"
)

const (
	defaultVersion = "0.1.0"
	defaultCodeTTL = 30 * time.Second
)

// Dependencies wires all domain packages into the local 127.0.0.1 HTTP + WebSocket server.
type Dependencies struct {
	Store              *store.Store
	Gate               *egress.Gate
	Secrets            *secrets.Store
	Runners            *runners.Registry
	AgentManager       *agentmanager.AgentManager
	Engine             *engine.Engine
	Plugins            *plugins.Host
	PluginInvoker      plugins.PluginInvoker
	Tutorial           *tutorial.Manager
	ReviewLLM          review.LLMCompleter
	AnalyseLLM         analyse.LLMCompleter
	GitHubClient       publish.GitHubClient
	CLIValidator       publish.CLIValidator
	LiveInstaller      publish.LiveInstaller
	SyncRemote         zsync.RemoteDB
	SyncObjects        zsync.ObjectStore
	DriveUploader      backup.DriveUploader
	CatalogPath        string
	DataDir            string
	Version            string
	StaticFS           fs.FS
	RemoteBackupActive bool
	OfflineMode        bool

	// Optional test/tuning overrides (zero values use production security defaults).
	CodeTTL        time.Duration
	WSTicketTTL    time.Duration
	WSAuthDeadline time.Duration
	AuthRateLimit  int
	AuthRateWindow time.Duration
	Clock          func() time.Time
}

// SessionFile is written atomically with mode 0600 to <DataDir>/session.json (N-03, RT-01).
type SessionFile struct {
	Port      int    `json:"port"`
	Token     string `json:"token"`
	PID       int    `json:"pid"`
	StartedAt string `json:"startedAt"`
}

type authCodeEntry struct {
	expiresAt time.Time
}

// blindPairRecord keeps server-side arm mapping strictly hidden from the client (F-13).
type blindPairRecord struct {
	ExpID      string
	CaseID     string
	Pair       string
	ShownFirst string // "A" | "B"
	ArmARunID  string
	ArmBRunID  string
	CreatedAt  time.Time
}

type scannedPluginRecord struct {
	SourceDir string
	GitURL    string
	Report    plugins.ScanReport
	ScannedAt time.Time
}

// Server is the hardened 127.0.0.1 local HTTP REST + WebSocket server mounting the embedded Web UI.
type Server struct {
	deps         Dependencies
	agentManager *agentmanager.AgentManager
	clock        func() time.Time
	codeTTL      time.Duration

	sessionID   string
	hub         *WSHub
	authLimiter *slidingWindowLimiter
	staticFS    fs.FS
	handler     http.Handler

	mu          sync.RWMutex
	started     bool
	closed      bool
	port        int
	addr        string
	sessionTok  string
	sessionPath string
	listener    net.Listener
	httpServer  *http.Server
	serveDone   chan struct{}

	codeMu sync.Mutex
	codes  map[string]authCodeEntry

	blindMu            sync.Mutex
	blindPairs         map[string]blindPairRecord
	consumedBlindPairs map[string]bool

	scanMu         sync.Mutex
	scannedPlugins map[string]scannedPluginRecord

	cfgMu     sync.RWMutex
	backupCfg *BackupConfigDTO
	syncCfg   *SyncConfigDTO
	themeCfg  *persistedThemeConfig
}

// NewServer constructs a configured local API server (call Start to bind 127.0.0.1:0).
func NewServer(deps Dependencies) (*Server, error) {
	if deps.Version == "" {
		deps.Version = defaultVersion
	}
	if deps.Clock == nil {
		deps.Clock = time.Now
	}
	codeTTL := deps.CodeTTL
	if codeTTL <= 0 {
		codeTTL = defaultCodeTTL
	}
	staticFS := deps.StaticFS
	if staticFS == nil {
		var err error
		staticFS, err = webui.DistFS()
		if err != nil {
			return nil, fmt.Errorf("mount embedded webui dist: %w", err)
		}
	}

	agentMgr := deps.AgentManager
	if agentMgr == nil {
		cliMgr := agentclient.NewEmptyManager()
		agentMgr = agentmanager.New(agentmanager.Options{
			DataDir:       deps.DataDir,
			Runners:       deps.Runners,
			Gate:          deps.Gate,
			Secrets:       deps.Secrets,
			Clock:         deps.Clock,
			ClientManager: cliMgr,
		})
		cliMgr.Register(agentclient.NewClaudeCodeClient(deps.Runners))
		cliMgr.Register(agentclient.NewAntigravityClient(deps.Runners))
		cliMgr.Register(agentclient.NewCodexClient(deps.Runners))
		for id, ps := range agentMgr.GetConfig().Providers {
			if strings.TrimSpace(ps.BinaryPath) != "" {
				cliMgr.ApplyBinaryOverride(id, ps.BinaryPath)
			}
		}
	}

	sessionID := store.NewULID()
	hub := NewWSHub(sessionID, deps.WSAuthDeadline, deps.WSTicketTTL, deps.Clock)

	s := &Server{
		deps:               deps,
		agentManager:       agentMgr,
		clock:              deps.Clock,
		codeTTL:            codeTTL,
		sessionID:          sessionID,
		hub:                hub,
		authLimiter:        newSlidingWindowLimiter(deps.AuthRateLimit, deps.AuthRateWindow, deps.Clock),
		staticFS:           staticFS,
		codes:              make(map[string]authCodeEntry),
		blindPairs:         make(map[string]blindPairRecord),
		consumedBlindPairs: make(map[string]bool),
		scannedPlugins:     make(map[string]scannedPluginRecord),
	}

	// Automatically wire WSHub telemetry into Engine while preserving any pre-configured hooks.
	if deps.Engine != nil {
		s.wireEngineTelemetry(deps.Engine)
	}
	// Automatically wire egress.Gate.AlertSink -> WS security.alert (05-api-contract.md §5).
	if deps.Gate != nil {
		prevAlert := deps.Gate.AlertSink
		deps.Gate.AlertSink = func(code, message string, auditSeq int64) {
			if prevAlert != nil {
				prevAlert(code, message, auditSeq)
			}
			s.PublishSecurityAlert(code, "", message, auditSeq)
		}
	}
	// Automatically wire plugins.Host progress & security alert sinks -> WS plugin.progress / security.alert.
	if deps.Plugins != nil {
		deps.Plugins.SetProgressSink(func(up plugins.ProgressUpdate) {
			s.PublishPluginProgress(up)
		})
		deps.Plugins.SetSecurityAlertSink(func(code, pluginID, message string, auditSeq int64) {
			s.PublishSecurityAlert(code, pluginID, message, auditSeq)
		})
	}
	// Load any persisted non-secret backup/sync configs from DataDir.
	s.loadPersistedConfigs()

	mux := http.NewServeMux()
	s.registerRoutes(mux)
	s.handler = s.wrapSecurityMiddleware(mux)

	return s, nil
}

func (s *Server) wireEngineTelemetry(eng *engine.Engine) {
	wsHook := s.hub.TelemetryHook()
	prev := eng.TelemetryHook

	eng.TelemetryHook = engine.TelemetryHook{
		OnExperimentStatus: func(ev engine.ExperimentStatusTelemetry) {
			if prev.OnExperimentStatus != nil {
				prev.OnExperimentStatus(ev)
			}
			wsHook.OnExperimentStatus(ev)
		},
		OnContextTurn: func(runID, experimentID string, turn store.RunContextTurn) {
			if prev.OnContextTurn != nil {
				prev.OnContextTurn(runID, experimentID, turn)
			}
			wsHook.OnContextTurn(runID, experimentID, turn)
		},
		OnTraceStep: func(runID, experimentID string, step store.TraceStep) {
			if prev.OnTraceStep != nil {
				prev.OnTraceStep(runID, experimentID, step)
			}
			wsHook.OnTraceStep(runID, experimentID, step)
		},
		OnRunCompleted: func(ev engine.RunCompletedTelemetry) {
			if prev.OnRunCompleted != nil {
				prev.OnRunCompleted(ev)
			}
			wsHook.OnRunCompleted(ev)
		},
		OnVerdictUpdated: func(experimentID string, verdicts []store.Verdict, adoptionAllowed bool) {
			if prev.OnVerdictUpdated != nil {
				prev.OnVerdictUpdated(experimentID, verdicts, adoptionAllowed)
			}
			wsHook.OnVerdictUpdated(experimentID, verdicts, adoptionAllowed)
		},
	}
}

// Start binds strictly to 127.0.0.1:0, writes <DataDir>/session.json with mode 0600,
// initializes default lenses, mints a 30-second single-use bootstrap code, and starts serving.
func (s *Server) Start(ctx context.Context) (addr string, bootstrapURL string, err error) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return "", "", errors.New("api server already started")
	}
	if s.closed {
		s.mu.Unlock()
		return "", "", errors.New("api server already closed")
	}

	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		s.mu.Unlock()
		return "", "", fmt.Errorf("listen 127.0.0.1:0: %w", err)
	}
	tcpAddr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		_ = ln.Close()
		s.mu.Unlock()
		return "", "", errors.New("unexpected non-TCP listener address")
	}

	tok, err := generateRandomHex(32) // 256-bit random hex
	if err != nil {
		_ = ln.Close()
		s.mu.Unlock()
		return "", "", fmt.Errorf("generate session token: %w", err)
	}

	s.port = tcpAddr.Port
	s.addr = fmt.Sprintf("127.0.0.1:%d", s.port)
	s.sessionTok = tok
	s.listener = ln
	s.started = true

	// Write <DataDir>/session.json atomically with mode 0600 when DataDir is configured (N-03, RT-01).
	if strings.TrimSpace(s.deps.DataDir) != "" {
		sessPath := filepath.Join(s.deps.DataDir, "session.json")
		sf := SessionFile{
			Port:      s.port,
			Token:     s.sessionTok,
			PID:       os.Getpid(),
			StartedAt: s.clock().UTC().Format(time.RFC3339),
		}
		raw, mErr := json.MarshalIndent(sf, "", "  ")
		if mErr != nil {
			_ = ln.Close()
			s.started = false
			s.mu.Unlock()
			return "", "", fmt.Errorf("marshal session.json: %w", mErr)
		}
		if wErr := osx.WriteFileAtomic0600(sessPath, raw); wErr != nil {
			_ = ln.Close()
			s.started = false
			s.mu.Unlock()
			return "", "", fmt.Errorf("write session.json: %w", wErr)
		}
		s.sessionPath = sessPath
	}

	srv := &http.Server{
		Handler:           s.handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	s.httpServer = srv
	s.serveDone = make(chan struct{})
	boundAddr := s.addr
	boundPort := s.port
	s.mu.Unlock()

	// Ensure built-in data-only analysis lenses exist (idempotent).
	if s.deps.Store != nil {
		_ = analyse.EnsureDefaultLenses(ctx, s.deps.Store)
	}

	go func() {
		defer close(s.serveDone)
		_ = srv.Serve(ln)
	}()

	code := s.NewBootstrapCode()
	bootstrapURL = fmt.Sprintf("http://127.0.0.1:%d/#code=%s", boundPort, code)
	return boundAddr, bootstrapURL, nil
}

// Close gracefully shuts down the HTTP server, closes all WebSocket clients, and removes session.json.
func (s *Server) Close(ctx context.Context) error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	srv := s.httpServer
	sessPath := s.sessionPath
	done := s.serveDone
	s.mu.Unlock()

	s.hub.Close()

	var shutdownErr error
	if srv != nil {
		if ctx == nil {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
		}
		shutdownErr = srv.Shutdown(ctx)
		if done != nil {
			select {
			case <-done:
			case <-ctx.Done():
			}
		}
	}

	if sessPath != "" {
		_ = os.Remove(sessPath)
	}
	return shutdownErr
}

// NewBootstrapCode generates a single-use 256-bit hex bootstrap code with TTL 30s (D-18, RT-01).
func (s *Server) NewBootstrapCode() string {
	code, err := generateRandomHex(32)
	if err != nil {
		code = store.NewULID() + store.NewULID()
	}
	now := s.clock().UTC()
	exp := now.Add(s.codeTTL)

	s.codeMu.Lock()
	s.pruneExpiredCodesLocked(now)
	s.codes[code] = authCodeEntry{expiresAt: exp}
	s.codeMu.Unlock()

	return code
}

// consumeBootstrapCode atomically validates and invalidates a single-use bootstrap code.
func (s *Server) consumeBootstrapCode(code string) bool {
	if len(code) < 16 {
		return false
	}
	now := s.clock().UTC()
	s.codeMu.Lock()
	defer s.codeMu.Unlock()
	s.pruneExpiredCodesLocked(now)
	ent, ok := s.codes[code]
	if !ok {
		return false
	}
	delete(s.codes, code)
	return !now.After(ent.expiresAt)
}

func (s *Server) pruneExpiredCodesLocked(now time.Time) {
	for k, v := range s.codes {
		if now.After(v.expiresAt) {
			delete(s.codes, k)
		}
	}
}

// SessionToken returns the active 256-bit hex session token for CLI/Electron/test callers.
func (s *Server) SessionToken() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.sessionTok
}

// Port returns the bound loopback port.
func (s *Server) Port() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.port
}

// Addr returns the bound "127.0.0.1:<port>" address.
func (s *Server) Addr() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.addr
}

// Hub exposes the WebSocket event hub for publishing live events or inspecting telemetry.
func (s *Server) Hub() *WSHub { return s.hub }

// AgentManager exposes the unified AgentManager facade composing AI Agent Clients and LLM API providers.
func (s *Server) AgentManager() *agentmanager.AgentManager { return s.agentManager }

// PublishPluginProgress forwards a plugin $/progress notification onto the live WebSocket stream.
func (s *Server) PublishPluginProgress(up plugins.ProgressUpdate) WSEventEnvelope {
	return s.hub.Publish("plugin.progress", WSPluginProgressPayload{
		PluginID:   up.PluginID,
		Token:      up.Token,
		Message:    up.Message,
		Percentage: up.Percentage,
		SpentUSD:   up.SpentUSD,
	})
}

// PublishSecurityAlert emits a live security.alert WebSocket frame (integrity failure, egress block, N-11 scan).
func (s *Server) PublishSecurityAlert(code, pluginID, message string, auditSeq int64) WSEventEnvelope {
	return s.hub.Publish("security.alert", WSSecurityAlertPayload{
		Code:     code,
		PluginID: pluginID,
		Message:  message,
		AuditSeq: auditSeq,
	})
}

// PublishBackupProgress emits a backup.progress WebSocket frame (for API handlers or background backup.Scheduler).
func (s *Server) PublishBackupProgress(jobID, phase string, verified *bool, errMsg string) WSEventEnvelope {
	if jobID == "" {
		jobID = store.NewULID()
	}
	return s.hub.Publish("backup.progress", WSBackupProgressPayload{
		JobID:    jobID,
		Phase:    phase,
		Verified: verified,
		Error:    errMsg,
	})
}

// PublishSyncProgress emits a sync.progress WebSocket frame.
func (s *Server) PublishSyncProgress(jobID, phase string, verified *bool, errMsg string) WSEventEnvelope {
	if jobID == "" {
		jobID = store.NewULID()
	}
	return s.hub.Publish("sync.progress", WSSyncProgressPayload{
		JobID:    jobID,
		Phase:    phase,
		Verified: verified,
		Error:    errMsg,
	})
}

func (s *Server) cliValidator() publish.CLIValidator {
	if s.deps.CLIValidator != nil {
		return s.deps.CLIValidator
	}
	return publish.NewExecCLIValidator("")
}

func (s *Server) liveInstaller() publish.LiveInstaller {
	if s.deps.LiveInstaller != nil {
		return s.deps.LiveInstaller
	}
	return publish.NewExecLiveInstaller()
}

func (s *Server) loadPersistedConfigs() {
	if strings.TrimSpace(s.deps.DataDir) == "" {
		return
	}
	if raw, err := os.ReadFile(filepath.Join(s.deps.DataDir, "backup_config.json")); err == nil {
		var cfg BackupConfigDTO
		if json.Unmarshal(raw, &cfg) == nil {
			s.cfgMu.Lock()
			s.backupCfg = &cfg
			s.cfgMu.Unlock()
		}
	}
	if raw, err := os.ReadFile(filepath.Join(s.deps.DataDir, "sync_config.json")); err == nil {
		var cfg SyncConfigDTO
		if json.Unmarshal(raw, &cfg) == nil {
			s.cfgMu.Lock()
			s.syncCfg = &cfg
			s.cfgMu.Unlock()
		}
	}
	if raw, err := os.ReadFile(filepath.Join(s.deps.DataDir, "theme_config.json")); err == nil {
		var cfg persistedThemeConfig
		if json.Unmarshal(raw, &cfg) == nil && strings.TrimSpace(cfg.ActiveThemeID) != "" {
			s.cfgMu.Lock()
			s.themeCfg = &cfg
			s.cfgMu.Unlock()
		}
	}
}

func (s *Server) loadBackupConfig() BackupConfigDTO {
	s.cfgMu.RLock()
	if s.backupCfg != nil {
		cp := *s.backupCfg
		s.cfgMu.RUnlock()
		return cp
	}
	s.cfgMu.RUnlock()

	if strings.TrimSpace(s.deps.DataDir) != "" {
		if raw, err := os.ReadFile(filepath.Join(s.deps.DataDir, "backup_config.json")); err == nil {
			var cfg BackupConfigDTO
			if json.Unmarshal(raw, &cfg) == nil {
				s.cfgMu.Lock()
				s.backupCfg = &cfg
				s.cfgMu.Unlock()
				return cfg
			}
		}
	}
	return BackupConfigDTO{
		RemoteActive: s.deps.RemoteBackupActive,
	}
}

func (s *Server) saveBackupConfig(cfg BackupConfigDTO) error {
	if cfg.UseDrive {
		cfg.RemoteActive = true
	} else if strings.TrimSpace(cfg.TargetPath) != "" {
		if res, err := osx.IsRemoteOrSyncedPath(cfg.TargetPath, ""); err == nil && res.IsRemote {
			cfg.RemoteActive = true
		}
	}
	if strings.TrimSpace(s.deps.DataDir) != "" {
		raw, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}
		if err := osx.WriteFileAtomic0600(filepath.Join(s.deps.DataDir, "backup_config.json"), raw); err != nil {
			return err
		}
	}
	s.cfgMu.Lock()
	cp := cfg
	s.backupCfg = &cp
	s.cfgMu.Unlock()
	return nil
}

func (s *Server) isRemoteBackupActive() bool {
	if s.deps.RemoteBackupActive {
		return true
	}
	cfg := s.loadBackupConfig()
	return cfg.RemoteActive || cfg.UseDrive
}

func (s *Server) loadSyncConfig() SyncConfigDTO {
	s.cfgMu.RLock()
	if s.syncCfg != nil {
		cp := *s.syncCfg
		s.cfgMu.RUnlock()
		return cp
	}
	s.cfgMu.RUnlock()

	if strings.TrimSpace(s.deps.DataDir) != "" {
		if raw, err := os.ReadFile(filepath.Join(s.deps.DataDir, "sync_config.json")); err == nil {
			var cfg SyncConfigDTO
			if json.Unmarshal(raw, &cfg) == nil {
				s.cfgMu.Lock()
				s.syncCfg = &cfg
				s.cfgMu.Unlock()
				return cfg
			}
		}
	}
	return SyncConfigDTO{}
}

func (s *Server) saveSyncConfig(cfg SyncConfigDTO) error {
	if strings.TrimSpace(s.deps.DataDir) != "" {
		raw, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return err
		}
		if err := osx.WriteFileAtomic0600(filepath.Join(s.deps.DataDir, "sync_config.json"), raw); err != nil {
			return err
		}
	}
	s.cfgMu.Lock()
	cp := cfg
	s.syncCfg = &cp
	s.cfgMu.Unlock()
	return nil
}

func (s *Server) pluginInvoker() plugins.PluginInvoker {
	if s.deps.Plugins != nil {
		return s.deps.Plugins
	}
	return s.deps.PluginInvoker
}

func (s *Server) registerRoutes(mux *http.ServeMux) {
	// --- §4.1 System & Auth ---
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("POST /api/auth/exchange", s.handleAuthExchange)
	mux.HandleFunc("POST /api/auth/ws-ticket", s.handleWSTicket)
	mux.HandleFunc("POST /api/auth/bootstrap-code", s.handleMintBootstrapCode)
	mux.HandleFunc("GET /api/audit", s.handleListAudit)
	mux.HandleFunc("GET /api/runners", s.handleListRunners)
	mux.HandleFunc("GET /api/runners/details", s.handleListRunnerDetails)
	mux.HandleFunc("POST /api/runners/test", s.handleTestRunner)
	mux.HandleFunc("GET /api/runners/config", s.handleGetRunnerConfig)
	mux.HandleFunc("PUT /api/runners/config", s.handleSaveRunnerConfig)

	// --- Unified Agent Manager (AI Agent Clients vs LLM APIs, Verified-Only) ---
	mux.HandleFunc("GET /api/agents/providers", s.handleListAgentProviders)
	mux.HandleFunc("GET /api/agents/config", s.handleGetAgentConfig)
	mux.HandleFunc("PUT /api/agents/config", s.handleSaveAgentConfig)
	mux.HandleFunc("POST /api/agents/test", s.handleTestAgentConnection)
	mux.HandleFunc("POST /api/agents/workspace/check", s.handleCheckAgentWorkspace)

	mux.HandleFunc("GET /api/environments", s.handleListEnvironments)
	mux.HandleFunc("GET /api/secrets/status", s.handleSecretsStatus)
	mux.HandleFunc("PUT /api/secrets/{provider}", s.handleSetSecret)
	mux.HandleFunc("DELETE /api/secrets/{provider}", s.handleDeleteSecret)
	mux.HandleFunc("POST /api/emergency-stop", s.handleEmergencyStop)
	mux.HandleFunc("POST /api/runs/emergency-stop", s.handleEmergencyStop)

	// --- §4.2 Projects, Versions, Changes & Synced Diff ---
	mux.HandleFunc("GET /api/projects", s.handleListProjects)
	mux.HandleFunc("POST /api/projects", s.handleCreateProject)
	mux.HandleFunc("POST /api/projects/{projectId}/versions/import", s.handleImportVersion)
	mux.HandleFunc("POST /api/projects/{projectId}/versions", s.handleSaveVersion)
	mux.HandleFunc("POST /api/projects/{projectId}/versions/{versionId}/optimize", s.handleOptimizeVersion)
	mux.HandleFunc("POST /api/projects/{projectId}/quick-compare", s.handleQuickCompare)
	mux.HandleFunc("GET /api/projects/{projectId}/playbook", s.handleGetProjectPlaybook)
	mux.HandleFunc("POST /api/projects/{projectId}/playbook/notes", s.handleAddPlaybookNote)
	mux.HandleFunc("POST /api/projects/{projectId}/prompt-changed", s.handlePromptChanged)
	mux.HandleFunc("GET /api/projects/{projectId}/versions", s.handleListVersions)
	mux.HandleFunc("GET /api/versions/{versionId}", s.handleGetVersion)
	mux.HandleFunc("POST /api/changes", s.handleComputeChanges)
	mux.HandleFunc("GET /api/diffs/synchronized", s.handleSyncedDiff)

	// --- §4.3 Cases, Scenarios, Playground & Experiments ---
	mux.HandleFunc("GET /api/projects/{projectId}/cases", s.handleListCases)
	mux.HandleFunc("POST /api/projects/{projectId}/cases", s.handleCreateCase)
	mux.HandleFunc("GET /api/projects/{projectId}/scenarios", s.handleListScenarios)
	mux.HandleFunc("POST /api/projects/{projectId}/scenarios", s.handleCreateScenario)
	mux.HandleFunc("POST /api/playground/runs", s.handlePlaygroundRun)
	mux.HandleFunc("POST /api/experiments/estimate", s.handleEstimateExperiment)
	mux.HandleFunc("GET /api/projects/{projectId}/experiments", s.handleListExperiments)
	mux.HandleFunc("POST /api/experiments", s.handleCreateExperiment)
	mux.HandleFunc("POST /api/experiments/{expId}/start", s.handleStartExperiment)
	mux.HandleFunc("POST /api/experiments/{expId}/resume", s.handleResumeExperiment)
	mux.HandleFunc("POST /api/experiments/{expId}/cancel", s.handleCancelExperiment)
	mux.HandleFunc("GET /api/experiments/{expId}", s.handleGetExperiment)
	mux.HandleFunc("GET /api/experiments/{expId}/export", s.handleExportExperiment)

	// --- §4.4 Runs, Timeline, Context Ledger & Sandboxed Artifacts ---
	mux.HandleFunc("GET /api/runs/{runId}", s.handleGetRun)
	mux.HandleFunc("GET /api/runs/{runId}/timeline", s.handleGetRunTimeline)
	mux.HandleFunc("GET /api/runs/{runId}/context", s.handleGetRunContext)
	mux.HandleFunc("GET /api/runs/{runId}/divergence/{otherRunId}", s.handleGetRunDivergence)
	mux.HandleFunc("GET /api/runs/{runId}/artifacts", s.handleListRunArtifacts)
	mux.HandleFunc("GET /api/runs/{runId}/artifacts/raw", s.handleGetRunArtifactRaw)

	// --- §4.5 Server-Masked Blind Pairwise Voting (F-13) ---
	mux.HandleFunc("GET /api/experiments/{expId}/blind-pairs/next", s.handleNextBlindPair)
	mux.HandleFunc("POST /api/experiments/{expId}/blind-votes", s.handleSubmitBlindVote)

	// --- §4.6 Guides, Reviews, Lenses, Analyses, Claims, Rule Evidence & History Search ---
	mux.HandleFunc("GET /api/guides", s.handleListGuides)
	mux.HandleFunc("POST /api/guides", s.handleRegisterGuide)
	mux.HandleFunc("GET /api/guides/compose", s.handleComposeGuideSet)
	mux.HandleFunc("POST /api/guides/import-pack", s.handleImportGuidePack)
	mux.HandleFunc("GET /api/reviews", s.handleListReviews)
	mux.HandleFunc("POST /api/reviews", s.handleRunReview)
	mux.HandleFunc("GET /api/lenses", s.handleListLenses)
	mux.HandleFunc("POST /api/lenses", s.handleRegisterLens)
	mux.HandleFunc("GET /api/experiments/{expId}/analyses", s.handleListAnalyses)
	mux.HandleFunc("POST /api/experiments/{expId}/analyses", s.handleRunAnalysis)
	mux.HandleFunc("GET /api/projects/{projectId}/claims", s.handleListClaims)
	mux.HandleFunc("POST /api/claims/{claimId}/link-experiment", s.handleLinkClaimExperiment)
	mux.HandleFunc("GET /api/rule-evidence", s.handleGetRuleEvidence)
	mux.HandleFunc("POST /api/rule-evidence", s.handlePostRuleEvidence)
	mux.HandleFunc("GET /api/search/history", s.handleSearchHistory)

	// --- §4.7 Plugins, Publish, Tutorials, Backup & Sync ---
	mux.HandleFunc("GET /api/plugins", s.handleListPlugins)
	mux.HandleFunc("GET /api/plugins/catalog", s.handleListPluginCatalog)
	mux.HandleFunc("POST /api/plugins/catalog/scan", s.handleScanCatalogPlugin)
	mux.HandleFunc("POST /api/plugins/scan", s.handleScanPlugin)
	mux.HandleFunc("POST /api/plugins/install", s.handleInstallPlugin)
	mux.HandleFunc("POST /api/plugins/{installId}/disable", s.handleDisablePlugin)
	mux.HandleFunc("POST /api/plugins/{installId}/reenable", s.handleReenablePlugin)
	mux.HandleFunc("POST /api/plugins/{installId}/revoke", s.handleRevokePlugin)
	mux.HandleFunc("POST /api/plugins/{installId}/invoke", s.handleInvokePlugin)

	// --- Pluggable Theme System (F-50) ---
	mux.HandleFunc("GET /api/themes", s.handleListThemes)
	mux.HandleFunc("GET /api/themes/active", s.handleGetActiveTheme)
	mux.HandleFunc("PUT /api/themes/active", s.handleSetActiveTheme)

	// --- Structural Placement & Positional Impact Debugger (F-51) ---
	mux.HandleFunc("POST /api/projects/{projectId}/placement/analyze-blocks", s.handleAnalyzePlacementBlocks)
	mux.HandleFunc("POST /api/projects/{projectId}/placement/preview-variants", s.handlePreviewPlacementVariants)
	mux.HandleFunc("POST /api/projects/{projectId}/placement/sweeps", s.handleRunPlacementSweep)
	mux.HandleFunc("GET /api/projects/{projectId}/placement/sweeps", s.handleListPlacementSweeps)
	mux.HandleFunc("GET /api/placement/sweeps/{sweepId}", s.handleGetPlacementSweep)

	// --- Privacy Config & Opt-In Community Contributions (F-53, F-54) ---
	mux.HandleFunc("GET /api/privacy/config", s.handleGetPrivacyConfig)
	mux.HandleFunc("PUT /api/privacy/config", s.handlePutPrivacyConfig)
	mux.HandleFunc("POST /api/contributions/preview", s.handlePreviewContribution)
	mux.HandleFunc("POST /api/contributions/submit", s.handleSubmitContribution)
	mux.HandleFunc("GET /api/contributions/receipts", s.handleListContributionReceipts)

	// --- AI Client Academy Hub (F-57) ---
	mux.HandleFunc("GET /api/academy/tracks", s.handleListAcademyTracks)
	mux.HandleFunc("POST /api/academy/modules/{moduleId}/steps/{stepId}/check", s.handleCheckAcademyStep)

	// --- Prompt Level Test & Challenge Arena (F-58) ---
	mux.HandleFunc("GET /api/arena/challenges", s.handleListArenaChallenges)
	mux.HandleFunc("POST /api/arena/challenges/{challengeId}/sample-run", s.handleArenaSampleRun)
	mux.HandleFunc("POST /api/arena/challenges/{challengeId}/submit", s.handleArenaSubmit)
	mux.HandleFunc("GET /api/arena/attempts", s.handleListArenaAttempts)
	mux.HandleFunc("GET /api/arena/report", s.handleExportArenaReport)

	// --- Signed Economical Prompt Recommendations (F-55) ---
	mux.HandleFunc("GET /api/recommendations/bundle", s.handleGetRecommendationBundle)
	mux.HandleFunc("POST /api/recommendations/match", s.handleMatchRecommendations)
	mux.HandleFunc("POST /api/recommendations/refresh", s.handleRefreshRecommendationFeed)

	// --- Cryptographic Proof-of-Execution Attestation (F-56, D-26) ---
	mux.HandleFunc("GET /api/attestation/key", s.handleGetAttestationKey)
	mux.HandleFunc("POST /api/attestation/receipts", s.handleIssueAttestationReceipt)
	mux.HandleFunc("GET /api/attestation/receipts", s.handleListAttestationReceipts)
	mux.HandleFunc("POST /api/attestation/merkle-batch", s.handleBuildAttestationMerkleBatch)
	mux.HandleFunc("POST /api/attestation/verify", s.handleVerifyAttestation)
	mux.HandleFunc("POST /api/attestation/submit", s.handleSubmitAttestation)

	mux.HandleFunc("GET /api/projects/{projectId}/releases", s.handleListReleases)
	mux.HandleFunc("POST /api/publish/package", s.handlePublishPackage)
	mux.HandleFunc("POST /api/publish/github", s.handlePublishGitHub)
	mux.HandleFunc("GET /api/publish/live-client", s.handleCheckLiveClient)
	mux.HandleFunc("POST /api/publish/live-client/plan", s.handlePlanLiveClient)
	mux.HandleFunc("POST /api/publish/live-client", s.handleInstallLiveClient)

	mux.HandleFunc("GET /api/tutorials", s.handleListTutorials)
	mux.HandleFunc("GET /api/tutorials/{workshopId}", s.handleGetTutorial)
	mux.HandleFunc("POST /api/tutorials/import", s.handleImportTutorial)
	mux.HandleFunc("POST /api/tutorials/{workshopId}/steps/{stepId}/check", s.handleCheckTutorialStep)
	mux.HandleFunc("POST /api/tutorials/export-step", s.handleExportTutorialStep)

	mux.HandleFunc("POST /api/backup/run", s.handleRunBackup)
	mux.HandleFunc("POST /api/backup/verify", s.handleVerifyBackup)
	mux.HandleFunc("POST /api/backup/import-recovery-code", s.handleImportRecoveryCode)
	mux.HandleFunc("POST /api/backup/restore", s.handleRestoreBackup)
	mux.HandleFunc("GET /api/backup/config", s.handleGetBackupConfig)
	mux.HandleFunc("PUT /api/backup/config", s.handlePutBackupConfig)
	mux.HandleFunc("GET /api/sync/config", s.handleGetSyncConfig)
	mux.HandleFunc("PUT /api/sync/config", s.handlePutSyncConfig)
	mux.HandleFunc("POST /api/sync/run", s.handleRunSync)

	// --- WebSocket Endpoint ---
	mux.HandleFunc("GET /ws", func(w http.ResponseWriter, r *http.Request) {
		expectedHost := fmt.Sprintf("127.0.0.1:%d", s.Port())
		s.hub.HandleWS(w, r, expectedHost)
	})

	// --- Unmatched /api/* -> JSON 404 ErrorEnvelope ---
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusNotFound, CodeNotFound, "API endpoint not found", map[string]any{
			"method": r.Method,
			"path":   r.URL.Path,
		})
	})

	// --- Embedded Local Web UI SPA ---
	mux.HandleFunc("/", s.handleStaticSPA)
}

func (s *Server) handleStaticSPA(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, r, http.StatusMethodNotAllowed, CodeValidationError, "method not allowed on static route", nil)
		return
	}
	if s.staticFS == nil {
		writeError(w, r, http.StatusNotFound, CodeNotFound, "embedded web UI not available", nil)
		return
	}

	cleaned := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if cleaned == "" || cleaned == "." {
		cleaned = "index.html"
	}

	data, err := fs.ReadFile(s.staticFS, cleaned)
	servedPath := cleaned
	if err != nil {
		// SPA fallback to index.html for client-side navigation routes without file extensions.
		if !strings.Contains(path.Base(cleaned), ".") {
			data, err = fs.ReadFile(s.staticFS, "index.html")
			servedPath = "index.html"
		}
		if err != nil {
			writeError(w, r, http.StatusNotFound, CodeNotFound, "static asset not found", nil)
			return
		}
	}

	if servedPath == "index.html" {
		data = injectCSPNonceMeta(data, cspNonceFromContext(r.Context()))
	}

	ct := detectStaticContentType(servedPath, data)
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(data)
	}
}

// injectCSPNonceMeta embeds <meta name="csp-nonce" content="<nonce>"> immediately after <head>
// so CodeMirror 6 and runtime style modules can attach the per-request CSP nonce without 'unsafe-inline' (N-03, N-10).
func injectCSPNonceMeta(htmlBytes []byte, nonce string) []byte {
	if nonce == "" {
		return htmlBytes
	}
	s := string(htmlBytes)
	if strings.Contains(s, `name="csp-nonce"`) {
		return htmlBytes
	}
	metaTag := fmt.Sprintf(`<meta name="csp-nonce" content="%s" />`, nonce)
	lower := strings.ToLower(s)
	if idx := strings.Index(lower, "<head>"); idx >= 0 {
		insertAt := idx + len("<head>")
		return []byte(s[:insertAt] + "\n    " + metaTag + s[insertAt:])
	}
	if idx := strings.Index(lower, "<head "); idx >= 0 {
		if closeIdx := strings.IndexByte(lower[idx:], '>'); closeIdx >= 0 {
			insertAt := idx + closeIdx + 1
			return []byte(s[:insertAt] + "\n    " + metaTag + s[insertAt:])
		}
	}
	return htmlBytes
}

func detectStaticContentType(filePath string, data []byte) string {
	switch strings.ToLower(path.Ext(filePath)) {
	case ".html", ".htm":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "application/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json; charset=utf-8"
	case ".png":
		return "image/png"
	case ".woff2":
		return "font/woff2"
	default:
		if ext := path.Ext(filePath); ext != "" {
			if ct := mime.TypeByExtension(ext); ct != "" {
				return ct
			}
		}
		return http.DetectContentType(data)
	}
}

func generateRandomHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}
