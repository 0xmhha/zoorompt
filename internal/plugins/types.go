// Package plugins implements the external stdio JSON-RPC 2.0 plugin host,
// 3-layer security guard (F-49, D-17), data-class process isolation (D-10e),
// reverse-RPC ACL & rate limiter, candidate-fix security scanner (N-11),
// declarative uiCards sanitizer (F-41), and fail-closed redactor adapter (D-12).
//
// CRITICAL IMPORT INVARIANT (F-32): internal/plugins MUST NEVER import internal/runners.
package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/0xmhha/zoorompt/internal/store"
)

// Standard JSON-RPC 2.0 and zoorompt plugin error codes (docs/specs/04-plugin-api.md §8).
const (
	CodeParseError           = -32700
	CodeInvalidRequest       = -32600
	CodeMethodNotFound       = -32601
	CodeInvalidParams        = -32602
	CodeInternalError        = -32603
	CodeRequestCancelled     = -32800
	CodePermissionDenied     = -32001
	CodeCostCapExceeded      = -32002
	CodeBlobOutOfScope       = -32003
	CodeTimeoutExceeded      = -32004
	CodeInvalidCitation      = -32005
	CodeNoActiveRequest      = -32006
	CodeRedactionFailed      = -32007
	CodeIntegrityCheckFailed = -32008
	CodeRateLimitExceeded    = -32009
)

// Canonical trust tiers (docs/specs/04-plugin-api.md §3.4, F-49, D-17).
const (
	TrustCore          = "core"
	TrustVerified      = "verified"
	TrustReviewedLocal = "reviewed-local"
	TrustUnverified    = "unverified"
)

// Canonical plugin event names (docs/specs/04-plugin-api.md §4.2, F-31).
const (
	EventPromptChanged       = "prompt.changed"
	EventPromptSaved         = "prompt.saved"
	EventExperimentBefore    = "experiment.before"
	EventRunCompleted        = "run.completed"
	EventExperimentCompleted = "experiment.completed"
	EventAnalysisCompleted   = "analysis.completed"
	EventBackupScheduled     = "backup.scheduled"
)

// Canonical sentinel errors returned by internal/plugins.
var (
	ErrUnpinnedGitURL            = errors.New("UNPINNED_GIT_URL: git plugin source must pin an exact 40-hex commit SHA")
	ErrSymlinkForbiddenInPlugin  = errors.New("symlink forbidden inside plugin snapshot")
	ErrInstallBlocked            = errors.New("plugin installation blocked by Install Guard")
	ErrUpgradeReapprovalRequired = errors.New("plugin upgrade expands permissions and requires author re-approval")
	ErrIntegrityCheckFailed      = errors.New("pre-spawn integrity check failed (-32008)")
	ErrPluginRevoked             = errors.New("plugin is revoked (-32008)")
	ErrPluginQuarantined         = errors.New("plugin is quarantined (-32008)")
	ErrPluginDisabled            = errors.New("plugin is disabled")
	ErrPermissionDenied          = errors.New("plugin permission denied (-32001)")
	ErrCostCapExceeded           = errors.New("plugin LLM cost cap exceeded (-32002)")
	ErrBlobOutOfScope            = errors.New("blob hash not in active task scope (-32003)")
	ErrTimeoutExceeded           = errors.New("plugin method timeout exceeded (-32004)")
	ErrInvalidCitation           = errors.New("invalid reviewer citation (-32005)")
	ErrNoActiveRequest           = errors.New("host/requestLlmCall outside active request (-32006)")
	ErrRedactionFailed           = errors.New("redaction failed fail-closed (-32007)")
	ErrRateLimitExceeded         = errors.New("reverse-RPC rate limit exceeded (-32009)")
	ErrFramingViolation          = errors.New("stdio JSON-RPC framing violation")
	ErrUnknownEvent              = errors.New("unknown plugin event name")
	ErrGitCloneFailed            = errors.New("commit-pinned git plugin clone failed")
	ErrInvalidThemeTokens        = errors.New("invalid theme tokens")
)

// RPCError models a JSON-RPC 2.0 error object with typed error matching via errors.Is.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

func (e *RPCError) Error() string {
	if e == nil {
		return "<nil>"
	}
	return fmt.Sprintf("plugin rpc error %d: %s", e.Code, e.Message)
}

// Unwrap allows errors.Is to match standard sentinel errors by JSON-RPC code.
func (e *RPCError) Unwrap() error {
	if e == nil {
		return nil
	}
	switch e.Code {
	case CodePermissionDenied:
		return ErrPermissionDenied
	case CodeCostCapExceeded:
		return ErrCostCapExceeded
	case CodeBlobOutOfScope:
		return ErrBlobOutOfScope
	case CodeTimeoutExceeded:
		return ErrTimeoutExceeded
	case CodeInvalidCitation:
		return ErrInvalidCitation
	case CodeNoActiveRequest:
		return ErrNoActiveRequest
	case CodeRedactionFailed:
		return ErrRedactionFailed
	case CodeIntegrityCheckFailed:
		return ErrIntegrityCheckFailed
	case CodeRateLimitExceeded:
		return ErrRateLimitExceeded
	default:
		return nil
	}
}

// --- Manifest, Permissions & Install Guard Types (api/schema/contract.json aligned) ---

type PluginSignature struct {
	Algorithm   string `json:"algorithm"`
	PublicKeyID string `json:"publicKeyId"`
	Value       string `json:"value"`
}

type Entrypoint struct {
	Command      string   `json:"command"`
	Args         []string `json:"args"`
	RuntimeCheck []string `json:"runtimeCheck,omitempty"`
}

type NetworkPermission struct {
	Allowed bool `json:"allowed"`
}

type FilesPermission struct {
	Read  []string `json:"read"`
	Write []string `json:"write"`
}

type LLMCallsPermission struct {
	Allowed       bool    `json:"allowed"`
	MaxUSDPerCall float64 `json:"maxUsdPerCall"`
}

type Permissions struct {
	Network     NetworkPermission  `json:"network"`
	Files       FilesPermission    `json:"files"`
	LLMCalls    LLMCallsPermission `json:"llmCalls"`
	DataClasses []string           `json:"dataClasses"`
	Events      []string           `json:"events"`
}

// Normalize ensures nil slices become non-nil empty slices for contract JSON serialization.
func (p *Permissions) Normalize() {
	if p.Files.Read == nil {
		p.Files.Read = []string{}
	}
	if p.Files.Write == nil {
		p.Files.Write = []string{}
	}
	if p.DataClasses == nil {
		p.DataClasses = []string{}
	}
	if p.Events == nil {
		p.Events = []string{}
	}
}

type RuleManifest struct {
	ID                   string `json:"id"`
	Title                string `json:"title"`
	DefaultSeverity      string `json:"defaultSeverity"`
	DefaultEvidenceLevel string `json:"defaultEvidenceLevel"`
}

type Manifest struct {
	Schema          string           `json:"$schema,omitempty"`
	APIVersion      int              `json:"apiVersion"`
	ID              string           `json:"id"`
	Name            string           `json:"name"`
	Version         string           `json:"version"`
	Description     string           `json:"description"`
	License         string           `json:"license,omitempty"`
	Homepage        string           `json:"homepage,omitempty"`
	Publisher       *string          `json:"publisher"`
	Signature       *PluginSignature `json:"signature"`
	Entrypoint      Entrypoint       `json:"entrypoint"`
	ExtensionPoints []string         `json:"extensionPoints"`
	Permissions     Permissions      `json:"permissions"`
	Rules           []RuleManifest   `json:"rules,omitempty"`
}

// Normalize ensures non-nil slices on Manifest before JSON marshaling.
func (m *Manifest) Normalize() {
	if m.Entrypoint.Args == nil {
		m.Entrypoint.Args = []string{}
	}
	if m.ExtensionPoints == nil {
		m.ExtensionPoints = []string{}
	}
	m.Permissions.Normalize()
}

type ScanFinding struct {
	Severity string `json:"severity"` // block | warn | info
	Rule     string `json:"rule"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Message  string `json:"message"`
}

type ScanReport struct {
	Verdict              string        `json:"verdict"` // pass | warn | block
	TreeSHA256           string        `json:"treeSha256"`
	Findings             []ScanFinding `json:"findings"`
	RequestedPermissions Permissions   `json:"requestedPermissions"`
	Manifest             Manifest      `json:"manifest"`
}

// CatalogEntry represents a commit-pinned plugin catalog entry (F-41, 04-plugin-api.md §7.2).
type CatalogEntry struct {
	ID                   string           `json:"id"`
	Name                 string           `json:"name"`
	Version              string           `json:"version,omitempty"`
	Description          string           `json:"description"`
	RepoURL              string           `json:"repoUrl"`
	CommitSHA            string           `json:"commitSha"`
	LocalPath            string           `json:"localPath,omitempty"`
	APIVersion           int              `json:"apiVersion"`
	ExtensionPoints      []string         `json:"extensionPoints"`
	RequestedPermissions Permissions      `json:"requestedPermissions"`
	Publisher            *string          `json:"publisher"`
	Signature            *PluginSignature `json:"signature"`
}

// GitCloner clones a commit-pinned git repository at an exact 40-hex commit SHA into destDir (F-28, D-06).
type GitCloner interface {
	CloneAtCommit(ctx context.Context, repoURL, commitSHA, destDir string) error
}

// --- LSP Diagnostic, Candidate Fix & Declarative UI Card Types ---

type LSPPosition struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type LSPRange struct {
	Start LSPPosition `json:"start"`
	End   LSPPosition `json:"end"`
}

type TextEdit struct {
	File    string   `json:"file"`
	Range   LSPRange `json:"range"`
	NewText string   `json:"newText"`
}

type FixSecurityFinding struct {
	Severity string `json:"severity"` // high | medium | low
	Rule     string `json:"rule"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Detail   string `json:"detail"`
}

type CandidateFix struct {
	Title            string               `json:"title"`
	Rationale        string               `json:"rationale"`
	Edits            []TextEdit           `json:"edits"`
	SecurityFindings []FixSecurityFinding `json:"securityFindings,omitempty"`
}

type DiagnosticCitation struct {
	Uncited    bool   `json:"uncited,omitempty"`
	EntryHash  string `json:"entryHash,omitempty"`
	Layer      string `json:"layer,omitempty"`
	SourceURL  string `json:"sourceUrl,omitempty"`
	QuotedSpan string `json:"quotedSpan,omitempty"`
}

type DiagnosticEvidence struct {
	Level         string   `json:"level"` // guide-only | one-experiment | reproduced
	ExperimentIDs []string `json:"experimentIds"`
}

type DiagnosticData struct {
	Citation       *DiagnosticCitation `json:"citation,omitempty"`
	Evidence       *DiagnosticEvidence `json:"evidence,omitempty"`
	CandidateFixes []CandidateFix      `json:"candidateFixes,omitempty"`
}

type Diagnostic struct {
	File     string          `json:"file"`
	Range    LSPRange        `json:"range"`
	Severity int             `json:"severity"` // 1 Error | 2 Warning | 3 Info | 4 Hint
	Code     string          `json:"code"`
	Source   string          `json:"source"`
	Message  string          `json:"message"`
	Data     *DiagnosticData `json:"data,omitempty"`
}

type KVEntry struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type UICard struct {
	Kind     string     `json:"kind"` // callout | metric-table | key-value | markdown-sanitized
	Title    string     `json:"title"`
	Severity string     `json:"severity,omitempty"`
	Body     string     `json:"body,omitempty"`
	Columns  []string   `json:"columns,omitempty"`
	Rows     [][]string `json:"rows,omitempty"`
	Entries  []KVEntry  `json:"entries,omitempty"`
}

// --- Narrow Consumer LLM Interface (F-32: ZERO import of internal/runners) ---

type LLMMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type LLMRequest struct {
	Provider  string       `json:"provider"`
	Model     string       `json:"model"`
	Effort    string       `json:"effort,omitempty"`
	Messages  []LLMMessage `json:"messages"`
	MaxTokens int          `json:"maxTokens,omitempty"`
}

type LLMResponse struct {
	Text      string  `json:"text"`
	Model     string  `json:"model"`
	TokensIn  int     `json:"tokensIn"`
	TokensOut int     `json:"tokensOut"`
	CostUSD   float64 `json:"costUsd"`
}

// LLMCompleter is the narrow zero-tool direct completion boundary injected by api/cmd.
type LLMCompleter interface {
	Complete(ctx context.Context, req LLMRequest) (LLMResponse, error)
}

// --- Progress & Logging Sinks ---

type ProgressUpdate struct {
	PluginID   string   `json:"pluginId"`
	Token      string   `json:"token"`
	Message    string   `json:"message"`
	Percentage *float64 `json:"percentage,omitempty"`
	SpentUSD   *float64 `json:"spentUsd,omitempty"`
}

type ProgressSink func(ProgressUpdate)
type LogSink func(pluginID, level, message string, fields map[string]any)

// --- Extension Point RPC Contracts (04-plugin-api.md §5) ---

type InitializeParams struct {
	APIVersion         int         `json:"apiVersion"`
	PluginID           string      `json:"pluginId"`
	DataClass          string      `json:"dataClass"`
	GrantedPermissions Permissions `json:"grantedPermissions"`
}

type InitializeResult struct {
	Name            string         `json:"name"`
	Version         string         `json:"version"`
	Capabilities    map[string]any `json:"capabilities,omitempty"`
	ExtensionPoints []string       `json:"extensionPoints"`
}

type PromptFile struct {
	Path       string `json:"path"`
	Text       string `json:"text"`
	LanguageID string `json:"languageId,omitempty"`
}

type LinterCheckParams struct {
	ProjectID   string       `json:"projectId"`
	VersionID   string       `json:"versionId"`
	Files       []PromptFile `json:"files"`
	TargetModel string       `json:"targetModel,omitempty"`
	ChangeUnits []any        `json:"changeUnits,omitempty"`
}

type LinterCheckResult struct {
	Diagnostics []Diagnostic `json:"diagnostics"`
	UICards     []UICard     `json:"uiCards,omitempty"`
}

type FormatterParams struct {
	VersionID string         `json:"versionId"`
	Files     []PromptFile   `json:"files"`
	Options   map[string]any `json:"options,omitempty"`
}

type FormatterResult struct {
	Edits            []TextEdit           `json:"edits"`
	Summary          string               `json:"summary"`
	SecurityFindings []FixSecurityFinding `json:"securityFindings,omitempty"`
}

type ReviewerFile struct {
	Path     string `json:"path"`
	BlobHash string `json:"blobHash"`
}

type GuideEntryInput struct {
	Hash      string `json:"hash"`
	Layer     string `json:"layer"`
	SourceURL string `json:"sourceUrl"`
	Text      string `json:"text"`
}

type GuideSetInput struct {
	ID          string            `json:"id"`
	TargetModel string            `json:"targetModel"`
	Entries     []GuideEntryInput `json:"entries"`
}

type ReviewerParams struct {
	VersionID     string         `json:"versionId"`
	Files         []ReviewerFile `json:"files"`
	GuideSet      GuideSetInput  `json:"guideSet"`
	ReviewerModel string         `json:"reviewerModel"`
	Effort        string         `json:"effort"`
}

type ReviewerResult struct {
	Diagnostics []Diagnostic `json:"diagnostics"`
	Summary     string       `json:"summary"`
	CostUSD     float64      `json:"costUsd"`
	UICards     []UICard     `json:"uiCards,omitempty"`
}

type SnippetItem struct {
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Prefix       string   `json:"prefix"`
	Description  string   `json:"description"`
	Tags         []string `json:"tags"`
	TargetModels []string `json:"targetModels"`
	Body         string   `json:"body"`
}

type SnippetListResult struct {
	Snippets []SnippetItem `json:"snippets"`
}

type SnippetExpandParams struct {
	SnippetID string            `json:"snippetId"`
	Variables map[string]string `json:"variables"`
}

type SnippetExpandResult struct {
	Text string `json:"text"`
}

type GuidePackExportParams struct {
	Since *string `json:"since"`
}

type GuidePackEntry struct {
	Layer     string `json:"layer"`
	Title     string `json:"title"`
	SourceURL string `json:"sourceUrl"`
	FetchedAt string `json:"fetchedAt"`
	Quote     string `json:"quote"`
	Text      string `json:"text"`
	Hash      string `json:"hash,omitempty"`
}

type GuidePackExportResult struct {
	PackVersion string           `json:"packVersion"`
	Entries     []GuidePackEntry `json:"entries"`
}

type WrittenFileRef struct {
	Path string `json:"path"`
	Blob string `json:"blob"`
}

// GraderArtifacts exposes ONLY cleaned artifacts (reply, cleanedTrace, writtenFiles) — NEVER raw trace/stderr/loaded_list (D-10a, F-32).
type GraderArtifacts struct {
	ReplyBlob        string           `json:"replyBlob"`
	CleanedTraceBlob string           `json:"cleanedTraceBlob"`
	WrittenFiles     []WrittenFileRef `json:"writtenFiles"`
}

type GraderParams struct {
	RunID           string          `json:"runId"`
	CaseID          string          `json:"caseId"`
	GraderConfig    map[string]any  `json:"graderConfig"`
	Artifacts       GraderArtifacts `json:"artifacts"`
	BehaviourEvents []any           `json:"behaviourEvents"`
}

type GraderResult struct {
	Result      string         `json:"result"` // pass | fail | error
	Reason      string         `json:"reason"`
	Metrics     map[string]any `json:"metrics,omitempty"`
	JudgeModel  *string        `json:"judgeModel,omitempty"`
	JudgeEffort *string        `json:"judgeEffort,omitempty"`
	UICards     []UICard       `json:"uiCards,omitempty"`
}

type LensRunRef struct {
	RunID            string `json:"runId"`
	Arm              string `json:"arm"`
	CaseID           string `json:"caseId"`
	Status           string `json:"status"`
	EnvFailureReason string `json:"envFailureReason,omitempty"`
	CleanedTraceBlob string `json:"cleanedTraceBlob"`
}

type LensClaim struct {
	Text      string   `json:"text"`
	CitedRuns []string `json:"citedRuns"`
}

type LensParams struct {
	ExperimentID  string       `json:"experimentId"`
	LensName      string       `json:"lensName"`
	LensVersion   string       `json:"lensVersion"`
	AnalyserModel string       `json:"analyserModel"`
	Effort        string       `json:"effort"`
	ChangeUnits   []any        `json:"changeUnits"`
	Verdicts      []any        `json:"verdicts"`
	RunRefs       []LensRunRef `json:"runRefs"`
}

type LensResult struct {
	Summary        string          `json:"summary"`
	Output         json.RawMessage `json:"output"`
	Claims         []LensClaim     `json:"claims"`
	SuggestedEdits []CandidateFix  `json:"suggestedEdits"`
	CostUSD        float64         `json:"costUsd"`
	UICards        []UICard        `json:"uiCards,omitempty"`
}

type StoragePushParams struct {
	ArchivePath        string `json:"archivePath"`
	ManifestHash       string `json:"manifestHash"`
	Incremental        bool   `json:"incremental"`
	IsEncryptedArchive bool   `json:"-"` // host-only D-10b verification flag (must be true for push)
}

type StoragePushResult struct {
	RemoteRef        string `json:"remoteRef"`
	BytesTransferred int64  `json:"bytesTransferred"`
}

type StoragePullParams struct {
	RemoteRef string `json:"remoteRef"`
	DestPath  string `json:"destPath"`
}

type StoragePullResult struct {
	ManifestHash  string `json:"manifestHash"`
	BytesVerified bool   `json:"bytesVerified"`
}

type StorageSnapshot struct {
	RemoteRef    string `json:"remoteRef"`
	CreatedAt    string `json:"createdAt"`
	ManifestHash string `json:"manifestHash"`
	SizeBytes    int64  `json:"sizeBytes"`
}

type StorageListResult struct {
	Snapshots []StorageSnapshot `json:"snapshots"`
}

type RedactorParams struct {
	ContentType string `json:"contentType"`
	Text        string `json:"text,omitempty"`
	BlobHash    string `json:"blobHash,omitempty"`
}

type RedactorResult struct {
	RedactedText string `json:"redactedText"`
	Replacements int    `json:"replacements"`
	RulesVersion string `json:"rulesVersion"`
}

// ThemeTokensResult is the JSON-RPC payload returned by theme/getTokens (F-50).
type ThemeTokensResult struct {
	ThemeID         string            `json:"themeId"`
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	Author          string            `json:"author,omitempty"`
	Version         string            `json:"version,omitempty"`
	Appearance      string            `json:"appearance"` // "both" | "light" | "dark"
	PreviewSwatches []string          `json:"previewSwatches"`
	LightTokens     map[string]string `json:"lightTokens"`
	DarkTokens      map[string]string `json:"darkTokens"`
}

// --- Event Payloads (F-31, 04-plugin-api.md §4.2) ---

type PromptChangedEventPayload struct {
	ProjectID     string `json:"projectId"`
	BaseVersionID string `json:"baseVersionId"`
	File          string `json:"file"`
	Text          string `json:"text"`
}

type PromptSavedEventPayload struct {
	ProjectID    string `json:"projectId"`
	VersionID    string `json:"versionId"`
	ParentID     string `json:"parentId"`
	Kind         string `json:"kind"`
	ManifestBlob string `json:"manifestBlob"`
}

type ExperimentBeforeEventPayload struct {
	ExperimentID  string   `json:"experimentId"`
	ProjectID     string   `json:"projectId"`
	ChangeID      string   `json:"changeId"`
	EnvironmentID string   `json:"environmentId"`
	CaseIDs       []string `json:"caseIds"`
	RunsPerCase   int      `json:"runsPerCase"`
	CostCap       float64  `json:"costCap"`
}

// RunCompletedEventPayload exposes ONLY cleaned artifacts (F-32, D-10a) — NEVER raw trace, stderr, or loaded_list.
type RunCompletedEventPayload struct {
	RunID               string           `json:"runId"`
	ExperimentID        string           `json:"experimentId"`
	CaseID              string           `json:"caseId"`
	Arm                 string           `json:"arm"`
	Status              string           `json:"status"`
	ReplyBlob           string           `json:"replyBlob"`
	CleanedTraceBlob    string           `json:"cleanedTraceBlob"`
	WrittenFiles        []WrittenFileRef `json:"writtenFiles"`
	BehaviourEventCount int              `json:"behaviourEventCount"`
}

type ExperimentCompletedEventPayload struct {
	ExperimentID   string         `json:"experimentId"`
	Status         string         `json:"status"`
	VerdictSummary map[string]any `json:"verdictSummary"`
	TotalCostUSD   float64        `json:"totalCostUsd"`
}

type AnalysisCompletedEventPayload struct {
	AnalysisID   string   `json:"analysisId"`
	ExperimentID string   `json:"experimentId"`
	Lens         string   `json:"lens"`
	LensVersion  string   `json:"lensVersion"`
	ClaimIDs     []string `json:"claimIds"`
}

type BackupScheduledEventPayload struct {
	BackupID     string `json:"backupId"`
	Target       string `json:"target"`
	ArchivePath  string `json:"archivePath"`
	ManifestHash string `json:"manifestHash"`
}

// EventDispatchResult summarizes the delivery outcome for one plugin during BroadcastEvent.
type EventDispatchResult struct {
	InstallID string
	PluginID  string
	Delivered bool
	Redacted  bool
	Skipped   bool
	Err       error
}

// LLMCallContext provides host-side D-10a context for active plugin requests permitted to call host/requestLlmCall.
type LLMCallContext struct {
	RunProvider            string
	RunAuthMode            string
	AuthorConfirmedConsent bool
	TriggeredByEvent       bool
}

// ProcessInfo exposes live binding metadata for diagnostics and conformance tests.
type ProcessInfo struct {
	InstallID string
	PluginID  string
	PID       int
	DataClass store.DataClass
	DataDir   string
}

// PluginInvoker is the narrow cross-package boundary consumed by engine, grade, review, analyse, backup, and api.
type PluginInvoker interface {
	InvokeLinter(ctx context.Context, installID string, dataClass store.DataClass, params LinterCheckParams) (LinterCheckResult, error)
	InvokeFormatter(ctx context.Context, installID string, dataClass store.DataClass, params FormatterParams) (FormatterResult, error)
	InvokeReviewer(ctx context.Context, installID string, dataClass store.DataClass, params ReviewerParams, llmCtx ...LLMCallContext) (ReviewerResult, error)
	InvokeSnippetList(ctx context.Context, installID string, dataClass store.DataClass) (SnippetListResult, error)
	InvokeSnippetExpand(ctx context.Context, installID string, dataClass store.DataClass, params SnippetExpandParams) (SnippetExpandResult, error)
	InvokeGuidePack(ctx context.Context, installID string, dataClass store.DataClass, params GuidePackExportParams) (GuidePackExportResult, error)
	InvokeGrader(ctx context.Context, installID string, dataClass store.DataClass, params GraderParams, llmCtx ...LLMCallContext) (GraderResult, error)
	InvokeLens(ctx context.Context, installID string, dataClass store.DataClass, params LensParams, llmCtx ...LLMCallContext) (LensResult, error)
	InvokeStoragePush(ctx context.Context, installID string, dataClass store.DataClass, params StoragePushParams, consentConfirmed bool) (StoragePushResult, error)
	InvokeStoragePull(ctx context.Context, installID string, dataClass store.DataClass, params StoragePullParams) (StoragePullResult, error)
	InvokeStorageList(ctx context.Context, installID string, dataClass store.DataClass) (StorageListResult, error)
	InvokeRedactor(ctx context.Context, installID string, params RedactorParams) (RedactorResult, error)
	BroadcastEvent(ctx context.Context, eventName string, dataClass store.DataClass, payload any) ([]EventDispatchResult, error)
}

// ThemePluginInvoker is the narrow boundary for invoking theme/getTokens on a theme plugin host (F-50).
type ThemePluginInvoker interface {
	InvokeThemeGetTokens(ctx context.Context, installID string) (ThemeTokensResult, error)
}
