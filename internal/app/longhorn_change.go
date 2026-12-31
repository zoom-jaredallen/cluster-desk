package app

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"net/http"
	"strconv"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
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
	cmd, body, err := lhCommandInput(key, in)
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
	expires, err := lhReviewExpiry(in.Name, confirm)
	if err != nil {
		return err
	}
	p := lhPlan{longhornRequest: q, body: body, method: "POST", path: key, action: in.Action}
	source, err := p.bindTarget(key, in, cmd)
	if err != nil {
		return err
	}
	if err = p.prepareDestination(key, in, cmd); err != nil {
		return err
	}
	bundleKey := func(uid string) string {
		return signReview([]string{s.principal(r).actor, s.Cluster.Base, q.providerNamespace, uid})
	}
	if err := p.checkProvider(s, h, key, in, bundleKey); err != nil {
		return err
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
		return s.transferReviewed(w, caller, h, &p, in, task)
	}
	if cmd.Action == "generate" {
		name, err := s.generateBundle(h, &p, bundleKey)
		if err != nil {
			return s.lhAck(task, "", "", err)
		}
		result.Name = name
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

func (s *Server) transferReviewed(w http.ResponseWriter, caller *http.Request, h *http.Client, p *lhPlan, in client.LonghornIntent, task lhTask) error {
	// Only a revalidated and journaled transfer gets the longer
	// deadline. Preserve any earlier caller deadline and cancellation.
	if err := p.ctx.Err(); err != nil {
		return s.lhAck(task, in.Name, "", err)
	}
	transfer, stop := context.WithDeadline(caller.Context(), task.At.Add(lhTransferTimeout))
	defer stop()
	p.ctx = transfer
	err := s.lhTransfer(w, caller, h, p, in)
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

func (s *Server) generateBundle(h *http.Client, p *lhPlan, bundleKey func(string) string) (string, error) {
	var bundle struct{ Name, NodeID string }
	if err := s.lhManager(p.longhornRequest, h, p.method, p.path, p.body, &bundle); err != nil {
		return "", err
	}
	rec, e := p.get("supportbundles", bundle.Name, false)
	if e != nil || lhBundleAccess(bundleKey(string(rec.GetUID())), bundle.NodeID) == "" {
		return "", kube.E(502, "Collection was requested but ownership could not be verified. Check support bundles.")
	}
	return bundle.Name, nil
}

func (p *lhPlan) resolve(key string, in client.LonghornIntent, obj *u.Unstructured) error {
	f := lhProject(key, obj).Fields
	a := in.Action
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
	case "backuptargets", "backupvolumes", "backups":
		return p.recoveryChange(key, in, obj, f)
	case "snapshots", "replicas":
		return p.volumeChild(key, in, obj, f)
	case "systembackups":
		if a == "restoreSystem" {
			return p.restoreSystem(in, f)
		}
	case "backupbackingimages":
		if a == "backupBackingImageRestore" {
			return p.restoreBackingImage(f)
		}
	case "engineimages":
		d, err := p.get("settings", "default-engine-image", false)
		if err != nil {
			return err
		}
		if f["refCount"] != "0" || f["image"] == longhornString(d.Object, "value") {
			return invalidLonghornState()
		}
	case "supportbundles":
		if f["state"] != "ReadyForDownload" {
			return invalidLonghornState()
		}
		if size, _ := strconv.ParseInt(f["filesize"], 10, 64); size <= 0 || size > lhDownloadLimit {
			return kube.E(413, "Bundle must be between 1 byte and 256 MiB.")
		}
	case "orphans":
		if err := p.orphan(f); err != nil {
			return err
		}
	case "backingimages":
		if err := p.backingImageChange(in, f); err != nil {
			return err
		}
	case "settings":
		if _, ok := f["value"]; !ok {
			return invalidLonghornState()
		}
		p.method = "PUT"
		p.path = "settings/" + in.Name
	}
	if a == "delete" {
		return p.native(key, obj, true)
	}
	return nil
}

func lhReviewExpiry(name string, confirm *client.StorageConfirm) (int, error) {
	now := time.Now()
	expires := int(now.Add(storageReviewLife).Unix())
	if confirm != nil {
		if confirm.Name != name || len(confirm.Token) != 64 || confirm.Expires <= int(now.Unix()) || confirm.Expires > expires {
			return 0, storageStaleReview
		}
		expires = confirm.Expires
	}
	return expires, nil
}
