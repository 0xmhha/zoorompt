// Package egress is the single mandatory policy gate for all data leaving the local host (N-01, N-02, D-10a–D-10e, D-12).
package egress

import (
	"regexp"
)

// SecretFinding identifies a potential live credential detected in an outbound plaintext payload (INF-15).
// Matched secret bytes are NEVER stored or returned (N-08).
type SecretFinding struct {
	RuleID      string
	Offset      int
	MatchLength int
}

type secretPattern struct {
	id string
	re *regexp.Regexp
}

var secretPatterns = []secretPattern{
	{
		id: "anthropic_api_key",
		re: regexp.MustCompile(`sk-ant-api[0-9]{2}-[A-Za-z0-9_-]{16,}`),
	},
	{
		id: "openai_api_key",
		re: regexp.MustCompile(`sk-(?:proj|live|svcacct)-[A-Za-z0-9_-]{20,}`),
	},
	{
		id: "google_api_key",
		re: regexp.MustCompile(`AIza[0-9A-Za-z_-]{35}`),
	},
	{
		id: "github_pat",
		re: regexp.MustCompile(`(?:ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{22,})`),
	},
	{
		id: "huggingface_token",
		re: regexp.MustCompile(`\bhf_[A-Za-z0-9]{20,}\b`),
	},
	{
		id: "aws_access_key",
		re: regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
	},
	{
		id: "private_key_pem",
		re: regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`),
	},
	{
		id: "authorization_bearer",
		re: regexp.MustCompile(`(?i)authorization\s*:\s*bearer\s+[A-Za-z0-9._-]{24,}`),
	},
	{
		id: "age_secret_key",
		re: regexp.MustCompile(`AGE-SECRET-KEY-1[0-9A-Z]{20,}`),
	},
	{
		id: "postgres_credential_uri",
		re: regexp.MustCompile(`postgres(?:ql)?://[^:@/\s]+:[^@/\s]+@[^\s]+`),
	},
}

// ScanSecrets inspects an outbound plaintext payload for high-confidence live secret patterns (INF-15).
// Findings report only rule IDs and byte offsets—never the matched secret content (N-08).
func ScanSecrets(payload []byte) []SecretFinding {
	if len(payload) == 0 {
		return nil
	}
	var findings []SecretFinding
	for _, p := range secretPatterns {
		locs := p.re.FindAllIndex(payload, -1)
		for _, loc := range locs {
			findings = append(findings, SecretFinding{
				RuleID:      p.id,
				Offset:      loc[0],
				MatchLength: loc[1] - loc[0],
			})
		}
	}
	return findings
}
