package backup

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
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
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/plugins"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	// DefaultDriveFilesEndpoint is the Google Drive v3 files metadata and media endpoint (drive.file scope).
	DefaultDriveFilesEndpoint = "https://www.googleapis.com/drive/v3/files"
)

var (
	// ErrInvalidDriveRemoteRef is returned when a remoteRef fails strict gdrive://<fileId> validation.
	ErrInvalidDriveRemoteRef = errors.New("invalid Google Drive remote reference")
	// ErrDriveBrokerOperation is returned when an unknown operation is requested on DriveBroker.
	ErrDriveBrokerOperation = errors.New("unsupported Google Drive broker operation")
	// ErrDriveArchiveSymlink is returned when an archive or destination path is a symlink or non-regular file.
	ErrDriveArchiveSymlink = errors.New("google drive broker requires regular non-symlink archive path")
)

var (
	driveFileIDRe      = regexp.MustCompile(`^[A-Za-z0-9_-]{4,128}$`)
	brokerBearerRe     = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/-]+=*`)
	brokerTokenFieldRe = regexp.MustCompile(`(?i)(access_token|refresh_token|client_secret)\s*[:=]\s*["']?[^\s"',}&]+["']?`)
)

// Compile-time assertion that DriveBroker satisfies plugins.StorageDriveBroker (F-52, D-23).
var _ plugins.StorageDriveBroker = (*DriveBroker)(nil)

// DriveBrokerConfig configures a host-brokered Google Drive storage broker (F-52, D-23, N-08, D-10b).
type DriveBrokerConfig struct {
	UploadEndpoint  string            // Defaults to DefaultDriveUploadEndpoint
	ListEndpoint    string            // Defaults to DefaultDriveFilesEndpoint
	DownloadBaseURL string            // Defaults to DefaultDriveFilesEndpoint
	TokenURL        string            // Defaults to DefaultDriveTokenURL
	OAuth           *DriveOAuthConfig // Optional OAuth config fallback if Keychain does not yet store one
	RefreshSkew     time.Duration     // Proactive refresh lead time before ExpiresAt (defaults to 60s)
	Clock           func() time.Time  // Optional deterministic clock (defaults to time.Now)
	Timeout         time.Duration     // Defaults to 5 minutes
	Transport       http.RoundTripper // Optional transport override (defaults to TLS>=1.2, Proxy: nil)
	HTTPClient      *http.Client      // Optional HTTP client (cloned with strict TLS>=1.2 + redirect refusal)
}

// DriveBroker implements plugins.StorageDriveBroker so storage plugins never see OAuth2 tokens or
// Keychain credentials (F-52, D-23, N-08). All outbound calls require HTTPS, TLS>=1.2, Proxy: nil,
// strict redirect refusal, age-ciphertext verification (D-10b), and egress.Gate enforcement (Row 16).
type DriveBroker struct {
	gate        *egress.Gate
	secrets     *secrets.Store
	refreshSkew time.Duration
	nowFn       func() time.Time
	timeout     time.Duration

	UploadEndpoint  string
	ListEndpoint    string
	DownloadBaseURL string
	TokenURL        string
	HTTPClient      *http.Client

	mu           sync.Mutex
	defaultOAuth *DriveOAuthConfig
}

// NewDriveBroker constructs a hardened host-side Google Drive broker.
func NewDriveBroker(gate *egress.Gate, sec *secrets.Store, cfg DriveBrokerConfig) (*DriveBroker, error) {
	if gate == nil {
		return nil, errors.New("egress gate is required for Google Drive broker (N-01)")
	}
	if sec == nil {
		return nil, errors.New("secrets store is required for Google Drive broker (N-08)")
	}

	uploadEndpoint := strings.TrimSpace(cfg.UploadEndpoint)
	if uploadEndpoint == "" {
		uploadEndpoint = DefaultDriveUploadEndpoint
	}
	if err := validateStrictHTTPSURL(uploadEndpoint); err != nil {
		return nil, err
	}

	listEndpoint := strings.TrimSpace(cfg.ListEndpoint)
	if listEndpoint == "" {
		listEndpoint = DefaultDriveFilesEndpoint
	}
	if err := validateStrictHTTPSURL(listEndpoint); err != nil {
		return nil, err
	}

	downloadBase := strings.TrimSpace(cfg.DownloadBaseURL)
	if downloadBase == "" {
		downloadBase = DefaultDriveFilesEndpoint
	}
	if err := validateStrictHTTPSURL(downloadBase); err != nil {
		return nil, err
	}

	tokenURL := strings.TrimSpace(cfg.TokenURL)
	if tokenURL == "" && cfg.OAuth != nil && strings.TrimSpace(cfg.OAuth.TokenURL) != "" {
		tokenURL = strings.TrimSpace(cfg.OAuth.TokenURL)
	}
	if tokenURL == "" {
		tokenURL = DefaultDriveTokenURL
	}
	if err := validateStrictHTTPSURL(tokenURL); err != nil {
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

	client := buildHardenedBrokerClient(cfg.HTTPClient, cfg.Transport, timeout)

	var defaultOAuth *DriveOAuthConfig
	if cfg.OAuth != nil {
		cp := *cfg.OAuth
		defaultOAuth = &cp
	}

	return &DriveBroker{
		gate:            gate,
		secrets:         sec,
		refreshSkew:     refreshSkew,
		nowFn:           nowFn,
		timeout:         timeout,
		UploadEndpoint:  uploadEndpoint,
		ListEndpoint:    listEndpoint,
		DownloadBaseURL: downloadBase,
		TokenURL:        tokenURL,
		HTTPClient:      client,
		defaultOAuth:    defaultOAuth,
	}, nil
}

func buildHardenedBrokerClient(base *http.Client, transport http.RoundTripper, timeout time.Duration) *http.Client {
	var client http.Client
	if base != nil {
		client = *base
	}
	if client.Timeout <= 0 {
		client.Timeout = timeout
	}
	if transport != nil {
		client.Transport = transport
	}
	if client.Transport == nil {
		client.Transport = &http.Transport{
			TLSClientConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
			},
			Proxy:               nil, // SEC-04: never obey ambient HTTP_PROXY for authenticated Drive requests
			DialContext:         (&net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
			TLSHandshakeTimeout: 10 * time.Second,
		}
	} else if ht, ok := client.Transport.(*http.Transport); ok && ht != nil {
		cloned := ht.Clone()
		cloned.Proxy = nil
		if cloned.TLSClientConfig == nil {
			cloned.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12}
		} else if cloned.TLSClientConfig.MinVersion < tls.VersionTLS12 {
			tlsCopy := cloned.TLSClientConfig.Clone()
			tlsCopy.MinVersion = tls.VersionTLS12
			cloned.TLSClientConfig = tlsCopy
		}
		client.Transport = cloned
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return ErrDriveRedirectRefused
	}
	return &client
}

func (b *DriveBroker) httpClient() *http.Client {
	return buildHardenedBrokerClient(b.HTTPClient, nil, b.timeout)
}

func validateStrictHTTPSURL(rawURL string) error {
	return validateDriveURL(rawURL, false)
}

// HandleDriveRequest dispatches a host-brokered Google Drive storage operation ("upload", "list", or "download").
func (b *DriveBroker) HandleDriveRequest(ctx context.Context, req plugins.StorageDriveBrokerRequest) (plugins.StorageDriveBrokerResponse, error) {
	switch strings.TrimSpace(req.Operation) {
	case "upload":
		return b.handleUpload(ctx, req)
	case "list":
		return b.handleList(ctx, req)
	case "download":
		return b.handleDownload(ctx, req)
	default:
		return plugins.StorageDriveBrokerResponse{}, fmt.Errorf("%w: %q", ErrDriveBrokerOperation, req.Operation)
	}
}

func (b *DriveBroker) actorFor(req plugins.StorageDriveBrokerRequest) string {
	if a := strings.TrimSpace(req.Actor); a != "" {
		return a
	}
	if p := strings.TrimSpace(req.PluginID); p != "" {
		return "plugin:" + p
	}
	return "author"
}

func (b *DriveBroker) handleUpload(ctx context.Context, req plugins.StorageDriveBrokerRequest) (plugins.StorageDriveBrokerResponse, error) {
	uploadEndpoint := strings.TrimSpace(b.UploadEndpoint)
	if uploadEndpoint == "" {
		uploadEndpoint = DefaultDriveUploadEndpoint
	}
	if err := validateStrictHTTPSURL(uploadEndpoint); err != nil {
		return plugins.StorageDriveBrokerResponse{}, err
	}
	if req.FolderID != "" && !driveFileIDRe.MatchString(req.FolderID) {
		return plugins.StorageDriveBrokerResponse{}, fmt.Errorf("%w: invalid folderId", ErrInvalidDriveRemoteRef)
	}

	// Defense-in-depth D-10b check: regular non-symlink file beginning with age-encryption.org/v1\n.
	info, err := verifyRegularAgeArchive(req.ArchivePath)
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, err
	}

	dataClass := req.DataClass
	if !dataClass.Valid() {
		dataClass = store.ClassLocalOnly // fail closed
	}
	actor := b.actorFor(req)
	target := strings.TrimSpace(req.ManifestHash)
	if target == "" {
		target = filepath.Base(req.ArchivePath)
	}

	// Mandatory egress gate check (Row 16: DestBackupStoragePlugin, PurposeBackup, D-10b consent + audit).
	if _, err := b.gate.Prepare(ctx, egress.Request{
		Actor:                  actor,
		Target:                 target,
		Destination:            "backup:google_drive_broker",
		DestKind:               egress.DestBackupStoragePlugin,
		Purpose:                egress.PurposeBackup,
		DataClass:              dataClass,
		IsEncryptedArchive:     true,
		AuthorConfirmedConsent: req.ConsentConfirmed,
		SkipSecretScan:         true, // Outbound payload is verified age ciphertext.
	}, nil); err != nil {
		return plugins.StorageDriveBrokerResponse{}, err
	}

	oauthCfg, err := b.resolveAccessToken(ctx, actor)
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, err
	}

	knownSecrets := oauthCfg.secretValues()
	res, statusCode, err := b.uploadOnce(ctx, uploadEndpoint, req, info, oauthCfg.AccessToken, knownSecrets)
	if err == nil {
		return res, nil
	}

	if statusCode == http.StatusUnauthorized && strings.TrimSpace(oauthCfg.RefreshToken) != "" {
		refreshed, rErr := b.refreshToken(ctx, oauthCfg, actor)
		if rErr != nil {
			return plugins.StorageDriveBrokerResponse{}, rErr
		}
		allSecrets := append(knownSecrets, refreshed.secretValues()...)
		retryRes, _, retryErr := b.uploadOnce(ctx, uploadEndpoint, req, info, refreshed.AccessToken, allSecrets)
		if retryErr != nil {
			return plugins.StorageDriveBrokerResponse{}, retryErr
		}
		return retryRes, nil
	}

	return plugins.StorageDriveBrokerResponse{}, err
}

func (b *DriveBroker) uploadOnce(
	ctx context.Context,
	uploadEndpoint string,
	req plugins.StorageDriveBrokerRequest,
	expectedInfo os.FileInfo,
	accessToken string,
	knownSecrets []secrets.Value,
) (plugins.StorageDriveBrokerResponse, int, error) {
	fileName := strings.TrimSpace(req.FileName)
	if fileName == "" {
		fileName = filepath.Base(req.ArchivePath)
	}

	meta := map[string]any{
		"name":     fileName,
		"mimeType": "application/octet-stream",
		"appProperties": map[string]string{
			"zoorompt_manifest_hash": req.ManifestHash,
			"zoorompt_scope":         DriveScopeFile,
		},
	}
	if req.FolderID != "" {
		meta["parents"] = []string{req.FolderID}
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, 0, fmt.Errorf("marshal Drive metadata: %w", err)
	}

	archiveFile, err := os.Open(req.ArchivePath)
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, 0, fmt.Errorf("open archive for Drive upload: %w", err)
	}
	defer archiveFile.Close()

	// Re-verify opened fd identity and age header against TOCTOU swap (D-10b).
	openInfo, err := archiveFile.Stat()
	if err != nil || !openInfo.Mode().IsRegular() || !os.SameFile(expectedInfo, openInfo) {
		return plugins.StorageDriveBrokerResponse{}, 0, ErrDriveArchiveSymlink
	}
	hdr := make([]byte, len(AgeHeaderPrefix))
	if n, rErr := io.ReadFull(archiveFile, hdr); rErr != nil || n < len(AgeHeaderPrefix) || string(hdr) != AgeHeaderPrefix {
		return plugins.StorageDriveBrokerResponse{}, 0, ErrNotEncryptedArchive
	}
	if _, err := archiveFile.Seek(0, io.SeekStart); err != nil {
		return plugins.StorageDriveBrokerResponse{}, 0, fmt.Errorf("rewind archive for Drive upload: %w", err)
	}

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

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, uploadEndpoint, pr)
	if err != nil {
		_ = pr.Close()
		return plugins.StorageDriveBrokerResponse{}, 0, fmt.Errorf("create Drive upload request: %s", redactBrokerText(err.Error(), knownSecrets))
	}
	httpReq.Header.Set("Authorization", "Bearer "+accessToken)
	httpReq.Header.Set("Content-Type", "multipart/related; boundary="+boundary)

	resp, err := b.httpClient().Do(httpReq)
	if err != nil {
		_ = pr.Close()
		if errors.Is(err, ErrDriveRedirectRefused) {
			return plugins.StorageDriveBrokerResponse{}, 0, ErrDriveRedirectRefused
		}
		return plugins.StorageDriveBrokerResponse{}, 0, fmt.Errorf("google drive upload failed: %s", redactBrokerText(err.Error(), knownSecrets))
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		safeBody := redactBrokerText(string(bytes.TrimSpace(respBody)), knownSecrets)
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("google drive upload returned HTTP %d: %s", resp.StatusCode, safeBody)
	}

	var parsed struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("decode Drive upload response: %s", redactBrokerText(err.Error(), knownSecrets))
	}
	if strings.TrimSpace(parsed.ID) == "" {
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, errors.New("google drive upload response missing file id")
	}

	return plugins.StorageDriveBrokerResponse{
		RemoteRef:        "gdrive://" + parsed.ID,
		FileID:           parsed.ID,
		BytesTransferred: openInfo.Size(),
		ManifestHash:     req.ManifestHash,
	}, resp.StatusCode, nil
}

func (b *DriveBroker) handleList(ctx context.Context, req plugins.StorageDriveBrokerRequest) (plugins.StorageDriveBrokerResponse, error) {
	listEndpoint := strings.TrimSpace(b.ListEndpoint)
	if listEndpoint == "" {
		listEndpoint = DefaultDriveFilesEndpoint
	}
	if err := validateStrictHTTPSURL(listEndpoint); err != nil {
		return plugins.StorageDriveBrokerResponse{}, err
	}
	if req.FolderID != "" && !driveFileIDRe.MatchString(req.FolderID) {
		return plugins.StorageDriveBrokerResponse{}, fmt.Errorf("%w: invalid folderId", ErrInvalidDriveRemoteRef)
	}

	actor := b.actorFor(req)
	// Audit & gate outbound read-only list call (N-01; no local-only/redacted user data leaves device).
	if _, err := b.gate.Prepare(ctx, egress.Request{
		Actor:              actor,
		Target:             "drive:list",
		Destination:        "backup:google_drive_broker",
		DestKind:           egress.DestBackupStoragePlugin,
		Purpose:            egress.PurposeBackup,
		DataClass:          store.ClassShareable,
		IsEncryptedArchive: true,
		SkipSecretScan:     true,
	}, nil); err != nil {
		return plugins.StorageDriveBrokerResponse{}, err
	}

	oauthCfg, err := b.resolveAccessToken(ctx, actor)
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, err
	}

	knownSecrets := oauthCfg.secretValues()
	res, statusCode, err := b.listOnce(ctx, listEndpoint, req.FolderID, oauthCfg.AccessToken, knownSecrets)
	if err == nil {
		return res, nil
	}

	if statusCode == http.StatusUnauthorized && strings.TrimSpace(oauthCfg.RefreshToken) != "" {
		refreshed, rErr := b.refreshToken(ctx, oauthCfg, actor)
		if rErr != nil {
			return plugins.StorageDriveBrokerResponse{}, rErr
		}
		allSecrets := append(knownSecrets, refreshed.secretValues()...)
		retryRes, _, retryErr := b.listOnce(ctx, listEndpoint, req.FolderID, refreshed.AccessToken, allSecrets)
		if retryErr != nil {
			return plugins.StorageDriveBrokerResponse{}, retryErr
		}
		return retryRes, nil
	}

	return plugins.StorageDriveBrokerResponse{}, err
}

func (b *DriveBroker) listOnce(
	ctx context.Context,
	listEndpoint string,
	folderID string,
	accessToken string,
	knownSecrets []secrets.Value,
) (plugins.StorageDriveBrokerResponse, int, error) {
	u, err := url.Parse(listEndpoint)
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, 0, ErrDriveInsecureEndpoint
	}
	q := u.Query()
	queryExpr := "trashed = false"
	if folderID != "" {
		queryExpr = fmt.Sprintf("'%s' in parents and trashed = false", folderID)
	}
	q.Set("q", queryExpr)
	q.Set("fields", "files(id,name,size,createdTime,appProperties)")
	q.Set("orderBy", "createdTime desc")
	q.Set("pageSize", "100")
	u.RawQuery = q.Encode()

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, 0, fmt.Errorf("create Drive list request: %s", redactBrokerText(err.Error(), knownSecrets))
	}
	httpReq.Header.Set("Authorization", "Bearer "+accessToken)
	httpReq.Header.Set("Accept", "application/json")

	resp, err := b.httpClient().Do(httpReq)
	if err != nil {
		if errors.Is(err, ErrDriveRedirectRefused) {
			return plugins.StorageDriveBrokerResponse{}, 0, ErrDriveRedirectRefused
		}
		return plugins.StorageDriveBrokerResponse{}, 0, fmt.Errorf("google drive list failed: %s", redactBrokerText(err.Error(), knownSecrets))
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		safeBody := redactBrokerText(string(bytes.TrimSpace(respBody)), knownSecrets)
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("google drive list returned HTTP %d: %s", resp.StatusCode, safeBody)
	}

	var parsed struct {
		Files []struct {
			ID            string            `json:"id"`
			Name          string            `json:"name"`
			Size          json.RawMessage   `json:"size"`
			CreatedTime   string            `json:"createdTime"`
			AppProperties map[string]string `json:"appProperties"`
		} `json:"files"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("decode Drive list response: %s", redactBrokerText(err.Error(), knownSecrets))
	}

	snapshots := make([]plugins.StorageSnapshot, 0, len(parsed.Files))
	for _, f := range parsed.Files {
		if !driveFileIDRe.MatchString(f.ID) {
			continue
		}
		snapshots = append(snapshots, plugins.StorageSnapshot{
			RemoteRef:    "gdrive://" + f.ID,
			CreatedAt:    f.CreatedTime,
			ManifestHash: f.AppProperties["zoorompt_manifest_hash"],
			SizeBytes:    parseDriveSize(f.Size),
		})
	}

	return plugins.StorageDriveBrokerResponse{
		Snapshots: snapshots,
	}, resp.StatusCode, nil
}

func (b *DriveBroker) handleDownload(ctx context.Context, req plugins.StorageDriveBrokerRequest) (plugins.StorageDriveBrokerResponse, error) {
	fileID, err := extractDriveFileID(req.RemoteRef)
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, err
	}
	destPath := strings.TrimSpace(req.DestPath)
	if destPath == "" {
		return plugins.StorageDriveBrokerResponse{}, errors.New("destPath is required for Drive download")
	}
	if linfo, statErr := os.Lstat(destPath); statErr == nil {
		if linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
			return plugins.StorageDriveBrokerResponse{}, ErrDriveArchiveSymlink
		}
	}

	downloadBase := strings.TrimSpace(b.DownloadBaseURL)
	if downloadBase == "" {
		downloadBase = DefaultDriveFilesEndpoint
	}
	if err := validateStrictHTTPSURL(downloadBase); err != nil {
		return plugins.StorageDriveBrokerResponse{}, err
	}

	actor := b.actorFor(req)
	// Audit & gate outbound read-only download call (N-01).
	if _, err := b.gate.Prepare(ctx, egress.Request{
		Actor:              actor,
		Target:             "gdrive://" + fileID,
		Destination:        "backup:google_drive_broker",
		DestKind:           egress.DestBackupStoragePlugin,
		Purpose:            egress.PurposeBackup,
		DataClass:          store.ClassShareable,
		IsEncryptedArchive: true,
		SkipSecretScan:     true,
	}, nil); err != nil {
		return plugins.StorageDriveBrokerResponse{}, err
	}

	oauthCfg, err := b.resolveAccessToken(ctx, actor)
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, err
	}

	knownSecrets := oauthCfg.secretValues()
	res, statusCode, err := b.downloadOnce(ctx, downloadBase, fileID, destPath, oauthCfg.AccessToken, knownSecrets)
	if err == nil {
		return res, nil
	}

	if statusCode == http.StatusUnauthorized && strings.TrimSpace(oauthCfg.RefreshToken) != "" {
		refreshed, rErr := b.refreshToken(ctx, oauthCfg, actor)
		if rErr != nil {
			return plugins.StorageDriveBrokerResponse{}, rErr
		}
		allSecrets := append(knownSecrets, refreshed.secretValues()...)
		retryRes, _, retryErr := b.downloadOnce(ctx, downloadBase, fileID, destPath, refreshed.AccessToken, allSecrets)
		if retryErr != nil {
			return plugins.StorageDriveBrokerResponse{}, retryErr
		}
		return retryRes, nil
	}

	return plugins.StorageDriveBrokerResponse{}, err
}

func (b *DriveBroker) downloadOnce(
	ctx context.Context,
	downloadBase string,
	fileID string,
	destPath string,
	accessToken string,
	knownSecrets []secrets.Value,
) (plugins.StorageDriveBrokerResponse, int, error) {
	dlURL := strings.TrimRight(downloadBase, "/") + "/" + fileID + "?alt=media"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, 0, fmt.Errorf("create Drive download request: %s", redactBrokerText(err.Error(), knownSecrets))
	}
	httpReq.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := b.httpClient().Do(httpReq)
	if err != nil {
		if errors.Is(err, ErrDriveRedirectRefused) {
			return plugins.StorageDriveBrokerResponse{}, 0, ErrDriveRedirectRefused
		}
		return plugins.StorageDriveBrokerResponse{}, 0, fmt.Errorf("google drive download failed: %s", redactBrokerText(err.Error(), knownSecrets))
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		safeBody := redactBrokerText(string(bytes.TrimSpace(respBody)), knownSecrets)
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("google drive download returned HTTP %d: %s", resp.StatusCode, safeBody)
	}

	// Verify downloaded stream starts with AgeHeaderPrefix before touching destPath (D-10b).
	hdr := make([]byte, len(AgeHeaderPrefix))
	if n, rErr := io.ReadFull(resp.Body, hdr); rErr != nil || n < len(AgeHeaderPrefix) || string(hdr) != AgeHeaderPrefix {
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, ErrNotEncryptedArchive
	}

	destDir := filepath.Dir(destPath)
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("create download destination dir: %w", err)
	}
	tmpFile, err := os.CreateTemp(destDir, ".zoorompt-drive-dl-*")
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("create download temp file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = tmpFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0o600); err != nil {
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("chmod download temp file: %w", err)
	}

	hasher := sha256.New()
	mw := io.MultiWriter(tmpFile, hasher)

	nHdr, err := mw.Write(hdr)
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("write archive header: %w", err)
	}
	nRest, err := io.Copy(mw, resp.Body)
	if err != nil {
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("stream downloaded archive: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("sync downloaded archive: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("close downloaded archive: %w", err)
	}
	if err := os.Rename(tmpPath, destPath); err != nil {
		return plugins.StorageDriveBrokerResponse{}, resp.StatusCode, fmt.Errorf("commit downloaded archive: %w", err)
	}
	cleanupTmp = false
	_ = os.Chmod(destPath, 0o600)

	return plugins.StorageDriveBrokerResponse{
		RemoteRef:        "gdrive://" + fileID,
		FileID:           fileID,
		BytesTransferred: int64(nHdr) + nRest,
		ManifestHash:     hex.EncodeToString(hasher.Sum(nil)),
		BytesVerified:    true,
	}, resp.StatusCode, nil
}

func (b *DriveBroker) resolveAccessToken(ctx context.Context, actor string) (DriveOAuthConfig, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	cfg, err := b.loadOAuthLocked(ctx)
	if err != nil {
		return DriveOAuthConfig{}, err
	}
	if cfg.IsExpired(b.nowFn(), b.refreshSkew) {
		if strings.TrimSpace(cfg.RefreshToken) != "" {
			return b.refreshLocked(ctx, cfg, actor)
		}
		return DriveOAuthConfig{}, ErrDriveTokenExpired
	}
	return cfg, nil
}

func (b *DriveBroker) refreshToken(ctx context.Context, cfg DriveOAuthConfig, actor string) (DriveOAuthConfig, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.refreshLocked(ctx, cfg, actor)
}

func (b *DriveBroker) loadOAuthLocked(ctx context.Context) (DriveOAuthConfig, error) {
	cfg, _, err := LoadDriveOAuthConfig(ctx, b.secrets)
	if err == nil {
		return cfg, nil
	}
	if errors.Is(err, osx.ErrSecretNotFound) && b.defaultOAuth != nil {
		return *b.defaultOAuth, nil
	}
	return DriveOAuthConfig{}, fmt.Errorf("load Google Drive token from keychain: %w", err)
}

func (b *DriveBroker) refreshLocked(ctx context.Context, cfg DriveOAuthConfig, actor string) (DriveOAuthConfig, error) {
	if strings.TrimSpace(cfg.RefreshToken) == "" {
		return DriveOAuthConfig{}, fmt.Errorf("%w: refreshToken is empty", ErrDriveOAuthRefreshFailed)
	}
	if strings.TrimSpace(cfg.ClientID) == "" {
		return DriveOAuthConfig{}, fmt.Errorf("%w: clientId is empty", ErrDriveOAuthRefreshFailed)
	}

	tokenURL := strings.TrimSpace(cfg.TokenURL)
	if tokenURL == "" {
		tokenURL = strings.TrimSpace(b.TokenURL)
	}
	if tokenURL == "" {
		tokenURL = DefaultDriveTokenURL
	}
	if err := validateStrictHTTPSURL(tokenURL); err != nil {
		return DriveOAuthConfig{}, err
	}

	// Gate and audit outbound OAuth2 token refresh (N-01; contains no user data, only OAuth grant).
	if _, err := b.gate.Prepare(ctx, egress.Request{
		Actor:              actor,
		Target:             "oauth2:refresh_token",
		Destination:        "backup:google_drive_oauth",
		DestKind:           egress.DestBackupStoragePlugin,
		Purpose:            egress.PurposeBackup,
		DataClass:          store.ClassShareable,
		IsEncryptedArchive: true,
		SkipSecretScan:     true,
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
		return DriveOAuthConfig{}, fmt.Errorf("%w: create token refresh request: %s", ErrDriveOAuthRefreshFailed, redactBrokerText(err.Error(), knownSecrets))
	}
	httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	httpReq.Header.Set("Accept", "application/json")

	resp, err := b.httpClient().Do(httpReq)
	if err != nil {
		if errors.Is(err, ErrDriveRedirectRefused) {
			return DriveOAuthConfig{}, ErrDriveRedirectRefused
		}
		return DriveOAuthConfig{}, fmt.Errorf("%w: %s", ErrDriveOAuthRefreshFailed, redactBrokerText(err.Error(), knownSecrets))
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		safeBody := redactBrokerText(string(bytes.TrimSpace(respBody)), knownSecrets)
		return DriveOAuthConfig{}, fmt.Errorf("%w: HTTP %d: %s", ErrDriveOAuthRefreshFailed, resp.StatusCode, safeBody)
	}

	var parsed struct {
		AccessToken  string `json:"access_token"`
		ExpiresIn    int64  `json:"expires_in"`
		RefreshToken string `json:"refresh_token"`
		TokenType    string `json:"token_type"`
	}
	if err := json.Unmarshal(respBody, &parsed); err != nil {
		return DriveOAuthConfig{}, fmt.Errorf("%w: decode token response: %s", ErrDriveOAuthRefreshFailed, redactBrokerText(err.Error(), knownSecrets))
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
		updated.ExpiresAt = b.nowFn().UTC().Add(time.Duration(parsed.ExpiresIn) * time.Second)
	}

	if err := SaveDriveOAuthConfig(ctx, b.secrets, updated); err != nil {
		return DriveOAuthConfig{}, fmt.Errorf("persist refreshed Google Drive OAuth config in keychain: %w", err)
	}
	if b.defaultOAuth != nil {
		cp := updated
		b.defaultOAuth = &cp
	}
	return updated, nil
}

func verifyRegularAgeArchive(path string) (os.FileInfo, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return nil, errors.New("archivePath is required")
	}
	linfo, err := os.Lstat(trimmed)
	if err != nil {
		return nil, fmt.Errorf("stat archive: %w", err)
	}
	if linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
		return nil, ErrDriveArchiveSymlink
	}
	if err := verifyAgeHeader(trimmed); err != nil {
		return nil, err
	}
	return linfo, nil
}

func extractDriveFileID(remoteRef string) (string, error) {
	trimmed := strings.TrimSpace(remoteRef)
	if !strings.HasPrefix(trimmed, "gdrive://") {
		return "", fmt.Errorf("%w: must start with gdrive://", ErrInvalidDriveRemoteRef)
	}
	fileID := strings.TrimPrefix(trimmed, "gdrive://")
	if !driveFileIDRe.MatchString(fileID) {
		return "", fmt.Errorf("%w: file ID failed strict format check", ErrInvalidDriveRemoteRef)
	}
	return fileID, nil
}

func parseDriveSize(raw json.RawMessage) int64 {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0
	}
	var asInt int64
	if err := json.Unmarshal(raw, &asInt); err == nil {
		return asInt
	}
	var asStr string
	if err := json.Unmarshal(raw, &asStr); err == nil {
		if n, err := strconv.ParseInt(strings.TrimSpace(asStr), 10, 64); err == nil {
			return n
		}
	}
	return 0
}

func redactBrokerText(msg string, known []secrets.Value) string {
	out := secrets.RedactText(msg, known)
	out = brokerBearerRe.ReplaceAllString(out, "Bearer [REDACTED]")
	out = brokerTokenFieldRe.ReplaceAllString(out, "$1=[REDACTED]")
	return out
}
