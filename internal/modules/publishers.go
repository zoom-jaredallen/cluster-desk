package modules

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/projection"
	"clusterdesk.local/clusterdesk/sdk/marketplace"
	"crypto/ed25519"
	"errors"
	"slices"
)

// NewWithPublishers loads one immutable policy and optional mounted snapshots.
// A broken snapshot cannot disable the rest of the administration console.
func NewWithPublishers(dir, keyFile, policyFile, repos string) (*Registry, error) {
	b, err := smallFile(policyFile, marketplace.MaxBytes)
	if err != nil {
		return nil, err
	}
	store, err := marketplace.NewStore(b)
	if err != nil {
		return nil, err
	}
	var key ed25519.PublicKey
	if keyFile != "" {
		key, err = readPublicKey(keyFile)
		if err != nil {
			return nil, err
		}
		if store.Revoked(Fingerprint(key)) {
			return nil, errors.New("default viewer key revoked")
		}
	}
	r := &Registry{modules: builtins(), key: key, trust: store, policyDigest: digest(b)}
	if repos != "" {
		r.packages, err = catalog.Mounted(repos, store)
		if err != nil {
			r.registryError = "Snapshot unavailable. Check repository files, revision and publisher grants."
		}
	}
	return r.load(dir)
}
func (r *Registry) identity() string {
	if r.trust == nil {
		return Fingerprint(r.key)
	}
	return digest([]byte(r.policyDigest + ":" + Fingerprint(r.key)))
}
func (r *Registry) hasSigner() bool {
	if r.key != nil {
		return true
	}
	for _, a := range r.trust.Authorities() {
		if !a.Revoked && len(a.Viewers) > 0 {
			return true
		}
	}
	return false
}
func (r *Registry) parse(data []byte, sig string) (*viewerPackage, error) {
	if r.trust != nil {
		if len(data) > maxManifest {
			return nil, errors.New("manifest exceeds 64 KiB")
		}
		m, err := projection.Decode(data)
		if err != nil {
			return nil, err
		}
		scoped := false
		for _, a := range r.trust.Authorities() {
			if !slices.Contains(a.Viewers, m.Name) {
				continue
			}
			scoped = true
			if !a.Revoked && validSignature(a.Key, data, sig) {
				return parsePackage(a.Key, data, sig)
			}
		}
		if scoped || r.key == nil {
			return nil, errors.New("viewer signature does not match an active grant for this name")
		}
	}
	return parsePackage(r.key, data, sig)
}
func (r *Registry) publishers(inv *client.ExtensionInventory) {
	inv.PolicyDigest = r.policyDigest
	inv.RegistryError = r.registryError
	inv.Packages = r.packages
	for _, a := range r.trust.Authorities() {
		inv.Publishers = append(inv.Publishers, client.MarketPublisher{Publisher: a.Publisher, Repository: a.Repository, Fingerprint: a.Fingerprint, Kinds: a.Kinds, Viewers: append([]string{}, a.Viewers...), MinimumRevision: a.MinimumRevision, Revoked: a.Revoked})
	}
}
