package integrations

import (
	"context"
	"errors"
	"time"
)

type AgentAPI interface {
	ClaimDueRuns(context.Context, string, string) ([]ClaimedRun, error)
	CompleteRun(context.Context, string, string, string, DiscoveryReport) (Run, error)
	FailRun(context.Context, string, string, string, string) (Run, error)
}

type CustomerAgent struct {
	TenantID       string
	OrganisationID string
	API            AgentAPI
	Adapters       *AdapterRegistry
	Secrets        SecretResolver
}

func (a *CustomerAgent) RunOnce(ctx context.Context) error {
	if a == nil || a.API == nil || a.Adapters == nil ||
		a.TenantID == "" || a.OrganisationID == "" {
		return ErrInvalidInput
	}
	runs, err := a.API.ClaimDueRuns(ctx, a.TenantID, a.OrganisationID)
	if err != nil {
		return err
	}
	for _, run := range runs {
		report, discoveryErr := a.Adapters.Discover(ctx, run, a.Secrets)
		if discoveryErr != nil {
			_, failErr := a.API.FailRun(ctx, a.TenantID, a.OrganisationID, run.ID, errorCode(discoveryErr))
			if failErr != nil {
				return failErr
			}
			continue
		}
		if _, err = a.API.CompleteRun(ctx, a.TenantID, a.OrganisationID, run.ID, report); err != nil {
			return err
		}
	}
	return nil
}

func (a *CustomerAgent) Run(ctx context.Context, pollInterval time.Duration) error {
	if pollInterval < time.Second || pollInterval > time.Minute {
		return ErrInvalidInput
	}
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		if err := a.RunOnce(ctx); err != nil && !errors.Is(err, context.Canceled) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func errorCode(err error) string {
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if errors.Is(err, ErrInvalidInput) {
		return "invalid_metadata"
	}
	if errors.Is(err, ErrAdapterUnavailable) {
		return "provider_unavailable"
	}
	return "unknown"
}
