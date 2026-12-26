package app

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	snapshot "github.com/kubernetes-csi/external-snapshotter/client/v8/apis/volumesnapshot/v1"
	apps "k8s.io/api/apps/v1"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	storage "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime"
	virt "kubevirt.io/api/core/v1"
	pool "kubevirt.io/api/pool/v1beta1"
	cdi "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

type storageListClient[T runtime.Object] interface {
	List(context.Context, v1.ListOptions) (T, error)
}

// storageScan visits one page at a time so dependent workload specs never
// accumulate in memory. Optional APIs can be absent before a scan starts.
func storageScan[T runtime.Object](ctx context.Context, api storageListClient[T], opts v1.ListOptions, optional bool, visit func(runtime.Object) error) error {
	pageCount := 0
	_, err := storageList(opts, func(opts v1.ListOptions) ([]struct{}, string, error) {
		page, err := api.List(ctx, opts)
		if err != nil {
			if optional && pageCount == 0 && storageReadState(err, false) == "missing" {
				return []struct{}{}, "", nil
			}
			return nil, "", err
		}
		pageCount++
		list, err := meta.ListAccessor(page)
		if err != nil {
			return nil, "", err
		}
		items, err := meta.ExtractList(page)
		if err != nil || items == nil || len(items) > storageListLimit {
			return nil, "", kube.E(http.StatusBadGateway, "Incomplete dependent resource inventory.")
		}
		for _, item := range items {
			if err := visit(item); err != nil {
				return nil, "", err
			}
		}
		return []struct{}{}, list.GetContinue(), nil
	})
	return err
}

type storageReference struct {
	namespace, claim, class string
}

// Native PVC clones may use either source field. A template can depend on
// the source before a pod or destination claim has been created.
func claimSources(spec *core.PersistentVolumeClaimSpec, ns string) (names [2]string) {
	if s := spec.DataSource; s != nil && s.Kind == "PersistentVolumeClaim" && (s.APIGroup == nil || *s.APIGroup == "") {
		names[0] = s.Name
	}
	if s := spec.DataSourceRef; s != nil && s.Kind == "PersistentVolumeClaim" && (s.APIGroup == nil || *s.APIGroup == "") &&
		(s.Namespace == nil || *s.Namespace == "" || *s.Namespace == ns) {
		names[1] = s.Name
	}
	return
}

func (r storageReference) cloneSource(spec *core.PersistentVolumeClaimSpec) bool {
	if r.claim == "" {
		return false
	}
	names := claimSources(spec, r.namespace)
	return names[0] == r.claim || names[1] == r.claim
}

func (r storageReference) podVolumes(spec *core.PodSpec, generatedFor string) bool {
	for _, v := range spec.Volumes {
		if r.claim != "" && v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == r.claim {
			return true
		}
		if v.Ephemeral != nil && v.Ephemeral.VolumeClaimTemplate != nil {
			t := v.Ephemeral.VolumeClaimTemplate
			if r.cloneSource(&t.Spec) {
				return true
			}
			if r.claim != "" && generatedFor != "" && generatedFor+"-"+v.Name == r.claim {
				return true
			}
			if r.class != "" && t.Spec.StorageClassName != nil && *t.Spec.StorageClassName == r.class {
				return true
			}
		}
	}
	return false
}

func (r storageReference) statefulClaims(obj *apps.StatefulSet) bool {
	for _, t := range obj.Spec.VolumeClaimTemplates {
		if r.cloneSource(&t.Spec) || r.class != "" && storageClassName(&t) == r.class {
			return true
		}
		if ordinal, ok := strings.CutPrefix(r.claim, t.Name+"-"+obj.Name+"-"); ok {
			if _, err := strconv.ParseUint(ordinal, 10, 32); err == nil {
				return true
			}
		}
	}
	return false
}

func (r storageReference) virtVolumes(spec *virt.VirtualMachineInstanceSpec) bool {
	if r.claim == "" {
		return false
	}
	for _, v := range spec.Volumes {
		if v.PersistentVolumeClaim != nil && v.PersistentVolumeClaim.ClaimName == r.claim ||
			v.DataVolume != nil && v.DataVolume.Name == r.claim ||
			v.Ephemeral != nil && v.Ephemeral.PersistentVolumeClaim != nil && v.Ephemeral.PersistentVolumeClaim.ClaimName == r.claim ||
			v.MemoryDump != nil && v.MemoryDump.ClaimName == r.claim {
			return true
		}
	}
	return false
}

func (r storageReference) dataVolume(spec *cdi.DataVolumeSpec, ns string) bool {
	if r.class != "" {
		return spec.PVC != nil && spec.PVC.StorageClassName != nil && *spec.PVC.StorageClassName == r.class ||
			spec.Storage != nil && spec.Storage.StorageClassName != nil && *spec.Storage.StorageClassName == r.class
	}
	if spec.Source == nil || spec.Source.PVC == nil {
		return false
	}
	ref := spec.Source.PVC
	return ref.Name == r.claim && (ref.Namespace == r.namespace || ref.Namespace == "" && ns == r.namespace)
}

func (r storageReference) virtualMachine(spec *virt.VirtualMachineSpec, ns string) bool {
	if spec.Template != nil && r.virtVolumes(&spec.Template.Spec) {
		return true
	}
	for _, template := range spec.DataVolumeTemplates {
		if r.dataVolume(&template.Spec, ns) {
			return true
		}
	}
	return false
}

func (r storageReference) visitor(visit func(client.StorageConsumer) error) func(runtime.Object) error {
	return func(item runtime.Object) error {
		m, err := meta.Accessor(item)
		if err != nil {
			return err
		}
		ns := m.GetNamespace()
		if !kube.Label(ns) || r.namespace != "" && ns != r.namespace || !storageIdentity(m, ns, "") {
			return kube.E(http.StatusBadGateway, "Unexpected dependent resource identity.")
		}
		out := client.StorageConsumer{Name: m.GetName(), Namespace: ns}
		var used bool
		switch obj := item.(type) {
		case *core.Pod:
			out.Kind, out.Node = "Pod", storageName(obj.Spec.NodeName)
			out.Phase = storagePhase(obj.ObjectMeta, string(obj.Status.Phase), "Pending", "Running", "Unknown", "Succeeded", "Failed")
			active := obj.Status.Phase != core.PodSucceeded && obj.Status.Phase != core.PodFailed
			used = active && r.podVolumes(&obj.Spec, obj.Name)
		case *core.ReplicationController:
			out.Kind = "ReplicationController"
			used = obj.Spec.Template != nil && r.podVolumes(&obj.Spec.Template.Spec, "")
		case *apps.Deployment:
			out.Kind = "Deployment"
			used = r.podVolumes(&obj.Spec.Template.Spec, "")
		case *apps.DaemonSet:
			out.Kind = "DaemonSet"
			used = r.podVolumes(&obj.Spec.Template.Spec, "")
		case *apps.ReplicaSet:
			out.Kind = "ReplicaSet"
			used = r.podVolumes(&obj.Spec.Template.Spec, "")
		case *apps.StatefulSet:
			out.Kind = "StatefulSet"
			used = r.podVolumes(&obj.Spec.Template.Spec, "") || r.statefulClaims(obj)
		case *batch.Job:
			out.Kind = "Job"
			used = r.podVolumes(&obj.Spec.Template.Spec, "")
		case *batch.CronJob:
			out.Kind = "CronJob"
			used = r.podVolumes(&obj.Spec.JobTemplate.Spec.Template.Spec, "")
		case *virt.VirtualMachine:
			out.Kind = "VirtualMachine"
			used = r.virtualMachine(&obj.Spec, ns)
		case *virt.VirtualMachineInstanceReplicaSet:
			out.Kind = "VirtualMachineInstanceReplicaSet"
			used = obj.Spec.Template != nil && r.virtVolumes(&obj.Spec.Template.Spec)
		case *virt.VirtualMachineInstance:
			out.Kind, out.Node = "VirtualMachineInstance", storageName(obj.Status.NodeName)
			out.Phase = storagePhase(obj.ObjectMeta, string(obj.Status.Phase), "Pending", "Scheduling", "Scheduled", "Running", "Failed", "Succeeded", "Unknown")
			used = r.virtVolumes(&obj.Spec)
		case *pool.VirtualMachinePool:
			out.Kind = "VirtualMachinePool"
			used = obj.Spec.VirtualMachineTemplate != nil && r.virtualMachine(&obj.Spec.VirtualMachineTemplate.Spec, ns)
		case *cdi.DataVolume:
			out.Kind = "DataVolume"
			used = r.claim != "" && obj.Name == r.claim || r.dataVolume(&obj.Spec, ns)
		case *core.PersistentVolumeClaim:
			out.Kind = "PersistentVolumeClaim"
			used = r.cloneSource(&obj.Spec)
			// Ready snapshots can still depend on their source (e.g. Longhorn snap).
		case *snapshot.VolumeSnapshot:
			out.Kind = "VolumeSnapshot"
			used = r.claim != "" && obj.Spec.Source.PersistentVolumeClaimName != nil &&
				*obj.Spec.Source.PersistentVolumeClaimName == r.claim
		default:
			return kube.E(http.StatusBadGateway, "Unexpected dependent resource type.")
		}
		if used {
			return visit(out)
		}
		return nil
	}
}

// Detail views can show partial coverage. Destructive reviews stop at the
// first failed read or matching reference.
type consumerScan struct {
	visit      func(runtime.Object) error
	stopOnUse  bool
	complete   int
	firstError error
}

func (s *consumerScan) accept(ctx context.Context, err error) bool {
	if ctx.Err() != nil {
		s.firstError = ctx.Err()
		return false
	}
	if err == nil {
		s.complete++
		return true
	}
	if s.firstError == nil {
		s.firstError = err
	}
	return !s.stopOnUse
}

// Scan references that can exist even when no guest or pod is running.
// Disk reviews already check pods, VM runtime state and storage copies, so
// they use only this part of the claim scan.
func (a storageAPI) scanTemplates(ctx context.Context, ref storageReference, scan *consumerScan) error {
	ns, opts, visit := ref.namespace, v1.ListOptions{}, scan.visit
	if !scan.accept(ctx, storageScan(ctx, a.core.ReplicationControllers(ns), opts, false, visit)) {
		return scan.firstError
	}
	app, err := kube.NewClients(a.base, a.caller).AppsV1()
	if err != nil {
		return err
	}
	if !scan.accept(ctx, storageScan(ctx, app.Deployments(ns), opts, false, visit)) ||
		!scan.accept(ctx, storageScan(ctx, app.StatefulSets(ns), opts, false, visit)) ||
		!scan.accept(ctx, storageScan(ctx, app.DaemonSets(ns), opts, false, visit)) ||
		!scan.accept(ctx, storageScan(ctx, app.ReplicaSets(ns), opts, false, visit)) {
		return scan.firstError
	}
	b, err := kube.Batch(a.base, a.caller)
	if err != nil {
		return err
	}
	if !scan.accept(ctx, storageScan(ctx, b.Jobs(ns), opts, false, visit)) || !scan.accept(ctx, storageScan(ctx, b.CronJobs(ns), opts, false, visit)) {
		return scan.firstError
	}
	k, err := kube.Core(a.base, a.caller)
	if err != nil {
		return err
	}
	if !scan.accept(ctx, storageScan(ctx, k.VirtualMachineInstanceReplicaSets(ns), opts, true, visit)) {
		return scan.firstError
	}
	p, err := kube.Pools(a.base, a.caller)
	if err != nil {
		return err
	}
	if !scan.accept(ctx, storageScan(ctx, p.VirtualMachinePools(ns), opts, true, visit)) {
		return scan.firstError
	}
	if ref.claim != "" {
		api, err := kube.CSISnapshots(a.base, a.caller)
		if err != nil {
			return err
		}
		if !scan.accept(ctx, storageScan(ctx, api.VolumeSnapshots(ns), opts, true, visit)) {
			return scan.firstError
		}
	}
	return nil
}

func (a storageAPI) storageConsumers(ctx context.Context, ref storageReference, stopOnUse bool) (client.StorageConsumerList, error) {
	out := client.StorageConsumerList{State: "available", Items: []client.StorageConsumer{}}
	visit := ref.visitor(func(consumer client.StorageConsumer) error {
		if stopOnUse {
			return kube.E(http.StatusConflict, "A workload, clone, or snapshot still references this resource.")
		}
		out.Items = append(out.Items, consumer)
		return nil
	})

	ns, opts := ref.namespace, v1.ListOptions{}
	scan := consumerScan{visit: visit, stopOnUse: stopOnUse}
	if !scan.accept(ctx, storageScan(ctx, a.core.Pods(ns), opts, false, visit)) {
		return out, scan.firstError
	}
	if err := a.scanTemplates(ctx, ref, &scan); err != nil {
		return out, err
	}
	k, err := kube.Core(a.base, a.caller)
	if err != nil {
		return out, err
	}
	if !scan.accept(ctx, storageScan(ctx, k.VirtualMachines(ns), opts, true, visit)) ||
		!scan.accept(ctx, storageScan(ctx, k.VirtualMachineInstances(ns), opts, true, visit)) {
		return out, scan.firstError
	}
	d, err := kube.CDI(a.base, a.caller)
	if err != nil {
		return out, err
	}
	if !scan.accept(ctx, storageScan(ctx, d.DataVolumes(ns), opts, true, visit)) {
		return out, scan.firstError
	}
	if ref.claim != "" && !scan.accept(ctx, storageScan(ctx, a.core.PersistentVolumeClaims(ns), opts, false, visit)) {
		return out, scan.firstError
	}
	out.State = storageReadState(scan.firstError, scan.complete > 0 || len(out.Items) > 0)
	return out, scan.firstError
}

func (a storageAPI) storageAttachments(ctx context.Context, volume string) (client.StorageAttachmentList, error) {
	out := client.StorageAttachmentList{State: "available", Items: []client.StorageAttachment{}}
	err := storageScan(ctx, a.driver.VolumeAttachments(), v1.ListOptions{}, false, func(item runtime.Object) error {
		v := item.(*storage.VolumeAttachment)
		if !storageIdentity(v, "", "") {
			return kube.E(http.StatusBadGateway, "Unexpected VolumeAttachment identity.")
		}
		if v.Spec.Source.PersistentVolumeName != nil && *v.Spec.Source.PersistentVolumeName == volume {
			out.Items = append(out.Items, client.StorageAttachment{
				Name: v.Name, Node: storageName(v.Spec.NodeName), Attacher: storageDriverName(v.Spec.Attacher),
				Attached: v.Status.Attached, Deleting: v.DeletionTimestamp != nil,
			})
		}
		return nil
	})
	out.State = storageReadState(err, len(out.Items) > 0)
	return out, err
}

func (a storageAPI) storageEvents(ctx context.Context, pvc *core.PersistentVolumeClaim) ([]string, string) {
	out := []string{}
	selector := fields.Set{"involvedObject.uid": string(pvc.UID), "involvedObject.kind": "PersistentVolumeClaim"}.AsSelector().String()
	err := storageScan(ctx, a.core.Events(pvc.Namespace), v1.ListOptions{FieldSelector: selector}, false, func(item runtime.Object) error {
		event := item.(*core.Event)
		ref := event.InvolvedObject
		if ref.UID != pvc.UID || ref.Namespace != pvc.Namespace || ref.Name != pvc.Name || ref.Kind != "PersistentVolumeClaim" {
			return nil
		}
		switch event.Reason {
		case "WaitForFirstConsumer", "WaitForPodScheduled", "Provisioning", "ExternalProvisioning", "ProvisioningFailed", "FailedBinding", "VolumeMismatch", "Resizing", "FileSystemResizeRequired", "VolumeResizeFailed", "FileSystemResizeFailed":
			if !slices.Contains(out, event.Reason) {
				out = append(out, event.Reason)
			}
		}
		return nil
	})
	slices.Sort(out)
	return out, storageReadState(err, len(out) > 0)
}

func storageClaimConditions(pvc *core.PersistentVolumeClaim) []string {
	out := []string{}
	for _, condition := range pvc.Status.Conditions {
		if condition.Status != core.ConditionTrue {
			continue
		}
		switch condition.Type {
		case core.PersistentVolumeClaimResizing, core.PersistentVolumeClaimFileSystemResizePending:
			if !slices.Contains(out, string(condition.Type)) {
				out = append(out, string(condition.Type))
			}
		}
	}
	slices.Sort(out)
	return out
}

func storageLonghornLink(v *core.PersistentVolume) string {
	if v.Spec.CSI != nil && v.Spec.CSI.Driver == storageLonghorn {
		return storageName(v.Spec.CSI.VolumeHandle)
	}
	return ""
}

func storageBindingState(err error) string {
	state := storageReadState(err, false)
	if state == "available" || state == "partial" {
		return "unavailable"
	}
	return state
}

func (s *Server) storageClaimDetail(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	a, err := openStorage(s.Cluster.Base, h)
	if err != nil {
		return err
	}
	ctx, ns, name := r.Context(), r.PathValue("ns"), r.PathValue("name")
	pvc, err := a.claim(ctx, ns, name)
	if err != nil {
		return storageError(err, "Could not read the storage claim.")
	}
	out := client.StorageClaimDetail{
		Claim: storageClaimSummary(pvc), BindingState: "unbound", ClassState: "available",
		Conditions: storageClaimConditions(pvc),
	}
	consumerDone := make(chan client.StorageConsumerList, 1)
	go func() {
		got, err := a.storageConsumers(ctx, storageReference{namespace: ns, claim: name}, false)
		if err != nil && got.State == "available" {
			got.State = storageReadState(err, len(got.Items) > 0)
		}
		consumerDone <- got
	}()
	type observedEvents struct {
		observations []string
		state        string
	}
	eventsDone := make(chan observedEvents, 1)
	go func() {
		events, state := a.storageEvents(ctx, pvc)
		eventsDone <- observedEvents{events, state}
	}()

	if class := out.Claim.StorageClass; class != "" {
		sc, err := a.class(ctx, class)
		out.ClassState = storageReadState(err, false)
		if err == nil {
			sc := storageClassSummary(sc)
			out.StorageClass = &sc
		}
	}
	if volume := out.Claim.VolumeName; volume != "" {
		pv, err := a.volume(ctx, volume)
		switch {
		case err != nil:
			out.BindingState = storageBindingState(err)
		case !storageBinding(pvc, pv):
			out.BindingState = "stale"
		default:
			out.BindingState = "bound"
			summary := storageVolumeSummary(pv)
			out.Volume = &summary
			out.LonghornVolume = storageLonghornLink(pv)
			attachments, _ := a.storageAttachments(ctx, pv.Name)
			out.Attachments = &attachments
		}
	}
	out.Consumers = <-consumerDone
	events := <-eventsDone
	out.Observations, out.EventsState = events.observations, events.state
	storageOutput(w, http.StatusOK, out)
	return nil
}

func (s *Server) storageVolumeDetail(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	a, err := openStorage(s.Cluster.Base, h)
	if err != nil {
		return err
	}
	ctx, name := r.Context(), r.PathValue("name")
	pv, err := a.volume(ctx, name)
	if err != nil {
		return storageError(err, "Could not read the persistent volume.")
	}
	out := client.StorageVolumeDetail{Volume: storageVolumeSummary(pv), BindingState: "unbound"}
	attachDone := make(chan client.StorageAttachmentList, 1)
	go func() {
		got, _ := a.storageAttachments(ctx, name)
		attachDone <- got
	}()
	if ref := pv.Spec.ClaimRef; ref != nil {
		out.BindingState = "stale"
		if kube.Label(ref.Namespace) && storageValidName(ref.Name) && ref.UID != "" {
			pvc, err := a.claim(ctx, ref.Namespace, ref.Name)
			switch {
			case err != nil:
				out.BindingState = storageBindingState(err)
			case storageBinding(pvc, pv):
				out.BindingState = "bound"
				out.LonghornVolume = storageLonghornLink(pv)
				summary := storageClaimSummary(pvc)
				out.Claim = &summary
				out.CanRetain = storageCanRetain(pv, pvc)
			}
		}
	}
	out.Attachments = <-attachDone
	storageOutput(w, http.StatusOK, out)
	return nil
}
