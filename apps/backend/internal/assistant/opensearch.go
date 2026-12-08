package assistant

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const legalSearchIndex = "privacy-assistant-legal-v1"

type OpenSearchClient struct {
	baseURL  string
	username string
	password string
	client   *http.Client
	mu       sync.Mutex
	ready    bool
}

func NewOpenSearchClient(baseURL, username, password string) (*OpenSearchClient, error) {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Host == "" || parsed.User != nil ||
		parsed.RawQuery != "" || parsed.Fragment != "" ||
		(parsed.Scheme != "https" && parsed.Scheme != "http") {
		return nil, ErrInvalidInput
	}
	if (username == "") != (password == "") {
		return nil, ErrInvalidInput
	}
	return &OpenSearchClient{
		baseURL: strings.TrimRight(baseURL, "/"), username: username, password: password,
		client: &http.Client{Timeout: 8 * time.Second},
	}, nil
}

func (c *OpenSearchClient) IndexApprovedDocument(ctx context.Context, document Document) error {
	if c == nil || document.SourceType != "official_legal" {
		return nil
	}
	if document.TenantID == "" || document.OrganisationID == "" || document.ID == "" {
		return ErrInvalidInput
	}
	if err := c.ensureIndex(ctx); err != nil {
		return err
	}
	payload, err := json.Marshal(map[string]any{
		"document_id":     document.ID,
		"tenant_id":       document.TenantID,
		"organisation_id": document.OrganisationID,
		"status":          "approved",
		"source_type":     document.SourceType,
		"title":           document.Title,
		"jurisdiction":    document.Jurisdiction,
		"regulation":      document.Regulation,
		"legal_provision": document.LegalProvision,
		"allowed_roles":   document.AllowedRoles,
	})
	if err != nil {
		return fmt.Errorf("encode OpenSearch legal metadata: %w", err)
	}
	path := "/" + legalSearchIndex + "/_doc/" + url.PathEscape(document.ID) + "?refresh=wait_for"
	response, err := c.request(ctx, http.MethodPut, path, payload)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("OpenSearch metadata index returned HTTP %d", response.StatusCode)
	}
	return discardBounded(response.Body)
}

func (c *OpenSearchClient) Search(ctx context.Context, scope SearchScope, query string) ([]string, error) {
	if c == nil {
		return nil, nil
	}
	if err := c.ensureIndex(ctx); err != nil {
		return nil, err
	}
	body, err := json.Marshal(map[string]any{
		"size":    20,
		"_source": []string{"document_id"},
		"query": map[string]any{
			"bool": map[string]any{
				"filter": []any{
					map[string]any{"term": map[string]any{"tenant_id": scope.TenantID}},
					map[string]any{"term": map[string]any{"organisation_id": scope.OrganisationID}},
					map[string]any{"term": map[string]any{"status": "approved"}},
					map[string]any{"term": map[string]any{"source_type": "official_legal"}},
					map[string]any{"terms": map[string]any{"allowed_roles": scope.Roles}},
				},
				"must": []any{
					map[string]any{"multi_match": map[string]any{
						"query":  query,
						"fields": []string{"title^3", "regulation^2", "legal_provision", "jurisdiction"},
					}},
				},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("encode OpenSearch query: %w", err)
	}
	response, err := c.request(ctx, http.MethodPost, "/"+legalSearchIndex+"/_search", body)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("OpenSearch metadata search returned HTTP %d", response.StatusCode)
	}
	var result struct {
		Hits struct {
			Hits []struct {
				Source struct {
					DocumentID string `json:"document_id"`
				} `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err = json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode OpenSearch results: %w", err)
	}
	ids := make([]string, 0, len(result.Hits.Hits))
	for _, hit := range result.Hits.Hits {
		if hit.Source.DocumentID != "" {
			ids = append(ids, hit.Source.DocumentID)
		}
	}
	return ids, nil
}

func (c *OpenSearchClient) ensureIndex(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ready {
		return nil
	}
	response, err := c.request(ctx, http.MethodHead, "/"+legalSearchIndex, nil)
	if err != nil {
		return err
	}
	if err = response.Body.Close(); err != nil {
		return fmt.Errorf("close OpenSearch index-check response: %w", err)
	}
	if response.StatusCode == http.StatusOK {
		c.ready = true
		return nil
	}
	if response.StatusCode != http.StatusNotFound {
		return fmt.Errorf("OpenSearch index check returned HTTP %d", response.StatusCode)
	}
	response, err = c.request(ctx, http.MethodPut, "/"+legalSearchIndex, []byte(`{
			"mappings": {"properties": {
				"document_id": {"type": "keyword"},
				"tenant_id": {"type": "keyword"},
				"organisation_id": {"type": "keyword"},
				"status": {"type": "keyword"},
				"source_type": {"type": "keyword"},
				"title": {"type": "text"},
				"jurisdiction": {"type": "keyword"},
				"regulation": {"type": "text"},
				"legal_provision": {"type": "text"},
				"allowed_roles": {"type": "keyword"}
			}}
		}`))
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusBadRequest {
		var errorBody struct {
			Error struct {
				Type string `json:"type"`
			} `json:"error"`
		}
		if decodeErr := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(&errorBody); decodeErr != nil {
			return fmt.Errorf("decode OpenSearch index initialization error: %w", decodeErr)
		}
		if errorBody.Error.Type != "resource_already_exists_exception" {
			return fmt.Errorf("OpenSearch index initialization failed: %s", errorBody.Error.Type)
		}
		c.ready = true
		return nil
	}
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusCreated {
		return fmt.Errorf("OpenSearch index initialization returned HTTP %d", response.StatusCode)
	}
	if err = discardBounded(response.Body); err != nil {
		return err
	}
	c.ready = true
	return nil
}

func (c *OpenSearchClient) request(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create OpenSearch request: %w", err)
	}
	request.Header.Set("Content-Type", "application/json")
	if c.username != "" {
		request.SetBasicAuth(c.username, c.password)
	}
	response, err := c.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("OpenSearch request failed: %w", err)
	}
	return response, nil
}

func discardBounded(reader io.Reader) error {
	if _, err := io.Copy(io.Discard, io.LimitReader(reader, 1<<20)); err != nil {
		return fmt.Errorf("read OpenSearch response: %w", err)
	}
	return nil
}

var _ SearchIndex = (*OpenSearchClient)(nil)
