package audit

import (
	"path/filepath"
	"testing"
	"time"
)

// One audit entry: hash-chained, written and fsynced before the call is forwarded.
func BenchmarkAppend(b *testing.B) {
	l, err := Open(filepath.Join(b.TempDir(), "audit.jsonl"))
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	e := Entry{Agent: "bench", Tool: "pods_list_in_namespace", Decision: "allow", Rule: "allow-reads",
		PolicyVersion: "bench", Outcome: "forwarded"}
	for b.Loop() {
		e.Time = time.Now().UTC().Format(time.RFC3339Nano)
		if err := l.Append(e); err != nil {
			b.Fatal(err)
		}
	}
}
