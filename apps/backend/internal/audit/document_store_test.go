package audit

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

const (
	storageTenantID = "00000000-0000-4000-8000-000000000001"
	storageObjectID = "00000000-0000-4000-8000-000000000002"
	otherTenantID   = "00000000-0000-4000-8000-000000000003"
)

func TestEncryptedFileStoreEncryptsAndAuthenticatesTenantBoundDocuments(t *testing.T) {
	root := filepath.Join(t.TempDir(), "evidence")
	key := bytes.Repeat([]byte{0x42}, 32)
	store, err := NewEncryptedFileStore(root, key)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	plain := []byte("%PDF-1.7\nprivate evidence payload")
	if err = store.Put(context.Background(), storageTenantID, storageObjectID, plain); err != nil {
		t.Fatal(err)
	}
	path, err := store.objectPath(storageTenantID, storageObjectID)
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(encrypted, plain) {
		t.Fatal("document plaintext must not be stored on disk")
	}
	recovered, err := store.Get(context.Background(), storageTenantID, storageObjectID)
	if err != nil || !bytes.Equal(recovered, plain) {
		t.Fatalf("document round-trip failed: error=%v", err)
	}
	if _, err = store.Get(context.Background(), otherTenantID, storageObjectID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("cross-tenant lookup should not find object, got %v", err)
	}
	if err = store.Put(context.Background(), storageTenantID, storageObjectID, plain); !errors.Is(err, ErrStorage) {
		t.Fatalf("store must not overwrite an existing version, got %v", err)
	}
}

func TestEncryptedFileStoreRejectsTamperedAndInvalidObjects(t *testing.T) {
	store, err := NewEncryptedFileStore(t.TempDir(), bytes.Repeat([]byte{0x27}, 32))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.Put(context.Background(), storageTenantID, storageObjectID, []byte("evidence")); err != nil {
		t.Fatal(err)
	}
	path, err := store.objectPath(storageTenantID, storageObjectID)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Get(context.Background(), storageTenantID, storageObjectID); !errors.Is(err, ErrIntegrity) {
		t.Fatalf("tampered document must fail authentication, got %v", err)
	}
	if err = store.Put(context.Background(), storageTenantID, "not-a-uuid", []byte("x")); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid storage key must be rejected, got %v", err)
	}
}
