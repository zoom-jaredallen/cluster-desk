package app

import (
	"fmt"
	"maps"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func validTopology(t client.CPUTopology, arch string) bool {
	return t.Cores >= 1 && t.Cores <= 128 && t.Sockets >= 1 && t.Sockets <= 128 && t.Threads >= 1 && t.Threads <= 128 &&
		t.Cores*t.Sockets*t.Threads <= 128 && (arch == "amd64" || t.Threads == 1)
}

func (d *settingsDomain) computeSettings(out *client.VMSettings, managed bool) {
	if managed {
		out.CPUReason = "CPU is managed by an instance type or preference."
		out.MemoryReason = "Memory is managed by an instance type or preference."
		return
	}
	cpu := d.CPU
	t := client.CPUTopology{Cores: max(1, cpu.Cores), Sockets: max(1, cpu.Sockets), Threads: max(1, cpu.Threads)}
	switch {
	case cpu.Cores == 0 && cpu.Sockets == 0 && cpu.Threads == 0:
		out.CPUReason = "Set an explicit CPU topology in the VM manifest first."
	case cpu.MaxSockets != 0 || cpu.DedicatedCPUPlacement || cpu.NUMA != nil:
		out.CPUReason = "Edit CPU hotplug, pinning or NUMA settings in the VM manifest."
	case d.Resources.Requests["cpu"] != "" || d.Resources.Limits["cpu"] != "":
		out.CPUReason = "Edit explicit CPU requests and limits in the VM manifest."
	case !validTopology(t, out.Architecture):
		out.CPUReason = "This topology is outside the supported range for the guest architecture."
	default:
		if t.Sockets == 1 && t.Threads == 1 {
			out.CPU = &t.Cores
		}
		if out.Architecture == "amd64" || out.Architecture == "arm64" {
			out.Topology = &t
		}
		if out.CPU == nil {
			out.CPUReason = "Use the topology controls on an AMD64 or ARM64 guest."
		}
	}
	if d.Memory.MaxGuest != "" || d.Memory.Hugepages != nil {
		out.MemoryReason = "Edit hotplug or huge page memory in the VM manifest."
		return
	}
	fields := map[string]int{}
	first, matching := 0, true
	for _, field := range d.memoryFields() {
		if field.value == "" {
			continue
		}
		n := wholeMiB(field.value)
		if n == 0 {
			out.MemoryReason = "Edit memory in the VM manifest. This editor supports whole MiB up to 1 TiB."
			return
		}
		if first == 0 {
			first = n
		}
		matching = matching && n == first
		fields[field.key] = n
	}
	if first == 0 {
		out.MemoryReason = "Set a memory quantity in the VM manifest first."
		return
	}
	out.MemoryFields = fields
	if matching {
		out.MemoryMiB = &first
	} else {
		out.MemoryReason = "Edit the individual memory values."
	}
}

func (d *settingsDomain) cpuPatch(cur client.VMSettings, in client.VMSettingsChange) ([]settingsOp, error) {
	if in.CPU != nil && in.Topology != nil {
		return nil, kube.E(400, "Choose either cores or topology")
	}
	if in.CPU != nil {
		if cur.CPU == nil {
			return nil, kube.E(422, cur.CPUReason)
		}
		if *in.CPU < 1 || *in.CPU > 128 {
			return nil, kube.E(400, "Choose 1–128 CPU cores")
		}
		if *in.CPU != *cur.CPU {
			return []settingsOp{{"add", domainPath + "cpu/cores", *in.CPU}}, nil
		}
	}
	if in.Topology == nil {
		return nil, nil
	}
	if cur.Topology == nil {
		return nil, kube.E(422, "CPU topology is unavailable for this VM")
	}
	t, old := in.Topology, cur.Topology
	if !validTopology(*t, cur.Architecture) {
		return nil, kube.E(400, "Choose 1–128 total vCPUs. ARM64 requires one thread per core.")
	}
	var ops []settingsOp
	for _, field := range []struct {
		name          string
		before, after int
	}{{"cores", old.Cores, t.Cores}, {"sockets", old.Sockets, t.Sockets}, {"threads", old.Threads, t.Threads}} {
		if field.before != field.after {
			ops = append(ops, settingsOp{"add", domainPath + "cpu/" + field.name, field.after})
		}
	}
	return ops, nil
}

func (d *settingsDomain) memoryPatch(cur client.VMSettings, in client.VMSettingsChange) ([]settingsOp, error) {
	if in.MemoryMiB == nil && in.MemoryFields == nil {
		return nil, nil
	}
	if in.MemoryMiB != nil && in.MemoryFields != nil {
		return nil, kube.E(400, "Choose either matching or individual memory values")
	}
	if len(cur.MemoryFields) == 0 || in.MemoryMiB != nil && cur.MemoryMiB == nil {
		return nil, kube.E(422, cur.MemoryReason)
	}
	next := maps.Clone(cur.MemoryFields)
	if in.MemoryMiB != nil {
		for key := range next {
			next[key] = *in.MemoryMiB
		}
	} else {
		if len(in.MemoryFields) == 0 {
			return nil, kube.E(400, "Include a memory value")
		}
		for key, n := range in.MemoryFields {
			if _, ok := next[key]; !ok {
				return nil, kube.E(400, "Only configured memory fields can change")
			}
			next[key] = n
		}
	}
	if limit, ok := next["limit"]; ok && (next["request"] > limit || next["guest"] > limit) {
		return nil, kube.E(400, "The memory limit must cover the request and guest memory")
	}
	var ops []settingsOp
	for _, field := range d.memoryFields() {
		n := next[field.key]
		if n == cur.MemoryFields[field.key] {
			continue
		}
		if n < 1 || n > 1<<20 {
			return nil, kube.E(400, "Choose 1–1048576 MiB of memory")
		}
		ops = append(ops, settingsOp{"add", domainPath + field.path, fmt.Sprintf("%dMi", n)})
	}
	return ops, nil
}
