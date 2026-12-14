package app

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
)

//go:embed market_worker.sh
var backupWorker string

const backupImage = "docker.io/restic/restic@sha256:c907f4b76cf63e41517573a37b0319ff78b83db524aac3401a1cf54521d8f2a4"
const taskLabel = "clusterdesk.local/recovery"
const repoLabel = "clusterdesk.local/backup-repository"
const planLabel = "clusterdesk.local/recovery-plan"

var snapshotID = regexp.MustCompile("^[a-f0-9]{64}$")

func recoveryProfile(v string) bool {
	fields := strings.Split(v, ":")
	if len(fields) != 5 {
		return false
	}
	n, e := strconv.Atoi(fields[3])
	if e != nil || n < 0 || n > 65536 || strconv.Itoa(n) != fields[3] || (fields[0] == "nginx") != (n == 0) {
		return false
	}
	d := map[string]string{"service": "ClusterIP", "size": fields[2]}
	if n != 0 {
		d["claim"] = "restored"
	}
	if fields[0] == "pihole" {
		d["secret"] = "password"
	}
	return marketValid(client.ManagedChange{Name: fields[4], Chart: fields[0], Version: fields[1], Data: d})
}

type marketRecoveryPlan struct {
	Action, Source, Release, Profile, Claim, Snapshot, Schedule string
}

func (p marketRecoveryPlan) meta(ns, name string) meta.ObjectMeta {
	b, _ := json.Marshal(p)
	return meta.ObjectMeta{Namespace: ns, Name: name, Labels: map[string]string{taskLabel: "v1"}, Annotations: map[string]string{planLabel: string(b)}}
}
func (p marketRecoveryPlan) job(ns, name string) *batch.Job {
	act := p.Action
	if act == "schedule" {
		act = "backup"
	}
	volumes := []core.Volume{
		{Name: "repo", VolumeSource: core.VolumeSource{Secret: &core.SecretVolumeSource{SecretName: p.Source, DefaultMode: ptr.To(int32(0400))}}},
		{Name: "scratch", VolumeSource: core.VolumeSource{EmptyDir: &core.EmptyDirVolumeSource{}}},
	}
	mounts := []core.VolumeMount{{Name: "repo", MountPath: "/repo", ReadOnly: true}, {Name: "scratch", MountPath: "/tmp"}}
	stateful := "no"
	if act == "backup" || act == "restore" && p.Claim != "" {
		path := "/data"
		if act == "restore" {
			path = "/restore"
		}
		vol := core.VolumeSource{EmptyDir: &core.EmptyDirVolumeSource{}}
		if p.Claim != "" {
			stateful = "yes"
			vol = core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: p.Claim, ReadOnly: act == "backup"}}
		}
		volumes = append(volumes, core.Volume{Name: "content", VolumeSource: vol})
		mounts = append(mounts, core.VolumeMount{Name: "content", MountPath: path, ReadOnly: act == "backup"})
	}
	c := core.Container{Name: "recovery", Image: backupImage, Command: []string{"/bin/sh", "-c", backupWorker}, TerminationMessagePath: "/receipt",
		Env:             []core.EnvVar{{Name: "ACTION", Value: act}, {Name: "SOURCE", Value: p.Release}, {Name: "PROFILE", Value: p.Profile}, {Name: "SNAPSHOT", Value: p.Snapshot}, {Name: "STATEFUL", Value: stateful}},
		VolumeMounts:    mounts,
		Resources:       core.ResourceRequirements{Requests: core.ResourceList{core.ResourceCPU: resource.MustParse("50m"), core.ResourceMemory: resource.MustParse("64Mi")}, Limits: core.ResourceList{core.ResourceMemory: resource.MustParse("384Mi"), core.ResourceCPU: resource.MustParse("1")}},
		SecurityContext: &core.SecurityContext{ReadOnlyRootFilesystem: ptr.To(true), AllowPrivilegeEscalation: ptr.To(false), Capabilities: &core.Capabilities{Drop: []core.Capability{"ALL"}, Add: []core.Capability{"DAC_OVERRIDE", "CHOWN", "FOWNER"}}, SeccompProfile: &core.SeccompProfile{Type: core.SeccompProfileTypeRuntimeDefault}}}
	return &batch.Job{ObjectMeta: p.meta(ns, name), Spec: batch.JobSpec{BackoffLimit: ptr.To(int32(0)), ActiveDeadlineSeconds: ptr.To(int64(7200)), TTLSecondsAfterFinished: ptr.To(int32(86400)), Template: core.PodTemplateSpec{ObjectMeta: meta.ObjectMeta{Labels: map[string]string{taskLabel: "v1"}}, Spec: core.PodSpec{RestartPolicy: core.RestartPolicyNever, AutomountServiceAccountToken: ptr.To(false), EnableServiceLinks: ptr.To(false), Containers: []core.Container{c}, Volumes: volumes}}}}
}

func ownedSchedule(m meta.ObjectMeta) bool {
	return m.Labels[taskLabel] == "v1" && len(m.OwnerReferences) == 0 && !externallyManaged(m) && slices.ContainsFunc(m.ManagedFields, func(f meta.ManagedFieldsEntry) bool { return f.Manager == "cluster-desk-recovery" })
}

func checkProtection(ctx context.Context, c *kube.Clients, ns, name string) error {
	api, e := c.BatchV1()
	if e != nil {
		return e
	}
	list, e := api.CronJobs(ns).List(ctx, meta.ListOptions{FieldSelector: "metadata.name=" + name + "-backup"})
	if e != nil {
		return workErr(e)
	}
	if len(list.Items) > 0 {
		return kube.E(409, "Stop the backup schedule before changing the release. Recreate it with the new settings afterward.")
	}
	return nil
}

func (s *Server) marketBackups(w http.ResponseWriter, r *http.Request, c *kube.Clients, ns string, h *http.Client) error {
	if !kube.Label(ns) || reservedNamespace(ns) && ns != "cluster-desk-lab" {
		return kube.E(403, "Choose an application namespace.")
	}
	ctx := r.Context()
	b, e := c.BatchV1()
	if e != nil {
		return e
	}
	k, e := c.CoreV1()
	if e != nil {
		return e
	}
	if r.Method == "GET" {
		return listRecovery(w, r, c, ns)
	}
	var in client.ManagedChange
	if e = decodeLimit(w, r, &in, 16384); e != nil {
		return e
	}
	bad := kube.E(400, "Check the operation, repository Secret and recovery settings.")
	if !kube.Label(in.Name) || len(in.Name) > 53 || !strings.HasPrefix(in.Name, "desk-") || in.ConfirmName != in.Name {
		return bad
	}
	token := in.ReviewToken
	in.ReviewToken = ""
	refs := []string{}
	p := marketRecoveryPlan{Action: in.Action, Source: in.Source}
	if in.Action != "stop" {
		if !strings.HasPrefix(in.Source, "desk-repo-") || !kube.Label(in.Source) {
			return bad
		}
		items, _, e := secretMetadata(r, h, s.Cluster.Base, ns, in.Source, "")
		if e != nil || len(items) != 1 || items[0].GetLabels()[repoLabel] != "true" || items[0].GetDeletionTimestamp() != nil {
			return kube.E(409, "Select a labelled desk-repo- Secret in this namespace.")
		}
		refs = append(refs, string(items[0].GetUID()), items[0].GetResourceVersion())
	}
	var pvc *core.PersistentVolumeClaim
	switch in.Action {
	case "stop":
		cron, e := b.CronJobs(ns).Get(ctx, in.Name, meta.GetOptions{})
		if e != nil {
			return workErr(e)
		}
		if !ownedSchedule(cron.ObjectMeta) || !strings.HasSuffix(in.Name, "-backup") || string(cron.UID) != in.UID || cron.ResourceVersion != in.ResourceVersion || json.Unmarshal([]byte(cron.Annotations[planLabel]), &p) != nil || p.Release+"-backup" != in.Name || p.Action != "schedule" {
			return kube.E(409, "Schedule changed. Refresh before stopping it.")
		}
	case "initialize", "catalog":
	case "backup", "schedule":
		local := s.accountsEnabled()
		g := schema.GroupVersionResource{Group: helmGroup, Version: "v2", Resource: "helmreleases"}
		if local {
			g = schema.GroupVersionResource{Group: "helm.cattle.io", Version: "v1", Resource: "helmcharts"}
		}
		d, e := c.Dynamic()
		if e != nil {
			return e
		}
		o, e := d.Resource(g).Namespace(ns).Get(ctx, in.Name, meta.GetOptions{})
		if e != nil {
			return workErr(e)
		}
		rel, ok := marketRead(o, local)
		if !ok || string(o.GetUID()) != in.UID || o.GetResourceVersion() != in.ResourceVersion {
			return kube.E(409, "Application changed. Refresh before backup.")
		}
		p.Release = rel.Name
		p.Claim = rel.Data["claim"]
		var size int64
		if p.Claim != "" {
			claim, e := k.PersistentVolumeClaims(ns).Get(ctx, p.Claim, meta.GetOptions{})
			if e != nil || claim.DeletionTimestamp != nil || claim.Status.Phase != core.ClaimBound || claim.Spec.VolumeMode != nil && *claim.Spec.VolumeMode == core.PersistentVolumeBlock {
				return kube.E(409, "Backup requires a bound filesystem volume.")
			}
			size = (claim.Status.Capacity.Storage().Value() + (1 << 30) - 1) >> 30
			refs = append(refs, string(claim.UID), claim.ResourceVersion)
		}
		p.Profile = fmt.Sprintf("%s:%s:%s:%d:%s", rel.Chart, rel.Version, rel.Data["size"], size, rel.Name)
		if !recoveryProfile(p.Profile) {
			return bad
		}
		if in.Action == "schedule" {
			p.Schedule = in.Data["schedule"]
			if !slices.Contains([]string{"0 2 * * *", "0 */6 * * *", "0 2 * * 0"}, p.Schedule) {
				return bad
			}
		}
	case "restore":
		p.Snapshot = in.Data["snapshot"]
		p.Profile = in.Data["profile"]
		if !snapshotID.MatchString(p.Snapshot) || !recoveryProfile(p.Profile) {
			return bad
		}
		parts := strings.Split(p.Profile, ":")
		p.Release = parts[4]
		if parts[3] != "0" {
			class := in.Data["class"]
			if !kube.Name(class) {
				return bad
			}
			p.Claim = in.Name
			pvc = &core.PersistentVolumeClaim{ObjectMeta: meta.ObjectMeta{Name: in.Name, Namespace: ns, Labels: map[string]string{taskLabel: "v1"}}, Spec: core.PersistentVolumeClaimSpec{StorageClassName: &class, AccessModes: []core.PersistentVolumeAccessMode{core.ReadWriteOnce}, Resources: core.VolumeResourceRequirements{Requests: core.ResourceList{core.ResourceStorage: resource.MustParse(parts[3] + "Gi")}}}}
		}
	default:
		return bad
	}
	sign := func(bucket int64) string {
		return signReview([]any{"recovery-v1", ns, s.Cluster.Base, s.principal(r).actor, in, p, refs, bucket})
	}
	bucket := time.Now().Unix() / 300
	dry := []string{meta.DryRunAll}
	if token == "" {
		token = sign(bucket)
	} else {
		if token != sign(bucket) && token != sign(bucket-1) {
			return kube.E(409, "Review expired or dependencies changed. Review again.")
		}
		dry = nil
	}
	name := "desk-run-" + token[:18]
	if in.Action == "schedule" {
		name = in.Name + "-backup"
	}
	if in.Action == "stop" {
		name = in.Name
	}
	result := client.WorkloadResult{Name: name}
	if dry != nil {
		result.ReviewToken = token
	} else {
		created(w, name)
	}
	if rec, ok := w.(*activityWriter); ok {
		rec.action = "recovery-" + in.Action
		if dry != nil {
			rec.action = "review-" + rec.action
		}
	}
	opts := meta.CreateOptions{DryRun: dry, FieldManager: "cluster-desk-recovery"}
	job := p.job(ns, name)
	switch in.Action {
	case "stop":
		id := types.UID(in.UID)
		e = b.CronJobs(ns).Delete(ctx, name, meta.DeleteOptions{DryRun: dry, Preconditions: &meta.Preconditions{UID: &id, ResourceVersion: &in.ResourceVersion}, PropagationPolicy: ptr.To(meta.DeletePropagationBackground)})
		result.UID = in.UID
	case "schedule":
		cron := &batch.CronJob{ObjectMeta: p.meta(ns, name), Spec: batch.CronJobSpec{TimeZone: ptr.To("Etc/UTC"), Schedule: p.Schedule, ConcurrencyPolicy: batch.ForbidConcurrent, SuccessfulJobsHistoryLimit: ptr.To(int32(3)), FailedJobsHistoryLimit: ptr.To(int32(2)), JobTemplate: batch.JobTemplateSpec{ObjectMeta: meta.ObjectMeta{Labels: job.Labels, Annotations: job.Annotations}, Spec: job.Spec}}}
		v, err := b.CronJobs(ns).Create(ctx, cron, opts)
		e = err
		if err == nil {
			result.UID = string(v.UID)
		}
	default:
		if pvc != nil {
			if _, err := k.PersistentVolumeClaims(ns).Create(ctx, pvc, opts); err != nil {
				return workErr(err)
			}
		}
		v, err := b.Jobs(ns).Create(ctx, job, opts)
		e = err
		if err == nil {
			result.UID = string(v.UID)
		} else if dry == nil && pvc != nil {
			return kube.E(409, "The fresh claim was retained. Check Jobs and storage before retrying with another name.")
		}
	}
	if e != nil {
		return workErr(e)
	}
	output(w, 202, result)
	return nil
}

func listRecovery(w http.ResponseWriter, r *http.Request, c *kube.Clients, ns string) error {
	ctx := r.Context()
	b, e := c.BatchV1()
	if e != nil {
		return e
	}
	k, e := c.CoreV1()
	if e != nil {
		return e
	}
	opts := meta.ListOptions{LabelSelector: taskLabel + "=v1", Limit: 100}
	crons, e := b.CronJobs(ns).List(ctx, opts)
	if e != nil {
		return workErr(e)
	}
	jobs, e := b.Jobs(ns).List(ctx, opts)
	if e != nil {
		return workErr(e)
	}
	pods, e := k.Pods(ns).List(ctx, opts)
	if e != nil {
		return workErr(e)
	}
	if crons.Continue != "" || jobs.Continue != "" || pods.Continue != "" {
		return kube.E(409, "More than 100 recent recovery objects. Check Jobs and CronJobs.")
	}
	receipts := map[types.UID]string{}
	for i := range pods.Items {
		pod := &pods.Items[i]
		ref := meta.GetControllerOf(pod)
		if ref == nil || ref.Kind != "Job" || pod.Status.Phase != core.PodSucceeded {
			continue
		}
		for _, cs := range pod.Status.ContainerStatuses {
			if cs.Name == "recovery" && cs.State.Terminated != nil && cs.State.Terminated.ExitCode == 0 {
				receipts[ref.UID] = cs.State.Terminated.Message
			}
		}
	}
	out := client.ManagedList{CanCreate: true, Items: []client.ManagedItem{}}
	add := func(m meta.ObjectMeta, status string, cron bool) {
		var p marketRecoveryPlan
		if json.Unmarshal([]byte(m.Annotations[planLabel]), &p) != nil || !kube.Label(p.Source) || !strings.HasPrefix(p.Source, "desk-repo-") || !slices.Contains([]string{"backup", "restore", "schedule", "catalog", "initialize"}, p.Action) {
			return
		}
		row := client.ManagedItem{Name: m.Name, UID: string(m.UID), ResourceVersion: m.ResourceVersion, CreatedAt: m.CreationTimestamp.UTC().Format(time.RFC3339), Source: p.Source, Owner: p.Release, Status: status, Detail: p.Action, Actions: []string{}, Data: map[string]string{}}
		if cron {
			if !ownedSchedule(m) {
				return
			}
			row.Actions = []string{"stop"}
			row.Data["schedule"] = p.Schedule
		} else if status == "Complete" {
			msg := strings.TrimSpace(receipts[m.UID])
			switch p.Action {
			case "catalog":
				var records []struct{ ID, Time, Profile string }
				if json.Unmarshal([]byte(msg), &records) != nil {
					row.Status = "Receipt unavailable"
					break
				}
				for _, v := range records {
					if _, e := time.Parse(time.RFC3339Nano, v.Time); e == nil && snapshotID.MatchString(v.ID) && recoveryProfile(v.Profile) {
						row.History = append(row.History, v.ID+"|"+v.Time+"|"+v.Profile)
					}
				}
			case "backup", "schedule", "restore":
				if !snapshotID.MatchString(msg) || !recoveryProfile(p.Profile) {
					row.Status = "Receipt unavailable"
					break
				}
				row.Data["snapshot"] = msg
				row.Data["profile"] = p.Profile
				if p.Action == "restore" {
					if strings.Split(p.Profile, ":")[3] != "0" && !kube.Name(p.Claim) {
						return
					}
					row.Data["claim"] = p.Claim
				}
				row.Status = "Verified"
			}
		}
		out.Items = append(out.Items, row)
	}
	for _, v := range crons.Items {
		add(v.ObjectMeta, "Scheduled", true)
	}
	for _, v := range jobs.Items {
		status := "Pending"
		if v.Status.Active > 0 {
			status = "Running"
		}
		for _, cond := range v.Status.Conditions {
			if cond.Status == core.ConditionTrue && (cond.Type == batch.JobComplete || cond.Type == batch.JobFailed) {
				status = string(cond.Type)
			}
		}
		add(v.ObjectMeta, status, false)
	}
	slices.SortFunc(out.Items, func(a, b client.ManagedItem) int { return strings.Compare(b.CreatedAt, a.CreatedAt) })
	output(w, 200, out)
	return nil
}
