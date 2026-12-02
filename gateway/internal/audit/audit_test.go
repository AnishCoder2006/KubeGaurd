package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write3(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range []string{"pods_list", "pods_delete", "resources_get"} {
		if err := l.Append(Entry{Agent: "replay-client", Tool: tool, Decision: "allow"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestVerifyGoodLog(t *testing.T) {
	path := write3(t)
	if n, err := Verify(path); err != nil || n != 3 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	// Reopening continues the chain.
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Append(Entry{Agent: "replay-client", Tool: "events_list", Decision: "allow"}); err != nil {
		t.Fatal(err)
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(path); err != nil {
		t.Fatal(err)
	}
}

func TestVerifyCatchesEdit(t *testing.T) {
	path := write3(t)
	data, _ := os.ReadFile(path)
	if err := os.WriteFile(path, []byte(strings.Replace(string(data), `"decision":"allow"`, `"decision":"deny"`, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(path); err == nil {
		t.Fatal("edit not detected")
	}
}

func TestVerifyCatchesDeletion(t *testing.T) {
	path := write3(t)
	data, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if err := os.WriteFile(path, []byte(lines[0]+"\n"+lines[2]+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(path); err == nil {
		t.Fatal("deletion not detected")
	}
}
