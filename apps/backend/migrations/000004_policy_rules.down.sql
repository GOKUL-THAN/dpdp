DROP TRIGGER IF EXISTS policy_rule_activation_guard ON policy_rule_versions;
DROP FUNCTION IF EXISTS require_approved_policy_activation();
DROP TABLE IF EXISTS policy_rule_rollbacks;
DROP TABLE IF EXISTS policy_evaluation_results;
DROP TABLE IF EXISTS policy_rule_test_runs;
DROP TABLE IF EXISTS policy_rule_tests;
DROP TABLE IF EXISTS policy_rule_versions;
