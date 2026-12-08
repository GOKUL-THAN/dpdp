package deletion

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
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
	if _, err = tx.Exec(ctx, "SELECT set_config('app.tenant_id',$1,true)", tenantID); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func (s *PostgresStore) CreateConnector(ctx context.Context, tenantID, actor string, input ConnectorInput) (Connector, error) {
	if err := ValidateConnector(input); err != nil {
		return Connector{}, err
	}
	if strings.TrimSpace(actor) == "" {
		return Connector{}, invalidInput("connector creator is required")
	}
	configuration, err := json.Marshal(input.Configuration)
	if err != nil {
		return Connector{}, invalidInput("connector configuration must be valid JSON")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Connector{}, err
	}
	defer tx.Rollback(ctx)
	var connector Connector
	var rawConfiguration []byte
	err = tx.QueryRow(ctx, `INSERT INTO deletion_connectors
		(id,tenant_id,organisation_id,asset_id,connector_code,name,connector_type,
		 secret_reference,configuration,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		RETURNING id,organisation_id,asset_id,connector_code,name,connector_type,
		 secret_reference,configuration,active,created_by,created_at`,
		uuid.NewString(), tenantID, input.OrganisationID, input.AssetID, input.ConnectorCode,
		input.Name, string(input.Type), input.SecretReference, configuration, actor).
		Scan(&connector.ID, &connector.OrganisationID, &connector.AssetID,
			&connector.ConnectorCode, &connector.Name, &connector.Type, &connector.SecretReference,
			&rawConfiguration, &connector.Active, &connector.CreatedBy, &connector.CreatedAt)
	if err != nil {
		return Connector{}, err
	}
	if err = json.Unmarshal(rawConfiguration, &connector.Configuration); err != nil {
		return Connector{}, err
	}
	if err = addEvent(ctx, tx, tenantID, connector.OrganisationID, "", "", "connector",
		connector.ID, "created", actor, map[string]interface{}{
			"connector_type": connector.Type, "asset_id": connector.AssetID,
		}); err != nil {
		return Connector{}, err
	}
	return connector, tx.Commit(ctx)
}

func (s *PostgresStore) ListConnectors(ctx context.Context, tenantID, organisationID string) ([]Connector, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,asset_id,connector_code,name,
		connector_type,secret_reference,configuration,active,created_by,created_at
		FROM deletion_connectors WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY created_at DESC`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	connectors := make([]Connector, 0)
	for rows.Next() {
		var connector Connector
		var configuration []byte
		if err = rows.Scan(&connector.ID, &connector.OrganisationID, &connector.AssetID,
			&connector.ConnectorCode, &connector.Name, &connector.Type, &connector.SecretReference,
			&configuration, &connector.Active, &connector.CreatedBy, &connector.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(configuration, &connector.Configuration); err != nil {
			return nil, err
		}
		connectors = append(connectors, connector)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return connectors, tx.Commit(ctx)
}

func (s *PostgresStore) SetConnectorActive(ctx context.Context, tenantID, connectorID, actor string, active bool) (Connector, error) {
	if strings.TrimSpace(actor) == "" {
		return Connector{}, invalidInput("connector action actor is required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Connector{}, err
	}
	defer tx.Rollback(ctx)
	var connector Connector
	var configuration []byte
	err = tx.QueryRow(ctx, `UPDATE deletion_connectors SET active=$1,updated_at=NOW()
		WHERE tenant_id=$2 AND id=$3
		RETURNING id,organisation_id,asset_id,connector_code,name,connector_type,
		 secret_reference,configuration,active,created_by,created_at`,
		active, tenantID, connectorID).Scan(&connector.ID, &connector.OrganisationID,
		&connector.AssetID, &connector.ConnectorCode, &connector.Name, &connector.Type,
		&connector.SecretReference, &configuration, &connector.Active, &connector.CreatedBy, &connector.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Connector{}, ErrNotFound
	}
	if err != nil {
		return Connector{}, err
	}
	if err = json.Unmarshal(configuration, &connector.Configuration); err != nil {
		return Connector{}, err
	}
	action := "deactivated"
	if active {
		action = "activated"
	}
	if err = addEvent(ctx, tx, tenantID, connector.OrganisationID, "", "", "connector",
		connector.ID, action, actor, nil); err != nil {
		return Connector{}, err
	}
	return connector, tx.Commit(ctx)
}

func (s *PostgresStore) CreateRequest(ctx context.Context, tenantID, actor string, input RequestInput) (Request, error) {
	if err := ValidateRequest(input); err != nil {
		return Request{}, err
	}
	if strings.TrimSpace(actor) == "" {
		return Request{}, invalidInput("deletion requester is required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Request{}, err
	}
	defer tx.Rollback(ctx)
	var lifecycleAssetID, lifecycleReference string
	err = tx.QueryRow(ctx, `SELECT asset_id,record_reference FROM retention_lifecycle
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, input.OrganisationID, input.LifecycleID).Scan(&lifecycleAssetID, &lifecycleReference)
	if errors.Is(err, pgx.ErrNoRows) {
		return Request{}, ErrNotFound
	}
	if err != nil {
		return Request{}, err
	}
	connectors := make(map[string]Connector, len(input.Targets))
	for _, targetInput := range input.Targets {
		if targetInput.LifecycleReference != lifecycleReference {
			return Request{}, invalidInput("target lifecycle reference does not match the retention schedule")
		}
		var connector Connector
		var configuration []byte
		err = tx.QueryRow(ctx, `SELECT id,organisation_id,asset_id,connector_code,name,
			connector_type,secret_reference,configuration,active,created_by,created_at
			FROM deletion_connectors
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 AND asset_id=$4 AND active`,
			tenantID, input.OrganisationID, targetInput.ConnectorID, lifecycleAssetID).
			Scan(&connector.ID, &connector.OrganisationID, &connector.AssetID, &connector.ConnectorCode,
				&connector.Name, &connector.Type, &connector.SecretReference, &configuration,
				&connector.Active, &connector.CreatedBy, &connector.CreatedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return Request{}, ErrNotFound
		}
		if err != nil {
			return Request{}, err
		}
		if err = ValidateResourceForLifecycle(connector.Type, targetInput.ResourceReference, lifecycleReference); err != nil {
			return Request{}, err
		}
		connectors[targetInput.ConnectorID] = connector
	}
	var request Request
	err = tx.QueryRow(ctx, `INSERT INTO deletion_requests
		(id,tenant_id,organisation_id,lifecycle_id,reason,requested_by)
		VALUES ($1,$2,$3,$4,$5,$6)
		RETURNING id,organisation_id,lifecycle_id,reason,status,requested_by,created_at,updated_at`,
		uuid.NewString(), tenantID, input.OrganisationID, input.LifecycleID, input.Reason, actor).
		Scan(&request.ID, &request.OrganisationID, &request.LifecycleID, &request.Reason,
			&request.Status, &request.RequestedBy, &request.CreatedAt, &request.UpdatedAt)
	if err != nil {
		return Request{}, err
	}
	request.Targets = make([]Target, 0, len(input.Targets))
	for _, targetInput := range input.Targets {
		rawReference, marshalErr := json.Marshal(targetInput.ResourceReference)
		if marshalErr != nil {
			return Request{}, marshalErr
		}
		resourceHash := sha256.Sum256(rawReference)
		targetID := uuid.NewString()
		connector := connectors[targetInput.ConnectorID]
		var target Target
		err = tx.QueryRow(ctx, `INSERT INTO deletion_request_targets
			(id,tenant_id,organisation_id,request_id,connector_id,lifecycle_reference,resource_reference,resource_hash,
			 backup_reference,backup_expires_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
			RETURNING id,connector_id,lifecycle_reference,resource_reference,backup_reference,backup_expires_at`,
			targetID, tenantID, request.OrganisationID, request.ID, targetInput.ConnectorID,
			targetInput.LifecycleReference, rawReference, hex.EncodeToString(resourceHash[:]), nullIfEmpty(targetInput.BackupReference),
			targetInput.BackupExpiresAt).Scan(&target.ID, &target.ConnectorID, &target.LifecycleReference, &rawReference,
			&target.BackupReference, &target.BackupExpiresAt)
		if err != nil {
			return Request{}, err
		}
		if err = json.Unmarshal(rawReference, &target.ResourceReference); err != nil {
			return Request{}, err
		}
		target.ConnectorName = connector.Name
		target.ConnectorType = connector.Type
		target.AssetID = connector.AssetID
		request.Targets = append(request.Targets, target)
		if target.BackupExpiresAt != nil {
			if _, err = tx.Exec(ctx, `INSERT INTO deletion_backup_expiry
				(id,tenant_id,organisation_id,request_id,target_id,backup_reference,expires_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7)`, uuid.NewString(), tenantID,
				request.OrganisationID, request.ID, target.ID, target.BackupReference, *target.BackupExpiresAt); err != nil {
				return Request{}, err
			}
		}
	}
	if err = addEvent(ctx, tx, tenantID, request.OrganisationID, request.ID, "", "request",
		request.ID, "submitted", actor, map[string]interface{}{
			"lifecycle_id": request.LifecycleID, "target_count": len(request.Targets),
		}); err != nil {
		return Request{}, err
	}
	return request, tx.Commit(ctx)
}

func (s *PostgresStore) ListRequests(ctx context.Context, tenantID, organisationID string) ([]Request, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,lifecycle_id,reason,status,requested_by,
		COALESCE(reviewed_by,''),COALESCE(review_decision,''),reviewed_at,created_at,updated_at
		FROM deletion_requests WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY created_at DESC LIMIT 1000`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	requests := make([]Request, 0)
	for rows.Next() {
		var request Request
		if err = rows.Scan(&request.ID, &request.OrganisationID, &request.LifecycleID,
			&request.Reason, &request.Status, &request.RequestedBy, &request.ReviewedBy,
			&request.ReviewDecision, &request.ReviewedAt, &request.CreatedAt, &request.UpdatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		request.Targets = []Target{}
		requests = append(requests, request)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for index := range requests {
		targets, queryErr := tx.Query(ctx, `SELECT t.id,t.connector_id,t.lifecycle_reference,c.name,c.connector_type,c.asset_id,
			t.resource_reference,t.backup_reference,t.backup_expires_at
			FROM deletion_request_targets t
			JOIN deletion_connectors c ON c.tenant_id=t.tenant_id
			 AND c.organisation_id=t.organisation_id AND c.id=t.connector_id
			WHERE t.tenant_id=$1 AND t.organisation_id=$2 AND t.request_id=$3
			ORDER BY t.created_at`, tenantID, organisationID, requests[index].ID)
		if queryErr != nil {
			return nil, queryErr
		}
		for targets.Next() {
			var target Target
			var rawReference []byte
			if queryErr = targets.Scan(&target.ID, &target.ConnectorID, &target.LifecycleReference, &target.ConnectorName,
				&target.ConnectorType, &target.AssetID, &rawReference, &target.BackupReference,
				&target.BackupExpiresAt); queryErr != nil {
				targets.Close()
				return nil, queryErr
			}
			if queryErr = json.Unmarshal(rawReference, &target.ResourceReference); queryErr != nil {
				targets.Close()
				return nil, queryErr
			}
			requests[index].Targets = append(requests[index].Targets, target)
		}
		targets.Close()
		if queryErr = targets.Err(); queryErr != nil {
			return nil, queryErr
		}
	}
	return requests, tx.Commit(ctx)
}

func (s *PostgresStore) ReviewRequest(ctx context.Context, tenantID, requestID, reviewer, decision, comments string) (Request, error) {
	if strings.TrimSpace(reviewer) == "" || len(comments) > 4000 ||
		(decision != "approve" && decision != "reject") {
		return Request{}, invalidInput("reviewer, valid decision, and comments under 4000 characters are required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Request{}, err
	}
	defer tx.Rollback(ctx)
	var request Request
	var nextStatus string
	var storedDecision string
	if decision == "approve" {
		nextStatus, storedDecision = "scheduled", "approved"
	} else {
		nextStatus, storedDecision = "rejected", "rejected"
	}
	err = tx.QueryRow(ctx, `UPDATE deletion_requests SET status=$1,reviewed_by=$2,
		review_decision=$3,reviewed_at=NOW(),updated_at=NOW()
		WHERE tenant_id=$4 AND id=$5 AND status='pending_review' AND requested_by<>$2
		RETURNING id,organisation_id,lifecycle_id,reason,status,requested_by,
		 COALESCE(reviewed_by,''),COALESCE(review_decision,''),reviewed_at,created_at,updated_at`,
		nextStatus, reviewer, storedDecision, tenantID, requestID).
		Scan(&request.ID, &request.OrganisationID, &request.LifecycleID, &request.Reason,
			&request.Status, &request.RequestedBy, &request.ReviewedBy, &request.ReviewDecision,
			&request.ReviewedAt, &request.CreatedAt, &request.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Request{}, ErrConflict
	}
	if err != nil {
		return Request{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO deletion_approvals
		(id,tenant_id,organisation_id,request_id,decision,reviewer_subject,comments)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, uuid.NewString(), tenantID, request.OrganisationID,
		request.ID, storedDecision, reviewer, comments); err != nil {
		return Request{}, err
	}
	if decision == "approve" {
		rows, queryErr := tx.Query(ctx, `SELECT id FROM deletion_request_targets
			WHERE tenant_id=$1 AND organisation_id=$2 AND request_id=$3 ORDER BY id`,
			tenantID, request.OrganisationID, request.ID)
		if queryErr != nil {
			return Request{}, queryErr
		}
		targetIDs := make([]string, 0)
		for rows.Next() {
			var targetID string
			if queryErr = rows.Scan(&targetID); queryErr != nil {
				rows.Close()
				return Request{}, queryErr
			}
			targetIDs = append(targetIDs, targetID)
		}
		rows.Close()
		if queryErr = rows.Err(); queryErr != nil {
			return Request{}, queryErr
		}
		for _, targetID := range targetIDs {
			hash := sha256.Sum256([]byte(tenantID + ":" + request.ID + ":" + targetID))
			if _, err = tx.Exec(ctx, `INSERT INTO deletion_jobs
				(id,tenant_id,organisation_id,request_id,target_id,idempotency_key)
				VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT (tenant_id,organisation_id,target_id) DO NOTHING`,
				uuid.NewString(), tenantID, request.OrganisationID, request.ID, targetID,
				hex.EncodeToString(hash[:])); err != nil {
				return Request{}, err
			}
		}
	}
	action := "rejected"
	if decision == "approve" {
		action = "approved_and_scheduled"
	}
	if err = addEvent(ctx, tx, tenantID, request.OrganisationID, request.ID, "", "request",
		request.ID, action, reviewer, map[string]interface{}{"comments": comments}); err != nil {
		return Request{}, err
	}
	return request, tx.Commit(ctx)
}

func (s *PostgresStore) ListJobs(ctx context.Context, tenantID, organisationID string) ([]Job, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,request_id,target_id,status,attempt_count,max_attempts,
		next_attempt_at,last_error_code,COALESCE(retention_decision_id::text,''),created_at,updated_at
		FROM deletion_jobs WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY created_at DESC LIMIT 2000`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	jobs := make([]Job, 0)
	for rows.Next() {
		var job Job
		if err = rows.Scan(&job.ID, &job.RequestID, &job.TargetID, &job.Status,
			&job.AttemptCount, &job.MaxAttempts, &job.NextAttemptAt, &job.LastError,
			&job.RetentionDecisionID, &job.CreatedAt, &job.UpdatedAt); err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return jobs, tx.Commit(ctx)
}

func (s *PostgresStore) NextRunnableJob(ctx context.Context, tenantID, organisationID string) (Job, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(ctx)
	var job Job
	err = tx.QueryRow(ctx, `SELECT id,request_id,target_id,status,attempt_count,max_attempts,
		next_attempt_at,last_error_code,COALESCE(retention_decision_id::text,''),created_at,updated_at
		FROM deletion_jobs
		WHERE tenant_id=$1 AND organisation_id=$2
		  AND status IN ('pending','retry_wait') AND next_attempt_at<=NOW()
		ORDER BY next_attempt_at,created_at,id LIMIT 1`,
		tenantID, organisationID).Scan(&job.ID, &job.RequestID, &job.TargetID, &job.Status,
		&job.AttemptCount, &job.MaxAttempts, &job.NextAttemptAt, &job.LastError,
		&job.RetentionDecisionID, &job.CreatedAt, &job.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	return job, tx.Commit(ctx)
}

func (s *PostgresStore) ListAttempts(ctx context.Context, tenantID, organisationID string) ([]Attempt, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT a.id,a.job_id,a.attempt_number,a.outcome,
		COALESCE(a.retention_decision_id::text,''),COALESCE(a.evidence_hash,''),a.verification,
		a.error_code,a.started_at,a.completed_at
		FROM deletion_attempts a
		WHERE a.tenant_id=$1 AND a.organisation_id=$2
		ORDER BY a.created_at DESC LIMIT 2000`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	attempts := make([]Attempt, 0)
	for rows.Next() {
		var attempt Attempt
		var verification []byte
		if err = rows.Scan(&attempt.ID, &attempt.JobID, &attempt.AttemptNumber, &attempt.Outcome,
			&attempt.RetentionDecisionID, &attempt.EvidenceHash, &verification, &attempt.ErrorCode,
			&attempt.StartedAt, &attempt.CompletedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(verification, &attempt.Verification); err != nil {
			return nil, err
		}
		attempts = append(attempts, attempt)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return attempts, tx.Commit(ctx)
}

func (s *PostgresStore) ListBackups(ctx context.Context, tenantID, organisationID string) ([]BackupExpiry, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,request_id,target_id,backup_reference,expires_at,
		status,last_checked_at FROM deletion_backup_expiry
		WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY expires_at`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]BackupExpiry, 0)
	for rows.Next() {
		var item BackupExpiry
		if err = rows.Scan(&item.ID, &item.RequestID, &item.TargetID, &item.BackupReference,
			&item.ExpiresAt, &item.Status, &item.LastCheckedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) MarkBackupExpiries(ctx context.Context, tenantID, organisationID, actor string) ([]BackupExpiry, error) {
	if strings.TrimSpace(actor) == "" {
		return nil, invalidInput("backup expiry check actor is required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `UPDATE deletion_backup_expiry
		SET status='expired',last_checked_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND status='tracked' AND expires_at<=NOW()
		RETURNING id,request_id,target_id,backup_reference,expires_at,status,last_checked_at`,
		tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	items := make([]BackupExpiry, 0)
	for rows.Next() {
		var item BackupExpiry
		if err = rows.Scan(&item.ID, &item.RequestID, &item.TargetID, &item.BackupReference,
			&item.ExpiresAt, &item.Status, &item.LastCheckedAt); err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for _, item := range items {
		if err = addEvent(ctx, tx, tenantID, organisationID, item.RequestID, "",
			"backup", item.ID, "expiry_elapsed_not_verified", actor,
			map[string]interface{}{
				"expires_at":       item.ExpiresAt,
				"verified_expired": false,
			}); err != nil {
			return nil, err
		}
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) GetCertificate(ctx context.Context, tenantID, requestID string) (Certificate, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Certificate{}, err
	}
	defer tx.Rollback(ctx)
	var item Certificate
	var payload []byte
	err = tx.QueryRow(ctx, `SELECT id,request_id,certificate,content_hash,signature,signer_id,issued_at
		FROM deletion_certificates WHERE tenant_id=$1 AND request_id=$2`,
		tenantID, requestID).Scan(&item.ID, &item.RequestID, &payload, &item.ContentHash,
		&item.Signature, &item.SignerID, &item.IssuedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Certificate{}, ErrNotFound
	}
	if err != nil {
		return Certificate{}, err
	}
	if err = json.Unmarshal(payload, &item.Certificate); err != nil {
		return Certificate{}, err
	}
	return item, tx.Commit(ctx)
}

func (s *PostgresStore) ListHistory(ctx context.Context, tenantID, organisationID, targetID string) ([]map[string]interface{}, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,target_type,target_id,action,actor_subject,details,created_at
		FROM deletion_events WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3::uuid IS NULL OR target_id=$3::uuid OR request_id=$3::uuid OR job_id=$3::uuid)
		ORDER BY created_at,id LIMIT 5000`, tenantID, organisationID, nullIfEmpty(targetID))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]map[string]interface{}, 0)
	for rows.Next() {
		var id, targetType, eventTarget, action, actor string
		var details []byte
		var createdAt time.Time
		if err = rows.Scan(&id, &targetType, &eventTarget, &action, &actor, &details, &createdAt); err != nil {
			return nil, err
		}
		var decoded map[string]interface{}
		if err = json.Unmarshal(details, &decoded); err != nil {
			return nil, err
		}
		events = append(events, map[string]interface{}{
			"id": id, "target_type": targetType, "target_id": eventTarget,
			"action": action, "actor": actor, "details": decoded, "created_at": createdAt,
		})
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return events, tx.Commit(ctx)
}

func addEvent(ctx context.Context, tx pgx.Tx, tenantID, organisationID, requestID, jobID, targetType, targetID, action, actor string, details map[string]interface{}) error {
	if strings.TrimSpace(actor) == "" {
		return invalidInput("deletion audit actor is required")
	}
	if details == nil {
		details = map[string]interface{}{}
	}
	encoded, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO deletion_events
		(id,tenant_id,organisation_id,request_id,job_id,target_type,target_id,action,actor_subject,details)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		uuid.NewString(), tenantID, organisationID, nullIfEmpty(requestID),
		nullIfEmpty(jobID), targetType, targetID, action, actor, encoded)
	return err
}

func nullIfEmpty(value string) interface{} {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

var _ Store = (*PostgresStore)(nil)
