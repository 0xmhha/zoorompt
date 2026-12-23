package runners

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/capture"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

// OpenAIConfig configures OpenAIRunner (F-48, D-16).
type OpenAIConfig struct {
	Store      *store.Store
	Gate       *egress.Gate   // required; ALL outbound requests route through Gate.Prepare (N-01)
	Secrets    *secrets.Store // required; retrieves secrets.OpenAIAPIKey right before dialing
	BaseURL    string         // defaults to https://api.openai.com; customizable in tests
	HTTPClient *http.Client   // optional; defaults to hardened TLS >= 1.2, redirect-refusing client
	OSVersion  string         // defaults to CurrentOSVersion()
}

// OpenAIRunner calls the OpenAI Chat Completions API directly in controlled mode
// through egress.Gate.Prepare + Keychain OpenAIAPIKey, records full 9-segment
// ClassifyOpenAIRequest context turns (F-47), verifies answering models (F-07),
// and implements DirectModelClient for zero-tool inference.
type OpenAIRunner struct {
	cfg    OpenAIConfig
	client *http.Client
}

// NewOpenAIRunner constructs an OpenAIRunner with hardened defaults.
func NewOpenAIRunner(cfg OpenAIConfig) *OpenAIRunner {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		cfg.BaseURL = capture.OpenAIUpstreamBaseURL
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if strings.TrimSpace(cfg.OSVersion) == "" {
		cfg.OSVersion = CurrentOSVersion()
	}
	client := cfg.HTTPClient
	if client == nil {
		client = newHardenedHTTPClient(defaultRunTimeout)
	}
	return &OpenAIRunner{cfg: cfg, client: client}
}

func (r *OpenAIRunner) Name() string { return RunnerOpenAI }

func (r *OpenAIRunner) Version(_ context.Context) (string, error) {
	return "chat-completions-v1", nil
}

func (r *OpenAIRunner) Capabilities() Capabilities {
	return Capabilities{
		ReplaceSystemPrompt: true,
		CaptureSystemPrompt: true,
		CaptureFullContext:  true,
		NoPersistence:       true,
		ReportsModel:        true,
		ReportsCost:         true,
		ReportsLoaded:       false,
		LocalLoopbackOnly:   false,
		SkillInstall:        SkillInstallSystemPrompt,
	}
}

// Prepare validates controlled API-key requirements and builds the environment fingerprint.
func (r *OpenAIRunner) Prepare(ctx context.Context, spec RunSpec) (Prepared, error) {
	mode := strings.ToLower(strings.TrimSpace(spec.Mode))
	if mode == "" {
		mode = ModeControlled
	}
	if mode != ModeControlled {
		return Prepared{}, fmt.Errorf("%w: openai supports controlled mode only (got %q)", ErrUnsupportedMode, spec.Mode)
	}
	spec.Mode = mode

	authMode := strings.ToLower(strings.TrimSpace(spec.AuthMode))
	if authMode == "" {
		authMode = AuthModeAPIKey
	}
	if authMode != AuthModeAPIKey {
		return Prepared{}, fmt.Errorf("%w: openai requires api_key auth_mode (got %q)", ErrAPIKeyRequiredForControlled, authMode)
	}
	if !r.hasConfiguredAPIKey(ctx) {
		return Prepared{}, ErrAPIKeyRequiredForControlled
	}
	spec.AuthMode = authMode

	if strings.TrimSpace(spec.RunID) == "" {
		spec.RunID = store.NewULID()
	}
	if spec.MaxTokens <= 0 {
		spec.MaxTokens = defaultMaxTokens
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
	toolNames := make([]string, 0, len(spec.ToolDefs))
	for _, td := range spec.ToolDefs {
		if td.Name != "" {
			toolNames = append(toolNames, td.Name)
		}
	}

	ver, _ := r.Version(ctx)
	settingsHash := ComputeSettingsHash(map[string]any{
		"endpoint":   "/v1/chat/completions",
		"max_tokens": spec.MaxTokens,
		"mock_tools": len(spec.MockTools),
	}, mocked)

	env := store.Environment{
		Runner:        RunnerOpenAI,
		RunnerVersion: ver,
		Mode:          ModeControlled,
		AuthMode:      AuthModeAPIKey,
		Model:         spec.Model,
		Effort:        spec.Effort,
		Tools:         CanonicalToolsString(toolNames),
		SettingsHash:  settingsHash,
		AllowListHash: "",
		OS:            r.cfg.OSVersion,
	}
	env.ID = ComputeEnvironmentFingerprintWithOptions(env, FingerprintOptions{Mock: mocked})

	return Prepared{
		RunID:           spec.RunID,
		RunnerName:      RunnerOpenAI,
		Slot:            spec.Slot,
		SlotDir:         slot.SlotDir,
		HomeDir:         slot.HomeDir,
		WorkDir:         slot.WorkDir,
		TmpDir:          slot.TmpDir,
		Spec:            spec,
		ExcludedPrivate: slot.ExcludedPrivate,
		Mocked:          mocked,
		Environment:     env,
		PreparedAt:      time.Now().UTC(),
	}, nil
}

// Run executes single- or multi-turn Chat Completions runs through egress.Gate.Prepare,
// records ClassifyOpenAIRequest context turns (F-47), and verifies answering model (F-07).
func (r *OpenAIRunner) Run(ctx context.Context, p Prepared, sink EventSink) (RunResult, error) {
	if sink == nil {
		sink = NopEventSink{}
	}
	if r.cfg.Gate == nil {
		return RunResult{}, fmt.Errorf("%w: egress gate is required", ErrInvalidSpec)
	}
	if !r.hasConfiguredAPIKey(ctx) {
		return RunResult{}, ErrAPIKeyRequiredForControlled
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

	maxTokens := p.Spec.MaxTokens
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}

	var contextTurns []store.RunContextTurn
	var directTurns []trace.DirectTurnInput
	var rawFrames []any
	var lastSysHash, lastToolsHash string
	var totalCost float64
	turnSeq := 0
	var runErr error

	startAll := time.Now()

	for _, userText := range userTurns {
		conversation = append(conversation, map[string]any{
			"role":    "user",
			"content": userText,
		})

		for step := 0; step < maxMockToolLoopSteps; step++ {
			turnSeq++
			bodyObj := map[string]any{
				"model":      p.Spec.Model,
				"max_tokens": maxTokens,
				"messages":   conversation,
			}
			if effort := strings.TrimSpace(p.Spec.Effort); effort != "" {
				bodyObj["reasoning_effort"] = effort
			}
			if len(p.Spec.ToolDefs) > 0 {
				bodyObj["tools"] = buildOpenAIToolDefs(p.Spec.ToolDefs)
			}

			reqBytes, err := json.Marshal(bodyObj)
			if err != nil {
				return RunResult{}, fmt.Errorf("marshal openai request: %w", err)
			}

			// Egress gate Row 1/2 + INF-15 secret scan BEFORE dialing (N-01).
			transfer, err := r.cfg.Gate.Prepare(ctx, egress.Request{
				Actor:            actor,
				Target:           target,
				Destination:      "model_provider:openai",
				DestKind:         egress.DestModelProvider,
				Purpose:          egress.PurposeRun,
				DataClass:        dataClass,
				TriggeredByEvent: p.Spec.TriggeredByEvent,
				ContentType:      "application/json",
			}, reqBytes)
			if err != nil {
				return RunResult{}, err
			}
			outboundPayload := transfer.Payload

			segments, sysHash, toolsHash, sanitizedMsgs, classErr := capture.ClassifyOpenAIRequest(outboundPayload, p.ExcludedPrivate)
			if classErr == nil {
				if sysHash != "" {
					lastSysHash = sysHash
				}
				if toolsHash != "" {
					lastToolsHash = toolsHash
				}
			}

			turnStart := time.Now()
			resp, httpStatus, rawResp, callErr := r.doChatCompletionsRequest(ctx, outboundPayload)
			turnDurationMS := time.Since(turnStart).Milliseconds()

			if callErr != nil {
				if ctx.Err() != nil {
					return RunResult{
						RunID:                p.RunID,
						Status:               StatusCancelled,
						RequestedModel:       p.Spec.Model,
						ContextTurns:         contextTurns,
						ContextCaptureStatus: contextStatusFromTurns(contextTurns, lastSysHash),
						SystemPromptHash:     lastSysHash,
						ToolsHash:            lastToolsHash,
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

			cachedTokens := resp.Usage.PromptTokensDetails.CachedTokens
			turnCost := EstimateCostWithCacheUSD(
				firstNonEmptyStr(resp.Model, p.Spec.Model),
				resp.Usage.PromptTokens,
				cachedTokens,
				resp.Usage.CompletionTokens,
			)
			totalCost += turnCost

			persistDirectMetaBlobs(r.cfg.Store, outboundPayload, sysHash, toolsHash, false)
			ctxTurn := buildDirectContextTurn(r.cfg.Store, turnSeq, sysHash, toolsHash, sanitizedMsgs, segments, resp.Usage.PromptTokens, cachedTokens, resp.Usage.CompletionTokens)
			contextTurns = append(contextTurns, ctxTurn)
			sink.OnContextTurn(ctxTurn)

			var assistantText string
			var toolCalls []trace.DirectToolCall
			if len(resp.Choices) > 0 {
				msg := resp.Choices[0].Message
				assistantText = msg.Content
				assistantMsg := map[string]any{
					"role":    "assistant",
					"content": assistantText,
				}
				if len(msg.ToolCalls) > 0 {
					assistantMsg["tool_calls"] = msg.ToolCalls
					for _, tc := range msg.ToolCalls {
						var inp map[string]any
						if tc.Function.Arguments != "" {
							_ = json.Unmarshal([]byte(tc.Function.Arguments), &inp)
						}
						if inp == nil {
							inp = map[string]any{}
						}
						toolCalls = append(toolCalls, trace.DirectToolCall{
							ID:    tc.ID,
							Name:  tc.Function.Name,
							Input: inp,
						})
					}
				}
				conversation = append(conversation, assistantMsg)
			}

			var toolResults []trace.DirectToolResult
			if len(toolCalls) > 0 && len(p.Spec.MockTools) > 0 {
				for _, tc := range toolCalls {
					mockRes := matchMockToolResponse(tc, p.Spec.MockTools)
					toolResults = append(toolResults, trace.DirectToolResult{
						ToolUseID: tc.ID,
						Content:   mockRes.Content,
						IsError:   mockRes.IsError,
					})
					conversation = append(conversation, map[string]any{
						"role":         "tool",
						"tool_call_id": tc.ID,
						"content":      mockRes.Content,
					})
				}
			}

			directTurns = append(directTurns, trace.DirectTurnInput{
				TurnSeq:       turnSeq,
				Model:         resp.Model,
				AssistantText: assistantText,
				ToolCalls:     toolCalls,
				ToolResults:   toolResults,
				TokensIn:      resp.Usage.PromptTokens,
				TokensCached:  cachedTokens,
				TokensOut:     resp.Usage.CompletionTokens,
				CostUSD:       turnCost,
				DurationMS:    turnDurationMS,
				HTTPStatus:    httpStatus,
			})

			if len(toolResults) == 0 {
				break
			}
		}
		if runErr != nil {
			break
		}
	}

	norm := trace.NormalizeDirectAPITurns(directTurns)
	for _, step := range norm.Steps {
		sink.OnTraceStep(step)
	}

	modelMismatch := verifyAnsweredModels(p.Spec.Model, norm.AnsweredModels)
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
		CostUSD:              totalCost,
		CostSource:           CostSourcePriceTable,
		TokensIn:             norm.TokensIn,
		TokensCached:         norm.TokensCached,
		TokensOut:            norm.TokensOut,
		DurationMS:           time.Since(startAll).Milliseconds(),
		NumTurns:             norm.NumTurns,
		Environment:          p.Environment,
		Err:                  finalErr,
	}

	persistRunArtifacts(r.cfg.Store, &res, norm.StepDetails)
	return res, nil
}

// Complete executes a zero-tool Chat Completions call strictly via egress.Gate.Prepare.
func (r *OpenAIRunner) Complete(ctx context.Context, req DirectRequest) (DirectResponse, error) {
	if r.cfg.Gate == nil {
		return DirectResponse{}, fmt.Errorf("%w: egress gate is required", ErrInvalidSpec)
	}
	if strings.TrimSpace(req.Model) == "" {
		return DirectResponse{}, fmt.Errorf("%w: model is required", ErrInvalidSpec)
	}
	if !r.hasConfiguredAPIKey(ctx) {
		return DirectResponse{}, ErrAPIKeyRequiredForControlled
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

	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}

	// Zero tools are EVER passed in DirectModelClient.Complete (N-11).
	bodyObj := map[string]any{
		"model":      req.Model,
		"max_tokens": maxTokens,
		"messages":   msgs,
	}
	if effort := strings.TrimSpace(req.Effort); effort != "" {
		bodyObj["reasoning_effort"] = effort
	}
	if req.Temperature != nil {
		bodyObj["temperature"] = *req.Temperature
	}
	if req.JSONMode {
		bodyObj["response_format"] = map[string]any{"type": "json_object"}
	}

	reqBytes, err := json.Marshal(bodyObj)
	if err != nil {
		return DirectResponse{}, fmt.Errorf("marshal direct openai request: %w", err)
	}

	outboundPayload := reqBytes
	if req.PreAuthorized {
		if findings := egress.ScanSecrets(reqBytes); len(findings) > 0 {
			return DirectResponse{}, fmt.Errorf("%w: secret detected in pre-authorized request", egress.ErrSecretDetected)
		}
	} else {
		purpose := req.Purpose
		if purpose == "" {
			purpose = egress.PurposeReview
		}
		dataClass := resolveRunDataClass(req.DataClass)
		actor := req.Actor
		if actor == "" {
			actor = "host"
		}

		transfer, err := r.cfg.Gate.Prepare(ctx, egress.Request{
			Actor:                  actor,
			Target:                 req.Target,
			Destination:            "model_provider:openai",
			DestKind:               egress.DestModelProvider,
			Purpose:                purpose,
			DataClass:              dataClass,
			SameProvider:           req.SameProvider,
			SameAuthMode:           req.SameAuthMode,
			TriggeredByEvent:       req.TriggeredByEvent,
			AuthorConfirmedConsent: req.AuthorConfirmedConsent,
			ContentType:            "application/json",
		}, reqBytes)
		if err != nil {
			return DirectResponse{}, err
		}
		outboundPayload = transfer.Payload
	}

	start := time.Now()
	resp, _, _, err := r.doChatCompletionsRequest(ctx, outboundPayload)
	if err != nil {
		return DirectResponse{}, err
	}
	durMS := time.Since(start).Milliseconds()

	var text, finish string
	if len(resp.Choices) > 0 {
		text = resp.Choices[0].Message.Content
		finish = resp.Choices[0].FinishReason
	}
	answered := firstNonEmptyStr(resp.Model, req.Model)
	cached := resp.Usage.PromptTokensDetails.CachedTokens
	cost := EstimateCostWithCacheUSD(answered, resp.Usage.PromptTokens, cached, resp.Usage.CompletionTokens)

	return DirectResponse{
		Text:          text,
		AnsweredModel: answered,
		TokensIn:      resp.Usage.PromptTokens,
		TokensCached:  cached,
		TokensOut:     resp.Usage.CompletionTokens,
		CostUSD:       cost,
		CostSource:    CostSourcePriceTable,
		DurationMS:    durMS,
		StopReason:    finish,
	}, nil
}

// --- OpenAI Chat Completions Wire Types & Helpers ---

type openAIChatResponse struct {
	ID      string `json:"id"`
	Model   string `json:"model"`
	Choices []struct {
		Index        int    `json:"index"`
		FinishReason string `json:"finish_reason"`
		Message      struct {
			Role      string `json:"role"`
			Content   string `json:"content"`
			ToolCalls []struct {
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls,omitempty"`
		} `json:"message"`
	} `json:"choices"`
	Usage struct {
		PromptTokens        int64 `json:"prompt_tokens"`
		CompletionTokens    int64 `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens int64 `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error,omitempty"`
}

func (r *OpenAIRunner) doChatCompletionsRequest(ctx context.Context, payload []byte) (openAIChatResponse, int, []byte, error) {
	keyVal, err := r.cfg.Secrets.Get(ctx, secrets.OpenAIAPIKey)
	if err != nil {
		return openAIChatResponse{}, 0, nil, fmt.Errorf("%w: %v", ErrAPIKeyRequiredForControlled, err)
	}

	endpoint := r.cfg.BaseURL + "/v1/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return openAIChatResponse{}, 0, nil, fmt.Errorf("build openai HTTP request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	// Reveal Keychain key solely into outbound Authorization header (never URL/logs/blobs, N-08).
	httpReq.Header.Set("Authorization", "Bearer "+keyVal.RevealString())

	httpResp, err := r.client.Do(httpReq)
	if err != nil {
		return openAIChatResponse{}, 0, nil, fmt.Errorf("openai API request failed: %w", err)
	}
	defer httpResp.Body.Close()

	rawBody, err := readLimitedResponseBody(httpResp.Body, maxDirectAPIResponseBytes)
	if err != nil {
		return openAIChatResponse{}, httpResp.StatusCode, nil, fmt.Errorf("read openai response: %w", err)
	}

	var parsed openAIChatResponse
	_ = json.Unmarshal(rawBody, &parsed)

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		errMsg := fmt.Sprintf("http %d", httpResp.StatusCode)
		if parsed.Error != nil && parsed.Error.Message != "" {
			errMsg = fmt.Sprintf("http %d (%s): %s", httpResp.StatusCode, parsed.Error.Type, parsed.Error.Message)
		}
		return parsed, httpResp.StatusCode, rawBody, fmt.Errorf("openai API error: %s", errMsg)
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return openAIChatResponse{}, httpResp.StatusCode, rawBody, fmt.Errorf("decode openai response: %w", err)
	}
	return parsed, httpResp.StatusCode, rawBody, nil
}

func (r *OpenAIRunner) hasConfiguredAPIKey(ctx context.Context) bool {
	if r.cfg.Secrets == nil {
		return false
	}
	val, err := r.cfg.Secrets.Get(ctx, secrets.OpenAIAPIKey)
	return err == nil && len(val.Reveal()) > 0
}

func buildOpenAIToolDefs(defs []ToolDef) []map[string]any {
	out := make([]map[string]any, 0, len(defs))
	for _, d := range defs {
		schema := d.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        d.Name,
				"description": d.Description,
				"parameters":  schema,
			},
		})
	}
	return out
}
