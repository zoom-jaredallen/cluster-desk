package inventory

import (
	"fmt"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
)

type termination struct {
	Reason, Message, FinishedAt string
	ExitCode                    int
}
type stateDetail struct {
	Waiting    *struct{ Reason, Message string }
	Terminated *termination
}
type containerState struct {
	Name             string
	RestartCount     int
	State, LastState stateDetail
}

// Keep raw termination text out of exported reports. Use it only to recognize
// known symptoms. It can contain command arguments and guest initialization data.
func (c containerState) observe(v *client.VMDiagnostics, pod string) {
	source := pod + "/" + c.Name
	if w := c.State.Waiting; w != nil {
		identify(v, source, "", w.Reason+" "+w.Message)
	}
	for i, state := range []stateDetail{c.State, c.LastState} {
		t := state.Terminated
		if t == nil || t.ExitCode == 0 {
			continue
		}
		label := source
		if i == 1 {
			label += " (previous container)"
		}
		identify(v, label, t.FinishedAt, t.Reason+" "+t.Message)
		v.Conditions = append(v.Conditions, client.VMCondition{Source: label, Type: "Container exit", Status: "False", Reason: boundedMessage(t.Reason), Message: fmt.Sprintf("Exit %d, %d restarts", t.ExitCode, c.RestartCount), Time: t.FinishedAt})
	}
}

const maxFindings = 12

type signal struct {
	code, title, next string
	terms             []string
}

var signals = []signal{
	{"kvm-register", "KVM could not initialize guest CPU registers", "Check the failing node, kernel and CPU topology. Compare with a successful launch on the same architecture. Preserve the disks while investigating.", []string{"failed to put registers", "could not set register", "demuxed regs"}},
	{"architecture", "Image or executable architecture mismatch", "Compare guest architecture, host placement and the image platform. Check the executable format before replacing the disk.", []string{"exec format error", "no matching manifest"}},
	{"memory", "Container exceeded available memory", "Compare launcher memory limits, guest memory and node pressure. Allow for virtualization overhead.", []string{"oomkilled", "out of memory"}},
	{"image", "Image download failed", "Check the image reference, registry reachability and configured pull access on the assigned node.", []string{"errimagepull", "imagepullbackoff", "failed to pull image", "invalidimagename"}},
	{"missing-claim", "A required disk claim is missing", "Check the claim name in the VM volumes and look for that PVC in this namespace. If an import should create it, inspect the DataVolume before changing the guest.", []string{"pvcnotfound"}},
	{"data-volume", "Disk preparation failed", "Inspect the DataVolume conditions and events. Check its source, destination claim and available storage before retrying.", []string{"datavolumeerror"}},
	{"import", "Disk import failed", "Inspect the DataVolume conditions and importer events. Check the source, credentials and destination capacity before retrying.", []string{"datavolumeimportfailed", "importfailed"}},
	{"volume", "Storage is blocking launch", "Check claim binding, CSI attachment and storage topology. Verify that another guest is not using an exclusive disk.", []string{"failedmount", "failedattachvolume", "multi-attach", "unbound immediate persistentvolumeclaims", "failedbinding"}},
	{"placement", "No eligible placement", "Compare guest architecture, node selectors, taints, KVM availability and allocatable CPU and memory.", []string{"failedscheduling", "unschedulable", "insufficient devices.kubevirt.io/kvm"}},
	{"network", "Guest network setup failed", "Check the referenced network attachment in this namespace and the CNI configuration on the selected node.", []string{"failedcreatepodsandbox", "networkattachmentdefinition", "failed to set up sandbox network"}},
	{"quota", "Namespace quota blocked the request", "Review resource quota and limits in the guest namespace before retrying.", []string{"exceeded quota", "failedquota"}},
}

func identify(v *client.VMDiagnostics, source, at, text string) {
	text = strings.ToLower(text)
	// KubeVirt also reports a missing PVC as Unschedulable. Direct the
	// operator to the missing claim before suggesting changes to placement.
	if strings.Contains(text, "pvcnotfound") || (strings.Contains(text, "pvc ") && strings.Contains(text, "does not exist")) {
		text = "pvcnotfound"
	}
	for _, s := range signals {
		matched := false
		for _, term := range s.terms {
			if strings.Contains(text, term) {
				matched = true
				break
			}
		}
		if !matched {
			continue
		}
		duplicate := false
		for _, old := range v.Findings {
			if old.Code == s.code && old.Source == source {
				duplicate = true
				break
			}
		}
		if !duplicate && len(v.Findings) < maxFindings {
			v.Findings = append(v.Findings, client.DiagnosticFinding{Code: s.code, Title: s.title, Source: source, Time: at, NextStep: s.next})
		}
	}
}
func diagnose(v *client.VMDiagnostics) {
	if v.Status == "ErrorPvcNotFound" || v.Status == "DataVolumeError" {
		identify(v, "Current VM status", "", v.Status)
	}
	for _, e := range v.Events {
		if e.Type == "Warning" {
			identify(v, e.Source, e.Time, e.Reason+" "+e.Message)
		}
	}
	for _, c := range v.Conditions {
		if c.Status == "False" || c.Type == "Failure" && c.Status == "True" {
			identify(v, c.Source, c.Time, c.Reason+" "+c.Message)
		}
	}
}

// Metrics emits gauges only. Never turn absent observations into zero or
// include unbounded error text, request IDs or credentials in series labels.
func Metrics(s Snapshot) string {
	var b strings.Builder
	gauge := func(name string) { fmt.Fprintf(&b, "# TYPE clusterdesk_%s gauge\n", name) }
	gauge("inventory_warnings")
	fmt.Fprintf(&b, "clusterdesk_inventory_warnings %d\n", len(s.Warnings))
	for _, metric := range []struct {
		name  string
		value func(Node) *float64
		scale float64
	}{
		{"node_cpu_used_cores", func(n Node) *float64 { return n.CPUUsedCores }, 1},
		{"node_cpu_capacity_cores", func(n Node) *float64 { return n.CPUCores }, 1},
		{"node_memory_used_bytes", func(n Node) *float64 { return n.MemoryUsedGiB }, 1 << 30},
		{"node_memory_capacity_bytes", func(n Node) *float64 { return n.MemoryGiB }, 1 << 30},
	} {
		gauge(metric.name)
		for _, n := range s.Nodes {
			if x := metric.value(n); x != nil {
				fmt.Fprintf(&b, "clusterdesk_%s{node=%q,architecture=%q} %s\n", metric.name, n.Name, n.Arch, strconv.FormatFloat(*x*metric.scale, 'g', -1, 64))
			}
		}
	}
	gauge("vm_status")
	for _, v := range s.VMs {
		fmt.Fprintf(&b, "clusterdesk_vm_status{namespace=%q,vm=%q,status=%q,node=%q,guest_architecture=%q,host_architecture=%q} 1\n", v.Namespace, v.Name, v.Status, v.Node, v.GuestArch, v.HostArch)
	}
	gauge("disk_phase")
	for _, d := range s.Disks {
		fmt.Fprintf(&b, "clusterdesk_disk_phase{namespace=%q,disk=%q,phase=%q,storage_class=%q} 1\n", d.Namespace, d.Name, d.Phase, d.StorageClass)
	}
	gauge("bound_storage_requested_bytes")
	if s.BoundStorage != nil {
		for _, sc := range *s.BoundStorage {
			if sc.RequestedGiB != nil {
				fmt.Fprintf(&b, "clusterdesk_bound_storage_requested_bytes{storage_class=%q} %g\n", sc.Class, *sc.RequestedGiB*(1<<30))
			}
		}
	}
	return b.String()
}
