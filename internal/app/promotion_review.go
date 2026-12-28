package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const promotionPath = "/api/v1/namespaces/{ns}/promotions"
const promotionApplyRoute = "POST " + promotionPath + "/apply"
const promotionReviewTTL = promotionDescriptorTTL

type promotionInput struct {
	SourceID        string `json:"sourceId,omitempty"`
	SourceNamespace string `json:"sourceNamespace,omitempty"`
	SourceName      string `json:"sourceName,omitempty"`
	SourceUID       string `json:"sourceUid,omitempty"`
	SourceContainer string `json:"sourceContainer,omitempty"`
	DestinationID   string `json:"destinationId,omitempty"`
	Name            string `json:"name,omitempty"`
	UID             string `json:"uid,omitempty"`
	Container       string `json:"container,omitempty"`
	ReviewID        string `json:"reviewId,omitempty"`
	RequestID       string `json:"requestId,omitempty"`
	Confirmation    string `json:"confirmation,omitempty"`
	ReverseOf       string `json:"reverseOf,omitempty"`
}

type promotionReport struct {
	Source         *promotionDescriptor `json:"source,omitempty"`
	DestinationID  string               `json:"destinationId"`
	Namespace      string               `json:"namespace"`
	Name           string               `json:"name"`
	UID            string               `json:"uid"`
	Container      string               `json:"container"`
	CurrentImage   string               `json:"currentImage"`
	ProposedImage  string               `json:"proposedImage"`
	Owner          string               `json:"owner"`
	Phase          string               `json:"phase"`
	ReviewID       string               `json:"reviewId,omitempty"`
	ExpiresAt      string               `json:"expiresAt,omitempty"`
	RequestID      string               `json:"requestId,omitempty"`
	Blockers       []string             `json:"blockers,omitempty"`
	Retained       []string             `json:"retained,omitempty"`
	Checks         []string             `json:"checks,omitempty"`
	Message        string               `json:"message,omitempty"`
	CanReverse     bool                 `json:"canReverse,omitempty"`
	ProposalURL    string               `json:"proposalUrl,omitempty"`
	PlatformDigest string               `json:"platformDigest,omitempty"`
	Confirmation   string               `json:"confirmation,omitempty"`
}

type promotionEngine struct {
	server  *Server
	updates *imageUpdateEngine
	db      state.Store
	mu      sync.Mutex
	reviews map[string]promotionReview
}

type promotionSession struct {
	engine     *promotionEngine
	r          *http.Request
	http       *http.Client
	ctx        context.Context
	updates    *imageUpdateSession
	access     diagnosticAccess
	ns, siteID string
	scope      string
	protected  bool
}

type promotionReview struct {
	Scope, Intent, Binding string
	Expires                time.Time
	Report                 promotionReport
	Step                   imageUpdateStep
	Evidence, Prior        promotionEvidence
	Probes                 []string
}

func newPromotionEngine(s *Server) *promotionEngine {
	e := &promotionEngine{server: s, updates: newImageUpdateEngine(s), reviews: make(map[string]promotionReview)}
	e.db = e.updates.db
	return e
}

func (s *Server) registerPromotions(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	// Bound expensive registry, Kubernetes and route reads per installation.
	slots := make(chan struct{}, 2)
	newPromotionEngine(s).registerRoutes(func(pattern string, write bool, action func(http.ResponseWriter, *http.Request, *http.Client) error) {
		route(pattern, write, func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
				return action(w, r, h)
			default:
				return kube.E(429, "Promotion checks are busy. Try again shortly.")
			}
		})
	})
}

func (e *promotionEngine) registerRoutes(route func(string, bool, func(http.ResponseWriter, *http.Request, *http.Client) error)) {
	route("GET "+promotionFederationExport, false, e.export)
	route("POST "+promotionPath+"/export", false, e.export)
	route("POST "+promotionPath+"/review", false, e.handle("review"))
	route(promotionApplyRoute, true, e.handle("apply"))
	route("GET "+promotionPath+"/operations/{id}", false, e.handle("status"))
}

func (s *Server) promotionAccess(r *http.Request) bool {
	return s.Modules.Enabled("workloads") &&
		(s.Mode == "local" || s.Mode == "managed" && s.principal(r).role == "administrator")
}

func (e *promotionEngine) connect(r *http.Request, h *http.Client, ns, siteID string) (*promotionSession, error) {
	if !kube.Label(ns) {
		return nil, kube.E(400, "Choose an application namespace.")
	}
	s := e.server
	access, err := s.operationsAccess(r, ns)
	if err != nil {
		return nil, err
	}
	ctx := r.Context()
	clients := kube.NewClients(s.Cluster.Base, h)
	appsAPI, err := clients.AppsV1()
	if err != nil {
		return nil, diagnosticReadError(err, "Deployment API unavailable.")
	}
	api, err := clients.CoreV1()
	if err != nil {
		return nil, diagnosticReadError(err, "Namespace API unavailable.")
	}
	n, err := api.Namespaces().Get(ctx, ns, meta.GetOptions{})
	if err != nil {
		return nil, diagnosticReadError(err, "Namespace unavailable.")
	}
	if !storageIdentity(n, "", ns) || n.DeletionTimestamp != nil || n.Status.Phase != core.NamespaceActive {
		return nil, kube.E(409, "The namespace is inactive or its identity could not be verified.")
	}
	q := &promotionSession{engine: e, r: r, http: h, ctx: ctx, ns: ns, siteID: siteID, access: access,
		protected: reservedNamespace(ns) || policyNamespaceProtected(n)}
	actor := s.principal(r)
	q.scope = sgDigest([]string{"promotion", siteID, s.Cluster.Base, s.Mode, actor.actor, actor.role, ns, string(n.UID)})
	q.updates = &imageUpdateSession{imageUpdateEngine: e.updates, r: r, core: api, deployments: appsAPI.Deployments(ns),
		namespaceID: string(n.UID), workloadRequest: workloadRequest{ctx: ctx, ns: ns, clients: clients}}
	return q, nil
}

func (e *promotionEngine) handle(action string) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, h *http.Client) error {
		s := e.server
		if !s.promotionAccess(r) || s.fleetAudience(r) != "" {
			return kube.E(403, "Use an administrator session at the destination installation.")
		}
		if r.URL.RawQuery != "" {
			return kube.E(400, "Unexpected promotion query options.")
		}
		if action == "apply" && !slices.Equal(r.Header.Values("X-ClusterDesk-Request"), []string{"1"}) {
			return kube.E(403, "Promotion apply requires the Cluster Desk request header.")
		}
		local, err := s.fleetLocal()
		if err != nil {
			return err
		}
		ns := r.PathValue("ns")
		var in promotionInput
		if action != "status" {
			if err := decodeLimit(w, r, &in, 4096); err != nil {
				return err
			}
			if err := validatePromotionInput(action, ns, in); err != nil {
				return err
			}
			if in.DestinationID != local.ID {
				return kube.E(409, "Open the selected destination installation before reviewing or applying a promotion.")
			}
		}
		q, err := e.connect(r, h, ns, local.ID)
		if err != nil {
			return err
		}
		var out promotionReport
		switch action {
		case "review":
			out, err = q.review(in)
		case "apply":
			if !q.writable() {
				return kube.E(403, "Promotion apply requires enabled writes, an allowed namespace and persistent receipts.")
			}
			if !s.Desk.lifecycleWrites.TryLock() {
				return kube.E(409, "Another application lifecycle change is active. Check the receipt before retrying.")
			}
			defer s.Desk.lifecycleWrites.Unlock()
			out, err = q.apply(in, w.Header().Get("X-Request-ID"))
		case "status":
			out, err = q.status(r.PathValue("id"))
		}
		if err != nil {
			return err
		}
		created(w, out.Name)
		if action == "review" {
			s.promotionActivity(r, w, q.ns, out.Name, "promotion review "+out.Phase)
		}
		w.Header().Set("Cache-Control", "no-store")
		output(w, http.StatusOK, out)
		return nil
	}
}

func validatePromotionInput(action, ns string, in promotionInput) error {
	bad := kube.E(400, "Choose exact source and destination identities, a container and a matching destination confirmation.")
	if !kube.Label(in.DestinationID) || !validPromotionTarget(in.Name, in.UID, in.Container) {
		return bad
	}
	if in.ReverseOf != "" {
		if !kube.Label(in.ReverseOf) || in.SourceID != "" || in.SourceNamespace != "" || in.SourceName != "" || in.SourceUID != "" || in.SourceContainer != "" {
			return bad
		}
	} else if !kube.Label(in.SourceID) || !kube.Label(in.SourceNamespace) || !validPromotionTarget(in.SourceName, in.SourceUID, in.SourceContainer) {
		return bad
	}
	if action == "apply" {
		if _, err := hex.DecodeString(in.ReviewID); len(in.ReviewID) != 32 || err != nil || !kube.Label(in.RequestID) || in.RequestID == in.ReverseOf || in.Confirmation != in.DestinationID+"/"+ns {
			return bad
		}
	} else if in.ReviewID != "" || in.RequestID != "" || in.Confirmation != "" {
		return bad
	}
	return nil
}

func promotionIntent(in promotionInput) string {
	in.ReviewID, in.RequestID, in.Confirmation = "", "", ""
	return sgDigest(in)
}

func (q *promotionSession) writable() bool {
	s := q.engine.server
	return !q.protected && q.engine.db != nil && s.Desk != nil && s.Desk.path != "" &&
		os.Getenv("CLUSTERDESK_PROMOTIONS") == "true" && s.permitWrite(q.r, promotionApplyRoute)
}

type destinationSnapshot struct {
	Probes     []string
	Required   []string
	Slots      []promotionBinding
	Binding    string
	Retained   []string
	Policy     []string
	Routes     bool
	Persistent bool
}

type promotionPlan struct {
	Retained, Blockers []string
	PlatformDigest     string
}

func comparePromotion(src promotionDescriptor, dst destinationSnapshot, e promotionEvidence) promotionPlan {
	p := promotionPlan{Retained: []string{"Destination namespace, replica settings and workload configuration remain local."}}
	p.Retained = append(p.Retained, dst.Retained...)
	p.Blockers = append(p.Blockers, dst.Policy...)
	for _, binding := range src.RequiredBindings {
		if !slices.Contains(dst.Slots, binding) {
			message := "The target container needs a local " + promotionSlotLabels[binding.Kind] + " for each required source slot."
			if !slices.Contains(p.Blockers, message) {
				p.Blockers = append(p.Blockers, message)
			}
		}
	}
	if len(dst.Policy) > 0 {
		return p
	}
	if len(dst.Required) == 0 {
		p.Blockers = append(p.Blockers, "Required destination Linux platforms could not be determined.")
	}
	for _, arch := range dst.Required {
		if !slices.Contains(src.Platforms, arch) || e.Platforms[arch] == "" {
			p.Blockers = append(p.Blockers, "Choose an approved release with a verified linux/"+arch+" manifest.")
		} else if len(dst.Required) == 1 {
			p.PlatformDigest = e.Platforms[arch]
		}
	}
	return p
}

func (q *promotionSession) review(in promotionInput) (promotionReport, error) {
	t := client.ImageTarget{Name: in.Name, UID: in.UID, Container: in.Container}
	dep, err := q.deployment(t)
	if err != nil {
		return promotionReport{}, err
	}
	raw := (proposalLive{dep: dep}).image(t.Container)
	owner, _ := updateOwner(dep)
	out := promotionReport{DestinationID: q.siteID, Namespace: q.ns, Name: t.Name, UID: t.UID, Container: t.Container, Owner: owner, Phase: "blocked"}
	if _, ok := parseUpdateImage(raw); ok {
		out.CurrentImage = raw
	}
	if in.ReverseOf == "" && in.SourceID == q.siteID && in.SourceNamespace == q.ns && in.SourceUID == t.UID && in.SourceContainer == t.Container {
		return out.block("Choose another Deployment or container as the promotion source."), nil
	}
	var descriptor promotionDescriptor
	var prior promotionRecord
	if in.ReverseOf != "" {
		prior, err = q.load(in.ReverseOf)
		if err != nil {
			return out, err
		}
		observed, _ := q.observe(prior)
		if !observed.CanReverse || prior.Review.Report.UID != t.UID || prior.Review.Report.Container != t.Container {
			return out.block("The previous known-good image cannot be reversed on the current workload and owner."), nil
		}
		ref, _ := parseUpdateImage(prior.Review.Report.CurrentImage)
		for arch := range prior.Review.Prior.Platforms {
			descriptor.Platforms = append(descriptor.Platforms, arch)
		}
		slices.Sort(descriptor.Platforms)
		descriptor.Image, descriptor.IndexDigest = prior.Review.Report.CurrentImage, ref.digest
	} else {
		descriptor, err = q.source(in)
		if err != nil {
			return out.block(promotionError(err, "The source could not be revalidated. Comparison remains read-only.")), nil
		}
		out.Source = &descriptor
	}
	out.ProposedImage = descriptor.Image
	if out.CurrentImage == out.ProposedImage {
		return out.block("The selected destination container already uses this image."), nil
	}
	if q.protected {
		return out.block("The destination namespace is protected from promotion writes."), nil
	}
	if dep.Spec.Replicas == nil || *dep.Spec.Replicas < 1 || dep.Spec.Paused {
		return out.block("Resume the Deployment and retain at least one replica before promotion."), nil
	}
	dst, err := q.destination(dep, out.ProposedImage)
	if err != nil {
		return out.block(promotionError(err, "Destination bindings or policy evidence are incomplete.")), nil
	}
	dst.Slots, err = requiredPromotionBindings(dep, t.Container)
	if err != nil {
		return out.block(promotionError(err, "Destination container bindings are incomplete.")), nil
	}
	evidence, plan := q.compare(descriptor, dst)
	out.Retained, out.PlatformDigest = plan.Retained, plan.PlatformDigest
	if len(plan.Blockers) > 0 {
		return out.block(plan.Blockers...), nil
	}
	// A multi-resource Git stack needs its owner's transformation. Return
	// the reviewed component and pinned digest without an apply capability.
	if owner == "flux" && (dep.Labels[stackNameKey] != "" || dep.Annotations[stackOwnerKey] != "") {
		out.Owner = "flux-stack"
		out = out.block("The stack owner must review the image change in Git. No cluster change or pull request was submitted.")
		out.Message = "Export the comparison and update the owning manifest."
		return out, nil
	}
	step, err := q.reviewOwner(dep, t, out.ProposedImage, in.ReverseOf)
	if err != nil {
		return out.block(promotionError(err, "The destination owner could not review this image change.")), nil
	}
	// A currently healthy, immutable destination image can be used for
	// recovery. A mutable tag, unavailable registry or unverified rollout
	// never becomes a known-good recovery point.
	previous := promotionEvidence{}
	if ref, valid := parseUpdateImage(out.CurrentImage); valid && ref.digest != "" && !dst.Persistent {
		checked, err := q.registryEvidence(ref, dst.Required)
		if err == nil && q.knownGood(dep, t.Container, out.CurrentImage, checked) == nil {
			previous = checked
		}
	}
	out.Checks = []string{"The source digest and required destination platform manifests were verified.",
		"The retained destination bindings, namespace policy and rollout capacity were checked."}
	if len(previous.Platforms) > 0 {
		out.Checks = append(out.Checks, "The previous destination image was verified for a separate recovery review.")
	} else {
		out.Checks = append(out.Checks, "A previous known-good image could not be established for automatic recovery review.")
	}
	if owner == "flux" {
		out.Checks = append(out.Checks, "The owning Git source was verified. A draft needs review and merge before Flux can apply it.")
	} else {
		out.Checks = append(out.Checks, "Kubernetes dry-run admitted a change to the selected image field.")
	}
	if !q.writable() {
		return out.block("Destination apply is disabled or persistent promotion receipts are unavailable."), nil
	}
	expires := time.Now().UTC().Add(promotionReviewTTL)
	if out.Source != nil {
		sourceExpiry, _ := time.Parse(time.RFC3339, out.Source.ExpiresAt)
		if sourceExpiry.Before(expires) {
			expires = sourceExpiry
		}
	}
	if !time.Now().Before(expires) {
		return out.block("Source evidence expired during review. Refresh the comparison."), nil
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return out, promotionStoreError()
	}
	out.Phase, out.ReviewID, out.ExpiresAt = "reviewed", hex.EncodeToString(nonce[:]), expires.Format(time.RFC3339)
	out.Confirmation = q.siteID + "/" + q.ns
	out.Message = "Review the image and retained destination settings before confirming."
	q.engine.mu.Lock()
	defer q.engine.mu.Unlock()
	for id, old := range q.engine.reviews {
		if !time.Now().Before(old.Expires) {
			delete(q.engine.reviews, id)
		}
	}
	if len(q.engine.reviews) >= 128 {
		return out, kube.E(429, "Too many active promotion reviews. Wait for an older review to expire.")
	}
	q.engine.reviews[out.ReviewID] = promotionReview{q.scope, promotionIntent(in), dst.Binding, expires, out, step, evidence, previous, dst.Probes}
	return out, nil
}

func (r promotionReport) block(reasons ...string) promotionReport {
	r.Phase, r.Message = "blocked", "Review the evidence and resolve the blockers before applying this change."
	r.Blockers = append(r.Blockers, reasons...)
	return r
}

func (q *promotionSession) compare(d promotionDescriptor, dst destinationSnapshot) (promotionEvidence, promotionPlan) {
	ref, _ := parseUpdateImage(d.Image)
	if len(dst.Policy) > 0 || len(dst.Required) == 0 {
		return promotionEvidence{}, comparePromotion(d, dst, promotionEvidence{})
	}
	evidence, err := q.registryEvidence(ref, dst.Required)
	if err != nil {
		dst.Policy = append(dst.Policy, promotionError(err, "Destination registry verification is unavailable."))
	}
	return evidence, comparePromotion(d, dst, evidence)
}

func (q *promotionSession) reviewOwner(dep *apps.Deployment, t client.ImageTarget, next, reverse string) (imageUpdateStep, error) {
	item := imageUpdateItem(dep, t)
	step := imageUpdateStep{Item: item, BeforeGeneration: dep.Generation}
	step.Item.CandidateImage = next
	step.Manager = "clusterdesk-promotion-review"
	switch item.Owner {
	case "standalone":
		if err := q.updates.require("apps", "deployments", "patch", dep.Name); err != nil {
			return step, err
		}
		if err := q.updates.standaloneUpdateOwner(dep); err != nil {
			return step, err
		}
		if err := q.updates.bindStackImage(dep, &step); err != nil {
			return step, kube.E(409, "Review the selected component through its owning stack.")
		}
		admitted, err := q.updates.patchImage(dep, &step, true)
		if err != nil {
			return step, err
		}
		step.ExpectedSpec = sgDigest(admitted.Spec)
	case "flux":
		proposal, err := q.updates.updateProposal()
		if err != nil {
			return step, err
		}
		if dep.Labels[stackNameKey] != "" || dep.Annotations[stackOwnerKey] != "" {
			return step, kube.E(409, "This Git stack requires an owner-reviewed image change. Use the verified source image in its owning repository.")
		}
		in := step.proposalInput(false)
		if reverse != "" {
			prior, err := q.load(reverse)
			if err != nil {
				return step, err
			}
			in.Image, in.ReverseOf = "", prior.Review.Step.GitRequest
		}
		var r client.WorkloadProposal
		if err := proposal.propose(in, &r, false); err != nil {
			return step, err
		}
		step.GitRequest, step.GitReview = r.RequestId, r.ReviewId
		nextSpec := dep.Spec.DeepCopy()
		for i := range nextSpec.Template.Spec.Containers {
			if nextSpec.Template.Spec.Containers[i].Name == t.Container {
				nextSpec.Template.Spec.Containers[i].Image = next
			}
		}
		step.ExpectedSpec = sgDigest(*nextSpec)
	default:
		return step, kube.E(409, "Use the workload's owning release or controller for this reviewed image. Promotion cannot submit that ownership type.")
	}
	return step, nil
}

func (s *Server) promotionActivity(r *http.Request, w http.ResponseWriter, namespace, name, action string) {
	if s.Activity == nil {
		return
	}
	_ = s.Activity.record(ActivityEntry{Time: time.Now().UTC(), Actor: s.principal(r).actor,
		Namespace: namespace, Resource: name, Action: action, Status: http.StatusOK, RequestID: w.Header().Get("X-Request-ID")})
}
