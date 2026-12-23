//go:build unix

package osx

import (
	"fmt"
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

// PluginSandboxConfig describes best-effort OS sandbox bounds for external stdio plugins (D-08, R-03, SEC-01).
type PluginSandboxConfig struct {
	DataDir        string
	InstallDir     string
	StateDir       string
	TempDir        string
	ReadScopes     []string
	WriteScopes    []string
	NetworkAllowed bool
}

// BuildPluginSandboxCommand wraps command+args in macOS `sandbox-exec` (Seatbelt) when available.
// Explicitly denies reading DataDir (protecting session.json, zoorompt.db, blobs/, and sibling
// data-class state folders per SEC-01 / RT-09) while allowing only InstallDir, StateDir, TempDir,
// and declared ReadScopes. Host-side enforcement remains the primary security control per R-03.
func BuildPluginSandboxCommand(cfg PluginSandboxConfig, command string, args []string) (string, []string) {
	if runtime.GOOS != "darwin" {
		return command, args
	}
	sandboxBin, err := exec.LookPath("sandbox-exec")
	if err != nil {
		return command, args
	}
	profile := BuildPluginSandboxProfile(cfg)
	wrapped := append([]string{"-p", profile, command}, args...)
	return sandboxBin, wrapped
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
