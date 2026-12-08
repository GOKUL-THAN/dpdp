package audit

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

const (
	documentFormatVersion = byte(1)
	documentNonceSize     = 12
)

type EncryptedFileStore struct {
	root      string
	rootFS    *os.Root
	masterKey []byte
}

func NewEncryptedFileStore(root string, masterKey []byte) (*EncryptedFileStore, error) {
	if !filepath.IsAbs(root) || len(masterKey) != 32 {
		return nil, ErrInvalidInput
	}
	root = filepath.Clean(root)
	if err := os.MkdirAll(root, 0700); err != nil {
		return nil, fmt.Errorf("%w: create document root: %v", ErrStorage, err)
	}
	rootFS, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("%w: open document root: %v", ErrStorage, err)
	}
	// #nosec G302 -- directory execute permission is required for traversal; permissions remain owner-only.
	if err := os.Chmod(root, 0700); err != nil {
		_ = rootFS.Close()
		return nil, fmt.Errorf("%w: secure document root: %v", ErrStorage, err)
	}
	return &EncryptedFileStore{root: root, rootFS: rootFS, masterKey: append([]byte(nil), masterKey...)}, nil
}

func (s *EncryptedFileStore) Close() error {
	return s.rootFS.Close()
}

func (s *EncryptedFileStore) Put(ctx context.Context, tenantID, storageKey string, plaintext []byte) error {
	if !ValidID(tenantID) || !ValidID(storageKey) || len(plaintext) == 0 ||
		len(plaintext) > MaxAttachmentSize {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	block, err := aes.NewCipher(s.tenantKey(tenantID))
	if err != nil {
		return fmt.Errorf("%w: initialize encryption: %v", ErrStorage, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return fmt.Errorf("%w: initialize authenticated encryption: %v", ErrStorage, err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return fmt.Errorf("%w: generate document nonce: %v", ErrStorage, err)
	}
	ciphertext := gcm.Seal(nil, nonce, plaintext, []byte(tenantID+"\x00"+storageKey))
	encoded := make([]byte, 1, 1+len(nonce)+len(ciphertext))
	encoded[0] = documentFormatVersion
	encoded = append(encoded, nonce...)
	encoded = append(encoded, ciphertext...)

	path, err := s.objectName(tenantID, storageKey)
	if err != nil {
		return err
	}
	if err = s.rootFS.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("%w: create document tenant directory: %v", ErrStorage, err)
	}
	// #nosec G302 -- directory execute permission is required for traversal; permissions remain owner-only.
	if err = s.rootFS.Chmod(filepath.Dir(path), 0700); err != nil {
		return fmt.Errorf("%w: secure document tenant directory: %v", ErrStorage, err)
	}
	file, err := s.rootFS.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("%w: create encrypted attachment: %v", ErrStorage, err)
	}
	writeErr := writeAll(file, encoded)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr != nil {
		_ = os.Remove(path)
		return fmt.Errorf("%w: persist encrypted attachment: %v", ErrStorage, writeErr)
	}
	if err = ctx.Err(); err != nil {
		_ = s.rootFS.Remove(path)
		return err
	}
	return nil
}

func (s *EncryptedFileStore) Get(ctx context.Context, tenantID, storageKey string) ([]byte, error) {
	if !ValidID(tenantID) || !ValidID(storageKey) {
		return nil, ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	path, err := s.objectName(tenantID, storageKey)
	if err != nil {
		return nil, err
	}
	file, err := s.rootFS.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("%w: open encrypted attachment: %v", ErrStorage, err)
	}
	defer file.Close()
	encoded, err := io.ReadAll(io.LimitReader(file, MaxAttachmentSize+1+documentNonceSize+16+1))
	if err != nil {
		return nil, fmt.Errorf("%w: read encrypted attachment: %v", ErrStorage, err)
	}
	if len(encoded) < 1+documentNonceSize+16 || len(encoded) > MaxAttachmentSize+1+documentNonceSize+16 ||
		encoded[0] != documentFormatVersion {
		return nil, ErrIntegrity
	}
	block, err := aes.NewCipher(s.tenantKey(tenantID))
	if err != nil {
		return nil, fmt.Errorf("%w: initialize decryption: %v", ErrStorage, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("%w: initialize authenticated decryption: %v", ErrStorage, err)
	}
	plaintext, err := gcm.Open(nil, encoded[1:1+gcm.NonceSize()],
		encoded[1+gcm.NonceSize():], []byte(tenantID+"\x00"+storageKey))
	if err != nil {
		return nil, ErrIntegrity
	}
	if len(plaintext) == 0 || len(plaintext) > MaxAttachmentSize {
		return nil, ErrIntegrity
	}
	return plaintext, nil
}

func (s *EncryptedFileStore) Delete(ctx context.Context, tenantID, storageKey string) error {
	if !ValidID(tenantID) || !ValidID(storageKey) {
		return ErrInvalidInput
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path, err := s.objectName(tenantID, storageKey)
	if err != nil {
		return err
	}
	err = s.rootFS.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("%w: remove uncommitted attachment: %v", ErrStorage, err)
	}
	return nil
}

func (s *EncryptedFileStore) tenantKey(tenantID string) []byte {
	mac := hmac.New(sha256.New, s.masterKey)
	_, _ = mac.Write([]byte("audit-document-encryption-v1\x00" + tenantID))
	return mac.Sum(nil)
}

func (s *EncryptedFileStore) objectPath(tenantID, storageKey string) (string, error) {
	name, err := s.objectName(tenantID, storageKey)
	if err != nil {
		return "", err
	}
	return filepath.Join(s.root, name), nil
}

func (s *EncryptedFileStore) objectName(tenantID, storageKey string) (string, error) {
	if !ValidID(tenantID) || !ValidID(storageKey) {
		return "", ErrInvalidInput
	}
	tenantDigest := sha256.Sum256([]byte(tenantID))
	return filepath.Join(hex.EncodeToString(tenantDigest[:]), storageKey+".enc"), nil
}

func writeAll(writer io.Writer, value []byte) error {
	for len(value) != 0 {
		written, err := writer.Write(value)
		if err != nil {
			return err
		}
		if written == 0 {
			return io.ErrShortWrite
		}
		value = value[written:]
	}
	return nil
}

var _ DocumentStorage = (*EncryptedFileStore)(nil)
