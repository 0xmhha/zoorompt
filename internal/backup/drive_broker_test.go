package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/store"
)

func TestDriveBroker_SecurityRedTeamAndLifecycle(t *testing.T) {
	ctx := context.Background()
	st, _, gate, sec := newTestEnv(t)

	// Build a valid age-encrypted archive locally so DriveBroker gets genuine age ciphertext.
	proj, err := st.CreateProject(ctx, "drive-broker-proj", store.ClassLocalOnly)
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	seedPromptVersion(t, ctx, st, proj.ID, "v1", "SECRET-LOCAL-PROMPT-PAYLOAD")

	archivePath := filepath.Join(t.TempDir(), "broker-backup.tar.zst.age")
	summary, err := RunBackup(ctx, st, gate, sec, BackupRequest{
		TargetPath: archivePath,
		HomeDir:    t.TempDir(),
	})
	if err != nil {
		t.Fatalf("RunBackup (local archive fixture): %v", err)
	}
	rawArchiveBytes, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatalf("read archive fixture: %v", err)
	}
	expectedArchiveSHA := sha256.Sum256(rawArchiveBytes)
	expectedArchiveSHAHex := hex.EncodeToString(expectedArchiveSHA[:])

	// Synthetic tokens (split literals so static secret scanners never false-positive).
	refreshSecret := "fake-refresh-" + "secret-999"
	expiredAccess := "fake-access-" + "expired-777"
	freshAccess := "fake-access-" + "secret-888"
	rotatedAccess := "fake-access-" + "rotated-999"
	clientSecret := "fake-client-" + "secret-666"
	clientID := "zoorompt-drive-broker-client"

	var mu sync.Mutex
	var tokenCalls, uploadCalls, listCalls, downloadCalls int
	var uploadedBytes []byte
	var lastUploadAuth string
	var lastListQuery string
	var force401Once bool
	var nextIssuedAccess = freshAccess
	storedFileID := "drive_file_12345678"
	plaintextFileID := "plain_file_99999999"

	tlsSrv, tlsTransport := newInMemoryTLSServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/oauth2/token":
			body, _ := io.ReadAll(r.Body)
			vals, _ := parseFormValues(string(body))
			if vals["grant_type"] != "refresh_token" || vals["refresh_token"] != refreshSecret || vals["client_id"] != clientID {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = fmt.Fprintf(w, `{"error":"invalid_grant","echo":"%s %s"}`, refreshSecret, clientSecret)
				return
			}
			mu.Lock()
			tokenCalls++
			issued := nextIssuedAccess
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"access_token":%q,"expires_in":3600,"token_type":"Bearer"}`, issued)

		case r.URL.Path == "/upload/drive/v3/files":
			mu.Lock()
			uploadCalls++
			lastUploadAuth = r.Header.Get("Authorization")
			should401 := force401Once
			if force401Once {
				force401Once = false
			}
			expectedTok := nextIssuedAccess
			mu.Unlock()

			if should401 {
				_, _ = io.Copy(io.Discard, r.Body)
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = fmt.Fprintf(w, `{"error":"expired","token":"%s"}`, expectedTok)
				return
			}
			if r.Header.Get("Authorization") != "Bearer "+expectedTok {
				_, _ = io.Copy(io.Discard, r.Body)
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = fmt.Fprintf(w, `{"error":"bad_auth","got":"%s"}`, r.Header.Get("Authorization"))
				return
			}

			_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil {
				http.Error(w, "bad content-type", http.StatusBadRequest)
				return
			}
			mr := multipart.NewReader(r.Body, params["boundary"])
			var media []byte
			partIdx := 0
			for {
				p, err := mr.NextPart()
				if errors.Is(err, io.EOF) {
					break
				}
				if err != nil {
					http.Error(w, "bad multipart", http.StatusBadRequest)
					return
				}
				data, _ := io.ReadAll(p)
				if partIdx == 1 {
					media = data
				}
				partIdx++
			}
			mu.Lock()
			uploadedBytes = media
			mu.Unlock()

			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"id":%q,"name":"broker-backup.tar.zst.age"}`, storedFileID)

		case r.URL.Path == "/drive/v3/files" && r.Method == http.MethodGet:
			mu.Lock()
			listCalls++
			lastListQuery = r.URL.Query().Get("q")
			expectedTok := nextIssuedAccess
			mu.Unlock()

			if r.Header.Get("Authorization") != "Bearer "+expectedTok {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{
				"files": [
					{
						"id": %q,
						"name": "broker-backup.tar.zst.age",
						"size": "%d",
						"createdTime": "2026-12-29T07:00:00Z",
						"appProperties": {"zoorompt_manifest_hash": %q}
					}
				]
			}`, storedFileID, len(rawArchiveBytes), summary.ManifestHash)

		case r.URL.Path == "/drive/v3/files/"+storedFileID && r.Method == http.MethodGet:
			mu.Lock()
			downloadCalls++
			expectedTok := nextIssuedAccess
			media := uploadedBytes
			mu.Unlock()

			if r.Header.Get("Authorization") != "Bearer "+expectedTok {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(media)

		case r.URL.Path == "/drive/v3/files/"+plaintextFileID && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte("NOT-AN-AGE-ENCRYPTED-STREAM-PLAINTEXT"))

		case r.URL.Path == "/redirect":
			http.Redirect(w, r, "https://attacker.example/steal-token", http.StatusFound)

		case r.URL.Path == "/error-echo":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = fmt.Fprintf(w, `{"error":"boom","leaked_access":"%s","leaked_refresh":"%s","leaked_client":"%s"}`,
				freshAccess, refreshSecret, clientSecret)

		default:
			http.NotFound(w, r)
		}
	}))
	defer tlsSrv.Close()

	baseNow := time.Date(2026, 12, 29, 7, 0, 0, 0, time.UTC)

	// Store an expired token + refresh token in OS Keychain so proactive refresh is exercised.
	if err := SaveDriveOAuthConfig(ctx, sec, DriveOAuthConfig{
		TokenURL:     tlsSrv.URL + "/oauth2/token",
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RefreshToken: refreshSecret,
		AccessToken:  expiredAccess,
		ExpiresAt:    baseNow.Add(-10 * time.Minute),
	}); err != nil {
		t.Fatalf("SaveDriveOAuthConfig: %v", err)
	}

	broker, err := NewDriveBroker(gate, sec, DriveBrokerConfig{
		UploadEndpoint:  tlsSrv.URL + "/upload/drive/v3/files?uploadType=multipart",
		ListEndpoint:    tlsSrv.URL + "/drive/v3/files",
		DownloadBaseURL: tlsSrv.URL + "/drive/v3/files",
		TokenURL:        tlsSrv.URL + "/oauth2/token",
		Transport:       tlsTransport,
		Clock:           func() time.Time { return baseNow },
	})
	if err != nil {
		t.Fatalf("NewDriveBroker: %v", err)
	}

	// 1. Plaintext file without AgeHeaderPrefix MUST be rejected with ErrNotEncryptedArchive and 0 bytes sent (D-10b).
	plainPath := filepath.Join(t.TempDir(), "plaintext.tar")
	if err := os.WriteFile(plainPath, []byte("SQLite format 3 plaintext secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := broker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
		Actor:            "plugin:com.test.gdrive",
		PluginID:         "com.test.gdrive",
		DataClass:        store.ClassShareable,
		ConsentConfirmed: true,
		Operation:        "upload",
		ArchivePath:      plainPath,
		ManifestHash:     "deadbeef",
	}); !errors.Is(err, ErrNotEncryptedArchive) {
		t.Fatalf("expected ErrNotEncryptedArchive for plaintext file, got %v", err)
	}
	if uploadCalls != 0 || tokenCalls != 0 {
		t.Fatalf("expected 0 HTTP calls on plaintext rejection, got upload=%d token=%d", uploadCalls, tokenCalls)
	}

	// 2. Symlink archivePath MUST be rejected with ErrDriveArchiveSymlink and 0 HTTP calls.
	symArchive := filepath.Join(t.TempDir(), "link.age")
	if err := os.Symlink(archivePath, symArchive); err != nil {
		t.Fatal(err)
	}
	if _, err := broker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
		Actor:            "plugin:com.test.gdrive",
		PluginID:         "com.test.gdrive",
		DataClass:        store.ClassShareable,
		ConsentConfirmed: true,
		Operation:        "upload",
		ArchivePath:      symArchive,
		ManifestHash:     summary.ManifestHash,
	}); !errors.Is(err, ErrDriveArchiveSymlink) {
		t.Fatalf("expected ErrDriveArchiveSymlink for symlink archive, got %v", err)
	}
	if uploadCalls != 0 || tokenCalls != 0 {
		t.Fatalf("expected 0 HTTP calls on symlink rejection, got upload=%d token=%d", uploadCalls, tokenCalls)
	}

	// 3. local-only AND redacted uploads without ConsentConfirmed=true MUST fail with egress.ErrConsentRequired (Row 16).
	for _, dc := range []store.DataClass{store.ClassLocalOnly, store.ClassRedacted} {
		_, err := broker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
			Actor:            "plugin:com.test.gdrive",
			PluginID:         "com.test.gdrive",
			DataClass:        dc,
			ConsentConfirmed: false,
			Operation:        "upload",
			ArchivePath:      archivePath,
			ManifestHash:     summary.ManifestHash,
		})
		if !errors.Is(err, egress.ErrConsentRequired) {
			t.Fatalf("class=%s: expected egress.ErrConsentRequired without consent, got %v", dc, err)
		}
	}
	if uploadCalls != 0 || tokenCalls != 0 {
		t.Fatalf("expected 0 HTTP calls when consent denied, got upload=%d token=%d", uploadCalls, tokenCalls)
	}

	// 4. Consented upload -> proactively refreshes expired token in Go memory, persists to Keychain, uploads age ciphertext!
	upResp, err := broker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
		Actor:            "plugin:com.test.gdrive",
		PluginID:         "com.test.gdrive",
		DataClass:        store.ClassLocalOnly,
		ConsentConfirmed: true,
		Operation:        "upload",
		ArchivePath:      archivePath,
		ManifestHash:     summary.ManifestHash,
		FileName:         "broker-backup.tar.zst.age",
	})
	if err != nil {
		t.Fatalf("HandleDriveRequest(upload): %v", err)
	}
	if upResp.RemoteRef != "gdrive://"+storedFileID || upResp.FileID != storedFileID || upResp.BytesTransferred != int64(len(rawArchiveBytes)) {
		t.Fatalf("unexpected upload response: %+v", upResp)
	}
	if tokenCalls != 1 || uploadCalls != 1 || lastUploadAuth != "Bearer "+freshAccess {
		t.Fatalf("expected 1 proactive refresh + 1 upload with freshAccess, got tokenCalls=%d uploadCalls=%d", tokenCalls, uploadCalls)
	}
	if !bytes.Equal(uploadedBytes, rawArchiveBytes) {
		t.Fatalf("uploaded ciphertext mismatch: got %d bytes want %d", len(uploadedBytes), len(rawArchiveBytes))
	}

	// Verify refreshed access token was persisted back to OS Keychain.
	persistedCfg, structured, err := LoadDriveOAuthConfig(ctx, sec)
	if err != nil || !structured || persistedCfg.AccessToken != freshAccess {
		t.Fatalf("expected refreshed token persisted to Keychain, structured=%v err=%v", structured, err)
	}

	// Verify upload response JSON NEVER contains any secret token (N-08).
	respJSON, _ := json.Marshal(upResp)
	for _, secret := range []string{refreshSecret, expiredAccess, freshAccess, clientSecret} {
		if strings.Contains(string(respJSON), secret) {
			t.Fatalf("N-08 VIOLATION: upload response leaked secret substring")
		}
	}

	// 5. Reactive 401 refresh retry on upload.
	mu.Lock()
	force401Once = true
	nextIssuedAccess = rotatedAccess
	mu.Unlock()

	if _, err := broker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
		Actor:            "plugin:com.test.gdrive",
		PluginID:         "com.test.gdrive",
		DataClass:        store.ClassLocalOnly,
		ConsentConfirmed: true,
		Operation:        "upload",
		ArchivePath:      archivePath,
		ManifestHash:     summary.ManifestHash,
	}); err != nil {
		t.Fatalf("HandleDriveRequest(upload 401 retry): %v", err)
	}
	if tokenCalls != 2 || uploadCalls != 3 {
		t.Fatalf("expected reactive 401 refresh + retry, got tokenCalls=%d uploadCalls=%d", tokenCalls, uploadCalls)
	}

	// 6. List operation returns StorageSnapshot slice with metadata and rejects FolderID injection.
	listResp, err := broker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
		Actor:     "plugin:com.test.gdrive",
		PluginID:  "com.test.gdrive",
		DataClass: store.ClassLocalOnly,
		Operation: "list",
		FolderID:  "folder_abc123",
	})
	if err != nil {
		t.Fatalf("HandleDriveRequest(list): %v", err)
	}
	if len(listResp.Snapshots) != 1 {
		t.Fatalf("expected 1 snapshot from list, got %d", len(listResp.Snapshots))
	}
	snap := listResp.Snapshots[0]
	if snap.RemoteRef != "gdrive://"+storedFileID || snap.ManifestHash != summary.ManifestHash || snap.SizeBytes != int64(len(rawArchiveBytes)) {
		t.Fatalf("unexpected snapshot metadata: %+v", snap)
	}
	if listCalls != 1 || !strings.Contains(lastListQuery, "'folder_abc123' in parents") {
		t.Fatalf("unexpected list query: %q (calls=%d)", lastListQuery, listCalls)
	}
	if _, err := broker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
		Operation: "list",
		FolderID:  "' or 1=1 --",
	}); !errors.Is(err, ErrInvalidDriveRemoteRef) {
		t.Fatalf("expected ErrInvalidDriveRemoteRef on Drive q injection folderId, got %v", err)
	}

	// 7. Download operation verifies AgeHeaderPrefix, computes SHA-256, writes 0600 atomically!
	destPath := filepath.Join(t.TempDir(), "downloaded.tar.zst.age")
	dlResp, err := broker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
		Actor:     "plugin:com.test.gdrive",
		PluginID:  "com.test.gdrive",
		DataClass: store.ClassLocalOnly,
		Operation: "download",
		RemoteRef: "gdrive://" + storedFileID,
		DestPath:  destPath,
	})
	if err != nil {
		t.Fatalf("HandleDriveRequest(download): %v", err)
	}
	if !dlResp.BytesVerified || dlResp.ManifestHash != expectedArchiveSHAHex || dlResp.BytesTransferred != int64(len(rawArchiveBytes)) {
		t.Fatalf("unexpected download response: %+v (want sha=%s bytes=%d)", dlResp, expectedArchiveSHAHex, len(rawArchiveBytes))
	}
	dlInfo, err := os.Stat(destPath)
	if err != nil || dlInfo.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600 downloaded archive mode, got err=%v mode=%v", err, dlInfo)
	}
	dlBytes, _ := os.ReadFile(destPath)
	if !bytes.Equal(dlBytes, rawArchiveBytes) {
		t.Fatalf("downloaded archive bytes do not match uploaded ciphertext")
	}

	// 8. Download MUST reject non-age plaintext stream with ErrNotEncryptedArchive and leave destPath absent.
	badDest := filepath.Join(t.TempDir(), "must-not-exist.age")
	if _, err := broker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
		Operation: "download",
		RemoteRef: "gdrive://" + plaintextFileID,
		DestPath:  badDest,
	}); !errors.Is(err, ErrNotEncryptedArchive) {
		t.Fatalf("expected ErrNotEncryptedArchive on plaintext download, got %v", err)
	}
	if _, statErr := os.Stat(badDest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("destPath must not exist after rejected plaintext download")
	}

	// 9. Download MUST reject path-traversal remoteRef values!
	for _, badRef := range []string{
		"gdrive://../../etc/passwd",
		"gdrive://foo/bar",
		"gdrive://abc",
		"https://evil.example/file",
		"gdrive://id?alt=media&evil=1",
	} {
		if _, err := broker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
			Operation: "download",
			RemoteRef: badRef,
			DestPath:  badDest,
		}); !errors.Is(err, ErrInvalidDriveRemoteRef) {
			t.Fatalf("remoteRef=%q: expected ErrInvalidDriveRemoteRef, got %v", badRef, err)
		}
	}

	// 10. HTTP 302 redirect MUST be refused with ErrDriveRedirectRefused!
	redirectBroker, err := NewDriveBroker(gate, sec, DriveBrokerConfig{
		UploadEndpoint:  tlsSrv.URL + "/redirect",
		ListEndpoint:    tlsSrv.URL + "/redirect",
		DownloadBaseURL: tlsSrv.URL + "/redirect",
		TokenURL:        tlsSrv.URL + "/redirect",
		Transport:       tlsTransport,
		Clock:           func() time.Time { return baseNow },
	})
	if err != nil {
		t.Fatalf("NewDriveBroker(redirect): %v", err)
	}
	if _, err := redirectBroker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
		DataClass:        store.ClassShareable,
		ConsentConfirmed: true,
		Operation:        "upload",
		ArchivePath:      archivePath,
	}); !errors.Is(err, ErrDriveRedirectRefused) {
		t.Fatalf("expected ErrDriveRedirectRefused on upload redirect, got %v", err)
	}
	if _, err := redirectBroker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
		Operation: "list",
	}); !errors.Is(err, ErrDriveRedirectRefused) {
		t.Fatalf("expected ErrDriveRedirectRefused on list redirect, got %v", err)
	}

	// 11. Non-HTTPS http:// endpoints MUST be refused with ErrDriveInsecureEndpoint!
	for name, cfg := range map[string]DriveBrokerConfig{
		"upload":   {UploadEndpoint: "http://127.0.0.1:8080/upload"},
		"list":     {ListEndpoint: "http://www.googleapis.com/drive/v3/files"},
		"download": {DownloadBaseURL: "http://www.googleapis.com/drive/v3/files"},
		"token":    {TokenURL: "http://oauth2.googleapis.com/token"},
	} {
		if _, err := NewDriveBroker(gate, sec, cfg); !errors.Is(err, ErrDriveInsecureEndpoint) {
			t.Fatalf("%s: expected ErrDriveInsecureEndpoint for http:// URL, got %v", name, err)
		}
	}

	// 12. Server error bodies echoing secrets MUST be scrubbed before returning error (N-08)!
	// Reset Keychain token to freshAccess so knownSecrets includes freshAccess, refreshSecret, clientSecret.
	if err := SaveDriveOAuthConfig(ctx, sec, DriveOAuthConfig{
		TokenURL:     tlsSrv.URL + "/oauth2/token",
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RefreshToken: refreshSecret,
		AccessToken:  freshAccess,
		ExpiresAt:    baseNow.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	errEchoBroker, err := NewDriveBroker(gate, sec, DriveBrokerConfig{
		UploadEndpoint: tlsSrv.URL + "/error-echo",
		ListEndpoint:   tlsSrv.URL + "/error-echo",
		TokenURL:       tlsSrv.URL + "/oauth2/token",
		Transport:      tlsTransport,
		Clock:          func() time.Time { return baseNow },
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = errEchoBroker.HandleDriveRequest(ctx, plugins.StorageDriveBrokerRequest{
		DataClass:        store.ClassShareable,
		ConsentConfirmed: true,
		Operation:        "upload",
		ArchivePath:      archivePath,
	})
	if err == nil {
		t.Fatalf("expected error from /error-echo endpoint")
	}
	for _, secret := range []string{refreshSecret, freshAccess, rotatedAccess, clientSecret} {
		if strings.Contains(err.Error(), secret) {
			t.Fatalf("N-08 VIOLATION: DriveBroker error leaked secret: %v", err)
		}
	}

	// 13. Audit rows in SQLite MUST NEVER contain any secret token (N-08)!
	audits, err := st.QueryAudit(ctx, 200)
	if err != nil {
		t.Fatalf("QueryAudit: %v", err)
	}
	if len(audits) == 0 {
		t.Fatalf("expected non-empty audit log")
	}
	auditJSON, _ := json.Marshal(audits)
	for _, secret := range []string{refreshSecret, expiredAccess, freshAccess, rotatedAccess, clientSecret} {
		if strings.Contains(string(auditJSON), secret) {
			t.Fatalf("N-08 VIOLATION: audit table leaked secret token")
		}
	}
}
