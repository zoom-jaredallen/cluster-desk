package app

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strconv"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func lhSetting(def map[string]any, current, value string) error {
	invalid := kube.E(400, "Use an allowed value for this setting and preserve all engine overrides.")
	if current == value {
		return kube.E(400, "The setting is unchanged.")
	}
	values := []string{value}
	if def["dataEngineSpecific"] == true {
		var before, after map[string]string
		if json.Unmarshal([]byte(current), &before) != nil || json.Unmarshal([]byte(value), &after) != nil || len(after) == 0 || len(before) != len(after) {
			return invalid
		}
		values = nil
		for k, v := range after {
			if _, ok := before[k]; !ok || k != "v1" && k != "v2" {
				return invalid
			}
			values = append(values, v)
		}
	}
	for _, v := range values {
		if v == "" && def["required"] != true {
			continue
		}
		if v == "" {
			return invalid
		}
		if choices, _ := def["options"].([]any); len(choices) > 0 && !slices.ContainsFunc(choices, func(option any) bool { return fmt.Sprint(option) == v }) {
			return invalid
		}
		switch def["type"] {
		case "bool":
			if v != "true" && v != "false" {
				return invalid
			}
		case "int", "float":
			if def["type"] == "int" {
				if _, err := strconv.ParseInt(v, 10, 64); err != nil {
					return invalid
				}
			}
			number, err := strconv.ParseFloat(v, 64)
			if err != nil || math.IsNaN(number) || math.IsInf(number, 0) {
				return invalid
			}
			for _, key := range []string{"range", "floatRange"} {
				bounds, _ := def[key].(map[string]any)
				if min, ok := bounds["minimum"].(float64); ok && number < min {
					return invalid
				}
				if max, ok := bounds["maximum"].(float64); ok && number > max {
					return invalid
				}
			}
		}
	}
	return nil
}

func (p *lhPlan) imageSource() error {
	b := p.body
	params, _ := b["parameters"].(map[string]string)
	invalid := kube.E(400, "Check the backing image source parameters, credential references and SHA-512 checksum.")
	if b["expectedChecksum"] != nil || b["sourceType"] == "upload" {
		checksum, _ := b["expectedChecksum"].(string)
		data, e := hex.DecodeString(checksum)
		if e != nil || len(data) != 64 {
			return invalid
		}
	}
	if (b["secret"] == nil) != (b["secretNamespace"] == nil) {
		return invalid
	}
	switch b["sourceType"] {
	case "download":
		u, e := url.Parse(params["url"])
		if e != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || len(params) != 1 {
			return invalid
		}
	case "upload":
		if len(params) > 0 {
			return invalid
		}
	case "export-from-volume":
		if len(params) != 2 || !slices.Contains([]string{"raw", "qcow2"}, params["export-type"]) {
			return invalid
		}
		_, err := p.get("volumes", params["volume-name"], false)
		return err
	case "clone":
		for k := range params {
			if !slices.Contains([]string{"backing-image", "encryption", "secret", "secret-namespace"}, k) {
				return invalid
			}
		}
		_, err := p.get("backingimages", params["backing-image"], false)
		return err
	default:
		return invalid
	}
	return nil
}
func (p *lhPlan) orphan(fields map[string]string) error {
	blocked := kube.E(409, "Orphan cleanup requires a cleanable directory or an instance with no current resource reference.")
	switch fields["orphanType"] {
	case "replica":
		if fields["condition.DataCleanable"] != "True" || fields["DataName"] == "" || fields["DiskUUID"] == "" {
			return blocked
		}
		return p.each("replicas", func(r client.LonghornRecord) error {
			if r.Fields["diskID"] == fields["DiskUUID"] && r.Fields["dataDirectoryName"] == fields["DataName"] {
				return blocked
			}
			return nil
		})
	case "replica-instance", "engine-instance":
		kind := "replicas"
		if fields["orphanType"] == "engine-instance" {
			kind = "engines"
		}
		_, err := p.get(kind, fields["InstanceName"], true)
		return err
	}
	return blocked
}

// Longhorn's KubernetesStatus can lag a claim replacement. Bind the same
// identities used for the live detail links to every review for a bound volume.
func (p *lhPlan) verifyBinding(obj *u.Unstructured) error {
	volume := projectLonghornVolume(obj)
	if volume.Claim == "" {
		return nil
	}
	pvc, pv, err := p.liveBinding(volume)
	if err != nil {
		return storageError(err, "Cannot verify the workload claim.")
	}
	if pvc == nil || pv == nil || pvc.DeletionTimestamp != nil || pv.DeletionTimestamp != nil || externallyManaged(pvc.ObjectMeta) || externallyManaged(pv.ObjectMeta) {
		return kube.E(409, "The storage binding changed or is managed externally. Check the claim and PV.")
	}
	p.versions = append(p.versions, string(pvc.UID), pvc.ResourceVersion, string(pv.UID), pv.ResourceVersion)
	return nil
}
func (p *lhPlan) unusedHandle(name string) error {
	api, err := p.c.CoreV1()
	if err != nil {
		return storageError(err, "Cannot check persistent volumes.")
	}
	found := false
	err = longhornPages(p.ctx, "", func(ctx context.Context, opts meta.ListOptions) ([]core.PersistentVolume, string, error) {
		list, e := api.PersistentVolumes().List(ctx, opts)
		if e != nil {
			return nil, "", e
		}
		return list.Items, list.Continue, nil
	}, func(pv *core.PersistentVolume) error {
		if c := pv.Spec.CSI; c != nil && c.Driver == longhornDriver && c.VolumeHandle == name {
			found = true
		}
		return nil
	})
	if err != nil {
		return storageError(err, "Cannot rule out an existing persistent volume reference.")
	}
	if found {
		return kube.E(409, "A persistent volume still references this volume handle.")
	}
	return nil
}

// Standby volumes keep the Restore condition set between syncs. Gate activation
// on the active engine and every reported restore, including during migration.
func (p *lhPlan) synchronized(uid, volume, backup string) bool {
	if backup == "" || uid == "" {
		return false
	}
	running := 0
	err := p.each("engines", func(r client.LonghornRecord) error {
		f := r.Fields
		if f["volumeName"] != volume || f["ownerUID"] != uid || f["active"] != "true" {
			return nil
		}
		running++
		var status map[string]map[string]string
		invalid := kube.E(409, "Standby synchronization is incomplete.")
		if f["currentState"] != "running" || f["lastRestoredBackup"] != backup || f["restoreStatusIncomplete"] == "true" || json.Unmarshal([]byte(f["restoreStatus"]), &status) != nil || len(status) == 0 {
			return invalid
		}
		for _, copy := range status {
			if copy["lastRestored"] != backup || copy["isRestoring"] != "false" || copy["progress"] != "100" || copy["state"] != "complete" {
				return invalid
			}
		}
		p.versions = append(p.versions, r.UID, r.Revision)
		return nil
	})
	return err == nil && running == 1
}
