package viewer

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"strings"

	"crypto/sha256"
	"encoding/hex"
)

func keyBytes(data []byte, label string) ([]byte, error) {
	data = bytes.TrimSpace(data)
	if len(data) <= 4096 && bytes.HasPrefix(data, []byte("-----BEGIN "+label+"-----")) && bytes.Count(data, []byte("-----BEGIN ")) == 1 {
		block, rest := pem.Decode(data)
		if block != nil && block.Type == label && len(block.Headers) == 0 && len(bytes.TrimSpace(rest)) == 0 {
			return block.Bytes, nil
		}
	}
	return nil, errors.New("expected one Ed25519 PEM key")
}

// ParsePrivateKey reads a single unencrypted PKCS#8 Ed25519 PEM key.
// Keep this key outside the viewer directory and the Cluster Desk server.
func ParsePrivateKey(data []byte) (ed25519.PrivateKey, error) {
	der, err := keyBytes(data, "PRIVATE KEY")
	if err != nil {
		return nil, err
	}
	value, err := x509.ParsePKCS8PrivateKey(der)
	key, ok := value.(ed25519.PrivateKey)
	if err != nil || !ok {
		return nil, errors.New("expected an Ed25519 PKCS#8 private key")
	}
	return key, nil
}

// ParsePublicKey reads an Ed25519 PKIX public key from a trusted PEM file.
func ParsePublicKey(data []byte) (ed25519.PublicKey, error) {
	der, err := keyBytes(data, "PUBLIC KEY")
	if err != nil {
		return nil, err
	}
	value, err := x509.ParsePKIXPublicKey(der)
	key, ok := value.(ed25519.PublicKey)
	if err != nil || !ok {
		return nil, errors.New("expected an Ed25519 PKIX public key")
	}
	return key, nil
}

// Fingerprint returns the host's SHA-256 fingerprint of a raw public key.
func Fingerprint(key ed25519.PublicKey) string {
	if len(key) == 0 {
		return ""
	}
	d := sha256.Sum256(key)
	return hex.EncodeToString(d[:])
}

// Sign validates a v2 manifest and signs its exact bytes. The return value
// is ready to write as the detached app.json.sig file.
func Sign(data []byte, key ed25519.PrivateKey) (string, error) {
	if err := Check(data); err != nil {
		return "", err
	}
	if len(key) != ed25519.PrivateKeySize || !key.Equal(ed25519.NewKeyFromSeed(key.Seed())) {
		return "", errors.New("expected a complete Ed25519 private key")
	}
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, data)), nil
}

// Verify checks the exact bytes and the v2 contract against a separately
// trusted key. A valid signature conveys no cluster permissions.
func Verify(data []byte, signature string, key ed25519.PublicKey) error {
	if len(key) != ed25519.PublicKeySize || len(signature) > 256 || len(data) > 64<<10 {
		return errors.New("invalid public key, signature or manifest size")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(signature))
	if err != nil || !ed25519.Verify(key, data, raw) {
		return errors.New("signature verification failed")
	}
	return Check(data)
}
