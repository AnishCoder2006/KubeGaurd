// Package proxy mirrors the tools of an upstream MCP server and forwards calls to it.
//
// Every call goes through the same checks before anything reaches the cluster:
//
//	agent identity -> role allows tool -> normalize -> policy -> audit -> forward
//
// Any failure on that path refuses the call (fail closed). Week 4 replaces the
// "approval required" refusal with a real approval flow.
package proxy

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"slices"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/agents"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/policy"
)

// Config holds what the gateway checks calls against. All fields are required.
type Config struct {
	Policy *policy.Engine
	Audit  *audit.Log
	Roles  map[string][]string // role -> tool names that role may see and call
}

type Gateway struct {
	upstream *mcp.ClientSession
	servers  map[string]*mcp.Server // one per role, holding only that role's tools
	roles    map[string][]string
	policy   *policy.Engine
	audit    *audit.Log
	log      *slog.Logger
}

// New starts the upstream MCP server as a stdio child process and mirrors its tools,
// one server per role.
func New(ctx context.Context, log *slog.Logger, cmd *exec.Cmd, cfg Config) (*Gateway, error) {
	if cfg.Policy == nil || cfg.Audit == nil || len(cfg.Roles) == 0 {
		return nil, errors.New("policy, audit log and roles are all required")
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "kubeguard-upstream", Version: "0.1.0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return nil, fmt.Errorf("connect upstream: %w", err)
	}

	g := &Gateway{
		upstream: session,
		servers:  map[string]*mcp.Server{},
		roles:    cfg.Roles,
		policy:   cfg.Policy,
		audit:    cfg.Audit,
		log:      log,
	}

	tools, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		session.Close()
		return nil, fmt.Errorf("list upstream tools: %w", err)
	}
	upstreamTools := map[string]*mcp.Tool{}
	for _, t := range tools.Tools {
		upstreamTools[t.Name] = t
	}
	for role, names := range cfg.Roles {
		s := mcp.NewServer(&mcp.Implementation{Name: "kubeguard", Version: "0.1.0"}, nil)
		var exposed, missing []string
		for _, name := range names {
			t, ok := upstreamTools[name]
			if !ok {
				missing = append(missing, name) // e.g. write tools while upstream is read-only
				continue
			}
			s.AddTool(t, g.handle(name))
			exposed = append(exposed, name)
		}
		s.AddReceivingMiddleware(g.refuseUnlisted(exposed, missing))
		g.servers[role] = s
		log.Info("role tools", "role", role, "exposed", len(exposed), "not_offered_by_upstream", missing)
	}
	log.Info("mirrored upstream tools", "upstream", len(tools.Tools), "policy_version", cfg.Policy.Version)
	return g, nil
}

// ServerFor returns the MCP server for a role, or nil for an unknown role.
func (g *Gateway) ServerFor(role string) *mcp.Server { return g.servers[role] }

// refuseUnlisted catches tools/call for tools this role's server doesn't hold. Without it the SDK
// answers "unknown tool" before any gateway code runs, and the refusal is never audited.
func (g *Gateway) refuseUnlisted(exposed, inRoleNotOffered []string) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			if method != "tools/call" {
				return next(ctx, method, req)
			}
			call, ok := req.(*mcp.CallToolRequest)
			if ok && call.Params != nil && slices.Contains(exposed, call.Params.Name) {
				return next(ctx, method, req)
			}
			var agent, tool string
			if ok {
				if call.Params != nil {
					tool = call.Params.Name
				}
				if call.Extra != nil {
					agent, _ = agents.Identity(call.Extra.TokenInfo)
				}
			}
			rule, reason := "not-in-role", "not in role"
			if slices.Contains(inRoleNotOffered, tool) {
				rule, reason = "not-offered-upstream", "tool not offered by the upstream server"
			}
			g.record(audit.Entry{
				Time: time.Now().UTC().Format(time.RFC3339Nano), Agent: agent, Tool: tool,
				PolicyVersion: g.policy.Version, Decision: string(policy.Deny), Rule: rule, Outcome: "denied",
			})
			g.log.Info("tools/call", "agent", agent, "tool", tool, "decision", policy.Deny, "rule", rule, "outcome", "denied")
			return Denied(reason), nil
		}
	}
}

// record appends an audit entry for a refusal. A failed write is logged; the call is refused anyway.
func (g *Gateway) record(e audit.Entry) {
	if err := g.audit.Append(e); err != nil {
		g.log.Error("audit append failed", "tool", e.Tool, "err", err)
	}
}

func (g *Gateway) handle(name string) mcp.ToolHandler {
	return func(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		start := time.Now()
		var agent, role string
		if req.Extra != nil {
			agent, role = agents.Identity(req.Extra.TokenInfo)
		}
		entry := audit.Entry{
			Time:          start.UTC().Format(time.RFC3339Nano),
			Agent:         agent,
			Tool:          name,
			PolicyVersion: g.policy.Version,
		}

		// refuse records a refusal and returns it. If even the audit write fails,
		// the call is still refused: no audit, no action.
		refuse := func(decision policy.Decision, rule, outcome string, res *mcp.CallToolResult) (*mcp.CallToolResult, error) {
			entry.Decision, entry.Rule, entry.Outcome = string(decision), rule, outcome
			if err := g.audit.Append(entry); err != nil {
				g.log.Error("audit append failed", "tool", name, "err", err)
			}
			g.log.Info("tools/call", "agent", agent, "tool", name, "decision", decision, "rule", rule,
				"outcome", outcome, "ms", time.Since(start).Milliseconds())
			return res, nil
		}

		if agent == "" {
			return refuse(policy.Deny, "no-identity", "denied", Denied("no agent identity"))
		}
		if !slices.Contains(g.roles[role], name) {
			return refuse(policy.Deny, "role", "denied", Denied(fmt.Sprintf("role %q may not call %s", role, name)))
		}

		reqs, err := normalize.Normalize(name, req.Params.Arguments)
		if err != nil {
			// The error text goes back to the agent only; it can quote parts of the arguments.
			return refuse(policy.Deny, "normalize", "denied", Denied("could not work out what this call does: "+err.Error()))
		}
		entry.Requests = reqs

		decision, rule := g.policy.Decide(reqs, map[string]any{"agent": agent, "role": role})
		switch decision {
		case policy.Deny:
			return refuse(decision, rule, "denied", Denied("rule "+rule))
		case policy.Approve:
			return refuse(decision, rule, "approval-required", ApprovalRequired(rule))
		case policy.Allow:
		default:
			return refuse(policy.Deny, "unknown-decision", "denied", Denied("unknown policy decision"))
		}

		// Allowed: the audit entry must be on disk before the cluster sees anything.
		entry.Decision, entry.Rule, entry.Outcome = string(decision), rule, "forwarded"
		if err := g.audit.Append(entry); err != nil {
			g.log.Error("audit append failed; refusing allowed call", "tool", name, "err", err)
			return Denied("audit log unavailable"), nil
		}

		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		res, err := g.upstream.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: req.Params.Arguments})
		outcome := "forwarded"
		if err != nil || (res != nil && res.IsError) {
			// Second entry for the same call: the first proves intent, this one records the result.
			outcome = "upstream-error"
			entry.Outcome = outcome
			if aerr := g.audit.Append(entry); aerr != nil {
				g.log.Error("audit append failed", "tool", name, "err", aerr)
			}
		}
		g.log.Info("tools/call", "agent", agent, "tool", name, "decision", decision, "rule", rule,
			"outcome", outcome, "ms", time.Since(start).Milliseconds())
		return res, err
	}
}

// Denied builds the error result every refusal uses. The replay client looks for this prefix.
func Denied(reason string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: "kubeguard: denied: " + reason}},
	}
}

// ApprovalRequired is returned for calls a human must approve. Week 4 adds the approval flow;
// until then these calls are held (not forwarded). The replay client looks for this prefix.
func ApprovalRequired(rule string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: "kubeguard: approval required: rule " + rule +
			" (approval flow not built yet; the call was not run)"}},
	}
}

func (g *Gateway) Close() error { return g.upstream.Close() }
