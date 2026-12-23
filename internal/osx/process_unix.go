//go:build unix

package osx

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// ConfigureProcessGroup isolates cmd into its own process group so Cancel / EmergencyStopAll (INF-04)
// can cleanly terminate the entire child tree without leaving orphaned subshells or tools.
func ConfigureProcessGroup(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// TerminateProcess sends SIGTERM to pid for graceful shutdown (N-09 OS abstraction).
func TerminateProcess(pid int) error {
	if pid <= 0 {
		return nil
	}
	err := syscall.Kill(pid, syscall.SIGTERM)
	if err == syscall.ESRCH {
		return nil
	}
	return err
}

// KillProcessGroup sends SIGKILL to the entire process group led by pid (INF-04).
func KillProcessGroup(pid int) error {
	if pid <= 0 {
		return nil
	}
	err := syscall.Kill(-pid, syscall.SIGKILL)
	if err == syscall.ESRCH {
		return nil
	}
	return err
}

// BuildPluginRlimitCommand wraps command+args in a lightweight POSIX `/bin/sh` launcher that sets
// RLIMIT_NOFILE, RLIMIT_FSIZE, and RLIMIT_CPU exclusively inside the child process before calling
// `exec "$@"` (preserving the child PID and passing argv verbatim with zero shell interpolation).
// Parent Go process resource limits are never mutated (F-49, D-17, N-12, 04-plugin-api.md §1).
func BuildPluginRlimitCommand(cfg PluginRlimitConfig, command string, args []string) (string, []string) {
	if cfg.Disabled {
		return command, args
	}
	cfg = cfg.WithDefaults()

	shBin := "/bin/sh"
	if _, err := os.Stat(shBin); err != nil {
		found, lookErr := exec.LookPath("sh")
		if lookErr != nil {
			return command, args
		}
		shBin = found
	}

	var ulimits []string
	if cfg.MaxOpenFiles > 0 {
		nofile := clampToHardRlimit(syscall.RLIMIT_NOFILE, cfg.MaxOpenFiles)
		ulimits = append(ulimits, fmt.Sprintf("ulimit -n %d", nofile))
	}
	if cfg.MaxFileSizeBytes > 0 {
		fsizeBytes := clampToHardRlimit(syscall.RLIMIT_FSIZE, cfg.MaxFileSizeBytes)
		// macOS /bin/sh (GNU bash 3.2) interprets `ulimit -f` in 1024-byte blocks;
		// POSIX /bin/sh on Linux (dash / bash 4+ POSIX mode) uses 512-byte blocks.
		var blockBytes uint64 = 512
		if runtime.GOOS == "darwin" {
			blockBytes = 1024
		}
		blocks := (fsizeBytes + blockBytes - 1) / blockBytes
		if blocks == 0 {
			blocks = 1
		}
		ulimits = append(ulimits, fmt.Sprintf("ulimit -f %d", blocks))
	}
	if cfg.MaxCPUTimeSec > 0 {
		cpuSec := clampToHardRlimit(syscall.RLIMIT_CPU, cfg.MaxCPUTimeSec)
		ulimits = append(ulimits, fmt.Sprintf("ulimit -t %d", cpuSec))
	}
	if len(ulimits) == 0 {
		return command, args
	}

	script := strings.Join(ulimits, "; ") + `; exec "$@"`
	wrapped := make([]string, 0, 4+len(args))
	wrapped = append(wrapped, "-c", script, "zoorompt-rlimit", command)
	wrapped = append(wrapped, args...)
	return shBin, wrapped
}

// BuildPluginExecCommand applies POSIX rlimits (defaulting to DefaultPluginRlimitConfig when
// cfg.Rlimits is nil) and, unless disableSandbox is true, wraps execution with macOS `sandbox-exec`.
// Even when OS Seatbelt sandboxing is disabled (e.g., on Linux or nested sandboxes), POSIX rlimits
// remain enforced unless cfg.Rlimits.Disabled is explicitly set (F-49, D-17, N-12).
func BuildPluginExecCommand(cfg PluginSandboxConfig, disableSandbox bool, command string, args []string) (string, []string) {
	rlimits := DefaultPluginRlimitConfig()
	if cfg.Rlimits != nil {
		rlimits = *cfg.Rlimits
	}
	execCmd, execArgs := BuildPluginRlimitCommand(rlimits, command, args)
	if disableSandbox {
		return execCmd, execArgs
	}
	// Strip Rlimits on the inner config so BuildPluginSandboxCommand does not double-wrap.
	sandboxOnly := cfg
	sandboxOnly.Rlimits = nil
	return BuildPluginSandboxCommand(sandboxOnly, execCmd, execArgs)
}

// BuildPluginSandboxCommand wraps command+args in macOS `sandbox-exec` (Seatbelt) when available.
// If cfg.Rlimits is non-nil and enabled, POSIX rlimits are also enforced inside the sandboxed child.
// Explicitly denies reading DataDir (protecting session.json, zoorompt.db, blobs/, and sibling
// data-class state folders per SEC-01 / RT-09) while allowing only InstallDir, StateDir, TempDir,
// and declared ReadScopes. Host-side enforcement remains the primary security control per R-03.
func BuildPluginSandboxCommand(cfg PluginSandboxConfig, command string, args []string) (string, []string) {
	execCmd, execArgs := command, args
	if cfg.Rlimits != nil && !cfg.Rlimits.Disabled {
		execCmd, execArgs = BuildPluginRlimitCommand(*cfg.Rlimits, execCmd, execArgs)
	}
	if runtime.GOOS != "darwin" {
		return execCmd, execArgs
	}
	sandboxBin, err := exec.LookPath("sandbox-exec")
	if err != nil {
		return execCmd, execArgs
	}
	profile := BuildPluginSandboxProfile(cfg)
	wrapped := append([]string{"-p", profile, execCmd}, execArgs...)
	return sandboxBin, wrapped
}

func clampToHardRlimit(resource int, target uint64) uint64 {
	var cur syscall.Rlimit
	if err := syscall.Getrlimit(resource, &cur); err != nil {
		return target
	}
	// Avoid comparing directly with syscall.RLIM_INFINITY because it is untyped -1 on Linux
	// and 0x7fffffffffffffff on Darwin; any finite hard cap is strictly below MaxInt64.
	const finiteCeiling uint64 = (1 << 63) - 1
	if cur.Max > 0 && cur.Max < finiteCeiling && target > cur.Max {
		return cur.Max
	}
	return target
}

// BuildPluginSandboxProfile renders the Seatbelt S-expression profile for testing and execution (SEC-01).
func BuildPluginSandboxProfile(cfg PluginSandboxConfig) string {
	var sb strings.Builder
	sb.WriteString("(version 1)\n(allow default)\n")
	if !cfg.NetworkAllowed {
		sb.WriteString("(deny network*)\n")
	}
	// Deny reading sensitive user credential directories.
	sb.WriteString("(deny file-read* (regex #\"^/Users/[^/]+/\\.(ssh|aws|gnupg|claude)\"))\n")
	sb.WriteString("(deny file-read* (regex #\"^/Users/[^/]+/Library/Keychains\"))\n")

	// SEC-01: Deny reading the entire zoorompt DataDir (session.json, zoorompt.db, blobs/*,
	// runs/*, sibling state/<other_data_class>/*), then carve out ONLY this plugin's own
	// install directory, active data-class state directory, temp directory, and granted read scopes.
	for _, p := range canonicalPathVariants(cfg.DataDir) {
		sb.WriteString(fmt.Sprintf("(deny file-read* (subpath %q))\n", p))
	}
	allowRead := append([]string{cfg.InstallDir, cfg.StateDir, cfg.TempDir}, cfg.ReadScopes...)
	for _, dir := range allowRead {
		for _, p := range canonicalPathVariants(dir) {
			sb.WriteString(fmt.Sprintf("(allow file-read* (subpath %q))\n", p))
		}
	}

	// Restrict file writes strictly to active data-class state dir, temp dir, and granted write scopes.
	sb.WriteString("(deny file-write*)\n")
	allowWrite := append([]string{cfg.StateDir, cfg.TempDir, "/dev/null"}, cfg.WriteScopes...)
	for _, dir := range allowWrite {
		for _, p := range canonicalPathVariants(dir) {
			sb.WriteString(fmt.Sprintf("(allow file-write* (subpath %q))\n", p))
		}
	}
	return sb.String()
}

func canonicalPathVariants(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return []string{trimmed}
	}
	resolved, err := resolveCanonicalPath(abs)
	if err != nil || resolved == abs {
		return []string{abs}
	}
	return []string{abs, resolved}
}
