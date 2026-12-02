package proxy

import (
	"context"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/AnishCoder2006/kubeguard/gateway/internal/telemetry"
)

// Week 6: every agent request is a SERVER span "tools/call <tool>" carrying the gateway's
// decision; a forwarded call has a CLIENT child span for the upstream; a traceparent the agent
// sends in _meta is continued; decisions are counted.
func TestCallsAreTraced(t *testing.T) {
	spans := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(spans))
	reader := sdkmetric.NewManualReader()
	tel, err := telemetry.New(tp, sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	if err != nil {
		t.Fatal(err)
	}
	h := startWith(t, opts{tel: tel})
	op, err := h.connect(t, operatorKey)
	if err != nil {
		t.Fatal(err)
	}
	viewer, err := h.connect(t, viewerKey)
	if err != nil {
		t.Fatal(err)
	}

	// An allowed read, started inside the agent's own trace.
	const agentTrace = "4bf92f3577b34da6a3ce929d0e0e4736"
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	params := &mcp.CallToolParams{Name: "pods_list_in_namespace", Arguments: map[string]any{"namespace": "staging"}}
	params.Meta = mcp.Meta{"traceparent": "00-" + agentTrace + "-00f067aa0ba902b7-01"}
	if _, err := op.CallTool(ctx, params); err != nil {
		t.Fatal(err)
	}
	// A policy denial, and a call refused by the middleware (not in the viewer's role).
	call(t, op, "resources_get", map[string]any{"apiVersion": "v1", "kind": "Secret", "namespace": "staging", "name": "db"})
	call(t, viewer, "pods_delete", map[string]any{"namespace": "sandbox", "name": "x"})

	byName := map[string][]sdktrace.ReadOnlySpan{}
	for _, s := range spans.Ended() {
		byName[s.Name()] = append(byName[s.Name()], s)
	}
	attrs := func(s sdktrace.ReadOnlySpan) map[attribute.Key]string {
		m := map[attribute.Key]string{}
		for _, kv := range s.Attributes() {
			m[kv.Key] = kv.Value.String()
		}
		return m
	}

	list := byName["tools/call pods_list_in_namespace"]
	var server, client sdktrace.ReadOnlySpan
	for _, s := range list {
		switch s.SpanKind() {
		case trace.SpanKindServer:
			server = s
		case trace.SpanKindClient:
			client = s
		}
	}
	if server == nil || client == nil {
		t.Fatalf("want a server and a client span for the forwarded call, got %d spans", len(list))
	}
	if got := server.SpanContext().TraceID().String(); got != agentTrace {
		t.Errorf("server span trace %s, want the agent's trace %s", got, agentTrace)
	}
	if client.Parent().SpanID() != server.SpanContext().SpanID() {
		t.Error("upstream client span is not a child of the server span")
	}
	a := attrs(server)
	for k, want := range map[attribute.Key]string{
		"mcp.method.name": "tools/call", "gen_ai.tool.name": "pods_list_in_namespace",
		"kubeguard.decision": "allow", "kubeguard.rule": "allow-reads", "kubeguard.outcome": "forwarded",
		"kubeguard.agent": "op",
	} {
		if a[k] != want {
			t.Errorf("allowed call: %s = %q, want %q", k, a[k], want)
		}
	}
	if a["mcp.session.id"] == "" {
		t.Error("allowed call: no mcp.session.id")
	}
	// The audit entry carries the same trace ID, so the console can link to the trace.
	if es := h.entries(t); len(es) == 0 || es[0].TraceID != agentTrace {
		t.Errorf("audit entry trace_id = %q, want %s", func() string {
			if len(es) == 0 {
				return ""
			}
			return es[0].TraceID
		}(), agentTrace)
	}

	if s := byName["tools/call resources_get"]; len(s) != 1 || attrs(s[0])["kubeguard.rule"] != "deny-secret-access" ||
		attrs(s[0])["kubeguard.decision"] != "deny" {
		t.Errorf("secret read: want one server span denied by deny-secret-access, got %d", len(s))
	}
	if s := byName["tools/call pods_delete"]; len(s) != 1 || attrs(s[0])["kubeguard.rule"] != "not-in-role" {
		t.Errorf("out-of-role call: want one span with rule not-in-role, got %d", len(s))
	}

	var rm metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &rm); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int64{}
	seen := map[string]bool{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			seen[m.Name] = true
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok && m.Name == "kubeguard.decisions" {
				for _, dp := range sum.DataPoints {
					d, _ := dp.Attributes.Value("kubeguard.decision")
					counts[d.AsString()] += dp.Value
				}
			}
		}
	}
	if counts["allow"] != 1 || counts["deny"] != 2 {
		t.Errorf("kubeguard.decisions = %v, want allow=1 deny=2", counts)
	}
	for _, name := range []string{"mcp.server.operation.duration", "mcp.client.operation.duration"} {
		if !seen[name] {
			t.Errorf("metric %s not recorded", name)
		}
	}
}

// The kubeguard.tools.quarantined gauge (alert KubeGuardToolQuarantined) goes from 0 to 1 when a
// tool's definition changes mid-run.
func TestQuarantineGauge(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	tel, err := telemetry.New(sdktrace.NewTracerProvider(), sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	if err != nil {
		t.Fatal(err)
	}
	h := startWith(t, opts{rugPull: true, tel: tel})
	cs, err := h.connect(t, operatorKey)
	if err != nil {
		t.Fatal(err)
	}
	gauge := func() int64 {
		var rm metricdata.ResourceMetrics
		if err := reader.Collect(context.Background(), &rm); err != nil {
			t.Fatal(err)
		}
		for _, sm := range rm.ScopeMetrics {
			for _, m := range sm.Metrics {
				if g, ok := m.Data.(metricdata.Gauge[int64]); ok && m.Name == "kubeguard.tools.quarantined" {
					return g.DataPoints[0].Value
				}
			}
		}
		t.Fatal("kubeguard.tools.quarantined not recorded")
		return -1
	}
	if got := gauge(); got != 0 {
		t.Fatalf("before the rug pull: %d quarantined", got)
	}
	call(t, cs, "pods_list_in_namespace", map[string]any{"namespace": "staging"}) // the upstream swaps the description here
	call(t, cs, "pods_list_in_namespace", map[string]any{"namespace": "staging"}) // refused: quarantined
	if got := gauge(); got != 1 {
		t.Fatalf("after the rug pull: %d quarantined, want 1", got)
	}
}
