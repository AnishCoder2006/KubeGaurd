package policy

import (
	"encoding/json"
	"testing"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
)

// The policy check on every call: CEL rules evaluated in order over the normalized requests.
func BenchmarkDecide(b *testing.B) {
	e, err := Load("../../../policies/base.yaml")
	if err != nil {
		b.Fatal(err)
	}
	for _, c := range []struct{ name, tool, args string }{
		{"read", "pods_list_in_namespace", `{"namespace":"staging"}`}, // falls through to allow-reads
		{"exec", "pods_exec", `{"namespace":"sandbox","name":"p"}`},   // approve-exec
		{"secret", "resources_get", `{"apiVersion":"v1","kind":"Secret","namespace":"staging","name":"db"}`},
	} {
		reqs, err := normalize.Normalize(c.tool, json.RawMessage(c.args))
		if err != nil {
			b.Fatal(err)
		}
		session := map[string]any{"agent": "a", "role": "operator", "id": "s", "tainted": false}
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				e.Decide(reqs, session)
			}
		})
	}
}
