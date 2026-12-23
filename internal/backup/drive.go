package backup

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	// DriveScopeFile is the narrow OAuth scope restricting access strictly to files created by zoorompt (F-26).
	DriveScopeFile = "https://www.googleapis.com/auth/drive.file"
	// DefaultDriveUploadEndpoint is the Google Drive v3 multipart upload API endpoint.
	DefaultDriveUploadEndpoint = "https://www.googleapis.com/upload/drive/v3/files?uploadType=multipart"
	// AgeHeaderPrefix is the canonical version line at the start of every filippo.io/age encrypted stream.
	AgeHeaderPrefix = "age-encryption.org/v1\n"
)

var (
	// ErrNotEncryptedArchive is returned when a non-age-encrypted file is passed to a remote or plugin backup target (D-10b).
	ErrNotEncryptedArchive = errors.New("backup archive is not locally age-encrypted (D-10b)")
	// ErrDriveRedirectRefused is returned when a Google Drive upload endpoint attempts an HTTP redirect.
	ErrDriveRedirectRefused = errors.New("google drive upload refused HTTP redirect")
	// ErrDriveInsecureEndpoint is returned when a non-HTTPS endpoint is configured for Drive upload.
	ErrDriveInsecureEndpoint = errors.New("google drive upload requires HTTPS endpoint")
)

// DriveUploadRequest describes a single encrypted backup archive upload to Google Drive (drive.file scope).
type DriveUploadRequest struct {
	Actor         string
	BackupID      string
	ArchivePath   string
	FileName      string
	FolderID      string
	ManifestHash  string
	ArchiveSHA256 string
	SizeBytes     int64
	Incremental   bool
	DataClass     store.DataClass
	ConsentGiven  bool
}

// DriveUploadResult reports the remote Google Drive file metadata after upload.
type DriveUploadResult struct {
	FileID           string `json:"id"`
	Name             string `json:"name"`
	BytesTransferred int64  `json:"bytesTransferred"`
}

// DriveUploader uploads locally age-encrypted backup archives to Google Drive (F-26, D-10b).
// All implementations MUST route authorization through internal/egress before dialing.
type DriveUploader interface {
	UploadArchive(ctx context.Context, req DriveUploadRequest) (DriveUploadResult, error)
}

// HTTPDriveConfig configures the pure-Go Google Drive v3 API uploader.
type HTTPDriveConfig struct {
	Endpoint              string            // Defaults to DefaultDriveUploadEndpoint
	Timeout               time.Duration     // Defaults to 5 minutes
	Transport             http.RoundTripper // Optional transport override (defaults to hardened TLS 1.2+ transport)
	AllowInsecureLoopback bool              // For local loopback HTTP tests only
}

// HTTPDriveUploader implements DriveUploader over HTTPS using the Keychain OAuth token
// (secrets.GoogleDriveToken, drive.file scope) and mandatory internal/egress gating (N-01, N-08, D-10b).
type HTTPDriveUploader struct {
	gate     *egress.Gate
	secrets  *secrets.Store
	endpoint string
	client   *http.Client
}

// NewHTTPDriveUploader constructs a hardened Google Drive uploader with TLS 1.2+ and redirect refusal.
func NewHTTPDriveUploader(gate *egress.Gate, sec *secrets.Store, cfg HTTPDriveConfig) (*HTTPDriveUploader, error) {
	if gate == nil {
		return nil, errors.New("egress gate is required for Google Drive uploader (N-01)")
	}
	if sec == nil {
		return nil, errors.New("secrets store is required for Google Drive uploader (N-08)")
	}
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" {
		endpoint = DefaultDriveUploadEndpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid Google Drive upload endpoint %q", endpoint)
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		// Allowed.
	case "http":
		if !cfg.AllowInsecureLoopback || !isLoopbackHost(u.Hostname()) {
			return nil, fmt.Errorf("%w: %s", ErrDriveInsecureEndpoint, u.Scheme)
		}
	default:
		return nil, fmt.Errorf("%w: unsupported scheme %q", ErrDriveInsecureEndpoint, u.Scheme)
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	transport := cfg.Transport
	if transport == nil {
		transport = &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
			Proxy:               nil, // SEC-04: never obey ambient HTTP_PROXY for authenticated Drive uploads
			DialContext:         (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout: 10 * time.Second,
		}
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return ErrDriveRedirectRefused
		},
	}

	return &HTTPDriveUploader{
		gate:     gate,
		secrets:  sec,
		endpoint: endpoint,
		client:   client,
	}, nil
}

// UploadArchive verifies the archive is age-encrypted, authorizes egress (Row 15, D-10b),
// retrieves secrets.GoogleDriveToken from the keychain, and uploads via Drive v3 multipart/related.
func (u *HTTPDriveUploader) UploadArchive(ctx context.Context, req DriveUploadRequest) (DriveUploadResult, error) {
	if strings.TrimSpace(req.ArchivePath) == "" {
		return DriveUploadResult{}, errors.New("archivePath is required")
	}
	// Defense-in-depth D-10b check: verify file begins with age ciphertext header before any egress.
	if err := verifyAgeHeader(req.ArchivePath); err != nil {
		return DriveUploadResult{}, err
	}

	dataClass := req.DataClass
	if !dataClass.Valid() {
		dataClass = store.ClassLocalOnly // fail closed
	}
	actor := req.Actor
	if actor == "" {
		actor = "author"
	}
	target := req.BackupID
	if target == "" {
		target = req.ManifestHash
	}

	// Mandatory egress gate check (Row 15: DestBackupRemote, PurposeBackup, D-10b consent).
	if _, err := u.gate.Prepare(ctx, egress.Request{
		Actor:                  actor,
		Target:                 target,
		Destination:            "backup:google_drive",
		DestKind:               egress.DestBackupRemote,
		Purpose:                egress.PurposeBackup,
		DataClass:              dataClass,
		IsEncryptedArchive:     true,
		AuthorConfirmedConsent: req.ConsentGiven,
		SkipSecretScan:         true,
	}, nil); err != nil {
		return DriveUploadResult{}, err
	}

	tokenVal, err := u.secrets.Get(ctx, secrets.GoogleDriveToken)
	if err != nil {
		return DriveUploadResult{}, fmt.Errorf("load Google Drive token from keychain: %w", err)
	}
	knownSecrets := []secrets.Value{tokenVal}

	info, err := os.Stat(req.ArchivePath)
	if err != nil {
		return DriveUploadResult{}, fmt.Errorf("stat archive: %w", err)
	}
	fileName := strings.TrimSpace(req.FileName)
	if fileName == "" {
		fileName = filepath.Base(req.ArchivePath)
	}

	meta := map[string]any{
		"name":     fileName,
		"mimeType": "application/octet-stream",
		"appProperties": map[string]string{
			"zoorompt_backup_id":     req.BackupID,
			"zoorompt_manifest_hash": req.ManifestHash,
			"zoorompt_archive_sha":   req.ArchiveSHA256,
			"zoorompt_scope":         DriveScopeFile,
		},
	}
	if req.FolderID != "" {
		meta["parents"] = []string{req.FolderID}
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return DriveUploadResult{}, fmt.Errorf("marshal Drive metadata: %w", err)
	}

	archiveFile, err := os.Open(req.ArchivePath)
	if err != nil {
		return DriveUploadResult{}, fmt.Errorf("open archive for Drive upload: %w", err)
	}
	defer archiveFile.Close()

	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	boundary := mw.Boundary()

	go func() {
		defer pw.Close()

		metaHeader := textproto.MIMEHeader{}
		metaHeader.Set("Content-Type", "application/json; charset=UTF-8")
		metaPart, partErr := mw.CreatePart(metaHeader)
		if partErr != nil {
			_ = pw.CloseWithError(partErr)
			return
		}
		if _, partErr = metaPart.Write(metaBytes); partErr != nil {
			_ = pw.CloseWithError(partErr)
			return
		}

		mediaHeader := textproto.MIMEHeader{}
		mediaHeader.Set("Content-Type", "application/octet-stream")
		mediaPart, partErr := mw.CreatePart(mediaHeader)
		if partErr != nil {
			_ = pw.CloseWithError(partErr)
			return
		}
		if _, partErr = io.Copy(mediaPart, archiveFile); partErr != nil {
			_ = pw.CloseWithError(partErr)
			return
		}
		if closeErr := mw.Close(); closeErr != nil {
			_ = pw.CloseWithError(closeErr)
		}
	}()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, u.endpoint, pr)
	if err != nil {
		_ = pr.Close()
		return DriveUploadResult{}, fmt.Errorf("create Drive HTTP request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+tokenVal.RevealString())
	httpReq.Header.Set("Content-Type", "multipart/related; boundary="+boundary)

	resp, err := u.client.Do(httpReq)
	if err != nil {
		_ = pr.Close()
		if errors.Is(err, ErrDriveRedirectRefused) {
			return DriveUploadResult{}, ErrDriveRedirectRefused
		}
		return DriveUploadResult{}, fmt.Errorf("google drive upload failed: %s", secrets.RedactText(err.Error(), knownSecrets))
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		safeBody := secrets.RedactText(string(bytes.TrimSpace(respBody)), knownSecrets)
		return DriveUploadResult{}, fmt.Errorf("google drive upload returned HTTP %d: %s", resp.StatusCode, safeBody)
	}

	var parsed struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return DriveUploadResult{}, fmt.Errorf("decode Drive response: %w", err)
	}
	if parsed.Name == "" {
		parsed.Name = fileName
	}

	return DriveUploadResult{
		FileID:           parsed.ID,
		Name:             parsed.Name,
		BytesTransferred: info.Size(),
	}, nil
}

// verifyAgeHeader reads the opening bytes of path and ensures it is a genuine age-encrypted stream (D-10b).
func verifyAgeHeader(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open archive header check: %w", err)
	}
	defer f.Close()

	buf := make([]byte, len(AgeHeaderPrefix))
	n, err := io.ReadFull(f, buf)
	if err != nil || n < len(AgeHeaderPrefix) || string(buf) != AgeHeaderPrefix {
		return ErrNotEncryptedArchive
	}
	return nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
