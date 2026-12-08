package observability

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPrometheusMetricsRequireBearerTokenAndOmitTenantLabels(t *testing.T) {
	metrics := NewHTTPMetrics()
	handler := metrics.Wrap(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
	}))
	handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/anything", nil))

	scrape := metrics.ServeHTTP("scrape-secret")
	unauthorized := httptest.NewRecorder()
	scrape.ServeHTTP(unauthorized, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated scrape, got %d", unauthorized.Code)
	}

	request := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	request.Header.Set("Authorization", "bearer scrape-secret")
	recorder := httptest.NewRecorder()
	scrape.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("expected authenticated scrape to succeed, got %d", recorder.Code)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `http_server_requests_total{method="POST",status_class="2xx"} 1`) ||
		strings.Contains(body, "tenant_id") {
		t.Fatalf("unexpected Prometheus output: %s", body)
	}
}

func TestPrometheusMetricsFailClosedWithoutScrapeCredential(t *testing.T) {
	recorder := httptest.NewRecorder()
	NewHTTPMetrics().ServeHTTP("").
		ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when scrape auth is not configured, got %d", recorder.Code)
	}
}
