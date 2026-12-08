package workflows

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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

const definitionColumns = `id::text,organisation_id::text,name,domain,trigger_type,
	COALESCE(trigger_event_type,''),COALESCE(schedule_interval_seconds,0),definition,
	version,enabled,created_by,created_at,updated_at`

func scanDefinition(row interface{ Scan(...any) error }) (WorkflowDefinition, error) {
	var item WorkflowDefinition
	var triggerType, eventType string
	var interval int
	var config []byte
	err := row.Scan(&item.ID, &item.OrganisationID, &item.Name, &item.Domain,
		&triggerType, &eventType, &interval, &config, &item.Version, &item.Enabled,
		&item.CreatedBy, &item.CreatedAt, &item.UpdatedAt)
	if err != nil {
		return WorkflowDefinition{}, err
	}
	var body struct {
		Conditions    []Condition `json:"conditions"`
		Stages        []Stage     `json:"stages"`
		Notifications []string    `json:"notification_template_ids"`
	}
	if err = json.Unmarshal(config, &body); err != nil {
		return WorkflowDefinition{}, err
	}
	item.Trigger = Trigger{Type: triggerType, EventType: eventType, ScheduleIntervalSeconds: interval}
	item.Conditions = body.Conditions
	item.Stages = body.Stages
	item.Notifications = body.Notifications
	return item, nil
}

func (s *PostgresStore) CreateDefinition(
	ctx context.Context,
	tenantID, actor string,
	input WorkflowDefinitionInput,
) (WorkflowDefinition, error) {
	if ValidateDefinition(input) != nil || strings.TrimSpace(actor) == "" {
		return WorkflowDefinition{}, ErrInvalidInput
	}
	config, err := json.Marshal(struct {
		Conditions    []Condition `json:"conditions"`
		Stages        []Stage     `json:"stages"`
		Notifications []string    `json:"notification_template_ids"`
	}{input.Conditions, input.Stages, input.NotificationTemplateIDs})
	if err != nil {
		return WorkflowDefinition{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return WorkflowDefinition{}, err
	}
	defer tx.Rollback(ctx)
	templateIDs := append([]string(nil), input.NotificationTemplateIDs...)
	for _, stage := range input.Stages {
		templateIDs = append(templateIDs, stage.NotificationTemplateIDs...)
	}
	uniqueTemplateIDs := make([]string, 0, len(templateIDs))
	seenTemplateIDs := make(map[string]bool, len(templateIDs))
	for _, templateID := range templateIDs {
		if !seenTemplateIDs[templateID] {
			seenTemplateIDs[templateID] = true
			uniqueTemplateIDs = append(uniqueTemplateIDs, templateID)
		}
	}
	if len(uniqueTemplateIDs) > 0 {
		var found int
		err = tx.QueryRow(ctx, `SELECT COUNT(DISTINCT id)
			FROM workflow_notification_templates
			WHERE tenant_id=$1 AND organisation_id=$2 AND active=true
			  AND id::text=ANY($3::text[])`,
			tenantID, input.OrganisationID, uniqueTemplateIDs).Scan(&found)
		if err != nil {
			return WorkflowDefinition{}, err
		}
		if found != len(uniqueTemplateIDs) {
			return WorkflowDefinition{}, ErrNotFound
		}
	}
	var eventType any
	var interval any
	var nextRunAt any
	if input.Trigger.EventType != "" {
		eventType = input.Trigger.EventType
	}
	if input.Trigger.Type == "schedule" {
		interval = input.Trigger.ScheduleIntervalSeconds
		nextRunAt = time.Now().UTC().Add(time.Duration(input.Trigger.ScheduleIntervalSeconds) * time.Second)
	}
	item, err := scanDefinition(tx.QueryRow(ctx, `INSERT INTO workflow_definitions
		(id,tenant_id,organisation_id,name,domain,trigger_type,trigger_event_type,
		 schedule_interval_seconds,definition,version,enabled,next_run_at,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,1,$10,$11,$12)
		RETURNING `+definitionColumns,
		uuid.NewString(), tenantID, input.OrganisationID, strings.TrimSpace(input.Name),
		input.Domain, input.Trigger.Type, eventType, interval, config, input.Enabled,
		nextRunAt, actor))
	if err != nil {
		return WorkflowDefinition{}, translateError(err)
	}
	if err = insertConfigurationHistory(ctx, tx, tenantID, input.OrganisationID,
		"definition", item.ID, "created", item.Version, actor,
		map[string]any{"name": item.Name, "domain": item.Domain, "trigger": item.Trigger,
			"enabled": item.Enabled}); err != nil {
		return WorkflowDefinition{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return WorkflowDefinition{}, translateError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListDefinitions(
	ctx context.Context,
	tenantID, organisationID string,
) ([]WorkflowDefinition, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+definitionColumns+` FROM workflow_definitions
		WHERE tenant_id=$1 AND organisation_id=$2 ORDER BY name,id`, tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]WorkflowDefinition, 0)
	for rows.Next() {
		item, scanErr := scanDefinition(rows)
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

func (s *PostgresStore) SetDefinitionEnabled(
	ctx context.Context,
	tenantID, actor, organisationID, workflowID string,
	enabled bool,
) (WorkflowDefinition, error) {
	if !validID(organisationID) || !validID(workflowID) || strings.TrimSpace(actor) == "" {
		return WorkflowDefinition{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return WorkflowDefinition{}, err
	}
	defer tx.Rollback(ctx)
	var wasEnabled bool
	err = tx.QueryRow(ctx, `SELECT enabled FROM workflow_definitions
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, workflowID).Scan(&wasEnabled)
	if err != nil {
		return WorkflowDefinition{}, translateError(err)
	}
	if wasEnabled == enabled {
		item, scanErr := scanDefinition(tx.QueryRow(ctx, `SELECT `+definitionColumns+`
			FROM workflow_definitions WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, workflowID))
		if scanErr != nil {
			return WorkflowDefinition{}, translateError(scanErr)
		}
		return item, translateError(tx.Commit(ctx))
	}
	item, err := scanDefinition(tx.QueryRow(ctx, `UPDATE workflow_definitions
		SET enabled=$4,
			next_run_at=CASE WHEN trigger_type='schedule' AND $4
				THEN NOW()+make_interval(secs=>schedule_interval_seconds) ELSE next_run_at END,
			updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		RETURNING `+definitionColumns,
		tenantID, organisationID, workflowID, enabled))
	if err != nil {
		return WorkflowDefinition{}, translateError(err)
	}
	action := "disabled"
	if enabled {
		action = "enabled"
	}
	if err = insertConfigurationHistory(ctx, tx, tenantID, organisationID,
		"definition", item.ID, action, item.Version, actor,
		map[string]any{"name": item.Name, "domain": item.Domain}); err != nil {
		return WorkflowDefinition{}, err
	}
	return item, translateError(tx.Commit(ctx))
}

const templateColumns = `id::text,organisation_id::text,code,name,channel,recipient,
	subject,body,COALESCE(credential_reference,''),version,created_by,created_at`

func scanTemplate(row interface{ Scan(...any) error }) (NotificationTemplate, error) {
	var item NotificationTemplate
	err := row.Scan(&item.ID, &item.OrganisationID, &item.Code, &item.Name, &item.Channel,
		&item.Recipient, &item.Subject, &item.Body, &item.CredentialReference,
		&item.Version, &item.CreatedBy, &item.CreatedAt)
	return item, err
}

func (s *PostgresStore) CreateNotificationTemplate(
	ctx context.Context,
	tenantID, actor string,
	input NotificationTemplateInput,
) (NotificationTemplate, error) {
	if ValidateNotificationTemplate(input) != nil || strings.TrimSpace(actor) == "" ||
		input.CredentialReference != "" &&
			!validScopedSecretReference(input.CredentialReference, tenantID, input.OrganisationID) {
		return NotificationTemplate{}, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return NotificationTemplate{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`,
		tenantID+"\x00"+input.OrganisationID+"\x00"+input.Code); err != nil {
		return NotificationTemplate{}, err
	}
	var version int
	err = tx.QueryRow(ctx, `SELECT COALESCE(MAX(version),0)+1
		FROM workflow_notification_templates
		WHERE tenant_id=$1 AND organisation_id=$2 AND code=$3`,
		tenantID, input.OrganisationID, input.Code).Scan(&version)
	if err != nil {
		return NotificationTemplate{}, err
	}
	var credential any
	if input.CredentialReference != "" {
		credential = input.CredentialReference
	}
	item, err := scanTemplate(tx.QueryRow(ctx, `INSERT INTO workflow_notification_templates
		(id,tenant_id,organisation_id,code,name,channel,recipient,subject,body,
		 credential_reference,version,created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)
		RETURNING `+templateColumns,
		uuid.NewString(), tenantID, input.OrganisationID, input.Code,
		strings.TrimSpace(input.Name), input.Channel, input.Recipient, input.Subject,
		input.Body, credential, version, actor))
	if err != nil {
		return NotificationTemplate{}, translateError(err)
	}
	if err = insertConfigurationHistory(ctx, tx, tenantID, input.OrganisationID,
		"notification_template", item.ID, "created", item.Version, actor,
		map[string]any{"code": item.Code, "channel": item.Channel}); err != nil {
		return NotificationTemplate{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return NotificationTemplate{}, translateError(err)
	}
	return item, nil
}

func (s *PostgresStore) ListNotificationTemplates(
	ctx context.Context,
	tenantID, organisationID string,
) ([]NotificationTemplate, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT `+templateColumns+` FROM workflow_notification_templates
		WHERE tenant_id=$1 AND organisation_id=$2 AND active=true ORDER BY code,version DESC`,
		tenantID, organisationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]NotificationTemplate, 0)
	for rows.Next() {
		item, scanErr := scanTemplate(rows)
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

func (s *PostgresStore) EmitEvent(ctx context.Context, tenantID, actor string, input EventInput) error {
	if ValidateEvent(input) != nil || strings.TrimSpace(actor) == "" {
		return ErrInvalidInput
	}
	payload, err := json.Marshal(input.Payload)
	if err != nil {
		return ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `INSERT INTO workflow_event_outbox
		(id,tenant_id,organisation_id,event_type,source_table,created_by,payload,idempotency_key)
		VALUES ($1,$2,$3,$4,'api',$5,$6::jsonb,'api:'||$3::text||':'||$7)
		ON CONFLICT (tenant_id,idempotency_key) DO NOTHING`,
		uuid.NewString(), tenantID, input.OrganisationID, input.EventType, actor,
		payload, input.IdempotencyKey)
	if err != nil {
		return translateError(err)
	}
	return translateError(tx.Commit(ctx))
}

func (s *PostgresStore) ListRuns(
	ctx context.Context,
	tenantID, organisationID, workflowID string,
	limit int,
) ([]WorkflowRun, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,workflow_id::text,organisation_id::text,
		event_type,status,current_stage,idempotency_key,payload,started_at,completed_at
		FROM workflow_runs WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3='' OR workflow_id::text=$3)
		ORDER BY started_at DESC LIMIT $4`, tenantID, organisationID, workflowID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]WorkflowRun, 0)
	for rows.Next() {
		var item WorkflowRun
		var payload []byte
		if err = rows.Scan(&item.ID, &item.DefinitionID, &item.OrganisationID, &item.EventType,
			&item.Status, &item.CurrentStage, &item.IdempotencyKey, &payload,
			&item.StartedAt, &item.CompletedAt); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(payload, &item.Payload); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) ListTasks(
	ctx context.Context,
	tenantID, organisationID, assignee string,
	includeAll bool,
	limit int,
) ([]WorkflowTask, error) {
	if includeAll {
		assignee = ""
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT t.id::text,t.run_id::text,r.workflow_id::text,
		t.organisation_id::text,t.stage_index,t.stage_name,t.kind,t.assigned_subject,
		t.status,t.due_at,t.escalation_at,t.created_at
		FROM workflow_tasks t JOIN workflow_runs r
		  ON r.tenant_id=t.tenant_id AND r.organisation_id=t.organisation_id AND r.id=t.run_id
		WHERE t.tenant_id=$1 AND t.organisation_id=$2
		  AND ($3='' OR t.assigned_subject=$3)
		ORDER BY (t.status='pending') DESC,t.due_at NULLS LAST,t.created_at DESC LIMIT $4`,
		tenantID, organisationID, assignee, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]WorkflowTask, 0)
	for rows.Next() {
		var item WorkflowTask
		if err = rows.Scan(&item.ID, &item.RunID, &item.WorkflowID,
			&item.OrganisationID, &item.StageIndex, &item.StageName, &item.Kind,
			&item.AssignedTo, &item.Status, &item.DueAt, &item.EscalateAt, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) ListHistory(
	ctx context.Context,
	tenantID, organisationID, runID string,
	limit int,
) ([]WorkflowHistory, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,run_id::text,organisation_id::text,
		event_type,actor_subject,details,created_at
		FROM workflow_history WHERE tenant_id=$1 AND organisation_id=$2
		  AND ($3='' OR run_id::text=$3)
		ORDER BY created_at,id LIMIT $4`, tenantID, organisationID, runID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]WorkflowHistory, 0)
	for rows.Next() {
		var item WorkflowHistory
		var details []byte
		if err = rows.Scan(&item.ID, &item.RunID, &item.OrganisationID, &item.EventType,
			&item.ActorSubject, &details, &item.CreatedAt); err != nil {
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

func (s *PostgresStore) ListConfigurationHistory(
	ctx context.Context,
	tenantID, organisationID string,
	limit int,
) ([]WorkflowConfigurationHistory, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,organisation_id::text,resource_type,
		resource_id::text,action,version,actor_subject,details,created_at
		FROM workflow_configuration_history
		WHERE tenant_id=$1 AND organisation_id=$2
		ORDER BY created_at DESC,id DESC LIMIT $3`,
		tenantID, organisationID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]WorkflowConfigurationHistory, 0)
	for rows.Next() {
		var item WorkflowConfigurationHistory
		var details []byte
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.ResourceType,
			&item.ResourceID, &item.Action, &item.Version, &item.ActorSubject,
			&details, &item.CreatedAt); err != nil {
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

func (s *PostgresStore) ListNotifications(
	ctx context.Context,
	tenantID, organisationID, recipient string,
	limit int,
) ([]WorkflowNotification, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,organisation_id::text,
		COALESCE(run_id::text,''),COALESCE(task_id::text,''),channel,recipient,
		subject,body,status,idempotency_key,attempt_count,created_at,delivered_at,read_at
		FROM workflow_notifications
		WHERE tenant_id=$1 AND organisation_id=$2 AND channel='in_app' AND recipient=$3
		ORDER BY created_at DESC LIMIT $4`, tenantID, organisationID, recipient, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]WorkflowNotification, 0)
	for rows.Next() {
		var item WorkflowNotification
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.RunID, &item.TaskID,
			&item.Channel, &item.Recipient, &item.Subject, &item.Body, &item.Status,
			&item.IdempotencyKey, &item.AttemptCount, &item.CreatedAt, &item.DeliveredAt,
			&item.ReadAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return items, tx.Commit(ctx)
}

func (s *PostgresStore) MarkNotificationRead(
	ctx context.Context,
	tenantID, organisationID, actor, notificationID string,
) error {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var runID string
	err = tx.QueryRow(ctx, `UPDATE workflow_notifications SET read_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		  AND channel='in_app' AND recipient=$4 AND read_at IS NULL
		RETURNING COALESCE(run_id::text,'')`,
		tenantID, organisationID, notificationID, actor).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(
			SELECT 1 FROM workflow_notifications WHERE tenant_id=$1
			  AND organisation_id=$2 AND id=$3 AND channel='in_app' AND recipient=$4
		)`, tenantID, organisationID, notificationID, actor).Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			return ErrNotFound
		}
		return tx.Commit(ctx)
	}
	if err != nil {
		return err
	}
	if runID != "" {
		if err = insertHistory(ctx, tx, tenantID, organisationID, runID,
			"notification_read", actor, map[string]any{"notification_id": notificationID}); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func insertConfigurationHistory(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, resourceType, resourceID, action string,
	version int,
	actor string,
	details map[string]any,
) error {
	encoded, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO workflow_configuration_history
		(id,tenant_id,organisation_id,resource_type,resource_id,action,version,
		 actor_subject,details)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb)`,
		uuid.NewString(), tenantID, organisationID, resourceType, resourceID,
		action, version, actor, encoded)
	return err
}

func translateError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "unique constraint") {
		return ErrConflict
	}
	return err
}

func jsonObject(value any) ([]byte, error) {
	result, err := json.Marshal(value)
	if err != nil {
		return nil, fmt.Errorf("encode workflow data: %w", err)
	}
	return result, nil
}
