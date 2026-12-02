package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

// The console's live view: subscribers get each entry after it is on disk, in order; a subscriber
// that doesn't read never blocks the gateway.
func TestSubscribeAndRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	l, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()

	live, cancel := l.Subscribe(8)
	stuck, cancelStuck := l.Subscribe(1) // never read: must not block Append
	defer cancelStuck()
	for _, tool := range []string{"a", "b", "c"} {
		if err := l.Append(Entry{Tool: tool, Decision: "allow"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []string{"a", "b", "c"} {
		select {
		case e := <-live:
			if e.Tool != want || e.Hash == "" {
				t.Fatalf("live entry %+v, want tool %s with its hash", e, want)
			}
		case <-time.After(time.Second):
			t.Fatalf("no live entry for %s", want)
		}
	}
	if len(stuck) != 1 {
		t.Fatalf("full subscriber holds %d entries, want 1 (the rest dropped)", len(stuck))
	}
	cancel()
	if err := l.Append(Entry{Tool: "d"}); err != nil {
		t.Fatal(err)
	}
	if _, open := <-live; open {
		t.Fatal("cancelled subscription still delivers")
	}

	got, err := Read(path, 2, func(e Entry) bool { return e.Decision == "allow" })
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Tool != "c" || got[1].Tool != "b" {
		t.Fatalf("Read newest first, filtered, limited: %+v", got)
	}
	if l.Path() != path {
		t.Fatal("Path")
	}
}
