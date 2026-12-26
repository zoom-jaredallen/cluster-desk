package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"github.com/robfig/cron/v3"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Fields are an explicit projection. Never marshal a provider object into the
// response. In particular, backup URLs, credential references, annotations,
// replica addresses and free-form controller messages stay on the server.
var lhOrphanName = regexp.MustCompile("^orphan-[a-f0-9]{64}$")

func lhValidName(key, name string) bool {
	return kube.Name(name) || key == "orphans" && lhOrphanName.MatchString(name)
}

type lhCollection struct{ kind, spec, status string }

var lhCollections = map[string]lhCollection{
	"volumes":             {"Volume", "size numberOfReplicas dataEngine frontend disableFrontend accessMode encrypted dataLocality replicaAutoBalance backupTargetName backupBlockSize backupCompressionMethod snapshotDataIntegrity snapshotMaxCount snapshotMaxSize offlineRebuilding rebuildConcurrentSyncLimit replicaRebuildingBandwidthLimit replicaSoftAntiAffinity replicaZoneSoftAntiAffinity replicaDiskSoftAntiAffinity freezeFilesystemForSnapshot unmapMarkSnapChainRemoved revisionCounterDisabled nodeSelector diskSelector backingImage image Standby ublkNumberOfQueue ublkQueueDepth", "state robustness currentNodeID currentEngineNodeID currentImage actualSize lastBackup lastBackupAt restoreRequired shareState expansionRequired frontendDisabled isStandby"},
	"nodes":               {"Node", "allowScheduling evictionRequested tags instanceManagerCPURequest", "region zone autoEvicting"},
	"engines":             {"Engine", "volumeName nodeID dataEngine image active", "currentState instanceManagerName currentSize isExpanding lastRestoredBackup lastExpansionFailedAt"},
	"replicas":            {"Replica", "volumeName nodeID diskID dataDirectoryName healthyAt failedAt active dataEngine", "currentState instanceManagerName"},
	"volumeattachments":   {"VolumeAttachment", "volume", ""},
	"snapshots":           {"Snapshot", "volume createSnapshot", "readyToUse creationTime parent markRemoved userCreated size restoreSize checksum checksumCalculatedAt"},
	"backups":             {"Backup", "snapshotName backupMode backupBlockSize", "volumeName volumeSize volumeCreated backupTargetName state progress size backupCreatedAt snapshotName snapshotCreatedAt lastSyncedAt compressionMethod volumeBackingImageName"},
	"backupvolumes":       {"BackupVolume", "volumeName backupTargetName", "lastBackupName lastBackupAt lastSyncedAt size dataStored backingImageName storageClassName createdAt"},
	"backuptargets":       {"BackupTarget", "pollInterval", "available lastSyncedAt"},
	"recurringjobs":       {"RecurringJob", "task cron retain concurrency groups", "executionCount"},
	"systembackups":       {"SystemBackup", "volumeBackupPolicy", "version state createdAt lastSyncedAt"},
	"systemrestores":      {"SystemRestore", "systemBackup", "state"},
	"backingimages":       {"BackingImage", "dataEngine sourceType minNumberOfCopies nodeSelector diskSelector checksum", "uuid size virtualSize realSize currentChecksum"},
	"backupbackingimages": {"BackupBackingImage", "backingImage backupTargetName", "state progress size backupCreatedAt checksum"},
	"orphans":             {"Orphan", "nodeID orphanType dataEngine", ""},
	"engineimages":        {"EngineImage", "image", "state refCount incompatible version buildDate cliAPIVersion controllerAPIVersion dataFormatVersion"},
	"instancemanagers":    {"InstanceManager", "nodeID image type dataEngine", "currentState apiVersion apiMinVersion"},
	"supportbundles":      {"SupportBundle", "nodeID", "state progress filesize"},
	"settings":            {"Setting", "", "applied"},
}

func lhManaged(o *u.Unstructured) bool {
	return externallyManaged(meta.ObjectMeta{Labels: o.GetLabels(), Annotations: o.GetAnnotations(), ManagedFields: o.GetManagedFields(), DeletionTimestamp: o.GetDeletionTimestamp()})
}
func lhFields(dst map[string]string, raw map[string]any, keys string) {
	for _, key := range strings.Fields(keys) {
		// Never coerce tags, arrays or other display values into positive
		// scheduling evidence or byte counts.
		switch key {
		case "allowScheduling":
			if allowed, ok := raw[key].(bool); ok {
				dst[key] = fmt.Sprint(allowed)
			}
			continue
		case "storageReserved", "storageMaximum", "storageAvailable", "storageScheduled":
			if n := longhornInt(raw, key); n != nil {
				dst[key] = fmt.Sprint(*n)
			}
			continue
		}
		switch v := raw[key].(type) {
		case string:
			if len(v) <= 4096 {
				dst[key] = v
			}
		case int64, bool, float64:
			dst[key] = fmt.Sprint(v)
		case []any:
			var values []string
			for _, item := range v {
				if s, ok := item.(string); ok && len(s) < 256 && len(values) < 128 {
					values = append(values, s)
				}
			}
			dst[key] = strings.Join(values, ", ")
		}
	}
}
func lhNested(dst map[string]string, raw map[string]any, key, fields string) {
	src, _ := raw[key].(map[string]any)
	disks := key == "disks" || key == "diskStatus"
	if disks && src == nil {
		dst[key+"Incomplete"] = "true"
		return
	}
	result := map[string]map[string]string{}
	for id, item := range src {
		if len(result) >= 256 {
			dst[key+"Incomplete"] = "true"
			break
		}
		m, _ := item.(map[string]any)
		if disks && (m == nil || id == "") {
			dst[key+"Incomplete"] = "true"
			continue
		}
		f := map[string]string{}
		lhFields(f, m, fields)
		if key == "instanceReplicas" || key == "instanceEngines" {
			if spec, _ := m["spec"].(map[string]any); spec != nil {
				lhFields(f, spec, "name dataEngine")
			}
			if st, _ := m["status"].(map[string]any); st != nil {
				lhFields(f, st, "state frontend type")
				if longhornString(st, "errorMsg") != "" {
					f["error"] = "Instance reported an error."
				}
			}
		}
		if m["conditions"] != nil {
			for _, c := range []string{"Ready", "Schedulable", "Satisfied"} {
				f[c] = longhornCondition(m, c, "conditions")
			}
			if a, _ := m["conditions"].([]any); len(a) > 0 {
				v, _ := a[0].(map[string]any)
				lhFields(f, v, "lastTransitionTime")
			}
		}
		if hd, _ := m["healthData"].(map[string]any); hd != nil {
			lhFields(f, hd, "healthStatus")
		}
		result[id] = f
	}
	if b, err := json.Marshal(result); err == nil && len(b) < 128<<10 {
		dst[key] = string(b)
	} else {
		dst[key+"Incomplete"] = "true"
	}
}
func lhProject(key string, o *u.Unstructured) client.LonghornRecord {
	d := lhCollections[key]
	f := map[string]string{}
	spec, _ := o.Object["spec"].(map[string]any)
	status, _ := o.Object["status"].(map[string]any)
	lhFields(f, spec, d.spec)
	lhFields(f, status, d.status)
	if longhornString(status, "error") != "" {
		f["error"] = "Provider reported an error. Inspect the controller diagnostics."
	}
	if key == "recurringjobs" || key == "snapshots" || key == "backups" {
		labels, _ := spec["labels"].(map[string]any)
		if key != "recurringjobs" {
			labels, _ = status["labels"].(map[string]any)
		}
		keys := []string{}
		for key := range labels {
			if kube.Name(key) {
				keys = append(keys, key)
			}
		}
		slices.Sort(keys)
		f["labelKeys"] = strings.Join(keys, ", ")
	}
	for _, owner := range o.GetOwnerReferences() {
		if owner.Kind == "Volume" && (owner.APIVersion == longhornGV.String() || owner.APIVersion == "longhorn.io/v1beta1") {
			f["ownerUID"] = string(owner.UID)
			f["ownerName"] = owner.Name
		}
	}
	if cs, _ := status["conditions"].([]any); cs != nil {
		for _, item := range cs {
			m, _ := item.(map[string]any)
			if typ := longhornString(m, "type"); typ != "" && len(typ) < 64 {
				if t := longhornTime(longhornString(m, "lastTransitionTime")); t != "" {
					f["transition."+typ] = t
				}
			}
			if typ := longhornName(m, "type"); typ != "" {
				f["condition."+typ] = longhornString(m, "status")
			} else {
				switch t := longhornString(m, "type"); t {
				case "DataCleanable", "InstanceExist", "Ready", "Schedulable", "Scheduled", "Restore", "TooManySnapshots", "OfflineRebuilding", "RebuildFailed", "BackupTargetUnavailable":
					f["condition."+t] = longhornString(m, "status")
				}
			}
		}
	}
	switch key {
	case "snapshots":
		children, _ := status["children"].(map[string]any)
		ids := []string{}
		for id, exists := range children {
			if exists == true && kube.Name(id) {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		f["children"] = strings.Join(ids, ", ")
	case "nodes":
		for _, typ := range []string{"Ready", "Schedulable"} {
			f["condition."+typ] = longhornCondition(status, typ, "conditions")
		}
		lhNested(f, spec, "disks", "diskType diskDriver allowScheduling evictionRequested storageReserved tags")
		lhNested(f, status, "diskStatus", "diskUUID storageMaximum storageAvailable storageScheduled filesystemType instanceManagerName")
	case "volumeattachments":
		lhNested(f, spec, "attachmentTickets", "type nodeID generation")
		lhNested(f, status, "attachmentTicketStatuses", "satisfied generation")
	case "engines":
		for _, k := range []string{"rebuildStatus", "restoreStatus", "purgeStatus", "backupStatus"} {
			entries, _ := status[k].(map[string]any)
			safe := map[string]any{}
			for address, item := range entries {
				m, _ := item.(map[string]any)
				addresses, _ := status["currentReplicaAddressMap"].(map[string]any)
				for id, addr := range addresses {
					if addr == address || "tcp://"+fmt.Sprint(addr) == address {
						if kube.Name(id) {
							safe[id] = m
						}
					}
				}
			}
			if len(entries) != len(safe) {
				f[k+"Incomplete"] = "true"
			}
			lhNested(f, map[string]any{k: safe}, k, "state progress isRestoring isPurging isRebuilding lastRestored")
		}
	case "volumes":
		v := projectLonghornVolume(o)
		f["lastBackup"], f["lastBackupAt"] = v.LastBackup, v.LastBackupAt
		f["namespace"] = v.Namespace
		f["claim"] = v.Claim
		// A newly restored PV has no claim namespace until the PVC is created.
		f["pv"] = longhornName(status, "kubernetesStatus", "pvName")
		f["pvStatus"] = longhornString(status, "kubernetesStatus", "pvStatus")
		f["cloneState"] = longhornString(status, "cloneStatus", "state")
		f["cloneSource"] = longhornName(status, "cloneStatus", "sourceVolume")
		f["cloneSnapshot"] = longhornName(status, "cloneStatus", "snapshot")
		f["state"] = v.Attachment
		f["robustness"] = v.Health
		k, _ := status["kubernetesStatus"].(map[string]any)
		if longhornString(k, "lastPodRefAt") == "" {
			if a, _ := k["workloadsStatus"].([]any); len(a) > 0 {
				first, _ := a[0].(map[string]any)
				lhFields(f, first, "podName podStatus workloadName workloadType")
			}
		}
		for k, v := range o.GetLabels() {
			if strings.HasPrefix(k, "recurring-job.longhorn.io/") || strings.HasPrefix(k, "recurring-job-group.longhorn.io/") {
				f[k] = v
			}
		}
	case "backingimages":
		if observed := longhornString(status, "checksum"); observed != "" {
			f["currentChecksum"] = observed
		}
		lhNested(f, status, "diskFileStatusMap", "state progress dataEngine lastStateTransitionTime")
	case "instancemanagers":
		lhNested(f, status, "instanceReplicas", "name state type")
		lhNested(f, status, "instanceEngines", "name state type")
	case "orphans":
		m, _ := spec["parameters"].(map[string]any)
		lhFields(f, m, "DiskName DiskUUID DataName InstanceName")
	case "engineimages":
		nodes, _ := status["nodeDeploymentMap"].(map[string]any)
		for id, ready := range nodes {
			if kube.Name(id) {
				if ok, valid := ready.(bool); valid {
					f["deployed."+id] = fmt.Sprint(ok)
				}
			}
		}
	case "recurringjobs":
		if schedule, err := cron.ParseStandard(f["cron"]); err == nil {
			next := schedule.Next(time.Now().UTC())
			if !next.IsZero() {
				f["nextRunUTC"] = next.Format(time.RFC3339)
			}
		}
		p, _ := spec["parameters"].(map[string]any)
		lhFields(f, p, "full-backup-interval volume-backup-policy")
	case "settings":
		if !strings.Contains(o.GetName(), "token") && !strings.Contains(o.GetName(), "password") && !strings.Contains(o.GetName(), "credential") && !strings.Contains(o.GetName(), "secret") && o.GetName() != "backup-target" {
			lhFields(f, o.Object, "value")
		}
	}
	return client.LonghornRecord{Name: o.GetName(), UID: string(o.GetUID()), Revision: o.GetResourceVersion(), Created: longhornTime(o.GetCreationTimestamp().Time.Format(time.RFC3339Nano)), Managed: lhManaged(o), Fields: f}
}
func (q longhornRequest) lhEvents(out *client.LonghornCollection) error {
	c, err := q.c.CoreV1()
	if err != nil {
		return err
	}
	return longhornPages(q.ctx, "", func(ctx context.Context, opts meta.ListOptions) ([]core.Event, string, error) {
		list, e := c.Events(q.providerNamespace).List(ctx, opts)
		if e != nil {
			return nil, "", e
		}
		return list.Items, list.Continue, nil
	}, func(e *core.Event) error {
		ref := e.InvolvedObject
		if e.Namespace != q.providerNamespace || ref.Namespace != q.providerNamespace || !strings.HasPrefix(ref.APIVersion, "longhorn.io/") || !(kube.Name(ref.Name) || ref.Kind == "Orphan" && lhValidName("orphans", ref.Name)) || ref.UID == "" {
			return nil
		}
		first, last := e.FirstTimestamp.Time, e.LastTimestamp.Time
		if first.IsZero() {
			first = e.CreationTimestamp.Time
		}
		if last.IsZero() {
			last = first
		}
		if !e.EventTime.IsZero() && e.LastTimestamp.IsZero() {
			last = e.EventTime.Time
		}
		if e.Series != nil {
			last = e.Series.LastObservedTime.Time
		}
		count := e.Count
		if e.Series != nil {
			count = e.Series.Count
		}
		if count == 0 {
			count = 1
		}
		source := e.Source.Component
		if source == "" {
			source = e.ReportingController
		}
		out.Items = append(out.Items, client.LonghornRecord{Name: e.Name, UID: string(e.UID), Revision: e.ResourceVersion, Created: first.UTC().Format(time.RFC3339Nano), Fields: map[string]string{"lastSeen": last.UTC().Format(time.RFC3339Nano), "subject": ref.Name, "subjectUID": string(ref.UID), "kind": ref.Kind, "source": source, "reason": e.Reason, "guidance": lhEventExplanation(e.Reason), "type": e.Type, "count": fmt.Sprint(count)}})
		return nil
	})
}
func (s *Server) lhAccess(w http.ResponseWriter, r *http.Request, h *http.Client) (longhornRequest, error) {
	q, err := s.longhornRequest(w, r, h)
	if err != nil {
		return q, err
	}
	if q.scope != "" || !s.sharedObservability(r) {
		return q, kube.E(403, "Longhorn administration requires an unrestricted administrator and all namespaces.")
	}
	return q, nil
}
func (s *Server) lhCollection(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	q, err := s.lhAccess(w, r, h)
	if err != nil {
		return err
	}
	key := r.PathValue("collection")
	out := client.LonghornCollection{Items: []client.LonghornRecord{}, Commands: []client.LonghornCommand{}, Observed: time.Now().UTC().Format(time.RFC3339)}
	if key == "tasks" {
		if err = s.lhHistory(r, q, &out); err != nil {
			return err
		}
		output(w, 200, out)
		return nil
	}
	if key == "events" {
		err = q.lhEvents(&out)
	} else {
		d, ok := lhCollections[key]
		if !ok {
			return kube.E(400, "Unknown Longhorn collection.")
		}
		points := map[string]lhBackupPoint{}
		err = q.list(longhornResource{key, d.kind}, "", func(obj *u.Unstructured) error {
			entry := lhProject(key, obj)
			if key == "backups" {
				points[entry.Name] = backupPoint(obj)
			}
			delete(entry.Fields, "dataDirectoryName")
			if s.gitAdmin(r) && os.Getenv("CLUSTERDESK_LONGHORN_FLUX") == "true" {
				if owner := lhFluxOwner(obj); owner != "" {
					entry.Fields["fluxOwner"] = owner
				}
				if key == "settings" && lhChartKey(entry.Name) != "" && os.Getenv("CLUSTERDESK_LONGHORN_FLUX_RELEASE") != "" {
					entry.Fields["fluxRelease"] = os.Getenv("CLUSTERDESK_LONGHORN_FLUX_RELEASE")
					entry.Fields["fluxManifest"] = os.Getenv("CLUSTERDESK_LONGHORN_FLUX_MANIFEST")
				}
			}
			if key == "nodes" && r.URL.Query().Get("inspect") == entry.Name {
				spec, _ := obj.Object["spec"].(map[string]any)
				lhNested(entry.Fields, spec, "disks", "path diskType diskDriver allowScheduling evictionRequested storageReserved tags")
			}
			out.Items = append(out.Items, entry)
			return nil
		})
		// Link only against a complete volume inventory. Catalog access remains
		// independent when volumes are missing, denied or temporarily unavailable.
		if key == "backups" && err == nil && len(points) > 0 {
			sources := map[string]lhBackupSource{}
			if e := q.list(longhornVolumes, "", func(v *u.Unstructured) error {
				sources[v.GetName()] = backupSource(v)
				return nil
			}); e == nil {
				for _, entry := range out.Items {
					point := points[entry.Name]
					src := sources[point.volume]
					if src.owns(point, points[src.latest]) {
						entry.Fields["sourceVolumeUID"] = src.uid
					}
				}
			}
		}
	}
	out.State, out.Message = longhornReadState(err, len(out.Items) > 0)
	if err == nil && key == "settings" && os.Getenv("CLUSTERDESK_LONGHORN_MANAGER") == "true" {
		var defs struct {
			Data []struct {
				Name       string
				Definition map[string]any
			}
		}
		if s.lhManager(q, h, "GET", "settings", nil, &defs) == nil {
			byName := map[string]map[string]any{}
			for _, v := range defs.Data {
				byName[v.Name] = v.Definition
			}
			for i := range out.Items {
				v := &out.Items[i]
				d := byName[v.Name]
				lhFields(v.Fields, d, "category displayName type required readOnly dataEngineSpecific options default description")
				for _, rangeKey := range []string{"range", "floatRange"} {
					if m, _ := d[rangeKey].(map[string]any); m != nil {
						lhFields(v.Fields, m, "minimum maximum")
					}
				}
			}
		}
	}
	if key == "events" {
		slices.SortFunc(out.Items, func(a, b client.LonghornRecord) int {
			return strings.Compare(b.Fields["lastSeen"], a.Fields["lastSeen"])
		})
	} else {
		slices.SortFunc(out.Items, func(a, b client.LonghornRecord) int { return strings.Compare(a.Name, b.Name) })
	}
	if err == nil && s.storageClusterAdmin(r) && s.Desk != nil && s.Desk.path != "" {
		out.Commands = lhCommands(key)
	}
	output(w, 200, out)
	return nil
}

// Use known reason codes instead of exposing free-form controller messages
// that may contain endpoints, credentials, mount paths or support bundle data.
func lhEventExplanation(reason string) string {
	switch strings.ToLower(reason) {
	case "failedmount", "mountvolume", "failedattachvolume":
		return "Check the claim binding, node mount tools and competing attachments."
	case "faulted", "failed", "failedrebuilding":
		return "Inspect surviving replicas and the last verified backup before recovery."
	case "degraded", "rebuilding", "rebuildfailed":
		return "Check replica placement, free space and rebuild progress on the active engine."
	case "failedscheduling", "unschedulable", "schedulingfailure":
		return "Compare node and disk tags, reservations and anti-affinity rules."
	case "attached", "detached":
		return "Check the attachment tickets and the workload using this volume."
	case "backupfailed", "restorefailed":
		return "Verify target availability, access and the most recent complete recovery point."
	case "ready", "schedulable":
		return "Inspect the node and disk conditions for current scheduling eligibility."
	default:
		return "Inspect the resource conditions and related events for more detail."
	}
}
