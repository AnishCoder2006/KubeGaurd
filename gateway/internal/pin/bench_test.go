package pin

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	_ "modernc.org/sqlite"
)

// The per-call pin check: fingerprint every upstream tool (20 for kubernetes-mcp-server v0.1.3)
// and compare with the reviewed pins. This runs on every tools/call.
func BenchmarkCheck(b *testing.B) {
	f, err := LoadFile("../../../policies/tool-pins.json")
	if err != nil {
		b.Fatal(err)
	}
	var tools []*mcp.Tool
	for _, p := range f.Tools {
		var t mcp.Tool
		if err := json.Unmarshal(p.Definition, &t); err != nil {
			b.Fatal(err)
		}
		tools = append(tools, &t)
	}
	db, err := sql.Open("sqlite", filepath.Join(b.TempDir(), "pins.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	s, err := NewStore(f, db)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(len(tools)), "tools")
	for b.Loop() {
		untrusted, err := s.Check(context.Background(), tools)
		if err != nil || len(untrusted) > 0 {
			b.Fatalf("check: %v, %d untrusted", err, len(untrusted))
		}
	}
}
