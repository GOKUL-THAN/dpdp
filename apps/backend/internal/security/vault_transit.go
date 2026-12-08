package security

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type VaultTransit struct {
	Address string
	Token   string
	KeyName string
	Client  *http.Client
}

func NewVaultTransit(address, token, keyName string) *VaultTransit {
	return &VaultTransit{
		Address: strings.TrimRight(address, "/"),
		Token:   token,
		KeyName: keyName,
		Client:  &http.Client{Timeout: 8 * time.Second},
	}
}

func (v *VaultTransit) Enabled() bool {
	return v != nil && v.Address != "" && v.Token != "" && safeVaultKeyName(v.KeyName)
}

func (v *VaultTransit) Tokenize(ctx context.Context, tenantID, value string) (TokenizeOutput, error) {
	if !v.Enabled() || tenantID == "" || value == "" {
		return TokenizeOutput{}, ErrInvalidInput
	}
	input := base64.StdEncoding.EncodeToString([]byte(tenantID + "\x00" + value))
	response, err := v.request(ctx, http.MethodPost,
		"/v1/transit/hmac/"+url.PathEscape(v.KeyName)+"/sha2-256",
		map[string]string{"input": input})
	if err != nil {
		return TokenizeOutput{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return TokenizeOutput{}, errors.New("key management provider rejected tokenization request")
	}
	var payload struct {
		Data struct {
			HMAC string `json:"hmac"`
		} `json:"data"`
	}
	if err = json.NewDecoder(io.LimitReader(response.Body, 16*1024)).Decode(&payload); err != nil {
		return TokenizeOutput{}, errors.New("key management provider returned an invalid response")
	}
	if payload.Data.HMAC == "" {
		return TokenizeOutput{}, errors.New("key management provider returned no token")
	}
	return TokenizeOutput{Token: payload.Data.HMAC, KeyID: v.KeyName, Algorithm: "HMAC-SHA-256"}, nil
}

func (v *VaultTransit) KeyStatus(ctx context.Context) (map[string]interface{}, error) {
	if !v.Enabled() {
		return nil, ErrInvalidInput
	}
	response, err := v.request(ctx, http.MethodGet,
		"/v1/transit/keys/"+url.PathEscape(v.KeyName), nil)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, errors.New("key management provider rejected status request")
	}
	var payload struct {
		Data map[string]interface{} `json:"data"`
	}
	if err = json.NewDecoder(io.LimitReader(response.Body, 32*1024)).Decode(&payload); err != nil {
		return nil, errors.New("key management provider returned an invalid response")
	}
	metadata := map[string]interface{}{
		"key_id":   v.KeyName,
		"provider": "hashicorp_vault_transit",
	}
	for _, field := range []string{"type", "latest_version", "min_decryption_version", "min_encryption_version", "deletion_allowed", "derived", "exportable", "imported"} {
		if value, ok := payload.Data[field]; ok {
			metadata[field] = value
		}
	}
	return metadata, nil
}

func (v *VaultTransit) request(ctx context.Context, method, path string, body interface{}) (*http.Response, error) {
	parsed, err := url.Parse(v.Address)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, ErrInvalidInput
	}
	var payload io.Reader
	if body != nil {
		encoded, encodeErr := json.Marshal(body)
		if encodeErr != nil {
			return nil, encodeErr
		}
		payload = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, v.Address+path, payload)
	if err != nil {
		return nil, err
	}
	request.Header.Set("X-Vault-Token", v.Token)
	request.Header.Set("Accept", "application/json")
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	client := v.Client
	if client == nil {
		client = &http.Client{Timeout: 8 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("key management provider request failed: %w", err)
	}
	return response, nil
}

func safeVaultKeyName(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, character := range value {
		if !(character >= 'a' && character <= 'z') &&
			!(character >= 'A' && character <= 'Z') &&
			!(character >= '0' && character <= '9') &&
			character != '-' && character != '_' && character != '.' {
			return false
		}
	}
	return true
}
