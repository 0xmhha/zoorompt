package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
	"github.com/klauspost/compress/zstd"
)

func newTestEnv(t *testing.T) (*store.Store, string, *egress.Gate, *secrets.Store) {
	t.Helper()
	dataDir := t.TempDir()
	st, err := store.Open(dataDir)
	if err != nil {
		t.Fatalf("store.Open(%s): %v", dataDir, err)
	}
	t.Cleanup(func() { _ = st.Close() })
	gate := egress.NewGate(st, nil, nil)
	sec := secrets.NewStore(secrets.NewMemoryKeychain(), "zoorompt-test")
	return st, dataDir, gate, sec
}

func seedPromptVersion(t *testing.T, ctx context.Context, st *store.Store, projID, label, body string) (versionID, contentHash, manifestHash string) {
	t.Helper()
	contentHash, _, err := st.Blobs().Put([]byte(body))
	if err != nil {
		t.Fatalf("put content blob: %v", err)
	}
	manifestJSON := fmt.Sprintf(`{"files":[{"path":"SKILL.md","sha256":"%s"}]}`, contentHash)
	manifestHash, _, err = st.Blobs().Put([]byte(manifestJSON))
	if err != nil {
		t.Fatalf("put manifest blob: %v", err)
	}
	if err := st.PutPromptVersion(ctx, store.PromptVersion{
		ID:           manifestHash,
		Kind:         "skill",
		ManifestBlob: manifestHash,
	}); err != nil {
		t.Fatalf("PutPromptVersion: %v", err)
	}
	if err := st.AddProjectPrompt(ctx, projID, manifestHash); err != nil {
		t.Fatalf("AddProjectPrompt: %v", err)
	}
	if _, err := st.AppendVersionLineage(ctx, store.VersionLineage{
		ProjectID:  projID,
		VersionID:  manifestHash,
		Label:      label,
		OriginKind: "import",
		OriginID:   "test",
	}); err != nil {
		t.Fatalf("AppendVersionLineage: %v", err)
	}
	return manifestHash, contentHash, manifestHash
}

// --- 1. Identity & Recovery Code (D-10b, N-08) ---

func TestEnsureOrLoadIdentityAndRecoveryCode(t *testing.T) {
	ctx := context.Background()
	sec := secrets.NewStore(secrets.NewMemoryKeychain(), "zoorompt-test")

	// Fresh keychain has no identity yet.
	if _, err := LoadIdentity(ctx, sec); !errors.Is(err, ErrIdentityNotFound) {
		t.Fatalf("expected ErrIdentityNotFound on empty keychain, got %v", err)
	}

	// First call creates identity, stores in keychain, and returns recovery code ONCE.
	id1, created1, code1, err := EnsureOrLoadIdentity(ctx, sec)
	if err != nil {
		t.Fatalf("EnsureOrLoadIdentity first call: %v", err)
	}
	if !created1 {
		t.Fatalf("expected createdNew=true on first call")
	}
	if !strings.HasPrefix(code1, "AGE-SECRET-KEY-1") {
		t.Fatalf("expected AGE-SECRET-KEY-1 recovery code, got prefix %q", code1[:min(16, len(code1))])
	}

	// Second call loads existing identity without re-exposing recovery code.
	id2, created2, code2, err := EnsureOrLoadIdentity(ctx, sec)
	if err != nil {
		t.Fatalf("EnsureOrLoadIdentity second call: %v", err)
	}
	if created2 {
		t.Fatalf("expected createdNew=false on second call")
	}
	if code2 != "" {
		t.Fatalf("expected empty recovery code on subsequent load, got non-empty")
	}
	if id1.Recipient().String() != id2.Recipient().String() {
		t.Fatalf("recipient mismatch: %s vs %s", id1.Recipient(), id2.Recipient())
	}

	// Recovery code import on a fresh replacement machine keychain.
	sec2 := secrets.NewStore(secrets.NewMemoryKeychain(), "zoorompt-test-2")
	imported, err := ImportRecoveryCode(ctx, sec2, code1)
	if err != nil {
		t.Fatalf("ImportRecoveryCode: %v", err)
	}
	if imported.Recipient().String() != id1.Recipient().String() {
		t.Fatalf("imported recipient mismatch")
	}

	// Invalid recovery code error MUST never leak secret input (N-08).
	fakeSecret := "AGE-SECRET-" + "KEY-1SENSITIVELEAKCHECK9999999999"
	_, err = ParseRecoveryCode(fakeSecret)
	if !errors.Is(err, ErrInvalidRecoveryCode) {
		t.Fatalf("expected ErrInvalidRecoveryCode, got %v", err)
	}
	if strings.Contains(err.Error(), "SENSITIVELEAKCHECK") {
		t.Fatalf("N-08 VIOLATION: recovery code leaked in error message: %v", err)
	}

	// BackupSummary JSON marshaling MUST never serialize RecoveryCode (N-08).
	rawJSON, err := json.Marshal(BackupSummary{
		BackupID:     "01TEST",
		RecoveryCode: code1,
	})
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}
	if strings.Contains(string(rawJSON), "AGE-SECRET-KEY-1") {
		t.Fatalf("N-08 VIOLATION: RecoveryCode serialized into BackupSummary JSON")
	}
}

// --- 2. Concurrent VACUUM INTO + Incremental Delta + Restore Verifier (F-26, D-10b) ---

func TestBackupIncrementalConcurrentAndVerifyRestore(t *testing.T) {
	ctx := context.Background()
	st, dataDir, gate, sec := newTestEnv(t)

	proj, err := st.CreateProject(ctx, "prompt-lab-shareable", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	secretMarker := "UNIQUE-PLAINTEXT-SKILL-BODY-SHOULD-BE-ENCRYPTED-7741"
	_, blob1, manifest1 := seedPromptVersion(t, ctx, st, proj.ID, "v1", secretMarker)
	extraBlob1, _, err := st.Blobs().Put([]byte("extra-case-input-blob-one"))
	if err != nil {
		t.Fatalf("put extra blob: %v", err)
	}

	// Concurrent writer continuously writing SQLite rows and CAS blobs while RunBackup executes.
	stopWriters := make(chan struct{})
	var writerErr atomic.Value
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 60; i++ {
			select {
			case <-stopWriters:
				return
			default:
			}
			_, wErr := st.CreateProject(ctx, fmt.Sprintf("concurrent-proj-%02d", i), store.ClassShareable)
			if wErr != nil {
				writerErr.Store(wErr)
				return
			}
			if _, _, bErr := st.Blobs().Put([]byte(fmt.Sprintf("concurrent-blob-payload-%d", i))); bErr != nil {
				writerErr.Store(bErr)
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
	}()

	backupDir := t.TempDir()
	firstPath := filepath.Join(backupDir, "full-1.tar.zst.age")
	summary1, err := RunBackup(ctx, st, gate, sec, BackupRequest{
		TargetPath: firstPath,
		HomeDir:    t.TempDir(), // isolated non-synced home
	})
	close(stopWriters)
	wg.Wait()

	if v := writerErr.Load(); v != nil {
		t.Fatalf("concurrent writer failed during VACUUM INTO: %v", v)
	}
	if err != nil {
		t.Fatalf("RunBackup (full concurrent): %v", err)
	}
	if !summary1.CreatedNewIdentity || summary1.RecoveryCode == "" {
		t.Fatalf("expected new identity & one-time recovery code on first backup")
	}
	if summary1.Verified {
		t.Fatalf("backup must report Verified=false until VerifyRestore passes (02-design.md §14)")
	}
	if summary1.DestKind != egress.DestBackupLocal || summary1.IsRemote {
		t.Fatalf("expected local backup destination, got destKind=%s isRemote=%v", summary1.DestKind, summary1.IsRemote)
	}
	if summary1.Manifest.Incremental {
		t.Fatalf("expected first backup to have Incremental=false")
	}
	if len(summary1.Manifest.TableCounts) != 40 {
		t.Fatalf("expected 40 tables in manifest.TableCounts, got %d", len(summary1.Manifest.TableCounts))
	}

	// Verify file permissions (0600) and ciphertext opacity (cannot be read as SQLite/tar/zstd/plaintext).
	info, err := os.Stat(firstPath)
	if err != nil {
		t.Fatalf("stat first backup: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 backup archive mode, got %#o", info.Mode().Perm())
	}
	rawArchive, err := os.ReadFile(firstPath)
	if err != nil {
		t.Fatalf("read raw archive: %v", err)
	}
	if !bytes.HasPrefix(rawArchive, []byte(AgeHeaderPrefix)) {
		t.Fatalf("expected archive to begin with age header")
	}
	for _, forbidden := range []string{"SQLite format 3", secretMarker, ManifestFileName, "prompt-lab-shareable"} {
		if bytes.Contains(rawArchive, []byte(forbidden)) {
			t.Fatalf("ENCRYPTION VIOLATION: archive ciphertext contains plaintext substring %q", forbidden)
		}
	}
	// Zstd frame magic (28 B5 2F FD) must not appear unencrypted.
	if bytes.Contains(rawArchive, []byte{0x28, 0xB5, 0x2F, 0xFD}) {
		t.Fatalf("ENCRYPTION VIOLATION: unencrypted zstd frame magic found in archive")
	}

	// Wrong age identity MUST fail to decrypt.
	wrongID, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("generate wrong identity: %v", err)
	}
	if _, err := VerifyRestore(ctx, firstPath, wrongID, ""); err == nil {
		t.Fatalf("expected VerifyRestore to fail with wrong age identity")
	}

	// Correct identity MUST pass VerifyRestore with exact table counts & blob SHA-256 parity.
	realID, err := LoadIdentity(ctx, sec)
	if err != nil {
		t.Fatalf("LoadIdentity: %v", err)
	}
	rep1, err := VerifyRestore(ctx, firstPath, realID, "")
	if err != nil {
		t.Fatalf("VerifyRestore (full): %v", err)
	}
	if !rep1.Verified || !rep1.IntegrityCheckOK {
		t.Fatalf("expected Verified=true and IntegrityCheckOK=true, got %+v", rep1)
	}
	if rep1.BlobsVerified != len(summary1.Manifest.IncludedBlobHashes) || rep1.BlobsVerified < 3 {
		t.Fatalf("expected >=3 blobs verified matching included hashes, got verified=%d included=%d", rep1.BlobsVerified, len(summary1.Manifest.IncludedBlobHashes))
	}
	// Verify initial blobs are all recorded in first manifest.
	allFirst := toSet(summary1.Manifest.BlobHashes)
	for _, h := range []string{blob1, manifest1, extraBlob1} {
		if !allFirst[h] {
			t.Fatalf("expected blob %s in first backup manifest", h)
		}
	}

	// --- Incremental 2nd backup ---
	// Wait until all concurrent writes finished (already done above), then add 2 new blobs and 1 new project.
	proj2, err := st.CreateProject(ctx, "incremental-delta-proj", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject 2: %v", err)
	}
	_, deltaBlob, deltaManifest := seedPromptVersion(t, ctx, st, proj2.ID, "v2", "BRAND-NEW-INCREMENTAL-DELTA-CONTENT")

	// Capture quiescent live table counts to compare against restored DB too.
	liveBeforeInc, err := st.ListAllTableCounts(ctx)
	if err != nil {
		t.Fatalf("ListAllTableCounts: %v", err)
	}

	secondPath := filepath.Join(backupDir, "inc-2.tar.zst.age")
	summary2, err := RunBackup(ctx, st, gate, sec, BackupRequest{
		TargetPath:         secondPath,
		HomeDir:            t.TempDir(),
		PreviousBlobHashes: summary1.Manifest.BlobHashes,
	})
	if err != nil {
		t.Fatalf("RunBackup (incremental 2): %v", err)
	}
	if summary2.CreatedNewIdentity || summary2.RecoveryCode != "" {
		t.Fatalf("expected existing identity reused on 2nd backup without re-emitting recovery code")
	}
	if !summary2.Manifest.Incremental {
		t.Fatalf("expected Incremental=true on 2nd backup")
	}
	if len(summary2.Manifest.SkippedBlobHashes) != len(summary1.Manifest.BlobHashes) {
		t.Fatalf("expected all %d prior blobs skipped, got %d skipped", len(summary1.Manifest.BlobHashes), len(summary2.Manifest.SkippedBlobHashes))
	}
	incSet := toSet(summary2.Manifest.IncludedBlobHashes)
	if !incSet[deltaBlob] || !incSet[deltaManifest] {
		t.Fatalf("expected new delta blobs in IncludedBlobHashes, got %v", summary2.Manifest.IncludedBlobHashes)
	}
	for _, prev := range summary1.Manifest.BlobHashes {
		if incSet[prev] {
			t.Fatalf("INCREMENTAL VIOLATION: prior blob %s was re-included in 2nd archive", prev)
		}
	}

	// VerifyRestore on incremental backup with baseBlobDir verifies BOTH delta blobs AND skipped base blobs!
	blobDir := filepath.Join(dataDir, "blobs")
	rep2, err := VerifyRestore(ctx, secondPath, realID, blobDir)
	if err != nil {
		t.Fatalf("VerifyRestore (incremental): %v", err)
	}
	if !rep2.Verified || !rep2.IntegrityCheckOK {
		t.Fatalf("expected incremental VerifyRestore to pass")
	}
	if rep2.BlobsVerified != len(summary2.Manifest.IncludedBlobHashes) {
		t.Fatalf("expected %d delta blobs verified, got %d", len(summary2.Manifest.IncludedBlobHashes), rep2.BlobsVerified)
	}
	if rep2.BaseBlobsVerified != len(summary2.Manifest.SkippedBlobHashes) {
		t.Fatalf("expected %d skipped base blobs verified, got %d", len(summary2.Manifest.SkippedBlobHashes), rep2.BaseBlobsVerified)
	}
	if rep2.TableCounts["project"] != liveBeforeInc["project"] {
		t.Fatalf("restored project count=%d, expected %d", rep2.TableCounts["project"], liveBeforeInc["project"])
	}

	// Corrupt a skipped blob in a copy of baseBlobDir -> VerifyRestore MUST detect SHA-256 mismatch!
	corruptBase := copyDir(t, blobDir)
	corruptTarget := filepath.Join(corruptBase, blob1[:2], blob1)
	if err := os.WriteFile(corruptTarget, []byte("TAMPERED-BASE-BLOB"), 0o600); err != nil {
		t.Fatalf("tamper base blob: %v", err)
	}
	if _, err := VerifyRestore(ctx, secondPath, realID, corruptBase); !errors.Is(err, ErrBlobHashMismatch) {
		t.Fatalf("expected ErrBlobHashMismatch on corrupted base blob, got %v", err)
	}

	// Verify in-memory store (store.OpenMemory) fallback blob enumeration + VACUUM INTO works cleanly too.
	memBlobDir := t.TempDir()
	memStore, err := store.OpenMemory(memBlobDir)
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer memStore.Close()
	memProj, err := memStore.CreateProject(ctx, "mem-proj", store.ClassShareable)
	if err != nil {
		t.Fatalf("mem CreateProject: %v", err)
	}
	seedPromptVersion(t, ctx, memStore, memProj.ID, "v1", "in-memory-backup-content")
	memArchive := filepath.Join(backupDir, "mem.tar.zst.age")
	memSum, err := RunBackup(ctx, memStore, egress.NewGate(memStore, nil, nil), sec, BackupRequest{
		TargetPath: memArchive,
		HomeDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatalf("RunBackup (OpenMemory): %v", err)
	}
	if len(memSum.Manifest.IncludedBlobHashes) < 2 {
		t.Fatalf("expected >=2 blobs discovered via DB fallback on OpenMemory, got %d", len(memSum.Manifest.IncludedBlobHashes))
	}
	if _, err := VerifyRestore(ctx, memArchive, realID, ""); err != nil {
		t.Fatalf("VerifyRestore (OpenMemory): %v", err)
	}
}

// --- 3. Remote/Synced Target & Symlink D-10b Consent Gate ---

func TestRemoteTargetAndSymlinkConsentGate(t *testing.T) {
	ctx := context.Background()
	st, _, gate, sec := newTestEnv(t)

	// Simulated home directory containing macOS CloudStorage and iCloud Mobile Documents.
	fakeHome := t.TempDir()
	cloudStorageDir := filepath.Join(fakeHome, "Library", "CloudStorage", "GoogleDrive-author", "zoorompt")
	if err := os.MkdirAll(cloudStorageDir, 0o700); err != nil {
		t.Fatalf("mkdir cloudStorageDir: %v", err)
	}
	icloudDir := filepath.Join(fakeHome, "Library", "Mobile Documents", "com~apple~CloudDocs", "zoorompt")
	if err := os.MkdirAll(icloudDir, 0o700); err != nil {
		t.Fatalf("mkdir icloudDir: %v", err)
	}

	// Local symlink pointing INTO ~/Library/CloudStorage (classic D-10b symlink bypass test!).
	localParent := t.TempDir()
	symlinkDir := filepath.Join(localParent, "looks-local-folder")
	if err := os.Symlink(cloudStorageDir, symlinkDir); err != nil {
		t.Fatalf("os.Symlink: %v", err)
	}

	// Phase A: shareable-only store -> remote backup ALLOWED even without ConfirmedRemoteAndRecovery (Row 15).
	if _, err := st.CreateProject(ctx, "public-prompts", store.ClassShareable); err != nil {
		t.Fatalf("CreateProject shareable: %v", err)
	}
	shareArchive := filepath.Join(symlinkDir, "shareable-ok.tar.zst.age")
	shareSum, err := RunBackup(ctx, st, gate, sec, BackupRequest{
		TargetPath:                 shareArchive,
		HomeDir:                    fakeHome,
		ConfirmedRemoteAndRecovery: false,
	})
	if err != nil {
		t.Fatalf("expected shareable-only remote backup to succeed, got %v", err)
	}
	if shareSum.DestKind != egress.DestBackupRemote || !shareSum.IsRemote || shareSum.RemoteReason != "macos_cloud_storage" {
		t.Fatalf("unexpected remote detection: %+v", shareSum)
	}

	// Phase B: Add a local-only project -> symlink into ~/Library/CloudStorage MUST require D-10b consent!
	if _, err := st.CreateProject(ctx, "private-hr-prompts", store.ClassLocalOnly); err != nil {
		t.Fatalf("CreateProject local-only: %v", err)
	}

	deniedArchive := filepath.Join(symlinkDir, "should-not-exist.tar.zst.age")
	_, err = RunBackup(ctx, st, gate, sec, BackupRequest{
		TargetPath:                 deniedArchive,
		HomeDir:                    fakeHome,
		ConfirmedRemoteAndRecovery: false,
	})
	if !errors.Is(err, egress.ErrConsentRequired) {
		t.Fatalf("D-10b VIOLATION: expected egress.ErrConsentRequired for local-only symlink to CloudStorage, got %v", err)
	}
	if _, statErr := os.Stat(deniedArchive); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("D-10b VIOLATION: archive was written despite declined consent (statErr=%v)", statErr)
	}

	// Verify audit trail recorded deny:CONSENT_REQUIRED.
	audits, err := st.QueryAudit(ctx, 50)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	foundDeny := false
	for _, a := range audits {
		if strings.Contains(a.Outcome, "deny:"+egress.CodeConsentRequired) && a.DataClass == string(store.ClassLocalOnly) {
			foundDeny = true
			break
		}
	}
	if !foundDeny {
		t.Fatalf("expected audit row with deny:%s for local-only, got %+v", egress.CodeConsentRequired, audits)
	}

	// Phase C: With ConfirmedRemoteAndRecovery=true -> succeeds via symlink AND tilde iCloud path!
	allowedArchive := filepath.Join(symlinkDir, "consented-local-only.tar.zst.age")
	allowedSum, err := RunBackup(ctx, st, gate, sec, BackupRequest{
		TargetPath:                 allowedArchive,
		HomeDir:                    fakeHome,
		ConfirmedRemoteAndRecovery: true,
	})
	if err != nil {
		t.Fatalf("expected consented remote backup to succeed, got %v", err)
	}
	if allowedSum.DestKind != egress.DestBackupRemote || !allowedSum.IsRemote || allowedSum.Manifest.MaxDataClass != store.ClassLocalOnly {
		t.Fatalf("unexpected consented summary: %+v", allowedSum)
	}
	id, err := LoadIdentity(ctx, sec)
	if err != nil {
		t.Fatalf("LoadIdentity: %v", err)
	}
	if _, err := VerifyRestore(ctx, allowedArchive, id, ""); err != nil {
		t.Fatalf("VerifyRestore on consented remote backup: %v", err)
	}

	// Phase D: Tilde iCloud path (`~/Library/Mobile Documents/...`) without consent -> denied; with consent -> succeeds.
	tildeTarget := "~/Library/Mobile Documents/com~apple~CloudDocs/zoorompt/icloud-snap.tar.zst.age"
	if _, err := RunBackup(ctx, st, gate, sec, BackupRequest{
		TargetPath:                 tildeTarget,
		HomeDir:                    fakeHome,
		ConfirmedRemoteAndRecovery: false,
	}); !errors.Is(err, egress.ErrConsentRequired) {
		t.Fatalf("expected ErrConsentRequired for iCloud tilde path without consent, got %v", err)
	}
	icloudSum, err := RunBackup(ctx, st, gate, sec, BackupRequest{
		TargetPath:                 tildeTarget,
		HomeDir:                    fakeHome,
		ConfirmedRemoteAndRecovery: true,
	})
	if err != nil {
		t.Fatalf("expected consented iCloud tilde backup to succeed, got %v", err)
	}
	if icloudSum.RemoteReason != "icloud_mobile_documents" {
		t.Fatalf("expected icloud_mobile_documents reason, got %q", icloudSum.RemoteReason)
	}

	// Phase E: redacted project without local-only also requires D-10b consent on remote target.
	stRed, _, gateRed, secRed := newTestEnv(t)
	if _, err := stRed.CreateProject(ctx, "redacted-proj", store.ClassRedacted); err != nil {
		t.Fatalf("CreateProject redacted: %v", err)
	}
	if _, err := RunBackup(ctx, stRed, gateRed, secRed, BackupRequest{
		TargetPath:                 filepath.Join(symlinkDir, "redacted-denied.tar.zst.age"),
		HomeDir:                    fakeHome,
		ConfirmedRemoteAndRecovery: false,
	}); !errors.Is(err, egress.ErrConsentRequired) {
		t.Fatalf("expected ErrConsentRequired for redacted remote backup without consent, got %v", err)
	}
}

// --- 4. RT-11 Tar-Slip, Symlink, Private Path, Duplicate, Tamper & Decompression Bomb ---

type craftedEntry struct {
	hdr  tar.Header
	body []byte
}

func buildCraftedEncryptedArchive(t *testing.T, id *age.X25519Identity, entries []craftedEntry) string {
	t.Helper()
	archivePath := filepath.Join(t.TempDir(), "crafted.tar.zst.age")
	f, err := os.OpenFile(archivePath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("create crafted archive: %v", err)
	}
	aw, err := age.Encrypt(f, id.Recipient())
	if err != nil {
		t.Fatalf("age.Encrypt: %v", err)
	}
	zw, err := zstd.NewWriter(aw)
	if err != nil {
		t.Fatalf("zstd.NewWriter: %v", err)
	}
	tw := tar.NewWriter(zw)
	for _, e := range entries {
		h := e.hdr
		if h.Typeflag == 0 {
			h.Typeflag = tar.TypeReg
		}
		if h.Mode == 0 {
			h.Mode = 0o600
		}
		if h.Typeflag == tar.TypeReg {
			h.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatalf("WriteHeader %q: %v", h.Name, err)
		}
		if h.Typeflag == tar.TypeReg && len(e.body) > 0 {
			if _, err := tw.Write(e.body); err != nil {
				t.Fatalf("Write %q: %v", h.Name, err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("close tar: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zstd: %v", err)
	}
	if err := aw.Close(); err != nil {
		t.Fatalf("close age: %v", err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close file: %v", err)
	}
	return archivePath
}

func TestRT11_TarSlipSymlinkAndPrivateArchiveRejection(t *testing.T) {
	ctx := context.Background()
	id, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("GenerateX25519Identity: %v", err)
	}

	// Sentinel path outside any temp restore root to verify zero writes occur outside root.
	outsideSentinelDir := t.TempDir()
	outsideEvilFile := filepath.Join(outsideSentinelDir, "evil-escaped.txt")

	cases := []struct {
		name    string
		entries []craftedEntry
		wantErr error
		opts    VerifyOptions
	}{
		{
			name: "relative_tar_slip_dotdot",
			entries: []craftedEntry{
				{hdr: tar.Header{Name: "../../etc/evil", Typeflag: tar.TypeReg}, body: []byte("pwned")},
			},
			wantErr: ErrTarSlip,
		},
		{
			name: "nested_tar_slip_dotdot",
			entries: []craftedEntry{
				{hdr: tar.Header{Name: "blobs/ab/../../../../etc/evil", Typeflag: tar.TypeReg}, body: []byte("pwned")},
			},
			wantErr: ErrTarSlip,
		},
		{
			name: "absolute_path_escape",
			entries: []craftedEntry{
				{hdr: tar.Header{Name: outsideEvilFile, Typeflag: tar.TypeReg}, body: []byte("pwned")},
			},
			wantErr: ErrTarSlip,
		},
		{
			name: "backslash_tar_slip",
			entries: []craftedEntry{
				{hdr: tar.Header{Name: `..\..\etc\evil`, Typeflag: tar.TypeReg}, body: []byte("pwned")},
			},
			wantErr: ErrTarSlip,
		},
		{
			name: "symlink_escape",
			entries: []craftedEntry{
				{hdr: tar.Header{Name: "evil_link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}},
			},
			wantErr: ErrUnsupportedTarType,
		},
		{
			name: "symlink_inside_blobs_escape",
			entries: []craftedEntry{
				{hdr: tar.Header{Name: "blobs/aa/escape", Typeflag: tar.TypeSymlink, Linkname: outsideSentinelDir}},
				{hdr: tar.Header{Name: "blobs/aa/escape/evil-escaped.txt", Typeflag: tar.TypeReg}, body: []byte("pwned")},
			},
			wantErr: ErrUnsupportedTarType,
		},
		{
			name: "hardlink_rejected",
			entries: []craftedEntry{
				{hdr: tar.Header{Name: "evil_hardlink", Typeflag: tar.TypeLink, Linkname: "/etc/passwd"}},
			},
			wantErr: ErrUnsupportedTarType,
		},
		{
			name: "fifo_device_rejected",
			entries: []craftedEntry{
				{hdr: tar.Header{Name: "evil_fifo", Typeflag: tar.TypeFifo}},
			},
			wantErr: ErrUnsupportedTarType,
		},
		{
			name: "private_segment_lowercase",
			entries: []craftedEntry{
				{hdr: tar.Header{Name: "work/private/secret.txt", Typeflag: tar.TypeReg}, body: []byte("top-secret")},
			},
			wantErr: ErrPrivatePathInArchive,
		},
		{
			name: "private_segment_mixed_case_apfs",
			entries: []craftedEntry{
				{hdr: tar.Header{Name: "work/Private/secret.txt", Typeflag: tar.TypeReg}, body: []byte("top-secret")},
			},
			wantErr: ErrPrivatePathInArchive,
		},
		{
			name: "duplicate_entry_m06",
			entries: []craftedEntry{
				{hdr: tar.Header{Name: ManifestFileName, Typeflag: tar.TypeReg}, body: []byte(`{}`)},
				{hdr: tar.Header{Name: ManifestFileName, Typeflag: tar.TypeReg}, body: []byte(`{}`)},
			},
			wantErr: ErrDuplicateTarEntry,
		},
		{
			name: "case_collision_duplicate_m06",
			entries: []craftedEntry{
				{hdr: tar.Header{Name: SnapshotDBFileName, Typeflag: tar.TypeReg}, body: []byte("a")},
				{hdr: tar.Header{Name: "ZOOROMPT.DB", Typeflag: tar.TypeReg}, body: []byte("b")},
			},
			wantErr: ErrDuplicateTarEntry,
		},
		{
			name: "decompression_bomb_cap_m06",
			entries: []craftedEntry{
				// 256 KiB of zeros compresses to < 100 bytes in zstd, exceeding 4 KiB cap!
				{hdr: tar.Header{Name: "bomb.bin", Typeflag: tar.TypeReg}, body: bytes.Repeat([]byte{0}, 256*1024)},
			},
			wantErr: ErrRestoreLimitExceeded,
			opts:    VerifyOptions{MaxRestoreBytes: 4096},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			archivePath := buildCraftedEncryptedArchive(t, id, tc.entries)
			var err error
			if tc.opts.MaxRestoreBytes > 0 {
				_, err = VerifyRestoreWithOptions(ctx, archivePath, id, tc.opts)
			} else {
				_, err = VerifyRestore(ctx, archivePath, id, "")
			}
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("case %s: expected error matching %v, got %v", tc.name, tc.wantErr, err)
			}
			if errors.Is(tc.wantErr, ErrTarSlip) && !errors.Is(err, osx.ErrPathTraversal) {
				t.Fatalf("case %s: ErrTarSlip must wrap osx.ErrPathTraversal, got %v", tc.name, err)
			}
			if errors.Is(tc.wantErr, ErrPrivatePathInArchive) && !errors.Is(err, osx.ErrPrivatePathRefused) {
				t.Fatalf("case %s: ErrPrivatePathInArchive must wrap osx.ErrPrivatePathRefused, got %v", tc.name, err)
			}
			if _, statErr := os.Stat(outsideEvilFile); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("RT-11 VIOLATION: file written outside restore root at %s", outsideEvilFile)
			}
		})
	}

	// Also verify blob SHA-256 mismatch and manifest table count mismatch abort VerifyRestore!
	t.Run("tampered_blob_hash_and_table_count_mismatch", func(t *testing.T) {
		st, _, _, _ := newTestEnv(t)
		_, _ = st.CreateProject(ctx, "p1", store.ClassShareable)
		snapPath := filepath.Join(t.TempDir(), "snap.db")
		if err := vacuumIntoSnapshot(ctx, st.DB(), snapPath); err != nil {
			t.Fatalf("vacuumIntoSnapshot: %v", err)
		}
		dbBytes, err := os.ReadFile(snapPath)
		if err != nil {
			t.Fatalf("read snap: %v", err)
		}
		counts, err := st.ListAllTableCounts(ctx)
		if err != nil {
			t.Fatalf("ListAllTableCounts: %v", err)
		}

		// Sub-case A: Tampered blob content whose bytes do NOT match its SHA-256 filename.
		goodHash := store.HashBytes([]byte("authentic-content"))
		manA, _ := json.Marshal(BackupManifest{
			Version:            ManifestVersion,
			CreatedAt:          store.NowRFC3339(),
			TableCounts:        counts,
			BlobHashes:         []string{goodHash},
			IncludedBlobHashes: []string{goodHash},
			SkippedBlobHashes:  []string{},
			MaxDataClass:       store.ClassShareable,
		})
		badBlobArchive := buildCraftedEncryptedArchive(t, id, []craftedEntry{
			{hdr: tar.Header{Name: ManifestFileName}, body: manA},
			{hdr: tar.Header{Name: SnapshotDBFileName}, body: dbBytes},
			{hdr: tar.Header{Name: fmt.Sprintf("blobs/%s/%s", goodHash[:2], goodHash)}, body: []byte("CORRUPTED-CONTENT")},
		})
		if _, err := VerifyRestore(ctx, badBlobArchive, id, ""); !errors.Is(err, ErrBlobHashMismatch) {
			t.Fatalf("expected ErrBlobHashMismatch, got %v", err)
		}

		// Sub-case B: Manifest reports wrong table count for `project`.
		wrongCounts := make(map[string]int64, len(counts))
		for k, v := range counts {
			wrongCounts[k] = v
		}
		wrongCounts["project"] = 999
		manB, _ := json.Marshal(BackupManifest{
			Version:            ManifestVersion,
			CreatedAt:          store.NowRFC3339(),
			TableCounts:        wrongCounts,
			BlobHashes:         []string{},
			IncludedBlobHashes: []string{},
			SkippedBlobHashes:  []string{},
			MaxDataClass:       store.ClassShareable,
		})
		badCountArchive := buildCraftedEncryptedArchive(t, id, []craftedEntry{
			{hdr: tar.Header{Name: ManifestFileName}, body: manB},
			{hdr: tar.Header{Name: SnapshotDBFileName}, body: dbBytes},
		})
		if _, err := VerifyRestore(ctx, badCountArchive, id, ""); !errors.Is(err, ErrTableCountMismatch) {
			t.Fatalf("expected ErrTableCountMismatch, got %v", err)
		}
	})
}

// --- 5. Storage Plugin Ciphertext-Only & D-10b Consent (Real storage-python + Stub) ---

type stubPluginInvoker struct {
	plugins.PluginInvoker
	mu                 sync.Mutex
	pushCalls          int
	lastInstallID      string
	lastDataClass      store.DataClass
	lastParams         plugins.StoragePushParams
	lastConsent        bool
	capturedArchive    []byte
	broadcastEvents    []string
	broadcastDataClass []store.DataClass
}

func (s *stubPluginInvoker) InvokeStoragePush(_ context.Context, installID string, dataClass store.DataClass, params plugins.StoragePushParams, consentConfirmed bool) (plugins.StoragePushResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pushCalls++
	s.lastInstallID = installID
	s.lastDataClass = dataClass
	s.lastParams = params
	s.lastConsent = consentConfirmed
	raw, err := os.ReadFile(params.ArchivePath)
	if err != nil {
		return plugins.StoragePushResult{}, err
	}
	s.capturedArchive = raw
	return plugins.StoragePushResult{
		RemoteRef:        "stub-remote-snap-001.tar.zst.age",
		BytesTransferred: int64(len(raw)),
	}, nil
}

func (s *stubPluginInvoker) BroadcastEvent(_ context.Context, eventName string, dataClass store.DataClass, _ any) ([]plugins.EventDispatchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.broadcastEvents = append(s.broadcastEvents, eventName)
	s.broadcastDataClass = append(s.broadcastDataClass, dataClass)
	return nil, nil
}

func TestStoragePluginBackupReceivesCiphertextOnly(t *testing.T) {
	ctx := context.Background()

	t.Run("stub_invoker_and_scheduler_event", func(t *testing.T) {
		st, _, gate, sec := newTestEnv(t)
		proj, err := st.CreateProject(ctx, "secret-local-only", store.ClassLocalOnly)
		if err != nil {
			t.Fatalf("CreateProject: %v", err)
		}
		secretBody := "CONFIDENTIAL-PAYROLL-PROMPT-9988"
		seedPromptVersion(t, ctx, st, proj.ID, "v1", secretBody)

		stub := &stubPluginInvoker{}

		// Without D-10b consent -> fails BEFORE invoking plugin or writing any archive.
		_, err = RunBackup(ctx, st, gate, sec, BackupRequest{
			StoragePluginInstallID:     "01INSTALLSTUB",
			PluginInvoker:              stub,
			ConfirmedRemoteAndRecovery: false,
		})
		if !errors.Is(err, egress.ErrConsentRequired) {
			t.Fatalf("expected ErrConsentRequired without consent, got %v", err)
		}
		if stub.pushCalls != 0 {
			t.Fatalf("storage plugin must NOT be invoked when consent is declined")
		}

		// With D-10b consent -> plugin receives ONLY age ciphertext (zero plaintext).
		sched := NewScheduler(ScheduleConfig{
			Interval: time.Hour,
			Store:    st,
			Gate:     gate,
			Secrets:  sec,
			BaseReq: BackupRequest{
				StoragePluginInstallID:     "01INSTALLSTUB",
				PluginInvoker:              stub,
				ConfirmedRemoteAndRecovery: true,
			},
		})
		sum, err := sched.TriggerNow(ctx)
		if err != nil {
			t.Fatalf("Scheduler.TriggerNow: %v", err)
		}
		if sum.DestKind != egress.DestBackupStoragePlugin || sum.StorageRemoteRef != "stub-remote-snap-001.tar.zst.age" {
			t.Fatalf("unexpected storage plugin backup summary: %+v", sum)
		}
		if stub.pushCalls != 1 || !stub.lastParams.IsEncryptedArchive || !stub.lastConsent {
			t.Fatalf("unexpected stub push state: calls=%d encrypted=%v consent=%v", stub.pushCalls, stub.lastParams.IsEncryptedArchive, stub.lastConsent)
		}
		if !bytes.HasPrefix(stub.capturedArchive, []byte(AgeHeaderPrefix)) {
			t.Fatalf("storage plugin did not receive age ciphertext")
		}
		if bytes.Contains(stub.capturedArchive, []byte(secretBody)) || bytes.Contains(stub.capturedArchive, []byte("SQLite format 3")) {
			t.Fatalf("D-10b VIOLATION: plaintext leaked into storage plugin payload")
		}
		if len(stub.broadcastEvents) != 1 || stub.broadcastEvents[0] != plugins.EventBackupScheduled {
			t.Fatalf("expected event/backup.scheduled broadcast, got %v", stub.broadcastEvents)
		}

		// Verify captured ciphertext decrypts and passes VerifyRestore!
		capturedFile := filepath.Join(t.TempDir(), "captured.tar.zst.age")
		if err := os.WriteFile(capturedFile, stub.capturedArchive, 0o600); err != nil {
			t.Fatalf("write captured archive: %v", err)
		}
		id, err := LoadIdentity(ctx, sec)
		if err != nil {
			t.Fatalf("LoadIdentity: %v", err)
		}
		if _, err := VerifyRestore(ctx, capturedFile, id, ""); err != nil {
			t.Fatalf("VerifyRestore on storage-pushed archive: %v", err)
		}
	})

	t.Run("real_examples_storage_python_e2e", func(t *testing.T) {
		if _, err := exec.LookPath("python3"); err != nil {
			t.Skip("python3 not installed; skipping real storage-python E2E")
		}
		repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
		if err != nil {
			t.Fatalf("resolve repo root: %v", err)
		}
		pluginSrc := filepath.Join(repoRoot, "examples", "plugins", "storage-python")
		if _, err := os.Stat(filepath.Join(pluginSrc, "zoorompt-plugin.json")); err != nil {
			t.Fatalf("examples/plugins/storage-python not found: %v", err)
		}

		st, dataDir, gate, sec := newTestEnv(t)
		proj, err := st.CreateProject(ctx, "real-storage-local-only", store.ClassLocalOnly)
		if err != nil {
			t.Fatalf("CreateProject: %v", err)
		}
		secretBody := "REAL-STORAGE-PYTHON-CONFIDENTIAL-PAYLOAD-5521"
		seedPromptVersion(t, ctx, st, proj.ID, "v1", secretBody)

		host := plugins.NewHost(plugins.HostConfig{
			DataDir:          dataDir,
			Store:            st,
			Gate:             gate,
			DisableOSSandbox: true, // Safe inside nested sandbox test environments
		})
		defer func() { _ = host.Close(ctx) }()

		pws, rep, err := host.InstallPlugin(ctx, plugins.InstallPluginRequest{
			SourceDir: pluginSrc,
		})
		if err != nil || rep.Verdict == "block" {
			t.Fatalf("install storage-python: err=%v findings=%+v", err, rep.Findings)
		}

		// Without D-10b consent -> blocked by egress Row 16!
		_, err = RunBackup(ctx, st, gate, sec, BackupRequest{
			StoragePluginInstallID:     pws.Install.InstallID,
			PluginInvoker:              host,
			ConfirmedRemoteAndRecovery: false,
		})
		if !errors.Is(err, egress.ErrConsentRequired) {
			t.Fatalf("D-10b VIOLATION: expected ErrConsentRequired on storage-python without consent, got %v", err)
		}

		// With D-10b consent -> real storage-python accepts age ciphertext and stores snapshot.
		sum, err := RunBackup(ctx, st, gate, sec, BackupRequest{
			StoragePluginInstallID:     pws.Install.InstallID,
			PluginInvoker:              host,
			ConfirmedRemoteAndRecovery: true,
		})
		if err != nil {
			t.Fatalf("RunBackup to real storage-python: %v", err)
		}
		if sum.StorageRemoteRef == "" {
			t.Fatalf("expected non-empty StorageRemoteRef from storage-python")
		}

		// Pull archive back from storage-python and confirm ciphertext + clean VerifyRestore!
		pulledPath := filepath.Join(t.TempDir(), "pulled.tar.zst.age")
		pullRes, err := host.InvokeStoragePull(ctx, pws.Install.InstallID, store.ClassLocalOnly, plugins.StoragePullParams{
			RemoteRef: sum.StorageRemoteRef,
			DestPath:  pulledPath,
		})
		if err != nil || !pullRes.BytesVerified {
			t.Fatalf("InvokeStoragePull: res=%+v err=%v", pullRes, err)
		}
		pulledRaw, err := os.ReadFile(pulledPath)
		if err != nil {
			t.Fatalf("read pulled archive: %v", err)
		}
		if !bytes.HasPrefix(pulledRaw, []byte(AgeHeaderPrefix)) || bytes.Contains(pulledRaw, []byte(secretBody)) {
			t.Fatalf("pulled archive from storage-python failed ciphertext check")
		}
		id, err := LoadIdentity(ctx, sec)
		if err != nil {
			t.Fatalf("LoadIdentity: %v", err)
		}
		verifyRep, err := VerifyRestore(ctx, pulledPath, id, "")
		if err != nil || !verifyRep.Verified {
			t.Fatalf("VerifyRestore on storage-python pulled archive failed: rep=%+v err=%v", verifyRep, err)
		}
	})
}

// --- 6. Google Drive API (drive.file scope) Uploader Egress & Ciphertext Checks ---

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestGoogleDriveUploaderEgressAndCiphertextOnly(t *testing.T) {
	ctx := context.Background()
	st, _, gate, sec := newTestEnv(t)

	proj, err := st.CreateProject(ctx, "drive-local-only", store.ClassLocalOnly)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	secretBody := "GOOGLE-DRIVE-ENCRYPTED-ONLY-CONTENT-3319"
	seedPromptVersion(t, ctx, st, proj.ID, "v1", secretBody)

	driveToken := "ya29.test-drive-file-scope-token-secret"
	if err := sec.Set(ctx, secrets.GoogleDriveToken, secrets.NewValue([]byte(driveToken))); err != nil {
		t.Fatalf("set drive token: %v", err)
	}

	// Non-HTTPS external endpoint MUST be rejected.
	if _, err := NewHTTPDriveUploader(gate, sec, HTTPDriveConfig{
		Endpoint: "http://www.googleapis.com/upload/drive/v3/files?uploadType=multipart",
	}); !errors.Is(err, ErrDriveInsecureEndpoint) {
		t.Fatalf("expected ErrDriveInsecureEndpoint for non-HTTPS remote URL, got %v", err)
	}

	var mu sync.Mutex
	var hitCount int
	var gotAuth string
	var gotURL string
	var gotMeta map[string]any
	var gotMedia []byte

	driveTransport := roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		hitCount++
		gotAuth = r.Header.Get("Authorization")
		gotURL = r.URL.String()
		mu.Unlock()

		mediaType, params, parseErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if parseErr != nil || mediaType != "multipart/related" {
			return &http.Response{
				StatusCode: http.StatusBadRequest,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("bad content type")),
			}, nil
		}
		mr := multipart.NewReader(r.Body, params["boundary"])
		p1, err := mr.NextPart()
		if err != nil {
			return &http.Response{
				StatusCode: http.StatusBadRequest,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("missing meta part")),
			}, nil
		}
		metaRaw, _ := io.ReadAll(p1)
		var m map[string]any
		_ = json.Unmarshal(metaRaw, &m)

		p2, err := mr.NextPart()
		if err != nil {
			return &http.Response{
				StatusCode: http.StatusBadRequest,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("missing media part")),
			}, nil
		}
		mediaRaw, _ := io.ReadAll(p2)
		_ = r.Body.Close()

		mu.Lock()
		gotMeta = m
		gotMedia = mediaRaw
		mu.Unlock()

		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"id":"drive-file-12345","name":"backup.tar.zst.age"}`)),
		}, nil
	})

	uploader, err := NewHTTPDriveUploader(gate, sec, HTTPDriveConfig{
		Transport: driveTransport,
	})
	if err != nil {
		t.Fatalf("NewHTTPDriveUploader: %v", err)
	}

	// 1. Plaintext file directly passed to UploadArchive MUST fail BEFORE any HTTP call!
	plainFile := filepath.Join(t.TempDir(), "plain.db")
	_ = os.WriteFile(plainFile, []byte("SQLite format 3\x00not encrypted"), 0o600)
	if _, err := uploader.UploadArchive(ctx, DriveUploadRequest{
		ArchivePath:  plainFile,
		DataClass:    store.ClassShareable,
		ConsentGiven: true,
	}); !errors.Is(err, ErrNotEncryptedArchive) {
		t.Fatalf("expected ErrNotEncryptedArchive on plaintext file, got %v", err)
	}
	if hitCount != 0 {
		t.Fatalf("Drive server was contacted for plaintext file!")
	}

	// 2. RunBackup without D-10b consent MUST fail with ErrConsentRequired and 0 HTTP calls!
	if _, err := RunBackup(ctx, st, gate, sec, BackupRequest{
		DriveUploader:              uploader,
		DriveFolderID:              "folder-abc",
		ConfirmedRemoteAndRecovery: false,
	}); !errors.Is(err, egress.ErrConsentRequired) {
		t.Fatalf("expected ErrConsentRequired without consent, got %v", err)
	}
	if hitCount != 0 {
		t.Fatalf("Drive server was contacted without D-10b consent!")
	}

	// 3. RunBackup WITH consent uploads multipart/related ciphertext to DefaultDriveUploadEndpoint with Bearer token.
	sum, err := RunBackup(ctx, st, gate, sec, BackupRequest{
		DriveUploader:              uploader,
		DriveFolderID:              "folder-abc",
		ConfirmedRemoteAndRecovery: true,
	})
	if err != nil {
		t.Fatalf("RunBackup via HTTPDriveUploader: %v", err)
	}
	if sum.DriveFileID != "drive-file-12345" || sum.DestKind != egress.DestBackupRemote {
		t.Fatalf("unexpected Drive backup summary: %+v", sum)
	}
	if gotURL != DefaultDriveUploadEndpoint {
		t.Fatalf("expected endpoint %q, got %q", DefaultDriveUploadEndpoint, gotURL)
	}
	if gotAuth != "Bearer "+driveToken {
		t.Fatalf("expected Authorization Bearer token header, got %q", gotAuth)
	}
	if !bytes.HasPrefix(gotMedia, []byte(AgeHeaderPrefix)) || bytes.Contains(gotMedia, []byte(secretBody)) {
		t.Fatalf("Drive upload payload was not valid age ciphertext")
	}
	appProps, _ := gotMeta["appProperties"].(map[string]any)
	if appProps["zoorompt_scope"] != DriveScopeFile {
		t.Fatalf("expected drive.file scope metadata, got %+v", appProps)
	}

	// Verify the uploaded ciphertext bytes captured by mock Drive transport pass VerifyRestore!
	uploadedCopy := filepath.Join(t.TempDir(), "from-drive.tar.zst.age")
	_ = os.WriteFile(uploadedCopy, gotMedia, 0o600)
	id, err := LoadIdentity(ctx, sec)
	if err != nil {
		t.Fatalf("LoadIdentity: %v", err)
	}
	if _, err := VerifyRestore(ctx, uploadedCopy, id, ""); err != nil {
		t.Fatalf("VerifyRestore on Drive uploaded bytes: %v", err)
	}

	// 4. HTTP 302 redirect MUST be refused (prevents Bearer token exfiltration).
	redirUploader, err := NewHTTPDriveUploader(gate, sec, HTTPDriveConfig{
		Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			_, _ = io.Copy(io.Discard, r.Body)
			_ = r.Body.Close()
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"https://evil.example/steal-token"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		}),
	})
	if err != nil {
		t.Fatalf("NewHTTPDriveUploader redirect: %v", err)
	}
	if _, err := redirUploader.UploadArchive(ctx, DriveUploadRequest{
		ArchivePath:  uploadedCopy,
		DataClass:    store.ClassShareable,
		ConsentGiven: true,
	}); !errors.Is(err, ErrDriveRedirectRefused) {
		t.Fatalf("expected ErrDriveRedirectRefused on 302 redirect, got %v", err)
	}

	// 5. Error responses echoing token MUST be redacted (N-08).
	errUploader, err := NewHTTPDriveUploader(gate, sec, HTTPDriveConfig{
		Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
			_, _ = io.Copy(io.Discard, r.Body)
			_ = r.Body.Close()
			return &http.Response{
				StatusCode: http.StatusUnauthorized,
				Header:     make(http.Header),
				Body:       io.NopCloser(strings.NewReader("invalid token: " + driveToken)),
				Request:    r,
			}, nil
		}),
	})
	if err != nil {
		t.Fatalf("NewHTTPDriveUploader err: %v", err)
	}
	_, err = errUploader.UploadArchive(ctx, DriveUploadRequest{
		ArchivePath:  uploadedCopy,
		DataClass:    store.ClassShareable,
		ConsentGiven: true,
	})
	if err == nil {
		t.Fatalf("expected error on 401 response")
	}
	if strings.Contains(err.Error(), driveToken) {
		t.Fatalf("N-08 VIOLATION: Google Drive token leaked in error: %v", err)
	}
}

// --- 7. Architectural Invariant Tests (Allowed Imports + Zero SQL UPDATEs) ---

func TestBackupImportAndAppendOnlyInvariants(t *testing.T) {
	allowedInternal := map[string]bool{
		"github.com/0xmhha/zoorompt/internal/osx":     true,
		"github.com/0xmhha/zoorompt/internal/secrets": true,
		"github.com/0xmhha/zoorompt/internal/store":   true,
		"github.com/0xmhha/zoorompt/internal/egress":  true,
		"github.com/0xmhha/zoorompt/internal/plugins": true,
	}
	sqlUpdateRe := regexp.MustCompile(`(?i)\bUPDATE\s+[a-z_"]+\s+SET\b`)

	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		if sqlUpdateRe.Match(raw) {
			t.Fatalf("N-04/D-18 VIOLATION: SQL UPDATE found in %s", name)
		}
		parsed, err := parser.ParseFile(fset, name, raw, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		for _, imp := range parsed.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if strings.HasPrefix(path, "github.com/0xmhha/zoorompt/internal/") && !allowedInternal[path] {
				t.Fatalf("IMPORT INVARIANT VIOLATION in %s: forbidden internal import %q", name, path)
			}
		}
	}
}

func toSet(items []string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, item := range items {
		out[item] = true
	}
	return out
}

func copyDir(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o600)
	})
	if err != nil {
		t.Fatalf("copyDir: %v", err)
	}
	return dst
}
