package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	typedapps "k8s.io/client-go/kubernetes/typed/apps/v1"
	typedcore "k8s.io/client-go/kubernetes/typed/core/v1"
)

const imageUpdatesPath = "/api/v1/namespaces/{ns}/image-updates"
const imageUpdatePrefix = "image-update/"
const imageUpdateRetain = 30 * 24 * time.Hour

type imageUpdateEngine struct {
	server    *Server
	gitConfig func() (client.GitConnection, gitvm.Git)
	db        state.Store
	mu        sync.Mutex
	reviews   map[string]imageUpdateReview
	active    map[string]struct{}
}

type imageUpdateSession struct {
	workloadRequest
	*imageUpdateEngine
	r           *http.Request
	core        typedcore.CoreV1Interface
	deployments typedapps.DeploymentInterface
	namespaceID string
	scope       string
	writable    bool
}

type imageUpdateReview struct {
	scope, intent, confirmation, sourceVersion string
	expires                                    time.Time
	record                                     imageUpdateRecord
}

type imageUpdateStep struct {
	Stack                      *stackImageBinding
	Item                       client.ImageCandidate
	BeforeGeneration, Admitted int64
	ProtectionGeneration       int64
	ExpectedSpec               string
	Reference, RouteUID        string
	Children                   []string
	GitRequest, GitReview      string
	Manager                    string
	Attempted                  bool
	ObservedAt                 time.Time
}

type imageUpdateRecord struct {
	ID, Intent, Review, Action, Parent, Successor string
	Steps                                         []imageUpdateStep
	Created, Updated                              time.Time
	Terminal                                      bool
}

func (s *Server) registerImageUpdates(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	newImageUpdateEngine(s).registerRoutes(route)
}

func newImageUpdateEngine(s *Server) *imageUpdateEngine {
	e := &imageUpdateEngine{server: s, reviews: make(map[string]imageUpdateReview), active: make(map[string]struct{}), gitConfig: gitConfig}
	if s.Desk != nil {
		e.db = s.Desk.db
	}
	return e
}

func (e *imageUpdateEngine) registerRoutes(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	for _, name := range []string{"inventory", "status", "check", "review", "apply"} {
		pattern := "POST " + imageUpdatesPath + "/" + name
		switch name {
		case "inventory":
			pattern = "GET " + imageUpdatesPath
		case "status":
			pattern = "GET " + imageUpdatesPath + "/operations/{id}"
		}
		route(pattern, name == "review" || name == "apply", func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
			return e.handle(w, r, h, name)
		})
	}
}

func (e *imageUpdateEngine) handle(w http.ResponseWriter, r *http.Request, h *http.Client, action string) error {
	ns, s := r.PathValue("ns"), e.server
	if !kube.Label(ns) {
		return kube.E(400, "Choose an application namespace.")
	}
	if _, err := s.operationsAccess(r, ns); err != nil {
		return err
	}
	if !s.Modules.Enabled("workloads") {
		return kube.E(403, "The workload module is disabled.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	q := &imageUpdateSession{imageUpdateEngine: e, r: r, workloadRequest: workloadRequest{ctx: ctx, ns: ns, clients: kube.NewClients(s.Cluster.Base, h)}}
	q.writable = os.Getenv("CLUSTERDESK_IMAGE_UPDATES") == "true" && !reservedNamespace(ns) &&
		s.permitWrite(r, "POST "+imageUpdatesPath+"/apply") && (s.Mode != "managed" || s.principal(r).role == "administrator") && e.db != nil && s.Desk.path != ""
	if (action == "apply" || action == "review") && !q.writable {
		return kube.E(403, "Image changes require an enabled write switch, namespace authority and persistent receipts.")
	}
	if action == "apply" && !slices.Equal(r.Header.Values("X-ClusterDesk-Request"), []string{"1"}) {
		return kube.E(403, "Image update apply requires the Cluster Desk request header.")
	}

	var in client.ImageUpdateRequest
	if action != "inventory" && r.URL.RawQuery != "" {
		return kube.E(400, "Unexpected image update query options.")
	}
	if r.Method == "POST" {
		if err := decodeLimit(w, r, &in, 32<<10); err != nil {
			return err
		}
		if err := validateImageUpdateInput(&in, action); err != nil {
			return err
		}
	}
	api, err := q.clients.AppsV1()
	if err != nil {
		return diagnosticReadError(err, "Deployment API unavailable.")
	}
	q.deployments = api.Deployments(ns)
	q.core, err = q.clients.CoreV1()
	if err != nil {
		return diagnosticReadError(err, "Namespace API unavailable.")
	}
	n, err := q.core.Namespaces().Get(q.ctx, ns, meta.GetOptions{})
	if err != nil {
		return diagnosticReadError(err, "Application namespace unavailable.")
	}
	if !storageIdentity(n, "", ns) || n.Status.Phase != "Active" || n.DeletionTimestamp != nil {
		return imageUpdateConflict()
	}
	if policyNamespaceProtected(n) {
		q.writable = false
		if action == "review" || action == "apply" {
			return kube.E(403, "This namespace is protected from image changes.")
		}
	}
	q.namespaceID = string(n.UID)
	q.scope = s.imageUpdateScope(r, ns, q.namespaceID)

	var out client.ImageUpdateReport
	switch action {
	case "inventory":
		out, err = q.inventory()
	case "check":
		out, err = q.check(in)
	case "review":
		out, err = q.review(in)
	case "apply":
		if !s.Desk.lifecycleWrites.TryLock() {
			return kube.E(409, "A stack or image change is active. Reopen the receipt before retrying.")
		}
		defer s.Desk.lifecycleWrites.Unlock()
		out, err = q.apply(in)
	case "status":
		out, err = q.status(r.PathValue("id"))
	}
	if err != nil {
		return err
	}
	if rec, ok := w.(*activityWriter); ok && action == "apply" {
		rec.action = "image-update-" + in.Action + "-" + out.Phase
		rec.operation = in.RequestId
		created(w, in.RequestId)
	}
	return diagnosticOutput(q.ctx, w, out)
}

func validateImageUpdateInput(in *client.ImageUpdateRequest, endpoint string) error {
	bad := kube.E(400, "Check the image update action, selection and request fields.")
	if in.Action == "" {
		in.Action = "update"
	}
	switch in.Action {
	case "update":
		if in.OperationId != "" || len(in.Targets) == 0 {
			return bad
		}
	case "retry", "skip", "reverse":
		if endpoint == "check" || !kube.Label(in.OperationId) || in.Action != "reverse" && len(in.Targets) != 0 {
			return bad
		}
	default:
		return bad
	}
	limit := updateBatchLimit
	if endpoint == "check" {
		limit = updateCheckLimit
	}
	if len(in.Targets) > limit {
		return kube.E(400, "Select fewer containers for this request.")
	}
	targets := map[string]bool{}
	for _, t := range in.Targets {
		key := t.Name + "/" + t.Container
		if !validImageUpdateTarget(t) || targets[key] {
			return bad
		}
		targets[key] = true
	}
	if endpoint == "apply" {
		if !kube.Label(in.RequestId) || in.ReviewId == "" || len(in.ReviewId) > 128 ||
			in.Confirmation == "" || len(in.Confirmation) > 256 || in.RequestId == in.OperationId {
			return bad
		}
	} else if in.RequestId != "" || in.ReviewId != "" || in.Confirmation != "" {
		return bad
	}
	return nil
}

func (q *imageUpdateSession) require(group, resource, verb, name string) error {
	allowed, err := q.allowed(group, resource, verb, name)
	if err != nil {
		return diagnosticReadError(err, "Kubernetes permission evidence is unavailable.")
	}
	if !allowed {
		return kube.E(403, "Kubernetes denied permission to "+verb+" "+resource+".")
	}
	return nil
}

func imageUpdateConflict() error {
	return kube.E(409, "Image review, live identity or ownership changed. Check the selected images and review again.")
}

func (q *imageUpdateSession) report(phase string) client.ImageUpdateReport {
	return client.ImageUpdateReport{Namespace: q.ns, Items: []client.ImageCandidate{}, Phase: phase, Writable: q.writable}
}

func (q *imageUpdateSession) inventory() (client.ImageUpdateReport, error) {
	out := q.report("inventory")
	params, err := url.ParseQuery(q.r.URL.RawQuery)
	if err != nil {
		return out, kube.E(400, "Invalid inventory query options.")
	}
	for k, values := range params {
		if k != "continue" || len(values) != 1 {
			return out, kube.E(400, "Unexpected inventory query options.")
		}
	}
	// Use the API's resourceVersion-bound continue token. Sign the projected
	// container offset and upstream cursor with the scoped process key.
	type pageCursor struct {
		Kube string
		Skip int
		RV   string
	}
	cursor := pageCursor{}
	if token := params.Get("continue"); token != "" {
		raw, signature, ok := strings.Cut(token, ".")
		decoded, err := base64.RawURLEncoding.DecodeString(raw)
		if !ok || len(token) > 8192 || err != nil || lbToken([]string{"image-update-inventory", q.scope, raw}) != signature ||
			json.Unmarshal(decoded, &cursor) != nil || cursor.Skip < 0 {
			return out, kube.E(400, "The image inventory continuation is invalid.")
		}
	}
	page, err := q.deployments.List(q.ctx, meta.ListOptions{Continue: cursor.Kube, Limit: 50})
	if err != nil {
		return out, diagnosticReadError(err, "Deployment inventory unavailable.")
	}
	if page.Items == nil || len(page.Items) > 50 || page.ResourceVersion == "" || cursor.RV != "" && page.ResourceVersion != cursor.RV || page.Continue != "" && page.Continue == cursor.Kube {
		return out, imageUpdateConflict()
	}
	profiles, err := q.server.imageProfiles(q.ns)
	if err != nil {
		out.Blockers = append(out.Blockers, "Registry profiles are unavailable.")
	}
	encodedCursor := func(cursor pageCursor) string {
		body, _ := json.Marshal(cursor)
		raw := base64.RawURLEncoding.EncodeToString(body)
		return raw + "." + lbToken([]string{"image-update-inventory", q.scope, raw})
	}
	preferences := q.preferences()
	positions, nameSet, uidSet := 0, map[string]bool{}, map[string]bool{}
	for i := range page.Items {
		d := &page.Items[i]
		if !diagnosticIdentity(d, q.ns, "") || nameSet[d.Name] || uidSet[string(d.UID)] {
			return out, imageUpdateConflict()
		}
		nameSet[d.Name], uidSet[string(d.UID)] = true, true
		for _, c := range d.Spec.Template.Spec.Containers {
			positions++
			if positions <= cursor.Skip {
				continue
			}
			if len(out.Items) == 100 {
				out.Continuation = encodedCursor(pageCursor{cursor.Kube, positions - 1, page.ResourceVersion})
				return out, nil
			}
			target := client.ImageTarget{Name: d.Name, UID: string(d.UID), Container: c.Name, Policy: "patch"}
			item := imageUpdateItem(d, target)
			if ref, ok := parseUpdateImage(item.Component.Image); ok {
				if profile, visible := visibleImageProfile(profiles, q.ns, ref, ""); visible {
					item.Target.Profile = profile.ID
				}
			}
			applyImageUpdatePreference(&item, preferences)
			out.Items = append(out.Items, item)
		}
	}
	if page.Continue != "" {
		out.Continuation = encodedCursor(pageCursor{page.Continue, 0, page.ResourceVersion})
	}
	return out, nil
}

func (q *imageUpdateSession) check(in client.ImageUpdateRequest) (client.ImageUpdateReport, error) {
	out := q.report("checked")
	check, err := q.candidateChecks()
	if err != nil {
		return out, err
	}
	for _, row := range check.batch(in.Targets) {
		out.Items = append(out.Items, row.item)
	}
	return out, nil
}

func imageUpdateIntent(in client.ImageUpdateRequest) string {
	return sgDigest([]any{in.Action, in.OperationId, in.Targets})
}

func (q *imageUpdateSession) review(in client.ImageUpdateRequest) (client.ImageUpdateReport, error) {
	out := q.report("reviewed")
	record, sourceVersion, err := q.planUpdate(in)
	if err != nil {
		return out, err
	}
	for _, step := range record.Steps {
		out.Items = append(out.Items, step.Item)
		if step.Item.State == "blocked" {
			out.Blockers = append(out.Blockers, step.Item.Component.Name+"/"+step.Item.Target.Container+": "+step.Item.Reason)
		}
	}
	if len(out.Blockers) > 0 {
		out.Phase = "blocked"
		return out, nil
	}
	if len(record.Steps) == 0 {
		out.Phase, out.Message = "blocked", "No eligible image changes were selected."
		return out, nil
	}
	now := time.Now()
	e := q.imageUpdateEngine
	e.mu.Lock()
	defer e.mu.Unlock()
	for key, review := range e.reviews {
		if !now.Before(review.expires) {
			delete(e.reviews, key)
		}
	}
	if len(e.reviews) >= 128 {
		return out, kube.E(429, "Too many open image update reviews. Wait for one to expire.")
	}
	out.ReviewId, out.Confirmation = deskID()+deskID(), q.ns+"/"+in.Action+"/"+strconv.Itoa(len(record.Steps))
	expires := now.Add(applicationLifetime)
	out.ExpiresAt = diagnosticStamp(expires)
	out.Message = "Review each image-only change, owner and previous digest."
	out.Recovery = "Image restoration cannot reverse application data changes. Review Recovery before a migration."
	e.reviews[out.ReviewId] = imageUpdateReview{q.scope, imageUpdateIntent(in), out.Confirmation, sourceVersion, expires, record}
	return out, nil
}

func (q *imageUpdateSession) key(id string) string {
	return imageUpdatePrefix + q.scope + "/" + id
}

func (q *imageUpdateSession) load(id string) (imageUpdateRecord, []byte, error) {
	var record imageUpdateRecord
	var body []byte
	if q.db == nil {
		return record, nil, nil
	}
	err := q.db.View(func(tx state.Tx) error {
		body = bytes.Clone(tx.Get(state.Meta, q.key(id)))
		if body != nil && (json.Unmarshal(body, &record) != nil || record.ID != id) {
			return imageUpdateConflict()
		}
		return nil
	})
	return record, body, err
}

// Reserve both the request ID and continuation of the previous operation in
// a single transaction. No upstream write occurs without the reservation.
func (q *imageUpdateSession) reserve(rec imageUpdateRecord, previousVersion string) error {
	return q.db.Update(func(tx state.Tx) error {
		if tx.Get(state.Meta, q.key(rec.ID)) != nil {
			return imageUpdateConflict()
		}
		var expired []string
		var superseded string
		var oldest time.Time
		count := 0
		if err := tx.EachPrefix(state.Meta, imageUpdatePrefix, func(key string, b []byte) error {
			var prior imageUpdateRecord
			if json.Unmarshal(b, &prior) != nil {
				return imageUpdateConflict()
			}
			if strings.HasPrefix(key, imageUpdatePrefix+q.scope+"/") && prior.Review == rec.Review {
				return imageUpdateConflict()
			}
			if prior.Terminal && rec.Created.Sub(prior.Updated) >= imageUpdateRetain && key != q.key(rec.Parent) {
				expired = append(expired, key)
			} else {
				count++
				if prior.Terminal && prior.Successor != "" && key != q.key(rec.Parent) && (superseded == "" || prior.Updated.Before(oldest)) {
					oldest, superseded = prior.Updated, key
				}
			}
			return nil
		}); err != nil {
			return err
		}
		// Reserve continuation space. Allow an old, entirely pending 256-entry
		// journal one recovery transaction. It creates a superseded receipt
		// that subsequent continuations can compact under pressure.
		if count >= 224 && rec.Parent == "" {
			return kube.E(429, "New image batches are paused to preserve recovery space. Continue an existing operation or wait for receipt expiry.")
		}
		if count >= 256 && superseded != "" {
			expired = append(expired, superseded)
		} else if count > 256 {
			return kube.E(429, "The image update journal is full. Reopen a pending operation to check its current status.")
		}
		for _, key := range expired {
			if err := tx.Delete(state.Meta, key); err != nil {
				return err
			}
		}
		if rec.Parent != "" {
			key := q.key(rec.Parent)
			raw := tx.Get(state.Meta, key)
			var previous imageUpdateRecord
			if raw == nil || deskDigest(raw) != previousVersion || json.Unmarshal(raw, &previous) != nil || previous.Successor != "" {
				return imageUpdateConflict()
			}
			previous.Successor, previous.Updated, previous.Terminal = rec.ID, rec.Created, true
			if err := putRecord(tx, state.Meta, key, previous); err != nil {
				return err
			}
		}
		return putRecord(tx, state.Meta, q.key(rec.ID), rec)
	})
}

func (q *imageUpdateSession) save(rec *imageUpdateRecord) error {
	rec.Updated = time.Now().UTC()
	return q.db.Update(func(tx state.Tx) error {
		var current imageUpdateRecord
		if b := tx.Get(state.Meta, q.key(rec.ID)); b == nil || json.Unmarshal(b, &current) != nil || current.Review != rec.Review || current.Successor != "" {
			return imageUpdateConflict()
		}
		if len(current.Steps) != len(rec.Steps) {
			return imageUpdateConflict()
		}
		for i, step := range rec.Steps {
			if step.Admitted != 0 && current.Steps[i].Admitted == 0 {
				if err := step.syncStackImage(tx, true); err != nil {
					return err
				}
			}
		}
		return putRecord(tx, state.Meta, q.key(rec.ID), rec)
	})
}

func (q *imageUpdateSession) apply(in client.ImageUpdateRequest) (client.ImageUpdateReport, error) {
	out := q.report("blocked")
	intent := imageUpdateIntent(in)
	existing, _, err := q.load(in.RequestId)
	if err != nil {
		return out, err
	}
	if existing.ID != "" {
		if existing.Review != in.ReviewId || existing.Intent != intent || in.Confirmation != q.ns+"/"+in.Action+"/"+strconv.Itoa(len(existing.Steps)) {
			return out, imageUpdateConflict()
		}
		return q.replayUpdate(existing)
	}
	e := q.imageUpdateEngine
	e.mu.Lock()
	review, ok := e.reviews[in.ReviewId]
	e.mu.Unlock()
	if !ok || review.scope != q.scope || review.intent != intent || review.confirmation != in.Confirmation || !time.Now().Before(review.expires) {
		return out, imageUpdateConflict()
	}
	rec := review.record
	rec.ID, rec.Review, rec.Intent, rec.Created = in.RequestId, in.ReviewId, intent, time.Now().UTC()
	rec.Updated = rec.Created
	rec.Steps = slices.Clone(rec.Steps)
	if err := q.preflightUpdate(rec); err != nil {
		return out, err
	}
	if !time.Now().Before(review.expires) {
		return out, imageUpdateConflict()
	}
	e.mu.Lock()
	_, alreadyActive := e.active[q.key(rec.ID)]
	e.active[q.key(rec.ID)] = struct{}{}
	err = q.reserve(rec, review.sourceVersion)
	if err != nil && !alreadyActive {
		delete(e.active, q.key(rec.ID))
	} else if err == nil {
		delete(e.reviews, in.ReviewId)
	}
	e.mu.Unlock()
	if err != nil {
		if after, _, loadErr := q.load(in.RequestId); loadErr == nil && after.Review == in.ReviewId && after.Intent == intent {
			return q.reportUpdate(after)
		}
		return out, err
	}
	defer func() {
		e.mu.Lock()
		delete(e.active, q.key(rec.ID))
		e.mu.Unlock()
	}()
	if err := q.executeUpdate(&rec, review.expires); err != nil {
		return out, err
	}
	return q.reportUpdate(rec)
}

func (q *imageUpdateSession) status(id string) (client.ImageUpdateReport, error) {
	out := q.report("blocked")
	if !kube.Label(id) {
		return out, kube.E(400, "Invalid image update request ID.")
	}
	rec, _, err := q.load(id)
	if err != nil {
		return out, err
	}
	if rec.ID == "" {
		return out, kube.E(404, "Image update receipt unavailable for this namespace and actor.")
	}
	return q.reportUpdate(rec)
}

// An exact repeat can record newly observed progress. It never executes an
// unattempted step, contacts a writer or consumes a second review.
func (q *imageUpdateSession) replayUpdate(rec imageUpdateRecord) (client.ImageUpdateReport, error) {
	e, key := q.imageUpdateEngine, q.key(rec.ID)
	e.mu.Lock()
	_, active := e.active[key]
	if !active {
		e.active[key] = struct{}{}
	}
	e.mu.Unlock()
	if active {
		return q.reportUpdate(rec)
	}
	defer func() {
		e.mu.Lock()
		delete(e.active, key)
		e.mu.Unlock()
	}()
	latest, _, err := q.load(rec.ID)
	if err != nil {
		return q.report("blocked"), err
	}
	if latest.ID == "" || latest.Review != rec.Review || latest.Intent != rec.Intent {
		return q.report("blocked"), imageUpdateConflict()
	}
	observed, err := q.observeReceipt(latest)
	if err != nil {
		return q.report("blocked"), err
	}
	if !latest.Terminal && latest.Successor == "" {
		observed.Terminal = !slices.ContainsFunc(observed.Steps, func(step imageUpdateStep) bool {
			return step.Item.State != "verified" && step.Item.State != "skipped"
		})
		if sgDigest(latest) != sgDigest(observed) {
			if err := q.save(&observed); err != nil {
				return q.report("blocked"), err
			}
		}
	}
	return q.projectUpdate(observed), nil
}

func (q *imageUpdateSession) observeReceipt(rec imageUpdateRecord) (imageUpdateRecord, error) {
	rec.Steps = slices.Clone(rec.Steps)
	for i := range rec.Steps {
		step := &rec.Steps[i]
		if err := q.require("apps", "deployments", "get", step.Item.Target.Name); err != nil {
			return rec, err
		}
		if !rec.Terminal && rec.Successor == "" && step.Attempted && step.Item.State != "verified" {
			before := step.Item.State
			q.observeUpdate(step)
			if step.Item.State != before {
				step.ObservedAt = time.Now().UTC()
			}
		}
	}
	return rec, q.ctx.Err()
}

func (q *imageUpdateSession) reportUpdate(rec imageUpdateRecord) (client.ImageUpdateReport, error) {
	observed, err := q.observeReceipt(rec)
	if err != nil {
		return q.report("blocked"), err
	}
	return q.projectUpdate(observed), nil
}

func (q *imageUpdateSession) projectUpdate(rec imageUpdateRecord) client.ImageUpdateReport {
	out := q.report("completed")
	out.RequestId = rec.ID
	out.Recovery = "Image restoration cannot reverse data changes. Inspect Recovery and Rollouts before resuming."
	if rec.Successor != "" {
		out.Continuation = rec.Successor
		out.Message = "This operation has a continuation. Open the newer receipt for its progress."
		out.Recovery = "Open the continuation for current recovery options."
	}
	for _, step := range rec.Steps {
		step.Item.Admitted = new(step.Admitted != 0)
		out.Items = append(out.Items, step.Item)
		switch step.Item.State {
		case "blocked":
			out.Phase = "blocked"
			out.Message = step.Item.Reason
		case "pending", "rolling-out", "waiting-for-git":
			if out.Phase == "completed" {
				out.Phase = "running"
			}
		case "skipped":
			if out.Phase == "completed" {
				out.Phase = "skipped"
			}
		}
	}
	return out
}

// Keep preferences in the bounded receipt journal. Scan once per page
// and choose the latest verified policy for each authorized container UID.
func (q *imageUpdateSession) preferences() map[string]client.ImageTarget {
	out := map[string]client.ImageTarget{}
	if q.db == nil {
		return out
	}
	latest := map[string]time.Time{}
	_ = q.db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, imageUpdatePrefix+q.scope+"/", func(_ string, raw []byte) error {
			var rec imageUpdateRecord
			if json.Unmarshal(raw, &rec) != nil || rec.Action == "reverse" {
				return nil
			}
			for _, step := range rec.Steps {
				target := step.Item.Target
				key := target.UID + "/" + target.Container
				if step.Item.State == "verified" && rec.Updated.After(latest[key]) {
					out[key], latest[key] = target, rec.Updated
				}
			}
			return nil
		})
	})
	return out
}

func applyImageUpdatePreference(item *client.ImageCandidate, saved map[string]client.ImageTarget) {
	if target, ok := saved[item.Target.UID+"/"+item.Target.Container]; ok {
		item.Target.Policy, item.Target.Prerelease, item.Target.Route = target.Policy, target.Prerelease, target.Route
		if item.Target.Policy == "" || item.Target.Policy == "explicit" {
			item.Target.Policy = "patch"
		}
		if item.Target.Profile == "" {
			item.Target.Profile = target.Profile
		}
	}
}

// Preserve admission and read errors with definite authorization status.
func updateApplyError(err error) error {
	var upstream *kube.Error
	if errors.As(err, &upstream) && (upstream.Code == 403 || upstream.Code == 401) {
		return upstream
	}
	return imageUpdateConflict()
}
