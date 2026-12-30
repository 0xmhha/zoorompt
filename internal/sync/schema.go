package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/0xmhha/zoorompt/internal/store"
)

// tableSpec defines the exact schema metadata for one of the 44 synced tables.
// Every column and PK matches migrations/{sqlite,postgres}/{001_initial,002_rule_evidence,004_phase2b_extensions,005_phase2c_arena_and_recs,006_phase3_attestation}.sql verbatim.
type tableSpec struct {
	Name         string
	Columns      []string
	PK           []string
	BlobCols     []string // columns that may hold a 64-char SHA-256 blob hash
	ManifestCols []string // subset of BlobCols whose blob content may reference child blob hashes
	TextCols     []string // free-text columns redacted on publish-only redacted push (D-12, ADR-003)
	colSet       map[string]bool
	manifestSet  map[string]bool
	blobSet      map[string]bool
	textSet      map[string]bool
}

var (
	tableSchemas map[string]*tableSpec
	reSHA256Hex  = regexp.MustCompile(`\b[0-9a-f]{64}\b`)
)

func init() {
	specs := []*tableSpec{
		{
			Name:     "project",
			Columns:  []string{"id", "name", "data_class", "created_at"},
			PK:       []string{"id"},
			TextCols: []string{"name"},
		},
		{
			Name:         "prompt_version",
			Columns:      []string{"id", "kind", "manifest_blob", "created_at"},
			PK:           []string{"id"},
			BlobCols:     []string{"manifest_blob"},
			ManifestCols: []string{"manifest_blob"},
		},
		{
			Name:    "project_prompt",
			Columns: []string{"project_id", "version_id", "added_at"},
			PK:      []string{"project_id", "version_id"},
		},
		{
			Name:         "scenario",
			Columns:      []string{"id", "name", "turns_blob", "inputs_manifest", "mock_tools_blob", "created_at"},
			PK:           []string{"id"},
			BlobCols:     []string{"turns_blob", "inputs_manifest", "mock_tools_blob"},
			ManifestCols: []string{"inputs_manifest"},
			TextCols:     []string{"name"},
		},
		{
			Name:    "project_scenario",
			Columns: []string{"project_id", "scenario_id", "added_at"},
			PK:      []string{"project_id", "scenario_id"},
		},
		{
			Name:         "case",
			Columns:      []string{"id", "suite", "message_blob", "scenario_id", "inputs_manifest", "graders_blob"},
			PK:           []string{"id"},
			BlobCols:     []string{"message_blob", "inputs_manifest", "graders_blob"},
			ManifestCols: []string{"inputs_manifest"},
			TextCols:     []string{"suite"},
		},
		{
			Name:    "project_case",
			Columns: []string{"project_id", "case_id", "added_at"},
			PK:      []string{"project_id", "case_id"},
		},
		{
			Name:     "version_lineage",
			Columns:  []string{"id", "project_id", "version_id", "parent_version_id", "label", "origin_kind", "origin_id", "created_at"},
			PK:       []string{"id"},
			TextCols: []string{"label"},
		},
		{
			Name:    "version_floor",
			Columns: []string{"version_id", "source_kind", "source_id", "data_class", "added_at"},
			PK:      []string{"version_id", "source_kind", "source_id"},
		},
		{
			Name:    "change",
			Columns: []string{"id", "a_version", "b_version", "created_at"},
			PK:      []string{"id"},
		},
		{
			Name:     "sentence",
			Columns:  []string{"text_hash", "text_blob", "lang"},
			PK:       []string{"text_hash"},
			BlobCols: []string{"text_blob"},
		},
		{
			Name:     "change_unit",
			Columns:  []string{"change_id", "seq", "kind", "scope", "file", "a_range", "b_range", "a_text_hash", "b_text_hash"},
			PK:       []string{"change_id", "seq"},
			TextCols: []string{"file"},
		},
		{
			Name:     "environment",
			Columns:  []string{"id", "runner", "runner_version", "mode", "auth_mode", "model", "effort", "tools", "settings_hash", "allow_list_hash", "os"},
			PK:       []string{"id"},
			BlobCols: []string{"settings_hash", "allow_list_hash"},
		},
		{
			Name:     "experiment",
			Columns:  []string{"id", "project_id", "change_id", "environment_id", "criteria_blob", "runs_per_case", "cost_cap", "created_at"},
			PK:       []string{"id"},
			BlobCols: []string{"criteria_blob"},
		},
		{
			Name:     "experiment_event",
			Columns:  []string{"id", "experiment_id", "status", "cost_cap", "reason", "at"},
			PK:       []string{"id"},
			TextCols: []string{"reason"},
		},
		{
			Name:    "experiment_case",
			Columns: []string{"experiment_id", "case_id", "is_target"},
			PK:      []string{"experiment_id", "case_id"},
		},
		{
			Name: "run",
			Columns: []string{
				"id", "run_kind", "experiment_id", "project_id", "version_id", "environment_id",
				"case_id", "scenario_id", "arm", "repeat", "slot", "order",
				"status", "env_failure_reason", "context_capture_status",
				"system_prompt_hash", "tools_hash", "answered_models",
				"cost_usd", "cost_source", "tokens_in", "tokens_out", "duration_ms", "started_at",
			},
			PK:       []string{"id"},
			BlobCols: []string{"system_prompt_hash", "tools_hash"},
			TextCols: []string{"env_failure_reason"},
		},
		{
			Name:     "run_artifact",
			Columns:  []string{"run_id", "kind", "path", "blob"},
			PK:       []string{"run_id", "kind", "path"},
			BlobCols: []string{"blob"},
			TextCols: []string{"path"},
		},
		{
			Name:     "run_context_turn",
			Columns:  []string{"run_id", "turn_seq", "system_prompt_hash", "tools_hash", "messages_blob", "segments_json", "tokens_in", "tokens_cached", "tokens_out", "recorded_at"},
			PK:       []string{"run_id", "turn_seq"},
			BlobCols: []string{"system_prompt_hash", "tools_hash", "messages_blob"},
			TextCols: []string{"segments_json"},
		},
		{
			Name:     "trace_step",
			Columns:  []string{"run_id", "step_seq", "turn_seq", "kind", "title", "summary", "detail_blob", "prompt_ref", "duration_ms", "tokens", "is_error"},
			PK:       []string{"run_id", "step_seq"},
			BlobCols: []string{"detail_blob"},
			TextCols: []string{"title", "summary", "prompt_ref"},
		},
		{
			Name:     "grader_result",
			Columns:  []string{"run_id", "grader_id", "result", "reason", "judge_model", "judge_effort"},
			PK:       []string{"run_id", "grader_id"},
			TextCols: []string{"reason"},
		},
		{
			Name:     "behaviour_event",
			Columns:  []string{"run_id", "seq", "kind", "subject", "detail_hash", "is_error"},
			PK:       []string{"run_id", "seq"},
			BlobCols: []string{"detail_hash"},
			TextCols: []string{"subject"},
		},
		{
			Name:    "verdict",
			Columns: []string{"experiment_id", "case_id", "grader_id", "k_a", "n_a", "k_b", "n_b", "env_failures", "result", "fisher_p"},
			PK:      []string{"experiment_id", "case_id", "grader_id"},
		},
		{
			Name:    "vote",
			Columns: []string{"id", "experiment_id", "case_id", "pair", "shown_first", "choice", "voter", "at"},
			PK:      []string{"id"},
		},
		{
			Name:     "guide_entry",
			Columns:  []string{"hash", "layer", "source_url", "fetched_at", "quote", "text_blob"},
			PK:       []string{"hash"},
			BlobCols: []string{"text_blob"},
		},
		{
			Name:    "guide_set",
			Columns: []string{"id", "target_model", "entry_hashes"},
			PK:      []string{"id"},
		},
		{
			Name:     "review",
			Columns:  []string{"id", "project_id", "version_id", "guide_set_id", "model", "effort", "lens_version", "output_blob", "cost_usd", "created_at"},
			PK:       []string{"id"},
			BlobCols: []string{"output_blob"},
		},
		{
			Name:     "review_finding",
			Columns:  []string{"review_id", "seq", "range", "severity", "entry_hash", "message", "fix_version_id"},
			PK:       []string{"review_id", "seq"},
			TextCols: []string{"message"},
		},
		{
			Name:     "lens",
			Columns:  []string{"name", "version", "definition_blob"},
			PK:       []string{"name", "version"},
			BlobCols: []string{"definition_blob"},
		},
		{
			Name:     "analysis",
			Columns:  []string{"id", "experiment_id", "lens", "lens_version", "model", "effort", "inputs_hash", "output_blob", "cost_usd", "created_at"},
			PK:       []string{"id"},
			BlobCols: []string{"inputs_hash", "output_blob"},
		},
		{
			Name:     "claim",
			Columns:  []string{"id", "analysis_id", "text", "cited_runs", "created_at"},
			PK:       []string{"id"},
			TextCols: []string{"text"},
		},
		{
			Name:     "claim_event",
			Columns:  []string{"id", "claim_id", "status", "followup_experiment_id", "rule_blob", "at"},
			PK:       []string{"id"},
			BlobCols: []string{"rule_blob"},
		},
		{
			Name:    "rule_evidence",
			Columns: []string{"id", "plugin_id", "plugin_version_ref", "rule_id", "experiment_id", "claim_id", "supported_arm", "direction", "created_at"},
			PK:      []string{"id"},
		},
		{
			Name:     "plugin",
			Columns:  []string{"install_id", "plugin_id", "source", "commit_sha", "tree_sha256", "manifest_blob", "installed_at"},
			PK:       []string{"install_id"},
			BlobCols: []string{"manifest_blob"},
		},
		{
			Name:     "plugin_event",
			Columns:  []string{"id", "install_id", "plugin_id", "action", "granted_permissions", "trust_tier", "reason", "at"},
			PK:       []string{"id"},
			TextCols: []string{"reason"},
		},
		{
			Name:     "plugin_review",
			Columns:  []string{"id", "plugin_id", "commit_sha", "tree_sha256", "scan_report_blob", "checklist_blob", "reviewer", "verdict", "trust_tier", "signature", "reviewed_at"},
			PK:       []string{"id"},
			BlobCols: []string{"scan_report_blob", "checklist_blob"},
		},
		{
			Name:     "release",
			Columns:  []string{"id", "project_id", "version_id", "target_format", "repo_url", "git_ref", "commit_sha", "provenance_blob", "published_at"},
			PK:       []string{"id"},
			BlobCols: []string{"provenance_blob"},
		},
		{
			Name:     "deployment_smoke_test",
			Columns:  []string{"id", "release_id", "client_name", "client_version", "prior_state", "undo_command", "status", "log_blob", "tested_at"},
			PK:       []string{"id"},
			BlobCols: []string{"log_blob"},
			TextCols: []string{"prior_state", "undo_command"},
		},
		{
			Name:    "tutorial_progress",
			Columns: []string{"id", "workshop_id", "step_id", "version_id", "run_id", "status", "recorded_at"},
			PK:      []string{"id"},
		},
		{
			Name: "placement_sweeps",
			Columns: []string{
				"id", "project_id", "base_version_id", "file_path",
				"target_block_id", "target_role", "arms_json", "status",
				"sensitivity_score", "litm_delta", "recommended_pos",
				"report_json", "created_at",
			},
			PK:       []string{"id"},
			TextCols: []string{"file_path", "arms_json", "report_json"},
		},
		{
			Name: "academy_progress",
			Columns: []string{
				"id", "provider_track", "module_id", "step_id",
				"event_kind", "run_id", "score", "evidence_hash", "created_at",
			},
			PK: []string{"id"},
		},
		{
			Name: "contribution_receipts",
			Columns: []string{
				"id", "source_kind", "source_id", "data_class",
				"redactor_version", "payload_sha256", "consent_confirmed_at",
				"destination", "remote_receipt_id", "summary_json", "created_at",
			},
			PK:       []string{"id"},
			TextCols: []string{"summary_json"},
		},
		{
			Name: "challenge_attempts",
			Columns: []string{
				"id", "challenge_id", "tier", "version_id", "experiment_id",
				"runner_kind", "environment_id", "passed", "score",
				"accuracy_score", "consistency_score", "economy_score",
				"token_count", "ci_low", "ci_high", "receipt_hash",
				"details_json", "created_at",
			},
			PK:       []string{"id"},
			TextCols: []string{"details_json"},
		},
		{
			Name: "attestation_receipts",
			Columns: []string{
				"id", "schema_version", "source_kind", "source_id",
				"data_class", "runner_kind", "environment_hash",
				"salted_prompt_commitment", "context_merkle_root",
				"verdict_hash", "metric_commitment", "receipt_nonce",
				"timestamp_bucket", "leaf_hash", "public_key_hex",
				"public_key_fingerprint", "signature_hex", "anchor_status",
				"merkle_root", "anchor_tx_hash", "anchor_chain",
				"receipt_json", "created_at",
			},
			PK:       []string{"id"},
			TextCols: []string{"receipt_json"},
		},
	}

	tableSchemas = make(map[string]*tableSpec, len(specs))
	for _, sp := range specs {
		sp.colSet = make(map[string]bool, len(sp.Columns))
		for _, c := range sp.Columns {
			sp.colSet[c] = true
		}
		sp.blobSet = make(map[string]bool, len(sp.BlobCols))
		for _, c := range sp.BlobCols {
			sp.blobSet[c] = true
		}
		sp.manifestSet = make(map[string]bool, len(sp.ManifestCols))
		for _, c := range sp.ManifestCols {
			sp.manifestSet[c] = true
		}
		sp.textSet = make(map[string]bool, len(sp.TextCols))
		for _, c := range sp.TextCols {
			sp.textSet[c] = true
		}
		tableSchemas[sp.Name] = sp
	}
}

// IsSyncedTable reports whether name is in the explicit 44-table cloud sync allow-list.
// Machine-local `audit` always returns false.
func IsSyncedTable(name string) bool {
	_, ok := tableSchemas[name]
	return ok
}

func getTableSpec(name string) (*tableSpec, error) {
	sp, ok := tableSchemas[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnsyncedTable, name)
	}
	return sp, nil
}

// QuoteIdent double-quotes an allow-listed SQL identifier (handling reserved words like "case" and "order").
func QuoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// EncodeRowKey deterministically encodes 1 or more primary-key column values into a canonical row ID string.
// Single-column PKs return the exact string value; composite PKs use canonical JSON array encoding
// so arbitrary characters (such as "/" or ":" in run_artifact.path) can never collide.
func EncodeRowKey(pkValues ...any) string {
	if len(pkValues) == 1 {
		return formatKeyPart(pkValues[0])
	}
	parts := make([]string, len(pkValues))
	for i, v := range pkValues {
		parts[i] = formatKeyPart(v)
	}
	b, _ := json.Marshal(parts)
	return string(b)
}

func formatKeyPart(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []byte:
		return string(x)
	case int:
		return strconv.Itoa(x)
	case int32:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	default:
		return fmt.Sprint(x)
	}
}

// RowKey computes the canonical primary key string for row in table.
func RowKey(table string, row map[string]any) (string, error) {
	sp, err := getTableSpec(table)
	if err != nil {
		return "", err
	}
	vals := make([]any, len(sp.PK))
	for i, col := range sp.PK {
		v, ok := row[col]
		if !ok {
			return "", fmt.Errorf("row for table %q missing primary key column %q", table, col)
		}
		vals[i] = v
	}
	return EncodeRowKey(vals...), nil
}

// normalizeValue converts database-scanned scalar values into consistent Go types
// across SQLite (modernc.org/sqlite) and Postgres (pgx/v5).
func normalizeValue(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case []byte:
		return string(x)
	case int:
		return int64(x)
	case int16:
		return int64(x)
	case int32:
		return int64(x)
	case int64:
		return x
	case float32:
		return float64(x)
	case float64:
		return x
	case string:
		return x
	case bool:
		if x {
			return int64(1)
		}
		return int64(0)
	default:
		return fmt.Sprint(x)
	}
}

func cloneRow(row map[string]any) map[string]any {
	out := make(map[string]any, len(row))
	for k, v := range row {
		out[k] = normalizeValue(v)
	}
	return out
}

func rowString(row map[string]any, col string) string {
	v, ok := row[col]
	if !ok || v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case []byte:
		return string(x)
	default:
		return fmt.Sprint(x)
	}
}

// EffectiveRowClass computes the exact D-10f data class for any row in any of the 44 synced tables.
// Every derivation fails closed to store.ClassLocalOnly on unknown tables, missing references, or errors.
func EffectiveRowClass(ctx context.Context, st *store.Store, table string, row map[string]any) (store.DataClass, error) {
	switch table {
	case "project":
		cls := store.DataClass(rowString(row, "data_class"))
		if !cls.Valid() {
			return store.ClassLocalOnly, fmt.Errorf("invalid project data_class %q", cls)
		}
		return cls, nil

	case "prompt_version":
		cls, err := st.EffectiveVersionClass(ctx, rowString(row, "id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "project_prompt":
		p, err := st.GetProject(ctx, rowString(row, "project_id"))
		if err != nil {
			return store.ClassLocalOnly, failClosedNotFound(err)
		}
		vCls, err := st.EffectiveVersionClass(ctx, rowString(row, "version_id"))
		if err != nil {
			return store.ClassLocalOnly, failClosedNotFound(err)
		}
		return store.MaxClass(p.DataClass, vCls), nil

	case "scenario":
		cls, err := st.EffectiveScenarioClass(ctx, rowString(row, "id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "project_scenario":
		p, err := st.GetProject(ctx, rowString(row, "project_id"))
		if err != nil {
			return store.ClassLocalOnly, failClosedNotFound(err)
		}
		sCls, err := st.EffectiveScenarioClass(ctx, rowString(row, "scenario_id"))
		if err != nil {
			return store.ClassLocalOnly, failClosedNotFound(err)
		}
		return store.MaxClass(p.DataClass, sCls), nil

	case "case":
		cls, err := st.EffectiveCaseClass(ctx, rowString(row, "id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "project_case":
		p, err := st.GetProject(ctx, rowString(row, "project_id"))
		if err != nil {
			return store.ClassLocalOnly, failClosedNotFound(err)
		}
		cCls, err := st.EffectiveCaseClass(ctx, rowString(row, "case_id"))
		if err != nil {
			return store.ClassLocalOnly, failClosedNotFound(err)
		}
		return store.MaxClass(p.DataClass, cCls), nil

	case "version_lineage":
		p, err := st.GetProject(ctx, rowString(row, "project_id"))
		if err != nil {
			return store.ClassLocalOnly, failClosedNotFound(err)
		}
		vCls, err := st.EffectiveVersionClass(ctx, rowString(row, "version_id"))
		if err != nil {
			return store.ClassLocalOnly, failClosedNotFound(err)
		}
		classes := []store.DataClass{p.DataClass, vCls}
		if parentID := rowString(row, "parent_version_id"); parentID != "" {
			pCls, err := st.EffectiveVersionClass(ctx, parentID)
			if err != nil {
				return store.ClassLocalOnly, failClosedNotFound(err)
			}
			classes = append(classes, pCls)
		}
		return store.MaxClass(classes...), nil

	case "version_floor":
		floorCls := store.DataClass(rowString(row, "data_class"))
		vCls, err := st.EffectiveVersionClass(ctx, rowString(row, "version_id"))
		if err != nil {
			return store.ClassLocalOnly, failClosedNotFound(err)
		}
		return store.MaxClass(floorCls, vCls), nil

	case "change":
		cls, err := st.EffectiveChangeClass(ctx, rowString(row, "id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "sentence":
		cls, err := st.EffectiveSentenceClass(ctx, rowString(row, "text_hash"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "change_unit":
		cls, err := st.EffectiveChangeClass(ctx, rowString(row, "change_id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "environment":
		return effectiveEnvironmentClass(ctx, st, rowString(row, "id"))

	case "experiment":
		cls, err := st.EffectiveExperimentClass(ctx, rowString(row, "id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "experiment_event", "experiment_case", "verdict", "vote":
		cls, err := st.EffectiveExperimentClass(ctx, rowString(row, "experiment_id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "run":
		cls, err := st.EffectiveRunClass(ctx, rowString(row, "id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "run_artifact", "run_context_turn", "trace_step", "grader_result", "behaviour_event":
		cls, err := st.EffectiveRunClass(ctx, rowString(row, "run_id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "guide_entry", "guide_set", "lens", "plugin", "plugin_event", "plugin_review":
		// Shared non-project-scoped catalog/metadata tables (layered guides, versioned lenses, plugin audit metadata).
		return store.ClassShareable, nil

	case "review":
		cls, err := st.EffectiveReviewClass(ctx, rowString(row, "id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "review_finding":
		rCls, err := st.EffectiveReviewClass(ctx, rowString(row, "review_id"))
		if err != nil {
			return store.ClassLocalOnly, failClosedNotFound(err)
		}
		if fixID := rowString(row, "fix_version_id"); fixID != "" {
			fCls, err := st.EffectiveVersionClass(ctx, fixID)
			if err != nil {
				return store.ClassLocalOnly, failClosedNotFound(err)
			}
			return store.MaxClass(rCls, fCls), nil
		}
		return rCls, nil

	case "analysis":
		cls, err := st.EffectiveAnalysisClass(ctx, rowString(row, "id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "claim":
		cls, err := st.EffectiveClaimClass(ctx, rowString(row, "id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "claim_event":
		cls, err := st.EffectiveClaimClass(ctx, rowString(row, "claim_id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "rule_evidence":
		cls, err := st.EffectiveRuleEvidenceClass(ctx, rowString(row, "id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "release":
		cls, err := st.EffectiveSavedReleaseClass(ctx, rowString(row, "id"), store.ReleaseCitations{})
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "deployment_smoke_test":
		cls, err := st.EffectiveSavedReleaseClass(ctx, rowString(row, "release_id"), store.ReleaseCitations{})
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "tutorial_progress":
		cls, err := st.EffectiveTutorialProgressClass(ctx, rowString(row, "id"))
		if errors.Is(err, store.ErrNotFound) {
			return store.ClassLocalOnly, nil
		}
		return cls, err

	case "placement_sweeps":
		p, err := st.GetProject(ctx, rowString(row, "project_id"))
		if err != nil {
			return store.ClassLocalOnly, failClosedNotFound(err)
		}
		vCls, err := st.EffectiveVersionClass(ctx, rowString(row, "base_version_id"))
		if err != nil {
			return store.ClassLocalOnly, failClosedNotFound(err)
		}
		return store.MaxClass(p.DataClass, vCls), nil

	case "academy_progress":
		if runID := rowString(row, "run_id"); runID != "" {
			cls, err := st.EffectiveRunClass(ctx, runID)
			if errors.Is(err, store.ErrNotFound) {
				return store.ClassLocalOnly, nil
			}
			return cls, err
		}
		return store.ClassShareable, nil

	case "contribution_receipts":
		cls := store.DataClass(rowString(row, "data_class"))
		if cls != store.ClassShareable && cls != store.ClassRedacted {
			return store.ClassLocalOnly, fmt.Errorf("invalid contribution_receipts data_class %q", cls)
		}
		return cls, nil

	case "challenge_attempts":
		var classes []store.DataClass
		if versionID := rowString(row, "version_id"); versionID != "" {
			vCls, err := st.EffectiveVersionClass(ctx, versionID)
			if err != nil {
				return store.ClassLocalOnly, failClosedNotFound(err)
			}
			classes = append(classes, vCls)
		}
		if expID := rowString(row, "experiment_id"); expID != "" {
			eCls, err := st.EffectiveExperimentClass(ctx, expID)
			if err != nil {
				return store.ClassLocalOnly, failClosedNotFound(err)
			}
			classes = append(classes, eCls)
		}
		if len(classes) == 0 {
			return store.ClassShareable, nil
		}
		return store.MaxClass(classes...), nil

	case "attestation_receipts":
		cls := store.DataClass(rowString(row, "data_class"))
		if cls != store.ClassShareable && cls != store.ClassRedacted {
			return store.ClassLocalOnly, fmt.Errorf("invalid attestation_receipts data_class %q", cls)
		}
		return cls, nil

	default:
		return store.ClassLocalOnly, fmt.Errorf("%w: %q", ErrUnsyncedTable, table)
	}
}

func failClosedNotFound(err error) error {
	if errors.Is(err, store.ErrNotFound) {
		return nil
	}
	return err
}

// effectiveEnvironmentClass determines whether an environment fingerprint row should sync:
//   - If referenced by >=1 shareable experiment or run: ClassShareable (required for FK integrity; holds no prompt content).
//   - Else if referenced by >=1 redacted experiment or run: ClassRedacted.
//   - Else if referenced ONLY by local-only experiments/runs: ClassLocalOnly (skipped so 0 local-only rows leave).
//   - Else (unreferenced standalone environment): ClassShareable.
func effectiveEnvironmentClass(ctx context.Context, st *store.Store, envID string) (store.DataClass, error) {
	expRows, err := st.DB().QueryContext(ctx, `SELECT id FROM experiment WHERE environment_id = ?`, envID)
	if err != nil {
		return store.ClassLocalOnly, err
	}
	var expIDs []string
	for expRows.Next() {
		var id string
		if err := expRows.Scan(&id); err != nil {
			expRows.Close()
			return store.ClassLocalOnly, err
		}
		expIDs = append(expIDs, id)
	}
	if err := expRows.Err(); err != nil {
		expRows.Close()
		return store.ClassLocalOnly, err
	}
	expRows.Close()

	runRows, err := st.DB().QueryContext(ctx, `SELECT id FROM run WHERE environment_id = ?`, envID)
	if err != nil {
		return store.ClassLocalOnly, err
	}
	var runIDs []string
	for runRows.Next() {
		var id string
		if err := runRows.Scan(&id); err != nil {
			runRows.Close()
			return store.ClassLocalOnly, err
		}
		runIDs = append(runIDs, id)
	}
	if err := runRows.Err(); err != nil {
		runRows.Close()
		return store.ClassLocalOnly, err
	}
	runRows.Close()

	if len(expIDs) == 0 && len(runIDs) == 0 {
		return store.ClassShareable, nil
	}

	var sawShareable, sawRedacted bool
	for _, id := range expIDs {
		cls, err := st.EffectiveExperimentClass(ctx, id)
		if err != nil {
			continue
		}
		if cls == store.ClassShareable {
			sawShareable = true
		} else if cls == store.ClassRedacted {
			sawRedacted = true
		}
	}
	for _, id := range runIDs {
		cls, err := st.EffectiveRunClass(ctx, id)
		if err != nil {
			continue
		}
		if cls == store.ClassShareable {
			sawShareable = true
		} else if cls == store.ClassRedacted {
			sawRedacted = true
		}
	}
	if sawShareable {
		return store.ClassShareable, nil
	}
	if sawRedacted {
		return store.ClassRedacted, nil
	}
	return store.ClassLocalOnly, nil
}

// extractNestedBlobHashes scans a manifest blob (JSON or TSV) for unique 64-char lowercase SHA-256 hex digests
// so referenced child file blobs are also synced or redacted.
func extractNestedBlobHashes(data []byte) []string {
	matches := reSHA256Hex.FindAllString(string(data), -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, h := range matches {
		if _, dup := seen[h]; dup {
			continue
		}
		seen[h] = struct{}{}
		out = append(out, h)
	}
	return out
}

// detectContentType infers a conservative MIME content type for egress redaction (D-12).
func detectContentType(data []byte) string {
	trimmed := strings.TrimSpace(string(data))
	if len(data) == 0 {
		return "text/plain"
	}
	if !utf8.Valid(data) {
		return "application/octet-stream"
	}
	if (strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}")) ||
		(strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]")) {
		if json.Valid(data) {
			return "application/json"
		}
	}
	return "text/plain"
}
