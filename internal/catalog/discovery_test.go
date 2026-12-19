package catalog

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"testing/synctest"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/sdk/marketplace"
	app "clusterdesk.local/clusterdesk/sdk/marketplace/application"
)

type testSource struct {
	repo string
	key  ed25519.PrivateKey
	size int
}

func authority(repo string, size int) testSource {
	_, k, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		panic(e)
	}
	return testSource{repo, k, size}
}
func bytesOf(x any) []byte {
	b, e := json.Marshal(x)
	if e != nil {
		panic(e)
	}
	return b
}
func grants(sources ...testSource) *marketplace.Store {
	p := marketplace.Policy{APIVersion: marketplace.Version, Revoked: []string{}}
	for _, src := range sources {
		pub := src.key.Public().(ed25519.PublicKey)
		p.Grants = append(p.Grants, marketplace.Grant{Publisher: src.repo, Repository: src.repo, PublicKey: base64.StdEncoding.EncodeToString(pub), Kinds: []string{"application"}, MinimumRevision: 1})
	}
	s, e := marketplace.NewStore(bytesOf(p))
	if e != nil {
		panic(e)
	}
	return s
}
func (src testSource) write(files fstest.MapFS, rev int, change func([]Listing)) ApplicationRoot {
	root := ApplicationRoot{ApplicationRootVersion, src.repo, src.repo, rev, "1.0.0", nil}
	rows := make([]Listing, src.size)
	for i := range rows {
		id := fmt.Sprintf("app-%05d", i)
		l := Listing{ID: id, Title: strings.Repeat("Long title ", 9) + id, Categories: []string{"Media"}}
		for n := 3; n > 0; n-- {
			v := fmt.Sprintf("%d.0.0", n)
			l.Versions = append(l.Versions, client.ApplicationVersion{Version: v, Digest: hash([]byte(id + v))})
		}
		rows[i] = l
	}
	if change != nil {
		change(rows)
	}
	for group := range slices.Chunk(rows, 128) {
		b := bytesOf(group)
		sum := hash(b)
		files[blob(sum)] = &fstest.MapFile{Data: b}
		root.Shards = append(root.Shards, Shard{sum, len(b), len(group)})
	}
	body := bytesOf(root)
	name := "applications/" + src.repo + "/root.json"
	files[name] = &fstest.MapFile{Data: body}
	files[name+".sig"] = &fstest.MapFile{Data: []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(src.key, body)))}
	return root
}

func TestDiscoveryAtomicity(t *testing.T) {
	a, b := authority("official", 129), authority("private", 1)
	trust := grants(a, b)
	files := fstest.MapFS{}
	a.write(files, 1, nil)
	b.write(files, 1, nil)
	d := NewDiscovery(nil)
	ctx := t.Context()
	if err := d.Refresh(ctx, files, trust); err != nil {
		t.Fatal(err)
	}
	page, err := d.Search(ctx, ApplicationQuery{Text: "app-00000"})
	if err != nil || len(page.Items) != 2 || page.Items[0].Publisher == page.Items[1].Publisher {
		t.Fatal("identity shadowing")
	}
	orig, _ := d.Search(ctx, ApplicationQuery{})
	if orig.NextCursor == "" || len(orig.Items) != 25 {
		t.Fatal("pagination")
	}
	if _, err = d.Search(ctx, ApplicationQuery{Cursor: orig.NextCursor, Text: "other"}); !errors.Is(err, ErrCursor) {
		t.Fatal("query changed")
	}
	for _, mode := range []string{"missing", "corrupt", "duplicate", "signature", "equivocation"} {
		root := a.write(files, 2, func(rows []Listing) {
			if mode == "duplicate" {
				rows[128].ID = rows[127].ID
			}
		})
		shard := blob(root.Shards[1].Digest)
		switch mode {
		case "missing":
			delete(files, shard)
		case "corrupt":
			files[shard].Data[0] ^= 1
		case "signature":
			files["applications/official/root.json.sig"].Data[0] ^= 1
		case "equivocation":
			a.write(files, 1, func(rows []Listing) { rows[0].Title = "changed" })
		}
		if d.Refresh(ctx, files, trust) == nil {
			t.Fatal(mode)
		}
		got, _ := d.Search(ctx, ApplicationQuery{})
		if got.Revision != orig.Revision || len(got.Warnings) == 0 || len(got.Items) != 25 {
			t.Fatal(mode)
		}
	}
	a.write(files, 2, func(rows []Listing) { rows[0].Title = "updated" })
	if d.Refresh(ctx, files, trust) != nil {
		t.Fatal("refresh")
	}
	if _, err = d.Search(ctx, ApplicationQuery{Cursor: orig.NextCursor}); !errors.Is(err, ErrCursor) {
		t.Fatal("revision changed")
	}
	a.write(files, 1, nil)
	if d.Refresh(ctx, files, trust) == nil {
		t.Fatal("rollback accepted")
	}
	if err = d.Refresh(ctx, files, grants(b)); err != nil {
		t.Fatal(err)
	}
	if got, _ := d.Search(ctx, ApplicationQuery{}); len(got.Items) != 1 || got.Items[0].Publisher != "private" {
		t.Fatal("withdrawn signer retained")
	}
}
func TestDiscoveryConcurrent(t *testing.T) {
	src := authority("fixture", 20)
	trust := grants(src)
	d := NewDiscovery(nil)
	files := fstest.MapFS{}
	src.write(files, 1, nil)
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			for range 10 {
				if err := d.Refresh(t.Context(), files, trust); err != nil {
					t.Error(err)
				}
				if got, e := d.Search(t.Context(), ApplicationQuery{}); e != nil || len(got.Items) != 20 {
					t.Error("partial result")
				}
			}
		})
	}
	wg.Wait()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := d.Search(ctx, ApplicationQuery{}); !errors.Is(err, context.Canceled) {
		t.Fatal("cancellation lost")
	}
}
func usageSample() string {
	b, _ := os.ReadFile("/proc/self/status")
	var lines []string
	for _, s := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(s, "VmRSS:") || strings.HasPrefix(s, "VmHWM:") {
			lines = append(lines, s)
		}
	}
	return strings.Join(lines, " ")
}
func TestDiscoveryScale(t *testing.T) {
	for _, n := range []int{20, 100, 256, 257, 500, 512, 513, 1000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			files := fstest.MapFS{}
			a, b := authority("official", n/2), authority("private", n-n/2)
			a.write(files, 1, nil)
			b.write(files, 1, nil)
			d := NewDiscovery(nil)
			trust := grants(a, b)
			debug.FreeOSMemory()
			baseline := usageSample()
			start := time.Now()
			if err := d.Refresh(t.Context(), files, trust); err != nil {
				t.Fatal(err)
			}
			cold := time.Since(start)
			var elapsed []time.Duration
			count, maxBytes := 0, 0
			q := ApplicationQuery{}
			for {
				page, err := d.Search(t.Context(), q)
				if err != nil {
					t.Fatal(err)
				}
				maxBytes = max(maxBytes, len(bytesOf(page)))
				count += len(page.Items)
				if page.NextCursor == "" {
					break
				}
				q.Cursor = page.NextCursor
			}
			if count != n || maxBytes > 128<<10 {
				t.Fatal(count, maxBytes)
			}
			for i := range 100 {
				q := ApplicationQuery{Architecture: "arm64", Category: "Media"}
				if i%2 == 1 {
					q.Text = fmt.Sprintf("%05d", i%(n/2))
				}
				start = time.Now()
				page, e := d.Search(t.Context(), q)
				if e != nil || len(page.Items) == 0 || len(bytesOf(page)) > 128<<10 {
					t.Fatal("empty query or oversize")
				}
				elapsed = append(elapsed, time.Since(start))
			}
			slices.Sort(elapsed)
			a.write(files, 2, func(rows []Listing) { rows[0].Title = "single update" })
			start = time.Now()
			if err := d.Refresh(t.Context(), files, trust); err != nil {
				t.Fatal(err)
			}
			update := time.Since(start)
			debug.FreeOSMemory()
			t.Logf("entries=%d cold=%v query+json p95=%v update=%v maxBytes=%d before=%s after=%s", n, cold, elapsed[94], update, maxBytes, baseline, usageSample())
			runtime.KeepAlive(d)
		})
	}
}

func detailPackage(t *testing.T) VerifiedApplication {
	t.Helper()
	root := "../../examples/marketplace/jellyfin/"
	var tpl app.Template
	var lock app.Lock
	for file, dest := range map[string]any{"template.yaml": &tpl, "chart.lock.json": &lock} {
		b, e := os.ReadFile(root + file)
		if e != nil {
			t.Fatal(e)
		}
		if e = app.Decode(b, dest); e != nil {
			t.Fatal(e)
		}
	}
	return VerifiedApplication{Template: tpl, Lock: lock, Documentation: "untrusted raw text",
		Report: app.Report{Effects: app.Effects{Resources: []string{}, Elevated: []string{}, Workloads: []app.Workload{}, Ports: []app.Exposure{}}, Objects: []string{}, Installer: []app.Rule{}},
		Plan:   app.Plan{Selected: map[string]string{}, Reasons: []app.Reason{}, Warnings: []app.Reason{}, Pending: []string{}, Alternatives: []app.Alternative{}, Simulation: true, Status: app.Eligible}}
}

func TestDiscoveryDetail(t *testing.T) {
	src := authority("pilot", 1)
	files := fstest.MapFS{}
	d := NewDiscovery(nil)
	pkg := detailPackage(t)
	tpl := pkg.Template
	sample := bytesOf(pkg)
	digest := hash(sample)
	src.write(files, 1, func(rows []Listing) {
		rows[0] = Listing{"jellyfin", "Jellyfin", []string{"Media"}, []client.ApplicationVersion{{Version: "1.0.0", Digest: digest}}}
	})
	if err := d.Refresh(t.Context(), files, grants(src)); err != nil {
		t.Fatal(err)
	}
	q := ApplicationIdentity{"pilot", "pilot", "jellyfin", "1.0.0", digest}
	if _, err := d.Detail(t.Context(), q); !errors.Is(err, ErrDetail) {
		t.Fatal("missing detail")
	}
	files[blob(digest)] = &fstest.MapFile{Data: append(sample, 0)}
	if _, err := d.Detail(t.Context(), q); !errors.Is(err, ErrDetail) {
		t.Fatal("altered detail")
	}
	files[blob(digest)] = &fstest.MapFile{Data: sample}
	detail, err := d.Detail(t.Context(), q)
	if err != nil || len(detail.Fields) != 2 || detail.Summary.Installable || strings.Contains(string(bytesOf(detail)), "untrusted raw text") {
		t.Fatal(err, detail)
	}
	// Detail must be enough to explain the declared choices before planning.
	// It never conveys executable chart values, runtime trust or a launch URL.
	wire := string(bytesOf(detail))
	for _, want := range []string{`"helmPath":["persistence","config","existingClaim"]`, `"suggestedName":"jellyfin"`, `"chartVersion":"3.7.0"`, `"servicePort":8096`, `"defaultAudience":"cluster"`, `"preferred":true`, `"certManager"`, `"mount":"/media"`, `"readOnly":true`, `"runtimeApiAccess":false`, `"hardware-transcoding"`} {
		if !strings.Contains(wire, want) {
			t.Errorf("missing profile guidance %s", want)
		}
	}
	for _, unwanted := range []string{"fixedValues", "valuesPath", "privateKey", "launchURL", "serviceTypePath", "untrusted raw text"} {
		if strings.Contains(wire, unwanted) {
			t.Errorf("unexpected detail property %s", unwanted)
		}
	}
	if _, authority, err := d.Resolve(t.Context(), q); err != nil || authority.RootRevision != 1 || authority.RootDigest == "" || authority.Signer == "" {
		t.Fatal("missing independently verified source identity", err)
	}
	op := client.ApplicationOperation{Profile: tpl.Spec.Deployment.Profiles[0].ID, Delivery: "k3s", Package: client.ApplicationPin{Publisher: q.Publisher, Repository: q.Repository, Id: q.ID, Version: q.Version, Digest: q.Digest}}
	if plan, err := d.UpdatePlan(t.Context(), op); err != nil || plan.Candidate != nil || plan.SourceRevision != 1 {
		t.Fatal("expected current version only", err)
	}
	var newer VerifiedApplication
	if err := json.Unmarshal(sample, &newer); err != nil {
		t.Fatal(err)
	}
	newer.Template.Metadata.Version = "1.1.0"
	next := bytesOf(newer)
	newDigest := hash(next)
	files[blob(newDigest)] = &fstest.MapFile{Data: next}
	src.write(files, 2, func(rows []Listing) {
		rows[0] = Listing{"jellyfin", "Jellyfin", []string{"Media"}, []client.ApplicationVersion{{Version: "1.1.0", Digest: newDigest}, {Version: q.Version, Digest: digest}}}
	})
	if err := d.Refresh(t.Context(), files, grants(src)); err != nil {
		t.Fatal(err)
	}
	plan, err := d.UpdatePlan(t.Context(), op)
	if err != nil || plan.Current.Summary.Digest != digest || plan.Candidate == nil || plan.Candidate.Summary.Digest != newDigest || len(plan.Blockers) == 0 || plan.SourceRevision != 2 {
		t.Fatal("expected blocked comparison", err)
	}
	delete(files, blob(newDigest))
	if _, err := d.UpdatePlan(t.Context(), op); err == nil {
		t.Fatal("accepted missing newer package")
	}
	files[blob(newDigest)] = &fstest.MapFile{Data: next}
	if _, err := d.Detail(t.Context(), q); err != nil {
		t.Fatal(err)
	}
	delete(files, blob(digest))
	if _, err := d.UpdatePlan(t.Context(), op); err == nil {
		t.Fatal("trusted cached detail without original package")
	}
	if _, err = d.Detail(t.Context(), q); err != nil {
		t.Fatal("uncached detail")
	}
	if err = d.Refresh(t.Context(), files, grants()); err != nil {
		t.Fatal(err)
	}
	if _, err = d.Detail(t.Context(), q); !errors.Is(err, ErrDetail) {
		t.Fatal("removed signer still cached")
	}
}

func TestDiscoveryMixedGrants(t *testing.T) {
	src, hidden := authority("visible", 1), authority("restricted", 1)
	files := fstest.MapFS{}
	src.write(files, 1, nil)
	legacy := []client.MarketPackage{}
	for i, arch := range []string{"arm64", "amd64", "amd64"} {
		legacy = append(legacy, client.MarketPackage{Kind: "application", Id: "legacy", Title: "Legacy", Publisher: "restricted", Repository: "restricted", Version: fmt.Sprintf("1.0.%d", i/2), Architectures: []string{arch}, Digest: hash([]byte{byte(i)})})
	}
	d := NewDiscovery(legacy)
	trust := grants(src, hidden)
	if d.Refresh(t.Context(), files, trust) == nil {
		t.Fatal("missing repository")
	}
	prev := d.current()
	viewer, _ := d.Search(t.Context(), ApplicationQuery{})
	if len(viewer.Items) != 1 || strings.Contains(string(bytesOf(viewer)), "restricted") || strings.Contains(string(bytesOf(viewer)), "versions") {
		t.Error("history or private inventory exposed")
	}
	admin, _ := d.Search(t.Context(), ApplicationQuery{IncludeLegacy: true})
	if len(admin.Items) != 4 {
		t.Error("distinct legacy offers lost")
	}
	_ = d.Refresh(t.Context(), files, trust)
	if &d.current().rows[0] != &prev.rows[0] {
		t.Fatal("rebuilt unchanged revision")
	}
}

func TestApplicationGuidanceKeepsProfilesSeparate(t *testing.T) {
	var tpl app.Template
	tpl.Spec.Deployment.Profiles = []app.Profile{
		{ID: "basic"},
		{
			ID: "extended",
			Resources: app.Resources{
				Minimum:     &app.Size{Scope: "pod", CPU: "250m", Memory: "128Mi"},
				Recommended: &app.Size{Scope: "pod", CPU: "1", Memory: "1Gi"},
			},
			Dependencies: []app.Dependency{{
				ID: "db", Capability: "database", Providers: []string{"postgres"},
				When: &app.Condition{Field: "external", Equals: true},
			}},
			Permissions: app.Permissions{RuntimeAPIAccess: true, ElevatedAccess: []string{"hostNetwork"}},
		},
	}
	g := applicationGuidance(tpl)
	first, second := g.Profiles[0], g.Profiles[1]
	if first.Minimum != nil || first.Recommended != nil || first.Dependencies == nil || first.RuntimeApiAccess || len(first.ElevatedAccess) != 0 {
		t.Fatal("unknown sizing or privilege claims crossed profiles")
	}
	if second.Minimum == nil || second.Minimum.CPU != "250m" || second.Recommended == nil || second.Recommended.Memory != "1Gi" || !second.RuntimeApiAccess || len(second.Dependencies) != 1 {
		t.Fatal("incorrect profile guidance")
	}
	dep := second.Dependencies[0]
	if dep.ConditionField != "external" || dep.ConditionEqualsJson != "true" || dep.Providers[0] != "postgres" {
		t.Fatal("lost conditional dependency")
	}
}

func TestDiscoveryPublisherAndCategoryIndex(t *testing.T) {
	src := authority("lab-publisher", 27)
	files := fstest.MapFS{}
	src.write(files, 1, func(rows []Listing) { rows[26].Categories = []string{"Documents"} })
	d := NewDiscovery(nil)
	if err := d.Refresh(t.Context(), files, grants(src)); err != nil {
		t.Fatal(err)
	}
	page, err := d.Search(t.Context(), ApplicationQuery{Text: "LAB-PUBLISHER", Limit: 1})
	if err != nil || len(page.Items) != 1 {
		t.Fatal("publisher search failed")
	}
	if !slices.Equal(page.Categories, []string{"Documents", "Media"}) {
		t.Fatal("missing categories beyond page one")
	}
}

func TestMaintenanceProjection(t *testing.T) {
	var tpl app.Template
	tpl.Spec.Deployment.Profiles = []app.Profile{{ID: "pilot", Lifecycle: app.Lifecycle{RetainExistingClaims: []string{"media"}, BackupInputs: []string{"settings"}, Migration: "schema change", Recovery: "isolated restore"}}, {ID: "unrelated"}}
	g := applicationGuidance(tpl)
	raw := string(bytesOf(g.Profiles[0]))
	for _, field := range []string{`"retainExistingClaims":["media"]`, `"backupInputs":["settings"]`, `"migration":"schema change"`, `"recovery":"isolated restore"`} {
		if !strings.Contains(raw, field) || strings.Contains(string(bytesOf(g.Profiles[1])), field) {
			t.Errorf("missing or leaked lifecycle evidence %s", field)
		}
	}
}

func TestUpdateChartContinuity(t *testing.T) {
	d := app.Distribution{Repository: "https://charts.example.org", Name: "player", Version: "3.10.0", ArchiveDigest: "first"}
	if chartContinuity(d, d) != "" {
		t.Fatal("same chart blocked")
	}
	newer := d
	newer.Version = "3.11.0"
	newer.ArchiveDigest = "next"
	if chartContinuity(d, newer) != "" {
		t.Fatal("newer chart blocked")
	}
	for _, mutate := range []func(*app.Distribution){
		func(x *app.Distribution) { x.Repository = "https://other.example.org" },
		func(x *app.Distribution) { x.Name = "other" },
		func(x *app.Distribution) { x.Version = "3.9.0" },
		func(x *app.Distribution) { x.ArchiveDigest = "other" },
	} {
		x := d
		mutate(&x)
		if chartContinuity(d, x) == "" {
			t.Error("missed unsafe release transition")
		}
	}
}

func detailCatalog(t *testing.T, count int) (testSource, fstest.MapFS, []ApplicationIdentity) {
	t.Helper()
	pkg := detailPackage(t)
	src := authority("pilot", count)
	files := fstest.MapFS{}
	var queries []ApplicationIdentity
	src.write(files, 1, func(rows []Listing) {
		for i := range rows {
			id := rows[i].ID
			pkg.Template.Metadata.ID = id
			data := bytesOf(pkg)
			digest := hash(data)
			files[blob(digest)] = &fstest.MapFile{Data: data}
			rows[i].Title = pkg.Template.Metadata.Title
			rows[i].Versions = []client.ApplicationVersion{{Version: "1.0.0", Digest: digest}}
			queries = append(queries, ApplicationIdentity{"pilot", "pilot", id, "1.0.0", digest})
		}
	})
	return src, files, queries
}

func TestDiscoveryDetailLRU(t *testing.T) {
	src, files, qs := detailCatalog(t, 9)
	d := NewDiscovery(nil)
	if err := d.Refresh(t.Context(), files, grants(src)); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{0, 1, 2, 3, 4, 5, 6, 7, 0, 8} {
		if _, err := d.Detail(t.Context(), qs[i]); err != nil {
			t.Fatal(err)
		}
	}
	for i, q := range qs {
		delete(files, blob(q.Digest))
		_, err := d.Detail(t.Context(), q)
		if i == 1 && !errors.Is(err, ErrDetail) || i != 1 && err != nil {
			t.Errorf("only the least recently read item 1 should be evicted, item %d: %v", i, err)
		}
	}
	if _, _, err := d.Resolve(t.Context(), qs[0]); !errors.Is(err, ErrDetail) {
		t.Fatal("installation trusted cached detail")
	}
}

type pausedDetailFS struct {
	fs.FS
	path   string
	resume chan struct{}
	opens  atomic.Int32
}

func (p *pausedDetailFS) Open(path string) (fs.File, error) {
	if p.path == path {
		p.opens.Add(1)
		<-p.resume
	}
	return p.FS.Open(path)
}

func TestDiscoveryDetailConcurrent(t *testing.T) {
	src, files, qs := detailCatalog(t, 1)
	q := qs[0]
	synctest.Test(t, func(t *testing.T) {
		mount := &pausedDetailFS{FS: files, path: blob(q.Digest), resume: make(chan struct{})}
		d := NewDiscovery(nil)
		if err := d.Refresh(t.Context(), mount, grants(src)); err != nil {
			t.Fatal(err)
		}
		load := func(ctx context.Context) <-chan error {
			result := make(chan error, 1)
			go func() { _, err := d.Detail(ctx, q); result <- err }()
			return result
		}
		ctx, cancel := context.WithCancel(t.Context())
		first := load(ctx)
		synctest.Wait()
		second := load(t.Context())
		synctest.Wait()
		cancel()
		synctest.Wait()
		select {
		case err := <-first:
			if !errors.Is(err, context.Canceled) {
				t.Error(err)
			}
		default:
			t.Error("cancelled reader waited for disk")
		}
		close(mount.resume)
		if err := <-second; err != nil {
			t.Fatal(err)
		}
		if n := mount.opens.Load(); n != 1 {
			t.Fatalf("opened package %d times", n)
		}
	})
}

func TestDiscoveryDetailRefreshDuringRead(t *testing.T) {
	src, files, qs := detailCatalog(t, 1)
	q := qs[0]
	synctest.Test(t, func(t *testing.T) {
		mount := &pausedDetailFS{FS: files, path: blob(q.Digest), resume: make(chan struct{})}
		d := NewDiscovery(nil)
		if err := d.Refresh(t.Context(), mount, grants(src)); err != nil {
			t.Fatal(err)
		}
		old := make(chan error, 1)
		go func() { _, err := d.Detail(t.Context(), q); old <- err }()
		synctest.Wait()
		// Revoke and restore the signer while the old package is open.
		if err := d.Refresh(t.Context(), files, grants()); err != nil {
			t.Fatal(err)
		}
		if err := d.Refresh(t.Context(), files, grants(src)); err != nil {
			t.Fatal(err)
		}
		if _, err := d.Detail(t.Context(), q); err != nil {
			t.Fatal(err)
		}
		close(mount.resume)
		if err := <-old; !errors.Is(err, ErrCursor) {
			t.Fatalf("stale read crossed catalog refresh: %v", err)
		}
	})
}
