package runners

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

// AntigravityConfig configures AntigravityRunner (`agy -p --output-format stream-json`, F-36).
type AntigravityConfig struct {
	BinaryPath     string        // defaults to "agy"
	Store          *store.Store  // optional; persists CAS blobs when non-nil
	Gate           *egress.Gate  // required; enforces Row 1/2 egress & audit before spawn
	DefaultTimeout time.Duration // defaults to 5m
	OSVersion      string        // defaults to CurrentOSVersion()
}

// AntigravityRunner executes Antigravity CLI (`agy -p --output-format stream-json`) inside
// an isolated slot with HOME=<slot>/home, ReplaceSystemPrompt=false, SkillInstall="home-install",
// and normalization via trace.NormalizeAntigravityStream (02-design.md §5.6, F-36).
type AntigravityRunner struct {
	cfg AntigravityConfig
}

// NewAntigravityRunner constructs an AntigravityRunner with defaults applied.
func NewAntigravityRunner(cfg AntigravityConfig) *AntigravityRunner {
	if strings.TrimSpace(cfg.BinaryPath) == "" {
		cfg.BinaryPath = "agy"
	}
	if cfg.DefaultTimeout <= 0 {
		cfg.DefaultTimeout = defaultRunTimeout
	}
	if strings.TrimSpace(cfg.OSVersion) == "" {
		cfg.OSVersion = CurrentOSVersion()
	}
	return &AntigravityRunner{cfg: cfg}
}

func (r *AntigravityRunner) Name() string { return RunnerAntigravity }

func (r *AntigravityRunner) Capabilities() Capabilities {
	return Capabilities{
		ReplaceSystemPrompt: false, // 02-design.md §5.6: no system prompt replacement flag
		CaptureSystemPrompt: false,
		CaptureFullContext:  false,
		NoPersistence:       false, // writes conversations into temp HOME
		ReportsModel:        false,
		ReportsCost:         false,
		ReportsLoaded:       false,
		LocalLoopbackOnly:   false,
		SkillInstall:        SkillInstallHomeInstall,
	}
}

// Version probes `<BinaryPath> --version` in a minimal PATH-only environment.
func (r *AntigravityRunner) Version(ctx context.Context) (string, error) {
	return probeCLIVersion(ctx, r.cfg.BinaryPath, "--version")
}

// Prepare enforces harness-only mode (ReplaceSystemPrompt == false), prepares slot-k,
// installs plugins into `<home>/.gemini/config/plugins/<name>/` (verified on agy 1.6.3),
// and computes the environment fingerprint.
func (r *AntigravityRunner) Prepare(ctx context.Context, spec RunSpec) (Prepared, error) {
	mode := strings.ToLower(strings.TrimSpace(spec.Mode))
	if mode == "" {
		mode = ModeHarness
	}
	if mode != ModeHarness {
		return Prepared{}, fmt.Errorf("%w: antigravity does not support controlled system-prompt replacement (got %q)", ErrUnsupportedMode, spec.Mode)
	}
	spec.Mode = mode

	authMode := strings.ToLower(strings.TrimSpace(spec.AuthMode))
	if authMode == "" {
		authMode = AuthModeOAuth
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

	// Install skill/plugin into isolated temp HOME (<home>/.gemini/config/plugins/<name>/, verified on agy 1.6.3).
	skillName := sanitizeSkillDirName(spec.PromptVersionID, "plugin")
	if spec.PromptDir != "" || len(spec.PromptFiles) > 0 {
		pluginDest := filepath.Join(slot.HomeDir, ".gemini", "config", "plugins", skillName)
		if err := os.MkdirAll(pluginDest, 0o700); err != nil {
			return Prepared{}, fmt.Errorf("create antigravity home plugin dir: %w", err)
		}
		if spec.PromptDir != "" {
			pExcl, err := copyDirContained(spec.PromptDir, pluginDest)
			if err != nil {
				return Prepared{}, fmt.Errorf("install antigravity plugin dir: %w", err)
			}
			excluded = append(excluded, pExcl...)
		} else {
			pExcl, err := writeContainedFiles(pluginDest, spec.PromptFiles)
			if err != nil {
				return Prepared{}, fmt.Errorf("install antigravity plugin files: %w", err)
			}
			excluded = append(excluded, pExcl...)
		}
	}

	ver, err := r.Version(ctx)
	if err != nil {
		return Prepared{}, fmt.Errorf("detect antigravity version: %w", err)
	}

	allowList := buildClaudeAllowList(spec.AllowList, slot.WorkDir, spec.DeclaredMCPs)
	settingsHash := ComputeSettingsHash(map[string]any{
		"skill_install":         SkillInstallHomeInstall,
		"replace_system_prompt": false,
		"no_server":             true,
		"multi_turn":            isMultiTurnScenario(spec),
	}, false)

	env := store.Environment{
		Runner:        RunnerAntigravity,
		RunnerVersion: ver,
		Mode:          ModeHarness,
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
		RunID:           spec.RunID,
		RunnerName:      RunnerAntigravity,
		Slot:            spec.Slot,
		SlotDir:         slot.SlotDir,
		HomeDir:         slot.HomeDir,
		WorkDir:         slot.WorkDir,
		TmpDir:          slot.TmpDir,
		SkillName:       skillName,
		Spec:            spec,
		ExcludedPrivate: dedupSortedStrings(excluded),
		AllowList:       allowList,
		Environment:     env,
		PreparedAt:      time.Now().UTC(),
	}, nil
}

// BuildArgs builds the `agy -p --no-server --output-format stream-json` argument vector
// (02-design.md §5.6, verified on agy 1.6.3; supports multi-turn via `--input-format stream-json`).
func (r *AntigravityRunner) BuildArgs(p Prepared) []string {
	args := []string{
		"--no-server",
		"--output-format", "stream-json",
	}
	if isMultiTurnScenario(p.Spec) {
		args = append(args, "-p", "", "--input-format", "stream-json")
	} else {
		args = append(args, "-p", primaryMessage(p.Spec))
	}
	if strings.TrimSpace(p.Spec.Model) != "" {
		args = append(args, "--model", p.Spec.Model)
	}
	if strings.TrimSpace(p.Spec.Effort) != "" {
		args = append(args, "--effort", p.Spec.Effort)
	}
	return args
}

// BuildEnv builds an empty-base environment isolating HOME inside slot-k.
func (r *AntigravityRunner) BuildEnv(p Prepared) []string {
	return []string{
		"PATH=" + safeDefaultPATH(),
		"HOME=" + p.HomeDir,
		"TMPDIR=" + p.TmpDir,
	}
}

// Run authorizes egress, executes `agy -p --output-format stream-json`, normalizes via
// trace.NormalizeAntigravityStream, and collects written files after deleting private/ unread.
func (r *AntigravityRunner) Run(ctx context.Context, p Prepared, sink EventSink) (RunResult, error) {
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
		Destination:      "model_provider:antigravity",
		DestKind:         egress.DestModelProvider,
		Purpose:          egress.PurposeRun,
		DataClass:        dataClass,
		TriggeredByEvent: p.Spec.TriggeredByEvent,
		ContentType:      "text/plain",
	}, buildRunScanPayload(p.Spec)); err != nil {
		return RunResult{}, err
	}

	args := r.BuildArgs(p)
	env := r.BuildEnv(p)

	timeout := p.Spec.Timeout
	if timeout <= 0 {
		timeout = r.cfg.DefaultTimeout
	}

	var stdinBytes []byte
	if isMultiTurnScenario(p.Spec) {
		stdinBytes = buildClaudeStreamJSONInput(p.Spec.ScenarioTurns)
	}

	start := time.Now()
	execRes, execErr := executeIsolatedCommand(ctx, timeout, r.cfg.BinaryPath, args, p.WorkDir, env, stdinBytes, sink)
	elapsedMS := time.Since(start).Milliseconds()

	writtenFiles, postExcluded, _ := CollectWorkdirFiles(p.WorkDir)
	allExcluded := dedupSortedStrings(append(append([]string(nil), p.ExcludedPrivate...), postExcluded...))

	norm, normErr := trace.NormalizeAntigravityStream(execRes.Stdout, p.Spec.AllowedCommands, p.AllowList)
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

	answeredModels := norm.AnsweredModels
	modelUnverified := false
	modelMismatch := false
	if len(answeredModels) == 0 {
		answeredModels = []string{"unverified"}
		modelUnverified = true
	} else {
		modelMismatch = verifyAnsweredModels(p.Spec.Model, answeredModels)
	}

	costUSD := norm.TotalCostUSD
	costSource := CostSourceReported
	if costUSD <= 0 {
		costUSD = EstimateCostWithCacheUSD(p.Spec.Model, norm.TokensIn, norm.TokensCached, norm.TokensOut)
		costSource = CostSourcePriceTable
	}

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
	case modelMismatch:
		status = StatusFailed
		resultErr = fmt.Errorf("%w: requested %q, answered %v", ErrModelMismatch, p.Spec.Model, answeredModels)
	case execErr != nil || execRes.ExitCode != 0 || norm.StreamIsError:
		status = StatusFailed
		resultErr = execErr
	}

	res := RunResult{
		RunID:                p.RunID,
		Status:               status,
		ExitCode:             execRes.ExitCode,
		EnvFailureReason:     envReason,
		ModelMismatch:        modelMismatch,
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
		ContextCaptureStatus: ContextCaptureUnknown,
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
