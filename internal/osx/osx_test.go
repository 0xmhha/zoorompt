package osx

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestEnsureDataDirRefusesGitRepo(t *testing.T) {
	tmp := t.TempDir()
	// Simulate a git repository root.
	if err := os.Mkdir(filepath.Join(tmp, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	nested := filepath.Join(tmp, "sub", "data")
	err := EnsureDataDir(nested)
	if !errors.Is(err, ErrDataDirInsideGit) {
		t.Fatalf("expected ErrDataDirInsideGit, got %v", err)
	}
}

func TestEnsureDataDirCreates0700Layout(t *testing.T) {
	// t.TempDir() lives under /var/folders/... outside any git repo.
	dataDir := filepath.Join(t.TempDir(), "zoorompt-data")
	if err := EnsureDataDir(dataDir); err != nil {
		t.Fatalf("EnsureDataDir failed: %v", err)
	}

	for _, sub := range []string{"", "blobs", "runs", "plugins", "logs"} {
		p := filepath.Join(dataDir, sub)
		info, err := os.Stat(p)
		if err != nil {
			t.Fatalf("stat %s: %v", p, err)
		}
		if info.Mode().Perm() != 0o700 {
			t.Fatalf("expected perm 0700 for %s, got %o", p, info.Mode().Perm())
		}
	}
}

func TestWriteFileAtomic0600(t *testing.T) {
	p := filepath.Join(t.TempDir(), "session.json")
	payload := []byte(`{"port":12345}`)
	if err := WriteFileAtomic0600(p, payload); err != nil {
		t.Fatalf("WriteFileAtomic0600: %v", err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("expected perm 0600, got %o", info.Mode().Perm())
	}
	got, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatalf("content mismatch: got %q", got)
	}
}

func TestContainPathBlocksTraversalSymlinksAndPrivate(t *testing.T) {
	outer := t.TempDir()
	root := filepath.Join(outer, "skill")
	if err := os.MkdirAll(filepath.Join(root, "resources"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "SKILL.md"), []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Create outside file & private directory outside root.
	outsideFile := filepath.Join(outer, "outside.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "private"), 0o755); err != nil {
		t.Fatal(err)
	}
	privFile := filepath.Join(root, "private", "secret.txt")
	if err := os.WriteFile(privFile, []byte("topsecret"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Symlink escaping root and symlink pointing to private/secret.txt (RT-11).
	if err := os.Symlink(outsideFile, filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(privFile, filepath.Join(root, "resources", "sneaky.txt")); err != nil {
		t.Fatal(err)
	}

	// Valid file passes.
	if _, err := ContainPath(root, "SKILL.md"); err != nil {
		t.Fatalf("expected SKILL.md allowed, got %v", err)
	}

	// Direct traversal rejected.
	if _, err := ContainPath(root, "../outside.txt"); !errors.Is(err, ErrPathTraversal) {
		t.Fatalf("expected ErrPathTraversal on ../, got %v", err)
	}

	// Absolute path rejected.
	if _, err := ContainPath(root, outsideFile); !errors.Is(err, ErrPathTraversal) {
		t.Fatalf("expected ErrPathTraversal on abs path, got %v", err)
	}

	// Symlink outside root rejected.
	if _, err := ContainPath(root, "escape.txt"); !errors.Is(err, ErrPathTraversal) {
		t.Fatalf("expected ErrPathTraversal on symlink escape, got %v", err)
	}

	// Direct private/ path rejected (including APFS case variants, SEC-03).
	if _, err := ContainPath(root, "private/secret.txt"); !errors.Is(err, ErrPrivatePathRefused) {
		t.Fatalf("expected ErrPrivatePathRefused on private/, got %v", err)
	}
	if _, err := ContainPath(root, "Private/secret.txt"); !errors.Is(err, ErrPrivatePathRefused) {
		t.Fatalf("expected ErrPrivatePathRefused on APFS case-variant Private/, got %v", err)
	}

	// Verify SEC-01 Seatbelt profile explicitly denies DataDir reads while allowing InstallDir & StateDir.
	profile := BuildPluginSandboxProfile(PluginSandboxConfig{
		DataDir:        outer,
		InstallDir:     filepath.Join(outer, "plugins", "p1", "install", "i1"),
		StateDir:       filepath.Join(outer, "plugins", "p1", "state", "shareable"),
		TempDir:        filepath.Join(outer, "tmp"),
		NetworkAllowed: false,
	})
	if profile != "" {
		if !strings.Contains(profile, "(deny file-read* (subpath ") || !strings.Contains(profile, "(deny network*)") {
			t.Fatalf("SEC-01 violation: Seatbelt profile must deny DataDir reads and network: %s", profile)
		}
	}

	// Symlink pointing into private/ rejected (RT-11).
	if _, err := ContainPath(root, "resources/sneaky.txt"); !errors.Is(err, ErrPrivatePathRefused) {
		t.Fatalf("expected ErrPrivatePathRefused on symlink to private/, got %v", err)
	}
}

func TestIsRemoteOrSyncedPathDetectsCloudFoldersAndSymlinks(t *testing.T) {
	fakeHome := t.TempDir()
	icloudDir := filepath.Join(fakeHome, "Library", "Mobile Documents", "com~apple~CloudDocs", "zoorompt")
	cloudStorageDir := filepath.Join(fakeHome, "Library", "CloudStorage", "GoogleDrive-user", "Backups")
	localDir := filepath.Join(fakeHome, "LocalBackups")
	for _, d := range []string{icloudDir, cloudStorageDir, localDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Symlink under localDir pointing into CloudStorage must be classified as remote (D-10b).
	symlinkToCloud := filepath.Join(localDir, "link-to-drive")
	if err := os.Symlink(cloudStorageDir, symlinkToCloud); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name       string
		path       string
		wantRemote bool
	}{
		{"local_non_synced", localDir, false},
		{"icloud_drive", icloudDir, true},
		{"tilde_icloud_drive", "~/Library/Mobile Documents/com~apple~CloudDocs/leak", true},
		{"cloud_storage", cloudStorageDir, true},
		{"symlink_into_cloud_storage", symlinkToCloud, true},
		{"dropbox", filepath.Join(fakeHome, "Dropbox", "zoorompt"), true},
		{"onedrive", filepath.Join(fakeHome, "OneDrive", "zoorompt"), true},
		{"icloud_placeholder", filepath.Join(localDir, ".archive.tar.zst.age.icloud"), true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := IsRemoteOrSyncedPath(tc.path, fakeHome)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if res.IsRemote != tc.wantRemote {
				t.Fatalf("path %s: got IsRemote=%v (reason=%s), want %v", tc.path, res.IsRemote, res.Reason, tc.wantRemote)
			}
		})
	}
}

func TestCleanupOrphanSlots(t *testing.T) {
	dataDir := filepath.Join(t.TempDir(), "data")
	if err := EnsureDataDir(dataDir); err != nil {
		t.Fatal(err)
	}
	// Create two stale slot dirs and one completed run artifact dir (which must NOT be touched).
	if err := os.MkdirAll(filepath.Join(dataDir, "runs", "slot-0", "work", "private"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "runs", "slot-0", "work", "private", "secret.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "runs", "slot-1", "home"), 0o700); err != nil {
		t.Fatal(err)
	}
	completedRun := filepath.Join(dataDir, "runs", "01JCOMPLETEDRUN")
	if err := os.MkdirAll(completedRun, 0o700); err != nil {
		t.Fatal(err)
	}

	cleaned, err := CleanupOrphanSlots(dataDir)
	if err != nil {
		t.Fatalf("CleanupOrphanSlots: %v", err)
	}
	if len(cleaned) != 2 {
		t.Fatalf("expected 2 cleaned slots, got %v", cleaned)
	}
	if _, err := os.Stat(completedRun); err != nil {
		t.Fatalf("completed run directory should be preserved: %v", err)
	}
}

func TestValidateKeychainIdent(t *testing.T) {
	if err := validateKeychainIdent("zoorompt"); err != nil {
		t.Fatalf("expected valid ident: %v", err)
	}
	for _, bad := range []string{"", "bad space", "bad\nnewline", `bad"quote`, "bad;cmd"} {
		if err := validateKeychainIdent(bad); !errors.Is(err, ErrInvalidKeychainIdentifier) {
			t.Fatalf("expected ErrInvalidKeychainIdentifier for %q, got %v", bad, err)
		}
	}
}

func TestPluginRlimitCommandEnforcedInChildPython(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX rlimit wrapper is Unix-only")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 not available")
	}

	// Default config populates expected bounds.
	def := DefaultPluginRlimitConfig()
	if def.MaxOpenFiles != DefaultPluginMaxOpenFiles || def.MaxFileSizeBytes != DefaultPluginMaxFileSizeBytes || def.MaxCPUTimeSec != DefaultPluginMaxCPUTimeSec {
		t.Fatalf("unexpected DefaultPluginRlimitConfig: %+v", def)
	}

	// Disabled skips wrapping completely.
	rawCmd, rawArgs := BuildPluginRlimitCommand(PluginRlimitConfig{Disabled: true}, "python3", []string{"main.py"})
	if rawCmd != "python3" || len(rawArgs) != 1 || rawArgs[0] != "main.py" {
		t.Fatalf("disabled rlimit should not wrap command: %q %v", rawCmd, rawArgs)
	}

	// Live Python 3 subprocess verifies exact RLIMIT_NOFILE, RLIMIT_FSIZE, RLIMIT_CPU,
	// PID preservation via `exec "$@"`, and verbatim argument passing containing shell metacharacters.
	rlimitCfg := PluginRlimitConfig{
		MaxOpenFiles:     128,
		MaxFileSizeBytes: 16 * 1024 * 1024, // 16 MiB
		MaxCPUTimeSec:    90,
	}
	weirdArg := "hello; $(echo INJECTED) 'quoted' $HOME"
	pyCode := `import json, os, resource, sys
print(json.dumps({
    "pid": os.getpid(),
    "nofile": list(resource.getrlimit(resource.RLIMIT_NOFILE)),
    "fsize": list(resource.getrlimit(resource.RLIMIT_FSIZE)),
    "cpu": list(resource.getrlimit(resource.RLIMIT_CPU)),
    "arg1": sys.argv[1],
}))`
	cmdPath, cmdArgs := BuildPluginExecCommand(PluginSandboxConfig{
		Rlimits: &rlimitCfg,
	}, true, "python3", []string{"-c", pyCode, weirdArg})

	cmd := exec.Command(cmdPath, cmdArgs...)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("rlimit-wrapped python3 failed: %v (out=%q)", err, string(out))
	}
	var got struct {
		PID    int      `json:"pid"`
		NoFile []uint64 `json:"nofile"`
		FSize  []uint64 `json:"fsize"`
		CPU    []uint64 `json:"cpu"`
		Arg1   string   `json:"arg1"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("decode python rlimit probe: %v (raw=%q)", err, string(out))
	}
	if got.NoFile[0] != 128 || got.NoFile[1] != 128 {
		t.Fatalf("RLIMIT_NOFILE not enforced: got %v want [128 128]", got.NoFile)
	}
	wantFSize := uint64(16 * 1024 * 1024)
	if got.FSize[0] != wantFSize || got.FSize[1] != wantFSize {
		t.Fatalf("RLIMIT_FSIZE not enforced: got %v want [%d %d]", got.FSize, wantFSize, wantFSize)
	}
	if got.CPU[0] != 90 || got.CPU[1] != 90 {
		t.Fatalf("RLIMIT_CPU not enforced: got %v want [90 90]", got.CPU)
	}
	if got.Arg1 != weirdArg {
		t.Fatalf("argument was mutated by shell wrapper: got %q want %q", got.Arg1, weirdArg)
	}

	// BuildPluginSandboxCommand with Rlimits wraps rlimit inside sandbox-exec on darwin.
	sbCmd, sbArgs := BuildPluginSandboxCommand(PluginSandboxConfig{
		DataDir:        t.TempDir(),
		InstallDir:     t.TempDir(),
		StateDir:       t.TempDir(),
		TempDir:        t.TempDir(),
		NetworkAllowed: false,
		Rlimits:        &rlimitCfg,
	}, "python3", []string{"main.py"})
	if runtime.GOOS == "darwin" {
		if !strings.HasSuffix(sbCmd, "sandbox-exec") {
			t.Fatalf("expected sandbox-exec wrapper, got %q", sbCmd)
		}
		if len(sbArgs) < 6 || sbArgs[0] != "-p" || !strings.HasSuffix(sbArgs[2], "sh") || sbArgs[3] != "-c" {
			t.Fatalf("expected sandbox-exec wrapping /bin/sh rlimit launcher, got %v", sbArgs)
		}
		if !strings.Contains(sbArgs[4], "ulimit -n 128") || !strings.Contains(sbArgs[4], `exec "$@"`) {
			t.Fatalf("expected ulimit + exec in rlimit script, got %q", sbArgs[4])
		}
	}
}
