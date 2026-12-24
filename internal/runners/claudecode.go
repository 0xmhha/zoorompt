package runners

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/capture"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

var _ DirectModelClient = (*ClaudeCodeRunner)(nil)

// ClaudeBuiltinBaseline holds the Spike A empirically verified Claude Code CLI bundled skills
// and plugins baseline (docs/specs/02-design.md §5.2, updated 2026-12-24 for Claude Code 2.1.357).
type ClaudeBuiltinBaseline struct {
	CLIVersion string   `json:"cliVersion"`
	Skills     []string `json:"skills"`
	Plugins    []string `json:"plugins"`
}

// DefaultClaudeBuiltinBaseline returns fresh slice copies of the Claude Code 2.1.354..2.1.357
// built-in bundled skills (28) and built-in cc-plugin-* entries (14) so real isolated Claude Code
// runs do not false-positive isolation_unexpected_skill/plugin while rogue user skills still fail
// as env_failed (F-05, 02-design.md §5.2).
func DefaultClaudeBuiltinBaseline() ClaudeBuiltinBaseline {
	return ClaudeBuiltinBaseline{
		CLIVersion: "2.1.357",
		Skills: []string{
			"batch",
			"claude-api",
			"claude-approvals",
			"code-review",
			"dataviz",
			"debug",
			"deep-research",
			"design-sync",
			"doctor",
			"eval-builder",
			"fewer-permission-prompts",
			"init",
			"keybindings-help",
			"loop",
			"plugin-authoring",
			"pr-comments",
			"release-notes",
			"remember",
			"review",
			"run",
			"run-skill-generator",
			"schedule",
			"security-review",
			"simplify",
			"skillify",
			"update-config",
			"verify",
			"workflow-authoring",
		},
		Plugins: []string{
			"cc-plugin-agents-md",
			"cc-plugin-builtin",
			"cc-plugin-claude-api",
			"cc-plugin-code-review",
			"cc-plugin-dataviz",
			"cc-plugin-deep-research",
			"cc-plugin-flag",
			"cc-plugin-flag-gate",
			"cc-plugin-plugin-authoring",
			"cc-plugin-pr-review",
			"cc-plugin-privacy",
			"cc-plugin-security-review",
			"cc-plugin-telemetry",
			"cc-plugin-verbs",
		},
	}
}

// ClaudeCodeConfig configures ClaudeCodeRunner (F-05..F-08, F-35, D-09, D-18, RT-04).
type ClaudeCodeConfig struct {
	BinaryPath       string                 // defaults to ResolveBinaryPath("claude", ""); tests inject controlled mock scripts
	APIKeyHelper     string                 // optional default apiKeyHelper command/path for auth_mode=api_key_helper (D-09)
	BuiltinBaseline  *ClaudeBuiltinBaseline // optional Spike A baseline override; defaults to DefaultClaudeBuiltinBaseline()
	IsolateOAuthHome bool                   // when true, forces HOME=<slot>/home even for auth_mode=oauth
	Store            *store.Store           // optional; persists CAS blobs when non-nil
	Gate             *egress.Gate           // required; enforces Row 1/2 egress & audit before spawn
	Secrets          *secrets.Store         // required for controlled mode api_key check (D-09)
	Proxy            *capture.Proxy         // optional; registers 127.0.0.1 per-run route & D-18 key swap
	UpstreamBaseURL  string                 // defaults to capture.AnthropicUpstreamBaseURL; overridable in tests
	DefaultTimeout   time.Duration          // defaults to 5m
	OSVersion        string                 // defaults to CurrentOSVersion()
}

// ClaudeCodeRunner executes Claude Code CLI (`claude -p`) inside an isolated slot with
// empty inherited env, Capture Proxy outbound Keychain key swap (D-18, RT-04),
// strict D-09 controlled API-key enforcement, DirectModelClient zero-tool completion,
// and Spike A/E support.
type ClaudeCodeRunner struct {
	cfg        ClaudeCodeConfig
	mu         sync.RWMutex
	binaryPath string
}

// NewClaudeCodeRunner constructs a ClaudeCodeRunner with defaults applied.
func NewClaudeCodeRunner(cfg ClaudeCodeConfig) *ClaudeCodeRunner {
	resolved := ResolveBinaryPath("claude", cfg.BinaryPath)
	cfg.BinaryPath = resolved
	if cfg.DefaultTimeout <= 0 {
		cfg.DefaultTimeout = defaultRunTimeout
	}
	if strings.TrimSpace(cfg.OSVersion) == "" {
		cfg.OSVersion = CurrentOSVersion()
	}
	return &ClaudeCodeRunner{
		cfg:        cfg,
		binaryPath: resolved,
	}
}

// SetBinaryPath updates the Claude Code CLI executable path override in a thread-safe manner.
func (r *ClaudeCodeRunner) SetBinaryPath(path string) {
	resolved := ResolveBinaryPath("claude", path)
	r.mu.Lock()
	r.binaryPath = resolved
	r.mu.Unlock()
}

// ResolvedPath returns the currently resolved executable path for Claude Code CLI.
func (r *ClaudeCodeRunner) ResolvedPath() string {
	r.mu.RLock()
	p := r.binaryPath
	r.mu.RUnlock()
	if strings.TrimSpace(p) == "" {
		return ResolveBinaryPath("claude", "")
	}
	return p
}

func (r *ClaudeCodeRunner) Name() string { return RunnerClaudeCode }

func (r *ClaudeCodeRunner) Capabilities() Capabilities {
	return Capabilities{
		ReplaceSystemPrompt: true,
		CaptureSystemPrompt: true,
		CaptureFullContext:  true,
		NoPersistence:       true,
		ReportsModel:        true,
		ReportsCost:         true,
		ReportsLoaded:       true,
		LocalLoopbackOnly:   false,
		SkillInstall:        SkillInstallPluginDir,
	}
}

// Version probes `<BinaryPath> --version` in a minimal PATH-only environment.
func (r *ClaudeCodeRunner) Version(ctx context.Context) (string, error) {
	return probeCLIVersion(ctx, r.ResolvedPath(), "--version")
}

// Prepare validates D-09 controlled API-key requirements, prepares the isolated slot,
// materializes prompt/plugin files and MCP config, and computes the environment fingerprint (F-08).
func (r *ClaudeCodeRunner) Prepare(ctx context.Context, spec RunSpec) (Prepared, error) {
	if len(spec.MockTools) > 0 {
		return Prepared{}, fmt.Errorf("%w: mocked tool replay is supported only by claudeapi controlled runner (F-39)", ErrInvalidSpec)
	}

	mode := strings.ToLower(strings.TrimSpace(spec.Mode))
	if mode == "" {
		mode = ModeHarness
	}
	if mode != ModeHarness && mode != ModeControlled {
		return Prepared{}, fmt.Errorf("%w: %q", ErrUnsupportedMode, spec.Mode)
	}
	spec.Mode = mode

	authMode := strings.ToLower(strings.TrimSpace(spec.AuthMode))
	apiKeyHelper := r.resolveAPIKeyHelper(spec)
	switch mode {
	case ModeControlled:
		// D-09: controlled mode (--bare) MUST have api_key (with configured Keychain key)
		// or api_key_helper (with configured non-empty helper path/command). NEVER silently drop --bare!
		if authMode == "" {
			authMode = AuthModeAPIKey
		}
		switch authMode {
		case AuthModeAPIKey:
			if !r.hasConfiguredAPIKey(ctx) {
				return Prepared{}, ErrAPIKeyRequiredForControlled
			}
		case AuthModeAPIKeyHelper:
			if apiKeyHelper == "" {
				return Prepared{}, fmt.Errorf("%w: apiKeyHelper is required when auth_mode is %q", ErrAPIKeyRequiredForControlled, AuthModeAPIKeyHelper)
			}
		default:
			return Prepared{}, fmt.Errorf("%w: auth_mode %q is not permitted in controlled mode", ErrAPIKeyRequiredForControlled, authMode)
		}

	case ModeHarness:
		if authMode == "" {
			authMode = AuthModeOAuth
		}
		switch authMode {
		case AuthModeOAuth, AuthModeAPIKeyHelper:
			// OAuth uses subscription auth; api_key_helper provides its own header via settings.json.
		case AuthModeAPIKey:
			if !r.hasConfiguredAPIKey(ctx) {
				return Prepared{}, fmt.Errorf("%w: %s", ErrProviderKeyMissing, secrets.AnthropicAPIKey)
			}
		default:
			return Prepared{}, fmt.Errorf("%w: unsupported auth_mode %q for claudecode harness mode", ErrInvalidSpec, authMode)
		}
	}
	spec.AuthMode = authMode

	if authMode == AuthModeAPIKeyHelper && apiKeyHelper != "" {
		if err := validateAPIKeyHelper(apiKeyHelper); err != nil {
			return Prepared{}, err
		}
	}

	if strings.TrimSpace(spec.RunID) == "" {
		spec.RunID = store.NewULID()
	}

	slot, err := PrepareSlot(spec.SlotDir, spec.InputFiles)
	if err != nil {
		return Prepared{}, err
	}

	excluded := append([]string(nil), slot.ExcludedPrivate...)

	// Materialize minimal isolated settings.json inside slot-k/home/.claude/settings.json when api_key_helper is configured (D-09).
	var settingsFile string
	if authMode == AuthModeAPIKeyHelper && apiKeyHelper != "" {
		settingsBytes, err := json.Marshal(struct {
			APIKeyHelper string `json:"apiKeyHelper"`
		}{APIKeyHelper: apiKeyHelper})
		if err != nil {
			return Prepared{}, fmt.Errorf("marshal apiKeyHelper settings: %w", err)
		}
		settingsFile = filepath.Join(slot.HomeDir, ".claude", "settings.json")
		if err := osx.WriteFileAtomic0600(settingsFile, append(settingsBytes, '\n')); err != nil {
			return Prepared{}, fmt.Errorf("write apiKeyHelper settings.json: %w", err)
		}
	}

	// Materialize plugin/skill or plain-prompt files for Claude Code.
	// - Full plugin (has .claude-plugin/plugin.json or plugin.json): materialize directly into <slot>/plugin/.
	// - Bare SKILL.md (with or without YAML frontmatter, no plugin manifest): auto-wrap into
	//   <slot>/plugin/.claude-plugin/plugin.json + <slot>/plugin/skills/<skillName>/SKILL.md so --plugin-dir loads it cleanly.
	// - Plain prompt files (no plugin manifest, no SKILL.md) or harness SystemPrompt: write
	//   <slot>/append-system-prompt.txt and pass --append-system-prompt-file in harness mode.
	pluginDir := strings.TrimSpace(spec.PromptDir)
	var appendSysPromptFile string
	var plainPromptText string

	if pluginDir != "" {
		// If PromptDir is a bare skill folder without a plugin manifest, auto-wrap into <slot>/plugin/.
		if !dirHasClaudePluginManifest(pluginDir) && dirHasRootSkillMD(pluginDir) {
			wrappedDir := filepath.Join(slot.SlotDir, "plugin")
			pExcl, err := wrapClaudeSkillDir(pluginDir, wrappedDir, spec.PromptVersionID)
			if err != nil {
				return Prepared{}, fmt.Errorf("wrap prompt dir skill: %w", err)
			}
			excluded = append(excluded, pExcl...)
			pluginDir = wrappedDir
		}
	} else if len(spec.PromptFiles) > 0 {
		switch {
		case promptFilesHaveClaudeManifest(spec.PromptFiles):
			pluginDir = filepath.Join(slot.SlotDir, "plugin")
			if err := os.MkdirAll(pluginDir, 0o700); err != nil {
				return Prepared{}, fmt.Errorf("create plugin dir: %w", err)
			}
			pExcl, err := writeContainedFiles(pluginDir, spec.PromptFiles)
			if err != nil {
				return Prepared{}, fmt.Errorf("materialize prompt files: %w", err)
			}
			excluded = append(excluded, pExcl...)

		case promptFilesHaveRootSkillMD(spec.PromptFiles):
			pluginDir = filepath.Join(slot.SlotDir, "plugin")
			pExcl, err := wrapClaudeSkillFiles(spec.PromptFiles, pluginDir, spec.PromptVersionID)
			if err != nil {
				return Prepared{}, fmt.Errorf("materialize wrapped skill plugin: %w", err)
			}
			excluded = append(excluded, pExcl...)
			if !rootSkillHasFrontmatter(spec.PromptFiles) {
				// Bare SKILL.md without YAML frontmatter is authored as a plain prompt —
				// also pass --append-system-prompt-file so the model obeys it immediately on turn 1.
				plainPromptText = collectPlainPromptFilesText(spec.PromptFiles)
			}

		default:
			// Plain prompt file(s) without plugin manifest or SKILL.md (e.g. prompt.md).
			plainPromptText = collectPlainPromptFilesText(spec.PromptFiles)
		}
	}

	// Write controlled-mode system prompt file (--system-prompt-file) or harness-mode
	// append system prompt file (--append-system-prompt-file).
	var sysPromptFile string
	if mode == ModeControlled {
		sysPrompt := resolveSystemPromptText(spec)
		sysPromptFile = filepath.Join(slot.SlotDir, "system-prompt.txt")
		if err := osx.WriteFileAtomic0600(sysPromptFile, []byte(sysPrompt)); err != nil {
			return Prepared{}, fmt.Errorf("write system prompt file: %w", err)
		}
	} else if mode == ModeHarness {
		combined := combineHarnessAppendPrompt(spec.SystemPrompt, plainPromptText)
		if combined != "" {
			appendSysPromptFile = filepath.Join(slot.SlotDir, "append-system-prompt.txt")
			if err := osx.WriteFileAtomic0600(appendSysPromptFile, []byte(combined)); err != nil {
				return Prepared{}, fmt.Errorf("write append system prompt file: %w", err)
			}
		}
	}

	// Always write explicit MCP config for --strict-mcp-config (02-design.md §5.2).
	mcpBytes := spec.MCPConfigJSON
	if len(bytes.TrimSpace(mcpBytes)) == 0 {
		mcpBytes = []byte(`{"mcpServers":{}}`)
	}
	mcpConfigFile := filepath.Join(slot.SlotDir, "mcp-config.json")
	if err := osx.WriteFileAtomic0600(mcpConfigFile, mcpBytes); err != nil {
		return Prepared{}, fmt.Errorf("write mcp-config file: %w", err)
	}

	// Build isolation allow-list (F-05, Spike A built-in baseline).
	allowList := buildClaudeCodeAllowList(
		spec.AllowList,
		slot.WorkDir,
		spec.DeclaredMCPs,
		r.builtinBaseline(),
		spec.ExcludeBuiltinBaseline,
		spec.PromptFiles,
		pluginDir,
	)

	runnerVer, err := r.Version(ctx)
	if err != nil {
		return Prepared{}, fmt.Errorf("detect claude version: %w", err)
	}

	settingsHash := ComputeSettingsHash(map[string]any{
		"mcp_config_hash":    store.HashBytes(mcpBytes),
		"disable_slash_cmds": spec.DisableSlashCmds,
		"permission_mode":    "dontAsk",
		"permission_prompts": "none",
		"setting_sources":    "",
		"strict_mcp_config":  true,
		"no_chrome":          true,
		"no_persistence":     true,
		"has_api_key_helper": settingsFile != "",
	}, false)

	env := store.Environment{
		Runner:        RunnerClaudeCode,
		RunnerVersion: runnerVer,
		Mode:          mode,
		AuthMode:      authMode,
		Model:         spec.Model,
		Effort:        spec.Effort,
		Tools:         CanonicalToolsString(spec.AllowedTools),
		SettingsHash:  settingsHash,
		AllowListHash: trace.HashAllowList(*allowList),
		OS:            r.cfg.OSVersion,
	}
	env.ID = ComputeEnvironmentFingerprint(env)

	return Prepared{
		RunID:                  spec.RunID,
		RunnerName:             RunnerClaudeCode,
		Slot:                   spec.Slot,
		SlotDir:                slot.SlotDir,
		HomeDir:                slot.HomeDir,
		WorkDir:                slot.WorkDir,
		TmpDir:                 slot.TmpDir,
		PluginDir:              pluginDir,
		SystemPromptFile:       sysPromptFile,
		AppendSystemPromptFile: appendSysPromptFile,
		MCPConfigFile:          mcpConfigFile,
		SettingsFile:           settingsFile,
		Spec:                   spec,
		ExcludedPrivate:        dedupSortedStrings(excluded),
		AllowList:              allowList,
		Environment:            env,
		PreparedAt:             time.Now().UTC(),
	}, nil
}

// BuildArgs constructs the exact deterministic CLI argument vector per 02-design.md §5.2 and Spike E.
func (r *ClaudeCodeRunner) BuildArgs(p Prepared) []string {
	isMultiTurn := isMultiTurnScenario(p.Spec)
	args := make([]string, 0, 28)

	if isMultiTurn {
		// Spike E: unmocked multi-turn via --input-format stream-json --output-format stream-json.
		args = append(args, "-p", "--input-format", "stream-json")
	} else {
		msg := primaryMessage(p.Spec)
		args = append(args, "-p", msg)
	}

	args = append(args, "--output-format", "stream-json", "--verbose")

	if strings.TrimSpace(p.Spec.Model) != "" {
		// F-07: ALWAYS pass explicit --model and NEVER --fallback-model.
		args = append(args, "--model", p.Spec.Model)
	}
	if strings.TrimSpace(p.Spec.Effort) != "" {
		args = append(args, "--effort", p.Spec.Effort)
	}
	if p.PluginDir != "" {
		args = append(args, "--plugin-dir", p.PluginDir)
	}

	args = append(args,
		"--setting-sources", "",
		"--strict-mcp-config",
		"--mcp-config", p.MCPConfigFile,
		"--no-session-persistence",
		"--no-chrome",
		"--permission-mode", "dontAsk",
		"--permission-prompts", "none",
	)
	if strings.TrimSpace(p.SettingsFile) != "" {
		args = append(args, "--settings", p.SettingsFile)
	}

	if len(p.Spec.AllowedTools) > 0 {
		args = append(args, "--allowedTools", strings.Join(p.Spec.AllowedTools, ","))
	}
	if p.Spec.MaxBudgetUSD > 0 {
		args = append(args, "--max-budget-usd", fmt.Sprintf("%.4f", p.Spec.MaxBudgetUSD))
	}
	if p.Spec.Mode == ModeControlled {
		args = append(args, "--bare", "--system-prompt-file", p.SystemPromptFile)
		if p.Spec.DisableSlashCmds {
			args = append(args, "--disable-slash-commands")
		}
	} else if strings.TrimSpace(p.AppendSystemPromptFile) != "" {
		args = append(args, "--append-system-prompt-file", p.AppendSystemPromptFile)
	}

	return args
}

// BuildEnv constructs a strictly empty-base child environment (ZERO inheritance from parent process,
// D-18, RT-04). When auth_mode is api_key, ONLY an ephemeral dummy API key is placed in cmd.Env;
// the real Keychain key is NEVER exposed to the child CLI.
// When auth_mode is oauth (and IsolateOAuthHome is false) and the system user home has Claude OAuth
// credentials (.claude.json or .claude/), real HOME + USER are passed so macOS Keychain lookup succeeds
// while --setting-sources "", --strict-mcp-config, --no-session-persistence, --no-chrome, and cwd=<slot>/work
// keep skills/plugins/MCP/memory strictly isolated.
func (r *ClaudeCodeRunner) BuildEnv(p Prepared, proxyBaseURL string) []string {
	var env []string
	if p.Spec.AuthMode == AuthModeOAuth && !r.cfg.IsolateOAuthHome {
		if realHome, ok := detectSystemClaudeOAuthHome(); ok {
			env = []string{
				"PATH=" + safeDefaultPATH(),
				"HOME=" + realHome,
				"TMPDIR=" + p.TmpDir,
				"DISABLE_TELEMETRY=1",
				"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
			}
			if user := strings.TrimSpace(os.Getenv("USER")); user != "" {
				env = append(env, "USER="+user)
			}
			if proxyBaseURL != "" {
				env = append(env, "ANTHROPIC_BASE_URL="+proxyBaseURL)
			}
			return env
		}
	}
	env = []string{
		"PATH=" + safeDefaultPATH(),
		"HOME=" + p.HomeDir,
		"CLAUDE_CONFIG_DIR=" + filepath.Join(p.HomeDir, ".claude"),
		"TMPDIR=" + p.TmpDir,
		"DISABLE_TELEMETRY=1",
		"CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
	}
	if proxyBaseURL != "" {
		env = append(env, "ANTHROPIC_BASE_URL="+proxyBaseURL)
	}
	if p.Spec.AuthMode == AuthModeAPIKey {
		// D-18 / RT-04: child receives ONLY an ephemeral dummy token, NEVER the real Keychain secret.
		env = append(env, "ANTHROPIC_API_KEY="+capture.GenerateDummyAPIKey(capture.ProviderAnthropic))
	}
	return env
}

func detectSystemClaudeOAuthHome() (string, bool) {
	realHome, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(realHome) == "" {
		return "", false
	}
	if _, err := os.Stat(filepath.Join(realHome, ".claude.json")); err == nil {
		return realHome, true
	}
	if _, err := os.Stat(filepath.Join(realHome, ".claude")); err == nil {
		return realHome, true
	}
	return "", false
}

// Run authorizes egress (Row 1/2), registers the per-run capture proxy route (D-18),
// spawns the isolated Claude Code process in its own process group (INF-04),
// normalizes the stream-json output, checks F-05 isolation & F-07 answering model,
// deletes private/ unread before collecting files (F-10), and persists CAS blobs.
func (r *ClaudeCodeRunner) Run(ctx context.Context, p Prepared, sink EventSink) (RunResult, error) {
	if sink == nil {
		sink = NopEventSink{}
	}
	if r.cfg.Gate == nil {
		return RunResult{}, fmt.Errorf("%w: egress gate is required", ErrInvalidSpec)
	}
	// Defense-in-depth D-09 re-check on Run in case a caller constructed Prepared directly.
	if p.Spec.Mode == ModeControlled {
		switch p.Spec.AuthMode {
		case AuthModeAPIKey:
			if !r.hasConfiguredAPIKey(ctx) {
				return RunResult{}, ErrAPIKeyRequiredForControlled
			}
		case AuthModeAPIKeyHelper:
			if r.resolveAPIKeyHelper(p.Spec) == "" && strings.TrimSpace(p.SettingsFile) == "" {
				return RunResult{}, fmt.Errorf("%w: apiKeyHelper is required when auth_mode is %q", ErrAPIKeyRequiredForControlled, AuthModeAPIKeyHelper)
			}
		default:
			return RunResult{}, ErrAPIKeyRequiredForControlled
		}
	}

	dataClass := resolveRunDataClass(p.Spec.DataClass)
	actor := p.Spec.Actor
	if actor == "" {
		actor = "host"
	}
	target := p.Spec.Target
	if target == "" {
		target = "run:" + p.RunID
	}

	// Row 1 / Row 2 egress authorization + INF-15 secret scan BEFORE spawning child CLI (N-01).
	scanPayload := buildRunScanPayload(p.Spec)
	if _, err := r.cfg.Gate.Prepare(ctx, egress.Request{
		Actor:            actor,
		Target:           target,
		Destination:      "model_provider:anthropic",
		DestKind:         egress.DestModelProvider,
		Purpose:          egress.PurposeRun,
		DataClass:        dataClass,
		TriggeredByEvent: p.Spec.TriggeredByEvent,
		ContentType:      "text/plain",
	}, scanPayload); err != nil {
		return RunResult{}, err
	}

	// Register per-run 256-bit secret route on Capture Proxy if configured (F-06, F-47, D-18).
	var proxyBaseURL string
	proxyRegistered := false
	if r.cfg.Proxy != nil {
		var apiKeySlot secrets.Key
		if p.Spec.AuthMode == AuthModeAPIKey {
			apiKeySlot = secrets.AnthropicAPIKey
		}
		baseURL, err := r.cfg.Proxy.RegisterRun(capture.RunProxyRegistration{
			RunID:           p.RunID,
			Provider:        capture.ProviderAnthropic,
			UpstreamBaseURL: r.cfg.UpstreamBaseURL,
			AuthMode:        p.Spec.AuthMode,
			APIKeySlot:      apiKeySlot,
			DataClass:       dataClass,
			ExcludedPrivate: p.ExcludedPrivate,
			Sink:            sink.OnContextTurn,
		})
		if err != nil {
			return RunResult{}, fmt.Errorf("register capture proxy run: %w", err)
		}
		proxyBaseURL = baseURL
		proxyRegistered = true
		defer func() {
			if proxyRegistered {
				_, _, _ = r.cfg.Proxy.UnregisterRun(p.RunID)
			}
		}()
	}

	args := r.BuildArgs(p)
	env := r.BuildEnv(p, proxyBaseURL)

	var stdinData []byte
	if isMultiTurnScenario(p.Spec) {
		stdinData = buildClaudeStreamJSONInput(p.Spec.ScenarioTurns)
	}

	timeout := p.Spec.Timeout
	if timeout <= 0 {
		timeout = r.cfg.DefaultTimeout
	}

	start := time.Now()
	execRes, execErr := executeIsolatedCommand(ctx, timeout, r.ResolvedPath(), args, p.WorkDir, env, stdinData, sink)
	elapsedMS := time.Since(start).Milliseconds()

	// Unregister capture proxy immediately once child exits to revoke 256-bit secret and gather context turns.
	var contextTurns []store.RunContextTurn
	var sysPromptHash, toolsHash string
	if proxyRegistered {
		contextTurns, sysPromptHash, toolsHash = r.cfg.Proxy.UnregisterRun(p.RunID)
		proxyRegistered = false
	}

	// Collect written files AFTER physically deleting private/ unread (F-10, N-12).
	writtenFiles, postExcluded, _ := CollectWorkdirFiles(p.WorkDir)
	allExcluded := dedupSortedStrings(append(append([]string(nil), p.ExcludedPrivate...), postExcluded...))

	norm, normErr := trace.NormalizeClaudeStream(execRes.Stdout, p.Spec.AllowedCommands, p.AllowList)
	if normErr != nil {
		norm = trace.NormalizedTrace{
			CleanedTraceJSON: []byte("[]"),
			Steps:            []store.TraceStep{},
			StepDetails:      map[int][]byte{},
			BehaviourEvents:  []store.BehaviourEvent{},
			AnsweredModels:   []string{},
			EnvFailureReason: "trace_parse_error:" + normErr.Error(),
		}
	}

	// Re-run ClassifyEnvFailure with process exit / timeout signals (F-12).
	processCrashed := execRes.ExitCode != 0 && !execRes.Cancelled && !execRes.TimedOut
	envReason := trace.ClassifyEnvFailure(norm, trace.EnvFailureOptions{
		RunFailed:       execRes.ExitCode != 0 || norm.StreamIsError,
		TimedOut:        execRes.TimedOut,
		ProcessCrashed:  processCrashed,
		ErrorMessage:    strings.TrimSpace(string(execRes.Stderr)),
		AllowedCommands: p.Spec.AllowedCommands,
		AllowList:       p.AllowList,
	})

	// Emit normalized visual timeline steps to write-only EventSink (F-40).
	for _, step := range norm.Steps {
		sink.OnTraceStep(step)
	}

	// Verify answering models match spec.Model (F-07).
	modelMismatch := verifyAnsweredModels(p.Spec.Model, norm.AnsweredModels)

	contextStatus := ContextCaptureUnknown
	if len(contextTurns) > 0 && sysPromptHash != "" {
		contextStatus = ContextCaptureFull
	} else if len(contextTurns) > 0 {
		contextStatus = ContextCapturePartial
	}

	durationMS := norm.DurationMS
	if durationMS <= 0 {
		durationMS = elapsedMS
	}

	costUSD := norm.TotalCostUSD
	costSource := CostSourceReported
	if costUSD <= 0 && (norm.TokensIn > 0 || norm.TokensOut > 0) {
		costUSD = EstimateCostWithCacheUSD(p.Spec.Model, norm.TokensIn, norm.TokensCached, norm.TokensOut)
		costSource = CostSourcePriceTable
	}

	status := StatusPassed
	var resultErr error
	switch {
	case execRes.Cancelled:
		status = StatusCancelled
		resultErr = context.Canceled
	case envReason != "":
		status = StatusEnvFailed
	case modelMismatch:
		status = StatusFailed
		resultErr = fmt.Errorf("%w: requested %q, answered %v", ErrModelMismatch, p.Spec.Model, norm.AnsweredModels)
	case execErr != nil || execRes.ExitCode != 0 || norm.StreamIsError:
		status = StatusFailed
		resultErr = execErr
	}

	// Update environment runner version if system/init reported a more specific version.
	finalEnv := p.Environment
	if norm.LoadedList.ClaudeCodeVersion != "" && finalEnv.RunnerVersion == "" {
		finalEnv.RunnerVersion = norm.LoadedList.ClaudeCodeVersion
		finalEnv.ID = ComputeEnvironmentFingerprint(finalEnv)
	}

	res := RunResult{
		RunID:                p.RunID,
		Status:               status,
		ExitCode:             execRes.ExitCode,
		EnvFailureReason:     envReason,
		ModelMismatch:        modelMismatch,
		RequestedModel:       p.Spec.Model,
		AnsweredModels:       norm.AnsweredModels,
		FinalReply:           norm.FinalReply,
		WrittenFiles:         writtenFiles,
		ExcludedPrivate:      allExcluded,
		RawTrace:             execRes.Stdout,
		CleanedTrace:         norm.CleanedTraceJSON,
		Stderr:               execRes.Stderr,
		LoadedList:           norm.LoadedList,
		Steps:                norm.Steps,
		BehaviourEvents:      norm.BehaviourEvents,
		ContextTurns:         contextTurns,
		ContextCaptureStatus: contextStatus,
		SystemPromptHash:     sysPromptHash,
		ToolsHash:            toolsHash,
		CostUSD:              costUSD,
		CostSource:           costSource,
		TokensIn:             norm.TokensIn,
		TokensCached:         norm.TokensCached,
		TokensOut:            norm.TokensOut,
		DurationMS:           durationMS,
		NumTurns:             norm.NumTurns,
		Environment:          finalEnv,
		Err:                  resultErr,
	}

	persistRunArtifacts(r.cfg.Store, &res, norm.StepDetails)
	return res, nil
}

// Complete implements DirectModelClient using zero-tool Claude Code CLI execution (`--tools ""`)
// with OAuth (zero API keys required) and strict egress.Gate.Prepare enforcement before spawn (N-01, N-11).
func (r *ClaudeCodeRunner) Complete(ctx context.Context, req DirectRequest) (DirectResponse, error) {
	userPrompt := renderDirectUserPrompt(req)
	if userPrompt == "" {
		return DirectResponse{}, fmt.Errorf("%w: userPrompt or messages required", ErrInvalidSpec)
	}

	systemPrompt, userPrompt, err := authorizeDirectCLIRequest(ctx, r.cfg.Gate, "model_provider:anthropic", req, userPrompt)
	if err != nil {
		return DirectResponse{}, err
	}

	tmpBase, err := os.MkdirTemp("", "zoorompt-cc-direct-*")
	if err != nil {
		return DirectResponse{}, fmt.Errorf("create temp dir for claudecode direct completion: %w", err)
	}
	defer os.RemoveAll(tmpBase)

	slot, err := PrepareSlot(filepath.Join(tmpBase, "slot"), nil)
	if err != nil {
		return DirectResponse{}, err
	}

	mcpConfigFile := filepath.Join(slot.SlotDir, "mcp-config.json")
	if err := osx.WriteFileAtomic0600(mcpConfigFile, []byte(`{"mcpServers":{}}`)); err != nil {
		return DirectResponse{}, fmt.Errorf("write empty mcp-config: %w", err)
	}

	var appendSysFile string
	if strings.TrimSpace(systemPrompt) != "" {
		appendSysFile = filepath.Join(slot.SlotDir, "append-system-prompt.txt")
		if err := osx.WriteFileAtomic0600(appendSysFile, []byte(systemPrompt)); err != nil {
			return DirectResponse{}, fmt.Errorf("write append system prompt: %w", err)
		}
	}

	args := []string{
		"-p", userPrompt,
		"--tools", "",
		"--output-format", "stream-json",
		"--verbose",
	}
	if model := strings.TrimSpace(req.Model); model != "" {
		args = append(args, "--model", model)
	}
	if effort := strings.TrimSpace(req.Effort); effort != "" {
		args = append(args, "--effort", effort)
	}
	if appendSysFile != "" {
		args = append(args, "--append-system-prompt-file", appendSysFile)
	}
	args = append(args,
		"--setting-sources", "",
		"--strict-mcp-config",
		"--mcp-config", mcpConfigFile,
		"--no-session-persistence",
		"--no-chrome",
		"--permission-mode", "dontAsk",
		"--permission-prompts", "none",
	)
	if req.MaxCostUSD > 0 {
		args = append(args, "--max-budget-usd", fmt.Sprintf("%.4f", req.MaxCostUSD))
	}

	env := r.BuildEnv(Prepared{
		HomeDir: slot.HomeDir,
		TmpDir:  slot.TmpDir,
		Spec: RunSpec{
			Mode:     ModeHarness,
			AuthMode: AuthModeOAuth,
		},
	}, "")

	start := time.Now()
	execRes, execErr := executeIsolatedCommand(ctx, r.cfg.DefaultTimeout, r.ResolvedPath(), args, slot.WorkDir, env, nil, nil)
	elapsedMS := time.Since(start).Milliseconds()

	norm, normErr := trace.NormalizeClaudeStream(execRes.Stdout, nil, nil)
	if execRes.Cancelled {
		return DirectResponse{}, context.Canceled
	}
	if execRes.TimedOut {
		return DirectResponse{}, context.DeadlineExceeded
	}
	if execErr != nil || execRes.ExitCode != 0 || (normErr == nil && norm.StreamIsError) {
		detail := strings.TrimSpace(norm.FinalReply)
		if detail == "" {
			detail = strings.TrimSpace(string(execRes.Stderr))
		}
		if detail == "" && execErr != nil {
			detail = execErr.Error()
		}
		return DirectResponse{}, fmt.Errorf("claudecode direct completion failed (exit %d): %s", execRes.ExitCode, detail)
	}
	if normErr != nil {
		return DirectResponse{}, fmt.Errorf("normalize claudecode direct response: %w", normErr)
	}

	answered := strings.TrimSpace(req.Model)
	if len(norm.AnsweredModels) > 0 && strings.TrimSpace(norm.AnsweredModels[0]) != "" {
		answered = strings.TrimSpace(norm.AnsweredModels[0])
	} else if strings.TrimSpace(norm.LoadedList.Model) != "" {
		answered = strings.TrimSpace(norm.LoadedList.Model)
	}

	costUSD := norm.TotalCostUSD
	costSource := CostSourceReported
	if costUSD <= 0 && (norm.TokensIn > 0 || norm.TokensOut > 0) {
		costUSD = EstimateCostWithCacheUSD(answered, norm.TokensIn, norm.TokensCached, norm.TokensOut)
		costSource = CostSourcePriceTable
	}

	durMS := norm.DurationMS
	if durMS <= 0 {
		durMS = elapsedMS
	}

	return DirectResponse{
		Text:          norm.FinalReply,
		AnsweredModel: answered,
		TokensIn:      norm.TokensIn,
		TokensCached:  norm.TokensCached,
		TokensOut:     norm.TokensOut,
		CostUSD:       costUSD,
		CostSource:    costSource,
		DurationMS:    durMS,
		StopReason:    "end_turn",
	}, nil
}

func (r *ClaudeCodeRunner) hasConfiguredAPIKey(ctx context.Context) bool {
	if r.cfg.Secrets == nil {
		return false
	}
	val, err := r.cfg.Secrets.Get(ctx, secrets.AnthropicAPIKey)
	return err == nil && len(val.Reveal()) > 0
}

func (r *ClaudeCodeRunner) resolveAPIKeyHelper(spec RunSpec) string {
	if h := strings.TrimSpace(spec.APIKeyHelper); h != "" {
		return h
	}
	return strings.TrimSpace(r.cfg.APIKeyHelper)
}

func (r *ClaudeCodeRunner) builtinBaseline() ClaudeBuiltinBaseline {
	if r.cfg.BuiltinBaseline != nil {
		return ClaudeBuiltinBaseline{
			CLIVersion: r.cfg.BuiltinBaseline.CLIVersion,
			Skills:     append([]string(nil), r.cfg.BuiltinBaseline.Skills...),
			Plugins:    append([]string(nil), r.cfg.BuiltinBaseline.Plugins...),
		}
	}
	return DefaultClaudeBuiltinBaseline()
}

func validateAPIKeyHelper(helper string) error {
	if strings.ContainsAny(helper, "\r\n\x00") {
		return fmt.Errorf("%w: apiKeyHelper must not contain control or newline characters", ErrInvalidSpec)
	}
	if findings := egress.ScanSecrets([]byte(helper)); len(findings) > 0 {
		return fmt.Errorf("%w: apiKeyHelper must be an executable path/command, never a raw secret (N-08)", egress.ErrSecretDetected)
	}
	return nil
}

// --- Shared Subprocess & Helper Functions for CLI Runners ---

type execOutput struct {
	Stdout    []byte
	Stderr    []byte
	ExitCode  int
	TimedOut  bool
	Cancelled bool
}

func probeCLIVersion(ctx context.Context, binaryPath string, args ...string) (string, error) {
	probeCtx, cancel := context.WithTimeout(ctx, defaultVersionTimeout)
	defer cancel()

	resolved := ResolveBinaryPath(binaryPath, binaryPath)
	cmd := exec.CommandContext(probeCtx, resolved, args...)
	cmd.Env = []string{"PATH=" + safeDefaultPATH()}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("probe %s %v: %w", resolved, args, err)
	}
	line := strings.TrimSpace(string(out))
	if idx := strings.IndexByte(line, '\n'); idx >= 0 {
		line = strings.TrimSpace(line[:idx])
	}
	if line == "" {
		return "unknown", nil
	}
	return line, nil
}

func executeIsolatedCommand(
	ctx context.Context,
	timeout time.Duration,
	binaryPath string,
	args []string,
	workDir string,
	env []string,
	stdinData []byte,
	sink EventSink,
) (execOutput, error) {
	runCtx := ctx
	var cancel context.CancelFunc
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	resolved := ResolveBinaryPath(binaryPath, binaryPath)
	cmd := exec.Command(resolved, args...)
	cmd.Dir = workDir
	cmd.Env = env
	if len(stdinData) > 0 {
		cmd.Stdin = bytes.NewReader(stdinData)
	}

	stdoutBuf := newLimitedBuffer(maxStdoutCaptureBytes)
	stderrBuf := newLimitedBuffer(maxStderrCaptureBytes)
	cmd.Stdout = stdoutBuf
	cmd.Stderr = stderrBuf

	// INF-04: isolate child into its own process group so cancel/timeout terminates the entire tree.
	osx.ConfigureProcessGroup(cmd)

	if err := cmd.Start(); err != nil {
		return execOutput{ExitCode: -1}, fmt.Errorf("start %s: %w", binaryPath, err)
	}

	pid := cmd.Process.Pid
	if sink != nil {
		sink.OnProcessStart(pid)
	}

	done := make(chan struct{})
	go func() {
		select {
		case <-runCtx.Done():
			_ = osx.KillProcessGroup(pid)
		case <-done:
		}
	}()

	waitErr := cmd.Wait()
	close(done)

	out := execOutput{
		Stdout: stdoutBuf.Bytes(),
		Stderr: stderrBuf.Bytes(),
	}

	if errors.Is(ctx.Err(), context.Canceled) {
		out.Cancelled = true
		out.ExitCode = -1
		return out, context.Canceled
	}
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		out.TimedOut = true
		out.ExitCode = -1
		return out, context.DeadlineExceeded
	}
	if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			out.ExitCode = exitErr.ExitCode()
		} else {
			out.ExitCode = -1
		}
		return out, waitErr
	}
	return out, nil
}

func buildClaudeAllowList(override *trace.AllowListCheck, workDir string, declaredMCPs []string) *trace.AllowListCheck {
	var al trace.AllowListCheck
	if override != nil {
		al = *override
		if override.AllowedSkills != nil {
			al.AllowedSkills = append([]string{}, override.AllowedSkills...)
		}
		if override.AllowedPlugins != nil {
			al.AllowedPlugins = append([]string{}, override.AllowedPlugins...)
		}
		if override.AllowedTools != nil {
			al.AllowedTools = append([]string{}, override.AllowedTools...)
		}
		if override.AllowedMCPServers != nil {
			al.AllowedMCPServers = append([]string{}, override.AllowedMCPServers...)
		}
		if override.AllowedMemoryPaths != nil {
			al.AllowedMemoryPaths = append([]string{}, override.AllowedMemoryPaths...)
		}
		if override.BuiltinSkills != nil {
			al.BuiltinSkills = append([]string{}, override.BuiltinSkills...)
		}
		if override.BuiltinPlugins != nil {
			al.BuiltinPlugins = append([]string{}, override.BuiltinPlugins...)
		}
	}
	if al.ExpectedCWD == "" {
		al.ExpectedCWD = workDir
	}
	if len(al.AllowedMCPServers) == 0 && len(declaredMCPs) > 0 {
		al.AllowedMCPServers = append([]string(nil), declaredMCPs...)
	}
	return &al
}

func buildClaudeCodeAllowList(
	override *trace.AllowListCheck,
	workDir string,
	declaredMCPs []string,
	baseline ClaudeBuiltinBaseline,
	excludeBaseline bool,
	promptFiles map[string][]byte,
	pluginDir string,
) *trace.AllowListCheck {
	al := buildClaudeAllowList(override, workDir, declaredMCPs)
	hasExplicitBuiltinSkills := override != nil && override.BuiltinSkills != nil
	hasExplicitBuiltinPlugins := override != nil && override.BuiltinPlugins != nil
	hasExplicitAllowedSkills := override != nil && override.AllowedSkills != nil
	hasExplicitAllowedPlugins := override != nil && override.AllowedPlugins != nil

	// Auto-populate Spike A built-in baseline skills & plugins unless explicitly excluded or overridden (F-05, 02-design.md §5.2).
	if !excludeBaseline {
		if !hasExplicitBuiltinSkills && len(baseline.Skills) > 0 {
			al.BuiltinSkills = append([]string{}, baseline.Skills...)
		}
		if !hasExplicitBuiltinPlugins && len(baseline.Plugins) > 0 {
			al.BuiltinPlugins = append([]string{}, baseline.Plugins...)
		}
	}

	// When AllowedSkills/AllowedPlugins were not explicitly constrained by caller, also allow
	// skills/plugins explicitly declared by the prompt/plugin under test so Spike A baseline checking
	// does not reject the test subject itself.
	if !hasExplicitAllowedSkills || !hasExplicitAllowedPlugins {
		declaredSkills, declaredPlugins := extractDeclaredClaudeSkillsAndPlugins(promptFiles, pluginDir)
		if !hasExplicitAllowedSkills && len(declaredSkills) > 0 {
			al.AllowedSkills = declaredSkills
		}
		if !hasExplicitAllowedPlugins && len(declaredPlugins) > 0 {
			al.AllowedPlugins = declaredPlugins
		}
	}

	return al
}

func extractDeclaredClaudeSkillsAndPlugins(promptFiles map[string][]byte, pluginDir string) (skills []string, plugins []string) {
	skillSet := make(map[string]struct{})
	pluginSet := make(map[string]struct{})

	inspectFile := func(relPath string, data []byte) {
		norm := filepath.ToSlash(relPath)
		base := filepath.Base(norm)
		switch {
		case base == "SKILL.md":
			if name := parseFrontmatterName(data); name != "" {
				skillSet[name] = struct{}{}
				pluginSet[name] = struct{}{}
			}
		case norm == ".claude-plugin/plugin.json" || norm == "plugin.json":
			var meta struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(data, &meta) == nil && strings.TrimSpace(meta.Name) != "" {
				pluginSet[strings.TrimSpace(meta.Name)] = struct{}{}
			}
		}
	}

	if len(promptFiles) > 0 {
		for rel, data := range promptFiles {
			inspectFile(rel, data)
		}
	}
	if strings.TrimSpace(pluginDir) != "" {
		for _, candidate := range []string{"SKILL.md", ".claude-plugin/plugin.json", "plugin.json"} {
			p := filepath.Join(pluginDir, filepath.FromSlash(candidate))
			if raw, err := os.ReadFile(p); err == nil {
				inspectFile(candidate, raw)
			}
		}
		if entries, err := os.ReadDir(filepath.Join(pluginDir, "skills")); err == nil {
			for _, ent := range entries {
				if !ent.IsDir() {
					continue
				}
				p := filepath.Join(pluginDir, "skills", ent.Name(), "SKILL.md")
				if raw, err := os.ReadFile(p); err == nil {
					inspectFile("skills/"+ent.Name()+"/SKILL.md", raw)
				}
			}
		}
	}

	for s := range skillSet {
		skills = append(skills, s)
	}
	for p := range pluginSet {
		plugins = append(plugins, p)
	}
	return dedupSortedStrings(skills), dedupSortedStrings(plugins)
}

func parseFrontmatterName(raw []byte) string {
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) < 3 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for i := 1; i < len(lines); i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "---" || trimmed == "..." {
			break
		}
		if strings.HasPrefix(trimmed, "name:") {
			val := strings.TrimSpace(strings.TrimPrefix(trimmed, "name:"))
			val = strings.Trim(val, `"'`)
			return strings.TrimSpace(val)
		}
	}
	return ""
}

func isMultiTurnScenario(spec RunSpec) bool {
	if len(spec.ScenarioTurns) > 1 {
		return true
	}
	return len(spec.ScenarioTurns) == 1 && strings.TrimSpace(spec.Message) == ""
}

func primaryMessage(spec RunSpec) string {
	if strings.TrimSpace(spec.Message) != "" {
		return spec.Message
	}
	if len(spec.ScenarioTurns) > 0 {
		return spec.ScenarioTurns[0].UserMessage
	}
	return ""
}

func buildClaudeStreamJSONInput(turns []ScenarioTurn) []byte {
	var buf bytes.Buffer
	for _, t := range turns {
		frame := map[string]any{
			"type": "user",
			"message": map[string]any{
				"role":    "user",
				"content": t.UserMessage,
			},
		}
		b, _ := json.Marshal(frame)
		buf.Write(b)
		buf.WriteByte('\n')
	}
	return buf.Bytes()
}

func resolveSystemPromptText(spec RunSpec) string {
	if spec.SystemPrompt != "" {
		return spec.SystemPrompt
	}
	if content, ok := spec.PromptFiles["SKILL.md"]; ok {
		return string(content)
	}
	if len(spec.PromptFiles) == 1 {
		for _, v := range spec.PromptFiles {
			return string(v)
		}
	}
	return ""
}

func buildRunScanPayload(spec RunSpec) []byte {
	var sb strings.Builder
	if spec.SystemPrompt != "" {
		sb.WriteString(spec.SystemPrompt)
		sb.WriteByte('\n')
	}
	if spec.Message != "" {
		sb.WriteString(spec.Message)
		sb.WriteByte('\n')
	}
	for _, t := range spec.ScenarioTurns {
		sb.WriteString(t.UserMessage)
		sb.WriteByte('\n')
	}
	return []byte(sb.String())
}

// --- Skill Auto-Wrapping & Harness Plain-Prompt Helpers ---

func promptFilesHaveClaudeManifest(files map[string][]byte) bool {
	for rel := range files {
		norm := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
		if norm == ".claude-plugin/plugin.json" || norm == "plugin.json" {
			return true
		}
	}
	return false
}

func promptFilesHaveRootSkillMD(files map[string][]byte) bool {
	for rel := range files {
		norm := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
		if strings.EqualFold(norm, "SKILL.md") {
			return true
		}
	}
	return false
}

func dirHasClaudePluginManifest(dir string) bool {
	for _, rel := range []string{".claude-plugin/plugin.json", "plugin.json"} {
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func dirHasRootSkillMD(dir string) bool {
	if info, err := os.Stat(filepath.Join(dir, "SKILL.md")); err == nil && !info.IsDir() {
		return true
	}
	return false
}

func rootSkillHasFrontmatter(files map[string][]byte) bool {
	for rel, data := range files {
		norm := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
		if strings.EqualFold(norm, "SKILL.md") {
			trimmed := strings.TrimLeft(string(data), "\ufeff \t\r\n")
			return strings.HasPrefix(trimmed, "---\n") || strings.HasPrefix(trimmed, "---\r\n")
		}
	}
	return false
}

func ensureSkillFrontmatter(raw []byte, skillName string) []byte {
	trimmed := strings.TrimLeft(string(raw), "\ufeff \t\r\n")
	if strings.HasPrefix(trimmed, "---\n") || strings.HasPrefix(trimmed, "---\r\n") {
		// If frontmatter exists but lacks description:, inject a default description
		// so Claude Code 2.1.357+ does not silently skip loading the skill.
		norm := strings.ReplaceAll(trimmed, "\r\n", "\n")
		lines := strings.Split(norm, "\n")
		endIdx := -1
		hasDesc := false
		for i := 1; i < len(lines); i++ {
			t := strings.TrimSpace(lines[i])
			if t == "---" || t == "..." {
				endIdx = i
				break
			}
			if strings.HasPrefix(strings.ToLower(t), "description:") {
				hasDesc = true
			}
		}
		if endIdx > 0 && !hasDesc {
			out := make([]string, 0, len(lines)+1)
			out = append(out, lines[:endIdx]...)
			out = append(out, "description: Skill under evaluation")
			out = append(out, lines[endIdx:]...)
			return []byte(strings.Join(out, "\n"))
		}
		return raw
	}
	var sb strings.Builder
	sb.WriteString("---\nname: ")
	sb.WriteString(skillName)
	sb.WriteString("\ndescription: Skill under evaluation\n---\n\n")
	sb.Write(raw)
	return []byte(sb.String())
}

func writePluginManifestJSON(manifestPath, pluginName string) error {
	if err := os.MkdirAll(filepath.Dir(manifestPath), 0o700); err != nil {
		return err
	}
	manifestBytes, err := json.Marshal(struct {
		Name        string `json:"name"`
		Version     string `json:"version"`
		Description string `json:"description"`
	}{
		Name:        pluginName,
		Version:     "1.0.0",
		Description: "zoorompt isolated skill plugin",
	})
	if err != nil {
		return err
	}
	return osx.WriteFileAtomic0600(manifestPath, append(manifestBytes, '\n'))
}

func resolveBareSkillName(skillBytes []byte, versionID, fallback string) string {
	if name := parseFrontmatterName(skillBytes); name != "" {
		return sanitizeSkillDirName(name, fallback)
	}
	return sanitizeSkillDirName(versionID, fallback)
}

func wrapClaudeSkillFiles(files map[string][]byte, dstPluginDir, versionID string) ([]string, error) {
	var skillRaw []byte
	for rel, data := range files {
		norm := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
		if strings.EqualFold(norm, "SKILL.md") {
			skillRaw = data
			break
		}
	}
	skillName := resolveBareSkillName(skillRaw, versionID, "zoorompt-skill")
	if err := os.MkdirAll(dstPluginDir, 0o700); err != nil {
		return nil, err
	}
	if err := writePluginManifestJSON(filepath.Join(dstPluginDir, ".claude-plugin", "plugin.json"), skillName); err != nil {
		return nil, err
	}
	wrapped := make(map[string][]byte, len(files))
	for rel, data := range files {
		norm := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
		if strings.EqualFold(norm, "SKILL.md") {
			wrapped["skills/"+skillName+"/SKILL.md"] = ensureSkillFrontmatter(data, skillName)
		} else {
			wrapped["skills/"+skillName+"/"+norm] = data
		}
	}
	return writeContainedFiles(dstPluginDir, wrapped)
}

func wrapClaudeSkillDir(srcDir, dstPluginDir, versionID string) ([]string, error) {
	skillRaw, _ := os.ReadFile(filepath.Join(srcDir, "SKILL.md"))
	skillName := resolveBareSkillName(skillRaw, versionID, "zoorompt-skill")
	if err := os.MkdirAll(dstPluginDir, 0o700); err != nil {
		return nil, err
	}
	if err := writePluginManifestJSON(filepath.Join(dstPluginDir, ".claude-plugin", "plugin.json"), skillName); err != nil {
		return nil, err
	}
	skillDest := filepath.Join(dstPluginDir, "skills", skillName)
	if err := os.MkdirAll(skillDest, 0o700); err != nil {
		return nil, err
	}
	excluded, err := copyDirContained(srcDir, skillDest)
	if err != nil {
		return excluded, err
	}
	skillPath := filepath.Join(skillDest, "SKILL.md")
	if raw, rerr := os.ReadFile(skillPath); rerr == nil {
		withFM := ensureSkillFrontmatter(raw, skillName)
		if !bytes.Equal(raw, withFM) {
			if err := osx.WriteFileAtomic0600(skillPath, withFM); err != nil {
				return excluded, err
			}
		}
	}
	return excluded, nil
}

func collectPlainPromptFilesText(files map[string][]byte) string {
	if len(files) == 0 {
		return ""
	}
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		text := strings.TrimSpace(string(files[k]))
		if text == "" {
			continue
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n\n")
}

func combineHarnessAppendPrompt(systemPrompt, plainPrompt string) string {
	s := strings.TrimSpace(systemPrompt)
	p := strings.TrimSpace(plainPrompt)
	switch {
	case s != "" && p != "":
		if s == p {
			return s
		}
		return s + "\n\n" + p
	case s != "":
		return s
	default:
		return p
	}
}
