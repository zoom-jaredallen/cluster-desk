package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

// Only project fields needed for validation. Never round-trip the VM through
// this partial representation. Patch individual leaves at the observed revision.
type settingsVM struct {
	Metadata struct{ UID, ResourceVersion, DeletionTimestamp string }
	Status   struct {
		PrintableStatus     string
		Created, Ready      bool
		StateChangeRequests []json.RawMessage
	}
	Spec struct {
		RunStrategy              string
		Running                  *bool
		Instancetype, Preference *json.RawMessage
		Template                 struct {
			Spec struct{ Domain *settingsDomain }
		}
	}
}

type settingsDomain struct {
	CPU struct {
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
type memoryField struct{ value, path string }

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
	base := s.Cluster.Base + "/apis/kubevirt.io/v1/namespaces/" + r.PathValue("ns")
	name := r.PathValue("name")
	uri := base + "/virtualmachines/" + name
	var vm settingsVM
	if err := kube.JSON(r.Context(), c, "GET", uri, "", nil, &vm); err != nil {
		return err
	}
	version := vm.Metadata.ResourceVersion
	if version == "" || uid != vm.Metadata.UID || change.ResourceVersion != "" && version != change.ResourceVersion {
		return kube.E(409, "The VM changed. Reopen settings to review the current version.")
	}
	spec, status := vm.Spec, vm.Status
	halted := spec.RunStrategy == "Halted" || spec.RunStrategy == "Manual" || spec.RunStrategy == "" && spec.Running != nil && !*spec.Running
	if !halted || vm.Metadata.DeletionTimestamp != "" || status.PrintableStatus != "Stopped" || status.Created || status.Ready || len(status.StateChangeRequests) > 0 {
		return kube.E(409, "Wait for the VM to stop and clear pending actions. Use a Halted or Manual run strategy.")
	}
	err := kube.JSON(r.Context(), c, "GET", base+"/virtualmachineinstances/"+name, "", nil, nil)
	if err == nil {
		return kube.E(409, "Wait for the VM instance to stop")
	}
	var upstream *kube.Error
	if !errors.As(err, &upstream) || upstream.Code != 404 {
		return err
	}

	domain := spec.Template.Spec.Domain
	if domain == nil {
		return kube.E(422, "VM template has no domain")
	}
	settings, devices, err := domain.settings(version, spec.Instancetype != nil || spec.Preference != nil)
	if err != nil {
		return err
	}
	if r.Method == http.MethodGet {
		output(w, 200, settings)
		return nil
	}
	patch, err := domain.patch(uid, settings, devices, change)
	if err != nil {
		return err
	}
	if err := kube.JSON(r.Context(), c, "PATCH", uri, "application/json-patch+json", patch, nil); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (d *settingsDomain) memoryFields() []memoryField {
	return []memoryField{
		{d.Memory.Guest, "memory/guest"},
		{d.Resources.Requests["memory"], "resources/requests/memory"},
		{d.Resources.Limits["memory"], "resources/limits/memory"},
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

func (d *settingsDomain) settings(version string, managed bool) (client.VMSettings, []settingPath, error) {
	out := client.VMSettings{ResourceVersion: version, BootOrder: map[string]int{}}
	cpu := d.CPU
	switch {
	case managed:
		out.CPUReason = "CPU is managed by an instance type or preference."
	case cpu.Cores < 1 || cpu.Cores > 128 || cpu.Sockets > 1 || cpu.Threads > 1 || cpu.MaxSockets != 0 || cpu.DedicatedCPUPlacement || cpu.NUMA != nil:
		out.CPUReason = "CPU editing requires 1–128 explicit cores, a single socket and thread per core, and no CPU hotplug, pinning or NUMA."
	case d.Resources.Requests["cpu"] != "" || d.Resources.Limits["cpu"] != "":
		out.CPUReason = "Edit explicit CPU requests and limits in the VM manifest."
	default:
		out.CPU = &cpu.Cores
	}
	switch {
	case managed:
		out.MemoryReason = "Memory is managed by an instance type or preference."
	case d.Memory.MaxGuest != "" || d.Memory.Hugepages != nil:
		out.MemoryReason = "Edit hotplug or huge page memory in the VM manifest."
	default:
		for _, field := range d.memoryFields() {
			if field.value == "" {
				continue
			}
			n := wholeMiB(field.value)
			if n == 0 || out.MemoryMiB != nil && *out.MemoryMiB != n {
				out.MemoryMiB = nil
				break
			}
			out.MemoryMiB = &n
		}
		if out.MemoryMiB == nil {
			out.MemoryReason = "Edit memory in the VM manifest. This editor supports matching guest, request and limit values in whole MiB up to 1 TiB."
		}
	}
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
	if n := in.CPU; n != nil {
		if current.CPU == nil {
			return nil, kube.E(422, current.CPUReason)
		}
		if *n < 1 || *n > 128 {
			return nil, kube.E(400, "Choose 1–128 CPU cores")
		}
		if *n != *current.CPU {
			patch = append(patch, settingsOp{"add", domainPath + "cpu/cores", *n})
		}
	}
	if n := in.MemoryMiB; n != nil {
		if current.MemoryMiB == nil {
			return nil, kube.E(422, current.MemoryReason)
		}
		if *n < 1 || *n > 1<<20 {
			return nil, kube.E(400, "Choose 1–1048576 MiB of memory")
		}
		if *n != *current.MemoryMiB {
			for _, field := range d.memoryFields() {
				if field.value != "" {
					patch = append(patch, settingsOp{"add", domainPath + field.path, fmt.Sprintf("%dMi", *n)})
				}
			}
		}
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
