// Package osx isolates OS-specific operations behind interfaces (D-08, N-09).
// macOS (darwin) is implemented first using pure Go (N-06, CGO_ENABLED=0).
package osx

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

var (
	// ErrDataDirInsideGit is returned when the configured data directory resolves inside a git repository (N-07).
	ErrDataDirInsideGit = errors.New("data directory must not be inside a git repository (N-07)")
	// ErrPathTraversal is returned when a path escapes its root or uses unsafe traversal (N-12).
	ErrPathTraversal = errors.New("path escapes root directory (N-12)")
	// ErrPrivatePathRefused is returned when a path resolves through or into a folder named "private" (F-01, F-10, N-12).
	ErrPrivatePathRefused = errors.New("private path is refused (N-12)")
	// ErrSecretNotFound indicates no keychain entry exists for the requested account/service.
	ErrSecretNotFound = errors.New("secret not found")
	// ErrInvalidKeychainIdentifier rejects unsafe characters before interacting with /usr/bin/security -i.
	ErrInvalidKeychainIdentifier = errors.New("invalid keychain service or account identifier")
	// ErrUnsupportedPlatform is returned on platforms without a native keychain implementation yet (D-08).
	ErrUnsupportedPlatform = errors.New("platform keychain not supported on this OS (D-08)")
)

// Keychain abstracts non-synced local OS secret storage (N-08, D-10b, Spike D).
type Keychain interface {
	Set(ctx context.Context, service, account string, secret []byte) error
	Get(ctx context.Context, service, account string) ([]byte, error)
	Delete(ctx context.Context, service, account string) error
	Exists(ctx context.Context, service, account string) (bool, error)
}

// RemotePathResult describes whether a target path resolves to a synced or non-local volume (D-10b).
type RemotePathResult struct {
	IsRemote     bool
	ResolvedPath string
	Reason       string
}

const (
	// DefaultPluginMaxOpenFiles caps open file descriptors per external plugin process (F-49, N-12, 04-plugin-api.md §1).
	DefaultPluginMaxOpenFiles uint64 = 256
	// DefaultPluginMaxFileSizeBytes caps maximum single file write size per external plugin process (64 MiB).
	DefaultPluginMaxFileSizeBytes uint64 = 64 * 1024 * 1024
	// DefaultPluginMaxCPUTimeSec caps total CPU seconds per external plugin process (300 s).
	DefaultPluginMaxCPUTimeSec uint64 = 300
)

// PluginRlimitConfig describes POSIX resource caps applied to external stdio plugin child processes
// (F-49, D-17, N-12, 04-plugin-api.md §1). RLIMIT_AS is intentionally omitted on macOS arm64 because
// dyld and Python reserve large virtual address space regions.
type PluginRlimitConfig struct {
	MaxOpenFiles     uint64 // RLIMIT_NOFILE (default 256)
	MaxFileSizeBytes uint64 // RLIMIT_FSIZE in bytes (default 64 MiB)
	MaxCPUTimeSec    uint64 // RLIMIT_CPU in seconds (default 300)
	Disabled         bool   // when true, bypasses rlimit enforcement
}

// DefaultPluginRlimitConfig returns the default POSIX resource caps for external plugin processes.
func DefaultPluginRlimitConfig() PluginRlimitConfig {
	return PluginRlimitConfig{
		MaxOpenFiles:     DefaultPluginMaxOpenFiles,
		MaxFileSizeBytes: DefaultPluginMaxFileSizeBytes,
		MaxCPUTimeSec:    DefaultPluginMaxCPUTimeSec,
	}
}

// WithDefaults fills any zero limit fields with safe defaults unless Disabled is true.
func (c PluginRlimitConfig) WithDefaults() PluginRlimitConfig {
	if c.Disabled {
		return c
	}
	if c.MaxOpenFiles == 0 {
		c.MaxOpenFiles = DefaultPluginMaxOpenFiles
	}
	if c.MaxFileSizeBytes == 0 {
		c.MaxFileSizeBytes = DefaultPluginMaxFileSizeBytes
	}
	if c.MaxCPUTimeSec == 0 {
		c.MaxCPUTimeSec = DefaultPluginMaxCPUTimeSec
	}
	return c
}

// PluginSandboxConfig describes best-effort OS sandbox and rlimit bounds for external stdio plugins
// (D-08, D-17, F-49, R-03, SEC-01, N-12).
type PluginSandboxConfig struct {
	DataDir        string
	InstallDir     string
	StateDir       string
	TempDir        string
	ReadScopes     []string
	WriteScopes    []string
	NetworkAllowed bool
	Rlimits        *PluginRlimitConfig // optional additive rlimit bounds
}

// IsInsideGitRepo reports whether path (or any existing ancestor) resides inside a git working tree (N-07).
func IsInsideGitRepo(path string) (bool, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false, err
	}
	checkDir := deepestExistingDir(abs)
	if checkDir == "" {
		return false, nil
	}

	// Fast filesystem check for .git directory/file up the ancestor chain (works even without git binary).
	cur := checkDir
	for {
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return true, nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}

	// Authoritative check via `git rev-parse --is-inside-work-tree` when git is available.
	gitBin, err := exec.LookPath("git")
	if err != nil {
		return false, nil
	}
	cmd := exec.Command(gitBin, "-C", checkDir, "rev-parse", "--is-inside-work-tree")
	out, err := cmd.Output()
	if err != nil {
		return false, nil
	}
	return strings.TrimSpace(string(out)) == "true", nil
}

// EnsureDataDir refuses git-tracked locations (N-07) and initializes the 0700 data folder layout.
func EnsureDataDir(dataDir string) error {
	if strings.TrimSpace(dataDir) == "" {
		return errors.New("data directory path is empty")
	}
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return err
	}
	inGit, err := IsInsideGitRepo(abs)
	if err != nil {
		return err
	}
	if inGit {
		return fmt.Errorf("%w: %s", ErrDataDirInsideGit, abs)
	}

	dirs := []string{
		abs,
		filepath.Join(abs, "blobs"),
		filepath.Join(abs, "runs"),
		filepath.Join(abs, "plugins"),
		filepath.Join(abs, "logs"),
	}
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
		if err := os.Chmod(d, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// WriteFileAtomic0600 writes data to a temporary file in the target directory with mode 0600,
// syncs it, and atomically renames it into place (used for session.json and CAS blobs).
func WriteFileAtomic0600(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".zoorompt-tmp-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ContainPath verifies relPath stays strictly inside root after canonical symlink resolution
// and never enters or points to a path component named "private" (N-12, F-01, F-10).
func ContainPath(root, relPath string) (string, error) {
	if relPath == "" {
		return "", fmt.Errorf("%w: empty relative path", ErrPathTraversal)
	}
	if filepath.IsAbs(relPath) {
		return "", fmt.Errorf("%w: absolute path not allowed: %s", ErrPathTraversal, relPath)
	}

	// Reject raw traversal or "private" component before touching filesystem.
	cleaned := filepath.Clean(relPath)
	if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("%w: %s", ErrPathTraversal, relPath)
	}
	if hasPrivateSegment(cleaned) {
		return "", fmt.Errorf("%w: %s", ErrPrivatePathRefused, relPath)
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	canonRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", err
	}

	joined := filepath.Join(canonRoot, cleaned)
	canonTarget, err := resolveCanonicalPath(joined)
	if err != nil {
		return "", err
	}

	relToRoot, err := filepath.Rel(canonRoot, canonTarget)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrPathTraversal, err)
	}
	if relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("%w: resolved symlink outside root (%s -> %s)", ErrPathTraversal, relPath, canonTarget)
	}
	if hasPrivateSegment(relToRoot) {
		return "", fmt.Errorf("%w: symlink resolves into private path (%s)", ErrPrivatePathRefused, relPath)
	}

	return canonTarget, nil
}

// IsRemoteOrSyncedPath resolves symlinks (expanding leading ~/ against homeDir) and detects
// cloud-synced folders (iCloud, CloudStorage, Dropbox, OneDrive, .icloud items) or non-local
// filesystem mounts (MNT_LOCAL == 0, D-10b).
func IsRemoteOrSyncedPath(path, homeDir string) (RemotePathResult, error) {
	if homeDir == "" {
		homeDir, _ = os.UserHomeDir()
	}
	expanded := path
	if expanded == "~" && homeDir != "" {
		expanded = homeDir
	} else if strings.HasPrefix(expanded, "~/") && homeDir != "" {
		expanded = filepath.Join(homeDir, expanded[2:])
	}

	abs, err := filepath.Abs(expanded)
	if err != nil {
		return RemotePathResult{}, err
	}
	resolved, err := resolveCanonicalPath(abs)
	if err != nil {
		resolved = abs
	}

	canonHome := homeDir
	if ch, err := filepath.EvalSymlinks(homeDir); err == nil {
		canonHome = ch
	}

	// Check known cloud-synced directories under home.
	syncedPrefixes := []struct {
		rel    string
		reason string
	}{
		{filepath.Join("Library", "Mobile Documents"), "icloud_mobile_documents"},
		{filepath.Join("Library", "CloudStorage"), "macos_cloud_storage"},
		{"Dropbox", "dropbox_folder"},
		{"OneDrive", "onedrive_folder"},
	}
	for _, sp := range syncedPrefixes {
		for _, base := range uniqueNonEmpty(homeDir, canonHome) {
			prefix := filepath.Join(base, sp.rel)
			if pathWithin(resolved, prefix) {
				return RemotePathResult{
					IsRemote:     true,
					ResolvedPath: resolved,
					Reason:       sp.reason,
				}, nil
			}
		}
	}

	// Ubiquitous iCloud placeholder file check.
	if strings.HasSuffix(strings.ToLower(filepath.Base(resolved)), ".icloud") {
		return RemotePathResult{
			IsRemote:     true,
			ResolvedPath: resolved,
			Reason:       "icloud_ubiquitous_item",
		}, nil
	}

	// OS-level mount check (darwin: syscall.Statfs MNT_LOCAL == 0).
	checkDir := deepestExistingDir(resolved)
	if checkDir != "" {
		nonLocal, reason, err := isNonLocalMount(checkDir)
		if err == nil && nonLocal {
			return RemotePathResult{
				IsRemote:     true,
				ResolvedPath: resolved,
				Reason:       reason,
			}, nil
		}
	}

	return RemotePathResult{
		IsRemote:     false,
		ResolvedPath: resolved,
		Reason:       "local_non_synced",
	}, nil
}

// CleanupOrphanSlots implements INF-04 crash-recovery hygiene: removes any stale `runs/slot-*`
// directories left behind by a prior abnormal exit without ever reading `private/` contents.
func CleanupOrphanSlots(dataDir string) ([]string, error) {
	runsDir := filepath.Join(dataDir, "runs")
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	var cleaned []string
	for _, e := range entries {
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "slot-") {
			continue
		}
		slotPath := filepath.Join(runsDir, e.Name())
		// Remove any case-variant private folder first unread (F-10, SEC-03 APFS), then remove entire stale slot.
		if workEntries, wErr := os.ReadDir(filepath.Join(slotPath, "work")); wErr == nil {
			for _, we := range workEntries {
				if strings.EqualFold(we.Name(), "private") {
					_ = os.RemoveAll(filepath.Join(slotPath, "work", we.Name()))
				}
			}
		}
		if err := os.RemoveAll(slotPath); err != nil {
			return cleaned, fmt.Errorf("remove orphan slot %s: %w", e.Name(), err)
		}
		cleaned = append(cleaned, e.Name())
	}
	return cleaned, nil
}

func deepestExistingDir(path string) string {
	cur := path
	for {
		info, err := os.Stat(cur)
		if err == nil {
			if info.IsDir() {
				return cur
			}
			return filepath.Dir(cur)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

// resolveCanonicalPath resolves symlinks even when trailing path components do not yet exist.
func resolveCanonicalPath(absPath string) (string, error) {
	if resolved, err := filepath.EvalSymlinks(absPath); err == nil {
		return resolved, nil
	}
	var tail []string
	cur := absPath
	for {
		parent := filepath.Dir(cur)
		tail = append([]string{filepath.Base(cur)}, tail...)
		if parent == cur {
			return absPath, nil
		}
		if resolvedParent, err := filepath.EvalSymlinks(parent); err == nil {
			parts := append([]string{resolvedParent}, tail...)
			return filepath.Join(parts...), nil
		}
		cur = parent
	}
}

// HasPrivateSegment reports whether any path component equals "private" case-insensitively,
// preventing Private/ bypasses on case-insensitive macOS APFS volumes (N-12, F-01, F-10, SEC-03).
func HasPrivateSegment(p string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(p), "/") {
		if strings.EqualFold(seg, "private") {
			return true
		}
	}
	return false
}

func hasPrivateSegment(p string) bool {
	return HasPrivateSegment(p)
}

func pathWithin(target, prefix string) bool {
	rel, err := filepath.Rel(prefix, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)))
}

func uniqueNonEmpty(vals ...string) []string {
	seen := make(map[string]struct{}, len(vals))
	var out []string
	for _, v := range vals {
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func validateKeychainIdent(s string) error {
	if s == "" || len(s) > 128 {
		return ErrInvalidKeychainIdentifier
	}
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') ||
			(r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') ||
			r == '.' || r == '-' || r == '_' || r == ':'
		if !ok {
			return ErrInvalidKeychainIdentifier
		}
	}
	return nil
}
