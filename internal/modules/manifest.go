package modules

import (
	"clusterdesk.local/clusterdesk/internal/projection"
	"crypto/ed25519"
	"errors"
	"fmt"
)

const (
	manifestV1   = "clusterdesk.local/v1"
	manifestV2   = "clusterdesk.local/v2"
	maxManifest  = 64 << 10
	maxSignature = 256
)

type manifest = projection.Manifest
type viewerPackage struct {
	manifest
	data           string
	signature      string
	digest, signer string
}

func (r *Registry) loadManifest(path string) (*viewerPackage, error) {
	data, err := smallFile(path, maxManifest)
	if err != nil {
		return nil, fmt.Errorf("read manifest (limit 64 KiB): %w", err)
	}
	var signature []byte
	if r.key != nil || r.trust != nil {
		signature, err = smallFile(path+".sig", maxSignature)
		if err != nil {
			return nil, fmt.Errorf("read detached signature: %w", err)
		}
	}
	return r.parse(data, string(signature))
}

// parsePackage is shared by startup and review. Errors describe how to correct
// the package without echoing user-controlled values or raw decoder messages.
func parsePackage(key ed25519.PublicKey, data []byte, signature string) (*viewerPackage, error) {
	if key != nil && !validSignature(key, data, signature) {
		return nil, errors.New("signature verification failed; sign the exact manifest bytes with the configured Ed25519 key")
	}
	m, err := projection.Decode(data)
	if err != nil {
		return nil, err
	}
	if m.APIVersion == manifestV2 && key == nil {
		return nil, errors.New("v2 viewers require a configured Ed25519 public key and detached signature")
	}
	return &viewerPackage{manifest: *m, data: string(data), signature: signature, signer: Fingerprint(key), digest: digest(data)}, nil
}

func CheckDraft(data []byte) error { return projection.CheckDraft(data) }
