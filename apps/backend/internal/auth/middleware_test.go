package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

type fakeVerifier struct {
	claims Claims
	err    error
}

func (f fakeVerifier) Verify(_ context.Context, _ string) (Claims, error) {
	return f.claims, f.err
}

func TestAuthenticationRequiresBearerToken(t *testing.T) {
	handler := Middleware{Verifier: fakeVerifier{claims: Claims{}}}.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestExpiredTokenIsRejected(t *testing.T) {
	handler := Middleware{Verifier: fakeVerifier{claims: Claims{Expired: true}, err: ErrExpired}}.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer expired-token")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestPrivilegeEscalationIsDenied(t *testing.T) {
	handler := Middleware{Verifier: fakeVerifier{claims: Claims{Subject: "user-1", Roles: []string{"privacy-manager"}}}}.RequireRealmRole(
		"privacy-admin",
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusOK)
		}),
	)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/users", nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d", rec.Code)
	}
}

func TestUnauthorisedAccessIsDenied(t *testing.T) {
	handler := Middleware{Verifier: fakeVerifier{claims: Claims{}, err: errors.New("invalid signature")}}.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.Header.Set("Authorization", "Bearer forged-token")
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
}

func TestMFAEvidenceRequiresTrustedAuthenticationMethod(t *testing.T) {
	for _, test := range []struct {
		methods []string
		want    bool
	}{
		{methods: []string{"pwd"}, want: false},
		{methods: []string{"pwd", "otp"}, want: true},
		{methods: []string{"webauthn"}, want: true},
	} {
		if got := hasMFAEvidence(test.methods); got != test.want {
			t.Errorf("hasMFAEvidence(%v) = %v, want %v", test.methods, got, test.want)
		}
	}
}
