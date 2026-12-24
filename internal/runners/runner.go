// Package runners implements the trusted core Runner interface (F-32), the 6 compiled-in
// runners (ClaudeCodeRunner, ClaudeAPIRunner, OllamaRunner, OpenAIRunner, CodexRunner,
// AntigravityRunner), FakeRunner, environment fingerprinting (F-08, D-09, F-39),
// cost price-table estimation (N-05), and isolated slot preparation/collection (F-10, N-12).
//
// Strict import boundary (F-18, F-32): this package imports ONLY the Go standard library and
// internal/{osx,secrets,store,egress,capture,trace}. It NEVER imports internal/review,
// internal/plugins, internal/engine, or internal/api.
package runners

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/0xmhha/zoorompt/internal/trace"
)

// Canonical runner identifiers.
const (
	RunnerClaudeCode  = "claudecode"
	RunnerClaudeAPI   = "claudeapi"
	RunnerOllama      = "ollama"
	RunnerOpenAI      = "openai"
	RunnerCodex       = "codex"
	RunnerAntigravity = "antigravity"
	RunnerFake        = "fake"
)

// Canonical execution modes matching migrations/sqlite/001_initial.sql CHECK constraints.
const (
	ModeHarness    = "harness"
	ModeControlled = "controlled"
)

// Canonical auth modes matching migrations/sqlite/001_initial.sql CHECK constraints (D-09).
const (
	AuthModeOAuth        = "oauth"
	AuthModeAPIKey       = "api_key"
	AuthModeAPIKeyHelper = "api_key_helper"
	AuthModeLocal        = "local"
)

// Canonical skill install mechanisms (02-design.md §5.1).
const (
	SkillInstallPluginDir     = "plugin-dir"
	SkillInstallWorkdirSkills = "workdir-skills"
	SkillInstallHomeInstall   = "home-install"
	SkillInstallSystemPrompt  = "system-prompt"
)

// Canonical terminal run statuses matching store.Run.Status.
const (
	StatusPassed    = "passed"
	StatusFailed    = "failed"
	StatusEnvFailed = "env_failed"
	StatusCancelled = "cancelled"
)

// Canonical cost sources matching store.Run.CostSource.
const (
	CostSourceReported   = "reported"
	CostSourcePriceTable = "price_table"
	CostSourceZeroLocal  = "zero_local"
)

// Canonical context capture statuses matching store.Run.ContextCaptureStatus (F-47).
const (
	ContextCaptureFull    = "full"
	ContextCapturePartial = "partial"
	ContextCaptureUnknown = "unknown"
)

const (
	maxCollectedFileBytes = 32 << 20 // 32 MiB cap per collected workdir file
	maxStdoutCaptureBytes = 64 << 20 // 64 MiB cap for child CLI stdout stream
	maxStderrCaptureBytes = 8 << 20  // 8 MiB cap for child CLI stderr
	defaultRunTimeout     = 5 * time.Minute
	defaultVersionTimeout = 5 * time.Second
	defaultMaxTokens      = 4096
)

var (
	// ErrAPIKeyRequiredForControlled enforces D-09: controlled mode (--bare / direct API)
	// fails without an API key and NEVER silently falls back to non-bare execution.
	ErrAPIKeyRequiredForControlled = errors.New("API_KEY_REQUIRED_FOR_CONTROLLED: controlled mode requires an API key (D-09)")
	// ErrProviderKeyMissing indicates a requested API-key auth mode has no configured key in Keychain.
	ErrProviderKeyMissing = errors.New("provider API key not configured in keychain")
	// ErrUnsupportedMode indicates a runner does not support the requested harness/controlled mode.
	ErrUnsupportedMode = errors.New("runner does not support requested mode")
	// ErrInvalidSpec indicates a malformed RunSpec or DirectRequest.
	ErrInvalidSpec = errors.New("invalid run spec")
	// ErrRunnerNotFound indicates an unknown runner name in Registry.
	ErrRunnerNotFound = errors.New("runner not found")
	// ErrModelMismatch indicates the answering model differed from the requested model (F-07).
	ErrModelMismatch = errors.New("model_mismatch")
	// ErrRedirectRefused indicates an upstream HTTP response emitted a 3xx redirect.
	ErrRedirectRefused = errors.New("HTTP redirect refused")
)

// Runner is the trusted core execution interface implemented by all 6 compiled-in runners
// plus FakeRunner (02-design.md §5.1, F-32).
type Runner interface {
	Name() string
	Version(ctx context.Context) (string, error)
	Capabilities() Capabilities
	Prepare(ctx context.Context, spec RunSpec) (Prepared, error)
	Run(ctx context.Context, p Prepared, sink EventSink) (RunResult, error)
}

// Capabilities advertises exact runner isolation, capture, and reporting semantics (02-design.md §5.1).
type Capabilities struct {
	ReplaceSystemPrompt bool   `json:"replaceSystemPrompt"`
	CaptureSystemPrompt bool   `json:"captureSystemPrompt"`
	CaptureFullContext  bool   `json:"captureFullContext"`
	NoPersistence       bool   `json:"noPersistence"`
	ReportsModel        bool   `json:"reportsModel"`
	ReportsCost         bool   `json:"reportsCost"`
	ReportsLoaded       bool   `json:"reportsLoaded"`
	LocalLoopbackOnly   bool   `json:"localLoopbackOnly"`
	SkillInstall        string `json:"skillInstall"`
}

// EventSink is strictly write-only from a runner to the orchestrating engine (F-32).
// Nothing external can write to a running child process through this interface.
type EventSink interface {
	OnContextTurn(turn store.RunContextTurn)
	OnTraceStep(step store.TraceStep)
	OnProcessStart(pid int)
}

// NopEventSink is a no-op EventSink safe for tests and callers without live streaming.
type NopEventSink struct{}

func (NopEventSink) OnContextTurn(store.RunContextTurn) {}
func (NopEventSink) OnTraceStep(store.TraceStep)        {}
func (NopEventSink) OnProcessStart(int)                 {}

// FuncEventSink wraps optional callbacks into an EventSink.
type FuncEventSink struct {
	ContextTurnFunc  func(store.RunContextTurn)
	TraceStepFunc    func(store.TraceStep)
	ProcessStartFunc func(int)
}

func (f FuncEventSink) OnContextTurn(t store.RunContextTurn) {
	if f.ContextTurnFunc != nil {
		f.ContextTurnFunc(t)
	}
}

func (f FuncEventSink) OnTraceStep(s store.TraceStep) {
	if f.TraceStepFunc != nil {
		f.TraceStepFunc(s)
	}
}

func (f FuncEventSink) OnProcessStart(pid int) {
	if f.ProcessStartFunc != nil {
		f.ProcessStartFunc(pid)
	}
}

// DirectModelClient is implemented by direct zero-tool inference providers
// (ClaudeAPIRunner, OllamaRunner, OpenAIRunner, FakeRunner) for judge, review,
// analyse, and plugin host/requestLlmCall adapters (N-11, F-18, F-48).
type DirectModelClient interface {
	Complete(ctx context.Context, req DirectRequest) (DirectResponse, error)
}

// DirectMessage represents one conversation turn for DirectModelClient.Complete.
type DirectMessage struct {
	Role    string `json:"role"` // "user" | "assistant"
	Content string `json:"content"`
}

// DirectRequest configures a zero-tool direct inference request routed strictly through internal/egress.
type DirectRequest struct {
	Model        string          `json:"model"`
	Effort       string          `json:"effort,omitempty"`
	SystemPrompt string          `json:"systemPrompt,omitempty"`
	UserPrompt   string          `json:"userPrompt,omitempty"`
	Messages     []DirectMessage `json:"messages,omitempty"`
	MaxTokens    int             `json:"maxTokens,omitempty"`
	Temperature  *float64        `json:"temperature,omitempty"`
	JSONMode     bool            `json:"jsonMode,omitempty"`

	// Host-derived egress policy metadata (N-01, D-10a, D-10d, D-12).
	Purpose                egress.Purpose  `json:"purpose,omitempty"`
	DataClass              store.DataClass `json:"dataClass,omitempty"`
	Actor                  string          `json:"actor,omitempty"`
	Target                 string          `json:"target,omitempty"`
	SameProvider           bool            `json:"sameProvider,omitempty"`
	SameAuthMode           bool            `json:"sameAuthMode,omitempty"`
	TriggeredByEvent       bool            `json:"triggeredByEvent,omitempty"`
	AuthorConfirmedConsent bool            `json:"authorConfirmedConsent,omitempty"`
	MaxCostUSD             float64         `json:"maxCostUsd,omitempty"`
	// PreAuthorized indicates a trusted host domain service (grade/review/analyse/plugins)
	// already ran egress.Gate.Prepare with full policy context, avoiding double-redaction
	// and duplicate/misattributed audit rows (QA1-B02, SEC-02). Direct callers leave this false.
	PreAuthorized bool `json:"-"`
}

// DirectResponse holds the normalized text, answering model, token usage, and cost of a zero-tool completion.
type DirectResponse struct {
	Text          string  `json:"text"`
	AnsweredModel string  `json:"answeredModel"`
	TokensIn      int64   `json:"tokensIn"`
	TokensCached  int64   `json:"tokensCached"`
	TokensOut     int64   `json:"tokensOut"`
	CostUSD       float64 `json:"costUsd"`
	CostSource    string  `json:"costSource"`
	DurationMS    int64   `json:"durationMs"`
	StopReason    string  `json:"stopReason,omitempty"`
}

// ToolDef declares a tool schema for direct API runs (never passed to DirectModelClient.Complete).
type ToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	InputSchema map[string]any `json:"input_schema,omitempty"`
}

// MockToolResponse configures deterministic mocked tool execution for ClaudeAPIRunner scenarios (F-39).
type MockToolResponse struct {
	ToolName string `json:"toolName"`
	Match    string `json:"match,omitempty"` // optional substring matched against serialized input
	Content  string `json:"content"`
	IsError  bool   `json:"isError,omitempty"`
}

// ScenarioTurn represents one user turn in a multi-turn scenario (F-39, Spike E).
type ScenarioTurn struct {
	UserMessage string `json:"userMessage"`
}

// RunSpec specifies every input needed to prepare and execute a single isolated run.
type RunSpec struct {
	RunID            string
	Slot             int
	SlotDir          string
	DataClass        store.DataClass
	Actor            string
	Target           string
	Mode                   string // "harness" | "controlled"
	AuthMode               string // "oauth" | "api_key" | "api_key_helper" | "local"
	APIKeyHelper           string // optional helper executable/command when AuthMode == "api_key_helper" (D-09)
	Model                  string
	Effort                 string
	MaxTokens              int
	MaxBudgetUSD           float64
	Timeout                time.Duration
	DisableSlashCmds       bool // optional --disable-slash-commands in controlled mode (Spike A)
	ExcludeBuiltinBaseline bool // when true, omits Spike A Claude Code built-in baseline skills/plugins from AllowList

	PromptVersionID string
	PromptKind      string            // "file" | "skill" | "plugin"
	PromptDir       string            // pre-materialized prompt/plugin directory
	PromptFiles     map[string][]byte // in-memory prompt/skill files (materialized into slot if PromptDir empty)
	SystemPrompt    string            // system prompt for controlled mode / direct APIs

	Message          string
	ScenarioTurns    []ScenarioTurn
	MockTools        []MockToolResponse
	InputFiles       map[string][]byte
	AllowedTools     []string
	AllowedCommands  []string
	ToolDefs         []ToolDef
	MCPConfigJSON    []byte
	DeclaredMCPs     []string
	AllowList        *trace.AllowListCheck
	TriggeredByEvent bool
}

// Prepared holds validated, materialized slot paths and computed environment metadata for one run.
type Prepared struct {
	RunID                  string
	RunnerName             string
	Slot                   int
	SlotDir                string
	HomeDir                string
	WorkDir                string
	TmpDir                 string
	PluginDir              string
	SystemPromptFile       string
	AppendSystemPromptFile string // optional --append-system-prompt-file for harness-mode plain prompts
	MCPConfigFile          string
	SettingsFile           string // optional isolated settings.json (e.g., apiKeyHelper under slot-k/home/.claude/settings.json)
	SkillName              string
	Spec                   RunSpec
	ExcludedPrivate        []string
	IgnoreWorkPaths        map[string]struct{} // e.g. skill install dir under workdir for Codex
	Mocked                 bool
	AllowList              *trace.AllowListCheck
	Environment            store.Environment
	PreparedAt             time.Time
}

// RunResult captures all normalized outputs, context ledger turns, artifacts, and metrics for one run.
type RunResult struct {
	RunID                string
	Status               string // "passed" | "failed" | "env_failed" | "cancelled"
	ExitCode             int
	EnvFailureReason     string
	ModelMismatch        bool
	ModelUnverified      bool
	RequestedModel       string
	AnsweredModels       []string
	FinalReply           string
	WrittenFiles         map[string][]byte
	ExcludedPrivate      []string
	RawTrace             []byte
	RawTraceBlob         string
	CleanedTrace         []byte
	CleanedTraceBlob     string
	Stderr               []byte
	StderrBlob           string
	ReplyBlob            string
	LoadedList           trace.LoadedMetadata
	LoadedListBlob       string
	Steps                []store.TraceStep
	BehaviourEvents      []store.BehaviourEvent
	ContextTurns         []store.RunContextTurn
	ContextCaptureStatus string // "full" | "partial" | "unknown"
	SystemPromptHash     string
	ToolsHash            string
	Artifacts            []store.RunArtifact
	CostUSD              float64
	CostSource           string // "reported" | "price_table" | "zero_local"
	TokensIn             int64
	TokensCached         int64
	TokensOut            int64
	DurationMS           int64
	NumTurns             int
	Environment          store.Environment
	Err                  error
}

// --- Runner Registry (GET /api/runners) ---

// RunnerInfo summarizes a registered runner's detected version, availability, resolved binary path, and capabilities.
type RunnerInfo struct {
	Name         string       `json:"name"`
	Version      string       `json:"version"`
	Available    bool         `json:"available"`
	VersionError string       `json:"versionError,omitempty"`
	ResolvedPath string       `json:"resolvedPath,omitempty"`
	Capabilities Capabilities `json:"capabilities"`
}

// ModelOption describes an available model preset or dynamically probed model for a runner.
type ModelOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Tier        string `json:"tier"`
	Recommended bool   `json:"recommended"`
}

type binaryPathProvider interface {
	ResolvedPath() string
}

type binaryPathSetter interface {
	SetBinaryPath(path string)
}

// Registry holds all compiled-in core runners for lookup by engine and discovery by GET /api/runners.
type Registry struct {
	mu      sync.RWMutex
	runners map[string]Runner
	order   []string
}

// NewRegistry creates an empty runner Registry.
func NewRegistry() *Registry {
	return &Registry{
		runners: make(map[string]Runner),
	}
}

// Register adds or replaces a Runner in the Registry keyed by r.Name().
func (reg *Registry) Register(r Runner) {
	if r == nil {
		return
	}
	name := strings.TrimSpace(r.Name())
	if name == "" {
		return
	}
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if _, exists := reg.runners[name]; !exists {
		reg.order = append(reg.order, name)
	}
	reg.runners[name] = r
}

// Get returns the named Runner if registered.
func (reg *Registry) Get(name string) (Runner, bool) {
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	r, ok := reg.runners[strings.TrimSpace(name)]
	return r, ok
}

// Names returns all registered runner names in registration order.
func (reg *Registry) Names() []string {
	reg.mu.RLock()
	defer reg.mu.RUnlock()
	out := make([]string, len(reg.order))
	copy(out, reg.order)
	return out
}

// SetBinaryOverride updates the configured binary path for a CLI runner live at runtime
// without requiring a server restart. Thread-safe across concurrent probes and runs.
func (reg *Registry) SetBinaryOverride(runnerName, binaryPath string) error {
	name := strings.TrimSpace(runnerName)
	reg.mu.Lock()
	defer reg.mu.Unlock()
	r, ok := reg.runners[name]
	if !ok {
		return fmt.Errorf("%w: %s", ErrRunnerNotFound, name)
	}
	if setter, ok := r.(binaryPathSetter); ok {
		setter.SetBinaryPath(binaryPath)
	}
	// CodexRunner holds cfg.BinaryPath immutably inside codex.go; swap a fresh copy in Registry
	// so Version() and Run() immediately use the updated path with zero data race.
	if cr, ok := r.(*CodexRunner); ok {
		cfgCopy := cr.cfg
		cfgCopy.BinaryPath = ResolveBinaryPath("codex", binaryPath)
		newCR := NewCodexRunner(cfgCopy)
		newCR.SetBinaryPath(binaryPath)
		reg.runners[name] = newCR
	}
	return nil
}

// ListInfo probes every registered runner's Version, ResolvedPath, and Capabilities for GET /api/runners.
func (reg *Registry) ListInfo(ctx context.Context) []RunnerInfo {
	reg.mu.RLock()
	list := make([]Runner, 0, len(reg.order))
	for _, name := range reg.order {
		if r, ok := reg.runners[name]; ok {
			list = append(list, r)
		}
	}
	reg.mu.RUnlock()

	infos := make([]RunnerInfo, 0, len(list))
	for _, r := range list {
		probeCtx, cancel := context.WithTimeout(ctx, defaultVersionTimeout)
		ver, err := r.Version(probeCtx)
		cancel()

		info := RunnerInfo{
			Name:         r.Name(),
			Version:      strings.TrimSpace(ver),
			Available:    err == nil && strings.TrimSpace(ver) != "",
			Capabilities: r.Capabilities(),
		}
		if bp, ok := r.(binaryPathProvider); ok {
			info.ResolvedPath = bp.ResolvedPath()
		}
		if err != nil {
			info.VersionError = err.Error()
		}
		infos = append(infos, info)
	}
	return infos
}

// ListModels returns available model options for the named runner, combining curated presets
// with live discovery for Antigravity (`agy models`, cached 60s) and Ollama (`GET /api/tags`).
func (reg *Registry) ListModels(ctx context.Context, runnerName string) []ModelOption {
	name := strings.ToLower(strings.TrimSpace(runnerName))
	switch name {
	case RunnerClaudeCode:
		return []ModelOption{
			{ID: "opus", Label: "Claude Opus (Latest)", Tier: "flagship", Recommended: true},
			{ID: "sonnet", Label: "Claude Sonnet (Latest)", Tier: "balanced", Recommended: true},
			{ID: "claude-opus-4-6", Label: "Claude Opus 4.6", Tier: "flagship", Recommended: false},
			{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6", Tier: "balanced", Recommended: false},
			{ID: "haiku", Label: "Claude Haiku (Latest)", Tier: "fast", Recommended: false},
		}
	case RunnerClaudeAPI:
		return []ModelOption{
			{ID: "claude-opus-4-6", Label: "Claude Opus 4.6", Tier: "flagship", Recommended: true},
			{ID: "claude-sonnet-4-6", Label: "Claude Sonnet 4.6", Tier: "balanced", Recommended: true},
			{ID: "claude-haiku-4-5", Label: "Claude Haiku 4.5", Tier: "fast", Recommended: false},
		}
	case RunnerAntigravity:
		if r, ok := reg.Get(RunnerAntigravity); ok {
			if ar, ok := r.(*AntigravityRunner); ok {
				return ar.ListModels(ctx)
			}
		}
		return defaultAntigravityModels()
	case RunnerOllama:
		if r, ok := reg.Get(RunnerOllama); ok {
			if or, ok := r.(*OllamaRunner); ok {
				probeCtx, cancel := context.WithTimeout(ctx, defaultVersionTimeout)
				models, err := or.ListLocalModels(probeCtx)
				cancel()
				if err == nil && len(models) > 0 {
					opts := make([]ModelOption, 0, len(models))
					for i, m := range models {
						opts = append(opts, ModelOption{
							ID:          m,
							Label:       m,
							Tier:        "local",
							Recommended: i == 0,
						})
					}
					return opts
				}
			}
		}
		return []ModelOption{}
	case RunnerOpenAI:
		return []ModelOption{
			{ID: "gpt-4.1", Label: "GPT-4.1", Tier: "flagship", Recommended: true},
			{ID: "gpt-4o", Label: "GPT-4o", Tier: "balanced", Recommended: true},
			{ID: "o3-mini", Label: "o3-mini", Tier: "reasoning", Recommended: false},
			{ID: "gpt-4o-mini", Label: "GPT-4o mini", Tier: "fast", Recommended: false},
		}
	case RunnerCodex:
		return []ModelOption{
			{ID: "o4-mini", Label: "o4-mini", Tier: "reasoning", Recommended: true},
			{ID: "gpt-5", Label: "GPT-5", Tier: "flagship", Recommended: false},
			{ID: "codex-mini", Label: "Codex mini", Tier: "fast", Recommended: false},
		}
	default:
		return []ModelOption{}
	}
}

// Thread-safe binary path support for CodexRunner without mutating codex.go.
var (
	codexBinMu        sync.RWMutex
	codexBinOverrides = make(map[*CodexRunner]string)
)

// SetBinaryPath updates the resolved binary path override for CodexRunner in a thread-safe manner.
func (r *CodexRunner) SetBinaryPath(path string) {
	resolved := ResolveBinaryPath("codex", path)
	codexBinMu.Lock()
	codexBinOverrides[r] = resolved
	codexBinMu.Unlock()
}

// ResolvedPath returns the resolved executable path for CodexRunner.
func (r *CodexRunner) ResolvedPath() string {
	codexBinMu.RLock()
	override, ok := codexBinOverrides[r]
	codexBinMu.RUnlock()
	if ok && strings.TrimSpace(override) != "" {
		return override
	}
	return ResolveBinaryPath("codex", r.cfg.BinaryPath)
}

// --- Price Table Cost Estimation (N-05, 02-design.md §5.6 & §6) ---

type modelPricing struct {
	prefix     string
	inputPer1M float64 // USD per 1,000,000 input tokens
	outPer1M   float64 // USD per 1,000,000 output tokens
	isLocal    bool
}

// Ordered from most-specific prefix to general fallback.
var defaultPriceTable = []modelPricing{
	// Local / loopback models ($0.00)
	{prefix: "ollama:", inputPer1M: 0, outPer1M: 0, isLocal: true},
	{prefix: "llama", inputPer1M: 0, outPer1M: 0, isLocal: true},
	{prefix: "qwen", inputPer1M: 0, outPer1M: 0, isLocal: true},
	{prefix: "mistral", inputPer1M: 0, outPer1M: 0, isLocal: true},
	{prefix: "deepseek", inputPer1M: 0, outPer1M: 0, isLocal: true},
	{prefix: "gemma", inputPer1M: 0, outPer1M: 0, isLocal: true},
	{prefix: "phi", inputPer1M: 0, outPer1M: 0, isLocal: true},
	{prefix: "local", inputPer1M: 0, outPer1M: 0, isLocal: true},

	// Anthropic Claude family
	{prefix: "claude-opus-5", inputPer1M: 15.00, outPer1M: 75.00},
	{prefix: "claude-opus-4", inputPer1M: 15.00, outPer1M: 75.00},
	{prefix: "claude-3-opus", inputPer1M: 15.00, outPer1M: 75.00},
	{prefix: "opus", inputPer1M: 15.00, outPer1M: 75.00},
	{prefix: "claude-sonnet-5", inputPer1M: 3.00, outPer1M: 15.00},
	{prefix: "claude-sonnet-4", inputPer1M: 3.00, outPer1M: 15.00},
	{prefix: "claude-3-7-sonnet", inputPer1M: 3.00, outPer1M: 15.00},
	{prefix: "claude-3-5-sonnet", inputPer1M: 3.00, outPer1M: 15.00},
	{prefix: "sonnet", inputPer1M: 3.00, outPer1M: 15.00},
	{prefix: "claude-haiku-5", inputPer1M: 0.80, outPer1M: 4.00},
	{prefix: "claude-haiku-4", inputPer1M: 0.80, outPer1M: 4.00},
	{prefix: "claude-3-5-haiku", inputPer1M: 0.80, outPer1M: 4.00},
	{prefix: "claude-3-haiku", inputPer1M: 0.25, outPer1M: 1.25},
	{prefix: "haiku", inputPer1M: 0.80, outPer1M: 4.00},

	// OpenAI / Codex family
	{prefix: "gpt-4o-mini", inputPer1M: 0.15, outPer1M: 0.60},
	{prefix: "gpt-4o", inputPer1M: 2.50, outPer1M: 10.00},
	{prefix: "gpt-4.1-nano", inputPer1M: 0.10, outPer1M: 0.40},
	{prefix: "gpt-4.1-mini", inputPer1M: 0.40, outPer1M: 1.60},
	{prefix: "gpt-4.1", inputPer1M: 2.00, outPer1M: 8.00},
	{prefix: "gpt-5-mini", inputPer1M: 0.25, outPer1M: 2.00},
	{prefix: "gpt-5", inputPer1M: 1.25, outPer1M: 10.00},
	{prefix: "codex-mini", inputPer1M: 1.50, outPer1M: 6.00},
	{prefix: "codex", inputPer1M: 2.00, outPer1M: 8.00},
	{prefix: "o4-mini", inputPer1M: 1.10, outPer1M: 4.40},
	{prefix: "o3-mini", inputPer1M: 1.10, outPer1M: 4.40},
	{prefix: "o3", inputPer1M: 10.00, outPer1M: 40.00},
	{prefix: "o1-mini", inputPer1M: 1.10, outPer1M: 4.40},
	{prefix: "o1", inputPer1M: 15.00, outPer1M: 60.00},

	// Google Gemini / Antigravity family
	{prefix: "gemini-4-neon", inputPer1M: 2.50, outPer1M: 15.00},
	{prefix: "gemini-4-hydrogen", inputPer1M: 0.50, outPer1M: 3.00},
	{prefix: "gemini-4-carbon", inputPer1M: 1.25, outPer1M: 10.00},
	{prefix: "gemini-2.5-pro", inputPer1M: 1.25, outPer1M: 10.00},
	{prefix: "gemini-2.5-flash", inputPer1M: 0.15, outPer1M: 0.60},
	{prefix: "gemini-2.0-flash", inputPer1M: 0.10, outPer1M: 0.40},
	{prefix: "gemini", inputPer1M: 1.25, outPer1M: 5.00},
}

func lookupModelPricing(model string) modelPricing {
	norm := strings.ToLower(strings.TrimSpace(model))
	for _, entry := range defaultPriceTable {
		if strings.HasPrefix(norm, entry.prefix) {
			return entry
		}
	}
	// Conservative fallback for unknown cloud models so cost caps never under-estimate (N-05).
	return modelPricing{prefix: "default", inputPer1M: 3.00, outPer1M: 15.00}
}

// EstimateTokenCostUSD computes USD cost from input and output token counts using the built-in price table.
// Used when Capabilities.ReportsCost == false (e.g., Codex) and for pre-run cost estimation (N-05).
func EstimateTokenCostUSD(model string, tokensIn, tokensOut int64) float64 {
	if tokensIn <= 0 && tokensOut <= 0 {
		return 0
	}
	if tokensIn < 0 {
		tokensIn = 0
	}
	if tokensOut < 0 {
		tokensOut = 0
	}
	p := lookupModelPricing(model)
	if p.isLocal {
		return 0
	}
	return (float64(tokensIn)*p.inputPer1M + float64(tokensOut)*p.outPer1M) / 1_000_000.0
}

// EstimateCostWithCacheUSD prices non-cached input tokens at 100%, cached input tokens at 10%,
// and output tokens at 100% of the model's rate.
func EstimateCostWithCacheUSD(model string, tokensIn, tokensCached, tokensOut int64) float64 {
	if tokensIn <= 0 && tokensCached <= 0 && tokensOut <= 0 {
		return 0
	}
	if tokensIn < 0 {
		tokensIn = 0
	}
	if tokensCached < 0 {
		tokensCached = 0
	}
	if tokensOut < 0 {
		tokensOut = 0
	}
	p := lookupModelPricing(model)
	if p.isLocal {
		return 0
	}
	cachedRate := p.inputPer1M * 0.10
	return (float64(tokensIn)*p.inputPer1M + float64(tokensCached)*cachedRate + float64(tokensOut)*p.outPer1M) / 1_000_000.0
}

// --- Isolated Slot Preparation & Artifact Collection (F-10, N-12, 02-design.md §5.4) ---

// SlotPaths holds the canonicalized directories created for an isolated execution slot.
type SlotPaths struct {
	SlotDir         string
	HomeDir         string
	WorkDir         string
	TmpDir          string
	ExcludedPrivate []string
}

// PrepareSlot wipes and recreates an isolated slot directory (`home/`, `home/.claude/`, `work/`, `tmp/`)
// with mode 0700 and copies input files strictly inside `work/` via osx.ContainPath (N-12).
// Any input path traversing outside `work/` returns an error; any path containing a `private`
// segment is excluded unread and recorded in ExcludedPrivate (F-10).
func PrepareSlot(slotDir string, inputs map[string][]byte) (SlotPaths, error) {
	if strings.TrimSpace(slotDir) == "" {
		return SlotPaths{}, fmt.Errorf("%w: slotDir is required", ErrInvalidSpec)
	}

	absSlot, err := filepath.Abs(slotDir)
	if err != nil {
		return SlotPaths{}, fmt.Errorf("resolve slotDir: %w", err)
	}

	// Delete any prior private/ directory unread before wiping the slot (F-10).
	_ = removePrivateEntriesUnread(filepath.Join(absSlot, "work"))
	if err := os.RemoveAll(absSlot); err != nil {
		return SlotPaths{}, fmt.Errorf("clean slotDir: %w", err)
	}

	dirs := []string{
		absSlot,
		filepath.Join(absSlot, "home"),
		filepath.Join(absSlot, "home", ".claude"),
		filepath.Join(absSlot, "work"),
		filepath.Join(absSlot, "tmp"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return SlotPaths{}, fmt.Errorf("create slot dir %s: %w", d, err)
		}
		if err := os.Chmod(d, 0o700); err != nil {
			return SlotPaths{}, fmt.Errorf("chmod slot dir %s: %w", d, err)
		}
	}

	// Canonicalize after creation so macOS /var -> /private/var aligns with child process PWD (F-05).
	canonSlot, err := filepath.EvalSymlinks(absSlot)
	if err != nil {
		canonSlot = absSlot
	}
	homeDir := filepath.Join(canonSlot, "home")
	workDir := filepath.Join(canonSlot, "work")
	tmpDir := filepath.Join(canonSlot, "tmp")

	excluded, err := writeContainedFiles(workDir, inputs)
	if err != nil {
		return SlotPaths{}, err
	}

	return SlotPaths{
		SlotDir:         canonSlot,
		HomeDir:         homeDir,
		WorkDir:         workDir,
		TmpDir:          tmpDir,
		ExcludedPrivate: excluded,
	}, nil
}

// writeContainedFiles writes files under root enforcing osx.ContainPath (N-12).
// Paths entering a `private` segment are skipped unread and returned in excludedPrivate.
// Traversal attempts return an error immediately.
func writeContainedFiles(root string, files map[string][]byte) (excludedPrivate []string, err error) {
	if len(files) == 0 {
		return nil, nil
	}
	keys := make([]string, 0, len(files))
	for k := range files {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, rel := range keys {
		target, cerr := osx.ContainPath(root, rel)
		if cerr != nil {
			if errors.Is(cerr, osx.ErrPrivatePathRefused) {
				excludedPrivate = append(excludedPrivate, filepath.ToSlash(filepath.Clean(rel)))
				continue
			}
			return excludedPrivate, fmt.Errorf("contain path %q: %w", rel, cerr)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return excludedPrivate, fmt.Errorf("mkdir for %q: %w", rel, err)
		}
		if err := os.WriteFile(target, files[rel], 0o600); err != nil {
			return excludedPrivate, fmt.Errorf("write %q: %w", rel, err)
		}
	}
	sort.Strings(excludedPrivate)
	return excludedPrivate, nil
}

// CollectWorkdirFiles deletes all `private/` folders and files UNREAD first (F-10),
// then collects all remaining regular files strictly contained within workDir via osx.ContainPath (N-12).
// Symlinks escaping workDir or pointing into `private/` are NEVER read.
func CollectWorkdirFiles(workDir string) (files map[string][]byte, excludedPrivate []string, err error) {
	return collectWorkdirFilesFiltered(workDir, nil)
}

func collectWorkdirFilesFiltered(workDir string, ignoreRelPrefixes map[string]struct{}) (files map[string][]byte, excludedPrivate []string, err error) {
	files = make(map[string][]byte)
	if strings.TrimSpace(workDir) == "" {
		return files, nil, nil
	}
	if _, statErr := os.Stat(workDir); errors.Is(statErr, os.ErrNotExist) {
		return files, nil, nil
	}

	// Pass 1 (F-10): Discover and physically delete ALL `private` directories/files UNREAD before reading anything.
	excludedPrivate = removePrivateEntriesUnread(workDir)

	// Pass 2 (N-12): Collect regular files passing canonical osx.ContainPath containment.
	err = filepath.WalkDir(workDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == workDir {
			return nil
		}
		rel, rerr := filepath.Rel(workDir, path)
		if rerr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)

		// Skip VCS metadata and macOS Finder metadata.
		base := d.Name()
		if base == ".git" || base == ".DS_Store" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if isIgnoredPrefix(relSlash, ignoreRelPrefixes) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		// Defense-in-depth: if a `private` segment somehow survived, remove unread immediately.
		if hasPrivateSegment(relSlash) {
			excludedPrivate = append(excludedPrivate, relSlash)
			_ = os.RemoveAll(path)
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			return nil
		}

		// Verify canonical path containment BEFORE opening/reading any file (blocks symlink escapes, N-12).
		canonTarget, cerr := osx.ContainPath(workDir, rel)
		if cerr != nil {
			if errors.Is(cerr, osx.ErrPrivatePathRefused) {
				excludedPrivate = append(excludedPrivate, relSlash)
				_ = os.Remove(path)
			}
			return nil
		}

		info, serr := os.Stat(canonTarget)
		if serr != nil || !info.Mode().IsRegular() {
			return nil
		}
		if info.Size() > maxCollectedFileBytes {
			return nil
		}

		data, readErr := os.ReadFile(canonTarget)
		if readErr != nil {
			return nil
		}
		files[relSlash] = data
		return nil
	})

	excludedPrivate = dedupSortedStrings(excludedPrivate)
	return files, excludedPrivate, err
}

// removePrivateEntriesUnread locates every `private` directory or file under workDir by directory
// metadata only (NEVER opening or reading file bytes) and deletes them via os.RemoveAll (F-10).
func removePrivateEntriesUnread(workDir string) []string {
	var excluded []string
	var dirsToDelete []string
	var filesToDelete []string

	_ = filepath.WalkDir(workDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || path == workDir {
			return nil
		}
		rel, rerr := filepath.Rel(workDir, path)
		if rerr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)

		if strings.EqualFold(d.Name(), "private") {
			if d.IsDir() {
				// Record relative names via directory listing ONLY (zero file opens/reads) for F-47 context ledger.
				subNames := listDirNamesUnread(workDir, path)
				if len(subNames) > 0 {
					excluded = append(excluded, subNames...)
				} else {
					excluded = append(excluded, relSlash)
				}
				dirsToDelete = append(dirsToDelete, path)
				return filepath.SkipDir
			}
			excluded = append(excluded, relSlash)
			filesToDelete = append(filesToDelete, path)
			return nil
		}

		// Also remove symlinks whose target points into a `private` path without reading the target.
		if d.Type()&os.ModeSymlink != 0 {
			if _, cerr := osx.ContainPath(workDir, rel); errors.Is(cerr, osx.ErrPrivatePathRefused) {
				excluded = append(excluded, relSlash)
				filesToDelete = append(filesToDelete, path)
			}
		}
		return nil
	})

	for _, f := range filesToDelete {
		_ = os.Remove(f)
	}
	for _, d := range dirsToDelete {
		_ = os.RemoveAll(d)
	}
	return dedupSortedStrings(excluded)
}

func listDirNamesUnread(root, dir string) []string {
	var names []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		if rel, rerr := filepath.Rel(root, path); rerr == nil {
			names = append(names, filepath.ToSlash(rel))
		}
		return nil
	})
	return names
}

func hasPrivateSegment(relSlash string) bool {
	for _, seg := range strings.Split(relSlash, "/") {
		if strings.EqualFold(seg, "private") {
			return true
		}
	}
	return false
}

func isIgnoredPrefix(relSlash string, prefixes map[string]struct{}) bool {
	if len(prefixes) == 0 {
		return false
	}
	for p := range prefixes {
		clean := strings.TrimSuffix(filepath.ToSlash(p), "/")
		if relSlash == clean || strings.HasPrefix(relSlash, clean+"/") {
			return true
		}
	}
	return false
}

// --- Shared Helpers for Runners ---

// ResolveBinaryPath resolves a CLI tool executable path by checking explicit override first,
// then searching PATH plus `$HOME/.local/bin`, `$HOME/.claude/local`, `/opt/homebrew/bin`, and
// `/usr/local/bin`, preferring real binaries over `cmux-cli-shims` / `cmux.app` shim wrappers.
func ResolveBinaryPath(tool, override string) string {
	ov := strings.TrimSpace(override)
	t := strings.TrimSpace(tool)

	// Explicit path override (contains a path separator) is honored verbatim.
	if ov != "" {
		if strings.ContainsRune(ov, os.PathSeparator) || strings.ContainsRune(ov, '/') {
			return ov
		}
		t = ov
	}
	if t == "" {
		return ""
	}
	if strings.ContainsRune(t, os.PathSeparator) || strings.ContainsRune(t, '/') {
		return t
	}

	var dirs []string
	seen := make(map[string]struct{})
	addDir := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" {
			return
		}
		clean := filepath.Clean(d)
		if _, ok := seen[clean]; ok {
			return
		}
		seen[clean] = struct{}{}
		dirs = append(dirs, clean)
	}

	if envPath := os.Getenv("PATH"); envPath != "" {
		for _, p := range filepath.SplitList(envPath) {
			addDir(p)
		}
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		addDir(filepath.Join(home, ".local", "bin"))
		addDir(filepath.Join(home, ".claude", "local"))
	}
	addDir("/opt/homebrew/bin")
	addDir("/usr/local/bin")

	var firstShim string
	for _, dir := range dirs {
		cand := filepath.Join(dir, t)
		if !isExecutableFile(cand) {
			continue
		}
		if !isShimBinaryPath(cand) {
			return cand
		}
		if firstShim == "" {
			firstShim = cand
		}
	}
	if firstShim != "" {
		return firstShim
	}
	return t
}

func isExecutableFile(p string) bool {
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return false
	}
	return info.Mode().Perm()&0o111 != 0
}

func isShimBinaryPath(p string) bool {
	check := func(s string) bool {
		l := strings.ToLower(filepath.ToSlash(s))
		return strings.Contains(l, "cmux-cli-shims") || strings.Contains(l, "cmux.app/contents/resources/bin")
	}
	if check(p) {
		return true
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil && resolved != p {
		if check(resolved) {
			return true
		}
	}
	return false
}

func safeDefaultPATH() string {
	base := os.Getenv("PATH")
	if strings.TrimSpace(base) == "" {
		base = "/usr/local/bin:/opt/homebrew/bin:/usr/bin:/bin:/usr/sbin:/sbin"
	}
	var parts []string
	seen := make(map[string]struct{})
	add := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" {
			return
		}
		clean := filepath.Clean(d)
		if _, ok := seen[clean]; ok {
			return
		}
		seen[clean] = struct{}{}
		parts = append(parts, clean)
	}
	for _, p := range filepath.SplitList(base) {
		add(p)
	}
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		add(filepath.Join(home, ".local", "bin"))
		add(filepath.Join(home, ".claude", "local"))
	}
	add("/opt/homebrew/bin")
	add("/usr/local/bin")
	add("/usr/bin")
	add("/bin")
	return strings.Join(parts, string(os.PathListSeparator))
}

func newHardenedHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = defaultRunTimeout
	}
	transport := &http.Transport{
		Proxy: nil, // Never obey ambient HTTP_PROXY/HTTPS_PROXY overrides.
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
		},
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          8,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 2 * time.Minute,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return fmt.Errorf("%w: %s", ErrRedirectRefused, req.URL.Redacted())
		},
	}
}

// canonicalModelAliasPrefixes maps canonical short aliases and family names to their
// answering model ID prefixes (F-07).
var canonicalModelAliasPrefixes = map[string][]string{
	"opus":              {"claude-opus-"},
	"sonnet":            {"claude-sonnet-"},
	"haiku":             {"claude-haiku-"},
	"claude-opus":       {"claude-opus-"},
	"claude-sonnet":     {"claude-sonnet-"},
	"claude-haiku":      {"claude-haiku-"},
	"neon":              {"gemini-4-neon-", "gemini-pro-orchestrator-neon"},
	"hydrogen":          {"gemini-4-hydrogen-"},
	"carbon":            {"gemini-4-carbon-"},
	"gemini-4-neon":     {"gemini-4-neon-"},
	"gemini-4-hydrogen": {"gemini-4-hydrogen-"},
	"gemini-4-carbon":   {"gemini-4-carbon-"},
}

// verifyAnsweredModels checks whether every answered model matches requestedModel (F-07).
// Recognizes canonical alias families (opus <-> claude-opus-*, sonnet <-> claude-sonnet-*,
// haiku <-> claude-haiku-*, neon <-> gemini-4-neon-*, hydrogen <-> gemini-4-hydrogen-*,
// carbon <-> gemini-4-carbon-*) while flagging cross-family mismatches (e.g. opus vs claude-sonnet-5-6).
// Returns true if a mismatch is detected.
func verifyAnsweredModels(requestedModel string, answered []string) bool {
	req := strings.TrimSpace(requestedModel)
	if req == "" || len(answered) == 0 {
		return false
	}
	for _, got := range answered {
		g := strings.TrimSpace(got)
		if g == "" || g == "unverified" {
			continue
		}
		if !modelsMatchAliasAware(req, g) {
			return true
		}
	}
	return false
}

func modelsMatchAliasAware(requested, answered string) bool {
	rl := strings.ToLower(strings.TrimSpace(requested))
	gl := strings.ToLower(strings.TrimSpace(answered))
	if rl == gl {
		return true
	}
	if matchesAliasFamily(rl, gl) || matchesAliasFamily(gl, rl) {
		return true
	}
	// Exact date-pinned snapshot match (e.g. claude-sonnet-4-6 <-> claude-sonnet-4-6-20250514),
	// without falsely matching tier variants like gpt-4o <-> gpt-4o-mini.
	if strings.HasPrefix(gl, rl+"-") && isDateVersionSuffix(strings.TrimPrefix(gl, rl+"-")) {
		return true
	}
	if strings.HasPrefix(rl, gl+"-") && isDateVersionSuffix(strings.TrimPrefix(rl, gl+"-")) {
		return true
	}
	return false
}

func matchesAliasFamily(alias, concrete string) bool {
	prefixes, ok := canonicalModelAliasPrefixes[alias]
	if !ok {
		return false
	}
	for _, p := range prefixes {
		if strings.HasPrefix(concrete, p) {
			return true
		}
	}
	// Also match Claude 3.x naming convention (claude-3-opus-*, claude-3-5-sonnet-*, claude-3-7-sonnet-*, claude-3-5-haiku-*).
	switch alias {
	case "opus", "sonnet", "haiku":
		if strings.HasPrefix(concrete, "claude-") && (strings.HasSuffix(concrete, "-"+alias) || strings.Contains(concrete, "-"+alias+"-")) {
			return true
		}
	}
	return false
}

func isDateVersionSuffix(s string) bool {
	if len(s) != 8 {
		return false
	}
	for i := 0; i < 8; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// renderDirectUserPrompt flattens DirectRequest.Messages / UserPrompt into a single prompt string
// for zero-tool CLI DirectModelClient.Complete invocations.
func renderDirectUserPrompt(req DirectRequest) string {
	if len(req.Messages) == 0 {
		return strings.TrimSpace(req.UserPrompt)
	}
	if len(req.Messages) == 1 && strings.EqualFold(strings.TrimSpace(req.Messages[0].Role), "user") {
		return strings.TrimSpace(req.Messages[0].Content)
	}
	var sb strings.Builder
	for i, m := range req.Messages {
		role := strings.TrimSpace(m.Role)
		if role == "" {
			role = "user"
		}
		if i > 0 {
			sb.WriteString("\n\n")
		}
		sb.WriteString(strings.ToUpper(role))
		sb.WriteString(":\n")
		sb.WriteString(m.Content)
	}
	return strings.TrimSpace(sb.String())
}

// authorizeDirectCLIRequest enforces egress.Gate.Prepare (or INF-15 secret scan when PreAuthorized)
// on a DirectRequest and returns the possibly redacted (systemPrompt, userPrompt) pair.
func authorizeDirectCLIRequest(
	ctx context.Context,
	gate *egress.Gate,
	destination string,
	req DirectRequest,
	userPrompt string,
) (string, string, error) {
	if gate == nil {
		return "", "", fmt.Errorf("%w: egress gate is required", ErrInvalidSpec)
	}
	envelope := struct {
		System string `json:"system,omitempty"`
		User   string `json:"user"`
	}{
		System: req.SystemPrompt,
		User:   userPrompt,
	}
	rawBytes, err := json.Marshal(envelope)
	if err != nil {
		return "", "", fmt.Errorf("marshal direct request envelope: %w", err)
	}

	outbound := rawBytes
	if req.PreAuthorized {
		if findings := egress.ScanSecrets(rawBytes); len(findings) > 0 {
			return "", "", fmt.Errorf("%w: secret detected in pre-authorized request", egress.ErrSecretDetected)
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
		transfer, err := gate.Prepare(ctx, egress.Request{
			Actor:                  actor,
			Target:                 req.Target,
			Destination:            destination,
			DestKind:               egress.DestModelProvider,
			Purpose:                purpose,
			DataClass:              dataClass,
			SameProvider:           req.SameProvider,
			SameAuthMode:           req.SameAuthMode,
			TriggeredByEvent:       req.TriggeredByEvent,
			AuthorConfirmedConsent: req.AuthorConfirmedConsent,
			ContentType:            "application/json",
		}, rawBytes)
		if err != nil {
			return "", "", err
		}
		outbound = transfer.Payload
	}

	var decoded struct {
		System string `json:"system,omitempty"`
		User   string `json:"user"`
	}
	if err := json.Unmarshal(outbound, &decoded); err == nil && decoded.User != "" {
		return decoded.System, decoded.User, nil
	}
	return req.SystemPrompt, userPrompt, nil
}

// persistRunArtifacts writes run blobs to CAS (when st != nil), fills Step.DetailBlob,
// and populates RunResult blob hash fields and Artifacts list.
func persistRunArtifacts(st *store.Store, res *RunResult, stepDetails map[int][]byte) {
	if st == nil || res == nil {
		return
	}
	blobs := st.Blobs()

	addArtifact := func(kind, path string, data []byte) string {
		if len(data) == 0 {
			return ""
		}
		h, _, err := blobs.Put(data)
		if err != nil {
			return ""
		}
		res.Artifacts = append(res.Artifacts, store.RunArtifact{
			Kind: kind,
			Path: path,
			Blob: h,
		})
		return h
	}

	if len(res.RawTrace) > 0 {
		res.RawTraceBlob = addArtifact("trace", "trace.jsonl", res.RawTrace)
	}
	if len(res.CleanedTrace) > 0 {
		res.CleanedTraceBlob = addArtifact("cleaned_trace", "cleaned_trace.json", res.CleanedTrace)
	}
	if res.FinalReply != "" {
		res.ReplyBlob = addArtifact("reply", "reply.txt", []byte(res.FinalReply))
	}
	if len(res.Stderr) > 0 {
		res.StderrBlob = addArtifact("stderr", "stderr.txt", res.Stderr)
	}
	if res.LoadedList.HasSystemInit || res.LoadedList.Model != "" || len(res.LoadedList.Skills) > 0 {
		if rawLoaded, err := json.Marshal(res.LoadedList); err == nil {
			res.LoadedListBlob = addArtifact("loaded_list", "loaded_list.json", rawLoaded)
		}
	}

	// Persist written files in deterministic path order.
	if len(res.WrittenFiles) > 0 {
		paths := make([]string, 0, len(res.WrittenFiles))
		for p := range res.WrittenFiles {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		for _, p := range paths {
			addArtifact("file", p, res.WrittenFiles[p])
		}
	}

	// Persist scrubbed step detail payloads into CAS and attach DetailBlob hashes.
	for i := range res.Steps {
		if detailBytes, ok := stepDetails[res.Steps[i].StepSeq]; ok && len(detailBytes) > 0 {
			if h, _, err := blobs.Put(detailBytes); err == nil {
				res.Steps[i].DetailBlob = h
			}
		}
	}
}

func resolveRunDataClass(c store.DataClass) store.DataClass {
	switch c {
	case store.ClassShareable, store.ClassRedacted, store.ClassLocalOnly:
		return c
	default:
		return store.ClassLocalOnly // Fail closed to strictest class (D-10f).
	}
}

func dedupSortedStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}

func copyDirContained(srcDir, dstDir string) ([]string, error) {
	var excluded []string
	err := filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == srcDir {
			return nil
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if d.Name() == ".git" || d.Name() == ".DS_Store" {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(d.Name(), "private") || hasPrivateSegment(relSlash) {
			excluded = append(excluded, relSlash)
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		srcCanon, err := osx.ContainPath(srcDir, rel)
		if err != nil {
			if errors.Is(err, osx.ErrPrivatePathRefused) {
				excluded = append(excluded, relSlash)
				return nil
			}
			return fmt.Errorf("source path containment %q: %w", rel, err)
		}
		dstCanon, err := osx.ContainPath(dstDir, rel)
		if err != nil {
			return fmt.Errorf("dest path containment %q: %w", rel, err)
		}
		data, err := os.ReadFile(srcCanon)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dstCanon), 0o700); err != nil {
			return err
		}
		return os.WriteFile(dstCanon, data, 0o600)
	})
	return dedupSortedStrings(excluded), err
}

type limitedBuffer struct {
	mu        sync.Mutex
	max       int
	buf       []byte
	truncated bool
}

func newLimitedBuffer(max int) *limitedBuffer {
	return &limitedBuffer{max: max}
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	remain := l.max - len(l.buf)
	if remain > 0 {
		if len(p) <= remain {
			l.buf = append(l.buf, p...)
		} else {
			l.buf = append(l.buf, p[:remain]...)
			l.truncated = true
		}
	} else {
		l.truncated = true
	}
	return len(p), nil
}

func (l *limitedBuffer) Bytes() []byte {
	l.mu.Lock()
	defer l.mu.Unlock()
	cp := make([]byte, len(l.buf))
	copy(cp, l.buf)
	return cp
}

func readLimitedResponseBody(r io.Reader, limit int64) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, limit))
}
