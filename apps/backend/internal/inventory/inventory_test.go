package inventory

import (
	"os"
	"strings"
	"testing"
)

func TestValidateAsset(t *testing.T) {
	tests := []struct {
		name    string
		asset   Asset
		wantErr bool
	}{
		{
			name: "valid manual asset",
			asset: Asset{
				OrganisationID:    "org-1",
				Name:              "Customer records",
				SourceSystem:      "crm",
				JurisdictionCodes: []string{"IN", "GB"},
			},
		},
		{
			name: "missing source",
			asset: Asset{
				OrganisationID: "org-1",
				Name:           "Customer records",
			},
			wantErr: true,
		},
		{
			name: "unsupported sensitivity",
			asset: Asset{
				OrganisationID: "org-1",
				Name:           "Customer records",
				SourceSystem:   "crm",
				Sensitivity:    "secret",
			},
			wantErr: true,
		},
		{
			name: "invalid jurisdiction code",
			asset: Asset{
				OrganisationID:    "org-1",
				Name:              "Customer records",
				SourceSystem:      "crm",
				JurisdictionCodes: []string{"India"},
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateAsset(test.asset)
			if (err != nil) != test.wantErr {
				t.Fatalf("ValidateAsset() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestValidateClassification(t *testing.T) {
	tests := []struct {
		name    string
		change  ClassificationChange
		wantErr bool
	}{
		{
			name: "valid classification",
			change: ClassificationChange{
				Sensitivity:                 "sensitive",
				JurisdictionClassifications: map[string]string{"IN": "organisation-defined-high"},
				Source:                      "manual_review",
			},
		},
		{
			name: "source required",
			change: ClassificationChange{
				Sensitivity: "personal",
			},
			wantErr: true,
		},
		{
			name: "invalid jurisdiction label",
			change: ClassificationChange{
				Sensitivity:                 "personal",
				JurisdictionClassifications: map[string]string{"IN": ""},
				Source:                      "manual_review",
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateClassification(test.change)
			if (err != nil) != test.wantErr {
				t.Fatalf("ValidateClassification() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestValidateClassificationScheme(t *testing.T) {
	tests := []struct {
		name    string
		scheme  ClassificationScheme
		wantErr bool
	}{
		{
			name: "valid organisation-defined scheme",
			scheme: ClassificationScheme{
				OrganisationID:       "org-1",
				JurisdictionCode:     "IN",
				SchemeCode:           "privacy-tier",
				SchemeName:           "Privacy tiers",
				ClassificationLevels: []string{"standard", "restricted"},
				CategoryMappings:     map[string]string{"health": "restricted"},
			},
		},
		{
			name: "mapping must reference a defined level",
			scheme: ClassificationScheme{
				OrganisationID:       "org-1",
				JurisdictionCode:     "IN",
				SchemeCode:           "privacy-tier",
				SchemeName:           "Privacy tiers",
				ClassificationLevels: []string{"standard"},
				CategoryMappings:     map[string]string{"health": "unknown"},
			},
			wantErr: true,
		},
		{
			name: "jurisdiction code must be uppercase alpha two",
			scheme: ClassificationScheme{
				OrganisationID:       "org-1",
				JurisdictionCode:     "India",
				SchemeCode:           "privacy-tier",
				SchemeName:           "Privacy tiers",
				ClassificationLevels: []string{"standard"},
			},
			wantErr: true,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := ValidateClassificationScheme(test.scheme)
			if (err != nil) != test.wantErr {
				t.Fatalf("ValidateClassificationScheme() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestInventoryMigrationEnforcesTenantIsolation(t *testing.T) {
	migration, err := os.ReadFile("../../migrations/000006_data_inventory.up.sql")
	if err != nil {
		t.Fatal(err)
	}
	sql := string(migration)
	for _, policy := range []struct {
		table string
		name  string
	}{
		{table: "data_inventory_assets", name: "tenant_isolation_inventory_assets"},
		{table: "data_asset_classification_history", name: "tenant_isolation_classification_history"},
		{table: "data_asset_lineage", name: "tenant_isolation_asset_lineage"},
		{table: "data_discovery_integrations", name: "tenant_isolation_discovery_integrations"},
		{table: "data_discovery_runs", name: "tenant_isolation_discovery_runs"},
		{table: "tenant_classification_schemes", name: "tenant_isolation_classification_schemes"},
	} {
		if !strings.Contains(sql, "ALTER TABLE "+policy.table+" FORCE ROW LEVEL SECURITY") ||
			!strings.Contains(sql, "CREATE POLICY "+policy.name) {
			t.Errorf("%s is missing forced row-level security or its tenant policy", policy.table)
		}
	}
	if !strings.Contains(sql, "FOREIGN KEY (tenant_id, organisation_id, from_asset_id)") ||
		!strings.Contains(sql, "FOREIGN KEY (tenant_id, organisation_id, to_asset_id)") {
		t.Fatal("lineage endpoints must be constrained to the same tenant and organisation")
	}
}
