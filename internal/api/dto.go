// Package api implements the hardened 127.0.0.1 local HTTP REST and WebSocket server
// (N-03, N-10, D-11, D-18, RT-01..RT-03) and mounts the embedded local Web UI workbench.
package api

import (
	"encoding/json"

	"github.com/0xmhha/zoorompt/internal/analyse"
	"github.com/0xmhha/zoorompt/internal/diff"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/store"
)

// Canonical wire error codes matching api/schema/contract.json ErrorCode enum.
const (
	CodeValidationError              = "VALIDATION_ERROR"
	CodeCriteriaRequired             = "CRITERIA_REQUIRED"
	CodePrivatePathRefused           = "PRIVATE_PATH_REFUSED"
	CodeUnpinnedGitURL               = "UNPINNED_GIT_URL"
	CodeReservedContentType          = "RESERVED_CONTENT_TYPE"
	CodeAuthRequired                 = "AUTH_REQUIRED"
	CodeAuthCodeInvalid              = "AUTH_CODE_INVALID"
	CodeAuthTokenInvalid             = "AUTH_TOKEN_INVALID"
	CodeForbiddenHost                = "FORBIDDEN_HOST"
	CodeForbiddenOrigin              = "FORBIDDEN_ORIGIN"
	CodeForbiddenFetchSite           = "FORBIDDEN_FETCH_SITE"
	CodeEgressDenied                 = "EGRESS_DENIED"
	CodeRedactionFailed              = "REDACTION_FAILED"
	CodePluginIntegrityFailed        = "PLUGIN_INTEGRITY_FAILED"
	CodeShareableOnlyRequired        = "SHAREABLE_ONLY_REQUIRED"
	CodeRLSDisabled                  = "RLS_DISABLED"
	CodeSecretDetected               = "SECRET_DETECTED"
	CodeLoopbackBypassDenied         = "LOOPBACK_BYPASS_DENIED"
	CodeCaptureProxyForbidden        = "CAPTURE_PROXY_FORBIDDEN"
	CodeNotFound                     = "NOT_FOUND"
	CodeClassElevationConfirmReq     = "CLASS_ELEVATION_CONFIRM_REQUIRED"
	CodeRemoteBackupConsentReq       = "REMOTE_BACKUP_CONSENT_REQUIRED"
	CodeAPIKeyRequiredForControlled  = "API_KEY_REQUIRED_FOR_CONTROLLED"
	CodeCostCapPaused                = "COST_CAP_PAUSED"
	CodeConsentRequired              = "CONSENT_REQUIRED"
	CodeRateLimitExceeded            = "RATE_LIMIT_EXCEEDED"
	CodeInternalError                = "INTERNAL_ERROR"
)

// ============================================================================
// 1. ErrorEnvelope (api/schema/fixtures/error_envelope.json)
// ============================================================================

type ErrorDetailDTO struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Details   map[string]any `json:"details,omitempty"`
	RequestID string         `json:"requestId"`
}

type ErrorEnvelope struct {
	Error ErrorDetailDTO `json:"error"`
}

// ============================================================================
// 2. Auth & Health (auth_exchange.json, health.json)
// ============================================================================

type CapabilitiesDTO struct {
	RedactorInstalled    bool `json:"redactorInstalled"`
	LocalModelsAvailable bool `json:"localModelsAvailable"`
	KeychainAvailable    bool `json:"keychainAvailable"`
	OfflineMode          bool `json:"offlineMode"`
}

type AuthExchangeRequestDTO struct {
	Code string `json:"code"`
}

type AuthExchangeResponse struct {
	Authenticated     bool            `json:"authenticated"`
	WSTicket          string          `json:"wsTicket"`
	WSTicketExpiresAt string          `json:"wsTicketExpiresAt"`
	ServerVersion     string          `json:"serverVersion"`
	Capabilities      CapabilitiesDTO `json:"capabilities"`
}

type WSTicketResponse struct {
	WSTicket          string `json:"wsTicket"`
	WSTicketExpiresAt string `json:"wsTicketExpiresAt"`
}

type DoctorCheckDTO struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Status      string `json:"status"` // "pass" | "warn" | "fail"
	Message     string `json:"message"`
	Remediation string `json:"remediation,omitempty"`
}

type HealthResponse struct {
	OK           bool             `json:"ok"`
	Version      string           `json:"version"`
	OS           string           `json:"os"`
	Arch         string           `json:"arch"`
	Capabilities CapabilitiesDTO  `json:"capabilities"`
	DoctorChecks []DoctorCheckDTO `json:"doctorChecks"`
}

// ============================================================================
// 3. Projects & Immutable Prompt Versions
// ============================================================================

type ProjectDTO struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	DataClass string `json:"dataClass"`
	CreatedAt string `json:"createdAt"`
}

type VersionLineageDTO struct {
	ID              string  `json:"id"`
	ProjectID       string  `json:"projectId"`
	VersionID       string  `json:"versionId"`
	ParentVersionID *string `json:"parentVersionId"`
	Label           string  `json:"label"`
	OriginKind      string  `json:"originKind"`
	OriginID        string  `json:"originId"`
	CreatedAt       string  `json:"createdAt"`
}

type VersionFloorDTO struct {
	VersionID  string `json:"versionId"`
	SourceKind string `json:"sourceKind"`
	SourceID   string `json:"sourceId"`
	DataClass  string `json:"dataClass"`
	AddedAt    string `json:"addedAt"`
}

type VersionFileDTO struct {
	Path      string `json:"path"`
	Mode      string `json:"mode"`
	BlobHash  string `json:"blobHash"`
	SizeBytes int64  `json:"sizeBytes"`
	Content   string `json:"content,omitempty"`
}

type VersionDTO struct {
	ID                 string              `json:"id"`
	Kind               string              `json:"kind"`
	ManifestBlob       string              `json:"manifestBlob"`
	EffectiveDataClass string              `json:"effectiveDataClass"`
	Lineage            []VersionLineageDTO `json:"lineage"`
	Floors             []VersionFloorDTO   `json:"floors"`
	Files              []VersionFileDTO    `json:"files,omitempty"`
	CreatedAt          string              `json:"createdAt"`
}

// ============================================================================
// 4. Change Units & Synchronized Diff Bundle (synced_diff_bundle.json)
// ============================================================================

type ChangeUnitDTO struct {
	Seq          int     `json:"seq"`
	File         string  `json:"file"`
	Kind         string  `json:"kind"`
	Scope        string  `json:"scope"`
	BlockKind    string  `json:"blockKind,omitempty"`
	Lang         string  `json:"lang,omitempty"`
	ChangedWords *int    `json:"changedWords,omitempty"`
	ARange       string  `json:"aRange"`
	BRange       string  `json:"bRange"`
	AText        *string `json:"aText"`
	BText        *string `json:"bText"`
	ATextHash    string  `json:"aTextHash"`
	BTextHash    string  `json:"bTextHash"`
}

type DiffLineDTO struct {
	Op   string `json:"op"` // "context" | "add" | "remove"
	Text string `json:"text"`
}

type DiffHunkDTO struct {
	AStart int           `json:"aStart"`
	ALines int           `json:"aLines"`
	BStart int           `json:"bStart"`
	BLines int           `json:"bLines"`
	Lines  []DiffLineDTO `json:"lines"`
}

type FileDiffDTO struct {
	Path      string        `json:"path"`
	Status    string        `json:"status"` // "added" | "removed" | "modified" | "unchanged"
	ABlobHash string        `json:"aBlobHash"`
	BBlobHash string        `json:"bBlobHash"`
	AContent  *string       `json:"aContent"`
	BContent  *string       `json:"bContent"`
	Hunks     []DiffHunkDTO `json:"hunks"`
}

type TextDiffDTO struct {
	ARunID string        `json:"aRunId"`
	BRunID string        `json:"bRunId"`
	AText  string        `json:"aText"`
	BText  string        `json:"bText"`
	Hunks  []DiffHunkDTO `json:"hunks"`
}

type ContextSegmentDTO struct {
	Kind       string `json:"kind"`
	SourcePath string `json:"sourcePath"`
	Cached     *bool  `json:"cached,omitempty"`
	BlockCount *int   `json:"blockCount,omitempty"`
	ToolCount  *int   `json:"toolCount,omitempty"`
	Role       string `json:"role,omitempty"`
	SkillName  string `json:"skillName,omitempty"`
	Bytes      int    `json:"bytes"`
	EstTokens  int    `json:"estTokens"`
}

type ContextSegmentDeltaDTO struct {
	Kind           string `json:"kind"`
	ABytes         int    `json:"aBytes"`
	BBytes         int    `json:"bBytes"`
	DeltaBytes     int    `json:"deltaBytes"`
	AEstTokens     int    `json:"aEstTokens"`
	BEstTokens     int    `json:"bEstTokens"`
	DeltaEstTokens int    `json:"deltaEstTokens"`
}

type ContextTurnDeltaDTO struct {
	TurnSeq             int                      `json:"turnSeq"`
	ATokensIn           int                      `json:"aTokensIn"`
	BTokensIn           int                      `json:"bTokensIn"`
	DeltaTokensIn       int                      `json:"deltaTokensIn"`
	ATokensCached       int                      `json:"aTokensCached"`
	BTokensCached       int                      `json:"bTokensCached"`
	DeltaTokensCached   int                      `json:"deltaTokensCached"`
	ATokensOut          int                      `json:"aTokensOut"`
	BTokensOut          int                      `json:"bTokensOut"`
	DeltaTokensOut      int                      `json:"deltaTokensOut"`
	SystemPromptChanged bool                     `json:"systemPromptChanged"`
	ToolsChanged        bool                     `json:"toolsChanged"`
	SegmentDeltas       []ContextSegmentDeltaDTO `json:"segmentDeltas"`
}

type VerdictDTO struct {
	CaseID          string  `json:"caseId"`
	GraderID        string  `json:"graderId"`
	KA              int     `json:"kA"`
	NA              int     `json:"nA"`
	KB              int     `json:"kB"`
	NB              int     `json:"nB"`
	EnvFailures     int     `json:"envFailures"`
	Result          string  `json:"result"`
	FisherP         float64 `json:"fisherP"`
	AdoptionAllowed bool    `json:"adoptionAllowed"`
}

type VerdictDeltaDTO struct {
	Verdicts         []VerdictDTO `json:"verdicts"`
	CostDeltaUSD     float64      `json:"costDeltaUsd"`
	DurationDeltaMS  int64        `json:"durationDeltaMs"`
	TokensInDelta    int64        `json:"tokensInDelta"`
	TokensOutDelta   int64        `json:"tokensOutDelta"`
	ConfoundWarnings []string     `json:"confoundWarnings"`
}

type SyncedDiffBundleDTO struct {
	AVersionID          string                `json:"aVersionId"`
	BVersionID          string                `json:"bVersionId"`
	ExperimentID        string                `json:"experimentId,omitempty"`
	CaseID              string                `json:"caseId,omitempty"`
	Repeat              *int                  `json:"repeat,omitempty"`
	FileDiffs           []FileDiffDTO         `json:"fileDiffs"`
	ChangeUnits         []ChangeUnitDTO       `json:"changeUnits"`
	ReplyDiff           *TextDiffDTO          `json:"replyDiff,omitempty"`
	WrittenFileDiffs    []FileDiffDTO         `json:"writtenFileDiffs"`
	ContextDeltas       []ContextTurnDeltaDTO `json:"contextDeltas"`
	FirstDivergenceStep int                   `json:"firstDivergenceStep"`
	VerdictDelta        *VerdictDeltaDTO      `json:"verdictDelta,omitempty"`
}

// ============================================================================
// 5. Visual Decision Timeline & Context Ledger (timeline_and_context.json)
// ============================================================================

type TraceStepDTO struct {
	StepSeq    int    `json:"stepSeq"`
	TurnSeq    int    `json:"turnSeq"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Summary    string `json:"summary"`
	DetailBlob string `json:"detailBlob"`
	PromptRef  string `json:"promptRef"`
	DurationMS int64  `json:"durationMs"`
	Tokens     int    `json:"tokens"`
	IsError    bool   `json:"isError"`
}

type RunTimelineDTO struct {
	RunID  string         `json:"runId"`
	Status string         `json:"status"`
	Steps  []TraceStepDTO `json:"steps"`
}

type RunContextTurnDTO struct {
	RunID            string              `json:"runId"`
	TurnSeq          int                 `json:"turnSeq"`
	SystemPromptHash string              `json:"systemPromptHash"`
	ToolsHash        string              `json:"toolsHash"`
	MessagesBlob     string              `json:"messagesBlob"`
	Segments         []ContextSegmentDTO `json:"segments"`
	TokensIn         int                 `json:"tokensIn"`
	TokensCached     int                 `json:"tokensCached"`
	TokensOut        int                 `json:"tokensOut"`
	RecordedAt       string              `json:"recordedAt"`
}

type RunContextLedgerDTO struct {
	RunID                string              `json:"runId"`
	ContextCaptureStatus string              `json:"contextCaptureStatus"`
	Turns                []RunContextTurnDTO `json:"turns"`
}

type TimelineAndContextFixture struct {
	Timeline RunTimelineDTO      `json:"timeline"`
	Context  RunContextLedgerDTO `json:"context"`
}

// ============================================================================
// 6. Server-Masked Blind Pairwise Voting (F-13, blind_pair.json)
// STRICT LEAK BARRIER: ZERO arm, versionId, label, shownFirst, or runId fields!
// ============================================================================

type BlindFileDTO struct {
	Path        string `json:"path"`
	ContentType string `json:"contentType"`
	SizeBytes   int64  `json:"sizeBytes"`
	Content     string `json:"content"`
}

type BlindArmViewDTO struct {
	Reply    string         `json:"reply"`
	Files    []BlindFileDTO `json:"files"`
	Timeline []TraceStepDTO `json:"timeline"`
}

type BlindPairDTO struct {
	PairID string          `json:"pairId"`
	CaseID string          `json:"caseId"`
	Left   BlindArmViewDTO `json:"left"`
	Right  BlindArmViewDTO `json:"right"`
}

type BlindVoteRequestDTO struct {
	PairID string `json:"pairId"`
	Choice string `json:"choice"` // "left" | "right" | "tie"
}

// ============================================================================
// 7. Plugins, Install Guard, UI Cards & Rule Evidence
//    (plugin_scan_report.json, rule_evidence.json)
// ============================================================================

type PluginSignatureDTO struct {
	Algorithm   string `json:"algorithm"`
	PublicKeyID string `json:"publicKeyId"`
	Value       string `json:"value"`
}

type PluginEntrypointDTO struct {
	Command      string   `json:"command"`
	Args         []string `json:"args"`
	RuntimeCheck []string `json:"runtimeCheck,omitempty"`
}

type PluginNetworkPermissionDTO struct {
	Allowed bool `json:"allowed"`
}

type PluginFilesPermissionDTO struct {
	Read  []string `json:"read"`
	Write []string `json:"write"`
}

type PluginLLMCallsPermissionDTO struct {
	Allowed       bool    `json:"allowed"`
	MaxUSDPerCall float64 `json:"maxUsdPerCall"`
}

type PluginPermissionsDTO struct {
	Network     PluginNetworkPermissionDTO  `json:"network"`
	Files       PluginFilesPermissionDTO    `json:"files"`
	LLMCalls    PluginLLMCallsPermissionDTO `json:"llmCalls"`
	DataClasses []string                    `json:"dataClasses"`
	Events      []string                    `json:"events"`
}

type PluginRuleManifestDTO struct {
	ID                   string `json:"id"`
	Title                string `json:"title"`
	DefaultSeverity      string `json:"defaultSeverity"`
	DefaultEvidenceLevel string `json:"defaultEvidenceLevel"`
}

type PluginManifestDTO struct {
	Schema          string                  `json:"$schema,omitempty"`
	APIVersion      int                     `json:"apiVersion"`
	ID              string                  `json:"id"`
	Name            string                  `json:"name"`
	Version         string                  `json:"version"`
	Description     string                  `json:"description"`
	License         string                  `json:"license,omitempty"`
	Homepage        string                  `json:"homepage,omitempty"`
	Publisher       *string                 `json:"publisher"`
	Signature       *PluginSignatureDTO     `json:"signature"`
	Entrypoint      PluginEntrypointDTO     `json:"entrypoint"`
	ExtensionPoints []string                `json:"extensionPoints"`
	Permissions     PluginPermissionsDTO    `json:"permissions"`
	Rules           []PluginRuleManifestDTO `json:"rules,omitempty"`
}

type PluginScanFindingDTO struct {
	Severity string `json:"severity"`
	Rule     string `json:"rule"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Message  string `json:"message"`
}

type PluginScanReportDTO struct {
	Verdict              string                 `json:"verdict"`
	TreeSHA256           string                 `json:"treeSha256"`
	Findings             []PluginScanFindingDTO `json:"findings"`
	RequestedPermissions PluginPermissionsDTO   `json:"requestedPermissions"`
	Manifest             PluginManifestDTO      `json:"manifest"`
}

type KVEntryDTO struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

type UICardDTO struct {
	Kind     string       `json:"kind"`
	Title    string       `json:"title"`
	Severity string       `json:"severity,omitempty"`
	Body     string       `json:"body,omitempty"`
	Columns  []string     `json:"columns,omitempty"`
	Rows     [][]string   `json:"rows,omitempty"`
	Entries  []KVEntryDTO `json:"entries,omitempty"`
}

type RuleEvidenceLinkDTO = analyse.RuleEvidenceLink
type RuleEvidenceSummaryDTO = analyse.RuleEvidenceSummary

// ============================================================================
// 8. LSP Diagnostics & Security-Scanned Candidate Fixes
// ============================================================================

type LSPPositionDTO struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

type LSPRangeDTO struct {
	Start LSPPositionDTO `json:"start"`
	End   LSPPositionDTO `json:"end"`
}

type TextEditDTO struct {
	File    string      `json:"file"`
	Range   LSPRangeDTO `json:"range"`
	NewText string      `json:"newText"`
}

type FixSecurityFindingDTO struct {
	Severity string `json:"severity"`
	Rule     string `json:"rule"`
	File     string `json:"file"`
	Line     int    `json:"line"`
	Detail   string `json:"detail"`
}

type CandidateFixDTO struct {
	Title            string                  `json:"title"`
	Rationale        string                  `json:"rationale"`
	Edits            []TextEditDTO           `json:"edits"`
	SecurityFindings []FixSecurityFindingDTO `json:"securityFindings"`
}

type DiagnosticCitationDTO struct {
	Uncited    *bool  `json:"uncited,omitempty"`
	EntryHash  string `json:"entryHash,omitempty"`
	Layer      string `json:"layer,omitempty"`
	SourceURL  string `json:"sourceUrl,omitempty"`
	QuotedSpan string `json:"quotedSpan,omitempty"`
}

type DiagnosticEvidenceDTO struct {
	Level         string   `json:"level"`
	ExperimentIDs []string `json:"experimentIds"`
}

type DiagnosticDataDTO struct {
	Citation       *DiagnosticCitationDTO `json:"citation,omitempty"`
	Evidence       *DiagnosticEvidenceDTO `json:"evidence,omitempty"`
	CandidateFixes []CandidateFixDTO      `json:"candidateFixes,omitempty"`
}

type DiagnosticDTO struct {
	File     string             `json:"file"`
	Range    LSPRangeDTO        `json:"range"`
	Severity int                `json:"severity"`
	Code     string             `json:"code"`
	Source   string             `json:"source"`
	Message  string             `json:"message"`
	Data     *DiagnosticDataDTO `json:"data,omitempty"`
}

// ============================================================================
// 9. Unified WebSocket Event Envelopes (ws_events.json — ALL 12 server events)
// ============================================================================

type ContextSegmentSummaryDTO struct {
	Kind      string `json:"kind"`
	Bytes     int    `json:"bytes"`
	EstTokens int    `json:"estTokens"`
}

type GraderSummaryDTO struct {
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Errored int `json:"errored"`
}

type WSAuthOkPayload struct {
	SessionID string `json:"sessionId"`
}

type WSResyncRequiredPayload struct {
	Reason             string `json:"reason"`
	OldestAvailableSeq int64  `json:"oldestAvailableSeq"`
	LatestSeq          int64  `json:"latestSeq"`
}

type WSExperimentStatusPayload struct {
	ExperimentID  string  `json:"experimentId"`
	Status        string  `json:"status"`
	Reason        string  `json:"reason"`
	CompletedRuns int     `json:"completedRuns"`
	TotalRuns     int     `json:"totalRuns"`
	SpentUSD      float64 `json:"spentUsd"`
	CostCap       float64 `json:"costCap"`
}

type WSRunContextTurnPayload struct {
	RunID          string                     `json:"runId"`
	TurnSeq        int                        `json:"turnSeq"`
	TokensIn       int                        `json:"tokensIn"`
	TokensCached   int                        `json:"tokensCached"`
	TokensOut      int                        `json:"tokensOut"`
	SegmentSummary []ContextSegmentSummaryDTO `json:"segmentSummary"`
}

type WSRunTimelineStepPayload struct {
	RunID        string       `json:"runId"`
	ExperimentID *string      `json:"experimentId,omitempty"`
	Step         TraceStepDTO `json:"step"`
}

type WSRunCompletedPayload struct {
	RunID            string           `json:"runId"`
	Status           string           `json:"status"`
	EnvFailureReason string           `json:"envFailureReason,omitempty"`
	CostUSD          float64          `json:"costUsd"`
	GraderSummary    GraderSummaryDTO `json:"graderSummary"`
}

type WSVerdictUpdatedPayload struct {
	ExperimentID string       `json:"experimentId"`
	Verdicts     []VerdictDTO `json:"verdicts"`
}

type WSPluginProgressPayload struct {
	PluginID   string   `json:"pluginId"`
	Token      string   `json:"token"`
	Message    string   `json:"message"`
	Percentage *float64 `json:"percentage,omitempty"`
	SpentUSD   *float64 `json:"spentUsd,omitempty"`
}

type WSPluginDiagnosticsPayload struct {
	ProjectID   string          `json:"projectId"`
	File        string          `json:"file"`
	Diagnostics []DiagnosticDTO `json:"diagnostics"`
	UICards     []UICardDTO     `json:"uiCards"`
}

type WSSecurityAlertPayload struct {
	Code     string `json:"code"`
	PluginID string `json:"pluginId,omitempty"`
	Message  string `json:"message"`
	AuditSeq int64  `json:"auditSeq"`
}

type WSBackupProgressPayload struct {
	JobID    string `json:"jobId"`
	Phase    string `json:"phase"`
	Verified *bool  `json:"verified,omitempty"`
	Error    string `json:"error,omitempty"`
}

type WSSyncProgressPayload struct {
	JobID    string `json:"jobId"`
	Phase    string `json:"phase"`
	Verified *bool  `json:"verified,omitempty"`
	Error    string `json:"error,omitempty"`
}

// WSEventEnvelope is the single unified server-to-client WebSocket wire envelope (D-11, M-09).
type WSEventEnvelope struct {
	Type    string          `json:"type"`
	Seq     int64           `json:"seq"`
	At      string          `json:"at"`
	Payload json.RawMessage `json:"payload"`
}

// WSClientMessage covers client-to-server control frames ("auth" | "resume").
type WSClientMessage struct {
	Type    string `json:"type"`
	Ticket  string `json:"ticket,omitempty"`
	LastSeq *int64 `json:"lastSeq,omitempty"`
}

// ============================================================================
// 10. Auxiliary Workbench REST DTOs (Aligned with web/src/api/schemas.ts)
// ============================================================================

type PaginatedResponse[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"nextCursor"`
}

type RunnerInfoDTO struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Available    bool     `json:"available"`
	Version      string   `json:"version"`
	AuthModes    []string `json:"authModes"`
	LoopbackOnly bool     `json:"loopbackOnly"`
	Endpoint     string   `json:"endpoint,omitempty"`
}

type SecretStatusItem struct {
	Provider   string `json:"provider"`
	Configured bool   `json:"configured"`
	Storage    string `json:"storage,omitempty"`
}

type SecretsStatusResponse struct {
	Providers []SecretStatusItem `json:"providers"`
}

type AuditEntryDTO struct {
	Seq         int64  `json:"seq"`
	Action      string `json:"action"`
	Destination string `json:"destination"`
	DataClass   string `json:"dataClass"`
	Outcome     string `json:"outcome"`
	Reason      string `json:"reason"`
	CreatedAt   string `json:"createdAt"`
}

type EnvironmentDTO struct {
	ID            string `json:"id"`
	Runner        string `json:"runner"`
	RunnerVersion string `json:"runnerVersion"`
	Mode          string `json:"mode"`
	AuthMode      string `json:"authMode"`
	Model         string `json:"model"`
	Effort        string `json:"effort"`
	Tools         string `json:"tools"`
	SettingsHash  string `json:"settingsHash"`
	AllowListHash string `json:"allowListHash"`
	OS            string `json:"os"`
}

type CaseDTO struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Message    *string `json:"message"`
	ScenarioID *string `json:"scenarioId"`
	CreatedAt  string  `json:"createdAt"`
}

type ScenarioTurnDTO struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ScenarioDTO struct {
	ID        string            `json:"id"`
	Name      string            `json:"name"`
	Turns     []ScenarioTurnDTO `json:"turns"`
	CreatedAt string            `json:"createdAt"`
}

type ExperimentSummaryDTO struct {
	ID            string       `json:"id"`
	ProjectID     string       `json:"projectId"`
	Name          string       `json:"name"`
	AVersionID    string       `json:"aVersionId"`
	BVersionID    string       `json:"bVersionId"`
	Status        string       `json:"status"`
	Runner        string       `json:"runner"`
	Model         string       `json:"model"`
	Repeats       int          `json:"repeats"`
	SpentUSD      float64      `json:"spentUsd"`
	CostCap       float64      `json:"costCap"`
	CompletedRuns int          `json:"completedRuns"`
	TotalRuns     int          `json:"totalRuns"`
	Criteria      string       `json:"criteria"`
	Verdicts      []VerdictDTO `json:"verdicts"`
	CreatedAt     string       `json:"createdAt"`
}

type HistorySearchItemDTO struct {
	ChangeUnitSeq int     `json:"changeUnitSeq"`
	File          string  `json:"file"`
	Kind          string  `json:"kind"`
	Scope         string  `json:"scope"`
	AText         *string `json:"aText"`
	BText         *string `json:"bText"`
	ExperimentID  *string `json:"experimentId"`
	Verdict       *string `json:"verdict"`
	Model         string  `json:"model,omitempty"`
	CreatedAt     string  `json:"createdAt"`
}

type InstalledPluginDTO struct {
	InstallID       string                  `json:"installId"`
	PluginID        string                  `json:"pluginId"`
	Name            string                  `json:"name"`
	Version         string                  `json:"version"`
	CommitSHA       string                  `json:"commitSha"`
	TreeSHA256      string                  `json:"treeSha256"`
	TrustTier       string                  `json:"trustTier"`
	Status          string                  `json:"status"`
	ExtensionPoints []string                `json:"extensionPoints"`
	Permissions     PluginPermissionsDTO    `json:"permissions"`
	Rules           []PluginRuleManifestDTO `json:"rules,omitempty"`
}

type CatalogPluginDTO struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Version         string   `json:"version"`
	Description     string   `json:"description"`
	CommitSHA       string   `json:"commitSha"`
	TrustTier       string   `json:"trustTier"`
	ExtensionPoints []string `json:"extensionPoints"`
}

type ReleaseDTO struct {
	ID          string `json:"id"`
	ProjectID   string `json:"projectId"`
	VersionID   string `json:"versionId"`
	Target      string `json:"target"`
	Tag         string `json:"tag"`
	DataClass   string `json:"dataClass"`
	SmokePassed bool   `json:"smokePassed"`
	UndoCommand string `json:"undoCommand,omitempty"`
	CreatedAt   string `json:"createdAt"`
}

type WorkshopStepDTO struct {
	StepID         string   `json:"stepId"`
	Title          string   `json:"title"`
	Layer          string   `json:"layer"`
	TargetModel    string   `json:"targetModel"`
	Instructions   string   `json:"instructions"`
	StarterPrompt  string   `json:"starterPrompt"`
	VerifiedAnswer string   `json:"verifiedAnswer"`
	ToolsRequested []string `json:"toolsRequested"`
	Status         string   `json:"status"`
}

type WorkshopDTO struct {
	WorkshopID string            `json:"workshopId"`
	Name       string            `json:"name"`
	CommitSHA  string            `json:"commitSha"`
	LayerTags  []string          `json:"layerTags"`
	Steps      []WorkshopStepDTO `json:"steps"`
}

// ============================================================================
// Conversion Helpers (Non-Nil Slice Guarantee & Contract Nullability)
// ============================================================================

func strPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	v := s
	return &v
}

func toTraceStepDTO(s store.TraceStep) TraceStepDTO {
	return TraceStepDTO{
		StepSeq:    s.StepSeq,
		TurnSeq:    s.TurnSeq,
		Kind:       s.Kind,
		Title:      s.Title,
		Summary:    s.Summary,
		DetailBlob: s.DetailBlob,
		PromptRef:  s.PromptRef,
		DurationMS: s.DurationMS,
		Tokens:     s.Tokens,
		IsError:    s.IsError,
	}
}

func toTraceStepDTOs(steps []store.TraceStep) []TraceStepDTO {
	out := make([]TraceStepDTO, 0, len(steps))
	for _, s := range steps {
		out = append(out, toTraceStepDTO(s))
	}
	return out
}

func toDiffHunkDTOs(hunks []diff.DiffHunk) []DiffHunkDTO {
	out := make([]DiffHunkDTO, 0, len(hunks))
	for _, h := range hunks {
		lines := make([]DiffLineDTO, 0, len(h.Lines))
		for _, l := range h.Lines {
			lines = append(lines, DiffLineDTO{Op: l.Op, Text: l.Text})
		}
		out = append(out, DiffHunkDTO{
			AStart: h.AStart,
			ALines: h.ALines,
			BStart: h.BStart,
			BLines: h.BLines,
			Lines:  lines,
		})
	}
	return out
}

func toFileDiffDTOs(diffs []diff.FileDiff) []FileDiffDTO {
	out := make([]FileDiffDTO, 0, len(diffs))
	for _, fd := range diffs {
		out = append(out, FileDiffDTO{
			Path:      fd.Path,
			Status:    fd.Status,
			ABlobHash: fd.ABlobHash,
			BBlobHash: fd.BBlobHash,
			AContent:  fd.AContent,
			BContent:  fd.BContent,
			Hunks:     toDiffHunkDTOs(fd.Hunks),
		})
	}
	return out
}

func toChangeUnitDTOs(units []diff.ChangeUnitResult) []ChangeUnitDTO {
	out := make([]ChangeUnitDTO, 0, len(units))
	for _, u := range units {
		var aText, bText *string
		if u.Kind != diff.ChangeAdd {
			v := u.AText
			aText = &v
		}
		if u.Kind != diff.ChangeRemove {
			v := u.BText
			bText = &v
		}
		var cw *int
		if u.ChangedWords > 0 {
			v := u.ChangedWords
			cw = &v
		}
		out = append(out, ChangeUnitDTO{
			Seq:          u.Seq,
			File:         u.File,
			Kind:         u.Kind,
			Scope:        u.Scope,
			BlockKind:    u.BlockKind,
			Lang:         u.Lang,
			ChangedWords: cw,
			ARange:       u.ARange,
			BRange:       u.BRange,
			AText:        aText,
			BText:        bText,
			ATextHash:    u.ATextHash,
			BTextHash:    u.BTextHash,
		})
	}
	return out
}

func toContextTurnDeltaDTOs(deltas []diff.ContextTurnDelta) []ContextTurnDeltaDTO {
	out := make([]ContextTurnDeltaDTO, 0, len(deltas))
	for _, d := range deltas {
		segs := make([]ContextSegmentDeltaDTO, 0, len(d.SegmentDeltas))
		for _, sd := range d.SegmentDeltas {
			segs = append(segs, ContextSegmentDeltaDTO{
				Kind:           sd.Kind,
				ABytes:         sd.ABytes,
				BBytes:         sd.BBytes,
				DeltaBytes:     sd.DeltaBytes,
				AEstTokens:     sd.AEstTokens,
				BEstTokens:     sd.BEstTokens,
				DeltaEstTokens: sd.DeltaEstTokens,
			})
		}
		out = append(out, ContextTurnDeltaDTO{
			TurnSeq:             d.TurnSeq,
			ATokensIn:           d.ATokensIn,
			BTokensIn:           d.BTokensIn,
			DeltaTokensIn:       d.DeltaTokensIn,
			ATokensCached:       d.ATokensCached,
			BTokensCached:       d.BTokensCached,
			DeltaTokensCached:   d.DeltaTokensCached,
			ATokensOut:          d.ATokensOut,
			BTokensOut:          d.BTokensOut,
			DeltaTokensOut:      d.DeltaTokensOut,
			SystemPromptChanged: d.SystemPromptChanged,
			ToolsChanged:        d.ToolsChanged,
			SegmentDeltas:       segs,
		})
	}
	return out
}

func toPluginPermissionsDTO(p plugins.Permissions) PluginPermissionsDTO {
	read := p.Files.Read
	if read == nil {
		read = []string{}
	}
	write := p.Files.Write
	if write == nil {
		write = []string{}
	}
	dc := p.DataClasses
	if dc == nil {
		dc = []string{}
	}
	ev := p.Events
	if ev == nil {
		ev = []string{}
	}
	return PluginPermissionsDTO{
		Network:  PluginNetworkPermissionDTO{Allowed: p.Network.Allowed},
		Files:    PluginFilesPermissionDTO{Read: read, Write: write},
		LLMCalls: PluginLLMCallsPermissionDTO{Allowed: p.LLMCalls.Allowed, MaxUSDPerCall: p.LLMCalls.MaxUSDPerCall},
		DataClasses: dc,
		Events:      ev,
	}
}

func toPluginManifestDTO(m plugins.Manifest) PluginManifestDTO {
	args := m.Entrypoint.Args
	if args == nil {
		args = []string{}
	}
	ext := m.ExtensionPoints
	if ext == nil {
		ext = []string{}
	}
	var sig *PluginSignatureDTO
	if m.Signature != nil {
		sig = &PluginSignatureDTO{
			Algorithm:   m.Signature.Algorithm,
			PublicKeyID: m.Signature.PublicKeyID,
			Value:       m.Signature.Value,
		}
	}
	var rules []PluginRuleManifestDTO
	if len(m.Rules) > 0 {
		rules = make([]PluginRuleManifestDTO, 0, len(m.Rules))
		for _, r := range m.Rules {
			rules = append(rules, PluginRuleManifestDTO{
				ID:                   r.ID,
				Title:                r.Title,
				DefaultSeverity:      r.DefaultSeverity,
				DefaultEvidenceLevel: r.DefaultEvidenceLevel,
			})
		}
	}
	return PluginManifestDTO{
		Schema:      m.Schema,
		APIVersion:  m.APIVersion,
		ID:          m.ID,
		Name:        m.Name,
		Version:     m.Version,
		Description: m.Description,
		License:     m.License,
		Homepage:    m.Homepage,
		Publisher:   m.Publisher,
		Signature:   sig,
		Entrypoint: PluginEntrypointDTO{
			Command:      m.Entrypoint.Command,
			Args:         args,
			RuntimeCheck: m.Entrypoint.RuntimeCheck,
		},
		ExtensionPoints: ext,
		Permissions:     toPluginPermissionsDTO(m.Permissions),
		Rules:           rules,
	}
}

func toPluginScanReportDTO(r plugins.ScanReport) PluginScanReportDTO {
	findings := make([]PluginScanFindingDTO, 0, len(r.Findings))
	for _, f := range r.Findings {
		findings = append(findings, PluginScanFindingDTO{
			Severity: f.Severity,
			Rule:     f.Rule,
			File:     f.File,
			Line:     f.Line,
			Message:  f.Message,
		})
	}
	return PluginScanReportDTO{
		Verdict:              r.Verdict,
		TreeSHA256:           r.TreeSHA256,
		Findings:             findings,
		RequestedPermissions: toPluginPermissionsDTO(r.RequestedPermissions),
		Manifest:             toPluginManifestDTO(r.Manifest),
	}
}

func toUICardDTOs(cards []plugins.UICard) []UICardDTO {
	out := make([]UICardDTO, 0, len(cards))
	for _, c := range cards {
		var entries []KVEntryDTO
		if len(c.Entries) > 0 {
			entries = make([]KVEntryDTO, 0, len(c.Entries))
			for _, e := range c.Entries {
				entries = append(entries, KVEntryDTO{Key: e.Key, Value: e.Value})
			}
		}
		out = append(out, UICardDTO{
			Kind:     c.Kind,
			Title:    c.Title,
			Severity: c.Severity,
			Body:     c.Body,
			Columns:  c.Columns,
			Rows:     c.Rows,
			Entries:  entries,
		})
	}
	return out
}

func toDiagnosticDTOs(diags []plugins.Diagnostic) []DiagnosticDTO {
	out := make([]DiagnosticDTO, 0, len(diags))
	for _, d := range diags {
		var data *DiagnosticDataDTO
		if d.Data != nil {
			dd := &DiagnosticDataDTO{}
			if d.Data.Citation != nil {
				c := d.Data.Citation
				cit := &DiagnosticCitationDTO{
					EntryHash:  c.EntryHash,
					Layer:      c.Layer,
					SourceURL:  c.SourceURL,
					QuotedSpan: c.QuotedSpan,
				}
				if c.Uncited {
					v := true
					cit.Uncited = &v
				}
				dd.Citation = cit
			}
			if d.Data.Evidence != nil {
				expIDs := d.Data.Evidence.ExperimentIDs
				if expIDs == nil {
					expIDs = []string{}
				}
				dd.Evidence = &DiagnosticEvidenceDTO{
					Level:         d.Data.Evidence.Level,
					ExperimentIDs: expIDs,
				}
			}
			if len(d.Data.CandidateFixes) > 0 {
				fixes := make([]CandidateFixDTO, 0, len(d.Data.CandidateFixes))
				for _, fx := range d.Data.CandidateFixes {
					edits := make([]TextEditDTO, 0, len(fx.Edits))
					for _, e := range fx.Edits {
						edits = append(edits, TextEditDTO{
							File: e.File,
							Range: LSPRangeDTO{
								Start: LSPPositionDTO{Line: e.Range.Start.Line, Character: e.Range.Start.Character},
								End:   LSPPositionDTO{Line: e.Range.End.Line, Character: e.Range.End.Character},
							},
							NewText: e.NewText,
						})
					}
					secFindings := make([]FixSecurityFindingDTO, 0, len(fx.SecurityFindings))
					for _, sf := range fx.SecurityFindings {
						secFindings = append(secFindings, FixSecurityFindingDTO{
							Severity: sf.Severity,
							Rule:     sf.Rule,
							File:     sf.File,
							Line:     sf.Line,
							Detail:   sf.Detail,
						})
					}
					fixes = append(fixes, CandidateFixDTO{
						Title:            fx.Title,
						Rationale:        fx.Rationale,
						Edits:            edits,
						SecurityFindings: secFindings,
					})
				}
				dd.CandidateFixes = fixes
			}
			data = dd
		}
		out = append(out, DiagnosticDTO{
			File: d.File,
			Range: LSPRangeDTO{
				Start: LSPPositionDTO{Line: d.Range.Start.Line, Character: d.Range.Start.Character},
				End:   LSPPositionDTO{Line: d.Range.End.Line, Character: d.Range.End.Character},
			},
			Severity: d.Severity,
			Code:     d.Code,
			Source:   d.Source,
			Message:  d.Message,
			Data:     data,
		})
	}
	return out
}
