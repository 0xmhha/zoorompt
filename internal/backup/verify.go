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
	"path"
	"path/filepath"
	"strings"

	"filippo.io/age"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/klauspost/compress/zstd"
	_ "modernc.org/sqlite"
)

const (
	// DefaultMaxRestoreBytes caps total decompressed bytes during restore verification to stop zip/zstd bombs (M-06, N-12).
	DefaultMaxRestoreBytes int64 = 512 << 20 // 512 MiB
	// DefaultMaxRestoreEntries caps total tar archive entries during restore verification (M-06).
	DefaultMaxRestoreEntries = 500_000
	// DefaultMaxZstdMemory caps zstd decoder window memory during restore verification.
	DefaultMaxZstdMemory uint64 = 128 << 20 // 128 MiB
)

var (
	// ErrTarSlip is returned when a tar entry attempts absolute-path, backslash, or ".." traversal (N-12, RT-11).
	ErrTarSlip = fmt.Errorf("tar-slip path traversal rejected: %w", osx.ErrPathTraversal)
	// ErrUnsupportedTarType is returned when a tar entry is a symlink, hardlink, device node, or FIFO (N-12, RT-11).
	ErrUnsupportedTarType = errors.New("unsupported tar entry type rejected (symlinks/hardlinks/devices forbidden, RT-11)")
	// ErrPrivatePathInArchive is returned when a tar entry contains a "private" path segment (N-12, RT-11).
	ErrPrivatePathInArchive = fmt.Errorf("private path forbidden in backup archive: %w", osx.ErrPrivatePathRefused)
	// ErrDuplicateTarEntry is returned when an archive contains duplicate (or case-colliding) entries (M-06).
	ErrDuplicateTarEntry = errors.New("duplicate tar archive entry rejected (M-06)")
	// ErrRestoreLimitExceeded is returned when decompressed bytes or entry count exceeds the configured cap (M-06).
	ErrRestoreLimitExceeded = errors.New("backup restore decompression limit exceeded (M-06)")
	// ErrMissingManifest indicates backup-manifest.json is absent from the archive.
	ErrMissingManifest = errors.New("backup-manifest.json missing from archive")
	// ErrMissingSnapshotDB indicates zoorompt.db is absent from the archive.
	ErrMissingSnapshotDB = errors.New("zoorompt.db missing from archive")
	// ErrInvalidManifest indicates backup-manifest.json failed schema or hash validation.
	ErrInvalidManifest = errors.New("invalid backup manifest")
	// ErrTableCountMismatch indicates restored SQLite row counts do not match backup-manifest.json.
	ErrTableCountMismatch = errors.New("restored table row count mismatch")
	// ErrBlobHashMismatch indicates a restored or base blob's recomputed SHA-256 differs from its hash name.
	ErrBlobHashMismatch = errors.New("restored blob SHA-256 mismatch")
	// ErrMissingRestoredBlob indicates a blob listed in backup-manifest.json was not present after restore.
	ErrMissingRestoredBlob = errors.New("expected blob missing during restore verification")
	// ErrDBIntegrityFailed indicates PRAGMA integrity_check did not return "ok" on restored SQLite DB.
	ErrDBIntegrityFailed = errors.New("restored sqlite integrity check failed")
)

// VerifyOptions customizes Tar-Slip-safe restore verification limits and extra parity checks.
type VerifyOptions struct {
	BaseBlobDir         string           // Optional base blobs dir for verifying incremental SkippedBlobHashes
	MaxRestoreBytes     int64            // Decompression-bomb byte cap (defaults to DefaultMaxRestoreBytes = 512 MiB)
	MaxRestoreEntries   int              // Archive entry count cap (defaults to DefaultMaxRestoreEntries)
	ExpectedTableCounts map[string]int64 // Optional extra assertion against caller-expected table row counts
}

// VerifyReport summarizes the outcome of a clean temporary restore test (F-26, 02-design.md §14).
type VerifyReport struct {
	Verified              bool             `json:"verified"`
	ArchivePath           string           `json:"archivePath"`
	Manifest              BackupManifest   `json:"manifest"`
	ManifestHash          string           `json:"manifestHash"`
	TableCounts           map[string]int64 `json:"tableCounts"`
	BlobsVerified         int              `json:"blobsVerified"`
	BaseBlobsVerified     int              `json:"baseBlobsVerified"`
	SkippedBlobsUnchecked int              `json:"skippedBlobsUnchecked"`
	TotalBytesRead        int64            `json:"totalBytesRead"`
	IntegrityCheckOK      bool             `json:"integrityCheckOk"`
}

// VerifyRestore decrypts archivePath with identity, decompresses with a decompression-bomb cap,
// extracts into a clean 0700 temporary restore root with strict Tar-Slip/symlink/private containment
// (N-12, RT-11, M-06), verifies SQLite PRAGMA integrity_check and per-table row counts against
// backup-manifest.json, and recomputes SHA-256 of every restored blob (plus skipped incremental blobs
// in baseBlobDir when provided).
func VerifyRestore(ctx context.Context, archivePath string, identity *age.X25519Identity, baseBlobDir string) (VerifyReport, error) {
	return VerifyRestoreWithOptions(ctx, archivePath, identity, VerifyOptions{
		BaseBlobDir: baseBlobDir,
	})
}

// VerifyRestoreWithOptions executes VerifyRestore with explicit VerifyOptions.
func VerifyRestoreWithOptions(ctx context.Context, archivePath string, identity *age.X25519Identity, opts VerifyOptions) (VerifyReport, error) {
	if strings.TrimSpace(archivePath) == "" {
		return VerifyReport{}, errors.New("archivePath is required")
	}
	if identity == nil {
		return VerifyReport{}, errors.New("age X25519 identity is required for restore verification")
	}

	maxBytes := opts.MaxRestoreBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxRestoreBytes
	}
	maxEntries := opts.MaxRestoreEntries
	if maxEntries <= 0 {
		maxEntries = DefaultMaxRestoreEntries
	}

	f, err := os.Open(archivePath)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("open backup archive: %w", err)
	}
	defer f.Close()

	ageReader, err := age.Decrypt(f, identity)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("decrypt backup archive: %w", err)
	}

	zstdDec, err := zstd.NewReader(ageReader, zstd.WithDecoderMaxMemory(DefaultMaxZstdMemory))
	if err != nil {
		return VerifyReport{}, fmt.Errorf("init zstd decompressor: %w", err)
	}
	defer zstdDec.Close()

	restoreRoot, err := os.MkdirTemp("", "zoorompt-restore-verify-*")
	if err != nil {
		return VerifyReport{}, fmt.Errorf("create temp restore dir: %w", err)
	}
	if err := os.Chmod(restoreRoot, 0o700); err != nil {
		_ = os.RemoveAll(restoreRoot)
		return VerifyReport{}, fmt.Errorf("chmod temp restore dir: %w", err)
	}
	defer os.RemoveAll(restoreRoot)

	capped := &cappedReader{r: zstdDec, limit: maxBytes}
	tr := tar.NewReader(capped)

	seenExact := make(map[string]struct{})
	seenLower := make(map[string]struct{})
	entryCount := 0
	var extractedManifest bool
	var extractedDB bool

	for {
		if err := ctx.Err(); err != nil {
			return VerifyReport{}, err
		}
		hdr, nextErr := tr.Next()
		if errors.Is(nextErr, io.EOF) {
			break
		}
		if nextErr != nil {
			if errors.Is(nextErr, ErrRestoreLimitExceeded) {
				return VerifyReport{}, nextErr
			}
			return VerifyReport{}, fmt.Errorf("read tar header: %w", nextErr)
		}

		entryCount++
		if entryCount > maxEntries {
			return VerifyReport{}, fmt.Errorf("%w: entry count exceeded %d", ErrRestoreLimitExceeded, maxEntries)
		}

		// Enforce ALL Tar-Slip, symlink, private-segment, duplicate, and size checks BEFORE writing a single byte.
		cleanRel, targetPath, isRootDir, err := validateTarHeader(hdr, restoreRoot, seenExact, seenLower, maxBytes-capped.read)
		if err != nil {
			return VerifyReport{}, err
		}
		if isRootDir {
			continue
		}

		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(targetPath, 0o700); err != nil {
				return VerifyReport{}, fmt.Errorf("create restored dir %s: %w", cleanRel, err)
			}
			// Re-verify canonical containment after creation.
			if _, err := osx.ContainPath(restoreRoot, filepath.FromSlash(cleanRel)); err != nil {
				return VerifyReport{}, wrapContainErr(err)
			}

		case tar.TypeReg, tar.TypeRegA:
			parentDir := filepath.Dir(targetPath)
			if err := os.MkdirAll(parentDir, 0o700); err != nil {
				return VerifyReport{}, fmt.Errorf("create parent dir for %s: %w", cleanRel, err)
			}
			// Re-verify canonical containment right before creating file.
			containedTarget, err := osx.ContainPath(restoreRoot, filepath.FromSlash(cleanRel))
			if err != nil {
				return VerifyReport{}, wrapContainErr(err)
			}
			outFile, err := os.OpenFile(containedTarget, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return VerifyReport{}, fmt.Errorf("create restored file %s: %w", cleanRel, err)
			}
			written, copyErr := io.CopyN(outFile, tr, hdr.Size)
			closeErr := outFile.Close()
			if copyErr != nil {
				if errors.Is(copyErr, ErrRestoreLimitExceeded) {
					return VerifyReport{}, copyErr
				}
				return VerifyReport{}, fmt.Errorf("extract %s: %w", cleanRel, copyErr)
			}
			if closeErr != nil {
				return VerifyReport{}, fmt.Errorf("close extracted %s: %w", cleanRel, closeErr)
			}
			if written != hdr.Size {
				return VerifyReport{}, fmt.Errorf("short extraction for %s: wrote %d of %d bytes", cleanRel, written, hdr.Size)
			}
			if cleanRel == ManifestFileName {
				extractedManifest = true
			} else if cleanRel == SnapshotDBFileName {
				extractedDB = true
			}
		}
	}

	if !extractedManifest {
		return VerifyReport{}, ErrMissingManifest
	}
	if !extractedDB {
		return VerifyReport{}, ErrMissingSnapshotDB
	}

	// Parse and validate backup-manifest.json.
	manifestPath, err := osx.ContainPath(restoreRoot, ManifestFileName)
	if err != nil {
		return VerifyReport{}, wrapContainErr(err)
	}
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		return VerifyReport{}, fmt.Errorf("read restored manifest: %w", err)
	}
	var manifest BackupManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return VerifyReport{}, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	if err := validateManifest(&manifest); err != nil {
		return VerifyReport{}, err
	}
	manifestHash := store.HashBytes(manifestBytes)

	// Open restored zoorompt.db read-only and verify integrity_check + per-table row counts.
	restoredDBPath, err := osx.ContainPath(restoreRoot, SnapshotDBFileName)
	if err != nil {
		return VerifyReport{}, wrapContainErr(err)
	}
	restoredCounts, integrityOK, err := verifyRestoredSQLite(ctx, restoredDBPath)
	if err != nil {
		return VerifyReport{}, err
	}
	if err := compareTableCounts("manifest", manifest.TableCounts, restoredCounts); err != nil {
		return VerifyReport{}, err
	}
	if opts.ExpectedTableCounts != nil {
		if err := compareTableCounts("expected", opts.ExpectedTableCounts, restoredCounts); err != nil {
			return VerifyReport{}, err
		}
	}

	// Recompute SHA-256 of EVERY restored blob and verify parity with manifest.IncludedBlobHashes.
	blobsVerified, err := verifyRestoredBlobs(ctx, restoreRoot, manifest.IncludedBlobHashes)
	if err != nil {
		return VerifyReport{}, err
	}

	// Optionally verify incremental SkippedBlobHashes against baseBlobDir.
	baseBlobsVerified := 0
	skippedUnchecked := 0
	if len(manifest.SkippedBlobHashes) > 0 {
		if strings.TrimSpace(opts.BaseBlobDir) != "" {
			n, err := verifyBaseBlobs(ctx, opts.BaseBlobDir, manifest.SkippedBlobHashes)
			if err != nil {
				return VerifyReport{}, err
			}
			baseBlobsVerified = n
		} else {
			skippedUnchecked = len(manifest.SkippedBlobHashes)
		}
	}

	return VerifyReport{
		Verified:              true,
		ArchivePath:           archivePath,
		Manifest:              manifest,
		ManifestHash:          manifestHash,
		TableCounts:           restoredCounts,
		BlobsVerified:         blobsVerified,
		BaseBlobsVerified:     baseBlobsVerified,
		SkippedBlobsUnchecked: skippedUnchecked,
		TotalBytesRead:        capped.read,
		IntegrityCheckOK:      integrityOK,
	}, nil
}

func validateTarHeader(
	hdr *tar.Header,
	restoreRoot string,
	seenExact map[string]struct{},
	seenLower map[string]struct{},
	remainingBytes int64,
) (cleanRel string, targetPath string, isRootDir bool, err error) {
	// 1. Reject disallowed tar entry types immediately (symlinks, hardlinks, devices, FIFOs).
	switch hdr.Typeflag {
	case tar.TypeReg, tar.TypeRegA, tar.TypeDir:
	default:
		return "", "", false, fmt.Errorf("%w: entry %q has forbidden typeflag %q", ErrUnsupportedTarType, hdr.Name, hdr.Typeflag)
	}

	rawName := hdr.Name
	if rawName == "" || strings.ContainsRune(rawName, '\x00') {
		return "", "", false, fmt.Errorf("%w: empty or NUL-containing entry name", ErrTarSlip)
	}
	// 2. Reject backslashes (Windows/mixed-separator traversal) and absolute paths.
	if strings.Contains(rawName, "\\") {
		return "", "", false, fmt.Errorf("%w: backslash forbidden in entry %q", ErrTarSlip, rawName)
	}
	if filepath.IsAbs(rawName) || strings.HasPrefix(rawName, "/") || hasWindowsDrivePrefix(rawName) {
		return "", "", false, fmt.Errorf("%w: absolute path %q", ErrTarSlip, rawName)
	}

	// 3. Inspect raw path segments BEFORE path.Clean so hidden ".." or "private" segments never slip past.
	rawSegments := strings.Split(rawName, "/")
	for _, seg := range rawSegments {
		if seg == ".." {
			return "", "", false, fmt.Errorf("%w: parent traversal segment in %q", ErrTarSlip, rawName)
		}
		if strings.EqualFold(seg, "private") {
			return "", "", false, fmt.Errorf("%w: %q", ErrPrivatePathInArchive, rawName)
		}
	}

	// 4. Reject negative sizes or declared file size exceeding remaining decompression cap.
	if hdr.Size < 0 {
		return "", "", false, fmt.Errorf("%w: negative file size %d on %q", ErrTarSlip, hdr.Size, rawName)
	}
	if hdr.Typeflag != tar.TypeDir && hdr.Size > remainingBytes {
		return "", "", false, fmt.Errorf("%w: entry %q declares %d bytes exceeding remaining cap %d", ErrRestoreLimitExceeded, rawName, hdr.Size, remainingBytes)
	}

	trimmed := strings.TrimSuffix(rawName, "/")
	if trimmed == "" || trimmed == "." {
		if hdr.Typeflag == tar.TypeDir {
			if _, dup := seenExact["."]; dup {
				return "", "", false, fmt.Errorf("%w: %q", ErrDuplicateTarEntry, rawName)
			}
			seenExact["."] = struct{}{}
			return ".", restoreRoot, true, nil
		}
		return "", "", false, fmt.Errorf("%w: invalid file entry name %q", ErrTarSlip, rawName)
	}

	cleaned := path.Clean(trimmed)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || strings.HasPrefix(cleaned, "/") {
		return "", "", false, fmt.Errorf("%w: unsafe normalized path %q from %q", ErrTarSlip, cleaned, rawName)
	}

	// 5. Reject duplicate and case-colliding entries (M-06, protects case-insensitive APFS on macOS).
	lowerKey := strings.ToLower(cleaned)
	if _, dup := seenExact[cleaned]; dup {
		return "", "", false, fmt.Errorf("%w: %q", ErrDuplicateTarEntry, cleaned)
	}
	if _, dup := seenLower[lowerKey]; dup {
		return "", "", false, fmt.Errorf("%w: case-colliding entry %q", ErrDuplicateTarEntry, cleaned)
	}
	seenExact[cleaned] = struct{}{}
	seenLower[lowerKey] = struct{}{}

	// 6. Verify strict canonical containment inside restoreRoot via osx.ContainPath.
	contained, err := osx.ContainPath(restoreRoot, filepath.FromSlash(cleaned))
	if err != nil {
		return "", "", false, wrapContainErr(err)
	}

	return cleaned, contained, false, nil
}

func wrapContainErr(err error) error {
	if errors.Is(err, osx.ErrPrivatePathRefused) {
		return fmt.Errorf("%w: %v", ErrPrivatePathInArchive, err)
	}
	if errors.Is(err, osx.ErrPathTraversal) {
		return fmt.Errorf("%w: %v", ErrTarSlip, err)
	}
	return err
}

func hasWindowsDrivePrefix(name string) bool {
	if len(name) < 2 {
		return false
	}
	c := name[0]
	return ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) && name[1] == ':'
}

func validateManifest(m *BackupManifest) error {
	if m.Version != ManifestVersion {
		return fmt.Errorf("%w: unsupported version %d", ErrInvalidManifest, m.Version)
	}
	if !m.MaxDataClass.Valid() {
		return fmt.Errorf("%w: invalid maxDataClass %q", ErrInvalidManifest, m.MaxDataClass)
	}
	if len(m.TableCounts) == 0 {
		return fmt.Errorf("%w: empty tableCounts", ErrInvalidManifest)
	}
	for _, list := range [][]string{m.BlobHashes, m.IncludedBlobHashes, m.SkippedBlobHashes} {
		for _, h := range list {
			if err := store.ValidateHash(h); err != nil {
				return fmt.Errorf("%w: invalid blob hash %q: %v", ErrInvalidManifest, h, err)
			}
		}
	}
	return nil
}

func verifyRestoredSQLite(ctx context.Context, dbPath string) (map[string]int64, bool, error) {
	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=query_only(1)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, false, fmt.Errorf("open restored sqlite db: %w", err)
	}
	defer db.Close()

	var integrityResult string
	if err := db.QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrityResult); err != nil {
		return nil, false, fmt.Errorf("%w: %v", ErrDBIntegrityFailed, err)
	}
	if strings.ToLower(strings.TrimSpace(integrityResult)) != "ok" {
		return nil, false, fmt.Errorf("%w: %s", ErrDBIntegrityFailed, integrityResult)
	}

	counts, err := countTablesFromDB(ctx, db)
	if err != nil {
		return nil, false, fmt.Errorf("count restored sqlite tables: %w", err)
	}
	return counts, true, nil
}

func compareTableCounts(label string, expected, actual map[string]int64) error {
	for tbl, want := range expected {
		got, ok := actual[tbl]
		if !ok {
			return fmt.Errorf("%w: table %q listed in %s missing from restored DB", ErrTableCountMismatch, tbl, label)
		}
		if got != want {
			return fmt.Errorf("%w: table %q %s=%d restored=%d", ErrTableCountMismatch, tbl, label, want, got)
		}
	}
	for tbl, got := range actual {
		if _, ok := expected[tbl]; !ok {
			return fmt.Errorf("%w: unexpected table %q (rows=%d) in restored DB not in %s", ErrTableCountMismatch, tbl, got, label)
		}
	}
	return nil
}

func verifyRestoredBlobs(ctx context.Context, restoreRoot string, includedHashes []string) (int, error) {
	expectedSet := make(map[string]struct{}, len(includedHashes))
	for _, h := range includedHashes {
		expectedSet[h] = struct{}{}
	}

	verifiedSet := make(map[string]struct{}, len(includedHashes))
	blobsRoot := filepath.Join(restoreRoot, "blobs")
	if info, err := os.Stat(blobsRoot); err == nil && info.IsDir() {
		err = filepath.WalkDir(blobsRoot, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			if d.Type()&os.ModeSymlink != 0 {
				return fmt.Errorf("%w: symlink inside restored blobs %s", ErrUnsupportedTarType, p)
			}
			rel, err := filepath.Rel(blobsRoot, p)
			if err != nil {
				return err
			}
			parts := strings.Split(filepath.ToSlash(rel), "/")
			if len(parts) != 2 {
				return fmt.Errorf("%w: malformed blob path blobs/%s", ErrBlobHashMismatch, rel)
			}
			shard, hash := parts[0], parts[1]
			if err := store.ValidateHash(hash); err != nil || shard != hash[:2] {
				return fmt.Errorf("%w: invalid blob filename blobs/%s", ErrBlobHashMismatch, rel)
			}
			gotHash, err := sha256File(p)
			if err != nil {
				return fmt.Errorf("hash restored blob %s: %w", hash, err)
			}
			if gotHash != hash {
				return fmt.Errorf("%w: blob %s computed sha256=%s", ErrBlobHashMismatch, hash, gotHash)
			}
			if _, listed := expectedSet[hash]; !listed {
				return fmt.Errorf("%w: unlisted blob %s extracted from archive", ErrInvalidManifest, hash)
			}
			verifiedSet[hash] = struct{}{}
			return nil
		})
		if err != nil {
			return 0, err
		}
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("stat restored blobs dir: %w", err)
	}

	for _, h := range includedHashes {
		if _, ok := verifiedSet[h]; !ok {
			return 0, fmt.Errorf("%w: included blob %s not extracted from archive", ErrMissingRestoredBlob, h)
		}
	}
	return len(verifiedSet), nil
}

func verifyBaseBlobs(ctx context.Context, baseBlobDir string, skippedHashes []string) (int, error) {
	verified := 0
	for _, hash := range skippedHashes {
		if err := ctx.Err(); err != nil {
			return verified, err
		}
		if err := store.ValidateHash(hash); err != nil {
			return verified, fmt.Errorf("%w: invalid skipped hash %q", ErrInvalidManifest, hash)
		}
		rel := filepath.Join(hash[:2], hash)
		contained, err := osx.ContainPath(baseBlobDir, rel)
		if err != nil {
			return verified, wrapContainErr(err)
		}
		gotHash, err := sha256File(contained)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return verified, fmt.Errorf("%w: skipped blob %s missing from baseBlobDir", ErrMissingRestoredBlob, hash)
			}
			return verified, fmt.Errorf("hash base blob %s: %w", hash, err)
		}
		if gotHash != hash {
			return verified, fmt.Errorf("%w: base blob %s computed sha256=%s", ErrBlobHashMismatch, hash, gotHash)
		}
		verified++
	}
	return verified, nil
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()

	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type cappedReader struct {
	r     io.Reader
	limit int64
	read  int64
}

func (c *cappedReader) Read(p []byte) (int, error) {
	remaining := c.limit - c.read
	if remaining <= 0 {
		var probe [1]byte
		n, err := io.ReadFull(c.r, probe[:])
		if n > 0 {
			return 0, fmt.Errorf("%w: decompressed stream exceeded %d bytes", ErrRestoreLimitExceeded, c.limit)
		}
		if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return 0, io.EOF
		}
		return 0, err
	}
	if int64(len(p)) > remaining {
		p = p[:remaining]
	}
	n, err := c.r.Read(p)
	c.read += int64(n)
	return n, err
}
