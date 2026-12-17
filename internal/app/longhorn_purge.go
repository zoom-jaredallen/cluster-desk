package app

import (
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
)

// The manager acknowledges a purge before it finishes. Progress belongs to
// the active engine, and the volume's resourceVersion need never change.
// Persist only fingerprints, never replica endpoints or raw engine errors.
type lhPurge struct {
	Engine, Topology, Baseline string
	Started                    bool
}

type lhPurgeSample struct {
	lhPurge
	running, failed, complete bool
}

func (t *lhTask) purgeSample(q longhornRequest) (lhPurgeSample, error) {
	var s lhPurgeSample
	err := q.list(longhornResource{"engines", "Engine"}, labels.Set{longhornVolumeLabel: t.Name}.String(), func(e *u.Unstructured) error {
		if e.GetDeletionTimestamp() != nil || !gitFlag(e.Object, "spec", "active") || longhornString(e.Object, "status", "currentState") != "running" {
			return nil
		}
		f := lhProject("engines", e).Fields
		if f["volumeName"] != t.Name || f["ownerName"] != t.Name || f["ownerUID"] != t.UID || s.Engine != "" {
			return kube.E(409, "Cannot verify a unique active engine for this volume.")
		}
		replicas, _, _ := u.NestedStringMap(e.Object, "status", "currentReplicaAddressMap")
		if len(replicas) == 0 {
			return kube.E(409, "Wait for active replicas before purging snapshots.")
		}
		rows, _, _ := u.NestedMap(e.Object, "status", "purgeStatus")
		s.Engine = string(e.GetUID())
		s.Topology = lhDigest(replicas)
		s.Baseline = lhDigest(rows)
		s.complete = len(rows) == len(replicas)
		for _, address := range replicas {
			row, _ := rows[address].(map[string]any)
			if row == nil {
				row, _ = rows["tcp://"+address].(map[string]any)
			}
			state := strings.ToLower(longhornString(row, "state"))
			running, known, _ := u.NestedBool(row, "isPurging")
			progress := longhornInt(row, "progress")
			s.running = s.running || running
			s.failed = s.failed || longhornString(row, "error") != "" || state == "error" || state == "failed"
			s.complete = s.complete && known && !running && state == "complete" && progress != nil && *progress == 100
		}
		return nil
	})
	if err == nil && s.Engine == "" {
		err = kube.E(409, "Wait for a running engine before purging snapshots.")
	}
	return s, err
}

func (t *lhTask) inspectPurge(q longhornRequest) (string, string) {
	if t.Purge.Engine == "" {
		return "Unknown", "No pre-purge engine sample. Check engine progress."
	}
	sample, err := t.purgeSample(q)
	if err != nil {
		return "Pending", "Waiting for the active engine and replica status."
	}
	if sample.Engine != t.Purge.Engine || sample.Topology != t.Purge.Topology {
		return "Replaced", "The engine or replica set changed. Check engine progress."
	}
	if !t.Purge.Started && t.Purge.Baseline == sample.Baseline {
		return "Pending", "Waiting for new purge evidence. A previous result cannot confirm this request."
	}
	if sample.failed {
		return "Failed", "A replica reported a purge error. Check engine progress and related events."
	}
	if sample.running {
		t.Purge.Started = true
	}
	if sample.complete {
		return "Observed", "Purge completed on all active replicas. Removed snapshots can remain while the volume head depends on them."
	}
	return "Pending", "Waiting for all active replicas to complete the purge."
}
