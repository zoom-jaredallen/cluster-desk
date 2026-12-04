package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"k8s.io/apimachinery/pkg/util/intstr"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/storage"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	virt "kubevirt.io/api/core/v1"
	pool "kubevirt.io/api/pool/v1beta1"
)

const poolLabel = "clusterdesk.local/pool-id"
const poolManager = "clusterdesk.local/managed-pool"

// Require an explicit registry and tag or immutable digest. Never accept a URL,
// embedded credentials, an unqualified local image or an implicit latest tag.
var poolImage = regexp.MustCompile(`^(localhost|[a-z0-9][a-z0-9.-]*\.[a-z0-9-]+)(:[0-9]{1,5})?(/[a-z0-9]+([._-]+[a-z0-9]+)*)+(:[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,127}|@sha256:[a-f0-9]{64})$`)

func newPool(ns string, in client.PoolCreate) *pool.VirtualMachinePool {
	var id [16]byte
	rand.Read(id[:])
	selector := map[string]string{poolLabel: hex.EncodeToString(id[:])}
	count := int32(in.Replicas)
	run := virt.RunStrategyAlways
	mem := resource.NewQuantity(int64(in.MemoryMiB)<<20, resource.BinarySI)
	devices := virt.Devices{
		Disks:      []virt.Disk{{Name: "root", DiskDevice: virt.DiskDevice{Disk: &virt.DiskTarget{Bus: virt.DiskBusVirtio}}}},
		Interfaces: []virt.Interface{{Name: "default", InterfaceBindingMethod: virt.InterfaceBindingMethod{Masquerade: &virt.InterfaceMasquerade{}}}},
	}
	template := &virt.VirtualMachineInstanceTemplateSpec{
		ObjectMeta: meta.ObjectMeta{Labels: selector},
		Spec: virt.VirtualMachineInstanceSpec{
			Architecture: in.Architecture,
			NodeSelector: map[string]string{v1.LabelArchStable: in.Architecture},
			Domain: virt.DomainSpec{
				CPU:     &virt.CPU{Cores: uint32(in.CPU)},
				Memory:  &virt.Memory{Guest: mem},
				Devices: devices,
			},
			Networks: []virt.Network{{Name: "default", NetworkSource: virt.NetworkSource{Pod: &virt.PodNetwork{}}}},
			Volumes:  []virt.Volume{{Name: "root", VolumeSource: virt.VolumeSource{ContainerDisk: &virt.ContainerDiskSource{Image: in.Image}}}},
		},
	}
	storage.ConfigureDedicatedCPU(&template.Spec, *mem)
	return &pool.VirtualMachinePool{
		ObjectMeta: meta.ObjectMeta{Name: in.Name, Namespace: ns, Labels: map[string]string{poolManager: "true"}},
		Spec: pool.VirtualMachinePoolSpec{
			Replicas: &count,
			Selector: &meta.LabelSelector{MatchLabels: selector},
			VirtualMachineTemplate: &pool.VirtualMachineTemplateSpec{
				ObjectMeta: meta.ObjectMeta{Labels: selector},
				Spec:       virt.VirtualMachineSpec{RunStrategy: &run, Template: template},
			},
		},
	}
}

func stateless(spec *virt.VirtualMachineSpec) bool {
	if spec.Template == nil || len(spec.DataVolumeTemplates) != 0 || spec.Instancetype != nil || spec.Preference != nil {
		return false
	}
	t := &spec.Template.Spec
	if len(t.Volumes) != 1 || t.Volumes[0].ContainerDisk == nil || len(t.AccessCredentials) > 0 || t.Domain.Devices.TPM != nil || len(t.Domain.Devices.HostDevices) > 0 || len(t.Domain.Devices.GPUs) > 0 {
		return false
	}
	fw := t.Domain.Firmware
	return fw == nil || fw.Bootloader == nil || fw.Bootloader.EFI == nil || fw.Bootloader.EFI.Persistent == nil || !*fw.Bootloader.EFI.Persistent
}

func poolSummary(p *pool.VirtualMachinePool) client.PoolSummary {
	v := client.PoolSummary{Name: p.Name, UID: string(p.UID), ResourceVersion: p.ResourceVersion, Replicas: 1, Current: int(p.Status.Replicas), Ready: int(p.Status.ReadyReplicas), Paused: p.Spec.Paused, Conditions: []string{}, Members: []string{}}
	if p.Spec.Replicas != nil {
		v.Replicas = int(*p.Spec.Replicas)
	}
	for _, c := range p.Status.Conditions {
		if c.Status == v1.ConditionTrue {
			v.Conditions = append(v.Conditions, strings.TrimSpace(string(c.Type)+" "+c.Reason+" "+c.Message))
		}
	}
	t := p.Spec.VirtualMachineTemplate
	if t != nil && t.Spec.Template != nil {
		v.Readiness = probeDescription(t.Spec.Template.Spec.ReadinessProbe)
		v.Architecture = t.Spec.Template.Spec.Architecture
		for _, vol := range t.Spec.Template.Spec.Volumes {
			if vol.ContainerDisk != nil && poolImage.MatchString(vol.ContainerDisk.Image) {
				v.Image = vol.ContainerDisk.Image
				break
			}
		}
	}
	sel := p.Spec.Selector
	switch {
	case p.DeletionTimestamp != nil:
		v.Reason = "Deletion is underway."
	case p.UID == "" || p.ResourceVersion == "" || len(p.OwnerReferences) != 0 || p.Labels[poolManager] != "true":
		v.Reason = "Only standalone pools created in Cluster Desk can be changed here."
	case t == nil || !stateless(&t.Spec) || sel == nil || len(sel.MatchLabels) != 1 || len(sel.MatchExpressions) > 0 || sel.MatchLabels[poolLabel] == "" || sel.MatchLabels[poolLabel] != t.ObjectMeta.Labels[poolLabel] || v.Image == "":
		v.Reason = "The selector or guest template no longer matches a supported stateless pool."
	default:
		v.Manageable = true
	}
	return v
}

// Inspect each VM once. A selected guest can be adopted by the pool controller,
// so an unrelated selector match is as important as an existing member.
func reviewPools(ctx context.Context, base, ns string, c *http.Client, pools []pool.VirtualMachinePool, target types.UID, members map[types.UID]bool) ([]client.PoolSummary, error) {
	out := make([]client.PoolSummary, len(pools))
	if len(out) == 0 {
		return out, nil
	}
	owners := map[types.UID]*client.PoolSummary{}
	selectors := map[string]*client.PoolSummary{}
	block := func(v *client.PoolSummary) {
		v.Manageable = false
		v.Reason = "Check member ownership, storage and the selector before managing this pool outside Cluster Desk."
	}
	for i := range pools {
		p := &pools[i]
		out[i] = poolSummary(p)
		v := &out[i]
		owners[p.UID] = v
		// A copied selector conflicts even when its other pool is read-only.
		if p.Spec.Selector != nil && p.Spec.Selector.MatchLabels[poolLabel] != "" {
			id := p.Spec.Selector.MatchLabels[poolLabel]
			if other := selectors[id]; other != nil {
				block(other)
				block(v)
			}
			selectors[id] = v
		}
	}
	api, err := kube.Core(base, c)
	if err != nil {
		return nil, err
	}
	err = runtimePages(func(opts meta.ListOptions) (string, error) {
		list, err := api.VirtualMachines(ns).List(ctx, opts)
		if err != nil {
			return "", err
		}
		if list.Items == nil {
			return "", kube.E(502, "Incomplete VM inventory")
		}
		for i := range list.Items {
			vm := &list.Items[i]
			selected := selectors[vm.Labels[poolLabel]]
			var owned *client.PoolSummary
			if o := meta.GetControllerOf(vm); o != nil && o.Kind == "VirtualMachinePool" && strings.HasPrefix(o.APIVersion, "pool.kubevirt.io/") {
				owned = owners[o.UID]
				if owned != nil && o.Name != owned.Name {
					block(owned)
				}
			}
			if selected != nil && selected != owned {
				block(selected)
			}
			if owned != nil {
				if members != nil && owned.UID == string(target) {
					members[vm.UID] = true
				}
				owned.Members = append(owned.Members, vm.Name)
				if owned.Manageable && (vm.UID == "" || selected != owned || !stateless(&vm.Spec) || len(vm.Status.VolumeRequests) > 0) {
					block(owned)
				}
			}
		}
		return list.Continue, nil
	})
	for i := range out {
		slices.Sort(out[i].Members)
	}
	return out, err
}

func (s *Server) pools(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	ctx, ns, name := r.Context(), r.PathValue("ns"), r.PathValue("name")
	api, err := kube.Pools(s.Cluster.Base, c)
	if err != nil {
		return err
	}
	pools := api.VirtualMachinePools(ns)
	// Use the complete peer set for both inspection and mutation. Even an
	// empty pool can target the same selector as a newly created peer.
	var items []pool.VirtualMachinePool
	if r.Method != http.MethodPost {
		err = runtimePages(func(opts meta.ListOptions) (string, error) {
			list, err := pools.List(ctx, opts)
			if err != nil {
				return "", err
			}
			if list.Items == nil {
				return "", kube.E(502, "Incomplete pool inventory")
			}
			items = append(items, list.Items...)
			return list.Continue, nil
		})
	}
	switch r.Method {
	case http.MethodGet:
		var problem *kube.Error
		if errors.As(err, &problem) && problem.Code == 404 && len(items) == 0 {
			output(w, 200, client.PoolList{Items: []client.PoolSummary{}})
			return nil
		}
		if err != nil {
			return err
		}
		views, err := reviewPools(ctx, s.Cluster.Base, ns, c, items, "", nil)
		if err != nil {
			return err
		}
		output(w, 200, client.PoolList{Available: true, Items: views})
	case http.MethodPost:
		// Replicas must be explicit, including zero for an empty pool.
		var in struct {
			Name         string             `json:"name"`
			Image        string             `json:"image"`
			Architecture string             `json:"architecture"`
			CPU          int                `json:"cpu"`
			MemoryMiB    int                `json:"memoryMiB"`
			Replicas     *int               `json:"replicas"`
			Readiness    *client.PoolProbe  `json:"readiness,omitempty"`
			Placement    *storage.Placement `json:"placement,omitempty"`
		}
		if err := decode(w, r, &in); err != nil {
			return err
		}
		switch {
		case !kube.Label(in.Name) || len(in.Name) > 50:
			return kube.E(400, "Use a lowercase pool name up to 50 characters with letters, digits and internal hyphens.")
		case len(in.Image) > 512 || !poolImage.MatchString(in.Image):
			return kube.E(400, "Include the registry, repository and explicit tag or SHA-256 digest of a container disk.")
		case !slices.Contains([]string{"arm64", "amd64"}, in.Architecture):
			return kube.E(400, "Choose ARM64 or AMD64.")
		case in.CPU < 1 || in.CPU > 8 || in.MemoryMiB < 128 || in.MemoryMiB > 16384 || in.Replicas == nil || *in.Replicas < 0 || *in.Replicas > 16:
			return kube.E(400, "Choose 1–8 CPUs, 128–16384 MiB and 0–16 replicas.")
		}
		obj := newPool(ns, client.PoolCreate{Name: in.Name, Image: in.Image, Architecture: in.Architecture, CPU: in.CPU, MemoryMiB: in.MemoryMiB, Replicas: *in.Replicas})
		probe, e := poolReadiness(in.Readiness)
		if e != nil {
			return e
		}
		obj.Spec.VirtualMachineTemplate.Spec.Template.Spec.ReadinessProbe = probe
		if in.Placement != nil {
			spec := &obj.Spec.VirtualMachineTemplate.Spec.Template.Spec
			spec.Affinity, spec.Tolerations, err = in.Placement.ReviewedScheduling(ctx, c, s.Cluster.Base, in.Architecture)
			if err != nil {
				return err
			}
		}
		if _, err := pools.Create(ctx, obj, meta.CreateOptions{}); err != nil {
			return kube.SDKError(err)
		}
		created(w, in.Name)
		w.WriteHeader(201)
	default:
		var change client.PoolChange
		if err := decode(w, r, &change); err != nil {
			return err
		}
		remove := r.Method == http.MethodDelete
		hasChange := change.Replicas != nil || change.Paused != nil
		both := change.Replicas != nil && change.Paused != nil
		badCount := change.Replicas != nil && (*change.Replicas < 0 || *change.Replicas > 16)
		if change.UID == "" || change.ResourceVersion == "" || change.ConfirmName != name || remove == hasChange || both || badCount {
			return kube.E(400, "Confirm the exact pool name and submit one reviewed change.")
		}
		if err != nil {
			return err
		}
		idx := slices.IndexFunc(items, func(p pool.VirtualMachinePool) bool { return p.Name == name })
		if idx < 0 {
			return kube.E(409, "The selected pool disappeared. Refresh and review its replacement.")
		}
		p := &items[idx]
		if string(p.UID) != change.UID || p.ResourceVersion != change.ResourceVersion {
			return kube.E(409, "The pool changed. Refresh and review its current state.")
		}
		members := map[types.UID]bool{}
		views, err := reviewPools(ctx, s.Cluster.Base, ns, c, items, p.UID, members)
		if err != nil {
			return err
		}
		v := views[idx]
		if !v.Manageable {
			return kube.E(409, v.Reason)
		}
		if remove {
			if v.Replicas != 0 || v.Current != 0 || v.Ready != 0 || len(v.Members) != 0 {
				return kube.E(409, "Scale to zero and wait for all members to disappear.")
			}
			if err := s.checkPoolServices(ctx, c, p); err != nil {
				return err
			}
			policy := meta.DeletePropagationOrphan
			err = pools.Delete(ctx, name, meta.DeleteOptions{PropagationPolicy: &policy, Preconditions: &meta.Preconditions{UID: &p.UID, ResourceVersion: &p.ResourceVersion}})
		} else {
			if len(members) > 0 && (change.Paused == nil || !*change.Paused) {
				if err := checkPoolStorage(ctx, s.Cluster.Base, ns, c, members); err != nil {
					return err
				}
			}
			patch := map[string]any{}
			if change.Replicas != nil {
				if v.Paused {
					return kube.E(409, "Resume reconciliation before scaling.")
				}
				patch["replicas"] = *change.Replicas
			} else {
				patch["paused"] = *change.Paused
			}
			data, err := json.Marshal(map[string]any{"metadata": map[string]string{"uid": change.UID, "resourceVersion": change.ResourceVersion}, "spec": patch})
			if err != nil {
				return err
			}
			_, err = pools.Patch(ctx, name, types.MergePatchType, data, meta.PatchOptions{})
		}
		if err != nil {
			return kube.SDKError(err)
		}
		w.WriteHeader(202)
	}
	return nil
}

func poolReadiness(p *client.PoolProbe) (*virt.Probe, error) {
	if p == nil {
		return nil, nil
	}
	if p.Port < 1 || p.Port > 65535 || p.Delay < 0 || p.Delay > 3600 || p.Period < 1 || p.Period > 600 || p.Timeout < 1 || p.Timeout > 60 || p.Timeout > p.Period || p.Failures < 1 || p.Failures > 30 {
		return nil, kube.E(400, "Check readiness port and timing. Timeout must fit within the interval.")
	}
	v := &virt.Probe{InitialDelaySeconds: int32(p.Delay), PeriodSeconds: int32(p.Period), TimeoutSeconds: int32(p.Timeout), FailureThreshold: int32(p.Failures), SuccessThreshold: 1}
	port := intstr.FromInt(p.Port)
	switch p.Kind {
	case "TCP":
		if p.Path != "" {
			return nil, kube.E(400, "TCP checks have no path.")
		}
		v.TCPSocket = &v1.TCPSocketAction{Port: port}
	case "HTTP":
		u, e := url.ParseRequestURI(p.Path)
		if e != nil || len(p.Path) > 256 || !strings.HasPrefix(p.Path, "/") || strings.HasPrefix(p.Path, "//") || u.Host != "" || u.RawQuery != "" || strings.ContainsAny(p.Path, " #") {
			return nil, kube.E(400, "Enter a local HTTP path such as /ready without a query or fragment.")
		}
		v.HTTPGet = &v1.HTTPGetAction{Port: port, Path: p.Path, Scheme: v1.URISchemeHTTP}
	default:
		return nil, kube.E(400, "Select TCP or HTTP readiness.")
	}
	return v, nil
}
func probeDescription(p *virt.Probe) string {
	if p == nil {
		return "No guest probe"
	}
	kind := "Guest probe"
	if p.HTTPGet != nil {
		kind = "HTTP " + p.HTTPGet.Port.String()
	}
	if p.TCPSocket != nil {
		kind = "TCP " + p.TCPSocket.Port.String()
	}
	return fmt.Sprintf("%s · every %ds", kind, p.PeriodSeconds)
}
