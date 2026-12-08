package auth

import (
	"context"
	"strings"
	"sync"

	"github.com/coreos/go-oidc/v3/oidc"
)

type OIDCVerifier struct {
	Issuer   string
	ClientID string

	once     sync.Once
	verifier *oidc.IDTokenVerifier
	err      error
}

type oidcClaims struct {
	Subject           string   `json:"sub"`
	PreferredUsername string   `json:"preferred_username"`
	Email             string   `json:"email"`
	AuthorizedParty   string   `json:"azp"`
	TenantID          string   `json:"tenant_id"`
	OrganisationID    string   `json:"organisation_id"`
	AMR               []string `json:"amr"`
	RealmAccess       struct {
		Roles []string `json:"roles"`
	} `json:"realm_access"`
}

func NewOIDCVerifier(issuer, clientID string) *OIDCVerifier {
	return &OIDCVerifier{Issuer: issuer, ClientID: clientID}
}

func (v *OIDCVerifier) Verify(ctx context.Context, rawToken string) (Claims, error) {
	v.once.Do(func() {
		if strings.TrimSpace(v.Issuer) == "" {
			v.err = ErrExpired
			return
		}
		provider, err := oidc.NewProvider(ctx, v.Issuer)
		if err != nil {
			v.err = err
			return
		}
		v.verifier = provider.Verifier(&oidc.Config{
			ClientID: v.ClientID,
		})
	})
	if v.err != nil {
		return Claims{}, v.err
	}

	token, err := v.verifier.Verify(ctx, rawToken)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "expired") {
			return Claims{Expired: true}, ErrExpired
		}
		return Claims{}, err
	}

	var payload oidcClaims
	if err := token.Claims(&payload); err != nil {
		return Claims{}, err
	}
	return Claims{
		Subject:        payload.Subject,
		Username:       payload.PreferredUsername,
		Email:          payload.Email,
		ClientID:       payload.AuthorizedParty,
		TenantID:       payload.TenantID,
		OrganisationID: payload.OrganisationID,
		Roles:          payload.RealmAccess.Roles,
		MFA:            hasMFAEvidence(payload.AMR),
	}, nil
}

func hasMFAEvidence(methods []string) bool {
	for _, method := range methods {
		switch strings.ToLower(method) {
		case "mfa", "otp", "webauthn", "hwk":
			return true
		}
	}
	return false
}
