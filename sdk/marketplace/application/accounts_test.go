package application

import (
	core "k8s.io/api/core/v1"
	"testing"
)

func TestDistinctWorkloadAccounts(t *testing.T) {
	off := false
	inv := inventory{accounts: map[string]bool{"worker": true, "server": false},
		pods: []core.PodTemplateSpec{{Spec: core.PodSpec{ServiceAccountName: "worker"}}, {Spec: core.PodSpec{ServiceAccountName: "server", AutomountServiceAccountToken: &off}}}}
	if !inv.tokenlessAccounts() {
		t.Fatal("distinct tokenless identities")
	}
	inv.pods[1].Spec.AutomountServiceAccountToken = nil
	if inv.tokenlessAccounts() {
		t.Fatal("implicit token")
	}
	inv.pods[1].Spec.ServiceAccountName = "worker"
	if inv.tokenlessAccounts() {
		t.Fatal("orphaned identity")
	}
	inv.pods[1].Spec.ServiceAccountName = "default"
	if inv.tokenlessAccounts() {
		t.Fatal("default identity")
	}
}
