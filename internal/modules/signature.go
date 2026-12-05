package modules

import (
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"io"
	"os"
	"strings"
)

func smallFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("expected a regular file within the package size limit")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("module file exceeds its size limit")
	}
	return data, err
}

func readPublicKey(path string) (ed25519.PublicKey, error) {
	data, err := smallFile(path, 4096)
	if err != nil {
		return nil, err
	}
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "PUBLIC KEY" || strings.TrimSpace(string(rest)) != "" {
		return nil, errors.New("expected one Ed25519 PEM public key")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	key, ok := pub.(ed25519.PublicKey)
	if !ok {
		return nil, errors.New("expected an Ed25519 public key")
	}
	return key, nil
}

// Fingerprint is the SHA-256 digest of the raw Ed25519 public key in
// lowercase hex. A missing key has no fingerprint.
func Fingerprint(key ed25519.PublicKey) string {
	if len(key) == 0 {
		return ""
	}
	return digest(key)
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func validSignature(key ed25519.PublicKey, data []byte, encoded string) bool {
	if len(encoded) > maxSignature {
		return false
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(encoded))
	return err == nil && ed25519.Verify(key, data, sig)
}
