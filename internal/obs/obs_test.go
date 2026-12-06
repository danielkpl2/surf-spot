package obs

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRegistryExposition(t *testing.T) {
	r := NewRegistry()
	r.Counter("x_total", "Things.", "kind", "status")
	r.Histogram("x_seconds", "Latency.", []float64{0.1, 1}, "route")
	r.GaugeFunc("x_queue", "Queue.", func() map[string]float64 { return map[string]float64{Key("pending"): 3} }, "status")

	r.Inc("x_total", "a", "ok")
	r.Inc("x_total", "a", "ok")
	r.Inc("x_total", "b", `we"ird`)
	r.Observe("x_seconds", 0.05, "/api")
	r.Observe("x_seconds", 0.5, "/api")
	var nilReg *Registry
	nilReg.Inc("x_total", "ignored") // must not panic

	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	out := rec.Body.String()
	for _, want := range []string{
		"# TYPE x_total counter",
		`x_total{kind="a",status="ok"} 2`,
		`x_total{kind="b",status="we\"ird"} 1`,
		"# TYPE x_seconds histogram",
		`x_seconds_bucket{route="/api",le="0.1"} 1`,
		`x_seconds_bucket{route="/api",le="1"} 2`,
		`x_seconds_bucket{route="/api",le="+Inf"} 2`,
		`x_seconds_count{route="/api"} 2`,
		`x_queue{status="pending"} 3`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestRequestID(t *testing.T) {
	ctx := WithRequestID(context.Background(), "abc")
	if RequestID(ctx) != "abc" || RequestID(context.Background()) != "" {
		t.Fatal("request ID round trip failed")
	}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set(RequestIDHeader, "bad id with spaces")
	if id := IncomingRequestID(req); id == "bad id with spaces" || len(id) != 16 {
		t.Fatalf("unsafe inbound ID accepted: %q", id)
	}
	req.Header.Set(RequestIDHeader, "from-upstream-1")
	if IncomingRequestID(req) != "from-upstream-1" {
		t.Fatal("valid inbound ID not kept")
	}
}
