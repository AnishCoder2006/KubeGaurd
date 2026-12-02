package telemetry

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// With Options.Prometheus and no OTLP endpoint, metrics are served for Prometheus to scrape, under
// the names the dashboard and alert rules use, and traces stay off.
func TestPrometheusHandler(t *testing.T) {
	for _, k := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"} {
		t.Setenv(k, "")
	}
	tel, err := Setup(context.Background(), "test", Options{Prometheus: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tel.Shutdown(context.Background()) }()
	if tel.MetricsHandler == nil {
		t.Fatal("no metrics handler")
	}
	if err := tel.WatchQuarantine(func() int { return 2 }); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	tel.ServerOperation(ctx, "tools/call", "pods_get", &Call{Decision: "deny", Rule: "deny-secret-access", Outcome: "denied"}, 30*time.Millisecond, "")
	tel.ClientOperation(ctx, "pods_get", 10*time.Millisecond, "")
	tel.ApprovalWait(ctx, "approve-exec", 45*time.Second)
	tel.AuditError(ctx)
	if _, span := tel.Tracer.Start(ctx, "x"); span.SpanContext().IsValid() {
		t.Error("traces should be off without an OTLP endpoint")
	}

	rec := httptest.NewRecorder()
	tel.MetricsHandler.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	body, _ := io.ReadAll(rec.Body)
	for _, want := range []string{
		`kubeguard_decisions_total{`,
		`kubeguard_decision="deny"`,
		`kubeguard_rule="deny-secret-access"`,
		`mcp_server_operation_duration_seconds_bucket{`,
		`mcp_client_operation_duration_seconds_bucket{`,
		`kubeguard_approval_wait_seconds_bucket{`,
		`kubeguard_audit_errors_total{`,
		`kubeguard_tools_quarantined{`,
		`go_goroutines `,
		`process_resident_memory_bytes `,
	} {
		if !strings.Contains(string(body), want) {
			t.Errorf("metrics output has no %s", want)
		}
	}
	if !strings.Contains(string(body), "kubeguard_tools_quarantined{") ||
		!strings.Contains(string(body), "} 2\n") {
		t.Error("quarantine gauge should read 2")
	}
}

// Without any exporter configured, Setup is a no-op and serves no metrics.
func TestSetupOffByDefault(t *testing.T) {
	for _, k := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_METRICS_ENDPOINT"} {
		t.Setenv(k, "")
	}
	tel, err := Setup(context.Background(), "test", Options{})
	if err != nil {
		t.Fatal(err)
	}
	if tel.MetricsHandler != nil {
		t.Error("metrics handler without Options.Prometheus")
	}
}
