package integrations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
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

const connectorColumns = `id,organisation_id,name,connector_type,source_system,configuration,
	agent_subjects,permissions,schedule_interval_seconds,max_attempts,enabled,next_run_at,
	last_run_at,last_health_status,COALESCE(last_error_code,''),COALESCE(created_by,''),created_at`

func scanConnector(row interface{ Scan(...any) error }) (Connector, error) {
	var item Connector
	var configuration []byte
	err := row.Scan(&item.ID, &item.OrganisationID, &item.Name, &item.Type, &item.SourceSystem,
		&configuration, &item.AgentSubjects, &item.Permissions, &item.ScheduleIntervalSeconds,
		&item.MaxAttempts, &item.Enabled, &item.NextRunAt, &item.LastRunAt,
		&item.LastHealthStatus, &item.LastErrorCode, &item.CreatedBy, &item.CreatedAt)
	if err != nil {
		return Connector{}, err
	}
	if err = json.Unmarshal(configuration, &item.Configuration); err != nil {
		return Connector{}, err
	}
	if item.Configuration == nil {
		item.Configuration = map[string]interface{}{}
	}
	return item, nil
}

func (s *PostgresStore) CreateConnector(
	ctx context.Context,
	tenantID, actor string,
	input ConnectorInput,
) (Connector, error) {
	if ValidateConnectorInput(input) != nil || strings.TrimSpace(actor) == "" {
		return Connector{}, ErrInvalidInput
	}
	configJSON, err := json.Marshal(input.Configuration)
	if err != nil {
		return Connector{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Connector{}, err
	}
	defer tx.Rollback(ctx)

	item, err := scanConnector(tx.QueryRow(ctx, `INSERT INTO data_discovery_integrations
		(id,tenant_id,organisation_id,name,connector_type,source_system,configuration,
		credential_reference,agent_subjects,permissions,schedule_interval_seconds,max_attempts,
		enabled,next_run_at,last_health_status,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8,$9,$10,$11,$12,true,NOW(),'unknown',$13)
		RETURNING `+connectorColumns,
		uuid.NewString(), tenantID, input.OrganisationID, strings.TrimSpace(input.Name), input.Type,
		strings.TrimSpace(input.SourceSystem), configJSON, input.CredentialReference,
		input.AgentSubjects, input.Permissions, input.ScheduleIntervalSeconds, input.MaxAttempts, actor,
	))
	if err != nil {
		return Connector{}, translateIntegrationError(err)
	}
	item.Configuration = input.Configuration
	if err = appendIntegrationAudit(ctx, tx, tenantID, item.OrganisationID, item.ID,
		"connector_registered", actor, map[string]interface{}{
			"connector_type": item.Type, "source_system": item.SourceSystem,
			"schedule_interval_seconds": item.ScheduleIntervalSeconds,
			"permissions":               item.Permissions,
		}); err != nil {
		return Connector{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Connector{}, translateIntegrationError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListConnectors(ctx context.Context, tenantID, organisationID string) ([]Connector, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+connectorColumns+` FROM data_discovery_integrations
		WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY name,id`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Connector, 0)
	for rows.Next() {
		item, scanErr := scanConnector(rows)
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

func (s *PostgresStore) UpdateConnector(
	ctx context.Context,
	tenantID, actor string,
	input ConnectorUpdate,
) (Connector, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Connector{}, err
	}
	defer tx.Rollback(ctx)
	var enabled interface{}
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	var interval interface{}
	if input.ScheduleIntervalSeconds != nil {
		interval = *input.ScheduleIntervalSeconds
	}
	item, err := scanConnector(tx.QueryRow(ctx, `UPDATE data_discovery_integrations
		SET enabled=COALESCE($4,enabled),
			schedule_interval_seconds=COALESCE($5,schedule_interval_seconds),
			next_run_at=CASE WHEN $4::boolean IS TRUE AND enabled IS FALSE THEN NOW()
				ELSE next_run_at END,
			updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING `+connectorColumns,
		tenantID, input.OrganisationID, input.ConnectorID, enabled, interval))
	if err != nil {
		return Connector{}, translateIntegrationError(err)
	}
	if err = appendIntegrationAudit(ctx, tx, tenantID, input.OrganisationID, input.ConnectorID,
		"connector_updated", actor, map[string]interface{}{
			"enabled": item.Enabled, "schedule_interval_seconds": item.ScheduleIntervalSeconds,
			"action": "connector_updated",
		}); err != nil {
		return Connector{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Connector{}, translateIntegrationError(err)
	}
	return item, nil
}

func (s *PostgresStore) ClaimDueRuns(
	ctx context.Context,
	tenantID, organisationID, agentSubject string,
	limit int,
) ([]ClaimedRun, error) {
	if limit < 1 || limit > 20 {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx, `SELECT id,source_system,next_run_at,schedule_interval_seconds
		FROM data_discovery_integrations
		WHERE tenant_id=$1 AND organisation_id=$2 AND enabled=true
		  AND next_run_at<=NOW() AND $3=ANY(agent_subjects)
		ORDER BY next_run_at LIMIT $4 FOR UPDATE SKIP LOCKED`,
		tenantID, organisationID, agentSubject, limit)
	if err != nil {
		return nil, err
	}
	type dueConnector struct {
		id, sourceSystem string
		scheduledFor     time.Time
		interval         int
	}
	due := make([]dueConnector, 0)
	lockedConnectorIDs := make([]string, 0, limit*2)
	lockedConnectorSet := make(map[string]bool, limit*2)
	for rows.Next() {
		var item dueConnector
		if err = rows.Scan(&item.id, &item.sourceSystem, &item.scheduledFor, &item.interval); err != nil {
			rows.Close()
			return nil, err
		}
		due = append(due, item)
		lockedConnectorIDs = append(lockedConnectorIDs, item.id)
		lockedConnectorSet[item.id] = true
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, item := range due {
		idempotencyKey := fmt.Sprintf("%s/%d", item.id, item.scheduledFor.UTC().Unix())
		_, err = tx.Exec(ctx, `INSERT INTO data_discovery_runs
			(id,tenant_id,organisation_id,integration_id,status,summary,created_by,
			scheduled_for,idempotency_key,max_attempts)
			VALUES ($1,$2,$3,$4,'pending','{}'::jsonb,$5,$6,$7,
				(SELECT max_attempts FROM data_discovery_integrations WHERE tenant_id=$2 AND id=$4))
			ON CONFLICT (tenant_id,idempotency_key) DO NOTHING`,
			uuid.NewString(), tenantID, organisationID, item.id, agentSubject,
			item.scheduledFor, idempotencyKey)
		if err != nil {
			return nil, err
		}
		_, err = tx.Exec(ctx, `UPDATE data_discovery_integrations
			SET next_run_at=NOW()+make_interval(secs=>$3)
			WHERE tenant_id=$1 AND id=$2`, tenantID, item.id, item.interval)
		if err != nil {
			return nil, err
		}
	}

	eligibleRows, err := tx.Query(ctx, `SELECT i.id
		FROM data_discovery_integrations i
		WHERE i.tenant_id=$1 AND i.organisation_id=$2
		  AND $3=ANY(i.agent_subjects)
		  AND EXISTS (
			SELECT 1 FROM data_discovery_runs r
			WHERE r.tenant_id=i.tenant_id AND r.organisation_id=i.organisation_id
			  AND r.integration_id=i.id
			  AND (r.status='pending'
			       OR (r.status='retry_wait' AND r.next_attempt_at<=NOW())
			       OR (r.status='in_progress' AND r.lease_expires_at<=NOW()))
		  )
		  AND (i.enabled=true OR EXISTS (
			SELECT 1 FROM data_discovery_runs exhausted
			WHERE exhausted.tenant_id=i.tenant_id
			  AND exhausted.organisation_id=i.organisation_id
			  AND exhausted.integration_id=i.id
			  AND exhausted.attempt_count>=exhausted.max_attempts
			  AND (exhausted.status='pending'
			       OR (exhausted.status='retry_wait' AND exhausted.next_attempt_at<=NOW())
			       OR (exhausted.status='in_progress' AND exhausted.lease_expires_at<=NOW()))
		  ))
		ORDER BY i.id LIMIT $4 FOR UPDATE OF i SKIP LOCKED`,
		tenantID, organisationID, agentSubject, limit)
	if err != nil {
		return nil, err
	}
	for eligibleRows.Next() {
		var connectorID string
		if err = eligibleRows.Scan(&connectorID); err != nil {
			eligibleRows.Close()
			return nil, err
		}
		if !lockedConnectorSet[connectorID] {
			lockedConnectorIDs = append(lockedConnectorIDs, connectorID)
			lockedConnectorSet[connectorID] = true
		}
	}
	if err = eligibleRows.Err(); err != nil {
		eligibleRows.Close()
		return nil, err
	}
	eligibleRows.Close()

	exhaustedRows, err := tx.Query(ctx, `SELECT r.id,r.integration_id,r.attempt_count
		FROM data_discovery_runs r
		JOIN data_discovery_integrations i ON i.tenant_id=r.tenant_id
			AND i.organisation_id=r.organisation_id AND i.id=r.integration_id
		WHERE r.tenant_id=$1 AND r.organisation_id=$2 AND i.id=ANY($3::uuid[])
		  AND r.attempt_count>=r.max_attempts
		  AND ((r.status='pending') OR (r.status='retry_wait' AND r.next_attempt_at<=NOW())
		       OR (r.status='in_progress' AND r.lease_expires_at<=NOW()))
		ORDER BY r.scheduled_for LIMIT $4 FOR UPDATE OF r SKIP LOCKED`,
		tenantID, organisationID, lockedConnectorIDs, limit)
	if err != nil {
		return nil, err
	}
	type exhaustedRun struct {
		id, connectorID string
		attemptCount    int
	}
	exhausted := make([]exhaustedRun, 0)
	for exhaustedRows.Next() {
		var item exhaustedRun
		if err = exhaustedRows.Scan(&item.id, &item.connectorID, &item.attemptCount); err != nil {
			exhaustedRows.Close()
			return nil, err
		}
		exhausted = append(exhausted, item)
	}
	if err = exhaustedRows.Err(); err != nil {
		exhaustedRows.Close()
		return nil, err
	}
	exhaustedRows.Close()
	for _, item := range exhausted {
		_, err = tx.Exec(ctx, `UPDATE data_discovery_runs SET status='failed',
			last_error_code='attempts_exhausted',completed_at=NOW(),
			lease_owner=NULL,lease_expires_at=NULL,next_attempt_at=NULL
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, item.id)
		if err != nil {
			return nil, err
		}
		if _, err = tx.Exec(ctx, `UPDATE data_discovery_integrations
			SET last_health_status='unhealthy',last_error_code='attempts_exhausted'
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, item.connectorID); err != nil {
			return nil, err
		}
		if err = appendIntegrationAudit(ctx, tx, tenantID, organisationID, item.connectorID,
			"discovery_failed", agentSubject, map[string]interface{}{
				"run_id": item.id, "attempt": item.attemptCount,
				"error_code": "attempts_exhausted", "next_status": "failed",
			}); err != nil {
			return nil, err
		}
	}

	claimRows, err := tx.Query(ctx, `SELECT r.id,r.integration_id,r.organisation_id,r.attempt_count,
		r.max_attempts,r.idempotency_key,i.connector_type,i.source_system,i.configuration,
		i.credential_reference,i.permissions
		FROM data_discovery_runs r
		JOIN data_discovery_integrations i ON i.tenant_id=r.tenant_id
			AND i.organisation_id=r.organisation_id AND i.id=r.integration_id
		WHERE r.tenant_id=$1 AND r.organisation_id=$2 AND i.enabled=true
		  AND i.id=ANY($3::uuid[]) AND r.attempt_count<r.max_attempts
		  AND (r.status='pending'
		       OR (r.status='retry_wait' AND r.next_attempt_at<=NOW())
		       OR (r.status='in_progress' AND r.lease_expires_at<=NOW()))
		ORDER BY r.scheduled_for,r.created_at
		LIMIT $4 FOR UPDATE OF r SKIP LOCKED`,
		tenantID, organisationID, lockedConnectorIDs, limit)
	if err != nil {
		return nil, err
	}
	claimed := make([]ClaimedRun, 0)
	for claimRows.Next() {
		var item ClaimedRun
		var configJSON []byte
		if err = claimRows.Scan(&item.ID, &item.ConnectorID, &item.OrganisationID,
			&item.AttemptCount, &item.MaxAttempts, &item.IdempotencyKey, &item.ConnectorType,
			&item.SourceSystem, &configJSON, &item.CredentialReference, &item.Permissions); err != nil {
			claimRows.Close()
			return nil, err
		}
		if err = json.Unmarshal(configJSON, &item.Configuration); err != nil {
			claimRows.Close()
			return nil, err
		}
		item.AttemptCount++
		err = tx.QueryRow(ctx, `UPDATE data_discovery_runs SET status='in_progress',
			attempt_count=attempt_count+1,started_at=COALESCE(started_at,NOW()),
			lease_owner=$4,lease_expires_at=NOW()+INTERVAL '5 minutes',
			next_attempt_at=NULL
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
			RETURNING lease_expires_at`, tenantID, organisationID, item.ID, agentSubject).Scan(&item.LeaseExpiresAt)
		if err != nil {
			claimRows.Close()
			return nil, err
		}
		_, err = tx.Exec(ctx, `UPDATE data_discovery_integrations SET last_run_at=NOW()
			WHERE tenant_id=$1 AND id=$2`, tenantID, item.ConnectorID)
		if err != nil {
			claimRows.Close()
			return nil, err
		}
		if err = appendIntegrationAudit(ctx, tx, tenantID, item.OrganisationID, item.ConnectorID,
			"discovery_claimed", agentSubject, map[string]interface{}{
				"run_id": item.ID, "attempt": item.AttemptCount,
			}); err != nil {
			claimRows.Close()
			return nil, err
		}
		claimed = append(claimed, item)
	}
	if err = claimRows.Err(); err != nil {
		claimRows.Close()
		return nil, err
	}
	claimRows.Close()
	if err = tx.Commit(ctx); err != nil {
		return nil, translateIntegrationError(err)
	}
	return claimed, nil
}

func (s *PostgresStore) CompleteRun(
	ctx context.Context,
	tenantID, organisationID, agentSubject, runID string,
	report DiscoveryReport,
) (Run, error) {
	reportJSON, err := json.Marshal(report)
	if err != nil {
		return Run{}, ErrInvalidInput
	}
	digest := sha256.Sum256(reportJSON)
	reportHash := hex.EncodeToString(digest[:])
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = lockRunConnector(ctx, tx, tenantID, organisationID, runID); err != nil {
		return Run{}, err
	}

	var run Run
	var idempotencyKey, oldHash, leaseOwner string
	var sourceSystem string
	var permissions []string
	var previousSummary []byte
	err = tx.QueryRow(ctx, `SELECT r.id,r.connector_id,r.organisation_id,r.status,
		r.attempt_count,r.max_attempts,r.discovered_count,r.created_count,r.updated_count,
		COALESCE(r.last_error_code,''),r.summary,r.scheduled_for,r.started_at,r.completed_at,
		r.created_at,r.idempotency_key,COALESCE(r.report_hash,''),COALESCE(r.lease_owner,''),
		i.source_system,i.permissions
		FROM data_discovery_runs r JOIN data_discovery_integrations i
		  ON i.tenant_id=r.tenant_id AND i.organisation_id=r.organisation_id AND i.id=r.integration_id
		WHERE r.tenant_id=$1 AND r.organisation_id=$2 AND r.id=$3 FOR UPDATE OF r`,
		tenantID, organisationID, runID).Scan(&run.ID, &run.ConnectorID, &run.OrganisationID,
		&run.Status, &run.AttemptCount, &run.MaxAttempts, &run.Discovered, &run.Created,
		&run.Updated, &run.ErrorCode, &previousSummary, &run.ScheduledFor, &run.StartedAt,
		&run.CompletedAt, &run.CreatedAt, &idempotencyKey, &oldHash, &leaseOwner,
		&sourceSystem, &permissions)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}
	if err = json.Unmarshal(previousSummary, &run.Summary); err != nil {
		return Run{}, err
	}
	if run.Status == "succeeded" {
		if oldHash == reportHash && idempotencyKey == report.IdempotencyKey {
			return s.readRun(ctx, tx, tenantID, organisationID, runID)
		}
		return Run{}, ErrConflict
	}
	if run.Status != "in_progress" || leaseOwner != agentSubject || idempotencyKey != report.IdempotencyKey {
		return Run{}, ErrConflict
	}
	if err = validateReportPermissions(report, permissions); err != nil {
		return Run{}, err
	}

	resourceIDs := make(map[string]string, len(report.Assets))
	created, updated := 0, 0
	categoryTotals := make(map[string]int)
	for _, asset := range report.Assets {
		assetID, wasCreated, categories, importErr := importDiscoveredAsset(ctx, tx,
			tenantID, organisationID, agentSubject, run.ConnectorID, run.ID, sourceSystem, asset)
		if importErr != nil {
			return Run{}, importErr
		}
		resourceIDs[asset.ResourceKey] = assetID
		if wasCreated {
			created++
		} else {
			updated++
		}
		for _, category := range categories {
			categoryTotals[category]++
		}
	}
	for _, edge := range report.Lineage {
		_, err = tx.Exec(ctx, `INSERT INTO data_asset_lineage
			(id,tenant_id,organisation_id,from_asset_id,to_asset_id,relationship,description,created_by)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`,
			uuid.NewString(), tenantID, organisationID, resourceIDs[edge.FromResourceKey],
			resourceIDs[edge.ToResourceKey], edge.Relationship, "Discovered during connector run "+run.ID, agentSubject)
		if err != nil {
			return Run{}, err
		}
	}
	summary, err := json.Marshal(map[string]interface{}{
		"asset_count": len(report.Assets), "lineage_count": len(report.Lineage),
		"category_counts": categoryTotals, "metadata_only": true,
	})
	if err != nil {
		return Run{}, err
	}
	var summaryData []byte
	err = tx.QueryRow(ctx, `UPDATE data_discovery_runs SET status='succeeded',
		discovered_count=$4,created_count=$5,updated_count=$6,error_count=0,
		summary=$7::jsonb,report_hash=$8,last_error_code=NULL,lease_owner=NULL,
		lease_expires_at=NULL,completed_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING id,integration_id,organisation_id,status,attempt_count,max_attempts,
			discovered_count,created_count,updated_count,COALESCE(last_error_code,''),
			summary,scheduled_for,started_at,completed_at,created_at`,
		tenantID, organisationID, runID, len(report.Assets), created, updated, summary, reportHash,
	).Scan(&run.ID, &run.ConnectorID, &run.OrganisationID, &run.Status, &run.AttemptCount,
		&run.MaxAttempts, &run.Discovered, &run.Created, &run.Updated, &run.ErrorCode,
		&summaryData, &run.ScheduledFor, &run.StartedAt, &run.CompletedAt, &run.CreatedAt)
	if err != nil {
		return Run{}, err
	}
	if err = json.Unmarshal(summaryData, &run.Summary); err != nil {
		return Run{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE data_discovery_integrations
		SET last_health_status='healthy',last_error_code=NULL,last_run_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, run.ConnectorID); err != nil {
		return Run{}, err
	}
	if err = appendIntegrationAudit(ctx, tx, tenantID, organisationID, run.ConnectorID,
		"discovery_completed", agentSubject, map[string]interface{}{
			"run_id": run.ID, "attempt": run.AttemptCount, "report_hash": reportHash,
			"discovered_count": run.Discovered, "created_count": run.Created,
			"updated_count": run.Updated,
		}); err != nil {
		return Run{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Run{}, translateIntegrationError(err)
	}
	return run, nil
}

func validateReportPermissions(report DiscoveryReport, permissions []string) error {
	canScan := false
	canReadSchema := false
	for _, permission := range permissions {
		if permission == "scan_locally" {
			canScan = true
		}
		if permission == "read_schema" {
			canReadSchema = true
		}
	}
	for _, asset := range report.Assets {
		for _, field := range asset.Fields {
			if !canReadSchema || !canScan && len(field.DetectedCategories) > 0 {
				return ErrInvalidInput
			}
		}
	}
	return nil
}

func importDiscoveredAsset(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, actor, connectorID, runID, sourceSystem string,
	input DiscoveredAsset,
) (string, bool, []string, error) {
	assetKey := connectorID + ":" + input.ResourceKey
	if len(assetKey) > 280 {
		return "", false, nil, ErrInvalidInput
	}
	if _, err := tx.Exec(ctx,
		`SELECT pg_advisory_xact_lock(hashtextextended($1,0))`,
		tenantID+"\x00"+organisationID+"\x00"+assetKey); err != nil {
		return "", false, nil, err
	}
	fieldData := make([]map[string]interface{}, 0, len(input.Fields))
	categorySet := map[string]bool{}
	sensitivity := "unclassified"
	for _, field := range input.Fields {
		categories, fieldSensitivity := ClassifyField(field)
		for _, category := range categories {
			categorySet[category] = true
		}
		sensitivity = HighestSensitivity(sensitivity, fieldSensitivity)
		fieldData = append(fieldData, map[string]interface{}{
			"name": field.Name, "data_type": field.DataType, "nullable": field.Nullable,
			"category_codes": categories, "sensitivity": fieldSensitivity,
		})
	}
	categories := make([]string, 0, len(categorySet))
	for category := range categorySet {
		categories = append(categories, category)
	}
	sort.Strings(categories)
	metadata, err := json.Marshal(map[string]interface{}{
		"connector_id": connectorID, "connector_run_id": runID,
		"fields": fieldData, "metadata_only": true,
	})
	if err != nil {
		return "", false, nil, err
	}
	var existingID, previousSensitivity string
	var previousClassifications []byte
	var previousCategories []string
	err = tx.QueryRow(ctx, `SELECT id,sensitivity,jurisdiction_classifications,category_codes
		FROM data_inventory_assets
		WHERE tenant_id=$1 AND organisation_id=$2 AND asset_key=$3 FOR UPDATE`,
		tenantID, organisationID, assetKey).Scan(&existingID, &previousSensitivity,
		&previousClassifications, &previousCategories)
	existed := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil, err
	}
	if previousSensitivity == "" {
		previousSensitivity = "unclassified"
	}
	newSensitivity := HighestSensitivity(previousSensitivity, sensitivity)
	previousSensitivityForHistory := previousSensitivity
	if !existed {
		previousSensitivityForHistory = ""
	}
	mergedCategories := make([]string, len(previousCategories))
	copy(mergedCategories, previousCategories)
	for _, category := range categories {
		if !containsString(mergedCategories, category) {
			mergedCategories = append(mergedCategories, category)
		}
	}
	sort.Strings(mergedCategories)
	previousJurisdiction := previousClassifications
	if len(previousJurisdiction) == 0 {
		previousJurisdiction = []byte("{}")
	}
	var assetID string
	var recordCount interface{}
	if input.RecordCount != nil {
		recordCount = *input.RecordCount
	}
	err = tx.QueryRow(ctx, `INSERT INTO data_inventory_assets
		(id,tenant_id,organisation_id,asset_key,name,asset_type,source_system,source_type,
		storage_region,category_codes,sensitivity,record_count,discovered_at,last_classified_at,
		status,metadata,created_by,updated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,'discovery',NULLIF($8,''),$9,$10,$11,NOW(),NOW(),
			'active',$12::jsonb,$13,$13)
		ON CONFLICT (tenant_id,organisation_id,asset_key) DO UPDATE SET
			name=EXCLUDED.name,asset_type=EXCLUDED.asset_type,source_system=EXCLUDED.source_system,
			source_type='discovery',
			storage_region=COALESCE(EXCLUDED.storage_region,data_inventory_assets.storage_region),
			category_codes=EXCLUDED.category_codes,sensitivity=EXCLUDED.sensitivity,
			record_count=COALESCE(EXCLUDED.record_count,data_inventory_assets.record_count),
			discovered_at=NOW(),last_classified_at=NOW(),
			metadata=EXCLUDED.metadata,updated_by=EXCLUDED.updated_by,updated_at=NOW()
		RETURNING id`,
		uuid.NewString(), tenantID, organisationID, assetKey, strings.TrimSpace(input.Name),
		input.AssetType, sourceSystem, input.StorageRegion, mergedCategories, newSensitivity,
		recordCount, metadata, actor).Scan(&assetID)
	if err != nil {
		return "", false, nil, err
	}
	if previousSensitivity != newSensitivity || !sameStrings(previousCategories, mergedCategories) {
		_, err = tx.Exec(ctx, `INSERT INTO data_asset_classification_history
			(id,tenant_id,asset_id,previous_sensitivity,new_sensitivity,
			previous_jurisdiction_classifications,new_jurisdiction_classifications,
			category_codes,classification_source,actor_subject,rationale)
			VALUES ($1,$2,$3,NULLIF($4,'')::text,$5,$6,$6,$7,
				'connector_discovery',$8,
				'Inferred from schema metadata and permitted local checks; raw samples are not persisted.')`,
			uuid.NewString(), tenantID, assetID, previousSensitivityForHistory, newSensitivity,
			previousJurisdiction, mergedCategories, actor)
		if err != nil {
			return "", false, nil, err
		}
	}
	return assetID, !existed, mergedCategories, nil
}

func containsString(values []string, expected string) bool {
	for _, value := range values {
		if value == expected {
			return true
		}
	}
	return false
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func (s *PostgresStore) FailRun(
	ctx context.Context,
	tenantID, organisationID, agentSubject, runID, errorCode string,
) (Run, error) {
	if !validErrorCodes[errorCode] {
		return Run{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return Run{}, err
	}
	defer tx.Rollback(ctx)
	connectorID, err := lockRunConnector(ctx, tx, tenantID, organisationID, runID)
	if err != nil {
		return Run{}, err
	}
	var leaseOwner string
	var attemptCount, maxAttempts int
	var status string
	err = tx.QueryRow(ctx, `SELECT status,attempt_count,max_attempts,COALESCE(lease_owner,'')
		FROM data_discovery_runs WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, runID).Scan(&status, &attemptCount, &maxAttempts, &leaseOwner)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, ErrNotFound
	}
	if err != nil {
		return Run{}, err
	}
	if status != "in_progress" || leaseOwner != agentSubject {
		return Run{}, ErrConflict
	}
	nextStatus := "failed"
	retryDelay := time.Duration(0)
	if attemptCount < maxAttempts {
		nextStatus = "retry_wait"
		retryDelay = time.Duration(1<<min(attemptCount-1, 6)) * time.Minute
	}
	var run Run
	var summaryData []byte
	err = tx.QueryRow(ctx, `UPDATE data_discovery_runs SET status=$4,last_error_code=$5,
		error_count=error_count+1,lease_owner=NULL,lease_expires_at=NULL,
		next_attempt_at=CASE WHEN $4='retry_wait' THEN NOW()+$6::interval ELSE NULL END,
		completed_at=CASE WHEN $4='failed' THEN NOW() ELSE NULL END
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING id,integration_id,organisation_id,status,attempt_count,max_attempts,
			discovered_count,created_count,updated_count,COALESCE(last_error_code,''),
			summary,scheduled_for,started_at,completed_at,created_at`,
		tenantID, organisationID, runID, nextStatus, errorCode,
		fmt.Sprintf("%f seconds", retryDelay.Seconds()),
	).Scan(&run.ID, &run.ConnectorID, &run.OrganisationID, &run.Status, &run.AttemptCount,
		&run.MaxAttempts, &run.Discovered, &run.Created, &run.Updated, &run.ErrorCode,
		&summaryData, &run.ScheduledFor, &run.StartedAt, &run.CompletedAt, &run.CreatedAt)
	if err != nil {
		return Run{}, err
	}
	if err = json.Unmarshal(summaryData, &run.Summary); err != nil {
		return Run{}, err
	}
	health := "degraded"
	if nextStatus == "failed" {
		health = "unhealthy"
	}
	if _, err = tx.Exec(ctx, `UPDATE data_discovery_integrations SET last_health_status=$4,
		last_error_code=$5 WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, connectorID, health, errorCode); err != nil {
		return Run{}, err
	}
	if err = appendIntegrationAudit(ctx, tx, tenantID, organisationID, connectorID,
		"discovery_failed", agentSubject, map[string]interface{}{
			"run_id": run.ID, "attempt": attemptCount, "error_code": errorCode,
			"next_status": nextStatus,
		}); err != nil {
		return Run{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Run{}, translateIntegrationError(err)
	}
	return run, nil
}

func (s *PostgresStore) ListRuns(
	ctx context.Context,
	tenantID, organisationID, connectorID string,
	limit int,
) ([]Run, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,integration_id,organisation_id,status,
		attempt_count,max_attempts,discovered_count,created_count,updated_count,
		COALESCE(last_error_code,''),summary,scheduled_for,started_at,completed_at,created_at
		FROM data_discovery_runs
		WHERE tenant_id=$1 AND organisation_id=$2 AND ($3='' OR integration_id=$3)
		ORDER BY created_at DESC LIMIT $4`, tenantID, organisationID, connectorID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]Run, 0)
	for rows.Next() {
		var item Run
		var summaryData []byte
		if err = rows.Scan(&item.ID, &item.ConnectorID, &item.OrganisationID, &item.Status,
			&item.AttemptCount, &item.MaxAttempts, &item.Discovered, &item.Created, &item.Updated,
			&item.ErrorCode, &summaryData, &item.ScheduledFor, &item.StartedAt,
			&item.CompletedAt, &item.CreatedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(summaryData, &item.Summary); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) ListAudit(
	ctx context.Context,
	tenantID, organisationID, connectorID string,
	limit int,
) ([]AuditEvent, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id,organisation_id,COALESCE(connector_id::text,''),
		event_type,actor_subject,details,created_at
		FROM data_discovery_audit_events
		WHERE tenant_id=$1 AND organisation_id=$2 AND ($3='' OR connector_id=$3)
		ORDER BY created_at DESC LIMIT $4`, tenantID, organisationID, connectorID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]AuditEvent, 0)
	for rows.Next() {
		var item AuditEvent
		var details []byte
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.ConnectorID,
			&item.EventType, &item.ActorSubject, &details, &item.CreatedAt); err != nil {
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

func (s *PostgresStore) readRun(ctx context.Context, tx pgx.Tx, tenantID, organisationID, runID string) (Run, error) {
	var item Run
	var summaryData []byte
	err := tx.QueryRow(ctx, `SELECT id,integration_id,organisation_id,status,attempt_count,
		max_attempts,discovered_count,created_count,updated_count,COALESCE(last_error_code,''),
		summary,scheduled_for,started_at,completed_at,created_at
		FROM data_discovery_runs WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, runID).Scan(&item.ID, &item.ConnectorID, &item.OrganisationID,
		&item.Status, &item.AttemptCount, &item.MaxAttempts, &item.Discovered, &item.Created,
		&item.Updated, &item.ErrorCode, &summaryData, &item.ScheduledFor,
		&item.StartedAt, &item.CompletedAt, &item.CreatedAt)
	if err == nil {
		err = json.Unmarshal(summaryData, &item.Summary)
	}
	return item, err
}

func lockRunConnector(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, runID string,
) (string, error) {
	var connectorID string
	err := tx.QueryRow(ctx, `SELECT integration_id FROM data_discovery_runs
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, runID).Scan(&connectorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	err = tx.QueryRow(ctx, `SELECT id FROM data_discovery_integrations
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, connectorID).Scan(&connectorID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return connectorID, err
}

func appendIntegrationAudit(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, connectorID, eventType, actor string,
	details map[string]interface{},
) error {
	payload, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO data_discovery_audit_events
		(id,tenant_id,organisation_id,connector_id,event_type,actor_subject,details)
		VALUES ($1,$2,$3,NULLIF($4,'')::uuid,$5,$6,$7::jsonb)`,
		uuid.NewString(), tenantID, organisationID, connectorID, eventType, actor, payload)
	return err
}

func translateIntegrationError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if errors.Is(err, pgx.ErrTxClosed) {
		return err
	}
	if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "unique constraint") {
		return ErrConflict
	}
	return err
}
