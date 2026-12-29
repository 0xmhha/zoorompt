package sync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

// SyncConfig captures persisted/user-supplied non-secret cloud sync parameters (F-27, N-08).
// Credentials (Postgres URL, S3 access/secret keys) ALWAYS remain strictly in Keychain.
type SyncConfig struct {
	S3Endpoint string `json:"s3Endpoint"`
	S3Bucket   string `json:"s3Bucket"`
	S3Region   string `json:"s3Region,omitempty"`
	PushOnly   bool   `json:"pushOnly,omitempty"`
	PullOnly   bool   `json:"pullOnly,omitempty"`
	Actor      string `json:"actor,omitempty"`
}

// Validate verifies non-secret SyncConfig fields without echoing sensitive URL components (N-08).
func (c SyncConfig) Validate() error {
	if c.PushOnly && c.PullOnly {
		return errors.New("sync configuration invalid: pushOnly and pullOnly cannot both be true")
	}
	endpoint := strings.TrimSpace(c.S3Endpoint)
	if endpoint == "" {
		return errors.New("sync configuration invalid: s3Endpoint is required")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" {
		return errors.New("sync configuration invalid: malformed s3Endpoint URL")
	}
	if u.User != nil {
		return errors.New("sync configuration invalid: s3Endpoint must not embed credentials (N-08)")
	}
	if strings.ToLower(u.Scheme) != "https" {
		return fmt.Errorf("sync configuration invalid: s3Endpoint must use https (got %q)", u.Scheme)
	}
	bucket := strings.TrimSpace(c.S3Bucket)
	if bucket == "" || strings.ContainsAny(bucket, "/\\?#@") {
		return fmt.Errorf("sync configuration invalid: invalid s3Bucket %q", c.S3Bucket)
	}
	return nil
}

type redactedSyncError struct {
	msg       string
	sentinels []error
}

func (e *redactedSyncError) Error() string { return e.msg }
func (e *redactedSyncError) Unwrap() []error {
	return e.sentinels
}

var syncPreservedSentinels = []error{
	ErrRLSDisabled,
	ErrRedactionFailed,
	ErrUnsyncedTable,
	ErrInvalidBlobKey,
	egress.ErrEgressDenied,
	egress.ErrSecretDetected,
	egress.ErrConsentRequired,
	egress.ErrShareableOnlyRequired,
	store.ErrBlobCorrupted,
	store.ErrBlobNotFound,
	context.Canceled,
	context.DeadlineExceeded,
}

// RedactSyncError scrubs credentials (URIs with userinfo, DSN passwords, Bearer tokens, SigV4
// credentials, and any supplied secrets.Value) from err while preserving safe sentinel matching
// via errors.Is without retaining raw unredacted driver errors (N-08).
func RedactSyncError(err error, known ...secrets.Value) error {
	if err == nil {
		return nil
	}
	redacted := redactSyncText(err.Error(), known...)
	var matched []error
	for _, s := range syncPreservedSentinels {
		if errors.Is(err, s) {
			matched = append(matched, s)
		}
	}
	return &redactedSyncError{
		msg:       redacted,
		sentinels: matched,
	}
}

// SyncRequest configures a bidirectional (or push/pull-only) cloud sync pass (F-27, D-07, D-12, ADR-003).
type SyncRequest struct {
	Store    *store.Store
	Gate     *egress.Gate
	Remote   RemoteDB
	Objects  ObjectStore
	Actor    string // defaults to "sync" for audit entries
	PushOnly bool   // if true, skips Step 3 (pull)
	PullOnly bool   // if true, skips Step 2 (push)
}

// SyncReport summarizes the deterministic outcomes of a RunSync invocation.
type SyncReport struct {
	RLSVerified         bool
	TablesChecked       int
	RowsPushed          int
	BlobsPushed         int
	RedactedRowsPushed  int
	RedactedBlobsPushed int
	RowsPulled          int
	BlobsPulled         int
	SkippedLocalOnly    int
	SkippedRedactedPull int
	PushedByTable       map[string]int
	PulledByTable       map[string]int
}

// TotalRowsPushed returns the combined count of shareable and redacted rows inserted remotely.
func (r SyncReport) TotalRowsPushed() int {
	return r.RowsPushed + r.RedactedRowsPushed
}

// TotalBlobsPushed returns the combined count of shareable and redacted blobs uploaded to object storage.
func (r SyncReport) TotalBlobsPushed() int {
	return r.BlobsPushed + r.RedactedBlobsPushed
}

type pendingRow struct {
	table string
	key   string
	row   map[string]any
}

type stagedBlob struct {
	key  string
	data []byte
}

// RunSync executes a full cloud sync pass strictly enforcing F-27, D-07, D-10f, D-12, ADR-003, N-01, N-04, and RT-12:
//  1. Mandatory PreflightCheckRLS across all 44 SyncedTables + non-BYPASSRLS role check routed via egress.Gate.
//     Aborts immediately with ErrRLSDisabled (0 rows/blobs sent, audit recorded) if any check fails.
//  2. Push local rows & blobs classified dynamically under D-10f:
//     - local-only: unconditionally skipped (0 rows, 0 blobs, counted in SkippedLocalOnly).
//     - shareable: authorized via egress.Gate (Row 12 + INF-15 secret scan), pushed idempotently (ON CONFLICT DO NOTHING)
//       with blobs under blobs/<sha256>.
//     - redacted (D-12, ADR-003): staged fail-closed via egress.Gate invoking local Redactor; if redactor is absent or errors,
//       aborts with ErrRedactionFailed and 0 redacted rows/blobs uploaded; otherwise uploads redacted blobs under
//       redacted/<redacted-sha256> and remapped outbound rows without ever mutating local SQLite or local blobs/.
//  3. Pull remote shareable rows & blobs lacking locally (INSERT OR IGNORE, never overwriting local unredacted rows,
//     skipping redacted publish-only snapshots, verifying SHA-256 integrity of every pulled blob).
//  4. Machine-local `audit` table is NEVER pushed or pulled.
func RunSync(ctx context.Context, req SyncRequest) (SyncReport, error) {
	report := SyncReport{
		PushedByTable: make(map[string]int),
		PulledByTable: make(map[string]int),
	}

	if req.Store == nil {
		return report, errors.New("local store is required for sync")
	}
	if req.Gate == nil {
		return report, errors.New("egress gate is required for sync (N-01)")
	}
	if req.Remote == nil {
		return report, errors.New("remote database is required for sync")
	}
	if req.Objects == nil {
		return report, errors.New("object store is required for sync")
	}
	if req.PushOnly && req.PullOnly {
		return report, errors.New("sync request invalid: pushOnly and pullOnly cannot both be true")
	}

	actor := req.Actor
	if actor == "" {
		actor = "sync"
	}

	// Step 1: Mandatory 44-table Postgres RLS & non-BYPASSRLS preflight routed through egress (RT-12, M-06).
	if err := PreflightCheckRLS(ctx, req.Gate, req.Remote); err != nil {
		return report, RedactSyncError(err)
	}
	report.RLSVerified = true
	report.TablesChecked = len(SyncedTables)
	ctx = withRLSVerified(ctx)

	// Step 2: Push local rows & blobs classified dynamically under D-10f.
	if !req.PullOnly {
		if err := pushLocal(ctx, req, actor, &report); err != nil {
			return report, RedactSyncError(err)
		}
	}

	// Step 3: Pull remote shareable rows & blobs lacking locally (INSERT OR IGNORE, SHA-256 verified).
	if !req.PushOnly {
		if err := pullRemote(ctx, req, &report); err != nil {
			return report, RedactSyncError(err)
		}
	}

	return report, nil
}

// pushLocal executes Step 2 of RunSync: D-10f classification, shareable push, and fail-closed redacted push.
func pushLocal(ctx context.Context, req SyncRequest, actor string, report *SyncReport) error {
	var shareableMissing []pendingRow
	var shareableExisting []pendingRow
	var redactedMissing []pendingRow

	// Phase 2A: Scan all 44 synced tables in FK topological order and classify every row via D-10f.
	for _, table := range SyncedTables {
		localRows, err := listLocalRows(ctx, req.Store, table)
		if err != nil {
			return fmt.Errorf("read local table %s: %w", table, err)
		}
		if len(localRows) == 0 {
			continue
		}
		remoteIDs, err := req.Remote.ListIDs(ctx, table)
		if err != nil {
			return fmt.Errorf("list remote IDs for %s: %w", table, err)
		}

		for _, row := range localRows {
			key, err := RowKey(table, row)
			if err != nil {
				return err
			}
			cls, err := EffectiveRowClass(ctx, req.Store, table, row)
			if err != nil {
				return fmt.Errorf("derive D-10f class for %s(%s): %w", table, key, err)
			}

			switch cls {
			case store.ClassLocalOnly:
				report.SkippedLocalOnly++
				continue

			case store.ClassShareable:
				item := pendingRow{table: table, key: key, row: row}
				if remoteIDs[key] {
					shareableExisting = append(shareableExisting, item)
				} else {
					shareableMissing = append(shareableMissing, item)
				}

			case store.ClassRedacted:
				if !remoteIDs[key] {
					redactedMissing = append(redactedMissing, pendingRow{table: table, key: key, row: row})
				}

			default:
				// Fail closed on any unrecognized class.
				report.SkippedLocalOnly++
			}
		}
	}

	// Phase 2B: Push shareable blobs & rows (Row 12 ALLOW + INF-15 secret scan + audit).
	checkedShareableBlobs := make(map[string]bool)
	var pushShareableBlob func(hash string, isManifest bool) error
	pushShareableBlob = func(hash string, isManifest bool) error {
		if hash == "" || store.ValidateHash(hash) != nil {
			return nil
		}
		if checkedShareableBlobs[hash] {
			return nil
		}
		if !req.Store.Blobs().Exists(hash) {
			return nil
		}
		checkedShareableBlobs[hash] = true

		rawBytes, err := req.Store.Blobs().Get(hash)
		if err != nil {
			return fmt.Errorf("read local blob %s: %w", hash, err)
		}

		// If this blob is a manifest (e.g. prompt_version.manifest_blob), ensure child file blobs are pushed first.
		if isManifest {
			for _, childHash := range extractNestedBlobHashes(rawBytes) {
				if childHash != hash && req.Store.Blobs().Exists(childHash) {
					if err := pushShareableBlob(childHash, false); err != nil {
						return err
					}
				}
			}
		}

		objKey, err := ShareableBlobKey(hash)
		if err != nil {
			return err
		}
		exists, err := req.Objects.HasBlob(ctx, objKey)
		if err != nil {
			return fmt.Errorf("check remote blob %s: %w", objKey, err)
		}
		if exists {
			return nil
		}

		prep, err := req.Gate.Prepare(ctx, egress.Request{
			Actor:              actor,
			Target:             "blob:" + hash,
			Destination:        "cloud",
			DestKind:           egress.DestCloud,
			Purpose:            egress.PurposeSync,
			DataClass:          store.ClassShareable,
			CloudRLSAllEnabled: true,
			ContentType:        detectContentType(rawBytes),
		}, rawBytes)
		if err != nil {
			return err
		}
		if err := req.Objects.PutBlob(ctx, objKey, prep.Payload); err != nil {
			return fmt.Errorf("upload shareable blob %s: %w", objKey, err)
		}
		report.BlobsPushed++
		return nil
	}

	// Ensure blobs for already-present shareable rows exist remotely (crash-resilient & idempotent).
	for _, item := range shareableExisting {
		sp, _ := getTableSpec(item.table)
		for _, col := range sp.BlobCols {
			if err := pushShareableBlob(rowString(item.row, col), sp.manifestSet[col]); err != nil {
				return err
			}
		}
	}

	for _, item := range shareableMissing {
		sp, _ := getTableSpec(item.table)
		for _, col := range sp.BlobCols {
			if err := pushShareableBlob(rowString(item.row, col), sp.manifestSet[col]); err != nil {
				return err
			}
		}

		rowJSON, err := json.Marshal(item.row)
		if err != nil {
			return fmt.Errorf("marshal row %s(%s): %w", item.table, item.key, err)
		}
		if _, err := req.Gate.Prepare(ctx, egress.Request{
			Actor:              actor,
			Target:             fmt.Sprintf("row:%s:%s", item.table, item.key),
			Destination:        "cloud",
			DestKind:           egress.DestCloud,
			Purpose:            egress.PurposeSync,
			DataClass:          store.ClassShareable,
			CloudRLSAllEnabled: true,
			ContentType:        "application/json",
		}, rowJSON); err != nil {
			return err
		}

		if err := req.Remote.InsertRow(ctx, item.table, item.row); err != nil {
			return fmt.Errorf("push shareable row %s(%s): %w", item.table, item.key, err)
		}
		report.RowsPushed++
		report.PushedByTable[item.table]++
	}

	// Phase 2C: Staged fail-closed publish-only redacted push (D-12, ADR-003).
	// ALL blobs and text fields are redacted through egress.Gate in memory BEFORE a single redacted byte
	// or row is transmitted to cloud, guaranteeing atomic fail-closed refusal if redaction fails.
	if len(redactedMissing) == 0 {
		return nil
	}

	redactedHashMap := make(map[string]string) // origHash -> redactedHash
	stagedBlobSeen := make(map[string]bool)
	var stagedBlobs []stagedBlob
	var stagedRows []pendingRow

	var stageRedactedBlob func(origHash string, isManifest bool) (string, error)
	stageRedactedBlob = func(origHash string, isManifest bool) (string, error) {
		if origHash == "" || store.ValidateHash(origHash) != nil {
			return origHash, nil
		}
		if rHash, ok := redactedHashMap[origHash]; ok {
			return rHash, nil
		}
		if !req.Store.Blobs().Exists(origHash) {
			return origHash, nil
		}

		rawBytes, err := req.Store.Blobs().Get(origHash)
		if err != nil {
			return "", fmt.Errorf("read local redacted blob %s: %w", origHash, err)
		}

		candidate := make([]byte, len(rawBytes))
		copy(candidate, rawBytes)

		// If this is a manifest blob, redact every child file blob first and remap child hashes in memory.
		if isManifest {
			manifestStr := string(candidate)
			for _, childHash := range extractNestedBlobHashes(rawBytes) {
				if childHash != origHash && req.Store.Blobs().Exists(childHash) {
					rChildHash, err := stageRedactedBlob(childHash, false)
					if err != nil {
						return "", err
					}
					manifestStr = strings.ReplaceAll(manifestStr, childHash, rChildHash)
				}
			}
			candidate = []byte(manifestStr)
		}

		prep, err := req.Gate.Prepare(ctx, egress.Request{
			Actor:              actor,
			Target:             "blob:redacted:" + origHash,
			Destination:        "cloud",
			DestKind:           egress.DestCloud,
			Purpose:            egress.PurposeSync,
			DataClass:          store.ClassRedacted,
			CloudRLSAllEnabled: true,
			ContentType:        detectContentType(candidate),
		}, candidate)
		if err != nil {
			return "", err
		}

		redactedHash := store.HashBytes(prep.Payload)
		objKey, err := RedactedBlobKey(redactedHash)
		if err != nil {
			return "", err
		}
		redactedHashMap[origHash] = redactedHash
		if !stagedBlobSeen[objKey] {
			stagedBlobSeen[objKey] = true
			stagedBlobs = append(stagedBlobs, stagedBlob{key: objKey, data: prep.Payload})
		}
		return redactedHash, nil
	}

	for _, item := range redactedMissing {
		sp, _ := getTableSpec(item.table)
		outRow := cloneRow(item.row)
		redactedAny := false

		for _, col := range sp.BlobCols {
			origHash := rowString(outRow, col)
			if origHash != "" && store.ValidateHash(origHash) == nil && req.Store.Blobs().Exists(origHash) {
				rHash, err := stageRedactedBlob(origHash, sp.manifestSet[col])
				if err != nil {
					return err
				}
				outRow[col] = rHash
				redactedAny = true
			}
		}

		for _, col := range sp.TextCols {
			val := rowString(outRow, col)
			if val == "" {
				continue
			}
			prep, err := req.Gate.Prepare(ctx, egress.Request{
				Actor:              actor,
				Target:             fmt.Sprintf("row:redacted:%s:%s:%s", item.table, item.key, col),
				Destination:        "cloud",
				DestKind:           egress.DestCloud,
				Purpose:            egress.PurposeSync,
				DataClass:          store.ClassRedacted,
				CloudRLSAllEnabled: true,
				ContentType:        "text/plain",
			}, []byte(val))
			if err != nil {
				return err
			}
			outRow[col] = string(prep.Payload)
			redactedAny = true
		}

		// Even metadata/join rows of a redacted project must pass fail-closed redaction authorization (D-12).
		if !redactedAny {
			if _, err := req.Gate.Prepare(ctx, egress.Request{
				Actor:              actor,
				Target:             fmt.Sprintf("row:redacted:%s:%s", item.table, item.key),
				Destination:        "cloud",
				DestKind:           egress.DestCloud,
				Purpose:            egress.PurposeSync,
				DataClass:          store.ClassRedacted,
				CloudRLSAllEnabled: true,
				ContentType:        "text/plain",
			}, []byte(item.key)); err != nil {
				return err
			}
		}

		stagedRows = append(stagedRows, pendingRow{table: item.table, key: item.key, row: outRow})
	}

	// Commit staged publish-only redacted blobs and rows only after ALL redactions succeeded.
	for _, sb := range stagedBlobs {
		exists, err := req.Objects.HasBlob(ctx, sb.key)
		if err != nil {
			return fmt.Errorf("check redacted remote blob %s: %w", sb.key, err)
		}
		if exists {
			continue
		}
		if err := req.Objects.PutBlob(ctx, sb.key, sb.data); err != nil {
			return fmt.Errorf("upload redacted blob %s: %w", sb.key, err)
		}
		report.RedactedBlobsPushed++
	}

	for _, sr := range stagedRows {
		if err := req.Remote.InsertRow(ctx, sr.table, sr.row); err != nil {
			return fmt.Errorf("push redacted row %s(%s): %w", sr.table, sr.key, err)
		}
		report.RedactedRowsPushed++
		report.PushedByTable[sr.table]++
	}

	return nil
}

// pullRemote executes Step 3 of RunSync: pulls remote shareable rows & verified blobs missing locally,
// skipping publish-only redacted copies (ADR-003) and never overwriting local rows (INSERT OR IGNORE).
func pullRemote(ctx context.Context, req SyncRequest, report *SyncReport) error {
	// Fetch remote rows across all 44 tables so we can apply exact D-10f shareable-only pull classification
	// across membership tables (project_prompt, project_scenario, project_case, version_floor, etc.).
	remoteAll := make(map[string][]map[string]any, len(SyncedTables))
	localIDsByTable := make(map[string]map[string]bool, len(SyncedTables))
	for _, table := range SyncedTables {
		localIDs, err := listLocalIDs(ctx, req.Store, table)
		if err != nil {
			return fmt.Errorf("list local IDs for %s: %w", table, err)
		}
		localIDsByTable[table] = localIDs

		rows, err := req.Remote.FetchMissingRows(ctx, table, nil)
		if err != nil {
			return fmt.Errorf("fetch remote rows for %s: %w", table, err)
		}
		remoteAll[table] = rows
	}

	// Classify remote objects under D-10f (also factoring in existing local non-shareable projects).
	filter, err := buildShareablePullFilter(ctx, req.Store, remoteAll)
	if err != nil {
		return err
	}

	pulledBlobs := make(map[string]bool)
	var pullShareableBlob func(hash string, isManifest bool) (isRedactedOnly bool, err error)
	pullShareableBlob = func(hash string, isManifest bool) (bool, error) {
		if hash == "" || store.ValidateHash(hash) != nil {
			return false, nil
		}
		if pulledBlobs[hash] {
			return false, nil
		}
		if req.Store.Blobs().Exists(hash) {
			pulledBlobs[hash] = true
			if isManifest {
				raw, err := req.Store.Blobs().Get(hash)
				if err == nil {
					for _, childHash := range extractNestedBlobHashes(raw) {
						if childHash != hash {
							if redOnly, err := pullShareableBlob(childHash, false); err != nil || redOnly {
								return redOnly, err
							}
						}
					}
				}
			}
			return false, nil
		}

		objKey, err := ShareableBlobKey(hash)
		if err != nil {
			return false, err
		}
		exists, err := req.Objects.HasBlob(ctx, objKey)
		if err != nil {
			return false, fmt.Errorf("check remote blob %s: %w", objKey, err)
		}
		if !exists {
			// Check whether the hash exists only under redacted/<hash> (publish-only snapshot per ADR-003).
			redKey, rErr := RedactedBlobKey(hash)
			if rErr == nil {
				if hasRed, hErr := req.Objects.HasBlob(ctx, redKey); hErr == nil && hasRed {
					return true, nil
				}
			}
			return false, nil
		}

		data, err := req.Objects.GetBlob(ctx, objKey)
		if err != nil {
			return false, fmt.Errorf("fetch remote blob %s: %w", objKey, err)
		}
		// Mandatory SHA-256 integrity verification before writing pulled blob to local CAS.
		if gotHash := store.HashBytes(data); gotHash != hash {
			return false, fmt.Errorf("%w: pulled blob %s had sha256 %s", store.ErrBlobCorrupted, hash, gotHash)
		}

		if _, written, err := req.Store.Blobs().Put(data); err != nil {
			return false, fmt.Errorf("store pulled blob %s: %w", hash, err)
		} else if written {
			report.BlobsPulled++
		}
		pulledBlobs[hash] = true

		if isManifest {
			for _, childHash := range extractNestedBlobHashes(data) {
				if childHash != hash {
					if redOnly, err := pullShareableBlob(childHash, false); err != nil || redOnly {
						return redOnly, err
					}
				}
			}
		}
		return false, nil
	}

	// Pull in strict FK topological order (SyncedTables).
	for _, table := range SyncedTables {
		sp, _ := getTableSpec(table)
		localIDs := localIDsByTable[table]
		for _, row := range remoteAll[table] {
			key, err := RowKey(table, row)
			if err != nil {
				return err
			}
			if localIDs[key] {
				continue // already present locally; never overwrite local rows (N-04)
			}
			if !filter.allow(table, row) {
				report.SkippedRedactedPull++
				continue
			}

			// Pull and SHA-256-verify all blobs referenced by this shareable row before inserting the row.
			skipRedacted := false
			for _, col := range sp.BlobCols {
				redOnly, err := pullShareableBlob(rowString(row, col), sp.manifestSet[col])
				if err != nil {
					return err
				}
				if redOnly {
					skipRedacted = true
					break
				}
			}
			if skipRedacted {
				report.SkippedRedactedPull++
				continue
			}

			inserted, err := insertLocalRowIgnore(ctx, req.Store, sp, row)
			if err != nil {
				return fmt.Errorf("pull row into local %s(%s): %w", table, key, err)
			}
			if inserted {
				report.RowsPulled++
				report.PulledByTable[table]++
				localIDs[key] = true
			}
		}
	}

	return nil
}

// shareablePullFilter classifies remote rows under D-10f so cloud pull ONLY imports strictly shareable
// rows and skips redacted publish-only snapshots (ADR-003) and any non-shareable descendants.
type shareablePullFilter struct {
	nonShareableProjects    map[string]bool
	shareableProjects       map[string]bool
	nonShareableVersions    map[string]bool
	shareableVersions       map[string]bool
	nonShareableScenarios   map[string]bool
	shareableScenarios      map[string]bool
	nonShareableCases       map[string]bool
	shareableCases          map[string]bool
	nonShareableChanges     map[string]bool
	shareableChanges        map[string]bool
	nonShareableSentences   map[string]bool
	shareableSentences      map[string]bool
	nonShareableExperiments map[string]bool
	shareableExperiments    map[string]bool
	nonShareableRuns        map[string]bool
	shareableRuns           map[string]bool
	nonShareableReviews     map[string]bool
	shareableReviews        map[string]bool
	nonShareableAnalyses    map[string]bool
	shareableAnalyses       map[string]bool
	nonShareableClaims      map[string]bool
	shareableClaims         map[string]bool
	nonShareableReleases    map[string]bool
	shareableReleases       map[string]bool
	nonShareableEnvs        map[string]bool
}

func buildShareablePullFilter(ctx context.Context, st *store.Store, remote map[string][]map[string]any) (*shareablePullFilter, error) {
	f := &shareablePullFilter{
		nonShareableProjects:    make(map[string]bool),
		shareableProjects:       make(map[string]bool),
		nonShareableVersions:    make(map[string]bool),
		shareableVersions:       make(map[string]bool),
		nonShareableScenarios:   make(map[string]bool),
		shareableScenarios:      make(map[string]bool),
		nonShareableCases:       make(map[string]bool),
		shareableCases:          make(map[string]bool),
		nonShareableChanges:     make(map[string]bool),
		shareableChanges:        make(map[string]bool),
		nonShareableSentences:   make(map[string]bool),
		shareableSentences:      make(map[string]bool),
		nonShareableExperiments: make(map[string]bool),
		shareableExperiments:    make(map[string]bool),
		nonShareableRuns:        make(map[string]bool),
		shareableRuns:           make(map[string]bool),
		nonShareableReviews:     make(map[string]bool),
		shareableReviews:        make(map[string]bool),
		nonShareableAnalyses:    make(map[string]bool),
		shareableAnalyses:       make(map[string]bool),
		nonShareableClaims:      make(map[string]bool),
		shareableClaims:         make(map[string]bool),
		nonShareableReleases:    make(map[string]bool),
		shareableReleases:       make(map[string]bool),
		nonShareableEnvs:        make(map[string]bool),
	}

	// Include existing local projects so pulling remote descendants of a local non-shareable project is also blocked.
	localProjects, err := st.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range localProjects {
		if p.DataClass == store.ClassShareable {
			f.shareableProjects[p.ID] = true
		} else {
			f.nonShareableProjects[p.ID] = true
		}
	}

	// 1. Projects
	for _, r := range remote["project"] {
		id := rowString(r, "id")
		if store.DataClass(rowString(r, "data_class")) == store.ClassShareable {
			f.shareableProjects[id] = true
		} else {
			f.nonShareableProjects[id] = true
		}
	}

	// 2. Prompt versions via project_prompt & version_floor
	verHasShareable := make(map[string]bool)
	for _, r := range remote["project_prompt"] {
		pid := rowString(r, "project_id")
		vid := rowString(r, "version_id")
		if f.nonShareableProjects[pid] || !f.shareableProjects[pid] {
			f.nonShareableVersions[vid] = true
		} else {
			verHasShareable[vid] = true
		}
	}
	for _, r := range remote["version_floor"] {
		vid := rowString(r, "version_id")
		if store.DataClass(rowString(r, "data_class")) != store.ClassShareable {
			f.nonShareableVersions[vid] = true
		}
	}
	for _, r := range remote["prompt_version"] {
		vid := rowString(r, "id")
		if f.nonShareableVersions[vid] || !verHasShareable[vid] {
			f.nonShareableVersions[vid] = true
		} else {
			f.shareableVersions[vid] = true
		}
	}

	// 3. Scenarios via project_scenario
	scHasShareable := make(map[string]bool)
	for _, r := range remote["project_scenario"] {
		pid := rowString(r, "project_id")
		sid := rowString(r, "scenario_id")
		if f.nonShareableProjects[pid] || !f.shareableProjects[pid] {
			f.nonShareableScenarios[sid] = true
		} else {
			scHasShareable[sid] = true
		}
	}
	for _, r := range remote["scenario"] {
		sid := rowString(r, "id")
		if f.nonShareableScenarios[sid] || !scHasShareable[sid] {
			f.nonShareableScenarios[sid] = true
		} else {
			f.shareableScenarios[sid] = true
		}
	}

	// 4. Cases via project_case + wrapped scenario_id
	caseHasShareable := make(map[string]bool)
	for _, r := range remote["project_case"] {
		pid := rowString(r, "project_id")
		cid := rowString(r, "case_id")
		if f.nonShareableProjects[pid] || !f.shareableProjects[pid] {
			f.nonShareableCases[cid] = true
		} else {
			caseHasShareable[cid] = true
		}
	}
	for _, r := range remote["case"] {
		cid := rowString(r, "id")
		sid := rowString(r, "scenario_id")
		if f.nonShareableCases[cid] || !caseHasShareable[cid] || (sid != "" && f.nonShareableScenarios[sid]) {
			f.nonShareableCases[cid] = true
		} else {
			f.shareableCases[cid] = true
		}
	}

	// 5. Changes
	for _, r := range remote["change"] {
		id := rowString(r, "id")
		aVer := rowString(r, "a_version")
		bVer := rowString(r, "b_version")
		if f.nonShareableVersions[aVer] || f.nonShareableVersions[bVer] || !f.shareableVersions[aVer] || !f.shareableVersions[bVer] {
			f.nonShareableChanges[id] = true
		} else {
			f.shareableChanges[id] = true
		}
	}

	// 6. Sentences via change_unit
	sentHasShareable := make(map[string]bool)
	for _, r := range remote["change_unit"] {
		chID := rowString(r, "change_id")
		isBad := f.nonShareableChanges[chID] || !f.shareableChanges[chID]
		for _, h := range []string{rowString(r, "a_text_hash"), rowString(r, "b_text_hash")} {
			if h == "" {
				continue
			}
			if isBad {
				f.nonShareableSentences[h] = true
			} else {
				sentHasShareable[h] = true
			}
		}
	}
	for _, r := range remote["sentence"] {
		h := rowString(r, "text_hash")
		if f.nonShareableSentences[h] || !sentHasShareable[h] {
			f.nonShareableSentences[h] = true
		} else {
			f.shareableSentences[h] = true
		}
	}

	// 7. Experiments via project, change, and experiment_case
	expHasBadCase := make(map[string]bool)
	for _, r := range remote["experiment_case"] {
		eid := rowString(r, "experiment_id")
		cid := rowString(r, "case_id")
		if f.nonShareableCases[cid] || !f.shareableCases[cid] {
			expHasBadCase[eid] = true
		}
	}
	for _, r := range remote["experiment"] {
		eid := rowString(r, "id")
		pid := rowString(r, "project_id")
		chID := rowString(r, "change_id")
		if f.nonShareableProjects[pid] || !f.shareableProjects[pid] || f.nonShareableChanges[chID] || !f.shareableChanges[chID] || expHasBadCase[eid] {
			f.nonShareableExperiments[eid] = true
		} else {
			f.shareableExperiments[eid] = true
		}
	}

	// 8. Runs
	for _, r := range remote["run"] {
		rid := rowString(r, "id")
		kind := rowString(r, "run_kind")
		if kind == "experiment" {
			eid := rowString(r, "experiment_id")
			if f.nonShareableExperiments[eid] || !f.shareableExperiments[eid] {
				f.nonShareableRuns[rid] = true
			} else {
				f.shareableRuns[rid] = true
			}
		} else {
			pid := rowString(r, "project_id")
			vid := rowString(r, "version_id")
			cid := rowString(r, "case_id")
			sid := rowString(r, "scenario_id")
			bad := f.nonShareableProjects[pid] || !f.shareableProjects[pid] ||
				f.nonShareableVersions[vid] || !f.shareableVersions[vid] ||
				(cid != "" && (f.nonShareableCases[cid] || !f.shareableCases[cid])) ||
				(sid != "" && (f.nonShareableScenarios[sid] || !f.shareableScenarios[sid]))
			if bad {
				f.nonShareableRuns[rid] = true
			} else {
				f.shareableRuns[rid] = true
			}
		}
	}

	// 9. Environments referenced only by non-shareable experiments/runs
	envShareableRef := make(map[string]bool)
	envBadRef := make(map[string]bool)
	for _, r := range remote["experiment"] {
		eid := rowString(r, "id")
		envID := rowString(r, "environment_id")
		if f.shareableExperiments[eid] {
			envShareableRef[envID] = true
		} else {
			envBadRef[envID] = true
		}
	}
	for _, r := range remote["run"] {
		rid := rowString(r, "id")
		envID := rowString(r, "environment_id")
		if envID == "" {
			continue
		}
		if f.shareableRuns[rid] {
			envShareableRef[envID] = true
		} else {
			envBadRef[envID] = true
		}
	}
	for envID := range envBadRef {
		if !envShareableRef[envID] {
			f.nonShareableEnvs[envID] = true
		}
	}

	// 10. Reviews, analyses, claims (including followup_experiment_id), releases
	for _, r := range remote["review"] {
		id := rowString(r, "id")
		pid := rowString(r, "project_id")
		vid := rowString(r, "version_id")
		if f.nonShareableProjects[pid] || !f.shareableProjects[pid] || f.nonShareableVersions[vid] || !f.shareableVersions[vid] {
			f.nonShareableReviews[id] = true
		} else {
			f.shareableReviews[id] = true
		}
	}
	for _, r := range remote["analysis"] {
		id := rowString(r, "id")
		eid := rowString(r, "experiment_id")
		if f.nonShareableExperiments[eid] || !f.shareableExperiments[eid] {
			f.nonShareableAnalyses[id] = true
		} else {
			f.shareableAnalyses[id] = true
		}
	}
	for _, r := range remote["claim"] {
		id := rowString(r, "id")
		aid := rowString(r, "analysis_id")
		if f.nonShareableAnalyses[aid] || !f.shareableAnalyses[aid] {
			f.nonShareableClaims[id] = true
		} else {
			f.shareableClaims[id] = true
		}
	}
	for _, r := range remote["claim_event"] {
		cid := rowString(r, "claim_id")
		fid := rowString(r, "followup_experiment_id")
		if fid != "" && (f.nonShareableExperiments[fid] || !f.shareableExperiments[fid]) {
			f.nonShareableClaims[cid] = true
			delete(f.shareableClaims, cid)
		}
	}
	for _, r := range remote["release"] {
		id := rowString(r, "id")
		pid := rowString(r, "project_id")
		vid := rowString(r, "version_id")
		if f.nonShareableProjects[pid] || !f.shareableProjects[pid] || f.nonShareableVersions[vid] || !f.shareableVersions[vid] {
			f.nonShareableReleases[id] = true
		} else {
			f.shareableReleases[id] = true
		}
	}

	return f, nil
}

func (f *shareablePullFilter) allow(table string, row map[string]any) bool {
	switch table {
	case "project":
		return store.DataClass(rowString(row, "data_class")) == store.ClassShareable
	case "prompt_version":
		return f.shareableVersions[rowString(row, "id")]
	case "project_prompt":
		return f.shareableProjects[rowString(row, "project_id")] && f.shareableVersions[rowString(row, "version_id")]
	case "scenario":
		return f.shareableScenarios[rowString(row, "id")]
	case "project_scenario":
		return f.shareableProjects[rowString(row, "project_id")] && f.shareableScenarios[rowString(row, "scenario_id")]
	case "case":
		return f.shareableCases[rowString(row, "id")]
	case "project_case":
		return f.shareableProjects[rowString(row, "project_id")] && f.shareableCases[rowString(row, "case_id")]
	case "version_lineage":
		pid := rowString(row, "project_id")
		vid := rowString(row, "version_id")
		parentID := rowString(row, "parent_version_id")
		return f.shareableProjects[pid] && f.shareableVersions[vid] && (parentID == "" || f.shareableVersions[parentID])
	case "version_floor":
		return store.DataClass(rowString(row, "data_class")) == store.ClassShareable && f.shareableVersions[rowString(row, "version_id")]
	case "change":
		return f.shareableChanges[rowString(row, "id")]
	case "sentence":
		return f.shareableSentences[rowString(row, "text_hash")]
	case "change_unit":
		return f.shareableChanges[rowString(row, "change_id")]
	case "environment":
		return !f.nonShareableEnvs[rowString(row, "id")]
	case "experiment":
		return f.shareableExperiments[rowString(row, "id")]
	case "experiment_event", "experiment_case", "verdict", "vote":
		return f.shareableExperiments[rowString(row, "experiment_id")]
	case "run":
		return f.shareableRuns[rowString(row, "id")]
	case "run_artifact", "run_context_turn", "trace_step", "grader_result", "behaviour_event":
		return f.shareableRuns[rowString(row, "run_id")]
	case "guide_entry", "guide_set", "lens", "plugin", "plugin_event", "plugin_review":
		return true
	case "review":
		return f.shareableReviews[rowString(row, "id")]
	case "review_finding":
		fixID := rowString(row, "fix_version_id")
		return f.shareableReviews[rowString(row, "review_id")] && (fixID == "" || f.shareableVersions[fixID])
	case "analysis":
		return f.shareableAnalyses[rowString(row, "id")]
	case "claim":
		return f.shareableClaims[rowString(row, "id")] && !f.nonShareableClaims[rowString(row, "id")]
	case "claim_event":
		cid := rowString(row, "claim_id")
		return f.shareableClaims[cid] && !f.nonShareableClaims[cid]
	case "rule_evidence":
		eid := rowString(row, "experiment_id")
		cid := rowString(row, "claim_id")
		return f.shareableExperiments[eid] && (cid == "" || (f.shareableClaims[cid] && !f.nonShareableClaims[cid]))
	case "release":
		return f.shareableReleases[rowString(row, "id")]
	case "deployment_smoke_test":
		return f.shareableReleases[rowString(row, "release_id")]
	case "tutorial_progress":
		return f.shareableVersions[rowString(row, "version_id")] && f.shareableRuns[rowString(row, "run_id")]
	case "placement_sweeps":
		return f.shareableProjects[rowString(row, "project_id")] && f.shareableVersions[rowString(row, "base_version_id")]
	case "academy_progress":
		rid := rowString(row, "run_id")
		return rid == "" || f.shareableRuns[rid]
	case "contribution_receipts":
		return store.DataClass(rowString(row, "data_class")) == store.ClassShareable
	case "challenge_attempts":
		vid := rowString(row, "version_id")
		eid := rowString(row, "experiment_id")
		return (vid == "" || f.shareableVersions[vid]) && (eid == "" || f.shareableExperiments[eid])
	case "attestation_receipts":
		return store.DataClass(rowString(row, "data_class")) == store.ClassShareable
	default:
		return false
	}
}

// --- Local SQLite Strictly Append-Only Helpers (ZERO UPDATE statements, N-04) ---

func listLocalIDs(ctx context.Context, st *store.Store, table string) (map[string]bool, error) {
	sp, err := getTableSpec(table)
	if err != nil {
		return nil, err
	}
	pkCols := make([]string, len(sp.PK))
	for i, col := range sp.PK {
		pkCols[i] = QuoteIdent(col)
	}
	query := fmt.Sprintf("SELECT %s FROM %s", strings.Join(pkCols, ", "), QuoteIdent(sp.Name))

	rows, err := st.DB().QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := make(map[string]bool)
	scanVals := make([]any, len(sp.PK))
	scanPtrs := make([]any, len(sp.PK))
	for i := range scanVals {
		scanPtrs[i] = &scanVals[i]
	}
	for rows.Next() {
		if err := rows.Scan(scanPtrs...); err != nil {
			return nil, err
		}
		norm := make([]any, len(scanVals))
		for i, v := range scanVals {
			norm[i] = normalizeValue(v)
		}
		ids[EncodeRowKey(norm...)] = true
	}
	return ids, rows.Err()
}

func listLocalRows(ctx context.Context, st *store.Store, table string) ([]map[string]any, error) {
	sp, err := getTableSpec(table)
	if err != nil {
		return nil, err
	}
	cols := make([]string, len(sp.Columns))
	for i, col := range sp.Columns {
		cols[i] = QuoteIdent(col)
	}
	orderCols := make([]string, len(sp.PK))
	for i, col := range sp.PK {
		orderCols[i] = QuoteIdent(col)
	}
	query := fmt.Sprintf(
		"SELECT %s FROM %s ORDER BY %s ASC",
		strings.Join(cols, ", "),
		QuoteIdent(sp.Name),
		strings.Join(orderCols, ", "),
	)

	rows, err := st.DB().QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []map[string]any
	scanVals := make([]any, len(sp.Columns))
	scanPtrs := make([]any, len(sp.Columns))
	for i := range scanVals {
		scanPtrs[i] = &scanVals[i]
	}
	for rows.Next() {
		if err := rows.Scan(scanPtrs...); err != nil {
			return nil, err
		}
		rowMap := make(map[string]any, len(sp.Columns))
		for i, col := range sp.Columns {
			rowMap[col] = normalizeValue(scanVals[i])
		}
		out = append(out, rowMap)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// insertLocalRowIgnore appends one pulled row into local SQLite using INSERT OR IGNORE (strictly append-only, N-04).
func insertLocalRowIgnore(ctx context.Context, st *store.Store, sp *tableSpec, row map[string]any) (bool, error) {
	for col := range row {
		if !sp.colSet[col] {
			return false, fmt.Errorf("unknown column %q for table %q", col, sp.Name)
		}
	}
	var cols []string
	var placeholders []string
	var args []any
	for _, col := range sp.Columns {
		val, ok := row[col]
		if !ok {
			continue
		}
		cols = append(cols, QuoteIdent(col))
		placeholders = append(placeholders, "?")
		args = append(args, normalizeValue(val))
	}
	if len(cols) == 0 {
		return false, fmt.Errorf("empty row for table %q", sp.Name)
	}
	query := fmt.Sprintf(
		"INSERT OR IGNORE INTO %s (%s) VALUES (%s)",
		QuoteIdent(sp.Name),
		strings.Join(cols, ", "),
		strings.Join(placeholders, ", "),
	)
	res, err := st.DB().ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
