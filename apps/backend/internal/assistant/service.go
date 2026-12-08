package assistant

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const assistantRequestTimeout = 25 * time.Second

type SearchIndex interface {
	Search(context.Context, SearchScope, string) ([]string, error)
	IndexApprovedDocument(context.Context, Document) error
}

type Service struct {
	store                  Store
	provider               Provider
	searchIndex            SearchIndex
	dataProcessingApproved bool
}

func NewService(store Store, provider Provider, searchIndex SearchIndex, dataProcessingApproved bool) *Service {
	return &Service{
		store:                  store,
		provider:               provider,
		searchIndex:            searchIndex,
		dataProcessingApproved: dataProcessingApproved,
	}
}

func (s *Service) Enabled() bool {
	return s != nil && s.store != nil && s.provider != nil && s.dataProcessingApproved
}

func (s *Service) Ingest(ctx context.Context, tenantID, subject string, input DocumentInput) (Document, error) {
	if !s.Enabled() {
		return Document{}, ErrUnavailable
	}
	if !input.ConfirmProvider || strings.TrimSpace(tenantID) == "" || strings.TrimSpace(subject) == "" {
		return Document{}, ErrInvalidInput
	}
	input.Title = strings.TrimSpace(input.Title)
	input.SourceType = strings.TrimSpace(input.SourceType)
	input.Content = strings.TrimSpace(input.Content)
	input.OfficialURL = strings.TrimSpace(input.OfficialURL)
	input.Jurisdiction = strings.ToUpper(strings.TrimSpace(input.Jurisdiction))
	input.Regulation = strings.TrimSpace(input.Regulation)
	input.LegalProvision = strings.TrimSpace(input.LegalProvision)
	input.EffectiveDate = strings.TrimSpace(input.EffectiveDate)
	input.VerifiedDate = strings.TrimSpace(input.VerifiedDate)
	input.Authority = strings.TrimSpace(input.Authority)
	for index := range input.AllowedRoles {
		input.AllowedRoles[index] = strings.TrimSpace(input.AllowedRoles[index])
	}
	if err := ValidateDocumentInput(input); err != nil {
		return Document{}, err
	}
	if input.SourceType == "official_legal" {
		if err := validateOfficialMetadata(input); err != nil {
			return Document{}, err
		}
	}
	chunks := splitIntoChunks(input.Content)
	if len(chunks) == 0 || len(chunks) > 64 {
		return Document{}, ErrInvalidInput
	}
	ctx, cancel := context.WithTimeout(ctx, assistantRequestTimeout)
	defer cancel()
	vectors, err := s.provider.Embed(ctx, chunks)
	if err != nil {
		return Document{}, fmt.Errorf("embed assistant document: %w", err)
	}
	for _, vector := range vectors {
		if len(vector) != EmbeddingDimensions {
			return Document{}, fmt.Errorf("embedding provider returned an unsupported vector dimension")
		}
	}
	if len(input.AllowedRoles) == 0 {
		input.AllowedRoles = []string{"assistant-user"}
	}
	return s.store.CreateDocument(ctx, tenantID, subject, input, chunks, vectors)
}

func (s *Service) ListDocuments(ctx context.Context, tenantID, organisationID string) ([]Document, error) {
	if !s.Enabled() {
		return nil, ErrUnavailable
	}
	return s.store.ListDocuments(ctx, tenantID, organisationID)
}

func (s *Service) ListDrafts(ctx context.Context, tenantID, organisationID string) ([]Draft, error) {
	if !s.Enabled() {
		return nil, ErrUnavailable
	}
	return s.store.ListDrafts(ctx, tenantID, organisationID)
}

func (s *Service) ReviewDocument(
	ctx context.Context,
	tenantID, subject string,
	review DocumentReview,
) (Document, error) {
	if !s.Enabled() {
		return Document{}, ErrUnavailable
	}
	if subject == "" || review.OrganisationID == "" || review.DocumentID == "" ||
		(review.Decision != "approve" && review.Decision != "reject") ||
		strings.TrimSpace(review.Rationale) == "" || len([]rune(review.Rationale)) > 2000 {
		return Document{}, ErrInvalidInput
	}
	if review.Decision == "approve" && s.searchIndex != nil {
		documents, err := s.store.ListDocuments(ctx, tenantID, review.OrganisationID)
		if err != nil {
			return Document{}, fmt.Errorf("load assistant document for review: %w", err)
		}
		var found *Document
		for i := range documents {
			if documents[i].ID == review.DocumentID {
				found = &documents[i]
				break
			}
		}
		if found == nil {
			return Document{}, ErrNotFound
		}
		if found.Status != "pending_review" || found.CreatedBy == subject {
			return Document{}, ErrConflict
		}
		if err := s.searchIndex.IndexApprovedDocument(ctx, *found); err != nil {
			return Document{}, fmt.Errorf("index assistant document metadata: %w", err)
		}
	}
	return s.store.ReviewDocument(ctx, tenantID, subject, review.OrganisationID, review)
}

func (s *Service) ReviewDraft(
	ctx context.Context,
	tenantID, subject string,
	review DraftReview,
) (Draft, error) {
	if !s.Enabled() {
		return Draft{}, ErrUnavailable
	}
	if subject == "" || review.OrganisationID == "" || review.DraftID == "" ||
		(review.Decision != "accept_advisory" && review.Decision != "reject") ||
		strings.TrimSpace(review.Rationale) == "" || len([]rune(review.Rationale)) > 2000 {
		return Draft{}, ErrInvalidInput
	}
	return s.store.ReviewDraft(ctx, tenantID, subject, review.OrganisationID, review)
}

func (s *Service) Ask(
	ctx context.Context,
	scope SearchScope,
	request SearchRequest,
) (Answer, error) {
	if !s.Enabled() {
		return Answer{}, ErrUnavailable
	}
	if !request.ConfirmProvider || !request.Task.Valid() ||
		request.OrganisationID == "" || scope.TenantID == "" || scope.Subject == "" ||
		len([]rune(strings.TrimSpace(request.Question))) == 0 ||
		len([]rune(request.Question)) > MaxQuestionRunes ||
		len([]rune(request.Material)) > MaxMaterialRunes {
		return Answer{}, ErrInvalidInput
	}
	ctx, cancel := context.WithTimeout(ctx, assistantRequestTimeout)
	defer cancel()
	scope.OrganisationID = request.OrganisationID
	question := strings.TrimSpace(request.Question)
	var sources []Source
	if request.Task == TaskInventorySearch {
		inventorySources, err := s.store.SearchInventory(ctx, scope, question, 8)
		if err != nil {
			return Answer{}, fmt.Errorf("search tenant inventory: %w", err)
		}
		sources = inventorySources
	} else {
		vectors, err := s.provider.Embed(ctx, []string{question})
		if err != nil {
			return Answer{}, fmt.Errorf("embed assistant query: %w", err)
		}
		if len(vectors) != 1 || len(vectors[0]) != EmbeddingDimensions {
			return Answer{}, fmt.Errorf("embedding provider returned an unsupported query vector")
		}
		var candidates []string
		if s.searchIndex != nil {
			candidates, err = s.searchIndex.Search(ctx, scope, question)
			if err != nil {
				return Answer{}, fmt.Errorf("search OpenSearch metadata index: %w", err)
			}
		}
		sources, err = s.store.SearchDocuments(ctx, scope, vectors[0], candidates, 12)
		if err != nil {
			return Answer{}, fmt.Errorf("retrieve tenant assistant sources: %w", err)
		}
	}
	sources = deduplicateSources(sources)
	modelAnswer, err := s.provider.Complete(ctx, request.Task, question, request.Material, sources)
	if err != nil {
		return Answer{}, fmt.Errorf("generate assistant analysis: %w", err)
	}
	answer, citedIDs, err := validateModelAnswer(request.Task, sources, modelAnswer, s.provider.Model())
	if err != nil {
		return Answer{}, err
	}
	requestHash := hashText(string(request.Task) + "\x00" + question + "\x00" + request.Material)
	draft, err := s.store.CreateDraft(ctx, scope.TenantID, scope.OrganisationID, scope.Subject,
		request.Task, answer, requestHash, citedIDs, s.provider.Model())
	if err != nil {
		return Answer{}, fmt.Errorf("persist assistant draft and audit event: %w", err)
	}
	answer.ID = draft.ID
	return answer, nil
}

func validateModelAnswer(task Task, sources []Source, modelAnswer ModelAnswer, model string) (Answer, []string, error) {
	response := strings.TrimSpace(modelAnswer.Response)
	if response == "" || len([]rune(response)) > 20000 {
		return Answer{}, nil, fmt.Errorf("assistant provider returned an invalid response")
	}
	if modelAnswer.Confidence != "low" && modelAnswer.Confidence != "medium" && modelAnswer.Confidence != "high" {
		return Answer{}, nil, fmt.Errorf("assistant provider returned an invalid confidence value")
	}
	if len(modelAnswer.Limitations) > 20 {
		return Answer{}, nil, fmt.Errorf("assistant provider returned too many limitations")
	}
	known := make(map[string]Source, len(sources))
	for _, source := range sources {
		known[source.ID] = source
	}
	citations := make([]Citation, 0, len(modelAnswer.CitedSourceIDs))
	citedIDs := make([]string, 0, len(modelAnswer.CitedSourceIDs))
	seen := make(map[string]struct{}, len(modelAnswer.CitedSourceIDs))
	hasVerifiedOfficialCitation := false
	for _, id := range modelAnswer.CitedSourceIDs {
		source, ok := known[id]
		if !ok {
			return Answer{}, nil, fmt.Errorf("assistant provider cited a source that was not retrieved")
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		citedIDs = append(citedIDs, id)
		citation := Citation{
			ID: id, Title: source.Title, SourceType: source.SourceType,
			Excerpt: truncateRunes(source.Text, 600), Official: source.Official,
			Jurisdiction: source.Jurisdiction, Regulation: source.Regulation,
			LegalProvision: source.LegalProvision, OfficialURL: source.OfficialURL,
			EffectiveDate: source.EffectiveDate, VerifiedDate: source.VerifiedDate,
			Authority: source.Authority,
		}
		citations = append(citations, citation)
		if completeLegalCitation(source) {
			hasVerifiedOfficialCitation = true
		}
	}
	answer := Answer{
		Status: "draft", Task: task, Response: response, Citations: citations,
		Confidence:          modelAnswer.Confidence,
		ConfidenceNote:      "Uncalibrated model estimate; not a legal conclusion.",
		Limitations:         cleanLimitations(modelAnswer.Limitations),
		RequiresHumanReview: true, ExecutionPerformed: false, Model: model,
	}
	if task.RequiresOfficialCitation() && !hasVerifiedOfficialCitation {
		answer.Status = "insufficient_evidence"
		answer.Response = "No answer is provided because the retrieved evidence did not include a complete, approved official legal citation. Add and independently verify the relevant official source before relying on legal analysis."
		answer.Confidence = "low"
		answer.Limitations = append(answer.Limitations,
			"Official source metadata, current verification, or a matching citation was unavailable.")
	}
	return answer, citedIDs, nil
}

func validateOfficialMetadata(input DocumentInput) error {
	parsed, err := url.Parse(strings.TrimSpace(input.OfficialURL))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil {
		return ErrInvalidInput
	}
	jurisdiction := strings.ToUpper(strings.TrimSpace(input.Jurisdiction))
	if len(jurisdiction) < 2 || len(jurisdiction) > 3 {
		return ErrInvalidInput
	}
	if _, err := time.Parse("2006-01-02", input.EffectiveDate); err != nil {
		return ErrInvalidInput
	}
	verified, err := time.Parse("2006-01-02", input.VerifiedDate)
	if err != nil || verified.After(time.Now().UTC().Add(24*time.Hour)) {
		return ErrInvalidInput
	}
	return nil
}

func completeLegalCitation(source Source) bool {
	return source.Official && source.Jurisdiction != "" && source.Regulation != "" &&
		source.LegalProvision != "" && source.OfficialURL != "" &&
		source.EffectiveDate != "" && source.VerifiedDate != ""
}

func splitIntoChunks(content string) []string {
	runes := []rune(strings.TrimSpace(content))
	if len(runes) == 0 {
		return nil
	}
	chunks := make([]string, 0, (len(runes)+MaxChunkRunes-1)/(MaxChunkRunes-ChunkOverlapRunes))
	for start := 0; start < len(runes); {
		end := start + MaxChunkRunes
		if end > len(runes) {
			end = len(runes)
		}
		chunk := strings.TrimSpace(string(runes[start:end]))
		if chunk != "" {
			chunks = append(chunks, chunk)
		}
		if end == len(runes) {
			break
		}
		start = end - ChunkOverlapRunes
	}
	return chunks
}

func deduplicateSources(sources []Source) []Source {
	byID := make(map[string]Source, len(sources))
	for _, source := range sources {
		if _, exists := byID[source.ID]; !exists {
			byID[source.ID] = source
		}
	}
	result := make([]Source, 0, len(byID))
	for _, source := range byID {
		result = append(result, source)
	}
	sort.Slice(result, func(i, j int) bool {
		return result[i].ID < result[j].ID
	})
	return result
}

func cleanLimitations(limitations []string) []string {
	result := make([]string, 0, len(limitations)+1)
	for _, limitation := range limitations {
		limitation = strings.TrimSpace(limitation)
		if limitation == "" || len([]rune(limitation)) > 1000 {
			continue
		}
		result = append(result, limitation)
	}
	if len(result) > 20 {
		result = result[:20]
	}
	return result
}

func truncateRunes(value string, limit int) string {
	if !utf8.ValidString(value) {
		value = strings.ToValidUTF8(value, "")
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "..."
}

func hashText(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}
