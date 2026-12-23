//go:build !unix

package osx

import "os/exec"

// ConfigureProcessGroup is a no-op fallback on non-Unix platforms (D-08).
func ConfigureProcessGroup(_ *exec.Cmd) {}

// TerminateProcess is a no-op fallback on non-Unix platforms (D-08).
func TerminateProcess(_ int) error { return nil }

// KillProcessGroup is a no-op fallback on non-Unix platforms (D-08).
func KillProcessGroup(_ int) error { return nil }

// BuildPluginRlimitCommand is a no-op fallback on non-Unix platforms (D-08).
func BuildPluginRlimitCommand(_ PluginRlimitConfig, command string, args []string) (string, []string) {
	return command, args
}

// BuildPluginExecCommand returns the command unchanged on non-Unix platforms (D-08).
func BuildPluginExecCommand(_ PluginSandboxConfig, _ bool, command string, args []string) (string, []string) {
	return command, args
}

// BuildPluginSandboxCommand returns the command unchanged on platforms without Seatbelt (D-08).
func BuildPluginSandboxCommand(_ PluginSandboxConfig, command string, args []string) (string, []string) {
	return command, args
}

// BuildPluginSandboxProfile returns empty string on platforms without Seatbelt.
func BuildPluginSandboxProfile(_ PluginSandboxConfig) string { return "" }
