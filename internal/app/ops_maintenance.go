package app

import (
	"crypto/hmac"
	"encoding/json"
	"maps"
	"net/http"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Cordon is a scheduling switch. It never implies that an eviction or a
// drain would succeed. The apiserver checks the reviewed revision atomically.
func (s *Server) nodeScheduling(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	var in client.NodeSchedulingChange
	if err := decodeLimit(w, r, &in, 4096); err != nil {
		return err
	}
	if len(validation.IsDNS1123Subdomain(in.Name)) != 0 || in.TargetUid == "" || len(in.TargetUid) > 128 || (in.Operation != "cordon" && in.Operation != "uncordon") {
		return kube.E(400, "Select a node and a scheduling action.")
	}
	created(w, in.Name)
	if rec, ok := w.(*activityWriter); ok {
		rec.operation = in.Operation
		rec.action = "review"
		if in.Confirm != nil {
			rec.action = "apply"
		}
	}
	stale := kube.E(409, "The node or review changed. Refresh the node and review again.")
	now := time.Now()
	expires := int(now.Add(5 * time.Minute).Unix())
	confirm := in.Confirm
	in.Confirm = nil
	if confirm != nil {
		if confirm.Name != in.Name || confirm.Expires <= int(now.Unix()) || confirm.Expires > expires {
			return stale
		}
		expires = confirm.Expires
	}
	api, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if err != nil {
		return kube.E(502, "Could not open the Kubernetes node API.")
	}
	nodes := api.Nodes()
	node, err := nodes.Get(r.Context(), in.Name, meta.GetOptions{})
	if err != nil {
		return storageError(err, "Could not read the selected node. Check access and refresh.")
	}
	if node.Annotations[evacuationCordonAnnotation] != "" {
		return kube.E(409, "This node belongs to an evacuation. Review the existing run before returning it to service.")
	}
	cordon := in.Operation == "cordon"
	if node.Name != in.Name || string(node.UID) != in.TargetUid || node.ResourceVersion == "" || node.Spec.Unschedulable == cordon {
		return stale
	}
	if externallyManaged(node.ObjectMeta) || len(node.OwnerReferences) > 0 {
		return kube.E(409, "This node is protected, terminating or managed externally. Check its owner.")
	}
	token := signReview([]any{"node-scheduling/v1", s.Cluster.Base, s.principal(r).actor, in, node.ResourceVersion, expires})
	if confirm != nil && !hmac.Equal([]byte(confirm.Token), []byte(token)) {
		return stale
	}
	patch, _ := json.Marshal(map[string]any{"metadata": map[string]any{"uid": node.UID, "resourceVersion": node.ResourceVersion}, "spec": map[string]bool{"unschedulable": cordon}})
	desired := node.Spec.DeepCopy()
	desired.Unschedulable = cordon
	submit := func(dry bool) error {
		opts := meta.PatchOptions{FieldManager: "cluster-desk-maintenance"}
		if dry {
			opts.DryRun = []string{meta.DryRunAll}
		}
		got, err := nodes.Patch(r.Context(), in.Name, types.MergePatchType, patch, opts)
		if err != nil {
			return storageError(err, "Kubernetes did not confirm the scheduling change. Refresh the node and check permissions and admission policy.")
		}
		if got.Name != node.Name || got.UID != node.UID || !equality.Semantic.DeepEqual(got.Spec, *desired) || !maps.Equal(got.Labels, node.Labels) || !maps.Equal(got.Annotations, node.Annotations) || !equality.Semantic.DeepEqual(got.OwnerReferences, node.OwnerReferences) || !equality.Semantic.DeepEqual(got.Finalizers, node.Finalizers) || externallyManaged(got.ObjectMeta) {
			return kube.E(409, "The returned node differs from the requested change. Refresh and inspect the live node before trying again.")
		}
		return nil
	}
	if err := submit(true); err != nil {
		return err
	}
	result := client.NodeSchedulingResult{Name: node.Name, Operation: in.Operation, Impact: nodeImpact(node, cordon)}
	if confirm == nil {
		result.State = "review"
		result.Token = token
		result.Expires = &expires
		output(w, 200, result)
		return nil
	}
	if int(time.Now().Unix()) >= expires {
		return stale
	}
	if err := submit(false); err != nil {
		return err
	}
	result.State = "accepted"
	output(w, 202, result)
	return nil
}

func nodeImpact(n *core.Node, cordon bool) string {
	text := "The scheduler can place new pods on this node if readiness, taints and placement rules allow. Existing pods stay in place."
	if cordon {
		text = "Ordinary new placements stop across all namespaces. Existing pods stay in place. DaemonSets, directly assigned pods and pods with matching tolerations may still run. Check spare capacity before proceeding."
	}
	if _, ok := n.Labels["node-role.kubernetes.io/control-plane"]; ok {
		text += " This node also runs the control plane."
	}
	return text
}
