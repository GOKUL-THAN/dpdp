package deletion

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"testing"
)

func TestValidateConnectorRequiresTenantScopeAndResourceAllowlist(t *testing.T) {
	input := ConnectorInput{
		OrganisationID:  "org",
		AssetID:         "asset",
		ConnectorCode:   "primary",
		Name:            "Primary database",
		Type:            PostgreSQL,
		SecretReference: "vault://database/primary",
	}
	if err := ValidateConnector(input); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("SQL connector without a tenant scope should be rejected, got %v", err)
	}

	input.Configuration = map[string]interface{}{
		"tenant_column": "tenant_id",
		"tenant_value":  "tenant-1",
		"allowed_tables": []interface{}{
			"public.records",
		},
	}
	if err := ValidateConnector(input); err != nil {
		t.Fatalf("scoped SQL connector should be valid: %v", err)
	}
	input.Configuration["nested"] = map[string]interface{}{"access_key": "must-not-be-here"}
	if err := ValidateConnector(input); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("nested credentials must be rejected, got %v", err)
	}
}

func TestProviderScopesRejectResourcesOutsideAllowlist(t *testing.T) {
	sqlConnector := Connector{Configuration: map[string]interface{}{
		"tenant_column": "tenant_id",
		"tenant_value":  "tenant-1",
		"allowed_tables": []interface{}{
			"public.allowed",
		},
	}}
	if err := validateSQLConnectorScope(sqlConnector, ResourceReference{
		Schema: "public", Table: "blocked", PrimaryKey: "id", RecordID: "record-1",
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("SQL table outside allowlist should be rejected, got %v", err)
	}

	mongoConnector := Connector{Configuration: map[string]interface{}{
		"tenant_field": "tenant_id",
		"tenant_value": "tenant-1",
		"allowed_collections": []interface{}{
			"app.allowed",
		},
	}}
	if err := validateMongoConnectorScope(mongoConnector, ResourceReference{
		Database: "app", Collection: "blocked", DocumentID: "record-1",
	}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("MongoDB collection outside allowlist should be rejected, got %v", err)
	}
}

func TestObjectPrefixRequiresDirectoryBoundary(t *testing.T) {
	if !withinPrefix("records/one", "records") {
		t.Fatal("configured prefix should cover its directory")
	}
	if withinPrefix("records-archive/one", "records") {
		t.Fatal("configured prefix must not cover similarly named sibling paths")
	}
}

type fakeS3Client struct {
	deletes int
}

func (c *fakeS3Client) DeleteObjectVersion(context.Context, string, string, string) error {
	c.deletes++
	return nil
}

func (c *fakeS3Client) ObjectVersionExists(context.Context, string, string, string) (bool, error) {
	return true, nil
}

func TestS3AdapterRejectsOutOfScopeBucketBeforeDelete(t *testing.T) {
	client := &fakeS3Client{}
	adapter := &S3Adapter{Client: client}
	connector := Connector{Active: true, Type: AWSS3, Configuration: map[string]interface{}{
		"bucket":     "example-bucket",
		"key_prefix": "records/",
	}}
	_, err := adapter.Delete(context.Background(), connector, ResourceReference{
		Bucket: "other-bucket", Key: "records/one", VersionID: "v1",
	}, "idempotency-key")
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("out-of-scope bucket should be rejected, got %v", err)
	}
	if client.deletes != 0 {
		t.Fatal("provider client must not be called for an out-of-scope bucket")
	}
	_, err = adapter.Delete(context.Background(), connector, ResourceReference{
		Bucket: "example-bucket", Key: "records-archive/one", VersionID: "v1",
	}, "idempotency-key")
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("out-of-scope key prefix should be rejected, got %v", err)
	}
	if client.deletes != 0 {
		t.Fatal("provider client must not be called for an out-of-scope key")
	}
}

type fakeMongoClient struct {
	deletes     int
	tenantField string
	tenantValue string
}

func (c *fakeMongoClient) DeleteOne(_ context.Context, _, _, _, tenantField, tenantValue string) (bool, error) {
	c.deletes++
	c.tenantField = tenantField
	c.tenantValue = tenantValue
	return true, nil
}

func (c *fakeMongoClient) Exists(context.Context, string, string, string, string, string) (bool, error) {
	return false, nil
}

func TestMongoDeleteAlwaysIncludesConfiguredTenantPartition(t *testing.T) {
	client := &fakeMongoClient{}
	adapter := &MongoAdapter{Client: client}
	connector := Connector{Active: true, Type: MongoDB, Configuration: map[string]interface{}{
		"tenant_field": "tenant_id",
		"tenant_value": "external-tenant-7",
		"allowed_collections": []interface{}{
			"app.records",
		},
	}}
	_, err := adapter.Delete(context.Background(), connector, ResourceReference{
		Database: "app", Collection: "records", DocumentID: "external-record-21",
	}, "idempotency-key")
	if err != nil {
		t.Fatalf("scoped MongoDB deletion should be accepted: %v", err)
	}
	if client.deletes != 1 || client.tenantField != "tenant_id" || client.tenantValue != "external-tenant-7" {
		t.Fatalf("MongoDB adapter omitted tenant scope: %+v", client)
	}
}

func TestEd25519CertificateSignerProducesVerifiableSignature(t *testing.T) {
	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := NewEd25519Signer("test-key", privateKey)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("certificate hash")
	signerID, encodedSignature, err := signer.Sign(payload)
	if err != nil {
		t.Fatal(err)
	}
	signature, err := base64.RawURLEncoding.DecodeString(string(encodedSignature))
	if err != nil {
		t.Fatal(err)
	}
	if signerID != "test-key" || !ed25519.Verify(publicKey, payload, signature) {
		t.Fatal("certificate signature is not verifiable")
	}
}
