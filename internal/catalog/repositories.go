package catalog

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/sdk/marketplace"
	"clusterdesk.local/clusterdesk/sdk/viewer"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
)

// Repository adapters emit inventory only. Catalog metadata never selects an
// executable controller plan, grants RBAC or changes viewer trust.
type Repository interface {
	Packages() ([]client.MarketPackage, error)
}
type Bundled struct{}

// The verified release inputs are immutable for the lifetime of the process.
var staticPackages = sync.OnceValues(buildPackages)

func (Bundled) Packages() ([]client.MarketPackage, error) { return staticPackages() }
func buildPackages() ([]client.MarketPackage, error) {
	idx, err := currentIndex()
	if err != nil {
		return nil, err
	}
	raw, err := bundled.ReadFile("curated/public.key")
	if err != nil {
		return nil, err
	}
	key, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, err
	}
	out := []client.MarketPackage{}
	for _, e := range idx.inventory {
		arch := []string{}
		if len(e.Images) > 0 {
			arch = e.Images[0].Architectures
		}
		out = append(out, client.MarketPackage{Id: e.ID, Title: e.Name, Version: strings.TrimPrefix(e.Version, "v"), Publisher: e.Publisher, Repository: "controllers", Kind: "infrastructure", Source: "Bundled", Signer: marketplace.Fingerprint(key), Digest: e.ArtifactDigest, Artifact: e.ArtifactURL, Architectures: arch, Dependencies: []string{}, Permissions: []string{}})
	}
	offers, err := verifiedOffers()
	if err != nil {
		return nil, err
	}
	for _, o := range offers {
		d, err := viewer.Inspect([]byte(o.Manifest))
		if err != nil {
			return nil, err
		}
		perms := []string{}
		for _, r := range d.Requirements {
			perms = append(perms, r.Verb+":"+r.Group+"/"+r.Version+"/"+r.Resource)
		}
		out = append(out, client.MarketPackage{Id: o.Name, Title: o.Name, Version: o.Version, Publisher: "Cluster Desk", Repository: "viewers", Kind: "viewer", Source: "Bundled", Signer: o.Signer, Digest: "sha256:" + d.SHA256, Artifact: "Embedded viewer", Architectures: []string{"amd64", "arm64"}, Dependencies: []string{}, Permissions: perms})
	}
	return out, nil
}

var ErrNoSnapshots = errors.New("no signed repository snapshots")

type Directory struct {
	FS    fs.FS
	Trust *marketplace.Store
}

func (d Directory) Packages() ([]client.MarketPackage, error) {
	entries, err := fs.ReadDir(d.FS, ".")
	if err != nil {
		return nil, err
	}
	var rows []client.MarketPackage
	count := 0
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		count++
		if count > 32 {
			return nil, errors.New("too many repository snapshots")
		}
		b, err := readLimited(d.FS, e.Name(), marketplace.MaxBytes)
		if err != nil {
			return nil, err
		}
		sig, err := readLimited(d.FS, e.Name()+".sig", 256)
		if err != nil {
			return nil, err
		}
		x, fp, err := d.Trust.Verify(b, string(sig))
		if err != nil {
			return nil, fmt.Errorf("verify repository: %w", err)
		}
		if e.Name() != x.Repository+".json" || len(rows)+len(x.Packages) > 512 {
			return nil, errors.New("invalid repository filename or inventory limit exceeded")
		}
		for _, p := range x.Packages {
			rows = append(rows, client.MarketPackage{Id: p.ID, Title: p.Title, Version: p.Version, Publisher: x.Publisher, Repository: x.Repository, Revision: x.Revision, Kind: p.Kind, Source: "Snapshot", Signer: fp, Digest: p.Digest, Artifact: p.Artifact, Architectures: p.Architectures, Dependencies: p.Dependencies, Permissions: p.Permissions, MinHost: p.MinHost, MemoryMiB: p.MemoryMiB, CPUM: p.CPUm})
		}
	}
	if count == 0 {
		return nil, ErrNoSnapshots
	}
	return rows, nil
}
func Mounted(dir string, trust *marketplace.Store) ([]client.MarketPackage, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return (Directory{root.FS(), trust}).Packages()
}
