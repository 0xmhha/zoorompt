package plugins

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/0xmhha/zoorompt/internal/osx"
)

// DefaultGitCloneTimeout bounds commit-pinned git fetch/checkout operations (F-28, D-06).
const DefaultGitCloneTimeout = 30 * time.Second

// ValidateGitSourcePinnedWithOptions validates that rawURL is a git repository URL strictly pinned
// to an exact 40-character hexadecimal commit SHA via `#<40-hex-sha>` (F-28, D-06, RT-08).
//
// In production (`allowLocalFile == false`), only `https`, `ssh`, and `git+ssh` schemes are accepted.
// Local `file://` URLs are rejected unless `allowLocalFile == true` (for isolated tests), in which
// case host must be empty, path must be absolute, and path traversal (`..`) is still refused.
func ValidateGitSourcePinnedWithOptions(rawURL string, allowLocalFile bool) (repoURL, commitSHA string, err error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return "", "", fmt.Errorf("%w: empty git URL", ErrUnpinnedGitURL)
	}
	if strings.HasPrefix(trimmed, "-") {
		return "", "", fmt.Errorf("%w: git URL must not start with '-'", ErrUnpinnedGitURL)
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return "", "", fmt.Errorf("%w: invalid URL: %v", ErrUnpinnedGitURL, err)
	}
	if u.User != nil {
		if _, hasPass := u.User.Password(); hasPass {
			return "", "", fmt.Errorf("%w: embedded credentials in git URL are forbidden (N-08)", ErrUnpinnedGitURL)
		}
	}

	scheme := strings.ToLower(u.Scheme)
	switch scheme {
	case "https", "ssh", "git+ssh":
		if strings.TrimSpace(u.Host) == "" {
			return "", "", fmt.Errorf("%w: missing repository host", ErrUnpinnedGitURL)
		}
		if strings.Trim(u.Path, "/") == "" {
			return "", "", fmt.Errorf("%w: missing repository path", ErrUnpinnedGitURL)
		}
		if containsTraversal(u.Path) {
			return "", "", fmt.Errorf("%w: repository path must not contain '..'", ErrUnpinnedGitURL)
		}
	case "file":
		if !allowLocalFile {
			return "", "", fmt.Errorf("%w: unsupported git scheme %q (use https or ssh)", ErrUnpinnedGitURL, u.Scheme)
		}
		if strings.TrimSpace(u.Host) != "" {
			return "", "", fmt.Errorf("%w: file:// git URL must not specify a remote host", ErrUnpinnedGitURL)
		}
		if !filepath.IsAbs(u.Path) || strings.Trim(u.Path, "/") == "" {
			return "", "", fmt.Errorf("%w: file:// git URL must specify an absolute path", ErrUnpinnedGitURL)
		}
		if containsTraversal(u.Path) {
			return "", "", fmt.Errorf("%w: file:// git URL must not contain path traversal", ErrUnpinnedGitURL)
		}
	default:
		return "", "", fmt.Errorf("%w: unsupported git scheme %q (use https or ssh)", ErrUnpinnedGitURL, u.Scheme)
	}

	frag := strings.TrimSpace(u.Fragment)
	if !reHex40.MatchString(frag) {
		return "", "", fmt.Errorf("%w: ref %q is not a full 40-hex commit SHA", ErrUnpinnedGitURL, frag)
	}
	u.Fragment = ""
	return u.String(), strings.ToLower(frag), nil
}

// ExecGitCloner performs hardened, hook-free, shallow single-commit git fetches into a clean
// temporary directory using the system `git` binary (F-28, D-06, N-08, N-12).
type ExecGitCloner struct {
	GitBin            string        // optional; defaults to exec.LookPath("git")
	Timeout           time.Duration // optional; defaults to DefaultGitCloneTimeout (30s)
	AllowLocalFileURL bool          // false in production; explicit opt-in for local file:// test repos
}

// NewExecGitCloner constructs the default production ExecGitCloner (https/ssh only, 30s timeout, hooks disabled).
func NewExecGitCloner() *ExecGitCloner {
	return &ExecGitCloner{
		Timeout:           DefaultGitCloneTimeout,
		AllowLocalFileURL: false,
	}
}

// CloneAtCommit clones repoURL at the exact 40-hex commitSHA into destDir without executing git hooks,
// verifies checked-out HEAD matches commitSHA, and strips `.git` so tree_sha256 is deterministic.
func (c *ExecGitCloner) CloneAtCommit(ctx context.Context, repoURL, commitSHA, destDir string) error {
	sha := strings.ToLower(strings.TrimSpace(commitSHA))
	if !reHex40.MatchString(sha) {
		return fmt.Errorf("%w: commit %q is not a 40-hex SHA", ErrUnpinnedGitURL, commitSHA)
	}
	cleanURL, verifiedSHA, err := ValidateGitSourcePinnedWithOptions(strings.TrimSpace(repoURL)+"#"+sha, c.AllowLocalFileURL)
	if err != nil {
		return err
	}
	if strings.TrimSpace(destDir) == "" {
		return fmt.Errorf("%w: destination directory is empty", ErrGitCloneFailed)
	}
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return fmt.Errorf("%w: create dest dir: %v", ErrGitCloneFailed, err)
	}

	gitBin := strings.TrimSpace(c.GitBin)
	if gitBin == "" {
		found, lookErr := exec.LookPath("git")
		if lookErr != nil {
			return fmt.Errorf("%w: git binary not found: %v", ErrGitCloneFailed, lookErr)
		}
		gitBin = found
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = DefaultGitCloneTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Isolated HOME/TMPDIR prevents git from reading user ~/.gitconfig, ~/.netrc, or ~/.git-credentials (N-08).
	gitTmpHome, err := os.MkdirTemp("", "zoorompt-git-home-*")
	if err != nil {
		return fmt.Errorf("%w: create git temp home: %v", ErrGitCloneFailed, err)
	}
	defer func() { _ = os.RemoveAll(gitTmpHome) }()

	minimalPath := "/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin"
	gitDir := filepath.Dir(gitBin)
	if !strings.Contains(":"+minimalPath+":", ":"+gitDir+":") {
		minimalPath = gitDir + ":" + minimalPath
	}
	cleanEnv := []string{
		"PATH=" + minimalPath,
		"HOME=" + gitTmpHome,
		"TMPDIR=" + gitTmpHome,
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_DEFAULT_HASH=sha1",
		"GIT_ASKPASS=true",
		"LC_ALL=C",
	}

	fileProtocolPolicy := "never"
	if c.AllowLocalFileURL {
		fileProtocolPolicy = "user"
	}

	runGit := func(args ...string) (string, error) {
		cmd := exec.CommandContext(runCtx, gitBin, args...)
		cmd.Dir = destDir
		cmd.Env = cleanEnv
		osx.ConfigureProcessGroup(cmd)
		cmd.Cancel = func() error {
			if cmd.Process != nil {
				return osx.KillProcessGroup(cmd.Process.Pid)
			}
			return nil
		}
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			detail := strings.TrimSpace(stderr.String())
			if detail == "" {
				detail = strings.TrimSpace(stdout.String())
			}
			return "", fmt.Errorf("git %s failed: %v (%s)", strings.Join(args, " "), err, truncatePreview(detail, 240))
		}
		return strings.TrimSpace(stdout.String()), nil
	}

	if _, err := runGit("init", "-q", "--object-format=sha1"); err != nil {
		return fmt.Errorf("%w: %v", ErrGitCloneFailed, err)
	}
	if _, err := runGit("remote", "add", "origin", "--", cleanURL); err != nil {
		return fmt.Errorf("%w: %v", ErrGitCloneFailed, err)
	}
	if _, err := runGit(
		"-c", "core.hooksPath=/dev/null",
		"-c", "protocol.file.allow="+fileProtocolPolicy,
		"-c", "submodule.recurse=false",
		"-c", "credential.helper=",
		"fetch", "--depth=1", "origin", verifiedSHA,
	); err != nil {
		return fmt.Errorf("%w: %v", ErrGitCloneFailed, err)
	}
	if _, err := runGit(
		"-c", "core.hooksPath=/dev/null",
		"-c", "submodule.recurse=false",
		"checkout", "--detach", verifiedSHA,
	); err != nil {
		return fmt.Errorf("%w: %v", ErrGitCloneFailed, err)
	}

	headSHA, err := runGit("rev-parse", "HEAD")
	if err != nil {
		return fmt.Errorf("%w: verify HEAD: %v", ErrGitCloneFailed, err)
	}
	if !strings.EqualFold(strings.TrimSpace(headSHA), verifiedSHA) {
		return fmt.Errorf("%w: checked-out HEAD %q does not match pinned commit %q", ErrGitCloneFailed, headSHA, verifiedSHA)
	}

	// Strip .git metadata so ScanPluginSource / ComputeTreeSHA256 hashes only the clean plugin tree.
	if err := os.RemoveAll(filepath.Join(destDir, ".git")); err != nil {
		return fmt.Errorf("%w: remove .git metadata: %v", ErrGitCloneFailed, err)
	}
	return nil
}
