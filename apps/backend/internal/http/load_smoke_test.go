package http

import (
	"context"
	"fmt"
	nethttp "net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/global-privacy-os/backend/internal/auth"
	"github.com/global-privacy-os/backend/internal/tenancy"
)

func TestTenantFeatureGateConcurrentRequestSmoke(t *testing.T) {
	const (
		workers        = 20
		requestsPerRun = 25
	)
	store := tenancy.NewMemoryStore()
	tenant, _, err := store.RegisterTenant(
		context.Background(), "load-user", "Load tenant", "load-tenant", "US", "us-east-1",
	)
	if err != nil {
		t.Fatal(err)
	}
	server := Server{
		Auth: &auth.Middleware{Verifier: staticVerifier{claims: auth.Claims{
			Subject: "load-user", TenantID: tenant.ID,
		}}},
		Tenancy: store,
	}
	handler := server.Routes()
	failures := make(chan string, workers*requestsPerRun)
	var wait sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wait.Add(1)
		go func(worker int) {
			defer wait.Done()
			for index := 0; index < requestsPerRun; index++ {
				request := httptest.NewRequest(nethttp.MethodGet, "/api/v1/assistant/documents", nil)
				request.Header.Set("Authorization", "Bearer test-token")
				request.Header.Set("X-Tenant-ID", tenant.ID)
				response := httptest.NewRecorder()
				handler.ServeHTTP(response, request)
				if response.Code != nethttp.StatusForbidden {
					failures <- fmt.Sprintf("worker %d request %d returned %d",
						worker, index, response.Code)
				}
			}
		}(worker)
	}
	wait.Wait()
	close(failures)
	for failure := range failures {
		t.Error(failure)
	}
}
