package app

import (
	"encoding/json"
	"net/url"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"github.com/robfig/cron/v3"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/apimachinery/pkg/util/validation"
)

// The server owns the command set and field types. No HTTP paths, methods,
// JSON patches or arbitrary manager actions are accepted from the workspace.
// Field syntax is key:type with an optional ? suffix. Enum options use |.
func lhCommands(collection string) []client.LonghornCommand {
	commands := []client.LonghornCommand{}
	if os.Getenv("CLUSTERDESK_LONGHORN_MANAGER") != "true" {
		return commands
	}
	add := func(action, title, fields, impact string, create, danger bool) {
		family := "maintenance"
		switch collection {
		case "volumes", "replicas":
			family = "volumes"
			if strings.HasPrefix(action, "snapshot") || strings.HasPrefix(action, "recurringJob") || action == "activate" {
				family = "protection"
			}
		case "recurringjobs", "snapshots", "backups", "backupvolumes", "backuptargets", "systembackups", "systemrestores", "backupbackingimages":
			family = "protection"
		}
		if !slices.Contains(strings.Split(os.Getenv("CLUSTERDESK_LONGHORN_OPERATIONS"), ","), family) {
			return
		}
		if danger && os.Getenv("CLUSTERDESK_LONGHORN_DESTRUCTIVE") != "true" {
			return
		}
		commands = append(commands, client.LonghornCommand{Action: action, Title: title, Fields: append([]string{}, strings.Fields(fields)...), Impact: impact, Create: create, Destructive: danger})
	}
	op := func(a, t, f, i string) { add(a, t, f, i, false, false) }
	create := func(t, f, i string) { add("create", t, f, i, true, false) }
	risk := func(a, t, f, i string) { add(a, t, f, i, false, true) }
	del := func(t, i string) { risk("delete", t, "", i) }
	const placement = "numberOfReplicas:positive dataEngine:v1|v2 accessMode:rwo|rwx nodeSelector:list? diskSelector:list? encrypted:bool? backingImage:name? backupTargetName:name? backupBlockSize:quantity?"
	const copyFields = "name:name " + placement
	const volumeImpact = "Creates a separate volume. The original claim stays attached. Check capacity and verify the data before switching workloads."
	switch collection {
	case "volumes":
		create("Create volume", "size:quantity "+placement+" frontend:blockdev|ublk|iscsi? dataLocality:disabled|best-effort|strict-local? revisionCounterDisabled:bool? replicaAutoBalance:ignored|disabled|least-effort|best-effort? snapshotMaxCount:int? snapshotMaxSize:quantity? snapshotDataIntegrity:ignored|disabled|enabled|fast-check? freezeFilesystemForSnapshot:ignored|disabled|enabled? offlineRebuilding:ignored|disabled|enabled?", "Allocates a new Longhorn volume. Claim creation is a separate operation.")
		op("clone", "Clone volume", copyFields+" cloneMode:full-copy|linked-clone?", "Creates a separate volume from the current source. Check available storage.")
		op("attach", "Attach", "hostId:name disableFrontend:bool", "Attaches to the selected node. Disabling the frontend selects maintenance mode.")
		risk("detach", "Detach", "hostId:name? forceDetach:bool", "Stop consumers first. Forced detachment risks data corruption.")
		risk("salvage", "Salvage", "names:names", "Using stale replicas can permanently discard recent writes.")
		op("expand", "Expand volume", "size:quantity", "Growth is irreversible. Resize the filesystem separately if required.")
		op("cancelExpansion", "Cancel expansion", "", "Only a pending expansion can be cancelled.")
		op("pvCreate", "Create persistent volume", "pvName:name storageClassName:name fsType:ext4|xfs secretNamespace:name? secretName:name?", "Creates a cluster-wide PV for this volume.")
		op("pvcCreate", "Create claim", "pvcName:name namespace:name", "Creates a namespaced PVC for the existing persistent volume.")
		risk("trimFilesystem", "Trim filesystem", "", "Reclaims unused blocks. The volume trim policy can remove snapshots.")
		risk("engineUpgrade", "Change engine image", "image:image", "Upgrade or return to a compatible engine image. Check backup health before changing the engine.")
		risk("activate", "Activate disaster recovery volume", "frontend:blockdev|iscsi", "Stops standby synchronization. Verify the last restored backup and fence the old workload first.")
		op("snapshotCRCreate", "Take snapshot", "name:name labels:pairs?", "Creates a local recovery point on this volume.")
		risk("snapshotPurge", "Purge removed snapshots", "", "Permanently purges removed snapshot data.")
		for _, action := range []string{"recurringJobAdd", "recurringJobDelete"} {
			title := "Assign recurring job"
			if action == "recurringJobDelete" {
				title = "Unassign recurring job"
			}
			risk(action, title, "name:name isGroup:bool", "Changes this volume's job or group membership.")
		}
		for _, entry := range [][3]string{
			{"updateReplicaCount", "Replica count", "replicaCount:positive"},
			{"updateReplicaAutoBalance", "Replica balancing", "replicaAutoBalance:ignored|disabled|least-effort|best-effort"},
			{"updateDataLocality", "Data locality", "dataLocality:disabled|best-effort|strict-local"},
			{"updateAccessMode", "Access mode", "accessMode:rwo|rwx"},
			{"updateBackupTargetName", "Backup target", "backupTargetName:name"},
			{"updateSnapshotMaxCount", "Snapshot limit", "snapshotMaxCount:int"},
			{"updateSnapshotMaxSize", "Snapshot size limit", "snapshotMaxSize:quantity"},
			{"updateBackupCompressionMethod", "Backup compression", "backupCompressionMethod:none|lz4|gzip"},
			{"updateSnapshotDataIntegrity", "Snapshot integrity", "snapshotDataIntegrity:ignored|disabled|enabled|fast-check"},
			{"updateUnmapMarkSnapChainRemoved", "Removal during trim", "unmapMarkSnapChainRemoved:ignored|disabled|enabled"},
			{"updateReplicaSoftAntiAffinity", "Node anti-affinity", "replicaSoftAntiAffinity:ignored|disabled|enabled"},
			{"updateReplicaZoneSoftAntiAffinity", "Zone anti-affinity", "replicaZoneSoftAntiAffinity:ignored|disabled|enabled"},
			{"updateReplicaDiskSoftAntiAffinity", "Disk anti-affinity", "replicaDiskSoftAntiAffinity:ignored|disabled|enabled"},
			{"updateFreezeFilesystemForSnapshot", "Freeze filesystem", "freezeFilesystemForSnapshot:ignored|disabled|enabled"},
			{"offlineReplicaRebuilding", "Offline rebuilding", "offlineRebuilding:ignored|disabled|enabled"},
			{"updateRebuildConcurrentSyncLimit", "Rebuild sync limit", "rebuildConcurrentSyncLimit:int"},
			{"updateReplicaRebuildingBandwidthLimit", "Rebuild bandwidth limit", "replicaRebuildingBandwidthLimit:quantity"},
			{"updateUblkNumberOfQueue", "UBLK queues", "ublkNumberOfQueue:positive"},
			{"updateUblkQueueDepth", "UBLK queue depth", "ublkQueueDepth:positive"},
		} {
			add(entry[0], entry[1], entry[2], "Changes the volume policy. Reducing redundancy or retention can remove existing data.", false, entry[0] == "updateReplicaCount" || entry[0] == "updateUnmapMarkSnapChainRemoved" || entry[0] == "updateSnapshotMaxSize" || entry[0] == "updateSnapshotMaxCount")
		}
		del("Delete volume", "Permanently removes the detached volume and its local snapshots. Independent backups are separate.")
	case "replicas":
		risk("replicaRemove", "Remove replica", "", "Removes a copy and can trigger rebuilding. Verify the surviving copies.")
	case "nodes":
		op("node", "Edit node", "allowScheduling:bool evictionRequested:bool tags:list? instanceManagerCPURequest:int?", "Disabling scheduling prevents new replicas. Eviction can move existing data.")
		op("disk", "Edit disk", "disk:name allowScheduling:bool evictionRequested:bool storageReserved:int tags:list?", "Reservation is in bytes. Eviction may relocate replicas.")
		op("addDisk", "Add disk", "disk:name path:path diskType:filesystem|block allowScheduling:bool storageReserved:int tags:list?", "Verify the host mount and device before assigning storage.")
		risk("removeDisk", "Remove disk", "disk:name", "Removes a disabled disk with no scheduled replicas or backing images.")
		del("Remove node", "Removes the down node from Longhorn. Verify evacuation first.")
	case "snapshots":
		op("snapshotBackup", "Back up snapshot", "backupMode:incremental|full labels:pairs?", "Copies this snapshot to the volume's configured backup target.")
		op("cloneSnapshot", "Clone snapshot", copyFields+" cloneMode:full-copy|linked-clone?", volumeImpact)
		risk("snapshotRevert", "Revert snapshot", "", "Overwrites subsequent changes. Reattach in maintenance mode before reverting.")
		del("Delete snapshot", "Marks the recovery point for removal. Purge can permanently remove its data.")
	case "backups":
		risk("revealBackupURL", "Reveal backup URL", "", "Displays the private backup location on this screen. Keep it out of logs and shared screenshots.")
		op("restore", "Restore a copy", copyFields+" restoreVolumeRecurringJob:ignored|enabled|disabled?", volumeImpact)
		op("standby", "Create disaster recovery volume", copyFields, "Creates a standby volume that follows the backup source until activation.")
		del("Delete backup", "Permanently deletes this remote recovery point.")
	case "backupvolumes":
		op("backupVolumeSync", "Sync backup catalog", "", "Refreshes backup metadata from the remote store.")
		del("Delete all backups", "Deletes all recovery points for this volume from the selected backup store.")
	case "backuptargets":
		const target = "backupTargetURL:target credentialSecret:name? pollInterval:duration"
		create("Create backup target", target, "Only use a trusted backup store. Supply the name of an existing credential Secret.")
		risk("backupTargetUpdate", "Edit backup target", target, "Replaces the destination and credential reference. Existing backup availability may change.")
		op("backupTargetSync", "Sync backup target", "", "Refreshes remote backup metadata.")
		del("Delete backup target", "Removes access to this destination. Check dependencies first.")
	case "recurringjobs":
		const job = "task:snapshot|backup|snapshot-force-create|backup-force-create|snapshot-delete|snapshot-cleanup|system-backup|filesystem-trim cron:cron retain:int concurrency:positive groups:list? labels:pairs? parameters:pairs?"
		const impact = "Applies to all assigned volumes and groups. Retention or cleanup can delete older recovery points."
		add("create", "Create recurring job", job, impact, true, true)
		risk("edit", "Edit recurring job", job, impact)
		del("Delete recurring job", "Stops future scheduled runs for every assignment.")
	case "systembackups":
		create("Create system backup", "volumeBackupPolicy:if-not-present|always|disabled", "Captures Longhorn configuration and the selected volume backup policy.")
		risk("restoreSystem", "Restore system", "name:name", "May overwrite cluster-wide Longhorn configuration. Verify version compatibility and a recovery plan.")
		del("Delete system backup", "Permanently removes this system recovery point.")
	case "systemrestores":
		del("Delete system restore", "Removes the restore record. This does not undo restored changes.")
	case "backingimages":
		risk("download", "Download image", "", "Downloads storage data to this device. Keep it private.")
		risk("upload", "Upload image", "bytes:positive", "Sends a local image to a pending upload. Verify the resulting checksum before use.")
		create("Create backing image", "sourceType:download|export-from-volume|clone|upload parameters:pairs? expectedChecksum:text? dataEngine:v1|v2 minNumberOfCopies:positive diskSelector:list? nodeSelector:list? secret:name? secretNamespace:name?", "Imports an image from a trusted source. Verify the checksum and available space.")
		op("updateMinNumberOfCopies", "Change minimum copies", "minNumberOfCopies:positive", "Changes the requested number of image copies.")
		op("backupBackingImageCreate", "Back up image", "backupTargetName:name", "Stores an independent copy of the image.")
		risk("backingImageCleanup", "Clean up image copies", "disks:names", "Removes selected disk copies. Check remaining availability.")
		del("Delete backing image", "Removes this image and its disk copies.")
	case "backupbackingimages":
		op("backupBackingImageRestore", "Restore backing image", "dataEngine:v1|v2 secret:name? secretNamespace:name?", "Restores the image to the cluster.")
		del("Delete image backup", "Permanently removes the remote image backup.")
	case "orphans":
		del("Delete orphan", "Permanently removes unclaimed data. Confirm it has no remaining owner.")
	case "engineimages":
		add("deploy", "Deploy engine image", "image:image", "Deploys executable software on storage nodes. Verify the publisher and digest.", true, true)
		del("Delete engine image", "Removes an unused non-default engine image.")
	case "supportbundles":
		risk("download", "Download bundle", "", "Downloads sensitive diagnostics. Longhorn deletes the bundle after download.")
		add("generate", "Generate support bundle", "issueURL:text? description:text", "Collects logs and diagnostic data. Review and redact the archive before sharing.", true, true)
	case "settings":
		risk("setting", "Edit setting", "value:text", "Changes a cluster-wide setting. Engine and scheduling changes may disrupt workloads.")
	}
	return commands
}

func lhValues(cmd client.LonghornCommand, values map[string]string) (map[string]any, error) {
	result := map[string]any{}
	for _, field := range cmd.Fields {
		key, typ, _ := strings.Cut(field, ":")
		v, exists := values[key]
		if exists && v == "" && typ == "list?" {
			result[key] = []string{}
			continue
		}
		if !exists && strings.HasSuffix(typ, "?") {
			continue
		}
		bad := kube.E(400, "Check the value for "+key+".")
		if !exists || len(v) > 4096 || strings.ContainsAny(v, "\x00\r\n") || strings.TrimSpace(v) != v || v == "" && key != "value" {
			return nil, bad
		}
		var value any = v
		switch t := strings.TrimSuffix(typ, "?"); t {
		case "name":
			if !kube.Name(v) {
				return nil, bad
			}
		case "positive", "int":
			n, e := strconv.ParseInt(v, 10, 64)
			if e != nil || n < 0 || t == "positive" && n == 0 {
				return nil, bad
			}
			value = n
		case "quantity":
			q, e := resource.ParseQuantity(v)
			if e != nil || q.Sign() < 0 || key == "size" && q.Sign() == 0 {
				return nil, bad
			}
		case "image":
			if strings.ContainsAny(v, " \t?#") || strings.Contains(v, "://") {
				return nil, bad
			}
		case "path":
			if !path.IsAbs(v) || path.Clean(v) != v || v == "/" {
				return nil, bad
			}
		case "bool":
			if v != "true" && v != "false" {
				return nil, bad
			}
			value = v == "true"
		case "target":
			parsed, e := url.Parse(v)
			if e != nil || parsed.Host == "" || (parsed.User != nil && (parsed.Scheme != "s3" || parsed.User.String() != parsed.User.Username())) || parsed.RawQuery != "" || parsed.Fragment != "" || !slices.Contains([]string{"nfs", "s3", "cifs", "azblob", "gs"}, parsed.Scheme) {
				return nil, bad
			}
		case "duration":
			d, e := time.ParseDuration(v)
			if e != nil || d < 0 {
				return nil, bad
			}
		case "list", "names":
			var a []string
			for _, part := range strings.Split(v, ",") {
				part = strings.TrimSpace(part)
				if part == "" || t == "names" && !kube.Name(part) || len(validation.IsValidLabelValue(part)) > 0 {
					return nil, bad
				}
				a = append(a, part)
			}
			value = a
		case "pairs":
			fields := map[string]string{}
			if json.Unmarshal([]byte(v), &fields) != nil || fields == nil {
				return nil, bad
			}
			value = fields
		case "cron":
			if _, e := cron.ParseStandard(v); e != nil || len(strings.Fields(v)) != 5 {
				return nil, bad
			}
		case "text":
		default:
			if !slices.Contains(strings.Split(t, "|"), v) {
				return nil, bad
			}
		}
		result[key] = value
	}
	if len(result) != len(values) {
		return nil, kube.E(400, "Unexpected Longhorn fields.")
	}
	return result, nil
}

// Backup URLs identify private storage. Permit only the provider's two
// identity parameters. S3 uses the user component for the bucket name.
func lhBackupLocation(raw, name, volume string) bool {
	u, e := url.Parse(raw)
	if e != nil || len(raw) > 4096 || u.Hostname() == "" || u.Fragment != "" || !slices.Contains([]string{"nfs", "s3", "cifs", "azblob", "gs"}, u.Scheme) || !storageValidName(volume) {
		return false
	}
	if u.User != nil && (u.Scheme != "s3" || u.User.String() != u.User.Username() || !storageValidName(u.User.Username())) {
		return false
	}
	q, e := url.ParseQuery(u.RawQuery)
	return e == nil && len(q) == 2 && slices.Equal(q["backup"], []string{name}) && slices.Equal(q["volume"], []string{volume})
}
