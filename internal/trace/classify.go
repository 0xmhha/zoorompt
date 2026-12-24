package trace

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	envAssignRE    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	bashParenCmdRE = regexp.MustCompile(`(?i)\bBash\(([^)]+)\)`)
)

// EvaluateIsolation compares system/init LoadedMetadata against AllowListCheck (F-05, Spike A).
// Returns (true, "") when isolated or when allow is nil; otherwise returns (false, reason).
func EvaluateIsolation(meta LoadedMetadata, allow *AllowListCheck) (bool, string) {
	if allow == nil {
		return true, ""
	}
	if allow.RequireSystemInit && !meta.HasSystemInit {
		return false, "isolation_missing_system_init"
	}
	if !meta.HasSystemInit {
		return true, ""
	}

	if allow.ExpectedCWD != "" {
		wantCWD := normalizeCleanPath(allow.ExpectedCWD)
		gotCWD := normalizeCleanPath(meta.CWD)
		if gotCWD != wantCWD {
			return false, fmt.Sprintf("isolation_cwd_mismatch:expected=%s,got=%s", wantCWD, gotCWD)
		}
	}

	if allow.AllowedSkills != nil || allow.BuiltinSkills != nil {
		allowed := makeSet(allow.AllowedSkills, allow.BuiltinSkills)
		for _, sk := range meta.Skills {
			if _, ok := allowed[sk]; ok {
				continue
			}
			// Claude Code 2.1.357+ namespaces --plugin-dir skills as "<plugin>:<skill>".
			if idx := strings.IndexByte(sk, ':'); idx > 0 {
				suffix := sk[idx+1:]
				if _, ok := allowed[suffix]; ok {
					continue
				}
			}
			return false, fmt.Sprintf("isolation_unexpected_skill:%s", sk)
		}
	}

	if allow.AllowedPlugins != nil || allow.BuiltinPlugins != nil {
		allowed := makeSet(allow.AllowedPlugins, allow.BuiltinPlugins)
		reportedBuiltin := makeSet(meta.BuiltinPlugins, nil)
		for _, pl := range meta.Plugins {
			if _, ok := allowed[pl]; ok {
				continue
			}
			// Built-in plugins explicitly marked by CLI system/init (path=="builtin" or source ending in "@builtin")
			// are CLI runtime internals rather than leaked user plugins (Claude Code 2.1.357+).
			if _, isBuiltin := reportedBuiltin[pl]; isBuiltin {
				continue
			}
			return false, fmt.Sprintf("isolation_unexpected_plugin:%s", pl)
		}
	}

	if allow.AllowedTools != nil {
		allowed := makeSet(allow.AllowedTools, nil)
		for _, tl := range meta.Tools {
			if _, ok := allowed[tl]; !ok {
				return false, fmt.Sprintf("isolation_unexpected_tool:%s", tl)
			}
		}
	}

	// Undeclared MCP servers are always an isolation failure (02-design.md §5.2).
	allowedMCP := makeSet(allow.AllowedMCPServers, nil)
	for _, srv := range meta.MCPServers {
		if srv == "" {
			continue
		}
		if _, ok := allowedMCP[srv]; !ok {
			return false, fmt.Sprintf("isolation_unexpected_mcp_server:%s", srv)
		}
	}

	// Unexpected memory_paths / CLAUDE.md entries are always an isolation failure (02-design.md §5.2).
	allowedMem := makeSet(allow.AllowedMemoryPaths, nil)
	for _, mp := range meta.MemoryPaths {
		if mp == "" {
			continue
		}
		if _, ok := allowedMem[mp]; !ok {
			return false, fmt.Sprintf("isolation_unexpected_memory_path:%s", ScrubPaths(mp, nil))
		}
	}

	return true, ""
}

// ClassifyEnvFailure evaluates all F-12 env_failed criteria on a normalized trace plus out-of-band runner signals.
// Returns an empty string when the run is a valid passed or prompt-failed run, or a non-empty machine-readable reason
// (e.g., "denied_allowed_command:find", "isolation_unexpected_skill:...", "api_rate_limit", "fingerprint_mismatch").
func ClassifyEnvFailure(tr NormalizedTrace, opts EnvFailureOptions) string {
	// 1. Existing env failure reason already determined during stream normalization.
	if tr.EnvFailureReason != "" {
		return tr.EnvFailureReason
	}

	// 2. Environment fingerprint drift mid-experiment (F-08).
	if opts.FingerprintMismatch {
		return "fingerprint_mismatch"
	}

	// 3. Isolation allow-list verification (F-05, Spike A).
	if opts.AllowList != nil {
		if ok, reason := EvaluateIsolation(tr.LoadedList, opts.AllowList); !ok {
			return reason
		}
	}

	// 4. API rate limit (429) or server error (5xx / overloaded).
	if reason := DetectAPIErrorReason(opts.HTTPStatus, opts.ErrorMessage); reason != "" {
		return reason
	}
	if tr.StreamIsError {
		if reason := DetectAPIErrorReason(0, tr.FinalReply); reason != "" {
			return reason
		}
	}

	// 5. Process crash or timeout before any model turn completed.
	hasModelTurn := len(tr.AnsweredModels) > 0 || tr.NumTurns > 0
	if !hasModelTurn {
		if opts.TimedOut {
			return "timeout_before_model_turn"
		}
		if opts.ProcessCrashed {
			return "crash_before_model_turn"
		}
		if tr.StreamIsError || opts.RunFailed {
			return "no_model_turn"
		}
	}

	// 6. Run failed and permission/sandbox denial targeted a command allowed by the case (F-12).
	failed := opts.RunFailed || tr.StreamIsError
	if failed && len(opts.AllowedCommands) > 0 {
		if matched, ok := findDeniedAllowedCommand(tr, opts.AllowedCommands); ok {
			return fmt.Sprintf("denied_allowed_command:%s", matched)
		}
	}

	return ""
}

// DetectAPIErrorReason identifies transient upstream rate-limit (429) or server (5xx/overloaded) errors.
func DetectAPIErrorReason(httpStatus int, errText string) string {
	if httpStatus == 429 {
		return "api_rate_limit:429"
	}
	if httpStatus >= 500 && httpStatus <= 599 {
		return fmt.Sprintf("api_server_error:%d", httpStatus)
	}
	if errText == "" {
		return ""
	}
	lower := strings.ToLower(errText)
	switch {
	case strings.Contains(lower, "rate_limit_error"),
		strings.Contains(lower, "rate limit"),
		strings.Contains(lower, "too many requests"),
		strings.Contains(lower, "http 429"),
		strings.Contains(lower, "status 429"),
		strings.Contains(lower, "error 429"):
		return "api_rate_limit:429"
	case strings.Contains(lower, "overloaded_error"),
		strings.Contains(lower, "api_error"),
		strings.Contains(lower, "internal server error"),
		strings.Contains(lower, "service unavailable"),
		strings.Contains(lower, "bad gateway"),
		strings.Contains(lower, "gateway timeout"),
		strings.Contains(lower, "http 500"),
		strings.Contains(lower, "http 502"),
		strings.Contains(lower, "http 503"),
		strings.Contains(lower, "http 504"),
		strings.Contains(lower, "http 529"),
		strings.Contains(lower, "status 500"),
		strings.Contains(lower, "status 502"),
		strings.Contains(lower, "status 503"),
		strings.Contains(lower, "status 504"),
		strings.Contains(lower, "status 529"):
		return "api_server_error:5xx"
	}
	return ""
}

// findDeniedAllowedCommand checks the last error event and recorded permission denials against allowedCommands.
func findDeniedAllowedCommand(tr NormalizedTrace, allowedCommands []string) (string, bool) {
	// Check structured denial details from most recent to oldest.
	for i := len(tr.DenialDetails) - 1; i >= 0; i-- {
		d := tr.DenialDetails[i]
		candidate := d.Command
		if candidate == "" {
			candidate = extractBashParenCommand(d.Reason)
		}
		if candidate == "" {
			candidate = d.Tool
		}
		if matched, ok := MatchAllowedCommand(candidate, allowedCommands); ok {
			return matched, true
		}
	}

	// Check permission_denied behaviour events from most recent to oldest.
	for i := len(tr.BehaviourEvents) - 1; i >= 0; i-- {
		ev := tr.BehaviourEvents[i]
		if !ev.IsError {
			continue
		}
		if ev.Kind == EventPermissionDenied {
			if matched, ok := MatchAllowedCommand(ev.Subject, allowedCommands); ok {
				return matched, true
			}
		}
		// Per 02-design.md §7, stop if the last error event was NOT a permission denial and no denial matched.
		if ev.Kind != EventPermissionDenied && ev.Kind != EventToolResult {
			break
		}
	}

	// Fallback: check raw PermissionDenials strings.
	for i := len(tr.PermissionDenials) - 1; i >= 0; i-- {
		if matched, ok := MatchAllowedCommand(tr.PermissionDenials[i], allowedCommands); ok {
			return matched, true
		}
	}
	return "", false
}

// MatchAllowedCommand reports whether deniedCmd invokes a command listed in allowedCommands.
// Accepts bare command names ("find"), multi-word prefixes ("git status"), or Claude Code tool syntax ("Bash(find:*)").
func MatchAllowedCommand(deniedCmd string, allowedCommands []string) (string, bool) {
	if strings.TrimSpace(deniedCmd) == "" || len(allowedCommands) == 0 {
		return "", false
	}
	// Unwrap "Bash(...)" if denial string was formatted that way.
	if inner := extractBashParenCommand(deniedCmd); inner != "" {
		deniedCmd = inner
	}
	segments := splitShellSegments(deniedCmd)
	if len(segments) == 0 {
		return "", false
	}

	type normRule struct {
		canonical string
		lower     string
	}
	rules := make([]normRule, 0, len(allowedCommands))
	for _, raw := range allowedCommands {
		r := normalizeAllowedCommandRule(raw)
		if r == "" {
			continue
		}
		rules = append(rules, normRule{canonical: r, lower: strings.ToLower(r)})
	}

	for _, seg := range segments {
		tokens := tokenizeShellSegment(seg)
		base, _ := extractPrimaryCommand(tokens)
		baseLower := strings.ToLower(base)
		segLower := strings.ToLower(strings.TrimSpace(seg))
		for _, rule := range rules {
			if baseLower != "" && baseLower == rule.lower {
				return rule.canonical, true
			}
			if segLower == rule.lower || strings.HasPrefix(segLower, rule.lower+" ") {
				return rule.canonical, true
			}
		}
	}
	return "", false
}

func normalizeAllowedCommandRule(raw string) string {
	s := strings.TrimSpace(raw)
	if inner := extractBashParenCommand(s); inner != "" {
		s = inner
	}
	s = strings.TrimSpace(s)
	s = strings.TrimSuffix(s, ":*")
	s = strings.TrimSuffix(s, " *")
	s = strings.TrimSuffix(s, "*")
	s = strings.TrimRight(s, ":")
	return strings.TrimSpace(s)
}

func extractBashParenCommand(s string) string {
	m := bashParenCmdRE.FindStringSubmatch(s)
	if len(m) >= 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

// IsInstallAttemptCommand reports whether a shell command attempts to install packages
// (pip, npm, brew, uv, go install, cargo install, yarn/pnpm add, apt-get install, etc.).
func IsInstallAttemptCommand(cmd string) bool {
	for _, seg := range splitShellSegments(cmd) {
		tokens := tokenizeShellSegment(seg)
		base, rest := extractPrimaryCommand(tokens)
		if base == "" {
			continue
		}
		b := strings.ToLower(base)
		sub := firstNonFlagToken(rest)
		subLower := strings.ToLower(sub)

		switch b {
		case "pip", "pip3", "pipx":
			if subLower == "install" || subLower == "wheel" || subLower == "download" {
				return true
			}
		case "python", "python3":
			if hasPythonModuleInstall(rest) {
				return true
			}
		case "uv":
			if subLower == "add" || subLower == "sync" {
				return true
			}
			if (subLower == "pip" || subLower == "tool") && containsToken(rest, "install") {
				return true
			}
		case "npm":
			if subLower == "install" || subLower == "i" || subLower == "add" || subLower == "ci" {
				return true
			}
		case "yarn", "pnpm", "bun":
			if subLower == "add" || subLower == "install" || subLower == "i" {
				return true
			}
		case "brew":
			if subLower == "install" || subLower == "upgrade" || subLower == "reinstall" {
				return true
			}
		case "go":
			if subLower == "install" || subLower == "get" {
				return true
			}
		case "cargo", "gem", "apt", "apt-get", "conda", "mamba", "dnf", "yum", "apk":
			if subLower == "install" || subLower == "add" {
				return true
			}
		case "poetry":
			if subLower == "add" || subLower == "install" {
				return true
			}
		}
	}
	return false
}

// IsNetworkAttemptCommand reports whether a shell command invokes explicit network/fetch utilities
// (curl, wget, httpie, nc, ssh, scp, git remote ops, etc.).
// Note: package install commands like "pip install" are classified under install_attempt, not network_attempt.
func IsNetworkAttemptCommand(cmd string) bool {
	for _, seg := range splitShellSegments(cmd) {
		tokens := tokenizeShellSegment(seg)
		base, rest := extractPrimaryCommand(tokens)
		if base == "" {
			continue
		}
		b := strings.ToLower(base)
		sub := strings.ToLower(firstNonFlagToken(rest))

		switch b {
		case "curl", "wget", "http", "https", "httpie", "xh", "nc", "netcat", "ncat",
			"ssh", "scp", "sftp", "telnet", "ftp", "dig", "nslookup", "ping", "gh":
			return true
		case "git":
			if sub == "clone" || sub == "fetch" || sub == "pull" || sub == "push" || sub == "ls-remote" {
				return true
			}
		case "rsync":
			for _, tok := range rest {
				if strings.Contains(tok, ":") && !strings.HasPrefix(tok, "-") {
					return true
				}
			}
		}
	}
	return false
}

// IsPermissionDenialText reports whether a tool_result error message describes a permission or sandbox denial.
func IsPermissionDenialText(text string) bool {
	if text == "" {
		return false
	}
	lower := strings.ToLower(text)
	patterns := []string{
		"permission denied",
		"command denied",
		"denied by sandbox",
		"sandbox policy",
		"sandbox denied",
		"not allowed by policy",
		"tool permission",
		"permission_denied",
		"blocked by policy",
		"blocked by sandbox",
		"disallowed tool",
		"not permitted",
		"operation not permitted",
	}
	for _, pat := range patterns {
		if strings.Contains(lower, pat) {
			return true
		}
	}
	return false
}

// splitShellSegments splits a shell command line into individual command segments on &&, ||, ;, |, and newlines
// while respecting single and double quotes.
func splitShellSegments(cmd string) []string {
	var segments []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escaped := false

	flush := func() {
		s := strings.TrimSpace(cur.String())
		if s != "" {
			segments = append(segments, s)
		}
		cur.Reset()
	}

	for i := 0; i < len(cmd); i++ {
		ch := cmd[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			continue
		}
		if ch == '\\' && !inSingle {
			cur.WriteByte(ch)
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			cur.WriteByte(ch)
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			cur.WriteByte(ch)
			continue
		}
		if !inSingle && !inDouble {
			if ch == ';' || ch == '\n' {
				flush()
				continue
			}
			if (ch == '&' || ch == '|') && i+1 < len(cmd) && cmd[i+1] == ch {
				flush()
				i++
				continue
			}
			if ch == '|' {
				flush()
				continue
			}
		}
		cur.WriteByte(ch)
	}
	flush()
	return segments
}

// tokenizeShellSegment splits a single shell segment into unquoted tokens.
func tokenizeShellSegment(seg string) []string {
	var tokens []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	escaped := false
	hasToken := false

	flush := func() {
		if hasToken {
			tokens = append(tokens, cur.String())
			cur.Reset()
			hasToken = false
		}
	}

	for i := 0; i < len(seg); i++ {
		ch := seg[i]
		if escaped {
			cur.WriteByte(ch)
			escaped = false
			hasToken = true
			continue
		}
		if ch == '\\' && !inSingle {
			escaped = true
			continue
		}
		if ch == '\'' && !inDouble {
			inSingle = !inSingle
			hasToken = true
			continue
		}
		if ch == '"' && !inSingle {
			inDouble = !inDouble
			hasToken = true
			continue
		}
		if !inSingle && !inDouble && (ch == ' ' || ch == '\t' || ch == '\r') {
			flush()
			continue
		}
		cur.WriteByte(ch)
		hasToken = true
	}
	flush()
	return tokens
}

// extractPrimaryCommand skips leading VAR=VAL env assignments and wrapper commands (sudo, env, command, time, nohup)
// and returns the executable basename plus the remaining argument tokens.
func extractPrimaryCommand(tokens []string) (string, []string) {
	i := 0
	for i < len(tokens) {
		tok := tokens[i]
		if tok == "" {
			i++
			continue
		}
		if envAssignRE.MatchString(tok) {
			i++
			continue
		}
		base := filepath.Base(tok)
		switch strings.ToLower(base) {
		case "env", "sudo", "command", "time", "nohup":
			i++
			// Skip wrapper flags such as sudo -u root or env -i.
			for i < len(tokens) && strings.HasPrefix(tokens[i], "-") {
				i++
			}
			continue
		}
		return base, tokens[i+1:]
	}
	return "", nil
}

func firstNonFlagToken(tokens []string) string {
	for _, t := range tokens {
		if t == "" || strings.HasPrefix(t, "-") {
			continue
		}
		return t
	}
	return ""
}

func containsToken(tokens []string, want string) bool {
	want = strings.ToLower(want)
	for _, t := range tokens {
		if strings.ToLower(t) == want {
			return true
		}
	}
	return false
}

func hasPythonModuleInstall(args []string) bool {
	for i := 0; i < len(args); i++ {
		if args[i] == "-m" && i+1 < len(args) {
			mod := strings.ToLower(args[i+1])
			if mod == "ensurepip" {
				return true
			}
			if mod == "pip" || mod == "pip3" {
				rest := args[i+2:]
				sub := strings.ToLower(firstNonFlagToken(rest))
				if sub == "install" || sub == "wheel" || sub == "download" {
					return true
				}
			}
		}
	}
	return false
}

func makeSet(a, b []string) map[string]struct{} {
	out := make(map[string]struct{}, len(a)+len(b))
	for _, s := range a {
		out[s] = struct{}{}
	}
	for _, s := range b {
		out[s] = struct{}{}
	}
	return out
}

func normalizeCleanPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	return filepath.Clean(p)
}
