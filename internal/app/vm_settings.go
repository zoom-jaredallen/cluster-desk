package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/storage"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/types"
)

// Only project fields needed for validation. Never round-trip the VM through
// this partial representation. Patch individual leaves at the observed revision.
type settingsVM struct {
	Metadata struct {
		UID, ResourceVersion, DeletionTimestamp string
		Labels                                  map[string]string
	}
	Status editStatus
	Spec   struct {
		RunStrategy              string
		Running                  *bool
		Instancetype, Preference *json.RawMessage
		Template                 struct {
			Spec struct {
				Architecture string
				Affinity     *core.Affinity
				Domain       *settingsDomain
			}
		}
	}
}

type settingsDomain struct {
	Firmware *struct {
		Bootloader map[string]json.RawMessage
		KernelBoot *json.RawMessage
	}
	Features *struct{ SMM *struct{ Enabled *bool } }
	CPU      struct {
		Cores, Sockets, Threads, MaxSockets int
		DedicatedCPUPlacement               bool
		NUMA                                *json.RawMessage
	}
	Memory struct {
		Guest, MaxGuest string
		Hugepages       *json.RawMessage
	}
	Resources struct{ Requests, Limits map[string]string }
	Devices   struct{ Disks, Interfaces []bootDevice }
}

type bootDevice struct {
	Name      string
	BootOrder int
}

type settingPath struct{ key, path string }
type memoryField struct{ key, value, path string }

const domainPath = "/spec/template/spec/domain/"

func (s *Server) vmSettings(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	uid := r.Header.Get("X-ClusterDesk-VM-UID")
	if uid == "" {
		return kube.E(400, "Select a VM with a known UID")
	}
	var change client.VMSettingsChange
	if r.Method == http.MethodPatch {
		if err := decode(w, r, &change); err != nil {
			return err
		}
		if change.ResourceVersion == "" {
			return kube.E(400, "A VM resource version is required")
		}
	}
	ns := r.PathValue("ns")
	name := r.PathValue("name")

	var vm settingsVM
	if err := kube.ReadVM(r.Context(), c, s.Cluster.Base, ns, name, &vm); err != nil {
		return err
	}
	version := vm.Metadata.ResourceVersion
	if version == "" || uid != vm.Metadata.UID || change.ResourceVersion != "" && version != change.ResourceVersion {
		return kube.E(409, "The VM changed. Reopen settings to review the current version.")
	}
	spec := vm.Spec
	if err := vm.Status.requireStopped(r.Context(), c, s.Cluster.Base, ns, name, spec.RunStrategy, spec.Running, vm.Metadata.DeletionTimestamp); err != nil {
		return err
	}
	domain := spec.Template.Spec.Domain
	if domain == nil {
		return kube.E(422, "VM template has no domain")
	}
	settings, devices, err := domain.settings(version, spec.Template.Spec.Architecture, spec.Instancetype != nil || spec.Preference != nil)
	if err != nil {
		return err
	}
	settings.StateNode = stateNode(spec.Template.Spec.Affinity)
	if r.Method == http.MethodGet {
		output(w, 200, settings)
		return nil
	}
	if vm.Metadata.Labels["kustomize.toolkit.fluxcd.io/name"] != "" || vm.Metadata.Labels["helm.toolkit.fluxcd.io/name"] != "" {
		return kube.E(409, "Flux manages this VM. Change settings in Git.")
	}
	patch, err := domain.patch(uid, settings, devices, change)
	if err != nil {
		return err
	}
	if change.PersistentEFI != nil && *change.PersistentEFI && settings.PersistentEFI == nil {
		if err := storage.VerifyFirmwareStorage(r.Context(), c, s.Cluster.Base, settings.Architecture, settings.StateNode); err != nil {
			return err
		}
	}
	if err := kube.PatchVM(r.Context(), c, s.Cluster.Base, ns, name, types.JSONPatchType, patch); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (d *settingsDomain) memoryFields() []memoryField {
	return []memoryField{
		{"guest", d.Memory.Guest, "memory/guest"},
		{"request", d.Resources.Requests["memory"], "resources/requests/memory"},
		{"limit", d.Resources.Limits["memory"], "resources/limits/memory"},
	}
}

// Accept exact whole MiB values in common canonical Kubernetes units. Reject
// other quantities instead of rounding them or changing overcommit ratios.
func wholeMiB(q string) int {
	units := []struct {
		suffix string
		bytes  int64
	}{{"Ti", 1 << 40}, {"Gi", 1 << 30}, {"Mi", 1 << 20}, {"Ki", 1 << 10}, {"", 1}}
	for _, u := range units {
		if !strings.HasSuffix(q, u.suffix) {
			continue
		}
		n, err := strconv.ParseInt(strings.TrimSuffix(q, u.suffix), 10, 64)
		if err != nil || n <= 0 || n > (1<<40)/u.bytes || n*u.bytes%(1<<20) != 0 {
			return 0
		}
		return int(n * u.bytes >> 20)
	}
	return 0
}

func (d *settingsDomain) settings(version, arch string, managed bool) (client.VMSettings, []settingPath, error) {
	out := client.VMSettings{ResourceVersion: version, Architecture: arch, BootOrder: map[string]int{}}
	d.computeSettings(&out, managed)
	d.firmwareSettings(&out, managed)
	var devices []settingPath
	for _, group := range []struct {
		kind  string
		items []bootDevice
	}{{"disk", d.Devices.Disks}, {"interface", d.Devices.Interfaces}} {
		for i, device := range group.items {
			key := group.kind + "/" + device.Name
			if _, exists := out.BootOrder[key]; exists || device.Name == "" {
				return out, nil, kube.E(422, "Boot devices must have distinct names within each type")
			}
			out.BootOrder[key] = device.BootOrder
			devices = append(devices, settingPath{key, fmt.Sprintf("devices/%ss/%d/bootOrder", group.kind, i)})
		}
	}
	return out, devices, nil
}

type settingsOp struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value any    `json:"value,omitempty"`
}

func (d *settingsDomain) patch(uid string, current client.VMSettings, devices []settingPath, in client.VMSettingsChange) ([]settingsOp, error) {
	patch := []settingsOp{{"test", "/metadata/uid", uid}, {"test", "/metadata/resourceVersion", current.ResourceVersion}}
	for _, build := range []func(client.VMSettings, client.VMSettingsChange) ([]settingsOp, error){d.cpuPatch, d.memoryPatch, d.firmwarePatch} {
		ops, err := build(current, in)
		if err != nil {
			return nil, err
		}
		patch = append(patch, ops...)
	}
	if in.BootOrder != nil {
		seen := map[int]bool{}
		if len(in.BootOrder) != len(devices) {
			return nil, kube.E(400, "Include all current boot devices")
		}
		for _, device := range devices {
			n, ok := in.BootOrder[device.key]
			if !ok || n < 0 || int64(n) > 4294967295 || n > 0 && seen[n] {
				return nil, kube.E(400, "Use distinct positive priorities or zero for each current boot device")
			}
			seen[n] = true
			if n == current.BootOrder[device.key] {
				continue
			}
			if n == 0 {
				patch = append(patch, settingsOp{"remove", domainPath + device.path, nil})
			} else {
				patch = append(patch, settingsOp{"add", domainPath + device.path, n})
			}
		}
	}
	if len(patch) == 2 {
		return nil, kube.E(400, "Change at least one VM setting")
	}
	return patch, nil
}

type editStatus struct {
	PrintableStatus                       string
	Ready, Created                        bool
	StateChangeRequests, VolumeRequests   []json.RawMessage
	SnapshotInProgress, RestoreInProgress *string
}

func (st editStatus) requireStopped(ctx context.Context, c *http.Client, base, ns, name, strategy string, running *bool, deleting string) error {
	halted := strategy == "Halted" || strategy == "Manual" || strategy == "" && running != nil && !*running
	if !halted || deleting != "" || st.PrintableStatus != "Stopped" || st.Created || st.Ready || len(st.VolumeRequests)+len(st.StateChangeRequests) > 0 || st.SnapshotInProgress != nil || st.RestoreInProgress != nil {
		return kube.E(409, "Wait for the VM to stop and clear pending actions. Use a Halted or Manual run strategy.")
	}
	err := kube.CheckInstance(ctx, c, base, ns, name)
	if err == nil {
		return kube.E(409, "Wait for the VM instance to stop")
	}
	var upstream *kube.Error
	if errors.As(err, &upstream) && upstream.Code == 404 {
		return nil
	}
	return err
}

// Recognize the exact host pin emitted by the builder. More complex affinity
// requires an independent placement review.
func stateNode(a *core.Affinity) string {
	if a == nil || a.NodeAffinity == nil || a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution == nil {
		return ""
	}
	terms := a.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms
	if len(terms) != 1 {
		return ""
	}
	for _, f := range terms[0].MatchFields {
		if f.Key == "metadata.name" && f.Operator == core.NodeSelectorOpIn && len(f.Values) == 1 {
			return f.Values[0]
		}
	}
	return ""
}
func (s *Server) firmwareStorage(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	node, arch := r.URL.Query().Get("node"), r.URL.Query().Get("architecture")
	if node != "" && !kube.Name(node) || arch != "" && arch != "amd64" && arch != "arm64" {
		return kube.E(400, "Invalid host or guest architecture.")
	}
	output(w, 200, storage.FirmwareStorage(r.Context(), c, s.Cluster.Base, arch, node))
	return nil
}
