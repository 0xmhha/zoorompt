// Package capture implements the hardened 127.0.0.1 streaming capture proxy,
// outbound Keychain API-key injection (D-18), and the per-turn 9-segment
// session context ledger classifier (F-06, F-47, RT-05).
package capture

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/0xmhha/zoorompt/internal/store"
)

// Canonical 9 context ledger segment kinds matching api/schema/contract.json (F-47, LE-07).
const (
	SegmentHarnessSystem    = "harness_system"
	SegmentAuthorPrompt     = "author_prompt"
	SegmentSkillBody        = "skill_body"
	SegmentToolDefinitions  = "tool_definitions"
	SegmentHarnessReminder  = "harness_reminder"
	SegmentUserInput        = "user_input"
	SegmentAssistantHistory = "assistant_history"
	SegmentToolResults      = "tool_results"
	SegmentExcludedPrivate  = "excluded_private"
)

// Canonical segment roles matching api/schema/contract.json ContextSegmentRole.
const (
	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
)

// ContextSegment describes a classified slice of the model's context window for one turn (F-47).
type ContextSegment struct {
	Kind       string `json:"kind"`
	SourcePath string `json:"sourcePath"`
	Cached     bool   `json:"cached,omitempty"`
	BlockCount int    `json:"blockCount,omitempty"`
	ToolCount  int    `json:"toolCount,omitempty"`
	Role       string `json:"role,omitempty"`
	SkillName  string `json:"skillName,omitempty"`
	Bytes      int    `json:"bytes"`
	EstTokens  int    `json:"estTokens"`
}

// classifiedRequest holds the complete classification result plus raw canonical bytes
// for persisting system_prompt, tools_schema, and sanitized messages blobs in CAS.
type classifiedRequest struct {
	Segments          []ContextSegment
	SystemBytes       []byte
	SystemHash        string
	ToolsBytes        []byte
	ToolsHash         string
	SanitizedMessages []byte
}

var (
	dummyKeyPattern    = regexp.MustCompile(`sk-(?:ant-)?zoorompt-dummy-[A-Za-z0-9_-]+`)
	frontmatterNameRe  = regexp.MustCompile(`(?m)^name\s*:\s*["']?([^"'\r\n#]+?)["']?\s*$`)
	sensitiveJSONKeys  = map[string]struct{}{
		"authorization":       {},
		"x-api-key":           {},
		"cookie":              {},
		"set-cookie":          {},
		"proxy-authorization": {},
	}
	harnessBoilerplateMarkers = []string{
		"you are claude code",
		"claude code, anthropic's official cli",
		"x-anthropic-billing-header",
	}
)

// ClassifyAnthropicRequest parses an Anthropic /v1/messages request body into the canonical
// 9-kind context ledger segments, SHA-256 content hashes for system prompt & tools schema,
// and a sanitized messages JSON payload with all auth/cookie fields stripped (F-47, N-08).
func ClassifyAnthropicRequest(body []byte, excludedPrivate []string) (segments []ContextSegment, sysHash, toolsHash string, sanitizedMessages []byte, err error) {
	res, err := classifyAnthropicDetailed(body, excludedPrivate)
	if err != nil {
		return nil, "", "", nil, err
	}
	return res.Segments, res.SystemHash, res.ToolsHash, res.SanitizedMessages, nil
}

// ClassifyOpenAIRequest parses an OpenAI /v1/chat/completions or /v1/responses request body
// into the canonical 9-kind context ledger segments, SHA-256 content hashes for system prompt
// & tools schema, and a sanitized messages/input JSON payload (F-47, N-08).
func ClassifyOpenAIRequest(body []byte, excludedPrivate []string) (segments []ContextSegment, sysHash, toolsHash string, sanitizedMessages []byte, err error) {
	res, err := classifyOpenAIDetailed(body, excludedPrivate)
	if err != nil {
		return nil, "", "", nil, err
	}
	return res.Segments, res.SystemHash, res.ToolsHash, res.SanitizedMessages, nil
}

type anthropicRequest struct {
	System   json.RawMessage   `json:"system"`
	Tools    []json.RawMessage `json:"tools"`
	Messages []json.RawMessage `json:"messages"`
}

type anthropicSystemBlock struct {
	Type         string          `json:"type"`
	Text         string          `json:"text"`
	CacheControl json.RawMessage `json:"cache_control"`
}

type anthropicMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type anthropicContentBlock struct {
	Type         string          `json:"type"`
	Text         string          `json:"text"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	Input        json.RawMessage `json:"input"`
	ToolUseID    string          `json:"tool_use_id"`
	Content      json.RawMessage `json:"content"`
	CacheControl json.RawMessage `json:"cache_control"`
}

func classifyAnthropicDetailed(body []byte, excludedPrivate []string) (classifiedRequest, error) {
	trimmedBody := bytes.TrimSpace(body)
	if len(trimmedBody) == 0 || trimmedBody[0] != '{' {
		return classifiedRequest{}, fmt.Errorf("parse anthropic request: body must be a JSON object")
	}
	var req anthropicRequest
	if err := json.Unmarshal(trimmedBody, &req); err != nil {
		return classifiedRequest{}, fmt.Errorf("parse anthropic request: %w", err)
	}

	out := classifiedRequest{
		Segments: make([]ContextSegment, 0, 8),
	}

	// 1. System prompt (string or array of content blocks).
	trimmedSys := bytes.TrimSpace(req.System)
	if len(trimmedSys) > 0 && !bytes.Equal(trimmedSys, []byte("null")) {
		sanSys, err := sanitizeRawJSON(trimmedSys)
		if err != nil {
			return classifiedRequest{}, fmt.Errorf("sanitize anthropic system: %w", err)
		}
		if len(sanSys) > 0 && !bytes.Equal(sanSys, []byte(`""`)) && !bytes.Equal(sanSys, []byte("[]")) {
			out.SystemBytes = sanSys
			out.SystemHash = store.HashBytes(sanSys)
		}

		switch trimmedSys[0] {
		case '"':
			var sysText string
			if err := json.Unmarshal(trimmedSys, &sysText); err == nil && sysText != "" {
				kind := SegmentAuthorPrompt
				if isHarnessBoilerplate(sysText) {
					kind = SegmentHarnessSystem
				}
				n := len(sysText)
				out.Segments = append(out.Segments, ContextSegment{
					Kind:       kind,
					SourcePath: "system",
					Cached:     false,
					BlockCount: 1,
					Bytes:      n,
					EstTokens:  estimateTokens(n),
				})
			}
		case '[':
			var blocks []anthropicSystemBlock
			if err := json.Unmarshal(trimmedSys, &blocks); err == nil && len(blocks) > 0 {
				out.Segments = append(out.Segments, classifyAnthropicSystemBlocks(blocks)...)
			}
		}
	}

	// 2. Tools definitions.
	if len(req.Tools) > 0 {
		toolsRaw, err := sanitizeRawJSONArray(req.Tools)
		if err != nil {
			return classifiedRequest{}, fmt.Errorf("sanitize anthropic tools: %w", err)
		}
		out.ToolsBytes = toolsRaw
		out.ToolsHash = store.HashBytes(toolsRaw)
		out.Segments = append(out.Segments, ContextSegment{
			Kind:       SegmentToolDefinitions,
			SourcePath: "tools",
			ToolCount:  len(req.Tools),
			Bytes:      len(toolsRaw),
			EstTokens:  estimateTokens(len(toolsRaw)),
		})
	}

	// 3. Messages (track Skill tool_use IDs so subsequent tool_result blocks map to skill_body).
	skillToolUseIDs := make(map[string]string)
	for i, rawMsg := range req.Messages {
		var msg anthropicMessage
		if err := json.Unmarshal(rawMsg, &msg); err != nil {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(msg.Role))
		contentRaw := bytes.TrimSpace(msg.Content)

		switch role {
		case RoleSystem:
			n := measureContentBytes(contentRaw)
			out.Segments = append(out.Segments, ContextSegment{
				Kind:       SegmentHarnessReminder,
				SourcePath: fmt.Sprintf("messages[%d]", i),
				Role:       RoleSystem,
				Bytes:      n,
				EstTokens:  estimateTokens(n),
			})

		case RoleAssistant:
			collectAnthropicSkillToolUses(contentRaw, skillToolUseIDs)
			n := measureContentBytes(contentRaw)
			out.Segments = append(out.Segments, ContextSegment{
				Kind:       SegmentAssistantHistory,
				SourcePath: fmt.Sprintf("messages[%d]", i),
				Role:       RoleAssistant,
				Bytes:      n,
				EstTokens:  estimateTokens(n),
			})

		case RoleUser:
			out.Segments = append(out.Segments, classifyAnthropicUserMessage(i, contentRaw, skillToolUseIDs)...)

		case RoleTool:
			text, n := extractTextAndBytes(contentRaw)
			seg := ContextSegment{
				Kind:       SegmentToolResults,
				SourcePath: fmt.Sprintf("messages[%d]", i),
				Role:       RoleTool,
				Bytes:      n,
				EstTokens:  estimateTokens(n),
			}
			if skillName := extractSkillNameFromFrontmatter(text); skillName != "" {
				seg.Kind = SegmentSkillBody
				seg.SkillName = skillName
			}
			out.Segments = append(out.Segments, seg)
		}
	}

	// 4. Excluded private paths (recorded with 0 bytes / 0 tokens per F-10, N-12).
	out.Segments = appendExcludedPrivateSegments(out.Segments, excludedPrivate)

	// 5. Sanitized messages JSON array.
	sanMsgs, err := sanitizeRawJSONArray(req.Messages)
	if err != nil {
		return classifiedRequest{}, fmt.Errorf("sanitize anthropic messages: %w", err)
	}
	out.SanitizedMessages = sanMsgs

	return out, nil
}

func classifyAnthropicSystemBlocks(blocks []anthropicSystemBlock) []ContextSegment {
	type classifiedBlock struct {
		kind   string
		cached bool
		bytes  int
	}
	items := make([]classifiedBlock, len(blocks))
	for i, blk := range blocks {
		cached := hasCacheControl(blk.CacheControl)
		kind := SegmentAuthorPrompt
		if cached || isHarnessBoilerplate(blk.Text) {
			kind = SegmentHarnessSystem
		}
		n := len(blk.Text)
		if n == 0 {
			if raw, err := json.Marshal(blk); err == nil {
				n = len(raw)
			}
		}
		items[i] = classifiedBlock{kind: kind, cached: cached, bytes: n}
	}

	var segs []ContextSegment
	for start := 0; start < len(items); {
		end := start
		totalBytes := items[start].bytes
		anyCached := items[start].cached
		for end+1 < len(items) && items[end+1].kind == items[start].kind {
			end++
			totalBytes += items[end].bytes
			if items[end].cached {
				anyCached = true
			}
		}
		sourcePath := fmt.Sprintf("system[%d]", start)
		if end > start {
			sourcePath = fmt.Sprintf("system[%d..%d]", start, end)
		}
		segs = append(segs, ContextSegment{
			Kind:       items[start].kind,
			SourcePath: sourcePath,
			Cached:     anyCached,
			BlockCount: end - start + 1,
			Bytes:      totalBytes,
			EstTokens:  estimateTokens(totalBytes),
		})
		start = end + 1
	}
	return segs
}

func collectAnthropicSkillToolUses(contentRaw []byte, skillToolUseIDs map[string]string) {
	if len(contentRaw) == 0 || contentRaw[0] != '[' {
		return
	}
	var blocks []anthropicContentBlock
	if err := json.Unmarshal(contentRaw, &blocks); err != nil {
		return
	}
	for _, blk := range blocks {
		if blk.Type == "tool_use" && strings.EqualFold(blk.Name, "Skill") && blk.ID != "" {
			skillToolUseIDs[blk.ID] = extractSkillNameFromInput(blk.Input)
		}
	}
}

func classifyAnthropicUserMessage(msgIdx int, contentRaw []byte, skillToolUseIDs map[string]string) []ContextSegment {
	if len(contentRaw) == 0 {
		return []ContextSegment{{
			Kind:       SegmentUserInput,
			SourcePath: fmt.Sprintf("messages[%d]", msgIdx),
			Role:       RoleUser,
			Bytes:      0,
			EstTokens:  0,
		}}
	}

	if contentRaw[0] == '"' {
		var text string
		if err := json.Unmarshal(contentRaw, &text); err == nil {
			kind := SegmentUserInput
			if isSystemReminderText(text) {
				kind = SegmentHarnessReminder
			}
			n := len(text)
			return []ContextSegment{{
				Kind:       kind,
				SourcePath: fmt.Sprintf("messages[%d]", msgIdx),
				Role:       RoleUser,
				Bytes:      n,
				EstTokens:  estimateTokens(n),
			}}
		}
	}

	if contentRaw[0] == '[' {
		var blocks []anthropicContentBlock
		if err := json.Unmarshal(contentRaw, &blocks); err == nil && len(blocks) > 0 {
			hasSpecial := false
			for _, blk := range blocks {
				if blk.Type == "tool_result" || (blk.Type == "text" && isSystemReminderText(blk.Text)) {
					hasSpecial = true
					break
				}
			}
			if !hasSpecial {
				n := measureContentBytes(contentRaw)
				cached := false
				for _, blk := range blocks {
					if hasCacheControl(blk.CacheControl) {
						cached = true
						break
					}
				}
				return []ContextSegment{{
					Kind:       SegmentUserInput,
					SourcePath: fmt.Sprintf("messages[%d]", msgIdx),
					Role:       RoleUser,
					Cached:     cached,
					Bytes:      n,
					EstTokens:  estimateTokens(n),
				}}
			}

			segs := make([]ContextSegment, 0, len(blocks))
			for j, blk := range blocks {
				path := fmt.Sprintf("messages[%d].content[%d]", msgIdx, j)
				cached := hasCacheControl(blk.CacheControl)

				switch blk.Type {
				case "tool_result":
					text, n := extractTextAndBytes(blk.Content)
					skillName, isSkillCall := skillToolUseIDs[blk.ToolUseID]
					if !isSkillCall {
						if fmName := extractSkillNameFromFrontmatter(text); fmName != "" {
							isSkillCall = true
							skillName = fmName
						}
					} else if skillName == "" {
						skillName = extractSkillNameFromFrontmatter(text)
					}

					if isSkillCall {
						segs = append(segs, ContextSegment{
							Kind:       SegmentSkillBody,
							SourcePath: path,
							Cached:     cached,
							Role:       RoleTool,
							SkillName:  skillName,
							Bytes:      n,
							EstTokens:  estimateTokens(n),
						})
					} else {
						segs = append(segs, ContextSegment{
							Kind:       SegmentToolResults,
							SourcePath: path,
							Cached:     cached,
							Role:       RoleTool,
							Bytes:      n,
							EstTokens:  estimateTokens(n),
						})
					}

				case "text":
					kind := SegmentUserInput
					if isSystemReminderText(blk.Text) {
						kind = SegmentHarnessReminder
					}
					n := len(blk.Text)
					segs = append(segs, ContextSegment{
						Kind:       kind,
						SourcePath: path,
						Cached:     cached,
						Role:       RoleUser,
						Bytes:      n,
						EstTokens:  estimateTokens(n),
					})

				default:
					rawBlk, _ := json.Marshal(blk)
					n := len(rawBlk)
					segs = append(segs, ContextSegment{
						Kind:       SegmentUserInput,
						SourcePath: path,
						Cached:     cached,
						Role:       RoleUser,
						Bytes:      n,
						EstTokens:  estimateTokens(n),
					})
				}
			}
			return segs
		}
	}

	n := measureContentBytes(contentRaw)
	return []ContextSegment{{
		Kind:       SegmentUserInput,
		SourcePath: fmt.Sprintf("messages[%d]", msgIdx),
		Role:       RoleUser,
		Bytes:      n,
		EstTokens:  estimateTokens(n),
	}}
}

// --- OpenAI Chat Completions (/v1/chat/completions) & Responses (/v1/responses) Classifier ---

type openAIRequest struct {
	Instructions json.RawMessage   `json:"instructions"`
	Tools        []json.RawMessage `json:"tools"`
	Functions    []json.RawMessage `json:"functions"`
	Messages     []json.RawMessage `json:"messages"`
	Input        json.RawMessage   `json:"input"`
}

type openAIChatMessage struct {
	Role       string           `json:"role"`
	Content    json.RawMessage  `json:"content"`
	ToolCallID string           `json:"tool_call_id"`
	ToolCalls  []openAIToolCall `json:"tool_calls"`
}

type openAIToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type openAIResponseInputItem struct {
	Type      string          `json:"type"`
	Role      string          `json:"role"`
	Content   json.RawMessage `json:"content"`
	CallID    string          `json:"call_id"`
	Name      string          `json:"name"`
	Arguments string          `json:"arguments"`
	Output    json.RawMessage `json:"output"`
}

func classifyOpenAIDetailed(body []byte, excludedPrivate []string) (classifiedRequest, error) {
	trimmedBody := bytes.TrimSpace(body)
	if len(trimmedBody) == 0 || trimmedBody[0] != '{' {
		return classifiedRequest{}, fmt.Errorf("parse openai request: body must be a JSON object")
	}
	var req openAIRequest
	if err := json.Unmarshal(trimmedBody, &req); err != nil {
		return classifiedRequest{}, fmt.Errorf("parse openai request: %w", err)
	}

	out := classifiedRequest{
		Segments: make([]ContextSegment, 0, 8),
	}

	// Tools (prefer "tools", fallback to legacy "functions").
	toolsSlice := req.Tools
	toolsPath := "tools"
	if len(toolsSlice) == 0 && len(req.Functions) > 0 {
		toolsSlice = req.Functions
		toolsPath = "functions"
	}

	var sysPieces []json.RawMessage

	// Responses API top-level instructions.
	trimmedInstr := bytes.TrimSpace(req.Instructions)
	if len(trimmedInstr) > 0 && !bytes.Equal(trimmedInstr, []byte("null")) {
		var instr string
		if err := json.Unmarshal(trimmedInstr, &instr); err == nil && instr != "" {
			sysPieces = append(sysPieces, trimmedInstr)
			kind := SegmentAuthorPrompt
			if isHarnessBoilerplate(instr) {
				kind = SegmentHarnessSystem
			}
			out.Segments = append(out.Segments, ContextSegment{
				Kind:       kind,
				SourcePath: "instructions",
				BlockCount: 1,
				Bytes:      len(instr),
				EstTokens:  estimateTokens(len(instr)),
			})
		}
	}

	if len(toolsSlice) > 0 {
		toolsRaw, err := sanitizeRawJSONArray(toolsSlice)
		if err != nil {
			return classifiedRequest{}, fmt.Errorf("sanitize openai tools: %w", err)
		}
		out.ToolsBytes = toolsRaw
		out.ToolsHash = store.HashBytes(toolsRaw)
		out.Segments = append(out.Segments, ContextSegment{
			Kind:       SegmentToolDefinitions,
			SourcePath: toolsPath,
			ToolCount:  len(toolsSlice),
			Bytes:      len(toolsRaw),
			EstTokens:  estimateTokens(len(toolsRaw)),
		})
	}

	skillCallIDs := make(map[string]string)

	if len(req.Messages) > 0 {
		// Chat Completions API (/v1/chat/completions)
		for i, rawMsg := range req.Messages {
			var msg openAIChatMessage
			if err := json.Unmarshal(rawMsg, &msg); err != nil {
				continue
			}
			role := strings.ToLower(strings.TrimSpace(msg.Role))
			text, n := extractTextAndBytes(msg.Content)
			if n == 0 && len(msg.ToolCalls) > 0 {
				if tcRaw, err := json.Marshal(msg.ToolCalls); err == nil {
					n = len(tcRaw)
				}
			}

			switch role {
			case RoleSystem, "developer":
				if isSystemReminderText(text) {
					out.Segments = append(out.Segments, ContextSegment{
						Kind:       SegmentHarnessReminder,
						SourcePath: fmt.Sprintf("messages[%d]", i),
						Role:       RoleSystem,
						Bytes:      n,
						EstTokens:  estimateTokens(n),
					})
				} else {
					sysPieces = append(sysPieces, rawMsg)
					kind := SegmentAuthorPrompt
					if isHarnessBoilerplate(text) {
						kind = SegmentHarnessSystem
					}
					out.Segments = append(out.Segments, ContextSegment{
						Kind:       kind,
						SourcePath: fmt.Sprintf("messages[%d]", i),
						Role:       RoleSystem,
						BlockCount: 1,
						Bytes:      n,
						EstTokens:  estimateTokens(n),
					})
				}

			case RoleUser:
				kind := SegmentUserInput
				if isSystemReminderText(text) {
					kind = SegmentHarnessReminder
				}
				out.Segments = append(out.Segments, ContextSegment{
					Kind:       kind,
					SourcePath: fmt.Sprintf("messages[%d]", i),
					Role:       RoleUser,
					Bytes:      n,
					EstTokens:  estimateTokens(n),
				})

			case RoleAssistant:
				for _, tc := range msg.ToolCalls {
					if strings.EqualFold(tc.Function.Name, "Skill") && tc.ID != "" {
						skillCallIDs[tc.ID] = extractSkillNameFromInput(json.RawMessage(tc.Function.Arguments))
					}
				}
				out.Segments = append(out.Segments, ContextSegment{
					Kind:       SegmentAssistantHistory,
					SourcePath: fmt.Sprintf("messages[%d]", i),
					Role:       RoleAssistant,
					Bytes:      n,
					EstTokens:  estimateTokens(n),
				})

			case RoleTool, "function":
				skillName, isSkill := skillCallIDs[msg.ToolCallID]
				if !isSkill {
					if fmName := extractSkillNameFromFrontmatter(text); fmName != "" {
						isSkill = true
						skillName = fmName
					}
				} else if skillName == "" {
					skillName = extractSkillNameFromFrontmatter(text)
				}
				if isSkill {
					out.Segments = append(out.Segments, ContextSegment{
						Kind:       SegmentSkillBody,
						SourcePath: fmt.Sprintf("messages[%d]", i),
						Role:       RoleTool,
						SkillName:  skillName,
						Bytes:      n,
						EstTokens:  estimateTokens(n),
					})
				} else {
					out.Segments = append(out.Segments, ContextSegment{
						Kind:       SegmentToolResults,
						SourcePath: fmt.Sprintf("messages[%d]", i),
						Role:       RoleTool,
						Bytes:      n,
						EstTokens:  estimateTokens(n),
					})
				}
			}
		}

		sanMsgs, err := sanitizeRawJSONArray(req.Messages)
		if err != nil {
			return classifiedRequest{}, fmt.Errorf("sanitize openai messages: %w", err)
		}
		out.SanitizedMessages = sanMsgs
	} else if trimmedInput := bytes.TrimSpace(req.Input); len(trimmedInput) > 0 && !bytes.Equal(trimmedInput, []byte("null")) {
		// Responses API (/v1/responses)
		switch trimmedInput[0] {
		case '"':
			var text string
			if err := json.Unmarshal(trimmedInput, &text); err == nil {
				out.Segments = append(out.Segments, ContextSegment{
					Kind:       SegmentUserInput,
					SourcePath: "input",
					Role:       RoleUser,
					Bytes:      len(text),
					EstTokens:  estimateTokens(len(text)),
				})
			}
		case '[':
			var items []json.RawMessage
			if err := json.Unmarshal(trimmedInput, &items); err == nil {
				for i, rawItem := range items {
					var item openAIResponseInputItem
					if err := json.Unmarshal(rawItem, &item); err != nil {
						continue
					}
					itemType := strings.ToLower(strings.TrimSpace(item.Type))
					role := strings.ToLower(strings.TrimSpace(item.Role))

					switch {
					case itemType == "function_call":
						if strings.EqualFold(item.Name, "Skill") && item.CallID != "" {
							skillCallIDs[item.CallID] = extractSkillNameFromInput(json.RawMessage(item.Arguments))
						}
						n := len(rawItem)
						out.Segments = append(out.Segments, ContextSegment{
							Kind:       SegmentAssistantHistory,
							SourcePath: fmt.Sprintf("input[%d]", i),
							Role:       RoleAssistant,
							Bytes:      n,
							EstTokens:  estimateTokens(n),
						})

					case itemType == "function_call_output":
						text, n := extractTextAndBytes(item.Output)
						skillName, isSkill := skillCallIDs[item.CallID]
						if !isSkill {
							if fmName := extractSkillNameFromFrontmatter(text); fmName != "" {
								isSkill = true
								skillName = fmName
							}
						} else if skillName == "" {
							skillName = extractSkillNameFromFrontmatter(text)
						}
						if isSkill {
							out.Segments = append(out.Segments, ContextSegment{
								Kind:       SegmentSkillBody,
								SourcePath: fmt.Sprintf("input[%d]", i),
								Role:       RoleTool,
								SkillName:  skillName,
								Bytes:      n,
								EstTokens:  estimateTokens(n),
							})
						} else {
							out.Segments = append(out.Segments, ContextSegment{
								Kind:       SegmentToolResults,
								SourcePath: fmt.Sprintf("input[%d]", i),
								Role:       RoleTool,
								Bytes:      n,
								EstTokens:  estimateTokens(n),
							})
						}

					case role == RoleSystem || role == "developer":
						text, n := extractTextAndBytes(item.Content)
						if isSystemReminderText(text) {
							out.Segments = append(out.Segments, ContextSegment{
								Kind:       SegmentHarnessReminder,
								SourcePath: fmt.Sprintf("input[%d]", i),
								Role:       RoleSystem,
								Bytes:      n,
								EstTokens:  estimateTokens(n),
							})
						} else {
							sysPieces = append(sysPieces, rawItem)
							kind := SegmentAuthorPrompt
							if isHarnessBoilerplate(text) {
								kind = SegmentHarnessSystem
							}
							out.Segments = append(out.Segments, ContextSegment{
								Kind:       kind,
								SourcePath: fmt.Sprintf("input[%d]", i),
								Role:       RoleSystem,
								BlockCount: 1,
								Bytes:      n,
								EstTokens:  estimateTokens(n),
							})
						}

					case role == RoleAssistant:
						_, n := extractTextAndBytes(item.Content)
						out.Segments = append(out.Segments, ContextSegment{
							Kind:       SegmentAssistantHistory,
							SourcePath: fmt.Sprintf("input[%d]", i),
							Role:       RoleAssistant,
							Bytes:      n,
							EstTokens:  estimateTokens(n),
						})

					case role == RoleUser:
						text, n := extractTextAndBytes(item.Content)
						kind := SegmentUserInput
						if isSystemReminderText(text) {
							kind = SegmentHarnessReminder
						}
						out.Segments = append(out.Segments, ContextSegment{
							Kind:       kind,
							SourcePath: fmt.Sprintf("input[%d]", i),
							Role:       RoleUser,
							Bytes:      n,
							EstTokens:  estimateTokens(n),
						})
					}
				}
			}
		}

		sanInput, err := sanitizeRawJSON(trimmedInput)
		if err != nil {
			return classifiedRequest{}, fmt.Errorf("sanitize openai input: %w", err)
		}
		out.SanitizedMessages = sanInput
	} else {
		out.SanitizedMessages = []byte("[]")
	}

	if len(sysPieces) > 0 {
		sysRaw, err := sanitizeRawJSONArray(sysPieces)
		if err != nil {
			return classifiedRequest{}, fmt.Errorf("sanitize openai system: %w", err)
		}
		out.SystemBytes = sysRaw
		out.SystemHash = store.HashBytes(sysRaw)
	}

	out.Segments = appendExcludedPrivateSegments(out.Segments, excludedPrivate)
	return out, nil
}

// --- Helpers ---

func appendExcludedPrivateSegments(segs []ContextSegment, excludedPrivate []string) []ContextSegment {
	for _, p := range excludedPrivate {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		segs = append(segs, ContextSegment{
			Kind:       SegmentExcludedPrivate,
			SourcePath: p,
			Bytes:      0,
			EstTokens:  0,
		})
	}
	return segs
}

func hasCacheControl(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func isHarnessBoilerplate(text string) bool {
	lower := strings.ToLower(text)
	for _, m := range harnessBoilerplateMarkers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

func isSystemReminderText(text string) bool {
	trimmed := strings.TrimSpace(text)
	return strings.HasPrefix(trimmed, "<system-reminder>") && strings.HasSuffix(trimmed, "</system-reminder>")
}

func extractSkillNameFromInput(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal(trimmed, &m); err != nil {
		return ""
	}
	for _, key := range []string{"skill", "name", "skill_name"} {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func extractSkillNameFromFrontmatter(text string) string {
	trimmed := strings.TrimSpace(text)
	if !strings.HasPrefix(trimmed, "---\n") && !strings.HasPrefix(trimmed, "---\r\n") {
		return ""
	}
	rest := trimmed[3:]
	rest = strings.TrimPrefix(rest, "\r")
	rest = strings.TrimPrefix(rest, "\n")
	endIdx := strings.Index(rest, "\n---")
	if endIdx < 0 {
		return ""
	}
	fm := rest[:endIdx]
	m := frontmatterNameRe.FindStringSubmatch(fm)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(m[1])
}

func extractTextAndBytes(raw json.RawMessage) (string, int) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return "", 0
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			return s, len(s)
		}
	}
	if trimmed[0] == '[' {
		var parts []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(trimmed, &parts); err == nil {
			var sb strings.Builder
			for _, p := range parts {
				if p.Text != "" {
					if sb.Len() > 0 {
						sb.WriteByte('\n')
					}
					sb.WriteString(p.Text)
				}
			}
			if sb.Len() > 0 {
				s := sb.String()
				return s, len(s)
			}
		}
	}
	return string(trimmed), len(trimmed)
}

func measureContentBytes(raw json.RawMessage) int {
	_, n := extractTextAndBytes(raw)
	return n
}

func estimateTokens(byteLen int) int {
	if byteLen <= 0 {
		return 0
	}
	return (byteLen + 3) / 4
}

func sanitizeRawJSON(raw []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return []byte("null"), nil
	}
	var val any
	if err := json.Unmarshal(trimmed, &val); err != nil {
		return nil, err
	}
	cleaned := sanitizeJSONValue(val)
	return json.Marshal(cleaned)
}

func sanitizeRawJSONArray(items []json.RawMessage) ([]byte, error) {
	if len(items) == 0 {
		return []byte("[]"), nil
	}
	cleaned := make([]any, 0, len(items))
	for _, raw := range items {
		var val any
		if err := json.Unmarshal(raw, &val); err != nil {
			return nil, err
		}
		cleaned = append(cleaned, sanitizeJSONValue(val))
	}
	return json.Marshal(cleaned)
}

func sanitizeJSONValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			if _, forbidden := sensitiveJSONKeys[strings.ToLower(k)]; forbidden {
				continue
			}
			out[k] = sanitizeJSONValue(val)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, elem := range x {
			out[i] = sanitizeJSONValue(elem)
		}
		return out
	case string:
		return dummyKeyPattern.ReplaceAllString(x, "[REDACTED_DUMMY_KEY]")
	default:
		return v
	}
}
