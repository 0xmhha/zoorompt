package tutorial

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/0xmhha/zoorompt/internal/egress"
	"github.com/0xmhha/zoorompt/internal/store"
)

func requireGitBinary(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git binary not found in PATH")
	}
	return bin
}

func runTestGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	gitBin := requireGitBinary(t)
	cmd := exec.Command(gitBin, args...)
	cmd.Dir = dir
	// Explicitly isolate test repo creation from ambient GIT_DEFAULT_HASH=sha256 or global config.
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + t.TempDir(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_AUTHOR_NAME=zoorompt-test",
		"GIT_AUTHOR_EMAIL=test@example.invalid",
		"GIT_COMMITTER_NAME=zoorompt-test",
		"GIT_COMMITTER_EMAIL=test@example.invalid",
	}
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func writeWorkshopFile(t *testing.T, root, rel string, content []byte) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		t.Fatalf("mkdir %s: %v", rel, err)
	}
	if err := os.WriteFile(full, content, 0o600); err != nil {
		t.Fatalf("write %s: %v", rel, err)
	}
}

func initLocalSHA1WorkshopRepo(t *testing.T) (repoDir string, commit1SHA string, commit2SHA string) {
	t.Helper()
	repoDir = t.TempDir()

	// Explicitly use --object-format=sha1 because the parent zoorompt repository uses SHA-256 (64-hex).
	runTestGit(t, repoDir, "init", "--object-format=sha1", "--quiet")

	writeWorkshopFile(t, repoDir, "config.yml", []byte(`id: ws-real-git
name: Real Git Pinned Workshop
description: Imported via ExecGitCloner pinned to an exact 40-hex commit SHA.
level: beginner
tags:
  - common
  - vendor/anthropic
  - model/claude-sonnet-4-6
steps:
  - id: step-1
    title: Imperative Rule
    path: steps/step-1
    target_model: claude-sonnet-4-6
    hints:
      - Use a direct imperative sentence.
    cost_cap_usd: 0.25
`))
	writeWorkshopFile(t, repoDir, "steps/step-1/README.md", []byte("# Imperative Rule (Commit 1)\n"))
	writeWorkshopFile(t, repoDir, "steps/step-1/starter/prompt.md", []byte("COMMIT_1_STARTER_PROMPT\n"))
	writeWorkshopFile(t, repoDir, "steps/step-1/answer/prompt.md", []byte("Always return OK.\n"))
	writeWorkshopFile(t, repoDir, "steps/step-1/cases/cases.json", []byte(`{
  "suite": "step-1",
  "cases": [
    {
      "id": "c1",
      "message": "Run check.",
      "graders": [
        { "id": "g1", "kind": "regex", "config": { "target": "reply", "must": ["OK"] } }
      ]
    }
  ]
}
`))

	runTestGit(t, repoDir, "add", ".")
	runTestGit(t, repoDir, "commit", "-q", "-m", "initial workshop commit")
	commit1SHA = runTestGit(t, repoDir, "rev-parse", "HEAD")
	if !reHex40.MatchString(commit1SHA) {
		t.Fatalf("expected 40-hex SHA-1 commit, got %q (len=%d)", commit1SHA, len(commit1SHA))
	}

	// Add a second commit modifying starter prompt so we prove Commit 1 pin checks out historical Commit 1, NOT HEAD.
	writeWorkshopFile(t, repoDir, "steps/step-1/starter/prompt.md", []byte("COMMIT_2_HEAD_STARTER_PROMPT\n"))
	runTestGit(t, repoDir, "add", ".")
	runTestGit(t, repoDir, "commit", "-q", "-m", "second commit on HEAD")
	commit2SHA = runTestGit(t, repoDir, "rev-parse", "HEAD")
	if !reHex40.MatchString(commit2SHA) || commit2SHA == commit1SHA {
		t.Fatalf("expected distinct 40-hex commit2SHA, got %q", commit2SHA)
	}

	return repoDir, commit1SHA, commit2SHA
}

// localRewriteCloner maps a canonical https:// test URL to a local file:// SHA-1 repository
// and delegates to a real ExecGitCloner so Manager.ImportWorkshop runs full ValidateGitWorkshopURL
// plus real git init/fetch/checkout end-to-end without requiring external network access.
type localRewriteCloner struct {
	execCloner *ExecGitCloner
	httpsURL   string
	fileURL    string
}

func (l *localRewriteCloner) CloneAtCommit(ctx context.Context, repoURL, commitSHA, destDir string) error {
	if repoURL == l.httpsURL {
		repoURL = l.fileURL
	}
	return l.execCloner.CloneAtCommit(ctx, repoURL, commitSHA, destDir)
}

func TestExecGitCloner_ValidationAndFlagInjectionRefusal(t *testing.T) {
	ctx := context.Background()
	cloner := NewExecGitCloner()
	const validSHA = "0123456789abcdef0123456789abcdef01234567"

	t.Run("rejects_unpinned_commits", func(t *testing.T) {
		badCommits := []string{
			"",
			"   ",
			"main",
			"HEAD",
			"v1.0.0",
			"refs/heads/main",
			"abcdef12",
			strings.Repeat("a", 39),
			strings.Repeat("a", 41),
			strings.Repeat("a", 64), // SHA-256 is not accepted until D-15 permits it
			strings.Repeat("z", 40),
		}
		for _, sha := range badCommits {
			err := cloner.CloneAtCommit(ctx, "https://github.com/org/workshop.git", sha, t.TempDir())
			if !errors.Is(err, ErrUnpinnedGitURL) {
				t.Errorf("CloneAtCommit(commit=%q): expected ErrUnpinnedGitURL, got %v", sha, err)
			}
		}
	})

	t.Run("rejects_flag_injection_on_url_and_commit", func(t *testing.T) {
		flagURLs := []string{
			"-u",
			"--upload-pack=touch /tmp/pwn",
			"https://-oProxyCommand=evil/repo.git",
			"ssh://-oProxyCommand=evil@github.com/org/repo.git",
			"ssh://git@-evil.example/org/repo.git",
			"https://github.com/org/repo.git\n--upload-pack=evil",
			"https://github.com/org/repo.git --upload-pack=evil",
			"https://github.com/org/repo.git\x00evil",
		}
		for _, rawURL := range flagURLs {
			err := cloner.CloneAtCommit(ctx, rawURL, validSHA, t.TempDir())
			if !errors.Is(err, ErrGitFlagInjection) {
				t.Errorf("CloneAtCommit(url=%q): expected ErrGitFlagInjection, got %v", rawURL, err)
			}
		}

		flagCommits := []string{
			"--all",
			"-x",
			"--upload-pack=evil",
			validSHA + "\n--all",
			validSHA + "\x00",
		}
		for _, sha := range flagCommits {
			err := cloner.CloneAtCommit(ctx, "https://github.com/org/workshop.git", sha, t.TempDir())
			if !errors.Is(err, ErrGitFlagInjection) {
				t.Errorf("CloneAtCommit(commit=%q): expected ErrGitFlagInjection, got %v", sha, err)
			}
		}
	})

	t.Run("rejects_disallowed_schemes_and_embedded_credentials", func(t *testing.T) {
		badURLs := []string{
			"",
			"file:///tmp/local-repo",
			"http://github.com/org/workshop.git",
			"git://github.com/org/workshop.git",
			"ext::sh -c id",
			"https://user:secret_token@github.com/org/workshop.git",
			"https://github.com/org/workshop.git#" + validSHA, // fragment should already be stripped
			"https://github.com/",
		}
		for _, rawURL := range badURLs {
			err := cloner.CloneAtCommit(ctx, rawURL, validSHA, t.TempDir())
			if !errors.Is(err, ErrUnpinnedGitURL) {
				t.Errorf("CloneAtCommit(url=%q): expected ErrUnpinnedGitURL, got %v", rawURL, err)
			}
		}
	})

	t.Run("rejects_invalid_or_non_empty_dest_dir", func(t *testing.T) {
		nonEmpty := t.TempDir()
		if err := os.WriteFile(filepath.Join(nonEmpty, "existing.txt"), []byte("keep"), 0o600); err != nil {
			t.Fatalf("write existing file: %v", err)
		}
		if err := cloner.CloneAtCommit(ctx, "https://github.com/org/workshop.git", validSHA, nonEmpty); !errors.Is(err, ErrInvalidGitDest) {
			t.Fatalf("expected ErrInvalidGitDest for non-empty destDir, got %v", err)
		}
		if err := cloner.CloneAtCommit(ctx, "https://github.com/org/workshop.git", validSHA, ""); !errors.Is(err, ErrInvalidGitDest) {
			t.Fatalf("expected ErrInvalidGitDest for empty destDir, got %v", err)
		}
	})
}

func TestExecGitCloner_RealSHA1CloneAndWorkshopImport(t *testing.T) {
	requireGitBinary(t)
	ctx := context.Background()

	// Explicitly simulate CI's ambient GIT_DEFAULT_HASH=sha256 to ensure ExecGitCloner
	// initializes SHA-1 cleanly regardless of parent repository/environment settings!
	t.Setenv("GIT_DEFAULT_HASH", "sha256")

	// Also verify ambient malicious GIT_TEMPLATE_DIR / hook injection is completely ignored!
	hookSentinel := filepath.Join(t.TempDir(), "hook-ran.sentinel")
	evilTemplate := t.TempDir()
	evilHooksDir := filepath.Join(evilTemplate, "hooks")
	if err := os.MkdirAll(evilHooksDir, 0o700); err != nil {
		t.Fatalf("mkdir evilHooksDir: %v", err)
	}
	hookScript := "#!/bin/sh\necho PWNED > " + hookSentinel + "\n"
	if err := os.WriteFile(filepath.Join(evilHooksDir, "post-checkout"), []byte(hookScript), 0o700); err != nil {
		t.Fatalf("write post-checkout hook: %v", err)
	}
	t.Setenv("GIT_TEMPLATE_DIR", evilTemplate)

	repoDir, commit1SHA, commit2SHA := initLocalSHA1WorkshopRepo(t)
	fileURL := "file://" + filepath.ToSlash(repoDir)

	cloner := NewExecGitCloner()
	cloner.allowFileURL = true

	// 1. Direct CloneAtCommit pinned to historical commit1SHA checks out commit1 (not HEAD commit2) and strips .git.
	dest1 := filepath.Join(t.TempDir(), "checkout-1")
	if err := cloner.CloneAtCommit(ctx, fileURL, commit1SHA, dest1); err != nil {
		t.Fatalf("CloneAtCommit(commit1SHA): %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest1, ".git")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected .git directory to be stripped after checkout, stat err=%v", err)
	}
	if _, err := os.Stat(hookSentinel); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("SECURITY VIOLATION: git hook executed during CloneAtCommit")
	}
	gotStarter, err := os.ReadFile(filepath.Join(dest1, "steps", "step-1", "starter", "prompt.md"))
	if err != nil {
		t.Fatalf("read checked-out starter: %v", err)
	}
	if strings.TrimSpace(string(gotStarter)) != "COMMIT_1_STARTER_PROMPT" {
		t.Fatalf("expected commit 1 starter content, got %q", string(gotStarter))
	}

	// 2. End-to-end Manager.ImportWorkshop with real git clone of commit2SHA.
	st, err := store.OpenMemory(t.TempDir())
	if err != nil {
		t.Fatalf("OpenMemory: %v", err)
	}
	defer st.Close()

	const canonicalHTTPS = "https://workshops.example/org/ws-real-git.git"
	mgr, err := NewManager(ManagerConfig{
		Store:        st,
		Gate:         egress.NewGate(st, nil, nil),
		WorkshopsDir: filepath.Join(t.TempDir(), "workshops"),
		GitCloner: &localRewriteCloner{
			execCloner: cloner,
			httpsURL:   canonicalHTTPS,
			fileURL:    fileURL,
		},
	})
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	// Unpinned Git URL refused BEFORE cloning.
	if _, err := mgr.ImportWorkshop(ctx, ImportWorkshopRequest{
		GitURL: canonicalHTTPS + "#main",
	}); !errors.Is(err, ErrUnpinnedGitURL) {
		t.Fatalf("expected ErrUnpinnedGitURL for branch ref, got %v", err)
	}

	// Pinned 40-hex commit2SHA succeeds via real git fetch + checkout + workshop validation!
	ws, err := mgr.ImportWorkshop(ctx, ImportWorkshopRequest{
		GitURL: canonicalHTTPS + "#" + commit2SHA,
	})
	if err != nil {
		t.Fatalf("ImportWorkshop(commit2SHA): %v", err)
	}
	if ws.ID != "ws-real-git" || ws.CommitSHA != commit2SHA || len(ws.Steps) != 1 {
		t.Fatalf("unexpected imported workshop: %+v", ws)
	}
	if got := strings.TrimSpace(string(ws.Steps[0].StarterFiles["prompt.md"])); got != "COMMIT_2_HEAD_STARTER_PROMPT" {
		t.Fatalf("expected commit 2 starter content, got %q", got)
	}
	if ws.Steps[0].StarterVersionID == "" {
		t.Fatalf("expected starter version to be imported into store")
	}

	// 3. Commit containing private/ path MUST be refused by ImportWorkshop even when validly pinned (N-12, D-15).
	writeWorkshopFile(t, repoDir, "steps/step-1/private/credentials.txt", []byte("TOP-SECRET"))
	runTestGit(t, repoDir, "add", ".")
	runTestGit(t, repoDir, "commit", "-q", "-m", "add forbidden private path")
	privateCommitSHA := runTestGit(t, repoDir, "rev-parse", "HEAD")

	_, err = mgr.ImportWorkshop(ctx, ImportWorkshopRequest{
		GitURL: canonicalHTTPS + "#" + privateCommitSHA,
	})
	if !errors.Is(err, ErrPrivatePathRefused) {
		t.Fatalf("expected ErrPrivatePathRefused for workshop containing private/, got %v", err)
	}

	// 4. Commit containing symlink escaping workshop root MUST be refused (N-12).
	_ = os.RemoveAll(filepath.Join(repoDir, "steps", "step-1", "private"))
	if err := os.Symlink("/etc/passwd", filepath.Join(repoDir, "steps", "step-1", "starter", "escape.md")); err != nil {
		t.Fatalf("os.Symlink: %v", err)
	}
	runTestGit(t, repoDir, "add", "-A")
	runTestGit(t, repoDir, "commit", "-q", "-m", "add symlink escape")
	symlinkCommitSHA := runTestGit(t, repoDir, "rev-parse", "HEAD")

	_, err = mgr.ImportWorkshop(ctx, ImportWorkshopRequest{
		GitURL: canonicalHTTPS + "#" + symlinkCommitSHA,
	})
	if !errors.Is(err, ErrPathTraversal) {
		t.Fatalf("expected ErrPathTraversal for symlink-escaping workshop commit, got %v", err)
	}

	// 5. Respect context cancellation cleanly.
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := cloner.CloneAtCommit(cancelCtx, fileURL, commit1SHA, filepath.Join(t.TempDir(), "cancelled")); !errors.Is(err, ErrGitCloneFailed) {
		t.Fatalf("expected ErrGitCloneFailed on cancelled context, got %v", err)
	}

	// 6. Verify timeout default is 30s.
	defaultCloner := NewExecGitCloner()
	if defaultCloner.Timeout != 30*time.Second {
		t.Fatalf("expected default timeout 30s, got %v", defaultCloner.Timeout)
	}
}
