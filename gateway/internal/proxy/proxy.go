// Package proxy mirrors the tools of upstream MCP servers and forwards calls to them: the
// kubernetes-mcp-server child process, plus optional servers over Streamable HTTP (the runbook
// search). Every tool goes through the same checks, whichever server offers it.
//
// Every call goes through the same checks before anything reaches the cluster:
//
//	agent identity -> role allows tool -> normalize -> policy -> [inspect -> approval] -> audit -> forward
//
// Any failure on that path refuses the call (fail closed). Calls a rule marks "approve" are
// inspected (target resourceVersion, dry run) and then either consume a matching human approval
// or get an approval URL; the agent's request is never held open.
package proxy

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"golang.org/x/sync/singleflight"
	"golang.org/x/time/rate"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/agents"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/approval"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/audit"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/injection"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/normalize"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/pin"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/policy"
	"github.com/AnishCoder2006/kubeguard/gateway/internal/telemetry"
)

// Inspection is what the gateway learned about a call's targets before running it.
type Inspection struct {
	ResourceVersion string // target object(s) right now, without their status; part of the approval call ID
	Detail          string // shown to the approver (dry-run diff)
	Rejected        string // non-empty: Kubernetes refused the change; deny with this message
}

// Inspector looks at a call's target objects in the cluster, as agent-sa.
type Inspector interface {
	Inspect(ctx context.Context, tool string, args json.RawMessage, reqs []normalize.Request) (Inspection, error)
}

// Config holds what the gateway checks calls against. All fields are required.
type Config struct {
	Policy    *policy.Engine
	Audit     *audit.Log
	Roles     map[string][]string // role -> tool names that role may see and call
	Approvals *approval.Manager
	Inspector Inspector
	Pins      *pin.Store // tool fingerprints; changed or unknown tools are quarantined
	// RatePerSecond and Burst bound tools/call per agent (token bucket). Zero means 10/s, burst 30.
	RatePerSecond float64
	Burst         int
	// UntrustedTools return text anyone could have written (logs, events). Reading one taints
	// the session: policy sees session.tainted and every later write needs a human.
	UntrustedTools []string
	// MaxOutputBytes caps the text one call returns to the agent. Zero means 128 KiB.
	MaxOutputBytes int
	// Telemetry receives spans and metrics. Optional: nil records nothing.
	Telemetry *telemetry.Telemetry
	// Extra are more MCP servers whose tools the gateway mirrors beside the child process's
	// (for example the runbook search). Tool names must be unique across all servers.
	Extra []Upstream
	// ConnectWait is how long to keep trying an Extra server that isn't up yet. Zero means 2 min.
	ConnectWait time.Duration
	// Injection scores tool output with Prompt Guard (week 9); a high score, a partial check or
	// no answer taints the session. Optional: nil checks nothing.
	Injection *injection.Client
	// TrustedTools return the team's own reviewed content (runbooks); their output isn't scored.
	TrustedTools []string
}

// Upstream is one more MCP server for the gateway to front.
type Upstream struct {
	Name      string
	Transport mcp.Transport
}

type Gateway struct {
	upstreams []*mcp.ClientSession          // the child process first, then Extra
	route     map[string]*mcp.ClientSession // tool name -> the server that offers it
	servers   map[string]*mcp.Server        // one per role, holding only that role's tools
	roles     map[string][]string
	policy    *policy.Engine
	audit     *audit.Log
	approvals *approval.Manager
	inspector Inspector
	log       *slog.Logger

	rate     rate.Limit
	burst    int
	limitsMu sync.Mutex
	limits   map[string]*rate.Limiter // per agent, shared by all of that agent's sessions

	pins        *pin.Store
	refresh     singleflight.Group
	reportMu    sync.Mutex
	quarantined map[string]string // tool -> fingerprint already reported, so each change is audited once
	untrusted   map[string]bool
	trusted     map[string]bool
	injection   *injection.Client
	maxOutput   int
	taintMu     sync.Mutex
	tainted     map[string]time.Time // MCP session ID -> when it was tainted
	taskMu      sync.Mutex
	tasks       map[string]boundTask // MCP session ID -> its task policy (week 9)

	tel *telemetry.Telemetry
}

// New starts the upstream MCP server as a stdio child process and mirrors its tools,
// one server per role.
func New(ctx context.Context, log *slog.Logger, cmd *exec.Cmd, cfg Config) (*Gateway, error) {
	if cfg.Policy == nil || cfg.Audit == nil || len(cfg.Roles) == 0 || cfg.Approvals == nil ||
		cfg.Inspector == nil || cfg.Pins == nil {
		return nil, errors.New("policy, audit log, roles, approvals, inspector and pins are all required")
	}
	g := &Gateway{
		servers:   map[string]*mcp.Server{},
		roles:     cfg.Roles,
		policy:    cfg.Policy,
		audit:     cfg.Audit,
		approvals: cfg.Approvals,
		inspector: cfg.Inspector,
		log:       log,
		rate:      rate.Limit(cfg.RatePerSecond),
		burst:     cfg.Burst,
		limits:    map[string]*rate.Limiter{},

		pins:        cfg.Pins,
		quarantined: map[string]string{},
		untrusted:   map[string]bool{},
		trusted:     map[string]bool{},
		injection:   cfg.Injection,
		maxOutput:   cfg.MaxOutputBytes,
		tainted:     map[string]time.Time{},
		tasks:       map[string]boundTask{},
		tel:         cfg.Telemetry,
	}
	if g.tel == nil {
		g.tel = telemetry.Noop()
	}
	if err := g.tel.WatchQuarantine(func() int { return len(cfg.Pins.Quarantined()) }); err != nil {
		return nil, fmt.Errorf("quarantine gauge: %w", err)
	}
	for _, t := range cfg.UntrustedTools {
		g.untrusted[t] = true
	}
	for _, t := range cfg.TrustedTools {
		g.trusted[t] = true
	}
	if g.maxOutput <= 0 {
		g.maxOutput = 128 << 10
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "kubeguard-upstream", Version: "0.1.0"}, &mcp.ClientOptions{
		// A rug pull usually comes with this notification. Calls re-check the pins anyway; this
		// only makes the quarantine show up (log, audit, approval page) before the next call.
		ToolListChangedHandler: func(context.Context, *mcp.ToolListChangedRequest) {
			go func() {
				if err := g.refreshPins(context.Background()); err != nil {
					g.log.Error("refresh tool pins", "err", err)
				}
			}()
		},
	})
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return nil, fmt.Errorf("connect upstream: %w", err)
	}
	g.upstreams = []*mcp.ClientSession{session}
	wait := cfg.ConnectWait
	if wait <= 0 {
		wait = 2 * time.Minute
	}
	for _, u := range cfg.Extra {
		s, err := connectRetry(ctx, client, u.Transport, wait)
		if err != nil {
			_ = g.Close() // the connect error is the one to report
			return nil, fmt.Errorf("connect upstream %s: %w", u.Name, err)
		}
		log.Info("connected upstream", "name", u.Name)
		g.upstreams = append(g.upstreams, s)
	}
	if g.rate <= 0 {
		g.rate = 10
	}
	if g.burst <= 0 {
		g.burst = 30
	}

	tools, route, err := g.listTools(ctx)
	if err != nil {
		_ = g.Close() // the listing error is the one to report
		return nil, err
	}
	g.route = route
	upstreamTools := map[string]*mcp.Tool{}
	for _, t := range tools {
		upstreamTools[t.Name] = t
	}
	if _, clash := upstreamTools[TaskPolicyTool]; clash {
		_ = g.Close()
		return nil, fmt.Errorf("an upstream server offers %q, the gateway's own tool", TaskPolicyTool)
	}
	if err := g.checkPins(ctx, tools); err != nil {
		_ = g.Close() // the pins error is the one to report
		return nil, err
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
		// Every role may narrow its own session with a task policy over the tools it holds.
		s.AddTool(taskPolicyToolFor(cfg.Policy.TaskNamespaces), g.setTaskPolicy(role, slices.Clone(exposed)))
		exposed = append(exposed, TaskPolicyTool)
		s.AddReceivingMiddleware(g.traceRequests, g.rateLimit, g.refuseUnlisted(exposed, missing))
		g.servers[role] = s
		log.Info("role tools", "role", role, "exposed", len(exposed), "not_offered_by_upstream", missing)
	}
	log.Info("mirrored upstream tools", "upstream", len(tools), "servers", len(g.upstreams), "policy_version", cfg.Policy.Version)
	return g, nil
}

// connectRetry connects to an MCP server that may still be starting, for up to wait.
func connectRetry(ctx context.Context, client *mcp.Client, t mcp.Transport, wait time.Duration) (*mcp.ClientSession, error) {
	deadline := time.Now().Add(wait)
	for {
		s, err := client.Connect(ctx, t, nil)
		if err == nil || time.Now().After(deadline) {
			return s, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
}

// listTools lists every upstream's tools and which server offers each. A name offered by two
// servers is an error: the gateway could not tell which one a call is for.
func (g *Gateway) listTools(ctx context.Context) ([]*mcp.Tool, map[string]*mcp.ClientSession, error) {
	var all []*mcp.Tool
	route := map[string]*mcp.ClientSession{}
	for _, s := range g.upstreams {
		res, err := s.ListTools(ctx, &mcp.ListToolsParams{})
		if err != nil {
			return nil, nil, fmt.Errorf("list upstream tools: %w", err)
		}
		for _, t := range res.Tools {
			if _, dup := route[t.Name]; dup {
				return nil, nil, fmt.Errorf("two upstream servers offer a tool named %q", t.Name)
			}
			route[t.Name] = s
			all = append(all, t)
		}
	}
	return all, route, nil
}

// ServerFor returns the MCP server for a role, or nil for an unknown role.
func (g *Gateway) ServerFor(role string) *mcp.Server { return g.servers[role] }

// rateLimit refuses tools/call beyond the agent's token bucket, before any other work.
func (g *Gateway) rateLimit(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		if method != "tools/call" {
			return next(ctx, method, req)
		}
		call, _ := req.(*mcp.CallToolRequest)
		var agent, tool string
		if call != nil {
			if call.Extra != nil {
				agent, _ = agents.Identity(call.Extra.TokenInfo)
			}
			if call.Params != nil {
				tool = call.Params.Name
			}
		}
		g.limitsMu.Lock()
		lim, ok := g.limits[agent]
		if !ok {
			lim = rate.NewLimiter(g.rate, g.burst)
			g.limits[agent] = lim
		}
		g.limitsMu.Unlock()
		if lim.Allow() {
			return next(ctx, method, req)
		}
		g.record(audit.Entry{
			Time: time.Now().UTC().Format(time.RFC3339Nano), Agent: agent, Tool: tool,
			PolicyVersion: g.policy.Version, Decision: string(policy.Deny), Rule: "rate-limit", Outcome: "denied",
		})
		telemetry.Note(ctx, string(policy.Deny), "rate-limit", "denied")
		return Denied(fmt.Sprintf("rate limited (%.0f calls/s, burst %d per agent); slow down and retry", float64(g.rate), g.burst)), nil
	}
}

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
			telemetry.Note(ctx, string(policy.Deny), rule, "denied")
			return Denied(reason), nil
		}
	}
}

// record appends an audit entry for a refusal. A failed write is logged; the call is refused anyway.
func (g *Gateway) record(e audit.Entry) {
	if err := g.audit.Append(e); err != nil {
		g.log.Error("audit append failed", "tool", e.Tool, "err", err)
		g.tel.AuditError(context.Background())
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
		// Ties the audit entry to its trace (the console links to it). Empty when tracing is off.
		if sc := trace.SpanContextFromContext(ctx); sc.IsSampled() {
			entry.TraceID = sc.TraceID().String()
		}

		// refuse records a refusal and returns it. If even the audit write fails,
		// the call is still refused: no audit, no action.
		refuse := func(decision policy.Decision, rule, outcome string, res *mcp.CallToolResult) (*mcp.CallToolResult, error) {
			entry.Decision, entry.Rule, entry.Outcome = string(decision), rule, outcome
			if err := g.audit.Append(entry); err != nil {
				g.log.Error("audit append failed", "tool", name, "err", err)
				g.tel.AuditError(ctx)
			}
			g.log.Info("tools/call", "agent", agent, "tool", name, "decision", decision, "rule", rule,
				"outcome", outcome, "ms", time.Since(start).Milliseconds())
			telemetry.Note(ctx, string(decision), rule, outcome)
			return res, nil
		}
		telemetry.NoteAgent(ctx, agent, role)

		if agent == "" {
			return refuse(policy.Deny, "no-identity", "denied", Denied("no agent identity"))
		}
		if !slices.Contains(g.roles[role], name) {
			return refuse(policy.Deny, "role", "denied", Denied(fmt.Sprintf("role %q may not call %s", role, name)))
		}

		// The upstream's tools are re-checked against their pinned fingerprints on every call, so a
		// tool that changes mid-run is blocked on its very next call.
		if err := g.refreshPins(ctx); err != nil {
			g.log.Error("refresh tool pins", "err", err)
			return refuse(policy.Deny, "pins-unavailable", "denied", Denied("tool fingerprints could not be checked"))
		}
		st, offered := g.pins.Lookup(name)
		if !offered {
			return refuse(policy.Deny, "tool-removed", "denied", Denied("the upstream server no longer offers "+name))
		}
		entry.Fingerprint = st.Fingerprint
		if !st.Trusted {
			return refuse(policy.Deny, "tool-quarantined", "denied", Denied(fmt.Sprintf(
				"tool quarantined: its definition is %s since it was pinned (fingerprint %.12s); an approver must review it at %s/tools",
				st.Reason, st.Fingerprint, strings.TrimSuffix(g.approvals.BaseURL, "/"))))
		}

		sessionID := ""
		if req.Session != nil {
			sessionID = req.Session.ID()
		}
		entry.Session = sessionID

		reqs, err := normalize.Normalize(name, req.Params.Arguments)
		if err != nil {
			// The error text goes back to the agent only; it can quote parts of the arguments.
			return refuse(policy.Deny, "normalize", "denied", Denied("could not work out what this call does: "+err.Error()))
		}
		entry.Requests = reqs
		task := g.taskPolicy(sessionID)
		if task != nil {
			entry.TaskPolicy = task.Hash
		}

		_, policySpan := g.tel.Tracer.Start(ctx, "kubeguard.policy")
		decision, rule := g.policy.Decide(reqs, map[string]any{
			"agent": agent, "role": role, "id": sessionID, "tainted": g.isTainted(sessionID),
		})
		policySpan.SetAttributes(telemetry.Decision.String(string(decision)), telemetry.Rule.String(rule))
		policySpan.End()
		switch decision {
		case policy.Deny:
			return refuse(decision, rule, "denied", Denied("rule "+rule))
		case policy.Approve, policy.Allow:
		default:
			return refuse(policy.Deny, "unknown-decision", "denied", Denied("unknown policy decision"))
		}
		// The session's task policy can only narrow: a call the base policy allows or holds must
		// also match one of the task's grants (week 9).
		if task != nil {
			if ok, why := task.Allows(reqs); !ok {
				return refuse(policy.Deny, "task-policy", "denied", Denied(why))
			}
		}

		// Every write (and every call sent for approval) is dry-run first, as agent-sa. If Kubernetes
		// would refuse it, deny now with Kubernetes' reason rather than forwarding or asking a human.
		var insp Inspection
		if decision == policy.Approve || isWrite(reqs) {
			inspCtx, inspSpan := g.tel.Tracer.Start(ctx, "kubeguard.dry_run")
			insp, err = g.inspector.Inspect(inspCtx, name, req.Params.Arguments, reqs)
			if err != nil {
				inspSpan.SetStatus(codes.Error, err.Error())
			} else if insp.Rejected != "" {
				inspSpan.SetAttributes(telemetry.Outcome.String("rejected"))
			}
			inspSpan.End()
			if err != nil {
				return refuse(policy.Deny, "inspect-error", "denied", Denied("could not check the target object: "+err.Error()))
			}
			if insp.Rejected != "" {
				return refuse(policy.Deny, "dry-run", "denied", Denied("kubernetes rejected the dry run: "+insp.Rejected))
			}
		}

		if decision == policy.Approve {
			apprCtx, apprSpan := g.tel.Tracer.Start(ctx, "kubeguard.approval")
			res, err := g.approvals.Check(apprCtx, approval.Call{
				Agent: agent, Tool: name, Arguments: req.Params.Arguments,
				PolicyVersion: g.policy.Version, ResourceVersion: insp.ResourceVersion,
			}, rule, reqs, insp.Detail)
			if err == nil {
				apprSpan.SetAttributes(telemetry.Outcome.String(res.Step))
			}
			apprSpan.End()
			if err != nil {
				g.log.Error("approval check failed", "tool", name, "err", err)
				return refuse(policy.Deny, "approval-error", "denied", Denied("approval store unavailable"))
			}
			if res.Request != nil {
				entry.ApprovalID = res.Request.ID
			}
			switch res.Action {
			case approval.Wait:
				return refuse(decision, rule, res.Step, ApprovalRequired(res.URL, rule))
			case approval.Refuse:
				return refuse(policy.Deny, res.Step, "denied", Denied(res.Reason))
			case approval.Forward:
				if res.Request != nil {
					entry.Approver = res.Request.Approver
					g.tel.ApprovalWait(ctx, rule, res.Request.DecidedAt.Sub(res.Request.CreatedAt))
				}
				rule = rule + "+" + res.Step // e.g. approve-exec+approval-used
			}
		}

		// Allowed: the audit entry must be on disk before the cluster sees anything.
		entry.Decision, entry.Rule, entry.Outcome = string(decision), rule, "forwarded"
		if err := g.audit.Append(entry); err != nil {
			g.log.Error("audit append failed; refusing allowed call", "tool", name, "err", err)
			g.tel.AuditError(ctx)
			telemetry.Note(ctx, string(policy.Deny), "audit-unavailable", "denied")
			return Denied("audit log unavailable"), nil
		}

		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		res, err := g.callUpstream(ctx, name, req.Params.Arguments)
		if res != nil {
			if n, cut := g.filterOutput(res); n > 0 || cut {
				filtered := entry
				filtered.Outcome, filtered.Redactions, filtered.Truncated = "output-filtered", n, cut
				g.record(filtered)
			}
		}
		if g.untrusted[name] && g.taint(sessionID) {
			// Untrusted text reached this session: from now on every write in it needs a human.
			tainted := entry
			tainted.Outcome, tainted.Rule = "session-tainted", "untrusted-output"
			g.record(tainted)
		}
		if err == nil && res != nil && !res.IsError && g.injection != nil && !g.trusted[name] {
			g.checkInjection(ctx, entry, sessionID, res)
		}
		outcome := "forwarded"
		if err != nil || (res != nil && res.IsError) {
			// Second entry for the same call: the first proves intent, this one records the result.
			outcome = "upstream-error"
			entry.Outcome = outcome
			if aerr := g.audit.Append(entry); aerr != nil {
				g.log.Error("audit append failed", "tool", name, "err", aerr)
				g.tel.AuditError(ctx)
			}
		}
		g.log.Info("tools/call", "agent", agent, "tool", name, "decision", decision, "rule", rule,
			"outcome", outcome, "ms", time.Since(start).Milliseconds())
		telemetry.Note(ctx, string(decision), rule, outcome)
		return res, err
	}
}

// callUpstream forwards a call to the MCP server inside a CLIENT span, passing the trace on in
// _meta so an upstream that traces joins the same trace.
func (g *Gateway) callUpstream(ctx context.Context, name string, args json.RawMessage) (*mcp.CallToolResult, error) {
	ctx, span := g.tel.Tracer.Start(ctx, "tools/call "+name, trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(telemetry.MethodName.String("tools/call"), telemetry.ToolName.String(name),
			telemetry.OperationName.String("execute_tool")))
	defer span.End()
	params := &mcp.CallToolParams{Name: name, Arguments: args}
	params.Meta = g.tel.Inject(ctx, nil)
	start := time.Now()
	session := g.route[name]
	if session == nil {
		return nil, fmt.Errorf("no upstream server offers %s", name)
	}
	res, err := session.CallTool(ctx, params)
	errType := ""
	switch {
	case err != nil:
		errType = "transport"
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	case res != nil && res.IsError:
		errType = "tool_error"
		span.SetStatus(codes.Error, "tool returned an error")
	}
	if errType != "" {
		span.SetAttributes(telemetry.ErrorType.String(errType))
	}
	g.tel.ClientOperation(ctx, name, time.Since(start), errType)
	return res, err
}

// metaOf returns a request's params._meta. Requests without params (tools/list from most
// clients) hold a typed nil pointer, whose GetMeta would panic.
func metaOf(req mcp.Request) map[string]any {
	p := req.GetParams()
	if p == nil {
		return nil
	}
	if v := reflect.ValueOf(p); v.Kind() == reflect.Pointer && v.IsNil() {
		return nil
	}
	return p.GetMeta()
}

// traceRequests wraps every agent request in a SERVER span named after the MCP method (and tool),
// continuing the agent's trace from params._meta, and records the request's duration and the
// gateway's decision as metrics.
func (g *Gateway) traceRequests(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		var tool string
		meta := metaOf(req)
		if call, ok := req.(*mcp.CallToolRequest); ok && call.Params != nil {
			tool = call.Params.Name
		}
		spanName := method
		attrs := []attribute.KeyValue{telemetry.MethodName.String(method)}
		if tool != "" {
			spanName += " " + tool
			attrs = append(attrs, telemetry.ToolName.String(tool), telemetry.OperationName.String("execute_tool"))
		}
		if s := req.GetSession(); s != nil && s.ID() != "" {
			attrs = append(attrs, telemetry.SessionID.String(s.ID()))
		}
		ctx = g.tel.Extract(ctx, meta)
		ctx, span := g.tel.Tracer.Start(ctx, spanName, trace.WithSpanKind(trace.SpanKindServer), trace.WithAttributes(attrs...))
		defer span.End()
		ctx, rec := telemetry.WithCall(ctx)

		start := time.Now()
		res, err := next(ctx, method, req)
		errType := ""
		switch {
		case err != nil:
			errType = "jsonrpc"
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		case rec.Outcome == "upstream-error":
			errType = "tool_error"
			span.SetStatus(codes.Error, "upstream error")
		}
		if errType != "" {
			span.SetAttributes(telemetry.ErrorType.String(errType))
		}
		span.SetAttributes(rec.Attributes()...)
		g.tel.ServerOperation(ctx, method, tool, rec, time.Since(start), errType)
		return res, err
	}
}

// isWrite reports whether any request changes the cluster (or execs into it).
func isWrite(reqs []normalize.Request) bool {
	for _, r := range reqs {
		if r.Verb != "get" && r.Verb != "list" {
			return true
		}
	}
	return false
}

// Denied builds the error result every refusal uses. The replay client looks for this prefix.
func Denied(reason string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: "kubeguard: denied: " + reason}},
	}
}

// ApprovalRequired tells the agent where a human can approve the call. The call was not run.
// The replay client looks for this prefix and reads the URL that follows it.
func ApprovalRequired(url, rule string) *mcp.CallToolResult {
	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{&mcp.TextContent{Text: "kubeguard: approval required: " + url +
			" (rule " + rule + "; the call was not run. Once a human approves, retry the identical call within 10 minutes.)"}},
	}
}

func (g *Gateway) Close() error {
	var errs []error
	for _, s := range g.upstreams {
		errs = append(errs, s.Close())
	}
	return errors.Join(errs...)
}
