package runners

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/capture"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

const defaultOllamaBaseURL = "http://127.0.0.1:11434"

// OllamaConfig configures the local loopback-only Ollama runner (F-48, D-10d, D-16, RT-10).
type OllamaConfig struct {
	BaseURL         string       // defaults to http://127.0.0.1:11434; verified strictly loopback at dial time
	Store           *store.Store // optional; persists CAS blobs when non-nil
	Gate            *egress.Gate // required; ALL HTTP calls execute strictly via Gate.DoLoopbackHTTP
	UseOpenAICompat bool         // false: native /api/chat (default); true: /v1/chat/completions
	OSVersion       string       // defaults to CurrentOSVersion()
}

// OllamaRunner executes local models strictly over dial-time verified loopback HTTP
// (127.0.0.0/8, ::1) with all 3xx redirects refused (D-10d, RT-10).
// Implements both Runner and DirectModelClient for local-only analysis (D-16, F-48).
type OllamaRunner struct {
	cfg OllamaConfig
}

// NewOllamaRunner constructs an OllamaRunner with loopback defaults.
func NewOllamaRunner(cfg OllamaConfig) *OllamaRunner {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		cfg.BaseURL = defaultOllamaBaseURL
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if strings.TrimSpace(cfg.OSVersion) == "" {
		cfg.OSVersion = CurrentOSVersion()
	}
	return &OllamaRunner{cfg: cfg}
}

func (r *OllamaRunner) Name() string { return RunnerOllama }

func (r *OllamaRunner) Capabilities() Capabilities {
	return Capabilities{
		ReplaceSystemPrompt: true,
		CaptureSystemPrompt: true,
		CaptureFullContext:  true,
		NoPersistence:       true,
		ReportsModel:        true,
		ReportsCost:         true,
		ReportsLoaded:       false,
		LocalLoopbackOnly:   true, // D-10d, D-16, F-48
		SkillInstall:        SkillInstallSystemPrompt,
	}
}

// Version queries GET /api/version strictly through egress.Gate.DoLoopbackHTTP (D-10d).
func (r *OllamaRunner) Version(ctx context.Context) (string, error) {
	if r.cfg.Gate == nil {
		return "", fmt.Errorf("%w: egress gate is required", ErrInvalidSpec)
	}
	endpoint := r.cfg.BaseURL + "/api/version"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", fmt.Errorf("build ollama version request: %w", err)
	}
	resp, err := r.cfg.Gate.DoLoopbackHTTP(ctx, egress.Request{
		Actor:       "host",
		Target:      "ollama:version",
		Destination: endpoint,
		DestKind:    egress.DestLoopbackModel,
		Purpose:     egress.PurposeRun,
		DataClass:   store.ClassShareable,
	}, httpReq)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	raw, err := readLimitedResponseBody(resp.Body, 1<<20)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("ollama version http %d", resp.StatusCode)
	}
	var payload struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &payload); err == nil && strings.TrimSpace(payload.Version) != "" {
		return strings.TrimSpace(payload.Version), nil
	}
	return "ollama-local", nil
}

// ListLocalModels queries GET /api/tags strictly through egress.Gate.DoLoopbackHTTP (D-10d)
// and returns the deduplicated list of locally installed Ollama model names (e.g., gemma3:latest,
// phi4:14b, custom Modelfiles) so callers can route arbitrary local models without hardcoded prefixes.
func (r *OllamaRunner) ListLocalModels(ctx context.Context) ([]string, error) {
	if r.cfg.Gate == nil {
		return nil, fmt.Errorf("%w: egress gate is required", ErrInvalidSpec)
	}
	endpoint := r.cfg.BaseURL + "/api/tags"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build ollama tags request: %w", err)
	}
	resp, err := r.cfg.Gate.DoLoopbackHTTP(ctx, egress.Request{
		Actor:       "host",
		Target:      "ollama:tags",
		Destination: endpoint,
		DestKind:    egress.DestLoopbackModel,
		Purpose:     egress.PurposeRun,
		DataClass:   store.ClassShareable,
	}, httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := readLimitedResponseBody(resp.Body, 4<<20)
	if err != nil {
		return nil, fmt.Errorf("read ollama /api/tags response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("ollama /api/tags http %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return parseOllamaTagsResponse(raw)
}

func parseOllamaTagsResponse(raw []byte) ([]string, error) {
	var payload struct {
		Models []struct {
			Name  string `json:"name"`
			Model string `json:"model"`
		} `json:"models"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("decode ollama /api/tags response: %w", err)
	}
	seen := make(map[string]struct{}, len(payload.Models))
	models := make([]string, 0, len(payload.Models))
	for _, m := range payload.Models {
		name := strings.TrimSpace(m.Name)
		if name == "" {
			name = strings.TrimSpace(m.Model)
		}
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		models = append(models, name)
	}
	return models, nil
}

// Prepare validates the controlled local-loopback spec and computes the environment fingerprint.
func (r *OllamaRunner) Prepare(ctx context.Context, spec RunSpec) (Prepared, error) {
	mode := strings.ToLower(strings.TrimSpace(spec.Mode))
	if mode == "" {
		mode = ModeControlled
	}
	if mode != ModeControlled {
		return Prepared{}, fmt.Errorf("%w: ollama supports controlled mode only (got %q)", ErrUnsupportedMode, spec.Mode)
	}
	spec.Mode = mode
	spec.AuthMode = AuthModeLocal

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

	ver, err := r.Version(ctx)
	if err != nil {
		// Propagate loopback bypass errors immediately (RT-10), otherwise fall back cleanly if version endpoint is absent on OpenAI-compat mocks.
		if isLoopbackSecurityError(err) {
			return Prepared{}, err
		}
		ver = "ollama-local"
	}

	settingsHash := ComputeSettingsHash(map[string]any{
		"openai_compat": r.cfg.UseOpenAICompat,
		"max_tokens":    spec.MaxTokens,
	}, false)

	env := store.Environment{
		Runner:        RunnerOllama,
		RunnerVersion: ver,
		Mode:          ModeControlled,
		AuthMode:      AuthModeLocal,
		Model:         spec.Model,
		Effort:        spec.Effort,
		Tools:         "[]",
		SettingsHash:  settingsHash,
		AllowListHash: "",
		OS:            r.cfg.OSVersion,
	}
	env.ID = ComputeEnvironmentFingerprint(env)

	return Prepared{
		RunID:           spec.RunID,
		RunnerName:      RunnerOllama,
		Slot:            spec.Slot,
		SlotDir:         slot.SlotDir,
		HomeDir:         slot.HomeDir,
		WorkDir:         slot.WorkDir,
		TmpDir:          slot.TmpDir,
		Spec:            spec,
		ExcludedPrivate: slot.ExcludedPrivate,
		Environment:     env,
		PreparedAt:      time.Now().UTC(),
	}, nil
}

// Run executes single- or multi-turn inference against the local Ollama server STRICTLY through
// egress.Gate.DoLoopbackHTTP (D-10d, RT-10), records full RunContextTurn ledgers, and normalizes trace steps.
func (r *OllamaRunner) Run(ctx context.Context, p Prepared, sink EventSink) (RunResult, error) {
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

	userTurns := collectScenarioMessages(p.Spec)
	if len(userTurns) == 0 {
		return RunResult{}, fmt.Errorf("%w: message or scenario turns required", ErrInvalidSpec)
	}

	sysPrompt := resolveSystemPromptText(p.Spec)
	var conversation []map[string]any
	if sysPrompt != "" {
		conversation = append(conversation, map[string]any{
			"role":    "system",
			"content": sysPrompt,
		})
	}

	var contextTurns []store.RunContextTurn
	var directTurns []trace.DirectTurnInput
	var rawFrames []any
	var lastSysHash, lastToolsHash string
	var runErr error

	startAll := time.Now()

	for idx, userText := range userTurns {
		turnSeq := idx + 1
		conversation = append(conversation, map[string]any{
			"role":    "user",
			"content": userText,
		})

		reqBytes, endpoint, err := r.buildChatPayload(p.Spec.Model, conversation, p.Spec.MaxTokens, nil, false)
		if err != nil {
			return RunResult{}, err
		}

		segments, sysHash, toolsHash, sanitizedMsgs, classErr := capture.ClassifyOpenAIRequest(reqBytes, p.ExcludedPrivate)
		if classErr == nil {
			if sysHash != "" {
				lastSysHash = sysHash
			}
			if toolsHash != "" {
				lastToolsHash = toolsHash
			}
		}

		turnStart := time.Now()
		parsed, httpStatus, rawResp, callErr := r.doLoopbackChat(ctx, egress.Request{
			Actor:            actor,
			Target:           target,
			Destination:      endpoint,
			DestKind:         egress.DestLoopbackModel,
			Purpose:          egress.PurposeRun,
			DataClass:        dataClass,
			TriggeredByEvent: p.Spec.TriggeredByEvent,
		}, endpoint, reqBytes)
		turnDurationMS := time.Since(turnStart).Milliseconds()

		if callErr != nil {
			// Immediately propagate loopback/egress security denials (D-10d, RT-10).
			if isLoopbackSecurityError(callErr) {
				return RunResult{}, callErr
			}
			if ctx.Err() != nil {
				return RunResult{
					RunID:                p.RunID,
					Status:               StatusCancelled,
					RequestedModel:       p.Spec.Model,
					ContextTurns:         contextTurns,
					ContextCaptureStatus: contextStatusFromTurns(contextTurns, lastSysHash),
					SystemPromptHash:     lastSysHash,
					ToolsHash:            lastToolsHash,
					CostSource:           CostSourceZeroLocal,
					DurationMS:           time.Since(startAll).Milliseconds(),
					Environment:          p.Environment,
					Err:                  ctx.Err(),
				}, nil
			}
			runErr = callErr
			directTurns = append(directTurns, trace.DirectTurnInput{
				TurnSeq:      turnSeq,
				Model:        p.Spec.Model,
				DurationMS:   turnDurationMS,
				HTTPStatus:   httpStatus,
				ErrorMessage: callErr.Error(),
			})
			break
		}

		rawFrames = append(rawFrames, map[string]any{
			"turn":     turnSeq,
			"response": json.RawMessage(rawResp),
		})

		persistDirectMetaBlobs(r.cfg.Store, reqBytes, sysHash, toolsHash, false)
		ctxTurn := buildDirectContextTurn(r.cfg.Store, turnSeq, sysHash, toolsHash, sanitizedMsgs, segments, parsed.TokensIn, 0, parsed.TokensOut)
		contextTurns = append(contextTurns, ctxTurn)
		sink.OnContextTurn(ctxTurn)

		conversation = append(conversation, map[string]any{
			"role":    "assistant",
			"content": parsed.Text,
		})

		directTurns = append(directTurns, trace.DirectTurnInput{
			TurnSeq:       turnSeq,
			Model:         parsed.Model,
			AssistantText: parsed.Text,
			TokensIn:      parsed.TokensIn,
			TokensOut:     parsed.TokensOut,
			CostUSD:       0,
			DurationMS:    turnDurationMS,
			HTTPStatus:    httpStatus,
		})
	}

	norm := trace.NormalizeDirectAPITurns(directTurns)
	for _, step := range norm.Steps {
		sink.OnTraceStep(step)
	}

	modelMismatch := verifyOllamaAnsweredModels(p.Spec.Model, norm.AnsweredModels)
	rawTraceBytes, _ := json.Marshal(rawFrames)

	var writtenFiles map[string][]byte
	allExcluded := append([]string(nil), p.ExcludedPrivate...)
	if p.WorkDir != "" {
		wf, postExcl, _ := CollectWorkdirFiles(p.WorkDir)
		writtenFiles = wf
		allExcluded = dedupSortedStrings(append(allExcluded, postExcl...))
	} else {
		writtenFiles = map[string][]byte{}
	}

	status := StatusPassed
	var finalErr error
	switch {
	case norm.EnvFailureReason != "":
		status = StatusEnvFailed
		finalErr = runErr
	case modelMismatch:
		status = StatusFailed
		finalErr = fmt.Errorf("%w: requested %q, answered %v", ErrModelMismatch, p.Spec.Model, norm.AnsweredModels)
	case runErr != nil || norm.StreamIsError:
		status = StatusFailed
		finalErr = runErr
	}

	res := RunResult{
		RunID:                p.RunID,
		Status:               status,
		EnvFailureReason:     norm.EnvFailureReason,
		ModelMismatch:        modelMismatch,
		RequestedModel:       p.Spec.Model,
		AnsweredModels:       norm.AnsweredModels,
		FinalReply:           norm.FinalReply,
		WrittenFiles:         writtenFiles,
		ExcludedPrivate:      allExcluded,
		RawTrace:             rawTraceBytes,
		CleanedTrace:         norm.CleanedTraceJSON,
		LoadedList:           norm.LoadedList,
		Steps:                norm.Steps,
		BehaviourEvents:      norm.BehaviourEvents,
		ContextTurns:         contextTurns,
		ContextCaptureStatus: contextStatusFromTurns(contextTurns, lastSysHash),
		SystemPromptHash:     lastSysHash,
		ToolsHash:            lastToolsHash,
		CostUSD:              0,
		CostSource:           CostSourceZeroLocal,
		TokensIn:             norm.TokensIn,
		TokensOut:            norm.TokensOut,
		DurationMS:           time.Since(startAll).Milliseconds(),
		NumTurns:             norm.NumTurns,
		Environment:          p.Environment,
		Err:                  finalErr,
	}

	persistRunArtifacts(r.cfg.Store, &res, norm.StepDetails)
	return res, nil
}

// Complete executes a zero-tool local loopback completion strictly via egress.Gate.DoLoopbackHTTP
// (eligible for local-only analysis, judge, and suggestions per D-10a, D-10d, D-16, F-48).
func (r *OllamaRunner) Complete(ctx context.Context, req DirectRequest) (DirectResponse, error) {
	if r.cfg.Gate == nil {
		return DirectResponse{}, fmt.Errorf("%w: egress gate is required", ErrInvalidSpec)
	}
	if strings.TrimSpace(req.Model) == "" {
		return DirectResponse{}, fmt.Errorf("%w: model is required", ErrInvalidSpec)
	}

	msgs := make([]map[string]any, 0, len(req.Messages)+2)
	if req.SystemPrompt != "" {
		msgs = append(msgs, map[string]any{
			"role":    "system",
			"content": req.SystemPrompt,
		})
	}
	msgs = append(msgs, buildDirectMessages(req)...)
	if len(msgs) == 0 {
		return DirectResponse{}, fmt.Errorf("%w: userPrompt or messages required", ErrInvalidSpec)
	}

	reqBytes, endpoint, err := r.buildChatPayload(req.Model, msgs, req.MaxTokens, req.Temperature, req.JSONMode)
	if err != nil {
		return DirectResponse{}, err
	}

	purpose := req.Purpose
	if purpose == "" {
		purpose = egress.PurposeAnalyse
	}
	dataClass := resolveRunDataClass(req.DataClass)
	actor := req.Actor
	if actor == "" {
		actor = "host"
	}

	start := time.Now()
	parsed, _, _, err := r.doLoopbackChat(ctx, egress.Request{
		Actor:            actor,
		Target:           req.Target,
		Destination:      endpoint,
		DestKind:         egress.DestLoopbackModel,
		Purpose:          purpose,
		DataClass:        dataClass,
		TriggeredByEvent: req.TriggeredByEvent,
	}, endpoint, reqBytes)
	if err != nil {
		return DirectResponse{}, err
	}

	return DirectResponse{
		Text:          parsed.Text,
		AnsweredModel: firstNonEmptyStr(parsed.Model, req.Model),
		TokensIn:      parsed.TokensIn,
		TokensOut:     parsed.TokensOut,
		CostUSD:       0,
		CostSource:    CostSourceZeroLocal,
		DurationMS:    time.Since(start).Milliseconds(),
		StopReason:    parsed.StopReason,
	}, nil
}

// --- Ollama Native (/api/chat) & OpenAI-Compat (/v1/chat/completions) Wire Helpers ---

type ollamaChatParsed struct {
	Model      string
	Text       string
	TokensIn   int64
	TokensOut  int64
	StopReason string
}

func (r *OllamaRunner) buildChatPayload(model string, messages []map[string]any, maxTokens int, temp *float64, jsonMode bool) ([]byte, string, error) {
	if r.cfg.UseOpenAICompat {
		body := map[string]any{
			"model":    model,
			"messages": messages,
			"stream":   false,
		}
		if maxTokens > 0 {
			body["max_tokens"] = maxTokens
		}
		if temp != nil {
			body["temperature"] = *temp
		}
		if jsonMode {
			body["response_format"] = map[string]any{"type": "json_object"}
		}
		b, err := json.Marshal(body)
		return b, r.cfg.BaseURL + "/v1/chat/completions", err
	}

	body := map[string]any{
		"model":    model,
		"messages": messages,
		"stream":   false,
	}
	options := map[string]any{}
	if maxTokens > 0 {
		options["num_predict"] = maxTokens
	}
	if temp != nil {
		options["temperature"] = *temp
	}
	if len(options) > 0 {
		body["options"] = options
	}
	if jsonMode {
		body["format"] = "json"
	}
	b, err := json.Marshal(body)
	return b, r.cfg.BaseURL + "/api/chat", err
}

func (r *OllamaRunner) doLoopbackChat(ctx context.Context, egressReq egress.Request, endpoint string, payload []byte) (ollamaChatParsed, int, []byte, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return ollamaChatParsed{}, 0, nil, fmt.Errorf("build ollama HTTP request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	// STRICT D-10d / RT-10 enforcement: ALL Ollama traffic routes through Gate.DoLoopbackHTTP.
	httpResp, err := r.cfg.Gate.DoLoopbackHTTP(ctx, egressReq, httpReq)
	if err != nil {
		return ollamaChatParsed{}, 0, nil, err
	}
	defer httpResp.Body.Close()

	rawBody, err := readLimitedResponseBody(httpResp.Body, maxDirectAPIResponseBytes)
	if err != nil {
		return ollamaChatParsed{}, httpResp.StatusCode, nil, fmt.Errorf("read ollama response: %w", err)
	}

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		return ollamaChatParsed{}, httpResp.StatusCode, rawBody, fmt.Errorf("ollama http %d: %s", httpResp.StatusCode, strings.TrimSpace(string(rawBody)))
	}

	if r.cfg.UseOpenAICompat {
		var oa openAIChatResponse
		if err := json.Unmarshal(rawBody, &oa); err != nil {
			return ollamaChatParsed{}, httpResp.StatusCode, rawBody, fmt.Errorf("decode ollama openai-compat response: %w", err)
		}
		var text, finish string
		if len(oa.Choices) > 0 {
			text = oa.Choices[0].Message.Content
			finish = oa.Choices[0].FinishReason
		}
		return ollamaChatParsed{
			Model:      oa.Model,
			Text:       text,
			TokensIn:   oa.Usage.PromptTokens,
			TokensOut:  oa.Usage.CompletionTokens,
			StopReason: finish,
		}, httpResp.StatusCode, rawBody, nil
	}

	var native struct {
		Model   string `json:"model"`
		Message struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"message"`
		DoneReason      string `json:"done_reason"`
		PromptEvalCount int64  `json:"prompt_eval_count"`
		EvalCount       int64  `json:"eval_count"`
		Error           string `json:"error"`
	}
	if err := json.Unmarshal(rawBody, &native); err != nil {
		return ollamaChatParsed{}, httpResp.StatusCode, rawBody, fmt.Errorf("decode ollama /api/chat response: %w", err)
	}
	if native.Error != "" {
		return ollamaChatParsed{}, httpResp.StatusCode, rawBody, fmt.Errorf("ollama error: %s", native.Error)
	}
	return ollamaChatParsed{
		Model:      native.Model,
		Text:       native.Message.Content,
		TokensIn:   native.PromptEvalCount,
		TokensOut:  native.EvalCount,
		StopReason: native.DoneReason,
	}, httpResp.StatusCode, rawBody, nil
}

func isLoopbackSecurityError(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, egress.ErrNonLoopbackAddress) ||
		errors.Is(err, egress.ErrRedirectRefused) ||
		errors.Is(err, egress.ErrEgressDenied) ||
		errors.Is(err, egress.ErrConsentRequired) ||
		errors.Is(err, egress.ErrSecretDetected)
}

func verifyOllamaAnsweredModels(requested string, answered []string) bool {
	req := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(requested)), ":latest")
	if req == "" || len(answered) == 0 {
		return false
	}
	for _, got := range answered {
		g := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(got)), ":latest")
		if g == "" || g == "unverified" {
			continue
		}
		if g != req {
			return true
		}
	}
	return false
}
