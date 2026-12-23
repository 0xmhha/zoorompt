//go:build darwin

package osx

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// DarwinKeychain stores secrets in the non-synced macOS login.keychain-db via
// `/usr/bin/security -i` over stdin (`-X <hex>`), guaranteeing secrets never appear
// in `ps` / process argv and never sync to iCloud Keychain (Spike D, N-08, D-10b).
type DarwinKeychain struct {
	KeychainPath string
	SecurityBin  string
}

// NewDefaultKeychain constructs a DarwinKeychain targeting ~/Library/Keychains/login.keychain-db.
func NewDefaultKeychain() (*DarwinKeychain, error) {
	p, err := LoginKeychainPath()
	if err != nil {
		return nil, err
	}
	return &DarwinKeychain{
		KeychainPath: p,
		SecurityBin:  "/usr/bin/security",
	}, nil
}

func (k *DarwinKeychain) bin() string {
	if k.SecurityBin != "" {
		return k.SecurityBin
	}
	return "/usr/bin/security"
}

func (k *DarwinKeychain) Set(ctx context.Context, service, account string, secret []byte) error {
	if err := validateKeychainIdent(service); err != nil {
		return err
	}
	if err := validateKeychainIdent(account); err != nil {
		return err
	}
	if len(secret) == 0 {
		return errors.New("secret value must not be empty")
	}

	hexSecret := hex.EncodeToString(secret)
	// Pass secret strictly through stdin (-i) using -X <hex> so argv never contains the secret.
	script := fmt.Sprintf("add-generic-password -a %s -s %s -U -X %s %q\n",
		account, service, hexSecret, k.KeychainPath)

	cmd := exec.CommandContext(ctx, k.bin(), "-i")
	cmd.Stdin = strings.NewReader(script)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("keychain set failed (stderr redacted): %w", err)
	}
	return nil
}

func (k *DarwinKeychain) Get(ctx context.Context, service, account string) ([]byte, error) {
	if err := validateKeychainIdent(service); err != nil {
		return nil, err
	}
	if err := validateKeychainIdent(account); err != nil {
		return nil, err
	}

	cmd := exec.CommandContext(ctx, k.bin(), "find-generic-password", "-a", account, "-s", service, "-w", k.KeychainPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "could not be found") {
			return nil, ErrSecretNotFound
		}
		return nil, fmt.Errorf("keychain get failed: %w", err)
	}

	raw := strings.TrimRight(stdout.String(), "\r\n")
	// `/usr/bin/security find-generic-password -w` prints raw ASCII when printable,
	// or a hex-encoded byte string (even length, all hex chars) for binary/non-ASCII values
	// written via `-X <hex>`. If it was hex-encoded non-ASCII/multiline, decode cleanly.
	if decoded, ok := maybeDecodeSecurityHex(raw); ok {
		return decoded, nil
	}
	return []byte(raw), nil
}

// maybeDecodeSecurityHex detects macOS `security -w` hex output (used for secrets containing
// newlines or non-ASCII bytes stored with `-X`) while leaving normal ASCII tokens untouched.
func maybeDecodeSecurityHex(s string) ([]byte, bool) {
	if len(s) == 0 || len(s)%2 != 0 {
		return nil, false
	}
	decoded, err := hex.DecodeString(s)
	if err != nil {
		return nil, false
	}
	// Only treat as hex-encoded when decoded bytes contain a byte that macOS `security -w`
	// refuses to emit verbatim (control chars like \n/\r/\t or non-ASCII >= 0x80).
	for _, b := range decoded {
		if b < 0x20 || b >= 0x7f {
			return decoded, true
		}
	}
	return nil, false
}

func (k *DarwinKeychain) Delete(ctx context.Context, service, account string) error {
	if err := validateKeychainIdent(service); err != nil {
		return err
	}
	if err := validateKeychainIdent(account); err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, k.bin(), "delete-generic-password", "-a", account, "-s", service, k.KeychainPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "could not be found") {
			return ErrSecretNotFound
		}
		return fmt.Errorf("keychain delete failed: %w", err)
	}
	return nil
}

func (k *DarwinKeychain) Exists(ctx context.Context, service, account string) (bool, error) {
	if err := validateKeychainIdent(service); err != nil {
		return false, err
	}
	if err := validateKeychainIdent(account); err != nil {
		return false, err
	}
	// Check presence without requesting -w secret bytes.
	cmd := exec.CommandContext(ctx, k.bin(), "find-generic-password", "-a", account, "-s", service, k.KeychainPath)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if strings.Contains(stderr.String(), "could not be found") {
			return false, nil
		}
		return false, fmt.Errorf("keychain exists check failed: %w", err)
	}
	return true, nil
}
