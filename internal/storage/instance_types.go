package storage

import (
	"context"
	"net/http"

	"sort"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	corev1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	sizing "kubevirt.io/api/instancetype/v1beta1"
)

type instanceTypeResource struct {
	Metadata meta.ObjectMeta
	Spec     sizing.VirtualMachineInstancetypeSpec
}

func (r instanceTypeResource) describe(ns, scope string) (client.InstanceType, bool) {
	if scope == "cluster" {
		ns = ""
	}
	m := r.Metadata
	if m.Namespace != ns || !kube.Name(m.Name) || m.UID == "" || m.ResourceVersion == "" || m.DeletionTimestamp != nil || r.Spec.CPU.Guest == 0 || r.Spec.Memory.Guest.Sign() <= 0 {
		return client.InstanceType{}, false
	}
	return client.InstanceType{
		Scope: scope, Name: m.Name, UID: string(m.UID), ResourceVersion: m.ResourceVersion,
		CPU: int(r.Spec.CPU.Guest), Memory: r.Spec.Memory.Guest.String(),
		Architecture: r.Spec.NodeSelector[corev1.LabelArchStable],
	}, true
}

// Read each scope independently so missing cluster permissions do not hide local types.
func InstanceTypes(ctx context.Context, c *http.Client, base, ns string) (client.InstanceTypeList, error) {
	out := client.InstanceTypeList{Items: []client.InstanceType{}, Warnings: []string{}}
	sdk, err := kube.InstanceTypes(base, c)
	if err != nil {
		return out, err
	}
	for _, scope := range []string{"namespace", "cluster"} {
		add := func(obj instanceTypeResource) {
			if row, ok := obj.describe(ns, scope); ok {
				out.Items = append(out.Items, row)
			}
		}
		opts := meta.ListOptions{Limit: 100}
		for {
			var next string
			var listErr error
			if scope == "namespace" {
				page, e := sdk.VirtualMachineInstancetypes(ns).List(ctx, opts)
				listErr = e
				if e == nil {
					next = page.Continue
					for i := range page.Items {
						v := &page.Items[i]
						add(instanceTypeResource{v.ObjectMeta, v.Spec})
					}
				}
			} else {
				page, e := sdk.VirtualMachineClusterInstancetypes().List(ctx, opts)
				listErr = e
				if e == nil {
					next = page.Continue
					for i := range page.Items {
						v := &page.Items[i]
						add(instanceTypeResource{v.ObjectMeta, v.Spec})
					}
				}
			}
			if listErr != nil {
				err := kube.SDKError(listErr)
				if hasCode(err, 401) {
					return out, err
				}
				out.Warnings = append(out.Warnings, "Could not list all "+scope+" instance types. Check KubeVirt availability and list permissions.")
				break
			}
			if next == "" {
				break
			}
			opts.Continue = next
		}
	}
	sort.Slice(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if a.Scope != b.Scope {
			return a.Scope == "namespace"
		}
		return a.Name < b.Name
	})
	return out, nil
}

func (in VMCreate) validateSizing() error {
	ref := in.InstanceType
	if ref == nil {
		if in.CPU < 1 || in.CPU > 128 || in.MemoryGiB < 1 || in.MemoryGiB > 1024 {
			return kube.E(400, "Choose 1–128 virtual CPUs and 1–1024 GiB of memory")
		}
		return nil
	}
	if in.CPU != 0 || in.MemoryGiB != 0 {
		return kube.E(400, "Use either manual sizing or a KubeVirt instance type")
	}
	if (ref.Scope != "namespace" && ref.Scope != "cluster") || !kube.Name(ref.Name) || ref.UID == "" || ref.ResourceVersion == "" {
		return kube.E(400, "Select an instance type with its scope, name, UID and revision")
	}
	return nil
}

func (in VMCreate) verifyInstanceType(ctx context.Context, c *http.Client, base, ns string) error {
	ref := in.InstanceType
	sdk, err := kube.InstanceTypes(base, c)
	if err != nil {
		return err
	}
	var current instanceTypeResource
	if ref.Scope == "namespace" {
		v, err := sdk.VirtualMachineInstancetypes(ns).Get(ctx, ref.Name, meta.GetOptions{})
		if err != nil {
			return kube.SDKError(err)
		}
		current = instanceTypeResource{v.ObjectMeta, v.Spec}
	} else {
		v, err := sdk.VirtualMachineClusterInstancetypes().Get(ctx, ref.Name, meta.GetOptions{})
		if err != nil {
			return kube.SDKError(err)
		}
		current = instanceTypeResource{v.ObjectMeta, v.Spec}
	}
	row, ok := current.describe(ns, ref.Scope)
	if !ok || row.Name != ref.Name || row.UID != ref.UID || row.ResourceVersion != ref.ResourceVersion {
		return kube.E(409, "The instance type changed. Refresh instance types and select it again.")
	}
	if in.Architecture == "arm64" && DedicatedARM() && (current.Spec.CPU.DedicatedCPUPlacement == nil || !*current.Spec.CPU.DedicatedCPUPlacement) {
		return kube.E(409, "This cluster requires dedicated ARM64 CPUs. Select a dedicated instance type or use manual sizing.")
	}
	if row.Architecture != "" && row.Architecture != in.Architecture {
		return kube.E(409, "Choose an instance type matching the guest architecture.")
	}
	return nil
}
