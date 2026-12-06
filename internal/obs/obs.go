// Package obs provides request IDs and a minimal Prometheus-compatible
// metrics registry (text exposition format 0.0.4) without external
// dependencies.
package obs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RequestIDHeader carries the request ID between services.
const RequestIDHeader = "X-Request-ID"

type ctxKey struct{}

func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// RequestID returns the request ID in ctx, or "".
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(ctxKey{}).(string)
	return id
}

// NewRequestID returns a random 16-hex-character ID.
func NewRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// IncomingRequestID returns a sane inbound X-Request-ID or a new one.
func IncomingRequestID(r *http.Request) string {
	if id := r.Header.Get(RequestIDHeader); id != "" && len(id) <= 64 && !strings.ContainsAny(id, " \t\r\n") {
		return id
	}
	return NewRequestID()
}

// Registry holds metrics. It is safe for concurrent use; a nil *Registry
// discards observations so callers need no nil checks.
type Registry struct {
	mu         sync.Mutex
	counters   map[string]*counterVec
	histograms map[string]*histogramVec
	gauges     map[string]gaugeFunc
	order      []string
}

type counterVec struct {
	help   string
	labels []string
	values map[string]float64
}

type histogramVec struct {
	help    string
	labels  []string
	buckets []float64
	series  map[string]*histogram
}

type histogram struct {
	counts []uint64 // cumulative per bucket
	sum    float64
	count  uint64
}

type gaugeFunc struct {
	help   string
	labels []string
	fn     func() map[string]float64 // key: label values joined by "\xff"
}

func NewRegistry() *Registry {
	return &Registry{counters: map[string]*counterVec{}, histograms: map[string]*histogramVec{}, gauges: map[string]gaugeFunc{}}
}

// DefaultBuckets suits HTTP and SCIM latencies (seconds).
var DefaultBuckets = []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

func (r *Registry) Counter(name, help string, labels ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.counters[name] = &counterVec{help: help, labels: labels, values: map[string]float64{}}
	r.order = append(r.order, name)
}

func (r *Registry) Histogram(name, help string, buckets []float64, labels ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.histograms[name] = &histogramVec{help: help, labels: labels, buckets: buckets, series: map[string]*histogram{}}
	r.order = append(r.order, name)
}

// GaugeFunc registers a gauge computed at scrape time. fn returns values
// keyed by label values joined with Key.
func (r *Registry) GaugeFunc(name, help string, fn func() map[string]float64, labels ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gauges[name] = gaugeFunc{help: help, labels: labels, fn: fn}
	r.order = append(r.order, name)
}

// Key joins label values for GaugeFunc results.
func Key(values ...string) string { return strings.Join(values, "\xff") }

func (r *Registry) Inc(name string, labelValues ...string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if c, ok := r.counters[name]; ok {
		c.values[Key(labelValues...)]++
	}
}

func (r *Registry) Observe(name string, v float64, labelValues ...string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	h, ok := r.histograms[name]
	if !ok {
		return
	}
	k := Key(labelValues...)
	s := h.series[k]
	if s == nil {
		s = &histogram{counts: make([]uint64, len(h.buckets))}
		h.series[k] = s
	}
	for i, b := range h.buckets {
		if v <= b {
			s.counts[i]++
		}
	}
	s.sum += v
	s.count++
}

// Since observes the seconds elapsed since start.
func (r *Registry) Since(name string, start time.Time, labelValues ...string) {
	r.Observe(name, time.Since(start).Seconds(), labelValues...)
}

// Handler serves the registry in Prometheus text format.
func (r *Registry) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		r.Write(w)
	})
}

func (r *Registry) Write(w io.Writer) {
	r.mu.Lock()
	order := append([]string(nil), r.order...)
	r.mu.Unlock()
	for _, name := range order {
		r.mu.Lock()
		c, isCounter := r.counters[name]
		h, isHist := r.histograms[name]
		g, isGauge := r.gauges[name]
		switch {
		case isCounter:
			fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s counter\n", name, c.help, name)
			for _, k := range sortedKeys(c.values) {
				fmt.Fprintf(w, "%s%s %s\n", name, labelString(c.labels, k, "", ""), fmtFloat(c.values[k]))
			}
		case isHist:
			fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s histogram\n", name, h.help, name)
			for _, k := range sortedKeys(h.series) {
				s := h.series[k]
				for i, b := range h.buckets {
					fmt.Fprintf(w, "%s_bucket%s %d\n", name, labelString(h.labels, k, "le", fmtFloat(b)), s.counts[i])
				}
				fmt.Fprintf(w, "%s_bucket%s %d\n", name, labelString(h.labels, k, "le", "+Inf"), s.count)
				fmt.Fprintf(w, "%s_sum%s %s\n", name, labelString(h.labels, k, "", ""), fmtFloat(s.sum))
				fmt.Fprintf(w, "%s_count%s %d\n", name, labelString(h.labels, k, "", ""), s.count)
			}
		}
		r.mu.Unlock()
		if isGauge { // called without the lock: fn may do I/O
			values := g.fn()
			fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n", name, g.help, name)
			for _, k := range sortedKeys(values) {
				fmt.Fprintf(w, "%s%s %s\n", name, labelString(g.labels, k, "", ""), fmtFloat(values[k]))
			}
		}
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func labelString(names []string, key, extraName, extraValue string) string {
	var parts []string
	if len(names) > 0 {
		values := strings.Split(key, "\xff")
		for i, n := range names {
			v := ""
			if i < len(values) {
				v = values[i]
			}
			parts = append(parts, n+"="+strconv.Quote(v))
		}
	}
	if extraName != "" {
		parts = append(parts, extraName+"="+strconv.Quote(extraValue))
	}
	if len(parts) == 0 {
		return ""
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func fmtFloat(f float64) string {
	if math.IsInf(f, 1) {
		return "+Inf"
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}
