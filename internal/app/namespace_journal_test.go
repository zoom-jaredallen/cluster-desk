package app

import (
	"net/http"
	"strings"
	"testing"
)

func TestNamespaceProfilesMemoryOnly(t *testing.T) {
	lab := newSetupLab(t)
	d, a, err := OpenDesk("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	lab.server.Desk, lab.server.Activity = d, a
	out := setupRead(t, setupRoutes(lab.server), "review", setupRequest(), "blocked")
	if out.Token != "" || !strings.Contains(out.Message, "persistent") || len(lab.writes) != 0 {
		t.Fatal(out.State)
	}
}

func TestNamespaceProfilesActivity(t *testing.T) {
	lab := newSetupLab(t)
	lab.failLimits = true
	handler := lab.server.Handler()
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "localhost"
		r.Header.Set("X-ClusterDesk-Request", "1")
		handler.ServeHTTP(w, r)
	})
	in := setupRequest()
	created := setupChange(t, mux, in, "created")
	in.UID, in.RequestId = created.UID, created.RequestId
	setupChange(t, mux, in, "incomplete")
	setupChange(t, mux, in, "verified")
	in.RequestId = ""
	in.Overrides = map[string]string{"requests.storage": "30Gi"}
	updated := setupChange(t, mux, in, "verified")
	in.RequestId, in.Overrides, in.Rollback = updated.RequestId, nil, policyBool(true)
	setupChange(t, mux, in, "restored")
	entries := lab.server.Activity.list("", true)
	for _, want := range []string{"created/Namespace " + created.RequestId, "incomplete/LimitRange " + created.RequestId, "verified " + created.RequestId, "restored " + updated.RequestId} {
		found := false
		for _, entry := range entries {
			if entry.Namespace == "lab" && entry.Action == "POST /api/v1/namespace-setups/apply/"+want {
				found = true
			}
		}
		if !found {
			t.Errorf("missing outcome %s", want)
		}
	}
}
