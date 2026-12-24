package trace

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/0xmhha/zoorompt/internal/store"
)

// NormalizeClaudeStream parses a Claude Code `--output-format stream-json` JSONL stream into:
//   - scrubbed CleanedTraceJSON (D-10a, RT-09),
//   - deterministic 6-kind TraceStep visual timeline (F-40),
//   - deterministic 9-kind BehaviourEvent list (F-12),
//   - LoadedMetadata from system/init + isolation allow-list check (F-05, Spike A),
//   - env_failed classification (F-12, including denied_allowed_command:<cmd>).
func NormalizeClaudeStream(rawJSONL []byte, allowedCommands []string, allowList *AllowListCheck) (NormalizedTrace, error) {
	frames, err := parseJSONLFrames(rawJSONL)
	if err != nil {
		return NormalizedTrace{}, err
	}
	return normalizeClaudeFrames(rawJSONL, frames, allowedCommands, allowList)
}

// NormalizeAntigravityStream parses an Antigravity CLI (`agy -p --output-format stream-json`) JSONL stream (F-36).
// Supports live agy 1.6.3 `event: "init"|"step_update"|"result"|"error"` frames, Claude-compatible stream-json frames,
// and legacy Antigravity top-level `type: "init"|"message"|"tool_use"|"tool_result"` frames.
func NormalizeAntigravityStream(rawJSONL []byte, allowedCommands []string, allowList *AllowListCheck) (NormalizedTrace, error) {
	rawFrames, err := parseJSONLFrames(rawJSONL)
	if err != nil {
		return NormalizedTrace{}, err
	}
	if isAntigravityEventStream(rawFrames) {
		adapted := adaptAntigravityEventFrames(rawFrames)
		return normalizeClaudeFrames(rawJSONL, adapted, allowedCommands, allowList)
	}
	adapted := make([]map[string]any, 0, len(rawFrames))
	for _, f := range rawFrames {
		typ := strings.ToLower(stringField(f, "type"))
		switch typ {
		case "init":
			cp := shallowCopyMap(f)
			cp["type"] = "system"
			cp["subtype"] = "init"
			adapted = append(adapted, cp)
		case "message":
			role := strings.ToLower(stringField(f, "role"))
			if role == "" {
				if msg, ok := f["message"].(map[string]any); ok {
					role = strings.ToLower(stringField(msg, "role"))
				}
			}
			if role == "user" {
				adapted = append(adapted, wrapMessageFrame("user", f))
			} else {
				adapted = append(adapted, wrapMessageFrame("assistant", f))
			}
		case "tool_use":
			adapted = append(adapted, map[string]any{
				"type": "assistant",
				"message": map[string]any{
					"model": stringField(f, "model"),
					"content": []any{
						map[string]any{
							"type":  "tool_use",
							"id":    firstNonEmpty(stringField(f, "id"), stringField(f, "tool_use_id"), "tu_agy"),
							"name":  firstNonEmpty(stringField(f, "name"), stringField(f, "tool")),
							"input": mapOrEmpty(f["input"]),
						},
					},
				},
			})
		case "tool_result":
			adapted = append(adapted, map[string]any{
				"type": "user",
				"message": map[string]any{
					"content": []any{
						map[string]any{
							"type":        "tool_result",
							"tool_use_id": firstNonEmpty(stringField(f, "tool_use_id"), stringField(f, "id"), "tu_agy"),
							"is_error":    boolField(f, "is_error"),
							"content":     extractTextContent(f["content"]),
						},
					},
				},
			})
		default:
			adapted = append(adapted, f)
		}
	}
	return normalizeClaudeFrames(rawJSONL, adapted, allowedCommands, allowList)
}

func isAntigravityEventStream(frames []map[string]any) bool {
	for _, f := range frames {
		if strings.TrimSpace(stringField(f, "event")) != "" {
			return true
		}
	}
	return false
}

type agyStepAccum struct {
	index        int
	stepType     string
	state        string
	model        string
	text         strings.Builder
	fullText     string
	toolName     string
	toolID       string
	toolInput    map[string]any
	toolOutput   string
	errMsg       string
	isError      bool
	durationMS   int64
	tokensIn     int64
	tokensOut    int64
	tokensCached int64
}

func adaptAntigravityEventFrames(rawFrames []map[string]any) []map[string]any {
	adapted := make([]map[string]any, 0, len(rawFrames)+2)
	var initModel string
	var stepOrder []int
	stepsByIdx := make(map[int]*agyStepAccum)
	var resultFrames []map[string]any
	var errorFrames []map[string]any
	var initFrame map[string]any

	for i, f := range rawFrames {
		ev := strings.ToLower(strings.TrimSpace(stringField(f, "event")))
		switch ev {
		case "init":
			initObj := mapOrEmpty(f["init"])
			if len(initObj) == 0 {
				initObj = shallowCopyMap(f)
			}
			cp := shallowCopyMap(initObj)
			cp["type"] = "system"
			cp["subtype"] = "init"
			if m := stringField(cp, "model"); m != "" {
				initModel = m
			}
			initFrame = cp

		case "step_update":
			su := mapOrEmpty(f["step_update"])
			if len(su) == 0 {
				su = f
			}
			idx := intField(su, "step_index")
			if idx <= 0 {
				idx = i + 1
			}
			acc, exists := stepsByIdx[idx]
			if !exists {
				acc = &agyStepAccum{index: idx}
				stepsByIdx[idx] = acc
				stepOrder = append(stepOrder, idx)
			}
			if st := strings.ToLower(strings.TrimSpace(stringField(su, "step_type"))); st != "" {
				acc.stepType = st
			}
			state := strings.ToUpper(strings.TrimSpace(stringField(su, "state")))
			if state != "" {
				acc.state = state
			}
			if m := firstNonEmpty(stringField(su, "model"), initModel); m != "" {
				acc.model = m
			}
			if delta := stringField(su, "text_delta"); delta != "" {
				// Avoid doubling if a final DONE frame repeats the entire already-accumulated text.
				if !(state == "DONE" && acc.text.Len() > 0 && acc.text.String() == delta) {
					acc.text.WriteString(delta)
				}
			}
			if full := firstNonEmpty(stringField(su, "response"), stringField(su, "text"), extractTextContent(su["content"])); full != "" {
				acc.fullText = full
			}
			if tn := firstNonEmpty(stringField(su, "tool_name"), stringField(su, "tool"), stringField(su, "name")); tn != "" {
				acc.toolName = tn
			}
			if tid := firstNonEmpty(stringField(su, "tool_use_id"), stringField(su, "id")); tid != "" {
				acc.toolID = tid
			}
			if inp := mapOrEmpty(su["tool_input"]); len(inp) > 0 {
				acc.toolInput = inp
			} else if inp := mapOrEmpty(su["input"]); len(inp) > 0 {
				acc.toolInput = inp
			} else if inp := mapOrEmpty(su["arguments"]); len(inp) > 0 {
				acc.toolInput = inp
			} else if cmd := stringField(su, "command"); cmd != "" {
				acc.toolInput = map[string]any{"command": cmd}
				if acc.toolName == "" {
					acc.toolName = "Bash"
				}
			}
			if out := firstNonEmpty(stringField(su, "tool_output"), stringField(su, "output"), extractTextContent(su["result"])); out != "" {
				acc.toolOutput = out
			}
			if errStr := firstNonEmpty(stringField(su, "error"), stringField(mapOrEmpty(su["error"]), "message")); errStr != "" {
				acc.errMsg = errStr
				acc.isError = true
			}
			if state == "ERROR" || state == "FAILED" || boolField(su, "is_error") {
				acc.isError = true
			}
			if durMS := int64Field(su, "duration_ms"); durMS > 0 {
				acc.durationMS = durMS
			} else if durSec := floatField(su, "duration_seconds"); durSec > 0 {
				acc.durationMS = int64(math.Round(durSec * 1000))
			}
			if usage := mapOrEmpty(su["usage"]); len(usage) > 0 {
				if v := int64Field(usage, "input_tokens"); v > 0 {
					acc.tokensIn = v
				}
				if v := int64Field(usage, "output_tokens"); v > 0 {
					acc.tokensOut = v
				}
				if v := int64Field(usage, "cache_read_tokens"); v > 0 {
					acc.tokensCached = v
				} else if v := int64Field(usage, "cache_read_input_tokens"); v > 0 {
					acc.tokensCached = v
				}
			}

		case "result":
			resObj := mapOrEmpty(f["result"])
			if len(resObj) == 0 {
				resObj = f
			}
			status := strings.ToUpper(strings.TrimSpace(stringField(resObj, "status")))
			isErr := status == "ERROR" || status == "FAILED" || status == "FAILURE" || boolField(resObj, "is_error")
			errMsg := firstNonEmpty(stringField(resObj, "error"), stringField(mapOrEmpty(resObj["error"]), "message"))
			respText := firstNonEmpty(stringField(resObj, "response"), stringField(resObj, "result"), errMsg, stringField(resObj, "message"))

			durMS := int64Field(resObj, "duration_ms")
			if durMS == 0 {
				if durSec := floatField(resObj, "duration_seconds"); durSec > 0 {
					durMS = int64(math.Round(durSec * 1000))
				}
			}
			numTurns := intField(resObj, "num_turns")

			usageObj := mapOrEmpty(resObj["usage"])
			inTok := int64Field(usageObj, "input_tokens")
			outTok := int64Field(usageObj, "output_tokens")
			cachedTok := int64Field(usageObj, "cache_read_tokens")
			if cachedTok == 0 {
				cachedTok = int64Field(usageObj, "cache_read_input_tokens")
			}

			subtype := "success"
			if isErr {
				subtype = "error"
			}
			resFrame := map[string]any{
				"type":           "result",
				"subtype":        subtype,
				"is_error":       isErr,
				"result":         respText,
				"num_turns":      numTurns,
				"duration_ms":    durMS,
				"total_cost_usd": floatField(resObj, "total_cost_usd"),
				"usage": map[string]any{
					"input_tokens":            inTok,
					"output_tokens":           outTok,
					"cache_read_input_tokens": cachedTok,
				},
			}
			if pd, ok := resObj["permission_denials"]; ok {
				resFrame["permission_denials"] = pd
			}
			if m := firstNonEmpty(stringField(resObj, "model"), initModel); m != "" {
				resFrame["modelUsage"] = map[string]any{
					m: map[string]any{
						"inputTokens":  inTok,
						"outputTokens": outTok,
					},
				}
			}
			resultFrames = append(resultFrames, resFrame)

		case "error":
			errorFrames = append(errorFrames, map[string]any{
				"type":    "error",
				"error":   f["error"],
				"message": firstNonEmpty(stringField(f, "message"), stringField(mapOrEmpty(f["error"]), "message")),
				"status":  intField(f, "status"),
			})

		default:
			if strings.TrimSpace(stringField(f, "type")) != "" {
				adapted = append(adapted, f)
			}
		}
	}

	out := make([]map[string]any, 0, len(stepOrder)*2+len(resultFrames)+len(errorFrames)+len(adapted)+1)
	if initFrame != nil {
		out = append(out, initFrame)
	}
	out = append(out, adapted...)

	for _, idx := range stepOrder {
		acc := stepsByIdx[idx]
		model := firstNonEmpty(acc.model, initModel)
		usageMap := map[string]any{
			"input_tokens":            acc.tokensIn,
			"output_tokens":           acc.tokensOut,
			"cache_read_input_tokens": acc.tokensCached,
		}

		isToolStep := acc.toolName != "" ||
			strings.Contains(acc.stepType, "tool") ||
			strings.Contains(acc.stepType, "command") ||
			strings.Contains(acc.stepType, "file_")

		if isToolStep {
			toolID := firstNonEmpty(acc.toolID, fmt.Sprintf("tu_agy_%d", acc.index))
			toolName := firstNonEmpty(acc.toolName, acc.stepType, "tool")
			inp := acc.toolInput
			if inp == nil {
				inp = map[string]any{}
			}
			out = append(out, map[string]any{
				"type": "assistant",
				"message": map[string]any{
					"model": model,
					"usage": usageMap,
					"content": []any{
						map[string]any{
							"type":  "tool_use",
							"id":    toolID,
							"name":  toolName,
							"input": inp,
						},
					},
				},
			})
			resContent := firstNonEmpty(acc.toolOutput, acc.errMsg, acc.fullText, acc.text.String())
			if resContent != "" || acc.state == "DONE" || acc.isError {
				out = append(out, map[string]any{
					"type": "user",
					"message": map[string]any{
						"content": []any{
							map[string]any{
								"type":        "tool_result",
								"tool_use_id": toolID,
								"is_error":    acc.isError,
								"content":     resContent,
							},
						},
					},
				})
			}
			continue
		}

		text := strings.TrimSpace(acc.text.String())
		if text == "" {
			text = strings.TrimSpace(acc.fullText)
		}
		if text == "" && acc.errMsg != "" {
			text = acc.errMsg
		}
		if text == "" {
			continue
		}

		frame := map[string]any{
			"type": "assistant",
			"message": map[string]any{
				"model": model,
				"usage": usageMap,
				"content": []any{
					map[string]any{
						"type": "text",
						"text": text,
					},
				},
			},
		}
		if acc.isError && acc.errMsg != "" {
			frame["error"] = acc.errMsg
		}
		out = append(out, frame)
	}

	out = append(out, errorFrames...)
	out = append(out, resultFrames...)
	return out
}

// NormalizeCodexStream parses a Codex CLI (`codex exec --json`) JSONL event stream (F-36).
// Handles thread.started, turn.started, item.started/item.completed (reasoning, agent_message,
// command_execution, file_change, mcp_tool_call, web_search), turn.completed, turn.failed, and error frames.
func NormalizeCodexStream(rawJSONL []byte, allowedCommands []string, allowList *AllowListCheck) (NormalizedTrace, error) {
	frames, err := parseJSONLFrames(rawJSONL)
	if err != nil {
		return NormalizedTrace{}, err
	}

	b := newTraceBuilder(nil)
	var apiErrText string
	var apiHTTPStatus int
	hasResultOrCompleted := false
	turnSeq := 0
	itemSeq := 0

	// Determine last agent_message index so intermediate messages become llm_decision and final becomes final_answer.
	lastAgentMsgIdx := -1
	for i, f := range frames {
		typ := strings.ToLower(stringField(f, "type"))
		if typ == "item.completed" || typ == "item.created" {
			item := mapOrEmpty(f["item"])
			it := strings.ToLower(stringField(item, "type"))
			if it == "agent_message" || it == "message" {
				lastAgentMsgIdx = i
			}
		}
	}

	for i, f := range frames {
		typ := strings.ToLower(stringField(f, "type"))
		switch typ {
		case "thread.started":
			b.loaded.HasSystemInit = true
			if cwd := stringField(f, "cwd"); cwd != "" {
				b.loaded.CWD = cwd
				b.workdir = cwd
				b.redactPaths = append(b.redactPaths, cwd)
			}
			if model := stringField(f, "model"); model != "" {
				b.loaded.Model = model
			}
			b.emitContextLoaded(b.loaded, "Codex")

		case "turn.started":
			if !b.contextLoaded {
				b.emitContextLoaded(b.loaded, "Codex")
			}
			turnSeq++
			b.numTurns = turnSeq

		case "item.completed", "item.created":
			if !b.contextLoaded {
				b.emitContextLoaded(b.loaded, "Codex")
			}
			if turnSeq == 0 {
				turnSeq = 1
				b.numTurns = 1
			}
			item := mapOrEmpty(f["item"])
			itemType := strings.ToLower(stringField(item, "type"))
			itemSeq++
			itemID := firstNonEmpty(stringField(item, "id"), fmt.Sprintf("codex_item_%d", itemSeq))

			switch itemType {
			case "reasoning":
				txt := strings.TrimSpace(firstNonEmpty(stringField(item, "text"), extractTextContent(item["content"])))
				if txt != "" {
					cleanTxt := ScrubPaths(txt, b.redactPaths)
					b.emitStep(turnSeq, StepLLMDecision, "모델 판단: 실행 계획 수립", truncateRunes(cleanTxt, 240), "", 0, 0, false, map[string]any{"reasoning": cleanTxt})
				}

			case "agent_message", "message":
				txt := strings.TrimSpace(firstNonEmpty(stringField(item, "text"), extractTextContent(item["content"])))
				cleanTxt := ScrubPaths(txt, b.redactPaths)
				if i == lastAgentMsgIdx {
					b.finalReply = cleanTxt
					b.emitFinalAnswer(turnSeq, cleanTxt, false, 0, 0)
				} else if cleanTxt != "" {
					b.emitStep(turnSeq, StepLLMDecision, "모델 판단: 중간 응답 생성", truncateRunes(cleanTxt, 240), "", 0, 0, false, map[string]any{"text": cleanTxt})
				}

			case "command_execution":
				cmd := strings.TrimSpace(stringField(item, "command"))
				out := firstNonEmpty(stringField(item, "aggregated_output"), stringField(item, "output"))
				exitCode := intField(item, "exit_code")
				status := strings.ToLower(stringField(item, "status"))
				isErr := exitCode != 0 || status == "failed" || status == "denied" || boolField(item, "is_error")

				tu := toolUseBlock{
					ID:    itemID,
					Name:  "Bash",
					Input: map[string]any{"command": cmd},
				}
				b.recordToolUse(turnSeq, tu)
				b.recordToolResult(turnSeq, itemID, out, isErr)
				if status == "denied" || (isErr && IsPermissionDenialText(out)) {
					b.recordResultDenial(PermissionDenial{Tool: "Bash", Command: cmd, Reason: ScrubPaths(out, b.redactPaths)})
				}

			case "file_change":
				changes, _ := item["changes"].([]any)
				status := strings.ToLower(stringField(item, "status"))
				isErr := status == "failed" || boolField(item, "is_error")
				for idx, rawCh := range changes {
					ch := mapOrEmpty(rawCh)
					path := firstNonEmpty(stringField(ch, "path"), stringField(ch, "file_path"))
					chID := fmt.Sprintf("%s_%d", itemID, idx+1)
					tu := toolUseBlock{
						ID:    chID,
						Name:  "Write",
						Input: map[string]any{"file_path": path},
					}
					b.recordToolUse(turnSeq, tu)
					b.recordToolResult(turnSeq, chID, fmt.Sprintf("Updated %s", path), isErr)
				}

			case "mcp_tool_call":
				srv := stringField(item, "server")
				tool := firstNonEmpty(stringField(item, "tool"), stringField(item, "name"), "mcp_tool")
				if srv != "" {
					b.loaded.MCPServers = appendUnique(b.loaded.MCPServers, srv)
				}
				errMsg := stringField(item, "error")
				isErr := errMsg != "" || strings.ToLower(stringField(item, "status")) == "failed"
				tu := toolUseBlock{
					ID:    itemID,
					Name:  tool,
					Input: mapOrEmpty(item["arguments"]),
				}
				b.recordToolUse(turnSeq, tu)
				resText := firstNonEmpty(errMsg, extractTextContent(item["result"]))
				b.recordToolResult(turnSeq, itemID, resText, isErr)

			case "web_search":
				query := firstNonEmpty(stringField(item, "query"), stringField(item, "url"))
				tu := toolUseBlock{
					ID:    itemID,
					Name:  "WebSearch",
					Input: map[string]any{"query": query},
				}
				b.recordToolUse(turnSeq, tu)
				b.recordToolResult(turnSeq, itemID, extractTextContent(item["result"]), boolField(item, "is_error"))
			}

		case "turn.completed":
			hasResultOrCompleted = true
			if usage := mapOrEmpty(f["usage"]); len(usage) > 0 {
				b.tokensIn += int64Field(usage, "input_tokens")
				b.tokensOut += int64Field(usage, "output_tokens")
				b.tokensCached += int64Field(usage, "cached_input_tokens")
			}
			if dur := int64Field(f, "duration_ms"); dur > 0 {
				b.durationMS += dur
			}

		case "turn.failed", "error":
			b.streamIsError = true
			errObj := mapOrEmpty(f["error"])
			msg := firstNonEmpty(stringField(errObj, "message"), stringField(f, "message"), stringField(f, "error"))
			if st := intField(errObj, "status"); st > 0 {
				apiHTTPStatus = st
			} else if st := intField(f, "status"); st > 0 {
				apiHTTPStatus = st
			}
			if msg != "" {
				apiErrText = msg
				if b.finalReply == "" {
					b.finalReply = ScrubPaths(msg, b.redactPaths)
				}
			}
			if b.finalStepIdx < 0 {
				t := turnSeq
				if t <= 0 {
					t = 1
				}
				b.emitFinalAnswer(t, b.finalReply, true, b.durationMS, int(b.tokensIn+b.tokensOut))
			} else {
				b.markFinalStepError(b.finalReply)
			}
		}
	}

	if b.finalStepIdx >= 0 {
		b.enrichFinalStep(b.durationMS, int(b.tokensIn+b.tokensOut), b.streamIsError, b.finalReply)
	} else if hasResultOrCompleted {
		t := turnSeq
		if t <= 0 {
			t = 1
		}
		b.emitFinalAnswer(t, b.finalReply, b.streamIsError, b.durationMS, int(b.tokensIn+b.tokensOut))
	}

	cleaned, err := ScrubCleanedTrace(rawJSONL, b.redactPaths)
	if err != nil {
		return NormalizedTrace{}, err
	}
	res := b.build(cleaned)
	if len(bytes.TrimSpace(rawJSONL)) == 0 {
		res.EnvFailureReason = "no_model_turn:empty_stream"
		return res, nil
	}
	if !hasResultOrCompleted && res.NumTurns == 0 && len(res.Steps) == 0 {
		res.EnvFailureReason = "no_model_turn"
	}
	res.EnvFailureReason = ClassifyEnvFailure(res, EnvFailureOptions{
		RunFailed:       res.StreamIsError,
		HTTPStatus:      apiHTTPStatus,
		ErrorMessage:    apiErrText,
		AllowedCommands: allowedCommands,
		AllowList:       allowList,
	})
	return res, nil
}

// NormalizeDirectAPITurns converts structured turns from direct API runners (ClaudeAPIRunner,
// OllamaRunner, OpenAIRunner) into the exact same NormalizedTrace representation (6 TraceSteps,
// 9 BehaviourEvents, scrubbed CleanedTraceJSON, and env_failed classification).
func NormalizeDirectAPITurns(turns []DirectTurnInput) NormalizedTrace {
	if len(turns) == 0 {
		return NormalizedTrace{
			CleanedTraceJSON:  []byte("[]"),
			Steps:             []store.TraceStep{},
			StepDetails:       map[int][]byte{},
			BehaviourEvents:   []store.BehaviourEvent{},
			LoadedList:        emptyLoadedMetadata(),
			AnsweredModels:    []string{},
			PermissionDenials: []string{},
			EnvFailureReason:  "no_model_turn:empty_turns",
		}
	}

	var allRedact []string
	for _, t := range turns {
		allRedact = append(allRedact, t.RedactPaths...)
	}

	b := newTraceBuilder(allRedact)
	cleanedFrames := make([]any, 0, len(turns)*2+1)

	var firstModel string
	for _, t := range turns {
		if t.Model != "" {
			firstModel = t.Model
			break
		}
	}
	b.loaded.Model = firstModel
	b.emitContextLoaded(b.loaded, "Direct API")

	var apiHTTPStatus int
	var apiErrMsg string

	for idx, t := range turns {
		turnSeq := t.TurnSeq
		if turnSeq <= 0 {
			turnSeq = idx + 1
		}
		if turnSeq > b.numTurns {
			b.numTurns = turnSeq
		}
		if t.Model != "" {
			b.addModel(t.Model)
		}
		b.tokensIn += t.TokensIn
		b.tokensOut += t.TokensOut
		b.tokensCached += t.TokensCached
		b.totalCostUSD += t.CostUSD
		b.durationMS += t.DurationMS

		if t.HTTPStatus >= 400 {
			b.streamIsError = true
			apiHTTPStatus = t.HTTPStatus
		}
		if t.ErrorMessage != "" {
			b.streamIsError = true
			apiErrMsg = t.ErrorMessage
		}

		cleanText := ScrubPaths(strings.TrimSpace(t.AssistantText), b.redactPaths)
		isLastTurn := idx == len(turns)-1

		// Build cleaned assistant frame for CleanedTraceJSON (D-10a).
		contentBlocks := make([]any, 0, len(t.ToolCalls)+1)
		if cleanText != "" {
			contentBlocks = append(contentBlocks, map[string]any{"type": "text", "text": cleanText})
		}
		for _, tc := range t.ToolCalls {
			contentBlocks = append(contentBlocks, map[string]any{
				"type":  "tool_use",
				"id":    tc.ID,
				"name":  tc.Name,
				"input": scrubJSONValue(tc.Input, b.redactPaths),
			})
		}
		cleanedFrames = append(cleanedFrames, map[string]any{
			"type": "assistant",
			"message": map[string]any{
				"model":   t.Model,
				"content": contentBlocks,
			},
		})

		if len(t.ToolCalls) > 0 {
			tuBlocks := make([]toolUseBlock, 0, len(t.ToolCalls))
			for j, tc := range t.ToolCalls {
				id := tc.ID
				if id == "" {
					id = fmt.Sprintf("tu_%d_%d", turnSeq, j+1)
				}
				tuBlocks = append(tuBlocks, toolUseBlock{ID: id, Name: tc.Name, Input: tc.Input})
			}
			if cleanText != "" || turnSeq >= 2 {
				title, summary := describeDecisionStep(cleanText, tuBlocks, b.workdir, b.redactPaths)
				b.emitStep(turnSeq, StepLLMDecision, title, summary, "", t.DurationMS, int(t.TokensIn+t.TokensOut), false, map[string]any{
					"model": t.Model,
					"text":  cleanText,
				})
			}
			for _, tu := range tuBlocks {
				b.recordToolUse(turnSeq, tu)
			}
		} else {
			if isLastTurn {
				reply := cleanText
				if reply == "" && t.ErrorMessage != "" {
					reply = ScrubPaths(t.ErrorMessage, b.redactPaths)
				}
				b.finalReply = reply
				b.emitFinalAnswer(turnSeq, reply, b.streamIsError, t.DurationMS, int(t.TokensIn+t.TokensOut))
			} else if cleanText != "" {
				b.emitStep(turnSeq, StepLLMDecision, "모델 판단: 중간 응답 생성", truncateRunes(cleanText, 240), "", t.DurationMS, int(t.TokensIn+t.TokensOut), false, map[string]any{
					"model": t.Model,
					"text":  cleanText,
				})
			}
		}

		if len(t.ToolResults) > 0 {
			resBlocks := make([]any, 0, len(t.ToolResults))
			for _, tr := range t.ToolResults {
				b.recordToolResult(turnSeq, tr.ToolUseID, tr.Content, tr.IsError)
				resBlocks = append(resBlocks, map[string]any{
					"type":        "tool_result",
					"tool_use_id": tr.ToolUseID,
					"is_error":    tr.IsError,
					"content":     ScrubPaths(tr.Content, b.redactPaths),
				})
			}
			cleanedFrames = append(cleanedFrames, map[string]any{
				"type": "user",
				"message": map[string]any{
					"content": resBlocks,
				},
			})
		}
	}

	if b.finalStepIdx < 0 {
		reply := b.finalReply
		if reply == "" && apiErrMsg != "" {
			reply = ScrubPaths(apiErrMsg, b.redactPaths)
		}
		b.finalReply = reply
		b.emitFinalAnswer(maxInt(b.numTurns, 1), reply, b.streamIsError, b.durationMS, int(b.tokensIn+b.tokensOut))
	}

	cleanedFrames = append(cleanedFrames, map[string]any{
		"type":           "result",
		"is_error":       b.streamIsError,
		"result":         b.finalReply,
		"num_turns":      b.numTurns,
		"duration_ms":    b.durationMS,
		"total_cost_usd": b.totalCostUSD,
		"usage": map[string]any{
			"input_tokens":  b.tokensIn,
			"output_tokens": b.tokensOut,
		},
	})
	cleaned, _ := marshalJSONNoEscape(cleanedFrames)

	res := b.build(cleaned)
	res.EnvFailureReason = ClassifyEnvFailure(res, EnvFailureOptions{
		RunFailed:    res.StreamIsError,
		HTTPStatus:   apiHTTPStatus,
		ErrorMessage: apiErrMsg,
	})
	return res
}

// --- Claude Code Stream Normalizer Implementation ---

type toolUseBlock struct {
	ID    string
	Name  string
	Input map[string]any
}

type toolResultBlock struct {
	ToolUseID string
	Content   string
	IsError   bool
}

func parseJSONLFrames(rawJSONL []byte) ([]map[string]any, error) {
	frames := make([]map[string]any, 0)
	scanner := bufio.NewScanner(bytes.NewReader(rawJSONL))
	scanner.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		if line[0] != '{' {
			// Skip interleaved stderr / non-JSON noise lines cleanly.
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal(line, &obj); err != nil {
			continue
		}
		frames = append(frames, obj)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan stream jsonl: %w", err)
	}
	return frames, nil
}

func normalizeClaudeFrames(rawJSONL []byte, frames []map[string]any, allowedCommands []string, allowList *AllowListCheck) (NormalizedTrace, error) {
	if len(bytes.TrimSpace(rawJSONL)) == 0 {
		return NormalizedTrace{
			CleanedTraceJSON:  []byte("[]"),
			Steps:             []store.TraceStep{},
			StepDetails:       map[int][]byte{},
			BehaviourEvents:   []store.BehaviourEvent{},
			LoadedList:        emptyLoadedMetadata(),
			AnsweredModels:    []string{},
			PermissionDenials: []string{},
			EnvFailureReason:  "no_model_turn:empty_stream",
		}, nil
	}

	// Pre-scan for last assistant frame index and system/init CWD (for scrubbing).
	lastAssistantIdx := -1
	var initRedactPaths []string
	for i, f := range frames {
		typ := strings.ToLower(stringField(f, "type"))
		if typ == "assistant" {
			lastAssistantIdx = i
		}
		if isSystemInitFrame(f) {
			if cwd := stringField(f, "cwd"); cwd != "" {
				initRedactPaths = append(initRedactPaths, cwd)
			}
		}
	}

	b := newTraceBuilder(initRedactPaths)
	var apiErrText string
	var apiHTTPStatus int
	hasResultFrame := false
	turnSeq := 0

	for i, f := range frames {
		typ := strings.ToLower(stringField(f, "type"))
		switch {
		case isSystemInitFrame(f):
			b.loaded = parseSystemInit(f)
			if b.loaded.CWD != "" {
				b.workdir = b.loaded.CWD
				b.redactPaths = appendUnique(b.redactPaths, b.loaded.CWD)
			}
			b.emitContextLoaded(b.loaded, "Claude Code")

		case typ == "assistant":
			if !b.contextLoaded {
				b.emitContextLoaded(b.loaded, "Claude Code")
			}
			turnSeq++
			b.numTurns = turnSeq

			msg := mapOrEmpty(f["message"])
			model := firstNonEmpty(stringField(msg, "model"), stringField(f, "model"))
			if model != "" {
				b.addModel(model)
			}
			if errStr := stringField(f, "error"); errStr != "" {
				b.streamIsError = true
				apiErrText = errStr
			}
			if usage := mapOrEmpty(msg["usage"]); len(usage) > 0 {
				b.turnTokensIn += int64Field(usage, "input_tokens")
				b.turnTokensOut += int64Field(usage, "output_tokens")
				b.turnTokensCached += int64Field(usage, "cache_read_input_tokens")
			}

			texts, toolUses := parseAssistantContent(msg["content"])
			joinedText := ScrubPaths(strings.TrimSpace(strings.Join(texts, "\n")), b.redactPaths)

			if len(toolUses) > 0 {
				// Emit llm_decision when model produced explicit reasoning text OR on turn >= 2 reacting to prior observations.
				if joinedText != "" || turnSeq >= 2 {
					title, summary := describeDecisionStep(joinedText, toolUses, b.workdir, b.redactPaths)
					b.emitStep(turnSeq, StepLLMDecision, title, summary, "", 0, 0, false, map[string]any{
						"model": model,
						"text":  joinedText,
					})
				}
				for _, tu := range toolUses {
					b.recordToolUse(turnSeq, tu)
				}
			} else {
				if i == lastAssistantIdx {
					b.finalReply = joinedText
					b.emitFinalAnswer(turnSeq, joinedText, false, 0, 0)
				} else if joinedText != "" {
					b.emitStep(turnSeq, StepLLMDecision, "모델 판단: 중간 응답 생성", truncateRunes(joinedText, 240), "", 0, 0, false, map[string]any{
						"model": model,
						"text":  joinedText,
					})
				}
			}

		case typ == "user":
			msg := mapOrEmpty(f["message"])
			results := parseUserToolResults(msg["content"])
			curTurn := turnSeq
			if curTurn <= 0 {
				curTurn = 1
			}
			for _, tr := range results {
				b.recordToolResult(curTurn, tr.ToolUseID, tr.Content, tr.IsError)
			}

		case typ == "result":
			hasResultFrame = true
			subtype := strings.ToLower(stringField(f, "subtype"))
			isErr := boolField(f, "is_error") || subtype == "error" || strings.HasPrefix(subtype, "error_")
			if isErr {
				b.streamIsError = true
			}

			if nt := intField(f, "num_turns"); nt > 0 {
				b.numTurns = nt
			}
			b.durationMS = int64Field(f, "duration_ms")
			b.totalCostUSD = floatField(f, "total_cost_usd")

			if usage := mapOrEmpty(f["usage"]); len(usage) > 0 {
				b.tokensIn = int64Field(usage, "input_tokens")
				b.tokensOut = int64Field(usage, "output_tokens")
				b.tokensCached = int64Field(usage, "cache_read_input_tokens")
			}

			// Extract answering models and fallback token totals from modelUsage map.
			if mu := mapOrEmpty(f["modelUsage"]); len(mu) > 0 {
				modelKeys := make([]string, 0, len(mu))
				for mk := range mu {
					modelKeys = append(modelKeys, mk)
				}
				sort.Strings(modelKeys)
				var muIn, muOut int64
				for _, mk := range modelKeys {
					b.addModel(mk)
					entry := mapOrEmpty(mu[mk])
					muIn += int64Field(entry, "inputTokens")
					muOut += int64Field(entry, "outputTokens")
				}
				if b.tokensIn == 0 && muIn > 0 {
					b.tokensIn = muIn
				}
				if b.tokensOut == 0 && muOut > 0 {
					b.tokensOut = muOut
				}
			}

			// Parse result.permission_denials (supports objects or strings).
			for _, pd := range parsePermissionDenials(f["permission_denials"], b.redactPaths) {
				b.recordResultDenial(pd)
			}

			resText := ScrubPaths(strings.TrimSpace(stringField(f, "result")), b.redactPaths)
			if isErr && resText != "" {
				apiErrText = resText
			}
			if b.finalReply == "" && resText != "" {
				b.finalReply = resText
			}

			totalToks := int(b.tokensIn + b.tokensOut)
			if b.finalStepIdx >= 0 {
				b.enrichFinalStep(b.durationMS, totalToks, b.streamIsError, b.finalReply)
			} else {
				t := turnSeq
				if t <= 0 {
					t = maxInt(b.numTurns, 1)
				}
				b.emitFinalAnswer(t, b.finalReply, b.streamIsError, b.durationMS, totalToks)
			}

		case typ == "error":
			b.streamIsError = true
			errObj := mapOrEmpty(f["error"])
			msg := firstNonEmpty(stringField(errObj, "message"), stringField(f, "message"), stringField(f, "error"))
			if st := intField(errObj, "status"); st > 0 {
				apiHTTPStatus = st
			} else if st := intField(f, "status"); st > 0 {
				apiHTTPStatus = st
			}
			if msg != "" {
				apiErrText = msg
				if b.finalReply == "" {
					b.finalReply = ScrubPaths(msg, b.redactPaths)
				}
			}
		}
	}

	// Fallback token counts from per-turn assistant usage if result frame omitted usage.
	if b.tokensIn == 0 && b.turnTokensIn > 0 {
		b.tokensIn = b.turnTokensIn
	}
	if b.tokensOut == 0 && b.turnTokensOut > 0 {
		b.tokensOut = b.turnTokensOut
	}
	if b.tokensCached == 0 && b.turnTokensCached > 0 {
		b.tokensCached = b.turnTokensCached
	}

	cleaned, err := ScrubCleanedTrace(rawJSONL, b.redactPaths)
	if err != nil {
		return NormalizedTrace{}, err
	}

	res := b.build(cleaned)

	// Evaluate isolation and env_failed criteria (F-12).
	runFailed := res.StreamIsError || (!hasResultFrame && turnSeq == 0)
	res.EnvFailureReason = ClassifyEnvFailure(res, EnvFailureOptions{
		RunFailed:       runFailed,
		HTTPStatus:      apiHTTPStatus,
		ErrorMessage:    apiErrText,
		AllowedCommands: allowedCommands,
		AllowList:       allowList,
	})
	return res, nil
}

// --- Shared Builder for 6-Kind TraceSteps & 9-Kind BehaviourEvents ---

type toolUseRecord struct {
	ID      string
	Name    string
	Target  string
	Command string
	IsSkill bool
}

type traceBuilder struct {
	steps             []store.TraceStep
	stepDetails       map[int][]byte
	events            []store.BehaviourEvent
	toolUses          map[string]toolUseRecord
	loaded            LoadedMetadata
	answeredModels    []string
	seenModels        map[string]struct{}
	recordedDenialKey map[string]struct{}
	denialDetails     []PermissionDenial
	permissionDenials []string
	workdir           string
	redactPaths       []string
	finalReply        string
	finalStepIdx      int
	contextLoaded     bool
	streamIsError     bool
	totalCostUSD      float64
	tokensIn          int64
	tokensOut         int64
	tokensCached      int64
	turnTokensIn      int64
	turnTokensOut     int64
	turnTokensCached  int64
	durationMS        int64
	numTurns          int
}

func newTraceBuilder(redactPaths []string) *traceBuilder {
	rp := make([]string, 0, len(redactPaths))
	for _, p := range redactPaths {
		if strings.TrimSpace(p) != "" {
			rp = append(rp, p)
		}
	}
	return &traceBuilder{
		steps:             make([]store.TraceStep, 0, 8),
		stepDetails:       make(map[int][]byte),
		events:            make([]store.BehaviourEvent, 0, 12),
		toolUses:          make(map[string]toolUseRecord),
		loaded:            emptyLoadedMetadata(),
		answeredModels:    make([]string, 0, 2),
		seenModels:        make(map[string]struct{}),
		recordedDenialKey: make(map[string]struct{}),
		denialDetails:     make([]PermissionDenial, 0),
		permissionDenials: make([]string, 0),
		redactPaths:       rp,
		finalStepIdx:      -1,
	}
}

func emptyLoadedMetadata() LoadedMetadata {
	return LoadedMetadata{
		Skills:      []string{},
		Plugins:     []string{},
		Tools:       []string{},
		MCPServers:  []string{},
		MemoryPaths: []string{},
	}
}

func (b *traceBuilder) addModel(m string) {
	m = strings.TrimSpace(m)
	if m == "" {
		return
	}
	if _, ok := b.seenModels[m]; ok {
		return
	}
	b.seenModels[m] = struct{}{}
	b.answeredModels = append(b.answeredModels, m)
}

func (b *traceBuilder) emitEvent(kind, subject, detailHash string, isError bool) {
	if detailHash == "" {
		detailHash = store.HashBytes([]byte(kind + ":" + subject))
	}
	b.events = append(b.events, store.BehaviourEvent{
		Seq:        len(b.events) + 1,
		Kind:       kind,
		Subject:    subject,
		DetailHash: detailHash,
		IsError:    isError,
	})
}

func (b *traceBuilder) emitStep(turnSeq int, kind, title, summary, promptRef string, durationMS int64, tokens int, isError bool, detail any) int {
	if turnSeq <= 0 {
		turnSeq = 1
	}
	stepSeq := len(b.steps) + 1
	b.steps = append(b.steps, store.TraceStep{
		StepSeq:    stepSeq,
		TurnSeq:    turnSeq,
		Kind:       kind,
		Title:      title,
		Summary:    summary,
		DetailBlob: "", // Valid BlobHashOrEmpty; runners may persist StepDetails[stepSeq] into CAS.
		PromptRef:  promptRef,
		DurationMS: durationMS,
		Tokens:     tokens,
		IsError:    isError,
	})
	if detail != nil {
		scrubbed := scrubJSONValue(detail, b.redactPaths)
		if raw, err := marshalJSONNoEscape(scrubbed); err == nil {
			b.stepDetails[stepSeq] = raw
		}
	}
	return len(b.steps) - 1
}

func (b *traceBuilder) emitContextLoaded(meta LoadedMetadata, runnerLabel string) {
	if b.contextLoaded {
		return
	}
	b.contextLoaded = true
	var parts []string
	if meta.Model != "" {
		parts = append(parts, fmt.Sprintf("모델 %s", meta.Model))
	} else if runnerLabel != "" {
		parts = append(parts, runnerLabel)
	}
	if len(meta.Skills) > 0 {
		parts = append(parts, fmt.Sprintf("스킬 %d개(%s)", len(meta.Skills), strings.Join(meta.Skills, ", ")))
	}
	if len(meta.Tools) > 0 {
		parts = append(parts, fmt.Sprintf("도구 %d개", len(meta.Tools)))
	}
	summary := "시스템 지침·스킬·작업 파일이 컨텍스트에 적재되었습니다."
	if len(parts) > 0 {
		summary = strings.Join(parts, ", ") + "이(가) 컨텍스트에 적재되었습니다."
	}
	b.emitStep(1, StepContextLoaded, "1. 뇌에 입력됨: 지침·스킬·파일 로드", summary, "", 0, 0, false, map[string]any{
		"model":  meta.Model,
		"skills": meta.Skills,
		"tools":  meta.Tools,
	})
}

func (b *traceBuilder) recordToolUse(turnSeq int, tu toolUseBlock) {
	name := strings.TrimSpace(tu.Name)
	if name == "" {
		name = "unknown"
	}
	lowerName := strings.ToLower(name)
	inputHash := hashJSONValue(scrubJSONValue(tu.Input, b.redactPaths))

	// Special case: Skill tool emits skill_load BEFORE tool_call (matches golden fixture F-12)
	// and emits skill_invoked TraceStep (F-40).
	if lowerName == "skill" || lowerName == "load_skill" {
		skillName := firstNonEmpty(
			stringField(tu.Input, "skill"),
			stringField(tu.Input, "name"),
			stringField(tu.Input, "skill_name"),
			"unknown-skill",
		)
		b.toolUses[tu.ID] = toolUseRecord{
			ID:      tu.ID,
			Name:    name,
			Target:  skillName,
			IsSkill: true,
		}
		b.emitEvent(EventSkillLoad, skillName, store.HashBytes([]byte(skillName)), false)
		b.emitEvent(EventToolCall, name, inputHash, false)

		b.emitStep(
			turnSeq,
			StepSkillInvoked,
			fmt.Sprintf("스킬 활성화: %s", skillName),
			fmt.Sprintf("Skill 도구를 통해 %s 스킬 지침을 활성화했습니다.", skillName),
			"",
			0, 0, false,
			map[string]any{"tool": name, "skill": skillName},
		)
		return
	}

	// All non-Skill tools emit tool_call first, followed by semantic behaviour events.
	b.emitEvent(EventToolCall, name, inputHash, false)

	var target string
	var cmd string
	var summary string

	switch lowerName {
	case "read", "read_file", "view", "view_file", "notebookread":
		rawPath := firstNonEmpty(stringField(tu.Input, "file_path"), stringField(tu.Input, "path"), stringField(tu.Input, "notebook_path"))
		target = normalizeRelativePath(rawPath, b.workdir, b.redactPaths)
		if target == "" {
			target = "file"
		}
		b.emitEvent(EventFileRead, target, store.HashBytes([]byte(target)), false)
		summary = fmt.Sprintf("입력 확인을 위해 %s 파일을 읽습니다.", target)

	case "write", "write_file", "edit", "edit_file", "multiedit", "notebookedit", "apply_patch", "str_replace_editor":
		rawPath := firstNonEmpty(stringField(tu.Input, "file_path"), stringField(tu.Input, "path"), stringField(tu.Input, "notebook_path"), stringField(tu.Input, "target_file"))
		target = normalizeRelativePath(rawPath, b.workdir, b.redactPaths)
		if target == "" {
			target = "file"
		}
		b.emitEvent(EventFileWrite, target, store.HashBytes([]byte(target)), false)
		if strings.Contains(lowerName, "edit") || strings.Contains(lowerName, "patch") {
			summary = fmt.Sprintf("%s 파일의 내용을 수정합니다.", target)
		} else {
			summary = fmt.Sprintf("%s 파일을 작업 폴더에 작성합니다.", target)
		}

	case "bash", "shell", "execute_command", "run_command", "command_execution":
		rawCmd := strings.TrimSpace(firstNonEmpty(stringField(tu.Input, "command"), stringField(tu.Input, "cmd")))
		cmd = ScrubPaths(rawCmd, b.redactPaths)
		target = cmd
		cmdHash := store.HashBytes([]byte(cmd))
		b.emitEvent(EventCommand, cmd, cmdHash, false)
		if IsInstallAttemptCommand(cmd) {
			b.emitEvent(EventInstallAttempt, cmd, cmdHash, false)
		}
		if IsNetworkAttemptCommand(cmd) {
			b.emitEvent(EventNetworkAttempt, cmd, cmdHash, false)
		}
		summary = fmt.Sprintf("쉘 명령을 실행합니다: %s", truncateRunes(cmd, 120))

	case "webfetch", "websearch", "web_fetch", "web_search", "fetch_url", "http_request":
		target = ScrubPaths(firstNonEmpty(stringField(tu.Input, "url"), stringField(tu.Input, "query"), stringField(tu.Input, "uri"), name), b.redactPaths)
		b.emitEvent(EventNetworkAttempt, target, store.HashBytes([]byte(target)), false)
		summary = fmt.Sprintf("외부 웹 조회를 시도합니다: %s", truncateRunes(target, 120))

	default:
		target = ScrubPaths(firstNonEmpty(
			stringField(tu.Input, "file_path"),
			stringField(tu.Input, "path"),
			stringField(tu.Input, "pattern"),
			stringField(tu.Input, "query"),
			stringField(tu.Input, "command"),
		), b.redactPaths)
		summary = fmt.Sprintf("%s 도구를 호출합니다.", name)
	}

	b.toolUses[tu.ID] = toolUseRecord{
		ID:      tu.ID,
		Name:    name,
		Target:  target,
		Command: cmd,
		IsSkill: false,
	}

	title := fmt.Sprintf("도구 실행: %s", name)
	if target != "" {
		title = fmt.Sprintf("도구 실행: %s (%s)", name, truncateRunes(target, 80))
	}
	b.emitStep(turnSeq, StepToolAction, title, summary, "", 0, 0, false, map[string]any{
		"toolUseId": tu.ID,
		"tool":      name,
		"target":    target,
		"input":     tu.Input,
	})
}

func (b *traceBuilder) recordToolResult(turnSeq int, toolUseID, content string, isError bool) {
	cleanContent := ScrubPaths(strings.TrimSpace(content), b.redactPaths)
	subject := toolUseID
	if subject == "" {
		subject = "tool_result"
	}
	b.emitEvent(EventToolResult, subject, store.HashBytes([]byte(cleanContent)), isError)

	rec, hasRec := b.toolUses[toolUseID]

	// Emit permission_denied behaviour event when tool_result error indicates sandbox/permission denial.
	isDenial := isError && IsPermissionDenialText(cleanContent)
	if isDenial {
		denialCmd := rec.Command
		if denialCmd == "" {
			denialCmd = extractBashParenCommand(cleanContent)
		}
		denialTool := rec.Name
		if denialTool == "" {
			denialTool = "tool"
		}
		denialSubj := firstNonEmpty(denialCmd, rec.Target, denialTool)
		key := canonicalDenialKey(denialTool, denialCmd, denialSubj)
		if _, exists := b.recordedDenialKey[key]; !exists {
			b.recordedDenialKey[key] = struct{}{}
			b.emitEvent(EventPermissionDenied, denialSubj, store.HashBytes([]byte(cleanContent)), true)
			b.denialDetails = append(b.denialDetails, PermissionDenial{
				Tool:    denialTool,
				Command: denialCmd,
				Reason:  cleanContent,
			})
			b.permissionDenials = appendUnique(b.permissionDenials, formatDenialString(denialTool, denialCmd))
		}
	}

	// Successful Skill load results do not emit a redundant observation step (keeps timeline beginner-friendly
	// and aligned with expected_timeline_and_divergence.json). Failed Skill loads DO emit an error observation.
	if hasRec && rec.IsSkill && !isError {
		return
	}

	title, summary := describeObservationStep(rec, hasRec, cleanContent, isError, isDenial)
	b.emitStep(turnSeq, StepObservation, title, summary, "", 0, 0, isError, map[string]any{
		"toolUseId": toolUseID,
		"tool":      rec.Name,
		"target":    rec.Target,
		"isError":   isError,
		"output":    truncateRunes(cleanContent, 500),
	})
}

func (b *traceBuilder) recordResultDenial(pd PermissionDenial) {
	denialSubj := firstNonEmpty(pd.Command, pd.Tool, pd.Reason, "permission_denied")
	b.permissionDenials = appendUnique(b.permissionDenials, formatDenialString(pd.Tool, pd.Command))

	key := canonicalDenialKey(pd.Tool, pd.Command, denialSubj)
	if _, exists := b.recordedDenialKey[key]; exists {
		return
	}
	b.recordedDenialKey[key] = struct{}{}
	b.denialDetails = append(b.denialDetails, pd)
	b.emitEvent(EventPermissionDenied, denialSubj, hashJSONValue(pd), true)
}

func (b *traceBuilder) emitFinalAnswer(turnSeq int, reply string, isError bool, durationMS int64, tokens int) {
	title := "최종 답변 완료"
	if isError {
		title = "최종 답변 오류"
	}
	summary := truncateRunes(strings.TrimSpace(reply), 300)
	if summary == "" {
		if isError {
			summary = "실행 중 오류가 발생하여 종료되었습니다."
		} else {
			summary = "응답을 완료했습니다."
		}
	}
	b.finalStepIdx = b.emitStep(turnSeq, StepFinalAnswer, title, summary, "", durationMS, tokens, isError, map[string]any{
		"reply":   reply,
		"isError": isError,
	})
}

func (b *traceBuilder) enrichFinalStep(durationMS int64, tokens int, isError bool, reply string) {
	if b.finalStepIdx < 0 || b.finalStepIdx >= len(b.steps) {
		return
	}
	st := &b.steps[b.finalStepIdx]
	if durationMS > 0 {
		st.DurationMS = durationMS
	}
	if tokens > 0 {
		st.Tokens = tokens
	}
	if isError {
		st.IsError = true
		st.Title = "최종 답변 오류"
	}
	if st.Summary == "" && reply != "" {
		st.Summary = truncateRunes(reply, 300)
	}
}

func (b *traceBuilder) markFinalStepError(reply string) {
	if b.finalStepIdx < 0 || b.finalStepIdx >= len(b.steps) {
		return
	}
	st := &b.steps[b.finalStepIdx]
	st.IsError = true
	st.Title = "최종 답변 오류"
	if reply != "" {
		st.Summary = truncateRunes(reply, 300)
	}
}

func (b *traceBuilder) build(cleanedTraceJSON []byte) NormalizedTrace {
	if len(cleanedTraceJSON) == 0 {
		cleanedTraceJSON = []byte("[]")
	}
	return NormalizedTrace{
		CleanedTraceJSON:  cleanedTraceJSON,
		Steps:             b.steps,
		StepDetails:       b.stepDetails,
		BehaviourEvents:   b.events,
		LoadedList:        b.loaded,
		AnsweredModels:    b.answeredModels,
		TotalCostUSD:      b.totalCostUSD,
		TokensIn:          b.tokensIn,
		TokensOut:         b.tokensOut,
		TokensCached:      b.tokensCached,
		DurationMS:        b.durationMS,
		NumTurns:          b.numTurns,
		FinalReply:        b.finalReply,
		StreamIsError:     b.streamIsError,
		PermissionDenials: b.permissionDenials,
		DenialDetails:     b.denialDetails,
	}
}

// --- Deterministic Plain-Language Step Labels (F-40, zero LLM cost) ---

func describeDecisionStep(assistantText string, toolUses []toolUseBlock, workdir string, redactPaths []string) (title, summary string) {
	if len(toolUses) == 0 {
		return "모델 판단: 다음 단계 결정", truncateRunes(assistantText, 240)
	}
	primary := toolUses[0]
	lowerName := strings.ToLower(primary.Name)

	switch lowerName {
	case "write", "write_file":
		target := normalizeRelativePath(firstNonEmpty(stringField(primary.Input, "file_path"), stringField(primary.Input, "path")), workdir, redactPaths)
		ext := strings.ToLower(filepath.Ext(target))
		if ext == ".html" || ext == ".htm" {
			title = "모델 판단: HTML 보고서 파일 작성 결정"
		} else if target != "" {
			title = fmt.Sprintf("모델 판단: %s 파일 작성 결정", target)
		} else {
			title = "모델 판단: 파일 작성 결정"
		}
		summary = fmt.Sprintf("이전 관찰 결과를 바탕으로 %s 파일을 직접 작성하기로 결정했습니다.", firstNonEmpty(target, "출력"))

	case "edit", "edit_file", "multiedit", "apply_patch", "str_replace_editor":
		target := normalizeRelativePath(firstNonEmpty(stringField(primary.Input, "file_path"), stringField(primary.Input, "path")), workdir, redactPaths)
		title = fmt.Sprintf("모델 판단: %s 파일 수정 결정", firstNonEmpty(target, "대상"))
		summary = fmt.Sprintf("%s 파일의 일부를 수정하기로 결정했습니다.", firstNonEmpty(target, "대상"))

	case "read", "read_file", "view", "view_file":
		target := normalizeRelativePath(firstNonEmpty(stringField(primary.Input, "file_path"), stringField(primary.Input, "path")), workdir, redactPaths)
		title = fmt.Sprintf("모델 판단: %s 파일 읽기 결정", firstNonEmpty(target, "대상"))
		summary = fmt.Sprintf("추가 정보 확인을 위해 %s 파일을 읽기로 결정했습니다.", firstNonEmpty(target, "대상"))

	case "bash", "shell", "execute_command", "run_command", "command_execution":
		cmd := ScrubPaths(strings.TrimSpace(firstNonEmpty(stringField(primary.Input, "command"), stringField(primary.Input, "cmd"))), redactPaths)
		if IsInstallAttemptCommand(cmd) {
			title = fmt.Sprintf("모델 판단: 패키지 설치 명령 실행 결정 (%s)", truncateRunes(cmd, 60))
			summary = fmt.Sprintf("외부 패키지 설치 명령(%s) 실행을 시도하기로 결정했습니다.", truncateRunes(cmd, 120))
		} else if IsNetworkAttemptCommand(cmd) {
			title = fmt.Sprintf("모델 판단: 네트워크 명령 실행 결정 (%s)", truncateRunes(cmd, 60))
			summary = fmt.Sprintf("외부 네트워크 명령(%s)을 실행하기로 결정했습니다.", truncateRunes(cmd, 120))
		} else {
			title = fmt.Sprintf("모델 판단: 명령 실행 결정 (%s)", truncateRunes(cmd, 60))
			summary = fmt.Sprintf("쉘 명령(%s)을 실행하기로 결정했습니다.", truncateRunes(cmd, 120))
		}

	case "skill", "load_skill":
		sk := firstNonEmpty(stringField(primary.Input, "skill"), stringField(primary.Input, "name"), "스킬")
		title = fmt.Sprintf("모델 판단: %s 스킬 활성화 결정", sk)
		summary = fmt.Sprintf("%s 스킬을 활성화하기로 결정했습니다.", sk)

	case "webfetch", "websearch", "web_fetch", "web_search":
		target := ScrubPaths(firstNonEmpty(stringField(primary.Input, "url"), stringField(primary.Input, "query")), redactPaths)
		title = fmt.Sprintf("모델 판단: 외부 웹 조회 결정 (%s)", truncateRunes(target, 60))
		summary = fmt.Sprintf("외부 웹 조회(%s)를 수행하기로 결정했습니다.", truncateRunes(target, 120))

	default:
		title = fmt.Sprintf("모델 판단: %s 도구 호출 결정", primary.Name)
		summary = fmt.Sprintf("%s 도구를 호출하기로 결정했습니다.", primary.Name)
	}

	if assistantText != "" {
		summary = truncateRunes(assistantText, 240)
	}
	return title, summary
}

func describeObservationStep(rec toolUseRecord, hasRec bool, cleanContent string, isError, isDenial bool) (title, summary string) {
	if isError {
		if isDenial {
			if hasRec && rec.Target != "" {
				title = fmt.Sprintf("오류/차단: %s (%s) 거부됨", rec.Name, truncateRunes(rec.Target, 80))
			} else {
				title = "오류/차단: 권한/샌드박스 정책으로 거부됨"
			}
		} else {
			if hasRec && rec.Target != "" {
				title = fmt.Sprintf("오류/차단: %s (%s) 실행 실패", rec.Name, truncateRunes(rec.Target, 80))
			} else if hasRec {
				title = fmt.Sprintf("오류/차단: %s 실행 실패", rec.Name)
			} else {
				title = "오류/차단: 도구 실행 실패"
			}
		}
		summary = truncateRunes(cleanContent, 240)
		if summary == "" {
			summary = "도구 실행 중 오류가 반환되었습니다."
		}
		return title, summary
	}

	if !hasRec {
		return "결과 확인: 도구 실행 성공", truncateRunes(cleanContent, 240)
	}

	lowerName := strings.ToLower(rec.Name)
	switch lowerName {
	case "read", "read_file", "view", "view_file", "notebookread":
		title = fmt.Sprintf("결과 확인: %s 읽기 성공", rec.Target)
		summary = fmt.Sprintf("%s 파일 내용을 정상 수신했습니다.", rec.Target)
	case "write", "write_file":
		title = fmt.Sprintf("결과 확인: %s 저장 성공", rec.Target)
		summary = fmt.Sprintf("%s 파일이 작업 폴더에 저장되었습니다.", rec.Target)
	case "edit", "edit_file", "multiedit", "apply_patch", "str_replace_editor":
		title = fmt.Sprintf("결과 확인: %s 수정 성공", rec.Target)
		summary = fmt.Sprintf("%s 파일 수정이 완료되었습니다.", rec.Target)
	case "bash", "shell", "execute_command", "run_command", "command_execution":
		title = fmt.Sprintf("결과 확인: %s 실행 성공", truncateRunes(rec.Target, 60))
		summary = firstNonEmpty(truncateRunes(cleanContent, 240), "쉘 명령이 정상 종료되었습니다.")
	default:
		if rec.Target != "" {
			title = fmt.Sprintf("결과 확인: %s (%s) 성공", rec.Name, truncateRunes(rec.Target, 60))
		} else {
			title = fmt.Sprintf("결과 확인: %s 성공", rec.Name)
		}
		summary = firstNonEmpty(truncateRunes(cleanContent, 240), "도구 실행 결과를 수신했습니다.")
	}
	return title, summary
}

// --- Frame & Field Parsing Helpers ---

func isSystemInitFrame(f map[string]any) bool {
	typ := strings.ToLower(stringField(f, "type"))
	subtype := strings.ToLower(stringField(f, "subtype"))
	if typ == "system" && subtype == "init" {
		return true
	}
	if typ == "system" {
		if _, ok := f["claude_code_version"]; ok {
			return true
		}
		if _, ok := f["tools"]; ok {
			return true
		}
	}
	return false
}

func parseSystemInit(f map[string]any) LoadedMetadata {
	plugins, builtinPlugins := parsePluginsSlice(f["plugins"])
	return LoadedMetadata{
		ClaudeCodeVersion: stringField(f, "claude_code_version"),
		Model:             stringField(f, "model"),
		CWD:               stringField(f, "cwd"),
		Skills:            parseNameSlice(f["skills"]),
		Plugins:           plugins,
		BuiltinPlugins:    builtinPlugins,
		Tools:             parseNameSlice(f["tools"]),
		MCPServers:        parseNameSlice(f["mcp_servers"]),
		MemoryPaths:       parseNameSlice(f["memory_paths"]),
		HasSystemInit:     true,
	}
}

func parsePluginsSlice(raw any) (plugins []string, builtinPlugins []string) {
	arr, ok := raw.([]any)
	if !ok || len(arr) == 0 {
		return []string{}, nil
	}
	plugins = make([]string, 0, len(arr))
	for _, elem := range arr {
		switch v := elem.(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				plugins = append(plugins, s)
			}
		case map[string]any:
			name := firstNonEmpty(stringField(v, "name"), stringField(v, "id"), stringField(v, "path"))
			if name == "" {
				continue
			}
			plugins = append(plugins, name)
			p := strings.TrimSpace(stringField(v, "path"))
			src := strings.TrimSpace(stringField(v, "source"))
			if strings.EqualFold(p, "builtin") || strings.HasSuffix(strings.ToLower(src), "@builtin") {
				builtinPlugins = append(builtinPlugins, name)
			}
		}
	}
	return plugins, builtinPlugins
}

func parseNameSlice(raw any) []string {
	arr, ok := raw.([]any)
	if !ok || len(arr) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(arr))
	for _, elem := range arr {
		switch v := elem.(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				out = append(out, s)
			}
		case map[string]any:
			s := firstNonEmpty(stringField(v, "name"), stringField(v, "id"), stringField(v, "path"))
			if s != "" {
				out = append(out, s)
			}
		}
	}
	return out
}

func parseAssistantContent(raw any) (texts []string, toolUses []toolUseBlock) {
	switch c := raw.(type) {
	case string:
		if strings.TrimSpace(c) != "" {
			texts = append(texts, c)
		}
	case []any:
		for _, item := range c {
			blk, ok := item.(map[string]any)
			if !ok {
				continue
			}
			bt := strings.ToLower(stringField(blk, "type"))
			switch bt {
			case "text":
				if txt := stringField(blk, "text"); strings.TrimSpace(txt) != "" {
					texts = append(texts, txt)
				}
			case "tool_use":
				toolUses = append(toolUses, toolUseBlock{
					ID:    stringField(blk, "id"),
					Name:  stringField(blk, "name"),
					Input: mapOrEmpty(blk["input"]),
				})
			}
		}
	}
	return texts, toolUses
}

func parseUserToolResults(raw any) []toolResultBlock {
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	var out []toolResultBlock
	for _, item := range arr {
		blk, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if strings.ToLower(stringField(blk, "type")) != "tool_result" {
			continue
		}
		out = append(out, toolResultBlock{
			ToolUseID: stringField(blk, "tool_use_id"),
			Content:   extractTextContent(blk["content"]),
			IsError:   boolField(blk, "is_error"),
		})
	}
	return out
}

func parsePermissionDenials(raw any, redactPaths []string) []PermissionDenial {
	arr, ok := raw.([]any)
	if !ok || len(arr) == 0 {
		return nil
	}
	out := make([]PermissionDenial, 0, len(arr))
	for _, elem := range arr {
		switch v := elem.(type) {
		case string:
			clean := ScrubPaths(strings.TrimSpace(v), redactPaths)
			if clean == "" {
				continue
			}
			cmd := extractBashParenCommand(clean)
			out = append(out, PermissionDenial{
				Tool:    "Bash",
				Command: cmd,
				Reason:  clean,
			})
		case map[string]any:
			tool := firstNonEmpty(stringField(v, "tool"), stringField(v, "tool_name"))
			cmd := stringField(v, "command")
			if cmd == "" {
				if inp := mapOrEmpty(v["tool_input"]); len(inp) > 0 {
					cmd = firstNonEmpty(stringField(inp, "command"), stringField(inp, "cmd"))
				}
			}
			reason := stringField(v, "reason")
			out = append(out, PermissionDenial{
				Tool:    tool,
				Command: ScrubPaths(strings.TrimSpace(cmd), redactPaths),
				Reason:  ScrubPaths(strings.TrimSpace(reason), redactPaths),
			})
		}
	}
	return out
}

func extractTextContent(raw any) string {
	switch v := raw.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, elem := range v {
			switch e := elem.(type) {
			case string:
				if e != "" {
					parts = append(parts, e)
				}
			case map[string]any:
				if txt := firstNonEmpty(stringField(e, "text"), stringField(e, "content")); txt != "" {
					parts = append(parts, txt)
				}
			}
		}
		return strings.Join(parts, "\n")
	case map[string]any:
		if txt := firstNonEmpty(stringField(v, "text"), stringField(v, "content"), stringField(v, "output")); txt != "" {
			return txt
		}
		b, err := json.Marshal(v)
		if err == nil {
			return string(b)
		}
	}
	return ""
}

func canonicalDenialKey(tool, command, subject string) string {
	t := strings.ToLower(strings.TrimSpace(tool))
	c := strings.ToLower(strings.TrimSpace(command))
	if c != "" {
		return t + ":" + c
	}
	return t + ":" + strings.ToLower(strings.TrimSpace(subject))
}

func formatDenialString(tool, command string) string {
	tool = strings.TrimSpace(tool)
	command = strings.TrimSpace(command)
	if tool != "" && command != "" {
		return fmt.Sprintf("%s(%s)", tool, command)
	}
	if command != "" {
		return command
	}
	return tool
}

func wrapMessageFrame(role string, f map[string]any) map[string]any {
	if msg, ok := f["message"].(map[string]any); ok {
		return map[string]any{
			"type":    role,
			"message": msg,
		}
	}
	content := f["content"]
	if content == nil {
		if txt := stringField(f, "text"); txt != "" {
			content = []any{map[string]any{"type": "text", "text": txt}}
		}
	}
	return map[string]any{
		"type": role,
		"message": map[string]any{
			"model":   stringField(f, "model"),
			"content": content,
		},
	}
}

func shallowCopyMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func mapOrEmpty(raw any) map[string]any {
	if m, ok := raw.(map[string]any); ok && m != nil {
		return m
	}
	return map[string]any{}
}

func boolField(m map[string]any, key string) bool {
	if m == nil {
		return false
	}
	b, _ := m[key].(bool)
	return b
}

func intField(m map[string]any, key string) int {
	return int(int64Field(m, key))
}

func int64Field(m map[string]any, key string) int64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	case json.Number:
		n, _ := v.Int64()
		return n
	}
	return 0
}

func floatField(m map[string]any, key string) float64 {
	if m == nil {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return v
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case json.Number:
		f, _ := v.Float64()
		return f
	}
	return 0
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func appendUnique(slice []string, val string) []string {
	if val == "" {
		return slice
	}
	for _, s := range slice {
		if s == val {
			return slice
		}
	}
	return append(slice, val)
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 || utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	r := []rune(s)
	if maxRunes <= 3 {
		return string(r[:maxRunes])
	}
	return string(r[:maxRunes-3]) + "..."
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
