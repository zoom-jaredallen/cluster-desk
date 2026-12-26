package app

import (
	"maps"
	"reflect"
	"slices"

	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	netv1 "k8s.io/api/networking/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func imageFingerprint(d *apps.Deployment) string {
	return workloadFingerprint(d.Spec.Template, d.Spec.Selector, d.Spec.Replicas)
}

func (q *imageRequest) privateService() *core.Service {
	r := q.record
	m := imageMetadata(q.ns, q.name)
	m.Labels[serviceManager] = "cluster-desk"
	m.OwnerReferences = []meta.OwnerReference{{APIVersion: "apps/v1", Kind: "Deployment", Name: q.name, UID: types.UID(r.DeploymentUID)}}
	return &core.Service{ObjectMeta: m, Spec: core.ServiceSpec{Type: core.ServiceTypeClusterIP, Selector: map[string]string{imageSelector: m.Labels[imageSelector]}, Ports: []core.ServicePort{{Protocol: core.ProtocolTCP, Port: int32(r.ServicePort), TargetPort: intstr.FromInt(r.TargetPort)}}}}
}

// Admission previews can legitimately omit UID and resourceVersion. Only
// live objects and successful create responses may establish either identity.
func (q *imageRequest) matches(m meta.Object, marker, uid string) bool {
	if marker == "" || m.GetNamespace() != q.ns || m.GetName() != q.name || m.GetAnnotations()[imageOperation] != marker {
		return false
	}
	if marker == "review" {
		return true
	}
	return storageIdentity(m, q.ns, q.name) && (uid == "" || string(m.GetUID()) == uid)
}

func (q *imageRequest) checkDeployment(d *apps.Deployment, marker string) error {
	metadata := d.ObjectMeta
	// A terminating object is expected only after this receipt reserved
	// its removal. Still verify its identity, owner and reviewed spec.
	if q.record.LastStep == "delete" && q.record.DeploymentUID != "" {
		metadata.DeletionTimestamp = nil
	}
	if !q.matches(d, marker, q.record.DeploymentUID) || len(d.OwnerReferences) != 0 || externallyManaged(metadata) || imageFingerprint(d) != q.record.Workload || d.Spec.Paused {
		return imageConflict()
	}
	return nil
}

func (q *imageRequest) checkService(s *core.Service, marker string) error {
	expected := q.privateService()
	observed := *s
	if q.record.LastStep == "withdraw" && q.record.ServiceUID != "" {
		observed.DeletionTimestamp = nil
	}
	if q.record.DeploymentUID == "" || !q.matches(s, marker, q.record.ServiceUID) || lbExternal(&observed) || !lbSupported(s) || s.Labels[serviceManager] != "cluster-desk" ||
		!reflect.DeepEqual(s.OwnerReferences, expected.OwnerReferences) || serviceFingerprint(s) != serviceFingerprint(expected) {
		return imageConflict()
	}
	return nil
}

// Reading a matching name never establishes ownership. A lost response must
// match the unique server marker and reviewed spec before pinning its UID.
func (q *imageRequest) inspect() error {
	q.dep = nil
	q.service = nil
	r := &q.record
	d, err := q.deployments.Get(q.ctx, q.name, meta.GetOptions{})
	switch {
	case kube.IsNotFound(err):
		if r.DeploymentUID != "" && r.LastStep != "delete" {
			return imageConflict()
		}
	case err != nil:
		return diagnosticReadError(err, "Cannot verify the Deployment.")
	default:
		if err = q.checkDeployment(d, r.DeploymentMarker); err != nil {
			return err
		}
		q.dep = d
		// Pin the first recovered UID before returning it or attempting
		// any additional reads. A competing receipt writer must win CAS.
		if r.DeploymentUID == "" {
			r.DeploymentUID = string(d.UID)
			if err := q.save(); err != nil {
				return err
			}
		}
		q.out.DeploymentUID = r.DeploymentUID
		q.observe(d)
		ready := int(d.Status.ReadyReplicas)
		q.out.ReadyReplicas = &ready
	}
	if r.ServicePort == 0 {
		return nil
	}
	s, err := q.api.Services(q.ns).Get(q.ctx, q.name, meta.GetOptions{})
	switch {
	case kube.IsNotFound(err):
		if r.ServiceUID != "" && r.LastStep != "withdraw" && r.LastStep != "delete" {
			return imageConflict()
		}
	case err != nil:
		return diagnosticReadError(err, "Cannot verify the private Service.")
	default:
		if err = q.checkService(s, r.ServiceMarker); err != nil {
			return err
		}
		if q.dep == nil {
			return imageConflict()
		}
		q.service = s
		if r.ServiceUID == "" {
			r.ServiceUID = string(s.UID)
			if err := q.save(); err != nil {
				return err
			}
		}
		q.out.ServiceUID = r.ServiceUID
		q.observe(s)
	}
	return nil
}

func (q *imageRequest) ready() bool {
	d := q.dep
	if d == nil {
		return false
	}
	n := desiredPrivateReplicas(d)
	return n > 0 && d.Generation > 0 && d.Status.ObservedGeneration >= d.Generation && d.Status.AvailableReplicas == n && d.Status.UpdatedReplicas == n && d.Status.ReadyReplicas == n && d.Status.Replicas == n
}

func (q *imageRequest) result(state, next, message string) {
	q.out.State, q.out.NextAction, q.out.Message = state, next, message
}

func (q *imageRequest) terminating() bool {
	return q.dep != nil && q.dep.DeletionTimestamp != nil || q.service != nil && q.service.DeletionTimestamp != nil
}

func (q *imageRequest) progress() error {
	switch {
	case q.terminating():
		q.result("pending", "refresh", "Removal is in progress. Refresh the receipt and check for finalizers.")
	case q.dep == nil && q.record.LastStep == "delete":
		q.result("verified", "", "Deployment removed. Referenced storage and configuration were preserved.")
	case q.dep == nil:
		q.result("uncertain", "resume", "No Deployment was observed. Check Workloads and review the original draft before retrying.")
	case q.service != nil:
		members, err := q.members()
		if err != nil {
			return err
		}
		count, err := q.endpoints(members)
		if err != nil {
			return err
		}
		q.out.ReadyEndpoints = &count
		if q.ready() && count == int(desiredPrivateReplicas(q.dep)) {
			q.result("verified", "withdraw", "Deployment and private endpoints are ready. Verify application access from a client inside the cluster.")
		} else {
			q.result("pending", "refresh", "Waiting for ready replicas and private endpoints. Application access is unverified.")
		}
	case q.record.LastStep == "withdraw":
		q.result("verified", "delete", "Private Service withdrawn. The Deployment and its data remain.")
	case !q.ready():
		q.result("pending", "refresh", "Waiting for the Deployment controller and ready replicas. Inspect Workloads for rollout errors.")
	case q.record.ServicePort != 0:
		q.result("partial", "resume", "Deployment ready. Review the live backend to create the private Service.")
	default:
		q.result("verified", "delete", "Deployment ready. No Service was requested.")
	}
	return nil
}

func (q *imageRequest) authorize(group, resource, verb, name string) error {
	ok, err := q.allowed(group, resource, verb, name)
	if err != nil {
		return diagnosticReadError(err, "Permission check unavailable.")
	}
	if !ok {
		return kube.E(403, "Kubernetes denied this step. Check namespace permissions.")
	}
	return nil
}

func (q *imageRequest) plan() error {
	if q.terminating() {
		return imageConflict()
	}
	switch q.in.Action {
	case "create", "resume":
		if q.dep == nil {
			if q.record.LastStep == "delete" || sgDigest(q.in.Draft) != q.record.Intent {
				return imageConflict()
			}
			return q.planDeployment()
		}
		if q.in.Action != "resume" || !q.ready() || q.service != nil || q.record.ServicePort == 0 || q.record.ServiceUID != "" || q.record.LastStep == "withdraw" || q.record.LastStep == "delete" {
			return kube.E(409, "Refresh the receipt. A ready Deployment with a missing, previously requested Service is required.")
		}
		return q.planService()
	case "withdraw":
		if q.service == nil {
			return imageConflict()
		}
		if err := q.authorize("", "services", "delete", q.name); err != nil {
			return err
		}
		q.out.Effects = []string{"Remove only the private Service. Clients lose this route. The Deployment and referenced data remain."}
	case "delete":
		if q.dep == nil || q.service != nil {
			return kube.E(409, "Withdraw the private Service before deleting the Deployment.")
		}
		if err := q.authorize("apps", "deployments", "delete", q.name); err != nil {
			return err
		}
		if err := q.checkServices(); err != nil {
			return err
		}
		q.out.Effects = []string{"Delete the Deployment and its Pods. Keep all referenced claims, Secrets and ConfigMaps."}
	}
	if err := q.references(); err != nil {
		return err
	}
	return q.remove(true)
}

func (q *imageRequest) planDeployment() error {
	d := q.in.Draft
	dep, err := imageWorkload(d)
	if err != nil {
		return err
	}
	if err = q.authorize("apps", "deployments", "create", ""); err != nil {
		return err
	}
	if d.ServicePort != nil {
		if err = q.authorize("", "services", "create", ""); err != nil {
			return err
		}
	}
	// Apply the same permission gate as registryAccess before any outbound read.
	if d.Selection != nil {
		if err = q.authorize("apps", "deployments", "list", ""); err != nil {
			return err
		}
	}
	warnings, err := q.server.imageCheck(q.ctx, d)
	if err != nil {
		return err
	}
	q.out.Warnings = append(q.out.Warnings, warnings...)
	q.dep = dep
	q.record.Workload = imageFingerprint(dep)
	if err = q.references(); err != nil {
		return err
	}
	if err = q.placement(); err != nil {
		return err
	}
	if err = q.quota(); err != nil {
		return err
	}
	if err = q.checkServices(); err != nil {
		return err
	}
	if _, err = q.members(); err != nil {
		return err
	}
	admitted, err := q.deployments.Create(q.ctx, dep, meta.CreateOptions{DryRun: []string{meta.DryRunAll}})
	if err != nil {
		return diagnosticReadError(err, "Kubernetes rejected the Deployment dry run. Check quota and admission policy.")
	}
	if err = q.checkDeployment(admitted, "review"); err != nil {
		return err
	}
	q.out.Effects = []string{"Create a digest-pinned Deployment without a mounted service account token. Observe controller readiness."}
	if d.ServicePort != nil {
		if err := q.checkIngresses(); err != nil {
			return err
		}
		q.out.Effects = append(q.out.Effects, "After rollout, separately review a private ClusterIP Service against the live Deployment UID and matching Pods.")
	}
	return nil
}

func (q *imageRequest) planService() error {
	if err := q.authorize("", "services", "create", ""); err != nil {
		return err
	}
	if err := q.references(); err != nil {
		return err
	}
	if err := q.checkServices(); err != nil {
		return err
	}
	members, err := q.members()
	if err != nil {
		return err
	}
	if len(members) != int(desiredPrivateReplicas(q.dep)) {
		return kube.E(409, "Wait for the reviewed Pods to match the ready replicas.")
	}
	if _, err = q.endpoints(members); err != nil {
		return err
	}
	q.service = q.privateService()
	admitted, err := q.api.Services(q.ns).Create(q.ctx, q.service, meta.CreateOptions{DryRun: []string{meta.DryRunAll}})
	if err != nil {
		return diagnosticReadError(err, "Private Service admission failed. The Deployment remains unchanged.")
	}
	if err = q.checkService(admitted, "review"); err != nil {
		return err
	}
	if err := q.checkIngresses(); err != nil {
		return err
	}
	q.out.Effects = []string{"Create a private ClusterIP Service for the verified Deployment. No external address or Ingress will be created."}
	return nil
}

func (q *imageRequest) remove(dry bool) error {
	var target meta.Object = q.dep
	if q.in.Action == "withdraw" {
		target = q.service
	}
	uid, rv := target.GetUID(), target.GetResourceVersion()
	opts := meta.DeleteOptions{Preconditions: &meta.Preconditions{UID: &uid, ResourceVersion: &rv}}
	if dry {
		opts.DryRun = []string{meta.DryRunAll}
	}
	var err error
	if q.in.Action == "withdraw" {
		err = q.api.Services(q.ns).Delete(q.ctx, q.name, opts)
	} else {
		err = q.deployments.Delete(q.ctx, q.name, opts)
	}
	if err != nil {
		return diagnosticReadError(err, "Removal was not confirmed. Refresh the operation and check the current owner.")
	}
	return nil
}

// Never retry a write in the request that dispatched it. Read back a lost
// response, even on delete. A new step always needs a fresh review.
func (q *imageRequest) dispatch() error {
	r := &q.record
	r.LastStep = q.in.Action
	r.LastReview = sgDigest([]string{q.in.Action, q.in.ReviewId})
	creating := q.in.Action == "create" || q.in.Action == "resume"
	if creating {
		if q.service == nil {
			r.DeploymentMarker = deskID() + deskID()
			q.dep.Annotations[imageOperation] = r.DeploymentMarker
		} else {
			r.ServiceMarker = deskID() + deskID()
			q.service.Annotations[imageOperation] = r.ServiceMarker
		}
	}
	if err := q.save(); err != nil {
		return err
	}
	var err error
	switch {
	case !creating:
		err = q.remove(false)
	case q.service != nil:
		var created *core.Service
		created, err = q.api.Services(q.ns).Create(q.ctx, q.service, meta.CreateOptions{})
		if err == nil {
			if err = q.checkService(created, r.ServiceMarker); err != nil {
				return err
			}
			r.ServiceUID = string(created.UID)
		}
	default:
		var created *apps.Deployment
		created, err = q.deployments.Create(q.ctx, q.dep, meta.CreateOptions{})
		if err == nil {
			if err = q.checkDeployment(created, r.DeploymentMarker); err != nil {
				return err
			}
			r.DeploymentUID = string(created.UID)
		}
	}
	if err == nil && creating {
		if saveErr := q.save(); saveErr != nil {
			return saveErr
		}
	}
	q.out.ServiceUID = ""
	q.out.DeploymentUID = ""
	q.out.ReadyReplicas = nil
	if readErr := q.inspect(); readErr != nil {
		if status, ok := readErr.(*kube.Error); ok && status.Code == 409 {
			return readErr
		}
		q.result("uncertain", "refresh", "The response could not be verified. Refresh this receipt before taking another action.")
		return nil
	}
	if q.terminating() {
		return q.progress()
	}
	if creating && q.service == nil && r.ServiceMarker != "" && q.dep != nil {
		q.result("partial", "resume", "Private Service creation was not confirmed. The Deployment remains. Review publication again.")
		return nil
	}
	if !creating && (q.in.Action == "delete" && q.dep != nil || q.in.Action == "withdraw" && q.service != nil) {
		q.result("uncertain", "refresh", "Removal has not completed. Refresh the receipt and check for finalizers.")
		return nil
	}
	if err != nil && q.dep == nil && creating {
		if status, ok := kube.SDKError(err).(*kube.Error); ok && status.Code < 500 {
			q.result("failed", "resume", "Deployment creation was rejected. Check access and admission, then review again.")
			return nil
		}
	}
	return q.progress()
}

// Compare the prospective or live selector against every supported workload
// and Pod using the same ownership graph as the Service publication editor.
func (q *imageRequest) members() ([]lbMember, error) {
	a, err := q.server.workloadInventory(q.ctx, q.h, q.ns, q.listPods)
	if err != nil {
		return nil, diagnosticReadError(err, "Cannot verify workload selectors and Pod ownership.")
	}
	if q.claimBusy {
		return nil, kube.E(409, "A ReadWriteOncePod claim is already used by another Pod.")
	}
	d := q.dep
	live, exists := a.deployments[q.name]
	if d.UID == "" {
		if exists {
			return nil, imageConflict()
		}
		m := d.ObjectMeta
		m.UID, m.ResourceVersion = "prospective", "review"
		a.deployments[q.name] = lbWorkload{ObjectMeta: m, selector: d.Spec.Selector, template: d.Spec.Template.Labels, desired: *d.Spec.Replicas}
	} else if !exists || live.UID != d.UID || live.ResourceVersion != d.ResourceVersion {
		return nil, imageConflict()
	}
	b := a.binding("Deployment", q.name, false)
	if b.target.Reason != "" || d.UID == "" && len(b.members) != 0 || !maps.Equal(b.selector, d.Spec.Selector.MatchLabels) {
		return nil, kube.E(409, "Workload selector or Pod ownership conflict. Check existing workloads before continuing.")
	}
	for _, set := range []map[string]lbWorkload{a.deployments, a.statefulSets} {
		for _, other := range set {
			if other.UID == b.owner.UID {
				continue
			}
			sel, err := meta.LabelSelectorAsSelector(other.selector)
			if err != nil || sel.Matches(labels.Set(d.Spec.Template.Labels)) {
				return nil, imageConflict()
			}
		}
	}
	for _, m := range b.members {
		pod := q.pods[m.PodUID]
		if q.service == nil && !pod.ready {
			return nil, kube.E(409, "Wait for each selected Pod to be ready before publishing.")
		}
		q.evidence = append(q.evidence, pod.revision)
	}
	q.evidence = append(q.evidence, sgDigest(b.members))
	return b.members, nil
}

func (q *imageRequest) checkServices() error {
	collision := false
	err := scopedPages(q.ctx, q.ns, func(opts meta.ListOptions) ([]core.Service, string, error) {
		page, err := q.api.Services(q.ns).List(q.ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(s *core.Service) {
		if len(s.Spec.Selector) > 0 && labels.SelectorFromSet(s.Spec.Selector).Matches(labels.Set(q.dep.Spec.Template.Labels)) || q.record.ServicePort != 0 && s.Name == q.name ||
			slices.ContainsFunc(s.OwnerReferences, func(ref meta.OwnerReference) bool { return ref.UID != "" && ref.UID == q.dep.UID }) {
			collision = true
		}
	})
	if err != nil {
		return diagnosticReadError(err, "Cannot check for conflicting Services.")
	}
	if collision {
		return kube.E(409, "An existing Service owns this name or selects these Pods. Review access before continuing.")
	}
	return nil
}

// A route can name a Service before it exists. Recheck after admission on
// both review and apply, including the default backend of every Ingress.
func (q *imageRequest) checkIngresses() error {
	api, err := q.clients.NetworkingV1()
	if err != nil {
		return err
	}
	collision := false
	err = scopedPages(q.ctx, q.ns, func(opts meta.ListOptions) ([]netv1.Ingress, string, error) {
		page, err := api.Ingresses(q.ns).List(q.ctx, opts)
		if err != nil {
			return nil, "", err
		}
		return page.Items, page.Continue, nil
	}, func(v *netv1.Ingress) {
		for _, rule := range ingressSummary(v).Rules {
			if rule.Service == q.name {
				collision = true
			}
		}
	})
	if err != nil {
		return diagnosticReadError(err, "Cannot verify existing Ingress routes.")
	}
	if collision {
		return kube.E(409, "An Ingress already targets this Service name. Choose a different name or review that route first.")
	}
	return nil
}
