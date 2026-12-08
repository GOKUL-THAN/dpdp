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
)

type claimedEvent struct {
	id             string
	organisationID string
	eventType      string
	createdBy      string
	targetWorkflow string
	payload        []byte
	attemptCount   int
	maxAttempts    int
}

func (s *PostgresStore) EnqueueDueSchedules(
	ctx context.Context,
	tenantID, organisationID string,
	limit int,
) (int, error) {
	if limit < 1 || limit > 100 {
		return 0, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,next_run_at,schedule_interval_seconds
		FROM workflow_definitions
		WHERE tenant_id=$1 AND organisation_id=$2 AND enabled=true
		  AND trigger_type='schedule' AND next_run_at<=NOW()
		ORDER BY next_run_at,id LIMIT $3 FOR UPDATE SKIP LOCKED`,
		tenantID, organisationID, limit)
	if err != nil {
		return 0, err
	}
	type scheduledDefinition struct {
		id       string
		dueAt    time.Time
		interval int
	}
	items := make([]scheduledDefinition, 0)
	for rows.Next() {
		var item scheduledDefinition
		if err = rows.Scan(&item.id, &item.dueAt, &item.interval); err != nil {
			rows.Close()
			return 0, err
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	created := 0
	for _, item := range items {
		scheduledFor := item.dueAt.UTC().Format(time.RFC3339Nano)
		idempotencyKey := "schedule:" + item.id + ":" + scheduledFor
		tag, execErr := tx.Exec(ctx, `INSERT INTO workflow_event_outbox
			(id,tenant_id,organisation_id,event_type,source_table,target_workflow_id,
			 payload,idempotency_key)
			VALUES ($1,$2,$3,'workflow.scheduled','scheduler',$4,
				jsonb_build_object('entity_id',$4::text,'entity_type','workflow_schedule'),$5)
			ON CONFLICT (tenant_id,idempotency_key) DO NOTHING`,
			uuid.NewString(), tenantID, organisationID, item.id, idempotencyKey)
		if execErr != nil {
			return 0, execErr
		}
		created += int(tag.RowsAffected())
		if _, execErr = tx.Exec(ctx, `UPDATE workflow_definitions
			SET next_run_at=NOW()+make_interval(secs=>$4),updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, item.id, item.interval); execErr != nil {
			return 0, execErr
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, translateError(err)
	}
	return created, nil
}

func (s *PostgresStore) ProcessOutbox(
	ctx context.Context,
	tenantID, organisationID, workerSubject string,
	limit int,
) (int, error) {
	if limit < 1 || limit > 100 || strings.TrimSpace(workerSubject) == "" {
		return 0, ErrInvalidInput
	}
	events, err := s.claimEvents(ctx, tenantID, organisationID, workerSubject, limit)
	if err != nil {
		return 0, err
	}
	processed := 0
	for _, event := range events {
		if err = s.processClaimedEvent(ctx, tenantID, workerSubject, event); err != nil {
			if failErr := s.failEvent(ctx, tenantID, workerSubject, event, "event_processing_failed"); failErr != nil {
				return processed, fmt.Errorf("process workflow event: %v; record retry: %w", err, failErr)
			}
			continue
		}
		processed++
	}
	return processed, nil
}

func (s *PostgresStore) claimEvents(
	ctx context.Context,
	tenantID, organisationID, workerSubject string,
	limit int,
) ([]claimedEvent, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,organisation_id::text,event_type,created_by,
		COALESCE(target_workflow_id::text,''),payload,attempt_count,max_attempts
		FROM workflow_event_outbox
		WHERE tenant_id=$1 AND organisation_id=$2
		  AND attempt_count<max_attempts
		  AND ((status IN ('pending','retry_wait') AND next_attempt_at<=NOW())
		       OR (status='processing' AND lease_expires_at<=NOW()))
		ORDER BY created_at,id LIMIT $3 FOR UPDATE SKIP LOCKED`,
		tenantID, organisationID, limit)
	if err != nil {
		return nil, err
	}
	items := make([]claimedEvent, 0)
	for rows.Next() {
		var item claimedEvent
		if err = rows.Scan(&item.id, &item.organisationID, &item.eventType, &item.createdBy,
			&item.targetWorkflow, &item.payload, &item.attemptCount, &item.maxAttempts); err != nil {
			rows.Close()
			return nil, err
		}
		item.attemptCount++
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, item := range items {
		if _, err = tx.Exec(ctx, `UPDATE workflow_event_outbox
			SET status='processing',attempt_count=attempt_count+1,lease_owner=$4,
				lease_expires_at=NOW()+INTERVAL '5 minutes',last_error_code=NULL
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, item.id, workerSubject); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, translateError(err)
	}
	return items, nil
}

func (s *PostgresStore) processClaimedEvent(
	ctx context.Context,
	tenantID, workerSubject string,
	event claimedEvent,
) error {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var eventType string
	var targetWorkflow string
	var payloadData []byte
	err = tx.QueryRow(ctx, `SELECT event_type,COALESCE(target_workflow_id::text,''),payload
		FROM workflow_event_outbox
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		  AND status='processing' AND lease_owner=$4 AND lease_expires_at>NOW()
		FOR UPDATE`,
		tenantID, event.organisationID, event.id, workerSubject).Scan(
		&eventType, &targetWorkflow, &payloadData)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	var payload map[string]any
	if err = json.Unmarshal(payloadData, &payload); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT `+definitionColumns+` FROM workflow_definitions
		WHERE tenant_id=$1 AND organisation_id=$2 AND enabled=true
		  AND (($3='' AND trigger_type IN ('event','manual') AND trigger_event_type=$4)
		       OR ($3<>'' AND id::text=$3))`,
		tenantID, event.organisationID, targetWorkflow, eventType)
	if err != nil {
		return err
	}
	definitions := make([]WorkflowDefinition, 0)
	for rows.Next() {
		definition, scanErr := scanDefinition(rows)
		if scanErr != nil {
			rows.Close()
			return scanErr
		}
		definitions = append(definitions, definition)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, definition := range definitions {
		if err = s.startRun(ctx, tx, tenantID, workerSubject, event, definition, payload); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE workflow_event_outbox SET status='completed',
		processed_at=NOW(),lease_owner=NULL,lease_expires_at=NULL,last_error_code=NULL
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 AND lease_owner=$4`,
		tenantID, event.organisationID, event.id, workerSubject)
	if err != nil {
		return err
	}
	return translateError(tx.Commit(ctx))
}

func (s *PostgresStore) startRun(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, actor string,
	event claimedEvent,
	definition WorkflowDefinition,
	payload map[string]any,
) error {
	idempotencyKey := "event:" + event.id + ":" + definition.ID
	matched := MatchesConditions(definition.Conditions, payload)
	status := "waiting"
	if !matched {
		status = "skipped"
	} else if len(definition.Stages) == 0 {
		status = "completed"
	}
	snapshot, err := json.Marshal(definition)
	if err != nil {
		return err
	}
	payloadJSON, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	var completedAt any
	if status == "completed" || status == "skipped" {
		completedAt = time.Now().UTC()
	}
	var runID string
	err = tx.QueryRow(ctx, `INSERT INTO workflow_runs
		(id,tenant_id,organisation_id,workflow_id,trigger_event_id,workflow_version,
		 event_type,status,current_stage,idempotency_key,definition_snapshot,payload,completed_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,0,$9,$10::jsonb,$11::jsonb,$12)
		ON CONFLICT (tenant_id,idempotency_key) DO NOTHING
		RETURNING id::text`,
		uuid.NewString(), tenantID, event.organisationID, definition.ID, event.id,
		definition.Version, event.eventType, status, idempotencyKey, snapshot, payloadJSON,
		completedAt).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	historyEvent := "workflow_started"
	if !matched {
		historyEvent = "workflow_skipped"
	} else if status == "completed" {
		historyEvent = "workflow_completed"
	}
	if err = insertHistory(ctx, tx, tenantID, event.organisationID, runID,
		historyEvent, actor, map[string]any{
			"event_type": event.eventType, "source_event_id": event.id,
			"source_actor": event.createdBy, "workflow_version": definition.Version,
		}); err != nil {
		return err
	}
	if !matched {
		return nil
	}
	if err = s.queueTemplates(ctx, tx, tenantID, event.organisationID,
		runID, "", definition.Notifications, payload, "start"); err != nil {
		return err
	}
	if len(definition.Stages) > 0 {
		return s.createStageTasks(ctx, tx, tenantID, event.organisationID, runID,
			definition, 0, payload, actor)
	}
	return nil
}

func (s *PostgresStore) createStageTasks(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, runID string,
	definition WorkflowDefinition,
	stageIndex int,
	payload map[string]any,
	actor string,
) error {
	stage := definition.Stages[stageIndex]
	if err := s.queueTemplates(ctx, tx, tenantID, organisationID, runID,
		"", stage.NotificationTemplateIDs, payload, fmt.Sprintf("stage:%d", stageIndex)); err != nil {
		return err
	}
	for _, assignee := range stage.Assignees {
		taskID, err := s.createTask(ctx, tx, tenantID, organisationID, runID,
			stageIndex, stage, assignee, "", false)
		if err != nil {
			return err
		}
		if err = queueInAppNotification(ctx, tx, tenantID, organisationID,
			runID, taskID, assignee, "Workflow task assigned",
			definition.Name+": "+stage.Name, "task-assigned:"+taskID); err != nil {
			return err
		}
	}
	return insertHistory(ctx, tx, tenantID, organisationID, runID,
		"stage_started", actor, map[string]any{
			"stage_index": stageIndex, "stage_name": stage.Name,
			"assigned_subjects": stage.Assignees,
		})
}

func (s *PostgresStore) createTask(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, runID string,
	stageIndex int,
	stage Stage,
	assignee, escalationOf string,
	escalated bool,
) (string, error) {
	var dueSeconds, escalationSeconds int
	if stage.SLASeconds > 0 {
		dueSeconds = stage.SLASeconds
	}
	if stage.EscalationAfterSeconds > 0 && !escalated {
		escalationSeconds = stage.EscalationAfterSeconds
	}
	var escalation any
	if escalationOf != "" {
		escalation = escalationOf
	}
	var taskID string
	err := tx.QueryRow(ctx, `INSERT INTO workflow_tasks
		(id,tenant_id,organisation_id,run_id,stage_index,stage_name,kind,assigned_subject,
		 due_at,escalation_at,escalation_of)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,
			CASE WHEN $9>0 THEN NOW()+make_interval(secs=>$9) ELSE NULL END,
			CASE WHEN $10>0 THEN NOW()+make_interval(secs=>$10) ELSE NULL END,$11)
		ON CONFLICT (tenant_id,organisation_id,escalation_of,assigned_subject) DO NOTHING
		RETURNING id::text`,
		uuid.NewString(), tenantID, organisationID, runID, stageIndex, stage.Name,
		stage.Kind, assignee, dueSeconds, escalationSeconds, escalation).Scan(&taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		if escalationOf != "" {
			err = tx.QueryRow(ctx, `SELECT id::text FROM workflow_tasks
				WHERE tenant_id=$1 AND organisation_id=$2
				  AND escalation_of=$3 AND assigned_subject=$4`,
				tenantID, organisationID, escalationOf, assignee).Scan(&taskID)
			return taskID, err
		}
	}
	return taskID, err
}

func (s *PostgresStore) queueTemplates(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, runID, taskID string,
	templateIDs []string,
	payload map[string]any,
	deliveryContext string,
) error {
	for _, templateID := range templateIDs {
		var template NotificationTemplate
		err := tx.QueryRow(ctx, `SELECT `+templateColumns+`
			FROM workflow_notification_templates
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 AND active=true`,
			tenantID, organisationID, templateID).Scan(
			&template.ID, &template.OrganisationID, &template.Code, &template.Name,
			&template.Channel, &template.Recipient, &template.Subject, &template.Body,
			&template.CredentialReference, &template.Version, &template.CreatedBy, &template.CreatedAt)
		if err != nil {
			return translateError(err)
		}
		recipient, err := RenderTemplate(template.Recipient, payload)
		if err != nil {
			return err
		}
		subject, err := RenderTemplate(template.Subject, payload)
		if err != nil {
			return err
		}
		body, err := RenderTemplate(template.Body, payload)
		if err != nil {
			return err
		}
		key := fmt.Sprintf("template:%s:%s:%s", runID, deliveryContext, template.ID)
		channelStatus := "queued"
		if template.Channel == "in_app" {
			channelStatus = "sent"
		}
		var deliveredAt any
		if channelStatus == "sent" {
			deliveredAt = time.Now().UTC()
		}
		var runRef, taskRef, templateRef any
		if runID != "" {
			runRef = runID
		}
		if taskID != "" {
			taskRef = taskID
		}
		templateRef = template.ID
		if _, err = tx.Exec(ctx, `INSERT INTO workflow_notifications
			(id,tenant_id,organisation_id,run_id,task_id,template_id,channel,recipient,
			 subject,body,credential_reference,status,idempotency_key,delivered_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,NULLIF($11,''),$12,$13,$14)
			ON CONFLICT (tenant_id,idempotency_key) DO NOTHING`,
			uuid.NewString(), tenantID, organisationID, runRef, taskRef, templateRef,
			template.Channel, recipient, subject, body, template.CredentialReference,
			channelStatus, key, deliveredAt); err != nil {
			return err
		}
	}
	return nil
}

func queueInAppNotification(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, runID, taskID, recipient, subject, body, idempotencyKey string,
) error {
	_, err := tx.Exec(ctx, `INSERT INTO workflow_notifications
		(id,tenant_id,organisation_id,run_id,task_id,channel,recipient,subject,body,
		 status,idempotency_key,delivered_at)
		VALUES ($1,$2,$3,$4,$5,'in_app',$6,$7,$8,'sent',$9,NOW())
		ON CONFLICT (tenant_id,idempotency_key) DO NOTHING`,
		uuid.NewString(), tenantID, organisationID, runID, taskID,
		recipient, subject, body, idempotencyKey)
	return err
}

func insertHistory(
	ctx context.Context,
	tx pgx.Tx,
	tenantID, organisationID, runID, eventType, actor string,
	details map[string]any,
) error {
	encoded, err := json.Marshal(details)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO workflow_history
		(id,tenant_id,organisation_id,run_id,event_type,actor_subject,details)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb)`,
		uuid.NewString(), tenantID, organisationID, runID, eventType, actor, encoded)
	return err
}

func (s *PostgresStore) failEvent(
	ctx context.Context,
	tenantID, workerSubject string,
	event claimedEvent,
	errorCode string,
) error {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	status := "failed"
	delay := time.Duration(0)
	if event.attemptCount < event.maxAttempts {
		status = "retry_wait"
		delay = time.Duration(1<<min(event.attemptCount-1, 6)) * time.Minute
	}
	_, err = tx.Exec(ctx, `UPDATE workflow_event_outbox SET status=$5,
		next_attempt_at=CASE WHEN $5='retry_wait' THEN NOW()+$6::interval ELSE NOW() END,
		lease_owner=NULL,lease_expires_at=NULL,last_error_code=$7,
		processed_at=CASE WHEN $5='failed' THEN NOW() ELSE NULL END
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		  AND status='processing' AND lease_owner=$4`,
		tenantID, event.organisationID, event.id, workerSubject, status,
		fmt.Sprintf("%f seconds", delay.Seconds()), errorCode)
	if err != nil {
		return err
	}
	return translateError(tx.Commit(ctx))
}

func (s *PostgresStore) EscalateDueTasks(
	ctx context.Context,
	tenantID, organisationID, workerSubject string,
	limit int,
) (int, error) {
	if limit < 1 || limit > 100 {
		return 0, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT t.id::text,t.run_id::text
		FROM workflow_tasks t JOIN workflow_runs r
		  ON r.tenant_id=t.tenant_id AND r.organisation_id=t.organisation_id AND r.id=t.run_id
		WHERE t.tenant_id=$1 AND t.organisation_id=$2 AND r.status='waiting'
		  AND t.status='pending' AND t.escalation_of IS NULL
		  AND t.escalation_at<=NOW() AND r.current_stage=t.stage_index
		ORDER BY t.escalation_at,t.id LIMIT $3`, tenantID, organisationID, limit)
	if err != nil {
		return 0, err
	}
	type candidate struct{ taskID, runID string }
	candidates := make([]candidate, 0)
	for rows.Next() {
		var item candidate
		if err = rows.Scan(&item.taskID, &item.runID); err != nil {
			rows.Close()
			return 0, err
		}
		candidates = append(candidates, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	escalated := 0
	for _, item := range candidates {
		var status string
		var currentStage int
		var snapshotData, payloadData []byte
		err = tx.QueryRow(ctx, `SELECT status,current_stage,definition_snapshot,payload
			FROM workflow_runs WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
			tenantID, organisationID, item.runID).Scan(&status, &currentStage, &snapshotData, &payloadData)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return escalated, err
		}
		var task WorkflowTask
		err = tx.QueryRow(ctx, `SELECT id::text,stage_index,stage_name,kind,assigned_subject
			FROM workflow_tasks WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
			  AND status='pending' AND escalation_at<=NOW() AND escalation_of IS NULL
			FOR UPDATE SKIP LOCKED`,
			tenantID, organisationID, item.taskID).Scan(
			&task.ID, &task.StageIndex, &task.StageName, &task.Kind, &task.AssignedTo)
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return escalated, err
		}
		if status != "waiting" || currentStage != task.StageIndex {
			continue
		}
		var definition WorkflowDefinition
		if err = json.Unmarshal(snapshotData, &definition); err != nil {
			return escalated, err
		}
		var payload map[string]any
		if err = json.Unmarshal(payloadData, &payload); err != nil {
			return escalated, err
		}
		if task.StageIndex >= len(definition.Stages) {
			return escalated, ErrConflict
		}
		stage := definition.Stages[task.StageIndex]
		if stage.EscalationAfterSeconds <= 0 || len(stage.EscalateTo) == 0 {
			continue
		}
		if _, err = tx.Exec(ctx, `UPDATE workflow_tasks
			SET status='escalated',action_by=$4,action_at=NOW(),
				comment='Escalated after SLA timer',updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, task.ID, workerSubject); err != nil {
			return escalated, err
		}
		if err = insertHistory(ctx, tx, tenantID, organisationID, item.runID,
			"task_escalated", workerSubject, map[string]any{
				"task_id": task.ID, "stage_index": task.StageIndex,
				"previous_assignee": task.AssignedTo,
			}); err != nil {
			return escalated, err
		}
		for _, assignee := range stage.EscalateTo {
			taskID, createErr := s.createTask(ctx, tx, tenantID, organisationID,
				item.runID, task.StageIndex, stage, assignee, task.ID, true)
			if createErr != nil {
				return escalated, createErr
			}
			if err = queueInAppNotification(ctx, tx, tenantID, organisationID,
				item.runID, taskID, assignee, "Workflow task escalated",
				definition.Name+": "+stage.Name, "task-assigned:"+taskID); err != nil {
				return escalated, err
			}
			escalated++
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, translateError(err)
	}
	return escalated, nil
}

func (s *PostgresStore) ApplyTaskAction(
	ctx context.Context,
	tenantID, organisationID, actor, taskID string,
	action TaskAction,
) (WorkflowTask, error) {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return WorkflowTask{}, err
	}
	defer tx.Rollback(ctx)
	var runID string
	err = tx.QueryRow(ctx, `SELECT run_id::text FROM workflow_tasks
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, taskID).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkflowTask{}, ErrNotFound
	}
	if err != nil {
		return WorkflowTask{}, err
	}
	var runStatus string
	var currentStage int
	var snapshotData, payloadData []byte
	err = tx.QueryRow(ctx, `SELECT status,current_stage,definition_snapshot,payload
		FROM workflow_runs WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, runID).Scan(&runStatus, &currentStage, &snapshotData, &payloadData)
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkflowTask{}, ErrNotFound
	}
	if err != nil {
		return WorkflowTask{}, err
	}
	var task WorkflowTask
	err = tx.QueryRow(ctx, `SELECT id::text,stage_index,stage_name,kind,assigned_subject,status
		FROM workflow_tasks WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3 FOR UPDATE`,
		tenantID, organisationID, taskID).Scan(
		&task.ID, &task.StageIndex, &task.StageName, &task.Kind, &task.AssignedTo, &task.Status)
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkflowTask{}, ErrNotFound
	}
	if err != nil {
		return WorkflowTask{}, err
	}
	if runStatus != "waiting" || currentStage != task.StageIndex ||
		task.Status != "pending" || task.AssignedTo != actor {
		return WorkflowTask{}, ErrConflict
	}
	var definition WorkflowDefinition
	if err = json.Unmarshal(snapshotData, &definition); err != nil {
		return WorkflowTask{}, err
	}
	if task.StageIndex >= len(definition.Stages) {
		return WorkflowTask{}, ErrConflict
	}
	stage := definition.Stages[task.StageIndex]
	if stage.Kind == "approval" && action.Action != "approve" && action.Action != "reject" ||
		stage.Kind == "task" && action.Action != "complete" {
		return WorkflowTask{}, ErrInvalidInput
	}
	status := "completed"
	switch action.Action {
	case "approve":
		status = "approved"
	case "reject":
		status = "rejected"
	}
	_, err = tx.Exec(ctx, `UPDATE workflow_tasks SET status=$4,action_by=$5,action_at=NOW(),
		comment=$6,updated_at=NOW()
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, taskID, status, actor, strings.TrimSpace(action.Comment))
	if err != nil {
		return WorkflowTask{}, err
	}
	historyType := "task_completed"
	if action.Action == "approve" {
		historyType = "approval_accepted"
	} else if action.Action == "reject" {
		historyType = "approval_rejected"
	}
	if err = insertHistory(ctx, tx, tenantID, organisationID, runID, historyType,
		actor, map[string]any{
			"task_id": taskID, "stage_index": task.StageIndex,
			"action": action.Action, "comment": strings.TrimSpace(action.Comment),
		}); err != nil {
		return WorkflowTask{}, err
	}
	var total, completed, rejected, pending int
	err = tx.QueryRow(ctx, `SELECT
		COUNT(*) FILTER (WHERE status NOT IN ('escalated','cancelled')),
		COUNT(*) FILTER (WHERE status IN ('completed','approved')),
		COUNT(*) FILTER (WHERE status='rejected'),
		COUNT(*) FILTER (WHERE status='pending')
		FROM workflow_tasks
		WHERE tenant_id=$1 AND organisation_id=$2 AND run_id=$3 AND stage_index=$4`,
		tenantID, organisationID, runID, task.StageIndex).Scan(&total, &completed, &rejected, &pending)
	if err != nil {
		return WorkflowTask{}, err
	}
	stageRejected := rejected > 0 && (stage.CompletionPolicy == "all" || pending == 0)
	stageComplete := total > 0 && (stage.CompletionPolicy == "all" && completed == total ||
		stage.CompletionPolicy == "any" && completed > 0)
	var payload map[string]any
	if err = json.Unmarshal(payloadData, &payload); err != nil {
		return WorkflowTask{}, err
	}
	if stageRejected {
		if _, err = tx.Exec(ctx, `UPDATE workflow_runs SET status='rejected',completed_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`, tenantID, organisationID, runID); err != nil {
			return WorkflowTask{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE workflow_tasks SET status='cancelled',
			action_by='workflow-engine',action_at=NOW(),updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND run_id=$3 AND status='pending'`,
			tenantID, organisationID, runID); err != nil {
			return WorkflowTask{}, err
		}
		if err = insertHistory(ctx, tx, tenantID, organisationID, runID,
			"workflow_rejected", actor, map[string]any{"stage_index": task.StageIndex}); err != nil {
			return WorkflowTask{}, err
		}
	} else if stageComplete {
		if _, err = tx.Exec(ctx, `UPDATE workflow_tasks SET status='cancelled',
			action_by='workflow-engine',action_at=NOW(),updated_at=NOW()
			WHERE tenant_id=$1 AND organisation_id=$2 AND run_id=$3 AND stage_index=$4
			  AND status='pending'`, tenantID, organisationID, runID, task.StageIndex); err != nil {
			return WorkflowTask{}, err
		}
		nextStage := task.StageIndex + 1
		if nextStage >= len(definition.Stages) {
			if _, err = tx.Exec(ctx, `UPDATE workflow_runs SET status='completed',
				current_stage=$4,completed_at=NOW()
				WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
				tenantID, organisationID, runID, nextStage); err != nil {
				return WorkflowTask{}, err
			}
			if err = insertHistory(ctx, tx, tenantID, organisationID, runID,
				"workflow_completed", actor, map[string]any{"stage_index": task.StageIndex}); err != nil {
				return WorkflowTask{}, err
			}
		} else {
			if _, err = tx.Exec(ctx, `UPDATE workflow_runs SET current_stage=$4
				WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
				tenantID, organisationID, runID, nextStage); err != nil {
				return WorkflowTask{}, err
			}
			if err = s.createStageTasks(ctx, tx, tenantID, organisationID, runID,
				definition, nextStage, payload, actor); err != nil {
				return WorkflowTask{}, err
			}
		}
	}
	err = tx.QueryRow(ctx, `SELECT id::text,run_id::text,stage_index,stage_name,kind,
		assigned_subject,status,due_at,escalation_at,created_at
		FROM workflow_tasks WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, taskID).Scan(&task.ID, &task.RunID, &task.StageIndex,
		&task.StageName, &task.Kind, &task.AssignedTo, &task.Status, &task.DueAt,
		&task.EscalateAt, &task.CreatedAt)
	if err != nil {
		return WorkflowTask{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return WorkflowTask{}, translateError(err)
	}
	return task, nil
}

func (s *PostgresStore) ClaimNotifications(
	ctx context.Context,
	tenantID, organisationID, workerSubject string,
	limit int,
) ([]WorkflowNotification, error) {
	if limit < 1 || limit > 100 || strings.TrimSpace(workerSubject) == "" {
		return nil, ErrInvalidInput
	}
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT id::text,organisation_id::text,
		COALESCE(run_id::text,''),COALESCE(task_id::text,''),channel,recipient,
		subject,body,idempotency_key,attempt_count,max_attempts,created_at,
		COALESCE(credential_reference,'')
		FROM workflow_notifications
		WHERE tenant_id=$1 AND organisation_id=$2 AND channel<>'in_app'
		  AND attempt_count<max_attempts
		  AND ((status IN ('queued','retry_wait') AND next_attempt_at<=NOW())
		       OR (status='sending' AND lease_expires_at<=NOW()))
		ORDER BY created_at,id LIMIT $3 FOR UPDATE SKIP LOCKED`,
		tenantID, organisationID, limit)
	if err != nil {
		return nil, err
	}
	items := make([]WorkflowNotification, 0)
	for rows.Next() {
		var item WorkflowNotification
		var maxAttempts int
		if err = rows.Scan(&item.ID, &item.OrganisationID, &item.RunID, &item.TaskID,
			&item.Channel, &item.Recipient, &item.Subject, &item.Body, &item.IdempotencyKey,
			&item.AttemptCount, &maxAttempts, &item.CreatedAt, &item.CredentialReference); err != nil {
			rows.Close()
			return nil, err
		}
		item.TenantID = tenantID
		item.AttemptCount++
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	for _, item := range items {
		if _, err = tx.Exec(ctx, `UPDATE workflow_notifications SET status='sending',
			attempt_count=attempt_count+1,lease_owner=$4,
			lease_expires_at=NOW()+INTERVAL '2 minutes',last_error_code=NULL
			WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
			tenantID, organisationID, item.ID, workerSubject); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, translateError(err)
	}
	return items, nil
}

func (s *PostgresStore) CompleteNotification(
	ctx context.Context,
	tenantID, organisationID, workerSubject, notificationID string,
) error {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var runID, channel string
	err = tx.QueryRow(ctx, `UPDATE workflow_notifications SET status='sent',
		delivered_at=NOW(),lease_owner=NULL,lease_expires_at=NULL,last_error_code=NULL
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		  AND status='sending' AND lease_owner=$4
		RETURNING COALESCE(run_id::text,''),channel`,
		tenantID, organisationID, notificationID, workerSubject).Scan(&runID, &channel)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if runID != "" {
		if err = insertHistory(ctx, tx, tenantID, organisationID, runID,
			"notification_delivered", workerSubject, map[string]any{
				"notification_id": notificationID, "channel": channel,
			}); err != nil {
			return err
		}
	}
	return translateError(tx.Commit(ctx))
}

func (s *PostgresStore) FailNotification(
	ctx context.Context,
	tenantID, organisationID, workerSubject, notificationID, errorCode string,
) error {
	tx, err := s.begin(ctx, tenantID)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var attemptCount, maxAttempts int
	var runID, channel string
	err = tx.QueryRow(ctx, `SELECT attempt_count,max_attempts,
			COALESCE(run_id::text,''),channel
		FROM workflow_notifications WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3
		  AND status='sending' AND lease_owner=$4 FOR UPDATE`,
		tenantID, organisationID, notificationID, workerSubject).Scan(
		&attemptCount, &maxAttempts, &runID, &channel)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	status := "failed"
	delay := time.Duration(0)
	if attemptCount < maxAttempts {
		status = "retry_wait"
		delay = time.Duration(1<<min(attemptCount-1, 6)) * time.Minute
	}
	_, err = tx.Exec(ctx, `UPDATE workflow_notifications SET status=$4,
		next_attempt_at=CASE WHEN $4='retry_wait' THEN NOW()+$5::interval ELSE NOW() END,
		lease_owner=NULL,lease_expires_at=NULL,last_error_code=$6
		WHERE tenant_id=$1 AND organisation_id=$2 AND id=$3`,
		tenantID, organisationID, notificationID, status,
		fmt.Sprintf("%f seconds", delay.Seconds()), errorCode)
	if err != nil {
		return err
	}
	if runID != "" {
		eventType := "notification_failed"
		if status == "retry_wait" {
			eventType = "notification_retry_scheduled"
		}
		if err = insertHistory(ctx, tx, tenantID, organisationID, runID,
			eventType, workerSubject, map[string]any{
				"notification_id": notificationID, "channel": channel,
				"status": status, "error_code": errorCode,
			}); err != nil {
			return err
		}
	}
	return translateError(tx.Commit(ctx))
}
