package regulatory

import (
	"context"
	"errors"
)

var ErrNotFound = errors.New("regulatory record not found")
var ErrLegalReviewRequired = errors.New("approved legal review is required")

type Store interface {
	ListJurisdictions(ctx context.Context) ([]Jurisdiction, error)
	ListAuthorities(ctx context.Context, jurisdictionCode string) ([]Authority, error)
	ListSources(ctx context.Context, jurisdictionCode string) ([]OfficialSource, error)
	ListRegulations(ctx context.Context, jurisdictionCode string) ([]Regulation, error)
	CreateVersion(ctx context.Context, version RegulationVersion) (RegulationVersion, error)
	ListVersions(ctx context.Context, regulationID string) ([]RegulationVersion, error)
	CreateProvision(ctx context.Context, provision LegalProvision) (LegalProvision, error)
	CreateAmendment(ctx context.Context, amendment Amendment) (Amendment, error)
	CreateRule(ctx context.Context, rule ApplicabilityRule) (ApplicabilityRule, error)
	ApproveReview(ctx context.Context, targetType, targetID, reviewer, rationale string) error
	RejectReview(ctx context.Context, targetType, targetID, reviewer, rationale string) error
	ActivateVersion(ctx context.Context, versionID string) (RegulationVersion, error)
	CreateAssessment(ctx context.Context, tenantID string, assessment ApplicabilityAssessment) (ApplicabilityAssessment, error)
	ListAssessments(ctx context.Context, tenantID string) ([]ApplicabilityAssessment, error)
	CreateObligation(ctx context.Context, tenantID string, obligation RegulatoryObligation) (RegulatoryObligation, error)
	ListObligations(ctx context.Context, tenantID string) ([]RegulatoryObligation, error)
	CreateDeadline(ctx context.Context, tenantID string, deadline RegulatoryDeadline) (RegulatoryDeadline, error)
	ListDeadlines(ctx context.Context, tenantID string) ([]RegulatoryDeadline, error)
	CreateChange(ctx context.Context, change RegulatoryChange) (RegulatoryChange, error)
	ListChanges(ctx context.Context, jurisdictionCode string) ([]RegulatoryChange, error)
	NotifyChange(ctx context.Context, tenantID, organisationID, recipientSubject, changeID string) error
}
