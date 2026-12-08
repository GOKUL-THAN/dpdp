package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type AgentTokenSource func(context.Context) (string, error)

type HTTPAgentClient struct {
	baseURL    string
	token      AgentTokenSource
	httpClient *http.Client
}

func NewHTTPAgentClient(baseURL string, token AgentTokenSource, client *http.Client) (*HTTPAgentClient, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, ErrInvalidInput
	}
	if parsed.Scheme != "https" && !isLoopbackHTTP(parsed) {
		return nil, ErrInvalidInput
	}
	if token == nil {
		return nil, ErrInvalidInput
	}
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	return &HTTPAgentClient{
		baseURL: strings.TrimRight(parsed.String(), "/"),
		token:   token, httpClient: client,
	}, nil
}

func isLoopbackHTTP(parsed *url.URL) bool {
	if parsed.Scheme != "http" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (c *HTTPAgentClient) ClaimDueRuns(ctx context.Context, tenantID, organisationID string) ([]ClaimedRun, error) {
	var response struct {
		Runs []ClaimedRun `json:"runs"`
	}
	err := c.request(ctx, http.MethodPost, "/api/v1/integrations/agent/runs/claim",
		tenantID, map[string]string{"organisation_id": organisationID}, &response)
	return response.Runs, err
}

func (c *HTTPAgentClient) CompleteRun(
	ctx context.Context,
	tenantID, organisationID, runID string,
	report DiscoveryReport,
) (Run, error) {
	var response struct {
		Run Run `json:"run"`
	}
	path := "/api/v1/integrations/agent/runs/" + url.PathEscape(runID) +
		"/report?organisation_id=" + url.QueryEscape(organisationID)
	err := c.request(ctx, http.MethodPost, path, tenantID, report, &response)
	return response.Run, err
}

func (c *HTTPAgentClient) FailRun(
	ctx context.Context,
	tenantID, organisationID, runID, errorCode string,
) (Run, error) {
	var response struct {
		Run Run `json:"run"`
	}
	path := "/api/v1/integrations/agent/runs/" + url.PathEscape(runID) + "/fail"
	payload := map[string]string{"organisation_id": organisationID, "error_code": errorCode}
	err := c.request(ctx, http.MethodPost, path, tenantID, payload, &response)
	return response.Run, err
}

func (c *HTTPAgentClient) request(
	ctx context.Context,
	method, path, tenantID string,
	payload, response any,
) error {
	if c == nil || c.token == nil || c.httpClient == nil || strings.TrimSpace(tenantID) == "" {
		return ErrInvalidInput
	}
	token, err := c.token(ctx)
	if err != nil {
		return fmt.Errorf("obtain integration agent token: %w", err)
	}
	if strings.TrimSpace(token) == "" || strings.ContainsAny(token, " \t\r\n") {
		return ErrInvalidInput
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode integration agent request: %w", err)
	}
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("create integration agent request: %w", err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("X-Tenant-ID", tenantID)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	client := *c.httpClient
	client.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	result, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("integration agent API request failed: %w", err)
	}
	defer result.Body.Close()
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		return fmt.Errorf("integration agent API returned HTTP %d", result.StatusCode)
	}
	decoder := json.NewDecoder(io.LimitReader(result.Body, 4<<20))
	if err = decoder.Decode(response); err != nil {
		return fmt.Errorf("decode integration agent API response: %w", err)
	}
	return nil
}
