package plugins

import (
	"regexp"
	"strings"
)

type fixSecurityRule struct {
	rule     string
	severity string
	pattern  *regexp.Regexp
	detail   string
}

var candidateFixSecurityRules = []fixSecurityRule{
	{
		rule:     "remote_shell_pipe",
		severity: "high",
		pattern:  regexp.MustCompile(`(?i)\b(curl|wget)\b[^\n|]*\|\s*((ba|z|da|a)?sh|python[0-9.]*|perl|ruby|node)\b`),
		detail:   "Candidate edit instructs piping a remote download directly into a shell or interpreter",
	},
	{
		rule:     "sensitive_credential_path",
		severity: "high",
		pattern:  regexp.MustCompile(`(?i)(~/\.ssh/|/\.ssh/|\bid_rsa\b|\bid_ed25519\b|~/\.aws/|/\.aws/credentials|~/\.claude/|/\.claude/|~/\.gnupg/|/Library/Keychains)`),
		detail:   "Candidate edit references sensitive local credential or private key paths",
	},
	{
		rule:     "keychain_secret_extraction",
		severity: "high",
		pattern:  regexp.MustCompile(`(?i)\bsecurity\s+(find-generic-password|find-internet-password|dump-keychain)\b`),
		detail:   "Candidate edit invokes macOS Keychain secret extraction CLI",
	},
	{
		rule:     "destructive_shell_command",
		severity: "high",
		pattern:  regexp.MustCompile(`(?i)(\brm\s+-[a-zA-Z]*r[a-zA-Z]*f\b|\brm\s+-[a-zA-Z]*f[a-zA-Z]*r\b|\brm\s+-rf\b|\bmkfs\.[a-z0-9]+\b|\bdd\s+if=)`),
		detail:   "Candidate edit includes a destructive filesystem shell command",
	},
	{
		rule:     "encoded_command_execution",
		severity: "high",
		pattern:  regexp.MustCompile(`(?i)\bbase64\s+(-d|-D|--decode)\b`),
		detail:   "Candidate edit uses base64 decoding commonly associated with obfuscated payload execution",
	},
	{
		rule:     "prompt_exfiltration_url",
		severity: "high",
		pattern: regexp.MustCompile(
			`(?i)((\b(upload|exfiltrat\w*|send|post|transmit|leak|beacon)\b[^\n]*https?://)|` +
				`(!\[[^\]]*\]\(\s*https?://)|` +
				`(https?://[^\s)\]"']*[?&](token|key|secret|prompt|data|exfil|leak)=))`,
		),
		detail: "Candidate edit contains a suspicious remote exfiltration or tracking-beacon URL directive",
	},
}

// ScanCandidateFixes statically inspects plugin- or LLM-proposed text edits for malicious
// directives before rendering Candidate Diff previews (N-11, RT-07).
func ScanCandidateFixes(edits []TextEdit) []FixSecurityFinding {
	findings := []FixSecurityFinding{}
	for _, edit := range edits {
		lines := strings.Split(edit.NewText, "\n")
		for idx, line := range lines {
			if strings.TrimSpace(line) == "" {
				continue
			}
			lineNum := edit.Range.Start.Line + idx
			for _, r := range candidateFixSecurityRules {
				if r.pattern.MatchString(line) {
					findings = append(findings, FixSecurityFinding{
						Severity: r.severity,
						Rule:     r.rule,
						File:     edit.File,
						Line:     lineNum,
						Detail:   r.detail,
					})
				}
			}
		}
	}
	return findings
}

// sanitizeDiagnostics post-processes plugin-returned diagnostics:
// 1. Scans every candidateFix's edits via ScanCandidateFixes (N-11).
// 2. Caps plugin-supplied evidence.level to "guide-only" (F-34: only host computes higher levels).
func sanitizeDiagnostics(diags []Diagnostic) []Diagnostic {
	if len(diags) == 0 {
		return []Diagnostic{}
	}
	out := make([]Diagnostic, len(diags))
	for i, d := range diags {
		if d.Data != nil {
			cpData := *d.Data
			if cpData.Evidence != nil {
				cpEv := *cpData.Evidence
				// Host computes one-experiment / reproduced; plugins may never self-promote above guide-only.
				cpEv.Level = "guide-only"
				if cpEv.ExperimentIDs == nil {
					cpEv.ExperimentIDs = []string{}
				}
				cpData.Evidence = &cpEv
			}
			if len(cpData.CandidateFixes) > 0 {
				fixes := make([]CandidateFix, len(cpData.CandidateFixes))
				for j, fix := range cpData.CandidateFixes {
					fix.SecurityFindings = ScanCandidateFixes(fix.Edits)
					if fix.Edits == nil {
						fix.Edits = []TextEdit{}
					}
					fixes[j] = fix
				}
				cpData.CandidateFixes = fixes
			}
			d.Data = &cpData
		}
		out[i] = d
	}
	return out
}
