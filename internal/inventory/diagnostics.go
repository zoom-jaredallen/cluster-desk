package inventory

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

// Decode only status and ownership fields. VM templates can include initialization data.
type diagnosticObject struct {
	Metadata struct {
		UID, Name       string
		OwnerReferences []ownerReference
	}
	Spec   struct{ NodeName string }
	Status struct {
		PrintableStatus, NodeName, Phase         string
		ContainerStatuses, InitContainerStatuses []containerState
		GuestOSInfo                              struct{ PrettyName, Name, Version string }
		Interfaces                               []struct {
			IPAddress   string
			IPAddresses []string
		}
		MigrationState struct {
			Failed                                               bool
			MigrationUID, StartTimestamp                         string
			FailureReason, TargetNode, EndTimestamp, AbortStatus string
		}
		StartFailure struct {
			ConsecutiveFailCount                  int
			LastFailedVMIUID, RetryAfterTimestamp string
		}
		Conditions []struct{ Type, Status, Reason, Message, LastTransitionTime string }
	}
}

func (o diagnosticObject) ownedBy(kind, uid string) bool {
	for _, owner := range o.Metadata.OwnerReferences {
		if owner.Controller && strings.HasPrefix(owner.APIVersion, "kubevirt.io/") && owner.Kind == kind && owner.UID == uid && uid != "" {
			return true
		}
	}
	return false
}

func boundedMessage(s string) string {
	const limit = 2048
	if len(s) <= limit {
		return s
	}
	return strings.ToValidUTF8(s[:limit], "") + "…"
}

func (o diagnosticObject) conditions(source string) []client.VMCondition {
	var result []client.VMCondition
	for _, c := range o.Status.Conditions {
		result = append(result, client.VMCondition{Source: source, Type: c.Type, Status: c.Status, Reason: c.Reason, Message: boundedMessage(c.Message), Time: c.LastTransitionTime})
	}
	return result
}

type diagnosticReader struct {
	ctx      context.Context
	http     *http.Client
	base, ns string
	report   *client.VMDiagnostics
}

func (d diagnosticReader) optional(path, label string, dest any) bool {
	err := kube.JSON(d.ctx, d.http, "GET", d.base+path, "", nil, dest)
	if err == nil {
		return true
	}
	reason := "unavailable"
	var status *kube.Error
	if errors.As(err, &status) {
		if status.Code == 404 && label == "Guest instance" {
			return false
		}
		if status.Code == 403 {
			reason = "access denied"
		}
	}
	warning := label + ": " + reason
	if !slices.Contains(d.report.Warnings, warning) {
		d.report.Warnings = append(d.report.Warnings, warning)
	}
	return false
}

func (d diagnosticReader) events(uid, source string) {
	if uid == "" {
		return
	}
	var list struct {
		Metadata struct{ Continue string }
		Items    []struct {
			InvolvedObject           struct{ UID string }
			Metadata                 struct{ CreationTimestamp time.Time }
			Type, Reason, Message    string
			Count                    int
			EventTime, LastTimestamp time.Time
			Series                   struct {
				Count            int
				LastObservedTime time.Time
			}
		}
	}
	path := "/api/v1/namespaces/" + d.ns + "/events?limit=100&fieldSelector=" + url.QueryEscape("involvedObject.uid="+uid)
	if !d.optional(path, "Events", &list) {
		return
	}
	if list.Metadata.Continue != "" {
		d.report.Warnings = append(d.report.Warnings, source+" events exceeded the 100-record retrieval limit.")
	}
	for _, e := range list.Items {
		if e.InvolvedObject.UID != uid {
			continue
		}
		observed := e.Series.LastObservedTime
		if observed.IsZero() {
			observed = e.LastTimestamp
		}
		if observed.IsZero() {
			observed = e.EventTime
		}
		if observed.IsZero() {
			observed = e.Metadata.CreationTimestamp
		}
		stamp := ""
		if !observed.IsZero() {
			stamp = observed.UTC().Format(time.RFC3339)
		}
		d.report.Events = append(d.report.Events, client.VMEvent{Source: source, Time: stamp, Type: e.Type, Reason: e.Reason, Message: boundedMessage(e.Message), Count: max(1, e.Count, e.Series.Count)})
	}
}

func (d diagnosticReader) usage(pod *client.Launcher) {
	var metrics struct {
		Timestamp  string
		Containers []struct{ Usage map[string]string }
	}
	path := "/apis/metrics.k8s.io/v1beta1/namespaces/" + d.ns + "/pods/" + pod.Name
	if !d.optional(path, "Launcher metrics", &metrics) || len(metrics.Containers) == 0 {
		return
	}
	total := func(resource string, divisor float64) *float64 {
		var sum float64
		for _, container := range metrics.Containers {
			value := quantity(container.Usage[resource], divisor)
			if value == nil {
				return nil
			}
			sum += *value
		}
		return &sum
	}
	pod.CPUCores = total("cpu", 1)
	pod.MemoryMiB = total("memory", 1<<20)
	pod.SampledAt = metrics.Timestamp
}

// KubeVirt keeps the last migration result on the running instance even
// after warning events expire. Do not mistake a target failure for a failed VM.
func (o diagnosticObject) observeMigration(report *client.VMDiagnostics) {
	m := o.Status.MigrationState
	if m.AbortStatus == "Succeeded" {
		report.Conditions = append(report.Conditions, client.VMCondition{Source: "Last migration", Type: "MigrationCancelled", Status: "True", Reason: "AbortSucceeded", Time: m.EndTimestamp, Message: "KubeVirt confirmed cancellation. Check the current host and guest connectivity."})
		return
	}
	if !m.Failed {
		return
	}
	msg := "The last migration failed."
	if m.TargetNode != "" {
		msg = "The last migration to " + m.TargetNode + " failed."
	}
	report.Conditions = append(report.Conditions, client.VMCondition{Source: "Last migration", Type: "MigrationSucceeded", Status: "False", Reason: "MigrationFailed", Time: m.EndTimestamp, Message: boundedMessage(msg + " Check the current host and Live operations before retrying.")})
	identify(report, "Last migration", m.EndTimestamp, m.FailureReason)
	if len(report.Findings) >= maxFindings || slices.ContainsFunc(report.Findings, func(f client.DiagnosticFinding) bool { return f.Source == "Last migration" }) {
		return
	}
	f := client.DiagnosticFinding{Source: "Last migration", Time: m.EndTimestamp, Code: "migration", Title: "The last migration failed", NextStep: "Verify the current host and guest connectivity. Compare source and destination launcher events at the time of the move before retrying."}
	if strings.Contains(strings.ToLower(m.FailureReason), "client socket is closed") {
		f.Code = "migration-connection"
		f.Title = "The migration client connection closed"
		f.NextStep += " Check both launchers for earlier errors. The closed socket alone does not identify the cause."
	}
	report.Findings = append(report.Findings, f)
}

func (d diagnosticReader) instance(vmi diagnosticObject) (unstable bool) {
	report := d.report
	report.Node = vmi.Status.NodeName
	os := vmi.Status.GuestOSInfo
	report.GuestOS = os.PrettyName
	if report.GuestOS == "" {
		report.GuestOS = strings.TrimSpace(os.Name + " " + os.Version)
	}
	for _, nic := range vmi.Status.Interfaces {
		for _, address := range append(nic.IPAddresses, nic.IPAddress) {
			if address != "" && !slices.Contains(report.Addresses, address) {
				report.Addresses = append(report.Addresses, address)
			}
		}
	}
	report.Conditions = append(report.Conditions, vmi.conditions("Instance")...)
	vmi.observeMigration(report)

	var pods struct{ Items []diagnosticObject }
	path := "/api/v1/namespaces/" + d.ns + "/pods?limit=10&labelSelector=" + url.QueryEscape("kubevirt.io/created-by="+vmi.Metadata.UID)
	if !d.optional(path, "Launcher pods", &pods) {
		return true
	}
	for _, p := range pods.Items {
		if !p.ownedBy("VirtualMachineInstance", vmi.Metadata.UID) || !kube.Name(p.Metadata.Name) {
			continue
		}
		pod := client.Launcher{UID: p.Metadata.UID, Name: p.Metadata.Name, Node: p.Spec.NodeName, Phase: p.Status.Phase}
		if pod.Phase == "Running" || pod.Phase == "" {
			d.usage(&pod)
		}
		for _, state := range append(p.Status.InitContainerStatuses, p.Status.ContainerStatuses...) {
			state.observe(report, p.Metadata.Name)
			if state.State.Waiting != nil || state.RestartCount > 0 {
				unstable = true
			}
		}
		report.Launchers = append(report.Launchers, pod)
		report.Conditions = append(report.Conditions, p.conditions(pod.Name)...)
	}
	return unstable
}

// Only a single, healthy launcher qualifies. Metrics and sampling times change
// on every read. Identity, placement, conditions and migration transitions must
// invalidate a hint even when the printable VM status still says Running.
func eventRevision(r *client.VMDiagnostics, instance diagnosticObject) string {
	m := instance.Status.MigrationState
	if r.Status != "Running" || instance.Status.Phase != "Running" || instance.Metadata.UID == "" ||
		r.Failures != 0 || r.RetryAt != "" || r.LastFailedInstanceUID != "" ||
		len(r.Launchers) != 1 || len(r.Warnings) != 0 || len(r.Findings) != 0 ||
		m.Failed || (m.EndTimestamp == "" && (m.TargetNode != "" || m.MigrationUID != "" || m.StartTimestamp != "")) {
		return ""
	}
	pod := r.Launchers[0]
	if pod.Phase != "Running" || pod.UID == "" {
		return ""
	}
	for _, c := range r.Conditions {
		switch c.Type {
		case "Ready", "Synchronized", "ContainersReady", "PodScheduled", "Initialized":
			if c.Status != "True" {
				return ""
			}
		case "Container exit":
			return ""
		case "Failure", "Paused":
			if c.Status != "False" {
				return ""
			}
		}
	}
	data, err := json.Marshal([]any{r.Namespace, r.Name, r.UID, r.Node, instance.Metadata.UID, m, pod.Name, pod.UID, pod.Node, r.Conditions})
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func Diagnostics(ctx context.Context, c *http.Client, base, ns, name, uid, previousRevision string) (client.VMDiagnostics, error) {
	report := client.VMDiagnostics{Namespace: ns, Name: name, UID: uid, Addresses: []string{}, Conditions: []client.VMCondition{}, Events: []client.VMEvent{}, Launchers: []client.Launcher{}, Warnings: []string{}}
	if uid == "" {
		return report, kube.E(400, "Select a VM with a known UID")
	}
	root := "/apis/kubevirt.io/v1/namespaces/" + ns
	var vm diagnosticObject
	if err := kube.JSON(ctx, c, "GET", base+root+"/virtualmachines/"+name, "", nil, &vm); err != nil {
		return report, err
	}
	if vm.Metadata.UID != uid {
		return report, kube.E(409, "The VM was replaced. Reopen its details.")
	}
	report.Status = vm.Status.PrintableStatus
	report.Conditions = append(report.Conditions, vm.conditions("VM")...)
	failure := vm.Status.StartFailure
	report.Failures = failure.ConsecutiveFailCount
	report.LastFailedInstanceUID = failure.LastFailedVMIUID
	report.RetryAt = failure.RetryAfterTimestamp
	// Bound the combined optional reads so a slow metrics API cannot hold the drawer open indefinitely.
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	d := diagnosticReader{ctx: ctx, http: c, base: base, ns: ns, report: &report}
	var instance diagnosticObject
	owned := d.optional(root+"/virtualmachineinstances/"+name, "Guest instance", &instance) && instance.ownedBy("VirtualMachine", uid)
	if owned {
		unstable := d.instance(instance)
		if !unstable {
			report.EventRevision = eventRevision(&report, instance)
		}
	}
	if previousRevision != "" && previousRevision == report.EventRevision {
		report.EventsDeferred = new(true)
	} else {
		d.events(uid, "VM")
		if owned {
			d.events(instance.Metadata.UID, "Instance")
			for _, pod := range report.Launchers {
				d.events(pod.UID, pod.Name)
			}
		}
		if failure.LastFailedVMIUID != "" && failure.LastFailedVMIUID != instance.Metadata.UID {
			d.events(failure.LastFailedVMIUID, "Previous launch")
		}
	}
	slices.SortStableFunc(report.Events, func(a, b client.VMEvent) int { return strings.Compare(b.Time, a.Time) })
	report.Events = report.Events[:min(30, len(report.Events))]
	diagnose(&report)
	if len(report.Warnings) != 0 || len(report.Findings) != 0 || slices.ContainsFunc(report.Events, func(e client.VMEvent) bool { return e.Type == "Warning" }) {
		report.EventRevision = ""
	}
	report.SampledAt = time.Now().UTC().Format(time.RFC3339)
	return report, nil
}
