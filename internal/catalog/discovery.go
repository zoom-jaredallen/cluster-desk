package catalog

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"clusterdesk.local/clusterdesk/api"
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/sdk/marketplace"
	"k8s.io/apimachinery/pkg/util/version"
	strict "sigs.k8s.io/json"
)

// A signed root identifies immutable shards. Their names are derived only
// from their content digest. No publisher-controlled URL is ever fetched.
const ApplicationRootVersion = "marketplace.clusterdesk.local/discovery/v1alpha1"
const inventoryReason = "Inventory only. No approved installation policy and qualification."

type ApplicationRoot struct {
	APIVersion string  `json:"apiVersion"`
	Publisher  string  `json:"publisher"`
	Repository string  `json:"repository"`
	Revision   int     `json:"revision"`
	MinHost    string  `json:"minHost"`
	Shards     []Shard `json:"shards"`
}
type Shard struct {
	Digest string `json:"digest"`
	Size   int    `json:"size"`
	Count  int    `json:"count"`
}
type Listing struct {
	ID         string                      `json:"id"`
	Title      string                      `json:"title"`
	Categories []string                    `json:"categories"`
	Versions   []client.ApplicationVersion `json:"versions"`
}
type source struct {
	history                        map[string][]client.ApplicationVersion
	root                           ApplicationRoot
	signer, hash, presentationHash string
	verified                       time.Time
	rows                           []client.ApplicationSummary
}
type indexed struct {
	row    client.ApplicationSummary
	search string
}
type directoryState struct {
	baseline           *directoryState
	preview            *previewBody
	icons              map[string]*iconValidation
	sources            map[string]*source
	rows               []indexed
	categories         []string
	revision, verified string
	warnings           []string
	files              fs.FS
}
type Discovery struct {
	feed      *previewFeed
	poll      sync.Mutex
	nextCheck time.Time
	mount     fs.FS
	policy    *marketplace.Store
	refresh   sync.Mutex
	mu        sync.RWMutex
	state     *directoryState
	floors    map[string]ApplicationRoot
	roots     map[string]string
	legacy    []client.MarketPackage
	cache     map[string]client.ApplicationDetail
	recent    []string
	reads     map[ApplicationIdentity]*detailRead
}

var (
	ErrSource = errors.New("application source unavailable")
	ErrCursor = errors.New("refresh application search")
	ErrQuery  = errors.New("invalid application query")
	ErrDetail = errors.New("verified application detail unavailable")
	appID     = regexp.MustCompile("^[a-z][a-z0-9-]{0,62}$")
	sumID     = regexp.MustCompile("^sha256:[a-f0-9]{64}$")
	semver    = regexp.MustCompile("^(0|[1-9][0-9]{0,8})[.](0|[1-9][0-9]{0,8})[.](0|[1-9][0-9]{0,8})$")
)

func NewDiscovery(legacy []client.MarketPackage) *Discovery {
	d := &Discovery{legacy: legacy, roots: map[string]string{}, floors: map[string]ApplicationRoot{}}
	d.replace(&directoryState{sources: map[string]*source{}, warnings: []string{}})
	return d
}

// NewMountedDiscovery imports a read-only mirror, shared by connected staging
// and disconnected transfers. Trust policy changes require a registry reload.
func NewMountedDiscovery(legacy []client.MarketPackage, mount fs.FS, policy *marketplace.Store) *Discovery {
	d := NewDiscovery(legacy)
	d.mount, d.policy = mount, policy
	d.CheckUpdates(context.Background())
	return d
}

// CheckUpdates does no idle work. One caller validates changed roots while
// concurrent searches continue to use the last fully verified revision.
func (d *Discovery) CheckUpdates(ctx context.Context) {
	if d.mount == nil || !d.poll.TryLock() {
		return
	}
	defer d.poll.Unlock()
	if time.Now().Before(d.nextCheck) {
		return
	}
	_ = d.Refresh(ctx, d.mount, d.policy)
	if ctx.Err() == nil {
		d.nextCheck = time.Now().Add(30 * time.Second)
	}
}

func parseDiscovery(b []byte, dest any) error {
	if !utf8.Valid(b) {
		return ErrSource
	}
	issues, e := strict.UnmarshalStrict(b, dest)
	if e != nil || len(issues) > 0 {
		return ErrSource
	}
	return nil
}
func compatible(minimum string) bool {
	var spec struct{ Info struct{ Version string } }
	if json.Unmarshal(api.OpenAPI, &spec) != nil {
		return false
	}
	actual, e := version.ParseSemantic(spec.Info.Version)
	floor, err := version.ParseSemantic(minimum)
	return e == nil && err == nil && !actual.LessThan(floor)
}
func trusted(a marketplace.Authority, r ApplicationRoot) bool {
	return !a.Revoked && a.Publisher == r.Publisher && a.Repository == r.Repository && r.Revision >= a.MinimumRevision && slices.Contains(a.Kinds, "application")
}
func blob(digest string) string { return "blobs/sha256/" + strings.TrimPrefix(digest, "sha256:") }

func (d *Discovery) stage(ctx context.Context, files fs.FS, repo string, authorities []marketplace.Authority, old *source) (*source, error) {
	rootPath := "applications/" + repo + "/root.json"
	raw, err := readLimited(files, rootPath, 64<<10)
	if err != nil {
		return nil, ErrSource
	}
	sig, err := readLimited(files, rootPath+".sig", 256)
	if err != nil {
		return nil, ErrSource
	}
	signature, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(string(sig)))
	if err != nil {
		return nil, ErrSource
	}
	var r ApplicationRoot
	if parseDiscovery(raw, &r) != nil || r.APIVersion != ApplicationRootVersion || r.Repository != repo || !appID.MatchString(r.Publisher) || r.Revision < 1 || r.Revision > 2147483647 || len(r.Shards) == 0 || len(r.Shards) > 64 {
		return nil, ErrSource
	}
	h := hash(raw)
	prev := d.floors[repo]
	if r.Revision < prev.Revision || r.Revision == prev.Revision && d.roots[repo] != h {
		return nil, ErrSource
	}
	signer := ""
	var key ed25519.PublicKey
	for _, a := range authorities {
		if trusted(a, r) && ed25519.Verify(a.Key, raw, signature) {
			signer = a.Fingerprint
			key = a.Key
			break
		}
	}
	if signer == "" {
		return nil, ErrSource
	}
	cards, cardHash := presentation(files, repo, h, key)
	if old != nil && h == old.hash && signer == old.signer && old.presentationHash == cardHash {
		return old, nil
	}
	if !compatible(r.MinHost) {
		return nil, ErrSource
	}
	staged := &source{presentationHash: cardHash, history: map[string][]client.ApplicationVersion{}, root: r, hash: h, signer: signer, verified: time.Now().UTC()}
	last := ""
	for _, ref := range r.Shards {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !sumID.MatchString(ref.Digest) || ref.Count < 1 || ref.Count > 256 || ref.Size < 1 || ref.Size > 256<<10 || len(staged.rows)+ref.Count > 4096 {
			return nil, ErrSource
		}
		b, err := readLimited(files, blob(ref.Digest), int64(ref.Size))
		if err != nil || len(b) != ref.Size || hash(b) != ref.Digest {
			return nil, ErrSource
		}
		var rows []Listing
		if parseDiscovery(b, &rows) != nil || len(rows) != ref.Count {
			return nil, ErrSource
		}
		for _, l := range rows {
			if !l.valid() || l.ID <= last {
				return nil, ErrSource
			}
			last = l.ID
			staged.history[l.ID] = l.Versions
			row := client.ApplicationSummary{
				Publisher: r.Publisher, Repository: repo, Id: l.ID, Title: l.Title, Categories: l.Categories,
				Version: l.Versions[0].Version, Digest: l.Versions[0].Digest,
				Architectures: []string{"amd64", "arm64"}, Reason: inventoryReason,
			}
			if c := cards[l.ID]; c.Digest == row.Digest {
				row.Description, row.Website, row.IconDigest, row.Tags, row.Blocked = c.Description, c.Website, c.IconDigest, c.Tags, c.Blocked
			}
			staged.rows = append(staged.rows, row)
		}
	}
	return staged, nil
}
func (l Listing) valid() bool {
	if !appID.MatchString(l.ID) || strings.TrimSpace(l.Title) == "" || len(l.Title) > 160 || strings.ContainsAny(l.Title, "\r\n\t") || len(l.Categories) == 0 || len(l.Categories) > 4 || len(l.Versions) == 0 || len(l.Versions) > 12 {
		return false
	}
	for _, c := range l.Categories {
		if strings.TrimSpace(c) == "" || len(c) > 48 {
			return false
		}
	}
	var last *version.Version
	for _, v := range l.Versions {
		ver, e := version.ParseSemantic(v.Version)
		if e != nil || !semver.MatchString(v.Version) || !sumID.MatchString(v.Digest) || last != nil && !ver.LessThan(last) {
			return false
		}
		last = ver
	}
	return true
}

// Refresh accepts locally staged online or disconnected data. Invalid updates
// retain previously verified rows only while the old grant still authorizes them.
func (d *Discovery) Refresh(ctx context.Context, files fs.FS, trust *marketplace.Store) error {
	if d.feed != nil {
		return d.feed.refreshLocal(ctx)
	}
	d.refresh.Lock()
	defer d.refresh.Unlock()
	before := d.current()
	next := &directoryState{sources: map[string]*source{}, files: files, warnings: []string{}}
	auth := trust.Authorities()
	repos := map[string]bool{}
	for _, a := range auth {
		if slices.Contains(a.Kinds, "application") {
			repos[a.Repository] = true
		}
	}
	var failure error
	total := 0
	for _, repo := range slices.Sorted(maps.Keys(repos)) {
		old := before.sources[repo]
		staged, err := d.stage(ctx, files, repo, auth, old)
		if err != nil || total+len(staged.rows) > 8192 {
			failure = ErrSource
			next.warnings = append(next.warnings, repo+": refresh unavailable")
			if old == nil || !slices.ContainsFunc(auth, func(a marketplace.Authority) bool { return a.Fingerprint == old.signer && trusted(a, old.root) }) {
				continue
			}
			staged = old
		}
		next.sources[repo] = staged
		total += len(staged.rows)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if maps.Equal(before.sources, next.sources) && slices.Equal(before.warnings, next.warnings) {
		return failure
	}
	if total > 8192 {
		return ErrSource
	}
	for repo, s := range next.sources {
		d.floors[repo] = s.root
		d.roots[repo] = s.hash
	}
	d.replace(next)
	return failure
}
func (d *Discovery) current() *directoryState { d.mu.RLock(); defer d.mu.RUnlock(); return d.state }

func (d *Discovery) replace(state *directoryState) {
	state.icons = map[string]*iconValidation{}
	categories := map[string]bool{}
	seen := map[string]bool{}
	add := func(r client.ApplicationSummary) {
		key := r.Publisher + "/" + r.Repository + "/" + r.Id + "/" + r.Version + "/" + r.Digest + "/" + strings.Join(r.Architectures, ",")
		if seen[key] {
			return
		}
		seen[key] = true
		if r.IconDigest != "" {
			state.icons[r.IconDigest] = &iconValidation{}
		}
		facets := slices.Concat(r.Categories, r.Tags)
		for _, c := range facets {
			categories[c] = true
		}
		state.rows = append(state.rows, indexed{r, strings.ToLower(r.Title + " " + r.Id + " " + r.Publisher + " " + strings.Join(facets, " ") + " " + r.Description)})
	}
	var revision strings.Builder
	for _, key := range slices.Sorted(maps.Keys(state.sources)) {
		s := state.sources[key]
		fmt.Fprintln(&revision, key, s.hash, s.signer, s.presentationHash)
		when := s.verified.Format(time.RFC3339)
		if state.verified == "" || when < state.verified {
			state.verified = when
		}
		for _, r := range s.rows {
			if key == "preview" && state.preview != nil {
				if lab := state.sources["lab"]; lab != nil && lab.root.Publisher == "cluster-desk-lab" && len(lab.history[r.Id]) > 0 {
					continue
				}
			}
			add(r)
		}
	}
	for _, v := range d.legacy {
		if v.Kind != "application" {
			continue
		}
		fmt.Fprintln(&revision, v.Repository, v.Revision, v.Digest)
		add(client.ApplicationSummary{Publisher: v.Publisher, Repository: v.Repository, Id: v.Id, Title: v.Title, Version: v.Version, Digest: v.Digest, Architectures: v.Architectures, Categories: []string{}, Reason: "Legacy inventory only. No verified template."})
	}
	if len(state.sources) == 0 {
		state.warnings = append(state.warnings, "Signed application catalog unavailable.")
	}
	state.categories = slices.Sorted(maps.Keys(categories))
	state.categories = state.categories[:min(64, len(state.categories))]
	state.revision = hash([]byte(revision.String()))
	slices.SortStableFunc(state.rows, func(a, b indexed) int {
		if a.search != b.search {
			return strings.Compare(a.search, b.search)
		}
		return strings.Compare(a.row.Publisher+"/"+a.row.Repository+"/"+a.row.Id, b.row.Publisher+"/"+b.row.Repository+"/"+b.row.Id)
	})
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.state == nil || state.revision != d.state.revision {
		for _, call := range d.reads {
			call.cancel()
		}
		d.cache = map[string]client.ApplicationDetail{}
		d.recent = make([]string, 0, detailLimit)
		d.reads = make(map[ApplicationIdentity]*detailRead)
	}
	d.state = state
}

func (d *Discovery) Mounted() bool { return d.mount != nil || d.feed != nil }
func (d *Discovery) HasOffers() bool {
	state := d.current()
	return d.Mounted() || len(state.rows) > 0 || len(state.warnings) > 1
}
