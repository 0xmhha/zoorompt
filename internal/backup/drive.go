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
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	// DriveScopeFile is the narrow OAuth scope restricting access strictly to files created by zoorompt (F-26).
	DriveScopeFile = "https://www.googleapis.com/auth/drive.file"
	// DefaultDriveUploadEndpoint is the Google Drive v3 multipart upload API endpoint.
	DefaultDriveUploadEndpoint = "https://www.googleapis.com/upload/drive/v3/files?uploadType=multipart"
	// DefaultDriveTokenURL is the Google OAuth2 token endpoint used for refresh_token grants (F-26).
	DefaultDriveTokenURL = "https://oauth2.googleapis.com/token"
	// DefaultTokenRefreshSkew triggers proactive token refresh slightly ahead of ExpiresAt.
	DefaultTokenRefreshSkew = 60 * time.Second
	// AgeHeaderPrefix is the canonical version line at the start of every filippo.io/age encrypted stream.
	AgeHeaderPrefix = "age-encryption.org/v1\n"
)

var (
	// ErrNotEncryptedArchive is returned when a non-age-encrypted file is passed to a remote or plugin backup target (D-10b).
	ErrNotEncryptedArchive = errors.New("backup archive is not locally age-encrypted (D-10b)")
	// ErrDriveRedirectRefused is returned when a Google Drive upload or OAuth endpoint attempts an HTTP redirect.
	ErrDriveRedirectRefused = errors.New("google drive upload refused HTTP redirect")
	// ErrDriveInsecureEndpoint is returned when a non-HTTPS endpoint is configured for Drive upload or OAuth refresh.
	ErrDriveInsecureEndpoint = errors.New("google drive upload requires HTTPS endpoint")
	// ErrDriveOAuthRefreshFailed is returned when the OAuth2 refresh_token exchange fails.
	ErrDriveOAuthRefreshFailed = errors.New("google drive OAuth2 token refresh failed")
	// ErrDriveTokenExpired is returned when the cached OAuth2 access token is expired and no refresh token is available.
	ErrDriveTokenExpired = errors.New("google drive OAuth2 access token expired and cannot be refreshed")
)

// DriveOAuthConfig holds OAuth2 credentials for Google Drive (drive.file scope).
// Serialized strictly inside the OS Keychain (secrets.GoogleDriveToken); never written to files, DB, or logs (N-08).
type DriveOAuthConfig struct {
	TokenURL     string    `json:"tokenUrl,omitempty"`
	ClientID     string    `json:"clientId,omitempty"`
	ClientSecret string    `json:"clientSecret,omitempty"`
	RefreshToken string    `json:"refreshToken,omitempty"`
	AccessToken  string    `json:"accessToken,omitempty"`
	ExpiresAt    time.Time `json:"expiresAt,omitempty"`
}

// String always redacts OAuth2 secrets so accidental fmt formatting cannot leak credentials (N-08).
func (DriveOAuthConfig) String() string { return "[REDACTED]" }

// GoString always redacts OAuth2 secrets so %#v formatting cannot leak credentials (N-08).
func (DriveOAuthConfig) GoString() string { return "[REDACTED]" }

// IsExpired reports whether AccessToken is missing or expires within skew of now.
func (c DriveOAuthConfig) IsExpired(now time.Time, skew time.Duration) bool {
	if strings.TrimSpace(c.AccessToken) == "" {
		return true
	}
	if c.ExpiresAt.IsZero() {
		return false
	}
	return !now.Add(skew).Before(c.ExpiresAt)
}

func (c DriveOAuthConfig) secretValues() []secrets.Value {
	var vals []secrets.Value
	for _, s := range []string{c.AccessToken, c.RefreshToken, c.ClientSecret} {
		if s != "" {
			vals = append(vals, secrets.NewValue([]byte(s)))
		}
	}
	return vals
}

// SaveDriveOAuthConfig serializes cfg as JSON into the OS Keychain under secrets.GoogleDriveToken (N-08).
func SaveDriveOAuthConfig(ctx context.Context, sec *secrets.Store, cfg DriveOAuthConfig) error {
	if sec == nil {
		return errors.New("secrets store is required for Google Drive OAuth config")
	}
	hasAccess := strings.TrimSpace(cfg.AccessToken) != ""
	hasRefresh := strings.TrimSpace(cfg.RefreshToken) != "" && strings.TrimSpace(cfg.ClientID) != ""
	if !hasAccess && !hasRefresh {
		return errors.New("google drive OAuth config requires accessToken or (refreshToken + clientId)")
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return fmt.Errorf("marshal Google Drive OAuth config: %w", err)
	}
	return sec.Set(ctx, secrets.GoogleDriveToken, secrets.NewValue(raw))
}

// LoadDriveOAuthConfig reads secrets.GoogleDriveToken from the OS Keychain.
// It supports both JSON-serialized DriveOAuthConfig (structured=true) and legacy raw Bearer access tokens
// (structured=false) for backwards compatibility. Malformed JSON never echoes secret bytes (N-08).
func LoadDriveOAuthConfig(ctx context.Context, sec *secrets.Store) (cfg DriveOAuthConfig, structured bool, err error) {
	if sec == nil {
		return DriveOAuthConfig{}, false, errors.New("secrets store is required for Google Drive OAuth config")
	}
	val, err := sec.Get(ctx, secrets.GoogleDriveToken)
	if err != nil {
		return DriveOAuthConfig{}, false, err
	}
	raw := strings.TrimSpace(val.RevealString())
	if raw == "" {
		return DriveOAuthConfig{}, false, errors.New("stored Google Drive token is empty")
	}
	if strings.HasPrefix(raw, "{") {
		var parsed DriveOAuthConfig
		if uErr := json.Unmarshal([]byte(raw), &parsed); uErr != nil {
			// Never include raw secret JSON in error messages (N-08).
			return DriveOAuthConfig{}, false, errors.New("stored Google Drive OAuth config in keychain is malformed")
		}
		return parsed, true, nil
	}
	return DriveOAuthConfig{AccessToken: raw}, false, nil
}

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

// HTTPDriveConfig configures the pure-Go Google Drive v3 API uploader and OAuth2 token refresher.
type HTTPDriveConfig struct {
	Endpoint              string            // Defaults to DefaultDriveUploadEndpoint
	TokenURL              string            // Defaults to DefaultDriveTokenURL
	OAuth                 *DriveOAuthConfig // Optional OAuth config fallback if Keychain does not yet store one
	RefreshSkew           time.Duration     // Proactive refresh lead time before ExpiresAt (defaults to 60s)
	Clock                 func() time.Time  // Optional clock override for deterministic tests (defaults to time.Now)
	Timeout               time.Duration     // Defaults to 5 minutes
	Transport             http.RoundTripper // Optional transport override (defaults to hardened TLS 1.2+, Proxy: nil)
	AllowInsecureLoopback bool              // For local loopback HTTP tests only
}

// HTTPDriveUploader implements DriveUploader over HTTPS using the Keychain OAuth token/config
// (secrets.GoogleDriveToken, drive.file scope), automatic egress-gated OAuth2 refresh on expiry
// or HTTP 401, TLS 1.2+, Proxy: nil, and strict redirect refusal (N-01, N-08, D-10b).
type HTTPDriveUploader struct {
	gate                  *egress.Gate
	secrets               *secrets.Store
	endpoint              string
	tokenURL              string
	allowInsecureLoopback bool
	refreshSkew           time.Duration
	nowFn                 func() time.Time
	client                *http.Client

	mu           sync.Mutex
	defaultOAuth *DriveOAuthConfig
}

// NewHTTPDriveUploader constructs a hardened Google Drive uploader with TLS 1.2+, Proxy: nil, and redirect refusal.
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
	if err := validateDriveURL(endpoint, cfg.AllowInsecureLoopback); err != nil {
		return nil, err
	}

	tokenURL := strings.TrimSpace(cfg.TokenURL)
	if tokenURL == "" && cfg.OAuth != nil && strings.TrimSpace(cfg.OAuth.TokenURL) != "" {
		tokenURL = strings.TrimSpace(cfg.OAuth.TokenURL)
	}
	if tokenURL == "" {
		tokenURL = DefaultDriveTokenURL
	}
	if err := validateDriveURL(tokenURL, cfg.AllowInsecureLoopback); err != nil {
		return nil, err
	}

	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	refreshSkew := cfg.RefreshSkew
	if refreshSkew <= 0 {
		refreshSkew = DefaultTokenRefreshSkew
	}
	nowFn := cfg.Clock
	if nowFn == nil {
		nowFn = time.Now
	}

	transport := cfg.Transport
	if transport == nil {
		transport = &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
			Proxy:               nil, // SEC-04: never obey ambient HTTP_PROXY for authenticated Drive requests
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

	var defaultOAuth *DriveOAuthConfig
	if cfg.OAuth != nil {
		cp := *cfg.OAuth
		defaultOAuth = &cp
	}

	return &HTTPDriveUploader{
		gate:                  gate,
		secrets:               sec,
		endpoint:              endpoint,
		tokenURL:              tokenURL,
		allowInsecureLoopback: cfg.AllowInsecureLoopback,
		refreshSkew:           refreshSkew,
		nowFn:                 nowFn,
		client:                client,
		defaultOAuth:          defaultOAuth,
	}, nil
}

func validateDriveURL(rawURL string, allowInsecureLoopback bool) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return fmt.Errorf("invalid Google Drive endpoint URL")
	}
	if u.User != nil {
		return fmt.Errorf("%w: embedded credentials in URL forbidden (N-08)", ErrDriveInsecureEndpoint)
	}
	switch strings.ToLower(u.Scheme) {
	case "https":
		return nil
	case "http":
		if !allowInsecureLoopback || !isLoopbackHost(u.Hostname()) {
			return fmt.Errorf("%w: %s", ErrDriveInsecureEndpoint, u.Scheme)
		}
		return nil
	default:
		return fmt.Errorf("%w: unsupported scheme %q", ErrDriveInsecureEndpoint, u.Scheme)
	}
}

// RefreshAccessToken exchanges cfg.RefreshToken for a fresh Google Drive OAuth2 access token via
// an egress-gated HTTPS POST (application/x-www-form-urlencoded, grant_type=refresh_token, TLS 1.2+,
// Proxy: nil, redirect refusal) and persists the updated DriveOAuthConfig back into the OS Keychain (N-01, N-08).
func (u *HTTPDriveUploader) RefreshAccessToken(ctx context.Context, cfg DriveOAuthConfig, dataClass store.DataClass, consentGiven bool) (DriveOAuthConfig, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.refreshLocked(ctx, cfg, dataClass, consentGiven)
}

func (u *HTTPDriveUploader) refreshLocked(ctx context.Context, cfg DriveOAuthConfig, dataClass store.DataClass, consentGiven bool) (DriveOAuthConfig, error) {
	if strings.TrimSpace(cfg.RefreshToken) == "" {
		return DriveOAuthConfig{}, fmt.Errorf("%w: refreshToken is empty", ErrDriveOAuthRefreshFailed)
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		return DriveOAuthConfig{}, fmt.Errorf("%w: clientId is empty", ErrDriveOAuthRefreshFailed)
	}

	tokenURL := strings.TrimSpace(cfg.TokenURL)
	if tokenURL == "" {
		tokenURL = u.tokenURL
	}
	if err := validateDriveURL(tokenURL, u.allowInsecureLoopback); err != nil {
		return DriveOAuthConfig{}, err
	}

	if !dataClass.Valid() {
		dataClass = store.ClassLocalOnly // fail closed
	}

	// Mandatory egress gate check before dialing the OAuth2 token endpoint (N-01, Row 15).
	if _, err := u.gate.Prepare(ctx, egress.Request{
		Actor:                  "author",
		Target:                 "oauth2:refresh_token",
		Destination:            "backup:google_drive_oauth",
		DestKind:               egress.DestBackupRemote,
		Purpose:                egress.PurposeBackup,
		DataClass:              dataClass,
		IsEncryptedArchive:     true,
		AuthorConfirmedConsent: consentGiven,
		SkipSecretScan:         true,
	}, nil); err != nil {
		return DriveOAuthConfig{}, err
	}

	form := url.Values{}
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", cfg.RefreshToken)
	form.Set("client_id", cfg.ClientID)
	if cfg.ClientSecret != "" {
		form.Set("client_secret", cfg.ClientSecret)
	}

	knownSecrets := cfg.secretValues()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return DriveOAuthConfig{}, fmt.Errorf("%w: create token refresh request: %s", ErrDriveOAuthRefreshFailed, secrets.RedactText(err.Error(), knownSecrets))
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := u.client.Do(httpReq)
	if err != nil {
		if errors.Is(err, ErrDriveRedirectRefused) {
			return DriveOAuthConfig{}, ErrDriveRedirectRefused
		}
		return DriveOAuthConfig{}, fmt.Errorf("%w: %s", ErrDriveOAuthRefreshFailed, secrets.RedactText(err.Error(), knownSecrets))
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		safeBody := secrets.RedactText(string(bytes.TrimSpace(respBody)), knownSecrets)
		return DriveOAuthConfig{}, fmt.Errorf("%w: HTTP %d: %s", ErrDriveOAuthRefreshFailed, resp.StatusCode, safeBody)
	}

	var parsed struct {
		AccessToken  string `json:"access_token"`
		ExpiresIn    int64  `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return DriveOAuthConfig{}, fmt.Errorf("%w: decode token response: %s", ErrDriveOAuthRefreshFailed, secrets.RedactText(err.Error(), knownSecrets))
	}
	if strings.TrimSpace(parsed.AccessToken) == "" {
		return DriveOAuthConfig{}, fmt.Errorf("%w: empty access_token in response", ErrDriveOAuthRefreshFailed)
	}

	updated := cfg
	updated.TokenURL = tokenURL
	updated.AccessToken = parsed.AccessToken
	if strings.TrimSpace(parsed.RefreshToken) != "" {
		updated.RefreshToken = parsed.RefreshToken
	}
	if parsed.ExpiresIn > 0 {
		updated.ExpiresAt = u.nowFn().UTC().Add(time.Duration(parsed.ExpiresIn) * time.Second)
	}

	if err := SaveDriveOAuthConfig(ctx, u.secrets, updated); err != nil {
		return DriveOAuthConfig{}, fmt.Errorf("persist refreshed Google Drive OAuth config in keychain: %w", err)
	}
	if u.defaultOAuth != nil {
		cp := updated
		u.defaultOAuth = &cp
	}

	return updated, nil
}

func (u *HTTPDriveUploader) resolveOAuthLocked(ctx context.Context) (DriveOAuthConfig, error) {
	cfg, _, err := LoadDriveOAuthConfig(ctx, u.secrets)
	if err == nil {
		return cfg, nil
	}
	if errors.Is(err, osx.ErrSecretNotFound) && u.defaultOAuth != nil {
		return *u.defaultOAuth, nil
	}
	return DriveOAuthConfig{}, fmt.Errorf("load Google Drive token from keychain: %w", err)
}

// UploadArchive verifies the archive is age-encrypted, authorizes egress (Row 15, D-10b),
// loads or refreshes the Keychain OAuth2 access token (proactively on expiry or reactively on 401),
// and uploads via Drive v3 multipart/related.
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

	u.mu.Lock()
	oauthCfg, err := u.resolveOAuthLocked(ctx)
	if err == nil && oauthCfg.IsExpired(u.nowFn(), u.refreshSkew) {
		if strings.TrimSpace(oauthCfg.RefreshToken) != "" {
			oauthCfg, err = u.refreshLocked(ctx, oauthCfg, dataClass, req.ConsentGiven)
		} else {
			err = ErrDriveTokenExpired
		}
	}
	u.mu.Unlock()
	if err != nil {
		return DriveUploadResult{}, err
	}

	knownSecrets := oauthCfg.secretValues()
	res, statusCode, err := u.uploadOnce(ctx, req, oauthCfg.AccessToken, knownSecrets)
	if err == nil {
		return res, nil
	}

	// On HTTP 401 Unauthorized, automatically refresh once when a refresh token is configured and retry.
	if statusCode == http.StatusUnauthorized && strings.TrimSpace(oauthCfg.RefreshToken) != "" {
		u.mu.Lock()
		refreshed, rErr := u.refreshLocked(ctx, oauthCfg, dataClass, req.ConsentGiven)
		u.mu.Unlock()
		if rErr != nil {
			return DriveUploadResult{}, rErr
		}
		allSecrets := append(knownSecrets, refreshed.secretValues()...)
		retryRes, _, retryErr := u.uploadOnce(ctx, req, refreshed.AccessToken, allSecrets)
		if retryErr != nil {
			return DriveUploadResult{}, retryErr
		}
		return retryRes, nil
	}

	return DriveUploadResult{}, err
}

func (u *HTTPDriveUploader) uploadOnce(ctx context.Context, req DriveUploadRequest, accessToken string, knownSecrets []secrets.Value) (DriveUploadResult, int, error) {
	info, err := os.Stat(req.ArchivePath)
	if err != nil {
		return DriveUploadResult{}, 0, fmt.Errorf("stat archive: %w", err)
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
		return DriveUploadResult{}, 0, fmt.Errorf("marshal Drive metadata: %w", err)
	}

	archiveFile, err := os.Open(req.ArchivePath)
	if err != nil {
		return DriveUploadResult{}, 0, fmt.Errorf("open archive for Drive upload: %w", err)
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
		return DriveUploadResult{}, 0, fmt.Errorf("create Drive HTTP request: %w", err)
	}
	httpReq.Header.Set("Authorization", "Bearer "+accessToken)
	httpReq.Header.Set("Content-Type", "multipart/related; boundary="+boundary)

	resp, err := u.client.Do(httpReq)
	if err != nil {
		_ = pr.Close()
		if errors.Is(err, ErrDriveRedirectRefused) {
			return DriveUploadResult{}, 0, ErrDriveRedirectRefused
		}
		return DriveUploadResult{}, 0, fmt.Errorf("google drive upload failed: %s", secrets.RedactText(err.Error(), knownSecrets))
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		safeBody := secrets.RedactText(string(bytes.TrimSpace(respBody)), knownSecrets)
		return DriveUploadResult{}, resp.StatusCode, fmt.Errorf("google drive upload returned HTTP %d: %s", resp.StatusCode, safeBody)
	}

	var parsed struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return DriveUploadResult{}, resp.StatusCode, fmt.Errorf("decode Drive response: %w", err)
	}
	if parsed.Name == "" {
		parsed.Name = fileName
	}

	return DriveUploadResult{
		FileID:           parsed.ID,
		Name:             parsed.Name,
		BytesTransferred: info.Size(),
	}, resp.StatusCode, nil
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
