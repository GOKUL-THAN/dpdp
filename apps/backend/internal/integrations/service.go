package integrations

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

type Service struct {
	store    Store
	adapters *AdapterRegistry
}

func NewService(store Store) *Service {
	return &Service{store: store, adapters: NewAdapterRegistry()}
}

func (s *Service) RegisterAdapter(adapter Adapter) error {
	if s == nil || s.adapters == nil {
		return ErrInvalidInput
	}
	return s.adapters.Register(adapter)
}

func (s *Service) AdapterRegistry() *AdapterRegistry {
	if s == nil {
		return nil
	}
	return s.adapters
}

func (s *Service) CreateConnector(ctx context.Context, tenantID, actor string, input ConnectorInput) (Connector, error) {
	if s == nil || s.store == nil {
		return Connector{}, errors.New("integration store is not configured")
	}
	if err := ValidateConnectorInput(input); err != nil {
		return Connector{}, err
	}
	return s.store.CreateConnector(ctx, tenantID, actor, input)
}

func (s *Service) ListConnectors(ctx context.Context, tenantID, organisationID string) ([]Connector, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("integration store is not configured")
	}
	return s.store.ListConnectors(ctx, tenantID, organisationID)
}

func (s *Service) UpdateConnector(
	ctx context.Context,
	tenantID, actor string,
	input ConnectorUpdate,
) (Connector, error) {
	if s == nil || s.store == nil {
		return Connector{}, errors.New("integration store is not configured")
	}
	if input.OrganisationID == "" || input.ConnectorID == "" ||
		input.Enabled == nil && input.ScheduleIntervalSeconds == nil ||
		input.ScheduleIntervalSeconds != nil &&
			(*input.ScheduleIntervalSeconds < 300 || *input.ScheduleIntervalSeconds > 2592000) {
		return Connector{}, ErrInvalidInput
	}
	return s.store.UpdateConnector(ctx, tenantID, actor, input)
}

func (s *Service) ClaimDueRuns(ctx context.Context, tenantID, organisationID, agentSubject string) ([]ClaimedRun, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("integration store is not configured")
	}
	if tenantID == "" || organisationID == "" || agentSubject == "" {
		return nil, ErrInvalidInput
	}
	return s.store.ClaimDueRuns(ctx, tenantID, organisationID, agentSubject, 10)
}

func (s *Service) CompleteRun(
	ctx context.Context,
	tenantID, organisationID, agentSubject, runID string,
	report DiscoveryReport,
) (Run, error) {
	if s == nil || s.store == nil {
		return Run{}, errors.New("integration store is not configured")
	}
	if tenantID == "" || organisationID == "" || agentSubject == "" || runID == "" {
		return Run{}, ErrInvalidInput
	}
	if err := ValidateDiscoveryReport(report); err != nil {
		return Run{}, err
	}
	return s.store.CompleteRun(ctx, tenantID, organisationID, agentSubject, runID, report)
}

func (s *Service) FailRun(
	ctx context.Context,
	tenantID, organisationID, agentSubject, runID, errorCode string,
) (Run, error) {
	if s == nil || s.store == nil {
		return Run{}, errors.New("integration store is not configured")
	}
	if tenantID == "" || organisationID == "" || agentSubject == "" || runID == "" ||
		!validErrorCodes[errorCode] {
		return Run{}, ErrInvalidInput
	}
	return s.store.FailRun(ctx, tenantID, organisationID, agentSubject, runID, errorCode)
}

func (s *Service) ListRuns(ctx context.Context, tenantID, organisationID, connectorID string, limit int) ([]Run, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("integration store is not configured")
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	return s.store.ListRuns(ctx, tenantID, organisationID, connectorID, limit)
}

func (s *Service) ListAudit(ctx context.Context, tenantID, organisationID, connectorID string, limit int) ([]AuditEvent, error) {
	if s == nil || s.store == nil {
		return nil, errors.New("integration store is not configured")
	}
	if limit < 1 || limit > 100 {
		limit = 50
	}
	return s.store.ListAudit(ctx, tenantID, organisationID, connectorID, limit)
}

var validErrorCodes = map[string]bool{
	"provider_unavailable":  true,
	"authentication_failed": true,
	"permission_denied":     true,
	"rate_limited":          true,
	"invalid_metadata":      true,
	"timeout":               true,
	"unknown":               true,
}

type AdapterRegistry struct {
	mu       sync.RWMutex
	adapters map[ConnectorType]Adapter
}

func NewAdapterRegistry() *AdapterRegistry {
	return &AdapterRegistry{adapters: make(map[ConnectorType]Adapter)}
}

func (r *AdapterRegistry) Register(adapter Adapter) error {
	if r == nil || adapter == nil || !adapter.Type().Valid() {
		return ErrInvalidInput
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.adapters == nil {
		r.adapters = make(map[ConnectorType]Adapter)
	}
	if _, exists := r.adapters[adapter.Type()]; exists {
		return fmt.Errorf("%w: adapter already registered for %s", ErrConflict, adapter.Type())
	}
	r.adapters[adapter.Type()] = adapter
	return nil
}

func (r *AdapterRegistry) Lookup(connectorType ConnectorType) (Adapter, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	adapter, ok := r.adapters[connectorType]
	return adapter, ok
}

func (r *AdapterRegistry) Discover(
	ctx context.Context,
	run ClaimedRun,
	secrets SecretResolver,
) (DiscoveryReport, error) {
	adapter, ok := r.Lookup(run.ConnectorType)
	if !ok {
		return DiscoveryReport{}, ErrAdapterUnavailable
	}
	connector := Connector{
		ID: run.ConnectorID, OrganisationID: run.OrganisationID,
		Type: run.ConnectorType, SourceSystem: run.SourceSystem,
		Configuration: run.Configuration, CredentialReference: run.CredentialReference,
		Permissions: run.Permissions,
	}
	if err := adapter.Validate(ctx, connector, secrets); err != nil {
		return DiscoveryReport{}, fmt.Errorf("validate %s connector: %w", run.ConnectorType, err)
	}
	report, err := adapter.Discover(ctx, connector, secrets)
	if err != nil {
		return DiscoveryReport{}, fmt.Errorf("discover %s metadata: %w", run.ConnectorType, err)
	}
	report.IdempotencyKey = run.IdempotencyKey
	if err = ValidateDiscoveryReport(report); err != nil {
		return DiscoveryReport{}, fmt.Errorf("validate connector metadata report: %w", err)
	}
	if err = validateReportPermissions(report, run.Permissions); err != nil {
		return DiscoveryReport{}, fmt.Errorf("validate connector report permissions: %w", err)
	}
	return report, nil
}
