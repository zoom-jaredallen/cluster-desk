package inventory

import (
	"clusterdesk.local/clusterdesk/api/client"
	"strings"
	"testing"
)

func TestEvidence(t *testing.T) {
	report := client.VMDiagnostics{Events: []client.VMEvent{{Source: "Previous launch", Type: "Warning", Reason: "SyncFailed", Message: "demuxed regs mismatch: Failed to put registers after init"}, {Source: "Instance", Type: "Warning", Reason: "FailedScheduling", Message: "insufficient memory"}, {Source: "Instance", Type: "Warning", Reason: "FailedMount"}, {Source: "Instance", Type: "Normal", Reason: "FailedMount"}}}
	diagnose(&report)
	if len(report.Findings) != 3 || report.Findings[0].Code != "kvm-register" || report.Findings[0].Source != "Previous launch" || report.Findings[1].Code != "placement" || report.Findings[2].Code != "volume" {
		t.Fatalf("%+v", report.Findings)
	}
}
func TestMetricSamples(t *testing.T) {
	value := 1.25
	out := Metrics(Snapshot{Nodes: []Node{{Name: "arm", Arch: "arm64", CPUUsedCores: &value}}, VMs: []VM{{Namespace: "lab", Name: "demo", Status: "Running"}}, Warnings: []string{"private detail"}})
	for _, s := range []string{"clusterdesk_inventory_warnings 1", `clusterdesk_node_cpu_used_cores{node="arm",architecture="arm64"} 1.25`, `namespace="lab",vm="demo"`} {
		if !strings.Contains(out, s) {
			t.Error(s, out)
		}
	}
	if strings.Contains(out, "private detail") || strings.Contains(out, "memory_used_bytes{") {
		t.Fatal(out)
	}
}

func TestTerminationEvidenceOmitsRawText(t *testing.T) {
	var report client.VMDiagnostics
	state := containerState{Name: "compute", RestartCount: 3}
	state.LastState.Terminated = &termination{ExitCode: 1, Reason: "Error", Message: "private marker Failed to put registers after init"}
	state.observe(&report, "launcher")
	if len(report.Findings) != 1 || report.Findings[0].Code != "kvm-register" || len(report.Conditions) != 1 || strings.Contains(report.Conditions[0].Message, "private marker") {
		t.Fatalf("unexpected report %+v", report)
	}
}
