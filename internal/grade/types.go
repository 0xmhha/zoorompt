// Package grade implements zoorompt's case importer (F-04), all 5 grader kinds
// (file, regex, behaviour, nonce-delimited zero-tool LLM judge per N-11/RT-06,
// and plugin graders), the 9-4 verdict rule & exact two-sided Fisher test (F-11,
// F-12, D-13, D-15), and the pre-run statistical power calculator (INF-05).
//
// Strict import boundary: imports ONLY Go standard library and
// internal/{osx,store,egress,trace,plugins}. It NEVER imports internal/runners,
// internal/review, internal/analyse, internal/engine, or internal/api.
package grade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/store"
)

// Canonical 5 grader kinds (docs/specs/02-design.md §4, F-04).
const (
	KindFile      = "file"
	KindRegex     = "regex"
	KindBehaviour = "behaviour"
	KindLLM       = "llm"
	KindPlugin    = "plugin"
)

// Canonical grader_result values matching SQLite/Postgres CHECK constraints.
const (
	ResultPass  = "pass"
	ResultFail  = "fail"
	ResultError = "error"
)

// Canonical 9-4 verdict labels matching api/schema/contract.json VerdictResult (F-11).
const (
	VerdictAWins       = "A wins"
	VerdictBWins       = "B wins"
	VerdictTie         = "Tie"
	VerdictHold        = "Hold"
	VerdictTieUnstable = "Tie, unstable"
)

// Sentinel errors returned by internal/grade.
var (
	ErrInvalidGraderSpec    = errors.New("invalid grader spec")
	ErrUnsupportedGrader    = errors.New("unsupported grader kind")
	ErrInvalidEvalSuite     = errors.New("invalid eval suite")
	ErrInvalidJudgeJSON     = errors.New("judge response failed strict JSON schema validation (N-11)")
	ErrLLMCompleterMissing  = errors.New("llm completer not configured")
	ErrPluginInvokerMissing = errors.New("plugin invoker not configured")
	ErrEgressGateMissing    = errors.New("egress gate not configured (N-01)")
)

// GraderSpec defines one case grader stored inside case.graders_blob (F-04).
type GraderSpec struct {
	ID     string          `json:"id"`
	Kind   string          `json:"kind"` // file | regex | behaviour | llm | plugin
	Config json.RawMessage `json:"config"`
}

// IsValidGraderKind reports whether kind is one of the 5 supported grader kinds.
func IsValidGraderKind(kind string) bool {
	switch kind {
	case KindFile, KindRegex, KindBehaviour, KindLLM, KindPlugin:
		return true
	default:
		return false
	}
}

// ValidateGraderSpecs checks that every grader spec has a unique non-empty ID and valid kind.
func ValidateGraderSpecs(specs []GraderSpec) error {
	seen := make(map[string]struct{}, len(specs))
	for i, s := range specs {
		id := strings.TrimSpace(s.ID)
		if id == "" {
			return fmt.Errorf("%w: grader[%d] missing id", ErrInvalidGraderSpec, i)
		}
		if _, dup := seen[id]; dup {
			return fmt.Errorf("%w: duplicate grader id %q", ErrInvalidGraderSpec, id)
		}
		seen[id] = struct{}{}
		if !IsValidGraderKind(s.Kind) {
			return fmt.Errorf("%w: grader %q has kind %q", ErrUnsupportedGrader, id, s.Kind)
		}
	}
	return nil
}

// EncodeGraderSpecs marshals a validated slice of GraderSpecs into canonical JSON for case.graders_blob.
func EncodeGraderSpecs(specs []GraderSpec) ([]byte, error) {
	if err := ValidateGraderSpecs(specs); err != nil {
		return nil, err
	}
	if specs == nil {
		specs = []GraderSpec{}
	}
	normalized := make([]GraderSpec, len(specs))
	for i, s := range specs {
		cfg := s.Config
		if len(strings.TrimSpace(string(cfg))) == 0 {
			cfg = json.RawMessage("{}")
		}
		normalized[i] = GraderSpec{
			ID:     strings.TrimSpace(s.ID),
			Kind:   s.Kind,
			Config: cfg,
		}
	}
	return json.Marshal(normalized)
}

// DecodeGraderSpecs unmarshals and validates a case.graders_blob JSON payload.
func DecodeGraderSpecs(raw []byte) ([]GraderSpec, error) {
	if len(strings.TrimSpace(string(raw))) == 0 {
		return []GraderSpec{}, nil
	}
	var specs []GraderSpec
	if err := json.Unmarshal(raw, &specs); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidGraderSpec, err)
	}
	if err := ValidateGraderSpecs(specs); err != nil {
		return nil, err
	}
	if specs == nil {
		specs = []GraderSpec{}
	}
	return specs, nil
}

// FileGraderConfig configures a `file` grader checking written run artifacts (Kind == "file").
type FileGraderConfig struct {
	Path     string `json:"path,omitempty"`
	Glob     string `json:"glob,omitempty"`
	Exists   *bool  `json:"exists,omitempty"`
	MinBytes *int64 `json:"min_bytes,omitempty"`
	MaxBytes *int64 `json:"max_bytes,omitempty"`
	MinCount *int   `json:"min_count,omitempty"`
	MaxCount *int   `json:"max_count,omitempty"`
}

// RegexGraderConfig configures a `regex` grader against the final reply or written file(s).
type RegexGraderConfig struct {
	Target          string   `json:"target,omitempty"` // "reply" (default) | "file"
	File            string   `json:"file,omitempty"`
	Must            []string `json:"must,omitempty"`
	MustNot         []string `json:"must_not,omitempty"`
	Pattern         string   `json:"pattern,omitempty"` // shorthand single pattern paired with Mode
	Mode            string   `json:"mode,omitempty"`    // "must" (default) | "must_not"
	CaseInsensitive bool     `json:"case_insensitive,omitempty"`
}

// BehaviourGraderConfig configures a `behaviour` grader over the 9 canonical store.BehaviourEvent kinds.
type BehaviourGraderConfig struct {
	Must           []string `json:"must,omitempty"`
	MustNot        []string `json:"must_not,omitempty"`
	Kind           string   `json:"kind,omitempty"`
	SubjectRegex   string   `json:"subject_regex,omitempty"`
	MinCount       *int     `json:"min_count,omitempty"`
	MaxCount       *int     `json:"max_count,omitempty"`
	RequireNoError bool     `json:"require_no_error,omitempty"`
}

// LLMGraderConfig configures a zero-tool nonce-isolated LLM judge grader (N-11, RT-06, D-10a).
type LLMGraderConfig struct {
	Rubric              string   `json:"rubric"`
	Model               string   `json:"model,omitempty"`
	Effort              string   `json:"effort,omitempty"`
	Provider            string   `json:"provider,omitempty"`
	AuthMode            string   `json:"auth_mode,omitempty"`
	IncludeCleanedTrace *bool    `json:"include_cleaned_trace,omitempty"`
	DeclaredFiles       []string `json:"declared_files,omitempty"`
	MaxTokens           int      `json:"max_tokens,omitempty"`
}

// PluginGraderConfig configures an external post-run `plugin` grader invoked via plugins.PluginInvoker.
type PluginGraderConfig struct {
	InstallID string         `json:"install_id"`
	Config    map[string]any `json:"config,omitempty"`
}

// --- Narrow Consumer-Owned Zero-Tool LLM Boundary (ZERO import of internal/runners) ---

// LLMMessage represents a single chat message passed to LLMCompleter.
type LLMMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// LLMRequest carries a zero-tool direct completion request for an LLM judge.
// Tools is strictly nil on every judge invocation (N-11, RT-06).
type LLMRequest struct {
	Provider     string       `json:"provider"`
	Model        string       `json:"model"`
	Effort       string       `json:"effort,omitempty"`
	SystemPrompt string       `json:"systemPrompt,omitempty"`
	Messages     []LLMMessage `json:"messages"`
	Tools        []any        `json:"tools,omitempty"` // MUST remain nil for judges (N-11, RT-06)
	MaxTokens    int          `json:"maxTokens,omitempty"`
	JSONMode     bool         `json:"jsonMode,omitempty"`
}

// LLMResponse carries the text and model metadata returned by an LLM judge call.
type LLMResponse struct {
	Text      string  `json:"text"`
	Model     string  `json:"model"`
	TokensIn  int     `json:"tokensIn"`
	TokensOut int     `json:"tokensOut"`
	CostUSD   float64 `json:"costUsd"`
}

// LLMCompleter is the narrow consumer-owned zero-tool completion interface for internal/grade.
// Downstream cmd/api wire adapters to runners.DirectModelClient without coupling grade -> runners.
type LLMCompleter interface {
	Complete(ctx context.Context, req LLMRequest) (LLMResponse, error)
}

// GradeDeps injects storage, egress gate, zero-tool LLM judge completer, plugin invoker,
// and host-derived D-10a/D-12 egress policy attributes into EvaluateRun.
type GradeDeps struct {
	Store   *store.Store
	Blobs   *store.BlobStore // optional; defaults to Store.Blobs() when Store != nil
	Gate    *egress.Gate     // required for llm graders (N-01, D-10a, D-12)
	LLM     LLMCompleter     // required for llm graders
	Plugins plugins.PluginInvoker

	// Egress policy attributes for Rows 3-6 (D-10a, D-10d, D-12):
	DestKind               egress.DestinationKind // egress.DestModelProvider (default) or egress.DestLoopbackModel
	DataClass              store.DataClass        // shareable | redacted | local-only (fails closed to local-only if unset)
	SameProvider           bool
	SameAuthMode           bool
	AuthorConfirmedConsent bool

	// Optional provider/auth/model defaults (also propagated into plugin LLMCallContext):
	RunProvider   string
	RunAuthMode   string
	JudgeProvider string
	JudgeAuthMode string
	JudgeModel    string
	JudgeEffort   string
	Actor         string

	// Optional nonce generator override for deterministic testing; defaults to crypto/rand 128-bit hex.
	NonceGenerator func() (string, error)
}

func (d GradeDeps) blobStore() *store.BlobStore {
	if d.Blobs != nil {
		return d.Blobs
	}
	if d.Store != nil {
		return d.Store.Blobs()
	}
	return nil
}

func (d GradeDeps) resolveDataClass(ctx context.Context, run store.Run) store.DataClass {
	if d.DataClass != "" {
		return d.DataClass
	}
	if d.Store != nil && run.ID != "" {
		if cls, err := d.Store.EffectiveRunClass(ctx, run.ID); err == nil && cls != "" {
			return cls
		}
	}
	// Fail closed to local-only when data class is unknown (D-10f, N-02).
	return store.ClassLocalOnly
}

func (d GradeDeps) resolveDestKind() egress.DestinationKind {
	if d.DestKind != "" {
		return d.DestKind
	}
	return egress.DestModelProvider
}

func (d GradeDeps) resolveSameProvider(judgeProvider string) bool {
	if strings.TrimSpace(d.RunProvider) != "" && strings.TrimSpace(judgeProvider) != "" {
		return strings.EqualFold(strings.TrimSpace(d.RunProvider), strings.TrimSpace(judgeProvider))
	}
	return d.SameProvider
}

func (d GradeDeps) resolveSameAuthMode(judgeAuthMode string) bool {
	if strings.TrimSpace(d.RunAuthMode) != "" && strings.TrimSpace(judgeAuthMode) != "" {
		return strings.EqualFold(strings.TrimSpace(d.RunAuthMode), strings.TrimSpace(judgeAuthMode))
	}
	return d.SameAuthMode
}

// VerdictSummary mirrors api/schema/contract.json VerdictDTO for API and UI consumers (F-11).
type VerdictSummary struct {
	ExperimentID    string  `json:"experimentId,omitempty"`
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

// ToVerdictSummaries converts persisted store.Verdict rows + experiment adoption status into DTO summaries.
func ToVerdictSummaries(verdicts []store.Verdict, adoptionAllowed bool) []VerdictSummary {
	out := make([]VerdictSummary, len(verdicts))
	for i, v := range verdicts {
		out[i] = VerdictSummary{
			ExperimentID:    v.ExperimentID,
			CaseID:          v.CaseID,
			GraderID:        v.GraderID,
			KA:              v.KA,
			NA:              v.NA,
			KB:              v.KB,
			NB:              v.NB,
			EnvFailures:     v.EnvFailures,
			Result:          v.Result,
			FisherP:         v.FisherP,
			AdoptionAllowed: adoptionAllowed,
		}
	}
	return out
}
