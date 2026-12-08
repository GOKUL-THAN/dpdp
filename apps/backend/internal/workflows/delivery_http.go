package workflows

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

type SecretResolver interface {
	Resolve(context.Context, string, string, string) ([]byte, error)
}

type VaultSecretResolver struct {
	address string
	token   string
	client  *http.Client
}

func NewVaultSecretResolver(address, token string) (*VaultSecretResolver, error) {
	parsed, err := url.Parse(strings.TrimSpace(address))
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, ErrInvalidInput
	}
	if parsed.Scheme != "https" {
		host := parsed.Hostname()
		ip := net.ParseIP(host)
		if parsed.Scheme != "http" ||
			!strings.EqualFold(host, "localhost") && (ip == nil || !ip.IsLoopback()) {
			return nil, ErrInvalidInput
		}
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, " \t\r\n") {
		return nil, ErrInvalidInput
	}
	return &VaultSecretResolver{
		address: strings.TrimRight(address, "/"),
		token:   token,
		client: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

func (r *VaultSecretResolver) Resolve(
	ctx context.Context,
	tenantID, organisationID, reference string,
) ([]byte, error) {
	if r == nil || r.client == nil || !validSecretReference(reference) {
		return nil, errors.New("workflow secret resolver is not configured")
	}
	if !validScopedSecretReference(reference, tenantID, organisationID) {
		return nil, errors.New("workflow secret reference is outside the organisation scope")
	}
	parsed, err := url.Parse(reference)
	if err != nil || parsed.Scheme != "vault" || parsed.Host == "" ||
		parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("unsupported workflow secret reference")
	}
	secretPath := strings.Trim(path.Join(parsed.Host, parsed.Path), "/")
	if secretPath == "" {
		return nil, errors.New("invalid workflow secret reference")
	}
	endpoint, err := url.Parse(r.address)
	if err != nil {
		return nil, errors.New("invalid workflow secret service configuration")
	}
	endpoint.Path = path.Join(endpoint.Path, "v1", secretPath)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
	if err != nil {
		return nil, errors.New("unable to create workflow secret request")
	}
	request.Header.Set("X-Vault-Token", r.token)
	request.Header.Set("Accept", "application/json")
	response, err := r.client.Do(request)
	if err != nil {
		return nil, errors.New("workflow secret service request failed")
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("workflow secret service returned status %d", response.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, errors.New("unable to read workflow secret response")
	}
	var envelope struct {
		Data json.RawMessage `json:"data"`
	}
	if err = json.Unmarshal(data, &envelope); err != nil {
		return nil, errors.New("invalid workflow secret response")
	}
	var outer map[string]json.RawMessage
	if err = json.Unmarshal(envelope.Data, &outer); err != nil {
		return nil, errors.New("invalid workflow secret response")
	}
	value := outer["value"]
	if nested := outer["data"]; len(nested) > 0 {
		var values map[string]json.RawMessage
		if err = json.Unmarshal(nested, &values); err != nil {
			return nil, errors.New("invalid workflow secret response")
		}
		value = values["value"]
	}
	var secret string
	if len(value) == 0 || json.Unmarshal(value, &secret) != nil || secret == "" {
		return nil, errors.New("workflow secret value is unavailable")
	}
	return []byte(secret), nil
}

type HTTPDeliverySender struct {
	channel  string
	endpoint string
	secrets  SecretResolver
	client   *http.Client
	webhook  bool
}

func NewHTTPProviderSender(channel, endpoint string, secrets SecretResolver) (*HTTPDeliverySender, error) {
	if (channel != "email" && channel != "sms") || secrets == nil ||
		!validProviderEndpoint(endpoint) {
		return nil, ErrInvalidInput
	}
	return &HTTPDeliverySender{
		channel: channel, endpoint: endpoint, secrets: secrets, client: newPublicHTTPClient(),
	}, nil
}

func NewWebhookDeliverySender(secrets SecretResolver) (*HTTPDeliverySender, error) {
	if secrets == nil {
		return nil, ErrInvalidInput
	}
	return &HTTPDeliverySender{channel: "webhook", secrets: secrets,
		client: newPublicHTTPClient(), webhook: true}, nil
}

func (s *HTTPDeliverySender) Send(ctx context.Context, notification WorkflowNotification) error {
	if s == nil || s.client == nil || s.secrets == nil ||
		notification.Channel != s.channel ||
		!validSecretReference(notification.CredentialReference) {
		return errors.New("workflow delivery sender is not configured for this notification")
	}
	endpoint := s.endpoint
	if s.webhook {
		endpoint = notification.Recipient
		if !validWebhookURL(endpoint) {
			return errors.New("workflow webhook destination is not allowed")
		}
	} else if !validProviderEndpoint(endpoint) {
		return errors.New("workflow provider endpoint is not allowed")
	}
	secret, err := s.secrets.Resolve(ctx, notification.TenantID,
		notification.OrganisationID, notification.CredentialReference)
	if err != nil {
		return errors.New("workflow delivery credential resolution failed")
	}
	if len(secret) < 16 || len(secret) > 4096 {
		return errors.New("workflow delivery credential is invalid")
	}
	envelope := map[string]string{
		"idempotency_key": notification.IdempotencyKey,
		"channel":         notification.Channel,
		"to":              notification.Recipient,
		"subject":         notification.Subject,
		"body":            notification.Body,
	}
	if s.webhook {
		delete(envelope, "to")
	}
	body, err := json.Marshal(envelope)
	if err != nil {
		return errors.New("unable to encode workflow notification")
	}
	requestCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("unable to create workflow delivery request")
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Idempotency-Key", notification.IdempotencyKey)
	if s.webhook {
		mac := hmac.New(sha256.New, secret)
		if _, err = mac.Write(body); err != nil {
			return errors.New("unable to sign workflow webhook")
		}
		request.Header.Set("X-Workflow-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	} else {
		request.Header.Set("Authorization", "Bearer "+string(secret))
	}
	response, err := s.client.Do(request)
	if err != nil {
		return errors.New("workflow notification delivery request failed")
	}
	defer response.Body.Close()
	if _, err = io.Copy(io.Discard, io.LimitReader(response.Body, 4096)); err != nil {
		return errors.New("unable to read workflow provider response")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("workflow notification provider returned status %d", response.StatusCode)
	}
	return nil
}

func validProviderEndpoint(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && parsed.Scheme == "https" && parsed.Hostname() != "" &&
		parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == "" &&
		(parsed.Port() == "" || parsed.Port() == "443")
}

func newPublicHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	resolver := net.DefaultResolver
	transport := &http.Transport{
		Proxy:                 nil,
		TLSClientConfig:       &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		IdleConnTimeout:       30 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			addresses, err := resolver.LookupIPAddr(ctx, host)
			if err != nil || len(addresses) == 0 {
				return nil, errors.New("workflow delivery destination did not resolve")
			}
			var publicIP net.IP
			for _, resolved := range addresses {
				ip := resolved.IP
				if ip.To4() != nil {
					ip = ip.To4()
				}
				if !isPublicDestinationIP(ip) {
					return nil, errors.New("workflow delivery destination resolves to a restricted address")
				}
				if publicIP == nil {
					publicIP = ip
				}
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(publicIP.String(), port))
		},
	}
	return &http.Client{
		Transport: transport,
		Timeout:   15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func isPublicDestinationIP(ip net.IP) bool {
	if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() ||
		ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() {
		return false
	}
	sharedAddressSpace := net.ParseIP("100.64.0.0").To4()
	if v4 := ip.To4(); v4 != nil &&
		v4[0] == sharedAddressSpace[0] && v4[1]&0xc0 == sharedAddressSpace[1]&0xc0 {
		return false
	}
	return true
}
