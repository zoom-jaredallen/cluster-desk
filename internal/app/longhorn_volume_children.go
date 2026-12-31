package app

import (
	"strconv"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func invalidLonghornState() error {
	return kube.E(409, "This action is unavailable in the current resource state.")
}

// Resolve the live volume and binding before preparing a child operation.
func (p *lhPlan) volumeChild(key string, in client.LonghornIntent, obj *u.Unstructured, f map[string]string) error {
	owner := f["ownerName"]
	vol, err := p.get("volumes", owner, false)
	if err != nil {
		return err
	}
	if string(vol.GetUID()) != f["ownerUID"] || lhManaged(vol) {
		return invalidLonghornState()
	}
	if err := p.verifyBinding(vol); err != nil {
		return err
	}

	p.path = "volumes/" + owner + "?action=" + in.Action
	if key == "snapshots" {
		return p.snapshotChange(in, obj, f, lhProject("volumes", vol).Fields)
	}
	if f["volumeName"] != owner {
		return invalidLonghornState()
	}
	if err := p.verifySurvivors(in.Name, owner, f["ownerUID"]); err != nil {
		return err
	}
	p.body["name"] = in.Name
	return nil
}

func (p *lhPlan) snapshotChange(in client.LonghornIntent, obj *u.Unstructured, f, v map[string]string) error {
	a, b, owner := in.Action, p.body, f["ownerName"]
	if f["volume"] != owner || f["markRemoved"] == "true" {
		return invalidLonghornState()
	}
	if a == "delete" {
		return p.native("snapshots", obj, true)
	}
	if f["readyToUse"] != "true" {
		return invalidLonghornState()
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
		if err := p.availableTarget(v["backupTargetName"]); err != nil {
			return err
		}
	}
	b["name"] = in.Name
	return nil
}

// Bind removal to the identity and location of every healthy surviving copy.
// The signature is independent of list order and unrelated status changes.
func (p *lhPlan) verifySurvivors(name, owner, uid string) error {
	survivors := map[string][]string{}
	err := p.list(longhornResource{"replicas", "Replica"}, "", func(candidate *u.Unstructured) error {
		if candidate.GetDeletionTimestamp() != nil {
			return nil
		}
		r := lhProject("replicas", candidate)
		m := r.Fields
		if r.Name != name && isLonghornSurvivor(r, owner, uid) {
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
	return nil
}

func isLonghornSurvivor(r client.LonghornRecord, owner, uid string) bool {
	f := r.Fields
	return r.Name != "" && r.UID != "" && uid != "" && f["ownerUID"] == uid &&
		f["ownerName"] == owner && f["volumeName"] == owner && f["nodeID"] != "" && f["diskID"] != "" &&
		f["healthyAt"] != "" && f["failedAt"] == "" && f["currentState"] == "running" && f["active"] == "true"
}

func (p *lhPlan) restoreSystem(in client.LonghornIntent, f map[string]string) error {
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
	p.body["systemBackup"] = in.Name
	return nil
}

func (p *lhPlan) backingImageChange(in client.LonghornIntent, f map[string]string) error {
	a, b := in.Action, p.body
	if a == "download" {
		if size, _ := strconv.ParseInt(f["size"], 10, 64); size <= 0 || size > lhDownloadLimit {
			return kube.E(413, "Image download limit is 256 MiB.")
		}
		p.path = "backingimages/" + in.Name + "/download"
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
				return invalidLonghornState()
			}
			return nil
		}); err != nil {
			return err
		}
	}

	return nil
}

func (p *lhPlan) restoreBackingImage(f map[string]string) error {
	b := p.body
	if f["state"] != "Completed" || !kube.Name(f["backingImage"]) || (b["secret"] == nil) != (b["secretNamespace"] == nil) {
		return invalidLonghornState()
	}
	if err := p.availableTarget(f["backupTargetName"]); err != nil {
		return err
	}
	if _, err := p.get("backingimages", f["backingImage"], true); err != nil {
		return err
	}
	return nil
}
