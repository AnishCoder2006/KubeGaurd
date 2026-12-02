package agents

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
)

const key = "test-key-0123456789abcdef0123456789abcdef"

func hashOf(k string) string {
	s := sha256.Sum256([]byte(k))
	return hex.EncodeToString(s[:])
}

func TestParseAndLookup(t *testing.T) {
	r, err := Parse([]byte(`
roles: {viewer: [pods_get]}
agents:
  - {name: real, role: viewer, key_sha256: ` + hashOf(key) + `}
  - {name: todo, role: viewer, key_sha256: REPLACE_ME}
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Skipped) != 1 || r.Skipped[0] != "todo" {
		t.Fatalf("skipped = %v", r.Skipped)
	}
	if a, ok := r.Lookup(key); !ok || a.Name != "real" {
		t.Fatalf("lookup = %+v %v", a, ok)
	}
	for _, bad := range []string{"", "short", key + "x", strings.ToUpper(key)} {
		if _, ok := r.Lookup(bad); ok {
			t.Fatalf("key %q accepted", bad)
		}
	}
	ti, err := r.Verify(context.Background(), key, nil)
	if err != nil {
		t.Fatal(err)
	}
	if name, role := Identity(ti); name != "real" || role != "viewer" {
		t.Fatalf("identity = %s/%s", name, role)
	}
	if _, err := r.Verify(context.Background(), "nope-0123456789abcdef0123456789abcdef", nil); err == nil {
		t.Fatal("bad key verified")
	}
}

func TestApprovers(t *testing.T) {
	approverKey := "approver-key-0123456789abcdef0123456789ab"
	r, err := Parse([]byte(`
roles: {viewer: [pods_get]}
agents:   [{name: bot, role: viewer, key_sha256: ` + hashOf(key) + `}]
approvers:
  - {name: anish, key_sha256: ` + hashOf(approverKey) + `}
  - {name: later, key_sha256: REPLACE_ME}
`))
	if err != nil {
		t.Fatal(err)
	}
	if name, ok := r.LookupApprover(approverKey); !ok || name != "anish" {
		t.Fatalf("approver lookup = %q %v", name, ok)
	}
	if _, ok := r.LookupApprover(key); ok {
		t.Fatal("agent key accepted as approver key")
	}
	if _, ok := r.Lookup(approverKey); ok {
		t.Fatal("approver key accepted as agent key")
	}
	if _, err := Parse([]byte(`
roles: {viewer: []}
agents:    [{name: bot, role: viewer, key_sha256: ` + hashOf(key) + `}]
approvers: [{name: anish, key_sha256: ` + hashOf(key) + `}]`)); err == nil {
		t.Fatal("approver sharing an agent key was accepted")
	}
}

func TestParseRejects(t *testing.T) {
	h := hashOf(key)
	for name, doc := range map[string]string{
		"unknown role":   "roles: {viewer: []}\nagents: [{name: a, role: admin, key_sha256: " + h + "}]",
		"duplicate name": "roles: {viewer: []}\nagents: [{name: a, role: viewer, key_sha256: " + h + "}, {name: a, role: viewer, key_sha256: " + hashOf("other-"+key) + "}]",
		"shared key":     "roles: {viewer: []}\nagents: [{name: a, role: viewer, key_sha256: " + h + "}, {name: b, role: viewer, key_sha256: " + h + "}]",
		"no usable keys": "roles: {viewer: []}\nagents: [{name: a, role: viewer, key_sha256: REPLACE_ME}]",
		"empty name":     "roles: {viewer: []}\nagents: [{name: '', role: viewer, key_sha256: " + h + "}]",
	} {
		if _, err := Parse([]byte(doc)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestRolesInRepoMapToKnownTools(t *testing.T) {
	// Every tool a role grants must be one the normalizer understands, or calls to it are always denied.
	data, err := os.ReadFile("../../../policies/agents.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var r Registry
	if err := yaml.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	for role, tools := range r.Roles {
		for _, tool := range tools {
			if _, err := normalize.Normalize(tool, nil); errors.Is(err, normalize.ErrUnknownTool) {
				t.Errorf("role %s grants %s, which the normalizer does not map", role, tool)
			}
		}
	}
}
