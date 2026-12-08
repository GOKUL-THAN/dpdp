package policy

import (
	"context"
	"errors"
)

var ErrNotFound = errors.New("policy rule not found")
var ErrApprovalRequired = errors.New("policy rule approval is required")
var ErrDependencyNotApplied = errors.New("policy rule dependency not applied")

type Store interface {
	ListRules(ctx context.Context, jurisdictionCode, industryCode string) ([]RuleVersion, error)
	CreateRule(ctx context.Context, rule RuleVersion) (RuleVersion, error)
	ApproveRule(ctx context.Context, ruleID, reviewer, rationale string) error
	ActivateRule(ctx context.Context, ruleID string) (RuleVersion, error)
	RollbackRule(ctx context.Context, ruleKey, fromVersionID, toVersionID, reason, approvedBy string) (RuleVersion, error)
	CreateTest(ctx context.Context, test RuleTest) (RuleTest, error)
	ListTests(ctx context.Context, ruleID string) ([]RuleTest, error)
	RunTests(ctx context.Context, tenantID, ruleID, runBy string) ([]RuleTestRun, error)
	Evaluate(ctx context.Context, tenantID, organisationID, processingActivityID string, input EvaluationInput) (EvaluationResult, error)
}
