package sync

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	gosync "sync"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/secrets"
	"github.com/0xmhha/zoorompt/internal/store"
)

const (
	shareableBlobPrefix = "blobs/"
	redactedBlobPrefix  = "redacted/"
	maxObjectBlobBytes  = 128 << 20 // 128 MiB safety cap on pulled blobs
)

// ObjectStore abstracts S3-compatible content-addressed object storage for cloud blob sync (F-27, ADR-003).
type ObjectStore interface {
	HasBlob(ctx context.Context, key string) (bool, error)
	PutBlob(ctx context.Context, key string, data []byte) error
	GetBlob(ctx context.Context, key string) ([]byte, error)
}

// ShareableBlobKey returns the canonical S3 key "blobs/<64-hex-sha256>" after strict hash validation.
func ShareableBlobKey(hash string) (string, error) {
	norm, err := store.NormalizeBlobHash(hash)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidBlobKey, err)
	}
	return shareableBlobPrefix + norm, nil
}

// RedactedBlobKey returns the publish-only redacted S3 key "redacted/<64-hex-sha256>" (D-12, ADR-003).
func RedactedBlobKey(hash string) (string, error) {
	norm, err := store.NormalizeBlobHash(hash)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidBlobKey, err)
	}
	return redactedBlobPrefix + norm, nil
}

// ValidateBlobKey enforces that key is strictly "blobs/<64-hex>" or "redacted/<64-hex>" (blocks path traversal, N-12).
func ValidateBlobKey(key string) error {
	var hashPart string
	switch {
	case strings.HasPrefix(key, shareableBlobPrefix):
		hashPart = strings.TrimPrefix(key, shareableBlobPrefix)
	case strings.HasPrefix(key, redactedBlobPrefix):
		hashPart = strings.TrimPrefix(key, redactedBlobPrefix)
	default:
		return fmt.Errorf("%w: key %q must start with %q or %q", ErrInvalidBlobKey, key, shareableBlobPrefix, redactedBlobPrefix)
	}
	if err := store.ValidateHash(hashPart); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidBlobKey, err)
	}
	return nil
}

// MemoryObjectStore is a thread-safe in-memory ObjectStore for deterministic unit & convergence tests.
type MemoryObjectStore struct {
	mu       gosync.RWMutex
	blobs    map[string][]byte
	putCalls int
}

// NewMemoryObjectStore creates an empty MemoryObjectStore.
func NewMemoryObjectStore() *MemoryObjectStore {
	return &MemoryObjectStore{
		blobs: make(map[string][]byte),
	}
}

func (m *MemoryObjectStore) HasBlob(_ context.Context, key string) (bool, error) {
	if err := ValidateBlobKey(key); err != nil {
		return false, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.blobs[key]
	return ok, nil
}

func (m *MemoryObjectStore) PutBlob(_ context.Context, key string, data []byte) error {
	if err := ValidateBlobKey(key); err != nil {
		return err
	}
	cp := make([]byte, len(data))
	copy(cp, data)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.putCalls++
	if _, exists := m.blobs[key]; exists {
		return nil // immutable content-addressed object
	}
	m.blobs[key] = cp
	return nil
}

func (m *MemoryObjectStore) GetBlob(_ context.Context, key string) ([]byte, error) {
	if err := ValidateBlobKey(key); err != nil {
		return nil, err
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	v, ok := m.blobs[key]
	if !ok {
		return nil, fmt.Errorf("%w: %s", store.ErrBlobNotFound, key)
	}
	cp := make([]byte, len(v))
	copy(cp, v)
	return cp, nil
}

// Keys returns all stored object keys in sorted order.
func (m *MemoryObjectStore) Keys() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	keys := make([]string, 0, len(m.blobs))
	for k := range m.blobs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Count returns the number of blobs stored.
func (m *MemoryObjectStore) Count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.blobs)
}

// PutCalls returns how many times PutBlob was called.
func (m *MemoryObjectStore) PutCalls() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.putCalls
}

// SetRawForTest directly sets raw bytes for key (overwriting if present) to test pull integrity verification.
func (m *MemoryObjectStore) SetRawForTest(key string, data []byte) {
	cp := make([]byte, len(data))
	copy(cp, data)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.blobs[key] = cp
}

// HTTPObjectStoreConfig configures the pure-Go S3-compatible HTTPObjectStore.
type HTTPObjectStoreConfig struct {
	Endpoint              string // e.g. "https://<project>.supabase.co/storage/v1/s3"
	Bucket                string
	Region                string // defaults to "us-east-1"
	AccessKey             secrets.Value
	SecretKey             secrets.Value
	Gate                  *egress.Gate
	HTTPClient            *http.Client
	AllowInsecureLoopback bool // permits http://127.0.0.1 / http://[::1] for unit tests only
}

// HTTPObjectStore is a pure-Go S3-compatible ObjectStore client using AWS Signature Version 4.
// All outbound network calls route through internal/egress (N-01), require verified RLS preflight,
// enforce TLS 1.2+ on non-loopback endpoints, and refuse HTTP 3xx redirects.
type HTTPObjectStore struct {
	endpoint   *url.URL
	bucket     string
	region     string
	accessKey  secrets.Value
	secretKey  secrets.Value
	gate       *egress.Gate
	httpClient *http.Client
	nowFunc    func() time.Time
}

// NewHTTPObjectStore constructs a validated S3-compatible HTTPObjectStore.
func NewHTTPObjectStore(cfg HTTPObjectStoreConfig) (*HTTPObjectStore, error) {
	if cfg.Gate == nil {
		return nil, errors.New("egress gate is required for HTTPObjectStore (N-01)")
	}
	if strings.TrimSpace(cfg.Endpoint) == "" {
		return nil, errors.New("object store endpoint is required")
	}
	if strings.TrimSpace(cfg.Bucket) == "" || strings.ContainsAny(cfg.Bucket, "/\\?#@") {
		return nil, fmt.Errorf("invalid object store bucket %q", cfg.Bucket)
	}
	parsed, err := url.Parse(strings.TrimRight(cfg.Endpoint, "/"))
	if err != nil || parsed.Host == "" {
		return nil, fmt.Errorf("invalid object store endpoint URL")
	}
	if parsed.User != nil {
		return nil, errors.New("object store endpoint URL must not embed credentials (N-08)")
	}
	if parsed.Scheme != "https" {
		if !(cfg.AllowInsecureLoopback && parsed.Scheme == "http" && isLoopbackHost(parsed.Hostname())) {
			return nil, fmt.Errorf("object store endpoint must use https (got %q)", parsed.Scheme)
		}
	}
	region := strings.TrimSpace(cfg.Region)
	if region == "" {
		region = "us-east-1"
	}

	client := cfg.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: 60 * time.Second,
			Transport: &http.Transport{
				Proxy: nil, // SEC-04: never obey ambient HTTP_PROXY for authenticated S3 calls
				TLSClientConfig: &tls.Config{
					MinVersion: tls.VersionTLS12,
				},
			},
			CheckRedirect: refuseS3Redirect,
		}
	} else {
		// Clone client wrapper to guarantee redirect refusal even with caller-provided transport.
		cp := *client
		cp.CheckRedirect = refuseS3Redirect
		client = &cp
	}

	return &HTTPObjectStore{
		endpoint:   parsed,
		bucket:     cfg.Bucket,
		region:     region,
		accessKey:  cfg.AccessKey,
		secretKey:  cfg.SecretKey,
		gate:       cfg.Gate,
		httpClient: client,
		nowFunc:    func() time.Time { return time.Now().UTC() },
	}, nil
}

// NewHTTPObjectStoreFromSecrets loads S3 credentials from the OS keychain (secrets.CloudS3AccessKey &
// secrets.CloudS3SecretKey, N-08) and returns a configured HTTPObjectStore.
func NewHTTPObjectStoreFromSecrets(ctx context.Context, cfg HTTPObjectStoreConfig, sec *secrets.Store) (*HTTPObjectStore, error) {
	if sec == nil {
		return nil, errors.New("secrets store is required")
	}
	accessKey, err := sec.Get(ctx, secrets.CloudS3AccessKey)
	if err != nil {
		return nil, fmt.Errorf("load %s from keychain: %w", secrets.CloudS3AccessKey, err)
	}
	secretKey, err := sec.Get(ctx, secrets.CloudS3SecretKey)
	if err != nil {
		return nil, fmt.Errorf("load %s from keychain: %w", secrets.CloudS3SecretKey, err)
	}
	cfg.AccessKey = accessKey
	cfg.SecretKey = secretKey
	return NewHTTPObjectStore(cfg)
}

func refuseS3Redirect(_ *http.Request, _ []*http.Request) error {
	return errors.New("object store HTTP redirect refused")
}

func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *HTTPObjectStore) objectURL(key string) (*url.URL, error) {
	if err := ValidateBlobKey(key); err != nil {
		return nil, err
	}
	u := *s.endpoint
	basePath := strings.TrimRight(u.Path, "/")
	u.Path = basePath + "/" + s.bucket + "/" + key
	u.RawQuery = ""
	return &u, nil
}

// authorizeS3 routes every HTTPObjectStore network operation through internal/egress (N-01)
// and enforces that PreflightCheckRLS succeeded in ctx (RT-12).
func (s *HTTPObjectStore) authorizeS3(ctx context.Context, op, key string, payload []byte) error {
	rlsOK := isRLSVerified(ctx)
	_, err := s.gate.Prepare(ctx, egress.Request{
		Actor:              "sync",
		Target:             fmt.Sprintf("s3:%s:%s", op, key),
		Destination:        "cloud",
		DestKind:           egress.DestCloud,
		Purpose:            egress.PurposeSync,
		DataClass:          store.ClassShareable,
		CloudRLSAllEnabled: rlsOK,
	}, payload)
	if err != nil {
		if !rlsOK {
			return fmt.Errorf("%w: object store %s blocked without verified RLS preflight", ErrRLSDisabled, op)
		}
		return err
	}
	return nil
}

// HasBlob issues an S3 HEAD request routed through internal/egress.
func (s *HTTPObjectStore) HasBlob(ctx context.Context, key string) (bool, error) {
	u, err := s.objectURL(key)
	if err != nil {
		return false, err
	}
	if err := s.authorizeS3(ctx, "head", key, nil); err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, u.String(), nil)
	if err != nil {
		return false, err
	}
	s.signSigV4(req, nil)
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return false, errors.New(redactSyncText(err.Error(), s.accessKey, s.secretKey))
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	switch resp.StatusCode {
	case http.StatusOK:
		return true, nil
	case http.StatusNotFound:
		return false, nil
	default:
		return false, fmt.Errorf("s3 HEAD %s returned HTTP %d", key, resp.StatusCode)
	}
}

// PutBlob issues an S3 PUT request routed through internal/egress with AWS SigV4 signing.
func (s *HTTPObjectStore) PutBlob(ctx context.Context, key string, data []byte) error {
	u, err := s.objectURL(key)
	if err != nil {
		return err
	}
	if err := s.authorizeS3(ctx, "put", key, data); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, u.String(), bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.ContentLength = int64(len(data))
	req.Header.Set("Content-Type", "application/octet-stream")
	s.signSigV4(req, data)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return errors.New(redactSyncText(err.Error(), s.accessKey, s.secretKey))
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("s3 PUT %s returned HTTP %d", key, resp.StatusCode)
	}
	return nil
}

// GetBlob issues an S3 GET request routed through internal/egress with AWS SigV4 signing.
func (s *HTTPObjectStore) GetBlob(ctx context.Context, key string) ([]byte, error) {
	u, err := s.objectURL(key)
	if err != nil {
		return nil, err
	}
	if err := s.authorizeS3(ctx, "get", key, nil); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	s.signSigV4(req, nil)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, errors.New(redactSyncText(err.Error(), s.accessKey, s.secretKey))
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: %s", store.ErrBlobNotFound, key)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("s3 GET %s returned HTTP %d", key, resp.StatusCode)
	}
	limited := io.LimitReader(resp.Body, maxObjectBlobBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, errors.New(redactSyncText(err.Error(), s.accessKey, s.secretKey))
	}
	if int64(len(data)) > maxObjectBlobBytes {
		return nil, fmt.Errorf("s3 GET %s exceeded maximum blob size (%d bytes)", key, maxObjectBlobBytes)
	}
	return data, nil
}

// signSigV4 signs req using pure-Go AWS Signature Version 4 (HMAC-SHA256) without leaking secrets (N-08).
func (s *HTTPObjectStore) signSigV4(req *http.Request, payload []byte) {
	now := s.nowFunc().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	payloadHash := sha256Hex(payload)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	req.Header.Set("x-amz-date", amzDate)

	accessKey := s.accessKey.RevealString()
	secretKey := s.secretKey.RevealString()
	if accessKey == "" || secretKey == "" {
		return
	}

	host := req.URL.Host
	canonicalURI := req.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}
	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", host, payloadHash, amzDate)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		req.URL.RawQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, s.region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, s.region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey, credentialScope, signedHeaders, signature,
	)
	req.Header.Set("Authorization", authHeader)
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(data))
	return mac.Sum(nil)
}
