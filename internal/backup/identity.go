// Package backup implements consistent SQLite VACUUM INTO snapshots, incremental
// tar/zstd archiving, local filippo.io/age X25519 encryption (F-26, D-10b),
// remote/synced target & storage plugin consent gating via internal/egress,
// optional Google Drive API upload (drive.file scope), and Tar-Slip-safe
// restore verification (N-12, RT-11, M-06).
package backup

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"filippo.io/age"
	"github.com/0xmhha/zoorompt/internal/osx"
	"github.com/0xmhha/zoorompt/internal/secrets"
)

var (
	// ErrIdentityNotFound is returned by LoadIdentity when no backup age identity exists in the keychain.
	ErrIdentityNotFound = errors.New("backup age identity not found in keychain")
	// ErrInvalidRecoveryCode is returned when a recovery code cannot be parsed as a valid X25519 age identity.
	ErrInvalidRecoveryCode = errors.New("invalid backup recovery code")
)

// EnsureOrLoadIdentity loads secrets.BackupAgeIdentity from the non-synced local keychain (D-10b, N-08).
// If no identity exists yet, it generates a fresh X25519 identity, persists the private key strictly
// inside the keychain, and returns createdNew=true alongside the recovery code ONCE for the author to record.
// The private key / recovery code is NEVER stored in SQLite, Postgres, manifests, logs, or files.
func EnsureOrLoadIdentity(ctx context.Context, sec *secrets.Store) (identity *age.X25519Identity, createdNew bool, recoveryCode string, err error) {
	if sec == nil {
		return nil, false, "", errors.New("secrets store is required for backup age identity")
	}

	val, getErr := sec.Get(ctx, secrets.BackupAgeIdentity)
	if getErr == nil {
		id, parseErr := ParseRecoveryCode(val.RevealString())
		if parseErr != nil {
			// Never include raw key material in error messages (N-08).
			return nil, false, "", fmt.Errorf("stored keychain backup identity is malformed: %w", ErrInvalidRecoveryCode)
		}
		return id, false, "", nil
	}
	if !errors.Is(getErr, osx.ErrSecretNotFound) {
		return nil, false, "", fmt.Errorf("read backup identity from keychain: %w", getErr)
	}

	id, genErr := age.GenerateX25519Identity()
	if genErr != nil {
		return nil, false, "", fmt.Errorf("generate x25519 age identity: %w", genErr)
	}
	code := id.String()
	if setErr := sec.Set(ctx, secrets.BackupAgeIdentity, secrets.NewValue([]byte(code))); setErr != nil {
		return nil, false, "", fmt.Errorf("store backup identity in keychain: %w", setErr)
	}
	return id, true, code, nil
}

// EnsureIdentityWithStatus loads or generates the local X25519 backup identity, returning
// (identity, oneTimeRecoveryCode, createdNewKey, err). The recovery code is non-empty ONLY
// when createdNewKey is true so callers (HTTP API / CLI) know when to present it once to
// the author without ever persisting or logging it (D-10b, N-08).
func EnsureIdentityWithStatus(ctx context.Context, sec *secrets.Store) (*age.X25519Identity, string, bool, error) {
	id, createdNew, recoveryCode, err := EnsureOrLoadIdentity(ctx, sec)
	if err != nil {
		return nil, "", false, err
	}
	return id, recoveryCode, createdNew, nil
}

// LoadIdentity loads the existing X25519 backup identity from the keychain without creating a new one.
func LoadIdentity(ctx context.Context, sec *secrets.Store) (*age.X25519Identity, error) {
	if sec == nil {
		return nil, errors.New("secrets store is required for backup age identity")
	}
	val, err := sec.Get(ctx, secrets.BackupAgeIdentity)
	if err != nil {
		if errors.Is(err, osx.ErrSecretNotFound) {
			return nil, ErrIdentityNotFound
		}
		return nil, fmt.Errorf("read backup identity from keychain: %w", err)
	}
	id, parseErr := ParseRecoveryCode(val.RevealString())
	if parseErr != nil {
		return nil, fmt.Errorf("stored keychain backup identity is malformed: %w", ErrInvalidRecoveryCode)
	}
	return id, nil
}

// ParseRecoveryCode parses an author-provided X25519 age secret key string (AGE-SECRET-KEY-1...)
// without ever echoing the secret value in error messages (N-08).
func ParseRecoveryCode(code string) (*age.X25519Identity, error) {
	trimmed := strings.TrimSpace(code)
	if trimmed == "" {
		return nil, fmt.Errorf("%w: empty recovery code", ErrInvalidRecoveryCode)
	}
	id, err := age.ParseX25519Identity(trimmed)
	if err != nil {
		return nil, ErrInvalidRecoveryCode
	}
	return id, nil
}

// ImportRecoveryCode validates a recovery code and stores it in the non-synced local keychain
// (used when restoring backups onto a replacement machine per D-10b).
func ImportRecoveryCode(ctx context.Context, sec *secrets.Store, code string) (*age.X25519Identity, error) {
	if sec == nil {
		return nil, errors.New("secrets store is required for backup age identity")
	}
	id, err := ParseRecoveryCode(code)
	if err != nil {
		return nil, err
	}
	if err := sec.Set(ctx, secrets.BackupAgeIdentity, secrets.NewValue([]byte(id.String()))); err != nil {
		return nil, fmt.Errorf("store imported backup identity in keychain: %w", err)
	}
	return id, nil
}
