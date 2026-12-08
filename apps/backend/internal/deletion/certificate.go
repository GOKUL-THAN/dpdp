package deletion

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"
)

type Ed25519Signer struct {
	ID         string
	PrivateKey ed25519.PrivateKey
}

func NewEd25519Signer(id string, privateKey ed25519.PrivateKey) (*Ed25519Signer, error) {
	if strings.TrimSpace(id) == "" || len(privateKey) != ed25519.PrivateKeySize {
		return nil, errors.New("certificate signer ID and valid Ed25519 private key are required")
	}
	return &Ed25519Signer{ID: id, PrivateKey: append(ed25519.PrivateKey(nil), privateKey...)}, nil
}

func (s *Ed25519Signer) Sign(payload []byte) (string, []byte, error) {
	if s == nil || len(s.PrivateKey) != ed25519.PrivateKeySize || strings.TrimSpace(s.ID) == "" {
		return "", nil, errors.New("deletion certificate signer is not configured")
	}
	signature := ed25519.Sign(s.PrivateKey, payload)
	return s.ID, []byte(base64.RawURLEncoding.EncodeToString(signature)), nil
}
