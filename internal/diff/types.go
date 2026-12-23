// Package diff implements content-addressed manifest importing (F-01, N-12, D-10f),
// zero-cost import-time structural validation (F-37), 3-pass bilingual EN/KR Change Unit
// computation (F-02), and synchronized prompt/output/context diff bundling (F-14).
//
// Strictly decoupled from runners, egress, trace, grade, review, and api; only depends
// on internal/osx, internal/store, standard library, and gopkg.in/yaml.v3.
package diff

import (
	"errors"

	"github.com/0xmhha/zoorompt/internal/store"
)

// Sentinel errors returned by internal/diff.
var (
	// ErrClassElevationConfirmRequired signals that importing a content-addressed version into a
	// stricter project raises the effective D-10f data class of another project holding the same
	// content hash, and confirmElevation was false. No database mutations occur when this is returned.
	ErrClassElevationConfirmRequired = errors.New("class elevation confirmation required (D-10f)")
	// ErrInvalidManifest indicates a version manifest blob is malformed or contains unsafe paths.
	ErrInvalidManifest = errors.New("invalid version manifest")
	// ErrInvalidKind indicates a prompt_version kind outside {file, skill, plugin}.
	ErrInvalidKind = errors.New("invalid version kind")
	// ErrInvalidOriginKind indicates a version_lineage origin_kind outside {import, edit, suggestion, fix, tutorial}.
	ErrInvalidOriginKind = errors.New("invalid origin kind")
	// ErrEmptyImport indicates no importable files remained after exclusions.
	ErrEmptyImport = errors.New("no importable files found")
)

// Version kinds (prompt_version.kind).
const (
	KindFile   = "file"
	KindSkill  = "skill"
	KindPlugin = "plugin"
)

// Version lineage origin kinds (version_lineage.origin_kind).
const (
	OriginImport     = "import"
	OriginEdit       = "edit"
	OriginSuggestion = "suggestion"
	OriginFix        = "fix"
	OriginTutorial   = "tutorial"
)

// ChangeUnit kinds (change_unit.kind, api/schema/contract.json ChangeUnitKind).
const (
	ChangeAdd     = "add"
	ChangeRemove  = "remove"
	ChangeModify  = "modify"
	ChangeReorder = "reorder"
	ChangeFormat  = "format"
)

// ChangeUnit scopes (change_unit.scope, api/schema/contract.json ChangeUnitScope).
const (
	ScopeWord      = "word"
	ScopeSentence  = "sentence"
	ScopeStructure = "structure"
)

// ChangeUnit block kinds (api/schema/contract.json ChangeUnitBlockKind).
const (
	BlockFrontmatter = "frontmatter"
	BlockSection     = "section"
	BlockHeading     = "heading"
	BlockListItem    = "list_item"
	BlockParagraph   = "paragraph"
	BlockCodeBlock   = "code_block"
	BlockTableRow    = "table_row"
	BlockOther       = "other"
)

// ChangeUnit languages (api/schema/contract.json ChangeUnitLang).
const (
	LangEN      = "en"
	LangKO      = "ko"
	LangMixed   = "mixed"
	LangUnknown = "unknown"
)

// FileDiff statuses (api/schema/contract.json FileDiffStatus).
const (
	FileStatusAdded     = "added"
	FileStatusRemoved   = "removed"
	FileStatusModified  = "modified"
	FileStatusUnchanged = "unchanged"
)

// DiffLine operations (api/schema/contract.json DiffLineOp).
const (
	DiffOpContext = "context"
	DiffOpAdd     = "add"
	DiffOpRemove  = "remove"
)

// StructuralDiagnostic severities (F-37).
const (
	DiagError   = "error"
	DiagWarning = "warning"
	DiagInfo    = "info"
)

// ManifestEntry describes one file inside a content-addressed prompt_version manifest (F-01).
type ManifestEntry struct {
	Path     string `json:"path"`
	Mode     string `json:"mode"`
	BlobHash string `json:"blobHash"`
	Size     int64  `json:"sizeBytes"`
}

// StructuralDiagnostic represents a zero-cost deterministic import-time check finding (F-37).
type StructuralDiagnostic struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Severity string `json:"severity"` // error | warning | info
	Code     string `json:"code"`
	Message  string `json:"message"`
}

// ImportReport summarizes the result of importing a prompt file, skill folder, or inline edits (F-01, F-37, D-10f).
type ImportReport struct {
	VersionID       string                     `json:"versionId"`
	Kind            string                     `json:"kind"` // file | skill | plugin
	ManifestBlob    string                     `json:"manifestBlob"`
	Entries         []ManifestEntry            `json:"entries"`
	ExcludedPaths   []string                   `json:"excludedPaths"` // .git/, .DS_Store, private/
	Diagnostics     []StructuralDiagnostic     `json:"diagnostics"`   // F-37 zero-cost checks
	ElevationImpact store.ClassElevationImpact `json:"elevationImpact"`
}

// ChangeUnitResult represents one deterministic 3-pass change unit between two prompt versions (F-02).
type ChangeUnitResult struct {
	Seq          int    `json:"seq"`
	File         string `json:"file"`
	Kind         string `json:"kind"`
	Scope        string `json:"scope"`
	BlockKind    string `json:"blockKind,omitempty"`
	Lang         string `json:"lang,omitempty"`
	ChangedWords int    `json:"changedWords,omitempty"`
	ARange       string `json:"aRange"`
	BRange       string `json:"bRange"`
	AText        string `json:"aText"`
	BText        string `json:"bText"`
	ATextHash    string `json:"aTextHash"`
	BTextHash    string `json:"bTextHash"`
}

// DiffLine is a single line inside a unified diff hunk.
type DiffLine struct {
	Op   string `json:"op"` // context | add | remove
	Text string `json:"text"`
}

// DiffHunk is a contiguous unified diff hunk between version A and version B.
type DiffHunk struct {
	AStart int        `json:"aStart"`
	ALines int        `json:"aLines"`
	BStart int        `json:"bStart"`
	BLines int        `json:"bLines"`
	Lines  []DiffLine `json:"lines"`
}

// FileDiff describes the line-level diff of one prompt/skill file or run-written output file.
type FileDiff struct {
	Path      string     `json:"path"`
	Status    string     `json:"status"` // added | removed | modified | unchanged
	ABlobHash string     `json:"aBlobHash"`
	BBlobHash string     `json:"bBlobHash"`
	AContent  *string    `json:"aContent"`
	BContent  *string    `json:"bContent"`
	Hunks     []DiffHunk `json:"hunks"`
}

// TextDiff describes a line-level diff between paired Arm A and Arm B reply texts.
type TextDiff struct {
	ARunID string     `json:"aRunId"`
	BRunID string     `json:"bRunId"`
	AText  string     `json:"aText"`
	BText  string     `json:"bText"`
	Hunks  []DiffHunk `json:"hunks"`
}

// ContextSegmentDelta summarizes byte and estimated-token deltas for one canonical context segment kind.
type ContextSegmentDelta struct {
	Kind           string `json:"kind"`
	ABytes         int    `json:"aBytes"`
	BBytes         int    `json:"bBytes"`
	DeltaBytes     int    `json:"deltaBytes"`
	AEstTokens     int    `json:"aEstTokens"`
	BEstTokens     int    `json:"bEstTokens"`
	DeltaEstTokens int    `json:"deltaEstTokens"`
}

// ContextTurnDelta summarizes per-turn Arm A vs Arm B outbound context deltas from run_context_turn (F-47).
type ContextTurnDelta struct {
	TurnSeq             int                   `json:"turnSeq"`
	ATokensIn           int                   `json:"aTokensIn"`
	BTokensIn           int                   `json:"bTokensIn"`
	DeltaTokensIn       int                   `json:"deltaTokensIn"`
	ATokensCached       int                   `json:"aTokensCached"`
	BTokensCached       int                   `json:"bTokensCached"`
	DeltaTokensCached   int                   `json:"deltaTokensCached"`
	ATokensOut          int                   `json:"aTokensOut"`
	BTokensOut          int                   `json:"bTokensOut"`
	DeltaTokensOut      int                   `json:"deltaTokensOut"`
	SystemPromptChanged bool                  `json:"systemPromptChanged"`
	ToolsChanged        bool                  `json:"toolsChanged"`
	SegmentDeltas       []ContextSegmentDelta `json:"segmentDeltas"`
}

// SyncedDiffBundle aligns prompt/skill diffs, change units, paired replies, written files,
// and per-turn context ledger deltas for a version pair or experiment pair (F-14, F-47).
// Timeline divergence and verdict summaries are attached by internal/api from trace and grade.
type SyncedDiffBundle struct {
	AVersionID          string             `json:"aVersionId"`
	BVersionID          string             `json:"bVersionId"`
	ExperimentID        string             `json:"experimentId,omitempty"`
	CaseID              string             `json:"caseId,omitempty"`
	Repeat              int                `json:"repeat,omitempty"`
	FileDiffs           []FileDiff         `json:"fileDiffs"`
	ChangeUnits         []ChangeUnitResult `json:"changeUnits"`
	ReplyDiff           *TextDiff          `json:"replyDiff"`
	WrittenFileDiffs    []FileDiff         `json:"writtenFileDiffs"`
	ContextDeltas       []ContextTurnDelta `json:"contextDeltas"`
	FirstDivergenceStep int                `json:"firstDivergenceStep"`
	MetricDelta         map[string]any     `json:"metricDelta,omitempty"`
}
