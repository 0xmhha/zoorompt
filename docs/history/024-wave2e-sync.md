# 024. Wave 2.1 Track 2E-sync — Cloud Sync, 39-Table Postgres RLS Guard & S3 Blob Sync (`internal/sync`)

- **Date**: 2026-12-22
- **Sub-Wave / Track**: Wave 2.1 / Track 2E-sync
- **Owned Paths**: `internal/sync/`, `docs/history/024-wave2e-sync.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet`, `go test -mod=readonly -race -count=1 -v ./internal/sync`, `CGO_ENABLED=0` 100% PASS)

---

## 1. Task Received

Implement `internal/sync` delivering:
1. Explicit 39-table Postgres Row-Level Security (`RLS`) & non-`BYPASSRLS`/`SUPERUSER` preflight guard routed through `internal/egress` (`F-27`, `RT-12`, `M-06`, Rows 12–13).
2. Strictly append-only (`N-04`, `D-18`, ZERO SQL `UPDATE`s) content-hash push/pull sync (`D-07`) across all 39 synced tables (excluding machine-local `audit`) in foreign-key topological order using pure-Go `github.com/jackc/pgx/v5` (`CGO_ENABLED=0`) plus deterministic `MemoryRemoteDB`.
3. Complete `D-10f` dynamic data-class filtering: unconditional `local-only` exclusion (`0` rows, `0` blobs), bidirectional `shareable` sync (`blobs/<sha256>`), and fail-closed publish-only `redacted` sync (`D-12`, `ADR-003`) uploading under `redacted/<redacted-sha256>` without ever mutating local unredacted SQLite rows or `blobs/`.
4. S3-compatible pure-Go object storage client (`HTTPObjectStore` with AWS SigV4, Keychain secrets via `internal/secrets`, TLS 1.2+, redirect refusal, and mandatory `egress.Gate` routing) alongside `MemoryObjectStore`.

---

## 2. Files Created / Modified

| File | Action | Purpose |
|---|---|---|
| `internal/sync/rls.go` | Created | Explicit 39-table FK-topological `SyncedTables` allow-list, `CodeRLSDisabled`, sentinel errors (`ErrRLSDisabled`, `ErrRedactionFailed`, `ErrUnsyncedTable`, `ErrInvalidBlobKey`), `RLSStatus`, `RLSInspector`, and `PreflightCheckRLS`. |
| `internal/sync/schema.go` | Created | Declarative 39-table schema registry (`Columns`, `PK`, `BlobCols`, `ManifestCols`, `TextCols`), canonical single & composite `EncodeRowKey`/`RowKey`, `QuoteIdent`, `IsSyncedTable`, nested manifest blob hash extraction, and complete `D-10f` `EffectiveRowClass` derivation. |
| `internal/sync/remote.go` | Created | `RemoteDB` interface, pure-Go `PGXClient` (aliased as `PGXRemoteDB`) implementing `InspectRLS` (`pg_class.relrowsecurity`, `pg_class.relforcerowsecurity`, `pg_roles.rolbypassrls OR rolsuper`), `ListIDs`, append-only `InsertRow` (`ON CONFLICT DO NOTHING`), `FetchMissingRows`, `ConnectPGXFromSecrets` (N-08 error credential redaction), and thread-safe `MemoryRemoteDB`. |
| `internal/sync/objects.go` | Created | `ObjectStore` interface, validated `ShareableBlobKey` (`blobs/<sha256>`) & `RedactedBlobKey` (`redacted/<sha256>`), `MemoryObjectStore`, and pure-Go AWS SigV4 `HTTPObjectStore` (`NewHTTPObjectStore`, `NewHTTPObjectStoreFromSecrets`) enforcing TLS 1.2+, redirect refusal, RLS preflight context guard, and `egress.Gate` routing. |
| `internal/sync/sync.go` | Created | `SyncRequest`, `SyncReport`, `RunSync` orchestrating Step 1 `PreflightCheckRLS`, Step 2 `D-10f` local push (shareable + atomic staged fail-closed publish-only `redacted` push), and Step 3 shareable-only remote pull (`INSERT OR IGNORE`, SHA-256 integrity verification, `redacted/*` pull exclusion). |
| `internal/sync/sync_test.go` | Created | Comprehensive race-tested unit & integration suite covering 39-table schema/FK topology parity, `RT-12` RLS & `BYPASSRLS` refusal, two-store bidirectional convergence & `local-only` exclusion, `D-12`/`ADR-003` fail-closed & publish-only `redacted` sync, `version_floor` elevation, pull blob corruption detection, `INF-15` live-secret scan refusal, `HTTPObjectStore` SigV4/egress/redirect refusal, and `PGXClient` SQL validation & secret redaction. |

---

## 3. Key Types, Interfaces & Functions Implemented

- **RLS Guard (`rls.go`)**:
  - `const CodeRLSDisabled = "RLS_DISABLED"`
  - `var ErrRLSDisabled` *(wraps `egress.ErrEgressDenied`)*, `ErrRedactionFailed` *(aliases `egress.ErrRedactionFailed`)*, `ErrUnsyncedTable`, `ErrInvalidBlobKey`
  - `var SyncedTables []string` *(all 39 synced tables in strict FK topological order; excludes `audit`)*
  - `type RLSStatus struct { TableName string; RowSecurity bool; ForceRowSecurity bool }`
  - `type RLSInspector interface { InspectRLS(ctx context.Context) (map[string]RLSStatus, bool, error) }`
  - `func PreflightCheckRLS(ctx context.Context, gate *egress.Gate, inspector RLSInspector) error`
- **Remote Postgres & Fake (`remote.go`)**:
  - `type RemoteDB interface { RLSInspector; ListIDs(ctx, table) (map[string]bool, error); InsertRow(ctx, table, row) error; FetchMissingRows(ctx, table, localIDs) ([]map[string]any, error) }`
  - `type PGXClient struct` & `type PGXRemoteDB = PGXClient` (`NewPGXClient`, `ConnectPGX`, `ConnectPGXFromSecrets`, `Close`)
  - `type MemoryRemoteDB struct` (`NewMemoryRemoteDB`, `SetTableRLS`, `DeleteTableRLS`, `SetRoleBypassRLS`, `SetInspectError`, `RowCount`, `TotalRows`, `InsertCalls`, `GetRows`)
- **Object Storage (`objects.go`)**:
  - `type ObjectStore interface { HasBlob(ctx, key) (bool, error); PutBlob(ctx, key, data) error; GetBlob(ctx, key) ([]byte, error) }`
  - `ShareableBlobKey`, `RedactedBlobKey`, `ValidateBlobKey`
  - `type MemoryObjectStore struct` (`NewMemoryObjectStore`, `Keys`, `Count`, `PutCalls`, `SetRawForTest`)
  - `type HTTPObjectStore struct` & `HTTPObjectStoreConfig` (`NewHTTPObjectStore`, `NewHTTPObjectStoreFromSecrets`)
- **Sync Engine & Schema (`sync.go`, `schema.go`)**:
  - `type SyncRequest struct { Store, Gate, Remote, Objects, Actor, PushOnly, PullOnly }`
  - `type SyncReport struct { RLSVerified, TablesChecked, RowsPushed, BlobsPushed, RedactedRowsPushed, RedactedBlobsPushed, RowsPulled, BlobsPulled, SkippedLocalOnly, SkippedRedactedPull, PushedByTable, PulledByTable }`
  - `func RunSync(ctx context.Context, req SyncRequest) (SyncReport, error)`
  - `IsSyncedTable`, `EncodeRowKey`, `RowKey`, `EffectiveRowClass`

---

## 4. Tests Run & Results

- `go vet ./internal/sync` — **PASS**
- `go test -mod=readonly -race -count=1 -v ./internal/sync` — **9/9 top-level tests (17/17 with subtests) PASS**:
  - `TestSyncedTablesMatchSchemaAndTopologicalFKOrder` — PASS (verified all 39 tables, exact column parity with SQLite `PRAGMA table_info`, and strict FK topological order via `PRAGMA foreign_key_list`)
  - `TestRT12_CloudSyncRLSRefusal` (5 subtests: `rule_evidence` disabled, `run_context_turn` disabled, missing table metadata, `roleBypassRLS=true`, inspect error) — PASS
  - `TestTwoStoreConvergenceAndLocalOnlyExclusion` — PASS (verified 33 shareable rows + nested manifest blobs converged Store A → Cloud → Store B, `0` local-only rows/blobs, `0` `D-10f`-elevated rows/blobs, `0` `audit` rows, idempotent 2nd pass)
  - `TestRedactedSyncFailClosedAndPublishOnly` (3 subtests: nil redactor, redactor error, working redactor publish-only under `redacted/<sha256>` + local immutability + Store B skip on pull) — PASS
  - `TestPullBlobCorruptionDetection` — PASS
  - `TestShareableSecretScanBlocksLiveCredential` — PASS
  - `TestHTTPObjectStoreSigV4EgressAndRedirectRefusal` — PASS
  - `TestPGXClientValidationAndSecretRedaction` — PASS
  - `TestThreeClassMixedStoreBidirectionalAndVersionFloor` — PASS
- `CGO_ENABLED=0 go test -count=1 ./internal/sync` — **PASS**
- Internal import audit (`go list -f '{{.Imports}}' ./internal/sync`) — ONLY `internal/egress`, `internal/secrets`, `internal/store` (+ stdlib & `github.com/jackc/pgx/v5`).
- Zero SQL `UPDATE` statements (`grep -rn -i '\bUPDATE\b' internal/sync/*.go | grep -v '_test.go'`) — **0 SQL matches**.

---

## 5. Handoff Notes for Downstream Waves (`internal/api`, `cmd/zoorompt`, QA)

1. **API / CLI Wiring (`internal/api`, `cmd/zoorompt`)**:
   - Dial cloud backends on demand from Keychain via `sync.ConnectPGXFromSecrets(ctx, secStore)` (`secrets.CloudPostgresURL`) and `sync.NewHTTPObjectStoreFromSecrets(ctx, cfg, secStore)` (`secrets.CloudS3AccessKey`, `secrets.CloudS3SecretKey`), then invoke `sync.RunSync(ctx, sync.SyncRequest{Store: st, Gate: gate, Remote: pgxClient, Objects: s3Store})`.
   - Map `errors.Is(err, sync.ErrRLSDisabled)` to HTTP `403` with canonical error code `sync.CodeRLSDisabled` (`"RLS_DISABLED"`), and `errors.Is(err, sync.ErrRedactionFailed)` to HTTP `403` with `egress.CodeRedactionFailed` (`"REDACTION_FAILED"`).
2. **Two-Store Test Note**: `store.OpenMemory` uses SQLite's unnamed `file::memory:?cache=shared` (single process-wide DB), so any downstream multi-store sync/convergence test must use `store.Open(t.TempDir())` for independent stores.
3. **Strict RLS Context Guard**: `HTTPObjectStore` verifies an unexported context marker set inside `RunSync` immediately after `PreflightCheckRLS` succeeds; direct `HTTPObjectStore` calls outside `RunSync` fail closed with `ErrRLSDisabled` so no caller can accidentally upload blobs without first passing the 39-table Postgres RLS check.
