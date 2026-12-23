package runners

import (
	"context"
	"fmt"
	"os"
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

// CodexConfig configures CodexRunner (`codex exec --json`, F-36, 02-design.md §5.6).
type CodexConfig struct {
	BinaryPath      string         // defaults to "codex"
	Store           *store.Store   // optional; persists CAS blobs when non-nil
	Gate            *egress.Gate   // required; enforces Row 1/2 egress & audit before spawn
	Secrets         *secrets.Store // optional; used when auth_mode == api_key
	Proxy           *capture.Proxy // optional; registers OpenAI proxy route when non-nil
	UpstreamBaseURL string         // optional override for capture proxy upstream
	DefaultTimeout  time.Duration  // defaults to 5m
	OSVersion       string         // defaults to CurrentOSVersion()
}

// CodexRunner executes Codex CLI (`codex exec --json --ephemeral --ignore-user-config`) inside
// an isolated slot with CODEX_HOME=<slot>/home, HOME=<slot>/home, workdir `.agents/skills` install,
// ReportsModel=false ("unverified"), and ReportsCost=false ("price_table").
type CodexRunner struct {
	cfg CodexConfig
}

// NewCodexRunner constructs a CodexRunner with defaults applied.
func NewCodexRunner(cfg CodexConfig) *CodexRunner {
	if strings.TrimSpace(cfg.BinaryPath) == "" {
		cfg.BinaryPath = "codex"
	}
	if cfg.DefaultTimeout <= 0 {
		cfg.DefaultTimeout = defaultRunTimeout
	}
	if strings.TrimSpace(cfg.OSVersion) == "" {
		cfg.OSVersion = CurrentOSVersion()
	}
	return &CodexRunner{cfg: cfg}
}

func (r *CodexRunner) Name() string { return RunnerCodex }

func (r *CodexRunner) Capabilities() Capabilities {
	return Capabilities{
		ReplaceSystemPrompt: true,
		CaptureSystemPrompt: false,
		CaptureFullContext:  false,
		NoPersistence:       true,
		ReportsModel:        false, // 02-design.md §5.6: mark answering model "unverified"
		ReportsCost:         false, // 02-design.md §5.6: compute from tokens x price table
		ReportsLoaded:       false,
		LocalLoopbackOnly:   false,
		SkillInstall:        SkillInstallWorkdirSkills,
	}
}

// Version probes `<BinaryPath> --version` in a minimal PATH-only environment.
func (r *CodexRunner) Version(ctx context.Context) (string, error) {
	return probeCLIVersion(ctx, r.cfg.BinaryPath, "--version")
}

// Prepare wipes/creates the slot, installs skills into `<work>/.agents/skills/<name>/`,
// optionally writes controlled `model_instructions_file`, and computes the fingerprint.
func (r *CodexRunner) Prepare(ctx context.Context, spec RunSpec) (Prepared, error) {
	mode := strings.ToLower(strings.TrimSpace(spec.Mode))
	if mode == "" {
		mode = ModeHarness
	}
	if mode != ModeHarness && mode != ModeControlled {
		return Prepared{}, fmt.Errorf("%w: %q", ErrUnsupportedMode, spec.Mode)
	}
	spec.Mode = mode

	authMode := strings.ToLower(strings.TrimSpace(spec.AuthMode))
	if authMode == "" {
		if mode == ModeControlled {
			authMode = AuthModeAPIKey
		} else {
			authMode = AuthModeOAuth
		}
	}
	if authMode == AuthModeAPIKey {
		if r.cfg.Secrets == nil {
			return Prepared{}, ErrAPIKeyRequiredForControlled
		}
		if val, err := r.cfg.Secrets.Get(ctx, secrets.OpenAIAPIKey); err != nil || len(val.Reveal()) == 0 {
			if mode == ModeControlled {
				return Prepared{}, ErrAPIKeyRequiredForControlled
			}
			return Prepared{}, fmt.Errorf("%w: %s", ErrProviderKeyMissing, secrets.OpenAIAPIKey)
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

	// Install skill into <work>/.agents/skills/<skillName>/ per 02-design.md §5.6.
	skillName := sanitizeSkillDirName(spec.PromptVersionID, "skill")
	ignoreWorkPaths := map[string]struct{}{}
	if spec.PromptDir != "" || len(spec.PromptFiles) > 0 {
		skillDest := filepath.Join(slot.WorkDir, ".agents", "skills", skillName)
		if err := os.MkdirAll(skillDest, 0o700); err != nil {
			return Prepared{}, fmt.Errorf("create codex skill dir: %w", err)
		}
		if spec.PromptDir != "" {
			pExcl, err := copyDirContained(spec.PromptDir, skillDest)
			if err != nil {
				return Prepared{}, fmt.Errorf("install codex skill dir: %w", err)
			}
			excluded = append(excluded, pExcl...)
		} else {
			pExcl, err := writeContainedFiles(skillDest, spec.PromptFiles)
			if err != nil {
				return Prepared{}, fmt.Errorf("install codex skill files: %w", err)
			}
			excluded = append(excluded, pExcl...)
		}
		ignoreWorkPaths[".agents"] = struct{}{}
	}

	var sysPromptFile string
	if mode == ModeControlled {
		sysPrompt := resolveSystemPromptText(spec)
		if sysPrompt != "" {
			sysPromptFile = filepath.Join(slot.SlotDir, "model-instructions.md")
			if err := osx.WriteFileAtomic0600(sysPromptFile, []byte(sysPrompt)); err != nil {
				return Prepared{}, fmt.Errorf("write codex model_instructions_file: %w", err)
			}
		}
	}

	ver, err := r.Version(ctx)
	if err != nil {
		return Prepared{}, fmt.Errorf("detect codex version: %w", err)
	}

	allowList := buildClaudeAllowList(spec.AllowList, slot.WorkDir, spec.DeclaredMCPs)
	settingsHash := ComputeSettingsHash(map[string]any{
		"ephemeral":          true,
		"ignore_user_config": true,
		"sandbox":            "workspace-write",
		"skill_install":      SkillInstallWorkdirSkills,
	}, false)

	env := store.Environment{
		Runner:        RunnerCodex,
		RunnerVersion: ver,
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
		RunnerName:       RunnerCodex,
		Slot:             spec.Slot,
		SlotDir:          slot.SlotDir,
		HomeDir:          slot.HomeDir,
		WorkDir:          slot.WorkDir,
		TmpDir:           slot.TmpDir,
		SystemPromptFile: sysPromptFile,
		SkillName:        skillName,
		Spec:             spec,
		ExcludedPrivate:  dedupSortedStrings(excluded),
		IgnoreWorkPaths:  ignoreWorkPaths,
		AllowList:        allowList,
		Environment:      env,
		PreparedAt:       time.Now().UTC(),
	}, nil
}

// BuildArgs builds the deterministic `codex exec` argument vector (02-design.md §5.6).
func (r *CodexRunner) BuildArgs(p Prepared) []string {
	args := []string{
		"exec",
		"--json",
		"--ephemeral",
		"--ignore-user-config",
		"--sandbox", "workspace-write",
	}
	if strings.TrimSpace(p.Spec.Model) != "" {
		args = append(args, "-m", p.Spec.Model)
	}
	if strings.TrimSpace(p.Spec.Effort) != "" {
		args = append(args, "-c", "model_reasoning_effort="+p.Spec.Effort)
	}
	if p.Spec.Mode == ModeControlled && p.SystemPromptFile != "" {
		args = append(args, "-c", "model_instructions_file="+p.SystemPromptFile)
	}
	args = append(args, primaryMessage(p.Spec))
	return args
}

// BuildEnv constructs an empty-base environment isolating CODEX_HOME and HOME inside slot-k.
// Real Keychain API keys are NEVER placed into child env (D-18, RT-04).
func (r *CodexRunner) BuildEnv(p Prepared, proxyBaseURL string) []string {
	env := []string{
		"PATH=" + safeDefaultPATH(),
		"HOME=" + p.HomeDir,
		"CODEX_HOME=" + p.HomeDir,
		"TMPDIR=" + p.TmpDir,
	}
	if proxyBaseURL != "" {
		env = append(env, "OPENAI_BASE_URL="+proxyBaseURL)
	}
	if p.Spec.AuthMode == AuthModeAPIKey {
		env = append(env, "OPENAI_API_KEY="+capture.GenerateDummyAPIKey(capture.ProviderOpenAI))
	}
	return env
}

// Run authorizes egress, spawns isolated `codex exec --json`, normalizes via trace.NormalizeCodexStream,
// marks model "unverified" (ReportsModel=false), computes price-table cost (ReportsCost=false),
// and collects workdir files after deleting private/ unread (F-10, F-36).
func (r *CodexRunner) Run(ctx context.Context, p Prepared, sink EventSink) (RunResult, error) {
	if sink == nil {
		sink = NopEventSink{}
	}
	if r.cfg.Gate == nil {
		return RunResult{}, fmt.Errorf("%w: egress gate is required", ErrInvalidSpec)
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

	if _, err := r.cfg.Gate.Prepare(ctx, egress.Request{
		Actor:            actor,
		Target:           target,
		Destination:      "model_provider:openai",
		DestKind:         egress.DestModelProvider,
		Purpose:          egress.PurposeRun,
		DataClass:        dataClass,
		TriggeredByEvent: p.Spec.TriggeredByEvent,
		ContentType:      "text/plain",
	}, buildRunScanPayload(p.Spec)); err != nil {
		return RunResult{}, err
	}

	var proxyBaseURL string
	proxyRegistered := false
	if r.cfg.Proxy != nil {
		baseURL, err := r.cfg.Proxy.RegisterRun(capture.RunProxyRegistration{
			RunID:           p.RunID,
			Provider:        capture.ProviderOpenAI,
			UpstreamBaseURL: r.cfg.UpstreamBaseURL,
			AuthMode:        p.Spec.AuthMode,
			APIKeySlot:      secrets.OpenAIAPIKey,
			DataClass:       dataClass,
			ExcludedPrivate: p.ExcludedPrivate,
			Sink:            sink.OnContextTurn,
		})
		if err != nil {
			return RunResult{}, fmt.Errorf("register codex capture proxy: %w", err)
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

	timeout := p.Spec.Timeout
	if timeout <= 0 {
		timeout = r.cfg.DefaultTimeout
	}

	start := time.Now()
	execRes, execErr := executeIsolatedCommand(ctx, timeout, r.cfg.BinaryPath, args, p.WorkDir, env, nil, sink)
	elapsedMS := time.Since(start).Milliseconds()

	var contextTurns []store.RunContextTurn
	var sysPromptHash, toolsHash string
	if proxyRegistered {
		contextTurns, sysPromptHash, toolsHash = r.cfg.Proxy.UnregisterRun(p.RunID)
		proxyRegistered = false
	}

	writtenFiles, postExcluded, _ := collectWorkdirFilesFiltered(p.WorkDir, p.IgnoreWorkPaths)
	allExcluded := dedupSortedStrings(append(append([]string(nil), p.ExcludedPrivate...), postExcluded...))

	norm, normErr := trace.NormalizeCodexStream(execRes.Stdout, p.Spec.AllowedCommands, p.AllowList)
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

	processCrashed := execRes.ExitCode != 0 && !execRes.Cancelled && !execRes.TimedOut
	envReason := trace.ClassifyEnvFailure(norm, trace.EnvFailureOptions{
		RunFailed:       execRes.ExitCode != 0 || norm.StreamIsError,
		TimedOut:        execRes.TimedOut,
		ProcessCrashed:  processCrashed,
		ErrorMessage:    strings.TrimSpace(string(execRes.Stderr)),
		AllowedCommands: p.Spec.AllowedCommands,
		AllowList:       p.AllowList,
	})

	for _, step := range norm.Steps {
		sink.OnTraceStep(step)
	}

	// ReportsModel == false (02-design.md §5.6): mark model "unverified" instead of failing the run.
	answeredModels := norm.AnsweredModels
	modelUnverified := false
	if len(answeredModels) == 0 {
		answeredModels = []string{"unverified"}
		modelUnverified = true
	}

	// ReportsCost == false (02-design.md §5.6): compute cost from token counts using price table.
	costUSD := EstimateCostWithCacheUSD(p.Spec.Model, norm.TokensIn, norm.TokensCached, norm.TokensOut)
	costSource := CostSourcePriceTable

	durationMS := norm.DurationMS
	if durationMS <= 0 {
		durationMS = elapsedMS
	}

	status := StatusPassed
	var resultErr error
	switch {
	case execRes.Cancelled:
		status = StatusCancelled
		resultErr = context.Canceled
	case envReason != "":
		status = StatusEnvFailed
	case execErr != nil || execRes.ExitCode != 0 || norm.StreamIsError:
		status = StatusFailed
		resultErr = execErr
	}

	res := RunResult{
		RunID:                p.RunID,
		Status:               status,
		ExitCode:             execRes.ExitCode,
		EnvFailureReason:     envReason,
		ModelMismatch:        false,
		ModelUnverified:      modelUnverified,
		RequestedModel:       p.Spec.Model,
		AnsweredModels:       answeredModels,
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
		ContextCaptureStatus: contextStatusFromTurns(contextTurns, sysPromptHash),
		SystemPromptHash:     sysPromptHash,
		ToolsHash:            toolsHash,
		CostUSD:              costUSD,
		CostSource:           costSource,
		TokensIn:             norm.TokensIn,
		TokensCached:         norm.TokensCached,
		TokensOut:            norm.TokensOut,
		DurationMS:           durationMS,
		NumTurns:             norm.NumTurns,
		Environment:          p.Environment,
		Err:                  resultErr,
	}

	persistRunArtifacts(r.cfg.Store, &res, norm.StepDetails)
	return res, nil
}

func sanitizeSkillDirName(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return fallback
	}
	var sb strings.Builder
	for _, ch := range s {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '-' || ch == '_' {
			sb.WriteRune(ch)
		}
	}
	out := sb.String()
	if out == "" {
		return fallback
	}
	if len(out) > 32 {
		out = out[:32]
	}
	return out
}
