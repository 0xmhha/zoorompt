// Package secrets manages zero-leak credential storage backed by the OS keychain (N-08, D-10b, Spike D).
// Secret values never appear in logs, SQLite/Postgres rows, JSON responses, or child CLI argv.
package secrets

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/0xmhha/zoorompt/internal/osx"
)

const DefaultService = "zoorompt"

// Key enumerates all supported secret slots managed in the non-synced local login keychain.
type Key string

const (
	AnthropicAPIKey       Key = "anthropic_api_key"
	OpenAIAPIKey          Key = "openai_api_key"
	HuggingFaceToken      Key = "huggingface_token"
	GitHubToken           Key = "github_token"
	CloudPostgresURL      Key = "cloud_postgres_url"
	CloudS3AccessKey      Key = "cloud_s3_access_key"
	CloudS3SecretKey      Key = "cloud_s3_secret_key"
	GoogleDriveToken      Key = "google_drive_token"
	BackupAgeIdentity     Key = "backup_age_identity"
	AttestationSigningKey Key = "attestation_signing_key"
)

// AllKeys lists every recognized secret slot in deterministic order.
var AllKeys = []Key{
	AnthropicAPIKey,
	OpenAIAPIKey,
	HuggingFaceToken,
	GitHubToken,
	CloudPostgresURL,
	CloudS3AccessKey,
	CloudS3SecretKey,
	GoogleDriveToken,
	BackupAgeIdentity,
	AttestationSigningKey,
}

// Valid reports whether k is an allow-listed secret slot.
func (k Key) Valid() bool {
	for _, allowed := range AllKeys {
		if k == allowed {
			return true
		}
	}
	return false
}

// Value wraps a raw secret so accidental fmt printing or JSON serialization can never leak it (N-08).
type Value struct {
	raw []byte
}

// NewValue constructs an opaque secret Value copying the input bytes.
func NewValue(raw []byte) Value {
	cp := make([]byte, len(raw))
	copy(cp, raw)
	return Value{raw: cp}
}

// Reveal returns a copy of the underlying secret bytes for explicit outbound header/key injection only.
func (v Value) Reveal() []byte {
	cp := make([]byte, len(v.raw))
	copy(cp, v.raw)
	return cp
}

// RevealString returns the secret string explicitly; callers must never log or persist it.
func (v Value) RevealString() string { return string(v.raw) }

// String always redacts the secret so %s/%v formatting cannot leak it.
func (v Value) String() string { return "[REDACTED]" }

// GoString always redacts the secret so %#v formatting cannot leak it.
func (v Value) GoString() string { return "[REDACTED]" }

// MarshalJSON always emits "[REDACTED]" so encoding/json cannot serialize raw secrets.
func (v Value) MarshalJSON() ([]byte, error) { return []byte(`"[REDACTED]"`), nil }

// Store wraps an osx.Keychain under a fixed service namespace.
type Store struct {
	kc      osx.Keychain
	service string
}

// NewStore creates a Store backed by kc. If service is empty, DefaultService ("zoorompt") is used.
func NewStore(kc osx.Keychain, service string) *Store {
	if service == "" {
		service = DefaultService
	}
	return &Store{kc: kc, service: service}
}

func (s *Store) Set(ctx context.Context, key Key, val Value) error {
	if !key.Valid() {
		return fmt.Errorf("unknown secret key: %q", key)
	}
	raw := val.Reveal()
	if len(raw) == 0 {
		return errors.New("secret value must not be empty")
	}
	return s.kc.Set(ctx, s.service, string(key), raw)
}

func (s *Store) Get(ctx context.Context, key Key) (Value, error) {
	if !key.Valid() {
		return Value{}, fmt.Errorf("unknown secret key: %q", key)
	}
	raw, err := s.kc.Get(ctx, s.service, string(key))
	if err != nil {
		return Value{}, err
	}
	return NewValue(raw), nil
}

func (s *Store) Delete(ctx context.Context, key Key) error {
	if !key.Valid() {
		return fmt.Errorf("unknown secret key: %q", key)
	}
	return s.kc.Delete(ctx, s.service, string(key))
}

// Status reports ONLY boolean presence for every known secret slot — never secret values (N-08, GET /api/secrets/status).
func (s *Store) Status(ctx context.Context) (map[Key]bool, error) {
	out := make(map[Key]bool, len(AllKeys))
	for _, k := range AllKeys {
		ok, err := s.kc.Exists(ctx, s.service, string(k))
		if err != nil {
			return nil, err
		}
		out[k] = ok
	}
	return out, nil
}

// RedactText replaces any occurrence of known secret values in text with [REDACTED] (N-08).
func RedactText(text string, known []Value) string {
	out := text
	for _, v := range known {
		raw := v.RevealString()
		if len(raw) >= 6 {
			out = strings.ReplaceAll(out, raw, "[REDACTED]")
		}
	}
	return out
}

// MemoryKeychain is an in-memory Keychain implementation for isolated unit & integration tests.
type MemoryKeychain struct {
	mu   sync.RWMutex
	data map[string][]byte
}

func NewMemoryKeychain() *MemoryKeychain {
	return &MemoryKeychain{data: make(map[string][]byte)}
}

func memKey(service, account string) string { return service + "\x00" + account }

func (m *MemoryKeychain) Set(_ context.Context, service, account string, secret []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := make([]byte, len(secret))
	copy(cp, secret)
	m.data[memKey(service, account)] = cp
	return nil
}

func (m *MemoryKeychain) Get(_ context.Context, service, account string) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	v, ok := m.data[memKey(service, account)]
	if !ok {
		return nil, osx.ErrSecretNotFound
	}
	cp := make([]byte, len(v))
	copy(cp, v)
	return cp, nil
}

func (m *MemoryKeychain) Delete(_ context.Context, service, account string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := memKey(service, account)
	if _, ok := m.data[k]; !ok {
		return osx.ErrSecretNotFound
	}
	delete(m.data, k)
	return nil
}

func (m *MemoryKeychain) Exists(_ context.Context, service, account string) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.data[memKey(service, account)]
	return ok, nil
}
