package tutorial

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	// DefaultGitCloneTimeout caps the end-to-end duration of a workshop git clone (F-45, D-15).
	DefaultGitCloneTimeout = 30 * time.Second
	maxGitOutputBytes      = 64 << 10 // 64 KiB cap for captured git stderr/stdout diagnostics
)

var (
	// ErrGitFlagInjection is returned when a repository URL, host, user, or commit SHA
	// attempts argument/flag injection (e.g., leading "-" or control characters).
	ErrGitFlagInjection = errors.New("git argument flag injection rejected")
	// ErrInvalidGitDest is returned when the clone destination directory is empty, non-empty, or invalid.
	ErrInvalidGitDest = errors.New("invalid git clone destination directory")
	// ErrGitCloneFailed wraps failures returned by the underlying git subprocess.
	ErrGitCloneFailed = errors.New("git clone failed")
)

// ExecGitCloner implements GitCloner by invoking the system `git` binary via safe
// exec.CommandContext calls with:
//   - strict 40-hex commit SHA-1 enforcement (rejects branches, tags, short SHAs, empty refs; D-15)
//   - flag-injection rejection on URL, host, username, and commit arguments
//   - isolated git environment (GIT_TERMINAL_PROMPT=0, GIT_CONFIG_NOSYSTEM=1, GIT_CONFIG_GLOBAL=/dev/null,
//     GIT_DEFAULT_HASH=sha1, GIT_LFS_SKIP_SMUDGE=1, core.hooksPath=/dev/null, submodule.recurse=false)
//   - protocol restriction to https/ssh only (protocol.allow=never + explicit allowlist)
//   - 30-second default timeout and post-checkout `.git` metadata stripping
type ExecGitCloner struct {
	GitBinary string        // Optional path to git binary; defaults to "git" via PATH lookup.
	Timeout   time.Duration // Total timeout for init + fetch + checkout; defaults to DefaultGitCloneTimeout (30s).

	// allowFileURL is strictly unexported and intended only for offline unit tests inside
	// package tutorial using local SHA-1 repositories (never enabled in production).
	allowFileURL bool
}

var _ GitCloner = (*ExecGitCloner)(nil)

// NewExecGitCloner constructs a hardened GitCloner backed by exec.CommandContext calls to `git`.
func NewExecGitCloner() *ExecGitCloner {
	return &ExecGitCloner{
		Timeout: DefaultGitCloneTimeout,
	}
}

// CloneAtCommit fetches an exact 40-hex commit SHA from repoURL into an empty destDir with
// zero hooks executed, verifies HEAD equals commitSHA, and strips `.git` before returning.
func (c *ExecGitCloner) CloneAtCommit(ctx context.Context, repoURL, commitSHA, destDir string) error {
	cleanURL, err := c.validateRepoURL(repoURL)
	if err != nil {
		return err
	}
	cleanSHA, err := validateCommitSHA(commitSHA)
	if err != nil {
		return err
	}
	absDest, err := prepareEmptyDestDir(destDir)
	if err != nil {
		return err
	}

	gitBin := strings.TrimSpace(c.GitBinary)
	if gitBin == "" {
		gitBin = "git"
	}
	resolvedBin, err := exec.LookPath(gitBin)
	if err != nil {
		return fmt.Errorf("%w: locate git binary %q: %v", ErrGitCloneFailed, gitBin, err)
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultGitCloneTimeout
	}
	cloneCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	env := hardenedGitEnv(c.allowFileURL)

	// Always strip .git on exit so neither successful nor failed checkouts leave git hooks or metadata behind.
	gitMetaDir := filepath.Join(absDest, ".git")
	defer func() { _ = os.RemoveAll(gitMetaDir) }()

	// 1. Initialize clean SHA-1 repository with no template dir and hooks disabled.
	// Explicit --object-format=sha1 ensures compatibility even when ambient GIT_DEFAULT_HASH=sha256.
	if _, err := runGit(cloneCtx, resolvedBin, absDest, env,
		"-c", "init.templateDir=",
		"-c", "core.hooksPath=/dev/null",
		"init", "--object-format=sha1", "--quiet",
	); err != nil {
		return fmt.Errorf("%w: git init: %v", ErrGitCloneFailed, err)
	}

	// 2. Register origin remote with `--` argument terminator to block flag injection.
	if _, err := runGit(cloneCtx, resolvedBin, absDest, env,
		"-c", "core.hooksPath=/dev/null",
		"remote", "add", "origin", "--", cleanURL,
	); err != nil {
		return fmt.Errorf("%w: git remote add: %v", ErrGitCloneFailed, err)
	}

	// 3. Shallow-fetch ONLY the exact pinned commit SHA with hooks, fsmonitor, submodules, and unsafe protocols disabled.
	fetchArgs := []string{
		"-c", "core.hooksPath=/dev/null",
		"-c", "core.fsmonitor=false",
		"-c", "submodule.recurse=false",
		"-c", "protocol.allow=never",
		"-c", "protocol.https.allow=always",
		"-c", "protocol.ssh.allow=always",
	}
	if c.allowFileURL {
		fetchArgs = append(fetchArgs, "-c", "protocol.file.allow=always")
	}
	fetchArgs = append(fetchArgs, "fetch", "--depth=1", "--no-tags", "--", "origin", cleanSHA)
	if _, err := runGit(cloneCtx, resolvedBin, absDest, env, fetchArgs...); err != nil {
		return fmt.Errorf("%w: git fetch %s: %v", ErrGitCloneFailed, cleanSHA, err)
	}

	// 4. Detached checkout of the exact commit SHA with hooks and submodules disabled.
	if _, err := runGit(cloneCtx, resolvedBin, absDest, env,
		"-c", "core.hooksPath=/dev/null",
		"-c", "core.fsmonitor=false",
		"-c", "submodule.recurse=false",
		"checkout", "--detach", cleanSHA,
	); err != nil {
		return fmt.Errorf("%w: git checkout %s: %v", ErrGitCloneFailed, cleanSHA, err)
	}

	// 5. Defense-in-depth verification: confirm checked-out HEAD matches the pinned 40-hex commit SHA.
	headOut, err := runGit(cloneCtx, resolvedBin, absDest, env,
		"-c", "core.hooksPath=/dev/null",
		"rev-parse", "HEAD",
	)
	if err != nil {
		return fmt.Errorf("%w: verify checked-out HEAD: %v", ErrGitCloneFailed, err)
	}
	if got := strings.ToLower(strings.TrimSpace(headOut)); got != cleanSHA {
		return fmt.Errorf("%w: checked-out HEAD %q does not match pinned commit %q", ErrGitCloneFailed, got, cleanSHA)
	}

	// 6. Explicitly remove `.git` metadata directory before returning.
	if err := os.RemoveAll(gitMetaDir); err != nil {
		return fmt.Errorf("%w: strip .git metadata: %v", ErrGitCloneFailed, err)
	}

	return nil
}

func validateCommitSHA(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty commit SHA", ErrUnpinnedGitURL)
	}
	if strings.ContainsAny(raw, "\x00\r\n") {
		return "", fmt.Errorf("%w: control character in commit SHA", ErrGitFlagInjection)
	}
	if strings.HasPrefix(trimmed, "-") {
		return "", fmt.Errorf("%w: commit SHA must not start with '-'", ErrGitFlagInjection)
	}
	if !reHex40.MatchString(trimmed) {
		return "", fmt.Errorf("%w: ref %q is not a full 40-hex commit SHA", ErrUnpinnedGitURL, trimmed)
	}
	return strings.ToLower(trimmed), nil
}

func (c *ExecGitCloner) validateRepoURL(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty repository URL", ErrUnpinnedGitURL)
	}
	if strings.ContainsAny(raw, "\x00\r\n") {
		return "", fmt.Errorf("%w: control character in repository URL", ErrGitFlagInjection)
	}
	if strings.HasPrefix(trimmed, "-") {
		return "", fmt.Errorf("%w: repository URL must not start with '-'", ErrGitFlagInjection)
	}

	u, err := url.Parse(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: invalid repository URL: %v", ErrUnpinnedGitURL, err)
	}
	if u.Fragment != "" {
		return "", fmt.Errorf("%w: repository URL must not contain fragment after commit extraction", ErrUnpinnedGitURL)
	}

	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https":
		if strings.ContainsAny(trimmed, " \t") {
			return "", fmt.Errorf("%w: whitespace forbidden in https repository URL", ErrGitFlagInjection)
		}
		if u.User != nil {
			return "", fmt.Errorf("%w: embedded credentials in https URL are forbidden (N-08)", ErrUnpinnedGitURL)
		}
		if strings.TrimSpace(u.Host) == "" || strings.HasPrefix(u.Host, "-") {
			return "", fmt.Errorf("%w: invalid repository host", ErrGitFlagInjection)
		}
		if strings.Trim(u.Path, "/") == "" {
			return "", fmt.Errorf("%w: missing repository path", ErrUnpinnedGitURL)
		}
		return u.String(), nil

	case "ssh", "git+ssh":
		if strings.ContainsAny(trimmed, " \t") {
			return "", fmt.Errorf("%w: whitespace forbidden in ssh repository URL", ErrGitFlagInjection)
		}
		if strings.TrimSpace(u.Host) == "" || strings.HasPrefix(u.Host, "-") {
			return "", fmt.Errorf("%w: invalid ssh repository host", ErrGitFlagInjection)
		}
		if u.User != nil && strings.HasPrefix(u.User.Username(), "-") {
			return "", fmt.Errorf("%w: ssh username must not start with '-'", ErrGitFlagInjection)
		}
		if strings.Trim(u.Path, "/") == "" {
			return "", fmt.Errorf("%w: missing repository path", ErrUnpinnedGitURL)
		}
		return u.String(), nil

	case "file":
		if !c.allowFileURL {
			return "", fmt.Errorf("%w: unsupported git scheme %q (use https or ssh)", ErrUnpinnedGitURL, u.Scheme)
		}
		if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
			return "", fmt.Errorf("%w: file URL must reference local path", ErrUnpinnedGitURL)
		}
		if strings.TrimSpace(u.Path) == "" || strings.HasPrefix(u.Path, "-") {
			return "", fmt.Errorf("%w: invalid local file repository path", ErrGitFlagInjection)
		}
		return u.String(), nil

	default:
		return "", fmt.Errorf("%w: unsupported git scheme %q (use https or ssh)", ErrUnpinnedGitURL, u.Scheme)
	}
}

func prepareEmptyDestDir(destDir string) (string, error) {
	trimmed := strings.TrimSpace(destDir)
	if trimmed == "" || strings.ContainsRune(trimmed, '\x00') {
		return "", fmt.Errorf("%w: destination directory is empty", ErrInvalidGitDest)
	}
	absDest, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("%w: resolve destination directory: %v", ErrInvalidGitDest, err)
	}

	info, statErr := os.Stat(absDest)
	if statErr != nil {
		if !errors.Is(statErr, os.ErrNotExist) {
			return "", fmt.Errorf("%w: stat destination directory: %v", ErrInvalidGitDest, statErr)
		}
		if err := os.MkdirAll(absDest, 0o700); err != nil {
			return "", fmt.Errorf("%w: create destination directory: %v", ErrInvalidGitDest, err)
		}
		return absDest, nil
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%w: destination path is not a directory", ErrInvalidGitDest)
	}
	entries, err := os.ReadDir(absDest)
	if err != nil {
		return "", fmt.Errorf("%w: read destination directory: %v", ErrInvalidGitDest, err)
	}
	if len(entries) > 0 {
		return "", fmt.Errorf("%w: destination directory must be empty", ErrInvalidGitDest)
	}
	if err := os.Chmod(absDest, 0o700); err != nil {
		return "", fmt.Errorf("%w: chmod destination directory: %v", ErrInvalidGitDest, err)
	}
	return absDest, nil
}

func hardenedGitEnv(allowFile bool) []string {
	env := make([]string, 0, 14)
	for _, k := range []string{"PATH", "HOME", "USER", "TMPDIR", "SSH_AUTH_SOCK", "LANG", "LC_ALL"} {
		if v, ok := os.LookupEnv(k); ok && v != "" {
			env = append(env, k+"="+v)
		}
	}
	allowProto := "https:ssh"
	if allowFile {
		allowProto = "https:ssh:file"
	}
	env = append(env,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_DEFAULT_HASH=sha1",
		"GIT_LFS_SKIP_SMUDGE=1",
		"GIT_ALLOW_PROTOCOL="+allowProto,
	)
	return env
}

func runGit(ctx context.Context, gitBin, dir string, env []string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, gitBin, args...)
	cmd.Dir = dir
	cmd.Env = env
	var stdout, stderr limitedBuffer
	stdout.max = maxGitOutputBytes
	stderr.max = maxGitOutputBytes
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return "", fmt.Errorf("%v: %s", err, msg)
		}
		return "", err
	}
	return stdout.String(), nil
}

type limitedBuffer struct {
	buf bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	origLen := len(p)
	if b.buf.Len() < b.max {
		rem := b.max - b.buf.Len()
		if len(p) > rem {
			p = p[:rem]
		}
		_, _ = b.buf.Write(p)
	}
	return origLen, nil
}

func (b *limitedBuffer) String() string {
	return b.buf.String()
}
