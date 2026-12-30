package app

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	equality "k8s.io/apimachinery/pkg/api/equality"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"

	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
)

func (q *imageUpdateSession) planUpdate(in client.ImageUpdateRequest) (imageUpdateRecord, string, error) {
	rec := imageUpdateRecord{Action: in.Action, Parent: in.OperationId}
	if in.Action == "update" {
		checks, err := q.candidateChecks()
		if err != nil {
			return rec, "", err
		}
		seen := map[string]bool{}
		for _, row := range checks.batch(in.Targets) {
			step := q.prepareUpdate(row, 0)
			if seen[step.Item.Target.UID] {
				blockImageUpdate(&step.Item, "Review one named container per Deployment in each batch.")
			}
			seen[step.Item.Target.UID] = true
			rec.Steps = append(rec.Steps, step)
		}
		return rec, "", nil
	}
	prior, raw, err := q.load(in.OperationId)
	if err != nil {
		return rec, "", err
	}
	if prior.ID == "" {
		return rec, "", kube.E(404, "Image update operation not found for this actor and namespace.")
	}
	if prior.Successor != "" || q.isRunning(prior.ID) {
		return rec, "", imageUpdateConflict()
	}
	version := deskDigest(raw)
	for _, step := range prior.Steps {
		if err := q.require("apps", "deployments", "get", step.Item.Target.Name); err != nil {
			return rec, "", err
		}
	}
	if in.Action == "retry" {
		for i, step := range prior.Steps {
			if step.Item.State != "verified" {
				continue
			}
			if err := q.verifyImagePredecessor(step); err != nil {
				rec.Steps = slices.Clone(prior.Steps)
				blockImageUpdate(&rec.Steps[i].Item, imageUpdateReadMessage(err))
				return rec, version, nil
			}
		}
	}
	var checks *imageCandidateChecks
	if in.Action != "skip" {
		checks, err = q.candidateChecks()
		if err != nil {
			return rec, "", err
		}
	}
	for _, old := range prior.Steps {
		t := old.Item.Target
		if old.Attempted && old.Item.State != "verified" {
			q.observeUpdate(&old)
		}
		switch in.Action {
		case "skip":
			if !old.Attempted || old.Item.State == "blocked" {
				old.Item.State, old.Item.Reason = "skipped", "Remaining work stopped. Check Rollouts for the current Deployment."
				old.Item.Blockers = nil
			}
			rec.Steps = append(rec.Steps, old)
		case "retry":
			if old.Item.State == "verified" || old.Item.State == "skipped" {
				rec.Steps = append(rec.Steps, old)
				continue
			}
			dep, checkErr := q.imageDeployment(t)
			if checkErr != nil || old.Admitted != 0 || old.Attempted && old.Item.Owner == "flux" ||
				dep != nil && (proposalLive{dep: dep}).image(t.Container) != old.Item.Component.Image {
				blockImageUpdate(&old.Item, "Verify the current rollout or review restoration before continuing the batch.")
				rec.Steps = append(rec.Steps, old)
				continue
			}
			row := checks.decide(dep, t, old.Item.Change == "restore")
			if row.item.CandidateDigest != old.Item.CandidateDigest || row.item.Owner != old.Item.Owner {
				blockImageUpdate(&row.item, "The previous selection changed. Check and review a new batch.")
			}
			rec.Steps = append(rec.Steps, q.prepareUpdate(row, 0))
		case "reverse":
			if !old.Attempted || len(in.Targets) != 0 && !slices.ContainsFunc(in.Targets, func(selected client.ImageTarget) bool {
				return selected.UID == t.UID && selected.Name == t.Name && selected.Container == t.Container
			}) {
				continue
			}
			dep, checkErr := q.imageDeployment(t)
			if old.Admitted == 0 && len(in.Targets) == 0 {
				// An unsuccessful attempt may have no image to restore. The
				// default reversal includes only observed admissions.
				continue
			}
			if checkErr != nil || old.Admitted == 0 ||
				dep.Generation != old.Admitted && !imageUpdateOwnsField(dep, old) ||
				(proposalLive{dep: dep}).image(t.Container) != old.Item.CandidateImage {
				blockImageUpdate(&old.Item, "The admitted image or workload generation changed. Inspect the current owner and rollout.")
				rec.Steps = append(rec.Steps, old)
				continue
			}
			if old.Item.RecoveryDigest == "" {
				blockImageUpdate(&old.Item, "The previous verified digest is unavailable. Inspect the registry and Recovery history.")
				rec.Steps = append(rec.Steps, old)
				continue
			}
			t.Policy, t.Reference = "explicit", old.Item.RecoveryDigest
			row := checks.decide(dep, t, true)
			if row.item.Owner != old.Item.Owner {
				blockImageUpdate(&row.item, "The workload owner changed. Review recovery with the current owner.")
			}
			step := q.prepareUpdate(row, old.BeforeGeneration)
			rec.Steps = append(rec.Steps, step)
		}
	}
	return rec, version, nil
}

func (q *imageUpdateSession) prepareUpdate(row imageCheckedCandidate, protectedGeneration int64) imageUpdateStep {
	step := imageUpdateStep{Item: row.item, Reference: row.reference, Children: row.evidence.children}
	item := &step.Item
	if item.State == "blocked" {
		return step
	}
	if item.State != "available" {
		blockImageUpdate(item, "No new compatible image was selected.")
		return step
	}
	d := row.dep
	if err := q.bindStackImage(d, &step); err != nil {
		blockImageUpdate(item, "Reopen the owning stack and verify its component identity before changing this image.")
		return step
	}
	step.BeforeGeneration = d.Generation
	if d.Generation < 1 || d.Spec.Paused || d.Spec.Replicas != nil && *d.Spec.Replicas < 1 {
		blockImageUpdate(item, "Resume the active Deployment and keep at least one replica to verify the image.")
		return step
	}
	if protectedGeneration == 0 {
		protectedGeneration = d.Generation
	}
	step.ProtectionGeneration = protectedGeneration
	var err error
	step.RouteUID, err = q.validateUpdateRoute(d, item.Target.Route)
	if err != nil {
		blockImageUpdate(item, imageUpdateReadMessage(err))
		return step
	}
	if err := q.updateDataRecovery(d, protectedGeneration); err != nil {
		blockImageUpdate(item, imageUpdateReadMessage(err))
		return step
	}
	switch item.Owner {
	case "standalone":
		if err := q.require("apps", "deployments", "patch", d.Name); err != nil {
			blockImageUpdate(item, imageUpdateReadMessage(err))
			return step
		}
		if err := q.standaloneUpdateOwner(d); err != nil {
			blockImageUpdate(item, imageUpdateReadMessage(err))
			return step
		}
		admitted, err := q.patchImage(d, &step, true)
		if err != nil {
			blockImageUpdate(item, imageUpdateReadMessage(err))
			return step
		}
		step.ExpectedSpec = sgDigest(admitted.Spec)
	case "flux":
		git, err := q.updateProposal()
		var out client.WorkloadProposal
		if err == nil {
			err = git.propose(step.proposalInput(false), &out, false)
		}
		if err != nil {
			blockImageUpdate(item, imageUpdateReadMessage(err))
			return step
		}
		step.GitRequest, step.GitReview = out.RequestId, out.ReviewId
		item.Link = out.SourceUrl
	default:
		blockImageUpdate(item, "Use the workload's owning release or controller to change its image.")
		return step
	}
	// Retain only the selected version and immutable evidence in receipts.
	item.AvailableTags = nil
	item.State = "pending"
	return step
}

func (step imageUpdateStep) proposalInput(apply bool) client.WorkloadProposalRequest {
	in := client.WorkloadProposalRequest{Name: step.Item.Target.Name, UID: step.Item.Target.UID, Container: step.Item.Target.Container, Image: step.Item.CandidateImage}
	if apply {
		in.ReviewId, in.RequestId = step.GitReview, step.GitRequest
	}
	return in
}

func (q *imageUpdateSession) updateProposal() (proposalSession, error) {
	if !q.server.gitAdmin(q.r) {
		return proposalSession{}, kube.E(403, "Git proposals require repository and cluster administrator authority.")
	}
	cfg, git := q.gitConfig()
	root := os.Getenv("CLUSTERDESK_GIT_WORKLOAD_DIRECTORY")
	if !cfg.Configured || !gitvm.SafePath(root) && root != "." {
		return proposalSession{}, kube.E(409, "Configure Git proposals for the owning Flux repository and workload directory.")
	}
	return proposalSession{ctx: q.ctx, clients: q.clients, git: git, namespace: q.ns, root: root, actor: q.server.profileKey(q.r), cluster: q.server.Cluster.Base}, nil
}

func (q *imageUpdateSession) standaloneUpdateOwner(d *apps.Deployment) error {
	if owner, _ := updateOwner(d); owner != "standalone" {
		return imageUpdateConflict()
	}
	return verifyNoFluxInventory(q.ctx, q.clients, q.core, q.ns+"_"+d.Name+"_apps_Deployment")
}

func (q *imageUpdateSession) validateUpdateRoute(dep *apps.Deployment, name string) (string, error) {
	if name == "" {
		return "", nil
	}
	svc, err := q.core.Services(q.ns).Get(q.ctx, name, meta.GetOptions{})
	if err != nil {
		return "", diagnosticReadError(err, "The selected Service route is unavailable.")
	}
	if !diagnosticIdentity(svc, q.ns, name) || svc.DeletionTimestamp != nil || len(svc.Spec.Selector) == 0 ||
		svc.Spec.Type == core.ServiceTypeExternalName || len(svc.Spec.Ports) == 0 ||
		!labels.SelectorFromSet(svc.Spec.Selector).Matches(labels.Set(dep.Spec.Template.Labels)) {
		return "", kube.E(409, "Choose a Service route that selects this Deployment.")
	}
	return sgDigest([]any{string(svc.UID), svc.Spec}), nil
}

func (q *imageUpdateSession) updateDataRecovery(dep *apps.Deployment, generation int64) error {
	evidence := q.server.protectionFor(q.namespaceID, string(dep.UID), generation, len(dep.Spec.Template.Spec.Volumes))
	for _, v := range dep.Spec.Template.Spec.Volumes {
		if v.ConfigMap != nil || v.Secret != nil || v.Projected != nil || v.DownwardAPI != nil || v.EmptyDir != nil {
			continue
		}
		recovery := kube.E(409, "Persistent data requires a current verified Recovery rehearsal. Image restoration cannot undo data changes.")
		if v.PersistentVolumeClaim == nil {
			return recovery
		}
		claim, err := q.core.PersistentVolumeClaims(q.ns).Get(q.ctx, v.PersistentVolumeClaim.ClaimName, meta.GetOptions{})
		if err != nil {
			return diagnosticReadError(err, "Could not verify the persistent claim and Recovery evidence.")
		}
		if !diagnosticIdentity(claim, q.ns, v.PersistentVolumeClaim.ClaimName) || claim.DeletionTimestamp != nil ||
			!evidence.verified(q.ctx, string(claim.UID)) {
			return recovery
		}
	}
	return nil
}

type imagePatchField struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value string `json:"value"`
}

func (q *imageUpdateSession) patchImage(dep *apps.Deployment, step *imageUpdateStep, dry bool) (*apps.Deployment, error) {
	c := step.Item
	index := slices.IndexFunc(dep.Spec.Template.Spec.Containers, func(row core.Container) bool { return row.Name == c.Target.Container })
	if index < 0 || dep.Spec.Template.Spec.Containers[index].Image != c.Component.Image ||
		dep.ResourceVersion != c.Component.ResourceVersion || string(dep.UID) != c.Target.UID {
		return nil, imageUpdateConflict()
	}
	field := fmt.Sprintf("/spec/template/spec/containers/%d", index)
	patch, _ := json.Marshal([]imagePatchField{
		{"test", "/metadata/uid", c.Target.UID},
		{"test", "/metadata/resourceVersion", c.Component.ResourceVersion},
		{"test", field + "/name", c.Target.Container},
		{"test", field + "/image", c.Component.Image},
		{"replace", field + "/image", c.CandidateImage},
	})
	opt := meta.PatchOptions{FieldManager: step.Manager}
	if dry {
		opt.DryRun = []string{meta.DryRunAll}
	}
	admitted, err := q.deployments.Patch(q.ctx, dep.Name, types.JSONPatchType, patch, opt)
	if err != nil {
		return nil, diagnosticReadError(err, "Kubernetes did not confirm the image patch. Check admission and the current rollout.")
	}
	next := dep.Spec.DeepCopy()
	next.Template.Spec.Containers[index].Image = c.CandidateImage
	owner, _ := updateOwner(admitted)
	if !diagnosticIdentity(admitted, q.ns, dep.Name) || admitted.UID != dep.UID || owner != "standalone" || !equality.Semantic.DeepEqual(admitted.Spec, *next) {
		return nil, kube.E(409, "Admission changed more than the reviewed image, or returned an unexpected owner or UID.")
	}
	return admitted, nil
}

func (q *imageUpdateSession) preflightUpdate(rec imageUpdateRecord) error {
	if rec.Action == "skip" {
		return nil
	}
	if err := q.verifyImagePredecessors(rec.Steps); err != nil {
		return err
	}
	checks, err := q.candidateChecks()
	if err != nil {
		return err
	}
	for _, step := range rec.Steps {
		if step.Item.State != "pending" {
			continue
		}
		if _, err := q.validateUpdateStep(checks, step); err != nil {
			return updateApplyError(err)
		}
	}
	return nil
}

func (q *imageUpdateSession) validateUpdateStep(checks *imageCandidateChecks, step imageUpdateStep) (*apps.Deployment, error) {
	item := step.Item
	dep, err := q.imageDeployment(item.Target)
	if err != nil {
		return nil, err
	}
	if step.Stack != nil && (dep.Labels[stackNameKey] == "" || q.bindStackImage(dep, &step) != nil) {
		return nil, imageUpdateConflict()
	}
	fresh := checks.decide(dep, item.Target, item.Change == "restore")
	if fresh.item.State != "available" || fresh.item.Component.ResourceVersion != item.Component.ResourceVersion ||
		fresh.reference != step.Reference || fresh.item.CandidateImage != item.CandidateImage || fresh.item.Owner != item.Owner ||
		fresh.item.RecoveryDigest != item.RecoveryDigest || !slices.Equal(fresh.item.RequiredPlatforms, item.RequiredPlatforms) {
		return nil, imageUpdateConflict()
	}
	bound, err := q.validateUpdateRoute(dep, item.Target.Route)
	if err != nil || bound != step.RouteUID {
		return nil, imageUpdateConflict()
	}
	if err := q.updateDataRecovery(dep, step.ProtectionGeneration); err != nil {
		return nil, err
	}
	if item.Owner == "standalone" {
		if err := q.require("apps", "deployments", "patch", dep.Name); err != nil {
			return nil, err
		}
		if err := q.standaloneUpdateOwner(dep); err != nil {
			return nil, err
		}
	} else if _, err := q.updateProposal(); err != nil {
		return nil, err
	}
	return dep, nil
}

func (q *imageUpdateSession) executeUpdate(rec *imageUpdateRecord, expires time.Time) error {
	if rec.Action == "skip" {
		rec.Terminal = true
		return q.save(rec)
	}
	for i := range rec.Steps {
		step := &rec.Steps[i]
		if step.Item.State != "pending" {
			continue
		}
		if q.ctx.Err() != nil {
			return q.ctx.Err()
		}
		if !time.Now().Before(expires) {
			blockImageUpdate(&step.Item, "Review expired before this step. Refresh the operation and review remaining items.")
			return q.save(rec)
		}
		checks, err := q.candidateChecks()
		if err != nil {
			blockImageUpdate(&step.Item, imageUpdateReadMessage(err))
			return q.save(rec)
		}
		dep, err := q.validateUpdateStep(checks, *step)
		if err != nil {
			blockImageUpdate(&step.Item, imageUpdateReadMessage(err))
			return q.save(rec)
		}
		// Revalidate namespace identity immediately before dispatching.
		n, err := q.core.Namespaces().Get(q.ctx, q.ns, meta.GetOptions{})
		if err != nil || string(n.UID) != q.namespaceID || n.DeletionTimestamp != nil || n.Status.Phase != core.NamespaceActive || policyNamespaceProtected(n) {
			blockImageUpdate(&step.Item, "The namespace changed or is protected. Review again in the current namespace.")
			return q.save(rec)
		}
		if step.Item.Owner == "standalone" {
			admitted, err := q.patchImage(dep, step, true)
			if err != nil || sgDigest(admitted.Spec) != step.ExpectedSpec {
				blockImageUpdate(&step.Item, "Image admission changed since review. Inspect the workload and review again.")
				return q.save(rec)
			}
		}
		// Inventory reads and the admission dry run can take time. Require
		// fresh evidence for every completed predecessor before dispatching.
		if err := q.verifyImagePredecessors(rec.Steps[:i]); err != nil {
			blockImageUpdate(&step.Item, imageUpdateReadMessage(err))
			return q.save(rec)
		}
		if !time.Now().Before(expires) {
			blockImageUpdate(&step.Item, "Review expired before the write. Review the remaining items.")
			return q.save(rec)
		}
		step.Attempted, step.Manager, step.Item.State = true, "clusterdesk-image-"+sgDigest([]string{q.scope, rec.ID})[:32], "rolling-out"
		step.ObservedAt = time.Now().UTC()
		if err := q.save(rec); err != nil {
			return err
		}
		if step.Item.Owner == "flux" {
			git, err := q.updateProposal()
			var result client.WorkloadProposal
			if err == nil {
				err = git.propose(step.proposalInput(true), &result, true)
			}
			if err == nil {
				step.Item.State, step.Item.Reason, step.Item.Link = "waiting-for-git", result.Reason, result.PullUrl
			} else {
				blockImageUpdate(&step.Item, imageUpdateReadMessage(err))
			}
		} else {
			admitted, err := q.patchImage(dep, step, false)
			if err != nil {
				blockImageUpdate(&step.Item, imageUpdateReadMessage(err))
			} else {
				step.Admitted = admitted.Generation
			}
		}
		q.observeUpdate(step)
		if err := q.save(rec); err != nil {
			return err
		}
		if step.Item.State != "verified" {
			return nil
		}
	}
	rec.Terminal = true
	return q.save(rec)
}

// Indexed list field ownership is keyed by container name in the pinned
// Kubernetes managed-fields schema, even though JSON Patch uses positions.
func imageUpdateOwnsField(dep *apps.Deployment, step imageUpdateStep) bool {
	if step.Manager == "" || step.Item.Owner != "standalone" {
		return false
	}
	containerKey := `k:{"name":"` + step.Item.Target.Container + `"}`
	for _, field := range dep.ManagedFields {
		if field.Manager != step.Manager || field.Subresource != "" || field.Operation != meta.ManagedFieldsOperationUpdate ||
			field.APIVersion != "apps/v1" || field.FieldsType != "FieldsV1" || field.FieldsV1 == nil {
			continue
		}
		var paths map[string]any
		if err := json.Unmarshal(field.FieldsV1.GetRawBytes(), &paths); err != nil {
			return false
		}
		_, present, err := u.NestedFieldNoCopy(paths, "f:spec", "f:template", "f:spec", "f:containers", containerKey, "f:image")
		return err == nil && present
	}
	return false
}

// Previously verified rows record what happened. A new write depends on
// current health, so observe a copy and preserve the historical receipt.
func (q *imageUpdateSession) verifyImagePredecessor(step imageUpdateStep) error {
	target := step.Item.Target
	d, err := q.imageDeployment(target)
	if err != nil {
		return updateApplyError(err)
	}
	q.observeDeploymentUpdate(&step, d)
	if step.Item.State != "verified" {
		return kube.E(409, "Earlier image update for "+target.Name+"/"+target.Container+" is no longer verified. "+step.Item.Reason)
	}
	return nil
}

func (q *imageUpdateSession) verifyImagePredecessors(steps []imageUpdateStep) error {
	for _, step := range steps {
		if step.Item.State == "verified" {
			if err := q.verifyImagePredecessor(step); err != nil {
				return err
			}
		}
	}
	return nil
}

func (q *imageUpdateSession) observeUpdate(step *imageUpdateStep) {
	item := &step.Item
	d, err := q.imageDeployment(item.Target)
	if err != nil {
		blockImageUpdate(item, imageUpdateReadMessage(err))
		return
	}
	q.observeDeploymentUpdate(step, d)
}

func (q *imageUpdateSession) observeDeploymentUpdate(step *imageUpdateStep, d *apps.Deployment) {
	item := &step.Item
	if owner, _ := updateOwner(d); owner != item.Owner {
		blockImageUpdate(item, "The Deployment owner changed. Review recovery with the current owner.")
		return
	}
	if item.Owner == "flux" {
		if !q.observeGitUpdate(step, d) {
			return
		}
	} else if sgDigest(d.Spec) != step.ExpectedSpec {
		if step.Attempted && step.Admitted == 0 && d.Generation == step.BeforeGeneration &&
			(proposalLive{dep: d}).image(item.Target.Container) == item.Component.Image {
			blockImageUpdate(item, "The patch was not confirmed. The Deployment still specifies the original image. Check admission and permissions before retrying.")
			return
		}
		blockImageUpdate(item, "The live Deployment spec differs from the admitted review. Inspect the current rollout.")
		return
	} else if step.Admitted == 0 && d.Generation == step.BeforeGeneration+1 &&
		slices.ContainsFunc(d.ManagedFields, func(field meta.ManagedFieldsEntry) bool {
			return field.Manager == step.Manager && field.Subresource == ""
		}) {
		// The API may have accepted the patch before the response was lost.
		// The unique field manager and expected generation bind the readback
		// to this attempt without adding annotations to the workload.
		step.Admitted = d.Generation
	}
	if (proposalLive{dep: d}).image(item.Target.Container) != item.CandidateImage || step.Admitted == 0 || d.Generation != step.Admitted {
		blockImageUpdate(item, "The reviewed image was not confirmed on the original Deployment. Refresh and inspect the rollout.")
		return
	}
	bound, err := q.validateUpdateRoute(d, item.Target.Route)
	if err != nil || bound != step.RouteUID {
		blockImageUpdate(item, "The selected Service route changed. Check the current Service and endpoints.")
		return
	}
	health := proposalSession{ctx: q.ctx, clients: q.clients}
	rollout, endpoints := health.health(d, item.Target.Container, item.CandidateImage, false)
	switch {
	case rollout == "failed":
		blockImageUpdate(item, "Deployment rollout failed. Inspect the Pods or review restoration of the previous digest.")
	case rollout == "paused" || rollout == "scaled down" || rollout == "terminating":
		blockImageUpdate(item, "Deployment cannot verify the rollout in its current state.")
	case rollout != "ready" || endpoints != "ready" && endpoints != "not-applicable":
		item.State, item.Reason = "rolling-out", "Waiting for the updated replicas and Service endpoints."
	default:
		digests, err := q.runtimeDigests(d, item.Target.Container, item.CandidateImage)
		evidence := imageEvidence{digest: item.CandidateDigest, children: step.Children}
		if err != nil || len(digests) == 0 {
			item.State, item.Reason = "rolling-out", "Waiting for the running container digest to be verified."
			return
		}
		if slices.ContainsFunc(digests, func(d string) bool { return !evidence.matchesRuntime(d) }) {
			blockImageUpdate(item, "Running container digest does not match the reviewed image.")
			return
		}
		item.State, item.Reason, item.Blockers = "verified", "The reviewed image digest, rollout and Service endpoints were verified.", nil
	}
}

func (q *imageUpdateSession) observeGitUpdate(step *imageUpdateStep, d *apps.Deployment) bool {
	item := &step.Item
	git, err := q.updateProposal()
	if err != nil {
		blockImageUpdate(item, imageUpdateReadMessage(err))
		return false
	}
	result, err := git.status(step.GitRequest)
	if err != nil {
		blockImageUpdate(item, "Could not confirm GitHub or Flux status. Inspect the owning source before retrying.")
		return false
	}
	if result.PullUrl != "" {
		item.Link = result.PullUrl
	}
	if result.State == "superseded" || result.State == "closed" {
		blockImageUpdate(item, result.Reason)
		return false
	}
	if result.Reconciliation != "applied" {
		item.State, item.Reason = "waiting-for-git", result.Reason
		return false
	}
	if step.Admitted == 0 {
		step.Admitted = d.Generation
	}
	return true
}

func (q *imageUpdateSession) runtimeDigests(dep *apps.Deployment, name, expected string) ([]string, error) {
	selector, err := meta.LabelSelectorAsSelector(dep.Spec.Selector)
	if err != nil || selector.Empty() {
		return nil, imageUpdateConflict()
	}
	api, err := q.clients.AppsV1()
	if err != nil {
		return nil, err
	}
	opts := meta.ListOptions{LabelSelector: selector.String()}
	budget := rolloutMaxPages
	owner := rolloutOwner{"Deployment", dep.Name, dep.UID}
	var current rolloutOwner
	err = rolloutList(q.ctx, &budget, opts, func(options meta.ListOptions) ([]apps.ReplicaSet, string, error) {
		list, err := api.ReplicaSets(q.ns).List(q.ctx, options)
		return list.Items, list.Continue, err
	}, func(rs *apps.ReplicaSet) error {
		owned, ambiguous := owner.owns(rs)
		if ambiguous {
			return imageUpdateConflict()
		}
		if owned && rolloutSameTemplate(rs.Spec.Template, dep.Spec.Template) {
			if current.uid != "" || !rolloutIdentity(rs, q.ns, "") || rs.DeletionTimestamp != nil {
				return imageUpdateConflict()
			}
			current = rolloutOwner{"ReplicaSet", rs.Name, rs.UID}
		}
		return nil
	})
	if err != nil || current.uid == "" {
		return nil, imageUpdateConflict()
	}
	var digests []string
	seen := map[types.UID]bool{}
	err = rolloutList(q.ctx, &budget, opts, func(options meta.ListOptions) ([]core.Pod, string, error) {
		list, err := q.core.Pods(q.ns).List(q.ctx, options)
		return list.Items, list.Continue, err
	}, func(p *core.Pod) error {
		owned, ambiguous := current.owns(p)
		if ambiguous {
			return imageUpdateConflict()
		}
		if !owned || p.DeletionTimestamp != nil {
			return nil
		}
		if !rolloutIdentity(p, q.ns, "") || seen[p.UID] || !selector.Matches(labels.Set(p.Labels)) {
			return imageUpdateConflict()
		}
		seen[p.UID] = true
		if p.Status.Phase != core.PodRunning || diagnosticPodCondition(p, core.PodReady) != core.ConditionTrue ||
			!slices.ContainsFunc(p.Spec.Containers, func(c core.Container) bool { return c.Name == name && c.Image == expected }) {
			return imageUpdateConflict()
		}
		matches := 0
		for _, status := range p.Status.ContainerStatuses {
			if status.Name == name && status.Ready {
				id := status.ImageID
				if i := strings.LastIndex(id, "@"); i >= 0 {
					id = id[i+1:]
				}
				if !imageDigestPattern.MatchString(id) {
					return imageUpdateConflict()
				}
				matches++
				digests = append(digests, id)
			}
		}
		if matches != 1 {
			return imageUpdateConflict()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	desired := rolloutDeployment(dep).Desired
	if len(digests) != desired {
		return nil, imageUpdateConflict()
	}
	return digests, nil
}

func (q *imageUpdateSession) isRunning(id string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	_, running := q.imageUpdateEngine.active[q.key(id)]
	return running
}
