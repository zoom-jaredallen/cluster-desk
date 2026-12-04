package storage

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"

	"clusterdesk.local/clusterdesk/internal/kube"
	corev1 "k8s.io/api/core/v1"
	cdicore "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

type Toleration struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Effect   string `json:"effect"`
	Operator string `json:"operator"`
}
type Placement struct {
	Node            string       `json:"node"`
	ExpectedNodeUID string       `json:"expectedNodeUID"`
	Architecture    string       `json:"architecture"`
	Tolerations     []Toleration `json:"tolerations"`
}
type BindRequest struct {
	ExpectedDiskUID string    `json:"expectedDiskUID"`
	Placement       Placement `json:"placement"`
}
type Binding struct {
	Job   string `json:"job"`
	State string `json:"state"`
}

// ReviewNode uses named reads so a caller can review a permitted host even
// when cluster-wide node listing is unavailable.
func ReviewNode(ctx context.Context, c *http.Client, base, name string) (Placement, error) {
	return reviewNode(ctx, c, base, name, true)
}

// ReviewWorkloadNode does not require virtualization on a container host.
func ReviewWorkloadNode(ctx context.Context, c *http.Client, base, name string) (Placement, error) {
	return reviewNode(ctx, c, base, name, false)
}
func reviewNode(ctx context.Context, c *http.Client, base, name string, guest bool) (Placement, error) {
	if !kube.Name(name) {
		return Placement{}, kube.E(400, "Choose a valid node name")
	}
	var node struct {
		Metadata struct {
			Name, UID, DeletionTimestamp string
			Labels                       map[string]string
		}
		Spec struct {
			Unschedulable bool
			Taints        []struct{ Key, Value, Effect string }
		}
		Status struct {
			NodeInfo   struct{ Architecture, OperatingSystem string }
			Conditions []struct{ Type, Status string }
		}
	}
	if err := kube.JSON(ctx, c, "GET", base+"/api/v1/nodes/"+name, "", nil, &node); err != nil {
		return Placement{}, err
	}
	arch := node.Status.NodeInfo.Architecture
	ready := false
	for _, condition := range node.Status.Conditions {
		if condition.Type == "Ready" {
			ready = condition.Status == "True"
		}
	}
	if node.Metadata.Name != name || node.Metadata.UID == "" || node.Metadata.DeletionTimestamp != "" || node.Spec.Unschedulable || !ready {
		return Placement{}, kube.E(409, "Select a ready, schedulable node")
	}
	if node.Status.NodeInfo.OperatingSystem != "linux" || (arch != "amd64" && arch != "arm64") || node.Metadata.Labels[corev1.LabelArchStable] != arch {
		return Placement{}, kube.E(409, "Choose a Linux ARM64 or AMD64 node with a matching architecture label")
	}
	if guest && node.Metadata.Labels["kubevirt.io/schedulable"] != "true" {
		return Placement{}, kube.E(409, "KubeVirt must mark the selected node schedulable")
	}
	if guest && arch == "arm64" && DedicatedARM() && node.Metadata.Labels["kubevirt.io/cpumanager"] != "true" {
		return Placement{}, kube.E(409, "Choose an ARM64 node with KubeVirt CPU Manager enabled.")
	}
	p := Placement{Node: name, ExpectedNodeUID: node.Metadata.UID, Architecture: arch, Tolerations: []Toleration{}}
	for _, taint := range node.Spec.Taints {
		switch taint.Effect {
		case "NoExecute":
			return Placement{}, kube.E(409, "Choose a node without NoExecute taints")
		case "NoSchedule":
			if taint.Key == "" {
				return Placement{}, kube.E(409, "Node taint has no key")
			}
			p.Tolerations = append(p.Tolerations, Toleration{Key: taint.Key, Value: taint.Value, Effect: "NoSchedule", Operator: "Equal"})
		}
	}
	sort.Slice(p.Tolerations, func(i, j int) bool { return p.Tolerations[i].Key < p.Tolerations[j].Key })
	return p, nil
}

func (p Placement) verify(ctx context.Context, c *http.Client, base string) error {
	return p.verifyNode(ctx, c, base, true)
}
func (p Placement) WorkloadScheduling(ctx context.Context, c *http.Client, base string) (*corev1.Affinity, []corev1.Toleration, error) {
	if err := p.verifyNode(ctx, c, base, false); err != nil {
		return nil, nil, err
	}
	return p.affinity(), p.tolerations(), nil
}
func (p Placement) verifyNode(ctx context.Context, c *http.Client, base string, guest bool) error {
	if p.ExpectedNodeUID == "" || p.Tolerations == nil {
		return kube.E(400, "Review the node identity and all tolerations")
	}
	live, err := reviewNode(ctx, c, base, p.Node, guest)
	if err != nil {
		return err
	}
	if live.ExpectedNodeUID != p.ExpectedNodeUID || live.Architecture != p.Architecture || !slices.Equal(live.Tolerations, p.Tolerations) {
		return kube.E(409, "Node identity, architecture or taints changed. Review placement again.")
	}
	return nil
}

// Use affinity for both binding Jobs and guests so the scheduler still checks volume topology.
func (p Placement) affinity() *corev1.Affinity {
	field := corev1.NodeSelectorRequirement{Key: "metadata.name", Operator: corev1.NodeSelectorOpIn, Values: []string{p.Node}}
	return &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{
		RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
			NodeSelectorTerms: []corev1.NodeSelectorTerm{{MatchFields: []corev1.NodeSelectorRequirement{field}}},
		},
	}}
}

func (p Placement) tolerations() []corev1.Toleration {
	out := make([]corev1.Toleration, len(p.Tolerations))
	for i, t := range p.Tolerations {
		out[i] = corev1.Toleration{Key: t.Key, Value: t.Value, Effect: corev1.TaintEffect(t.Effect), Operator: corev1.TolerationOperator(t.Operator)}
	}
	return out
}

type ownerRef struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	UID        string `json:"uid"`
	Controller bool   `json:"controller,omitempty"`
}
type bindingMetadata struct {
	UID, DeletionTimestamp string
	OwnerReferences        []ownerRef
	Annotations            map[string]string
}
type bindingJob struct {
	Metadata bindingMetadata
	Status   struct {
		Conditions []struct{ Type, Status string }
	}
}

const bindingImage = "busybox:1.36.1@sha256:73aaf090f3d85aa34ee199857f03fa3a95c8ede2ffd4cc2cdb5b94e566b11662"
const bindingKey = "clusterdesk.local/binding"

func bindingSpec(ns, job, claim, identity, mode string, owner ownerRef, p Placement) object {
	container := object{
		"name": "bind", "image": bindingImage, "command": []string{"/bin/true"},
		"securityContext": object{"allowPrivilegeEscalation": false, "readOnlyRootFilesystem": true, "capabilities": object{"drop": []string{"ALL"}}},
		"resources":       object{"requests": object{"cpu": "1m", "memory": "4Mi"}, "limits": object{"cpu": "100m", "memory": "16Mi"}},
	}
	if mode == "Block" {
		container["volumeDevices"] = []object{{"name": "target", "devicePath": "/dev/target"}}
	} else {
		container["volumeMounts"] = []object{{"name": "target", "mountPath": "/data", "readOnly": true}}
	}
	pod := object{
		"affinity":      p.affinity(),
		"nodeSelector":  map[string]string{corev1.LabelArchStable: p.Architecture},
		"tolerations":   p.tolerations(),
		"restartPolicy": "Never", "automountServiceAccountToken": false, "enableServiceLinks": false,
		"securityContext": object{"runAsNonRoot": true, "runAsUser": 65532, "runAsGroup": 65532, "seccompProfile": object{"type": "RuntimeDefault"}},
		"containers":      []object{container}, "volumes": []object{{"name": "target", "persistentVolumeClaim": object{"claimName": claim, "readOnly": true}}},
	}
	return object{"apiVersion": "batch/v1", "kind": "Job",
		"metadata": object{"name": job, "namespace": ns, "ownerReferences": []ownerRef{owner}, "annotations": object{bindingKey: identity}},
		"spec":     object{"activeDeadlineSeconds": 180, "backoffLimit": 0, "ttlSecondsAfterFinished": 300, "template": object{"spec": pod}},
	}
}
func hasCode(err error, code int) bool {
	var e *kube.Error
	return errors.As(err, &e) && e.Code == code
}
func existingBinding(ctx context.Context, c *http.Client, url, name, identity string, owner ownerRef) (Binding, error) {
	var job bindingJob
	if err := kube.JSON(ctx, c, "GET", url+"/"+name, "", nil, &job); err != nil {
		return Binding{}, err
	}
	if job.Metadata.DeletionTimestamp != "" || job.Metadata.Annotations[bindingKey] != identity || !slices.Contains(job.Metadata.OwnerReferences, owner) {
		return Binding{}, kube.E(409, "A different binding Job exists for this disk. Inspect it before retrying.")
	}
	result := Binding{Job: name, State: "Pending"}
	for _, condition := range job.Status.Conditions {
		if condition.Status != "True" {
			continue
		}
		switch condition.Type {
		case "Failed":
			return Binding{}, kube.E(409, "Binding Job failed. Inspect its events and retry after cleanup.")
		case "Complete":
			result.State = "Complete"
		}
	}
	return result, nil
}

func BindUpload(ctx context.Context, c *http.Client, base, ns, name string, in BindRequest) (Binding, error) {
	if in.ExpectedDiskUID == "" {
		return Binding{}, kube.E(400, "Expected disk UID is required")
	}
	dv, err := get(ctx, c, base, ns, name)
	if err != nil {
		return Binding{}, err
	}
	if dv.DeletionTimestamp != nil {
		return Binding{}, kube.E(409, "The upload is being deleted")
	}
	if string(dv.UID) != in.ExpectedDiskUID {
		return Binding{}, kube.E(409, "The disk was replaced. Review it again.")
	}
	src := dv.Spec.Source
	upload := src != nil && src.Upload != nil && validFormat(dv.Annotations["clusterdesk.local/format"])
	image := src != nil && dv.Annotations["clusterdesk.local/image"] == "true" && (src.HTTP != nil || src.Registry != nil || src.PVC != nil)
	if !upload && !image {
		return Binding{}, kube.E(409, "Choose a Cluster Desk upload, import or copy")
	}
	if err := in.Placement.verify(ctx, c, base); err != nil {
		return Binding{}, err
	}
	claim := dv.Status.ClaimName
	if claim == "" {
		claim = name
	}
	if !kube.Name(claim) {
		return Binding{}, kube.E(409, "Invalid upload claim name")
	}
	var pvc struct {
		Metadata bindingMetadata
		Spec     struct{ VolumeMode, VolumeName string }
		Status   struct{ Phase string }
	}
	if err := kube.JSON(ctx, c, "GET", base+"/api/v1/namespaces/"+ns+"/persistentvolumeclaims/"+claim, "", nil, &pvc); err != nil {
		return Binding{}, err
	}
	owner := ownerRef{APIVersion: "cdi.kubevirt.io/v1beta1", Kind: "DataVolume", Name: name, UID: string(dv.UID), Controller: true}
	if pvc.Metadata.UID == "" || pvc.Metadata.DeletionTimestamp != "" || !slices.Contains(pvc.Metadata.OwnerReferences, owner) || (pvc.Spec.VolumeMode != "Filesystem" && pvc.Spec.VolumeMode != "Block") {
		return Binding{}, kube.E(409, "Choose a filesystem or block claim controlled by this DataVolume")
	}
	if selected := pvc.Metadata.Annotations["volume.kubernetes.io/selected-node"]; selected != "" && selected != in.Placement.Node {
		return Binding{}, kube.E(409, "The claim already selected a different node")
	}
	owner.Controller = false
	digest := sha256.Sum256([]byte(dv.UID))
	job := fmt.Sprintf("clusterdesk-bind-%x", digest[:16])
	raw, _ := json.Marshal(in)
	identity := fmt.Sprintf("%x", sha256.Sum256(append(raw, pvc.Metadata.UID...)))
	url := base + "/apis/batch/v1/namespaces/" + ns + "/jobs"
	existing, err := existingBinding(ctx, c, url, job, identity, owner)
	if !hasCode(err, 404) {
		return existing, err
	}
	if (dv.Status.Phase != cdicore.WaitForFirstConsumer && dv.Status.Phase != cdicore.Pending) || pvc.Status.Phase != "Pending" || pvc.Spec.VolumeName != "" {
		return Binding{}, kube.E(409, "Only a pending DataVolume with an unbound claim can request a first consumer")
	}
	body := bindingSpec(ns, job, claim, identity, pvc.Spec.VolumeMode, owner, in.Placement)
	err = kube.JSON(ctx, c, "POST", url, "application/json", body, nil)
	if hasCode(err, 409) {
		return existingBinding(ctx, c, url, job, identity, owner)
	}
	if err != nil {
		return Binding{}, err
	}
	return Binding{Job: job, State: "Pending"}, nil
}

// ReviewedScheduling returns only the affinity and exact tolerations that
// still match the operator's node review at submission time.
func (p Placement) ReviewedScheduling(ctx context.Context, c *http.Client, base, architecture string) (*corev1.Affinity, []corev1.Toleration, error) {
	if p.Architecture != architecture {
		return nil, nil, kube.E(409, "The selected node must match the guest architecture")
	}
	if err := p.verify(ctx, c, base); err != nil {
		return nil, nil, err
	}
	return p.affinity(), p.tolerations(), nil
}
