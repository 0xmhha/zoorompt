# 102. Wave A2 — Tutorial ExecGitCloner, Backup Restore/OAuth2, Postgres RLS Policies & Sync Redaction

## Task Received
Track A2 on branch `feat/e2e-wiring-and-hardening`: implement P0 & P1 fixes strictly within `internal/tutorial/`, `internal/backup/`, `internal/sync/`, `migrations/`, and `internal/store/migrations_parity_test.go`:
1. Concrete `tutorial.NewExecGitCloner()` (`P0`, `F-45`, `D-15`) with 40-hex commit SHA enforcement, flag-injection refusal, zero git hooks, SHA-1 initialization safe under `GIT_DEFAULT_HASH=sha256`, `.git` stripping, and real local SHA-1 git repo tests.
2. Backup one-time recovery code status (`CreatedNewKey`, `EnsureIdentityWithStatus`), real verified `RestoreToDir` (`F-26`, `D-10b`, `N-07`, `N-12`), and Google Drive OAuth2 token refresh (`DriveOAuthConfig`, egress-gated HTTPS POST on expiry/401, TLS 1.2+, `Proxy: nil`, redirect refusal).
3. Postgres append-only RLS `CREATE POLICY` migration (`003_rls_policies.sql`) + SQLite no-op parity twin across all 39 RLS-enabled tables (ONLY `FOR SELECT` and `FOR INSERT`; ZERO `FOR UPDATE` or `FOR DELETE`, `F-27`, `D-07`, `N-04`), updated parity test assertions, and credential-redacted sync errors (`N-08`).

## Files Created / Modified
- **Created** `internal/tutorial/gitcloner.go` — Hardened `ExecGitCloner` implementing `tutorial.GitCloner`.
- **Created** `internal/tutorial/gitcloner_test.go` — Unit & real local SHA-1 git repo tests (`git init --object-format=sha1`, ambient `GIT_DEFAULT_HASH=sha256` resilience, hook non-execution, `Manager.ImportWorkshop` E2E, refusal of unpinned URLs / flag injection / `private/` / symlink escapes).
- **Modified** `internal/backup/identity.go` — Added `EnsureIdentityWithStatus(ctx, sec) (*age.X25519Identity, string, bool, error)`.
- **Modified** `internal/backup/backup.go` — Kept `BackupSummary.RecoveryCode` tagged `json:"-"` (`N-08`), added `CreatedNewKey bool` (`json:"createdNewKey"`), wired `EnsureIdentityWithStatus` in `RunBackup`.
- **Modified** `internal/backup/verify.go` — Refactored shared `extractAndVerifyArchive`, implemented `RestoreToDir(ctx, req) (*RestoreResult, error)` with `RestoreRequest`/`RestoreResult`, `osx.IsInsideGitRepo` refusal (`N-07`), non-empty dir guard unless `Overwrite`, staging verification (Tar-Slip, symlinks, `private/`, duplicates, decompression bomb, `PRAGMA integrity_check`, table counts, blob SHA-256), stale WAL/SHM cleanup on overwrite, atomic `0700`/`0600` install, and post-install re-verification.
- **Modified** `internal/backup/drive.go` — Added `DriveOAuthConfig`, `SaveDriveOAuthConfig`, `LoadDriveOAuthConfig` (backwards-compatible with legacy raw access tokens in Keychain), `RefreshAccessToken`, and automatic proactive (expiry) + reactive (HTTP `401`) egress-gated OAuth2 `grant_type=refresh_token` exchange over TLS 1.2+ with `Proxy: nil`, redirect refusal, and N-08 secret redaction.
- **Modified** `internal/backup/backup_test.go` — Added tests for `EnsureIdentityWithStatus`, `CreatedNewKey` JSON serialization (with zero `RecoveryCode` leak), `TestRestoreToDir_RoundTripAndSecurityRefusals`, and `TestGoogleDriveOAuth2TokenRefresh` (exercising real TLS 1.2+ `httptest` over in-memory `net.Pipe()`).
- **Created** `migrations/postgres/003_rls_policies.sql` — Idempotent `DO $$ ... END $$;` loop defining `zoorompt_owner_select` (`FOR SELECT TO CURRENT_USER USING (true)`) and `zoorompt_owner_insert` (`FOR INSERT TO CURRENT_USER WITH CHECK (true)`) across all 39 RLS-enabled synced tables (excludes `audit`; zero `FOR UPDATE`/`FOR DELETE`).
- **Created** `migrations/sqlite/003_rls_policies.sql` — 1:1 mirrored no-op SQL comment migration for SQLite.
- **Modified** `internal/store/migrations_parity_test.go` — Added 1:1 migration filename parity check and Postgres `CREATE POLICY` coverage verification across all 39 RLS tables while asserting zero `FOR UPDATE`/`FOR DELETE`/`FOR ALL` policies.
- **Modified** `internal/sync/remote.go` — Enhanced `PGXClient` & `redactPGError`/`redactSyncText` to scrub URI userinfo, libpq `password=...` DSN parameters, Bearer tokens, and SigV4 credentials/signatures on connection and runtime queries.
- **Modified** `internal/sync/objects.go` — Rejected embedded credentials in S3 endpoint URL without echoing secrets, set explicit `Proxy: nil` on default transport, and redacted HTTP + body read errors.
- **Modified** `internal/sync/sync.go` — Added `SyncConfig` with `Validate()`, `RedactSyncError` preserving safe sentinel `errors.Is` chains without retaining raw driver errors, `PushOnly && PullOnly` validation, and automatic error redaction in `RunSync`.
- **Modified** `internal/sync/sync_test.go` — Added `TestSyncConfigAndRedactedRunSyncErrors`.

## Key Types & Exported APIs Implemented (for Wave B Wiring)

### `internal/tutorial`
- `func NewExecGitCloner() *ExecGitCloner` (implements `GitCloner`; 30s default timeout, `GIT_TERMINAL_PROMPT=0`, `GIT_CONFIG_NOSYSTEM=1`, `GIT_CONFIG_GLOBAL=/dev/null`, `GIT_DEFAULT_HASH=sha1`, `core.hooksPath=/dev/null`, `protocol.allow=never` + https/ssh only, strips `.git`).
- Sentinels: `ErrGitFlagInjection`, `ErrInvalidGitDest`, `ErrGitCloneFailed`.

### `internal/backup`
- `func EnsureIdentityWithStatus(ctx context.Context, sec *secrets.Store) (*age.X25519Identity, string, bool, error)`
- `BackupSummary.CreatedNewKey bool` (`json:"createdNewKey"`; `BackupSummary.RecoveryCode` remains `json:"-"`).
- `type RestoreRequest struct { ArchivePath, TargetDataDir string; Overwrite bool; Identity *age.X25519Identity; RecoveryCode string; Secrets *secrets.Store; ImportIdentity bool; BaseBlobDir string; MaxRestoreBytes int64; MaxRestoreEntries int }`
- `type RestoreResult struct { Restored bool; TargetDataDir, DBPath, BlobsDir, ArchivePath string; Manifest BackupManifest; ManifestHash string; TableCounts map[string]int64; BlobsRestored, BaseBlobsCopied int; TotalBytesRead int64; IntegrityCheckOK bool }`
- `func RestoreToDir(ctx context.Context, req RestoreRequest) (*RestoreResult, error)`
- Sentinels: `ErrTargetInsideGitRepo` (wraps `osx.ErrDataDirInsideGit`), `ErrTargetDirNotEmpty`, `ErrInvalidRestoreRequest`.
- `type DriveOAuthConfig struct { TokenURL, ClientID, ClientSecret, RefreshToken, AccessToken string; ExpiresAt time.Time }` (`String()`/`GoString()` return `"[REDACTED]"`).
- `func SaveDriveOAuthConfig(ctx context.Context, sec *secrets.Store, cfg DriveOAuthConfig) error`
- `func LoadDriveOAuthConfig(ctx context.Context, sec *secrets.Store) (DriveOAuthConfig, bool, error)`
- `func (u *HTTPDriveUploader) RefreshAccessToken(ctx context.Context, cfg DriveOAuthConfig, dataClass store.DataClass, consentGiven bool) (DriveOAuthConfig, error)`
- Sentinels: `ErrDriveOAuthRefreshFailed`, `ErrDriveTokenExpired`.

### `internal/sync`
- `type SyncConfig struct { S3Endpoint, S3Bucket, S3Region string; PushOnly, PullOnly bool; Actor string }` + `Validate() error`.
- `func RedactSyncError(err error, known ...secrets.Value) error`

### `migrations/`
- `migrations/postgres/003_rls_policies.sql` + `migrations/sqlite/003_rls_policies.sql`.

## Tests Run & Results
All commands exited `0`:
1. Pre-commit N-08 secret regex scan across all 14 touched/created files: **0 matches (PASS)**.
2. `CGO_ENABLED=0 go build ./internal/tutorial/... ./internal/backup/... ./internal/sync/... ./internal/store/...`: **PASS**.
3. `go vet ./internal/tutorial/... ./internal/backup/... ./internal/sync/... ./internal/store/...`: **PASS**.
4. `go test -race -count=1 ./internal/tutorial/... ./internal/backup/... ./internal/sync/... ./internal/store/...`:
   - `github.com/0xmhha/zoorompt/internal/tutorial` — **PASS** (`11.990s`)
   - `github.com/0xmhha/zoorompt/internal/backup` — **PASS** (`17.608s`)
   - `github.com/0xmhha/zoorompt/internal/sync` — **PASS** (`16.555s`)
   - `github.com/0xmhha/zoorompt/internal/store` — **PASS** (`3.734s`)

## Handoff Notes for Downstream Waves (Wave B)
- **`cmd/zoorompt/runtime.go`**: Wire `GitCloner: tutorial.NewExecGitCloner()` into `tutorial.ManagerConfig` to enable real 40-hex commit-pinned Git workshop imports (`F-45`).
- **`internal/api/handlers_extensions.go` (Backup)**:
  - Check `summary.CreatedNewKey` after `backup.RunBackup`; when `true` and `summary.RecoveryCode != ""`, surface `summary.RecoveryCode` ONCE in the explicit HTTP/CLI response payload (never log or persist it; `BackupSummary` JSON itself keeps `RecoveryCode` omitted per `N-08`).
  - Expose restore endpoint/CLI calling `backup.RestoreToDir(ctx, backup.RestoreRequest{...})` and recovery-code import via `backup.ImportRecoveryCode` (or `RestoreRequest{ImportIdentity: true}`).
  - Drive OAuth2 credentials can be saved via `backup.SaveDriveOAuthConfig(ctx, secrets, cfg)` under existing `secrets.GoogleDriveToken` slot; `NewHTTPDriveUploader` automatically refreshes expired or `401`-rejected tokens.
- **`internal/api/handlers_extensions.go` (Sync)**:
  - Use `zsync.SyncConfig.Validate()` and surface `zsync.RedactSyncError(err)` instead of swallowing `pgErr`/`s3Err`; credentials are guaranteed redacted (`N-08`) while preserving `errors.Is` checks (`ErrRLSDisabled`, `egress.ErrEgressDenied`, etc.).
- **CI Postgres Job**: `migrations/postgres/003_rls_policies.sql` is automatically applied by `for f in migrations/postgres/*.sql` in `.github/workflows/ci.yml` while maintaining 40 tables, 39 RLS tables (`audit` excluded), and 40 `BEFORE UPDATE` triggers.
