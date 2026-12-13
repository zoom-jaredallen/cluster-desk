package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"strings"
	"testing"
)

func TestViewerGrantBoundaries(t *testing.T) {
	plan := client.ExtensionPlan{Candidate: &client.ExtensionInfo{Name: "widgets", Digest: strings.Repeat("a", 64)}, Dependencies: []client.ApplicationDependency{{Group: "widgets.example.org", Resource: "widgets", State: "denied"}, {Group: "widgets.example.org", Resource: "existing", State: "allowed"}}}
	if err := viewerAccess(&plan, "lab", "cluster-desk", "desk"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan.RbacYaml, "kind: RoleBinding") || strings.Contains(plan.RbacYaml, "ClusterRole") || !strings.Contains(plan.RbacYaml, "- list") || strings.Contains(plan.RbacYaml, "existing") {
		t.Fatal(plan.RbacYaml)
	}
	for _, state := range []string{"unknown", "missing", "allowed"} {
		plan.RbacYaml = ""
		plan.Dependencies[0].State = state
		viewerAccess(&plan, "lab", "cluster-desk", "desk")
		if plan.RbacYaml != "" {
			t.Fatal(state)
		}
	}
	if viewerAccess(&plan, "*", "cluster-desk", "desk") == nil {
		t.Fatal("invalid namespace")
	}
}

func TestViewerUpgradeReviewDoesNotRevokeOrExpand(t *testing.T) {
	current := &client.ExtensionInfo{Name: "widgets", Digest: strings.Repeat("a", 64), Verified: true}
	candidate := &client.ExtensionInfo{Name: "widgets", Digest: strings.Repeat("b", 64), Verified: true}
	for _, tc := range []struct {
		ns, account, state string
		export, retire     bool
	}{
		{"", "desk", "denied", false, false}, {"lab", "", "denied", false, false}, {"lab", "desk", "unknown", false, true}, {"lab", "desk", "denied", true, true}, {"lab", "desk", "allowed", false, true},
	} {
		plan := client.ExtensionPlan{Current: current, Candidate: candidate, Dependencies: []client.ApplicationDependency{{Group: "widgets.example.org", Resource: "widgets", State: tc.state}}}
		if err := viewerAccess(&plan, tc.ns, "host", tc.account); err != nil {
			t.Fatal(err)
		}
		if (plan.RbacYaml != "") != tc.export || (plan.RetireGrant != "") != tc.retire {
			t.Fatalf("unexpected access for %+v", tc)
		}
		if tc.export && (strings.Contains(plan.RbacYaml, plan.RetireGrant) || !strings.Contains(plan.RbacYaml, "namespace: lab") || !strings.Contains(plan.RbacYaml, "namespace: host") || strings.Contains(plan.RbacYaml, "ClusterRole")) {
			t.Fatal("unsafe upgrade proposal")
		}
	}
}
