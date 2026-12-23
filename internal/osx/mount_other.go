//go:build !darwin

package osx

import (
	"os"
	"path/filepath"
)

// DefaultDataDir returns an OS-appropriate user config/data path on non-macOS systems (D-08).
func DefaultDataDir() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "zoorompt"), nil
}

// LoginKeychainPath is macOS-specific; returns empty string on other platforms.
func LoginKeychainPath() (string, error) {
	return "", ErrUnsupportedPlatform
}

func isNonLocalMount(_ string) (bool, string, error) {
	return false, "unsupported_os_mount_check", nil
}
