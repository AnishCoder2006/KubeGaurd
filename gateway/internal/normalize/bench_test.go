package normalize

import (
	"encoding/json"
	"os"
	"testing"
)

// The normalizer on every call: a simple read, and a manifest parsed for risk flags.
func BenchmarkNormalize(b *testing.B) {
	manifest, err := os.ReadFile("testdata/plain-deployment.yaml")
	if err != nil {
		b.Fatal(err)
	}
	apply, _ := json.Marshal(map[string]string{"resource": string(manifest)})
	for _, c := range []struct {
		name, tool string
		args       json.RawMessage
	}{
		{"read", "pods_list_in_namespace", json.RawMessage(`{"namespace":"staging"}`)},
		{"manifest", "resources_create_or_update", apply},
	} {
		b.Run(c.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := Normalize(c.tool, c.args); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
