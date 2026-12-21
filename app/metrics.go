package main

import (
	"fmt"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// A tiny Prometheus-format exporter (text exposition 0.0.4) implemented with
// the standard library only, so the image has no heavy dependencies.

var buckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5}

type reqKey struct {
	Handler, Method string
	Code            int
}

type Metrics struct {
	mu       sync.Mutex
	started  time.Time
	requests map[reqKey]uint64
	// histogram per handler
	counts map[string][]uint64 // len(buckets)+1 (last = +Inf)
	sums   map[string]float64
}

func NewMetrics() *Metrics {
	return &Metrics{
		started:  time.Now(),
		requests: map[reqKey]uint64{},
		counts:   map[string][]uint64{},
		sums:     map[string]float64{},
	}
}

func (m *Metrics) observe(handler, method string, code int, d time.Duration) {
	sec := d.Seconds()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests[reqKey{handler, method, code}]++
	c, ok := m.counts[handler]
	if !ok {
		c = make([]uint64, len(buckets)+1)
		m.counts[handler] = c
	}
	for i, b := range buckets {
		if sec <= b {
			c[i]++
		}
	}
	c[len(buckets)]++ // +Inf / total count
	m.sums[handler] += sec
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(c int) {
	w.code = c
	w.ResponseWriter.WriteHeader(c)
}

// Instrument wraps a handler and records request count and latency under a
// fixed handler name (avoids label explosion from ids in the URL).
func (m *Metrics) Instrument(name string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w, code: http.StatusOK}
		start := time.Now()
		h(sw, r)
		m.observe(name, r.Method, sw.code, time.Since(start))
	}
}

func (m *Metrics) Render(version string, movies int64, dbUp bool) string {
	var b strings.Builder
	m.mu.Lock()
	defer m.mu.Unlock()

	fmt.Fprintf(&b, "# HELP movie_app_info Build information.\n# TYPE movie_app_info gauge\nmovie_app_info{version=%q} 1\n", version)
	fmt.Fprintf(&b, "# HELP movie_app_uptime_seconds Seconds since start.\n# TYPE movie_app_uptime_seconds gauge\nmovie_app_uptime_seconds %.0f\n", time.Since(m.started).Seconds())

	up := 0
	if dbUp {
		up = 1
	}
	fmt.Fprintf(&b, "# HELP movie_app_db_up 1 if PostgreSQL answers ping.\n# TYPE movie_app_db_up gauge\nmovie_app_db_up %d\n", up)
	fmt.Fprintf(&b, "# HELP movie_app_movies Number of rows in movies.\n# TYPE movie_app_movies gauge\nmovie_app_movies %d\n", movies)

	keys := make([]reqKey, 0, len(m.requests))
	for k := range m.requests {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, c := keys[i], keys[j]
		if a.Handler != c.Handler {
			return a.Handler < c.Handler
		}
		if a.Method != c.Method {
			return a.Method < c.Method
		}
		return a.Code < c.Code
	})
	b.WriteString("# HELP http_requests_total HTTP requests by handler, method and status.\n# TYPE http_requests_total counter\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "http_requests_total{handler=%q,method=%q,code=\"%d\"} %d\n", k.Handler, k.Method, k.Code, m.requests[k])
	}

	names := make([]string, 0, len(m.counts))
	for n := range m.counts {
		names = append(names, n)
	}
	sort.Strings(names)
	b.WriteString("# HELP http_request_duration_seconds Request latency.\n# TYPE http_request_duration_seconds histogram\n")
	for _, n := range names {
		c := m.counts[n]
		for i, le := range buckets {
			fmt.Fprintf(&b, "http_request_duration_seconds_bucket{handler=%q,le=\"%g\"} %d\n", n, le, c[i])
		}
		fmt.Fprintf(&b, "http_request_duration_seconds_bucket{handler=%q,le=\"+Inf\"} %d\n", n, c[len(buckets)])
		fmt.Fprintf(&b, "http_request_duration_seconds_sum{handler=%q} %g\n", n, m.sums[n])
		fmt.Fprintf(&b, "http_request_duration_seconds_count{handler=%q} %d\n", n, c[len(buckets)])
	}

	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	fmt.Fprintf(&b, "# HELP go_goroutines Number of goroutines.\n# TYPE go_goroutines gauge\ngo_goroutines %d\n", runtime.NumGoroutine())
	fmt.Fprintf(&b, "# HELP go_memstats_alloc_bytes Heap bytes allocated and in use.\n# TYPE go_memstats_alloc_bytes gauge\ngo_memstats_alloc_bytes %d\n", ms.Alloc)
	return b.String()
}
