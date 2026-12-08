package assistant

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	pool *pgxpool.Pool
	key  []byte
}

func NewPostgresStore(pool *pgxpool.Pool, key []byte) (*PostgresStore, error) {
	if pool == nil || len(key) != 32 {
		return nil, ErrInvalidInput
	}
	return &PostgresStore{pool: pool, key: append([]byte(nil), key...)}, nil
}

func (s *PostgresStore) begin(ctx context.Context, tenantID, subject string) (pgx.Tx, error) {
	if _, err := uuid.Parse(tenantID); err != nil {
		return nil, ErrInvalidInput
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('app.tenant_id',$1,true), set_config('app.user_subject',$2,true)", tenantID, subject); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func (s *PostgresStore) CreateDocument(
	ctx context.Context,
	tenantID, subject string,
	input DocumentInput,
	chunks []string,
	vectors [][]float32,
) (Document, error) {
	if len(chunks) == 0 || len(chunks) != len(vectors) {
		return Document{}, ErrInvalidInput
	}
	if _, err := uuid.Parse(input.OrganisationID); err != nil {
		return Document{}, ErrInvalidInput
	}
	id := uuid.NewString()
	contentHash := hashText(input.Content)
	tx, err := s.begin(ctx, tenantID, subject)
	if err != nil {
		return Document{}, err
	}
	defer tx.Rollback(ctx)

	doc := Document{
		ID: id, TenantID: tenantID, OrganisationID: input.OrganisationID, Title: strings.TrimSpace(input.Title),
		SourceType: input.SourceType, Status: "pending_review", ContentHash: contentHash,
		OfficialURL: input.OfficialURL, Jurisdiction: strings.ToUpper(input.Jurisdiction),
		Regulation: input.Regulation, LegalProvision: input.LegalProvision,
		EffectiveDate: input.EffectiveDate, VerifiedDate: input.VerifiedDate,
		Authority: input.Authority, AllowedRoles: input.AllowedRoles, CreatedBy: subject,
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO assistant_documents (
			id, tenant_id, organisation_id, title, source_type, status, content_hash,
			official_source_url, jurisdiction_code, regulation_name, legal_provision,
			effective_date, verified_date, issuing_authority, allowed_roles, created_by
		) VALUES (
			$1,$2,$3,$4,$5,'pending_review',$6,NULLIF($7,''),NULLIF($8,''),
			NULLIF($9,''),NULLIF($10,''),NULLIF($11,'')::date,NULLIF($12,'')::date,
			NULLIF($13,''),$14,$15
		) RETURNING created_at`,
		id, tenantID, input.OrganisationID, doc.Title, input.SourceType, contentHash,
		input.OfficialURL, doc.Jurisdiction, input.Regulation, input.LegalProvision,
		input.EffectiveDate, input.VerifiedDate, input.Authority, input.AllowedRoles, subject,
	).Scan(&doc.CreatedAt)
	if err != nil {
		return Document{}, err
	}
	for index, content := range chunks {
		ciphertext, encryptErr := s.encryptChunk(tenantID, id, index, content)
		if encryptErr != nil {
			return Document{}, encryptErr
		}
		vector, vectorErr := vectorLiteral(vectors[index])
		if vectorErr != nil {
			return Document{}, vectorErr
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO assistant_document_chunks (
				id, tenant_id, organisation_id, document_id, chunk_index, content_ciphertext, embedding
			) VALUES ($1,$2,$3,$4,$5,$6,$7::vector)`,
			uuid.NewString(), tenantID, input.OrganisationID, id, index, ciphertext, vector,
		)
		if err != nil {
			return Document{}, err
		}
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO assistant_access_events (
			id, tenant_id, organisation_id, actor_subject, event_type, document_id, output_hash, model
		) VALUES ($1,$2,$3,$4,'document_ingested',$5,$6,'')`,
		uuid.NewString(), tenantID, input.OrganisationID, subject, id, contentHash,
	)
	if err != nil {
		return Document{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Document{}, err
	}
	return doc, nil
}

func (s *PostgresStore) ListDocuments(ctx context.Context, tenantID, organisationID string) ([]Document, error) {
	if _, err := uuid.Parse(organisationID); err != nil {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id::text, organisation_id::text, title, source_type, status, content_hash,
		       COALESCE(official_source_url,''), COALESCE(jurisdiction_code,''),
		       COALESCE(regulation_name,''), COALESCE(legal_provision,''),
		       COALESCE(to_char(effective_date,'YYYY-MM-DD'), ''),
		       COALESCE(to_char(verified_date,'YYYY-MM-DD'), ''),
		       COALESCE(issuing_authority,''), allowed_roles, created_by,
		       COALESCE(reviewed_by,''), created_at
		FROM assistant_documents
		WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY (status='pending_review') DESC, created_at DESC LIMIT 200`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	documents := make([]Document, 0)
	for rows.Next() {
		var document Document
		if err = rows.Scan(&document.ID, &document.OrganisationID, &document.Title,
			&document.SourceType, &document.Status, &document.ContentHash,
			&document.OfficialURL, &document.Jurisdiction, &document.Regulation,
			&document.LegalProvision, &document.EffectiveDate, &document.VerifiedDate,
			&document.Authority, &document.AllowedRoles, &document.CreatedBy,
			&document.ReviewedBy, &document.CreatedAt); err != nil {
			return nil, err
		}
		document.TenantID = tenantID
		documents = append(documents, document)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return documents, nil
}

func (s *PostgresStore) ReviewDocument(
	ctx context.Context,
	tenantID, subject, organisationID string,
	review DocumentReview,
) (Document, error) {
	if _, err := uuid.Parse(review.DocumentID); err != nil {
		return Document{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID, subject)
	if err != nil {
		return Document{}, err
	}
	defer tx.Rollback(ctx)
	var document Document
	err = tx.QueryRow(ctx, `
		UPDATE assistant_documents
		SET status=$1, reviewed_by=$2, reviewed_at=NOW(), review_rationale=$3, updated_at=NOW()
		WHERE id=$4 AND tenant_id=$5 AND organisation_id=$6
		  AND status='pending_review' AND created_by<>$2
		RETURNING id::text, organisation_id::text, title, source_type, status, content_hash,
		          COALESCE(official_source_url,''), COALESCE(jurisdiction_code,''),
		          COALESCE(regulation_name,''), COALESCE(legal_provision,''),
		          COALESCE(to_char(effective_date,'YYYY-MM-DD'), ''),
		          COALESCE(to_char(verified_date,'YYYY-MM-DD'), ''),
		          COALESCE(issuing_authority,''), allowed_roles, created_by, reviewed_by, created_at`,
		map[string]string{"approve": "approved", "reject": "rejected"}[review.Decision],
		subject, strings.TrimSpace(review.Rationale), review.DocumentID, tenantID, organisationID,
	).Scan(&document.ID, &document.OrganisationID, &document.Title, &document.SourceType,
		&document.Status, &document.ContentHash, &document.OfficialURL, &document.Jurisdiction,
		&document.Regulation, &document.LegalProvision, &document.EffectiveDate,
		&document.VerifiedDate, &document.Authority, &document.AllowedRoles,
		&document.CreatedBy, &document.ReviewedBy, &document.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Document{}, ErrConflict
	}
	if err != nil {
		return Document{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO assistant_document_reviews (
			id, tenant_id, organisation_id, document_id, reviewer_subject, decision, rationale
		) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		uuid.NewString(), tenantID, organisationID, review.DocumentID,
		subject, review.Decision, strings.TrimSpace(review.Rationale),
	)
	if err != nil {
		return Document{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO assistant_access_events (
			id, tenant_id, organisation_id, actor_subject, event_type, document_id, output_hash, model
		) VALUES ($1,$2,$3,$4,'document_reviewed',$5,$6,'')`,
		uuid.NewString(), tenantID, organisationID, subject, review.DocumentID, hashText(review.Rationale),
	)
	if err != nil {
		return Document{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Document{}, err
	}
	return document, nil
}

func (s *PostgresStore) CreateDraft(
	ctx context.Context,
	tenantID, organisationID, subject string,
	task Task,
	answer Answer,
	requestHash string,
	sourceIDs []string,
	model string,
) (Draft, error) {
	id := uuid.NewString()
	answer.ID = id
	content, err := json.Marshal(answer)
	if err != nil {
		return Draft{}, fmt.Errorf("encode encrypted assistant draft: %w", err)
	}
	outputHash := hashText(string(content))
	ciphertext, err := s.encryptChunk(tenantID, id, -1, string(content))
	if err != nil {
		return Draft{}, err
	}
	tx, err := s.begin(ctx, tenantID, subject)
	if err != nil {
		return Draft{}, err
	}
	defer tx.Rollback(ctx)
	var createdAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO assistant_drafts (
			id, tenant_id, organisation_id, task, status, created_by,
			answer_hash, answer_ciphertext, model
		) VALUES ($1,$2,$3,$4,'pending_review',$5,$6,$7,$8)
		RETURNING created_at`,
		id, tenantID, organisationID, string(task), subject, outputHash, ciphertext, model,
	).Scan(&createdAt)
	if err != nil {
		return Draft{}, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO assistant_access_events (
			id, tenant_id, organisation_id, actor_subject, event_type, task,
			request_hash, output_hash, source_ids, model, draft_id
		) VALUES ($1,$2,$3,$4,'query',$5,$6,$7,$8,$9,$10)`,
		uuid.NewString(), tenantID, organisationID, subject, string(task),
		requestHash, outputHash, sourceIDs, model, id,
	)
	if err != nil {
		return Draft{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Draft{}, err
	}
	return Draft{
		ID: id, OrganisationID: organisationID, Task: task, Status: "pending_review",
		CreatedBy: subject, CreatedAt: createdAt, Answer: answer,
	}, nil
}

func (s *PostgresStore) ListDrafts(ctx context.Context, tenantID, organisationID string) ([]Draft, error) {
	if _, err := uuid.Parse(organisationID); err != nil {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID, "")
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id::text, organisation_id::text, task, status, created_by,
		       COALESCE(reviewed_by,''), created_at, answer_ciphertext
		FROM assistant_drafts
		WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY (status='pending_review') DESC, created_at DESC LIMIT 100`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	drafts := make([]Draft, 0)
	for rows.Next() {
		var draft Draft
		var ciphertext []byte
		if err = rows.Scan(&draft.ID, &draft.OrganisationID, &draft.Task, &draft.Status,
			&draft.CreatedBy, &draft.ReviewedBy, &draft.CreatedAt, &ciphertext); err != nil {
			return nil, err
		}
		content, decryptErr := s.decryptChunk(tenantID, draft.ID, -1, ciphertext)
		if decryptErr != nil {
			return nil, fmt.Errorf("decrypt assistant draft for review: %w", decryptErr)
		}
		if err = json.Unmarshal([]byte(content), &draft.Answer); err != nil {
			return nil, fmt.Errorf("decode encrypted assistant draft: %w", err)
		}
		drafts = append(drafts, draft)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return drafts, nil
}

func (s *PostgresStore) ReviewDraft(
	ctx context.Context,
	tenantID, subject, organisationID string,
	review DraftReview,
) (Draft, error) {
	if _, err := uuid.Parse(review.DraftID); err != nil {
		return Draft{}, ErrInvalidInput
	}
	status := map[string]string{
		"accept_advisory": "accepted_advisory",
		"reject":          "rejected",
	}[review.Decision]
	if status == "" {
		return Draft{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID, subject)
	if err != nil {
		return Draft{}, err
	}
	defer tx.Rollback(ctx)
	var draft Draft
	var ciphertext []byte
	err = tx.QueryRow(ctx, `
		UPDATE assistant_drafts
		SET status=$1, reviewed_by=$2, reviewed_at=NOW(),
		    review_rationale=$3, updated_at=NOW()
		WHERE id=$4 AND tenant_id=$5 AND organisation_id=$6
		  AND status='pending_review' AND created_by<>$2
		RETURNING id::text, organisation_id::text, task, status, created_by,
		          reviewed_by, created_at, answer_ciphertext`,
		status, subject, strings.TrimSpace(review.Rationale),
		review.DraftID, tenantID, organisationID,
	).Scan(&draft.ID, &draft.OrganisationID, &draft.Task, &draft.Status,
		&draft.CreatedBy, &draft.ReviewedBy, &draft.CreatedAt, &ciphertext)
	if errors.Is(err, pgx.ErrNoRows) {
		return Draft{}, ErrConflict
	}
	if err != nil {
		return Draft{}, err
	}
	content, err := s.decryptChunk(tenantID, draft.ID, -1, ciphertext)
	if err != nil {
		return Draft{}, fmt.Errorf("decrypt assistant draft after review: %w", err)
	}
	if err = json.Unmarshal([]byte(content), &draft.Answer); err != nil {
		return Draft{}, fmt.Errorf("decode assistant draft after review: %w", err)
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO assistant_answer_reviews (
			id, tenant_id, organisation_id, draft_id, reviewer_subject, decision, rationale
		) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		uuid.NewString(), tenantID, organisationID, review.DraftID,
		subject, review.Decision, strings.TrimSpace(review.Rationale),
	)
	if err != nil {
		return Draft{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Draft{}, err
	}
	return draft, nil
}

func (s *PostgresStore) SearchDocuments(
	ctx context.Context,
	scope SearchScope,
	vector []float32,
	candidateIDs []string,
	limit int,
) ([]Source, error) {
	vectorValue, err := vectorLiteral(vector)
	if err != nil {
		return nil, err
	}
	tx, err := s.begin(ctx, scope.TenantID, scope.Subject)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if limit < 1 || limit > 20 {
		limit = 12
	}
	rows, err := tx.Query(ctx, `
		SELECT d.id::text, d.title, d.source_type, c.chunk_index, c.content_ciphertext,
		       d.official_source_url, d.jurisdiction_code, d.regulation_name,
		       d.legal_provision, COALESCE(to_char(d.effective_date,'YYYY-MM-DD'), ''),
		       COALESCE(to_char(d.verified_date,'YYYY-MM-DD'), ''),
		       d.issuing_authority, d.status
		FROM assistant_document_chunks c
		JOIN assistant_documents d
		  ON d.id=c.document_id AND d.tenant_id=c.tenant_id AND d.organisation_id=c.organisation_id
		WHERE c.tenant_id=$1 AND c.organisation_id=$2
		  AND d.status='approved'
		  AND (d.allowed_roles && $3::text[])
		  AND (d.id::text=ANY($4::text[]) OR (c.embedding <=> $5::vector) < 0.72)
		ORDER BY (d.id::text=ANY($4::text[])) DESC, c.embedding <=> $5::vector
		LIMIT $6`,
		scope.TenantID, scope.OrganisationID, scope.Roles, candidateIDs, vectorValue, limit*3)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sources := make([]Source, 0, limit)
	seenDocuments := make(map[string]struct{}, limit)
	for rows.Next() {
		var source Source
		var chunkIndex int
		var ciphertext []byte
		var status string
		if err = rows.Scan(&source.ID, &source.Title, &source.SourceType, &chunkIndex,
			&ciphertext, &source.OfficialURL, &source.Jurisdiction, &source.Regulation,
			&source.LegalProvision, &source.EffectiveDate, &source.VerifiedDate,
			&source.Authority, &status); err != nil {
			return nil, err
		}
		if _, exists := seenDocuments[source.ID]; exists {
			continue
		}
		source.Text, err = s.decryptChunk(scope.TenantID, source.ID, chunkIndex, ciphertext)
		if err != nil {
			return nil, fmt.Errorf("decrypt retrieved assistant source: %w", err)
		}
		source.Official = source.SourceType == "official_legal" && status == "approved"
		seenDocuments[source.ID] = struct{}{}
		sources = append(sources, source)
		if len(sources) == limit {
			break
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return sources, nil
}

func (s *PostgresStore) SearchInventory(
	ctx context.Context,
	scope SearchScope,
	query string,
	limit int,
) ([]Source, error) {
	tx, err := s.begin(ctx, scope.TenantID, scope.Subject)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if limit < 1 || limit > 20 {
		limit = 8
	}
	rows, err := tx.Query(ctx, `
		SELECT id::text, name,
		       concat_ws(E'\n',
		         'Description: ' || COALESCE(description,''),
		         'Asset type: ' || COALESCE(asset_type,''),
		         'Source system: ' || COALESCE(source_system,''),
		         'Processing purpose: ' || COALESCE(processing_purpose,''),
		         'Data categories: ' || array_to_string(category_codes, ', '),
		         'Sensitivity: ' || COALESCE(sensitivity,''),
		         'Jurisdictions: ' || array_to_string(jurisdiction_codes, ', ')
		       ) AS excerpt
		FROM data_inventory_assets
		WHERE tenant_id=$1 AND organisation_id=$2 AND status='active'
		  AND to_tsvector('simple', concat_ws(' ', name, description, asset_type,
		        source_system, processing_purpose, array_to_string(category_codes, ' '),
		        sensitivity, array_to_string(jurisdiction_codes, ' ')))
		      @@ websearch_to_tsquery('simple', $3)
		ORDER BY ts_rank(to_tsvector('simple', concat_ws(' ', name, description,
		        asset_type, source_system, processing_purpose,
		        array_to_string(category_codes, ' '), sensitivity,
		        array_to_string(jurisdiction_codes, ' '))),
		        websearch_to_tsquery('simple', $3)) DESC, name
		LIMIT $4`, scope.TenantID, scope.OrganisationID, query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sources := make([]Source, 0, limit)
	for rows.Next() {
		var source Source
		source.SourceType = "inventory"
		if err = rows.Scan(&source.ID, &source.Title, &source.Text); err != nil {
			return nil, err
		}
		sources = append(sources, source)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return sources, nil
}

func (s *PostgresStore) encryptChunk(tenantID, documentID string, index int, plaintext string) ([]byte, error) {
	block, err := aes.NewCipher(s.tenantKey(tenantID))
	if err != nil {
		return nil, fmt.Errorf("initialize assistant document encryption: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("initialize assistant authenticated encryption: %w", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("generate assistant document nonce: %w", err)
	}
	aad := []byte(fmt.Sprintf("%s\x00%s\x00%d", tenantID, documentID, index))
	return append(nonce, gcm.Seal(nil, nonce, []byte(plaintext), aad)...), nil
}

func (s *PostgresStore) decryptChunk(tenantID, documentID string, index int, ciphertext []byte) (string, error) {
	block, err := aes.NewCipher(s.tenantKey(tenantID))
	if err != nil {
		return "", fmt.Errorf("initialize assistant document decryption: %w", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("initialize assistant authenticated decryption: %w", err)
	}
	if len(ciphertext) < gcm.NonceSize()+gcm.Overhead() {
		return "", fmt.Errorf("assistant document ciphertext is truncated")
	}
	nonce := ciphertext[:gcm.NonceSize()]
	aad := []byte(fmt.Sprintf("%s\x00%s\x00%d", tenantID, documentID, index))
	plaintext, err := gcm.Open(nil, nonce, ciphertext[gcm.NonceSize():], aad)
	if err != nil {
		return "", fmt.Errorf("assistant document ciphertext integrity check failed: %w", err)
	}
	return string(plaintext), nil
}

func (s *PostgresStore) tenantKey(tenantID string) []byte {
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte("privacy-assistant-document-v1\x00" + tenantID))
	return mac.Sum(nil)
}

func vectorLiteral(vector []float32) (string, error) {
	if len(vector) != EmbeddingDimensions {
		return "", ErrInvalidInput
	}
	var result strings.Builder
	result.WriteByte('[')
	for index, value := range vector {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return "", ErrInvalidInput
		}
		if index > 0 {
			result.WriteByte(',')
		}
		result.WriteString(strconv.FormatFloat(float64(value), 'g', -1, 32))
	}
	result.WriteByte(']')
	return result.String(), nil
}

var _ Store = (*PostgresStore)(nil)
