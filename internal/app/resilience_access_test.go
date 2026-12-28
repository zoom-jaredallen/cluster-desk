package app

import (
	"context"
	"net/http/httptest"
	"testing"
)

func TestResilienceWritePermissions(t *testing.T) {
	for _, tc := range []struct {
		route, flag string
		global      bool
	}{
		{"namespaces/{ns}/image-updates/", "CLUSTERDESK_IMAGE_UPDATES", false},
		{"namespaces/{ns}/stacks/", "CLUSTERDESK_APPLICATION_STACKS", false},
		{"namespaces/{ns}/protection/", "CLUSTERDESK_WORKLOAD_PROTECTION", false},
		{"namespaces/{ns}/operations/resource-advice/", "CLUSTERDESK_RESOURCE_ADVICE", true},
		{"operations/evacuations/", "CLUSTERDESK_EVACUATIONS", true},
	} {
		t.Run(tc.flag, func(t *testing.T) {
			for _, op := range []string{"review", "apply"} {
				p := "POST /api/v1/" + tc.route + op
				s := &Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}, allAdmins: true}}
				t.Setenv("CLUSTERDESK_NODE_MAINTENANCE", "true")
				t.Setenv(tc.flag, "")
				check := func(role, ns string, want bool) {
					t.Helper()
					r := httptest.NewRequest("POST", "/", nil)
					r.SetPathValue("ns", ns)
					r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{"person", role}))
					if s.permitWrite(r, p) != want {
						t.Errorf("%s for %s in %s with allAdmins=%t: want permitted=%t", p, role, ns, s.Managed.allAdmins, want)
					}
				}
				check("administrator", "lab", false)
				t.Setenv(tc.flag, "true")
				check("administrator", "lab", true)
				check("viewer", "lab", false)
				check("operator", "lab", false)
				s.Managed.allAdmins = false
				check("administrator", "lab", !tc.global)
				check("administrator", "other", false)
				s.Managed.allAdmins = true
				if tc.flag == "CLUSTERDESK_EVACUATIONS" {
					t.Setenv("CLUSTERDESK_NODE_MAINTENANCE", "")
					check("administrator", "lab", false)
				}
				s.Writes = false
				check("administrator", "lab", false)
			}
		})
	}
}
