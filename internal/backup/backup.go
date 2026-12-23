package backup

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"filippo.io/age"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/klauspost/compress/zstd"
)

const (
	// ManifestVersion is the schema version written to backup-manifest.json.
	ManifestVersion = 1
	// ManifestFileName is the canonical archive entry name for the backup manifest.
	ManifestFileName = "backup-manifest.json"
	// SnapshotDBFileName is the canonical archive entry name for the VACUUM INTO SQLite snapshot.
	SnapshotDBFileName = "zoorompt.db"
)

var (
	// ErrInvalidBackupRequest indicates missing or invalid parameters on BackupRequest.
	ErrInvalidBackupRequest = errors.New("invalid backup request")
	// ErrSymlinkInBlobStore indicates a symlink was encountered inside the CAS blob directory (N-12).
	ErrSymlinkInBlobStore = errors.New("symlink forbidden inside CAS blob store (N-12)")
)

var hex64Re = regexp.MustCompile(`[0-9a-f]{64}`)

// BackupManifest is stored inside every archive as backup-manifest.json and used
// by VerifyRestore and subsequent incremental backups (F-26).
type BackupManifest struct {
	Version            int              `json:"version"`
	CreatedAt          string           `json:"createdAt"`
	Incremental        bool             `json:"incremental"`
	TableCounts        map[string]int64 `json:"tableCounts"`
	BlobHashes         []string         `json:"blobHashes"`
	IncludedBlobHashes []string         `json:"includedBlobHashes"`
	SkippedBlobHashes  []string         `json:"skippedBlobHashes"`
	MaxDataClass       store.DataClass  `json:"maxDataClass"`
}

// BackupRequest configures a single full or incremental encrypted backup run (F-26, D-10b).
type BackupRequest struct {
	Actor                      string
	TargetPath                 string                // Output .tar.zst.age file path or target directory
	HomeDir                    string                // Optional home directory for osx.IsRemoteOrSyncedPath (defaults to os.UserHomeDir)
	DataDir                    string                // Optional zoorompt data directory (used to locate blobs/ when BlobDir is empty)
	BlobDir                    string                // Optional explicit CAS blob directory
	PreviousBlobHashes         []string              // Blob SHA-256 hashes from prior backup(s) to skip (incremental delta)
	ConfirmedRemoteAndRecovery bool                  // Author confirmed D-10b remote target consent + recovery code
	StoragePluginInstallID     string                // Optional storage plugin install_id (receives age ciphertext only)
	PluginInvoker              plugins.PluginInvoker // Required when StoragePluginInstallID != "" or BroadcastScheduledEvent is true
	DriveUploader              DriveUploader         // Optional Google Drive API uploader (drive.file scope, routed through egress)
	DriveFolderID              string                // Optional Google Drive folder ID when DriveUploader != nil
	BroadcastScheduledEvent    bool                  // Optional: emit event/backup.scheduled to subscribed plugins (M-06, F-31)
}

// BackupSummary reports the result of a completed backup archive creation.
// Verified is always false until VerifyRestore succeeds (02-design.md §14).
type BackupSummary struct {
	BackupID           string                 `json:"backupId"`
	ArchivePath        string                 `json:"archivePath,omitempty"`
	ArchiveSHA256      string                 `json:"archiveSha256"`
	ArchiveSizeBytes   int64                  `json:"archiveSizeBytes"`
	Manifest           BackupManifest         `json:"manifest"`
	ManifestHash       string                 `json:"manifestHash"`
	DestKind           egress.DestinationKind `json:"destKind"`
	IsRemote           bool                   `json:"isRemote"`
	RemoteReason       string                 `json:"remoteReason"`
	CreatedNewIdentity bool                   `json:"createdNewIdentity"`
	CreatedNewKey      bool                   `json:"createdNewKey"`
	RecoveryCode       string                 `json:"-"` // Returned ONCE on new identity creation; never JSON-serialized or persisted (D-10b, N-08)
	RecipientPublicKey string                 `json:"recipientPublicKey"`
	StorageRemoteRef   string                 `json:"storageRemoteRef,omitempty"`
	DriveFileID        string                 `json:"driveFileId,omitempty"`
	AuditID            string                 `json:"auditId,omitempty"`
	Verified           bool                   `json:"verified"`
}

// RunBackup executes the full F-26 / D-10b backup pipeline:
//  1. Determines max data class across all projects (st.ListAllProjectClasses).
//  2. Classifies target as local non-synced, remote/synced (via osx.IsRemoteOrSyncedPath), or storage plugin.
//  3. Authorizes via egress.Gate.Prepare enforcing D-10b consent on remote/plugin targets containing redacted/local-only.
//  4. Creates a 0700 temp directory and takes a consistent SQLite snapshot via VACUUM INTO ?.
//  5. Collects exact snapshot table counts, enumerates CAS blobs, computes incremental delta against PreviousBlobHashes,
//     and streams backup-manifest.json + zoorompt.db + delta blobs/<2hex>/<sha256> through tar -> zstd -> age.Encrypt
//     into an atomic 0600 .tar.zst.age file.
//  6. Dispatches ONLY the age-encrypted archive to configured StoragePluginInstallID or DriveUploader.
func RunBackup(ctx context.Context, st *store.Store, gate *egress.Gate, sec *secrets.Store, req BackupRequest) (BackupSummary, error) {
	if st == nil {
		return BackupSummary{}, fmt.Errorf("%w: store is nil", ErrInvalidBackupRequest)
	}
	if gate == nil {
		return BackupSummary{}, fmt.Errorf("%w: egress gate is nil", ErrInvalidBackupRequest)
	}
	if sec == nil {
		return BackupSummary{}, fmt.Errorf("%w: secrets store is nil", ErrInvalidBackupRequest)
	}
	if req.TargetPath == "" && req.StoragePluginInstallID == "" && req.DriveUploader == nil {
		return BackupSummary{}, fmt.Errorf("%w: at least one target (TargetPath, StoragePluginInstallID, or DriveUploader) is required", ErrInvalidBackupRequest)
	}
	if req.StoragePluginInstallID != "" && req.PluginInvoker == nil {
		return BackupSummary{}, fmt.Errorf("%w: PluginInvoker is required when StoragePluginInstallID is set", ErrInvalidBackupRequest)
	}

	prevSet, err := normalizePreviousHashes(req.PreviousBlobHashes)
	if err != nil {
		return BackupSummary{}, err
	}

	homeDir := req.HomeDir
	if homeDir == "" {
		homeDir, _ = os.UserHomeDir()
	}

	// Step 1: Determine strictest data class across ALL projects (D-10b full snapshots).
	maxClass, err := st.ListAllProjectClasses(ctx)
	if err != nil {
		return BackupSummary{}, fmt.Errorf("list project data classes: %w", err)
	}

	// Step 2: Detect target kind (storage plugin vs Google Drive vs synced/remote path vs local non-synced).
	destKind, isRemote, remoteReason, destination, err := classifyTarget(req, homeDir)
	if err != nil {
		return BackupSummary{}, fmt.Errorf("inspect backup target: %w", err)
	}

	backupID := store.NewULID()
	actor := req.Actor
	if actor == "" {
		actor = "author"
	}

	// Step 3: Authorize via internal/egress BEFORE writing any files or creating snapshots (D-10b).
	prep, err := gate.Prepare(ctx, egress.Request{
		Actor:                  actor,
		Target:                 backupID,
		Destination:            destination,
		DestKind:               destKind,
		Purpose:                egress.PurposeBackup,
		DataClass:              maxClass,
		IsEncryptedArchive:     true,
		AuthorConfirmedConsent: req.ConfirmedRemoteAndRecovery,
		SkipSecretScan:         true, // Outbound payload is age ciphertext; INF-15 scans plaintext only.
	}, nil)
	if err != nil {
		return BackupSummary{}, err
	}

	// Step 4: Load or generate local Keychain X25519 identity and take consistent SQLite snapshot.
	identity, recoveryCode, createdNew, err := EnsureIdentityWithStatus(ctx, sec)
	if err != nil {
		return BackupSummary{}, err
	}

	tmpDir, err := os.MkdirTemp("", "zoorompt-backup-*")
	if err != nil {
		return BackupSummary{}, fmt.Errorf("create temp backup dir: %w", err)
	}
	if err := os.Chmod(tmpDir, 0o700); err != nil {
		_ = os.RemoveAll(tmpDir)
		return BackupSummary{}, fmt.Errorf("chmod temp backup dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	snapPath := filepath.Join(tmpDir, SnapshotDBFileName)
	if err := vacuumIntoSnapshot(ctx, st.DB(), snapPath); err != nil {
		return BackupSummary{}, fmt.Errorf("sqlite VACUUM INTO snapshot: %w", err)
	}
	if err := os.Chmod(snapPath, 0o600); err != nil {
		return BackupSummary{}, fmt.Errorf("chmod snapshot db: %w", err)
	}

	// Inspect the frozen snapshot DB read-only so table counts and data-class checks are
	// 100% consistent with zoorompt.db even under concurrent writes.
	snapCounts, snapMaxClass, referencedBlobs, err := inspectSnapshotDB(ctx, snapPath)
	if err != nil {
		return BackupSummary{}, fmt.Errorf("inspect snapshot db: %w", err)
	}
	if snapMaxClass.Rank() > maxClass.Rank() {
		// Guard against TOCTOU where a stricter project was created concurrently before VACUUM INTO.
		maxClass = snapMaxClass
		prep, err = gate.Prepare(ctx, egress.Request{
			Actor:                  actor,
			Target:                 backupID,
			Destination:            destination,
			DestKind:               destKind,
			Purpose:                egress.PurposeBackup,
			DataClass:              maxClass,
			IsEncryptedArchive:     true,
			AuthorConfirmedConsent: req.ConfirmedRemoteAndRecovery,
			SkipSecretScan:         true,
		}, nil)
		if err != nil {
			return BackupSummary{}, err
		}
	}

	// Step 5: Enumerate CAS blobs, compute incremental delta, and stream tar -> zstd -> age.Encrypt.
	allBlobs, err := enumerateCASBlobs(ctx, st, req, referencedBlobs)
	if err != nil {
		return BackupSummary{}, fmt.Errorf("enumerate CAS blobs: %w", err)
	}

	includedBlobs := make([]string, 0, len(allBlobs))
	skippedBlobs := make([]string, 0)
	for _, h := range allBlobs {
		if _, seen := prevSet[h]; seen {
			skippedBlobs = append(skippedBlobs, h)
		} else {
			includedBlobs = append(includedBlobs, h)
		}
	}

	manifest := BackupManifest{
		Version:            ManifestVersion,
		CreatedAt:          store.NowRFC3339(),
		Incremental:        len(prevSet) > 0,
		TableCounts:        snapCounts,
		BlobHashes:         allBlobs,
		IncludedBlobHashes: includedBlobs,
		SkippedBlobHashes:  skippedBlobs,
		MaxDataClass:       maxClass,
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return BackupSummary{}, fmt.Errorf("marshal backup manifest: %w", err)
	}
	manifestHash := store.HashBytes(manifestBytes)

	var finalArchivePath string
	var writeTargetPath string
	if req.TargetPath != "" {
		finalArchivePath, err = resolveArchiveOutputPath(req.TargetPath, homeDir, backupID)
		if err != nil {
			return BackupSummary{}, err
		}
		writeTargetPath = finalArchivePath
	} else {
		writeTargetPath = filepath.Join(tmpDir, fmt.Sprintf("zoorompt-backup-%s.tar.zst.age", backupID))
	}

	archiveSHA, archiveSize, err := writeEncryptedArchiveAtomic(
		ctx,
		writeTargetPath,
		identity.Recipient(),
		manifestBytes,
		snapPath,
		st.Blobs(),
		includedBlobs,
	)
	if err != nil {
		return BackupSummary{}, err
	}

	summary := BackupSummary{
		BackupID:           backupID,
		ArchivePath:        finalArchivePath,
		ArchiveSHA256:      archiveSHA,
		ArchiveSizeBytes:   archiveSize,
		Manifest:           manifest,
		ManifestHash:       manifestHash,
		DestKind:           destKind,
		IsRemote:           isRemote,
		RemoteReason:       remoteReason,
		CreatedNewIdentity: createdNew,
		CreatedNewKey:      createdNew,
		RecoveryCode:       recoveryCode,
		RecipientPublicKey: identity.Recipient().String(),
		AuditID:            prep.AuditID,
		Verified:           false, // Remains unverified until VerifyRestore passes (02-design.md §14).
	}

	// Step 6a: Push ciphertext-only archive to external storage plugin if configured (D-10b, D-10e).
	if req.StoragePluginInstallID != "" {
		if err := verifyAgeHeader(writeTargetPath); err != nil {
			return BackupSummary{}, err
		}
		pushRes, err := req.PluginInvoker.InvokeStoragePush(ctx, req.StoragePluginInstallID, maxClass, plugins.StoragePushParams{
			ArchivePath:        writeTargetPath,
			ManifestHash:       manifestHash,
			Incremental:        manifest.Incremental,
			IsEncryptedArchive: true,
		}, req.ConfirmedRemoteAndRecovery)
		if err != nil {
			return BackupSummary{}, fmt.Errorf("storage plugin push: %w", err)
		}
		summary.StorageRemoteRef = pushRes.RemoteRef
	}

	// Step 6b: Upload ciphertext-only archive via Google Drive API (drive.file scope) if configured (F-26).
	if req.DriveUploader != nil {
		if err := verifyAgeHeader(writeTargetPath); err != nil {
			return BackupSummary{}, err
		}
		uploadRes, err := req.DriveUploader.UploadArchive(ctx, DriveUploadRequest{
			Actor:         actor,
			BackupID:      backupID,
			ArchivePath:   writeTargetPath,
			FileName:      filepath.Base(writeTargetPath),
			FolderID:      req.DriveFolderID,
			ManifestHash:  manifestHash,
			ArchiveSHA256: archiveSHA,
			SizeBytes:     archiveSize,
			Incremental:   manifest.Incremental,
			DataClass:     maxClass,
			ConsentGiven:  req.ConfirmedRemoteAndRecovery,
		})
		if err != nil {
			return BackupSummary{}, fmt.Errorf("google drive upload: %w", err)
		}
		summary.DriveFileID = uploadRes.FileID
	}

	// Optional F-31 / M-06 scheduled event notification (strictly respecting D-10e / D-12 class gating).
	if req.BroadcastScheduledEvent && req.PluginInvoker != nil {
		_, _ = req.PluginInvoker.BroadcastEvent(ctx, plugins.EventBackupScheduled, maxClass, plugins.BackupScheduledEventPayload{
			BackupID:     backupID,
			Target:       destination,
			ArchivePath:  summary.ArchivePath,
			ManifestHash: manifestHash,
		})
	}

	return summary, nil
}

func classifyTarget(req BackupRequest, homeDir string) (egress.DestinationKind, bool, string, string, error) {
	if req.StoragePluginInstallID != "" {
		return egress.DestBackupStoragePlugin, true, "storage_plugin", "backup:storage_plugin:" + req.StoragePluginInstallID, nil
	}
	if req.DriveUploader != nil {
		return egress.DestBackupRemote, true, "google_drive_api", "backup:google_drive", nil
	}
	res, err := osx.IsRemoteOrSyncedPath(req.TargetPath, homeDir)
	if err != nil {
		return "", false, "", "", err
	}
	if res.IsRemote {
		return egress.DestBackupRemote, true, res.Reason, "backup:remote:" + res.Reason, nil
	}
	return egress.DestBackupLocal, false, res.Reason, "backup:local_disk", nil
}

func normalizePreviousHashes(raw []string) (map[string]struct{}, error) {
	out := make(map[string]struct{}, len(raw))
	for _, h := range raw {
		norm, err := store.NormalizeBlobHash(strings.TrimSpace(h))
		if err != nil {
			return nil, fmt.Errorf("%w: invalid previous blob hash %q: %v", ErrInvalidBackupRequest, h, err)
		}
		out[norm] = struct{}{}
	}
	return out, nil
}

func resolveArchiveOutputPath(targetPath, homeDir, backupID string) (string, error) {
	expanded := expandTilde(targetPath, homeDir)
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return "", fmt.Errorf("resolve backup target path: %w", err)
	}
	info, statErr := os.Stat(abs)
	if (statErr == nil && info.IsDir()) || strings.HasSuffix(targetPath, string(os.PathSeparator)) || strings.HasSuffix(targetPath, "/") {
		return filepath.Join(abs, fmt.Sprintf("zoorompt-backup-%s.tar.zst.age", backupID)), nil
	}
	return abs, nil
}

func expandTilde(path, homeDir string) string {
	if homeDir == "" {
		return path
	}
	if path == "~" {
		return homeDir
	}
	if strings.HasPrefix(path, "~/") {
		return filepath.Join(homeDir, path[2:])
	}
	return path
}

func vacuumIntoSnapshot(ctx context.Context, db *sql.DB, snapPath string) error {
	const maxAttempts = 5
	var lastErr error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		_ = os.Remove(snapPath)
		_, err := db.ExecContext(ctx, `VACUUM INTO ?`, snapPath)
		if err == nil {
			return nil
		}
		lastErr = err
		lower := strings.ToLower(err.Error())
		if !strings.Contains(lower, "busy") && !strings.Contains(lower, "locked") {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * 25 * time.Millisecond):
		}
	}
	return lastErr
}

func inspectSnapshotDB(ctx context.Context, snapPath string) (map[string]int64, store.DataClass, []string, error) {
	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=query_only(1)", snapPath)
	snapDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, store.ClassLocalOnly, nil, err
	}
	defer snapDB.Close()

	counts, err := countTablesFromDB(ctx, snapDB)
	if err != nil {
		return nil, store.ClassLocalOnly, nil, err
	}

	maxClass, err := maxProjectClassFromDB(ctx, snapDB)
	if err != nil {
		return nil, store.ClassLocalOnly, nil, err
	}

	referenced, err := collectReferencedHashesFromDB(ctx, snapDB)
	if err != nil {
		return nil, store.ClassLocalOnly, nil, err
	}

	return counts, maxClass, referenced, nil
}

func countTablesFromDB(ctx context.Context, db *sql.DB) (map[string]int64, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var tables []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, err
		}
		tables = append(tables, name)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	counts := make(map[string]int64, len(tables))
	for _, tbl := range tables {
		if !isSafeSQLIdent(tbl) {
			return nil, fmt.Errorf("unsafe table name %q in sqlite snapshot", tbl)
		}
		var n int64
		if err := db.QueryRowContext(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM "%s"`, tbl)).Scan(&n); err != nil {
			return nil, fmt.Errorf("count snapshot table %s: %w", tbl, err)
		}
		counts[tbl] = n
	}
	return counts, nil
}

func maxProjectClassFromDB(ctx context.Context, db *sql.DB) (store.DataClass, error) {
	rows, err := db.QueryContext(ctx, `SELECT DISTINCT data_class FROM project`)
	if err != nil {
		return store.ClassLocalOnly, err
	}
	defer rows.Close()

	var classes []store.DataClass
	for rows.Next() {
		var cls string
		if err := rows.Scan(&cls); err != nil {
			return store.ClassLocalOnly, err
		}
		classes = append(classes, store.DataClass(cls))
	}
	if err := rows.Err(); err != nil {
		return store.ClassLocalOnly, err
	}
	if len(classes) == 0 {
		return store.ClassShareable, nil
	}
	return store.MaxClass(classes...), nil
}

// collectReferencedHashesFromDB gathers 64-hex SHA-256 hashes referenced in blob/manifest columns
// as a fallback when running against an in-memory store whose BlobDir was not explicitly passed.
func collectReferencedHashesFromDB(ctx context.Context, db *sql.DB) ([]string, error) {
	rows, err := db.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var tables []string
	for rows.Next() {
		var tbl string
		if err := rows.Scan(&tbl); err != nil {
			rows.Close()
			return nil, err
		}
		tables = append(tables, tbl)
	}
	rows.Close()

	seen := make(map[string]struct{})
	for _, tbl := range tables {
		if !isSafeSQLIdent(tbl) {
			continue
		}
		colRows, err := db.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info("%s")`, tbl))
		if err != nil {
			return nil, err
		}
		var candidateCols []string
		for colRows.Next() {
			var cid int
			var name, colType string
			var notNull, pk int
			var dflt sql.NullString
			if err := colRows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
				colRows.Close()
				return nil, err
			}
			lower := strings.ToLower(name)
			if isSafeSQLIdent(name) && (strings.Contains(lower, "blob") || strings.Contains(lower, "manifest") || strings.Contains(lower, "hash")) {
				candidateCols = append(candidateCols, fmt.Sprintf(`"%s"`, name))
			}
		}
		colRows.Close()
		if len(candidateCols) == 0 {
			continue
		}

		q := fmt.Sprintf(`SELECT %s FROM "%s"`, strings.Join(candidateCols, ", "), tbl)
		valRows, err := db.QueryContext(ctx, q)
		if err != nil {
			return nil, err
		}
		dest := make([]sql.NullString, len(candidateCols))
		ptrs := make([]any, len(candidateCols))
		for i := range dest {
			ptrs[i] = &dest[i]
		}
		for valRows.Next() {
			if err := valRows.Scan(ptrs...); err != nil {
				valRows.Close()
				return nil, err
			}
			for _, v := range dest {
				if !v.Valid || v.String == "" {
					continue
				}
				if norm, err := store.NormalizeBlobHash(v.String); err == nil {
					seen[norm] = struct{}{}
				}
			}
		}
		valRows.Close()
	}

	out := make([]string, 0, len(seen))
	for h := range seen {
		out = append(out, h)
	}
	sort.Strings(out)
	return out, nil
}

func discoverBlobDir(ctx context.Context, st *store.Store, req BackupRequest) string {
	if strings.TrimSpace(req.BlobDir) != "" {
		return req.BlobDir
	}
	if strings.TrimSpace(req.DataDir) != "" {
		return filepath.Join(req.DataDir, "blobs")
	}
	// Derive <dataDir>/blobs from the active SQLite database file path when opened via store.Open(dataDir).
	rows, err := st.DB().QueryContext(ctx, `PRAGMA database_list`)
	if err != nil {
		return ""
	}
	defer rows.Close()
	for rows.Next() {
		var seq int
		var name, file string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return ""
		}
		if name == "main" && strings.TrimSpace(file) != "" {
			candidate := filepath.Join(filepath.Dir(file), "blobs")
			if info, statErr := os.Stat(candidate); statErr == nil && info.IsDir() {
				return candidate
			}
		}
	}
	return ""
}

func enumerateCASBlobs(ctx context.Context, st *store.Store, req BackupRequest, referencedFromDB []string) ([]string, error) {
	hashSet := make(map[string]struct{})
	blobDir := discoverBlobDir(ctx, st, req)

	if blobDir != "" {
		if _, err := os.Stat(blobDir); err == nil {
			err = filepath.WalkDir(blobDir, func(p string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil {
					if errors.Is(walkErr, os.ErrNotExist) {
						return nil // concurrent temp file cleaned up mid-walk
					}
					return walkErr
				}
				if err := ctx.Err(); err != nil {
					return err
				}
				if p == blobDir {
					return nil
				}
				if d.Type()&os.ModeSymlink != 0 {
					return fmt.Errorf("%w: %s", ErrSymlinkInBlobStore, p)
				}
				name := d.Name()
				if strings.HasPrefix(name, ".zoorompt-tmp-") {
					// Ignore transient atomic write staging files from concurrent blob Put calls.
					return nil
				}
				if d.IsDir() {
					return nil
				}
				rel, err := filepath.Rel(blobDir, p)
				if err != nil {
					return err
				}
				parts := strings.Split(filepath.ToSlash(rel), "/")
				if len(parts) != 2 {
					return nil
				}
				shard, hash := parts[0], parts[1]
				if err := store.ValidateHash(hash); err != nil || shard != hash[:2] {
					return nil
				}
				hashSet[hash] = struct{}{}
				return nil
			})
			if err != nil {
				return nil, err
			}
		}
	}

	// Merge any blobs referenced in SQLite (and nested hashes inside manifest blobs) for :memory: stores.
	queue := make([]string, 0, len(referencedFromDB))
	for _, h := range referencedFromDB {
		if _, ok := hashSet[h]; !ok && st.Blobs().Exists(h) {
			hashSet[h] = struct{}{}
			queue = append(queue, h)
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		data, err := st.Blobs().Get(cur)
		if err != nil {
			continue
		}
		for _, match := range hex64Re.FindAllString(string(data), -1) {
			if _, ok := hashSet[match]; !ok && st.Blobs().Exists(match) {
				hashSet[match] = struct{}{}
				queue = append(queue, match)
			}
		}
	}

	out := make([]string, 0, len(hashSet))
	for h := range hashSet {
		out = append(out, h)
	}
	sort.Strings(out)
	return out, nil
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func writeEncryptedArchiveAtomic(
	ctx context.Context,
	destPath string,
	recipient age.Recipient,
	manifestBytes []byte,
	snapPath string,
	blobs *store.BlobStore,
	includedBlobHashes []string,
) (archiveSHA256 string, sizeBytes int64, err error) {
	dir := filepath.Dir(destPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", 0, fmt.Errorf("create backup target dir: %w", err)
	}

	tmpFile, err := os.CreateTemp(dir, ".zoorompt-backup-*.tmp")
	if err != nil {
		return "", 0, fmt.Errorf("create temp backup archive: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0o600); err != nil {
		return "", 0, fmt.Errorf("chmod temp backup archive: %w", err)
	}

	hasher := sha256.New()
	counter := &countingWriter{w: io.MultiWriter(tmpFile, hasher)}

	ageWriter, err := age.Encrypt(counter, recipient)
	if err != nil {
		return "", 0, fmt.Errorf("init age encryption: %w", err)
	}
	zstdWriter, err := zstd.NewWriter(ageWriter, zstd.WithEncoderLevel(zstd.SpeedDefault))
	if err != nil {
		_ = ageWriter.Close()
		return "", 0, fmt.Errorf("init zstd writer: %w", err)
	}
	tarWriter := tar.NewWriter(zstdWriter)

	now := time.Now().UTC()

	// 1. Write backup-manifest.json
	if err := writeTarBytes(tarWriter, ManifestFileName, manifestBytes, now); err != nil {
		_ = tarWriter.Close()
		_ = zstdWriter.Close()
		_ = ageWriter.Close()
		return "", 0, fmt.Errorf("write manifest entry: %w", err)
	}

	// 2. Stream zoorompt.db from frozen VACUUM INTO snapshot
	if err := writeTarFile(ctx, tarWriter, SnapshotDBFileName, snapPath, now); err != nil {
		_ = tarWriter.Close()
		_ = zstdWriter.Close()
		_ = ageWriter.Close()
		return "", 0, fmt.Errorf("write snapshot db entry: %w", err)
	}

	// 3. Stream verified delta blobs under blobs/<2hex>/<sha256>
	for _, hash := range includedBlobHashes {
		if err := ctx.Err(); err != nil {
			_ = tarWriter.Close()
			_ = zstdWriter.Close()
			_ = ageWriter.Close()
			return "", 0, err
		}
		if err := store.ValidateHash(hash); err != nil {
			_ = tarWriter.Close()
			_ = zstdWriter.Close()
			_ = ageWriter.Close()
			return "", 0, fmt.Errorf("invalid blob hash %q: %w", hash, err)
		}
		data, err := blobs.Get(hash)
		if err != nil {
			_ = tarWriter.Close()
			_ = zstdWriter.Close()
			_ = ageWriter.Close()
			return "", 0, fmt.Errorf("read verified blob %s: %w", hash, err)
		}
		entryName := fmt.Sprintf("blobs/%s/%s", hash[:2], hash)
		if err := writeTarBytes(tarWriter, entryName, data, now); err != nil {
			_ = tarWriter.Close()
			_ = zstdWriter.Close()
			_ = ageWriter.Close()
			return "", 0, fmt.Errorf("write blob entry %s: %w", entryName, err)
		}
	}

	// Close strictly inner-to-outer and check every error.
	if err := tarWriter.Close(); err != nil {
		_ = zstdWriter.Close()
		_ = ageWriter.Close()
		return "", 0, fmt.Errorf("close tar stream: %w", err)
	}
	if err := zstdWriter.Close(); err != nil {
		_ = ageWriter.Close()
		return "", 0, fmt.Errorf("close zstd stream: %w", err)
	}
	if err := ageWriter.Close(); err != nil {
		return "", 0, fmt.Errorf("close age stream: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		return "", 0, fmt.Errorf("sync backup archive: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return "", 0, fmt.Errorf("close backup archive: %w", err)
	}

	if err := os.Rename(tmpPath, destPath); err != nil {
		return "", 0, fmt.Errorf("atomic rename backup archive: %w", err)
	}
	if err := os.Chmod(destPath, 0o600); err != nil {
		return "", 0, fmt.Errorf("chmod backup archive 0600: %w", err)
	}
	cleanup = false

	return hex.EncodeToString(hasher.Sum(nil)), counter.n, nil
}

func writeTarBytes(tw *tar.Writer, name string, data []byte, modTime time.Time) error {
	hdr := &tar.Header{
		Name:     name,
		Mode:     0o600,
		Size:     int64(len(data)),
		Typeflag: tar.TypeReg,
		ModTime:  modTime,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

func writeTarFile(ctx context.Context, tw *tar.Writer, name, srcPath string, modTime time.Time) error {
	f, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return err
	}
	hdr := &tar.Header{
		Name:     name,
		Mode:     0o600,
		Size:     info.Size(),
		Typeflag: tar.TypeReg,
		ModTime:  modTime,
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	n, err := io.Copy(tw, f)
	if err != nil {
		return err
	}
	if n != info.Size() {
		return fmt.Errorf("short write for %s: wrote %d of %d bytes", name, n, info.Size())
	}
	return nil
}

func isSafeSQLIdent(name string) bool {
	if name == "" {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_') {
			return false
		}
	}
	return true
}

// --- Periodic Backup Scheduler (M-06, F-26, F-31) ---

// ScheduleConfig configures periodic incremental backups with optional event/backup.scheduled dispatch.
type ScheduleConfig struct {
	Interval   time.Duration
	Store      *store.Store
	Gate       *egress.Gate
	Secrets    *secrets.Store
	BaseReq    BackupRequest
	OnComplete func(BackupSummary, error)
}

// Scheduler executes periodic incremental backups tracking previously archived blob hashes.
type Scheduler struct {
	cfg      ScheduleConfig
	mu       sync.Mutex
	prevHash []string
}

// NewScheduler constructs a periodic backup scheduler.
func NewScheduler(cfg ScheduleConfig) *Scheduler {
	prev := make([]string, len(cfg.BaseReq.PreviousBlobHashes))
	copy(prev, cfg.BaseReq.PreviousBlobHashes)
	return &Scheduler{
		cfg:      cfg,
		prevHash: prev,
	}
}

// TriggerNow runs a single scheduled backup immediately, updating the incremental hash watermark on success.
func (s *Scheduler) TriggerNow(ctx context.Context) (BackupSummary, error) {
	s.mu.Lock()
	req := s.cfg.BaseReq
	req.BroadcastScheduledEvent = true
	req.PreviousBlobHashes = append([]string(nil), s.prevHash...)
	s.mu.Unlock()

	summary, err := RunBackup(ctx, s.cfg.Store, s.cfg.Gate, s.cfg.Secrets, req)
	if err == nil {
		s.mu.Lock()
		s.prevHash = append([]string(nil), summary.Manifest.BlobHashes...)
		s.mu.Unlock()
	}
	if s.cfg.OnComplete != nil {
		s.cfg.OnComplete(summary, err)
	}
	return summary, err
}

// Run blocks until ctx is cancelled, triggering a scheduled backup on every cfg.Interval tick.
func (s *Scheduler) Run(ctx context.Context) error {
	if s.cfg.Interval <= 0 {
		return fmt.Errorf("%w: scheduler interval must be positive", ErrInvalidBackupRequest)
	}
	ticker := time.NewTicker(s.cfg.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			_, _ = s.TriggerNow(ctx)
		}
	}
}
