package integrations

import (
	"fmt"
	"net"
	"regexp"
	"sort"
	"strings"
)

var validCategories = map[string]bool{
	"identity": true, "contact": true, "financial": true, "health": true,
	"biometric": true, "location": true, "employment": true, "online_identifier": true,
}

var (
	emailValuePattern = regexp.MustCompile(`^[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)+$`)
	ssnValuePattern   = regexp.MustCompile(`^[0-9]{3}-?[0-9]{2}-?[0-9]{4}$`)
	ibanValuePattern  = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}$`)
)

func ClassifyField(field FieldMetadata) ([]string, string) {
	name := strings.ToLower(field.Name)
	name = strings.NewReplacer("-", "_", " ", "_", ".", "_").Replace(name)
	paddedName := "_" + name + "_"
	found := map[string]bool{}
	for _, item := range []struct {
		category string
		patterns []string
	}{
		{"contact", []string{"email", "e_mail", "phone", "mobile", "telephone", "address"}},
		{"identity", []string{"first_name", "last_name", "full_name", "given_name", "family_name",
			"birth", "dob", "ssn", "passport", "national_id", "tax_id", "aadhaar", "identity", "name"}},
		{"financial", []string{"card", "iban", "bank", "payment", "salary", "income", "account_number"}},
		{"health", []string{"health", "medical", "diagnosis", "patient", "prescription", "clinical"}},
		{"biometric", []string{"biometric", "fingerprint", "face_template", "iris", "voiceprint"}},
		{"location", []string{"location", "latitude", "longitude", "gps", "geolocation", "postal_code"}},
		{"employment", []string{"employee", "employment", "job_title", "manager_id", "payroll"}},
		{"online_identifier", []string{"user_id", "username", "device_id", "ip_address", "cookie", "session_id", "advertising_id", "tracking_id"}},
	} {
		for _, pattern := range item.patterns {
			if strings.Contains(paddedName, "_"+pattern+"_") {
				found[item.category] = true
				break
			}
		}
	}
	for _, category := range field.DetectedCategories {
		if validCategories[category] {
			found[category] = true
		}
	}
	categories := make([]string, 0, len(found))
	sensitivity := "unclassified"
	for category := range found {
		categories = append(categories, category)
		switch category {
		case "biometric":
			sensitivity = "highly_sensitive"
		case "financial", "health", "location":
			if sensitivity != "highly_sensitive" {
				sensitivity = "sensitive"
			}
		default:
			if sensitivity == "unclassified" {
				sensitivity = "personal"
			}
		}
	}
	sort.Strings(categories)
	return categories, sensitivity
}

func HighestSensitivity(current, candidate string) string {
	rank := map[string]int{
		"unclassified": 0, "public": 1, "personal": 2, "sensitive": 3, "highly_sensitive": 4,
	}
	if rank[candidate] > rank[current] {
		return candidate
	}
	return current
}

func scanValueCategories(value interface{}) []string {
	var text string
	switch typed := value.(type) {
	case nil:
		return nil
	case []byte:
		text = string(typed)
	case string:
		text = typed
	default:
		text = fmt.Sprint(typed)
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || len(trimmed) > 1024 {
		return nil
	}
	found := map[string]bool{}
	if emailValuePattern.MatchString(trimmed) {
		found["contact"] = true
	}
	if ssnValuePattern.MatchString(trimmed) {
		found["identity"] = true
	}
	compact := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(trimmed))
	if ibanValuePattern.MatchString(compact) {
		found["financial"] = true
	}
	if net.ParseIP(trimmed) != nil {
		found["online_identifier"] = true
	}
	digits := strings.Builder{}
	for _, character := range trimmed {
		if character >= '0' && character <= '9' {
			digits.WriteRune(character)
		} else if !strings.ContainsRune("+(). -", character) {
			digits.Reset()
			break
		}
	}
	if digits.Len() >= 10 && digits.Len() <= 15 && (strings.HasPrefix(trimmed, "+") || strings.ContainsAny(trimmed, "()- ")) {
		found["contact"] = true
	}
	if isLuhnCardNumber(digits.String()) {
		found["financial"] = true
	}
	result := make([]string, 0, len(found))
	for category := range found {
		result = append(result, category)
	}
	sort.Strings(result)
	return result
}

func isLuhnCardNumber(value string) bool {
	if len(value) < 13 || len(value) > 19 {
		return false
	}
	sum := 0
	double := false
	for index := len(value) - 1; index >= 0; index-- {
		digit := int(value[index] - '0')
		if digit < 0 || digit > 9 {
			return false
		}
		if double {
			digit *= 2
			if digit > 9 {
				digit -= 9
			}
		}
		sum += digit
		double = !double
	}
	return sum%10 == 0
}
