package app

import (
	"context"
	"encoding/json"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// An optional local, signed controller timeout is independent from application
// deadlines. Leave existing approvals and their controller spec hashes intact.
func helmBudget(seconds int) (string, bool) {
	if seconds == 0 {
		return "", true
	}
	if seconds < 300 || seconds > 3000 {
		return "", false
	}
	return (time.Duration(seconds) * time.Second).String(), true
}

type installationProgress struct {
	Stage string
	Since int64
}

var installStages = map[string]struct {
	minutes int
	hint    string
}{
	"chart":     {2, "Check the Helm installer Job and reviewed chart."},
	"storage":   {5, "Check volume provisioning and workload scheduling."},
	"image":     {20, "Check image download, registry access and free space."},
	"init":      {5, "Check init container completion and required inputs."},
	"migration": {15, "Check application startup and database migration."},
	"readiness": {5, "Check application readiness and private service endpoints."},
}

// Only actual stage transitions reset the stage clock. Never cancel a Helm
// operation, replay it or modify data because of an observation timeout.
func (rec *applicationRecord) updateProgress(stage string, now time.Time) {
	info, known := installStages[stage]
	if !known || rec.Operation.State != "reconciling" {
		return
	}
	if rec.Progress.Stage != stage {
		rec.Progress = installationProgress{stage, now.Unix()}
	}
	rec.Operation.NextCheck = info.hint
	start, err := time.Parse(time.RFC3339Nano, rec.Operation.AcceptedAt)
	if now.Unix()-rec.Progress.Since >= int64(info.minutes)*60 || err == nil && now.Sub(start) >= 52*time.Minute {
		rec.Operation.State = "investigate"
		rec.Operation.NextCheck = "Installation is taking longer than expected. " + info.hint
	}
}

func podStage(p *core.Pod) string {
	for _, c := range append(append([]core.ContainerStatus{}, p.Status.InitContainerStatuses...), p.Status.ContainerStatuses...) {
		if w := c.State.Waiting; w != nil {
			switch w.Reason {
			case "ImagePullBackOff", "ErrImagePull", "ContainerCreating", "InvalidImageName":
				return "image"
			}
		}
	}
	for _, c := range p.Status.Conditions {
		if c.Type == core.PodScheduled && c.Status == core.ConditionFalse {
			return "storage"
		}
		if c.Type == core.PodInitialized && c.Status == core.ConditionFalse {
			return "init"
		}
	}
	if p.Status.Phase == core.PodRunning {
		return "migration"
	}
	return "readiness"
}

// Inspect only the verified rollout. Failure to read a diagnostic can
// never establish readiness. Do not persist event or container messages.
func waitingStage(ctx context.Context, k *kube.Clients, ns string, d *apps.Deployment, st *apps.StatefulSet) string {
	if d == nil && st == nil {
		return "chart"
	}
	var selector *meta.LabelSelector
	if st != nil {
		selector = st.Spec.Selector
	} else {
		selector = d.Spec.Selector
	}
	if selector == nil {
		return "readiness"
	}
	match, err := meta.LabelSelectorAsSelector(selector)
	if err != nil || match.Empty() {
		return "readiness"
	}
	api, err := k.CoreV1()
	if err != nil {
		return "readiness"
	}
	list, err := api.Pods(ns).List(ctx, meta.ListOptions{LabelSelector: match.String(), Limit: 10})
	if err != nil {
		return "readiness"
	}
	for i := range list.Items {
		p := &list.Items[i]
		if p.DeletionTimestamp != nil {
			continue
		}
		if st != nil && meta.IsControlledBy(p, st) {
			return podStage(p)
		}
		owner := meta.GetControllerOf(p)
		if d == nil || owner == nil || owner.Kind != "ReplicaSet" || !kube.Name(owner.Name) {
			continue
		}
		client, err := k.AppsV1()
		if err != nil {
			break
		}
		rs, err := client.ReplicaSets(ns).Get(ctx, owner.Name, meta.GetOptions{})
		if err == nil && rs.UID == owner.UID && meta.IsControlledBy(rs, d) {
			return podStage(p)
		}
	}
	return "readiness"
}

func jellyfinReady(raw []byte) bool {
	var info struct{ ProductName, Id, Version string }
	return len(raw) <= 64<<10 && json.Unmarshal(raw, &info) == nil && info.ProductName == "Jellyfin Server" && info.Id != "" && info.Version != ""
}
