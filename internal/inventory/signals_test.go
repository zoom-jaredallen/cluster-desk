package inventory

import (
	"clusterdesk.local/clusterdesk/api/client"
	"encoding/json"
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

func TestMigrationEvidenceSurvivesEventExpiry(t *testing.T) {
	var v diagnosticObject
	if err := json.Unmarshal([]byte(`{"status":{"migrationState":{"failed":true,"targetNode":"worker","endTimestamp":"2026-12-03T10:26:40Z","failureReason":"private marker Failed to put registers after init"}}}`), &v); err != nil {
		t.Fatal(err)
	}
	var report client.VMDiagnostics
	v.observeMigration(&report)
	if len(report.Findings) != 1 || report.Findings[0].Code != "kvm-register" || report.Findings[0].Source != "Last migration" || report.Findings[0].Time != "2026-12-03T10:26:40Z" || len(report.Conditions) != 1 || !strings.Contains(report.Conditions[0].Message, "worker") || strings.Contains(report.Conditions[0].Message, "private marker") {
		t.Fatalf("unexpected evidence %+v", report)
	}
	v.Status.MigrationState.Failed = false
	var healthy client.VMDiagnostics
	v.observeMigration(&healthy)
	if len(healthy.Findings)+len(healthy.Conditions) != 0 {
		t.Fatal("reported a successful transfer as failed")
	}
}

func TestMigrationOutcomes(t *testing.T) {
	for _, tc := range []struct{ reason, abort, code, condition string }{
		{"Client socket is closed", "", "migration-connection", "MigrationSucceeded"},
		{"unknown", "Failed", "migration", "MigrationSucceeded"},
		{"Client socket is closed: failed to put registers", "", "kvm-register", "MigrationSucceeded"},
		{"aborted", "Succeeded", "", "MigrationCancelled"},
	} {
		var v diagnosticObject
		if err := json.Unmarshal([]byte(`{"status":{"migrationState":{"failed":true,"abortStatus":"`+tc.abort+`","failureReason":"private marker `+tc.reason+`"}}}`), &v); err != nil {
			t.Fatal(err)
		}
		var r client.VMDiagnostics
		v.observeMigration(&r)
		diagnose(&r)
		data, _ := json.Marshal(r)
		if strings.Contains(string(data), "private marker") || len(r.Conditions) != 1 || r.Conditions[0].Type != tc.condition {
			t.Errorf("%s", data)
		}
		if tc.code == "" {
			if len(r.Findings) != 0 || r.Conditions[0].Status != "True" {
				t.Errorf("%s", data)
			}
		} else if len(r.Findings) != 1 || r.Findings[0].Code != tc.code || r.Findings[0].NextStep == "" {
			t.Errorf("%s", data)
		}
		r.Findings = make([]client.DiagnosticFinding, 12)
		v.observeMigration(&r)
		if len(r.Findings) != 12 {
			t.Fatal("exceeded report limit")
		}
	}
}

func TestMissingClaimTakesPriorityOverGenericSchedulingAdvice(t *testing.T) {
	report := client.VMDiagnostics{Status: "ErrorPvcNotFound", Conditions: []client.VMCondition{
		{Source: "Instance", Status: "False", Reason: "Unschedulable", Message: "PVC lab/data does not exist, waiting for it to appear"},
		{Source: "Instance", Status: "False", Reason: "FailedPvcNotFound"},
	}}
	diagnose(&report)
	if len(report.Findings) != 2 || report.Findings[0].Code != "missing-claim" || report.Findings[1].Code != "missing-claim" {
		t.Fatalf("unexpected advice %+v", report.Findings)
	}
}
