package regulatory

import (
	"context"

	"github.com/google/uuid"
)

type MemoryStore struct {
	Jurisdictions []Jurisdiction
	Authorities   []Authority
	Sources       []OfficialSource
	Regulations   []Regulation
	Versions      map[string][]RegulationVersion
	Provisions    map[string][]LegalProvision
	Amendments    []Amendment
	Rules         []ApplicabilityRule
	Assessments   map[string][]ApplicabilityAssessment
	Obligations   map[string][]RegulatoryObligation
	Deadlines     map[string][]RegulatoryDeadline
	Changes       []RegulatoryChange
	Reviews       map[string]string
}

func NewMemoryStore() *MemoryStore {
	store := &MemoryStore{
		Jurisdictions: []Jurisdiction{
			{Code: "IN", Name: "India", Region: "Asia-Pacific", Status: "active"},
			{Code: "EU", Name: "European Union", Region: "Europe", Status: "active"},
			{Code: "GB", Name: "United Kingdom", Region: "Europe", Status: "active"},
			{Code: "US", Name: "United States", Region: "North America", Status: "active"},
			{Code: "BR", Name: "Brazil", Region: "Latin America", Status: "active"},
			{Code: "SG", Name: "Singapore", Region: "Asia-Pacific", Status: "active"},
			{Code: "AU", Name: "Australia", Region: "Asia-Pacific", Status: "active"},
			{Code: "JP", Name: "Japan", Region: "Asia-Pacific", Status: "active"},
			{Code: "CN", Name: "China", Region: "Asia-Pacific", Status: "active"},
		},
		Versions:    map[string][]RegulationVersion{},
		Provisions:  map[string][]LegalProvision{},
		Assessments: map[string][]ApplicabilityAssessment{},
		Obligations: map[string][]RegulatoryObligation{},
		Deadlines:   map[string][]RegulatoryDeadline{},
		Reviews:     map[string]string{},
	}
	store.Regulations = []Regulation{
		{ID: "in-dpdp", JurisdictionCode: "IN", Name: "Digital Personal Data Protection Act", ShortName: "DPDP", RegulationType: "law", Status: "catalogued", ReviewStatus: "draft"},
		{ID: "eu-gdpr", JurisdictionCode: "EU", Name: "General Data Protection Regulation", ShortName: "GDPR", RegulationType: "law", Status: "catalogued", ReviewStatus: "draft"},
		{ID: "gb-uk-gdpr", JurisdictionCode: "GB", Name: "UK GDPR", ShortName: "UK GDPR", RegulationType: "law", Status: "catalogued", ReviewStatus: "draft"},
		{ID: "us-ccpa-cpra", JurisdictionCode: "US", Name: "California Consumer Privacy Act / CPRA", ShortName: "CCPA-CPRA", RegulationType: "state_law", Status: "catalogued", ReviewStatus: "draft"},
		{ID: "br-lgpd", JurisdictionCode: "BR", Name: "Lei Geral de Proteção de Dados", ShortName: "LGPD", RegulationType: "law", Status: "catalogued", ReviewStatus: "draft"},
		{ID: "sg-pdpa", JurisdictionCode: "SG", Name: "Personal Data Protection Act", ShortName: "PDPA", RegulationType: "law", Status: "catalogued", ReviewStatus: "draft"},
		{ID: "au-privacy", JurisdictionCode: "AU", Name: "Privacy Act", ShortName: "Privacy Act", RegulationType: "law", Status: "catalogued", ReviewStatus: "draft"},
		{ID: "jp-appi", JurisdictionCode: "JP", Name: "Act on Protection of Personal Information", ShortName: "APPI", RegulationType: "law", Status: "catalogued", ReviewStatus: "draft"},
		{ID: "cn-pipl", JurisdictionCode: "CN", Name: "Personal Information Protection Law", ShortName: "PIPL", RegulationType: "law", Status: "catalogued", ReviewStatus: "draft"},
	}
	return store
}

func (m *MemoryStore) ListJurisdictions(ctx context.Context) ([]Jurisdiction, error) {
	return m.Jurisdictions, nil
}

func (m *MemoryStore) ListAuthorities(ctx context.Context, jurisdictionCode string) ([]Authority, error) {
	var result []Authority
	for _, authority := range m.Authorities {
		if jurisdictionCode == "" || authority.JurisdictionCode == jurisdictionCode {
			result = append(result, authority)
		}
	}
	return result, nil
}

func (m *MemoryStore) ListSources(ctx context.Context, jurisdictionCode string) ([]OfficialSource, error) {
	var result []OfficialSource
	for _, source := range m.Sources {
		if jurisdictionCode == "" || source.JurisdictionCode == jurisdictionCode {
			result = append(result, source)
		}
	}
	return result, nil
}

func (m *MemoryStore) ListRegulations(ctx context.Context, jurisdictionCode string) ([]Regulation, error) {
	var result []Regulation
	for _, regulation := range m.Regulations {
		if jurisdictionCode == "" || regulation.JurisdictionCode == jurisdictionCode {
			result = append(result, regulation)
		}
	}
	return result, nil
}

func (m *MemoryStore) CreateVersion(ctx context.Context, version RegulationVersion) (RegulationVersion, error) {
	version.ID = uuid.NewString()
	if version.Status == "" {
		version.Status = "draft"
	}
	if version.ReviewStatus == "" {
		version.ReviewStatus = "draft"
	}
	m.Versions[version.RegulationID] = append(m.Versions[version.RegulationID], version)
	return version, nil
}

func (m *MemoryStore) ListVersions(ctx context.Context, regulationID string) ([]RegulationVersion, error) {
	return m.Versions[regulationID], nil
}

func (m *MemoryStore) CreateProvision(ctx context.Context, provision LegalProvision) (LegalProvision, error) {
	provision.ID = uuid.NewString()
	provision.Status = "draft"
	provision.ReviewStatus = "draft"
	m.Provisions[provision.RegulationVersionID] = append(m.Provisions[provision.RegulationVersionID], provision)
	return provision, nil
}

func (m *MemoryStore) CreateAmendment(ctx context.Context, amendment Amendment) (Amendment, error) {
	amendment.ID = uuid.NewString()
	amendment.ReviewStatus = "draft"
	m.Amendments = append(m.Amendments, amendment)
	return amendment, nil
}

func (m *MemoryStore) CreateRule(ctx context.Context, rule ApplicabilityRule) (ApplicabilityRule, error) {
	rule.ID = uuid.NewString()
	rule.ReviewStatus = "draft"
	rule.Status = "draft"
	m.Rules = append(m.Rules, rule)
	return rule, nil
}

func (m *MemoryStore) ApproveReview(ctx context.Context, targetType, targetID, reviewer, rationale string) error {
	m.Reviews[targetType+":"+targetID] = "approved"
	switch targetType {
	case "version":
		for regulationID, versions := range m.Versions {
			for index := range versions {
				if versions[index].ID == targetID {
					versions[index].ReviewStatus = "approved"
					versions[index].ReviewedBy = reviewer
					m.Versions[regulationID] = versions
				}
			}
		}
	case "obligation":
		for tenantID, obligations := range m.Obligations {
			for index := range obligations {
				if obligations[index].ID == targetID {
					obligations[index].ReviewStatus = "approved"
					obligations[index].ReviewedBy = reviewer
					m.Obligations[tenantID] = obligations
				}
			}
		}
	}
	return nil
}

func (m *MemoryStore) RejectReview(ctx context.Context, targetType, targetID, reviewer, rationale string) error {
	m.Reviews[targetType+":"+targetID] = "rejected"
	return nil
}

func (m *MemoryStore) ActivateVersion(ctx context.Context, versionID string) (RegulationVersion, error) {
	for regulationID, versions := range m.Versions {
		for index := range versions {
			if versions[index].ID == versionID {
				if versions[index].ReviewStatus != "approved" {
					return RegulationVersion{}, ErrLegalReviewRequired
				}
				versions[index].Status = "active"
				m.Versions[regulationID] = versions
				return versions[index], nil
			}
		}
	}
	return RegulationVersion{}, ErrNotFound
}

func (m *MemoryStore) CreateAssessment(ctx context.Context, tenantID string, assessment ApplicabilityAssessment) (ApplicabilityAssessment, error) {
	assessment.ID = uuid.NewString()
	assessment.TenantID = tenantID
	assessment.ReviewStatus = "draft"
	m.Assessments[tenantID] = append(m.Assessments[tenantID], assessment)
	return assessment, nil
}

func (m *MemoryStore) ListAssessments(ctx context.Context, tenantID string) ([]ApplicabilityAssessment, error) {
	return m.Assessments[tenantID], nil
}

func (m *MemoryStore) CreateObligation(ctx context.Context, tenantID string, obligation RegulatoryObligation) (RegulatoryObligation, error) {
	obligation.ID = uuid.NewString()
	obligation.TenantID = tenantID
	obligation.ReviewStatus = "draft"
	obligation.Status = "draft"
	m.Obligations[tenantID] = append(m.Obligations[tenantID], obligation)
	return obligation, nil
}

func (m *MemoryStore) ListObligations(ctx context.Context, tenantID string) ([]RegulatoryObligation, error) {
	return m.Obligations[tenantID], nil
}

func (m *MemoryStore) CreateDeadline(ctx context.Context, tenantID string, deadline RegulatoryDeadline) (RegulatoryDeadline, error) {
	deadline.ID = uuid.NewString()
	deadline.TenantID = tenantID
	m.Deadlines[tenantID] = append(m.Deadlines[tenantID], deadline)
	return deadline, nil
}

func (m *MemoryStore) ListDeadlines(ctx context.Context, tenantID string) ([]RegulatoryDeadline, error) {
	return m.Deadlines[tenantID], nil
}

func (m *MemoryStore) CreateChange(ctx context.Context, change RegulatoryChange) (RegulatoryChange, error) {
	change.ID = uuid.NewString()
	change.ReviewStatus = "draft"
	change.Status = "open"
	m.Changes = append(m.Changes, change)
	return change, nil
}

func (m *MemoryStore) ListChanges(ctx context.Context, jurisdictionCode string) ([]RegulatoryChange, error) {
	var result []RegulatoryChange
	for _, change := range m.Changes {
		if jurisdictionCode == "" || change.JurisdictionCode == jurisdictionCode {
			result = append(result, change)
		}
	}
	return result, nil
}

func (m *MemoryStore) NotifyChange(ctx context.Context, tenantID, organisationID, recipientSubject, changeID string) error {
	return nil
}
