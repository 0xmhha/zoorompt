//go:build darwin

package osx

import (
	"os"
	"path/filepath"
	"syscall"
)

const darwinMNTLocal = 0x00001000 // MNT_LOCAL from <sys/mount.h>

// DefaultDataDir returns ~/Library/Application Support/zoorompt on macOS (02-design.md §1).
func DefaultDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Application Support", "zoorompt"), nil
}

// LoginKeychainPath returns the non-synced local login keychain path (Spike D, N-08, D-10b).
func LoginKeychainPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "Keychains", "login.keychain-db"), nil
}

func isNonLocalMount(dir string) (bool, string, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return false, "", err
	}
	if st.Flags&darwinMNTLocal == 0 {
		return true, "non_local_mount_mnt_local_zero", nil
	}
	return false, "local_mount", nil
}
