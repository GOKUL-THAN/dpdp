package children

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type HTTPAgeAssurer struct {
	Endpoint string
	Token    string
	Client   *http.Client
}

func NewHTTPAgeAssurer(endpoint, token string) *HTTPAgeAssurer {
	return &HTTPAgeAssurer{
		Endpoint: strings.TrimRight(endpoint, "/"),
		Token:    token,
		Client: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (a *HTTPAgeAssurer) Enabled() bool {
	return a != nil && a.Endpoint != "" && a.Token != ""
}

func (a *HTTPAgeAssurer) Assess(ctx context.Context, request AgeAssuranceRequest, minimumDigitalConsentAge, childAgeThreshold int) (AgeAssuranceResult, error) {
	if !a.Enabled() {
		return AgeAssuranceResult{}, fmt.Errorf("age assurance connector is not configured")
	}
	parsed, err := url.Parse(a.Endpoint)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" {
		return AgeAssuranceResult{}, fmt.Errorf("age assurance endpoint is invalid")
	}
	payload, err := json.Marshal(struct {
		Assertion                string `json:"assertion"`
		MinimumDigitalConsentAge int    `json:"minimum_digital_consent_age"`
		ChildAgeThreshold        int    `json:"child_age_threshold"`
		JurisdictionCode         string `json:"jurisdiction_code"`
	}{
		Assertion: request.Assertion, MinimumDigitalConsentAge: minimumDigitalConsentAge,
		ChildAgeThreshold: childAgeThreshold, JurisdictionCode: request.JurisdictionCode,
	})
	if err != nil {
		return AgeAssuranceResult{}, err
	}
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, a.Endpoint, bytes.NewReader(payload))
	if err != nil {
		return AgeAssuranceResult{}, err
	}
	httpRequest.Header.Set("Authorization", "Bearer "+a.Token)
	httpRequest.Header.Set("Accept", "application/json")
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Cache-Control", "no-store")
	client := a.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	response, err := client.Do(httpRequest)
	if err != nil {
		return AgeAssuranceResult{}, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return AgeAssuranceResult{}, fmt.Errorf("age assurance provider returned status %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, 16*1024+1))
	if err != nil {
		return AgeAssuranceResult{}, fmt.Errorf("read age assurance result: %w", err)
	}
	if len(body) > 16*1024 {
		return AgeAssuranceResult{}, fmt.Errorf("age assurance result exceeds size limit")
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	var result AgeAssuranceResult
	if err := decoder.Decode(&result); err != nil {
		return AgeAssuranceResult{}, fmt.Errorf("decode age assurance result: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return AgeAssuranceResult{}, fmt.Errorf("age assurance result contains trailing data")
	}
	return result, nil
}
