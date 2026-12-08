package grievances

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func lockComplaint(ctx context.Context, tx pgx.Tx, tenantID, organisationID, complaintID string) (Complaint, error) {
	item, err := scanComplaint(tx.QueryRow(ctx, `SELECT `+complaintColumns+`
		FROM privacy_complaints WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, complaintID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Complaint{}, ErrNotFound
	}
	return item, err
}

func requireComplaintAccess(item Complaint, actor string, manager bool) error {
	if manager || item.AssignedOfficer == actor {
		return nil
	}
	return ErrNotFound
}

const communicationColumns = `id::text,complaint_id::text,direction,channel,subject,message,
	visibility,external_reference,created_by,created_at`

func scanCommunication(row interface{ Scan(...any) error }) (Communication, error) {
	var item Communication
	err := row.Scan(&item.ID, &item.ComplaintID, &item.Direction, &item.Channel, &item.Subject,
		&item.Message, &item.Visibility, &item.ExternalReference, &item.CreatedBy, &item.CreatedAt)
	return item, err
}

func (s *PostgresStore) AddCommunication(ctx context.Context, tenantID, actor string, manager bool,
	input CommunicationInput) (Communication, error) {
	if ValidateCommunication(input) != nil || strings.TrimSpace(actor) == "" {
		return Communication{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Communication{}, err
	}
	defer tx.Rollback(ctx)
	complaint, err := lockComplaint(ctx, tx, tenantID, input.OrganisationID, input.ComplaintID)
	if err != nil {
		return Communication{}, err
	}
	if err = requireComplaintAccess(complaint, actor, manager); err != nil {
		return Communication{}, err
	}
	if complaint.Status == "withdrawn" {
		return Communication{}, ErrConflict
	}
	item, err := scanCommunication(tx.QueryRow(ctx, `INSERT INTO grievance_communications
		(id,tenant_id,organisation_id,complaint_id,direction,channel,subject,message,
		 visibility,external_reference,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		RETURNING `+communicationColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.ComplaintID,
		input.Direction, input.Channel, strings.TrimSpace(input.Subject), strings.TrimSpace(input.Message),
		input.Visibility, strings.TrimSpace(input.ExternalReference), actor))
	if err != nil {
		return Communication{}, dbConflict(err)
	}
	if err = insertEvent(ctx, tx, tenantID, input.OrganisationID, complaint.ID, actor,
		"communication_logged", map[string]any{
			"communication_id": item.ID, "direction": item.Direction,
			"channel": item.Channel, "visibility": item.Visibility,
		}); err != nil {
		return Communication{}, err
	}
	return item, dbConflict(tx.Commit(ctx))
}

func (s *PostgresStore) ListCommunications(ctx context.Context, tenantID, organisationID,
	complaintID, actor string, manager bool) ([]Communication, error) {
	if !validID(organisationID) || !validID(complaintID) || strings.TrimSpace(actor) == "" {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	complaint, err := lockComplaint(ctx, tx, tenantID, organisationID, complaintID)
	if err != nil {
		return nil, err
	}
	if err = requireComplaintAccess(complaint, actor, manager); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT `+communicationColumns+` FROM grievance_communications
		WHERE tenant_id=$1 AND organisation_id=$2 AND complaint_id=$3
		ORDER BY created_at,id`, tenantID, organisationID, complaintID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Communication, 0)
	for rows.Next() {
		item, scanErr := scanCommunication(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

const documentColumns = `id::text,complaint_id::text,file_name,content_type,content_hash,
	size_bytes,created_by,created_at`

func scanDocument(row interface{ Scan(...any) error }) (Document, error) {
	var item Document
	err := row.Scan(&item.ID, &item.ComplaintID, &item.FileName, &item.ContentType,
		&item.ContentHash, &item.SizeBytes, &item.CreatedBy, &item.CreatedAt)
	return item, err
}

func (s *PostgresStore) AddDocument(ctx context.Context, tenantID, actor, organisationID string,
	manager bool, complaintID string, input DocumentInput, storage DocumentStorage) (Document, error) {
	if !validID(organisationID) || !validID(complaintID) ||
		strings.TrimSpace(actor) == "" || ValidateDocument(input) != nil {
		return Document{}, ErrInvalidInput
	}
	if storage == nil {
		return Document{}, ErrStorage
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Document{}, err
	}
	defer tx.Rollback(ctx)
	complaint, err := lockComplaint(ctx, tx, tenantID, organisationID, complaintID)
	if err != nil {
		return Document{}, err
	}
	if err = requireComplaintAccess(complaint, actor, manager); err != nil {
		return Document{}, err
	}
	if complaint.Status == "withdrawn" {
		return Document{}, ErrConflict
	}
	id := uuid.NewString()
	digest := sha256.Sum256(input.Content)
	item := Document{ID: id, ComplaintID: complaintID, FileName: input.FileName,
		ContentType: input.ContentType, ContentHash: hex.EncodeToString(digest[:]),
		SizeBytes: int64(len(input.Content)), CreatedBy: actor}
	if err = storage.Put(ctx, tenantID, id, input.Content); err != nil {
		return Document{}, fmt.Errorf("%w: store encrypted document: %v", ErrStorage, err)
	}
	cleanup := func(operationErr error) error {
		if deleteErr := storage.Delete(ctx, tenantID, id); deleteErr != nil {
			return fmt.Errorf("%w: %v; encrypted-document cleanup failed: %v", ErrStorage, operationErr, deleteErr)
		}
		return operationErr
	}
	err = tx.QueryRow(ctx, `INSERT INTO grievance_documents
		(id,tenant_id,organisation_id,complaint_id,storage_key,file_name,content_type,
		 content_hash,size_bytes,created_by)
		VALUES ($1,$2,$3,$4,$1,$5,$6,$7,$8,$9)
		RETURNING created_at`, id, tenantID, organisationID, complaintID, input.FileName,
		input.ContentType, item.ContentHash, item.SizeBytes, actor).Scan(&item.CreatedAt)
	if err != nil {
		return Document{}, cleanup(dbConflict(err))
	}
	if err = insertEvent(ctx, tx, tenantID, organisationID, complaintID, actor,
		"supporting_document_added", map[string]any{
			"document_id": item.ID, "content_sha256": item.ContentHash,
			"size_bytes": item.SizeBytes, "file_name": item.FileName,
		}); err != nil {
		return Document{}, cleanup(err)
	}
	if err = tx.Commit(ctx); err != nil {
		return Document{}, cleanup(dbConflict(err))
	}
	return item, nil
}

func (s *PostgresStore) ListDocuments(ctx context.Context, tenantID, organisationID,
	complaintID, actor string, manager, reviewer bool) ([]Document, error) {
	if !validID(organisationID) || !validID(complaintID) || strings.TrimSpace(actor) == "" {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+documentColumns+` FROM grievance_documents d
		WHERE d.tenant_id=$1 AND d.organisation_id=$2 AND d.complaint_id=$3
		  AND ($4 OR $5 OR EXISTS (SELECT 1 FROM privacy_complaints c
		    WHERE c.tenant_id=d.tenant_id AND c.organisation_id=d.organisation_id
		      AND c.id=d.complaint_id AND c.assigned_officer=$6))
		ORDER BY d.created_at,d.id`, tenantID, organisationID, complaintID, manager, reviewer, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Document, 0)
	for rows.Next() {
		item, scanErr := scanDocument(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) GetDocument(ctx context.Context, tenantID, organisationID, actor string,
	manager, reviewer bool, documentID string, storage DocumentStorage) (DocumentResult, error) {
	if !validID(organisationID) || !validID(documentID) || strings.TrimSpace(actor) == "" {
		return DocumentResult{}, ErrInvalidInput
	}
	if storage == nil {
		return DocumentResult{}, ErrStorage
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return DocumentResult{}, err
	}
	defer tx.Rollback(ctx)
	var storageKey string
	var item Document
	err = tx.QueryRow(ctx, `SELECT d.id::text,d.complaint_id::text,d.file_name,d.content_type,
		d.content_hash,d.size_bytes,d.created_by,d.created_at,d.storage_key::text
		FROM grievance_documents d JOIN privacy_complaints c
		  ON c.tenant_id=d.tenant_id AND c.organisation_id=d.organisation_id AND c.id=d.complaint_id
		WHERE d.tenant_id=$1 AND d.organisation_id=$2 AND d.id=$3
		  AND ($4 OR $5 OR c.assigned_officer=$6)`,
		tenantID, organisationID, documentID, manager, reviewer, actor).Scan(
		&item.ID, &item.ComplaintID, &item.FileName, &item.ContentType, &item.ContentHash,
		&item.SizeBytes, &item.CreatedBy, &item.CreatedAt, &storageKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return DocumentResult{}, ErrNotFound
	}
	if err != nil {
		return DocumentResult{}, err
	}
	content, err := storage.Get(ctx, tenantID, storageKey)
	if err != nil {
		return DocumentResult{}, fmt.Errorf("%w: retrieve encrypted document: %v", ErrStorage, err)
	}
	digest := sha256.Sum256(content)
	if int64(len(content)) != item.SizeBytes || hex.EncodeToString(digest[:]) != item.ContentHash {
		return DocumentResult{}, ErrIntegrity
	}
	if err = insertEvent(ctx, tx, tenantID, organisationID, item.ComplaintID, actor,
		"supporting_document_accessed", map[string]any{"document_id": item.ID}); err != nil {
		return DocumentResult{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return DocumentResult{}, err
	}
	return DocumentResult{Document: item, Content: content}, nil
}

const escalationColumns = `id::text,complaint_id::text,jurisdiction_code,authority_name,source_type,
	source_reference,legal_citation,official_source_url,rationale,status,external_reference,
	created_by,COALESCE(reviewed_by,''),COALESCE(review_rationale,''),COALESCE(sent_by,''),
	sent_at,acknowledged_at,closed_at,created_at`

func scanRegulatoryEscalation(row interface{ Scan(...any) error }) (RegulatoryEscalation, error) {
	var item RegulatoryEscalation
	err := row.Scan(&item.ID, &item.ComplaintID, &item.JurisdictionCode, &item.AuthorityName,
		&item.SourceType, &item.SourceReference, &item.LegalCitation, &item.OfficialSourceURL,
		&item.Rationale, &item.Status, &item.ExternalReference, &item.CreatedBy, &item.ReviewedBy,
		&item.ReviewRationale, &item.SentBy, &item.SentAt, &item.AcknowledgedAt,
		&item.ClosedAt, &item.CreatedAt)
	return item, err
}

func (s *PostgresStore) CreateRegulatoryEscalation(ctx context.Context, tenantID, actor string,
	manager bool, input RegulatoryEscalationInput) (RegulatoryEscalation, error) {
	if ValidateRegulatoryEscalation(input) != nil || strings.TrimSpace(actor) == "" {
		return RegulatoryEscalation{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return RegulatoryEscalation{}, err
	}
	defer tx.Rollback(ctx)
	complaint, err := lockComplaint(ctx, tx, tenantID, input.OrganisationID, input.ComplaintID)
	if err != nil {
		return RegulatoryEscalation{}, err
	}
	if err = requireComplaintAccess(complaint, actor, manager); err != nil {
		return RegulatoryEscalation{}, err
	}
	if complaint.Status == "withdrawn" {
		return RegulatoryEscalation{}, ErrConflict
	}
	item, err := scanRegulatoryEscalation(tx.QueryRow(ctx, `INSERT INTO grievance_regulatory_escalations
		(id,tenant_id,organisation_id,complaint_id,jurisdiction_code,authority_name,source_type,
		 source_reference,legal_citation,official_source_url,rationale,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING `+escalationColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.ComplaintID,
		input.JurisdictionCode, strings.TrimSpace(input.AuthorityName), input.SourceType,
		strings.TrimSpace(input.SourceReference), strings.TrimSpace(input.LegalCitation),
		strings.TrimSpace(input.OfficialSourceURL), strings.TrimSpace(input.Rationale), actor))
	if err != nil {
		return RegulatoryEscalation{}, dbConflict(err)
	}
	if err = insertEvent(ctx, tx, tenantID, input.OrganisationID, complaint.ID, actor,
		"regulatory_escalation_requested", map[string]any{
			"escalation_id": item.ID, "jurisdiction_code": item.JurisdictionCode,
			"authority_name": item.AuthorityName,
		}); err != nil {
		return RegulatoryEscalation{}, err
	}
	return item, dbConflict(tx.Commit(ctx))
}

func (s *PostgresStore) ListRegulatoryEscalations(ctx context.Context, tenantID, organisationID,
	complaintID, actor string, manager bool) ([]RegulatoryEscalation, error) {
	if !validID(organisationID) || !validID(complaintID) || strings.TrimSpace(actor) == "" {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+escalationColumns+` FROM grievance_regulatory_escalations e
		WHERE e.tenant_id=$1 AND e.organisation_id=$2 AND e.complaint_id=$3
		  AND ($4 OR EXISTS (SELECT 1 FROM privacy_complaints c
		    WHERE c.tenant_id=e.tenant_id AND c.organisation_id=e.organisation_id
		      AND c.id=e.complaint_id AND c.assigned_officer=$5))
		ORDER BY e.created_at DESC,e.id`, tenantID, organisationID, complaintID, manager, actor)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]RegulatoryEscalation, 0)
	for rows.Next() {
		item, scanErr := scanRegulatoryEscalation(rows)
		if scanErr != nil {
			return nil, scanErr
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func complaintForEscalation(ctx context.Context, tx pgx.Tx, tenantID, organisationID,
	escalationID string) (string, error) {
	var complaintID string
	err := tx.QueryRow(ctx, `SELECT complaint_id::text FROM grievance_regulatory_escalations
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, escalationID).Scan(&complaintID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return complaintID, err
}

func (s *PostgresStore) ReviewRegulatoryEscalation(ctx context.Context, tenantID, actor string,
	input RegulatoryEscalationReview) (RegulatoryEscalation, error) {
	if ValidateRegulatoryEscalationReview(input) != nil || strings.TrimSpace(actor) == "" {
		return RegulatoryEscalation{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return RegulatoryEscalation{}, err
	}
	defer tx.Rollback(ctx)
	complaintID, err := complaintForEscalation(ctx, tx, tenantID, input.OrganisationID, input.EscalationID)
	if err != nil {
		return RegulatoryEscalation{}, err
	}
	if _, err = lockComplaint(ctx, tx, tenantID, input.OrganisationID, complaintID); err != nil {
		return RegulatoryEscalation{}, err
	}
	item, err := scanRegulatoryEscalation(tx.QueryRow(ctx, `SELECT `+escalationColumns+`
		FROM grievance_regulatory_escalations
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.EscalationID))
	if errors.Is(err, pgx.ErrNoRows) {
		return RegulatoryEscalation{}, ErrNotFound
	}
	if err != nil {
		return RegulatoryEscalation{}, err
	}
	if item.Status != "pending_review" || item.CreatedBy == actor {
		return RegulatoryEscalation{}, ErrConflict
	}
	nextStatus := "rejected"
	eventAction := "regulatory_escalation_rejected"
	if input.Decision == "approve" {
		nextStatus, eventAction = "approved", "regulatory_escalation_approved"
	}
	item, err = scanRegulatoryEscalation(tx.QueryRow(ctx, `UPDATE grievance_regulatory_escalations
		SET status=$4,reviewed_by=$5,review_rationale=$6
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING `+escalationColumns, tenantID, input.OrganisationID, input.EscalationID,
		nextStatus, actor, strings.TrimSpace(input.Rationale)))
	if err != nil {
		return RegulatoryEscalation{}, dbConflict(err)
	}
	if err = insertEvent(ctx, tx, tenantID, input.OrganisationID, complaintID, actor, eventAction,
		map[string]any{"escalation_id": item.ID, "rationale": strings.TrimSpace(input.Rationale)}); err != nil {
		return RegulatoryEscalation{}, err
	}
	return item, dbConflict(tx.Commit(ctx))
}

func (s *PostgresStore) ApplyRegulatoryEscalationAction(ctx context.Context, tenantID, actor string,
	manager bool, input RegulatoryEscalationAction) (RegulatoryEscalation, error) {
	if ValidateRegulatoryEscalationAction(input) != nil || strings.TrimSpace(actor) == "" {
		return RegulatoryEscalation{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return RegulatoryEscalation{}, err
	}
	defer tx.Rollback(ctx)
	complaintID, err := complaintForEscalation(ctx, tx, tenantID, input.OrganisationID, input.EscalationID)
	if err != nil {
		return RegulatoryEscalation{}, err
	}
	complaint, err := lockComplaint(ctx, tx, tenantID, input.OrganisationID, complaintID)
	if err != nil {
		return RegulatoryEscalation{}, err
	}
	if err = requireComplaintAccess(complaint, actor, manager); err != nil {
		return RegulatoryEscalation{}, err
	}
	item, err := scanRegulatoryEscalation(tx.QueryRow(ctx, `SELECT `+escalationColumns+`
		FROM grievance_regulatory_escalations
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, input.OrganisationID, input.EscalationID))
	if err != nil {
		return RegulatoryEscalation{}, err
	}
	now := time.Now().UTC()
	var status string
	switch input.Action {
	case "mark_sent":
		if item.Status != "approved" {
			return RegulatoryEscalation{}, ErrConflict
		}
		status, item.SentBy, item.SentAt = "sent", actor, &now
		item.ExternalReference = strings.TrimSpace(input.ExternalReference)
	case "acknowledge":
		if item.Status != "sent" {
			return RegulatoryEscalation{}, ErrConflict
		}
		status, item.AcknowledgedAt = "acknowledged", &now
	case "close":
		if item.Status != "acknowledged" {
			return RegulatoryEscalation{}, ErrConflict
		}
		status, item.ClosedAt = "closed", &now
	}
	item.Status = status
	_, err = tx.Exec(ctx, `UPDATE grievance_regulatory_escalations SET status=$4,
		external_reference=$5,sent_by=NULLIF($6,''),sent_at=$7,acknowledged_at=$8,
		close_rationale=CASE WHEN $4='closed' THEN $9 ELSE close_rationale END,
		closed_at=$10
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, input.OrganisationID, item.ID, status, item.ExternalReference,
		item.SentBy, item.SentAt, item.AcknowledgedAt,
		func() string {
			if status == "closed" {
				return strings.TrimSpace(input.Rationale)
			}
			return ""
		}(), item.ClosedAt)
	if err != nil {
		return RegulatoryEscalation{}, dbConflict(err)
	}
	if err = insertEvent(ctx, tx, tenantID, input.OrganisationID, complaintID, actor,
		"regulatory_escalation_"+input.Action, map[string]any{
			"escalation_id": item.ID, "rationale": strings.TrimSpace(input.Rationale),
			"external_reference": item.ExternalReference,
		}); err != nil {
		return RegulatoryEscalation{}, err
	}
	item, err = scanRegulatoryEscalation(tx.QueryRow(ctx, `SELECT `+escalationColumns+`
		FROM grievance_regulatory_escalations
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, input.OrganisationID, item.ID))
	if err != nil {
		return RegulatoryEscalation{}, err
	}
	return item, dbConflict(tx.Commit(ctx))
}

func (s *PostgresStore) ListHistory(ctx context.Context, tenantID, organisationID,
	complaintID, actor string, manager bool) ([]Event, error) {
	if !validID(organisationID) || !validID(complaintID) || strings.TrimSpace(actor) == "" {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	complaint, err := lockComplaint(ctx, tx, tenantID, organisationID, complaintID)
	if err != nil {
		return nil, err
	}
	if err = requireComplaintAccess(complaint, actor, manager); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT id::text,complaint_id::text,action,actor_subject,details,created_at
		FROM grievance_events WHERE tenant_id=$1 AND organisation_id=$2 AND complaint_id=$3
		ORDER BY created_at,id LIMIT 2000`, tenantID, organisationID, complaintID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Event, 0)
	for rows.Next() {
		var item Event
		var details []byte
		if err = rows.Scan(&item.ID, &item.ComplaintID, &item.Action, &item.Actor, &details, &item.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(details, &item.Details); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) BuildReport(ctx context.Context, tenantID, organisationID string) (Report, error) {
	if !validID(organisationID) {
		return Report{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Report{}, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT status,category,jurisdiction_code,count(*),
		count(*) FILTER (WHERE deadline_at<NOW() AND status NOT IN ('resolved','withdrawn')),
		count(*) FILTER (WHERE escalation_due_at<NOW() AND status NOT IN ('resolved','withdrawn')),
		count(*) FILTER (WHERE assigned_officer='' AND status NOT IN ('resolved','withdrawn'))
		FROM privacy_complaints WHERE tenant_id=$1 AND organisation_id=$2
		GROUP BY status,category,jurisdiction_code`, tenantID, organisationID)
	if err != nil {
		return Report{}, err
	}
	result := Report{GeneratedAt: time.Now().UTC(), ByStatus: map[string]int{},
		ByCategory: map[string]int{}, ByJurisdiction: map[string]int{}}
	for rows.Next() {
		var status, category, jurisdiction string
		var count, overdue, escalationDue, unassigned int
		if err = rows.Scan(&status, &category, &jurisdiction, &count, &overdue,
			&escalationDue, &unassigned); err != nil {
			rows.Close()
			return Report{}, err
		}
		result.Total += count
		result.Overdue += overdue
		result.EscalationDue += escalationDue
		result.Unassigned += unassigned
		result.ByStatus[status] += count
		result.ByCategory[category] += count
		result.ByJurisdiction[jurisdiction] += count
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return Report{}, err
	}
	rows.Close()
	return result, tx.Commit(ctx)
}
