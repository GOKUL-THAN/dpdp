package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type contextKey string

const principalKey contextKey = "principal"

type Claims struct {
	Subject        string
	Username       string
	Email          string
	ClientID       string
	TenantID       string
	OrganisationID string
	Roles          []string
	MFA            bool
	Expired        bool
}

type Verifier interface {
	Verify(ctx context.Context, rawToken string) (Claims, error)
}

type Middleware struct {
	Verifier Verifier
}

func (m Middleware) Authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := bearerToken(r)
		if !ok {
			writeProblem(w, http.StatusUnauthorized, "missing_or_invalid_bearer_token")
			return
		}

		claims, err := m.Verifier.Verify(r.Context(), token)
		if err != nil {
			status := http.StatusUnauthorized
			code := "invalid_or_expired_token"
			if claims.Expired {
				code = "token_expired"
			}
			writeProblemStatus(w, status, code)
			return
		}

		ctx := context.WithValue(r.Context(), principalKey, claims)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (m Middleware) RequireRealmRole(role string, next http.Handler) http.Handler {
	authenticated := m.Authenticate(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := Principal(r.Context())
		if !ok {
			writeProblem(w, http.StatusUnauthorized, "invalid_auth_context")
			return
		}
		if !ContainsRole(claims.Roles, role) {
			writeProblem(w, http.StatusForbidden, "insufficient_privileges")
			return
		}
		next.ServeHTTP(w, r)
	}))
	return authenticated
}

func Principal(ctx context.Context) (Claims, bool) {
	claims, ok := ctx.Value(principalKey).(Claims)
	return claims, ok
}

func ContainsRole(roles []string, required string) bool {
	for _, role := range roles {
		if role == required {
			return true
		}
	}
	return false
}

func bearerToken(r *http.Request) (string, bool) {
	authorization := strings.TrimSpace(r.Header.Get("Authorization"))
	parts := strings.SplitN(authorization, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", false
	}
	token := strings.TrimSpace(parts[1])
	return token, token != ""
}

func writeProblem(w http.ResponseWriter, status int, code string) {
	writeProblemStatus(w, status, code)
}

func writeProblemStatus(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":   "about:blank",
		"status": status,
		"code":   code,
	})
}

var ErrExpired = errors.New("token expired")
