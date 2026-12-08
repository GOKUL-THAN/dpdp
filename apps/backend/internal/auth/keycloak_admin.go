package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type KeycloakAdmin struct {
	Issuer       string
	Realm        string
	BaseURL      string
	ClientID     string
	ClientSecret string

	client *http.Client
	mu     sync.Mutex
	token  string
	expiry time.Time
}

func NewKeycloakAdmin(issuer, clientID, clientSecret string) *KeycloakAdmin {
	realm := "global-privacy-os"
	baseURL := strings.TrimRight(issuer, "/")
	if index := strings.Index(baseURL, "/realms/"); index >= 0 {
		realm = strings.TrimPrefix(baseURL[index:], "/realms/")
		realm = strings.Split(realm, "/")[0]
		baseURL = strings.TrimRight(baseURL[:index], "/")
	}
	return &KeycloakAdmin{
		Issuer:       issuer,
		Realm:        realm,
		BaseURL:      baseURL,
		ClientID:     clientID,
		ClientSecret: clientSecret,
		client:       &http.Client{Timeout: 10 * time.Second},
	}
}

func (k *KeycloakAdmin) Enabled() bool {
	return k != nil && k.ClientID != "" && k.ClientSecret != "" && k.BaseURL != ""
}

func (k *KeycloakAdmin) accessToken(ctx context.Context) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.token != "" && time.Now().Before(k.expiry) {
		return k.token, nil
	}

	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	form.Set("client_id", k.ClientID)
	form.Set("client_secret", k.ClientSecret)
	endpoint := fmt.Sprintf("%s/realms/%s/protocol/openid-connect/token", k.BaseURL, url.PathEscape(k.Realm))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := k.client.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return "", fmt.Errorf("keycloak token request failed: status=%d body=%s", res.StatusCode, strings.TrimSpace(string(body)))
	}
	var payload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	if err := json.NewDecoder(res.Body).Decode(&payload); err != nil {
		return "", err
	}
	k.token = payload.AccessToken
	k.expiry = time.Now().Add(time.Duration(payload.ExpiresIn-30) * time.Second)
	return k.token, nil
}

func (k *KeycloakAdmin) request(ctx context.Context, method, path string, body any) (*http.Response, error) {
	token, err := k.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	var payload io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		payload = bytes.NewReader(encoded)
	}
	endpoint := k.BaseURL + "/admin/realms/" + url.PathEscape(k.Realm) + path
	req, err := http.NewRequestWithContext(ctx, method, endpoint, payload)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return k.client.Do(req)
}

func (k *KeycloakAdmin) ListUserSessions(ctx context.Context, userID string) ([]map[string]any, error) {
	res, err := k.request(ctx, http.MethodGet, "/users/"+url.PathEscape(userID)+"/sessions", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return nil, adminError(res)
	}
	var sessions []map[string]any
	if err := json.NewDecoder(res.Body).Decode(&sessions); err != nil {
		return nil, err
	}
	return sessions, nil
}

func (k *KeycloakAdmin) ListUserEvents(ctx context.Context, userID string) ([]map[string]any, error) {
	res, err := k.request(ctx, http.MethodGet, "/users/"+url.PathEscape(userID)+"/events?type=LOGIN&first=0&max=100", nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return nil, adminError(res)
	}
	var events []map[string]any
	if err := json.NewDecoder(res.Body).Decode(&events); err != nil {
		return nil, err
	}
	return events, nil
}

func (k *KeycloakAdmin) LogoutSession(ctx context.Context, sessionID string) error {
	res, err := k.request(ctx, http.MethodDelete, "/sessions/"+url.PathEscape(sessionID), nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return adminError(res)
	}
	return nil
}

func (k *KeycloakAdmin) InviteUser(ctx context.Context, email, username, firstName, lastName string) (string, error) {
	payload := map[string]any{
		"enabled":         true,
		"email":           email,
		"username":        username,
		"firstName":       firstName,
		"lastName":        lastName,
		"emailVerified":   false,
		"requiredActions": []string{"VERIFY_EMAIL", "UPDATE_PASSWORD", "CONFIGURE_TOTP"},
	}
	res, err := k.request(ctx, http.MethodPost, "/users", payload)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return "", adminError(res)
	}
	location := res.Header.Get("Location")
	userID := location[strings.LastIndex(location, "/")+1:]
	if userID == "" {
		return "", errors.New("keycloak did not return the invited user id")
	}
	return userID, nil
}

func (k *KeycloakAdmin) SendRequiredActions(ctx context.Context, userID string, actions []string) error {
	query := url.Values{}
	query.Set("lifespan", "86400")
	res, err := k.request(ctx, http.MethodPut, "/users/"+url.PathEscape(userID)+"/execute-actions-email?"+query.Encode(), actions)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return adminError(res)
	}
	return nil
}

func (k *KeycloakAdmin) SetUserEnabled(ctx context.Context, userID string, enabled bool) error {
	payload := map[string]any{"enabled": enabled}
	res, err := k.request(ctx, http.MethodPut, "/users/"+url.PathEscape(userID), payload)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return adminError(res)
	}
	return nil
}

func (k *KeycloakAdmin) RequireUserMFA(ctx context.Context, userID string) (bool, error) {
	credentials, err := k.request(ctx, http.MethodGet, "/users/"+url.PathEscape(userID)+"/credentials", nil)
	if err != nil {
		return false, err
	}
	if credentials.StatusCode >= 300 {
		defer credentials.Body.Close()
		return false, adminError(credentials)
	}
	var currentCredentials []struct {
		Type string `json:"type"`
	}
	decodeErr := json.NewDecoder(io.LimitReader(credentials.Body, 1<<20)).Decode(&currentCredentials)
	closeErr := credentials.Body.Close()
	if decodeErr != nil {
		return false, decodeErr
	}
	if closeErr != nil {
		return false, closeErr
	}
	for _, credential := range currentCredentials {
		switch credential.Type {
		case "otp", "webauthn", "webauthn-passwordless":
			return true, nil
		}
	}

	res, err := k.request(ctx, http.MethodGet, "/users/"+url.PathEscape(userID), nil)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		return false, adminError(res)
	}
	var representation map[string]any
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&representation); err != nil {
		return false, err
	}
	actions := make([]string, 0)
	if current, ok := representation["requiredActions"].([]any); ok {
		for _, action := range current {
			if value, ok := action.(string); ok {
				actions = append(actions, value)
			}
		}
	}
	hasOTP := false
	for _, action := range actions {
		if action == "CONFIGURE_TOTP" {
			hasOTP = true
			break
		}
	}
	if !hasOTP {
		actions = append(actions, "CONFIGURE_TOTP")
	}
	representation["requiredActions"] = actions
	update, err := k.request(ctx, http.MethodPut, "/users/"+url.PathEscape(userID), representation)
	if err != nil {
		return false, err
	}
	defer update.Body.Close()
	if update.StatusCode >= 300 {
		return false, adminError(update)
	}
	return false, nil
}

func adminError(res *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	return fmt.Errorf("keycloak admin request failed: status=%d body=%s", res.StatusCode, strings.TrimSpace(string(body)))
}
