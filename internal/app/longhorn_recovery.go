package app

import (
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func (p *lhPlan) backupTarget(name string) (*u.Unstructured, error) {
	if name == "" {
		name = "default"
	}
	target, err := p.get("backuptargets", name, false)
	if err != nil {
		return nil, err
	}
	if lhProject("backuptargets", target).Fields["available"] != "true" {
		return nil, kube.E(409, "The backup target is unavailable.")
	}
	return target, nil
}

func (p *lhPlan) availableTarget(name string) error {
	_, err := p.backupTarget(name)
	return err
}

// Reads add review versions and a native deletion installs an apply closure
// before admission. Publish both only after all checks succeed. Body fields
// are added in place only on the successful paths, for later normalization.
func (p *lhPlan) recoveryChange(key string, in client.LonghornIntent, obj *u.Unstructured, f map[string]string) error {
	draft := *p
	draft.versions = slices.Clip(p.versions)
	if err := draft.planRecovery(key, in, obj, f); err != nil {
		return err
	}
	*p = draft
	return nil
}

func (p *lhPlan) planRecovery(key string, in client.LonghornIntent, obj *u.Unstructured, f map[string]string) error {
	switch key {
	case "backuptargets":
		switch in.Action {
		case "backupTargetUpdate":
			p.body["name"] = in.Name
			return nil
		case "backupTargetSync":
			p.body["syncBackupTarget"] = true
			return nil
		case "delete":
			if err := p.unreferencedTarget(in.Name); err != nil {
				return err
			}
		}
	case "backupvolumes":
		if err := p.availableTarget(f["backupTargetName"]); err != nil {
			return err
		}
		if in.Action == "backupVolumeSync" {
			p.body["syncBackupVolume"] = true
			return nil
		}
	case "backups":
		target, err := p.backupTarget(f["backupTargetName"])
		if err != nil {
			return err
		}
		if in.Action != "delete" {
			return p.recoverPoint(in, obj, target, f)
		}
		if f["state"] == "InProgress" {
			return invalidRecovery()
		}
	}
	if in.Action != "delete" {
		return invalidRecovery()
	}
	return p.native(key, obj, true)
}

func (p *lhPlan) unreferencedTarget(name string) error {
	if name == "default" {
		return kube.E(409, "The default target cannot be removed.")
	}
	for _, kind := range []string{"volumes", "backupvolumes", "backupbackingimages"} {
		if err := p.each(kind, func(r client.LonghornRecord) error {
			if r.Fields["backupTargetName"] == name {
				return kube.E(409, "Another resource still references this target.")
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func invalidRecovery() error {
	return kube.E(409, "This action is unavailable in the current resource state.")
}

func (p *lhPlan) recoverPoint(in client.LonghornIntent, obj, target *u.Unstructured, f map[string]string) error {
	source := longhornString(obj.Object, "status", "url")
	if f["state"] != "Completed" || f["volumeSize"] == "" || !lhBackupLocation(source, in.Name, f["volumeName"]) {
		return invalidRecovery()
	}
	// The target can be repointed while old backup records remain. Compare
	// the entire private store path, allowing the optional directory slash.
	store, _, _ := strings.Cut(source, "?")
	configured := longhornString(target.Object, "spec", "backupTargetURL")
	if strings.TrimSuffix(store, "/") != strings.TrimSuffix(configured, "/") {
		return invalidRecovery()
	}
	switch in.Action {
	case "revealBackupURL":
		p.versions = append(p.versions, signReview(source))
	case "restore", "standby":
		p.path = "volumes"
		p.body["size"] = f["volumeSize"]
		p.body["fromBackup"] = source
		p.body["standby"] = in.Action == "standby"
	default:
		return invalidRecovery()
	}
	return nil
}
