package app

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
)

const protectionGuardImage = "docker.io/curlimages/curl@sha256:7e4453d5b75226300a567e6b7b865d8c0da503d1550bbf5cd57849d69c8d9d4c"

// Capture metadata using the projected token only here. The fixed API host,
// HTTPS CA, and no redirect policy keep the token separate from the repository.
const protectionGuardScript = `set -eu
umask 077
n=0
printf '%s\n' "$IDENTITIES" | while IFS='|' read -r path uid version; do
  n=$((n+1))
  curl -fsS --proto '=https' --connect-timeout 5 --max-time 12 --max-filesize 131072 --cacert /identity/ca.crt \
    -H "Authorization: Bearer $(cat /identity/token)" \
    -H 'Accept: application/json;as=PartialObjectMetadata;g=meta.k8s.io;v=v1' \
    "https://kubernetes.default.svc$path" > "/observed/$n"
done`

// The portable manifest holds approved configuration and identity, and the
// restic tree ID binds the snapshot's paths and content hashes to the receipt.
// Restic verifies each restored file against that tree before the app can run.
const protectionWorkerScript = `set -eu
umask 077
export HOME=/tmp GOMAXPROCS=2 GOMEMLIMIT=240MiB
stage=identity
trap 'echo "Protection worker failed during $stage" >&2' EXIT
n=0
printf '%s\n' "$IDENTITIES" | while IFS='|' read -r path uid version; do
  n=$((n+1))
  jq -e --arg uid "$uid" --arg version "$version" --arg ns "$NAMESPACE" '
    .kind == "PartialObjectMetadata" and .apiVersion == "meta.k8s.io/v1" and
    .metadata.namespace == $ns and .metadata.uid == $uid and (.metadata.deletionTimestamp == null) and
    ($version == "" or ($version|startswith("g:")) and ((.metadata.generation|tostring) == ($version[2:])) or .metadata.resourceVersion == $version)
  ' "/observed/$n" >/dev/null 2>&1
done
stage=repository
export RESTIC_PASSWORD_FILE=/repo/RESTIC_PASSWORD
export AWS_ACCESS_KEY_ID="$(cat /repo/AWS_ACCESS_KEY_ID)"
export AWS_SECRET_ACCESS_KEY="$(cat /repo/AWS_SECRET_ACCESS_KEY)"
export RESTIC_REPOSITORY="$(cat /repo/RESTIC_REPOSITORY)"
case "$RESTIC_REPOSITORY" in s3:https://*/*) ;; *) exit 1;; esac
if [ -s /repo/ca.crt ]; then export RESTIC_CACERT=/repo/ca.crt; fi
worker() { restic --no-cache "$@" 2>/dev/null; }
cd /tmp
mkdir -p plan
printf '%s' "$MANIFEST" >plan/workload.json
case "$ACTION" in
backup)
  stage=backup
  set -- plan
  if [ "$STATEFUL" = yes ]; then set -- "$@" /data; fi
  worker backup --host "$SOURCE" --tag clusterdesk-workload-v1 --tag "point-$POINT" --json "$@" >/tmp/report
  snapshot=$(jq -er 'select(.message_type=="summary")|.snapshot_id' /tmp/report)
  ;;
verify)
  stage=manifest
  snapshot="$SNAPSHOT"
  worker dump "$snapshot" /plan/workload.json >/tmp/archived
  cmp plan/workload.json /tmp/archived
  ;;
*) exit 1;;
esac
stage=integrity
case "$snapshot" in ''|*[!a-f0-9]*) exit 1;; esac
test "${#snapshot}" = 64
tree=$(worker cat snapshot "$snapshot" | jq -er '.tree')
case "$tree" in ''|*[!a-f0-9]*) exit 1;; esac
test "${#tree}" = 64
if [ "$ACTION" = verify ]; then
  test "$tree" = "$TREE"
  if [ "$STATEFUL" = yes ]; then
    test -z "$(find /restore -mindepth 1 -maxdepth 1 ! -name lost+found -print -quit)"
    worker restore "$snapshot:/data" --target /restore --verify --overwrite never >/dev/null
  fi
fi
jq -nc --arg id "$snapshot" --arg tree "$tree" '{snapshot:$id,tree:$tree}' >/receipt
trap - EXIT
`

type protectionBytes struct {
	Snapshot string `json:"snapshot"`
	Tree     string `json:"tree"`
}

func (p protectionBytes) valid() bool {
	return snapshotID.MatchString(p.Snapshot) && snapshotID.MatchString(p.Tree)
}

func (rec protectionRecord) resourceName() string {
	return "desk-protect-" + setupDigest(rec.Scope.NamespaceUID + "/" + rec.Manifest.Workload.UID)[:16]
}
func (rec protectionRecord) jobName() string { return "desk-protect-" + rec.Request.RequestID }

func (rec protectionRecord) objectMeta(ns, name string) meta.ObjectMeta {
	return meta.ObjectMeta{Namespace: ns, Name: name, Labels: map[string]string{protectionLabel: rec.resourceName()}, Annotations: map[string]string{protectionMarker: rec.ReviewID}}
}

func (rec protectionRecord) owns(o meta.Object, ns, name string) bool {
	return rolloutIdentity(o, ns, name) && o.GetDeletionTimestamp() == nil && o.GetLabels()[protectionLabel] == rec.resourceName() && o.GetAnnotations()[protectionMarker] == rec.ReviewID &&
		slices.ContainsFunc(o.GetManagedFields(), func(f meta.ManagedFieldsEntry) bool { return f.Manager == protectionManager })
}

func (rec protectionRecord) workerIdentities(ns, action string) string {
	lines := []string{}
	add := func(path, uid, version string) { lines = append(lines, path+"|"+uid+"|"+version) }
	root := "/api/v1/namespaces/" + ns + "/"
	add(root+"secrets/"+rec.Repository.Name, rec.Repository.UID, rec.Repository.Version)
	if action == "backup" {
		add("/apis/apps/v1/namespaces/"+ns+"/deployments/"+rec.Manifest.Workload.Name, rec.Manifest.Workload.UID, "g:"+strconv.FormatInt(rec.SourceGeneration, 10))
		if c := rec.Manifest.Claim; c != nil {
			add(root+"persistentvolumeclaims/"+c.Name, c.UID, c.Version)
		}
		for _, r := range rec.ConfigRefs {
			add(root+"configmaps/"+r.Name, r.UID, r.Version)
		}
	} else if c := rec.Manifest.Claim; c != nil {
		add(root+"persistentvolumeclaims/"+rec.claimName(), rec.ClaimUID, "")
	}
	return strings.Join(lines, "\n")
}

func (rec protectionRecord) job(action string) *batch.Job {
	ns, name := rec.Scope.Namespace, rec.jobName()
	if action == "verify" {
		ns = rec.Request.DestinationNamespace
	}
	identity := rec.workerIdentities(ns, action)
	guard := core.Container{Name: "check-identity", Image: protectionGuardImage, ImagePullPolicy: core.PullIfNotPresent, Command: []string{"/bin/sh", "-c", protectionGuardScript},
		Env: []core.EnvVar{{Name: "IDENTITIES", Value: identity}}, SecurityContext: protectionSecurity(false),
		VolumeMounts: []core.VolumeMount{{Name: "identity", MountPath: "/identity", ReadOnly: true}, {Name: "observed", MountPath: "/observed"}},
	}
	guard.SecurityContext.RunAsUser = ptr.To(int64(0))
	guard.SecurityContext.ReadOnlyRootFilesystem = ptr.To(true)
	manifest, _ := json.Marshal(rec.Manifest)
	volumes := []core.Volume{
		{Name: "identity", VolumeSource: core.VolumeSource{Projected: &core.ProjectedVolumeSource{Sources: []core.VolumeProjection{
			{ServiceAccountToken: &core.ServiceAccountTokenProjection{Path: "token", ExpirationSeconds: ptr.To(int64(600))}},
			{ConfigMap: &core.ConfigMapProjection{LocalObjectReference: core.LocalObjectReference{Name: "kube-root-ca.crt"}, Items: []core.KeyToPath{{Key: "ca.crt", Path: "ca.crt"}}}},
		}}}},
		{Name: "observed", VolumeSource: core.VolumeSource{EmptyDir: &core.EmptyDirVolumeSource{SizeLimit: ptr.To(resource.MustParse("4Mi"))}}},
		{Name: "repo", VolumeSource: core.VolumeSource{Secret: &core.SecretVolumeSource{SecretName: rec.Repository.Name, DefaultMode: ptr.To(int32(0400))}}},
		{Name: "scratch", VolumeSource: core.VolumeSource{EmptyDir: &core.EmptyDirVolumeSource{SizeLimit: ptr.To(resource.MustParse("128Mi"))}}},
	}
	mounts := []core.VolumeMount{{Name: "repo", MountPath: "/repo", ReadOnly: true}, {Name: "scratch", MountPath: "/tmp"}, {Name: "observed", MountPath: "/observed", ReadOnly: true}}
	stateful := "no"
	if c := rec.Manifest.Claim; c != nil {
		claim, path := c.Name, "/data"
		if action == "verify" {
			claim, path = rec.claimName(), "/restore"
		}
		volumes = append(volumes, core.Volume{Name: "content", VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: claim, ReadOnly: action == "backup"}}})
		mounts = append(mounts, core.VolumeMount{Name: "content", MountPath: path, ReadOnly: action == "backup"})
		stateful = "yes"
	}
	worker := core.Container{Name: "protection", Image: backupImage, ImagePullPolicy: core.PullIfNotPresent, Command: []string{"/bin/sh", "-c", protectionWorkerScript}, TerminationMessagePath: "/receipt", TerminationMessagePolicy: core.TerminationMessageReadFile,
		Env:          []core.EnvVar{{Name: "ACTION", Value: action}, {Name: "SOURCE", Value: rec.Manifest.Workload.Name}, {Name: "SNAPSHOT", Value: rec.Bytes.Snapshot}, {Name: "TREE", Value: rec.Bytes.Tree}, {Name: "STATEFUL", Value: stateful}, {Name: "MANIFEST", Value: string(manifest)}, {Name: "NAMESPACE", Value: ns}, {Name: "IDENTITIES", Value: identity}, {Name: "POINT", Value: rec.Request.RequestID}},
		VolumeMounts: mounts, SecurityContext: protectionSecurity(true),
		Resources: core.ResourceRequirements{Requests: core.ResourceList{core.ResourceCPU: resource.MustParse("50m"), core.ResourceMemory: resource.MustParse("64Mi")}, Limits: core.ResourceList{core.ResourceCPU: resource.MustParse("1"), core.ResourceMemory: resource.MustParse("384Mi")}},
	}
	guard.Resources = core.ResourceRequirements{Requests: core.ResourceList{core.ResourceCPU: resource.MustParse("10m"), core.ResourceMemory: resource.MustParse("16Mi")}, Limits: core.ResourceList{core.ResourceCPU: resource.MustParse("100m"), core.ResourceMemory: resource.MustParse("32Mi")}}
	m := rec.objectMeta(ns, name)
	return &batch.Job{ObjectMeta: m, Spec: batch.JobSpec{BackoffLimit: ptr.To(int32(0)), ActiveDeadlineSeconds: ptr.To(int64(7200)), TTLSecondsAfterFinished: ptr.To(int32(86400)),
		Template: core.PodTemplateSpec{ObjectMeta: meta.ObjectMeta{Labels: m.Labels, Annotations: m.Annotations}, Spec: core.PodSpec{
			ServiceAccountName: protectionReader, AutomountServiceAccountToken: ptr.To(false), EnableServiceLinks: ptr.To(false), RestartPolicy: core.RestartPolicyNever, InitContainers: []core.Container{guard}, Containers: []core.Container{worker}, Volumes: volumes,
		}},
	}}
}

func (rec protectionRecord) cron() *batch.CronJob {
	job := rec.job("backup")
	job.Spec.TTLSecondsAfterFinished = nil
	return &batch.CronJob{ObjectMeta: rec.objectMeta(rec.Scope.Namespace, rec.resourceName()), Spec: batch.CronJobSpec{
		Schedule: rec.Request.Schedule, TimeZone: ptr.To("Etc/UTC"), ConcurrencyPolicy: batch.ForbidConcurrent, StartingDeadlineSeconds: ptr.To(int64(600)), Suspend: ptr.To(false), SuccessfulJobsHistoryLimit: ptr.To(int32(4)), FailedJobsHistoryLimit: ptr.To(int32(2)),
		JobTemplate: batch.JobTemplateSpec{ObjectMeta: meta.ObjectMeta{Labels: job.Labels, Annotations: job.Annotations}, Spec: job.Spec},
	}}
}

func (rec protectionRecord) createWorker(ctx context.Context, k *kube.Clients, action string, dry bool) error {
	job := rec.job(action)
	c, err := k.CoreV1()
	if err != nil {
		return err
	}
	service, err := c.ServiceAccounts(job.Namespace).Get(ctx, protectionReader, meta.GetOptions{})
	if err != nil {
		return protectionAPIError(err, "Protection reader ServiceAccount")
	}
	if !rolloutIdentity(service, job.Namespace, protectionReader) || service.DeletionTimestamp != nil {
		return kube.E(409, "The protection reader identity is unavailable.")
	}
	b, err := k.BatchV1()
	if err != nil {
		return err
	}
	api := b.Jobs(job.Namespace)
	got, err := protectionCreate(job, rec, dry, func() (*batch.Job, error) { return api.Get(ctx, job.Name, meta.GetOptions{}) }, func(v *batch.Job, o meta.CreateOptions) (*batch.Job, error) { return api.Create(ctx, v, o) })
	if err != nil {
		return err
	}
	if !sameProtectionWorker(job.Spec.Template.Spec, got.Spec.Template.Spec) {
		return kube.E(409, "Job admission changed the reviewed worker profile.")
	}
	return nil
}

func sameProtectionWorker(a, b core.PodSpec) bool {
	if a.ServiceAccountName != b.ServiceAccountName || ptr.Deref(b.AutomountServiceAccountToken, true) || b.HostIPC || b.HostPID || b.HostNetwork ||
		b.NodeName != "" || b.RuntimeClassName != nil || len(b.EphemeralContainers) > 0 || len(a.Containers) != len(b.Containers) ||
		len(a.InitContainers) != len(b.InitContainers) || len(a.Volumes) != len(b.Volumes) {
		return false
	}
	for set, vs := range [][]core.Container{b.Containers, b.InitContainers} {
		want := [][]core.Container{a.Containers, a.InitContainers}[set]
		for i, v := range vs {
			x := want[i]
			if v.Name != x.Name || v.Image != x.Image || !slices.Equal(v.Command, x.Command) || len(v.Args) > 0 || len(v.EnvFrom) > 0 || setupDigest(v.Env) != setupDigest(x.Env) ||
				setupDigest(v.SecurityContext) != setupDigest(x.SecurityContext) || len(v.VolumeMounts) != len(x.VolumeMounts) {
				return false
			}
			for j, m := range v.VolumeMounts {
				if m.Name != x.VolumeMounts[j].Name || m.MountPath != x.VolumeMounts[j].MountPath || m.ReadOnly != x.VolumeMounts[j].ReadOnly || m.SubPath != "" || m.SubPathExpr != "" {
					return false
				}
			}
		}
	}
	for i, v := range b.Volumes {
		x := a.Volumes[i]
		if v.Name != x.Name || v.HostPath != nil || v.NFS != nil || v.CSI != nil || v.Secret != nil && (x.Secret == nil || x.Secret.SecretName != v.Secret.SecretName) ||
			v.PersistentVolumeClaim != nil && (x.PersistentVolumeClaim == nil || *v.PersistentVolumeClaim != *x.PersistentVolumeClaim) ||
			v.Projected != nil && (x.Projected == nil || setupDigest(v.Projected.Sources) != setupDigest(x.Projected.Sources)) {
			return false
		}
	}
	return true
}
