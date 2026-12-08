package workflows

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
)

type Store interface {
	CreateDefinition(context.Context, string, string, WorkflowDefinitionInput) (WorkflowDefinition, error)
	ListDefinitions(context.Context, string, string) ([]WorkflowDefinition, error)
	SetDefinitionEnabled(context.Context, string, string, string, string, bool) (WorkflowDefinition, error)
	CreateNotificationTemplate(context.Context, string, string, NotificationTemplateInput) (NotificationTemplate, error)
	ListNotificationTemplates(context.Context, string, string) ([]NotificationTemplate, error)
	EmitEvent(context.Context, string, string, EventInput) error
	ListRuns(context.Context, string, string, string, int) ([]WorkflowRun, error)
	ListTasks(context.Context, string, string, string, bool, int) ([]WorkflowTask, error)
	ApplyTaskAction(context.Context, string, string, string, string, TaskAction) (WorkflowTask, error)
	ListHistory(context.Context, string, string, string, int) ([]WorkflowHistory, error)
	ListConfigurationHistory(context.Context, string, string, int) ([]WorkflowConfigurationHistory, error)
	ListNotifications(context.Context, string, string, string, int) ([]WorkflowNotification, error)
	MarkNotificationRead(context.Context, string, string, string, string) error
	EnqueueDueSchedules(context.Context, string, string, int) (int, error)
	ProcessOutbox(context.Context, string, string, string, int) (int, error)
	EscalateDueTasks(context.Context, string, string, string, int) (int, error)
	ClaimNotifications(context.Context, string, string, string, int) ([]WorkflowNotification, error)
	CompleteNotification(context.Context, string, string, string, string) error
	FailNotification(context.Context, string, string, string, string, string) error
}

type Service struct {
	store      Store
	senderLock sync.RWMutex
	senders    map[string]DeliverySender
}

func NewService(store Store) *Service {
	return &Service{store: store, senders: make(map[string]DeliverySender)}
}

func (s *Service) RegisterSender(channel string, sender DeliverySender) error {
	if s == nil || sender == nil ||
		(channel != "email" && channel != "sms" && channel != "webhook") {
		return ErrInvalidInput
	}
	s.senderLock.Lock()
	defer s.senderLock.Unlock()
	if s.senders == nil {
		s.senders = make(map[string]DeliverySender)
	}
	s.senders[channel] = sender
	return nil
}

func (s *Service) CreateDefinition(
	ctx context.Context,
	tenantID, actor string,
	input WorkflowDefinitionInput,
) (WorkflowDefinition, error) {
	if s == nil || s.store == nil {
		return WorkflowDefinition{}, errors.New("workflow store is not configured")
	}
	if strings.TrimSpace(actor) == "" || ValidateDefinition(input) != nil {
		return WorkflowDefinition{}, ErrInvalidInput
	}
	return s.store.CreateDefinition(ctx, tenantID, actor, input)
}

func (s *Service) ListDefinitions(ctx context.Context, tenantID, organisationID string) ([]WorkflowDefinition, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("workflow store is not configured")
	}
	return s.store.ListDefinitions(ctx, tenantID, organisationID)
}

func (s *Service) SetDefinitionEnabled(
	ctx context.Context,
	tenantID, actor, organisationID, workflowID string,
	enabled bool,
) (WorkflowDefinition, error) {
	if s == nil || s.store == nil {
		return WorkflowDefinition{}, errors.New("workflow store is not configured")
	}
	if strings.TrimSpace(actor) == "" || !validID(organisationID) || !validID(workflowID) {
		return WorkflowDefinition{}, ErrInvalidInput
	}
	return s.store.SetDefinitionEnabled(ctx, tenantID, actor, organisationID, workflowID, enabled)
}

func (s *Service) CreateNotificationTemplate(
	ctx context.Context,
	tenantID, actor string,
	input NotificationTemplateInput,
) (NotificationTemplate, error) {
	if s == nil || s.store == nil {
		return NotificationTemplate{}, errors.New("workflow store is not configured")
	}
	if strings.TrimSpace(actor) == "" || ValidateNotificationTemplate(input) != nil ||
		input.CredentialReference != "" &&
			!validScopedSecretReference(input.CredentialReference, tenantID, input.OrganisationID) {
		return NotificationTemplate{}, ErrInvalidInput
	}
	return s.store.CreateNotificationTemplate(ctx, tenantID, actor, input)
}

func (s *Service) ListNotificationTemplates(
	ctx context.Context,
	tenantID, organisationID string,
) ([]NotificationTemplate, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("workflow store is not configured")
	}
	return s.store.ListNotificationTemplates(ctx, tenantID, organisationID)
}

func (s *Service) ListRuns(
	ctx context.Context,
	tenantID, organisationID, workflowID string,
	limit int,
) ([]WorkflowRun, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("workflow store is not configured")
	}
	if !validID(organisationID) || workflowID != "" && !validID(workflowID) ||
		limit < 1 || limit > 100 {
		return nil, ErrInvalidInput
	}
	return s.store.ListRuns(ctx, tenantID, organisationID, workflowID, limit)
}

func (s *Service) ListTasks(
	ctx context.Context,
	tenantID, organisationID, assignee string,
	includeAll bool,
	limit int,
) ([]WorkflowTask, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("workflow store is not configured")
	}
	if !validID(organisationID) || !includeAll && strings.TrimSpace(assignee) == "" ||
		limit < 1 || limit > 200 {
		return nil, ErrInvalidInput
	}
	return s.store.ListTasks(ctx, tenantID, organisationID, assignee, includeAll, limit)
}

func (s *Service) ListHistory(
	ctx context.Context,
	tenantID, organisationID, runID string,
	limit int,
) ([]WorkflowHistory, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("workflow store is not configured")
	}
	if !validID(organisationID) || runID != "" && !validID(runID) ||
		limit < 1 || limit > 200 {
		return nil, ErrInvalidInput
	}
	return s.store.ListHistory(ctx, tenantID, organisationID, runID, limit)
}

func (s *Service) ListConfigurationHistory(
	ctx context.Context,
	tenantID, organisationID string,
	limit int,
) ([]WorkflowConfigurationHistory, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("workflow store is not configured")
	}
	if !validID(organisationID) || limit < 1 || limit > 200 {
		return nil, ErrInvalidInput
	}
	return s.store.ListConfigurationHistory(ctx, tenantID, organisationID, limit)
}

func (s *Service) ListNotifications(
	ctx context.Context,
	tenantID, organisationID, recipient string,
	limit int,
) ([]WorkflowNotification, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("workflow store is not configured")
	}
	if !validID(organisationID) || strings.TrimSpace(recipient) == "" ||
		limit < 1 || limit > 100 {
		return nil, ErrInvalidInput
	}
	return s.store.ListNotifications(ctx, tenantID, organisationID, recipient, limit)
}

func (s *Service) MarkNotificationRead(
	ctx context.Context,
	tenantID, organisationID, actor, notificationID string,
) error {
	if s == nil || s.store == nil {
		return errors.New("workflow store is not configured")
	}
	if !validID(organisationID) || !validID(notificationID) || strings.TrimSpace(actor) == "" {
		return ErrInvalidInput
	}
	return s.store.MarkNotificationRead(ctx, tenantID, organisationID, actor, notificationID)
}

func (s *Service) EmitEvent(ctx context.Context, tenantID, actor string, input EventInput) error {
	if s == nil || s.store == nil {
		return errors.New("workflow store is not configured")
	}
	if strings.TrimSpace(actor) == "" || ValidateEvent(input) != nil {
		return ErrInvalidInput
	}
	return s.store.EmitEvent(ctx, tenantID, actor, input)
}

func (s *Service) ApplyTaskAction(
	ctx context.Context,
	tenantID, organisationID, actor, taskID string,
	action TaskAction,
) (WorkflowTask, error) {
	if s == nil || s.store == nil {
		return WorkflowTask{}, errors.New("workflow store is not configured")
	}
	if !validID(organisationID) || !validID(taskID) || strings.TrimSpace(actor) == "" ||
		(action.Action != "complete" && action.Action != "approve" && action.Action != "reject") ||
		len(action.Comment) > 2000 || hasControl(action.Comment) {
		return WorkflowTask{}, ErrInvalidInput
	}
	action.OrganisationID = organisationID
	return s.store.ApplyTaskAction(ctx, tenantID, organisationID, actor, taskID, action)
}

func (s *Service) ProcessTenant(
	ctx context.Context,
	tenantID, organisationID, workerSubject string,
	limit int,
) (ProcessSummary, error) {
	if s == nil || s.store == nil {
		return ProcessSummary{}, errors.New("workflow store is not configured")
	}
	if !validID(tenantID) || !validID(organisationID) || strings.TrimSpace(workerSubject) == "" ||
		limit < 1 || limit > 100 {
		return ProcessSummary{}, ErrInvalidInput
	}
	summary := ProcessSummary{}
	var err error
	summary.SchedulesCreated, err = s.store.EnqueueDueSchedules(ctx, tenantID, organisationID, limit)
	if err != nil {
		return summary, fmt.Errorf("enqueue scheduled workflows: %w", err)
	}
	summary.EventsProcessed, err = s.store.ProcessOutbox(ctx, tenantID, organisationID, workerSubject, limit)
	if err != nil {
		return summary, fmt.Errorf("process workflow event outbox: %w", err)
	}
	summary.TasksEscalated, err = s.store.EscalateDueTasks(ctx, tenantID, organisationID, workerSubject, limit)
	if err != nil {
		return summary, fmt.Errorf("escalate overdue workflow tasks: %w", err)
	}
	summary.NotificationsSent, err = s.dispatchNotifications(ctx, tenantID, organisationID, workerSubject, limit)
	if err != nil {
		return summary, fmt.Errorf("dispatch workflow notifications: %w", err)
	}
	return summary, nil
}

func (s *Service) dispatchNotifications(
	ctx context.Context,
	tenantID, organisationID, workerSubject string,
	limit int,
) (int, error) {
	notifications, err := s.store.ClaimNotifications(ctx, tenantID, organisationID, workerSubject, limit)
	if err != nil {
		return 0, err
	}
	sent := 0
	for _, notification := range notifications {
		s.senderLock.RLock()
		sender := s.senders[notification.Channel]
		s.senderLock.RUnlock()
		if sender == nil {
			err = fmt.Errorf("notification sender for %s is not configured", notification.Channel)
		} else {
			err = sender.Send(ctx, notification)
		}
		if err != nil {
			if failErr := s.store.FailNotification(ctx, tenantID, organisationID,
				workerSubject, notification.ID, deliveryErrorCode(err)); failErr != nil {
				return sent, fmt.Errorf("record delivery failure: %w", failErr)
			}
			continue
		}
		if err = s.store.CompleteNotification(ctx, tenantID, organisationID,
			workerSubject, notification.ID); err != nil {
			return sent, fmt.Errorf("record notification delivery: %w", err)
		}
		sent++
	}
	return sent, nil
}

type ProcessSummary struct {
	SchedulesCreated  int `json:"schedules_created"`
	EventsProcessed   int `json:"events_processed"`
	TasksEscalated    int `json:"tasks_escalated"`
	NotificationsSent int `json:"notifications_sent"`
}

func deliveryErrorCode(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	return "delivery_failed"
}
