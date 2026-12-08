package inventory

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
)

var ErrNotFound = errors.New("inventory asset not found")

type Asset struct {
	ID                          string                 `json:"id"`
	TenantID                    string                 `json:"tenant_id"`
	OrganisationID              string                 `json:"organisation_id"`
	AssetKey                    string                 `json:"asset_key,omitempty"`
	Name                        string                 `json:"name"`
	Description                 string                 `json:"description,omitempty"`
	AssetType                   string                 `json:"asset_type"`
	DataOwnerSubject            string                 `json:"data_owner_subject,omitempty"`
	SourceSystem                string                 `json:"source_system"`
	SourceType                  string                 `json:"source_type"`
	StorageLocation             string                 `json:"storage_location,omitempty"`
	StorageRegion               string                 `json:"storage_region,omitempty"`
	ProcessingPurpose           string                 `json:"processing_purpose,omitempty"`
	LegalBasis                  string                 `json:"legal_basis,omitempty"`
	Recipients                  []string               `json:"recipients"`
	CategoryCodes               []string               `json:"category_codes"`
	Sensitivity                 string                 `json:"sensitivity"`
	JurisdictionClassifications map[string]string      `json:"jurisdiction_classifications"`
	JurisdictionCodes           []string               `json:"jurisdiction_codes"`
	RetentionPeriodDays         *int                   `json:"retention_period_days,omitempty"`
	RetentionDescription        string                 `json:"retention_description,omitempty"`
	RecordCount                 *int64                 `json:"record_count,omitempty"`
	DiscoveredAt                *time.Time             `json:"discovered_at,omitempty"`
	LastClassifiedAt            *time.Time             `json:"last_classified_at,omitempty"`
	Status                      string                 `json:"status"`
	Metadata                    map[string]interface{} `json:"metadata"`
	CreatedBy                   string                 `json:"created_by,omitempty"`
	UpdatedBy                   string                 `json:"updated_by,omitempty"`
	CreatedAt                   time.Time              `json:"created_at"`
	UpdatedAt                   time.Time              `json:"updated_at"`
}

type AssetFilter struct {
	OrganisationID string
	Query          string
	Sensitivity    string
	Category       string
	Jurisdiction   string
	Status         string
}

type ClassificationChange struct {
	Sensitivity                 string            `json:"sensitivity"`
	JurisdictionClassifications map[string]string `json:"jurisdiction_classifications"`
	CategoryCodes               []string          `json:"category_codes"`
	Source                      string            `json:"classification_source"`
	Rationale                   string            `json:"rationale"`
}

type ClassificationHistory struct {
	ID                                  string            `json:"id"`
	AssetID                             string            `json:"asset_id"`
	PreviousSensitivity                 string            `json:"previous_sensitivity,omitempty"`
	NewSensitivity                      string            `json:"new_sensitivity"`
	PreviousJurisdictionClassifications map[string]string `json:"previous_jurisdiction_classifications"`
	NewJurisdictionClassifications      map[string]string `json:"new_jurisdiction_classifications"`
	CategoryCodes                       []string          `json:"category_codes"`
	ClassificationSource                string            `json:"classification_source"`
	ActorSubject                        string            `json:"actor_subject,omitempty"`
	Rationale                           string            `json:"rationale,omitempty"`
	CreatedAt                           time.Time         `json:"created_at"`
}

type Lineage struct {
	ID           string    `json:"id"`
	FromAssetID  string    `json:"from_asset_id"`
	ToAssetID    string    `json:"to_asset_id"`
	Relationship string    `json:"relationship"`
	Description  string    `json:"description,omitempty"`
	CreatedBy    string    `json:"created_by,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
}

type Summary struct {
	AssetCount         int64            `json:"asset_count"`
	UnclassifiedCount  int64            `json:"unclassified_count"`
	SensitivityCounts  map[string]int64 `json:"sensitivity_counts"`
	CategoryCounts     map[string]int64 `json:"category_counts"`
	JurisdictionCounts map[string]int64 `json:"jurisdiction_counts"`
}

type Category struct {
	Code               string `json:"code"`
	Name               string `json:"name"`
	Description        string `json:"description,omitempty"`
	SensitivityDefault string `json:"sensitivity_default"`
}

type ClassificationScheme struct {
	ID                   string            `json:"id"`
	OrganisationID       string            `json:"organisation_id"`
	JurisdictionCode     string            `json:"jurisdiction_code"`
	SchemeCode           string            `json:"scheme_code"`
	SchemeName           string            `json:"scheme_name"`
	ClassificationLevels []string          `json:"classification_levels"`
	CategoryMappings     map[string]string `json:"category_mappings"`
	CreatedBy            string            `json:"created_by,omitempty"`
	CreatedAt            time.Time         `json:"created_at"`
	UpdatedAt            time.Time         `json:"updated_at"`
}

type Store interface {
	Categories(context.Context) ([]Category, error)
	ListClassificationSchemes(context.Context, string, string) ([]ClassificationScheme, error)
	CreateClassificationScheme(context.Context, string, ClassificationScheme) (ClassificationScheme, error)
	Create(context.Context, Asset) (Asset, error)
	List(context.Context, string, AssetFilter) ([]Asset, error)
	Get(context.Context, string, string, string) (Asset, error)
	UpdateClassification(context.Context, string, string, string, string, ClassificationChange) (Asset, error)
	History(context.Context, string, string) ([]ClassificationHistory, error)
	AddLineage(context.Context, string, string, string, string, string, string, string) (Lineage, error)
	ListLineage(context.Context, string, string, string) ([]Lineage, error)
	Summary(context.Context, string, string) (Summary, error)
}

var sensitivities = map[string]bool{
	"unclassified":     true,
	"public":           true,
	"personal":         true,
	"sensitive":        true,
	"highly_sensitive": true,
}

var (
	jurisdictionCodePattern = regexp.MustCompile(`^[A-Z]{2}$`)
	schemeCodePattern       = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

func ValidateAsset(asset Asset) error {
	if strings.TrimSpace(asset.OrganisationID) == "" || strings.TrimSpace(asset.Name) == "" ||
		strings.TrimSpace(asset.SourceSystem) == "" {
		return errors.New("organisation, name, and source system are required")
	}
	sensitivity := asset.Sensitivity
	if sensitivity == "" {
		sensitivity = "unclassified"
	}
	if !sensitivities[sensitivity] {
		return errors.New("unsupported sensitivity classification")
	}
	if asset.SourceType != "" && asset.SourceType != "manual" && asset.SourceType != "discovery" {
		return errors.New("unsupported inventory source type")
	}
	if asset.RetentionPeriodDays != nil && *asset.RetentionPeriodDays < 0 {
		return errors.New("retention period must not be negative")
	}
	if asset.RecordCount != nil && *asset.RecordCount < 0 {
		return errors.New("record count must not be negative")
	}
	for _, code := range asset.JurisdictionCodes {
		if !jurisdictionCodePattern.MatchString(code) {
			return errors.New("jurisdiction codes must be uppercase ISO alpha-2 codes")
		}
	}
	return nil
}

func ValidateClassification(change ClassificationChange) error {
	if !sensitivities[change.Sensitivity] {
		return errors.New("unsupported sensitivity classification")
	}
	if change.Source == "" {
		return errors.New("classification source is required")
	}
	for code, value := range change.JurisdictionClassifications {
		if len(code) != 2 || strings.ToUpper(code) != code || strings.TrimSpace(value) == "" {
			return errors.New("jurisdiction classifications require an uppercase ISO alpha-2 code and value")
		}
	}
	return nil
}

func ValidateClassificationScheme(scheme ClassificationScheme) error {
	if scheme.OrganisationID == "" || scheme.SchemeCode == "" || scheme.SchemeName == "" ||
		!jurisdictionCodePattern.MatchString(scheme.JurisdictionCode) ||
		!schemeCodePattern.MatchString(scheme.SchemeCode) ||
		len(scheme.SchemeName) > 160 ||
		len(scheme.ClassificationLevels) == 0 || len(scheme.ClassificationLevels) > 20 {
		return errors.New("organisation, scheme identity, jurisdiction, and 1-20 levels are required")
	}
	seen := map[string]bool{}
	for _, level := range scheme.ClassificationLevels {
		level = strings.TrimSpace(level)
		if level == "" || len(level) > 100 || seen[strings.ToLower(level)] {
			return errors.New("classification levels must be unique non-empty labels of at most 100 characters")
		}
		seen[strings.ToLower(level)] = true
	}
	for category, level := range scheme.CategoryMappings {
		if category == "" || !seen[strings.ToLower(strings.TrimSpace(level))] {
			return errors.New("category mappings must target a configured classification level")
		}
	}
	return nil
}
