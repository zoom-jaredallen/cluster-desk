package app

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/validation"
)

func longhornString(raw map[string]any, path ...string) string {
	value, _, _ := unstructured.NestedString(raw, path...)
	return value
}

func longhornName(raw map[string]any, path ...string) string {
	value := longhornString(raw, path...)
	if kube.Name(value) {
		return value
	}
	return ""
}

func longhornEnum(value, fallback string, allowed ...string) string {
	if slices.Contains(allowed, value) {
		return value
	}
	return fallback
}

func longhornTime(value string) string {
	date, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || date.IsZero() {
		return ""
	}
	return date.UTC().Format(time.RFC3339Nano)
}

func longhornInt(raw map[string]any, path ...string) *int {
	value, found, _ := unstructured.NestedInt64(raw, path...)
	if !found {
		var err error
		value, err = strconv.ParseInt(longhornString(raw, path...), 10, 64)
		if err != nil {
			return nil
		}
	}
	if value < 0 || value > math.MaxInt {
		return nil
	}
	out := int(value)
	return &out
}

func longhornCondition(raw map[string]any, condition string, path ...string) string {
	items, _, _ := unstructured.NestedSlice(raw, path...)
	result := ""
	for _, item := range items {
		fields, ok := item.(map[string]any)
		if !ok || longhornString(fields, "type") == "" {
			return "Unknown"
		}
		if longhornString(fields, "type") == condition {
			value := longhornEnum(longhornString(fields, "status"), "Unknown", "True", "False")
			if result != "" && result != value {
				return "Unknown"
			}
			result = value
		}
	}
	if result == "" {
		return "Unknown"
	}
	return result
}

func projectLonghornVolume(item *unstructured.Unstructured) client.LonghornVolume {
	o := item.Object
	result := client.LonghornVolume{
		Name: item.GetName(), UID: string(item.GetUID()),
		Attachment:       longhornEnum(longhornString(o, "status", "state"), "unknown", "creating", "attached", "detached", "attaching", "detaching", "deleting"),
		Health:           longhornEnum(longhornString(o, "status", "robustness"), "unknown", "healthy", "degraded", "faulted"),
		ProvisionedBytes: longhornInt(o, "spec", "size"), ActualBytes: longhornInt(o, "status", "actualSize"),
		DesiredReplicas: longhornInt(o, "spec", "numberOfReplicas"), Node: longhornName(o, "status", "currentNodeID"),
		EngineNode:  longhornName(o, "status", "currentEngineNodeID"),
		DataEngine:  longhornEnum(longhornString(o, "spec", "dataEngine"), "", "v1", "v2"),
		Schedulable: longhornCondition(o, "Scheduled", "status", "conditions"),
		LastBackup:  longhornName(o, "status", "lastBackup"), LastBackupAt: longhornTime(longhornString(o, "status", "lastBackupAt")),
	}
	// A recreated volume can inherit the previous backup catalog's latest ID.
	if !backupSource(item).current() {
		result.LastBackup, result.LastBackupAt = "", ""
	}
	if item.GetDeletionTimestamp() != nil {
		result.Attachment = "deleting"
	}
	ns := longhornString(o, "status", "kubernetesStatus", "namespace")
	if kube.Label(ns) && longhornString(o, "status", "kubernetesStatus", "lastPVCRefAt") == "" {
		result.Namespace = ns
		result.Claim = longhornName(o, "status", "kubernetesStatus", "pvcName")
		result.Pv = longhornName(o, "status", "kubernetesStatus", "pvName")
	}
	return result
}

func (q longhornRequest) replicas(volume *unstructured.Unstructured) ([]client.LonghornReplica, string) {
	replicas := []client.LonghornReplica{}
	name := volume.GetName()
	if len(validation.IsValidLabelValue(name)) != 0 {
		return replicas, "unsupported"
	}
	selector := labels.Set{longhornVolumeLabel: name}.String()
	err := q.list(longhornReplicas, selector, func(item *unstructured.Unstructured) error {
		o := item.Object
		if item.GetLabels()[longhornVolumeLabel] != name || longhornString(o, "spec", "volumeName") != name {
			return nil
		}
		owned := slices.ContainsFunc(item.GetOwnerReferences(), func(owner meta.OwnerReference) bool {
			return owner.Name == name && owner.Kind == "Volume" && owner.UID == volume.GetUID() &&
				(owner.APIVersion == longhornGV.String() || owner.APIVersion == longhornGroup+"/v1beta1")
		})
		if !owned {
			return nil
		}
		health := "unknown"
		if longhornTime(longhornString(o, "spec", "failedAt")) != "" {
			health = "failed"
		} else if longhornTime(longhornString(o, "spec", "healthyAt")) != "" {
			health = "healthy"
		}
		replicas = append(replicas, client.LonghornReplica{
			Name: item.GetName(), Node: longhornName(o, "spec", "nodeID"), Disk: longhornName(o, "spec", "diskID"),
			State:  longhornEnum(longhornString(o, "status", "currentState"), "unknown", "running", "stopped", "starting", "stopping", "error"),
			Health: health,
		})
		return nil
	})
	slices.SortFunc(replicas, func(a, b client.LonghornReplica) int { return cmp.Compare(a.Name, b.Name) })
	state, _ := longhornReadState(err, len(replicas) > 0)
	return replicas, state
}

// volumeCreated is the backup store's creation time, not the Kubernetes
// volume birth. A backup CR can also be re-created during catalog sync.
// Anchor a history to the latest completed point reported by this volume
// and require remote point times strictly inside its current lifetime.
type lhBackupSource struct {
	name, target, uid, latest string
	birth, last               time.Time
}

func backupSource(v *unstructured.Unstructured) lhBackupSource {
	at, _ := time.Parse(time.RFC3339Nano, longhornString(v.Object, "status", "lastBackupAt"))
	return lhBackupSource{
		name: v.GetName(), uid: string(v.GetUID()), birth: v.GetCreationTimestamp().Time,
		target: longhornName(v.Object, "spec", "backupTargetName"),
		latest: longhornName(v.Object, "status", "lastBackup"), last: at,
	}
}

func (v lhBackupSource) current() bool {
	return v.uid != "" && v.latest != "" && !v.birth.IsZero() && v.last.After(v.birth)
}

type lhBackupPoint struct {
	name, volume, target     string
	store, snapshot, created time.Time
}

func backupPoint(item *unstructured.Unstructured) lhBackupPoint {
	o := item.Object
	name, target := longhornName(o, "status", "volumeName"), longhornName(o, "status", "backupTargetName")
	l := item.GetLabels()
	if name == "" || target == "" || l[longhornBackupVolumeLabel] != name || l[longhornBackupTargetLabel] != target || item.GetDeletionTimestamp() != nil || longhornString(o, "status", "state") != "Completed" {
		return lhBackupPoint{}
	}
	parse := func(k string) time.Time {
		t, _ := time.Parse(time.RFC3339Nano, longhornString(o, "status", k))
		return t
	}
	return lhBackupPoint{name: item.GetName(), volume: name, target: target, store: parse("volumeCreated"), snapshot: parse("snapshotCreatedAt"), created: parse("backupCreatedAt")}
}

func (v lhBackupSource) owns(point, latest lhBackupPoint) bool {
	if !v.current() || v.target == "" || latest.name != v.latest || !latest.snapshot.Equal(v.last) || latest.store.IsZero() {
		return false
	}
	for _, p := range []lhBackupPoint{point, latest} {
		if p.volume != v.name || p.target != v.target || !p.store.Equal(latest.store) || !p.snapshot.After(v.birth) || p.snapshot.After(v.last) || p.created.Before(p.snapshot) || p.created.Before(p.store) {
			return false
		}
	}
	return true
}

func (q longhornRequest) backups(volume *unstructured.Unstructured) ([]client.LonghornBackup, string) {
	backups := []client.LonghornBackup{}
	name := volume.GetName()
	target := longhornString(volume.Object, "spec", "backupTargetName")
	if len(validation.IsValidLabelValue(name)) != 0 || len(validation.IsValidLabelValue(target)) != 0 {
		return backups, "unsupported"
	}
	after := volume.GetCreationTimestamp()
	if after.IsZero() {
		return backups, "unavailable"
	}
	match := labels.Set{longhornBackupVolumeLabel: name}
	if target != "" {
		match[longhornBackupTargetLabel] = target
	}
	src := backupSource(volume)
	points := map[string]lhBackupPoint{}
	err := q.list(longhornBackups, match.String(), func(item *unstructured.Unstructured) error {
		if !match.AsSelector().Matches(labels.Set(item.GetLabels())) {
			return nil
		}
		point := backupPoint(item)
		if point.name == "" {
			return nil
		}
		points[point.name] = point
		progress := longhornInt(item.Object, "status", "progress")
		if progress != nil && *progress > 100 {
			progress = nil
		}
		backups = append(backups, client.LonghornBackup{
			Name: item.GetName(), State: "Completed", Progress: progress, CreatedAt: point.created.UTC().Format(time.RFC3339Nano),
		})
		return nil
	})
	backups = slices.DeleteFunc(backups, func(b client.LonghornBackup) bool { return !src.owns(points[b.Name], points[src.latest]) })
	slices.SortFunc(backups, func(a, b client.LonghornBackup) int {
		at, _ := time.Parse(time.RFC3339Nano, a.CreatedAt)
		bt, _ := time.Parse(time.RFC3339Nano, b.CreatedAt)
		if order := bt.Compare(at); order != 0 {
			return order
		}
		return cmp.Compare(a.Name, b.Name)
	})
	state, _ := longhornReadState(err, len(backups) > 0)
	return backups, state
}

func projectLonghornDisk(node *unstructured.Unstructured, name string, status map[string]any, spec map[string]any) client.LonghornDisk {
	allowed, diskConfigured, _ := unstructured.NestedBool(spec, "allowScheduling")
	nodeAllowed, nodeConfigured, _ := unstructured.NestedBool(node.Object, "spec", "allowScheduling")
	schedulable := longhornCondition(status, "Schedulable", "conditions")
	ready := longhornCondition(status, "Ready", "conditions")
	nodeReady := longhornCondition(node.Object, "Ready", "status", "conditions")
	nodeSchedulable := longhornCondition(node.Object, "Schedulable", "status", "conditions")
	if diskConfigured && !allowed || nodeConfigured && !nodeAllowed || nodeSchedulable == "False" || nodeReady == "False" || ready == "False" {
		schedulable = "False"
	} else if schedulable == "True" && (!diskConfigured || !nodeConfigured || nodeSchedulable != "True" || nodeReady != "True" || ready != "True") {
		schedulable = "Unknown"
	}
	return client.LonghornDisk{
		Node: node.GetName(), Name: name, Zone: longhornName(node.Object, "status", "zone"),
		Ready: ready, Schedulable: schedulable,
		CapacityBytes: longhornInt(status, "storageMaximum"), AvailableBytes: longhornInt(status, "storageAvailable"),
		ScheduledBytes: longhornInt(status, "storageScheduled"), ReservedBytes: longhornInt(spec, "storageReserved"),
	}
}

func (q longhornRequest) capacity() *client.LonghornCapacity {
	report := &client.LonghornCapacity{Disks: []client.LonghornDisk{}}
	incomplete := false
	err := q.list(longhornNodes, "", func(item *unstructured.Unstructured) error {
		specs, _, _ := unstructured.NestedMap(item.Object, "spec", "disks")
		statuses, _, _ := unstructured.NestedMap(item.Object, "status", "diskStatus")
		if specs == nil || statuses == nil {
			incomplete = true
		}
		// Disk capacity is reported only for disks still present in the desired
		// configuration. Include disks awaiting their first observation.
		for name, raw := range specs {
			if name == "" || len(validation.IsValidLabelValue(name)) != 0 {
				incomplete = true
				continue
			}
			if len(report.Disks) == longhornMaxPages*longhornPageSize {
				return kube.E(503, "Longhorn disk inventory exceeded its request limit.")
			}
			spec, _ := raw.(map[string]any)
			status, _ := statuses[name].(map[string]any)
			disk := projectLonghornDisk(item, name, status, spec)
			if !validDiskCapacity(disk) {
				incomplete = true
				if disk.Schedulable == "True" {
					disk.Schedulable = "Unknown"
				}
			}
			report.Disks = append(report.Disks, disk)
		}
		return nil
	})
	report.State, report.Message = longhornReadState(err, len(report.Disks) > 0)
	slices.SortFunc(report.Disks, func(a, b client.LonghornDisk) int {
		if order := cmp.Compare(a.Node, b.Node); order != 0 {
			return order
		}
		return cmp.Compare(a.Name, b.Name)
	})
	if err == nil && incomplete {
		report.State, report.Message = "partial", "Some nodes have incomplete disk observations."
	} else if err == nil && len(report.Disks) > 0 {
		report.CapacityBytes = sumLonghornDisks(report.Disks, func(d client.LonghornDisk) *int { return d.CapacityBytes })
		report.AvailableBytes = sumLonghornDisks(report.Disks, func(d client.LonghornDisk) *int { return d.AvailableBytes })
		report.ReservedBytes = sumLonghornDisks(report.Disks, func(d client.LonghornDisk) *int { return d.ReservedBytes })
		report.ScheduledBytes = sumLonghornDisks(report.Disks, func(d client.LonghornDisk) *int { return d.ScheduledBytes })
		if report.CapacityBytes == nil || report.AvailableBytes == nil || report.ReservedBytes == nil || report.ScheduledBytes == nil {
			report.CapacityBytes, report.AvailableBytes, report.ReservedBytes, report.ScheduledBytes = nil, nil, nil, nil
			report.State, report.Message = "partial", "Some disks have incomplete capacity observations."
		}
	}
	return report
}

// Over-provisioning can put scheduled bytes above physical capacity.
func validDiskCapacity(d client.LonghornDisk) bool {
	return d.CapacityBytes != nil && d.AvailableBytes != nil && d.ScheduledBytes != nil && d.ReservedBytes != nil &&
		*d.AvailableBytes <= *d.CapacityBytes && *d.ReservedBytes <= *d.CapacityBytes
}

func sumLonghornDisks(disks []client.LonghornDisk, value func(client.LonghornDisk) *int) *int {
	total := 0
	for _, disk := range disks {
		n := value(disk)
		if n == nil || *n > math.MaxInt-total {
			return nil
		}
		total += *n
	}
	return &total
}
