package app

import (
	"fmt"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func (p *lhPlan) volumeChange(in client.LonghornIntent, f map[string]string, obj *u.Unstructured) error {
	if err := p.verifyBinding(obj); err != nil {
		return err
	}
	b := p.body

	switch in.Action {
	case "clone":
		p.path = "volumes"
		b["dataSource"] = "vol://" + in.Name
		b["size"] = f["size"]
	case "delete":
		if f["state"] != "detached" || f["podName"] != "" || f["claim"] != "" || longhornString(obj.Object, "status", "kubernetesStatus", "pvName") != "" {
			return volumeStateError()
		}
		return p.unusedHandle(in.Name)
	case "pvCreate":
		return p.checkPersistentVolume(in)
	case "pvcCreate":
		return p.checkClaim(in, f)
	case "attach":
		return p.checkAttach(f["state"], in.Values["hostId"])
	case "detach":
		if f["podName"] != "" || f["state"] != "attached" || f["accessMode"] == "rwx" && f["shareState"] == "running" {
			return volumeStateError()
		}
	case "expand":
		requested, _ := resource.ParseQuantity(in.Values["size"])
		size, err := resource.ParseQuantity(f["size"])
		if err != nil || requested.Cmp(size) <= 0 {
			return kube.E(409, "Choose a size larger than the current volume.")
		}
	case "cancelExpansion":
		if f["expansionRequired"] != "true" {
			return volumeStateError()
		}
	case "salvage":
		return p.checkSalvage(in, f)
	case "engineUpgrade":
		return p.checkEngineImage(in.Values["image"])
	case "snapshotCRCreate":
		_, err := p.get("snapshots", in.Values["name"], true)
		return err
	case "recurringJobAdd", "recurringJobDelete":
		if b["isGroup"] == false {
			_, err := p.get("recurringjobs", in.Values["name"], false)
			return err
		}
	case "activate":
		return p.checkActivation(in, f)
	default:
		return p.checkTuning(in, f)
	}
	return nil
}

func (p *lhPlan) nodeChange(in client.LonghornIntent, f map[string]string, obj *u.Unstructured) error {
	ready := f["condition.Ready"]
	if in.Action == "delete" {
		return p.deleteNode(in.Name, f, obj)
	}
	if ready != "True" {
		return kube.E(409, "Only ready nodes can be edited.")
	}
	if p.body["evictionRequested"] == true && p.body["allowScheduling"] == true {
		return kube.E(409, "Disable scheduling before requesting eviction.")
	}
	if in.Action != "node" {
		id := in.Values["disk"]
		delete(p.body, "disk")
		_, exists, _ := u.NestedMap(obj.Object, "spec", "disks", id)
		if exists == (in.Action == "addDisk") {
			return kube.E(409, "Check the selected disk name.")
		}
		if in.Action == "removeDisk" {
			enabled, found, _ := u.NestedBool(obj.Object, "spec", "disks", id, "allowScheduling")
			ds, ok, _ := u.NestedMap(obj.Object, "status", "diskStatus", id)
			if !ok || !found || enabled || fmt.Sprint(ds["storageScheduled"]) != "0" {
				return kube.E(409, "Disable scheduling and evacuate the disk first.")
			}
			for _, k := range []string{"scheduledReplica", "scheduledBackingImage"} {
				if m, ok := ds[k].(map[string]any); ok && len(m) > 0 {
					return kube.E(409, "The disk is still in use.")
				}
			}
			p.body = nil
		}
		p.body = map[string]any{"disks": map[string]any{id: p.body}}
	}
	return p.native("nodes", obj, false)
}

func volumeStateError() error {
	return kube.E(409, "Check volume state, engine and active consumers before retrying.")
}

func (p *lhPlan) checkPersistentVolume(in client.LonghornIntent) error {
	b := p.body
	if (b["secretName"] == nil) != (b["secretNamespace"] == nil) {
		return kube.E(400, "Supply both the Secret name and namespace.")
	}
	if err := p.unusedHandle(in.Name); err != nil {
		return err
	}
	api, e := p.c.CoreV1()
	if e != nil {
		return storageError(e, "Cannot check the PV name.")
	}
	_, e = api.PersistentVolumes().Get(p.ctx, in.Values["pvName"], meta.GetOptions{})
	return storageAbsent(e, "Cannot verify the persistent volume name.")
}

func (p *lhPlan) checkClaim(in client.LonghornIntent, f map[string]string) error {
	ns := in.Values["namespace"]
	if !kube.Label(ns) || !kube.Name(f["pv"]) {
		return kube.E(409, "Verify the namespace and create a persistent volume first.")
	}
	api, e := p.c.CoreV1()
	if e != nil {
		return storageError(e, "Cannot check the claim name.")
	}
	pv, e := api.PersistentVolumes().Get(p.ctx, f["pv"], meta.GetOptions{})
	if e != nil {
		return storageError(e, "Cannot verify the existing persistent volume.")
	}
	if pv.Spec.CSI == nil || pv.Spec.CSI.Driver != longhornDriver || pv.Spec.CSI.VolumeHandle != in.Name || pv.Spec.ClaimRef != nil || externallyManaged(pv.ObjectMeta) {
		return volumeStateError()
	}
	n, e := api.Namespaces().Get(p.ctx, ns, meta.GetOptions{})
	if e != nil {
		return storageError(e, "Cannot verify the namespace.")
	}
	if n.DeletionTimestamp != nil || n.Name != ns || n.UID == "" {
		return volumeStateError()
	}
	p.versions = append(p.versions, string(pv.UID), pv.ResourceVersion, string(n.UID), n.ResourceVersion)
	_, e = api.PersistentVolumeClaims(ns).Get(p.ctx, in.Values["pvcName"], meta.GetOptions{})
	return storageAbsent(e, "Cannot verify the claim name.")
}

func (p *lhPlan) checkSalvage(in client.LonghornIntent, f map[string]string) error {
	b := p.body
	if f["robustness"] != "faulted" {
		return volumeStateError()
	}
	for _, id := range b["names"].([]string) {
		copy, err := p.get("replicas", id, false)
		if err != nil {
			return err
		}
		fields := lhProject("replicas", copy).Fields
		if fields["ownerUID"] != in.UID || fields["volumeName"] != in.Name || lhManaged(copy) {
			return volumeStateError()
		}
	}

	return nil
}

func (p *lhPlan) checkEngineImage(image string) error {
	found := false
	err := p.each("engineimages", func(r client.LonghornRecord) error {
		if r.Fields["image"] == image && r.Fields["state"] == "deployed" && r.Fields["incompatible"] == "false" {
			p.versions = append(p.versions, r.UID, r.Revision)
			found = true
		}
		return nil
	})
	if err != nil {
		return err
	}
	if !found {
		return kube.E(409, "Select a deployed, compatible engine image.")
	}

	return nil
}

func (p *lhPlan) checkTuning(in client.LonghornIntent, f map[string]string) error {
	b := p.body
	switch in.Action {
	case "updateRebuildConcurrentSyncLimit":
		if f["dataEngine"] != "v1" {
			return volumeStateError()
		}
	case "updateReplicaRebuildingBandwidthLimit":
		if f["dataEngine"] != "v2" {
			return volumeStateError()
		}
	case "updateUblkNumberOfQueue", "updateUblkQueueDepth":
		if f["dataEngine"] != "v2" || f["frontend"] != "ublk" || f["state"] != "detached" {
			return volumeStateError()
		}
	case "updateBackupTargetName":
		return p.availableTarget(in.Values["backupTargetName"])
	case "updateReplicaCount":
		if f["dataLocality"] == "strict-local" && b["replicaCount"] != int64(1) {
			return volumeStateError()
		}
	}
	return nil
}

func (p *lhPlan) deleteNode(name string, f map[string]string, obj *u.Unstructured) error {
	if f["condition.Ready"] != "False" || f["allowScheduling"] != "false" {
		return kube.E(409, "Disable scheduling and verify the node is down first.")
	}
	if err := p.each("replicas", func(r client.LonghornRecord) error {
		if r.Fields["nodeID"] == name {
			return kube.E(409, "Evacuate remaining replicas first.")
		}
		return nil
	}); err != nil {
		return err
	}
	disks, _, _ := u.NestedMap(obj.Object, "status", "diskStatus")
	for _, entry := range disks {
		d, _ := entry.(map[string]any)
		if fmt.Sprint(d["storageScheduled"]) != "0" {
			return kube.E(409, "Check remaining disk allocations first.")
		}
		for _, key := range []string{"scheduledReplica", "scheduledBackingImage"} {
			if items, _ := d[key].(map[string]any); len(items) > 0 {
				return kube.E(409, "Evacuate the remaining disk copies first.")
			}
		}
	}
	return p.native("nodes", obj, true)
}

func (p *lhPlan) checkAttach(state, host string) error {
	if state != "detached" {
		return volumeStateError()
	}
	n, err := p.get("nodes", host, false)
	if err != nil {
		return err
	}
	if longhornCondition(n.Object, "Ready", "status", "conditions") != "True" {
		return volumeStateError()
	}
	return nil
}

func (p *lhPlan) checkActivation(in client.LonghornIntent, f map[string]string) error {
	if f["isStandby"] != "true" || f["Standby"] != "true" {
		return volumeStateError()
	}
	if err := p.availableTarget(f["backupTargetName"]); err != nil {
		return err
	}
	if !p.synchronized(in.UID, in.Name, f["lastBackup"]) {
		return kube.E(409, "Wait for all standby replicas to finish restoring the latest backup.")
	}
	return nil
}
