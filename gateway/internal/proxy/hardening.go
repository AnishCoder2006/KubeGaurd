package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/policy"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/redact"
)

// refreshPins re-lists the upstream tools and checks them against their pins. Concurrent callers
// share one refresh. Any error leaves the caller to refuse the call (fail closed).
func (g *Gateway) refreshPins(ctx context.Context) error {
	_, err, _ := g.refresh.Do("pins", func() (any, error) {
		res, err := g.upstream.ListTools(ctx, &mcp.ListToolsParams{})
		if err != nil {
			return nil, fmt.Errorf("list upstream tools: %w", err)
		}
		return nil, g.checkPins(ctx, res.Tools)
	})
	return err
}

// checkPins records the current tools and audits each newly quarantined definition once.
func (g *Gateway) checkPins(ctx context.Context, tools []*mcp.Tool) error {
	untrusted, err := g.pins.Check(ctx, tools)
	if err != nil {
		return err
	}
	g.reportMu.Lock()
	defer g.reportMu.Unlock()
	for _, st := range untrusted {
		if g.quarantined[st.Name] == st.Fingerprint {
			continue
		}
		g.quarantined[st.Name] = st.Fingerprint
		g.log.Warn("tool quarantined", "tool", st.Name, "reason", st.Reason, "fingerprint", st.Fingerprint)
		g.record(audit.Entry{
			Time: time.Now().UTC().Format(time.RFC3339Nano), Tool: st.Name, PolicyVersion: g.policy.Version,
			Decision: string(policy.Deny), Rule: "tool-" + st.Reason, Outcome: "tool-quarantined",
			Fingerprint: st.Fingerprint,
		})
	}
	return nil
}

// isTainted reports whether untrusted output has reached this session.
func (g *Gateway) isTainted(sessionID string) bool {
	g.taintMu.Lock()
	defer g.taintMu.Unlock()
	_, ok := g.tainted[sessionID]
	return ok
}

// taint marks a session and reports whether it was newly tainted. Entries older than a day are
// dropped, so the map doesn't grow without bound.
func (g *Gateway) taint(sessionID string) bool {
	g.taintMu.Lock()
	defer g.taintMu.Unlock()
	if _, ok := g.tainted[sessionID]; ok {
		return false
	}
	now := time.Now()
	for id, at := range g.tainted {
		if now.Sub(at) > 24*time.Hour {
			delete(g.tainted, id)
		}
	}
	g.tainted[sessionID] = now
	return true
}

// filterOutput masks secrets in the result and caps its size. It returns how many values were
// masked and whether anything was cut.
func (g *Gateway) filterOutput(res *mcp.CallToolResult) (int, bool) {
	total, cut := 0, false
	budget := g.maxOutput
	for _, c := range res.Content {
		tc, ok := c.(*mcp.TextContent)
		if !ok {
			continue
		}
		text, n := redact.Text(tc.Text)
		total += n
		var trimmed bool
		text, trimmed = redact.Cap(text, budget)
		cut = cut || trimmed
		budget -= len(text)
		if budget < 0 {
			budget = 0
		}
		tc.Text = text
	}
	if res.StructuredContent != nil {
		if raw, err := json.Marshal(res.StructuredContent); err == nil {
			masked, n := redact.Text(string(raw))
			var v any
			if n > 0 && json.Unmarshal([]byte(masked), &v) == nil {
				res.StructuredContent, total = v, total+n
			} else if n > 0 {
				res.StructuredContent = nil // can't mask it safely: drop it, the text content remains
			}
		}
	}
	return total, cut
}
