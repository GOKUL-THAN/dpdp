package observability

import (
	"crypto/subtle"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

var durationBuckets = []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5}

const durationBucketCount = 7

type metricKey struct {
	method      string
	statusClass string
}

type metricValue struct {
	count    uint64
	duration float64
	buckets  [durationBucketCount + 1]uint64
}

type HTTPMetrics struct {
	mu     sync.Mutex
	values map[metricKey]metricValue
}

func NewHTTPMetrics() *HTTPMetrics {
	return &HTTPMetrics{values: make(map[metricKey]metricValue)}
}

func (m *HTTPMetrics) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		writer := &statusWriter{ResponseWriter: w}
		defer func() {
			status := writer.status
			if status == 0 {
				status = http.StatusOK
			}
			m.record(r.Method, status, time.Since(start).Seconds())
		}()
		next.ServeHTTP(writer, r)
	})
}

func (m *HTTPMetrics) ServeHTTP(scrapeToken string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if strings.TrimSpace(scrapeToken) == "" {
			http.Error(w, "metrics authentication is not configured", http.StatusServiceUnavailable)
			return
		}
		parts := strings.Fields(r.Header.Get("Authorization"))
		provided := ""
		if len(parts) == 2 && strings.EqualFold(parts[0], "Bearer") {
			provided = parts[1]
		}
		if subtle.ConstantTimeCompare([]byte(provided), []byte(scrapeToken)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		m.writePrometheus(w)
	})
}

func (m *HTTPMetrics) record(method string, status int, duration float64) {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions:
	default:
		method = "OTHER"
	}
	class := fmt.Sprintf("%dxx", status/100)
	key := metricKey{method: method, statusClass: class}
	m.mu.Lock()
	defer m.mu.Unlock()
	value := m.values[key]
	value.count++
	value.duration += duration
	for index, bound := range durationBuckets {
		if duration <= bound {
			value.buckets[index]++
		}
	}
	value.buckets[len(durationBuckets)]++
	m.values[key] = value
}

func (m *HTTPMetrics) writePrometheus(w http.ResponseWriter) {
	m.mu.Lock()
	snapshot := make(map[metricKey]metricValue, len(m.values))
	for key, value := range m.values {
		snapshot[key] = value
	}
	m.mu.Unlock()
	keys := make([]metricKey, 0, len(snapshot))
	for key := range snapshot {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].method == keys[j].method {
			return keys[i].statusClass < keys[j].statusClass
		}
		return keys[i].method < keys[j].method
	})
	_, _ = fmt.Fprintln(w, "# HELP http_server_requests_total Total HTTP requests handled.")
	_, _ = fmt.Fprintln(w, "# TYPE http_server_requests_total counter")
	for _, key := range keys {
		value := snapshot[key]
		_, _ = fmt.Fprintf(w, "http_server_requests_total{method=%q,status_class=%q} %d\n",
			key.method, key.statusClass, value.count)
	}
	_, _ = fmt.Fprintln(w, "# HELP http_server_request_duration_seconds HTTP request duration.")
	_, _ = fmt.Fprintln(w, "# TYPE http_server_request_duration_seconds histogram")
	for _, key := range keys {
		value := snapshot[key]
		for index, bound := range durationBuckets {
			_, _ = fmt.Fprintf(w, "http_server_request_duration_seconds_bucket{method=%q,status_class=%q,le=%q} %d\n",
				key.method, key.statusClass, fmt.Sprint(bound), value.buckets[index])
		}
		_, _ = fmt.Fprintf(w, "http_server_request_duration_seconds_bucket{method=%q,status_class=%q,le=\"+Inf\"} %d\n",
			key.method, key.statusClass, value.buckets[len(durationBuckets)])
		_, _ = fmt.Fprintf(w, "http_server_request_duration_seconds_sum{method=%q,status_class=%q} %g\n",
			key.method, key.statusClass, value.duration)
		_, _ = fmt.Fprintf(w, "http_server_request_duration_seconds_count{method=%q,status_class=%q} %d\n",
			key.method, key.statusClass, value.count)
	}
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(body []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(body)
}

func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}
