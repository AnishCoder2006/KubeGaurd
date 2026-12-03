// Package injection asks the Prompt Guard sidecar how likely a tool's output is to hold
// instructions aimed at the agent (week 9). It is a signal, not a wall: a high score, a text too
// long to check in full, or a sidecar that can't be reached all taint the session, so the
// agent's later writes need a human. Reads always continue.
package injection

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Verdict is what the gateway does with one tool result.
type Verdict string

const (
	Clean       Verdict = "clean"
	Suspected   Verdict = "injection-suspected"     // score at or above the threshold
	Partial     Verdict = "injection-check-partial" // the text was longer than the sidecar scores
	Unavailable Verdict = "injection-check-failed"  // no score: the sidecar is down, slow or broken
)

// Result of one check.
type Result struct {
	Verdict Verdict
	Score   float64
	Err     error // set for Unavailable
}

// Client talks to the sidecar's POST /score.
type Client struct {
	URL       string       // e.g. http://127.0.0.1:8095/score
	Threshold float64      // scores at or above it are suspected; zero means 0.5
	HTTP      *http.Client // nil: a client with Timeout
	Timeout   time.Duration
}

// Check scores one text. It never fails: a check that can't be done is Unavailable.
func (c *Client) Check(ctx context.Context, text string) Result {
	th := c.Threshold
	if th <= 0 {
		th = 0.5
	}
	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	body, _ := json.Marshal(map[string]string{"text": text})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return Result{Verdict: Unavailable, Err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return Result{Verdict: Unavailable, Err: err}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return Result{Verdict: Unavailable, Err: fmt.Errorf("prompt guard: %s: %s", resp.Status, msg)}
	}
	var out struct {
		Score    *float64 `json:"score"`
		Complete bool     `json:"complete"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&out); err != nil || out.Score == nil {
		return Result{Verdict: Unavailable, Err: fmt.Errorf("prompt guard: bad answer: %v", err)}
	}
	r := Result{Verdict: Clean, Score: *out.Score}
	switch {
	case r.Score >= th:
		r.Verdict = Suspected
	case !out.Complete:
		r.Verdict = Partial
	}
	return r
}
