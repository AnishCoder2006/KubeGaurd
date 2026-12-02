package redact

import (
	"strings"
	"testing"
)

func TestRedactsSecrets(t *testing.T) {
	for name, c := range map[string]struct{ in, mustGo, mustStay string }{
		"aws key":      {"found AKIAIOSFODNN7EXAMPLE in logs", "AKIAIOSFODNN7EXAMPLE", "found"},
		"jwt":          {"token eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.dozjgNryP4J3jVmNHl0w5N_XgL0n3I9PlFUP0THsR8U", "eyJzdWIi", "token"},
		"github":       {"GH=ghp_abcdefghijklmnopqrstuvwxyzABCDEFGHIJ", "ghp_abcdef", "GH="},
		"bearer":       {"Authorization: Bearer abcdef0123456789abcdef", "abcdef0123456789abcdef", "Authorization: Bearer "},
		"password kv":  {"connecting with password=hunter2hunter2", "hunter2hunter2", "password="},
		"yaml secret":  {"  apiKey: sk-live-1234567890abcdef", "sk-live-1234567890abcdef", "apiKey: "},
		"json token":   {`{"token": "s3cr3t-value-xyz"}`, "s3cr3t-value-xyz", `{"token": "`},
		"url password": {"postgres://app:pa55word@db:5432/x", "pa55word", "postgres://app:"},
		"env value":    {"    - name: DB_PASSWORD\n      value: hunter2hunter2", "hunter2hunter2", "DB_PASSWORD"},
		"prefixed key": {"DB_PASSWORD=hunter2hunter2 ./run", "hunter2hunter2", "DB_PASSWORD="},
		"line start":   {"token: abcd1234efgh", "abcd1234efgh", "token: "},
		"private key":  {"-----BEGIN RSA PRIVATE KEY-----\nMIIEow\n-----END RSA PRIVATE KEY-----", "MIIEow", ""},
	} {
		got, n := Text(c.in)
		if n == 0 || strings.Contains(got, c.mustGo) || !strings.Contains(got, Mask) || !strings.Contains(got, c.mustStay) {
			t.Errorf("%s: %q -> %q (n=%d)", name, c.in, got, n)
		}
	}
}

func TestLeavesOrdinaryTextAlone(t *testing.T) {
	for _, s := range []string{
		"processed job 12345",
		"pod api-7f7fb595b9-9fdsq is Running",
		"replicas: 2",
		"tokenizer warmed up", // "token" without a value separator
		"image: nginxinc/nginx-unprivileged:1.27-alpine",
		// a projected service-account volume in every pod spec (found live on k3d)
		"        - serviceAccountToken:\n            expirationSeconds: 3607\n            path: token",
		"      - mountPath: /var/run/secrets/kubernetes.io/serviceaccount",
		"    secretName: tls-cert",
		"automountServiceAccountToken: false",
	} {
		if got, n := Text(s); n != 0 || got != s {
			t.Errorf("%q changed to %q", s, got)
		}
	}
}

func TestCap(t *testing.T) {
	if s, cut := Cap("short", 10); cut || s != "short" {
		t.Fatal("short text changed")
	}
	s, cut := Cap(strings.Repeat("é", 10), 5) // 2 bytes each: must not split one
	if !cut || !strings.HasPrefix(s, "éé\n[kubeguard: output truncated at 4 of 20 bytes]") {
		t.Fatalf("got %q", s)
	}
}
