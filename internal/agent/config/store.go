// Package config manages non-secret agent configuration, workspace directory validation,
// deterministic configuration fingerprinting, legacy runner_config.json migration, and
// atomic 0600 persistence to <dataDir>/agent_config.json (N-07, N-08).
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/agent/contracts"
	"github.com/0xmhha/zoorompt/internal/osx"
)

const (
	// DefaultWorkspaceDir is the default user prompt authoring workspace folder,
	// strictly separate from internal app dataDir (N-07) and CLI clientConfigDir.
	DefaultWorkspaceDir = "~/.zoorompt"
	// ConfigFileName is the canonical persisted config file under <dataDir>.
	ConfigFileName = "agent_config.json"
	// LegacyRunnerConfigFileName is the pre-v2 runner config file migrated automatically on first load.
	LegacyRunnerConfigFileName = "runner_config.json"
)

var (
	// ErrForbiddenWorkspacePath is returned when a workspace path targets a protected OS system directory.
	ErrForbiddenWorkspacePath = errors.New("workspace path targets a forbidden system directory")
	// ErrWorkspaceNotDirectory is returned when the resolved workspace path exists as a non-directory file.
	ErrWorkspaceNotDirectory = errors.New("workspace path exists but is not a directory")
)

// AgentConfig holds persisted non-secret agent defaults, workspace path, per-provider settings,
// and verified live connection records. Secrets/API keys are NEVER stored here (N-08).
type AgentConfig struct {
	DefaultCategory     contracts.Category                            `json:"defaultCategory"`
	DefaultProviderID   string                                        `json:"defaultProviderId"`
	DefaultModel        string                                        `json:"defaultModel"`
	DefaultEffort       string                                        `json:"defaultEffort"`
	WorkspaceDir        string                                        `json:"workspaceDir"`
	Providers           map[string]contracts.ProviderSettings         `json:"providers"`
	VerifiedConnections map[string]contracts.VerifiedConnectionRecord `json:"verifiedConnections"`
	UpdatedAt           string                                        `json:"updatedAt"`
}

// DefaultConfig returns a fresh normalized AgentConfig with canonical defaults and non-nil maps.
func DefaultConfig() AgentConfig {
	return AgentConfig{
		DefaultCategory:     contracts.CategoryClient,
		DefaultProviderID:   "claudecode",
		DefaultModel:        "sonnet",
		DefaultEffort:       "medium",
		WorkspaceDir:        DefaultWorkspaceDir,
		Providers:           map[string]contracts.ProviderSettings{},
		VerifiedConnections: map[string]contracts.VerifiedConnectionRecord{},
	}
}

// ExpandUserPath resolves a leading "~" or "~/..." against os.UserHomeDir() and returns
// a cleaned absolute path. Unsupported "~otheruser" forms and empty paths return an error.
func ExpandUserPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("path is empty")
	}
	if trimmed == "~" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve user home dir: %w", err)
		}
		return filepath.Clean(home), nil
	}
	if strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, "~"+string(filepath.Separator)) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve user home dir: %w", err)
		}
		rest := trimmed[2:]
		return filepath.Clean(filepath.Join(home, rest)), nil
	}
	if strings.HasPrefix(trimmed, "~") {
		return "", fmt.Errorf("unsupported user home expansion: %q", trimmed)
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("resolve absolute path: %w", err)
	}
	return filepath.Clean(abs), nil
}

// ComputeConfigFingerprint computes a deterministic lowercase 64-character SHA-256 hex digest
// over the canonical trimmed fields that determine whether a provider's live verification remains valid.
func ComputeConfigFingerprint(providerID string, settings contracts.ProviderSettings, secretConfigured bool, workspaceDir string) string {
	pid := strings.ToLower(strings.TrimSpace(providerID))
	ws := strings.TrimSpace(workspaceDir)
	if ws == "" {
		ws = DefaultWorkspaceDir
	}
	canonical := fmt.Sprintf(
		"v1\x00%s\x00%s\x00%s\x00%s\x00%s\x00%s\x00%t\x00%s",
		pid,
		strings.TrimSpace(settings.BinaryPath),
		strings.TrimSpace(settings.ClientConfigDir),
		strings.TrimSpace(settings.BaseURL),
		strings.TrimSpace(settings.DefaultModel),
		strings.TrimSpace(settings.EndpointMode),
		secretConfigured,
		ws,
	)
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

// exactForbiddenSystemRoots are roots refused as a workspace directly, while still allowing
// safe user/temp subdirectories such as macOS /var/folders/... from os.TempDir().
var exactForbiddenSystemRoots = map[string]struct{}{
	"/":             {},
	"/var":          {},
	"/private":      {},
	"/private/var":  {},
	"/Volumes":      {},
	"/Library":      {},
	"/Applications": {},
	"/dev":          {},
	"/proc":         {},
	"/sys":          {},
}

// subtreeForbiddenSystemRoots are system roots refused both directly and for any descendant path.
var subtreeForbiddenSystemRoots = []string{
	"/etc",
	"/private/etc",
	"/System",
	"/usr",
	"/bin",
	"/sbin",
	"/var/db",
	"/var/root",
	"/private/var/db",
	"/private/var/root",
}

func isForbiddenSystemPath(p string) bool {
	cleaned := filepath.Clean(p)
	if _, blocked := exactForbiddenSystemRoots[cleaned]; blocked {
		return true
	}
	for _, root := range subtreeForbiddenSystemRoots {
		if cleaned == root || strings.HasPrefix(cleaned, root+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func checkForbiddenWorkspace(resolved string) error {
	if isForbiddenSystemPath(resolved) {
		return fmt.Errorf("%w: %s", ErrForbiddenWorkspacePath, resolved)
	}
	// Also evaluate symlinks on the target or its deepest existing ancestor (e.g., /etc -> /private/etc).
	cur := resolved
	for {
		if canon, err := filepath.EvalSymlinks(cur); err == nil {
			rel, rerr := filepath.Rel(cur, resolved)
			if rerr == nil {
				candidate := canon
				if rel != "." {
					candidate = filepath.Join(canon, rel)
				}
				if isForbiddenSystemPath(candidate) {
					return fmt.Errorf("%w: %s", ErrForbiddenWorkspacePath, resolved)
				}
			}
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return nil
}

// CheckWorkspace expands, validates, optionally creates (mode 0750), and safely write-probes
// the user's prompt workspace directory. Empty paths default to DefaultWorkspaceDir (~/.zoorompt).
func CheckWorkspace(configuredPath string, createIfMissing bool) (contracts.WorkspaceCheckResult, error) {
	trimmed := strings.TrimSpace(configuredPath)
	isDefault := false
	if trimmed == "" {
		trimmed = DefaultWorkspaceDir
		isDefault = true
	} else if trimmed == DefaultWorkspaceDir {
		isDefault = true
	}

	res := contracts.WorkspaceCheckResult{
		ConfiguredPath: trimmed,
		IsDefault:      isDefault,
	}

	resolved, err := ExpandUserPath(trimmed)
	if err != nil {
		res.StatusNote = err.Error()
		return res, err
	}
	res.ResolvedPath = resolved

	if err := checkForbiddenWorkspace(resolved); err != nil {
		res.StatusNote = err.Error()
		return res, err
	}

	info, statErr := os.Stat(resolved)
	if statErr != nil {
		if errors.Is(statErr, os.ErrNotExist) {
			if !createIfMissing {
				res.StatusNote = "workspace directory does not exist yet"
				return res, nil
			}
			if mkErr := os.MkdirAll(resolved, 0o750); mkErr != nil {
				res.StatusNote = fmt.Sprintf("failed to create workspace directory: %v", mkErr)
				return res, mkErr
			}
			res.Exists = true
			res.Created = true
		} else {
			res.StatusNote = fmt.Sprintf("failed to inspect workspace directory: %v", statErr)
			return res, statErr
		}
	} else {
		if !info.IsDir() {
			res.Exists = true
			res.Writable = false
			res.StatusNote = "workspace path exists but is not a directory"
			return res, fmt.Errorf("%w: %s", ErrWorkspaceNotDirectory, resolved)
		}
		res.Exists = true
	}

	probe, probeErr := os.CreateTemp(resolved, ".zoorompt-write-check-*")
	if probeErr != nil {
		res.Writable = false
		res.StatusNote = fmt.Sprintf("workspace directory is not writable: %v", probeErr)
		return res, nil
	}
	probePath := probe.Name()
	_ = probe.Close()
	_ = os.Remove(probePath)

	res.Writable = true
	if res.Created {
		res.StatusNote = "workspace directory created and verified writable"
	} else {
		res.StatusNote = "workspace directory exists and is writable"
	}
	return res, nil
}

// Store provides thread-safe persistence for AgentConfig backed by <dataDir>/agent_config.json
// with mode 0600 (via osx.WriteFileAtomic0600), or pure in-memory storage when dataDir == "".
type Store struct {
	mu      sync.RWMutex
	dataDir string
	clock   func() time.Time
	memCfg  *AgentConfig
}

// NewStore creates a new AgentConfig Store. Passing an empty dataDir uses an isolated in-memory
// backing store (ideal for unit tests). A nil clock defaults to UTC wall time.
func NewStore(dataDir string, clock func() time.Time) *Store {
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	return &Store{
		dataDir: strings.TrimSpace(dataDir),
		clock:   clock,
	}
}

type legacyRunnerConfig struct {
	DefaultRunner   string            `json:"defaultRunner"`
	DefaultModel    string            `json:"defaultModel"`
	DefaultEffort   string            `json:"defaultEffort"`
	BinaryOverrides map[string]string `json:"binaryOverrides"`
}

// Load returns the current normalized AgentConfig. When backed by a dataDir and agent_config.json
// does not yet exist, Load automatically migrates legacy runner_config.json in memory without
// mutating or deleting the legacy file.
func (s *Store) Load() AgentConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadLocked()
}

func (s *Store) loadLocked() AgentConfig {
	if s.dataDir == "" {
		if s.memCfg == nil {
			return DefaultConfig()
		}
		return cloneConfig(*s.memCfg)
	}

	cfgPath := filepath.Join(s.dataDir, ConfigFileName)
	if raw, err := os.ReadFile(cfgPath); err == nil {
		var cfg AgentConfig
		if json.Unmarshal(raw, &cfg) == nil {
			return normalizeConfig(cfg)
		}
	} else if errors.Is(err, os.ErrNotExist) {
		legacyPath := filepath.Join(s.dataDir, LegacyRunnerConfigFileName)
		if legacyRaw, lerr := os.ReadFile(legacyPath); lerr == nil {
			var legacy legacyRunnerConfig
			if json.Unmarshal(legacyRaw, &legacy) == nil {
				return migrateLegacyConfig(legacy)
			}
		}
	}

	return DefaultConfig()
}

// Save normalizes defaults, preserves/prunes verified connection records cleanly against
// provider setting or workspace changes, updates UpdatedAt, and persists atomically with 0600.
func (s *Store) Save(cfg AgentConfig) (AgentConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	prev := s.loadLocked()
	hasPrev := s.hasPersistedLocked()
	incomingVerifiedNil := cfg.VerifiedConnections == nil

	normalized := normalizeConfig(cfg)

	if incomingVerifiedNil {
		// Preserve existing verified records for providers whose settings & workspace did not change.
		preserved := make(map[string]contracts.VerifiedConnectionRecord, len(prev.VerifiedConnections))
		for pid, rec := range prev.VerifiedConnections {
			if !rec.Verified || strings.TrimSpace(rec.ConfigFingerprint) == "" {
				continue
			}
			if prev.WorkspaceDir != normalized.WorkspaceDir {
				continue
			}
			if rec.WorkspaceDir != "" && strings.TrimSpace(rec.WorkspaceDir) != normalized.WorkspaceDir {
				continue
			}
			if prev.Providers[pid] != normalized.Providers[pid] {
				continue
			}
			preserved[pid] = rec
		}
		normalized.VerifiedConnections = preserved
	} else {
		// Clean caller-supplied verified records and prune stale records copied from prev when config changed.
		cleaned := make(map[string]contracts.VerifiedConnectionRecord, len(normalized.VerifiedConnections))
		for pid, rec := range normalized.VerifiedConnections {
			if !rec.Verified || strings.TrimSpace(rec.ConfigFingerprint) == "" {
				continue
			}
			if rec.WorkspaceDir != "" && strings.TrimSpace(rec.WorkspaceDir) != normalized.WorkspaceDir {
				continue
			}
			if hasPrev {
				if prevRec, existed := prev.VerifiedConnections[pid]; existed &&
					prevRec.ConfigFingerprint == rec.ConfigFingerprint &&
					prevRec.VerifiedAt == rec.VerifiedAt {
					if prev.WorkspaceDir != normalized.WorkspaceDir || prev.Providers[pid] != normalized.Providers[pid] {
						continue
					}
				}
			}
			cleaned[pid] = rec
		}
		normalized.VerifiedConnections = cleaned
	}

	normalized.UpdatedAt = s.now().UTC().Format(time.RFC3339Nano)
	if err := s.persistLocked(normalized); err != nil {
		return AgentConfig{}, err
	}
	return cloneConfig(normalized), nil
}

// RecordVerification atomically persists a provider's VerifiedConnectionRecord (or removes it when
// rec.Verified is false) and returns the updated AgentConfig.
func (s *Store) RecordVerification(rec contracts.VerifiedConnectionRecord) (AgentConfig, error) {
	pid := strings.ToLower(strings.TrimSpace(rec.ProviderID))
	if pid == "" {
		return AgentConfig{}, errors.New("providerId is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	cfg := s.loadLocked()
	nowStr := s.now().UTC().Format(time.RFC3339Nano)

	if rec.Verified {
		rec.ProviderID = pid
		if rec.Category != contracts.CategoryClient && rec.Category != contracts.CategoryAPI {
			rec.Category = inferCategoryForProvider(pid)
		}
		rec.VerifiedAt = strings.TrimSpace(rec.VerifiedAt)
		if rec.VerifiedAt == "" {
			rec.VerifiedAt = nowStr
		}
		rec.Model = strings.TrimSpace(rec.Model)
		rec.AnsweredModel = strings.TrimSpace(rec.AnsweredModel)
		rec.Version = strings.TrimSpace(rec.Version)
		rec.ConfigFingerprint = strings.TrimSpace(rec.ConfigFingerprint)
		rec.WorkspaceDir = strings.TrimSpace(rec.WorkspaceDir)
		if rec.WorkspaceDir == "" {
			rec.WorkspaceDir = cfg.WorkspaceDir
		}
		rec.ClientConfigDir = strings.TrimSpace(rec.ClientConfigDir)
		cfg.VerifiedConnections[pid] = rec
	} else {
		delete(cfg.VerifiedConnections, pid)
	}

	cfg.UpdatedAt = nowStr
	if err := s.persistLocked(cfg); err != nil {
		return AgentConfig{}, err
	}
	return cloneConfig(cfg), nil
}

// InvalidateProvider removes any stored VerifiedConnectionRecord for providerID and persists the change.
func (s *Store) InvalidateProvider(providerID string) (AgentConfig, error) {
	pid := strings.ToLower(strings.TrimSpace(providerID))

	s.mu.Lock()
	defer s.mu.Unlock()

	cfg := s.loadLocked()
	if pid != "" {
		delete(cfg.VerifiedConnections, pid)
	}
	cfg.UpdatedAt = s.now().UTC().Format(time.RFC3339Nano)
	if err := s.persistLocked(cfg); err != nil {
		return AgentConfig{}, err
	}
	return cloneConfig(cfg), nil
}

// IsVerified reports whether cfg holds a passing VerifiedConnectionRecord for providerID
// matching currentFingerprint exactly.
func (s *Store) IsVerified(cfg AgentConfig, providerID, currentFingerprint string) (contracts.VerifiedConnectionRecord, bool) {
	return IsVerified(cfg, providerID, currentFingerprint)
}

// IsVerified reports whether cfg holds a passing VerifiedConnectionRecord for providerID
// matching currentFingerprint exactly.
func IsVerified(cfg AgentConfig, providerID, currentFingerprint string) (contracts.VerifiedConnectionRecord, bool) {
	pid := strings.ToLower(strings.TrimSpace(providerID))
	fp := strings.TrimSpace(currentFingerprint)
	if pid == "" || fp == "" || len(cfg.VerifiedConnections) == 0 {
		return contracts.VerifiedConnectionRecord{}, false
	}
	rec, ok := cfg.VerifiedConnections[pid]
	if !ok {
		rec, ok = cfg.VerifiedConnections[strings.TrimSpace(providerID)]
	}
	if !ok || !rec.Verified {
		return contracts.VerifiedConnectionRecord{}, false
	}
	if strings.TrimSpace(rec.ConfigFingerprint) != fp {
		return contracts.VerifiedConnectionRecord{}, false
	}
	return rec, true
}

func (s *Store) now() time.Time {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now().UTC()
}

func (s *Store) hasPersistedLocked() bool {
	if s.dataDir == "" {
		return s.memCfg != nil
	}
	_, err := os.Stat(filepath.Join(s.dataDir, ConfigFileName))
	return err == nil
}

func (s *Store) persistLocked(cfg AgentConfig) error {
	cp := cloneConfig(cfg)
	if s.dataDir == "" {
		s.memCfg = &cp
		return nil
	}
	raw, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal agent config: %w", err)
	}
	raw = append(raw, '\n')
	if err := osx.WriteFileAtomic0600(filepath.Join(s.dataDir, ConfigFileName), raw); err != nil {
		return fmt.Errorf("write agent config: %w", err)
	}
	return nil
}

func migrateLegacyConfig(legacy legacyRunnerConfig) AgentConfig {
	cfg := DefaultConfig()
	if r := strings.ToLower(strings.TrimSpace(legacy.DefaultRunner)); r != "" {
		cfg.DefaultProviderID = r
		cfg.DefaultCategory = inferCategoryForProvider(r)
	}
	if m := strings.TrimSpace(legacy.DefaultModel); m != "" {
		cfg.DefaultModel = m
	} else {
		cfg.DefaultModel = defaultModelForProvider(cfg.DefaultProviderID)
	}
	if e := strings.TrimSpace(legacy.DefaultEffort); e != "" {
		cfg.DefaultEffort = e
	}
	for k, binPath := range legacy.BinaryOverrides {
		nk := strings.ToLower(strings.TrimSpace(k))
		nb := strings.TrimSpace(binPath)
		if nk != "" && nb != "" {
			cfg.Providers[nk] = contracts.ProviderSettings{
				BinaryPath: nb,
			}
		}
	}
	return normalizeConfig(cfg)
}

func normalizeConfig(cfg AgentConfig) AgentConfig {
	def := DefaultConfig()

	cfg.DefaultProviderID = strings.ToLower(strings.TrimSpace(cfg.DefaultProviderID))
	if cfg.DefaultProviderID == "" {
		cfg.DefaultProviderID = def.DefaultProviderID
	}

	if cfg.DefaultCategory != contracts.CategoryClient && cfg.DefaultCategory != contracts.CategoryAPI {
		cfg.DefaultCategory = inferCategoryForProvider(cfg.DefaultProviderID)
	}

	cfg.DefaultModel = strings.TrimSpace(cfg.DefaultModel)
	if cfg.DefaultModel == "" {
		cfg.DefaultModel = defaultModelForProvider(cfg.DefaultProviderID)
	}

	cfg.DefaultEffort = strings.TrimSpace(cfg.DefaultEffort)
	if cfg.DefaultEffort == "" {
		cfg.DefaultEffort = def.DefaultEffort
	}

	cfg.WorkspaceDir = strings.TrimSpace(cfg.WorkspaceDir)
	if cfg.WorkspaceDir == "" {
		cfg.WorkspaceDir = DefaultWorkspaceDir
	}

	providers := make(map[string]contracts.ProviderSettings, len(cfg.Providers))
	for k, ps := range cfg.Providers {
		nk := strings.ToLower(strings.TrimSpace(k))
		if nk == "" {
			continue
		}
		cleaned := contracts.ProviderSettings{
			BinaryPath:      strings.TrimSpace(ps.BinaryPath),
			ClientConfigDir: strings.TrimSpace(ps.ClientConfigDir),
			BaseURL:         strings.TrimSpace(ps.BaseURL),
			DefaultModel:    strings.TrimSpace(ps.DefaultModel),
			EndpointMode:    strings.TrimSpace(ps.EndpointMode),
		}
		if cleaned == (contracts.ProviderSettings{}) {
			continue
		}
		providers[nk] = cleaned
	}
	cfg.Providers = providers

	verified := make(map[string]contracts.VerifiedConnectionRecord, len(cfg.VerifiedConnections))
	for k, rec := range cfg.VerifiedConnections {
		nk := strings.ToLower(strings.TrimSpace(k))
		if nk == "" {
			nk = strings.ToLower(strings.TrimSpace(rec.ProviderID))
		}
		if nk == "" {
			continue
		}
		rec.ProviderID = nk
		if rec.Category != contracts.CategoryClient && rec.Category != contracts.CategoryAPI {
			rec.Category = inferCategoryForProvider(nk)
		}
		rec.VerifiedAt = strings.TrimSpace(rec.VerifiedAt)
		rec.Model = strings.TrimSpace(rec.Model)
		rec.AnsweredModel = strings.TrimSpace(rec.AnsweredModel)
		rec.Version = strings.TrimSpace(rec.Version)
		rec.ConfigFingerprint = strings.TrimSpace(rec.ConfigFingerprint)
		rec.WorkspaceDir = strings.TrimSpace(rec.WorkspaceDir)
		rec.ClientConfigDir = strings.TrimSpace(rec.ClientConfigDir)
		verified[nk] = rec
	}
	cfg.VerifiedConnections = verified
	cfg.UpdatedAt = strings.TrimSpace(cfg.UpdatedAt)
	return cfg
}

func cloneConfig(cfg AgentConfig) AgentConfig {
	out := cfg
	out.Providers = make(map[string]contracts.ProviderSettings, len(cfg.Providers))
	for k, v := range cfg.Providers {
		out.Providers[k] = v
	}
	out.VerifiedConnections = make(map[string]contracts.VerifiedConnectionRecord, len(cfg.VerifiedConnections))
	for k, v := range cfg.VerifiedConnections {
		out.VerifiedConnections[k] = v
	}
	return out
}

func inferCategoryForProvider(providerID string) contracts.Category {
	switch strings.ToLower(strings.TrimSpace(providerID)) {
	case "claudeapi", "anthropic", "openai", "ollama", "huggingface":
		return contracts.CategoryAPI
	default:
		return contracts.CategoryClient
	}
}

func defaultModelForProvider(providerID string) string {
	switch strings.ToLower(strings.TrimSpace(providerID)) {
	case "claudecode":
		return "sonnet"
	case "antigravity":
		return "gemini-2.5-pro"
	case "codex":
		return "o4-mini"
	case "claudeapi", "anthropic":
		return "claude-sonnet-4-6"
	case "openai":
		return "gpt-4.1"
	case "huggingface":
		return "Qwen/Qwen2.5-72B-Instruct"
	case "ollama":
		return ""
	default:
		return "sonnet"
	}
}
