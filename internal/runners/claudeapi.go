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

const (
	defaultAnthropicAPIVersion = "2023-06-01"
	maxMockToolLoopSteps       = 16
	maxDirectAPIResponseBytes  = 16 << 20
)

// ClaudeAPIConfig configures ClaudeAPIRunner (F-35, F-39, F-47).
type ClaudeAPIConfig struct {
	Store      *store.Store
	Gate       *egress.Gate   // required; ALL outbound requests route through Gate.Prepare (N-01)
	Secrets    *secrets.Store // required; retrieves secrets.AnthropicAPIKey right before dialing
	BaseURL    string         // defaults to https://api.anthropic.com; customizable in tests
	APIVersion string         // defaults to "2023-06-01"
	HTTPClient *http.Client   // optional; defaults to hardened TLS >= 1.2, redirect-refusing client
	OSVersion  string         // defaults to CurrentOSVersion()
}

// ClaudeAPIRunner calls the Anthropic Messages API directly in controlled mode,
// recording full 9-segment RunContextTurn ledgers (F-47), supporting multi-turn scenarios
// with optional mocked tool replay (F-39), and implementing DirectModelClient for
// zero-tool judge/review/analyse inference.
type ClaudeAPIRunner struct {
	cfg    ClaudeAPIConfig
	client *http.Client
}

// NewClaudeAPIRunner constructs a ClaudeAPIRunner with hardened defaults.
func NewClaudeAPIRunner(cfg ClaudeAPIConfig) *ClaudeAPIRunner {
	if strings.TrimSpace(cfg.BaseURL) == "" {
		cfg.BaseURL = capture.AnthropicUpstreamBaseURL
	}
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if strings.TrimSpace(cfg.APIVersion) == "" {
		cfg.APIVersion = defaultAnthropicAPIVersion
	}
	if strings.TrimSpace(cfg.OSVersion) == "" {
		cfg.OSVersion = CurrentOSVersion()
	}
	client := cfg.HTTPClient
	if client == nil {
		client = newHardenedHTTPClient(defaultRunTimeout)
	}
	return &ClaudeAPIRunner{cfg: cfg, client: client}
}

func (r *ClaudeAPIRunner) Name() string { return RunnerClaudeAPI }

func (r *ClaudeAPIRunner) Version(_ context.Context) (string, error) {
	return "messages-" + r.cfg.APIVersion, nil
}

func (r *ClaudeAPIRunner) Capabilities() Capabilities {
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

// Prepare validates controlled-mode API key requirements (D-09), tracks excluded private/ paths,
// and computes the environment fingerprint (including mock=true when MockTools are configured per F-39).
func (r *ClaudeAPIRunner) Prepare(ctx context.Context, spec RunSpec) (Prepared, error) {
	mode := strings.ToLower(strings.TrimSpace(spec.Mode))
	if mode == "" {
		mode = ModeControlled
	}
	if mode != ModeControlled {
		return Prepared{}, fmt.Errorf("%w: claudeapi supports controlled mode only (got %q)", ErrUnsupportedMode, spec.Mode)
	}
	spec.Mode = mode

	authMode := strings.ToLower(strings.TrimSpace(spec.AuthMode))
	if authMode == "" {
		authMode = AuthModeAPIKey
	}
	if authMode != AuthModeAPIKey {
		return Prepared{}, fmt.Errorf("%w: claudeapi requires api_key auth_mode (got %q)", ErrAPIKeyRequiredForControlled, authMode)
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
		"api_version": r.cfg.APIVersion,
		"max_tokens":  spec.MaxTokens,
		"mock_tools":  len(spec.MockTools),
	}, mocked)

	env := store.Environment{
		Runner:        RunnerClaudeAPI,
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
		RunnerName:      RunnerClaudeAPI,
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

// Run executes single-turn or multi-turn scenarios (with optional mocked tool replay per F-39)
// directly against Anthropic's Messages API, routing every call through egress.Gate.Prepare,
// classifying every turn via capture.ClassifyAnthropicRequest (F-47), and verifying response.model (F-07).
func (r *ClaudeAPIRunner) Run(ctx context.Context, p Prepared, sink EventSink) (RunResult, error) {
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
	maxTokens := p.Spec.MaxTokens
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}

	var conversation []map[string]any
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
			reqBodyObj := map[string]any{
				"model":      p.Spec.Model,
				"max_tokens": maxTokens,
				"messages":   conversation,
			}
			if sysPrompt != "" {
				reqBodyObj["system"] = sysPrompt
			}
			if len(p.Spec.ToolDefs) > 0 {
				reqBodyObj["tools"] = buildAnthropicToolDefs(p.Spec.ToolDefs)
			}

			reqBytes, err := json.Marshal(reqBodyObj)
			if err != nil {
				return RunResult{}, fmt.Errorf("marshal anthropic request: %w", err)
			}

			// Egress gate Row 1/2 + INF-15 secret scan BEFORE dialing (N-01).
			transfer, err := r.cfg.Gate.Prepare(ctx, egress.Request{
				Actor:            actor,
				Target:           target,
				Destination:      "model_provider:anthropic",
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

			// Record 9-segment context ledger directly (F-47).
			segments, sysHash, toolsHash, sanitizedMsgs, classErr := capture.ClassifyAnthropicRequest(outboundPayload, p.ExcludedPrivate)
			if classErr == nil {
				if sysHash != "" {
					lastSysHash = sysHash
				}
				if toolsHash != "" {
					lastToolsHash = toolsHash
				}
			}

			turnStart := time.Now()
			resp, httpStatus, rawResp, callErr := r.doMessagesRequest(ctx, outboundPayload)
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

			turnCost := EstimateCostWithCacheUSD(
				firstNonEmptyStr(resp.Model, p.Spec.Model),
				resp.Usage.InputTokens,
				resp.Usage.CacheReadInputTokens,
				resp.Usage.OutputTokens,
			)
			totalCost += turnCost

			// Persist & emit RunContextTurn (F-47).
			persistDirectMetaBlobs(r.cfg.Store, outboundPayload, sysHash, toolsHash, true)
			ctxTurn := buildDirectContextTurn(r.cfg.Store, turnSeq, sysHash, toolsHash, sanitizedMsgs, segments, resp.Usage.InputTokens, resp.Usage.CacheReadInputTokens, resp.Usage.OutputTokens)
			contextTurns = append(contextTurns, ctxTurn)
			sink.OnContextTurn(ctxTurn)

			textParts, toolCalls, assistantBlocks := parseAnthropicResponseContent(resp.Content)
			assistantText := strings.Join(textParts, "\n")

			// Append assistant message to conversation history.
			if len(assistantBlocks) > 0 {
				conversation = append(conversation, map[string]any{
					"role":    "assistant",
					"content": assistantBlocks,
				})
			} else if assistantText != "" {
				conversation = append(conversation, map[string]any{
					"role":    "assistant",
					"content": assistantText,
				})
			}

			var toolResults []trace.DirectToolResult
			if len(toolCalls) > 0 && len(p.Spec.MockTools) > 0 {
				resultBlocks := make([]map[string]any, 0, len(toolCalls))
				for _, tc := range toolCalls {
					mockRes := matchMockToolResponse(tc, p.Spec.MockTools)
					toolResults = append(toolResults, trace.DirectToolResult{
						ToolUseID: tc.ID,
						Content:   mockRes.Content,
						IsError:   mockRes.IsError,
					})
					resultBlocks = append(resultBlocks, map[string]any{
						"type":        "tool_result",
						"tool_use_id": tc.ID,
						"content":     mockRes.Content,
						"is_error":    mockRes.IsError,
					})
				}
				conversation = append(conversation, map[string]any{
					"role":    "user",
					"content": resultBlocks,
				})
			}

			directTurns = append(directTurns, trace.DirectTurnInput{
				TurnSeq:       turnSeq,
				Model:         resp.Model,
				AssistantText: assistantText,
				ToolCalls:     toolCalls,
				ToolResults:   toolResults,
				TokensIn:      resp.Usage.InputTokens,
				TokensOut:     resp.Usage.OutputTokens,
				TokensCached:  resp.Usage.CacheReadInputTokens,
				CostUSD:       turnCost,
				DurationMS:    turnDurationMS,
				HTTPStatus:    httpStatus,
			})

			// Continue inner loop ONLY if tool calls were answered with mocked tool results.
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

// Complete executes a zero-tool Messages API completion strictly through egress.Gate.Prepare
// (for LLM judge, isolated guide review, analysis, and plugin host/requestLlmCall adapters).
func (r *ClaudeAPIRunner) Complete(ctx context.Context, req DirectRequest) (DirectResponse, error) {
	if r.cfg.Gate == nil {
		return DirectResponse{}, fmt.Errorf("%w: egress gate is required", ErrInvalidSpec)
	}
	if strings.TrimSpace(req.Model) == "" {
		return DirectResponse{}, fmt.Errorf("%w: model is required", ErrInvalidSpec)
	}
	if !r.hasConfiguredAPIKey(ctx) {
		return DirectResponse{}, ErrAPIKeyRequiredForControlled
	}

	msgs := buildDirectMessages(req)
	if len(msgs) == 0 {
		return DirectResponse{}, fmt.Errorf("%w: userPrompt or messages required", ErrInvalidSpec)
	}
	maxTokens := req.MaxTokens
	if maxTokens <= 0 {
		maxTokens = defaultMaxTokens
	}

	// Zero tools are EVER attached to DirectModelClient.Complete (N-11, F-18).
	bodyObj := map[string]any{
		"model":      req.Model,
		"max_tokens": maxTokens,
		"messages":   msgs,
	}
	if req.SystemPrompt != "" {
		bodyObj["system"] = req.SystemPrompt
	}
	if req.Temperature != nil {
		bodyObj["temperature"] = *req.Temperature
	}

	reqBytes, err := json.Marshal(bodyObj)
	if err != nil {
		return DirectResponse{}, fmt.Errorf("marshal direct anthropic request: %w", err)
	}

	outboundPayload := reqBytes
	if req.PreAuthorized {
		// Defense-in-depth INF-15 secret scan even when caller already ran egress.Gate.Prepare (QA1-B02, SEC-02).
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
			Destination:            "model_provider:anthropic",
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
	resp, _, _, err := r.doMessagesRequest(ctx, outboundPayload)
	if err != nil {
		return DirectResponse{}, err
	}
	durMS := time.Since(start).Milliseconds()

	textParts, _, _ := parseAnthropicResponseContent(resp.Content)
	answered := firstNonEmptyStr(resp.Model, req.Model)
	cost := EstimateCostWithCacheUSD(answered, resp.Usage.InputTokens, resp.Usage.CacheReadInputTokens, resp.Usage.OutputTokens)

	return DirectResponse{
		Text:          strings.Join(textParts, "\n"),
		AnsweredModel: answered,
		TokensIn:      resp.Usage.InputTokens,
		TokensCached:  resp.Usage.CacheReadInputTokens,
		TokensOut:     resp.Usage.OutputTokens,
		CostUSD:       cost,
		CostSource:    CostSourcePriceTable,
		DurationMS:    durMS,
		StopReason:    resp.StopReason,
	}, nil
}

// --- Anthropic Messages Wire Types & Helpers ---

type anthropicMessagesResponse struct {
	ID         string                  `json:"id"`
	Model      string                  `json:"model"`
	StopReason string                  `json:"stop_reason"`
	Content    []anthropicRespBlock    `json:"content"`
	Usage      anthropicResponseUsage  `json:"usage"`
	Error      *anthropicResponseError `json:"error,omitempty"`
}

type anthropicRespBlock struct {
	Type  string          `json:"type"`
	Text  string          `json:"text,omitempty"`
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`
}

type anthropicResponseUsage struct {
	InputTokens          int64 `json:"input_tokens"`
	OutputTokens         int64 `json:"output_tokens"`
	CacheReadInputTokens int64 `json:"cache_read_input_tokens"`
}

type anthropicResponseError struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

func (r *ClaudeAPIRunner) doMessagesRequest(ctx context.Context, payload []byte) (anthropicMessagesResponse, int, []byte, error) {
	keyVal, err := r.cfg.Secrets.Get(ctx, secrets.AnthropicAPIKey)
	if err != nil {
		return anthropicMessagesResponse{}, 0, nil, fmt.Errorf("%w: %v", ErrAPIKeyRequiredForControlled, err)
	}

	endpoint := r.cfg.BaseURL + "/v1/messages"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return anthropicMessagesResponse{}, 0, nil, fmt.Errorf("build anthropic HTTP request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("anthropic-version", r.cfg.APIVersion)
	// Reveal Keychain key solely into the outbound header (never URL/logs/blobs, N-08).
	httpReq.Header.Set("x-api-key", keyVal.RevealString())

	httpResp, err := r.client.Do(httpReq)
	if err != nil {
		return anthropicMessagesResponse{}, 0, nil, fmt.Errorf("anthropic API request failed: %w", err)
	}
	defer httpResp.Body.Close()

	rawBody, err := readLimitedResponseBody(httpResp.Body, maxDirectAPIResponseBytes)
	if err != nil {
		return anthropicMessagesResponse{}, httpResp.StatusCode, nil, fmt.Errorf("read anthropic response: %w", err)
	}

	var parsed anthropicMessagesResponse
	_ = json.Unmarshal(rawBody, &parsed)

	if httpResp.StatusCode < 200 || httpResp.StatusCode >= 300 {
		errMsg := fmt.Sprintf("http %d", httpResp.StatusCode)
		if parsed.Error != nil && parsed.Error.Message != "" {
			errMsg = fmt.Sprintf("http %d (%s): %s", httpResp.StatusCode, parsed.Error.Type, parsed.Error.Message)
		}
		return parsed, httpResp.StatusCode, rawBody, fmt.Errorf("anthropic API error: %s", errMsg)
	}
	if err := json.Unmarshal(rawBody, &parsed); err != nil {
		return anthropicMessagesResponse{}, httpResp.StatusCode, rawBody, fmt.Errorf("decode anthropic response: %w", err)
	}
	return parsed, httpResp.StatusCode, rawBody, nil
}

func (r *ClaudeAPIRunner) hasConfiguredAPIKey(ctx context.Context) bool {
	if r.cfg.Secrets == nil {
		return false
	}
	val, err := r.cfg.Secrets.Get(ctx, secrets.AnthropicAPIKey)
	return err == nil && len(val.Reveal()) > 0
}

func buildAnthropicToolDefs(defs []ToolDef) []map[string]any {
	out := make([]map[string]any, 0, len(defs))
	for _, d := range defs {
		schema := d.InputSchema
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out = append(out, map[string]any{
			"name":         d.Name,
			"description":  d.Description,
			"input_schema": schema,
		})
	}
	return out
}

func parseAnthropicResponseContent(blocks []anthropicRespBlock) (texts []string, toolCalls []trace.DirectToolCall, rawBlocks []map[string]any) {
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if b.Text != "" {
				texts = append(texts, b.Text)
			}
			rawBlocks = append(rawBlocks, map[string]any{
				"type": "text",
				"text": b.Text,
			})
		case "tool_use":
			var inp map[string]any
			if len(b.Input) > 0 {
				_ = json.Unmarshal(b.Input, &inp)
			}
			if inp == nil {
				inp = map[string]any{}
			}
			toolCalls = append(toolCalls, trace.DirectToolCall{
				ID:    b.ID,
				Name:  b.Name,
				Input: inp,
			})
			rawBlocks = append(rawBlocks, map[string]any{
				"type":  "tool_use",
				"id":    b.ID,
				"name":  b.Name,
				"input": inp,
			})
		}
	}
	return texts, toolCalls, rawBlocks
}

func matchMockToolResponse(tc trace.DirectToolCall, mocks []MockToolResponse) MockToolResponse {
	inpBytes, _ := json.Marshal(tc.Input)
	inpStr := string(inpBytes)

	// Prefer exact match with Match substring first.
	for _, m := range mocks {
		if strings.EqualFold(m.ToolName, tc.Name) && m.Match != "" && strings.Contains(inpStr, m.Match) {
			return m
		}
	}
	// Fallback to ToolName match with empty Match filter.
	for _, m := range mocks {
		if strings.EqualFold(m.ToolName, tc.Name) && m.Match == "" {
			return m
		}
	}
	return MockToolResponse{
		ToolName: tc.Name,
		Content:  fmt.Sprintf("no mock response configured for tool %q", tc.Name),
		IsError:  true,
	}
}

func collectScenarioMessages(spec RunSpec) []string {
	if len(spec.ScenarioTurns) > 0 {
		out := make([]string, 0, len(spec.ScenarioTurns))
		for _, t := range spec.ScenarioTurns {
			if strings.TrimSpace(t.UserMessage) != "" {
				out = append(out, t.UserMessage)
			}
		}
		return out
	}
	if strings.TrimSpace(spec.Message) != "" {
		return []string{spec.Message}
	}
	return nil
}

func buildDirectMessages(req DirectRequest) []map[string]any {
	msgs := make([]map[string]any, 0, len(req.Messages)+1)
	for _, m := range req.Messages {
		role := strings.ToLower(strings.TrimSpace(m.Role))
		if role != "user" && role != "assistant" {
			role = "user"
		}
		msgs = append(msgs, map[string]any{
			"role":    role,
			"content": m.Content,
		})
	}
	if strings.TrimSpace(req.UserPrompt) != "" {
		if len(msgs) == 0 || msgs[len(msgs)-1]["content"] != req.UserPrompt {
			msgs = append(msgs, map[string]any{
				"role":    "user",
				"content": req.UserPrompt,
			})
		}
	}
	return msgs
}

func buildDirectContextTurn(
	st *store.Store,
	turnSeq int,
	sysHash, toolsHash string,
	sanitizedMsgs []byte,
	segments []capture.ContextSegment,
	tokensIn, tokensCached, tokensOut int64,
) store.RunContextTurn {
	if len(sanitizedMsgs) == 0 {
		sanitizedMsgs = []byte("[]")
	}
	msgHash := store.HashBytes(sanitizedMsgs)
	if st != nil {
		if h, _, err := st.Blobs().Put(sanitizedMsgs); err == nil {
			msgHash = h
		}
	}
	if segments == nil {
		segments = []capture.ContextSegment{}
	}
	segBytes, _ := json.Marshal(segments)
	return store.RunContextTurn{
		TurnSeq:          turnSeq,
		SystemPromptHash: sysHash,
		ToolsHash:        toolsHash,
		MessagesBlob:     msgHash,
		SegmentsJSON:     string(segBytes),
		TokensIn:         int(tokensIn),
		TokensCached:     int(tokensCached),
		TokensOut:        int(tokensOut),
		RecordedAt:       store.NowRFC3339(),
	}
}

func persistDirectMetaBlobs(st *store.Store, payload []byte, expectedSysHash, expectedToolsHash string, isAnthropic bool) {
	if st == nil || (expectedSysHash == "" && expectedToolsHash == "") {
		return
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(payload, &raw); err != nil {
		return
	}
	if expectedSysHash != "" {
		if isAnthropic {
			if b, ok := raw["system"]; ok {
				var v any
				if json.Unmarshal(b, &v) == nil {
					if norm, err := json.Marshal(v); err == nil && store.HashBytes(norm) == expectedSysHash {
						_, _, _ = st.Blobs().Put(norm)
					}
				}
			}
		} else {
			if msgsRaw, ok := raw["messages"]; ok {
				var msgs []map[string]any
				if json.Unmarshal(msgsRaw, &msgs) == nil {
					var sysMsgs []any
					for _, m := range msgs {
						role, _ := m["role"].(string)
						if role == "system" || role == "developer" {
							sysMsgs = append(sysMsgs, m)
						}
					}
					if len(sysMsgs) > 0 {
						if norm, err := json.Marshal(sysMsgs); err == nil && store.HashBytes(norm) == expectedSysHash {
							_, _, _ = st.Blobs().Put(norm)
						}
					}
				}
			}
		}
	}
	if expectedToolsHash != "" {
		if b, ok := raw["tools"]; ok {
			var v any
			if json.Unmarshal(b, &v) == nil {
				if norm, err := json.Marshal(v); err == nil && store.HashBytes(norm) == expectedToolsHash {
					_, _, _ = st.Blobs().Put(norm)
				}
			}
		}
	}
}

func contextStatusFromTurns(turns []store.RunContextTurn, sysHash string) string {
	if len(turns) == 0 {
		return ContextCaptureUnknown
	}
	if sysHash != "" {
		return ContextCaptureFull
	}
	return ContextCapturePartial
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
