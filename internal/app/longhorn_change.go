package app

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

// Never follow a link from a resource or redirect provider traffic.
func (s *Server) lhManager(q longhornRequest, h *http.Client, method, path string, body, out any) error {
	c := s.lhClient(h)
	endpoint := s.lhEndpoint(q, path)
	if err := kube.JSON(q.ctx, &c, method, endpoint, "application/json", body, out); err != nil {
		return storageError(err, "Longhorn could not complete this request. Check provider access and refresh the resource before retrying.")
	}
	return nil
}

// Like the signing key, replay protection is process-local. An ambiguous
// transport failure also consumes the review. Never retry a manager action.
var lhReviews = struct {
	sync.Mutex
	used map[string]int
}{used: map[string]int{}}

func lhConsume(token string, expires int) bool {
	lhReviews.Lock()
	defer lhReviews.Unlock()
	now := int(time.Now().Unix())
	for k, t := range lhReviews.used {
		if t <= now {
			delete(lhReviews.used, k)
		}
	}
	if expires <= now || lhReviews.used[token] != 0 || len(lhReviews.used) >= 4096 {
		return false
	}
	lhReviews.used[token] = expires
	return true
}

type lhPlan struct {
	longhornRequest
	method, path                                             string
	owner, lastSync, flux, identity, impact, commit, release string
	managed                                                  bool
	action                                                   string
	body                                                     map[string]any
	versions                                                 []string
	apply                                                    func(bool) error
}

func (p *lhPlan) get(key, name string, absent bool) (*u.Unstructured, error) {
	if !lhValidName(key, name) {
		return nil, kube.E(400, "Select a valid resource name.")
	}
	res := longhornResource{key, lhCollections[key].kind}
	api, err := p.resource(res, "get")
	if err != nil {
		return nil, storageError(err, "Longhorn resource discovery failed.")
	}
	obj, err := api.Get(p.ctx, name, meta.GetOptions{})
	if absent {
		return nil, storageAbsent(err, "Could not check the destination name.")
	}
	if err != nil {
		return nil, storageError(err, "Could not verify the Longhorn resource.")
	}
	if !p.expected(obj, res) || obj.GetName() != name || obj.GetResourceVersion() == "" || obj.GetDeletionTimestamp() != nil {
		return nil, storageStaleReview
	}
	revision := p.reviewRevision(key, obj)
	p.versions = append(p.versions, key, name, string(obj.GetUID()), revision)
	return obj, nil
}

// Bind the selected snapshot or replica to its exact revision. For these
// actions only, tolerate controller bookkeeping on their dependencies.
func (p *lhPlan) reviewRevision(key string, obj *u.Unstructured) string {
	volume := key == "volumes" && (p.action == "replicaRemove" || p.action == "snapshotBackup")
	target := key == "backuptargets" && p.action == "snapshotBackup"
	if !volume && !target {
		return obj.GetResourceVersion()
	}

	live := obj.DeepCopy()
	live.SetResourceVersion("")
	live.SetManagedFields(nil)
	if volume {
		u.RemoveNestedField(live.Object, "status", "actualSize")
	} else {
		// Longhorn writes spec.syncRequestedAt on each poll (bumping
		// generation) and status.lastSyncedAt on completion. Sign every
		// other field, including the URL, credential reference and availability.
		u.RemoveNestedField(live.Object, "metadata", "generation")
		u.RemoveNestedField(live.Object, "spec", "syncRequestedAt")
		u.RemoveNestedField(live.Object, "status", "lastSyncedAt")
	}
	return signReview(live.Object)
}

func (p *lhPlan) each(key string, visit func(client.LonghornRecord) error) error {
	return p.list(longhornResource{key, lhCollections[key].kind}, "", func(o *u.Unstructured) error { return visit(lhProject(key, o)) })
}
func (p *lhPlan) availableTarget(name string) error {
	if name == "" {
		name = "default"
	}
	t, err := p.get("backuptargets", name, false)
	if err != nil {
		return err
	}
	if lhProject("backuptargets", t).Fields["available"] != "true" {
		return kube.E(409, "The backup target is unavailable.")
	}
	return nil
}

func (p *lhPlan) native(key string, obj *u.Unstructured, remove bool) error {
	if p.managed {
		return nil
	}
	verb := "patch"
	if remove {
		verb = "delete"
	}
	api, err := p.resource(longhornResource{key, lhCollections[key].kind}, verb)
	if err != nil {
		return storageError(err, "Change is unsupported on this cluster.")
	}
	patch, err := json.Marshal(map[string]any{"metadata": map[string]any{"uid": obj.GetUID(), "resourceVersion": obj.GetResourceVersion()}, "spec": p.body})
	if err != nil {
		return err
	}
	p.apply = func(dry bool) error {
		var e error
		if remove {
			e = api.Delete(p.ctx, obj.GetName(), storageDeleteOptions(obj, dry))
		} else {
			_, e = api.Patch(p.ctx, obj.GetName(), types.MergePatchType, patch, storagePatchOptions(dry))
		}
		if e != nil {
			return storageError(e, "Kubernetes rejected the Longhorn change. Check admission policies, permissions and live state.")
		}
		return nil
	}
	return p.apply(true)
}

func (s *Server) lhChange(w http.ResponseWriter, caller *http.Request, h *http.Client) error {
	review, cancel := context.WithTimeout(caller.Context(), 30*time.Second)
	defer cancel()
	r := caller.WithContext(review)
	q, err := s.lhAccess(w, r, h)
	if err != nil {
		return err
	}
	if !s.storageClusterAdmin(r) {
		return kube.E(403, "Storage administration is disabled.")
	}
	key := r.PathValue("collection")
	var in client.LonghornIntent
	if err = lhDecode(w, r, &in); err != nil {
		return err
	}
	var cmd client.LonghornCommand
	for _, c := range lhCommands(key) {
		if c.Action == in.Action {
			cmd = c
			break
		}
	}
	if cmd.Action == "" {
		return kube.E(403, "This Longhorn operation is disabled.")
	}
	if !lhValidName(key, in.Name) || cmd.Create && (in.UID != "" || in.Revision != "") {
		return kube.E(400, "Invalid Longhorn identity.")
	}
	body, err := lhValues(cmd, in.Values)
	if err != nil {
		return err
	}
	confirm := in.Confirm
	in.Confirm = nil
	if recorder, ok := w.(*activityWriter); ok {
		recorder.action = "review"
		recorder.storageOperation = cmd.Action
		if confirm != nil {
			recorder.action = "apply"
		}
	}
	created(w, in.Name)
	now := time.Now()
	expires := int(now.Add(storageReviewLife).Unix())
	if confirm != nil {
		if confirm.Name != in.Name || len(confirm.Token) != 64 || confirm.Expires <= int(now.Unix()) || confirm.Expires > expires {
			return storageStaleReview
		}
		expires = confirm.Expires
	}
	p := lhPlan{longhornRequest: q, body: body, method: "POST", path: key, action: in.Action}
	var source *u.Unstructured
	if cmd.Create {
		if in.Manifest != "" {
			return storageStaleReview
		}
		if cmd.Action == "create" {
			if _, err = p.get(key, in.Name, true); err != nil {
				return err
			}
			body["name"] = in.Name
		} else if in.Name != key {
			return kube.E(400, "Invalid generated resource target.")
		}
	} else {
		obj, e := p.get(key, in.Name, false)
		if e != nil {
			return e
		}
		if string(obj.GetUID()) != in.UID || obj.GetResourceVersion() != in.Revision {
			return storageStaleReview
		}
		source = obj
		p.managed = lhManaged(obj) || key == "settings" && lhChartKey(in.Name) != "" && os.Getenv("CLUSTERDESK_LONGHORN_FLUX_RELEASE") != ""
		if p.managed && (!lhDesired(in.Action) || in.Manifest == "") {
			return kube.E(409, "Change this resource at its verified management source.")
		}
		if !p.managed && in.Manifest != "" {
			return storageStaleReview
		}
		p.owner = lhProject(key, obj).Fields["ownerName"]
		if key == "backupbackingimages" {
			p.owner = longhornString(obj.Object, "spec", "backingImage")
		}
		p.lastSync = longhornString(obj.Object, "status", "lastSyncedAt")
		p.path += "/" + in.Name + "?action=" + in.Action
		if err = p.resolve(key, in, obj); err != nil {
			return err
		}
	}
	if key == "backuptargets" && body["pollInterval"] != nil {
		d, _ := time.ParseDuration(in.Values["pollInterval"])
		if d%time.Second != 0 {
			return kube.E(400, "Use whole seconds.")
		}
		body["pollInterval"] = strconv.FormatInt(int64(d/time.Second), 10)
	}
	if p.path == "volumes" {
		if body["dataLocality"] == "strict-local" && body["numberOfReplicas"] != int64(1) || body["dataEngine"] == "v1" && body["frontend"] == "ublk" || body["dataEngine"] == "v2" && body["frontend"] == "iscsi" {
			return kube.E(400, "Incompatible volume placement or frontend.")
		}
		if cmd.Action != "create" {
			if _, err = p.get("volumes", in.Values["name"], true); err != nil {
				return err
			}
		}
	}
	bundleKey := func(uid string) string {
		return signReview([]string{s.principal(r).actor, s.Cluster.Base, q.providerNamespace, uid})
	}
	if key == "supportbundles" && in.Action == "download" {
		node := lhBundleAccess(bundleKey(in.UID), "")
		if node == "" {
			return kube.E(403, "Only the requesting operator can download a bundle within 30 minutes of generation on this host.")
		}
		p.path = "supportbundles/" + node + "/" + in.Name + "/download"
		p.method = "GET"
	}
	if key == "backingimages" && in.Action == "create" {
		if err = p.imageSource(); err != nil {
			return err
		}
	}
	if key == "recurringjobs" && body["parameters"] != nil {
		for k, v := range body["parameters"].(map[string]string) {
			if k == "full-backup-interval" {
				if n, e := strconv.Atoi(v); e == nil && n >= 0 {
					continue
				}
			}
			if k == "volume-backup-policy" && (v == "if-not-present" || v == "always" || v == "disabled") {
				continue
			}
			return kube.E(400, "Check the recurring job policy and full backup interval.")
		}
	}
	if key == "settings" {
		var live struct {
			Name, Value string
			Definition  map[string]any
		}
		if err = s.lhManager(q, h, "GET", "settings/"+in.Name, nil, &live); err != nil {
			return err
		}
		if live.Name != in.Name || live.Definition["readOnly"] != false || live.Definition["required"] == true && body["value"] == "" {
			return kube.E(409, "This setting is read-only or requires a value.")
		}
		if err = lhSetting(live.Definition, live.Value, in.Values["value"]); err != nil {
			return err
		}
		p.versions = append(p.versions, signReview(live))
	}
	if p.managed {
		_, g := gitConfig()
		if err = p.fluxPlan(s, r, in, source, g); err != nil {
			return err
		}
	}
	token := signReview([]any{s.principal(r).actor, s.Cluster.Base, q.providerNamespace, key, in, expires, p.versions, p.method, p.path, p.body})
	result := client.StorageChangeResult{State: "review", Name: in.Name, Namespace: q.providerNamespace, Impact: []string{cmd.Impact}, Token: token, Expires: &expires}
	if p.impact != "" {
		result.Impact = append(result.Impact, p.impact)
	}
	if confirm == nil {
		storageOutput(w, 200, result)
		return nil
	}
	if !hmac.Equal([]byte(token), []byte(confirm.Token)) || !lhConsume(token, expires) {
		return storageStaleReview
	}
	if cmd.Action == "revealBackupURL" {
		// This is a one-time, non-cacheable read. Never journal a location,
		// return it during preview or send a manager action.
		result.State = "accepted"
		result.Token = ""
		result.Expires = nil
		result.Impact = append(result.Impact, longhornString(source.Object, "status", "url"))
		storageOutput(w, 202, result)
		return nil
	}
	task, err := s.lhBegin(r, &p, key, in, cmd)
	if err != nil {
		return storeError(err)
	}
	result.TaskId = task.ID
	if cmd.Action == "upload" || cmd.Action == "download" {
		// Only a revalidated and journaled transfer gets the longer
		// deadline. Preserve any earlier caller deadline and cancellation.
		if err := review.Err(); err != nil {
			return s.lhAck(task, in.Name, "", err)
		}
		transfer, stop := context.WithDeadline(caller.Context(), task.At.Add(lhTransferTimeout))
		defer stop()
		p.ctx = transfer
		err = s.lhTransfer(w, caller, h, &p, in)
		ack := s.lhAck(task, in.Name, "", err)
		// A transfer can fail after the response has started. Finish the
		// receipt and audit before aborting, without writing a JSON trailer.
		if err == http.ErrAbortHandler || err == nil && ack != nil {
			if recorder, ok := w.(*activityWriter); ok {
				recorder.status = http.StatusBadGateway
				if ack != http.ErrAbortHandler {
					recorder.status = http.StatusServiceUnavailable
				} else if caller.Context().Err() != nil {
					recorder.status = 499
				}
			}
			panic(http.ErrAbortHandler)
		}
		return ack
	}
	if cmd.Action == "generate" {
		var bundle struct{ Name, NodeID string }
		if err = s.lhManager(q, h, p.method, p.path, p.body, &bundle); err != nil {
			return s.lhAck(task, "", "", err)
		}
		rec, e := p.get("supportbundles", bundle.Name, false)
		if e != nil || lhBundleAccess(bundleKey(string(rec.GetUID())), bundle.NodeID) == "" {
			return s.lhAck(task, "", "", kube.E(502, "Collection was requested but ownership could not be verified. Check support bundles."))
		}
		result.Name = bundle.Name
	} else if p.apply != nil {
		err = p.apply(false)
	} else {
		err = s.lhManager(q, h, p.method, p.path, p.body, nil)
	}
	if err = s.lhAck(task, result.Name, p.commit, err); err != nil {
		return err
	}
	result.State = "accepted"
	result.Token = ""
	result.Expires = nil
	storageOutput(w, 202, result)
	return nil
}

func (p *lhPlan) resolve(key string, in client.LonghornIntent, obj *u.Unstructured) error {
	f := lhProject(key, obj).Fields
	a, b := in.Action, p.body
	invalid := kube.E(409, "This action is unavailable in the current resource state.")
	switch key {
	case "volumes":
		if err := p.volumeChange(in, f, obj); err != nil {
			return err
		}
	case "nodes":
		return p.nodeChange(in, f, obj)
	case "recurringjobs":
		if a == "edit" {
			return p.native(key, obj, false)
		}
	case "backuptargets":
		switch a {
		case "delete":
			if in.Name == "default" {
				return kube.E(409, "The default target cannot be removed.")
			}
			for _, kind := range []string{"volumes", "backupvolumes", "backupbackingimages"} {
				if err := p.each(kind, func(r client.LonghornRecord) error {
					if r.Fields["backupTargetName"] == in.Name {
						return kube.E(409, "Another resource still references this target.")
					}
					return nil
				}); err != nil {
					return err
				}
			}
		case "backupTargetUpdate":
			b["name"] = in.Name
		case "backupTargetSync":
			b["syncBackupTarget"] = true
		}
	case "backupvolumes":
		if err := p.availableTarget(f["backupTargetName"]); err != nil {
			return err
		}
		if a == "backupVolumeSync" {
			b["syncBackupVolume"] = true
		}
	case "backups":
		if err := p.availableTarget(f["backupTargetName"]); err != nil {
			return err
		}
		if a != "delete" {
			source := longhornString(obj.Object, "status", "url")
			if f["state"] != "Completed" || f["volumeSize"] == "" || source == "" {
				return invalid
			}
			if a == "revealBackupURL" {
				if !lhBackupLocation(source, in.Name, f["volumeName"]) {
					return invalid
				}
				p.versions = append(p.versions, signReview(source))
				return nil
			}
			p.path = "volumes"
			b["size"] = f["volumeSize"]
			b["fromBackup"] = source
			b["standby"] = a == "standby"
		} else if f["state"] == "InProgress" {
			return invalid
		}
	case "snapshots", "replicas":
		owner := f["ownerName"]
		vol, err := p.get("volumes", owner, false)
		if err != nil {
			return err
		}
		if string(vol.GetUID()) != f["ownerUID"] || lhManaged(vol) {
			return invalid
		}
		if err := p.verifyBinding(vol); err != nil {
			return err
		}
		v := lhProject("volumes", vol).Fields
		p.path = "volumes/" + owner + "?action=" + a
		if key == "snapshots" {
			if f["volume"] != owner || f["markRemoved"] == "true" {
				return invalid
			}
			if a == "delete" {
				return p.native(key, obj, true)
			}
			if f["readyToUse"] != "true" {
				return invalid
			}
			if a == "cloneSnapshot" {
				p.path = "volumes"
				b["size"] = v["size"]
				b["dataSource"] = "snap://" + owner + "/" + in.Name
				return nil
			}
			if a == "snapshotRevert" && (v["state"] != "attached" || v["frontendDisabled"] != "true" || v["podName"] != "") {
				return kube.E(409, "Revert requires maintenance mode with no active consumers.")
			}
			if a == "snapshotBackup" {
				if err = p.availableTarget(v["backupTargetName"]); err != nil {
					return err
				}
			}
		} else {
			if f["volumeName"] != owner {
				return invalid
			}
			survivors := map[string][]string{}
			err = p.list(longhornResource{"replicas", "Replica"}, "", func(candidate *u.Unstructured) error {
				if candidate.GetDeletionTimestamp() != nil {
					return nil
				}
				r := lhProject("replicas", candidate)
				m := r.Fields
				if r.Name != in.Name && m["ownerUID"] == f["ownerUID"] && m["volumeName"] == owner && m["healthyAt"] != "" && m["failedAt"] == "" && m["currentState"] == "running" && m["active"] == "true" {
					survivors[r.Name] = []string{r.UID, m["nodeID"], m["diskID"], m["healthyAt"]}
				}
				return nil
			})
			if err != nil {
				return err
			}
			if len(survivors) == 0 {
				return kube.E(409, "No other healthy running copy was verified.")
			}
			p.versions = append(p.versions, signReview(survivors))
		}
		b["name"] = in.Name
	case "systembackups":
		if a == "restoreSystem" {
			v, err := p.get("settings", "current-longhorn-version", false)
			if err != nil {
				return err
			}
			if f["state"] != "Ready" || f["version"] == "" || f["version"] != longhornString(v.Object, "value") {
				return kube.E(409, "A ready system backup matching this Longhorn version is required.")
			}
			if err = p.each("volumes", func(v client.LonghornRecord) error {
				if v.Fields["state"] != "detached" || v.Fields["podName"] != "" {
					return kube.E(409, "Stop consumers and detach all volumes before a system restore.")
				}
				p.versions = append(p.versions, v.UID, v.Revision)
				return nil
			}); err != nil {
				return err
			}
			if err = p.each("systemrestores", func(v client.LonghornRecord) error {
				if v.Fields["state"] != "Completed" && v.Fields["state"] != "Error" {
					return kube.E(409, "Wait for the running system restore to finish.")
				}
				return nil
			}); err != nil {
				return err
			}
			if _, err = p.get("systemrestores", in.Values["name"], true); err != nil {
				return err
			}
			p.path = "systemrestores"
			b["systemBackup"] = in.Name
		}
	case "backupbackingimages":
		if a == "backupBackingImageRestore" {
			if f["state"] != "Completed" || !kube.Name(f["backingImage"]) || (b["secret"] == nil) != (b["secretNamespace"] == nil) {
				return invalid
			}
			if err := p.availableTarget(f["backupTargetName"]); err != nil {
				return err
			}
			if _, err := p.get("backingimages", f["backingImage"], true); err != nil {
				return err
			}
		}
	case "engineimages":
		d, err := p.get("settings", "default-engine-image", false)
		if err != nil {
			return err
		}
		if f["refCount"] != "0" || f["image"] == longhornString(d.Object, "value") {
			return invalid
		}
	case "supportbundles":
		if f["state"] != "ReadyForDownload" {
			return invalid
		}
		if size, _ := strconv.ParseInt(f["filesize"], 10, 64); size <= 0 || size > lhDownloadLimit {
			return kube.E(413, "Bundle must be between 1 byte and 256 MiB.")
		}
	case "orphans":
		if err := p.orphan(f); err != nil {
			return err
		}
	case "backingimages":
		if a == "download" {
			if size, _ := strconv.ParseInt(f["size"], 10, 64); size <= 0 || size > lhDownloadLimit {
				return kube.E(413, "Image download limit is 256 MiB.")
			}
			p.path = key + "/" + in.Name + "/download"
			p.method = "GET"
		}
		if a == "upload" {
			n := b["bytes"].(int64)
			if f["sourceType"] != "upload" || n > lhUploadLimit || n%512 != 0 || f["checksum"] == "" {
				return kube.E(409, "A pending upload with an expected checksum and a 512-byte aligned image up to 8 GiB is required.")
			}
			p.path += "&size=" + strconv.FormatInt(n, 10)
		}
		if a == "delete" {
			if err := p.each("volumes", func(r client.LonghornRecord) error {
				if r.Fields["backingImage"] == in.Name {
					return invalid
				}
				return nil
			}); err != nil {
				return err
			}
		}
	case "settings":
		if _, ok := f["value"]; !ok {
			return invalid
		}
		p.method = "PUT"
		p.path = "settings/" + in.Name
	}
	if a == "delete" {
		return p.native(key, obj, true)
	}
	return nil
}

func (p *lhPlan) volumeChange(in client.LonghornIntent, f map[string]string, obj *u.Unstructured) error {
	if err := p.verifyBinding(obj); err != nil {
		return err
	}
	b := p.body
	invalid := kube.E(409, "Check volume state, engine and active consumers before retrying.")
	switch in.Action {
	case "clone":
		p.path = "volumes"
		b["dataSource"] = "vol://" + in.Name
		b["size"] = f["size"]
	case "delete":
		if f["state"] != "detached" || f["podName"] != "" || f["claim"] != "" || longhornString(obj.Object, "status", "kubernetesStatus", "pvName") != "" {
			return invalid
		}
		return p.unusedHandle(in.Name)
	case "pvCreate":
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
	case "pvcCreate":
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
			return invalid
		}
		n, e := api.Namespaces().Get(p.ctx, ns, meta.GetOptions{})
		if e != nil {
			return storageError(e, "Cannot verify the namespace.")
		}
		if n.DeletionTimestamp != nil || n.Name != ns || n.UID == "" {
			return invalid
		}
		p.versions = append(p.versions, string(pv.UID), pv.ResourceVersion, string(n.UID), n.ResourceVersion)
		_, e = api.PersistentVolumeClaims(ns).Get(p.ctx, in.Values["pvcName"], meta.GetOptions{})
		return storageAbsent(e, "Cannot verify the claim name.")
	case "attach":
		if f["state"] != "detached" {
			return invalid
		}
		n, err := p.get("nodes", in.Values["hostId"], false)
		if err != nil {
			return err
		}
		if longhornCondition(n.Object, "Ready", "status", "conditions") != "True" {
			return invalid
		}
	case "detach":
		if f["podName"] != "" || f["state"] != "attached" || f["accessMode"] == "rwx" && f["shareState"] == "running" {
			return invalid
		}
	case "expand":
		requested, _ := resource.ParseQuantity(in.Values["size"])
		size, err := resource.ParseQuantity(f["size"])
		if err != nil || requested.Cmp(size) <= 0 {
			return kube.E(409, "Choose a size larger than the current volume.")
		}
	case "cancelExpansion":
		if f["expansionRequired"] != "true" {
			return invalid
		}
	case "salvage":
		if f["robustness"] != "faulted" {
			return invalid
		}
		for _, id := range b["names"].([]string) {
			copy, err := p.get("replicas", id, false)
			if err != nil {
				return err
			}
			fields := lhProject("replicas", copy).Fields
			if fields["ownerUID"] != in.UID || fields["volumeName"] != in.Name || lhManaged(copy) {
				return invalid
			}
		}
	case "engineUpgrade":
		found := false
		err := p.each("engineimages", func(r client.LonghornRecord) error {
			if r.Fields["image"] == in.Values["image"] && r.Fields["state"] == "deployed" && r.Fields["incompatible"] == "false" {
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
	case "snapshotCRCreate":
		_, err := p.get("snapshots", in.Values["name"], true)
		return err
	case "recurringJobAdd", "recurringJobDelete":
		if b["isGroup"] == false {
			_, err := p.get("recurringjobs", in.Values["name"], false)
			return err
		}
	case "activate":
		if f["isStandby"] != "true" || f["Standby"] != "true" {
			return invalid
		}
		if err := p.availableTarget(f["backupTargetName"]); err != nil {
			return err
		}
		if !p.synchronized(in.UID, in.Name, f["lastBackup"]) {
			return kube.E(409, "Wait for all standby replicas to finish restoring the latest backup.")
		}
		return nil
	case "updateRebuildConcurrentSyncLimit":
		if f["dataEngine"] != "v1" {
			return invalid
		}
	case "updateReplicaRebuildingBandwidthLimit":
		if f["dataEngine"] != "v2" {
			return invalid
		}
	case "updateUblkNumberOfQueue", "updateUblkQueueDepth":
		if f["dataEngine"] != "v2" || f["frontend"] != "ublk" || f["state"] != "detached" {
			return invalid
		}
	case "updateBackupTargetName":
		return p.availableTarget(in.Values["backupTargetName"])
	case "updateReplicaCount":
		if f["dataLocality"] == "strict-local" && b["replicaCount"] != int64(1) {
			return invalid
		}
	}
	return nil
}

func (p *lhPlan) nodeChange(in client.LonghornIntent, f map[string]string, obj *u.Unstructured) error {
	ready := f["condition.Ready"]
	if in.Action == "delete" {
		if ready != "False" || f["allowScheduling"] != "false" {
			return kube.E(409, "Disable scheduling and verify the node is down first.")
		}
		if err := p.each("replicas", func(r client.LonghornRecord) error {
			if r.Fields["nodeID"] == in.Name {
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
