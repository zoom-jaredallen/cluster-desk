package app

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

const (
	snapshotVersion = "snapshot.kubevirt.io/v1beta1"
	cloneVersion    = "clone.kubevirt.io/v1beta1"
	sourceVMUID     = "clusterdesk.local/source-vm-uid"
)

// These annotations associate pending operations with a drawer. Only KubeVirt's
// observed source UID can qualify a snapshot for restore.
type recoveryResource struct {
	Metadata struct {
		Name, UID, CreationTimestamp, DeletionTimestamp string
		OwnerReferences                                 []struct{ APIVersion, Kind string }
		Annotations                                     map[string]string
	}
	Spec struct {
		Source, Target struct{ APIGroup, Kind, Name string }
	}
	Status struct {
		Phase, SourceUID string
		ReadyToUse       bool
		SnapshotVolumes  struct{ IncludedVolumes, ExcludedVolumes []string }
		Error            *struct{ Message string }
		Conditions       []struct{ Type, Status, Reason, Message string }
	}
}

func (o recoveryResource) belongsTo(vm, uid string) bool {
	// A clone controller can remove its temporary snapshot as soon as copying finishes.
	for _, owner := range o.Metadata.OwnerReferences {
		if owner.Kind == "VirtualMachineClone" && strings.HasPrefix(owner.APIVersion, "clone.kubevirt.io/") {
			return false
		}
	}
	src := o.Spec.Source
	if src.APIGroup != "kubevirt.io" || src.Kind != "VirtualMachine" || src.Name != vm {
		return false
	}
	if o.Status.SourceUID != "" {
		return o.Status.SourceUID == uid
	}
	return o.Metadata.Annotations[sourceVMUID] == uid
}

func (o recoveryResource) restorable(vm, uid string) bool {
	return o.belongsTo(vm, uid) && o.Status.SourceUID == uid && o.Metadata.UID != "" && o.Metadata.DeletionTimestamp == "" && o.Status.ReadyToUse && o.Status.Phase == "Succeeded" && o.Status.Error == nil
}

func (o recoveryResource) operation(snapshot bool, vm, uid string) (client.RecoveryOperation, bool) {
	m, s := o.Metadata, o.Status
	op := client.RecoveryOperation{Name: m.Name, UID: m.UID, Created: m.CreationTimestamp, Phase: s.Phase}
	if snapshot {
		if !o.belongsTo(vm, uid) {
			return op, false
		}
		op.Action = "snapshot"
		op.Restorable = o.restorable(vm, uid)
		op.IncludedVolumes = s.SnapshotVolumes.IncludedVolumes
		op.ExcludedVolumes = s.SnapshotVolumes.ExcludedVolumes
		if op.Restorable {
			op.Phase = "Ready"
		} else if op.Phase == "Succeeded" {
			op.Phase = "Not ready"
		}
	} else {
		if m.Annotations[sourceVMUID] != uid {
			return op, false
		}
		op.Action = "clone"
		op.Target = o.Spec.Target.Name
		if o.Spec.Source.Kind == "VirtualMachineSnapshot" {
			op.Action = "restore"
			if m.Annotations["clusterdesk.local/copy-action"] == "clone" {
				op.Action = "clone"
			}
			op.Snapshot = o.Spec.Source.Name
		}
	}
	if op.Phase == "" {
		op.Phase = "Pending"
	}
	var details []string
	for _, condition := range s.Conditions {
		detail := strings.TrimSpace(condition.Reason + " " + condition.Message)
		if detail != "" {
			details = append(details, detail)
		}
	}
	op.Message = strings.Join(details, " · ")
	if s.Error != nil {
		op.Message = s.Error.Message
	}
	if m.DeletionTimestamp != "" {
		op.Phase = "Deleting"
	}
	return op, true
}

func readRecovery(ctx context.Context, c *http.Client, endpoint, vm, uid string, snapshot bool, out *[]client.RecoveryOperation) (string, error) {
	cursor := ""
	for {
		var page struct {
			Metadata struct{ Continue string }
			Items    []recoveryResource
		}
		uri := endpoint + "?limit=100"
		if cursor != "" {
			uri += "&continue=" + url.QueryEscape(cursor)
		}
		if err := kube.JSON(ctx, c, "GET", uri, "", nil, &page); err != nil {
			var e *kube.Error
			if errors.As(err, &e) {
				switch e.Code {
				case 403:
					return "Listing denied in this namespace.", nil
				case 404:
					return "The KubeVirt v1beta1 API is unavailable.", nil
				}
			}
			return "", err
		}
		for _, o := range page.Items {
			if op, ok := o.operation(snapshot, vm, uid); ok {
				*out = append(*out, op)
			}
		}
		cursor = page.Metadata.Continue
		if cursor == "" {
			return "", nil
		}
	}
}

func (s *Server) vmRecovery(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	uid := r.Header.Get("X-ClusterDesk-VM-UID")
	if uid == "" {
		return kube.E(400, "Select a VM with a known UID")
	}
	vm := r.PathValue("name")
	ns := "/namespaces/" + r.PathValue("ns") + "/"
	base := s.Cluster.Base + "/apis/"
	vms := base + "kubevirt.io/v1" + ns + "virtualmachines/"
	snapshots := base + snapshotVersion + ns + "virtualmachinesnapshots"
	clones := base + cloneVersion + ns + "virtualmachineclones"
	ctx := r.Context()
	var current struct {
		Metadata struct{ UID, DeletionTimestamp string }
		Spec     struct {
			Template *struct {
				Spec struct {
					Volumes []struct{}
					Domain  struct{ Devices struct{ Disks []struct{} } }
				}
			}
		}
	}
	if err := kube.JSON(ctx, c, "GET", vms+vm, "", nil, &current); err != nil {
		return err
	}
	if current.Metadata.UID != uid || current.Metadata.DeletionTimestamp != "" {
		return kube.E(409, "The VM changed or is being deleted. Refresh inventory.")
	}
	if r.Method == http.MethodGet {
		report := client.VMRecovery{Operations: []client.RecoveryOperation{}}
		var err error
		report.SnapshotIssue, err = readRecovery(ctx, c, snapshots, vm, uid, true, &report.Operations)
		if err != nil {
			return err
		}
		report.CloneIssue, err = readRecovery(ctx, c, clones, vm, uid, false, &report.Operations)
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
	spec := map[string]any{"source": recoveryRef("kubevirt.io", "VirtualMachine", vm)}
	endpoint, version, kind := snapshots, snapshotVersion, "VirtualMachineSnapshot"
	switch req.Action {
	case "snapshot":
	case "clone", "restore":
		if req.Name == vm {
			return kube.E(400, "Choose a different VM name")
		}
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
			var snap recoveryResource
			if err := kube.JSON(ctx, c, "GET", snapshots+"/"+req.Snapshot, "", nil, &snap); err != nil {
				return err
			}
			if snap.Metadata.UID != req.SnapshotUID || !snap.restorable(vm, uid) {
				return kube.E(409, "Select a ready snapshot of this VM and check its identity again")
			}
			spec["source"] = recoveryRef("snapshot.kubevirt.io", "VirtualMachineSnapshot", req.Snapshot)
			annotations["clusterdesk.local/source-snapshot-uid"] = req.SnapshotUID
			annotations["clusterdesk.local/copy-action"] = req.Action
		}
		// The native clone controller resolves references by name. Reject existing
		// targets and use one clone object name per destination to avoid duplicates.
		err := kube.JSON(ctx, c, "GET", vms+req.Name, "", nil, nil)
		if err == nil {
			return kube.E(409, "That VM already exists. Choose an unused name.")
		}
		var upstream *kube.Error
		if !errors.As(err, &upstream) || upstream.Code != 404 {
			return err
		}
		endpoint, version, kind = clones, cloneVersion, "VirtualMachineClone"
		spec["target"] = recoveryRef("kubevirt.io", "VirtualMachine", req.Name)
	default:
		return kube.E(400, "Choose snapshot, clone or restore")
	}
	obj := map[string]any{"apiVersion": version, "kind": kind, "metadata": map[string]any{"name": req.Name, "annotations": annotations}, "spec": spec}
	if err := kube.JSON(ctx, c, "POST", endpoint, "application/json", obj, nil); err != nil {
		return err
	}
	w.WriteHeader(http.StatusAccepted)
	return nil
}

func recoveryRef(group, kind, name string) map[string]string {
	return map[string]string{"apiGroup": group, "kind": kind, "name": name}
}
