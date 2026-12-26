package app

import (
	"encoding/json"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

// Job completion is insufficient. Match the current recovery workflow's
// snapshot receipt, controller UID, application, storage and repository.
func (q incidentReader) backupIncidents() diagnosticList[client.Incident] {
	type target struct{ namespace, repository, release, profile, claim string }
	type job struct {
		ref     client.IncidentRef
		target  target
		created time.Time
	}
	failed := []job{}
	complete := map[string]job{}
	var out diagnosticList[client.Incident]
	out.state = q.scan(batch.SchemeGroupVersion.WithResource("jobs"), "Job", taskLabel+"=v1", func(o *u.Unstructured) {
		ref := incidentRef(o)
		if reservedNamespace(ref.Namespace) && ref.Namespace != "cluster-desk-lab" || o.GetLabels()[taskLabel] != "v1" {
			return
		}
		var p marketRecoveryPlan
		if json.Unmarshal([]byte(o.GetAnnotations()[planLabel]), &p) != nil || p.Action != "backup" && p.Action != "schedule" || !kube.Label(p.Source) || !strings.HasPrefix(p.Source, "desk-repo-") || !recoveryProfile(p.Profile) || !kube.Label(p.Release) {
			return
		}
		j := job{ref, target{ref.Namespace, p.Source, p.Release, p.Profile, p.Claim}, o.GetCreationTimestamp().Time}
		if incidentCondition(o, "Failed") == "True" {
			failed = append(failed, j)
		} else if incidentCondition(o, "Complete") == "True" {
			complete[ref.UID] = j
		}
	})
	if len(failed) == 0 {
		return out
	}
	verified := map[target]time.Time{}
	receipts := "available"
	if len(complete) > 0 {
		receipts = q.scan(core.SchemeGroupVersion.WithResource("pods"), "Pod", taskLabel+"=v1", func(o *u.Unstructured) {
			owner := meta.GetControllerOf(o)
			if owner == nil || owner.APIVersion != "batch/v1" || owner.Kind != "Job" || o.GetLabels()[taskLabel] != "v1" || deliveryString(o.Object, "status", "phase") != "Succeeded" {
				return
			}
			j, ok := complete[string(owner.UID)]
			if !ok || j.ref.Namespace != o.GetNamespace() || j.ref.Name != owner.Name {
				return
			}
			for _, raw := range deliverySlice(o.Object, "status", "containerStatuses") {
				c, _ := raw.(map[string]any)
				exit := deliveryInt(c, "state", "terminated", "exitCode")
				if deliveryString(c, "name") == "recovery" && exit != nil && *exit == 0 && snapshotID.MatchString(strings.TrimSpace(deliveryString(c, "state", "terminated", "message"))) && j.created.After(verified[j.target]) {
					verified[j.target] = j.created
				}
			}
		})
		if receipts != "available" {
			out.state = "partial"
		}
	}
	for _, j := range failed {
		ref := j.ref
		row := client.Incident{Affected: ref, Rule: "backup-failed", Severity: "critical", State: "active", Reason: "Application backup Job failed.", NextAction: "Inspect backup Job", RecoveryLink: incidentLink("workloads", ref, "item", ref.Name, "itemKind", "Job", "target", ref.Namespace)}
		if !j.created.IsZero() && verified[j.target].After(j.created) {
			row.State, row.Reason = "resolved", "A later backup for this application has a verified snapshot receipt."
		} else if receipts != "available" || out.state != "available" {
			row.State = "unknown"
		}
		out.items = append(out.items, row)
	}
	return out
}
