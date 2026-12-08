package policy

import "time"

type RuleVersion struct {
	ID                      string                 `json:"id"`
	RuleKey                 string                 `json:"rule_key"`
	JurisdictionCode        string                 `json:"jurisdiction_code"`
	IndustryCode            string                 `json:"industry_code"`
	VersionLabel            string                 `json:"version_label"`
	EffectiveFrom           *time.Time             `json:"effective_from,omitempty"`
	EffectiveTo             *time.Time             `json:"effective_to,omitempty"`
	Priority                int                    `json:"priority"`
	ConflictKey             string                 `json:"conflict_key"`
	ApplicabilityConditions map[string]interface{} `json:"applicability_conditions"`
	Exemptions              []interface{}          `json:"exemptions"`
	LegalExceptions         []interface{}          `json:"legal_exceptions"`
	Dependencies            []string               `json:"dependencies"`
	TechnicalExpression     map[string]interface{} `json:"technical_expression"`
	ObligationTemplate      map[string]interface{} `json:"obligation_template"`
	EnforcementAction       string                 `json:"enforcement_action"`
	LegalInterpretation     string                 `json:"legal_interpretation"`
	PolicyAsCode            map[string]interface{} `json:"policy_as_code"`
	PolicyDocumentURL       string                 `json:"policy_document_url"`
	SourceURLs              []string               `json:"source_urls"`
	ReviewStatus            string                 `json:"review_status"`
	ReviewedBy              string                 `json:"reviewed_by"`
	Status                  string                 `json:"status"`
	SupersededBy            string                 `json:"superseded_by"`
}

type EvaluationInput struct {
	JurisdictionCode string                 `json:"jurisdiction_code"`
	IndustryCode     string                 `json:"industry_code"`
	Country          string                 `json:"country"`
	Processing       map[string]interface{} `json:"processing"`
	Organisation     map[string]interface{} `json:"organisation"`
	AsOf             time.Time              `json:"as_of"`
}

type RuleTrace struct {
	RuleID      string   `json:"rule_id"`
	RuleKey     string   `json:"rule_key"`
	Version     string   `json:"version"`
	Outcome     string   `json:"outcome"`
	Reasons     []string `json:"reasons"`
	Priority    int      `json:"priority"`
	ConflictKey string   `json:"conflict_key"`
}

type EvaluationResult struct {
	JurisdictionCode   string                   `json:"jurisdiction_code"`
	IndustryCode       string                   `json:"industry_code"`
	AppliedRuleIDs     []string                 `json:"applied_rule_ids"`
	AppliedRules       []string                 `json:"applied_rules"`
	Obligations        []map[string]interface{} `json:"obligations"`
	ConflictResolution map[string]interface{}   `json:"conflict_resolution"`
	Trace              []RuleTrace              `json:"trace"`
}

type RuleTest struct {
	ID                    string                 `json:"id"`
	RuleID                string                 `json:"rule_id"`
	Name                  string                 `json:"name"`
	Input                 map[string]interface{} `json:"input"`
	ExpectedOutcome       string                 `json:"expected_outcome"`
	ExpectedObligationKey string                 `json:"expected_obligation_key"`
	Active                bool                   `json:"active"`
}

type RuleTestRun struct {
	ID                  string                 `json:"id"`
	RuleID              string                 `json:"rule_id"`
	TestID              string                 `json:"test_id"`
	TenantID            string                 `json:"tenant_id"`
	Passed              bool                   `json:"passed"`
	ActualOutcome       string                 `json:"actual_outcome"`
	ActualObligationKey string                 `json:"actual_obligation_key"`
	Trace               map[string]interface{} `json:"trace"`
	RunBy               string                 `json:"run_by"`
}
