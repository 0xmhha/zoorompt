package runners

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

var _ DirectModelClient = (*AntigravityRunner)(nil)

const antigravityModelsCacheTTL = 60 * time.Second

// AntigravityConfig configures AntigravityRunner (`agy -p --output-format stream-json`, F-36).
type AntigravityConfig struct {
	BinaryPath     string        // defaults to ResolveBinaryPath("agy", "")
	Store          *store.Store  // optional; persists CAS blobs when non-nil
	Gate           *egress.Gate  // required; enforces Row 1/2 egress & audit before spawn
	DefaultTimeout time.Duration // defaults to 5m
	OSVersion      string        // defaults to CurrentOSVersion()
}

// AntigravityRunner executes Antigravity CLI (`agy -p --output-format stream-json`) inside
// an isolated slot with HOME=<slot>/home, ReplaceSystemPrompt=false, SkillInstall="home-install",
// DirectModelClient zero-tool completion, live `agy models` discovery,
// and normalization via trace.NormalizeAntigravityStream (02-design.md §5.6, F-36).
type AntigravityRunner struct {
	cfg          AntigravityConfig
	mu           sync.RWMutex
	binaryPath   string
	modelsCache  []ModelOption
	modelsCached time.Time
}

// NewAntigravityRunner constructs an AntigravityRunner with defaults applied.
func NewAntigravityRunner(cfg AntigravityConfig) *AntigravityRunner {
	resolved := ResolveBinaryPath("agy", cfg.BinaryPath)
	cfg.BinaryPath = resolved
	if cfg.DefaultTimeout <= 0 {
		cfg.DefaultTimeout = defaultRunTimeout
	}
	if strings.TrimSpace(cfg.OSVersion) == "" {
		cfg.OSVersion = CurrentOSVersion()
	}
	return &AntigravityRunner{
		cfg:        cfg,
		binaryPath: resolved,
	}
}

// SetBinaryPath updates the Antigravity CLI executable path override in a thread-safe manner
// and invalidates the cached model list.
func (r *AntigravityRunner) SetBinaryPath(path string) {
	resolved := ResolveBinaryPath("agy", path)
	r.mu.Lock()
	r.binaryPath = resolved
	r.modelsCache = nil
	r.modelsCached = time.Time{}
	r.mu.Unlock()
}

// ResolvedPath returns the currently resolved executable path for Antigravity CLI.
func (r *AntigravityRunner) ResolvedPath() string {
	r.mu.RLock()
	p := r.binaryPath
	r.mu.RUnlock()
	if strings.TrimSpace(p) == "" {
		return ResolveBinaryPath("agy", "")
	}
	return p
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
	return probeCLIVersion(ctx, r.ResolvedPath(), "--version")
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

	// In oauth mode, symlink ONLY the user's OAuth token file (never reading/logging its bytes, N-08)
	// into the isolated slot HOME so agy authenticates with zero ambient plugin leakage.
	if authMode == AuthModeOAuth {
		_ = linkAntigravityOAuthToken(slot.HomeDir)
	}

	// Install skill/plugin into isolated temp HOME (<home>/.gemini/config/plugins/<name>/, verified on agy 1.6.3).
	// If a bare SKILL.md is provided without .antigravity-plugin/plugin.json or plugin.json, auto-wrap it into
	// .antigravity-plugin/plugin.json + skills/<name>/SKILL.md so agy discovers it cleanly.
	skillName := sanitizeSkillDirName(spec.PromptVersionID, "plugin")
	if spec.PromptDir != "" || len(spec.PromptFiles) > 0 {
		pluginDest := filepath.Join(slot.HomeDir, ".gemini", "config", "plugins", skillName)
		if err := os.MkdirAll(pluginDest, 0o700); err != nil {
			return Prepared{}, fmt.Errorf("create antigravity home plugin dir: %w", err)
		}
		if spec.PromptDir != "" {
			if !dirHasAntigravityManifest(spec.PromptDir) && dirHasRootSkillMD(spec.PromptDir) {
				pExcl, err := wrapAntigravitySkillDir(spec.PromptDir, pluginDest, skillName)
				if err != nil {
					return Prepared{}, fmt.Errorf("install wrapped antigravity skill dir: %w", err)
				}
				excluded = append(excluded, pExcl...)
			} else {
				pExcl, err := copyDirContained(spec.PromptDir, pluginDest)
				if err != nil {
					return Prepared{}, fmt.Errorf("install antigravity plugin dir: %w", err)
				}
				excluded = append(excluded, pExcl...)
			}
		} else {
			if !promptFilesHaveAntigravityManifest(spec.PromptFiles) && promptFilesHaveRootSkillMD(spec.PromptFiles) {
				pExcl, err := wrapAntigravitySkillFiles(spec.PromptFiles, pluginDest, skillName)
				if err != nil {
					return Prepared{}, fmt.Errorf("install wrapped antigravity skill files: %w", err)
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

// antigravityModelHasEffortSuffix reports whether an Antigravity model ID already
// encodes its reasoning effort tier (-minimal, -low, -medium, -high, -xhigh, -max, -none).
// Live `agy` rejects `--effort` whenever the model ID already carries an effort suffix.
func antigravityModelHasEffortSuffix(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	for _, suffix := range []string{"-minimal", "-low", "-medium", "-high", "-xhigh", "-max", "-none"} {
		if strings.HasSuffix(m, suffix) {
			return true
		}
	}
	return false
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
	model := strings.TrimSpace(p.Spec.Model)
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort := strings.TrimSpace(p.Spec.Effort); effort != "" && !antigravityModelHasEffortSuffix(model) {
		args = append(args, "--effort", effort)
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
		stdinBytes = buildAntigravityStreamJSONInput(p.Spec.ScenarioTurns)
	}

	start := time.Now()
	execRes, execErr := executeIsolatedCommand(ctx, timeout, r.ResolvedPath(), args, p.WorkDir, env, stdinBytes, sink)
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

// Complete implements DirectModelClient via `agy --no-server --output-format stream-json -p <combined>`
// using isolated temp HOME + symlinked OAuth token (zero API keys, zero ambient plugins, N-08)
// and strict egress.Gate.Prepare enforcement before spawn (N-01, N-11).
func (r *AntigravityRunner) Complete(ctx context.Context, req DirectRequest) (DirectResponse, error) {
	userPrompt := renderDirectUserPrompt(req)
	if userPrompt == "" {
		return DirectResponse{}, fmt.Errorf("%w: userPrompt or messages required", ErrInvalidSpec)
	}

	systemPrompt, userPrompt, err := authorizeDirectCLIRequest(ctx, r.cfg.Gate, "model_provider:antigravity", req, userPrompt)
	if err != nil {
		return DirectResponse{}, err
	}

	combined := userPrompt
	if strings.TrimSpace(systemPrompt) != "" {
		combined = strings.TrimSpace(systemPrompt) + "\n\n---\n\n" + userPrompt
	}

	tmpBase, err := os.MkdirTemp("", "zoorompt-agy-direct-*")
	if err != nil {
		return DirectResponse{}, fmt.Errorf("create temp dir for antigravity direct completion: %w", err)
	}
	defer os.RemoveAll(tmpBase)

	slot, err := PrepareSlot(filepath.Join(tmpBase, "slot"), nil)
	if err != nil {
		return DirectResponse{}, err
	}
	_ = linkAntigravityOAuthToken(slot.HomeDir)

	args := []string{
		"--no-server",
		"--output-format", "stream-json",
		"-p", combined,
	}
	model := strings.TrimSpace(req.Model)
	if model != "" {
		args = append(args, "--model", model)
	}
	if effort := strings.TrimSpace(req.Effort); effort != "" && !antigravityModelHasEffortSuffix(model) {
		args = append(args, "--effort", effort)
	}

	env := r.BuildEnv(Prepared{
		HomeDir: slot.HomeDir,
		TmpDir:  slot.TmpDir,
	})

	start := time.Now()
	execRes, execErr := executeIsolatedCommand(ctx, r.cfg.DefaultTimeout, r.ResolvedPath(), args, slot.WorkDir, env, nil, nil)
	elapsedMS := time.Since(start).Milliseconds()

	norm, normErr := trace.NormalizeAntigravityStream(execRes.Stdout, nil, nil)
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
		return DirectResponse{}, fmt.Errorf("antigravity direct completion failed (exit %d): %s", execRes.ExitCode, detail)
	}
	if normErr != nil {
		return DirectResponse{}, fmt.Errorf("normalize antigravity direct response: %w", normErr)
	}

	answered := strings.TrimSpace(req.Model)
	if len(norm.AnsweredModels) > 0 && strings.TrimSpace(norm.AnsweredModels[0]) != "" {
		answered = strings.TrimSpace(norm.AnsweredModels[0])
	} else if strings.TrimSpace(norm.LoadedList.Model) != "" {
		answered = strings.TrimSpace(norm.LoadedList.Model)
	}

	costUSD := norm.TotalCostUSD
	costSource := CostSourceReported
	if costUSD <= 0 {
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

// ListModels probes `agy models` (cached for 60s) and falls back to curated Gemini 4 presets
// when the CLI is unavailable or returns no parseable models.
func (r *AntigravityRunner) ListModels(ctx context.Context) []ModelOption {
	r.mu.RLock()
	if len(r.modelsCache) > 0 && time.Since(r.modelsCached) < antigravityModelsCacheTTL {
		out := make([]ModelOption, len(r.modelsCache))
		copy(out, r.modelsCache)
		r.mu.RUnlock()
		return out
	}
	r.mu.RUnlock()

	probed := r.probeAntigravityModels(ctx)
	if len(probed) == 0 {
		probed = defaultAntigravityModels()
	}

	r.mu.Lock()
	r.modelsCache = make([]ModelOption, len(probed))
	copy(r.modelsCache, probed)
	r.modelsCached = time.Now()
	r.mu.Unlock()

	return probed
}

func (r *AntigravityRunner) probeAntigravityModels(ctx context.Context) []ModelOption {
	bin := r.ResolvedPath()
	if strings.TrimSpace(bin) == "" {
		return nil
	}

	tmpHome, err := os.MkdirTemp("", "zoorompt-agy-models-*")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(tmpHome)
	_ = linkAntigravityOAuthToken(tmpHome)

	tryArgs := [][]string{
		{"--no-server", "models"},
		{"models"},
	}
	for _, args := range tryArgs {
		probeCtx, cancel := context.WithTimeout(ctx, defaultVersionTimeout)
		cmd := exec.CommandContext(probeCtx, bin, args...)
		cmd.Env = []string{
			"PATH=" + safeDefaultPATH(),
			"HOME=" + tmpHome,
			"TMPDIR=" + tmpHome,
		}
		out, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			continue
		}
		if models := parseAntigravityModelsOutput(out); len(models) > 0 {
			return models
		}
	}
	return nil
}

func defaultAntigravityModels() []ModelOption {
	return []ModelOption{
		{ID: "gemini-4-neon-high", Label: "Gemini Neon (High)", Tier: "flagship", Recommended: true},
		{ID: "gemini-4-neon-xhigh", Label: "Gemini Neon (XHigh)", Tier: "flagship", Recommended: false},
		{ID: "gemini-4-neon-medium", Label: "Gemini Neon (Medium)", Tier: "balanced", Recommended: false},
		{ID: "gemini-4-neon-low", Label: "Gemini Neon (Low)", Tier: "fast", Recommended: false},
		{ID: "gemini-4-carbon-high", Label: "Gemini Carbon (High)", Tier: "flagship", Recommended: true},
		{ID: "gemini-4-carbon-medium", Label: "Gemini Carbon (Medium)", Tier: "balanced", Recommended: false},
		{ID: "gemini-4-carbon-low", Label: "Gemini Carbon (Low)", Tier: "fast", Recommended: false},
		{ID: "gemini-4-helium-xhigh", Label: "Gemini Helium (XHigh)", Tier: "flagship", Recommended: false},
		{ID: "gemini-4-helium-high", Label: "Gemini Helium (High)", Tier: "balanced", Recommended: false},
		{ID: "gemini-4-helium-medium", Label: "Gemini Helium (Medium)", Tier: "balanced", Recommended: false},
		{ID: "gemini-4-helium-low", Label: "Gemini Helium (Low)", Tier: "fast", Recommended: false},
		{ID: "gemini-4-hydrogen-xhigh", Label: "Gemini Hydrogen (XHigh)", Tier: "balanced", Recommended: false},
		{ID: "gemini-4-hydrogen-high", Label: "Gemini Hydrogen (High)", Tier: "balanced", Recommended: true},
		{ID: "gemini-4-hydrogen-medium", Label: "Gemini Hydrogen (Medium)", Tier: "fast", Recommended: false},
		{ID: "gemini-4-hydrogen-low", Label: "Gemini Hydrogen (Low)", Tier: "fast", Recommended: false},
		{ID: "orchestrator-neon", Label: "Orchestrator (Neon)", Tier: "flagship", Recommended: false},
		{ID: "orchestrator-carbon", Label: "Orchestrator (Carbon)", Tier: "flagship", Recommended: false},
		{ID: "gemini-4-neon", Label: "Gemini 4 Neon (Explicit Effort)", Tier: "flagship", Recommended: false},
		{ID: "gemini-4-carbon", Label: "Gemini 4 Carbon (Explicit Effort)", Tier: "flagship", Recommended: false},
		{ID: "gemini-4-helium", Label: "Gemini 4 Helium (Explicit Effort)", Tier: "balanced", Recommended: false},
		{ID: "gemini-4-hydrogen", Label: "Gemini 4 Hydrogen (Explicit Effort)", Tier: "fast", Recommended: false},
	}
}

var (
	agyGlogLineRE = regexp.MustCompile(`^[IWEF]\d{4}\s`)
	agyModelIDRE  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,80}$`)
)

func parseAntigravityModelsOutput(raw []byte) []ModelOption {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}

	var ids []string
	// 1. JSON array of strings or objects, or {"models": [...]}.
	if trimmed[0] == '[' || trimmed[0] == '{' {
		var strArr []string
		if json.Unmarshal(trimmed, &strArr) == nil && len(strArr) > 0 {
			ids = append(ids, strArr...)
		} else {
			var objArr []map[string]any
			if json.Unmarshal(trimmed, &objArr) == nil && len(objArr) > 0 {
				for _, item := range objArr {
					if id := agyModelIDFromMap(item); id != "" {
						ids = append(ids, id)
					}
				}
			} else {
				var wrap struct {
					Models []json.RawMessage `json:"models"`
				}
				if json.Unmarshal(trimmed, &wrap) == nil && len(wrap.Models) > 0 {
					for _, elem := range wrap.Models {
						var s string
						if json.Unmarshal(elem, &s) == nil && strings.TrimSpace(s) != "" {
							ids = append(ids, strings.TrimSpace(s))
							continue
						}
						var m map[string]any
						if json.Unmarshal(elem, &m) == nil {
							if id := agyModelIDFromMap(m); id != "" {
								ids = append(ids, id)
							}
						}
					}
				}
			}
		}
	}

	// 2. Plain text / table output fallback (one model ID per line).
	if len(ids) == 0 {
		for _, line := range strings.Split(string(trimmed), "\n") {
			l := strings.TrimSpace(line)
			if l == "" || agyGlogLineRE.MatchString(l) {
				continue
			}
			lower := strings.ToLower(l)
			if strings.HasPrefix(lower, "error") ||
				strings.HasPrefix(lower, "warn") ||
				strings.HasPrefix(lower, "failed") ||
				strings.HasPrefix(lower, "wraps:") ||
				strings.HasPrefix(lower, "available") ||
				strings.HasPrefix(lower, "model") ||
				strings.HasPrefix(lower, "name") ||
				strings.HasPrefix(l, "|") ||
				strings.HasPrefix(l, "---") {
				continue
			}
			l = strings.TrimLeft(l, "-*• ")
			fields := strings.Fields(l)
			if len(fields) == 0 {
				continue
			}
			tok := strings.Trim(fields[0], ",;:\"'`")
			if !strings.Contains(tok, "-") || !agyModelIDRE.MatchString(tok) {
				continue
			}
			ids = append(ids, tok)
		}
	}

	if len(ids) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(ids))
	opts := make([]ModelOption, 0, len(ids))
	hasRec := false
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		opt := buildAntigravityModelOption(id)
		if opt.Recommended {
			hasRec = true
		}
		opts = append(opts, opt)
	}
	if len(opts) > 0 && !hasRec {
		opts[0].Recommended = true
	}
	return opts
}

func agyModelIDFromMap(m map[string]any) string {
	for _, k := range []string{"id", "model", "name"} {
		if v, ok := m[k].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func buildAntigravityModelOption(id string) ModelOption {
	lower := strings.ToLower(id)
	for _, preset := range defaultAntigravityModels() {
		if strings.ToLower(preset.ID) == lower {
			return ModelOption{
				ID:          id,
				Label:       preset.Label,
				Tier:        preset.Tier,
				Recommended: preset.Recommended,
			}
		}
	}
	tier := "balanced"
	switch {
	case strings.Contains(lower, "neon") && (strings.Contains(lower, "high") || strings.Contains(lower, "xhigh")):
		tier = "flagship"
	case strings.Contains(lower, "carbon") && strings.Contains(lower, "high"):
		tier = "flagship"
	case strings.Contains(lower, "helium") && strings.Contains(lower, "xhigh"):
		tier = "flagship"
	case strings.Contains(lower, "orchestrator"):
		tier = "flagship"
	case strings.HasSuffix(lower, "-low") || strings.Contains(lower, "flash"):
		tier = "fast"
	}
	rec := lower == "gemini-4-neon-high" || lower == "gemini-4-carbon-high" || lower == "gemini-4-hydrogen-high"
	parts := strings.Split(id, "-")
	for i, p := range parts {
		if len(p) > 0 {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return ModelOption{
		ID:          id,
		Label:       strings.Join(parts, " "),
		Tier:        tier,
		Recommended: rec,
	}
}

// linkAntigravityOAuthToken symlinks ONLY `$REAL_HOME/.gemini/antigravity-cli/antigravity-oauth-token`
// into `<slotHome>/.gemini/antigravity-cli/antigravity-oauth-token` when present on disk.
// File bytes are NEVER read or logged (N-08).
func linkAntigravityOAuthToken(slotHome string) error {
	realHome, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(realHome) == "" {
		return nil
	}
	srcToken := filepath.Join(realHome, ".gemini", "antigravity-cli", "antigravity-oauth-token")
	if _, err := os.Stat(srcToken); err != nil {
		return nil
	}
	dstDir := filepath.Join(slotHome, ".gemini", "antigravity-cli")
	if err := os.MkdirAll(dstDir, 0o700); err != nil {
		return err
	}
	dstToken := filepath.Join(dstDir, "antigravity-oauth-token")
	_ = os.Remove(dstToken)
	return os.Symlink(srcToken, dstToken)
}

func promptFilesHaveAntigravityManifest(files map[string][]byte) bool {
	for rel := range files {
		norm := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
		if norm == ".antigravity-plugin/plugin.json" || norm == "plugin.json" {
			return true
		}
	}
	return false
}

func dirHasAntigravityManifest(dir string) bool {
	for _, rel := range []string{".antigravity-plugin/plugin.json", "plugin.json"} {
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(rel))); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func wrapAntigravitySkillFiles(files map[string][]byte, pluginDest, fallbackName string) ([]string, error) {
	var skillRaw []byte
	for rel, data := range files {
		norm := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(rel)), "./")
		if strings.EqualFold(norm, "SKILL.md") {
			skillRaw = data
			break
		}
	}
	skillName := resolveBareSkillName(skillRaw, fallbackName, "plugin")
	if err := writePluginManifestJSON(filepath.Join(pluginDest, ".antigravity-plugin", "plugin.json"), skillName); err != nil {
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
	return writeContainedFiles(pluginDest, wrapped)
}

func wrapAntigravitySkillDir(srcDir, pluginDest, fallbackName string) ([]string, error) {
	skillRaw, _ := os.ReadFile(filepath.Join(srcDir, "SKILL.md"))
	skillName := resolveBareSkillName(skillRaw, fallbackName, "plugin")
	if err := writePluginManifestJSON(filepath.Join(pluginDest, ".antigravity-plugin", "plugin.json"), skillName); err != nil {
		return nil, err
	}
	skillDest := filepath.Join(pluginDest, "skills", skillName)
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

// buildAntigravityStreamJSONInput formats multi-turn stdin frames using Antigravity CLI 1.6.3's
// native `--input-format stream-json` NDJSON envelope:
// {"event":"user","message":{"role":"user","content":"..."}}
// (Claude Code uses {"type":"user",...}, which agy rejects with
// `stream input message is missing the "event" field`).
func buildAntigravityStreamJSONInput(turns []ScenarioTurn) []byte {
	var buf bytes.Buffer
	for _, t := range turns {
		frame := map[string]any{
			"event": "user",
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
