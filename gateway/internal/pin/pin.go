// Package pin fingerprints upstream tool definitions and quarantines any that change.
//
// A tool's fingerprint is SHA-256 of the RFC 8785 canonical JSON of its whole definition (name,
// title, description, input and output schema, annotations, everything but _meta), so the same
// definition always hashes the same and any edit, even to a description, changes it.
//
// Trust comes from two places:
//   - the pins file (policies/tool-pins.json), reviewed in git: the human review of the first
//     fingerprint that fingerprinting alone can't give
//   - runtime approvals of one exact new fingerprint, made by an approver on the approval page
//
// Anything else (a changed tool, or a tool the pins don't know) is quarantined: calls to it are
// refused until a human approves that exact definition.
package pin

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gowebpki/jcs"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/pmezard/go-difflib/difflib"
)

// Fingerprint hashes a tool's whole definition except _meta.
func Fingerprint(t *mcp.Tool) (string, error) {
	canon, err := Canonical(t)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canon)
	return hex.EncodeToString(sum[:]), nil
}

// Canonical is the RFC 8785 JSON that Fingerprint hashes (also what approvers diff).
func Canonical(t *mcp.Tool) ([]byte, error) {
	raw, err := json.Marshal(t)
	if err != nil {
		return nil, err
	}
	m := map[string]any{}
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	delete(m, "_meta")
	raw, err = json.Marshal(m)
	if err != nil {
		return nil, err
	}
	return jcs.Transform(raw)
}

// ListFingerprint hashes the set of (name, fingerprint) pairs, to notice added or removed tools.
func ListFingerprint(fps map[string]string) string {
	names := make([]string, 0, len(fps))
	for n := range fps {
		names = append(names, n)
	}
	sort.Strings(names)
	h := sha256.New()
	for _, n := range names {
		_, _ = fmt.Fprintf(h, "%s\x00%s\n", n, fps[n])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// File is policies/tool-pins.json.
type File struct {
	Server   string         `json:"server"`
	Version  string         `json:"version"`
	Captured string         `json:"captured"`
	List     string         `json:"list_fingerprint"`
	Tools    map[string]Pin `json:"tools"`
}

// Pin is one reviewed tool definition.
type Pin struct {
	Fingerprint string          `json:"fingerprint"`
	Definition  json.RawMessage `json:"definition"` // canonical JSON, for diffs on the approval page
}

// LoadFile reads the pins file. A missing file is an error: no reviewed pins, no trusted tools.
func LoadFile(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("tool pins: %w (create them with: make pins)", err)
	}
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("tool pins: %w", err)
	}
	return &f, nil
}

// Merge combines the pins of several upstream servers into one (the gateway checks all of their
// tools together). A tool pinned in two files is an error.
func Merge(files ...*File) (*File, error) {
	out := &File{Server: "merged", Tools: map[string]Pin{}}
	var servers []string
	for _, f := range files {
		servers = append(servers, f.Server+"@"+f.Version)
		for name, p := range f.Tools {
			if _, dup := out.Tools[name]; dup {
				return nil, fmt.Errorf("tool %s is pinned for two servers", name)
			}
			out.Tools[name] = p
		}
	}
	out.Server = strings.Join(servers, ", ")
	return out, nil
}

// NewFile builds a pins file from the current upstream tools (make pins).
func NewFile(server, version string, tools []*mcp.Tool) (*File, error) {
	f := &File{Server: server, Version: version, Captured: time.Now().UTC().Format("2006-01-02"), Tools: map[string]Pin{}}
	fps := map[string]string{}
	for _, t := range tools {
		canon, err := Canonical(t)
		if err != nil {
			return nil, err
		}
		fp, err := Fingerprint(t)
		if err != nil {
			return nil, err
		}
		f.Tools[t.Name] = Pin{Fingerprint: fp, Definition: canon}
		fps[t.Name] = fp
	}
	f.List = ListFingerprint(fps)
	return f, nil
}

// Status of one upstream tool against the pins.
type Status struct {
	Name        string `json:"name"`
	Fingerprint string `json:"fingerprint"`
	Trusted     bool   `json:"trusted"`
	Reason      string `json:"reason,omitempty"` // "changed" or "new" when not trusted
	PinnedDef   string `json:"pinned_definition,omitempty"`
	CurrentDef  string `json:"current_definition"`
	ApprovedBy  string `json:"approved_by,omitempty"` // "pins-file" or the approver's name
}

// Store holds runtime approvals of exact fingerprints, beside the reviewed pins file.
type Store struct {
	file *File
	db   *sql.DB

	mu      sync.RWMutex
	current map[string]Status // latest view of each upstream tool
}

const schema = `
CREATE TABLE IF NOT EXISTS tool_pins (
  name        TEXT NOT NULL,
  fingerprint TEXT NOT NULL,
  definition  TEXT NOT NULL,
  approver    TEXT NOT NULL,
  approved_at INTEGER NOT NULL,
  PRIMARY KEY (name, fingerprint)
);`

// NewStore uses db (the approvals database) for runtime approvals.
func NewStore(file *File, db *sql.DB) (*Store, error) {
	if file == nil || db == nil {
		return nil, errors.New("pins file and database are required")
	}
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("tool pins db: %w", err)
	}
	return &Store{file: file, db: db, current: map[string]Status{}}, nil
}

// Check compares the upstream tools with the pins and records what it found.
// It returns the statuses that are not trusted. An error means the store is unavailable:
// the caller must refuse calls (fail closed).
func (s *Store) Check(ctx context.Context, tools []*mcp.Tool) ([]Status, error) {
	next := map[string]Status{}
	var untrusted []Status
	for _, t := range tools {
		canon, err := Canonical(t)
		if err != nil {
			return nil, err
		}
		fp, err := Fingerprint(t)
		if err != nil {
			return nil, err
		}
		st := Status{Name: t.Name, Fingerprint: fp, CurrentDef: string(canon)}
		pinned, inFile := s.file.Tools[t.Name]
		switch {
		case inFile && pinned.Fingerprint == fp:
			st.Trusted, st.ApprovedBy = true, "pins-file"
		default:
			var approver string
			err := s.db.QueryRowContext(ctx, `SELECT approver FROM tool_pins WHERE name = ? AND fingerprint = ?`,
				t.Name, fp).Scan(&approver)
			switch {
			case err == nil:
				st.Trusted, st.ApprovedBy = true, approver
			case errors.Is(err, sql.ErrNoRows):
				st.Reason = "new"
				if inFile {
					st.Reason, st.PinnedDef = "changed", string(pinned.Definition)
				}
			default:
				return nil, fmt.Errorf("tool pins db: %w", err)
			}
		}
		next[t.Name] = st
		if !st.Trusted {
			untrusted = append(untrusted, st)
		}
	}
	s.mu.Lock()
	s.current = next
	s.mu.Unlock()
	return untrusted, nil
}

// Lookup returns the last-checked status of a tool. ok is false if upstream no longer offers it.
func (s *Store) Lookup(name string) (Status, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	st, ok := s.current[name]
	return st, ok
}

// Count is how many upstream tools the last check saw.
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.current)
}

// Quarantined lists the tools waiting for a human, by name.
func (s *Store) Quarantined() []Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Status
	for _, st := range s.current {
		if !st.Trusted {
			out = append(out, st)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Approve trusts one exact fingerprint of a tool. It must be the definition currently offered,
// so an approver can't approve something they haven't been shown.
func (s *Store) Approve(ctx context.Context, name, fingerprint, approver string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.current[name]
	if !ok || st.Fingerprint != fingerprint {
		return fmt.Errorf("tool %s is not currently offered with fingerprint %.12s", name, fingerprint)
	}
	if st.Trusted {
		return nil
	}
	if _, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO tool_pins (name, fingerprint, definition, approver, approved_at)
		VALUES (?, ?, ?, ?, ?)`, name, fingerprint, st.CurrentDef, approver, time.Now().UnixMilli()); err != nil {
		return err
	}
	st.Trusted, st.ApprovedBy, st.Reason = true, approver, ""
	s.current[name] = st
	return nil
}

// Diff shows a definition change as a unified diff of indented JSON, for the approval page.
func Diff(pinned, current string) string {
	pretty := func(s string) string {
		if s == "" {
			return ""
		}
		var v any
		if json.Unmarshal([]byte(s), &v) != nil {
			return s
		}
		b, _ := json.MarshalIndent(v, "", "  ")
		return string(b) + "\n"
	}
	from := "pinned definition"
	if pinned == "" {
		from = "(not in the pins: a new tool)"
	}
	d, _ := difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A: difflib.SplitLines(pretty(pinned)), B: difflib.SplitLines(pretty(current)),
		FromFile: from, ToFile: "definition offered now", Context: 3,
	})
	return d
}
