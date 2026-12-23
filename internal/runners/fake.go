package runners

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

// FakeScript configures one deterministic scripted run for FakeRunner.
type FakeScript struct {
	Reply            string
	StreamJSON       []byte // optional Claude stream-json fixture replayed through trace.NormalizeClaudeStream
	WrittenFiles     map[string][]byte
	ContextTurns     []store.RunContextTurn
	SystemPromptHash string
	ToolsHash        string
	Latency          time.Duration
	CostUSD          float64
	TokensIn         int64
	TokensCached     int64
	TokensOut        int64
	AnsweredModel    string // set different from spec.Model to inject F-07 model mismatch
	EnvFailureReason string // non-empty injects status="env_failed"
	Status           string // explicit status override
	Err              error
	PID              int
}

// FakeCall records one execution invocation against FakeRunner for test assertions.
type FakeCall struct {
	RunID      string
	Slot       int
	SlotDir    string
	WorkDir    string
	Spec       RunSpec
	StartedAt  time.Time
	FinishedAt time.Time
}

// FakeRunner is a thread-safe deterministic test runner supporting scripted replies,
// stream-json fixtures, latency, cost, model mismatch, env failure, context turns,
// and DirectModelClient.Complete (used by engine, tutorial, and api test suites).
type FakeRunner struct {
	mu              sync.Mutex
	RunnerName      string
	VersionVal      string
	CapabilitiesVal Capabilities
	OSVersion       string
	Store           *store.Store
	Gate            *egress.Gate

	Scripts       []FakeScript
	scriptIdx     int
	DirectScripts []DirectResponse
	directIdx     int

	// Optional custom callbacks overriding scripted behavior.
	OnRun      func(ctx context.Context, p Prepared, sink EventSink) (RunResult, error)
	OnComplete func(ctx context.Context, req DirectRequest) (DirectResponse, error)

	Calls       []FakeCall
	DirectCalls []DirectRequest
}

// NewFakeRunner constructs a FakeRunner with sensible defaults.
func NewFakeRunner(scripts ...FakeScript) *FakeRunner {
	return &FakeRunner{
		RunnerName: RunnerFake,
		VersionVal: "fake-1.0.0",
		CapabilitiesVal: Capabilities{
			ReplaceSystemPrompt: true,
			CaptureSystemPrompt: true,
			CaptureFullContext:  true,
			NoPersistence:       true,
			ReportsModel:        true,
			ReportsCost:         true,
			ReportsLoaded:       true,
			LocalLoopbackOnly:   false,
			SkillInstall:        SkillInstallPluginDir,
		},
		OSVersion: CurrentOSVersion(),
		Scripts:   scripts,
	}
}

func (f *FakeRunner) Name() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.RunnerName == "" {
		return RunnerFake
	}
	return f.RunnerName
}

func (f *FakeRunner) Version(_ context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.VersionVal == "" {
		return "fake-1.0.0", nil
	}
	return f.VersionVal, nil
}

// SetVersion updates FakeRunner's reported version mid-experiment to test F-08 fingerprint drift.
func (f *FakeRunner) SetVersion(v string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.VersionVal = v
}

func (f *FakeRunner) Capabilities() Capabilities {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.CapabilitiesVal
}

// RecordedCalls returns a thread-safe snapshot of all Run invocations.
func (f *FakeRunner) RecordedCalls() []FakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]FakeCall, len(f.Calls))
	copy(out, f.Calls)
	return out
}

// RecordedDirectCalls returns a thread-safe snapshot of all DirectModelClient.Complete calls.
func (f *FakeRunner) RecordedDirectCalls() []DirectRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]DirectRequest, len(f.DirectCalls))
	copy(out, f.DirectCalls)
	return out
}

func (f *FakeRunner) Prepare(ctx context.Context, spec RunSpec) (Prepared, error) {
	mode := strings.ToLower(strings.TrimSpace(spec.Mode))
	if mode == "" {
		mode = ModeControlled
	}
	spec.Mode = mode

	authMode := strings.ToLower(strings.TrimSpace(spec.AuthMode))
	if authMode == "" {
		if f.Capabilities().LocalLoopbackOnly {
			authMode = AuthModeLocal
		} else if mode == ModeControlled {
			authMode = AuthModeAPIKey
		} else {
			authMode = AuthModeOAuth
		}
	}
	spec.AuthMode = authMode

	if strings.TrimSpace(spec.RunID) == "" {
		spec.RunID = store.NewULID()
	}

	var slot SlotPaths
	if strings.TrimSpace(spec.SlotDir) != "" {
		var err error
		slot, err = PrepareSlot(spec.SlotDir, spec.InputFiles)
		if err != nil {
			return Prepared{}, err
		}
	}

	mocked := len(spec.MockTools) > 0
	ver, _ := f.Version(ctx)
	f.mu.Lock()
	osVer := f.OSVersion
	if osVer == "" {
		osVer = CurrentOSVersion()
	}
	f.mu.Unlock()

	allowList := buildClaudeAllowList(spec.AllowList, slot.WorkDir, spec.DeclaredMCPs)
	settingsHash := ComputeSettingsHash(map[string]any{
		"fake":       true,
		"mock_tools": len(spec.MockTools),
	}, mocked)

	env := store.Environment{
		Runner:        f.Name(),
		RunnerVersion: ver,
		Mode:          mode,
		AuthMode:      authMode,
		Model:         spec.Model,
		Effort:        spec.Effort,
		Tools:         CanonicalToolsString(spec.AllowedTools),
		SettingsHash:  settingsHash,
		AllowListHash: trace.HashAllowList(*allowList),
		OS:            osVer,
	}
	env.ID = ComputeEnvironmentFingerprintWithOptions(env, FingerprintOptions{Mock: mocked})

	return Prepared{
		RunID:           spec.RunID,
		RunnerName:      f.Name(),
		Slot:            spec.Slot,
		SlotDir:         slot.SlotDir,
		HomeDir:         slot.HomeDir,
		WorkDir:         slot.WorkDir,
		TmpDir:          slot.TmpDir,
		Spec:            spec,
		ExcludedPrivate: slot.ExcludedPrivate,
		Mocked:          mocked,
		AllowList:       allowList,
		Environment:     env,
		PreparedAt:      time.Now().UTC(),
	}, nil
}

func (f *FakeRunner) Run(ctx context.Context, p Prepared, sink EventSink) (RunResult, error) {
	if sink == nil {
		sink = NopEventSink{}
	}

	// Optional egress gate enforcement when configured.
	if f.Gate != nil {
		destKind := egress.DestModelProvider
		dest := "model_provider:fake"
		if f.Capabilities().LocalLoopbackOnly {
			destKind = egress.DestLoopbackModel
			dest = "http://127.0.0.1:11434"
		}
		if _, err := f.Gate.Prepare(ctx, egress.Request{
			Actor:            firstNonEmptyStr(p.Spec.Actor, "host"),
			Target:           firstNonEmptyStr(p.Spec.Target, "run:"+p.RunID),
			Destination:      dest,
			DestKind:         destKind,
			Purpose:          egress.PurposeRun,
			DataClass:        resolveRunDataClass(p.Spec.DataClass),
			TriggeredByEvent: p.Spec.TriggeredByEvent,
		}, buildRunScanPayload(p.Spec)); err != nil {
			return RunResult{}, err
		}
	}

	started := time.Now()
	call := FakeCall{
		RunID:     p.RunID,
		Slot:      p.Slot,
		SlotDir:   p.SlotDir,
		WorkDir:   p.WorkDir,
		Spec:      p.Spec,
		StartedAt: started,
	}

	f.mu.Lock()
	onRun := f.OnRun
	var script FakeScript
	if len(f.Scripts) > 0 {
		idx := f.scriptIdx
		if idx >= len(f.Scripts) {
			idx = len(f.Scripts) - 1
		}
		script = f.Scripts[idx]
		f.scriptIdx++
	}
	f.mu.Unlock()

	if onRun != nil {
		res, err := onRun(ctx, p, sink)
		call.FinishedAt = time.Now()
		f.mu.Lock()
		f.Calls = append(f.Calls, call)
		f.mu.Unlock()
		return res, err
	}

	if script.PID > 0 {
		sink.OnProcessStart(script.PID)
	}

	if script.Latency > 0 {
		timer := time.NewTimer(script.Latency)
		select {
		case <-ctx.Done():
			timer.Stop()
			call.FinishedAt = time.Now()
			f.mu.Lock()
			f.Calls = append(f.Calls, call)
			f.mu.Unlock()
			return RunResult{
				RunID:          p.RunID,
				Status:         StatusCancelled,
				RequestedModel: p.Spec.Model,
				DurationMS:     time.Since(started).Milliseconds(),
				Environment:    p.Environment,
				Err:            ctx.Err(),
			}, nil
		case <-timer.C:
		}
	}

	if script.Err != nil {
		call.FinishedAt = time.Now()
		f.mu.Lock()
		f.Calls = append(f.Calls, call)
		f.mu.Unlock()
		return RunResult{}, script.Err
	}

	// Write scripted files into WorkDir (including any private/ files to exercise F-10 unread deletion).
	writtenFiles := make(map[string][]byte)
	allExcluded := append([]string(nil), p.ExcludedPrivate...)
	if p.WorkDir != "" {
		for rel, content := range script.WrittenFiles {
			dest := filepath.Join(p.WorkDir, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(dest), 0o700); err == nil {
				_ = os.WriteFile(dest, content, 0o600)
			}
		}
		wf, postExcl, _ := CollectWorkdirFiles(p.WorkDir)
		writtenFiles = wf
		allExcluded = dedupSortedStrings(append(allExcluded, postExcl...))
	} else {
		for k, v := range script.WrittenFiles {
			if hasPrivateSegment(filepath.ToSlash(k)) {
				allExcluded = append(allExcluded, filepath.ToSlash(k))
				continue
			}
			cp := make([]byte, len(v))
			copy(cp, v)
			writtenFiles[filepath.ToSlash(k)] = cp
		}
		allExcluded = dedupSortedStrings(allExcluded)
	}

	// Emit scripted context turns.
	contextTurns := make([]store.RunContextTurn, len(script.ContextTurns))
	copy(contextTurns, script.ContextTurns)
	for _, ct := range contextTurns {
		sink.OnContextTurn(ct)
	}

	var norm trace.NormalizedTrace
	var rawTrace []byte
	if len(script.StreamJSON) > 0 {
		rawTrace = script.StreamJSON
		n, err := trace.NormalizeClaudeStream(script.StreamJSON, p.Spec.AllowedCommands, p.AllowList)
		if err == nil {
			norm = n
		}
	} else {
		model := firstNonEmptyStr(script.AnsweredModel, p.Spec.Model, "fake-model")
		reply := script.Reply
		if reply == "" {
			reply = "ok"
		}
		tokIn := script.TokensIn
		tokOut := script.TokensOut
		if tokIn == 0 {
			tokIn = 100
		}
		if tokOut == 0 {
			tokOut = 25
		}
		cost := script.CostUSD
		if cost == 0 {
			cost = EstimateCostWithCacheUSD(model, tokIn, script.TokensCached, tokOut)
		}
		norm = trace.NormalizeDirectAPITurns([]trace.DirectTurnInput{{
			TurnSeq:       1,
			Model:         model,
			AssistantText: reply,
			TokensIn:      tokIn,
			TokensOut:     tokOut,
			TokensCached:  script.TokensCached,
			CostUSD:       cost,
			DurationMS:    time.Since(started).Milliseconds(),
		}})
		rawTrace, _ = json.Marshal(map[string]any{
			"model": model,
			"reply": reply,
		})
	}

	if script.AnsweredModel != "" {
		norm.AnsweredModels = []string{script.AnsweredModel}
	}
	if script.Reply != "" && len(script.StreamJSON) == 0 {
		norm.FinalReply = script.Reply
	}

	envReason := firstNonEmptyStr(script.EnvFailureReason, norm.EnvFailureReason)
	modelMismatch := verifyAnsweredModels(p.Spec.Model, norm.AnsweredModels)

	for _, step := range norm.Steps {
		sink.OnTraceStep(step)
	}

	costUSD := script.CostUSD
	if costUSD == 0 {
		costUSD = norm.TotalCostUSD
	}
	tokensIn := script.TokensIn
	if tokensIn == 0 {
		tokensIn = norm.TokensIn
	}
	tokensOut := script.TokensOut
	if tokensOut == 0 {
		tokensOut = norm.TokensOut
	}
	tokensCached := script.TokensCached
	if tokensCached == 0 {
		tokensCached = norm.TokensCached
	}

	status := script.Status
	var finalErr error
	if status == "" {
		switch {
		case envReason != "":
			status = StatusEnvFailed
		case modelMismatch:
			status = StatusFailed
			finalErr = fmt.Errorf("%w: requested %q, answered %v", ErrModelMismatch, p.Spec.Model, norm.AnsweredModels)
		case norm.StreamIsError:
			status = StatusFailed
		default:
			status = StatusPassed
		}
	}

	sysHash := script.SystemPromptHash
	toolsHash := script.ToolsHash
	if sysHash == "" && len(contextTurns) > 0 {
		sysHash = contextTurns[0].SystemPromptHash
	}
	if toolsHash == "" && len(contextTurns) > 0 {
		toolsHash = contextTurns[0].ToolsHash
	}

	durMS := time.Since(started).Milliseconds()
	if norm.DurationMS > 0 {
		durMS = norm.DurationMS
	}

	res := RunResult{
		RunID:                p.RunID,
		Status:               status,
		EnvFailureReason:     envReason,
		ModelMismatch:        modelMismatch,
		RequestedModel:       p.Spec.Model,
		AnsweredModels:       norm.AnsweredModels,
		FinalReply:           norm.FinalReply,
		WrittenFiles:         writtenFiles,
		ExcludedPrivate:      allExcluded,
		RawTrace:             rawTrace,
		CleanedTrace:         norm.CleanedTraceJSON,
		LoadedList:           norm.LoadedList,
		Steps:                norm.Steps,
		BehaviourEvents:      norm.BehaviourEvents,
		ContextTurns:         contextTurns,
		ContextCaptureStatus: contextStatusFromTurns(contextTurns, sysHash),
		SystemPromptHash:     sysHash,
		ToolsHash:            toolsHash,
		CostUSD:              costUSD,
		CostSource:           CostSourceReported,
		TokensIn:             tokensIn,
		TokensCached:         tokensCached,
		TokensOut:            tokensOut,
		DurationMS:           durMS,
		NumTurns:             norm.NumTurns,
		Environment:          p.Environment,
		Err:                  finalErr,
	}

	persistRunArtifacts(f.Store, &res, norm.StepDetails)

	call.FinishedAt = time.Now()
	f.mu.Lock()
	f.Calls = append(f.Calls, call)
	f.mu.Unlock()

	return res, nil
}

// Complete implements DirectModelClient deterministically for judge/review/analyse/plugin unit tests.
func (f *FakeRunner) Complete(ctx context.Context, req DirectRequest) (DirectResponse, error) {
	f.mu.Lock()
	f.DirectCalls = append(f.DirectCalls, req)
	onComplete := f.OnComplete
	var scripted *DirectResponse
	if len(f.DirectScripts) > 0 {
		idx := f.directIdx
		if idx >= len(f.DirectScripts) {
			idx = len(f.DirectScripts) - 1
		}
		cp := f.DirectScripts[idx]
		scripted = &cp
		f.directIdx++
	}
	f.mu.Unlock()

	if onComplete != nil {
		return onComplete(ctx, req)
	}
	if scripted != nil {
		if scripted.AnsweredModel == "" {
			scripted.AnsweredModel = req.Model
		}
		if scripted.CostSource == "" {
			scripted.CostSource = CostSourceReported
		}
		return *scripted, nil
	}
	return DirectResponse{
		Text:          `{"result":"pass","reason":"fake ok"}`,
		AnsweredModel: firstNonEmptyStr(req.Model, "fake-model"),
		TokensIn:      50,
		TokensOut:     12,
		CostUSD:       0.0005,
		CostSource:    CostSourceReported,
		DurationMS:    1,
		StopReason:    "end_turn",
	}, nil
}
