package change

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	nethttp "net/http"
	neturl "net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type PostgresStore struct {
	Pool *pgxpool.Pool
}

func NewPostgresStore(pool *pgxpool.Pool) *PostgresStore {
	return &PostgresStore{Pool: pool}
}

func (s *PostgresStore) begin(ctx context.Context, tenantID string) (pgx.Tx, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.tenant_id',$1,true)", tenantID); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func (s *PostgresStore) ListMonitors(ctx context.Context) ([]SourceMonitor, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id,source_id,enabled,polling_interval_minutes,last_checked_at,next_run_at,
		       COALESCE(last_document_hash,''),COALESCE(last_http_status,0),COALESCE(last_error,'')
		FROM official_source_monitors ORDER BY next_run_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var monitors []SourceMonitor
	for rows.Next() {
		var monitor SourceMonitor
		if err := rows.Scan(&monitor.ID, &monitor.SourceID, &monitor.Enabled,
			&monitor.PollingIntervalMin, &monitor.LastCheckedAt, &monitor.NextRunAt,
			&monitor.LastDocumentHash, &monitor.LastHTTPStatus, &monitor.LastError); err != nil {
			return nil, err
		}
		monitors = append(monitors, monitor)
	}
	return monitors, rows.Err()
}

func (s *PostgresStore) RunMonitor(ctx context.Context, monitorID string) (IngestedDocument, error) {
	var sourceID string
	err := s.Pool.QueryRow(ctx, `SELECT source_id FROM official_source_monitors WHERE id=$1 AND enabled=true`, monitorID).
		Scan(&sourceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return IngestedDocument{}, ErrNotFound
	}
	if err != nil {
		return IngestedDocument{}, err
	}
	return s.IngestDocument(ctx, sourceID, "", nil, nil)
}

func (s *PostgresStore) IngestDocument(ctx context.Context, sourceID, title string, publicationDate, effectiveDate *time.Time) (IngestedDocument, error) {
	var sourceURL string
	var sourceTitle string
	err := s.Pool.QueryRow(ctx, `
		SELECT official_url, title FROM official_legal_sources WHERE id=$1 AND verified=true`, sourceID).
		Scan(&sourceURL, &sourceTitle)
	if errors.Is(err, pgx.ErrNoRows) {
		return IngestedDocument{}, ErrUnsafeSource
	}
	if err != nil {
		return IngestedDocument{}, err
	}
	if strings.TrimSpace(sourceURL) == "" {
		return IngestedDocument{}, ErrUnsafeSource
	}

	parsed, err := neturl.Parse(sourceURL)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return IngestedDocument{}, ErrUnsafeSource
	}
	originalHost := parsed.Host
	client := &nethttp.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *nethttp.Request, via []*nethttp.Request) error {
			if req.URL.Host != originalHost {
				return ErrUnsafeSource
			}
			return nil
		},
	}
	request, err := nethttp.NewRequestWithContext(ctx, nethttp.MethodGet, sourceURL, nil)
	if err != nil {
		return IngestedDocument{}, err
	}
	request.Header.Set("User-Agent", "GLOBAL-PRIVACY-OS/1.0")
	response, err := client.Do(request)
	if err != nil {
		_, _ = s.Pool.Exec(ctx, `
			UPDATE official_source_monitors SET last_checked_at=NOW(),last_error=$2,next_run_at=NOW()+polling_interval_minutes*interval '1 minute',updated_at=NOW()
			WHERE source_id=$1`, sourceID, err.Error())
		return IngestedDocument{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 10<<20))
	if err != nil {
		return IngestedDocument{}, err
	}
	hashBytes := sha256.Sum256(body)
	documentHash := hex.EncodeToString(hashBytes[:])
	previousHash := ""
	_ = s.Pool.QueryRow(ctx, `SELECT COALESCE(last_document_hash,'') FROM official_source_monitors WHERE source_id=$1`, sourceID).
		Scan(&previousHash)
	if previousHash == documentHash {
		_, _ = s.Pool.Exec(ctx, `
			UPDATE official_source_monitors SET last_checked_at=NOW(),last_http_status=$2,last_error=NULL,next_run_at=NOW()+polling_interval_minutes*interval '1 minute',updated_at=NOW()
			WHERE source_id=$1`, sourceID, response.StatusCode)
		return IngestedDocument{
			SourceID: sourceID, SourceURL: sourceURL, Title: sourceTitle,
			DocumentHash: documentHash, PreviousDocumentHash: previousHash,
			HTTPStatus: response.StatusCode, ContentType: response.Header.Get("Content-Type"),
			IngestionStatus: "unchanged", ExtractionStatus: "not_required",
		}, nil
	}

	documentID := uuid.NewString()
	document := IngestedDocument{
		ID: documentID, SourceID: sourceID, SourceURL: sourceURL,
		Title: title, DocumentHash: documentHash, PreviousDocumentHash: previousHash,
		HTTPStatus: response.StatusCode, ContentType: response.Header.Get("Content-Type"),
		PublicationDate: publicationDate, EffectiveDate: effectiveDate,
		IngestionStatus: "ingested", ExtractionStatus: "pending",
	}
	if document.Title == "" {
		document.Title = sourceTitle
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return IngestedDocument{}, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `
		INSERT INTO ingested_regulatory_documents
		    (id,source_id,source_url,title,document_hash,previous_document_hash,http_status,content_type,
		     publication_date,effective_date,ingestion_status,extraction_status)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),$7,$8,$9,$10,'ingested','pending')
		RETURNING id,source_id,source_url,title,document_hash,COALESCE(previous_document_hash,''),
		          COALESCE(http_status,0),COALESCE(content_type,''),publication_date,effective_date,
		          ingestion_status,extraction_status,COALESCE(extraction_summary,'')`,
		documentID, sourceID, sourceURL, document.Title, documentHash, previousHash,
		response.StatusCode, document.ContentType, publicationDate, effectiveDate).
		Scan(&document.ID, &document.SourceID, &document.SourceURL, &document.Title,
			&document.DocumentHash, &document.PreviousDocumentHash, &document.HTTPStatus,
			&document.ContentType, &document.PublicationDate, &document.EffectiveDate,
			&document.IngestionStatus, &document.ExtractionStatus, &document.ExtractionSummary)
	if err != nil {
		return IngestedDocument{}, err
	}

	versionID := uuid.NewString()
	diff, _ := json.Marshal(map[string]interface{}{
		"document_hash_changed":  true,
		"previous_document_hash": previousHash,
		"current_document_hash":  documentHash,
	})
	_, err = tx.Exec(ctx, `
		INSERT INTO regulatory_document_versions
		    (id,document_id,source_id,document_hash,previous_document_hash,publication_date,effective_date,diff_summary,source_url)
		VALUES ($1,$2,$3,$4,NULLIF($5,''),$6,$7,$8,$9)`,
		versionID, documentID, sourceID, documentHash, previousHash,
		publicationDate, effectiveDate, diff, sourceURL)
	if err != nil {
		return IngestedDocument{}, err
	}
	if previousHash != "" {
		_, err = tx.Exec(ctx, `
			INSERT INTO amendment_detections
			    (id,jurisdiction_code,old_document_id,new_document_id,old_hash,new_hash,change_summary,review_status,status)
			SELECT $1,jurisdiction_code,NULL,$2,$3,$4,'Official source document hash changed','draft','open'
			FROM official_legal_sources WHERE id=$5`,
			uuid.NewString(), documentID, previousHash, documentHash, sourceID)
		if err != nil {
			return IngestedDocument{}, err
		}
	}
	_, err = tx.Exec(ctx, `
		UPDATE official_source_monitors
		SET last_checked_at=NOW(),last_document_hash=$2,last_http_status=$3,last_error=NULL,
		    next_run_at=NOW()+polling_interval_minutes*interval '1 minute',updated_at=NOW()
		WHERE source_id=$1`,
		sourceID, documentHash, response.StatusCode)
	if err != nil {
		return IngestedDocument{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return IngestedDocument{}, err
	}
	return document, nil
}

func (s *PostgresStore) ListDocuments(ctx context.Context, sourceID string) ([]IngestedDocument, error) {
	query := `SELECT id,source_id,source_url,title,document_hash,COALESCE(previous_document_hash,''),
	                 COALESCE(http_status,0),COALESCE(content_type,''),publication_date,effective_date,
	                 ingestion_status,extraction_status,COALESCE(extraction_summary,'')
	          FROM ingested_regulatory_documents WHERE 1=1`
	args := []interface{}{}
	if sourceID != "" {
		query += ` AND source_id=$1`
		args = append(args, sourceID)
	}
	query += ` ORDER BY ingested_at DESC`
	rows, err := s.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var documents []IngestedDocument
	for rows.Next() {
		var document IngestedDocument
		if err := rows.Scan(&document.ID, &document.SourceID, &document.SourceURL, &document.Title,
			&document.DocumentHash, &document.PreviousDocumentHash, &document.HTTPStatus,
			&document.ContentType, &document.PublicationDate, &document.EffectiveDate,
			&document.IngestionStatus, &document.ExtractionStatus, &document.ExtractionSummary); err != nil {
			return nil, err
		}
		documents = append(documents, document)
	}
	return documents, rows.Err()
}

func (s *PostgresStore) ListVersions(ctx context.Context, documentID string) ([]DocumentVersion, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id,document_id,source_id,document_hash,COALESCE(previous_document_hash,''),
		       publication_date,effective_date,COALESCE(change_summary,''),diff_summary,source_url
		FROM regulatory_document_versions WHERE document_id=$1 ORDER BY created_at DESC`, documentID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var versions []DocumentVersion
	for rows.Next() {
		var version DocumentVersion
		if err := rows.Scan(&version.ID, &version.DocumentID, &version.SourceID,
			&version.DocumentHash, &version.PreviousDocumentHash, &version.PublicationDate,
			&version.EffectiveDate, &version.ChangeSummary, &version.DiffSummary,
			&version.SourceURL); err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	return versions, rows.Err()
}

func (s *PostgresStore) CreateAISummary(ctx context.Context, summary AIChangeSummary) (AIChangeSummary, error) {
	summary.ID = uuid.NewString()
	citations, _ := json.Marshal(summary.Citations)
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO ai_change_summaries
		    (id,change_id,model_provider,model_name,prompt_version,summary,citations,uncertainty,document_hashes,human_approved)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,false)
		RETURNING id,change_id,COALESCE(model_provider,''),COALESCE(model_name,''),
		          COALESCE(prompt_version,''),COALESCE(summary,''),citations,
		          COALESCE(uncertainty,''),document_hashes,human_approved,COALESCE(reviewed_by,'')`,
		summary.ID, summary.ChangeID, summary.ModelProvider, summary.ModelName,
		summary.PromptVersion, summary.Summary, citations, summary.Uncertainty,
		summary.DocumentHashes).
		Scan(&summary.ID, &summary.ChangeID, &summary.ModelProvider, &summary.ModelName,
			&summary.PromptVersion, &summary.Summary, &summary.Citations,
			&summary.Uncertainty, &summary.DocumentHashes, &summary.HumanApproved,
			&summary.ReviewedBy)
	return summary, err
}

func (s *PostgresStore) ApproveAISummary(ctx context.Context, summaryID, reviewer string) (AIChangeSummary, error) {
	if strings.TrimSpace(reviewer) == "" {
		return AIChangeSummary{}, ErrHumanApprovalRequired
	}
	var summary AIChangeSummary
	err := s.Pool.QueryRow(ctx, `
		UPDATE ai_change_summaries
		SET human_approved=true,reviewed_by=$2,reviewed_at=NOW()
		WHERE id=$1
		RETURNING id,change_id,COALESCE(model_provider,''),COALESCE(model_name,''),
		          COALESCE(prompt_version,''),COALESCE(summary,''),citations,
		          COALESCE(uncertainty,''),document_hashes,human_approved,COALESCE(reviewed_by,'')`,
		summaryID, reviewer).
		Scan(&summary.ID, &summary.ChangeID, &summary.ModelProvider, &summary.ModelName,
			&summary.PromptVersion, &summary.Summary, &summary.Citations,
			&summary.Uncertainty, &summary.DocumentHashes, &summary.HumanApproved,
			&summary.ReviewedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return AIChangeSummary{}, ErrNotFound
	}
	return summary, err
}

func (s *PostgresStore) CreateCustomerImpact(ctx context.Context, tenantID string, impact CustomerImpact) (CustomerImpact, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return CustomerImpact{}, err
	}
	defer tx.Rollback(ctx)
	impact.ID = uuid.NewString()
	actions, err := json.Marshal(impact.RecommendedActions)
	if err != nil {
		return CustomerImpact{}, err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO regulatory_customer_impacts
		    (id,tenant_id,organisation_id,change_id,processing_activity_id,assessment_status,affected,
		     impact_summary,recommended_actions,ai_summary_id,human_approved)
		VALUES ($1,$2,NULLIF($3,''),$4,NULLIF($5,''),'draft',$6,$7,$8,NULLIF($9,''),false)
		RETURNING id,tenant_id,COALESCE(organisation_id,''),change_id,
		          COALESCE(processing_activity_id,''),assessment_status,affected,
		          COALESCE(impact_summary,''),recommended_actions,COALESCE(ai_summary_id,''),
		          human_approved,COALESCE(reviewed_by,'')`,
		impact.ID, tenantID, impact.OrganisationID, impact.ChangeID,
		impact.ProcessingActivityID, impact.Affected, impact.ImpactSummary,
		actions, impact.AISummaryID).
		Scan(&impact.ID, &impact.TenantID, &impact.OrganisationID, &impact.ChangeID,
			&impact.ProcessingActivityID, &impact.AssessmentStatus, &impact.Affected,
			&impact.ImpactSummary, &impact.RecommendedActions, &impact.AISummaryID,
			&impact.HumanApproved, &impact.ReviewedBy)
	if err != nil {
		return CustomerImpact{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return CustomerImpact{}, err
	}
	return impact, nil
}

func (s *PostgresStore) ApproveCustomerImpact(ctx context.Context, tenantID, impactID, reviewer string) (CustomerImpact, error) {
	if strings.TrimSpace(reviewer) == "" {
		return CustomerImpact{}, ErrHumanApprovalRequired
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return CustomerImpact{}, err
	}
	defer tx.Rollback(ctx)
	var impact CustomerImpact
	err = tx.QueryRow(ctx, `
		UPDATE regulatory_customer_impacts
		SET assessment_status='approved',human_approved=true,reviewed_by=$2,reviewed_at=NOW(),updated_at=NOW()
		WHERE id=$1 AND tenant_id=$3
		RETURNING id,tenant_id,COALESCE(organisation_id,''),change_id,
		          COALESCE(processing_activity_id,''),assessment_status,affected,
		          COALESCE(impact_summary,''),recommended_actions,COALESCE(ai_summary_id,''),
		          human_approved,COALESCE(reviewed_by,'')`,
		impactID, reviewer, tenantID).
		Scan(&impact.ID, &impact.TenantID, &impact.OrganisationID, &impact.ChangeID,
			&impact.ProcessingActivityID, &impact.AssessmentStatus, &impact.Affected,
			&impact.ImpactSummary, &impact.RecommendedActions, &impact.AISummaryID,
			&impact.HumanApproved, &impact.ReviewedBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return CustomerImpact{}, ErrNotFound
	}
	if err != nil {
		return CustomerImpact{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return CustomerImpact{}, err
	}
	return impact, nil
}

func (s *PostgresStore) ListCustomerImpacts(ctx context.Context, tenantID string) ([]CustomerImpact, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id,tenant_id,COALESCE(organisation_id,''),change_id,
		       COALESCE(processing_activity_id,''),assessment_status,affected,
		       COALESCE(impact_summary,''),recommended_actions,COALESCE(ai_summary_id,''),
		       human_approved,COALESCE(reviewed_by,'')
		FROM regulatory_customer_impacts WHERE tenant_id=$1 ORDER BY created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var impacts []CustomerImpact
	for rows.Next() {
		var impact CustomerImpact
		if err := rows.Scan(&impact.ID, &impact.TenantID, &impact.OrganisationID,
			&impact.ChangeID, &impact.ProcessingActivityID, &impact.AssessmentStatus,
			&impact.Affected, &impact.ImpactSummary, &impact.RecommendedActions,
			&impact.AISummaryID, &impact.HumanApproved, &impact.ReviewedBy); err != nil {
			return nil, err
		}
		impacts = append(impacts, impact)
	}
	return impacts, rows.Err()
}

func (s *PostgresStore) CreateTask(ctx context.Context, tenantID string, task ComplianceTask) (ComplianceTask, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return ComplianceTask{}, err
	}
	defer tx.Rollback(ctx)
	task.ID = uuid.NewString()
	err = tx.QueryRow(ctx, `
		INSERT INTO regulatory_compliance_tasks
		    (id,tenant_id,organisation_id,customer_impact_id,change_id,title,description,
		     assignee_subject,due_date,priority,status,source_url)
		VALUES ($1,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),$6,$7,NULLIF($8,''),$9,$10,$11,$12)
		RETURNING id,tenant_id,COALESCE(organisation_id,''),COALESCE(customer_impact_id,''),
		          COALESCE(change_id,''),title,COALESCE(description,''),
		          COALESCE(assignee_subject,''),due_date,priority,status,COALESCE(source_url,'')`,
		task.ID, tenantID, task.OrganisationID, task.CustomerImpactID, task.ChangeID,
		task.Title, task.Description, task.AssigneeSubject, task.DueDate,
		task.Priority, task.Status, task.SourceURL).
		Scan(&task.ID, &task.TenantID, &task.OrganisationID, &task.CustomerImpactID,
			&task.ChangeID, &task.Title, &task.Description, &task.AssigneeSubject,
			&task.DueDate, &task.Priority, &task.Status, &task.SourceURL)
	if err != nil {
		return ComplianceTask{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return ComplianceTask{}, err
	}
	return task, nil
}

func (s *PostgresStore) ListTasks(ctx context.Context, tenantID string) ([]ComplianceTask, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id,tenant_id,COALESCE(organisation_id,''),COALESCE(customer_impact_id,''),
		       COALESCE(change_id,''),title,COALESCE(description,''),COALESCE(assignee_subject,''),
		       due_date,priority,status,COALESCE(source_url,'')
		FROM regulatory_compliance_tasks WHERE tenant_id=$1 ORDER BY due_date NULLS LAST,created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []ComplianceTask
	for rows.Next() {
		var task ComplianceTask
		if err := rows.Scan(&task.ID, &task.TenantID, &task.OrganisationID,
			&task.CustomerImpactID, &task.ChangeID, &task.Title, &task.Description,
			&task.AssigneeSubject, &task.DueDate, &task.Priority, &task.Status,
			&task.SourceURL); err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

func (s *PostgresStore) CreateAlert(ctx context.Context, tenantID string, alert ChangeAlert) (ChangeAlert, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return ChangeAlert{}, err
	}
	defer tx.Rollback(ctx)
	alert.ID = uuid.NewString()
	err = tx.QueryRow(ctx, `
		INSERT INTO regulatory_change_alerts
		    (id,tenant_id,organisation_id,change_id,severity,title,message,channel,status)
		VALUES ($1,$2,NULLIF($3,''),$4,$5,$6,$7,$8,'pending')
		RETURNING id,tenant_id,COALESCE(organisation_id,''),change_id,severity,title,
		          COALESCE(message,''),channel,status`,
		alert.ID, tenantID, alert.OrganisationID, alert.ChangeID, alert.Severity,
		alert.Title, alert.Message, alert.Channel).
		Scan(&alert.ID, &alert.TenantID, &alert.OrganisationID, &alert.ChangeID,
			&alert.Severity, &alert.Title, &alert.Message, &alert.Channel, &alert.Status)
	if err != nil {
		return ChangeAlert{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return ChangeAlert{}, err
	}
	return alert, nil
}

func (s *PostgresStore) ListAlerts(ctx context.Context, tenantID string) ([]ChangeAlert, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `
		SELECT id,tenant_id,COALESCE(organisation_id,''),change_id,severity,title,
		       COALESCE(message,''),channel,status
		FROM regulatory_change_alerts WHERE tenant_id=$1 ORDER BY created_at DESC`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var alerts []ChangeAlert
	for rows.Next() {
		var alert ChangeAlert
		if err := rows.Scan(&alert.ID, &alert.TenantID, &alert.OrganisationID,
			&alert.ChangeID, &alert.Severity, &alert.Title, &alert.Message,
			&alert.Channel, &alert.Status); err != nil {
			return nil, err
		}
		alerts = append(alerts, alert)
	}
	return alerts, rows.Err()
}

func (s *PostgresStore) RecordHistory(ctx context.Context, tenantID string, history ChangeHistory) (ChangeHistory, error) {
	history.ID = uuid.NewString()
	previous, _ := json.Marshal(history.PreviousState)
	next, _ := json.Marshal(history.NewState)
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO regulatory_change_history
		    (id,change_id,actor_subject,action,previous_state,new_state,source_url,document_hash,evidence_url)
		VALUES ($1,$2,NULLIF($3,''),$4,$5,$6,NULLIF($7,''),NULLIF($8,''),NULLIF($9,''))`,
		history.ID, history.ChangeID, history.ActorSubject, history.Action,
		previous, next, history.SourceURL, history.DocumentHash, history.EvidenceURL)
	if err != nil {
		return ChangeHistory{}, err
	}
	return history, nil
}

func (s *PostgresStore) ListHistory(ctx context.Context, changeID string) ([]ChangeHistory, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id,change_id,COALESCE(actor_subject,''),action,previous_state,new_state,
		       COALESCE(source_url,''),COALESCE(document_hash,''),COALESCE(evidence_url,'')
		FROM regulatory_change_history WHERE change_id=$1 ORDER BY created_at`, changeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var history []ChangeHistory
	for rows.Next() {
		var item ChangeHistory
		if err := rows.Scan(&item.ID, &item.ChangeID, &item.ActorSubject, &item.Action,
			&item.PreviousState, &item.NewState, &item.SourceURL,
			&item.DocumentHash, &item.EvidenceURL); err != nil {
			return nil, err
		}
		history = append(history, item)
	}
	return history, rows.Err()
}
