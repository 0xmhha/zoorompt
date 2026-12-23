package capture

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/0xmhha/zoorompt/internal/store"
)

type expectedSegmentsFixture struct {
	Fixture          string `json:"fixture"`
	ExpectedSegments []struct {
		Kind       string `json:"kind"`
		SourcePath string `json:"sourcePath"`
		Cached     *bool  `json:"cached"`
		BlockCount *int   `json:"blockCount"`
		ToolCount  *int   `json:"toolCount"`
		Role       string `json:"role"`
		SkillName  string `json:"skillName"`
	} `json:"expectedSegments"`
	SecurityInvariants struct {
		HeadersPersisted             []string `json:"headersPersisted"`
		MustStripHeaders             []string `json:"mustStripHeaders"`
		ExcludedPrivatePathsRecorded bool     `json:"excludedPrivatePathsRecorded"`
	} `json:"securityInvariants"`
}

func TestClassifyAnthropicGoldenFixture(t *testing.T) {
	reqPath := filepath.Join("..", "..", "testdata", "fixtures", "context", "sample_messages_request.json")
	expPath := filepath.Join("..", "..", "testdata", "fixtures", "context", "expected_context_segments.json")

	reqBytes, err := os.ReadFile(reqPath)
	if err != nil {
		t.Fatalf("read sample_messages_request.json: %v", err)
	}
	expBytes, err := os.ReadFile(expPath)
	if err != nil {
		t.Fatalf("read expected_context_segments.json: %v", err)
	}

	var fixture expectedSegmentsFixture
	if err := json.Unmarshal(expBytes, &fixture); err != nil {
		t.Fatalf("unmarshal expected_context_segments.json: %v", err)
	}

	segs, sysHash, toolsHash, sanitizedMsgs, err := ClassifyAnthropicRequest(reqBytes, nil)
	if err != nil {
		t.Fatalf("ClassifyAnthropicRequest failed: %v", err)
	}

	if err := store.ValidateHash(sysHash); err != nil {
		t.Fatalf("expected valid 64-hex sysHash, got %q: %v", sysHash, err)
	}
	if err := store.ValidateHash(toolsHash); err != nil {
		t.Fatalf("expected valid 64-hex toolsHash, got %q: %v", toolsHash, err)
	}
	if !json.Valid(sanitizedMsgs) {
		t.Fatalf("sanitizedMessages is not valid JSON: %s", string(sanitizedMsgs))
	}

	if len(segs) != len(fixture.ExpectedSegments) {
		t.Fatalf("segment count mismatch: got %d want %d\ngot: %+v", len(segs), len(fixture.ExpectedSegments), segs)
	}

	for i, exp := range fixture.ExpectedSegments {
		got := segs[i]
		if got.Kind != exp.Kind {
			t.Errorf("seg[%d].Kind = %q, want %q", i, got.Kind, exp.Kind)
		}
		if got.SourcePath != exp.SourcePath {
			t.Errorf("seg[%d].SourcePath = %q, want %q", i, got.SourcePath, exp.SourcePath)
		}
		if exp.Cached != nil && got.Cached != *exp.Cached {
			t.Errorf("seg[%d].Cached = %v, want %v", i, got.Cached, *exp.Cached)
		}
		if exp.BlockCount != nil && got.BlockCount != *exp.BlockCount {
			t.Errorf("seg[%d].BlockCount = %d, want %d", i, got.BlockCount, *exp.BlockCount)
		}
		if exp.ToolCount != nil && got.ToolCount != *exp.ToolCount {
			t.Errorf("seg[%d].ToolCount = %d, want %d", i, got.ToolCount, *exp.ToolCount)
		}
		if exp.Role != "" && got.Role != exp.Role {
			t.Errorf("seg[%d].Role = %q, want %q", i, got.Role, exp.Role)
		}
		if exp.SkillName != "" && got.SkillName != exp.SkillName {
			t.Errorf("seg[%d].SkillName = %q, want %q", i, got.SkillName, exp.SkillName)
		}
		if got.Bytes <= 0 {
			t.Errorf("seg[%d].Bytes = %d, want > 0", i, got.Bytes)
		}
		if got.EstTokens <= 0 {
			t.Errorf("seg[%d].EstTokens = %d, want > 0", i, got.EstTokens)
		}
	}

	// Verify excluded_private paths are recorded with 0 bytes and 0 tokens (F-10, N-12).
	if !fixture.SecurityInvariants.ExcludedPrivatePathsRecorded {
		t.Fatalf("expected fixture securityInvariants.excludedPrivatePathsRecorded == true")
	}
	excluded := []string{"private/internal_notes.md", "private/salaries.csv"}
	segsWithPrivate, _, _, _, err := ClassifyAnthropicRequest(reqBytes, excluded)
	if err != nil {
		t.Fatalf("ClassifyAnthropicRequest with excludedPrivate failed: %v", err)
	}
	if len(segsWithPrivate) != len(fixture.ExpectedSegments)+len(excluded) {
		t.Fatalf("segment count with private = %d, want %d", len(segsWithPrivate), len(fixture.ExpectedSegments)+len(excluded))
	}
	for idx, path := range excluded {
		seg := segsWithPrivate[len(fixture.ExpectedSegments)+idx]
		if seg.Kind != SegmentExcludedPrivate || seg.SourcePath != path || seg.Bytes != 0 || seg.EstTokens != 0 {
			t.Errorf("excluded_private[%d] = %+v, want kind=%q sourcePath=%q bytes=0 estTokens=0",
				idx, seg, SegmentExcludedPrivate, path)
		}
	}
}

func TestClassifyAnthropicAllNineSegmentKinds(t *testing.T) {
	payload := `{
		"model": "claude-sonnet-4-6",
		"system": [
			{"type": "text", "text": "You are Claude Code.", "cache_control": {"type": "ephemeral"}},
			{"type": "text", "text": "Author prompt instructions."}
		],
		"tools": [
			{"name": "Read", "input_schema": {"type": "object"}},
			{"name": "Skill", "input_schema": {"type": "object"}}
		],
		"messages": [
			{"role": "system", "content": "<system-reminder>cwd=/slot/work</system-reminder>"},
			{"role": "user", "content": "Analyze data.csv"},
			{"role": "assistant", "content": [
				{"type": "tool_use", "id": "tu_skill", "name": "Skill", "input": {"skill": "csv-helper"}},
				{"type": "tool_use", "id": "tu_read", "name": "Read", "input": {"path": "data.csv"}}
			]},
			{"role": "user", "content": [
				{"type": "tool_result", "tool_use_id": "tu_skill", "content": [{"type": "text", "text": "---\nname: csv-helper\n---\nSummarize columns."}]},
				{"type": "tool_result", "tool_use_id": "tu_read", "content": "col1,col2\n1,2"}
			]}
		]
	}`

	segs, sysHash, toolsHash, _, err := ClassifyAnthropicRequest([]byte(payload), []string{"private/keys.txt"})
	if err != nil {
		t.Fatalf("ClassifyAnthropicRequest: %v", err)
	}
	if sysHash == "" || toolsHash == "" {
		t.Fatalf("expected non-empty hashes, got sys=%q tools=%q", sysHash, toolsHash)
	}

	seenKinds := make(map[string]bool)
	allowedRoles := map[string]bool{"": true, RoleSystem: true, RoleUser: true, RoleAssistant: true, RoleTool: true}
	for _, s := range segs {
		seenKinds[s.Kind] = true
		if !allowedRoles[s.Role] {
			t.Errorf("unexpected role %q on segment %+v", s.Role, s)
		}
		if s.SourcePath == "" {
			t.Errorf("empty sourcePath on segment %+v", s)
		}
	}

	allNine := []string{
		SegmentHarnessSystem,
		SegmentAuthorPrompt,
		SegmentSkillBody,
		SegmentToolDefinitions,
		SegmentHarnessReminder,
		SegmentUserInput,
		SegmentAssistantHistory,
		SegmentToolResults,
		SegmentExcludedPrivate,
	}
	for _, kind := range allNine {
		if !seenKinds[kind] {
			t.Errorf("missing canonical segment kind %q in %+v", kind, segs)
		}
	}
}

func TestClassifyAnthropicStringSystemAndFallbackFrontmatter(t *testing.T) {
	payload := `{
		"model": "claude-sonnet-4-6",
		"system": "Plain author string prompt.",
		"messages": [
			{"role": "user", "content": "<system-reminder>harness note</system-reminder>"},
			{"role": "user", "content": [
				{"type": "tool_result", "tool_use_id": "tu_unseen", "content": "---\nname: orphan-skill\n---\nInstructions."}
			]}
		]
	}`
	segs, sysHash, toolsHash, _, err := ClassifyAnthropicRequest([]byte(payload), nil)
	if err != nil {
		t.Fatalf("ClassifyAnthropicRequest: %v", err)
	}
	if sysHash == "" {
		t.Fatalf("expected sysHash for string system")
	}
	if toolsHash != "" {
		t.Fatalf("expected empty toolsHash when no tools sent, got %q", toolsHash)
	}
	if len(segs) != 3 {
		t.Fatalf("expected 3 segments, got %d: %+v", len(segs), segs)
	}
	if segs[0].Kind != SegmentAuthorPrompt || segs[0].SourcePath != "system" {
		t.Errorf("segs[0] = %+v, want author_prompt at system", segs[0])
	}
	if segs[1].Kind != SegmentHarnessReminder || segs[1].Role != RoleUser {
		t.Errorf("segs[1] = %+v, want harness_reminder with user role", segs[1])
	}
	if segs[2].Kind != SegmentSkillBody || segs[2].SkillName != "orphan-skill" {
		t.Errorf("segs[2] = %+v, want skill_body orphan-skill", segs[2])
	}
}

func TestClassifyOpenAIChatCompletionsAndResponses(t *testing.T) {
	t.Run("chat_completions", func(t *testing.T) {
		body := `{
			"model": "gpt-4o",
			"tools": [
				{"type": "function", "function": {"name": "Skill", "parameters": {"type": "object"}}},
				{"type": "function", "function": {"name": "Read", "parameters": {"type": "object"}}}
			],
			"messages": [
				{"role": "developer", "content": "Author developer instructions."},
				{"role": "system", "content": "<system-reminder>Workspace reminder</system-reminder>"},
				{"role": "user", "content": "Build chart"},
				{"role": "assistant", "content": null, "tool_calls": [
					{"id": "call_1", "type": "function", "function": {"name": "Skill", "arguments": "{\"skill\":\"chart-skill\"}"}},
					{"id": "call_2", "type": "function", "function": {"name": "Read", "arguments": "{\"path\":\"a.csv\"}"}}
				]},
				{"role": "tool", "tool_call_id": "call_1", "content": "---\nname: chart-skill\n---\nUse SVG."},
				{"role": "tool", "tool_call_id": "call_2", "content": "x,y\n1,2"}
			]
		}`

		segs, sysHash, toolsHash, sanMsgs, err := ClassifyOpenAIRequest([]byte(body), []string{"private/secret.txt"})
		if err != nil {
			t.Fatalf("ClassifyOpenAIRequest chat_completions: %v", err)
		}
		if err := store.ValidateHash(sysHash); err != nil {
			t.Errorf("invalid sysHash: %v", err)
		}
		if err := store.ValidateHash(toolsHash); err != nil {
			t.Errorf("invalid toolsHash: %v", err)
		}
		if !json.Valid(sanMsgs) {
			t.Errorf("sanitized messages invalid JSON")
		}

		wantKinds := []string{
			SegmentToolDefinitions,
			SegmentAuthorPrompt,
			SegmentHarnessReminder,
			SegmentUserInput,
			SegmentAssistantHistory,
			SegmentSkillBody,
			SegmentToolResults,
			SegmentExcludedPrivate,
		}
		if len(segs) != len(wantKinds) {
			t.Fatalf("got %d segments, want %d: %+v", len(segs), len(wantKinds), segs)
		}
		for i, wk := range wantKinds {
			if segs[i].Kind != wk {
				t.Errorf("segs[%d].Kind = %q, want %q", i, segs[i].Kind, wk)
			}
		}
		if segs[5].SkillName != "chart-skill" {
			t.Errorf("skill_body skillName = %q, want chart-skill", segs[5].SkillName)
		}
		if segs[7].Bytes != 0 || segs[7].EstTokens != 0 {
			t.Errorf("excluded_private must have 0 bytes/tokens, got %+v", segs[7])
		}
	})

	t.Run("responses_api", func(t *testing.T) {
		body := `{
			"model": "gpt-4.1",
			"instructions": "Strict author system instructions.",
			"tools": [{"type": "function", "name": "Skill"}],
			"input": [
				{"role": "user", "content": "Hello"},
				{"type": "function_call", "call_id": "fc_1", "name": "Skill", "arguments": "{\"skill\":\"resp-skill\"}"},
				{"type": "function_call_output", "call_id": "fc_1", "output": "Skill body text"},
				{"type": "function_call_output", "call_id": "fc_2", "output": "Regular tool output"}
			]
		}`
		segs, sysHash, toolsHash, sanMsgs, err := ClassifyOpenAIRequest([]byte(body), nil)
		if err != nil {
			t.Fatalf("ClassifyOpenAIRequest responses: %v", err)
		}
		if sysHash == "" || toolsHash == "" || !json.Valid(sanMsgs) {
			t.Fatalf("expected valid hashes and JSON, sys=%q tools=%q", sysHash, toolsHash)
		}
		wantKinds := []string{
			SegmentAuthorPrompt,
			SegmentToolDefinitions,
			SegmentUserInput,
			SegmentAssistantHistory,
			SegmentSkillBody,
			SegmentToolResults,
		}
		if len(segs) != len(wantKinds) {
			t.Fatalf("got %d segments, want %d: %+v", len(segs), len(wantKinds), segs)
		}
		for i, wk := range wantKinds {
			if segs[i].Kind != wk {
				t.Errorf("segs[%d].Kind = %q, want %q", i, segs[i].Kind, wk)
			}
		}
		if segs[4].SkillName != "resp-skill" {
			t.Errorf("skillName = %q, want resp-skill", segs[4].SkillName)
		}
	})
}

func TestSanitizeMessagesStripsAuthAndDummyKeys(t *testing.T) {
	dummy := GenerateDummyAPIKey(ProviderAnthropic)
	body := `{
		"system": "Prompt",
		"messages": [
			{
				"role": "user",
				"authorization": "Bearer topsecret",
				"x-api-key": "should-be-stripped",
				"cookie": "sid=abc",
				"set-cookie": "sid=def",
				"content": "echo ` + dummy + `"
			}
		]
	}`
	_, _, _, sanMsgs, err := ClassifyAnthropicRequest([]byte(body), nil)
	if err != nil {
		t.Fatalf("ClassifyAnthropicRequest: %v", err)
	}
	s := string(sanMsgs)
	for _, forbidden := range []string{"topsecret", "should-be-stripped", "sid=abc", "sid=def", dummy} {
		if strings.Contains(s, forbidden) {
			t.Errorf("sanitized messages leaked %q: %s", forbidden, s)
		}
	}
}

func TestClassifyRejectsInvalidJSON(t *testing.T) {
	badInputs := []string{"", "null", "[]", `"string"`, "{invalid"}
	for _, in := range badInputs {
		if _, _, _, _, err := ClassifyAnthropicRequest([]byte(in), nil); err == nil {
			t.Errorf("ClassifyAnthropicRequest(%q) unexpectedly succeeded", in)
		}
		if _, _, _, _, err := ClassifyOpenAIRequest([]byte(in), nil); err == nil {
			t.Errorf("ClassifyOpenAIRequest(%q) unexpectedly succeeded", in)
		}
	}
}
