// Package sync implements egress-routed cloud synchronization (F-27, D-07, D-12, ADR-003, RT-12):
//   - Mandatory 44-table Postgres Row-Level Security (RLS) & non-BYPASSRLS preflight guard (M-06).
//   - Strictly append-only content-hash push/pull sync (ON CONFLICT DO NOTHING / INSERT OR IGNORE; ZERO UPDATEs, N-04).
//   - Complete D-10f data-class filtering: local-only never leaves the machine; shareable syncs bidirectionally;
//     redacted uploads publish-only redacted snapshots fail-closed via egress.Gate (D-12, ADR-003).
//   - S3-compatible content-addressed object storage sync routed through internal/egress.
package sync

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/store"
)

// CodeRLSDisabled is the canonical error code returned when cloud RLS preflight fails (403 RLS_DISABLED).
const CodeRLSDisabled = "RLS_DISABLED"

var (
	// ErrRLSDisabled is returned whenever >=1 of the 44 synced tables lacks Postgres RLS,
	// the connected database role bypasses RLS (rolbypassrls/rolsuper, M-06), or RLS inspection fails.
	// Wraps egress.ErrEgressDenied so callers can match either error (RT-12, Row 13).
	ErrRLSDisabled = fmt.Errorf("cloud sync refused (%s): %w", CodeRLSDisabled, egress.ErrEgressDenied)

	// ErrRedactionFailed aliases egress.ErrRedactionFailed for fail-closed D-12 redacted cloud sync.
	ErrRedactionFailed = egress.ErrRedactionFailed

	// ErrUnsyncedTable is returned when a sync operation targets a table outside the 44-table allow-list (e.g. audit).
	ErrUnsyncedTable = errors.New("table is not in the 44-table cloud sync allow-list")

	// ErrInvalidBlobKey is returned when an object-store key is malformed or attempts path traversal.
	ErrInvalidBlobKey = errors.New("invalid object store blob key")
)

// SyncedTables is the explicit 44-table allow-list synced between local SQLite and cloud Postgres
// (all 45 schema tables from 001_initial.sql + 002_rule_evidence.sql + 004_phase2b_extensions.sql + 005_phase2c_arena_and_recs.sql + 006_phase3_attestation.sql minus machine-local `audit`),
// ordered in strict foreign-key topological order so parents are always pushed and pulled before children.
var SyncedTables = []string{
	"project",
	"prompt_version",
	"project_prompt",
	"scenario",
	"project_scenario",
	"case",
	"project_case",
	"version_lineage",
	"version_floor",
	"change",
	"sentence",
	"change_unit",
	"environment",
	"experiment",
	"experiment_event",
	"experiment_case",
	"run",
	"run_artifact",
	"run_context_turn",
	"trace_step",
	"grader_result",
	"behaviour_event",
	"verdict",
	"vote",
	"guide_entry",
	"guide_set",
	"review",
	"review_finding",
	"lens",
	"analysis",
	"claim",
	"claim_event",
	"rule_evidence",
	"plugin",
	"plugin_event",
	"plugin_review",
	"release",
	"deployment_smoke_test",
	"tutorial_progress",
	"placement_sweeps",
	"academy_progress",
	"contribution_receipts",
	"challenge_attempts",
	"attestation_receipts",
}

// RLSStatus reports PostgreSQL Row-Level Security flags for a single synced table (pg_class).
type RLSStatus struct {
	TableName        string
	RowSecurity      bool
	ForceRowSecurity bool
}

// RLSInspector inspects PostgreSQL pg_class RLS flags and current_user bypass privileges (M-06).
type RLSInspector interface {
	InspectRLS(ctx context.Context) (statuses map[string]RLSStatus, roleBypassRLS bool, err error)
}

// rlsVerifiedKey is an unexported context key stamped ONLY after PreflightCheckRLS succeeds,
// preventing direct ObjectStore HTTP calls from bypassing the mandatory RLS preflight guard.
type rlsVerifiedKey struct{}

func withRLSVerified(ctx context.Context) context.Context {
	return context.WithValue(ctx, rlsVerifiedKey{}, true)
}

func isRLSVerified(ctx context.Context) bool {
	v, ok := ctx.Value(rlsVerifiedKey{}).(bool)
	return ok && v
}

// PreflightCheckRLS verifies that ALL 44 explicit SyncedTables have PostgreSQL Row-Level Security enabled
// (relrowsecurity = true) AND that the connected role cannot bypass RLS (rolbypassrls = false, rolsuper = false; M-06).
//
// The decision is ALWAYS routed through gate.Prepare(DestCloud, PurposeSync, ClassShareable, CloudRLSAllEnabled=allOK)
// matching security matrix Row 12 (ALLOW) vs Row 13 (DENY) so an immutable machine-local audit row is always recorded (RT-12).
// If even one table lacks RLS or the role bypasses RLS, ErrRLSDisabled (wrapping egress.ErrEgressDenied) is returned
// before any rows or blobs leave the machine.
func PreflightCheckRLS(ctx context.Context, gate *egress.Gate, inspector RLSInspector) error {
	if gate == nil {
		return fmt.Errorf("%w: egress gate is required", ErrRLSDisabled)
	}
	if inspector == nil {
		_, _ = gate.Prepare(ctx, egress.Request{
			Actor:              "sync",
			Target:             "cloud:rls_preflight",
			Destination:        "cloud",
			DestKind:           egress.DestCloud,
			Purpose:            egress.PurposeSync,
			DataClass:          store.ClassShareable,
			CloudRLSAllEnabled: false,
		}, nil)
		return fmt.Errorf("%w: RLS inspector is nil", ErrRLSDisabled)
	}

	statuses, roleBypassRLS, inspectErr := inspector.InspectRLS(ctx)
	if inspectErr != nil {
		_, _ = gate.Prepare(ctx, egress.Request{
			Actor:              "sync",
			Target:             "cloud:rls_preflight",
			Destination:        "cloud",
			DestKind:           egress.DestCloud,
			Purpose:            egress.PurposeSync,
			DataClass:          store.ClassShareable,
			CloudRLSAllEnabled: false,
		}, nil)
		return fmt.Errorf("%w: inspect pg_class RLS failed: %v", ErrRLSDisabled, inspectErr)
	}

	var disabled []string
	for _, tbl := range SyncedTables {
		st, ok := statuses[tbl]
		if !ok || !st.RowSecurity {
			disabled = append(disabled, tbl)
		}
	}

	allOK := len(disabled) == 0 && !roleBypassRLS

	_, prepErr := gate.Prepare(ctx, egress.Request{
		Actor:              "sync",
		Target:             "cloud:rls_preflight",
		Destination:        "cloud",
		DestKind:           egress.DestCloud,
		Purpose:            egress.PurposeSync,
		DataClass:          store.ClassShareable,
		CloudRLSAllEnabled: allOK,
	}, nil)

	if !allOK {
		if roleBypassRLS && len(disabled) > 0 {
			return fmt.Errorf("%w: role has BYPASSRLS/SUPERUSER privilege and RLS disabled/missing on %d table(s) [%s]",
				ErrRLSDisabled, len(disabled), strings.Join(disabled, ", "))
		}
		if roleBypassRLS {
			return fmt.Errorf("%w: connected database role has BYPASSRLS/SUPERUSER privilege (M-06)", ErrRLSDisabled)
		}
		return fmt.Errorf("%w: RLS disabled or missing on %d of %d synced table(s) [%s]",
			ErrRLSDisabled, len(disabled), len(SyncedTables), strings.Join(disabled, ", "))
	}
	if prepErr != nil {
		return fmt.Errorf("%w: %v", ErrRLSDisabled, prepErr)
	}
	return nil
}
