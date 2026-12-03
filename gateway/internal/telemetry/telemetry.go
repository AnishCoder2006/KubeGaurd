// Package telemetry exports the gateway's traces and metrics (week 6).
//
// Span and metric names follow the OpenTelemetry MCP semantic conventions (Development status):
// a SERVER span "tools/call <tool>" per agent request with mcp.method.name and gen_ai.tool.name,
// a CLIENT span of the same name for the forwarded upstream call, and the
// mcp.server.operation.duration / mcp.client.operation.duration histograms in seconds. The
// gateway's own outcome rides on kubeguard.* attributes: decision, rule, outcome, agent.
//
// Where it goes:
//   - traces: OTLP/HTTP when OTEL_EXPORTER_OTLP_ENDPOINT or OTEL_EXPORTER_OTLP_TRACES_ENDPOINT is set
//     (Tempo in-cluster, grafana/otel-lgtm on a laptop);
//   - metrics: a Prometheus /metrics handler when Options.Prometheus is set (Prometheus scrapes it,
//     in-cluster), and/or OTLP when OTEL_EXPORTER_OTLP_ENDPOINT or _METRICS_ENDPOINT is set.
//
// The standard OTEL_* variables configure the exporters. Telemetry never decides anything: an
// exporter that is down only loses data, it never refuses or delays a call.
package telemetry

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	otelprom "go.opentelemetry.io/otel/exporters/prometheus"
	"go.opentelemetry.io/otel/metric"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

const scope = "github.com/AnishCoder2006/kubeguard/gateway"

// Attribute keys. The mcp.* and gen_ai.* ones come from the OTel MCP / GenAI conventions.
const (
	MethodName    = attribute.Key("mcp.method.name")
	SessionID     = attribute.Key("mcp.session.id")
	ToolName      = attribute.Key("gen_ai.tool.name")
	OperationName = attribute.Key("gen_ai.operation.name")
	ErrorType     = attribute.Key("error.type")
	Agent         = attribute.Key("kubeguard.agent")
	Role          = attribute.Key("kubeguard.role")
	Decision      = attribute.Key("kubeguard.decision")
	Rule          = attribute.Key("kubeguard.rule")
	Outcome       = attribute.Key("kubeguard.outcome")
	// InjectionScore is Prompt Guard's score for one tool output (week 9).
	InjectionScore = attribute.Key("kubeguard.injection.score")
)

// Telemetry holds the tracer and the instruments the gateway records into.
type Telemetry struct {
	Tracer     trace.Tracer
	Propagator propagation.TextMapPropagator

	serverDuration metric.Float64Histogram
	clientDuration metric.Float64Histogram
	decisions      metric.Int64Counter
	approvalWait   metric.Float64Histogram
	auditErrors    metric.Int64Counter
	injection      metric.Int64Counter
	meter          metric.Meter
	shutdown       []func(context.Context) error

	// MetricsHandler serves /metrics in the Prometheus format; nil unless Options.Prometheus.
	MetricsHandler http.Handler
}

// Options choose the exporters beyond what the OTEL_* environment variables turn on.
type Options struct {
	Prometheus bool // serve metrics for Prometheus to scrape (MetricsHandler)
}

func anyEnv(keys ...string) bool {
	for _, k := range keys {
		if os.Getenv(k) != "" {
			return true
		}
	}
	return false
}

func otlpTraces() bool {
	return anyEnv("OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT")
}

func otlpMetrics() bool {
	return anyEnv("OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT")
}

// Enabled reports whether an OTLP endpoint is configured in the environment.
func Enabled() bool { return otlpTraces() || otlpMetrics() }

// New records into the given providers (tests use in-memory ones).
func New(tp trace.TracerProvider, mp metric.MeterProvider) (*Telemetry, error) { return build(tp, mp) }

// Noop records nothing. Tests and a gateway without an OTLP endpoint use it.
func Noop() *Telemetry {
	t, _ := build(tracenoop.NewTracerProvider(), metricnoop.NewMeterProvider())
	return t
}

// Setup starts the exporters that are configured (see the package comment), and returns Noop when
// none is.
func Setup(ctx context.Context, version string, opts Options) (*Telemetry, error) {
	if !otlpTraces() && !otlpMetrics() && !opts.Prometheus {
		return Noop(), nil
	}
	res, err := resource.New(ctx,
		resource.WithAttributes(
			attribute.String("service.name", "kubeguard-gateway"),
			attribute.String("service.version", version),
		),
		resource.WithFromEnv(), // OTEL_SERVICE_NAME, OTEL_RESOURCE_ATTRIBUTES win
		resource.WithTelemetrySDK(),
	)
	if err != nil {
		return nil, err
	}
	var shutdown []func(context.Context) error

	var tp trace.TracerProvider = tracenoop.NewTracerProvider()
	if otlpTraces() {
		traceExp, err := otlptracehttp.New(ctx)
		if err != nil {
			return nil, err
		}
		sdktp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(traceExp), sdktrace.WithResource(res))
		otel.SetTracerProvider(sdktp)
		tp, shutdown = sdktp, append(shutdown, sdktp.Shutdown)
	}

	var readers []sdkmetric.Option
	var handler http.Handler
	if otlpMetrics() {
		metricExp, err := otlpmetrichttp.New(ctx)
		if err != nil {
			return nil, err
		}
		readers = append(readers, sdkmetric.WithReader(sdkmetric.NewPeriodicReader(metricExp, sdkmetric.WithInterval(15*time.Second))))
	}
	if opts.Prometheus {
		// Its own registry (not the global one), with the Go runtime and process collectors next to
		// the gateway's metrics: memory, goroutines, GC, open file descriptors.
		reg := prometheus.NewRegistry()
		reg.MustRegister(collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
		promExp, err := otelprom.New(otelprom.WithRegisterer(reg))
		if err != nil {
			return nil, err
		}
		readers = append(readers, sdkmetric.WithReader(promExp))
		handler = promhttp.HandlerFor(reg, promhttp.HandlerOpts{Registry: reg})
	}
	var mp metric.MeterProvider = metricnoop.NewMeterProvider()
	if len(readers) > 0 {
		sdkmp := sdkmetric.NewMeterProvider(append(readers, sdkmetric.WithResource(res))...)
		otel.SetMeterProvider(sdkmp)
		mp, shutdown = sdkmp, append(shutdown, sdkmp.Shutdown)
	}

	t, err := build(tp, mp)
	if err != nil {
		return nil, err
	}
	t.shutdown, t.MetricsHandler = shutdown, handler
	return t, nil
}

func build(tp trace.TracerProvider, mp metric.MeterProvider) (*Telemetry, error) {
	meter := mp.Meter(scope)
	// Buckets suggested by the MCP conventions for operation durations.
	buckets := metric.WithExplicitBucketBoundaries(0.01, 0.02, 0.05, 0.1, 0.2, 0.5, 1, 2, 5, 10, 30, 60, 120, 300)
	t := &Telemetry{
		Tracer:     tp.Tracer(scope),
		Propagator: propagation.TraceContext{},
	}
	var errs [6]error
	t.meter = meter
	t.serverDuration, errs[0] = meter.Float64Histogram("mcp.server.operation.duration", metric.WithUnit("s"),
		metric.WithDescription("MCP request duration as seen by the gateway (agent side)"), buckets)
	t.clientDuration, errs[1] = meter.Float64Histogram("mcp.client.operation.duration", metric.WithUnit("s"),
		metric.WithDescription("Duration of calls the gateway forwarded to the upstream MCP server"), buckets)
	t.decisions, errs[2] = meter.Int64Counter("kubeguard.decisions", metric.WithUnit("{call}"),
		metric.WithDescription("tools/call requests by gateway decision, rule and outcome"))
	t.approvalWait, errs[3] = meter.Float64Histogram("kubeguard.approval.wait", metric.WithUnit("s"),
		metric.WithDescription("Time from an approval request to the human's decision, for approvals that were used"),
		metric.WithExplicitBucketBoundaries(5, 15, 30, 60, 120, 300, 600))
	t.auditErrors, errs[4] = meter.Int64Counter("kubeguard.audit.errors", metric.WithUnit("{error}"),
		metric.WithDescription("Audit log writes that failed; an allowed call is refused when its entry can't be written"))
	t.injection, errs[5] = meter.Int64Counter("kubeguard.injection.checks", metric.WithUnit("{check}"),
		metric.WithDescription("Tool outputs scored by Prompt Guard, by outcome (clean, injection-suspected, injection-check-partial, injection-check-failed)"))
	return t, errors.Join(errs[:]...)
}

// WatchQuarantine publishes kubeguard.tools.quarantined, the number of upstream tools currently
// refused because their definition changed or isn't pinned, read from count at each collection.
func (t *Telemetry) WatchQuarantine(count func() int) error {
	_, err := t.meter.Int64ObservableGauge("kubeguard.tools.quarantined", metric.WithUnit("{tool}"),
		metric.WithDescription("Upstream tools currently quarantined (definition changed or not in the pins)"),
		metric.WithInt64Callback(func(_ context.Context, o metric.Int64Observer) error {
			o.Observe(int64(count()))
			return nil
		}))
	return err
}

// AuditError counts a failed audit write.
func (t *Telemetry) AuditError(ctx context.Context) { t.auditErrors.Add(ctx, 1) }

// Shutdown flushes pending spans and metrics.
func (t *Telemetry) Shutdown(ctx context.Context) error {
	var errs []error
	for _, f := range t.shutdown {
		errs = append(errs, f(ctx))
	}
	return errors.Join(errs...)
}

// Extract continues a trace the agent started: W3C traceparent/tracestate in params._meta,
// as the MCP conventions specify.
func (t *Telemetry) Extract(ctx context.Context, meta map[string]any) context.Context {
	if len(meta) == 0 {
		return ctx
	}
	carrier := propagation.MapCarrier{}
	for _, k := range []string{"traceparent", "tracestate"} {
		if v, ok := meta[k].(string); ok {
			carrier[k] = v
		}
	}
	return t.Propagator.Extract(ctx, carrier)
}

// Inject adds the current span's traceparent to an outgoing request's _meta.
func (t *Telemetry) Inject(ctx context.Context, meta map[string]any) map[string]any {
	carrier := propagation.MapCarrier{}
	t.Propagator.Inject(ctx, carrier)
	if len(carrier) == 0 {
		return meta
	}
	if meta == nil {
		meta = map[string]any{}
	}
	for k, v := range carrier {
		meta[k] = v
	}
	return meta
}

// Call collects what the gateway decided about one request, for its span and metrics.
type Call struct {
	Agent, Role             string
	Decision, Rule, Outcome string
}

type callKey struct{}

// WithCall returns a context carrying a fresh Call record.
func WithCall(ctx context.Context) (context.Context, *Call) {
	c := &Call{}
	return context.WithValue(ctx, callKey{}, c), c
}

// Note records the gateway's decision on the request in ctx. Later notes win: a forwarded call
// that then fails upstream ends as outcome upstream-error.
func Note(ctx context.Context, decision, rule, outcome string) {
	if c, ok := ctx.Value(callKey{}).(*Call); ok {
		c.Decision, c.Rule, c.Outcome = decision, rule, outcome
	}
}

// NoteAgent records who made the request in ctx.
func NoteAgent(ctx context.Context, agent, role string) {
	if c, ok := ctx.Value(callKey{}).(*Call); ok {
		c.Agent, c.Role = agent, role
	}
}

// Attributes are the kubeguard.* attributes of a finished call (empty values left out).
func (c *Call) Attributes() []attribute.KeyValue {
	var out []attribute.KeyValue
	for _, kv := range []attribute.KeyValue{Agent.String(c.Agent), Role.String(c.Role),
		Decision.String(c.Decision), Rule.String(c.Rule), Outcome.String(c.Outcome)} {
		if kv.Value.AsString() != "" {
			out = append(out, kv)
		}
	}
	return out
}

// ServerOperation records one agent request: its duration, and for tools/call its decision.
func (t *Telemetry) ServerOperation(ctx context.Context, method, tool string, c *Call, d time.Duration, errType string) {
	attrs := []attribute.KeyValue{MethodName.String(method)}
	if tool != "" {
		attrs = append(attrs, ToolName.String(tool))
	}
	if errType != "" {
		attrs = append(attrs, ErrorType.String(errType))
	}
	if c.Decision != "" {
		attrs = append(attrs, Decision.String(c.Decision), Outcome.String(c.Outcome))
	}
	t.serverDuration.Record(ctx, d.Seconds(), metric.WithAttributes(attrs...))
	if method == "tools/call" && c.Decision != "" {
		t.decisions.Add(ctx, 1, metric.WithAttributes(ToolName.String(tool),
			Decision.String(c.Decision), Rule.String(c.Rule), Outcome.String(c.Outcome)))
	}
}

// ClientOperation records one call forwarded to the upstream MCP server.
func (t *Telemetry) ClientOperation(ctx context.Context, tool string, d time.Duration, errType string) {
	attrs := []attribute.KeyValue{MethodName.String("tools/call"), ToolName.String(tool)}
	if errType != "" {
		attrs = append(attrs, ErrorType.String(errType))
	}
	t.clientDuration.Record(ctx, d.Seconds(), metric.WithAttributes(attrs...))
}

// InjectionCheck counts one Prompt Guard check by its outcome.
func (t *Telemetry) InjectionCheck(ctx context.Context, outcome string) {
	t.injection.Add(ctx, 1, metric.WithAttributes(Outcome.String(outcome)))
}

// ApprovalWait records how long a human took to approve a call that was then run.
func (t *Telemetry) ApprovalWait(ctx context.Context, rule string, d time.Duration) {
	if d < 0 {
		return
	}
	t.approvalWait.Record(ctx, d.Seconds(), metric.WithAttributes(Rule.String(rule)))
}
