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

	"github.com/global-privacy-os/backend/internal/retention"
)

func (s *PostgresStore) ProcessJob(
	ctx context.Context,
	tenantID, jobID, actor string,
	evaluator RetentionTransactionEvaluator,
	registry ProviderRegistry,
	signer CertificateSigner,
) (Job, error) {
	if strings.TrimSpace(actor) == "" || evaluator == nil {
		return Job{}, invalidInput("deletion worker actor and transactional retention evaluator are required")
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Job{}, err
	}
	defer tx.Rollback(ctx)

	var job Job
	var requestStatus, reviewDecision, requestedBy, reviewedBy string
	var lifecycleID, lifecycleReference, lifecycleAssetID string
	var targetLifecycleReference, idempotencyKey, resourceHash string
	var connector Connector
	var configuration, rawReference []byte
	var backupReference string
	var backupExpiresAt *time.Time
	err = tx.QueryRow(ctx, `SELECT j.id,j.request_id,j.target_id,j.status,j.attempt_count,j.max_attempts,
		j.next_attempt_at,j.last_error_code,COALESCE(j.retention_decision_id::text,''),
		j.created_at,j.updated_at,j.idempotency_key,
		r.status,COALESCE(r.review_decision,''),r.requested_by,r.reviewed_by,
		r.lifecycle_id,l.record_reference,l.asset_id,
		c.id,c.organisation_id,c.asset_id,c.connector_code,c.name,c.connector_type,c.secret_reference,
		c.configuration,c.active,c.created_by,c.created_at,
		t.lifecycle_reference,t.resource_reference,t.resource_hash,
		COALESCE(t.backup_reference,''),t.backup_expires_at
		FROM deletion_jobs j
		JOIN deletion_requests r ON r.tenant_id=j.tenant_id
		 AND r.organisation_id=j.organisation_id AND r.id=j.request_id
		JOIN retention_lifecycle l ON l.tenant_id=r.tenant_id
		 AND l.organisation_id=r.organisation_id AND l.id=r.lifecycle_id
		JOIN deletion_request_targets t ON t.tenant_id=j.tenant_id
		 AND t.organisation_id=j.organisation_id AND t.id=j.target_id
		JOIN deletion_connectors c ON c.tenant_id=t.tenant_id
		 AND c.organisation_id=t.organisation_id AND c.id=t.connector_id
		WHERE j.tenant_id=$1 AND j.id=$2
		  AND j.status IN ('pending','retry_wait')
		FOR UPDATE OF j,r,t,c`,
		tenantID, jobID).Scan(&job.ID, &job.RequestID, &job.TargetID, &job.Status,
		&job.AttemptCount, &job.MaxAttempts, &job.NextAttemptAt, &job.LastError,
		&job.RetentionDecisionID, &job.CreatedAt, &job.UpdatedAt, &idempotencyKey,
		&requestStatus, &reviewDecision, &requestedBy, &reviewedBy,
		&lifecycleID, &lifecycleReference, &lifecycleAssetID,
		&connector.ID, &connector.OrganisationID, &connector.AssetID, &connector.ConnectorCode,
		&connector.Name, &connector.Type, &connector.SecretReference, &configuration,
		&connector.Active, &connector.CreatedBy, &connector.CreatedAt,
		&targetLifecycleReference, &rawReference, &resourceHash, &backupReference, &backupExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, ErrConflict
	}
	if err != nil {
		return Job{}, err
	}
	if requestStatus != "scheduled" || reviewDecision != "approved" || job.NextAttemptAt.After(time.Now()) {
		return Job{}, ErrConflict
	}
	if !independentDeletionOperator(actor, requestedBy, reviewedBy) {
		if err = addEvent(ctx, tx, tenantID, connector.OrganisationID, job.RequestID, job.ID,
			"job", job.ID, "blocked_operator_not_independent", actor,
			map[string]interface{}{"request_id": job.RequestID}); err != nil {
			return Job{}, err
		}
		if err = tx.Commit(ctx); err != nil {
			return Job{}, err
		}
		return Job{}, ErrConflict
	}
	if err = json.Unmarshal(configuration, &connector.Configuration); err != nil {
		return Job{}, err
	}
	var reference ResourceReference
	if err = json.Unmarshal(rawReference, &reference); err != nil {
		return Job{}, err
	}
	if connector.AssetID != lifecycleAssetID || targetLifecycleReference != lifecycleReference {
		return Job{}, invalidInput("deletion target no longer matches its retention lifecycle")
	}
	if err = ValidateResourceForLifecycle(connector.Type, reference, lifecycleReference); err != nil {
		return Job{}, err
	}

	now := time.Now().UTC()
	attemptNumber := job.AttemptCount + 1
	job.AttemptCount = attemptNumber
	job.Status = "running"
	if _, err = tx.Exec(ctx, `UPDATE deletion_jobs SET status='running',attempt_count=$1,
		started_at=COALESCE(started_at,$2),updated_at=$2
		WHERE tenant_id=$3 AND organisation_id=$4 AND id=$5`,
		attemptNumber, now, tenantID, connector.OrganisationID, job.ID); err != nil {
		return Job{}, err
	}

	evaluation, err := evaluator.EvaluateTx(ctx, tx, tenantID, actor, retention.EvaluationInput{
		OrganisationID: connector.OrganisationID,
		LifecycleID:    lifecycleID,
	})
	if err != nil {
		return Job{}, err
	}
	job.RetentionDecisionID = evaluation.ID
	if !evaluation.DeletionEligible {
		job.Status = "blocked"
		job.LastError = "retention_policy_not_eligible"
		if err = insertAttempt(ctx, tx, tenantID, connector.OrganisationID, job,
			attemptNumber, "blocked", evaluation.ID, "", map[string]interface{}{
				"outcome": evaluation.Outcome, "reasons": evaluation.Reasons,
				"blocking_hold_ids": evaluation.BlockingHoldIDs,
			}, job.LastError, now); err != nil {
			return Job{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE deletion_jobs SET status='blocked',
			last_error_code=$1,retention_decision_id=$2,completed_at=$3,updated_at=$3
			WHERE tenant_id=$4 AND organisation_id=$5 AND id=$6`,
			job.LastError, evaluation.ID, now, tenantID, connector.OrganisationID, job.ID); err != nil {
			return Job{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE deletion_requests SET status='blocked',updated_at=$1
			WHERE tenant_id=$2 AND organisation_id=$3 AND id=$4`,
			now, tenantID, connector.OrganisationID, job.RequestID); err != nil {
			return Job{}, err
		}
		if err = addEvent(ctx, tx, tenantID, connector.OrganisationID, job.RequestID, job.ID,
			"job", job.ID, "blocked_by_retention", actor, map[string]interface{}{
				"retention_decision_id": evaluation.ID,
				"outcome":               evaluation.Outcome,
				"reasons":               evaluation.Reasons,
			}); err != nil {
			return Job{}, err
		}
		return job, tx.Commit(ctx)
	}
	if err = ValidateConnector(ConnectorInput{
		OrganisationID:  connector.OrganisationID,
		AssetID:         connector.AssetID,
		ConnectorCode:   connector.ConnectorCode,
		Name:            connector.Name,
		Type:            connector.Type,
		SecretReference: connector.SecretReference,
		Configuration:   connector.Configuration,
	}); err != nil {
		return s.recordRetry(ctx, tx, tenantID, actor, connector.OrganisationID,
			job, attemptNumber, evaluation.ID, "invalid_connector_configuration", now)
	}

	var provider Provider
	providerAvailable := false
	if registry != nil {
		provider, providerAvailable = registry.Provider(connector)
	}
	errorCode := ""
	switch {
	case !connector.Active:
		errorCode = "connector_inactive"
	case !providerAvailable:
		errorCode = "provider_unavailable"
	case signer == nil:
		errorCode = "certificate_signer_unavailable"
	}
	if errorCode != "" {
		return s.recordRetry(ctx, tx, tenantID, actor, connector.OrganisationID,
			job, attemptNumber, evaluation.ID, errorCode, now)
	}
	signerID, signature, signErr := signer.Sign([]byte("deletion-certificate-preflight"))
	if signErr != nil || len(signature) == 0 || strings.TrimSpace(signerID) == "" {
		return s.recordRetry(ctx, tx, tenantID, actor, connector.OrganisationID,
			job, attemptNumber, evaluation.ID, "certificate_signer_unavailable", now)
	}

	receipt, alreadyAbsent, providerErr := provider.Reconcile(ctx, connector, reference, idempotencyKey)
	if providerErr == nil && !alreadyAbsent {
		receipt, providerErr = provider.Delete(ctx, connector, reference, idempotencyKey)
	}
	var verification Verification
	if providerErr == nil {
		verification, providerErr = provider.Verify(ctx, connector, reference, receipt)
		if providerErr == nil && (!verification.Absent || len(verification.Evidence) == 0) {
			providerErr = errors.New("connector verification did not provide evidence confirming resource absence")
		}
	}
	if providerErr != nil {
		return s.recordRetry(ctx, tx, tenantID, actor, connector.OrganisationID,
			job, attemptNumber, evaluation.ID, "provider_operation_failed", now)
	}

	providerEvidenceHash, hashErr := hashJSON(receipt.Evidence)
	if hashErr != nil {
		return s.recordRetry(ctx, tx, tenantID, actor, connector.OrganisationID,
			job, attemptNumber, evaluation.ID, "provider_evidence_invalid", now)
	}
	verificationEvidenceHash, hashErr := hashJSON(verification.Evidence)
	if hashErr != nil {
		return s.recordRetry(ctx, tx, tenantID, actor, connector.OrganisationID,
			job, attemptNumber, evaluation.ID, "provider_evidence_invalid", now)
	}
	verificationRecord := map[string]interface{}{
		"resource_absent":                 true,
		"provider_reference_hash":         hashString(receipt.ProviderReference),
		"provider_evidence_hash":          providerEvidenceHash,
		"verification_evidence_hash":      verificationEvidenceHash,
		"reconciled_before_delete":        alreadyAbsent,
		"resource_reference_hash":         resourceHash,
		"backup_reference_hash":           hashString(backupReference),
		"backup_expiry_tracking_deadline": backupExpiresAt,
	}
	evidenceHash, hashErr := hashJSON(map[string]interface{}{
		"job_id": job.ID, "target_id": job.TargetID, "connector_id": connector.ID,
		"retention_decision_id": evaluation.ID, "verification": verificationRecord,
	})
	if hashErr != nil {
		return s.recordRetry(ctx, tx, tenantID, actor, connector.OrganisationID,
			job, attemptNumber, evaluation.ID, "provider_evidence_invalid", now)
	}
	if err = insertAttempt(ctx, tx, tenantID, connector.OrganisationID, job,
		attemptNumber, "verified_absent", evaluation.ID, evidenceHash,
		verificationRecord, "", now); err != nil {
		return Job{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE deletion_jobs SET status='verified',
		last_error_code='',retention_decision_id=$1,completed_at=$2,updated_at=$2
		WHERE tenant_id=$3 AND organisation_id=$4 AND id=$5`,
		evaluation.ID, now, tenantID, connector.OrganisationID, job.ID); err != nil {
		return Job{}, err
	}
	if err = addEvent(ctx, tx, tenantID, connector.OrganisationID, job.RequestID, job.ID,
		"job", job.ID, "verified_absent", actor,
		map[string]interface{}{"retention_decision_id": evaluation.ID, "evidence_hash": evidenceHash}); err != nil {
		return Job{}, err
	}

	var totalJobs, verifiedJobs int
	err = tx.QueryRow(ctx, `SELECT COUNT(*),COUNT(*) FILTER (WHERE status='verified')
		FROM deletion_jobs WHERE tenant_id=$1 AND organisation_id=$2 AND request_id=$3`,
		tenantID, connector.OrganisationID, job.RequestID).Scan(&totalJobs, &verifiedJobs)
	if err != nil {
		return Job{}, err
	}
	if totalJobs > 0 && totalJobs == verifiedJobs {
		if err = issueCertificate(ctx, tx, tenantID, connector.OrganisationID,
			job.RequestID, lifecycleID, actor, signer, now); err != nil {
			return Job{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE deletion_requests SET status='completed',updated_at=$1
			WHERE tenant_id=$2 AND organisation_id=$3 AND id=$4 AND status='scheduled'`,
			now, tenantID, connector.OrganisationID, job.RequestID); err != nil {
			return Job{}, err
		}
		if err = addEvent(ctx, tx, tenantID, connector.OrganisationID, job.RequestID, "",
			"request", job.RequestID, "completed", actor, nil); err != nil {
			return Job{}, err
		}
	}
	job.Status = "verified"
	job.LastError = ""
	return job, tx.Commit(ctx)
}

func independentDeletionOperator(operator, requester, reviewer string) bool {
	operator = strings.TrimSpace(operator)
	return operator != "" &&
		operator != strings.TrimSpace(requester) &&
		operator != strings.TrimSpace(reviewer)
}

func (s *PostgresStore) recordRetry(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, actor, organisationID string,
	job Job,
	attemptNumber int,
	decisionID, errorCode string,
	now time.Time,
) (Job, error) {
	job.LastError = errorCode
	job.Status = "retry_wait"
	if attemptNumber >= job.MaxAttempts {
		job.Status = "failed"
	}
	outcome := "retryable_error"
	if errorCode == "provider_unavailable" || errorCode == "certificate_signer_unavailable" {
		outcome = "provider_unavailable"
	} else if errorCode == "connector_inactive" || errorCode == "invalid_connector_configuration" {
		outcome = "permanent_error"
	}
	nextAttempt := now.Add(retryDelay(attemptNumber))
	if outcome == "permanent_error" {
		job.Status = "failed"
	}
	if err := insertAttempt(ctx, tx, tenantID, organisationID, job,
		attemptNumber, outcome, decisionID, "", map[string]interface{}{},
		errorCode, now); err != nil {
		return Job{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE deletion_jobs SET status=$1,last_error_code=$2,
		retention_decision_id=$3,next_attempt_at=$4,completed_at=$5,updated_at=$6
		WHERE tenant_id=$7 AND organisation_id=$8 AND id=$9`,
		job.Status, errorCode, decisionID, nextAttempt,
		nullIfEmptyTime(job.Status == "failed", now), now,
		tenantID, organisationID, job.ID); err != nil {
		return Job{}, err
	}
	job.NextAttemptAt = nextAttempt
	if job.Status == "failed" {
		if _, err := tx.Exec(ctx, `UPDATE deletion_requests SET status='failed',updated_at=$1
			WHERE tenant_id=$2 AND organisation_id=$3 AND id=$4`,
			now, tenantID, organisationID, job.RequestID); err != nil {
			return Job{}, err
		}
	}
	if err := addEvent(ctx, tx, tenantID, organisationID, job.RequestID, job.ID,
		"job", job.ID, errorCode, actor, map[string]interface{}{
			"attempt": attemptNumber, "will_retry": job.Status == "retry_wait",
		}); err != nil {
		return Job{}, err
	}
	return job, tx.Commit(ctx)
}

func issueCertificate(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, requestID, lifecycleID, actor string,
	signer CertificateSigner,
	issuedAt time.Time,
) error {
	rows, err := tx.Query(ctx, `SELECT t.id,t.connector_id,t.resource_hash,j.retention_decision_id,
		COALESCE(b.backup_reference,''),b.expires_at,a.evidence_hash
		FROM deletion_request_targets t
		JOIN deletion_jobs j ON j.tenant_id=t.tenant_id AND j.organisation_id=t.organisation_id
		 AND j.target_id=t.id AND j.status='verified'
		LEFT JOIN deletion_backup_expiry b ON b.tenant_id=t.tenant_id
		 AND b.organisation_id=t.organisation_id AND b.target_id=t.id
		LEFT JOIN LATERAL (
			SELECT evidence_hash FROM deletion_attempts
			WHERE tenant_id=j.tenant_id AND organisation_id=j.organisation_id AND job_id=j.id
			ORDER BY attempt_number DESC LIMIT 1
		) a ON TRUE
		WHERE t.tenant_id=$1 AND t.organisation_id=$2 AND t.request_id=$3
		ORDER BY t.id`, tenantID, organisationID, requestID)
	if err != nil {
		return err
	}
	targets := make([]map[string]interface{}, 0)
	for rows.Next() {
		var targetID, connectorID, resourceHash, decisionID, backupReference, evidenceHash string
		var backupExpiresAt *time.Time
		if err = rows.Scan(&targetID, &connectorID, &resourceHash, &decisionID, &backupReference,
			&backupExpiresAt, &evidenceHash); err != nil {
			rows.Close()
			return err
		}
		if decisionID == "" || evidenceHash == "" {
			rows.Close()
			return errors.New("verified target is missing its retention decision or evidence hash")
		}
		targets = append(targets, map[string]interface{}{
			"target_id": targetID, "connector_id": connectorID,
			"retention_decision_id":   decisionID,
			"resource_reference_hash": resourceHash, "verification_evidence_hash": evidenceHash,
			"backup_reference_hash": hashString(backupReference), "backup_expires_at": backupExpiresAt,
		})
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	if len(targets) == 0 {
		return errors.New("cannot issue a deletion certificate without verified target evidence")
	}
	body := map[string]interface{}{
		"certificate_version": 1,
		"request_id":          requestID,
		"lifecycle_id":        lifecycleID,
		"issued_at":           issuedAt,
		"verified_targets":    targets,
		"claim":               "Configured targets were verified absent following an eligible retention decision.",
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(encoded)
	contentHash := hex.EncodeToString(digest[:])
	signerID, signature, err := signer.Sign([]byte(contentHash))
	if err != nil {
		return err
	}
	if strings.TrimSpace(signerID) == "" || len(signature) == 0 {
		return errors.New("certificate signer returned an empty identity or signature")
	}
	certificateID := uuid.NewString()
	if _, err = tx.Exec(ctx, `INSERT INTO deletion_certificates
		(id,tenant_id,organisation_id,request_id,certificate,content_hash,signature,signer_id,issued_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT (tenant_id,organisation_id,request_id) DO NOTHING`,
		certificateID, tenantID, organisationID, requestID, encoded, contentHash,
		string(signature), signerID, issuedAt); err != nil {
		return err
	}
	return addEvent(ctx, tx, tenantID, organisationID, requestID, "",
		"certificate", certificateID, "issued", actor,
		map[string]interface{}{"content_hash": contentHash, "signer_id": signerID})
}

func insertAttempt(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID string,
	job Job,
	attemptNumber int,
	outcome, decisionID, evidenceHash string,
	verification map[string]interface{},
	errorCode string,
	startedAt time.Time,
) error {
	encoded, err := json.Marshal(verification)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO deletion_attempts
		(id,tenant_id,organisation_id,job_id,attempt_number,outcome,retention_decision_id,
		 evidence_hash,verification,error_code,started_at,completed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,NOW())`,
		uuid.NewString(), tenantID, organisationID, job.ID, attemptNumber, outcome,
		nullIfEmpty(decisionID), nullIfEmpty(evidenceHash), encoded, errorCode, startedAt)
	return err
}

func retryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 10 {
		attempt = 10
	}
	delay := time.Minute * time.Duration(1<<(attempt-1))
	if delay > 6*time.Hour {
		return 6 * time.Hour
	}
	return delay
}

func hashString(value string) string {
	if value == "" {
		return ""
	}
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

func hashJSON(value interface{}) (string, error) {
	if value == nil {
		return "", nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

func nullIfEmptyTime(include bool, value time.Time) interface{} {
	if !include {
		return nil
	}
	return value
}
