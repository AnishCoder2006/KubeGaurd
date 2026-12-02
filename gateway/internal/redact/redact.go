// Package redact removes secret-looking values from tool output before it reaches the agent, and
// caps how much output one call can return.
//
// Redaction is a safety net, not the wall: agent-sa can't read Secrets and the policy denies Secret
// access. It catches secrets that leak through other paths (env values in a pod spec, a token
// printed to a log, a key pasted into a ConfigMap).
package redact

import (
	"fmt"
	"regexp"
)

const Mask = "[REDACTED]"

// Each rule keeps its prefix group (1) and replaces the secret part.
var rules = []struct {
	name string
	re   *regexp.Regexp
	keep bool // true: keep group 1, mask the rest of the match
}{
	{"private-key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`), false},
	{"jwt", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), false},
	{"aws-access-key", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), false},
	{"github-token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{40,})\b`), false},
	{"slack-token", regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}`), false},
	{"google-api-key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`), false},
	{"bearer", regexp.MustCompile(`(?i)(\bbearer\s+)[A-Za-z0-9._~+/=-]{16,}`), true},
	{"url-password", regexp.MustCompile(`([a-z][a-z0-9+.-]*://[^:/@\s]+:)[^@\s]+(@)`), true},
	// key: value / key=value where the key names a secret (YAML, env, logs, JSON). The key must
	// start at a boundary (so serviceAccountToken: is not "token:") and the value must be on the
	// same line (so "token:\n  expirationSeconds: 3607" is left alone).
	{"secret-field", regexp.MustCompile(`(?i)((?:^|[^a-z0-9])(?:[a-z0-9]+[_-])*(?:password|passwd|secret|token|api[_-]?key|access[_-]?key|client[_-]?secret|private[_-]?key)["']?[ \t]*[:=][ \t]*["']?)[^\s"',}]{4,}`), true},
	// a pod env entry: "- name: DB_PASSWORD\n  value: hunter2"
	{"env-value", regexp.MustCompile(`(?i)(name:\s*["']?[A-Z0-9_]*(?:PASSWORD|SECRET|TOKEN|API_?KEY|ACCESS_?KEY)[A-Z0-9_]*["']?\s*\n\s*value:\s*["']?)[^\s"']+`), true},
}

// Text masks secrets in s. It returns the new text and how many values were masked.
func Text(s string) (string, int) {
	n := 0
	for _, r := range rules {
		s = r.re.ReplaceAllStringFunc(s, func(m string) string {
			n++
			if !r.keep {
				return Mask
			}
			sub := r.re.FindStringSubmatch(m)
			out := sub[1] + Mask
			if r.name == "url-password" {
				out += sub[2]
			}
			return out
		})
	}
	return s, n
}

// Cap shortens s to at most max bytes (on a UTF-8 boundary) and says so at the end.
func Cap(s string, max int) (string, bool) {
	if max <= 0 || len(s) <= max {
		return s, false
	}
	cut := max
	for cut > 0 && cut < len(s) && (s[cut]&0xC0) == 0x80 { // don't split a UTF-8 sequence
		cut--
	}
	return s[:cut] + fmt.Sprintf("\n[kubeguard: output truncated at %d of %d bytes]", cut, len(s)), true
}
