package app

import (
	"context"
	"encoding/json"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
)

// A reference can name another namespace. Checking just the local VM list
// would miss a running pod, a stopped guest or an idle controller elsewhere.
type bridgeConsumer struct {
	Metadata struct {
		Namespace   string
		Annotations map[string]string
	}
	Spec *struct {
		Networks                                      []struct{ Multus *struct{ NetworkName string } }
		Template, JobTemplate, VirtualMachineTemplate *bridgeConsumer
	}
}

func referencesNetwork(value, local, ns, name string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	type ref struct{ Name, Namespace string }
	var refs []ref
	switch value[0] {
	case '[':
		if json.Unmarshal([]byte(value), &refs) != nil {
			return true
		}
	case '{':
		var item ref
		if json.Unmarshal([]byte(value), &item) != nil {
			return true
		}
		refs = []ref{item}
	default:
		for _, v := range strings.Split(value, ",") {
			refs = append(refs, ref{Name: v})
		}
	}
	for _, r := range refs {
		scope := r.Namespace
		key, _, _ := strings.Cut(strings.TrimSpace(r.Name), "@")
		if n, k, ok := strings.Cut(key, "/"); ok {
			if scope != "" && scope != n {
				return true
			}
			scope, key = n, k
		}
		if scope == "" {
			scope = local
		}
		if !kube.Label(scope) || !kube.Name(key) || scope == ns && key == name {
			return true
		}
	}
	return false
}
func (o *bridgeConsumer) blocks(local, ns, name string, depth int) bool {
	if o == nil || o.Spec == nil {
		return true
	}
	for _, key := range []string{"k8s.v1.cni.cncf.io/networks", "k8s.v1.cni.cncf.io/network-status", "v1.multus-cni.io/default-network", "k8s.v1.cni.cncf.io/default-network"} {
		if referencesNetwork(o.Metadata.Annotations[key], local, ns, name) {
			return true
		}
	}
	for _, network := range o.Spec.Networks {
		if m := network.Multus; m != nil && (m.NetworkName == "" || referencesNetwork(m.NetworkName, local, ns, name)) {
			return true
		}
	}
	if depth == 0 {
		return false
	}
	template := o.Spec.Template
	if o.Spec.JobTemplate != nil {
		template = o.Spec.JobTemplate
	}
	if o.Spec.VirtualMachineTemplate != nil {
		template = o.Spec.VirtualMachineTemplate
	}
	return template.blocks(local, ns, name, depth-1)
}

var bridgeLists = []struct {
	path  string
	depth int
}{
	{"/apis/kubevirt.io/v1/virtualmachines", 1}, {"/apis/kubevirt.io/v1/virtualmachineinstances", 0},
	{"/api/v1/pods", 0}, {"/apis/apps/v1/deployments", 1}, {"/apis/apps/v1/daemonsets", 1},
	{"/apis/apps/v1/statefulsets", 1}, {"/apis/apps/v1/replicasets", 1}, {"/api/v1/replicationcontrollers", 1},
	{"/apis/batch/v1/jobs", 1}, {"/apis/batch/v1/cronjobs", 2},
	{"/apis/kubevirt.io/v1/virtualmachineinstancereplicasets", 1}, {"/apis/pool.kubevirt.io/v1beta1/virtualmachinepools", 2},
}

func (q *runtimeReview) checkBridgeConsumers(ctx context.Context, name string) error {
	for _, list := range bridgeLists {
		blocked := false
		err := corePages(ctx, q, list.path, func(o *bridgeConsumer) {
			scope := o.Metadata.Namespace
			if !kube.Label(scope) || o.blocks(scope, q.ns, name, list.depth) {
				blocked = true
			}
		})
		if err != nil {
			return kube.E(409, "Cannot verify cluster-wide references in "+list.path+". Check list permissions and API availability before removing this definition.")
		}
		if blocked {
			return kube.E(409, "A reference exists or could not be ruled out in "+list.path+". Resolve it before removing this definition.")
		}
	}
	return nil
}
