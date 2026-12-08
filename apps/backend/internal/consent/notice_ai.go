package consent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type OpenAICompatibleNoticeDrafter struct {
	BaseURL string
	APIKey  string
	Model   string
	Client  *http.Client
}

func NewOpenAICompatibleNoticeDrafter(baseURL, apiKey, model string) *OpenAICompatibleNoticeDrafter {
	return &OpenAICompatibleNoticeDrafter{
		BaseURL: strings.TrimRight(baseURL, "/"),
		APIKey:  apiKey,
		Model:   model,
		Client:  &http.Client{Timeout: 25 * time.Second},
	}
}

func (d *OpenAICompatibleNoticeDrafter) Generate(ctx context.Context, input NoticeDraftRequest) (NoticeDraftSuggestion, error) {
	if d == nil || d.BaseURL == "" || d.APIKey == "" || d.Model == "" {
		return NoticeDraftSuggestion{}, errors.New("notice drafting provider is not configured")
	}
	if strings.TrimSpace(input.OrganisationID) == "" ||
		!codePattern.MatchString(input.NoticeCode) ||
		strings.TrimSpace(input.Title) == "" ||
		!languageCode.MatchString(input.LanguageCode) ||
		len(input.KnownFacts) > 8000 || len(input.PurposeCodes) > 100 ||
		len(input.ActivityAssetIDs) > 100 || len(input.JurisdictionCodes) > 50 {
		return NoticeDraftSuggestion{}, errors.New("invalid or oversized notice draft context")
	}
	for _, jurisdiction := range input.JurisdictionCodes {
		if !jurisdictionCode.MatchString(jurisdiction) {
			return NoticeDraftSuggestion{}, errors.New("draft jurisdiction codes must be uppercase ISO alpha-2 codes")
		}
	}
	for _, purposeCode := range input.PurposeCodes {
		if !codePattern.MatchString(purposeCode) {
			return NoticeDraftSuggestion{}, errors.New("draft purpose codes must be valid identifiers")
		}
	}
	contextJSON, err := json.Marshal(struct {
		NoticeCode        string   `json:"notice_code"`
		Title             string   `json:"title"`
		LanguageCode      string   `json:"language_code"`
		JurisdictionCodes []string `json:"jurisdiction_codes"`
		PurposeCodes      []string `json:"purpose_codes"`
		ActivityAssetIDs  []string `json:"processing_activity_asset_ids"`
		KnownFacts        string   `json:"known_facts"`
	}{
		NoticeCode: input.NoticeCode, Title: input.Title, LanguageCode: input.LanguageCode,
		JurisdictionCodes: input.JurisdictionCodes, PurposeCodes: input.PurposeCodes,
		ActivityAssetIDs: input.ActivityAssetIDs, KnownFacts: input.KnownFacts,
	})
	if err != nil {
		return NoticeDraftSuggestion{}, err
	}
	body, err := json.Marshal(map[string]interface{}{
		"model": d.Model,
		"messages": []map[string]string{
			{"role": "system", "content": "Draft a privacy notice using only the facts in the user message. Do not invent legal requirements, statutory citations, purposes, recipients, retention periods, or rights. Where facts are missing, use explicit [LEGAL REVIEW REQUIRED: ...] placeholders. Do not claim legal compliance. Return only the draft notice text."},
			{"role": "user", "content": string(contextJSON)},
		},
		"temperature": 0.2,
	})
	if err != nil {
		return NoticeDraftSuggestion{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, d.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return NoticeDraftSuggestion{}, err
	}
	request.Header.Set("Authorization", "Bearer "+d.APIKey)
	request.Header.Set("Content-Type", "application/json")
	client := d.Client
	if client == nil {
		client = &http.Client{Timeout: 25 * time.Second}
	}
	response, err := client.Do(request)
	if err != nil {
		return NoticeDraftSuggestion{}, fmt.Errorf("notice drafting provider request failed: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
		return NoticeDraftSuggestion{}, fmt.Errorf("notice drafting provider returned HTTP %d", response.StatusCode)
	}
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 128<<10)).Decode(&result); err != nil {
		return NoticeDraftSuggestion{}, fmt.Errorf("invalid notice drafting provider response: %w", err)
	}
	if len(result.Choices) == 0 || strings.TrimSpace(result.Choices[0].Message.Content) == "" {
		return NoticeDraftSuggestion{}, errors.New("notice drafting provider returned no draft")
	}
	content := strings.TrimSpace(result.Choices[0].Message.Content)
	if len(content) > 65536 {
		return NoticeDraftSuggestion{}, errors.New("notice drafting provider response exceeds the notice size limit")
	}
	return NoticeDraftSuggestion{
		Title: input.Title, Content: content, Model: d.Model,
		Warnings: []string{
			"AI-generated text is an unverified draft, not legal advice.",
			"Verify every statement against approved legal sources and actual processing practices before submission for review.",
		},
	}, nil
}
