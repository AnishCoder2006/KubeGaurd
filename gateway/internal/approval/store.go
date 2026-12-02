// Package approval holds risky calls until a human approves them.
//
// A call a policy rule marks "approve" gets a pending row keyed by its call ID (see Call.IDs).
// The agent is told the approval URL and the request ends; nothing is held open. A human with an
// approver key approves or denies on the approval page. When the agent retries the identical call,
// the gateway recomputes the call ID and consumes a matching approved, unexpired row with a single
// UPDATE; only then is the call forwarded. Every row expires 10 minutes after it was created.
package approval

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver ("sqlite")

	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
)

type State string

const (
	Pending  State = "pending"
	Approved State = "approved"
	Denied   State = "denied"
	Used     State = "used"
	Expired  State = "expired"
	Stale    State = "stale" // the target object changed after the request was made
)

// Request is one row: a call waiting for, or past, a human decision.
type Request struct {
	ID              string              `json:"id"` // random; used in the approval URL
	CallID          string              `json:"call_id"`
	LooseID         string              `json:"-"`
	Agent           string              `json:"agent"`
	Tool            string              `json:"tool"`
	Rule            string              `json:"rule"`
	PolicyVersion   string              `json:"policy_version"`
	ResourceVersion string              `json:"resource_version"`
	Requests        []normalize.Request `json:"requests"`
	Detail          string              `json:"detail"` // dry-run diff or other context for the approver
	State           State               `json:"state"`
	Approver        string              `json:"approver,omitempty"`
	CreatedAt       time.Time           `json:"created_at"`
	ExpiresAt       time.Time           `json:"expires_at"`
	DecidedAt       time.Time           `json:"decided_at,omitzero"`
	UsedAt          time.Time           `json:"used_at,omitzero"`
}

// Store keeps approval rows in SQLite.
type Store struct{ db *sql.DB }

var ErrNoChange = errors.New("no matching row in the expected state")

const schema = `
CREATE TABLE IF NOT EXISTS approvals (
  id               TEXT PRIMARY KEY,
  call_id          TEXT NOT NULL,
  loose_id         TEXT NOT NULL,
  agent            TEXT NOT NULL,
  tool             TEXT NOT NULL,
  rule             TEXT NOT NULL,
  policy_version   TEXT NOT NULL,
  resource_version TEXT NOT NULL,
  requests         TEXT NOT NULL,
  detail           TEXT NOT NULL,
  state            TEXT NOT NULL,
  approver         TEXT NOT NULL DEFAULT '',
  created_at       INTEGER NOT NULL,
  expires_at       INTEGER NOT NULL,
  decided_at       INTEGER NOT NULL DEFAULT 0,
  used_at          INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS approvals_call  ON approvals(call_id, created_at);
CREATE INDEX IF NOT EXISTS approvals_loose ON approvals(loose_id, created_at);
`

// OpenStore opens (or creates) the database file.
func OpenStore(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; every state change is a single UPDATE
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close() // the schema error is the one to report
		return nil, fmt.Errorf("approval db: %w", err)
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// DB is the approvals database; the tool-pin store keeps its approvals in it too.
func (s *Store) DB() *sql.DB { return s.db }

func ms(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.UnixMilli()
}

func fromMS(v int64) time.Time {
	if v == 0 {
		return time.Time{}
	}
	return time.UnixMilli(v).UTC()
}

func newID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// Create inserts a new pending row and fills in its ID.
func (s *Store) Create(ctx context.Context, r *Request) error {
	r.ID, r.State = newID(), Pending
	reqs, err := json.Marshal(r.Requests)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO approvals
		(id, call_id, loose_id, agent, tool, rule, policy_version, resource_version, requests, detail, state, created_at, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.CallID, r.LooseID, r.Agent, r.Tool, r.Rule, r.PolicyVersion, r.ResourceVersion,
		string(reqs), r.Detail, r.State, ms(r.CreatedAt), ms(r.ExpiresAt))
	return err
}

const cols = `id, call_id, loose_id, agent, tool, rule, policy_version, resource_version, requests, detail,
	state, approver, created_at, expires_at, decided_at, used_at`

func scan(row interface{ Scan(...any) error }) (*Request, error) {
	var r Request
	var reqs string
	var created, expires, decided, used int64
	err := row.Scan(&r.ID, &r.CallID, &r.LooseID, &r.Agent, &r.Tool, &r.Rule, &r.PolicyVersion,
		&r.ResourceVersion, &reqs, &r.Detail, &r.State, &r.Approver, &created, &expires, &decided, &used)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(reqs), &r.Requests); err != nil {
		return nil, err
	}
	r.CreatedAt, r.ExpiresAt, r.DecidedAt, r.UsedAt = fromMS(created), fromMS(expires), fromMS(decided), fromMS(used)
	return &r, nil
}

// Get returns one row by ID, or nil if there is none.
func (s *Store) Get(ctx context.Context, id string) (*Request, error) {
	r, err := scan(s.db.QueryRowContext(ctx, `SELECT `+cols+` FROM approvals WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// Latest returns the newest row for a call ID (or loose ID when loose is true), or nil.
func (s *Store) Latest(ctx context.Context, id string, loose bool) (*Request, error) {
	col := "call_id"
	if loose {
		col = "loose_id"
	}
	r, err := scan(s.db.QueryRowContext(ctx,
		`SELECT `+cols+` FROM approvals WHERE `+col+` = ? ORDER BY created_at DESC, rowid DESC LIMIT 1`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// ListPending returns pending, unexpired rows, newest first.
func (s *Store) ListPending(ctx context.Context, now time.Time) ([]*Request, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+cols+` FROM approvals
		WHERE state = 'pending' AND expires_at > ? ORDER BY created_at DESC`, ms(now))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() // read-only; rows.Err() below reports read errors
	var out []*Request
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListRecent returns the newest rows in any state (the console's approval history).
func (s *Store) ListRecent(ctx context.Context, limit int) ([]*Request, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+cols+` FROM approvals ORDER BY created_at DESC, rowid DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }() // read-only; rows.Err() below reports read errors
	var out []*Request
	for rows.Next() {
		r, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// exactlyOne runs one UPDATE and checks that it changed exactly one row.
func (s *Store) exactlyOne(ctx context.Context, query string, args ...any) error {
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNoChange
	}
	return nil
}

// Decide moves a pending, unexpired row to approved or denied.
func (s *Store) Decide(ctx context.Context, id, approver string, approve bool, now time.Time) error {
	state := Denied
	if approve {
		state = Approved
	}
	return s.exactlyOne(ctx, `UPDATE approvals SET state = ?, approver = ?, decided_at = ?
		WHERE id = ? AND state = 'pending' AND expires_at > ?`, state, approver, ms(now), id, ms(now))
}

// Use atomically consumes the approved, unexpired row for callID: one UPDATE, exactly one row.
// It returns the consumed row's ID.
func (s *Store) Use(ctx context.Context, callID string, now time.Time) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `UPDATE approvals SET state = 'used', used_at = ?
		WHERE id = (SELECT id FROM approvals WHERE call_id = ? AND state = 'approved' AND expires_at > ?
		            ORDER BY created_at DESC LIMIT 1)
		  AND state = 'approved' AND expires_at > ?
		RETURNING id`, ms(now), callID, ms(now), ms(now)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoChange
	}
	return id, err
}

// Mark moves a row from one of the given states to a terminal state (expired or stale).
func (s *Store) Mark(ctx context.Context, id string, to State, from ...State) error {
	if len(from) == 0 {
		return errors.New("no from-states")
	}
	q := `UPDATE approvals SET state = ? WHERE id = ? AND state IN (?` + repeat(",?", len(from)-1) + `)`
	args := []any{to, id}
	for _, f := range from {
		args = append(args, f)
	}
	return s.exactlyOne(ctx, q, args...)
}

func repeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}
