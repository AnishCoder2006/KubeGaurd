// Package audit writes a hash-chained JSONL log: editing or deleting any past line breaks the chain.
package audit

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"sync"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
)

type Entry struct {
	Time          string              `json:"time"`
	Agent         string              `json:"agent"`
	Tool          string              `json:"tool"`
	Requests      []normalize.Request `json:"requests,omitempty"` // normalized, never raw args (they may hold secrets)
	Decision      string              `json:"decision"`
	Rule          string              `json:"rule"`
	PolicyVersion string              `json:"policy_version"`
	Outcome       string              `json:"outcome"` // forwarded, upstream-error, denied, approval-required, ...
	ApprovalID    string              `json:"approval_id,omitempty"`
	Approver      string              `json:"approver,omitempty"`
	Session       string              `json:"session,omitempty"`     // MCP session ID
	Fingerprint   string              `json:"fingerprint,omitempty"` // tool definition fingerprint at call time
	Redactions    int                 `json:"redactions,omitempty"`  // secret-looking values masked in the output
	Truncated     bool                `json:"truncated,omitempty"`   // output cut at the size cap
	Prev          string              `json:"prev"`
	Hash          string              `json:"hash"`
}

type Log struct {
	mu   sync.Mutex
	f    *os.File
	last string
}

// Open opens (or creates) the log and continues the chain from its last line.
func Open(path string) (*Log, error) {
	last, err := lastHash(path)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &Log{f: f, last: last}, nil
}

// Append writes one entry. If it fails, the caller must refuse the call: no audit, no action.
func (l *Log) Append(e Entry) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	e.Prev = l.last
	e.Hash = hashOf(e)
	line, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if _, err := l.f.Write(append(line, '\n')); err != nil {
		return err
	}
	l.last = e.Hash
	return l.f.Sync()
}

func (l *Log) Close() error { return l.f.Close() }

func hashOf(e Entry) string {
	e.Hash = ""
	body, _ := json.Marshal(e) // struct fields always marshal in the same order
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

// Verify checks every line's hash and link. It returns the first broken line number (1-based).
func Verify(path string) (lines int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }() // opened read-only
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	prev := ""
	for sc.Scan() {
		lines++
		var e Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return lines, fmt.Errorf("line %d: not valid JSON", lines)
		}
		if e.Prev != prev {
			return lines, fmt.Errorf("line %d: chain broken (a line before it was changed or removed)", lines)
		}
		if hashOf(e) != e.Hash {
			return lines, fmt.Errorf("line %d: contents were changed", lines)
		}
		prev = e.Hash
	}
	return lines, sc.Err()
}

func lastHash(path string) (string, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }() // opened read-only
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	last := ""
	for sc.Scan() {
		var e Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return "", fmt.Errorf("audit log is corrupt: %w", err)
		}
		last = e.Hash
	}
	return last, sc.Err()
}
