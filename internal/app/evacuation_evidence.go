package app

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	policy "k8s.io/api/policy/v1"
	storage "k8s.io/api/storage/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	appsclient "k8s.io/client-go/kubernetes/typed/apps/v1"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
	virt "kubevirt.io/api/core/v1"
	"maps"
)

const evacuationPodLimit = 100
const evacuationNodeLimit = 100
const evacuationCordonAnnotation = "clusterdesk.local/evacuation-run"

type evacuationLive struct {
	sourceRetired bool
	claimUsers    map[string]int
	s             *Server
	ctx           context.Context
	c             *kube.Clients
	h             *http.Client
	api           coreclient.CoreV1Interface
	app           appsclient.AppsV1Interface
	source        *core.Node
	namespaces    map[string]*core.Namespace
	controllers   map[[4]string]evacuationOwner
	policies      map[string]diagnosticList[policy.PodDisruptionBudget]
	services      map[string]diagnosticList[core.Service]
	attachments   *diagnosticList[storage.VolumeAttachment]
}

func newEvacuationLive(ctx context.Context, s *Server, h *http.Client, name, uid string) (*evacuationLive, error) {
	q := &evacuationLive{s: s, ctx: ctx, c: kube.NewClients(s.Cluster.Base, h), h: h,
		namespaces: map[string]*core.Namespace{}, controllers: map[[4]string]evacuationOwner{}, policies: map[string]diagnosticList[policy.PodDisruptionBudget]{}, services: map[string]diagnosticList[core.Service]{}}
	api, err := q.c.CoreV1()
	if err != nil {
		return nil, kube.E(502, "Could not open the Kubernetes inventory.")
	}
	q.api = api
	q.source, err = api.Nodes().Get(ctx, name, meta.GetOptions{})
	if err != nil {
		q.sourceRetired = storageReadState(err, false) == "missing"
		return q, diagnosticReadError(err, "Could not read the selected node.")
	}
	if !diagnosticIdentity(q.source, "", name) {
		return q, kube.E(502, "The selected node response could not be verified.")
	}
	if string(q.source.UID) != uid {
		q.sourceRetired = true
		return q, kube.E(409, "The selected node identity changed. Refresh the node inventory.")
	}
	return q, nil
}

func (q *evacuationLive) plan() evacuationPlan {
	var nodes diagnosticList[core.Node]
	var pods diagnosticList[core.Pod]
	var reads sync.WaitGroup
	reads.Go(func() {
		nodes = diagnosticRead(q.ctx, []string{""}, meta.ListOptions{}, func(_ string, o meta.ListOptions) ([]core.Node, string, error) {
			page, err := q.api.Nodes().List(q.ctx, o)
			if err != nil {
				return nil, "", err
			}
			for i := range page.Items {
				if !diagnosticIdentity(&page.Items[i], "", "") {
					return nil, "", kube.E(502, "Invalid node identity.")
				}
				page.Items[i].Status.Images = nil
				page.Items[i].ManagedFields = nil
				page.Items[i].Annotations = nil
				page.Items[i].Status.VolumesAttached = nil
				page.Items[i].Status.VolumesInUse = nil
			}
			return page.Items, page.Continue, nil
		})
	})
	reads.Go(func() {
		pods = diagnosticPodList(q.ctx, q.api, diagnosticAccess{scopes: []string{""}}, fields.Everything(), func(*core.Pod) bool { return true }, evacuationProjectPods)
	})
	reads.Wait()
	in := evacuationInput{source: q.source, nodes: nodes.items, pods: pods.items, owners: map[types.UID]evacuationOwner{}, evidence: map[types.UID]evacuationPodEvidence{}, coverage: "complete"}
	if nodes.state != "available" || pods.state != "available" {
		in.coverage = "partial"
		if nodes.state == "denied" && pods.state == "denied" {
			in.coverage = "denied"
		}
		in.findings = append(in.findings, evacuationFinding("inventory-"+nodes.state+"-"+pods.state, "Node and pod inventory is incomplete.", "Check cluster-wide node and pod list access, then refresh."))
	}
	if len(in.nodes) > evacuationNodeLimit {
		in.nodes = in.nodes[:evacuationNodeLimit]
		in.coverage = "partial"
	}
	seenNodes, seenPods := map[string]bool{}, map[string]bool{}
	q.claimUsers = map[string]int{}
	for i := range in.pods {
		pod := &in.pods[i]
		if diagnosticTerminal(pod) {
			continue
		}
		claims := map[string]bool{}
		for _, v := range pod.Spec.Volumes {
			if v.PersistentVolumeClaim != nil {
				claims[v.PersistentVolumeClaim.ClaimName] = true
			}
		}
		for name := range claims {
			q.claimUsers[pod.Namespace+"/"+name]++
		}
	}
	affected := 0
	for i := range in.nodes {
		n := &in.nodes[i]
		if seenNodes[n.Name] || n.Name == q.source.Name && n.UID != q.source.UID {
			in.coverage = "partial"
		}
		seenNodes[n.Name] = true
	}
	if !seenNodes[q.source.Name] {
		in.coverage = "partial"
	}
	for i := range in.pods {
		p := &in.pods[i]
		key := p.Namespace + "/" + p.Name
		if seenPods[key] {
			in.coverage = "partial"
		}
		seenPods[key] = true
		if p.Spec.NodeName != q.source.Name || diagnosticTerminal(p) {
			continue
		}
		affected++
		if affected > evacuationPodLimit {
			in.coverage = "partial"
			p.Spec.NodeName = ""
			continue
		}
		if q.ctx.Err() != nil {
			in.coverage = "partial"
			break
		}
		owner := q.readOwner(p)
		in.owners[p.UID] = owner
		if owner.uid == "" || owner.remaining || len(owner.findings) > 0 {
			continue
		}
		evidence := q.podEvidence(p, owner)
		in.evidence[p.UID] = evidence
	}
	for _, owner := range in.owners {
		if evacuationPartial(owner.findings) {
			in.coverage = "partial"
		}
	}
	for _, evidence := range in.evidence {
		if evacuationPartial(evidence.findings) {
			in.coverage = "partial"
		}
	}
	return planEvacuation(in)
}

func evacuationPartial(findings []client.OperationFinding) bool {
	return slices.ContainsFunc(findings, func(f client.OperationFinding) bool {
		return strings.HasSuffix(f.Code, "-denied") || strings.HasSuffix(f.Code, "-unavailable") || strings.HasSuffix(f.Code, "-partial") || strings.HasSuffix(f.Code, "-missing")
	})
}

func evacuationProjectPods(pods []core.Pod) []core.Pod {
	for i := range pods {
		p := &pods[i]
		p.ManagedFields = nil
		annotations := map[string]string{}
		for k := range p.Annotations {
			if k == core.MirrorPodAnnotationKey || k == "clusterdesk.local/protected" || strings.Contains(k, "fluxcd.io/") || strings.Contains(k, "argocd") || strings.Contains(k, "helm.sh/") {
				annotations[k] = p.Annotations[k]
			}
		}
		p.Annotations = annotations
		for _, containers := range [][]core.Container{p.Spec.Containers, p.Spec.InitContainers} {
			for j := range containers {
				c := &containers[j]
				*c = core.Container{Name: c.Name, Resources: c.Resources, RestartPolicy: c.RestartPolicy, Ports: c.Ports}
			}
		}
		p.Spec.EphemeralContainers = nil
		for _, statuses := range [][]core.ContainerStatus{p.Status.ContainerStatuses, p.Status.InitContainerStatuses} {
			for j := range statuses {
				c := &statuses[j]
				*c = core.ContainerStatus{Name: c.Name, AllocatedResources: c.AllocatedResources, Resources: c.Resources}
			}
		}
		p.Status.EphemeralContainerStatuses = nil
		p.Status.Message = ""
		p.Status.Reason = ""
		for j := range p.Status.Conditions {
			p.Status.Conditions[j].Message = ""
		}
	}
	return pods
}

func (q *evacuationLive) namespace(name string) (*core.Namespace, error) {
	if old := q.namespaces[name]; old != nil {
		return old, nil
	}
	ns, err := q.api.Namespaces().Get(q.ctx, name, meta.GetOptions{})
	if err != nil {
		return nil, err
	}
	if !diagnosticIdentity(ns, "", name) || ns.DeletionTimestamp != nil || ns.Status.Phase != core.NamespaceActive {
		return nil, kube.E(409, "The namespace changed or is not active.")
	}
	q.namespaces[name] = ns
	return ns, nil
}

func evacuationReadFinding(code, resource string, err error) client.OperationFinding {
	if err == nil {
		err = kube.E(502, "Incomplete evidence.")
	}
	state := storageReadState(err, false)
	return evacuationFinding(code+"-"+state, resource+" evidence is "+state+".", "Restore access and refresh before proceeding.")
}

func (q *evacuationLive) readOwner(p *core.Pod) evacuationOwner {
	ref := meta.GetControllerOf(p)
	block := func(code, msg string) evacuationOwner {
		return evacuationOwner{findings: []client.OperationFinding{evacuationFinding(code, msg, "Check the pod's live controller and ownership.")}}
	}
	if p.Annotations[core.MirrorPodAnnotationKey] != "" {
		mirror := slices.ContainsFunc(p.OwnerReferences, func(owner meta.OwnerReference) bool {
			return owner.APIVersion == "v1" && owner.Kind == "Node" && owner.Name == q.source.Name && owner.UID == q.source.UID
		})
		if !mirror {
			return block("mirror-identity", "The mirror pod could not be tied to this node UID.")
		}
		return evacuationOwner{kind: "Node", name: q.source.Name, uid: string(q.source.UID), remaining: true}
	}
	if ref == nil || ref.Name == "" || ref.UID == "" {
		return block("unmanaged-pod", "No live controller is recorded for this pod.")
	}
	if ref.APIVersion == virt.GroupVersion.String() && ref.Kind == "VirtualMachineInstance" {
		if externallyManaged(p.ObjectMeta) {
			return block("workload-owner", "The VM launcher pod is protected or externally managed.")
		}
		return q.vmOwner(p, *ref)
	}
	if ref.APIVersion != "apps/v1" || !slices.Contains([]string{"DaemonSet", "ReplicaSet", "StatefulSet"}, ref.Kind) {
		return block("unsupported-owner", "This controller is outside the supported pod evacuation scope.")
	}
	if ref.Kind != "DaemonSet" && externallyManaged(p.ObjectMeta) {
		return block("workload-owner", "The pod is protected or externally managed.")
	}
	key := [4]string{p.Namespace, ref.Kind, ref.Name, string(ref.UID)}
	if cached, ok := q.controllers[key]; ok {
		return cached
	}
	owner := q.loadController(p.Namespace, *ref)
	q.controllers[key] = owner
	return owner
}

func (q *evacuationLive) loadController(nsName string, ref meta.OwnerReference) evacuationOwner {
	owner := evacuationOwner{kind: ref.Kind, name: ref.Name, uid: string(ref.UID), workloadUID: string(ref.UID)}
	fail := func(f client.OperationFinding) evacuationOwner {
		owner.findings = append(owner.findings, f)
		return owner
	}
	ns, err := q.namespace(nsName)
	if err != nil {
		return fail(evacuationReadFinding("namespace", "Namespace", err))
	}
	owner.namespaceUID = string(ns.UID)
	if q.app == nil {
		q.app, err = q.c.AppsV1()
		if err != nil {
			return fail(evacuationReadFinding("controller", "Controller", err))
		}
	}
	identity := func(obj meta.Object) bool {
		return diagnosticIdentity(obj, nsName, ref.Name) && obj.GetUID() == ref.UID && obj.GetDeletionTimestamp() == nil
	}
	changed := evacuationFinding("controller-identity", "The pod's original controller changed or could not be verified.", "Refresh the workload and check its owner.")
	unstable := evacuationFinding("replicas-changing", "The controller is changing or fewer replicas are Ready and available than expected.", "Wait for the rollout, autoscaling or health checks to settle.")
	protected := evacuationFinding("workload-owner", "The workload is protected or managed by an external controller.", "Coordinate the evacuation with the workload owner.")
	fixed := evacuationFinding("fixed-node", "The controller template pins its pods to a named node.", "Resolve the fixed node assignment before evacuating.")
	switch ref.Kind {
	case "DaemonSet":
		obj, err := q.app.DaemonSets(nsName).Get(q.ctx, ref.Name, meta.GetOptions{})
		if err != nil {
			return fail(evacuationReadFinding("daemonset", "DaemonSet", err))
		}
		if !identity(obj) {
			return fail(changed)
		}
		owner.remaining, owner.revision = true, obj.ResourceVersion
	case "StatefulSet":
		obj, err := q.app.StatefulSets(nsName).Get(q.ctx, ref.Name, meta.GetOptions{})
		if err != nil {
			return fail(evacuationReadFinding("statefulset", "StatefulSet", err))
		}
		if !identity(obj) {
			return fail(changed)
		}
		if externallyManaged(obj.ObjectMeta) || len(obj.OwnerReferences) > 0 {
			return fail(protected)
		}
		if obj.Spec.Replicas == nil || *obj.Spec.Replicas < 1 || obj.Status.ObservedGeneration != obj.Generation || obj.Status.Replicas != *obj.Spec.Replicas || obj.Status.ReadyReplicas != *obj.Spec.Replicas || obj.Status.AvailableReplicas != *obj.Spec.Replicas || obj.Status.CurrentRevision == "" || obj.Status.CurrentRevision != obj.Status.UpdateRevision {
			return fail(unstable)
		}
		if obj.Spec.Template.Spec.NodeName != "" {
			return fail(fixed)
		}
		owner.replicas, owner.revision = *obj.Spec.Replicas, obj.ResourceVersion
		owner.generation = obj.Generation
		owner.lineage = setupDigest([]any{obj.UID, obj.Generation, obj.Status.CurrentRevision})
	case "ReplicaSet":
		obj, err := q.app.ReplicaSets(nsName).Get(q.ctx, ref.Name, meta.GetOptions{})
		if err != nil {
			return fail(evacuationReadFinding("replicaset", "ReplicaSet", err))
		}
		if !identity(obj) {
			return fail(changed)
		}
		if externallyManaged(obj.ObjectMeta) {
			return fail(protected)
		}
		if obj.Spec.Replicas == nil || *obj.Spec.Replicas < 1 || obj.Status.ObservedGeneration != obj.Generation || obj.Status.Replicas != *obj.Spec.Replicas || obj.Status.ReadyReplicas != *obj.Spec.Replicas || obj.Status.AvailableReplicas != *obj.Spec.Replicas {
			return fail(unstable)
		}
		if obj.Spec.Template.Spec.NodeName != "" {
			return fail(fixed)
		}
		owner.replicas, owner.revision = *obj.Spec.Replicas, obj.ResourceVersion
		owner.generation = obj.Generation
		owner.lineage = setupDigest([]any{obj.UID, obj.Generation})
		if parent := meta.GetControllerOf(obj); parent != nil {
			if parent.APIVersion != "apps/v1" || parent.Kind != "Deployment" || parent.Name == "" || parent.UID == "" {
				return fail(changed)
			}
			dep, err := q.app.Deployments(nsName).Get(q.ctx, parent.Name, meta.GetOptions{})
			if err != nil {
				return fail(evacuationReadFinding("deployment", "Deployment", err))
			}
			if !diagnosticIdentity(dep, nsName, parent.Name) || dep.UID != parent.UID {
				return fail(changed)
			}
			if externallyManaged(dep.ObjectMeta) || len(dep.OwnerReferences) > 0 {
				return fail(protected)
			}
			if dep.Spec.Replicas == nil || *dep.Spec.Replicas != owner.replicas || dep.Spec.Paused || dep.Status.ObservedGeneration != dep.Generation || dep.Status.Replicas != owner.replicas || dep.Status.AvailableReplicas != owner.replicas || dep.Status.UpdatedReplicas != owner.replicas {
				return fail(unstable)
			}
			if dep.Spec.Template.Spec.NodeName != "" {
				return fail(fixed)
			}
			owner.kind, owner.name, owner.uid = "Deployment", dep.Name, string(dep.UID)
			owner.workloadUID, owner.revision = string(dep.UID), setupDigest([]string{obj.ResourceVersion, dep.ResourceVersion})
			owner.generation = dep.Generation
			owner.lineage = setupDigest([]any{owner.lineage, dep.UID, dep.Generation})
		} else if len(obj.OwnerReferences) > 0 {
			return fail(protected)
		}
	}
	return owner
}

func (q *evacuationLive) vmOwner(p *core.Pod, ref meta.OwnerReference) evacuationOwner {
	owner := evacuationOwner{kind: ref.Kind, name: ref.Name, uid: string(ref.UID)}
	api, err := kube.Core(q.s.Cluster.Base, q.h)
	if err != nil {
		owner.findings = []client.OperationFinding{evacuationReadFinding("kubevirt", "KubeVirt", err)}
		return owner
	}
	instance, err := api.VirtualMachineInstances(p.Namespace).Get(q.ctx, ref.Name, meta.GetOptions{})
	if err != nil {
		owner.findings = []client.OperationFinding{evacuationReadFinding("kubevirt", "KubeVirt instance", err)}
		return owner
	}
	f := evacuationFinding("vm-identity", "The VM launcher cannot be tied to a live running instance on the source.", "Check KubeVirt Runtime and refresh.")
	if diagnosticIdentity(instance, p.Namespace, ref.Name) && instance.UID == ref.UID && instance.DeletionTimestamp == nil && instance.Status.NodeName == q.source.Name && instance.Status.Phase == virt.Running {
		f = evacuationFinding("vm-migration", "KubeVirt reports that this running guest cannot migrate.", "Review KubeVirt Runtime to inspect guest migration conditions.")
		if migrationEligibility(instance) == nil {
			f = evacuationFinding("vm-migration-precondition", "The installed migration API cannot bind the request to the reviewed instance UID.", "Review the guest in KubeVirt Runtime and coordinate its move before evacuating the node.")
		}
	}
	owner.findings = []client.OperationFinding{f}
	return owner
}

func (q *evacuationLive) podEvidence(p *core.Pod, owner evacuationOwner) evacuationPodEvidence {
	e := evacuationPodEvidence{findings: q.pdbFindings(p)}
	names := map[string]bool{}
	for _, mount := range p.Spec.Volumes {
		switch {
		case mount.PersistentVolumeClaim != nil:
			names[mount.PersistentVolumeClaim.ClaimName] = true
		case mount.EmptyDir != nil || mount.HostPath != nil || mount.Ephemeral != nil || mount.CSI != nil:
			e.findings = append(e.findings, evacuationFinding("local-pod-storage", "A pod-local volume could lose data during recreation.", "Review local volume data and move it to verified portable storage before evacuating."))
		case mount.ConfigMap != nil || mount.Secret != nil || mount.Projected != nil || mount.DownwardAPI != nil:
		default:
			e.findings = append(e.findings, evacuationFinding("unsupported-volume", "The pod uses an unqualified volume type.", "Check the driver's support for moving this workload."))
		}
	}
	volumes := slices.Sorted(maps.Keys(names))
	if len(volumes) > 8 {
		e.findings = append(e.findings, evacuationFinding("volume-limit", "More than eight distinct claims require verification.", "Review this workload's storage separately."))
		return e
	}
	evidence := q.s.protectionFor(owner.namespaceUID, owner.workloadUID, owner.generation, len(volumes))
	for _, name := range volumes {
		v, f := q.volume(p.Namespace, name, &evidence)
		if f.Code != "" {
			e.findings = append(e.findings, f)
			continue
		}
		e.volumes = append(e.volumes, v)
	}
	services, f := q.selectedServices(p)
	e.services = services
	if f.Code != "" {
		e.findings = append(e.findings, f)
	}
	if len(e.services) > 8 {
		e.findings = append(e.findings, evacuationFinding("service-limit", "More than eight Services select this pod.", "Verify application routing through its owner."))
		e.services = e.services[:8]
	}
	if len(e.findings) == 0 && len(e.services) > 0 {
		move := evacuationMove{Step: client.EvacuationStep{Namespace: p.Namespace}, Services: e.services}
		if f := q.endpointFinding(&move, p); f.Code != "" {
			e.findings = append(e.findings, f)
		}
	}
	return e
}

func (q *evacuationLive) budgets(ns string) diagnosticList[policy.PodDisruptionBudget] {
	if page, ok := q.policies[ns]; ok {
		return page
	}
	page := diagnosticRead(q.ctx, []string{ns}, meta.ListOptions{}, func(scope string, o meta.ListOptions) ([]policy.PodDisruptionBudget, string, error) {
		res := kube.PageResource{GroupVersionResource: policy.SchemeGroupVersion.WithResource("poddisruptionbudgets"), Kind: "PodDisruptionBudget"}
		type resourceRow struct {
			kube.ItemType              `json:",inline"`
			policy.PodDisruptionBudget `json:",inline"`
		}
		list, err := kube.ReadResourcePage[resourceRow](q.ctx, q.c, res, scope, kube.PageQuery{Continue: o.Continue, Limit: o.Limit})
		if err != nil {
			return nil, "", err
		}
		items := make([]policy.PodDisruptionBudget, len(list.Items))
		for i := range list.Items {
			row := &list.Items[i]
			if !row.ItemType.Matches(res) || !diagnosticIdentity(row, scope, "") {
				return nil, "", kube.E(502, "Invalid PodDisruptionBudget identity.")
			}
			items[i] = row.PodDisruptionBudget
			items[i].TypeMeta = row.ItemType.Meta()
		}
		return items, list.Continue, nil
	})
	q.policies[ns] = page
	return page
}

func (q *evacuationLive) pdbFindings(p *core.Pod) []client.OperationFinding {
	budgets := q.budgets(p.Namespace)
	var matches int
	var blocked bool
	if budgets.state != "available" {
		return []client.OperationFinding{evacuationFinding("pdb-"+budgets.state, "PodDisruptionBudget evidence is "+budgets.state+".", "Check discovery and permission to list policy/v1 PodDisruptionBudgets.")}
	}
	for i := range budgets.items {
		b := &budgets.items[i]
		sel, err := meta.LabelSelectorAsSelector(b.Spec.Selector)
		if err != nil {
			return []client.OperationFinding{evacuationReadFinding("pdb", "PodDisruptionBudget selector", err)}
		}
		if !sel.Matches(labels.Set(p.Labels)) {
			continue
		}
		matches++
		blocked = blocked || b.DeletionTimestamp != nil || b.Status.ObservedGeneration != b.Generation || b.Status.DisruptionsAllowed < 1 || b.Status.CurrentHealthy < b.Status.DesiredHealthy || len(b.Status.DisruptedPods) > 0
	}
	if matches > 1 {
		return []client.OperationFinding{evacuationFinding("overlapping-pdb", "Multiple PodDisruptionBudgets match this pod.", "Resolve overlapping disruption budgets before evacuation.")}
	}
	if blocked {
		return []client.OperationFinding{evacuationFinding("disruption-budget", "No current disruption slot is available for this pod.", "Wait for the workload and disruption budget to recover. Kubernetes will enforce the policy at eviction.")}
	}
	return nil
}

func (q *evacuationLive) selectedServices(p *core.Pod) ([]evacuationService, client.OperationFinding) {
	page, ok := q.services[p.Namespace]
	if !ok {
		page = diagnosticRead(q.ctx, []string{p.Namespace}, meta.ListOptions{}, func(ns string, o meta.ListOptions) ([]core.Service, string, error) {
			list, err := q.api.Services(ns).List(q.ctx, o)
			if err != nil {
				return nil, "", err
			}
			for i := range list.Items {
				if !diagnosticIdentity(&list.Items[i], ns, "") {
					return nil, "", kube.E(502, "Invalid Service identity.")
				}
			}
			return list.Items, list.Continue, nil
		})
		q.services[p.Namespace] = page
	}
	if page.state != "available" {
		return nil, evacuationFinding("services-"+page.state, "Service visibility is "+page.state+".", "Restore Service inventory access to verify application paths.")
	}
	out := []evacuationService{}
	for i := range page.items {
		s := &page.items[i]
		if len(s.Spec.Selector) == 0 || s.Spec.Type == core.ServiceTypeExternalName || !labels.SelectorFromSet(s.Spec.Selector).Matches(labels.Set(p.Labels)) {
			continue
		}
		if s.DeletionTimestamp != nil {
			return nil, evacuationFinding("service-changing", "A Service selecting this pod is being removed.", "Wait for the application path to settle.")
		}
		out = append(out, evacuationService{Name: s.Name, UID: string(s.UID)})
	}
	slices.SortFunc(out, func(a, b evacuationService) int { return strings.Compare(a.Name, b.Name) })
	return out, client.OperationFinding{}
}

func (q *evacuationLive) volume(ns, name string, evidence *protectionDecision) (evacuationVolume, client.OperationFinding) {
	v := evacuationVolume{Claim: name}
	binding := evacuationFinding("storage-binding", "A claim does not have the expected live bound volume identity.", "Inspect claim and volume binding before continuing.")
	claim, err := q.api.PersistentVolumeClaims(ns).Get(q.ctx, name, meta.GetOptions{})
	if err != nil {
		return v, evacuationReadFinding("claim", "PersistentVolumeClaim", err)
	}
	if !diagnosticIdentity(claim, ns, name) || claim.DeletionTimestamp != nil || claim.Status.Phase != core.ClaimBound || !storageValidName(claim.Spec.VolumeName) {
		return v, binding
	}
	pv, err := q.api.PersistentVolumes().Get(q.ctx, claim.Spec.VolumeName, meta.GetOptions{})
	if err != nil {
		return v, evacuationReadFinding("volume", "PersistentVolume", err)
	}
	ref := pv.Spec.ClaimRef
	if !diagnosticIdentity(pv, "", claim.Spec.VolumeName) || pv.DeletionTimestamp != nil || pv.Status.Phase != core.VolumeBound || ref == nil || ref.UID != claim.UID || ref.Name != claim.Name || ref.Namespace != ns {
		return v, binding
	}
	if pv.Spec.Local != nil || pv.Spec.HostPath != nil {
		return v, evacuationFinding("local-storage", "The bound volume relies on data stored on a local node.", "Restore or migrate the claim through its storage owner before removing this node.")
	}
	if pv.Spec.CSI == nil || pv.Spec.CSI.Driver != longhornDriver || !lhValidName("volumes", pv.Spec.CSI.VolumeHandle) {
		return v, evacuationFinding("storage-provider", "This bound volume does not have a qualified evacuation provider.", "Verify portable storage through the claim's controller.")
	}
	if claim.Spec.VolumeMode != nil && *claim.Spec.VolumeMode != core.PersistentVolumeFilesystem {
		return v, evacuationFinding("storage-mode", "This claim uses an unqualified volume mode.", "Verify filesystem storage and recovery before evacuation.")
	}
	if !evidence.verified(q.ctx, string(claim.UID)) {
		return v, evacuationFinding("restore-evidence", "The current workload generation and claim have no recent verified recovery point.", "Run and verify a restore for this workload and claim before evacuation.")
	}
	v.ClaimUID, v.Volume, v.VolumeUID = string(claim.UID), pv.Name, string(pv.UID)
	v.Driver, v.Handle = pv.Spec.CSI.Driver, pv.Spec.CSI.VolumeHandle
	if pv.Spec.NodeAffinity != nil {
		v.NodeAffinity = pv.Spec.NodeAffinity.Required
	}
	v.SingleWriter = !slices.Contains(claim.Spec.AccessModes, core.ReadWriteMany) && !slices.Contains(claim.Spec.AccessModes, core.ReadOnlyMany)
	if v.SingleWriter && q.claimUsers[ns+"/"+name] > 1 {
		return v, evacuationFinding("shared-single-writer", "Another active pod references the same single-writer claim.", "Release other mounts through their owners before moving this claim.")
	}
	uid, attached, finding := q.longhorn(v, q.source.Name)
	v.ProviderUID = uid
	if finding.Code != "" {
		return v, finding
	}
	csiAttached := q.storageAttached(v, q.source.Name)
	if q.attachments != nil && q.attachments.state != "available" {
		return v, evacuationFinding("volume-attachments-"+q.attachments.state, "CSI attachment evidence is "+q.attachments.state+".", "Check visibility of Kubernetes VolumeAttachments.")
	}
	if !attached || !csiAttached {
		return v, evacuationFinding("storage-attachment", "The volume attachment is not verified on the source pod's node.", "Check CSI attachment status and any pending detach or rebuild.")
	}
	return v, client.OperationFinding{}
}

func (q *evacuationLive) longhorn(v evacuationVolume, node string) (string, bool, client.OperationFinding) {
	providerNS := os.Getenv("CLUSTERDESK_LONGHORN_NAMESPACE")
	if providerNS == "" {
		providerNS = "longhorn-system"
	}
	if !kube.Label(providerNS) {
		return "", false, evacuationFinding("longhorn-configuration", "The Longhorn namespace configuration is invalid.", "Check the Longhorn integration configuration.")
	}
	provider := longhornRequest{ctx: q.ctx, c: q.c, providerNamespace: providerNS}
	api, err := provider.resource(longhornVolumes, "get")
	if err != nil {
		return "", false, evacuationReadFinding("longhorn-api", "Longhorn API", err)
	}
	vol, err := api.Get(q.ctx, v.Handle, meta.GetOptions{})
	if err != nil {
		return "", false, evacuationReadFinding("longhorn-volume", "Longhorn volume", err)
	}
	if !provider.expected(vol, longhornVolumes) || vol.GetName() != v.Handle || vol.GetResourceVersion() == "" || vol.GetDeletionTimestamp() != nil || v.ProviderUID != "" && string(vol.GetUID()) != v.ProviderUID {
		return "", false, evacuationFinding("longhorn-identity", "The Longhorn volume identity could not be verified.", "Inspect the CSI volume and current provider object.")
	}
	uid := string(vol.GetUID())
	if longhornString(vol.Object, "status", "robustness") != "healthy" {
		return uid, false, evacuationFinding("longhorn-health", "The Longhorn volume does not currently report healthy redundancy.", "Wait for the volume and replicas to recover.")
	}
	attached := longhornString(vol.Object, "status", "state") == "attached"
	if v.SingleWriter {
		attached = attached && longhornString(vol.Object, "status", "currentNodeID") == node
	}
	return uid, attached, client.OperationFinding{}
}

func (q *evacuationLive) storageAttached(v evacuationVolume, node string) bool {
	if q.attachments == nil {
		list := diagnosticRead(q.ctx, []string{""}, meta.ListOptions{}, func(_ string, o meta.ListOptions) ([]storage.VolumeAttachment, string, error) {
			res := kube.PageResource{GroupVersionResource: storage.SchemeGroupVersion.WithResource("volumeattachments"), Kind: "VolumeAttachment"}
			type resourceRow struct {
				kube.ItemType            `json:",inline"`
				storage.VolumeAttachment `json:",inline"`
			}
			page, err := kube.ReadResourcePage[resourceRow](q.ctx, q.c, res, "", kube.PageQuery{Continue: o.Continue, Limit: o.Limit})
			if err != nil {
				return nil, "", err
			}
			items := make([]storage.VolumeAttachment, len(page.Items))
			for i := range page.Items {
				row := &page.Items[i]
				if !row.ItemType.Matches(res) || !diagnosticIdentity(row, "", "") {
					return nil, "", fmt.Errorf("invalid volume attachment identity")
				}
				items[i] = row.VolumeAttachment
				items[i].TypeMeta = row.ItemType.Meta()
			}
			return items, page.Continue, nil
		})
		q.attachments = &list
	}
	if q.attachments.state != "available" {
		return false
	}
	var onNode bool
	for _, a := range q.attachments.items {
		if a.Spec.Source.PersistentVolumeName == nil || *a.Spec.Source.PersistentVolumeName != v.Volume {
			continue
		}
		if a.Spec.Attacher != v.Driver || a.DeletionTimestamp != nil || a.Status.AttachError != nil || a.Status.DetachError != nil {
			return false
		}
		if a.Spec.NodeName == node && a.Status.Attached {
			onNode = true
		}
		if v.SingleWriter && a.Spec.NodeName != node {
			return false
		}
	}
	return onNode
}
