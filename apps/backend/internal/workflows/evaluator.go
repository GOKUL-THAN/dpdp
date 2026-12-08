package workflows

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
)

func MatchesConditions(conditions []Condition, payload map[string]any) bool {
	for _, condition := range conditions {
		value, exists := payload[condition.Path]
		switch condition.Operator {
		case "exists":
			if !exists || value == nil {
				return false
			}
		case "eq":
			if !exists || !conditionEqual(value, condition.Value) {
				return false
			}
		case "neq":
			if !exists || conditionEqual(value, condition.Value) {
				return false
			}
		case "contains":
			text, ok := value.(string)
			expected, expectedOK := condition.Value.(string)
			if !exists || !ok || !expectedOK || !strings.Contains(text, expected) {
				return false
			}
		case "in":
			values, ok := condition.Value.([]any)
			if !exists || !ok {
				return false
			}
			matched := false
			for _, candidate := range values {
				if conditionEqual(value, candidate) {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func RenderTemplate(source string, payload map[string]any) (string, error) {
	if !validTemplateFields(source) {
		return "", ErrInvalidInput
	}
	var missing string
	rendered := templatePattern.ReplaceAllStringFunc(source, func(placeholder string) string {
		match := templatePattern.FindStringSubmatch(placeholder)
		path := strings.TrimPrefix(match[1], "payload.")
		value, ok := payload[path]
		if !ok || value == nil {
			missing = path
			return ""
		}
		return fmt.Sprint(value)
	})
	if missing != "" {
		return "", fmt.Errorf("%w: template payload field %q is unavailable", ErrInvalidInput, missing)
	}
	if len(rendered) > 4000 || hasBodyControl(rendered) {
		return "", ErrInvalidInput
	}
	return rendered, nil
}

func conditionEqual(left, right any) bool {
	if reflect.DeepEqual(left, right) {
		return true
	}
	leftNumber, leftOK := numericValue(left)
	rightNumber, rightOK := numericValue(right)
	return leftOK && rightOK && leftNumber == rightNumber
}

func numericValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case string:
		number, err := strconv.ParseFloat(typed, 64)
		return number, err == nil
	default:
		return 0, false
	}
}
