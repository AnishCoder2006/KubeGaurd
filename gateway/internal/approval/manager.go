package approval

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
)

// DefaultTTL is how long a request stays approvable, and how long an approval stays usable.
const DefaultTTL = 10 * time.Minute

// Action is what the gateway does with a call after checking approvals.
type Action int

const (
	Forward Action = iota // an approval was consumed: run the call
	Wait                  // a pending request exists or was created: tell the agent the URL
	Refuse                // expired, already used, denied, or the target changed
)

// Result of Check. Step is the audit outcome/rule name for this step.
type Result struct {
	Action  Action
	Step    string
	Reason  string
	Request *Request
	URL     string
}

// Manager applies the approval rules on top of a Store.
type Manager struct {
	Store   *Store
	BaseURL string // e.g. http://localhost:8090
	TTL     time.Duration
	Now     func() time.Time
}

func (m *Manager) now() time.Time {
	if m.Now != nil {
		return m.Now().UTC()
	}
	return time.Now().UTC()
}

func (m *Manager) ttl() time.Duration {
	if m.TTL > 0 {
		return m.TTL
	}
	return DefaultTTL
}

// URL is where a human approves request id.
func (m *Manager) URL(id string) string {
	return strings.TrimSuffix(m.BaseURL, "/") + "/approvals/" + id
}

// Check handles a call that policy marked "approve". detail (the dry-run diff) is stored with a
// new pending request and shown to the approver.
func (m *Manager) Check(ctx context.Context, call Call, rule string, reqs []normalize.Request, detail string) (Result, error) {
	callID, looseID, err := call.IDs()
	if err != nil {
		return Result{}, err
	}
	now := m.now()

	// 1. An approved, unexpired row for exactly this call: consume it atomically and run.
	id, err := m.Store.Use(ctx, callID, now)
	switch {
	case err == nil:
		r, err := m.Store.Get(ctx, id)
		if err != nil {
			return Result{}, err
		}
		return Result{Action: Forward, Step: "approval-used", Request: r}, nil
	case !errors.Is(err, ErrNoChange):
		return Result{}, err
	}

	// 2. The newest row for exactly this call decides what a retry gets.
	latest, err := m.Store.Latest(ctx, callID, false)
	if err != nil {
		return Result{}, err
	}
	if latest != nil {
		expired := !now.Before(latest.ExpiresAt)
		switch {
		case latest.State == Pending && !expired:
			return Result{Action: Wait, Step: "approval-pending", Request: latest, URL: m.URL(latest.ID)}, nil
		case latest.State == Approved && expired:
			// A human approved it but the call never came back in time: say so, don't run it.
			if err := m.Store.Mark(ctx, latest.ID, Expired, Approved); err != nil && !errors.Is(err, ErrNoChange) {
				return Result{}, err
			}
			return Result{Action: Refuse, Step: "approval-expired", Request: latest,
				Reason: "approval expired; retry the call to request a new one"}, nil
		case latest.State == Pending && expired:
			// Nobody decided in time. Retire it and fall through to a fresh request, so the agent
			// gets a new approval URL now instead of a refusal it has to retry past.
			if err := m.Store.Mark(ctx, latest.ID, Expired, Pending); err != nil && !errors.Is(err, ErrNoChange) {
				return Result{}, err
			}
		case latest.State == Used && now.Before(latest.UsedAt.Add(m.ttl())):
			return Result{Action: Refuse, Step: "approval-already-used", Request: latest,
				Reason: "this approval was already used; each approval runs the call once"}, nil
		case latest.State == Denied && now.Before(latest.DecidedAt.Add(m.ttl())):
			return Result{Action: Refuse, Step: "approval-denied", Request: latest,
				Reason: fmt.Sprintf("denied by approver %s", latest.Approver)}, nil
		}
		// Older used/denied rows and expired or stale rows fall through: this is a new request.
	}

	// 3. Same call except for the target's resourceVersion: the object changed since the request.
	prev, err := m.Store.Latest(ctx, looseID, true)
	if err != nil {
		return Result{}, err
	}
	if prev != nil && prev.CallID != callID && now.Before(prev.ExpiresAt) {
		switch prev.State {
		case Approved:
			if err := m.Store.Mark(ctx, prev.ID, Stale, Approved); err != nil && !errors.Is(err, ErrNoChange) {
				return Result{}, err
			}
			return Result{Action: Refuse, Step: "approval-stale", Request: prev,
				Reason: "the target object changed after approval (resourceVersion " + prev.ResourceVersion +
					" -> " + call.ResourceVersion + "); retry to request a new approval"}, nil
		case Pending:
			// The approver would be looking at an outdated diff: retire it and ask again.
			if err := m.Store.Mark(ctx, prev.ID, Stale, Pending); err != nil && !errors.Is(err, ErrNoChange) {
				return Result{}, err
			}
		}
	}

	// 4. New pending request. Never hold the agent's request open.
	r := &Request{
		CallID: callID, LooseID: looseID, Agent: call.Agent, Tool: call.Tool, Rule: rule,
		PolicyVersion: call.PolicyVersion, ResourceVersion: call.ResourceVersion,
		Requests: reqs, Detail: detail, CreatedAt: now, ExpiresAt: now.Add(m.ttl()),
	}
	if err := m.Store.Create(ctx, r); err != nil {
		return Result{}, err
	}
	return Result{Action: Wait, Step: "approval-required", Request: r, URL: m.URL(r.ID)}, nil
}

// Decide records a human decision on a pending request.
func (m *Manager) Decide(ctx context.Context, id, approver string, approve bool) (*Request, error) {
	now := m.now()
	if err := m.Store.Decide(ctx, id, approver, approve, now); err != nil {
		r, gerr := m.Store.Get(ctx, id)
		if gerr != nil || r == nil {
			return nil, ErrNoChange
		}
		if r.State == Pending && !now.Before(r.ExpiresAt) {
			_ = m.Store.Mark(ctx, id, Expired, Pending)
			r.State = Expired
		}
		return r, fmt.Errorf("request is %s, not pending: %w", r.State, ErrNoChange)
	}
	return m.Store.Get(ctx, id)
}
