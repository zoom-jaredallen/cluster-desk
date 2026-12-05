package app

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	clone "kubevirt.io/api/clone/v1beta1"
	virt "kubevirt.io/api/core/v1"
	snapshot "kubevirt.io/api/snapshot/v1beta1"
)

const sourceVMUID = "clusterdesk.local/source-vm-uid"

// The annotation associates pending operations with a drawer. Only KubeVirt's
// observed source UID can qualify a snapshot for restore.
func snapshotBelongsTo(o *snapshot.VirtualMachineSnapshot, vm, uid string) bool {
	// A clone controller can remove its temporary snapshot as soon as copying finishes.
	for _, owner := range o.OwnerReferences {
		if owner.Kind == clone.VirtualMachineCloneKind.Kind && strings.HasPrefix(owner.APIVersion, clone.SchemeGroupVersion.Group+"/") {
			return false
		}
	}
	src := o.Spec.Source
	kind := virt.VirtualMachineGroupVersionKind
	if src.APIGroup == nil || *src.APIGroup != kind.Group || src.Kind != kind.Kind || src.Name != vm {
		return false
	}
	if s := o.Status; s != nil && s.SourceUID != nil && *s.SourceUID != "" {
		return string(*s.SourceUID) == uid
	}
	return o.Annotations[sourceVMUID] == uid
}

func restorable(o *snapshot.VirtualMachineSnapshot, vm, uid string) bool {
	s := o.Status
	return s != nil && s.SourceUID != nil && string(*s.SourceUID) == uid &&
		o.UID != "" && o.DeletionTimestamp == nil && s.ReadyToUse != nil && *s.ReadyToUse &&
		s.Phase == snapshot.Succeeded && s.Error == nil && snapshotBelongsTo(o, vm, uid)
}

func recoveryOperation(m *metav1.ObjectMeta, action, phase string) client.RecoveryOperation {
	op := client.RecoveryOperation{Action: action, Name: m.Name, UID: string(m.UID), Phase: phase}
	if !m.CreationTimestamp.IsZero() {
		op.Created = m.CreationTimestamp.UTC().Format(time.RFC3339)
	}
	if op.Phase == "" {
		op.Phase = "Pending"
	}
	if m.DeletionTimestamp != nil {
		op.Phase = "Deleting"
	}
	return op
}

func snapshotOperation(o *snapshot.VirtualMachineSnapshot, vm, uid string) client.RecoveryOperation {
	s := o.Status
	if s == nil {
		return recoveryOperation(&o.ObjectMeta, "snapshot", "")
	}
	ready := restorable(o, vm, uid)
	phase := string(s.Phase)
	if ready {
		phase = "Ready"
	} else if s.Phase == snapshot.Succeeded {
		phase = "Not ready"
	}
	op := recoveryOperation(&o.ObjectMeta, "snapshot", phase)
	op.Restorable = ready
	if v := s.SnapshotVolumes; v != nil {
		op.IncludedVolumes = v.IncludedVolumes
		op.ExcludedVolumes = v.ExcludedVolumes
	}
	if s.Error != nil || s.Phase == snapshot.Failed {
		op.Message = "KubeVirt reported a snapshot failure. Check snapshot events and storage support."
	}
	return op
}

func cloneOperation(o *clone.VirtualMachineClone) client.RecoveryOperation {
	op := recoveryOperation(&o.ObjectMeta, "clone", string(o.Status.Phase))
	if target := o.Spec.Target; target != nil {
		op.Target = target.Name
	}
	if source := o.Spec.Source; source != nil && source.Kind == "VirtualMachineSnapshot" {
		if o.Annotations["clusterdesk.local/copy-action"] != "clone" {
			op.Action = "restore"
		}
		op.Snapshot = source.Name
	}
	if o.Status.Phase == clone.Failed {
		op.Message = "KubeVirt reported a copy failure. Check clone and restore events, storage readiness and namespace quota."
	}
	return op
}

func readRecovery(page func(metav1.ListOptions) (string, error)) (string, error) {
	opts := metav1.ListOptions{Limit: 100}
	for range recoveryMaxPages {
		next, err := page(opts)
		if err != nil {
			err = kube.SDKError(err)
			var upstream *kube.Error
			if errors.As(err, &upstream) {
				switch upstream.Code {
				case http.StatusForbidden:
					return "Listing denied in this namespace.", nil
				case http.StatusNotFound:
					return "The KubeVirt v1beta1 API is unavailable.", nil
				}
			}
			return "", recoveryError(err, "KubeVirt recovery inventory could not be read.")
		}
		if next == "" {
			return "", nil
		}
		if next == opts.Continue {
			break
		}
		opts.Continue = next
	}
	return "The recovery list is incomplete. Its page limit or continuation failed.", nil
}

func (s *Server) vmRecovery(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	uid := r.Header.Get("X-ClusterDesk-VM-UID")
	if uid == "" {
		return kube.E(400, "Select a VM with a known UID")
	}
	vm := r.PathValue("name")
	ns := r.PathValue("ns")
	ctx := r.Context()
	core, err := kube.Core(s.Cluster.Base, c)
	if err != nil {
		return err
	}
	vms := core.VirtualMachines(ns)
	current, err := vms.Get(ctx, vm, metav1.GetOptions{})
	if err != nil {
		return recoveryError(err, "The source VM could not be read. Check namespace access and refresh.")
	}
	if !recoveryIdentity(current.ObjectMeta, ns, vm) || string(current.UID) != uid || current.DeletionTimestamp != nil {
		return kube.E(409, "The VM changed or is being deleted. Refresh inventory.")
	}
	snapshotClient, err := kube.Snapshots(s.Cluster.Base, c)
	if err != nil {
		return err
	}
	snapshots := snapshotClient.VirtualMachineSnapshots(ns)
	cloneClient, err := kube.Clones(s.Cluster.Base, c)
	if err != nil {
		return err
	}
	clones := cloneClient.VirtualMachineClones(ns)
	if r.Method == http.MethodGet {
		report := client.VMRecovery{Operations: []client.RecoveryOperation{}}
		report.SnapshotIssue, err = readRecovery(func(opts metav1.ListOptions) (string, error) {
			page, err := snapshots.List(ctx, opts)
			if err != nil {
				return "", err
			}
			for i := range page.Items {
				o := &page.Items[i]
				if snapshotBelongsTo(o, vm, uid) {
					report.Operations = append(report.Operations, snapshotOperation(o, vm, uid))
				}
			}
			return page.Continue, nil
		})
		if err != nil {
			return err
		}
		report.CloneIssue, err = readRecovery(func(opts metav1.ListOptions) (string, error) {
			page, err := clones.List(ctx, opts)
			if err != nil {
				return "", err
			}
			for i := range page.Items {
				o := &page.Items[i]
				if o.Annotations[sourceVMUID] == uid {
					report.Operations = append(report.Operations, cloneOperation(o))
				}
			}
			return page.Continue, nil
		})
		if err != nil {
			return err
		}
		sort.SliceStable(report.Operations, func(i, j int) bool { return report.Operations[i].Created > report.Operations[j].Created })
		output(w, 200, report)
		return nil
	}
	var req client.RecoveryRequest
	if err := decode(w, r, &req); err != nil {
		return err
	}
	if !kube.Label(req.Name) {
		return kube.E(400, "Use a lowercase DNS label of up to 63 characters")
	}
	if req.Action == "snapshot" && (req.Snapshot != "" || req.SnapshotUID != "") {
		return kube.E(400, "A new snapshot cannot reference another snapshot")
	}
	annotations := map[string]string{sourceVMUID: uid}
	metadata := metav1.ObjectMeta{Name: req.Name, Namespace: ns, Annotations: annotations}
	kind := virt.VirtualMachineGroupVersionKind
	source := recoveryRef(kind.Group, kind.Kind, vm)
	switch req.Action {
	case "snapshot":
		_, err = snapshots.Create(ctx, &snapshot.VirtualMachineSnapshot{
			ObjectMeta: metadata,
			Spec:       snapshot.VirtualMachineSnapshotSpec{Source: source},
		}, metav1.CreateOptions{})
	case "clone", "restore":
		if req.Name == vm {
			return kube.E(400, "Choose a different VM name")
		}
		var reviewed *snapshot.VirtualMachineSnapshot
		// Keep direct clone support for diskless clients. A temporary clone
		// snapshot can disappear before asynchronous CSI restore finishes.
		if req.Action == "clone" && req.Snapshot == "" && req.SnapshotUID == "" {
			t := current.Spec.Template
			if t == nil || len(t.Spec.Volumes) > 0 || len(t.Spec.Domain.Devices.Disks) > 0 {
				return kube.E(409, "Take a snapshot first and supply its name and UID. Keep it until you verify the copied disks.")
			}
		} else {
			if !kube.Name(req.Snapshot) || req.SnapshotUID == "" {
				return kube.E(400, "Select a snapshot with a known UID")
			}
			snap, getErr := snapshots.Get(ctx, req.Snapshot, metav1.GetOptions{})
			if getErr != nil {
				return recoveryError(getErr, "The selected snapshot could not be read.")
			}
			if !recoveryIdentity(snap.ObjectMeta, ns, req.Snapshot) || string(snap.UID) != req.SnapshotUID || !restorable(snap, vm, uid) {
				return kube.E(409, "Select a ready snapshot of this VM and check its identity again")
			}
			if snap.Status.VirtualMachineSnapshotContentName != nil {
				diskCtx, cancel := context.WithTimeout(ctx, recoveryDiskBudget)
				evidence := inspectRecoveryDisks(diskCtx, s.Cluster.Base, c, snapshotClient, ns, snap)
				cancel()
				if evidence.report.CopyBlockReason != "" {
					return kube.E(409, evidence.report.CopyBlockReason)
				}
			}
			reviewed = snap
			source = recoveryRef(snapshot.SchemeGroupVersion.Group, "VirtualMachineSnapshot", req.Snapshot)
			annotations[recoverySnapshotUIDAnnotation] = req.SnapshotUID
			annotations["clusterdesk.local/copy-action"] = req.Action
		}
		// The native clone controller resolves references by name. Reject existing
		// targets and use one clone object name per destination to avoid duplicates.
		_, getErr := vms.Get(ctx, req.Name, metav1.GetOptions{})
		if getErr == nil {
			return kube.E(409, "That VM already exists. Choose an unused name.")
		}
		getErr = kube.SDKError(getErr)
		var upstream *kube.Error
		if !errors.As(getErr, &upstream) || upstream.Code != http.StatusNotFound {
			return recoveryError(getErr, "The destination VM name could not be checked.")
		}
		live, getErr := vms.Get(ctx, vm, metav1.GetOptions{})
		if getErr != nil {
			return recoveryError(getErr, "The source VM could not be rechecked.")
		}
		if !recoveryIdentity(live.ObjectMeta, ns, vm) || live.UID != current.UID || live.ResourceVersion != current.ResourceVersion || live.DeletionTimestamp != nil {
			return kube.E(409, "The source VM changed during recovery review. Refresh before submitting.")
		}
		if reviewed != nil {
			live, getErr := snapshots.Get(ctx, reviewed.Name, metav1.GetOptions{})
			if getErr != nil {
				return recoveryError(getErr, "The selected snapshot could not be rechecked.")
			}
			if !recoveryIdentity(live.ObjectMeta, ns, reviewed.Name) || live.UID != reviewed.UID || live.ResourceVersion != reviewed.ResourceVersion || !restorable(live, vm, uid) {
				return kube.E(409, "The selected snapshot changed during review. Refresh before submitting.")
			}
		}
		target := recoveryRef(kind.Group, kind.Kind, req.Name)
		_, err = clones.Create(ctx, &clone.VirtualMachineClone{
			ObjectMeta: metadata,
			Spec:       clone.VirtualMachineCloneSpec{Source: &source, Target: &target},
		}, metav1.CreateOptions{})
	default:
		return kube.E(400, "Choose snapshot, clone or restore")
	}
	if err != nil {
		return recoveryError(err, "KubeVirt did not confirm the recovery request. Check permissions and existing operations before retrying.")
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

func recoveryRef(group, kind, name string) corev1.TypedLocalObjectReference {
	return corev1.TypedLocalObjectReference{APIGroup: &group, Kind: kind, Name: name}
}
