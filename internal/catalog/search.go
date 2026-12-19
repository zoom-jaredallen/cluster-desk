package catalog

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	app "clusterdesk.local/clusterdesk/sdk/marketplace/application"
)

type ApplicationQuery struct {
	Text, Category, Publisher, Architecture, Cursor string
	Limit                                           int
	IncludeLegacy                                   bool
}

func (d *Discovery) Search(ctx context.Context, q ApplicationQuery) (client.ApplicationPage, error) {
	var page client.ApplicationPage
	if q.Limit == 0 {
		q.Limit = 25
	}
	if q.Limit < 1 || q.Limit > 100 || len(q.Text) > 128 || len(q.Category) > 48 || len(q.Publisher) > 63 || len(q.Cursor) > 256 || q.Architecture != "" && q.Architecture != "amd64" && q.Architecture != "arm64" {
		return page, ErrQuery
	}
	state := d.current()
	q.Text = strings.ToLower(strings.TrimSpace(q.Text))
	cursor := q.Cursor
	q.Cursor = ""
	raw, _ := json.Marshal(q)
	prefix := hash(append(raw, state.revision...)) + "/"
	start := 0
	if cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || !strings.HasPrefix(string(b), prefix) {
			return page, ErrCursor
		}
		start, err = strconv.Atoi(string(b[len(prefix):]))
		if err != nil || start < 1 || start >= len(state.rows) {
			return page, ErrCursor
		}
	}
	page = client.ApplicationPage{Categories: slices.Clone(state.categories), Revision: state.revision, VerifiedAt: state.verified, Items: []client.ApplicationSummary{}, Warnings: state.warnings}
	if !q.IncludeLegacy && len(page.Warnings) > 0 {
		page.Warnings = []string{"One or more application catalogs unavailable."}
	}
	facets, _ := json.Marshal(page.Categories)
	size := len(facets)
	for j := start; j < len(state.rows); j++ {
		if err := ctx.Err(); err != nil {
			return page, err
		}
		v := state.rows[j]
		row := v.row
		if !q.IncludeLegacy && row.Reason != inventoryReason || !strings.Contains(v.search, q.Text) || q.Category != "" && !slices.Contains(row.Categories, q.Category) && !slices.Contains(row.Tags, q.Category) || q.Publisher != "" && q.Publisher != row.Publisher || q.Architecture != "" && !slices.Contains(row.Architectures, q.Architecture) {
			continue
		}
		wire, _ := json.Marshal(row)
		if len(page.Items) == q.Limit || size+len(wire) > 120<<10 {
			page.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(prefix + strconv.Itoa(j)))
			break
		}
		size += len(wire)
		page.Items = append(page.Items, row)
	}
	return page, nil
}

type ApplicationIdentity struct {
	Publisher, Repository, ID, Version, Digest string
}

func (k ApplicationIdentity) resolve(state *directoryState) (client.ApplicationSummary, error) {
	if !appID.MatchString(k.Publisher) || !appID.MatchString(k.Repository) || !appID.MatchString(k.ID) || !semver.MatchString(k.Version) || !sumID.MatchString(k.Digest) {
		return client.ApplicationSummary{}, ErrQuery
	}
	src := state.sources[k.Repository]
	if src != nil && src.root.Publisher == k.Publisher {
		idx, ok := slices.BinarySearchFunc(src.rows, k.ID, func(row client.ApplicationSummary, id string) int { return strings.Compare(row.Id, id) })
		if ok {
			row := src.rows[idx]
			for _, v := range src.history[k.ID] {
				if v.Version == k.Version && v.Digest == k.Digest {
					if row.Digest != k.Digest {
						row.Description, row.Website, row.IconDigest, row.Blocked, row.Tags = "", "", "", "", nil
					}
					row.Version = k.Version
					row.Digest = k.Digest
					return row, nil
				}
			}
		}
	}
	return client.ApplicationSummary{}, ErrDetail
}

// PresentInstallations adds display data only to the response copy. An
// offline or rotated catalog must never hide a recorded installation.
func (d *Discovery) PresentInstallations(items []client.ApplicationOperation) {
	state := d.current()
	for i := range items {
		pin := items[i].Package
		key := ApplicationIdentity{Publisher: pin.Publisher, Repository: pin.Repository, ID: pin.Id, Version: pin.Version, Digest: pin.Digest}
		row, err := key.resolve(state)
		if err == nil {
			items[i].Title = row.Title
			items[i].IconDigest = row.IconDigest
		}
	}
}

const detailLimit = 8

type detailRead struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	result  client.ApplicationDetail
	err     error
}

// The recency list is at most eight keys, oldest first. Caller holds d.mu.
func (d *Discovery) touchDetail(key string) {
	if i := slices.Index(d.recent, key); i >= 0 {
		d.recent = slices.Delete(d.recent, i, i+1)
	} else if len(d.recent) == detailLimit {
		delete(d.cache, d.recent[0])
		d.recent = slices.Delete(d.recent, 0, 1)
	}
	d.recent = append(d.recent, key)
}

// Detail loads a bounded history without exposing raw documents, credential
// contents, fixed settings or simulation answers.
func (d *Discovery) Detail(ctx context.Context, k ApplicationIdentity) (client.ApplicationDetail, error) {
	var detail client.ApplicationDetail
	if err := ctx.Err(); err != nil {
		return detail, err
	}
	state := d.current()
	row, err := k.resolve(state)
	if err != nil {
		return detail, err
	}
	key := fmt.Sprintf("%s/%s/%s", k.Publisher, k.Repository, k.Digest)
	d.mu.Lock()
	if d.state.revision != state.revision {
		d.mu.Unlock()
		return detail, ErrCursor
	}
	if cached, ok := d.cache[key]; ok && cached.Summary.Id == k.ID && cached.Summary.Version == k.Version {
		d.touchDetail(key)
		d.mu.Unlock()
		return cached, nil
	}
	call := d.reads[k]
	if call == nil {
		// Bound shared work as well as completed entries. Excess distinct
		// misses run synchronously under the caller's own context.
		if len(d.reads) >= detailLimit {
			d.mu.Unlock()
			result, err := loadDetail(ctx, state, k, row)
			if d.current().revision != state.revision {
				return detail, ErrCursor
			}
			return result, err
		}
		work, cancel := context.WithCancel(context.Background())
		call = &detailRead{done: make(chan struct{}), cancel: cancel}
		d.reads[k] = call
		go func() {
			defer cancel()
			call.result, call.err = loadDetail(work, state, k, row)
			d.mu.Lock()
			defer d.mu.Unlock()
			// Refresh and final cancellation detach old reads. Never publish
			// into their replacements, even for the same package digest.
			if d.reads[k] != call {
				call.result, call.err = client.ApplicationDetail{}, ErrCursor
			} else {
				delete(d.reads, k)
				if call.err == nil {
					d.touchDetail(key)
					d.cache[key] = call.result
				}
			}
			close(call.done)
		}()
	}
	call.waiters++
	d.mu.Unlock()
	select {
	case <-call.done:
		return call.result, call.err
	case <-ctx.Done():
		d.mu.Lock()
		call.waiters--
		if call.waiters == 0 && d.reads[k] == call {
			delete(d.reads, k)
			call.cancel()
		}
		d.mu.Unlock()
		return detail, ctx.Err()
	}
}

func loadDetail(ctx context.Context, state *directoryState, k ApplicationIdentity, row client.ApplicationSummary) (client.ApplicationDetail, error) {
	var detail client.ApplicationDetail
	pkg, err := readApplication(state, k, row)
	if err != nil {
		return detail, err
	}
	detail = projectApplication(pkg, row, state.sources[k.Repository].history[k.ID])
	// Resolve history only on detail, bounded to the signed listing limit.
	// Never present unrelated package revisions as upstream chart versions.
	current := pkg.Template.Spec.Distribution
	for _, pin := range detail.Versions {
		if ctx.Err() != nil {
			return client.ApplicationDetail{}, ctx.Err()
		}
		other := pkg
		if pin.Digest != k.Digest {
			prev := k
			prev.Version, prev.Digest = pin.Version, pin.Digest
			prior, err := prev.resolve(state)
			if err != nil {
				continue
			}
			other, err = readApplication(state, prev, prior)
			if err != nil {
				continue
			}
		}
		dist := other.Template.Spec.Distribution
		if dist.Repository != current.Repository || dist.Name != current.Name || other.Plan.Status != app.Eligible ||
			(other.Template.Spec.Compatibility.MinimumHost != "" && !compatible(other.Template.Spec.Compatibility.MinimumHost)) {
			continue
		}
		choice := client.ApplicationChartChoice{Version: pin.Version, Digest: pin.Digest, ChartVersion: dist.Version, ChartDigest: dist.ArchiveDigest}
		if other.Reference != nil {
			choice.AppVersion = other.Reference.PublicVersion()
		}
		detail.ChartChoices = append(detail.ChartChoices, choice)
	}
	if err := ctx.Err(); err != nil {
		return client.ApplicationDetail{}, err
	}
	return detail, nil
}

// VerifiedApplication holds an offline inventory artifact, not an installation grant.
type VerifiedApplication struct {
	Reference     *app.ChartReference `json:"chartReference,omitempty"`
	Template      app.Template        `json:"template"`
	Lock          app.Lock            `json:"lock"`
	Documentation string              `json:"documentation"`
	Report        app.Report          `json:"report"`
	Plan          app.Plan            `json:"simulation"`
}

func readApplication(state *directoryState, k ApplicationIdentity, row client.ApplicationSummary) (VerifiedApplication, error) {
	raw, err := readLimited(state.files, blob(k.Digest), app.MaxDocument)
	if err != nil || hash(raw) != k.Digest {
		return VerifiedApplication{}, ErrDetail
	}
	var pkg VerifiedApplication
	if app.Decode(raw, &pkg) != nil || pkg.Template.Validate() != nil || pkg.Lock.Validate(pkg.Template) != nil {
		return VerifiedApplication{}, ErrDetail
	}
	t := pkg.Template
	if t.Metadata.ID != k.ID || t.Metadata.Version != k.Version || row.Version == state.sources[k.Repository].history[k.ID][0].Version && (t.Metadata.Title != row.Title || !slices.Equal(t.Metadata.Categories, row.Categories)) {
		return VerifiedApplication{}, ErrDetail
	}

	return pkg, nil
}

// ApplicationSource comes from the verified directory, outside the signed
// package schema. A publisher cannot insert its own source identity.
type ApplicationSource struct {
	Equivalent         *Equivalent `json:"-"`
	Signer, RootDigest string
	RootRevision       int
}

// Resolve rechecks the selected artifact and its source for scoped planning.
func (d *Discovery) Resolve(ctx context.Context, k ApplicationIdentity) (VerifiedApplication, ApplicationSource, error) {
	// Never use a cached listing as installation authority. Reverify the
	// mounted roots even during the discovery polling interval.
	if d.mount != nil {
		if err := d.Refresh(ctx, d.mount, d.policy); err != nil {
			return VerifiedApplication{}, ApplicationSource{}, err
		}
	}
	state := d.current()
	row, err := k.resolve(state)
	if err != nil {
		return VerifiedApplication{}, ApplicationSource{}, err
	}
	pkg, err := readApplication(state, k, row)
	if err != nil {
		return VerifiedApplication{}, ApplicationSource{}, err
	}
	if ctx.Err() != nil {
		return VerifiedApplication{}, ApplicationSource{}, ctx.Err()
	}
	if d.current().revision != state.revision {
		return VerifiedApplication{}, ApplicationSource{}, ErrCursor
	}
	source := state.sources[k.Repository]
	return pkg, ApplicationSource{Equivalent: state.equivalent(k, pkg), Signer: source.signer, RootDigest: source.hash, RootRevision: source.root.Revision}, nil
}

func projectApplication(pkg VerifiedApplication, row client.ApplicationSummary, versions []client.ApplicationVersion) client.ApplicationDetail {
	t := pkg.Template
	detail := client.ApplicationDetail{UpstreamStable: t.Spec.Distribution.UpstreamStable, Website: t.Metadata.Website, Guidance: applicationGuidance(t), Versions: versions, Summary: row, Description: t.Metadata.Description, Documentation: t.Metadata.Documentation, Profiles: []string{}, Fields: []client.ApplicationField{}, Reconcilers: t.Spec.Compatibility.Reconcilers, Evidence: []string{"Catalog signature and package digest verified."}, Lifecycle: []string{}}
	if pkg.Reference != nil {
		detail.AppVersion = pkg.Reference.PublicVersion()
	}
	for _, p := range t.Spec.Deployment.Profiles {
		detail.Profiles = append(detail.Profiles, p.ID)
		for _, f := range p.Configuration.Inputs {
			field := client.ApplicationField{HelmPath: f.EditablePath(), Profile: p.ID, Id: f.ID, Type: f.Type, Label: f.Label, Help: f.Help, Required: f.Required, Choices: f.Choices, Minimum: f.Minimum, Maximum: f.Maximum, RequiredKeys: f.RequiredKeys}
			if pkg.Reference != nil && len(field.HelmPath) > 0 {
				field.ChartDefaultJson = pkg.Reference.PublicDefault(p.ID, f)
			}
			if f.When != nil {
				field.ConditionField = f.When.Field
				v, _ := json.Marshal(f.When.Equals)
				field.ConditionEqualsJson = string(v)
			}
			if f.Default != nil {
				v, _ := json.Marshal(f.Default)
				field.DefaultJson = string(v)
			}
			detail.Fields = append(detail.Fields, field)
		}
		for _, ref := range p.Credentials {
			detail.Fields = append(detail.Fields, client.ApplicationField{Profile: p.ID, Id: ref.ID, Label: ref.Purpose, Help: "The plan checks the Secret approved for this namespace.", Type: "existingSecret", Required: true, RequiredKeys: ref.RequiredKeys})
		}
		for _, id := range p.Lifecycle.RetainExistingClaims {
			detail.Lifecycle = append(detail.Lifecycle, p.ID+": retain "+id)
		}
	}

	for _, image := range pkg.Lock.Images {
		_, digest, _ := strings.Cut(image.Ref, "@")
		detail.Guidance.ImageDigests = append(detail.Guidance.ImageDigests, digest)
	}
	return detail
}
