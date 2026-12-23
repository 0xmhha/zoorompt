// Package analyse implements zoorompt's versioned data-only analysis lenses (F-20),
// multi-model side-by-side analysis with egress/loopback/redaction enforcement (F-21,
// D-10a, D-10d, D-12, D-16, N-11), append-only claim lifecycle verification (F-22),
// security-scanned suggestion prompt versions with D-10f version_floor inheritance (F-23,
// RT-07), and host-computed lint rule evidence levels (F-34, Q-04, ADR-002).
//
// Strict import boundary: imports ONLY Go standard library and
// internal/{store,egress,plugins,diff,grade}. It NEVER imports internal/runners,
// internal/engine, internal/review, or internal/api.
package analyse

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	// DefaultLensVersion is the initial schema/prompt version for built-in data-only lenses (F-20).
	DefaultLensVersion = "v1"

	// Canonical built-in data-only lens names (docs/specs/02-design.md §10, F-20).
	LensSentenceAdded       = "sentence-added"
	LensSentenceRemoved     = "sentence-removed"
	LensSentenceModified    = "sentence-modified"
	LensWordReplaced        = "word-replaced"
	LensReorder             = "reorder"
	LensFormat              = "format"
	LensBehaviourDifference = "behaviour-difference"
	LensEnvFailures         = "env-failures"
)

var (
	// ErrInvalidLensDefinition indicates a malformed or incomplete data-only lens definition.
	ErrInvalidLensDefinition = errors.New("invalid lens definition")
	// ErrLensVersionConflict indicates (name, version) already exists with a different immutable definition.
	ErrLensVersionConflict = errors.New("lens version already exists with different definition (bump version instead of mutating)")
)

// InputSelector declaratively selects which experiment artefacts feed a versioned lens (F-20).
// Raw traces, stderr, and loaded_list are NEVER selectable; only change units, verdicts,
// cleaned traces, and sanitized behaviour events may be selected (D-10a).
type InputSelector struct {
	ChangeUnitKinds        []string `json:"changeUnitKinds,omitempty"`        // add | remove | modify | reorder | format
	ChangeUnitScopes       []string `json:"changeUnitScopes,omitempty"`       // word | sentence | structure
	IncludeVerdicts        bool     `json:"includeVerdicts"`                  // include 9-4 verdicts + Fisher p
	IncludeCleanedTraces   bool     `json:"includeCleanedTraces"`             // include cleaned_trace blobs ONLY (never raw trace)
	IncludeBehaviourEvents bool     `json:"includeBehaviourEvents,omitempty"` // include behaviour_event summaries
	IncludeEnvFailures     bool     `json:"includeEnvFailures,omitempty"`     // highlight env_failed runs + reasons
	RunStatuses            []string `json:"runStatuses,omitempty"`            // passed | failed | env_failed | cancelled
	MaxRuns                int      `json:"maxRuns,omitempty"`                // optional cap on selected runs (0 = all)
}

// LensDefinition defines a strictly data-only, versioned analysis lens persisted in CAS
// and referenced by the append-only `lens(name, version)` table (F-20).
type LensDefinition struct {
	Name          string          `json:"name"`
	Version       string          `json:"version"`
	Question      string          `json:"question"`
	FocusKinds    []string        `json:"focusKinds"`
	InputSelector InputSelector   `json:"inputSelector"`
	OutputSchema  json.RawMessage `json:"outputSchema"`
}

const defaultLensOutputSchemaJSON = `{
  "type": "object",
  "required": ["summary", "output", "claims", "suggestedEdits"],
  "properties": {
    "summary": { "type": "string" },
    "output": { "type": "object" },
    "claims": {
      "type": "array",
      "items": {
        "type": "object",
        "required": ["text", "citedRuns"],
        "properties": {
          "text": { "type": "string" },
          "citedRuns": { "type": "array", "items": { "type": "string" } }
        }
      }
    },
    "suggestedEdits": {
      "type": "array",
      "items": {
        "type": "object",
        "required": ["title", "rationale", "edits"],
        "properties": {
          "title": { "type": "string" },
          "rationale": { "type": "string" },
          "edits": { "type": "array" }
        }
      }
    }
  }
}`

// ValidateLensDefinition checks that def is a valid, declarative data-only lens definition.
func ValidateLensDefinition(def LensDefinition) error {
	if strings.TrimSpace(def.Name) == "" {
		return fmt.Errorf("%w: name is required", ErrInvalidLensDefinition)
	}
	if strings.TrimSpace(def.Version) == "" {
		return fmt.Errorf("%w: version is required", ErrInvalidLensDefinition)
	}
	if strings.TrimSpace(def.Question) == "" {
		return fmt.Errorf("%w: question is required", ErrInvalidLensDefinition)
	}
	if len(strings.TrimSpace(string(def.OutputSchema))) > 0 {
		if !json.Valid(def.OutputSchema) {
			return fmt.Errorf("%w: outputSchema must be valid JSON", ErrInvalidLensDefinition)
		}
		var obj map[string]any
		if err := json.Unmarshal(def.OutputSchema, &obj); err != nil {
			return fmt.Errorf("%w: outputSchema must be a JSON object", ErrInvalidLensDefinition)
		}
	}
	if def.InputSelector.MaxRuns < 0 {
		return fmt.Errorf("%w: inputSelector.maxRuns cannot be negative", ErrInvalidLensDefinition)
	}
	return nil
}

func normalizeLensDefinition(def LensDefinition) (LensDefinition, error) {
	def.Name = strings.TrimSpace(def.Name)
	def.Version = strings.TrimSpace(def.Version)
	def.Question = strings.TrimSpace(def.Question)
	if err := ValidateLensDefinition(def); err != nil {
		return LensDefinition{}, err
	}
	if def.FocusKinds == nil {
		def.FocusKinds = []string{}
	}
	if len(strings.TrimSpace(string(def.OutputSchema))) == 0 {
		def.OutputSchema = json.RawMessage(defaultLensOutputSchemaJSON)
	} else {
		// Compact schema JSON for deterministic CAS content addressing.
		var canonical any
		if err := json.Unmarshal(def.OutputSchema, &canonical); err != nil {
			return LensDefinition{}, fmt.Errorf("%w: invalid outputSchema: %v", ErrInvalidLensDefinition, err)
		}
		compacted, err := json.Marshal(canonical)
		if err != nil {
			return LensDefinition{}, fmt.Errorf("%w: compact outputSchema: %v", ErrInvalidLensDefinition, err)
		}
		def.OutputSchema = compacted
	}
	return def, nil
}

// RegisterLens persists a data-only versioned lens definition to CAS and registers it
// in the append-only `lens` table (F-20).
//
// Re-registering an identical (name, version) with identical definition bytes is idempotent.
// Attempting to overwrite an existing (name, version) with different content returns
// ErrLensVersionConflict to preserve immutability (D-18, F-20).
func RegisterLens(ctx context.Context, st *store.Store, def LensDefinition) (store.Lens, error) {
	if st == nil {
		return store.Lens{}, fmt.Errorf("%w: store is nil", ErrInvalidLensDefinition)
	}
	norm, err := normalizeLensDefinition(def)
	if err != nil {
		return store.Lens{}, err
	}

	raw, err := json.Marshal(norm)
	if err != nil {
		return store.Lens{}, fmt.Errorf("marshal lens definition: %w", err)
	}
	expectedBlob := store.HashBytes(raw)

	existing, err := st.GetLens(ctx, norm.Name, norm.Version)
	if err == nil {
		if existing.DefinitionBlob == expectedBlob {
			return existing, nil
		}
		return store.Lens{}, fmt.Errorf("%w: lens (%s, %s)", ErrLensVersionConflict, norm.Name, norm.Version)
	}
	if !errors.Is(err, store.ErrNotFound) {
		return store.Lens{}, fmt.Errorf("lookup lens (%s, %s): %w", norm.Name, norm.Version, err)
	}

	defBlob, _, err := st.Blobs().Put(raw)
	if err != nil {
		return store.Lens{}, fmt.Errorf("store lens definition blob: %w", err)
	}
	lens := store.Lens{
		Name:           norm.Name,
		Version:        norm.Version,
		DefinitionBlob: defBlob,
	}
	if err := st.PutLens(ctx, lens); err != nil {
		return store.Lens{}, fmt.Errorf("put lens (%s, %s): %w", norm.Name, norm.Version, err)
	}
	return lens, nil
}

// LoadLensDefinition fetches and decodes a registered versioned lens definition from CAS.
func LoadLensDefinition(ctx context.Context, st *store.Store, name, version string) (LensDefinition, store.Lens, error) {
	if st == nil {
		return LensDefinition{}, store.Lens{}, fmt.Errorf("%w: store is nil", ErrInvalidLensDefinition)
	}
	lens, err := st.GetLens(ctx, strings.TrimSpace(name), strings.TrimSpace(version))
	if err != nil {
		return LensDefinition{}, store.Lens{}, err
	}
	normHash, err := store.NormalizeBlobHash(lens.DefinitionBlob)
	if err != nil {
		return LensDefinition{}, store.Lens{}, fmt.Errorf("normalize lens blob hash: %w", err)
	}
	raw, err := st.Blobs().Get(normHash)
	if err != nil {
		return LensDefinition{}, store.Lens{}, fmt.Errorf("read lens definition blob %s: %w", normHash, err)
	}
	var def LensDefinition
	if err := json.Unmarshal(raw, &def); err != nil {
		return LensDefinition{}, store.Lens{}, fmt.Errorf("decode lens definition (%s, %s): %w", lens.Name, lens.Version, err)
	}
	return def, lens, nil
}

// ListLensDefinitions returns all registered lenses decoded from CAS ordered by (name, version).
func ListLensDefinitions(ctx context.Context, st *store.Store) ([]LensDefinition, error) {
	if st == nil {
		return nil, fmt.Errorf("%w: store is nil", ErrInvalidLensDefinition)
	}
	lenses, err := st.ListLenses(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]LensDefinition, 0, len(lenses))
	for _, l := range lenses {
		def, _, err := LoadLensDefinition(ctx, st, l.Name, l.Version)
		if err != nil {
			return nil, err
		}
		out = append(out, def)
	}
	return out, nil
}

// DefaultLenses returns the 8 initial data-only analysis lenses specified in docs/specs/02-design.md §10 (F-20).
func DefaultLenses() []LensDefinition {
	schema := json.RawMessage(defaultLensOutputSchemaJSON)
	return []LensDefinition{
		{
			Name:       LensSentenceAdded,
			Version:    DefaultLensVersion,
			Question:   "Which added sentences in version B drove pass/fail verdict changes or observable agent behaviour shifts, and which runs provide direct evidence?",
			FocusKinds: []string{"add"},
			InputSelector: InputSelector{
				ChangeUnitKinds:      []string{"add"},
				ChangeUnitScopes:     []string{"sentence", "structure"},
				IncludeVerdicts:      true,
				IncludeCleanedTraces: true,
				RunStatuses:          []string{"passed", "failed"},
			},
			OutputSchema: schema,
		},
		{
			Name:       LensSentenceRemoved,
			Version:    DefaultLensVersion,
			Question:   "Which removed sentences from version A caused regressions, improvements, or altered tool usage in version B, citing exact experiment runs?",
			FocusKinds: []string{"remove"},
			InputSelector: InputSelector{
				ChangeUnitKinds:      []string{"remove"},
				ChangeUnitScopes:     []string{"sentence", "structure"},
				IncludeVerdicts:      true,
				IncludeCleanedTraces: true,
				RunStatuses:          []string{"passed", "failed"},
			},
			OutputSchema: schema,
		},
		{
			Name:       LensSentenceModified,
			Version:    DefaultLensVersion,
			Question:   "How did sentence-level rewrites (more than 3 words changed) affect task outcomes and grader verdicts between arm A and arm B?",
			FocusKinds: []string{"modify"},
			InputSelector: InputSelector{
				ChangeUnitKinds:      []string{"modify"},
				ChangeUnitScopes:     []string{"sentence"},
				IncludeVerdicts:      true,
				IncludeCleanedTraces: true,
				RunStatuses:          []string{"passed", "failed"},
			},
			OutputSchema: schema,
		},
		{
			Name:       LensWordReplaced,
			Version:    DefaultLensVersion,
			Question:   "Did small word-level replacements (3 words or fewer) meaningfully alter instruction following or edge-case compliance across runs?",
			FocusKinds: []string{"modify"},
			InputSelector: InputSelector{
				ChangeUnitKinds:      []string{"modify"},
				ChangeUnitScopes:     []string{"word"},
				IncludeVerdicts:      true,
				IncludeCleanedTraces: true,
				RunStatuses:          []string{"passed", "failed"},
			},
			OutputSchema: schema,
		},
		{
			Name:       LensReorder,
			Version:    DefaultLensVersion,
			Question:   "How did reordering prompt sections, headings, or list items change model attention, tool sequence, or pass rates between A and B?",
			FocusKinds: []string{"reorder"},
			InputSelector: InputSelector{
				ChangeUnitKinds:        []string{"reorder"},
				ChangeUnitScopes:       []string{"structure", "sentence"},
				IncludeVerdicts:        true,
				IncludeCleanedTraces:   true,
				IncludeBehaviourEvents: true,
				RunStatuses:            []string{"passed", "failed"},
			},
			OutputSchema: schema,
		},
		{
			Name:       LensFormat,
			Version:    DefaultLensVersion,
			Question:   "Did formatting-only or whitespace/line-ending changes introduce unexpected behaviour or outcome differences between A and B?",
			FocusKinds: []string{"format"},
			InputSelector: InputSelector{
				ChangeUnitKinds:      []string{"format"},
				ChangeUnitScopes:     []string{"structure"},
				IncludeVerdicts:      true,
				IncludeCleanedTraces: true,
				RunStatuses:          []string{"passed", "failed"},
			},
			OutputSchema: schema,
		},
		{
			Name:       LensBehaviourDifference,
			Version:    DefaultLensVersion,
			Question:   "Where and why did arm A and arm B diverge in observable behaviours (tool calls, commands, file writes, skill loads, errors), and which prompt changes best explain the divergence?",
			FocusKinds: []string{"behaviour", "add", "remove", "modify", "reorder"},
			InputSelector: InputSelector{
				IncludeVerdicts:        true,
				IncludeCleanedTraces:   true,
				IncludeBehaviourEvents: true,
				RunStatuses:            []string{"passed", "failed"},
			},
			OutputSchema: schema,
		},
		{
			Name:       LensEnvFailures,
			Version:    DefaultLensVersion,
			Question:   "What recurring environment failures (env_failed) occurred during this experiment, are they isolated from prompt quality, and what setup/environment fixes would eliminate them?",
			FocusKinds: []string{"env_failed"},
			InputSelector: InputSelector{
				IncludeVerdicts:        true,
				IncludeCleanedTraces:   true,
				IncludeBehaviourEvents: true,
				IncludeEnvFailures:     true,
				RunStatuses:            []string{"env_failed"},
			},
			OutputSchema: schema,
		},
	}
}

// EnsureDefaultLenses idempotently registers all 8 initial data-only lenses in st (F-20).
func EnsureDefaultLenses(ctx context.Context, st *store.Store) error {
	if st == nil {
		return fmt.Errorf("%w: store is nil", ErrInvalidLensDefinition)
	}
	for _, def := range DefaultLenses() {
		if _, err := RegisterLens(ctx, st, def); err != nil {
			return fmt.Errorf("register default lens %s@%s: %w", def.Name, def.Version, err)
		}
	}
	return nil
}
