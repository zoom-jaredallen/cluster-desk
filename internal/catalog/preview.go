package catalog

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"io"
	"io/fs"
	"k8s.io/apimachinery/pkg/util/version"
	"log"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/sdk/marketplace"
)

const previewFormat = "clusterdesk/preview-v1"
const previewLimit = 32 << 20

//go:embed preview.pub
var previewPublic string

type envelope struct {
	Payload   []byte `json:"payload"`
	Signature []byte `json:"signature"`
}
type profilePins struct {
	Archive string `json:"archive"`
	Render  string `json:"render"`
	Values  string `json:"values"`
	Proof   string `json:"proof"`
}
type previewBody struct {
	Format   string                 `json:"format"`
	Revision int                    `json:"revision"`
	Files    snapshotFiles          `json:"files"`
	Profiles map[string]profilePins `json:"profiles"`
}

// No registry paths are extracted onto the host.
type snapshotFiles map[string][]byte
type snapshotFile struct{ *bytes.Reader }

func (snapshotFile) Close() error               { return nil }
func (snapshotFile) Stat() (fs.FileInfo, error) { return nil, fs.ErrInvalid }
func (f snapshotFiles) Open(name string) (fs.File, error) {
	b, ok := f[name]
	if !ok {
		return nil, fs.ErrNotExist
	}
	return snapshotFile{bytes.NewReader(b)}, nil
}

type combinedFiles struct {
	preview snapshotFiles
	local   fs.FS
}

func (f combinedFiles) Open(name string) (fs.File, error) {
	if _, ok := f.preview[name]; ok || f.local == nil {
		return f.preview.Open(name)
	}
	return f.local.Open(name)
}

// A feed is installed before serving. Discovery.refresh serializes publication
// and local trust changes. Readers always see one immutable directory.
type previewFeed struct {
	local        *Discovery
	current      *directoryState
	host         *Discovery
	key          ed25519.PublicKey
	path, digest string
	size         int64
	body         previewBody
	source       *source
}

func (d *Discovery) previewFeed(path string, key ed25519.PublicKey) *previewFeed {
	local := NewDiscovery(nil)
	local.mount, local.policy = d.mount, d.policy
	local.state, local.floors, local.roots = d.current(), d.floors, d.roots
	f := &previewFeed{host: d, key: key, path: path, local: local, current: local.state}
	d.feed = f
	if path != "" {
		if b, err := readLimited(os.DirFS(filepath.Dir(path)), filepath.Base(path), previewLimit); err == nil {
			if err = f.update(context.Background(), b, false); err != nil {
				log.Print("Marketplace Preview cache rejected")
			}
		}
	}
	return f
}

func (d *Discovery) SubscribePreview(ctx context.Context, path string) {
	key, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(previewPublic))
	if err != nil || len(key) != ed25519.PublicKeySize {
		panic("bad embedded Preview key")
	}
	feed := d.previewFeed(path, key)
	go func() {
		for ctx.Err() == nil {
			check, cancel := context.WithTimeout(ctx, 90*time.Second)
			err := feed.syncPreview(check, registryRead)
			cancel()
			if err != nil {
				log.Printf("Marketplace Preview refresh failed, retaining verified catalog: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(6 * time.Hour):
			}
		}
	}()
}

func (f *previewFeed) syncPreview(ctx context.Context, read registryReader) error {
	data, err := previewLayer(ctx, read, f.available)
	if err != nil || data == nil {
		return err
	}
	return f.accept(ctx, data)
}

// An unchanged manifest alone is insufficient. Check both the accepted
// in-memory layer and, when configured, the restart copy. Stream the digest
// without retaining a second catalog or holding the publication lock.
func (f *previewFeed) available(digest string, size int64) bool {
	f.host.refresh.Lock()
	verified := f.source != nil && f.digest == digest && f.size == size
	f.host.refresh.Unlock()
	if !verified || f.path == "" {
		return verified
	}
	info, err := os.Lstat(f.path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return false
	}
	file, err := os.Open(f.path)
	if err != nil {
		return false
	}
	defer file.Close()
	sum := sha256.New()
	n, err := io.Copy(sum, io.LimitReader(file, size+1))
	return err == nil && n == size && fmt.Sprintf("sha256:%x", sum.Sum(nil)) == digest
}

func (f *previewFeed) accept(ctx context.Context, data []byte) error {
	return f.update(ctx, data, true)
}
func (f *previewFeed) update(ctx context.Context, data []byte, persist bool) error {
	f.host.refresh.Lock()
	defer f.host.refresh.Unlock()
	if len(data) > previewLimit {
		return ErrSource
	}
	digest := hash(data)
	if digest == f.digest {
		// syncPreview fetched this verified layer again to repair the restart copy.
		if persist && f.path != "" {
			return savePreview(f.path, data)
		}
		return nil
	}
	var e envelope
	var b previewBody
	if parseDiscovery(data, &e) != nil || !ed25519.Verify(f.key, e.Payload, e.Signature) || parseDiscovery(e.Payload, &b) != nil || b.Format != previewFormat || b.Revision <= f.body.Revision {
		return ErrSource
	}
	auth := marketplace.Authority{Grant: marketplace.Grant{Publisher: "cluster-desk", Repository: "preview", MinimumRevision: 1, Kinds: []string{"application"}}, Key: f.key, Fingerprint: marketplace.Fingerprint(f.key)}
	src, err := NewDiscovery(nil).stage(ctx, b.Files, "preview", []marketplace.Authority{auth}, nil)
	if err != nil || src.root.Revision != b.Revision || src.presentationHash == "" {
		return ErrSource
	}
	state := &directoryState{sources: map[string]*source{"preview": src}, files: b.Files}
	checked := 0
	for _, row := range src.rows {
		if row.Description == "" || row.Website == "" {
			return ErrSource
		}
		for _, pin := range src.history[row.Id] {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			k := ApplicationIdentity{row.Publisher, row.Repository, row.Id, pin.Version, pin.Digest}
			r, err := k.resolve(state)
			if err != nil {
				return err
			}
			pkg, err := readApplication(state, k, r)
			if err != nil {
				return err
			}
			if p, ok := b.Profiles[pin.Digest]; ok {
				if row.Blocked != "" || p.Archive != pkg.Lock.ArchiveDigest || !sumID.MatchString(p.Proof) {
					return ErrSource
				}
				for ref, limit := range map[string]int{p.Archive: 512 << 10, p.Render: 4 << 20, p.Values: 256 << 10} {
					payload := b.Files[blob(ref)]
					if len(payload) == 0 || len(payload) > limit || hash(payload) != ref {
						return ErrSource
					}
				}
				checked++
			}
		}
	}
	if checked != len(b.Profiles) {
		return ErrSource
	}
	if persist && f.path != "" {
		if err := savePreview(f.path, data); err != nil {
			return err
		}
	}
	f.source, f.body, f.digest, f.size = src, b, digest, int64(len(data))
	f.merge(f.local.current())
	log.Printf("Marketplace Preview revision %d verified (%d apps, %d qualified profiles)", b.Revision, len(src.rows), checked)
	return nil
}

func savePreview(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".preview-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Sync()
	}
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func (f *previewFeed) refreshLocal(ctx context.Context) error {
	f.host.refresh.Lock()
	defer f.host.refresh.Unlock()
	err := f.local.Refresh(ctx, f.local.mount, f.local.policy)
	if now := f.local.current(); now != f.current {
		f.merge(now)
	}
	return err
}

// The lab mirror is only a source of exact local qualifications and icons.
// A withdrawn app cannot reappear through an older lab mount.
func (f *previewFeed) merge(local *directoryState) {
	f.current = local
	next := &directoryState{files: combinedFiles{f.body.Files, local.files}, sources: maps.Clone(local.sources), warnings: slices.Clone(local.warnings)}
	if f.source != nil {
		central := *f.source
		central.rows = slices.Clone(central.rows)
		next.sources["preview"] = &central
		body := f.body
		next.preview = &body
		next.baseline = local
		if lab := local.sources["lab"]; lab != nil && lab.root.Publisher == "cluster-desk-lab" {
			mirror := *lab
			mirror.rows = nil
			mirror.history = map[string][]client.ApplicationVersion{}
			byID := map[string]client.ApplicationSummary{}
			for _, r := range lab.rows {
				byID[r.Id] = r
			}
			for i, r := range central.rows {
				old, ok := byID[r.Id]
				if !ok {
					continue
				}
				// Keep the publisher's reviewed artwork on both rows. Older
				// feeds may rely on a locally approved icon.
				if r.IconDigest == "" {
					central.rows[i].IconDigest = old.IconDigest
				} else {
					old.IconDigest = r.IconDigest
				}
				if r.Blocked == "" {
					central.rows[i].Blocked = old.Blocked
				}
				if r.Blocked != "" || old.Digest != r.Digest || old.Version != r.Version {
					continue
				}
				old.Description, old.Website, old.Tags = r.Description, r.Website, r.Tags
				mirror.rows = append(mirror.rows, old)
				mirror.history[r.Id] = central.history[r.Id][:1]
			}
			next.sources["lab"] = &mirror
		}
		if len(local.sources) == 0 && f.local.mount == nil {
			next.warnings = []string{}
		}
	}
	f.host.replace(next)
}

// Equivalent carries verified artifacts for a newer chart. The mounted
// qualification remains necessary and is rechecked by the installation path.
type Equivalent struct {
	Pin                                            client.ApplicationPin
	Source                                         ApplicationSource
	BaseArchive, Values, OldLabel, NewLabel, Proof string
	Archive, Render                                []byte
}

func (s *directoryState) equivalent(k ApplicationIdentity, pkg VerifiedApplication) *Equivalent {
	if s.preview == nil || k.Repository != "preview" || s.baseline == nil {
		return nil
	}
	profile, ok := s.preview.Profiles[k.Digest]
	if !ok {
		return nil
	}
	lab := s.baseline.sources["lab"]
	if lab == nil || lab.root.Publisher != "cluster-desk-lab" || len(lab.history[k.ID]) == 0 {
		return nil
	}
	pin := lab.history[k.ID][0]
	if pin.Digest == k.Digest || !slices.Contains(s.sources["preview"].history[k.ID], pin) {
		return nil
	}
	key := ApplicationIdentity{lab.root.Publisher, "lab", k.ID, pin.Version, pin.Digest}
	row, err := key.resolve(s.baseline)
	if err != nil || row.Blocked != "" {
		return nil
	}
	old, err := readApplication(s.baseline, key, row)
	if err != nil {
		return nil
	}
	before, after := old.Template.Spec.Distribution, pkg.Template.Spec.Distribution
	v1, e1 := version.ParseSemantic(before.Version)
	v2, e2 := version.ParseSemantic(after.Version)
	if e1 != nil || e2 != nil || v1.Major() != v2.Major() || !v1.LessThan(v2) {
		return nil
	}
	old.Template.Metadata.Version = pkg.Template.Metadata.Version
	old.Template.Spec.Distribution.Version = after.Version
	old.Template.Spec.Distribution.ArchiveDigest = after.ArchiveDigest
	old.Lock.ArchiveDigest = after.ArchiveDigest
	old.Report.Effects.Digest = pkg.Report.Effects.Digest
	if !reflect.DeepEqual(old.Template, pkg.Template) || !reflect.DeepEqual(old.Reference, pkg.Reference) || !reflect.DeepEqual(old.Lock, pkg.Lock) || !reflect.DeepEqual(old.Report, pkg.Report) {
		return nil
	}
	label := "helm.sh/chart: " + before.Name + "-"
	return &Equivalent{Pin: client.ApplicationPin{Publisher: key.Publisher, Repository: key.Repository, Id: key.ID, Version: pin.Version, Digest: pin.Digest},
		Source: ApplicationSource{Signer: lab.signer, RootDigest: lab.hash, RootRevision: lab.root.Revision}, BaseArchive: before.ArchiveDigest, Values: profile.Values,
		OldLabel: label + before.Version, NewLabel: label + after.Version, Proof: profile.Proof,
		Archive: bytes.Clone(s.preview.Files[blob(profile.Archive)]), Render: bytes.Clone(s.preview.Files[blob(profile.Render)])}
}
