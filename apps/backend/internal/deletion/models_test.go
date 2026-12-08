package deletion

import (
	"errors"
	"testing"
)

func TestValidateResourceForLifecycleAllowsConnectorSpecificIdentifiers(t *testing.T) {
	tests := []struct {
		name      string
		connector ConnectorType
		reference ResourceReference
		wantErr   bool
	}{
		{
			name:      "postgresql",
			connector: PostgreSQL,
			reference: ResourceReference{Schema: "public", Table: "records", PrimaryKey: "id", RecordID: "pg-row-88"},
		},
		{
			name:      "mysql",
			connector: MySQL,
			reference: ResourceReference{Schema: "app", Table: "records", PrimaryKey: "id", RecordID: "mysql-row-19"},
		},
		{
			name:      "mongodb",
			connector: MongoDB,
			reference: ResourceReference{Database: "app", Collection: "records", DocumentID: "mongo-doc-7"},
		},
		{
			name:      "aws_s3",
			connector: AWSS3,
			reference: ResourceReference{Bucket: "example-bucket", Key: "objects/record-1.json", VersionID: "version-1"},
		},
		{
			name:      "azure_blob",
			connector: AzureBlob,
			reference: ResourceReference{Container: "records", BlobName: "objects/record-1.json", VersionID: "version-1"},
		},
		{
			name:      "custom",
			connector: Custom,
			reference: ResourceReference{ProviderData: map[string]interface{}{"record_reference": "custom-id-1"}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := ValidateResourceForLifecycle(test.connector, test.reference, "lifecycle-record-1"); err != nil {
				t.Fatalf("connector-specific target should be valid for a lifecycle record: %v", err)
			}
			err := ValidateResourceForLifecycle(test.connector, test.reference, "")
			if !errors.Is(err, ErrInvalidInput) {
				t.Fatalf("target without lifecycle correlation should be rejected, got %v", err)
			}
		})
	}
}

func TestValidateResourceForLifecycleRequiresCustomConnectorRecordReference(t *testing.T) {
	err := ValidateResourceForLifecycle(Custom, ResourceReference{
		ProviderData: map[string]interface{}{"opaque_id": "record-1"},
	}, "record-1")
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("custom target without record_reference should be rejected, got %v", err)
	}
}

func TestValidateResourceRejectsNestedCredentials(t *testing.T) {
	err := ValidateResource(ResourceReference{
		ProviderData: map[string]interface{}{
			"record_reference": "custom-record",
			"metadata": map[string]interface{}{
				"access_token": "must-not-be-persisted",
			},
		},
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("nested credentials in custom provider data must be rejected, got %v", err)
	}
}

func TestValidateRequestAllowsDistinctResourcesOnSameConnector(t *testing.T) {
	input := RequestInput{
		OrganisationID: "organisation-1",
		LifecycleID:    "lifecycle-1",
		Reason:         "Approved retention expiry",
		Targets: []TargetInput{
			{
				ConnectorID:        "connector-1",
				LifecycleReference: "record-1",
				ResourceReference:  ResourceReference{Schema: "public", Table: "records", PrimaryKey: "id", RecordID: "database-record-1"},
			},
			{
				ConnectorID:        "connector-1",
				LifecycleReference: "record-1",
				ResourceReference:  ResourceReference{Schema: "public", Table: "archive", PrimaryKey: "id", RecordID: "archive-row-1"},
			},
		},
	}
	if err := ValidateRequest(input); err != nil {
		t.Fatalf("distinct target resources on one connector should be allowed: %v", err)
	}
}

func TestValidateRequestRejectsDuplicateTarget(t *testing.T) {
	target := TargetInput{
		ConnectorID:        "connector-1",
		LifecycleReference: "record-1",
		ResourceReference:  ResourceReference{Schema: "public", Table: "records", PrimaryKey: "id", RecordID: "record-1"},
	}
	input := RequestInput{
		OrganisationID: "organisation-1",
		LifecycleID:    "lifecycle-1",
		Reason:         "Approved retention expiry",
		Targets:        []TargetInput{target, target},
	}
	if err := ValidateRequest(input); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("duplicate target should be rejected, got %v", err)
	}
}

func TestDeletionOperatorMustBeIndependent(t *testing.T) {
	tests := []struct {
		name      string
		operator  string
		requester string
		reviewer  string
		want      bool
	}{
		{name: "independent operator", operator: "operator", requester: "requester", reviewer: "reviewer", want: true},
		{name: "requester cannot execute", operator: "requester", requester: "requester", reviewer: "reviewer"},
		{name: "reviewer cannot execute", operator: "reviewer", requester: "requester", reviewer: "reviewer"},
		{name: "blank operator", requester: "requester", reviewer: "reviewer"},
		{name: "trimmed identity", operator: " requester ", requester: "requester", reviewer: "reviewer"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := independentDeletionOperator(test.operator, test.requester, test.reviewer); got != test.want {
				t.Fatalf("independentDeletionOperator() = %t, want %t", got, test.want)
			}
		})
	}
}
