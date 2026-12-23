package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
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

	// BackupSummary JSON marshaling MUST never serialize RecoveryCode (N-08) while exposing CreatedNewKey.
	rawJSON, err := json.Marshal(BackupSummary{
		BackupID:      "01TEST",
		CreatedNewKey: true,
		RecoveryCode:  code1,
	})
	if err != nil {
		t.Fatalf("marshal summary: %v", err)
	}
	if strings.Contains(string(rawJSON), "AGE-SECRET-"+"KEY-1") {
		t.Fatalf("N-08 VIOLATION: RecoveryCode serialized into BackupSummary JSON")
	}
	if !strings.Contains(string(rawJSON), `"createdNewKey":true`) {
		t.Fatalf("expected createdNewKey=true in BackupSummary JSON, got %s", string(rawJSON))
	}

	// EnsureIdentityWithStatus returns (identity, recoveryCode, createdNewKey, err).
	sec3 := secrets.NewStore(secrets.NewMemoryKeychain(), "zoorompt-test-3")
	statusID1, statusCode1, statusCreated1, err := EnsureIdentityWithStatus(ctx, sec3)
	if err != nil {
		t.Fatalf("EnsureIdentityWithStatus first call: %v", err)
	}
	if !statusCreated1 || !strings.HasPrefix(statusCode1, "AGE-SECRET-"+"KEY-1") || statusID1 == nil {
		t.Fatalf("expected createdNewKey=true with recovery code on first call")
	}
	statusID2, statusCode2, statusCreated2, err := EnsureIdentityWithStatus(ctx, sec3)
	if err != nil {
		t.Fatalf("EnsureIdentityWithStatus second call: %v", err)
	}
	if statusCreated2 || statusCode2 != "" || statusID2.Recipient().String() != statusID1.Recipient().String() {
		t.Fatalf("expected existing identity reused with createdNewKey=false and empty recovery code")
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

// --- 8. RestoreToDir Round-Trip, Permissions & Security Refusals (F-26, N-07, N-12) ---

func TestRestoreToDir_RoundTripAndSecurityRefusals(t *testing.T) {
	ctx := context.Background()
	st, dataDir, gate, sec := newTestEnv(t)

	proj, err := st.CreateProject(ctx, "restore-roundtrip-proj", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	skillBody := "# Restored Prompt\nAlways verify checksums.\n"
	_, contentHash, manifestHash := seedPromptVersion(t, ctx, st, proj.ID, "v1-restore", skillBody)

	backupDir := t.TempDir()
	fullArchive := filepath.Join(backupDir, "full.tar.zst.age")
	sum1, err := RunBackup(ctx, st, gate, sec, BackupRequest{
		TargetPath: fullArchive,
		HomeDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatalf("RunBackup(full): %v", err)
	}
	if !sum1.CreatedNewKey || !sum1.CreatedNewIdentity || sum1.RecoveryCode == "" {
		t.Fatalf("expected CreatedNewKey=true and one-time RecoveryCode on first backup")
	}

	// 1. Round-trip RestoreToDir into empty temp dir using Keychain Secrets.
	restoreTarget := filepath.Join(t.TempDir(), "restored-data")
	res1, err := RestoreToDir(ctx, RestoreRequest{
		ArchivePath:   fullArchive,
		TargetDataDir: restoreTarget,
		Secrets:       sec,
	})
	if err != nil {
		t.Fatalf("RestoreToDir(full): %v", err)
	}
	if !res1.Restored || !res1.IntegrityCheckOK {
		t.Fatalf("expected Restored=true and IntegrityCheckOK=true, got %+v", res1)
	}
	if res1.BlobsRestored != len(sum1.Manifest.IncludedBlobHashes) || res1.BlobsRestored < 2 {
		t.Fatalf("expected >=2 blobs restored, got %d", res1.BlobsRestored)
	}

	// Verify 0700 directory and 0600 file permissions (N-12).
	for _, dirPath := range []string{restoreTarget, filepath.Join(restoreTarget, "blobs"), filepath.Join(restoreTarget, "blobs", contentHash[:2])} {
		info, statErr := os.Stat(dirPath)
		if statErr != nil {
			t.Fatalf("stat restored dir %s: %v", dirPath, statErr)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("expected 0700 mode on %s, got %#o", dirPath, info.Mode().Perm())
		}
	}
	for _, filePath := range []string{
		filepath.Join(restoreTarget, SnapshotDBFileName),
		filepath.Join(restoreTarget, "blobs", contentHash[:2], contentHash),
	} {
		info, statErr := os.Stat(filePath)
		if statErr != nil {
			t.Fatalf("stat restored file %s: %v", filePath, statErr)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("expected 0600 mode on %s, got %#o", filePath, info.Mode().Perm())
		}
	}

	// Open the restored data dir with store.Open and confirm exact data fidelity!
	restoredStore, err := store.Open(restoreTarget)
	if err != nil {
		t.Fatalf("store.Open(restored): %v", err)
	}
	defer restoredStore.Close()

	gotProj, err := restoredStore.GetProject(ctx, proj.ID)
	if err != nil || gotProj.Name != proj.Name {
		t.Fatalf("restored project mismatch: proj=%+v err=%v", gotProj, err)
	}
	gotBlob, err := restoredStore.Blobs().Get(contentHash)
	if err != nil || string(gotBlob) != skillBody {
		t.Fatalf("restored content blob mismatch: got=%q err=%v", string(gotBlob), err)
	}
	if !restoredStore.Blobs().Exists(manifestHash) {
		t.Fatalf("restored manifest blob missing")
	}

	// 2. Round-trip RestoreToDir using explicit RecoveryCode + ImportIdentity on a fresh replacement machine Keychain.
	freshSec := secrets.NewStore(secrets.NewMemoryKeychain(), "zoorompt-replacement")
	replacementDir := t.TempDir() // existing empty directory must succeed without Overwrite=true
	res2, err := RestoreToDir(ctx, RestoreRequest{
		ArchivePath:    fullArchive,
		TargetDataDir:  replacementDir,
		RecoveryCode:   sum1.RecoveryCode,
		Secrets:        freshSec,
		ImportIdentity: true,
	})
	if err != nil || !res2.Restored {
		t.Fatalf("RestoreToDir(recoveryCode): res=%+v err=%v", res2, err)
	}
	importedID, err := LoadIdentity(ctx, freshSec)
	if err != nil {
		t.Fatalf("expected ImportIdentity to persist key in replacement keychain: %v", err)
	}
	if importedID.Recipient().String() != sum1.RecipientPublicKey {
		t.Fatalf("imported recipient mismatch")
	}

	// 3. Incremental backup -> RestoreToDir with BaseBlobDir copies both delta and base blobs cleanly.
	proj2, err := st.CreateProject(ctx, "restore-inc-proj", store.ClassShareable)
	if err != nil {
		t.Fatalf("CreateProject 2: %v", err)
	}
	_, deltaHash, _ := seedPromptVersion(t, ctx, st, proj2.ID, "v2-inc", "DELTA-RESTORE-CONTENT")
	incArchive := filepath.Join(backupDir, "inc.tar.zst.age")
	sum2, err := RunBackup(ctx, st, gate, sec, BackupRequest{
		TargetPath:         incArchive,
		HomeDir:            t.TempDir(),
		PreviousBlobHashes: sum1.Manifest.BlobHashes,
	})
	if err != nil {
		t.Fatalf("RunBackup(incremental): %v", err)
	}
	if sum2.CreatedNewKey || sum2.CreatedNewIdentity {
		t.Fatalf("expected CreatedNewKey=false on second backup")
	}
	incRestoreTarget := filepath.Join(t.TempDir(), "restored-inc")
	resInc, err := RestoreToDir(ctx, RestoreRequest{
		ArchivePath:   incArchive,
		TargetDataDir: incRestoreTarget,
		Secrets:       sec,
		BaseBlobDir:   filepath.Join(dataDir, "blobs"),
	})
	if err != nil {
		t.Fatalf("RestoreToDir(incremental): %v", err)
	}
	if resInc.BaseBlobsCopied != len(sum2.Manifest.SkippedBlobHashes) {
		t.Fatalf("expected %d base blobs copied, got %d", len(sum2.Manifest.SkippedBlobHashes), resInc.BaseBlobsCopied)
	}
	incStore, err := store.Open(incRestoreTarget)
	if err != nil {
		t.Fatalf("store.Open(restored-inc): %v", err)
	}
	defer incStore.Close()
	if got, err := incStore.Blobs().Get(deltaHash); err != nil || string(got) != "DELTA-RESTORE-CONTENT" {
		t.Fatalf("restored delta blob mismatch: got=%q err=%v", string(got), err)
	}
	if got, err := incStore.Blobs().Get(contentHash); err != nil || string(got) != skillBody {
		t.Fatalf("restored base blob mismatch: got=%q err=%v", string(got), err)
	}

	// 4. Refusal of non-empty directory when Overwrite == false; allowed when Overwrite == true.
	nonEmptyDir := t.TempDir()
	markerFile := filepath.Join(nonEmptyDir, "existing.txt")
	if err := os.WriteFile(markerFile, []byte("keep-me"), 0o600); err != nil {
		t.Fatalf("write marker: %v", err)
	}
	// Also place a stale WAL file to verify Overwrite=true removes it cleanly.
	if err := os.WriteFile(filepath.Join(nonEmptyDir, SnapshotDBFileName+"-wal"), []byte("stale-wal"), 0o600); err != nil {
		t.Fatalf("write stale wal: %v", err)
	}
	if _, err := RestoreToDir(ctx, RestoreRequest{
		ArchivePath:   fullArchive,
		TargetDataDir: nonEmptyDir,
		Overwrite:     false,
		Secrets:       sec,
	}); !errors.Is(err, ErrTargetDirNotEmpty) {
		t.Fatalf("expected ErrTargetDirNotEmpty without Overwrite=true, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(nonEmptyDir, SnapshotDBFileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("target dir should remain untouched on ErrTargetDirNotEmpty")
	}

	if resOW, err := RestoreToDir(ctx, RestoreRequest{
		ArchivePath:   fullArchive,
		TargetDataDir: nonEmptyDir,
		Overwrite:     true,
		Secrets:       sec,
	}); err != nil || !resOW.Restored {
		t.Fatalf("RestoreToDir(Overwrite=true): res=%+v err=%v", resOW, err)
	}
	if _, err := os.Stat(filepath.Join(nonEmptyDir, SnapshotDBFileName+"-wal")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected stale -wal sidecar removed on Overwrite restore")
	}

	// 5. Refusal of TargetDataDir inside a Git repository (direct path AND symlink into git repo, N-07).
	fakeGitRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(fakeGitRoot, ".git"), 0o700); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	gitSubDir := filepath.Join(fakeGitRoot, "nested-data")
	_, err = RestoreToDir(ctx, RestoreRequest{
		ArchivePath:   fullArchive,
		TargetDataDir: gitSubDir,
		Secrets:       sec,
	})
	if !errors.Is(err, ErrTargetInsideGitRepo) || !errors.Is(err, osx.ErrDataDirInsideGit) {
		t.Fatalf("N-07 VIOLATION: expected ErrTargetInsideGitRepo/ErrDataDirInsideGit, got %v", err)
	}
	if _, statErr := os.Stat(gitSubDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("N-07 VIOLATION: target inside git repo was created")
	}

	symlinkToGit := filepath.Join(t.TempDir(), "link-to-git")
	if err := os.MkdirAll(gitSubDir, 0o700); err != nil {
		t.Fatalf("mkdir gitSubDir: %v", err)
	}
	if err := os.Symlink(gitSubDir, symlinkToGit); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := RestoreToDir(ctx, RestoreRequest{
		ArchivePath:   fullArchive,
		TargetDataDir: symlinkToGit,
		Secrets:       sec,
	}); !errors.Is(err, ErrTargetInsideGitRepo) {
		t.Fatalf("N-07 VIOLATION: symlink pointing into git repo must be refused, got %v", err)
	}

	// 6. Refusal of Tar-Slip and symlink-escape archives leaves TargetDataDir completely untouched (N-12).
	id, err := LoadIdentity(ctx, sec)
	if err != nil {
		t.Fatalf("LoadIdentity: %v", err)
	}
	tarSlipArchive := buildCraftedEncryptedArchive(t, id, []craftedEntry{
		{hdr: tar.Header{Name: "../../etc/evil", Typeflag: tar.TypeReg}, body: []byte("pwned")},
	})
	untouchedDir := filepath.Join(t.TempDir(), "must-stay-absent")
	if _, err := RestoreToDir(ctx, RestoreRequest{
		ArchivePath:   tarSlipArchive,
		TargetDataDir: untouchedDir,
		Identity:      id,
	}); !errors.Is(err, ErrTarSlip) {
		t.Fatalf("expected ErrTarSlip on malicious archive, got %v", err)
	}
	if _, statErr := os.Stat(untouchedDir); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("TargetDataDir must not be created when staging Tar-Slip archive fails")
	}

	symlinkArchive := buildCraftedEncryptedArchive(t, id, []craftedEntry{
		{hdr: tar.Header{Name: "escape_link", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}},
	})
	if _, err := RestoreToDir(ctx, RestoreRequest{
		ArchivePath:   symlinkArchive,
		TargetDataDir: untouchedDir,
		Identity:      id,
	}); !errors.Is(err, ErrUnsupportedTarType) {
		t.Fatalf("expected ErrUnsupportedTarType on symlink archive, got %v", err)
	}
}

// --- 9. Google Drive OAuth2 Token Refresh (Proactive Expiry & Reactive 401 via TLS Server) ---

func TestGoogleDriveOAuth2TokenRefresh(t *testing.T) {
	ctx := context.Background()
	st, _, gate, sec := newTestEnv(t)

	proj, err := st.CreateProject(ctx, "drive-oauth-proj", store.ClassLocalOnly)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	seedPromptVersion(t, ctx, st, proj.ID, "v1", "OAUTH-ENCRYPTED-ARCHIVE-BODY")

	// Build a valid age-encrypted archive first using local disk backup so we can feed it to DriveUploader.
	archivePath := filepath.Join(t.TempDir(), "oauth-test.tar.zst.age")
	if _, err := RunBackup(ctx, st, gate, sec, BackupRequest{
		TargetPath: archivePath,
		HomeDir:    t.TempDir(),
	}); err != nil {
		t.Fatalf("create test archive: %v", err)
	}

	// Split synthetic test tokens so secret scanners never flag contiguous token literals.
	expiredToken := "tok-access-" + "expired-0001"
	freshToken1 := "tok-access-" + "refreshed-0002"
	freshToken2 := "tok-access-" + "refreshed-0003"
	refreshTok := "tok-refresh-" + "offline-9999"
	clientID := "zoorompt-desktop-client-id"
	clientSecret := "client-sec-" + "synthetic-8888"

	// Verify DriveOAuthConfig String/GoString never leak secrets (N-08).
	sampleCfg := DriveOAuthConfig{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RefreshToken: refreshTok,
		AccessToken:  expiredToken,
	}
	if s := fmt.Sprintf("%s %#v", sampleCfg, sampleCfg); strings.Contains(s, clientSecret) || strings.Contains(s, refreshTok) || strings.Contains(s, expiredToken) {
		t.Fatalf("N-08 VIOLATION: DriveOAuthConfig formatted output leaked secrets: %s", s)
	}

	var mu sync.Mutex
	var tokenRefreshCount int
	var uploadAttempts int
	var lastFormGrant, lastFormRefresh, lastFormClientID, lastFormClientSecret, lastTokenCT string
	var force401Once bool
	var nextIssuedToken = freshToken1

	// Verify default HTTPDriveUploader transport enforces TLS 1.2+ and Proxy: nil (SEC-04).
	defaultUploader, err := NewHTTPDriveUploader(gate, sec, HTTPDriveConfig{})
	if err != nil {
		t.Fatalf("NewHTTPDriveUploader(default): %v", err)
	}
	defaultTr, ok := defaultUploader.client.Transport.(*http.Transport)
	if !ok || defaultTr.TLSClientConfig == nil || defaultTr.TLSClientConfig.MinVersion != tls.VersionTLS12 {
		t.Fatalf("expected default Drive transport TLS MinVersion=TLS1.2")
	}
	if defaultTr.Proxy != nil {
		t.Fatalf("SEC-04 VIOLATION: expected default Drive transport Proxy=nil")
	}

	tlsSrv, tlsTransport := newInMemoryTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oauth2/token":
			if r.Method != http.MethodPost {
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
				return
			}
			body, _ := io.ReadAll(r.Body)
			vals, _ := parseFormValues(string(body))

			mu.Lock()
			tokenRefreshCount++
			lastTokenCT = r.Header.Get("Content-Type")
			lastFormGrant = vals["grant_type"]
			lastFormRefresh = vals["refresh_token"]
			lastFormClientID = vals["client_id"]
			lastFormClientSecret = vals["client_secret"]
			issued := nextIssuedToken
			mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"access_token":%q,"expires_in":3600,"token_type":"Bearer"}`, issued)

		case "/upload/drive/v3/files":
			_, _ = io.Copy(io.Discard, r.Body)
			mu.Lock()
			uploadAttempts++
			should401 := force401Once
			if force401Once {
				force401Once = false
			}
			expectedTok := nextIssuedToken
			mu.Unlock()

			if should401 {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"invalid_credentials"}`))
				return
			}
			if r.Header.Get("Authorization") != "Bearer "+expectedTok {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"wrong_bearer"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"drive-oauth-file-777","name":"oauth-test.tar.zst.age"}`))

		case "/oauth2/redirect":
			http.Redirect(w, r, "https://evil.example/steal", http.StatusFound)

		case "/oauth2/error":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = fmt.Fprintf(w, `{"error":"invalid_grant","detail":"secret=%s refresh=%s"}`, clientSecret, refreshTok)

		default:
			http.NotFound(w, r)
		}
	}))
	defer tlsSrv.Close()

	baseNow := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)

	// 1. Proactive refresh on expired ExpiresAt stored in Keychain.
	if err := SaveDriveOAuthConfig(ctx, sec, DriveOAuthConfig{
		TokenURL:     tlsSrv.URL + "/oauth2/token",
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RefreshToken: refreshTok,
		AccessToken:  expiredToken,
		ExpiresAt:    baseNow.Add(-5 * time.Minute),
	}); err != nil {
		t.Fatalf("SaveDriveOAuthConfig: %v", err)
	}

	uploader, err := NewHTTPDriveUploader(gate, sec, HTTPDriveConfig{
		Endpoint:  tlsSrv.URL + "/upload/drive/v3/files?uploadType=multipart",
		TokenURL:  tlsSrv.URL + "/oauth2/token",
		Transport: tlsTransport,
		Clock:     func() time.Time { return baseNow },
	})
	if err != nil {
		t.Fatalf("NewHTTPDriveUploader(TLS): %v", err)
	}

	// Refused without D-10b consent BEFORE hitting either token or upload endpoint!
	if _, err := uploader.UploadArchive(ctx, DriveUploadRequest{
		ArchivePath:  archivePath,
		DataClass:    store.ClassLocalOnly,
		ConsentGiven: false,
	}); !errors.Is(err, egress.ErrConsentRequired) {
		t.Fatalf("expected ErrConsentRequired without consent, got %v", err)
	}
	if tokenRefreshCount != 0 || uploadAttempts != 0 {
		t.Fatalf("expected 0 HTTP calls when consent denied, got refresh=%d uploads=%d", tokenRefreshCount, uploadAttempts)
	}

	// With consent -> proactively refreshes expired token via POST application/x-www-form-urlencoded, persists to Keychain, uploads!
	res1, err := uploader.UploadArchive(ctx, DriveUploadRequest{
		BackupID:     "bk-proactive",
		ArchivePath:  archivePath,
		DataClass:    store.ClassLocalOnly,
		ConsentGiven: true,
	})
	if err != nil {
		t.Fatalf("UploadArchive(proactive refresh): %v", err)
	}
	if res1.FileID != "drive-oauth-file-777" {
		t.Fatalf("unexpected Drive upload result: %+v", res1)
	}
	if tokenRefreshCount != 1 || uploadAttempts != 1 {
		t.Fatalf("expected 1 proactive refresh and 1 upload, got refresh=%d uploads=%d", tokenRefreshCount, uploadAttempts)
	}
	if lastTokenCT != "application/x-www-form-urlencoded" || lastFormGrant != "refresh_token" || lastFormRefresh != refreshTok || lastFormClientID != clientID || lastFormClientSecret != clientSecret {
		t.Fatalf("unexpected OAuth2 refresh form: ct=%q grant=%q client=%q", lastTokenCT, lastFormGrant, lastFormClientID)
	}

	// Verify updated DriveOAuthConfig was persisted in Keychain with freshToken1 & new ExpiresAt!
	loadedCfg, structured, err := LoadDriveOAuthConfig(ctx, sec)
	if err != nil || !structured {
		t.Fatalf("LoadDriveOAuthConfig: structured=%v err=%v", structured, err)
	}
	if loadedCfg.AccessToken != freshToken1 || !loadedCfg.ExpiresAt.Equal(baseNow.Add(time.Hour)) {
		t.Fatalf("Keychain not updated with refreshed access token/expiry: expires=%v", loadedCfg.ExpiresAt)
	}

	// Verify egress audit log recorded the OAuth2 refresh call!
	audits, err := st.QueryAudit(ctx, 50)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	foundOAuthAudit := false
	for _, a := range audits {
		if a.Destination == "backup:google_drive_oauth" && strings.HasPrefix(a.Outcome, "allow") {
			foundOAuthAudit = true
			break
		}
	}
	if !foundOAuthAudit {
		t.Fatalf("expected egress audit row for backup:google_drive_oauth")
	}

	// 2. Reactive refresh on HTTP 401 Unauthorized (token not expired locally, but revoked server-side).
	mu.Lock()
	force401Once = true
	nextIssuedToken = freshToken2
	mu.Unlock()

	res2, err := uploader.UploadArchive(ctx, DriveUploadRequest{
		BackupID:     "bk-reactive-401",
		ArchivePath:  archivePath,
		DataClass:    store.ClassLocalOnly,
		ConsentGiven: true,
	})
	if err != nil {
		t.Fatalf("UploadArchive(reactive 401 refresh): %v", err)
	}
	if res2.FileID != "drive-oauth-file-777" {
		t.Fatalf("unexpected 401-retry upload result: %+v", res2)
	}
	if tokenRefreshCount != 2 || uploadAttempts != 3 { // 1st upload + 401 attempt + retry attempt
		t.Fatalf("expected reactive refresh on 401 + single retry, got refresh=%d uploads=%d", tokenRefreshCount, uploadAttempts)
	}
	loadedCfg2, _, err := LoadDriveOAuthConfig(ctx, sec)
	if err != nil || loadedCfg2.AccessToken != freshToken2 {
		t.Fatalf("expected Keychain updated with freshToken2 after 401 retry")
	}

	// 3. Insecure non-HTTPS TokenURL MUST be refused!
	if _, err := NewHTTPDriveUploader(gate, sec, HTTPDriveConfig{
		Endpoint: tlsSrv.URL + "/upload/drive/v3/files",
		TokenURL: "http://oauth2.googleapis.com/token",
	}); !errors.Is(err, ErrDriveInsecureEndpoint) {
		t.Fatalf("expected ErrDriveInsecureEndpoint for http TokenURL, got %v", err)
	}

	// 4. Redirect on OAuth2 token endpoint MUST be refused (ErrDriveRedirectRefused)!
	if _, err := uploader.RefreshAccessToken(ctx, DriveOAuthConfig{
		TokenURL:     tlsSrv.URL + "/oauth2/redirect",
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RefreshToken: refreshTok,
	}, store.ClassShareable, true); !errors.Is(err, ErrDriveRedirectRefused) {
		t.Fatalf("expected ErrDriveRedirectRefused on OAuth token redirect, got %v", err)
	}

	// 5. OAuth2 refresh error response echoing secrets MUST be redacted (N-08)!
	_, err = uploader.RefreshAccessToken(ctx, DriveOAuthConfig{
		TokenURL:     tlsSrv.URL + "/oauth2/error",
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RefreshToken: refreshTok,
	}, store.ClassShareable, true)
	if !errors.Is(err, ErrDriveOAuthRefreshFailed) {
		t.Fatalf("expected ErrDriveOAuthRefreshFailed on 400 error, got %v", err)
	}
	if strings.Contains(err.Error(), clientSecret) || strings.Contains(err.Error(), refreshTok) {
		t.Fatalf("N-08 VIOLATION: OAuth2 secrets leaked in refresh error: %v", err)
	}
}

func parseFormValues(raw string) (map[string]string, error) {
	out := make(map[string]string)
	for _, pair := range strings.Split(raw, "&") {
		if pair == "" {
			continue
		}
		k, v, ok := strings.Cut(pair, "=")
		if !ok {
			continue
		}
		out[k] = v
	}
	return out, nil
}

type pipeListener struct {
	addr   net.Addr
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

func (l *pipeListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *pipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (l *pipeListener) Addr() net.Addr { return l.addr }

func (l *pipeListener) DialContext(ctx context.Context, _, _ string) (net.Conn, error) {
	c1, c2 := net.Pipe()
	select {
	case l.conns <- c2:
		return c1, nil
	case <-l.closed:
		_ = c1.Close()
		_ = c2.Close()
		return nil, net.ErrClosed
	case <-ctx.Done():
		_ = c1.Close()
		_ = c2.Close()
		return nil, ctx.Err()
	}
}

// newInMemoryTLSServer runs a real httptest TLS 1.2+ server over net.Pipe() so TLS handshakes,
// HTTP/1.1 framing, and redirect refusal are exercised end-to-end without requiring OS sockets.
func newInMemoryTLSServer(t *testing.T, h http.Handler) (*httptest.Server, http.RoundTripper) {
	t.Helper()
	pl := &pipeListener{
		addr:   &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 443},
		conns:  make(chan net.Conn, 16),
		closed: make(chan struct{}),
	}
	srv := httptest.NewUnstartedServer(h)
	srv.Listener = pl
	srv.StartTLS()
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.DialContext = pl.DialContext
	tr.Proxy = nil
	if tr.TLSClientConfig != nil {
		tr.TLSClientConfig.MinVersion = tls.VersionTLS12
	}
	return srv, tr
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
