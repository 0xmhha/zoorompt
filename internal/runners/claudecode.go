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
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/capture"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

// ClaudeCodeConfig configures ClaudeCodeRunner (F-05..F-08, F-35, D-09, D-18, RT-04).
type ClaudeCodeConfig struct {
	BinaryPath      string         // defaults to "claude"; tests inject controlled mock scripts
	Store           *store.Store   // optional; persists CAS blobs when non-nil
	Gate            *egress.Gate   // required; enforces Row 1/2 egress & audit before spawn
	Secrets         *secrets.Store // required for controlled mode API key check (D-09)
	Proxy           *capture.Proxy // optional; registers 127.0.0.1 per-run route & D-18 key swap
	UpstreamBaseURL string         // defaults to capture.AnthropicUpstreamBaseURL; overridable in tests
	DefaultTimeout  time.Duration  // defaults to 5m
	OSVersion       string         // defaults to CurrentOSVersion()
}

// ClaudeCodeRunner executes Claude Code CLI (`claude -p`) inside an isolated slot with
// empty inherited env, Capture Proxy outbound Keychain key swap (D-18, RT-04),
// strict D-09 controlled API-key enforcement, and Spike A/E support.
type ClaudeCodeRunner struct {
	cfg ClaudeCodeConfig
}

// NewClaudeCodeRunner constructs a ClaudeCodeRunner with defaults applied.
func NewClaudeCodeRunner(cfg ClaudeCodeConfig) *ClaudeCodeRunner {
	if strings.TrimSpace(cfg.BinaryPath) == "" {
		cfg.BinaryPath = "claude"
	}
	if cfg.DefaultTimeout <= 0 {
		cfg.DefaultTimeout = defaultRunTimeout
	}
	if strings.TrimSpace(cfg.OSVersion) == "" {
		cfg.OSVersion = CurrentOSVersion()
	}
	return &ClaudeCodeRunner{cfg: cfg}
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
	return probeCLIVersion(ctx, r.cfg.BinaryPath, "--version")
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
	switch mode {
	case ModeControlled:
		// D-09: controlled mode (--bare) MUST have api_key or api_key_helper with a configured key.
		// NEVER silently drop --bare!
		if authMode == "" {
			authMode = AuthModeAPIKey
		}
		if authMode != AuthModeAPIKey && authMode != AuthModeAPIKeyHelper {
			return Prepared{}, fmt.Errorf("%w: auth_mode %q is not permitted in controlled mode", ErrAPIKeyRequiredForControlled, authMode)
		}
		if !r.hasConfiguredAPIKey(ctx) {
			return Prepared{}, ErrAPIKeyRequiredForControlled
		}

	case ModeHarness:
		if authMode == "" {
			authMode = AuthModeOAuth
		}
		switch authMode {
		case AuthModeOAuth, AuthModeAPIKeyHelper:
			// OAuth uses subscription auth; api_key_helper provides its own header.
		case AuthModeAPIKey:
			if !r.hasConfiguredAPIKey(ctx) {
				return Prepared{}, fmt.Errorf("%w: %s", ErrProviderKeyMissing, secrets.AnthropicAPIKey)
			}
		default:
			return Prepared{}, fmt.Errorf("%w: unsupported auth_mode %q for claudecode harness mode", ErrInvalidSpec, authMode)
		}
	}
	spec.AuthMode = authMode

	if strings.TrimSpace(spec.RunID) == "" {
		spec.RunID = store.NewULID()
	}

	slot, err := PrepareSlot(spec.SlotDir, spec.InputFiles)
	if err != nil {
		return Prepared{}, err
	}

	excluded := append([]string(nil), slot.ExcludedPrivate...)

	// Materialize plugin/prompt directory if provided inline.
	pluginDir := strings.TrimSpace(spec.PromptDir)
	if pluginDir == "" && len(spec.PromptFiles) > 0 {
		pluginDir = filepath.Join(slot.SlotDir, "plugin")
		if err := os.MkdirAll(pluginDir, 0o700); err != nil {
			return Prepared{}, fmt.Errorf("create plugin dir: %w", err)
		}
		pExcl, err := writeContainedFiles(pluginDir, spec.PromptFiles)
		if err != nil {
			return Prepared{}, fmt.Errorf("materialize prompt files: %w", err)
		}
		excluded = append(excluded, pExcl...)
	}

	// Write controlled-mode system prompt file (--system-prompt-file).
	var sysPromptFile string
	if mode == ModeControlled {
		sysPrompt := resolveSystemPromptText(spec)
		sysPromptFile = filepath.Join(slot.SlotDir, "system-prompt.txt")
		if err := osx.WriteFileAtomic0600(sysPromptFile, []byte(sysPrompt)); err != nil {
			return Prepared{}, fmt.Errorf("write system prompt file: %w", err)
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

	// Build isolation allow-list (F-05, Spike A).
	allowList := buildClaudeAllowList(spec.AllowList, slot.WorkDir, spec.DeclaredMCPs)

	runnerVer, err := r.Version(ctx)
	if err != nil {
		return Prepared{}, fmt.Errorf("detect claude version: %w", err)
	}

	settingsHash := ComputeSettingsHash(map[string]any{
		"mcp_config_hash":    store.HashBytes(mcpBytes),
		"disable_slash_cmds": spec.DisableSlashCmds,
		"permission_mode":    "dontAsk",
		"setting_sources":    "",
		"strict_mcp_config":  true,
		"no_chrome":          true,
		"no_persistence":     true,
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
		RunID:            spec.RunID,
		RunnerName:       RunnerClaudeCode,
		Slot:             spec.Slot,
		SlotDir:          slot.SlotDir,
		HomeDir:          slot.HomeDir,
		WorkDir:          slot.WorkDir,
		TmpDir:           slot.TmpDir,
		PluginDir:        pluginDir,
		SystemPromptFile: sysPromptFile,
		MCPConfigFile:    mcpConfigFile,
		Spec:             spec,
		ExcludedPrivate:  dedupSortedStrings(excluded),
		AllowList:        allowList,
		Environment:      env,
		PreparedAt:       time.Now().UTC(),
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
	)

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
	}

	return args
}

// BuildEnv constructs a strictly empty-base child environment (ZERO inheritance from parent process,
// D-18, RT-04). When auth_mode is api_key, ONLY an ephemeral dummy API key is placed in cmd.Env;
// the real Keychain key is NEVER exposed to the child CLI.
func (r *ClaudeCodeRunner) BuildEnv(p Prepared, proxyBaseURL string) []string {
	env := []string{
		"PATH=" + safeDefaultPATH(),
		"HOME=" + p.HomeDir,
		"CLAUDE_CONFIG_DIR=" + filepath.Join(p.HomeDir, ".claude"),
		"TMPDIR=" + p.TmpDir,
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
		if (p.Spec.AuthMode != AuthModeAPIKey && p.Spec.AuthMode != AuthModeAPIKeyHelper) || !r.hasConfiguredAPIKey(ctx) {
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
		baseURL, err := r.cfg.Proxy.RegisterRun(capture.RunProxyRegistration{
			RunID:           p.RunID,
			Provider:        capture.ProviderAnthropic,
			UpstreamBaseURL: r.cfg.UpstreamBaseURL,
			AuthMode:        p.Spec.AuthMode,
			APIKeySlot:      secrets.AnthropicAPIKey,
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
	execRes, execErr := executeIsolatedCommand(ctx, timeout, r.cfg.BinaryPath, args, p.WorkDir, env, stdinData, sink)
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

func (r *ClaudeCodeRunner) hasConfiguredAPIKey(ctx context.Context) bool {
	if r.cfg.Secrets == nil {
		return false
	}
	val, err := r.cfg.Secrets.Get(ctx, secrets.AnthropicAPIKey)
	return err == nil && len(val.Reveal()) > 0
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

	cmd := exec.CommandContext(probeCtx, binaryPath, args...)
	cmd.Env = []string{"PATH=" + safeDefaultPATH()}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("probe %s %v: %w", binaryPath, args, err)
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

	cmd := exec.Command(binaryPath, args...)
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
		if len(override.AllowedSkills) > 0 {
			al.AllowedSkills = append([]string(nil), override.AllowedSkills...)
		}
		if len(override.AllowedPlugins) > 0 {
			al.AllowedPlugins = append([]string(nil), override.AllowedPlugins...)
		}
		if len(override.AllowedTools) > 0 {
			al.AllowedTools = append([]string(nil), override.AllowedTools...)
		}
		if len(override.AllowedMCPServers) > 0 {
			al.AllowedMCPServers = append([]string(nil), override.AllowedMCPServers...)
		}
		if len(override.AllowedMemoryPaths) > 0 {
			al.AllowedMemoryPaths = append([]string(nil), override.AllowedMemoryPaths...)
		}
		if len(override.BuiltinSkills) > 0 {
			al.BuiltinSkills = append([]string(nil), override.BuiltinSkills...)
		}
		if len(override.BuiltinPlugins) > 0 {
			al.BuiltinPlugins = append([]string(nil), override.BuiltinPlugins...)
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
