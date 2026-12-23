# 025. Wave 2.2 Track 2E-bak — Encrypted Backup Pipeline, Remote Consent Gate & Tar-Slip-Safe Restore Verifier (`internal/backup`)

- **Date**: 2026-12-22
- **Sub-Wave / Track**: Wave 2.2 / Track 2E-bak
- **Owned Paths**: `internal/backup/`, `docs/history/025-wave2e-backup.md`
- **Status**: **COMPLETE & VERIFIED** (`go vet -mod=readonly`, `go test -mod=readonly -race -count=1 -v ./internal/backup`, `CGO_ENABLED=0` 100% PASS)

---

## 1. Task Received

Implement `internal/backup` delivering:
1. Keychain-backed `filippo.io/age` X25519 identity management (`EnsureOrLoadIdentity`, `D-10b`, `N-08`) returning a one-time recovery code only on initial creation and never persisting private key material in DB, manifests, logs, or JSON.
2. Consistent SQLite `VACUUM INTO ?` snapshotting (safe under concurrent writes), incremental delta CAS blob archiving (`tar` → `zstd` → `age.Encrypt` → atomic `0600` `.tar.zst.age`), remote/synced path & symlink detection (`osx.IsRemoteOrSyncedPath`), mandatory `internal/egress` `D-10b` consent gating (Rows 14–16), ciphertext-only external storage plugin dispatch (`InvokeStoragePush`), optional Google Drive API v3 (`drive.file` scope) uploader routed through `internal/egress`, and periodic `Scheduler` (`event/backup.scheduled`, `M-06`).
3. Tar-Slip-safe restore verifier (`VerifyRestore`, `N-12`, `RT-11`, `M-06`) enforcing a decompression-bomb cap (`DefaultMaxRestoreBytes = 512 MiB`), duplicate & case-colliding entry rejection, strict tar entry type allow-list (refusing symlinks, hardlinks, devices, FIFOs), traversal/`private` segment rejection, canonical `osx.ContainPath` containment, read-only SQLite `PRAGMA integrity_check` + 40-table row-count parity, and full SHA-256 recomputation of restored (and incremental base) CAS blobs.

---

## 2. Files Created

| File | Purpose |
|---|---|
| `internal/backup/identity.go` | `EnsureOrLoadIdentity`, `LoadIdentity`, `ParseRecoveryCode`, `ImportRecoveryCode`, and non-leaking sentinel errors (`ErrIdentityNotFound`, `ErrInvalidRecoveryCode`) backed by `secrets.BackupAgeIdentity` (`D-10b`, `N-08`). |
| `internal/backup/backup.go` | `BackupManifest`, `BackupRequest`, `BackupSummary`, `RunBackup` (full 6-step pipeline with `VACUUM INTO ?`, frozen-snapshot table counting + data-class TOCTOU re-check, CAS blob enumeration ignoring concurrent `.zoorompt-tmp-*` files + `:memory:` DB fallback, atomic `0600` `.tar.zst.age` writer, storage plugin & Drive dispatch), and `Scheduler` / `ScheduleConfig` (`event/backup.scheduled`). |
| `internal/backup/drive.go` | `DriveUploader` interface (`UploadArchive`), `DriveUploadRequest`, `DriveUploadResult`, and pure-Go `HTTPDriveUploader` (Google Drive v3 `multipart/related`, `drive.file` scope, `secrets.GoogleDriveToken` Bearer header, TLS 1.2+, redirect refusal, pre-upload `age` header verification, mandatory `egress.Gate` Row 15 gating, `N-08` error secret redaction). |
| `internal/backup/verify.go` | `VerifyRestore`, `VerifyRestoreWithOptions`, `VerifyOptions`, `VerifyReport`, `cappedReader` decompression-bomb limiter (`DefaultMaxRestoreBytes = 512 MiB`, `DefaultMaxRestoreEntries = 500_000`), pre-write Tar-Slip / symlink / hardlink / device / `private` (case-insensitive for APFS) / duplicate / case-collision validation + `osx.ContainPath`, read-only SQLite `PRAGMA integrity_check` & 40-table row-count parity, and SHA-256 verification of all archive and incremental `baseBlobDir` blobs. |
| `internal/backup/backup_test.go` | Race-tested unit & integration suite covering identity/recovery code (`N-08`), concurrent `VACUUM INTO` + incremental delta + `VerifyRestore` + tamper detection, `D-10b` CloudStorage symlink & iCloud `~/` consent gate, all 14 `RT-11` / `M-06` malicious archive & decompression-bomb vectors, real `examples/plugins/storage-python` E2E + stub/scheduler tests, Google Drive uploader egress/redirect/redaction tests, and AST import + zero-SQL-`UPDATE` invariants. |

---

## 3. Key Types, Interfaces & Functions Implemented

- **Identity (`identity.go`)**:
  - `EnsureOrLoadIdentity(ctx, sec *secrets.Store) (*age.X25519Identity, bool, string, error)`
  - `LoadIdentity(ctx, sec *secrets.Store) (*age.X25519Identity, error)`
  - `ParseRecoveryCode(code string) (*age.X25519Identity, error)`
  - `ImportRecoveryCode(ctx, sec *secrets.Store, code string) (*age.X25519Identity, error)`
- **Backup Pipeline & Scheduler (`backup.go`)**:
  - `BackupManifest { Version, CreatedAt, Incremental, TableCounts, BlobHashes, IncludedBlobHashes, SkippedBlobHashes, MaxDataClass }`
  - `BackupRequest`, `BackupSummary` *(with `RecoveryCode` tagged `json:"-"` and `Verified: false` until `VerifyRestore` passes)*
  - `RunBackup(ctx, st *store.Store, gate *egress.Gate, sec *secrets.Store, req BackupRequest) (BackupSummary, error)`
  - `ScheduleConfig`, `Scheduler` (`NewScheduler`, `TriggerNow`, `Run`)
- **Google Drive Target (`drive.go`)**:
  - `DriveUploader { UploadArchive(ctx, DriveUploadRequest) (DriveUploadResult, error) }`
  - `HTTPDriveConfig`, `HTTPDriveUploader` (`NewHTTPDriveUploader`)
- **Tar-Slip-Safe Restore Verifier (`verify.go`)**:
  - `VerifyRestore(ctx, archivePath string, identity *age.X25519Identity, baseBlobDir string) (VerifyReport, error)`
  - `VerifyRestoreWithOptions(ctx, archivePath string, identity *age.X25519Identity, opts VerifyOptions) (VerifyReport, error)`
  - Sentinels: `ErrTarSlip` *(wraps `osx.ErrPathTraversal`)*, `ErrUnsupportedTarType`, `ErrPrivatePathInArchive` *(wraps `osx.ErrPrivatePathRefused`)*, `ErrDuplicateTarEntry`, `ErrRestoreLimitExceeded`, `ErrTableCountMismatch`, `ErrBlobHashMismatch`, `ErrMissingRestoredBlob`, `ErrDBIntegrityFailed`

---

## 4. Tests Run & Results

- `go vet -mod=readonly ./internal/backup` — **PASS**
- `go test -mod=readonly -race -count=1 -v ./internal/backup` — **7/7 top-level tests (23/23 with subtests) PASS**:
  - `TestEnsureOrLoadIdentityAndRecoveryCode` — PASS
  - `TestBackupIncrementalConcurrentAndVerifyRestore` — PASS (concurrent WAL writers during `VACUUM INTO`, ciphertext opacity, wrong-identity refusal, 40-table parity, incremental delta skipping prior blobs, `baseBlobDir` SHA-256 verification & tamper detection, plus `store.OpenMemory` fallback)
  - `TestRemoteTargetAndSymlinkConsentGate` — PASS (symlink into `~/Library/CloudStorage`, iCloud `~/` tilde path, `shareable` allow, `redacted` & `local-only` `egress.ErrConsentRequired` refusal with 0 files written + audit row, consented success + verify)
  - `TestRT11_TarSlipSymlinkAndPrivateArchiveRejection` (14 subtests: `../../etc/evil`, nested `..`, absolute path, backslash traversal, symlink escape, symlink inside `blobs/`, hardlink, FIFO, `work/private/secret.txt`, `work/Private/secret.txt` APFS case variant, duplicate entry, APFS case-collision duplicate, decompression bomb > cap, tampered blob SHA-256 & wrong manifest table count) — PASS
  - `TestStoragePluginBackupReceivesCiphertextOnly` (2 subtests: stub invoker + `Scheduler` `event/backup.scheduled`, and real `examples/plugins/storage-python` E2E push/pull/verify with `D-10b` consent enforcement) — PASS
  - `TestGoogleDriveUploaderEgressAndCiphertextOnly` — PASS (plaintext refusal, `D-10b` consent refusal, HTTPS enforcement, `drive.file` multipart/related upload + Bearer header + `VerifyRestore` on captured ciphertext, 302 redirect refusal, `N-08` token redaction on HTTP 401 error)
  - `TestBackupImportAndAppendOnlyInvariants` — PASS (verified AST imports strictly subset of `{osx, secrets, store, egress, plugins}` and ZERO SQL `UPDATE` statements)
- `CGO_ENABLED=0 go test -mod=readonly -count=1 ./internal/backup` — **PASS**

---

## 5. Handoff Notes for Downstream Waves (`internal/api`, `cmd/zoorompt`, QA)

1. **API & CLI Wiring (`POST /api/backup/run`, `POST /api/backup/verify`)**:
   - Call `backup.RunBackup(ctx, st, gate, sec, req)`. Map `errors.Is(err, egress.ErrConsentRequired)` to HTTP `403` with `egress.CodeConsentRequired` (`"CONSENT_REQUIRED"`).
   - If `summary.CreatedNewIdentity == true`, surface `summary.RecoveryCode` to the author UI/CLI **once** for confirmation (note: `RecoveryCode` is tagged `json:"-"` on `BackupSummary` so it must be explicitly returned only in a dedicated one-time setup response and never logged or written to disk).
   - Call `backup.VerifyRestore(ctx, archivePath, identity, baseBlobDir)` immediately after backup creation to flip UI verification status (`02-design.md` §14: backups remain unverified until `VerifyRestore` passes).
2. **Incremental Backups**: Persist or pass the prior backup's `summary.Manifest.BlobHashes` into `BackupRequest.PreviousBlobHashes`; when verifying an incremental archive, pass the local CAS blob directory (or restored base directory) as `baseBlobDir` so skipped blobs are also SHA-256 verified.
3. **Google Drive Target**: Instantiate `backup.NewHTTPDriveUploader(gate, sec, backup.HTTPDriveConfig{})` (reads `secrets.GoogleDriveToken` with `drive.file` scope) and assign it to `BackupRequest.DriveUploader`.
