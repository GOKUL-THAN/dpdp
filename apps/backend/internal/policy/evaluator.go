package policy

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

func EvaluateRules(rules []RuleVersion, input EvaluationInput) EvaluationResult {
	if input.AsOf.IsZero() {
		input.AsOf = time.Now().UTC()
	}
	result := EvaluationResult{
		JurisdictionCode:   input.JurisdictionCode,
		IndustryCode:       input.IndustryCode,
		ConflictResolution: map[string]interface{}{},
		Trace:              []RuleTrace{},
		Obligations:        []map[string]interface{}{},
	}

	inputMap := map[string]interface{}{
		"jurisdiction_code": input.JurisdictionCode,
		"country":           input.Country,
		"industry_code":     input.IndustryCode,
		"as_of":             input.AsOf.Format(time.RFC3339),
	}
	for key, value := range input.Processing {
		inputMap["processing."+key] = value
		inputMap[key] = value
	}
	for key, value := range input.Organisation {
		inputMap["organisation."+key] = value
		inputMap[key] = value
	}

	active := make([]RuleVersion, 0)
	for _, rule := range rules {
		if rule.Status != "active" {
			continue
		}
		active = append(active, rule)
	}
	active = orderRulesByDependencyAndPriority(active)

	appliedKeys := map[string]bool{}
	conflictWinners := map[string]string{}

	for _, rule := range active {
		trace := RuleTrace{
			RuleID:      rule.ID,
			RuleKey:     rule.RuleKey,
			Version:     rule.VersionLabel,
			Priority:    rule.Priority,
			ConflictKey: rule.ConflictKey,
			Outcome:     "not_applied",
			Reasons:     []string{},
		}

		if rule.JurisdictionCode != "" && rule.JurisdictionCode != input.JurisdictionCode {
			trace.Reasons = append(trace.Reasons, "jurisdiction mismatch")
			result.Trace = append(result.Trace, trace)
			continue
		}
		if rule.IndustryCode != "" && rule.IndustryCode != input.IndustryCode {
			trace.Reasons = append(trace.Reasons, "industry mismatch")
			result.Trace = append(result.Trace, trace)
			continue
		}
		if rule.EffectiveFrom != nil && input.AsOf.Before(*rule.EffectiveFrom) {
			trace.Reasons = append(trace.Reasons, "rule not effective yet")
			result.Trace = append(result.Trace, trace)
			continue
		}
		if rule.EffectiveTo != nil && input.AsOf.After(*rule.EffectiveTo) {
			trace.Reasons = append(trace.Reasons, "rule expired")
			result.Trace = append(result.Trace, trace)
			continue
		}

		dependencyMissing := false
		for _, dependency := range rule.Dependencies {
			if !appliedKeys[dependency] {
				dependencyMissing = true
				trace.Reasons = append(trace.Reasons, "dependency not applied: "+dependency)
			}
		}
		if dependencyMissing {
			result.Trace = append(result.Trace, trace)
			continue
		}

		exempt := firstMatchingCondition(rule.Exemptions, inputMap)
		if exempt {
			trace.Reasons = append(trace.Reasons, "exemption matched")
			result.Trace = append(result.Trace, trace)
			continue
		}
		legalException := firstMatchingCondition(rule.LegalExceptions, inputMap)
		if legalException {
			trace.Reasons = append(trace.Reasons, "legal exception matched")
			result.Trace = append(result.Trace, trace)
			continue
		}

		conditions := rule.ApplicabilityConditions
		if len(conditions) == 0 {
			conditions = rule.TechnicalExpression
		}
		if len(conditions) > 0 && !evaluateCondition(conditions, inputMap) {
			trace.Reasons = append(trace.Reasons, "applicability conditions not met")
			result.Trace = append(result.Trace, trace)
			continue
		}

		if rule.ConflictKey != "" {
			if winner, exists := conflictWinners[rule.ConflictKey]; exists {
				trace.Outcome = "not_applied"
				trace.Reasons = append(trace.Reasons, "lower-priority conflict resolved in favor of "+winner)
				result.Trace = append(result.Trace, trace)
				continue
			}
			conflictWinners[rule.ConflictKey] = rule.RuleKey
		}

		trace.Outcome = "applied"
		trace.Reasons = append(trace.Reasons, "jurisdiction, industry, effective date, dependencies and applicability conditions satisfied")
		result.Trace = append(result.Trace, trace)
		result.AppliedRuleIDs = append(result.AppliedRuleIDs, rule.ID)
		result.AppliedRules = append(result.AppliedRules, rule.RuleKey)
		appliedKeys[rule.RuleKey] = true

		obligation := map[string]interface{}{}
		for key, value := range rule.ObligationTemplate {
			obligation[key] = value
		}
		obligation["rule_id"] = rule.ID
		obligation["rule_key"] = rule.RuleKey
		obligation["jurisdiction_code"] = input.JurisdictionCode
		obligation["enforcement_action"] = rule.EnforcementAction
		result.Obligations = append(result.Obligations, obligation)
	}
	conflictResolution := map[string]interface{}{}
	for key, winner := range conflictWinners {
		conflictResolution[key] = winner
	}
	result.ConflictResolution = conflictResolution
	return result
}

func firstMatchingCondition(raw []interface{}, input map[string]interface{}) bool {
	for _, item := range raw {
		condition, ok := item.(map[string]interface{})
		if ok && evaluateCondition(condition, input) {
			return true
		}
	}
	return false
}

func evaluateCondition(condition map[string]interface{}, input map[string]interface{}) bool {
	if all, ok := condition["all"].([]interface{}); ok {
		for _, item := range all {
			child, ok := item.(map[string]interface{})
			if !ok || !evaluateCondition(child, input) {
				return false
			}
		}
		return true
	}
	if any, ok := condition["any"].([]interface{}); ok {
		if len(any) == 0 {
			return false
		}
		for _, item := range any {
			child, ok := item.(map[string]interface{})
			if ok && evaluateCondition(child, input) {
				return true
			}
		}
		return false
	}
	if not, ok := condition["not"].(map[string]interface{}); ok {
		return !evaluateCondition(not, input)
	}

	field, _ := condition["field"].(string)
	operator, _ := condition["operator"].(string)
	if field == "" || operator == "" {
		return false
	}
	actual, exists := getField(input, field)
	expected := condition["value"]

	switch operator {
	case "exists":
		return exists
	case "equals":
		return exists && jsonComparable(actual, expected)
	case "not_equals":
		return !exists || !jsonComparable(actual, expected)
	case "in":
		values, ok := expected.([]interface{})
		if !ok || !exists {
			return false
		}
		for _, value := range values {
			if jsonComparable(actual, value) {
				return true
			}
		}
		return false
	case "not_in":
		values, ok := expected.([]interface{})
		if !ok || !exists {
			return true
		}
		for _, value := range values {
			if jsonComparable(actual, value) {
				return false
			}
		}
		return true
	case "contains":
		if values, ok := actual.([]interface{}); ok {
			for _, value := range values {
				if jsonComparable(value, expected) {
					return true
				}
			}
		}
		if text, ok := actual.(string); ok {
			if needle, ok := expected.(string); ok {
				return strings.Contains(text, needle)
			}
		}
		return false
	case "gte", "lte", "gt", "lt":
		left, leftOK := numeric(actual)
		right, rightOK := numeric(expected)
		if !leftOK || !rightOK {
			return false
		}
		switch operator {
		case "gte":
			return left >= right
		case "lte":
			return left <= right
		case "gt":
			return left > right
		case "lt":
			return left < right
		}
	}
	return false
}

func getField(input map[string]interface{}, field string) (interface{}, bool) {
	value, ok := input[field]
	if ok {
		return value, true
	}
	current := interface{}(input)
	for _, key := range strings.Split(field, ".") {
		object, ok := current.(map[string]interface{})
		if !ok {
			return nil, false
		}
		current, ok = object[key]
		if !ok {
			return nil, false
		}
	}
	return current, true
}

func jsonComparable(left, right interface{}) bool {
	leftJSON, leftErr := json.Marshal(left)
	rightJSON, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && string(leftJSON) == string(rightJSON)
}

func numeric(value interface{}) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		parsed, err := typed.Float64()
		return parsed, err == nil
	case string:
		parsed, err := strconv.ParseFloat(typed, 64)
		return parsed, err == nil
	default:
		return 0, false
	}
}

func orderRulesByDependencyAndPriority(rules []RuleVersion) []RuleVersion {
	sort.SliceStable(rules, func(i, j int) bool {
		if rules[i].Priority == rules[j].Priority {
			return rules[i].RuleKey < rules[j].RuleKey
		}
		return rules[i].Priority > rules[j].Priority
	})
	byKey := map[string]RuleVersion{}
	for _, rule := range rules {
		byKey[rule.RuleKey] = rule
	}
	visited := map[string]bool{}
	ordered := []RuleVersion{}
	var visit func(RuleVersion)
	visit = func(rule RuleVersion) {
		if visited[rule.RuleKey] {
			return
		}
		for _, dependency := range rule.Dependencies {
			if dependencyRule, ok := byKey[dependency]; ok {
				visit(dependencyRule)
			}
		}
		visited[rule.RuleKey] = true
		ordered = append(ordered, rule)
	}
	for _, rule := range rules {
		visit(rule)
	}
	return ordered
}
