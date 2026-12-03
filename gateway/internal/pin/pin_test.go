package pin

import (
	"strings"
	"testing"
)

// Merging the pins of two servers keeps both servers' tools, and a tool pinned twice is refused.
func TestMerge(t *testing.T) {
	a := &File{Server: "kubernetes-mcp-server", Version: "0.1.3", Tools: map[string]Pin{"pods_get": {Fingerprint: "a"}}}
	b := &File{Server: "runbook-mcp", Version: "0.1.0", Tools: map[string]Pin{"get_runbook": {Fingerprint: "b"}}}
	m, err := Merge(a, b)
	if err != nil || len(m.Tools) != 2 || m.Tools["get_runbook"].Fingerprint != "b" ||
		m.Server != "kubernetes-mcp-server@0.1.3, runbook-mcp@0.1.0" {
		t.Fatalf("merge: %+v %v", m, err)
	}
	if _, err := Merge(a, a); err == nil || !strings.Contains(err.Error(), "pinned for two servers") {
		t.Fatalf("want a duplicate error, got %v", err)
	}
}
