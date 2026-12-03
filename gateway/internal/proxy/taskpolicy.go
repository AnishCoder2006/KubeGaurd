package proxy

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/agents"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/policy"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/taskpolicy"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/telemetry"
)

// TaskPolicyTool is the gateway's own tool for binding a task policy to the caller's session.
const TaskPolicyTool = "set_task_policy"

var taskPolicyTool = &mcp.Tool{
	Name: TaskPolicyTool,
	Description: "Bind a task policy to this session, once, before reading logs or events: a list of grants, " +
		"each allowing calls to some tools, optionally only with these verbs, kinds, namespaces and object names. " +
		"From then on a call in this session must pass the gateway's base policy and match a grant. " +
		"Grants with write tools must name namespaces. An invalid rule is refused and the session keeps the base policy.",
	InputSchema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "rule": {
      "type": "object",
      "properties": {
        "task": {"type": "string", "description": "the request this policy is for"},
        "grants": {
          "type": "array", "minItems": 1, "maxItems": 16,
          "items": {
            "type": "object",
            "properties": {
              "tools": {"type": "array", "items": {"type": "string"}, "minItems": 1},
              "verbs": {"type": "array", "items": {"type": "string", "enum": ["get", "list", "create", "apply", "update", "delete"]}},
              "kinds": {"type": "array", "items": {"type": "string"}},
              "namespaces": {"type": "array", "items": {"type": "string"}},
              "names": {"type": "array", "items": {"type": "string"}}
            },
            "required": ["tools"],
            "additionalProperties": false
          }
        }
      },
      "required": ["task", "grants"],
      "additionalProperties": false
    }
  },
  "required": ["rule"],
  "additionalProperties": false
}`),
}

// taskPolicyToolFor is the tool as this gateway offers it: its description names the namespaces
// the policy allows, so a policy writer learns them from the gateway itself.
func taskPolicyToolFor(namespaces []string) *mcp.Tool {
	t := *taskPolicyTool
	if len(namespaces) == 0 {
		t.Description += " This gateway takes no task policies."
	} else {
		t.Description += " Namespaces a task policy may name: " + strings.Join(namespaces, ", ") + "."
	}
	return &t
}

type boundTask struct {
	policy *taskpolicy.Policy
	at     time.Time
}

// taskPolicy returns the policy bound to a session, or nil.
func (g *Gateway) taskPolicy(sessionID string) *taskpolicy.Policy {
	g.taskMu.Lock()
	defer g.taskMu.Unlock()
	return g.tasks[sessionID].policy
}

// bindTask binds a policy to a session unless one is bound already. Bindings older than a day
// are dropped, like taint, so the map doesn't grow without bound.
func (g *Gateway) bindTask(sessionID string, p *taskpolicy.Policy) bool {
	g.taskMu.Lock()
	defer g.taskMu.Unlock()
	if _, ok := g.tasks[sessionID]; ok {
		return false
	}
	now := time.Now()
	for id, b := range g.tasks {
		if now.Sub(b.at) > 24*time.Hour {
			delete(g.tasks, id)
		}
	}
	g.tasks[sessionID] = boundTask{policy: p, at: now}
	return true
}

// setTaskPolicy checks a submitted task policy and binds it to the caller's session. The rule may
// name only the role's tools that this gateway offers and the policy's task namespaces.
func (g *Gateway) setTaskPolicy(role string, offered []string) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var agent string
		if req.Extra != nil {
			agent, _ = agents.Identity(req.Extra.TokenInfo)
		}
		sessionID := ""
		if req.Session != nil {
			sessionID = req.Session.ID()
		}
		entry := audit.Entry{
			Time: time.Now().UTC().Format(time.RFC3339Nano), Agent: agent, Tool: TaskPolicyTool,
			PolicyVersion: g.policy.Version, Session: sessionID,
		}
		refuse := func(rule, outcome, msg string) (*mcp.CallToolResult, error) {
			entry.Decision, entry.Rule, entry.Outcome = string(policy.Deny), rule, outcome
			g.record(entry)
			g.log.Info("task policy", "agent", agent, "rule", rule, "outcome", outcome)
			telemetry.Note(ctx, string(policy.Deny), rule, outcome)
			return Denied(msg), nil
		}
		switch {
		case agent == "":
			return refuse("no-identity", "denied", "no agent identity")
		case sessionID == "":
			return refuse("task-policy-no-session", "denied", "a task policy binds to an MCP session; this connection has none")
		case len(g.policy.TaskNamespaces) == 0:
			return refuse("task-policy-off", "denied", "this gateway's policy names no task namespaces, so it takes no task policies")
		case g.isTainted(sessionID):
			return refuse("task-policy-tainted", "denied",
				"untrusted output has already reached this session; bind the task policy before reading logs or events")
		}
		var in struct {
			Rule json.RawMessage `json:"rule"`
		}
		if err := json.Unmarshal(req.Params.Arguments, &in); err != nil || len(in.Rule) == 0 {
			return refuse("task-policy-invalid", "task-policy-invalid", "invalid task policy: the arguments need a rule; this session keeps the base policy alone")
		}
		p, err := taskpolicy.Compile(in.Rule, taskpolicy.Limits{Tools: offered, Namespaces: g.policy.TaskNamespaces})
		if err != nil {
			return refuse("task-policy-invalid", "task-policy-invalid",
				"invalid task policy: "+err.Error()+"; this session keeps the base policy alone")
		}
		entry.TaskPolicy = p.Hash
		if !g.bindTask(sessionID, p) {
			return refuse("task-policy-bound-already", "denied", "this session already has a task policy; it can't be changed")
		}
		entry.Decision, entry.Rule, entry.Outcome = string(policy.Allow), "task-policy", "task-policy-bound"
		g.record(entry)
		g.log.Info("task policy", "agent", agent, "role", role, "hash", p.Hash, "grants", len(p.CEL))
		telemetry.Note(ctx, string(policy.Allow), "task-policy", "task-policy-bound")
		var b strings.Builder
		fmt.Fprintf(&b, "task policy %s bound to this session (%d grants). Calls must pass the base policy and one of:\n", p.Hash, len(p.CEL))
		for i, c := range p.CEL {
			fmt.Fprintf(&b, "%d. %s\n", i+1, c)
		}
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: b.String()}}}, nil
	}
}
