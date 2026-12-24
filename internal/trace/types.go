// Package trace normalizes runner stream-json and direct API turns into:
//  1. Scrubbed cleaned_trace JSON (D-10a, RT-09),
//  2. Deterministic 6-kind beginner visual decision timeline steps (F-40),
//  3. Deterministic 9-kind behaviour events & env_failed classification (F-12),
//  4. Paired Arm A vs Arm B first-divergence comparison with ChangeUnit links (F-40).
//
// Dependency boundary: imports ONLY Go standard library and internal/store.
package trace

import (
	"encoding/json"
	"sort"

	"github.com/0xmhha/zoorompt/internal/store"
)

// Canonical 6 visual decision timeline step kinds (F-40, api/schema/contract.json TraceStepKind).
const (
	StepContextLoaded = "context_loaded"
	StepLLMDecision   = "llm_decision"
	StepSkillInvoked  = "skill_invoked"
	StepToolAction    = "tool_action"
	StepObservation   = "observation"
	StepFinalAnswer   = "final_answer"
)

// Canonical 9 normalized behaviour event kinds (F-12, docs/specs/02-design.md §7).
const (
	EventToolCall         = "tool_call"
	EventToolResult       = "tool_result"
	EventCommand          = "command"
	EventFileRead         = "file_read"
	EventFileWrite        = "file_write"
	EventPermissionDenied = "permission_denied"
	EventInstallAttempt   = "install_attempt"
	EventNetworkAttempt   = "network_attempt"
	EventSkillLoad        = "skill_load"
)

var validStepKindSet = map[string]struct{}{
	StepContextLoaded: {},
	StepLLMDecision:   {},
	StepSkillInvoked:  {},
	StepToolAction:    {},
	StepObservation:   {},
	StepFinalAnswer:   {},
}

var validBehaviourKindSet = map[string]struct{}{
	EventToolCall:         {},
	EventToolResult:       {},
	EventCommand:          {},
	EventFileRead:         {},
	EventFileWrite:        {},
	EventPermissionDenied: {},
	EventInstallAttempt:   {},
	EventNetworkAttempt:   {},
	EventSkillLoad:        {},
}

// ValidStepKinds returns the 6 canonical TraceStep kind strings in pipeline order.
func ValidStepKinds() []string {
	return []string{
		StepContextLoaded,
		StepLLMDecision,
		StepSkillInvoked,
		StepToolAction,
		StepObservation,
		StepFinalAnswer,
	}
}

// IsValidStepKind reports whether kind is one of the 6 canonical TraceStep kinds.
func IsValidStepKind(kind string) bool {
	_, ok := validStepKindSet[kind]
	return ok
}

// ValidBehaviourEventKinds returns the 9 canonical BehaviourEvent kind strings.
func ValidBehaviourEventKinds() []string {
	return []string{
		EventToolCall,
		EventToolResult,
		EventCommand,
		EventFileRead,
		EventFileWrite,
		EventPermissionDenied,
		EventInstallAttempt,
		EventNetworkAttempt,
		EventSkillLoad,
	}
}

// IsValidBehaviourEventKind reports whether kind is one of the 9 canonical BehaviourEvent kinds.
func IsValidBehaviourEventKind(kind string) bool {
	_, ok := validBehaviourKindSet[kind]
	return ok
}

// LoadedMetadata captures the runtime environment reported by system/init (F-05, Spike A).
type LoadedMetadata struct {
	ClaudeCodeVersion string   `json:"claudeCodeVersion,omitempty"`
	Model             string   `json:"model,omitempty"`
	CWD               string   `json:"cwd,omitempty"`
	Skills            []string `json:"skills"`
	Plugins           []string `json:"plugins"`
	BuiltinPlugins    []string `json:"builtinPlugins,omitempty"`
	Tools             []string `json:"tools"`
	MCPServers        []string `json:"mcpServers"`
	MemoryPaths       []string `json:"memoryPaths"`
	HasSystemInit     bool     `json:"hasSystemInit"`
}

// AllowListCheck specifies expected isolation boundaries verified against LoadedMetadata (F-05, Spike A).
// Any loaded entry outside the allow-list classifies the run as env_failed.
type AllowListCheck struct {
	ExpectedCWD        string   `json:"expectedCwd,omitempty"`
	AllowedSkills      []string `json:"allowedSkills,omitempty"`
	AllowedPlugins     []string `json:"allowedPlugins,omitempty"`
	AllowedTools       []string `json:"allowedTools,omitempty"`
	AllowedMCPServers  []string `json:"allowedMcpServers,omitempty"`
	AllowedMemoryPaths []string `json:"allowedMemoryPaths,omitempty"`
	// BuiltinSkills and BuiltinPlugins record the CLI version's built-in bundled baseline
	// captured once per experiment per Spike A (02-design.md §5.2).
	BuiltinSkills     []string `json:"builtinSkills,omitempty"`
	BuiltinPlugins    []string `json:"builtinPlugins,omitempty"`
	RequireSystemInit bool     `json:"requireSystemInit,omitempty"`
}

// HashAllowList computes a deterministic bare 64-hex SHA-256 hash of an AllowListCheck for environment.allow_list_hash (F-08).
func HashAllowList(a AllowListCheck) string {
	norm := AllowListCheck{
		ExpectedCWD:        a.ExpectedCWD,
		AllowedSkills:      sortedUniqueCopy(a.AllowedSkills),
		AllowedPlugins:     sortedUniqueCopy(a.AllowedPlugins),
		AllowedTools:       sortedUniqueCopy(a.AllowedTools),
		AllowedMCPServers:  sortedUniqueCopy(a.AllowedMCPServers),
		AllowedMemoryPaths: sortedUniqueCopy(a.AllowedMemoryPaths),
		BuiltinSkills:      sortedUniqueCopy(a.BuiltinSkills),
		BuiltinPlugins:     sortedUniqueCopy(a.BuiltinPlugins),
		RequireSystemInit:  a.RequireSystemInit,
	}
	b, _ := json.Marshal(norm)
	return store.HashBytes(b)
}

// PermissionDenial captures a structured sandbox or tool permission denial from a trace (F-12).
type PermissionDenial struct {
	Tool    string `json:"tool"`
	Command string `json:"command,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// NormalizedTrace is the complete normalized output for a single runner execution.
type NormalizedTrace struct {
	CleanedTraceJSON  []byte                 `json:"-"`
	Steps             []store.TraceStep      `json:"steps"`
	StepDetails       map[int][]byte         `json:"-"` // optional scrubbed JSON detail payload per step_seq for CAS storage
	BehaviourEvents   []store.BehaviourEvent `json:"behaviourEvents"`
	LoadedList        LoadedMetadata         `json:"loadedList"`
	AnsweredModels    []string               `json:"answeredModels"`
	TotalCostUSD      float64                `json:"totalCostUsd"`
	TokensIn          int64                  `json:"tokensIn"`
	TokensOut         int64                  `json:"tokensOut"`
	TokensCached      int64                  `json:"tokensCached"`
	DurationMS        int64                  `json:"durationMs"`
	NumTurns          int                    `json:"numTurns"`
	FinalReply        string                 `json:"finalReply"`
	StreamIsError     bool                   `json:"streamIsError"`
	PermissionDenials []string               `json:"permissionDenials"`
	DenialDetails     []PermissionDenial     `json:"denialDetails,omitempty"`
	EnvFailureReason  string                 `json:"envFailureReason,omitempty"`
}

// EnvFailureOptions carries out-of-band runner/engine signals for post-run env_failed classification (F-12).
type EnvFailureOptions struct {
	RunFailed           bool     // true if grading or runner marked the run as failed
	FingerprintMismatch bool     // true if environment fingerprint drifted mid-experiment (F-08)
	TimedOut            bool     // true if runner hit execution timeout
	ProcessCrashed      bool     // true if child CLI exited abnormally before a model turn
	HTTPStatus          int      // non-zero when direct API or proxy observed an HTTP error status
	ErrorMessage        string   // optional runner/transport error text
	AllowedCommands     []string // case-declared allowed Bash commands (e.g. ["find"] or ["Bash(find:*)"])
	AllowList           *AllowListCheck
}

// DirectToolCall represents a single model-initiated tool invocation in a direct API turn.
type DirectToolCall struct {
	ID    string         `json:"id"`
	Name  string         `json:"name"`
	Input map[string]any `json:"input,omitempty"`
}

// DirectToolResult represents a tool execution result fed back to a direct API turn.
type DirectToolResult struct {
	ToolUseID string `json:"toolUseId"`
	Content   string `json:"content"`
	IsError   bool   `json:"isError,omitempty"`
}

// DirectTurnInput captures one turn of a direct API runner (ClaudeAPIRunner, OllamaRunner, OpenAIRunner)
// so NormalizeDirectAPITurns can emit identical 6-kind TraceSteps, 9-kind BehaviourEvents, and cleaned_trace.
type DirectTurnInput struct {
	TurnSeq       int                `json:"turnSeq"`
	Model         string             `json:"model"`
	AssistantText string             `json:"assistantText,omitempty"`
	ToolCalls     []DirectToolCall   `json:"toolCalls,omitempty"`
	ToolResults   []DirectToolResult `json:"toolResults,omitempty"`
	TokensIn      int64              `json:"tokensIn,omitempty"`
	TokensOut     int64              `json:"tokensOut,omitempty"`
	TokensCached  int64              `json:"tokensCached,omitempty"`
	CostUSD       float64            `json:"costUsd,omitempty"`
	DurationMS    int64              `json:"durationMs,omitempty"`
	HTTPStatus    int                `json:"httpStatus,omitempty"`
	ErrorMessage  string             `json:"errorMessage,omitempty"`
	RedactPaths   []string           `json:"redactPaths,omitempty"`
}

// ChangeUnitText optionally pairs a ChangeUnit's before/after text for semantic divergence cross-linking.
type ChangeUnitText struct {
	AText string
	BText string
}

// AlignedStepPair aligns one chronological step position between Arm A and Arm B (F-40).
type AlignedStepPair struct {
	Index        int              `json:"index"`
	TurnSeq      int              `json:"turnSeq"`
	ArmA         *store.TraceStep `json:"armA,omitempty"`
	ArmB         *store.TraceStep `json:"armB,omitempty"`
	Matches      bool             `json:"matches"`
	IsDivergence bool             `json:"isDivergence"`
	Reason       string           `json:"reason,omitempty"`
}

// DivergenceReport summarizes where paired Arm A and Arm B runs first split behaviourally (F-40).
type DivergenceReport struct {
	ArmARunID            string            `json:"armARunId"`
	ArmBRunID            string            `json:"armBRunId"`
	HasDivergence        bool              `json:"hasDivergence"`
	FirstDivergenceTurn  int               `json:"firstDivergenceTurn"`
	FirstDivergenceStep  int               `json:"firstDivergenceStep"`
	ArmAAction           string            `json:"armAAction"`
	ArmBAction           string            `json:"armBAction"`
	LinkedChangeUnitSeqs []int             `json:"linkedChangeUnitSeqs"`
	AlignedSteps         []AlignedStepPair `json:"alignedSteps"`
}

func sortedUniqueCopy(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func hashJSONValue(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return store.HashBytes(nil)
	}
	return store.HashBytes(b)
}
