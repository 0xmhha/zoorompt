// Package contracts defines the pure atomic value types and interfaces shared across
// internal/agent/{config,client,api,manager}.
//
// Strict import boundary (N-06, pure Go): this package imports ONLY the Go standard library
// plus internal/egress, internal/store, and internal/runners. It NEVER imports internal/api
// or any concrete client/API provider implementation.
package contracts

import (
	"context"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/runners"
	"github.com/0xmhha/zoorompt/internal/store"
)

// Category distinguishes local AI Agent CLI clients from direct LLM HTTP API providers.
type Category string

const (
	CategoryClient Category = "client"
	CategoryAPI    Category = "api"
)

// AuthKind enumerates the authentication mechanism required by a provider.
type AuthKind string

const (
	AuthCLISession AuthKind = "cli_session"
	AuthAPIKey     AuthKind = "api_key"
	AuthHFToken    AuthKind = "hf_token"
	AuthLoopback   AuthKind = "loopback_local"
	AuthNone       AuthKind = "none"
)

// ModelOption describes one selectable model option advertised or discovered for a provider.
type ModelOption struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Tier        string `json:"tier"`
	Recommended bool   `json:"recommended"`
}

// ProviderMetadata holds static descriptive metadata for a provider.
type ProviderMetadata struct {
	ID                string        `json:"id"`
	Name              string        `json:"name"`
	Category          Category      `json:"category"`
	Priority          int           `json:"priority"`
	Description       string        `json:"description"`
	DefaultModel      string        `json:"defaultModel"`
	RecommendedModels []ModelOption `json:"recommendedModels"`
	AuthModes         []string      `json:"authModes"`
	AuthHint          string        `json:"authHint"`
}

// ProviderCapabilities declares the execution and endpoint capabilities of a provider.
type ProviderCapabilities struct {
	SupportsHarness        bool `json:"supportsHarness"`
	SupportsControlled     bool `json:"supportsControlled"`
	SupportsDirectComplete bool `json:"supportsDirectComplete"`
	SupportsCustomEndpoint bool `json:"supportsCustomEndpoint"`
	LoopbackOnly           bool `json:"loopbackOnly"`
}

// ProviderSettings stores non-secret per-provider configuration overrides persisted in agent_config.json.
type ProviderSettings struct {
	BinaryPath      string `json:"binaryPath,omitempty"`
	ClientConfigDir string `json:"clientConfigDir,omitempty"`
	BaseURL         string `json:"baseUrl,omitempty"`
	DefaultModel    string `json:"defaultModel,omitempty"`
	EndpointMode    string `json:"endpointMode,omitempty"`
}

// AvailabilityStatus reports live local/remote readiness diagnostics for a provider.
type AvailabilityStatus struct {
	Available    bool   `json:"available"`
	Version      string `json:"version"`
	ResolvedPath string `json:"resolvedPath"`
	AuthReady    bool   `json:"authReady"`
	AuthHint     string `json:"authHint"`
	EndpointURL  string `json:"endpointUrl,omitempty"`
	Remediation  string `json:"remediation,omitempty"`
}

// ClientHomeInspection reports read-only metadata discovered inside a CLI agent client's home directory
// (e.g., ~/.claude, ~/.codex, ~/.gemini). It NEVER reads secret values or mutates client files.
type ClientHomeInspection struct {
	ConfiguredPath   string   `json:"configuredPath"`
	ResolvedPath     string   `json:"resolvedPath"`
	Exists           bool     `json:"exists"`
	Readable         bool     `json:"readable"`
	InstructionFiles []string `json:"instructionFiles"`
	SkillsCount      int      `json:"skillsCount"`
	PluginsCount     int      `json:"pluginsCount"`
	StatusNote       string   `json:"statusNote"`
}

// WorkspaceCheckResult reports validation results for the user's prompt authoring workspace directory
// (default ~/.zoorompt), strictly separate from internal app dataDir (N-07) and clientConfigDir.
type WorkspaceCheckResult struct {
	ConfiguredPath string `json:"configuredPath"`
	ResolvedPath   string `json:"resolvedPath"`
	Exists         bool   `json:"exists"`
	Writable       bool   `json:"writable"`
	Created        bool   `json:"created"`
	IsDefault      bool   `json:"isDefault"`
	StatusNote     string `json:"statusNote"`
}

// VerifiedConnectionRecord persists the outcome and config fingerprint of a passing live connection test.
type VerifiedConnectionRecord struct {
	ProviderID        string   `json:"providerId"`
	Category          Category `json:"category"`
	Verified          bool     `json:"verified"`
	VerifiedAt        string   `json:"verifiedAt"`
	Model             string   `json:"model"`
	AnsweredModel     string   `json:"answeredModel"`
	Version           string   `json:"version"`
	LatencyMS         int64    `json:"latencyMs"`
	ReplyPreview      string   `json:"replyPreview"`
	ConfigFingerprint string   `json:"configFingerprint"`
	WorkspaceDir      string   `json:"workspaceDir"`
	ClientConfigDir   string   `json:"clientConfigDir,omitempty"`
}

// ProbeRequest configures a live connection round-trip test against a provider.
type ProbeRequest struct {
	Model        string           `json:"model,omitempty"`
	Effort       string           `json:"effort,omitempty"`
	Settings     ProviderSettings `json:"settings,omitempty"`
	WorkspaceDir string           `json:"workspaceDir,omitempty"`
	Timeout      time.Duration    `json:"timeout,omitempty"`
}

// ConnectionTestResult reports structured pass/fail diagnostics for a live provider connection test.
type ConnectionTestResult struct {
	OK                bool                  `json:"ok"`
	ProviderID        string                `json:"providerId"`
	Category          Category              `json:"category"`
	Model             string                `json:"model"`
	AnsweredModel     string                `json:"answeredModel"`
	Version           string                `json:"version"`
	LatencyMS         int64                 `json:"latencyMs"`
	ReplyPreview      string                `json:"replyPreview"`
	Verified          bool                  `json:"verified"`
	VerifiedAt        string                `json:"verifiedAt,omitempty"`
	ConfigFingerprint string                `json:"configFingerprint,omitempty"`
	ClientHome        *ClientHomeInspection `json:"clientHome,omitempty"`
	Workspace         *WorkspaceCheckResult `json:"workspace,omitempty"`
	Error             string                `json:"error,omitempty"`
	Remediation       string                `json:"remediation,omitempty"`
}

// CompleteRequest configures a unified single-turn direct completion routed through AgentManager.
type CompleteRequest struct {
	ProviderID             string           `json:"providerId,omitempty"`
	Model                  string           `json:"model,omitempty"`
	Effort                 string           `json:"effort,omitempty"`
	SystemPrompt           string           `json:"systemPrompt,omitempty"`
	UserPrompt             string           `json:"userPrompt,omitempty"`
	MaxTokens              int              `json:"maxTokens,omitempty"`
	JSONMode               bool             `json:"jsonMode,omitempty"`
	Purpose                egress.Purpose   `json:"purpose,omitempty"`
	DataClass              store.DataClass  `json:"dataClass,omitempty"`
	Actor                  string           `json:"actor,omitempty"`
	Target                 string           `json:"target,omitempty"`
	AuthorConfirmedConsent bool             `json:"authorConfirmedConsent,omitempty"`
	PreAuthorized          bool             `json:"-"`
	Settings               ProviderSettings `json:"settings,omitempty"`
}

// CompleteResponse holds the normalized output from a unified direct completion call.
type CompleteResponse struct {
	ProviderID    string `json:"providerId"`
	Text          string `json:"text"`
	AnsweredModel string `json:"answeredModel"`
	TokensIn      int    `json:"tokensIn"`
	TokensOut     int    `json:"tokensOut"`
	LatencyMS     int64  `json:"latencyMs"`
}

// ExecuteRequest configures an isolated harness/controlled CLI agent execution.
type ExecuteRequest struct {
	Spec         runners.RunSpec
	Sink         runners.EventSink
	Settings     ProviderSettings
	WorkspaceDir string
}

// ExecuteResponse wraps the normalized RunResult of an isolated CLI agent execution.
type ExecuteResponse struct {
	Result runners.RunResult
}

// ProviderStatusView is the unified wire-friendly status projection combining provider metadata,
// live availability, verification state, client home inspection, and endpoint configuration.
type ProviderStatusView struct {
	ID                     string                `json:"id"`
	Name                   string                `json:"name"`
	Category               Category              `json:"category"`
	Priority               int                   `json:"priority"`
	Description            string                `json:"description"`
	Available              bool                  `json:"available"`
	Version                string                `json:"version"`
	ResolvedPath           string                `json:"resolvedPath"`
	AuthReady              bool                  `json:"authReady"`
	AuthKind               AuthKind              `json:"authKind"`
	AuthHint               string                `json:"authHint"`
	AuthModes              []string              `json:"authModes"`
	SecretKeyName          string                `json:"secretKeyName"`
	SecretConfigured       bool                  `json:"secretConfigured"`
	DefaultModel           string                `json:"defaultModel"`
	RecommendedModels      []ModelOption         `json:"recommendedModels"`
	SupportsHarness        bool                  `json:"supportsHarness"`
	SupportsControlled     bool                  `json:"supportsControlled"`
	SupportsCustomEndpoint bool                  `json:"supportsCustomEndpoint"`
	LoopbackOnly           bool                  `json:"loopbackOnly"`
	BinaryPath             string                `json:"binaryPath"`
	DefaultBinary          string                `json:"defaultBinary"`
	ClientConfigDir        string                `json:"clientConfigDir"`
	DefaultClientConfigDir string                `json:"defaultClientConfigDir"`
	BaseURL                string                `json:"baseUrl"`
	DefaultBaseURL         string                `json:"defaultBaseUrl"`
	EndpointMode           string                `json:"endpointMode"`
	Verified               bool                  `json:"verified"`
	VerifiedAt             string                `json:"verifiedAt,omitempty"`
	VerifiedModel          string                `json:"verifiedModel,omitempty"`
	VerifiedLatencyMS      int64                 `json:"verifiedLatencyMs,omitempty"`
	ConfigFingerprint      string                `json:"configFingerprint"`
	ClientHome             *ClientHomeInspection `json:"clientHome,omitempty"`
	Remediation            string                `json:"remediation,omitempty"`
}

// Provider is the base contract implemented by every AI Agent Client and LLM Model API Provider.
type Provider interface {
	ID() string
	Category() Category
	Metadata() ProviderMetadata
	Capabilities() ProviderCapabilities
	ListModels(ctx context.Context, cfg ProviderSettings) ([]ModelOption, error)
	CheckAvailability(ctx context.Context, cfg ProviderSettings) AvailabilityStatus
	ProbeConnection(ctx context.Context, req ProbeRequest) (ConnectionTestResult, error)
	Complete(ctx context.Context, req CompleteRequest) (CompleteResponse, error)
}

// AgentClient extends Provider for local CLI agent harnesses (claudecode, codex, antigravity).
type AgentClient interface {
	Provider
	DefaultBinary() string
	DefaultClientConfigDir() string
	InstructionFileNames() []string
	ResolveBinary(override string) (string, bool)
	InspectClientHome(ctx context.Context, configDirOverride string) ClientHomeInspection
	Execute(ctx context.Context, req ExecuteRequest) (ExecuteResponse, error)
}

// ModelAPIProvider extends Provider for direct HTTP LLM APIs (claudeapi, openai, ollama, huggingface).
type ModelAPIProvider interface {
	Provider
	DefaultBaseURL() string
	AuthKind() AuthKind
	SecretKeyName() string
	SupportsCustomEndpoint() bool
	IsLoopbackOnly(baseURLOverride string) bool
	HealthCheck(ctx context.Context, cfg ProviderSettings) (bool, string)
}
