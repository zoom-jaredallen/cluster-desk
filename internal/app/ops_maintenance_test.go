package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

const scheduleRoute = "POST /api/v1/operations/node-scheduling"

func TestOperationsAccess(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		t.Setenv("CLUSTERDESK_NODE_MAINTENANCE", fmt.Sprint(enabled))
		for _, all := range []bool{false, true} {
			for _, role := range []string{"administrator", "operator", "viewer"} {
				s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}, allAdmins: all}}
				r := httptest.NewRequest("POST", "/", nil).WithContext(context.WithValue(context.Background(), principalKey{}, principal{"user", role}))
				if s.permitWrite(r, scheduleRoute) != (enabled && all && role == "administrator") {
					t.Fatalf("node scope %s %v %v", role, all, enabled)
				}
				for _, ns := range []string{"lab", "another"} {
					r.SetPathValue("ns", ns)
					if s.permitWrite(r, "POST /api/v1/namespaces/{ns}/operations/limits") != (role == "administrator" && (all || ns == "lab")) {
						t.Fatalf("policy scope %s %s", role, ns)
					}
				}
			}
		}
	}
}

func TestOperationsNodeScheduling(t *testing.T) {
	for _, tc := range []string{"cordon", "uncordon", "replaced", "foreign", "evacuation", "stale", "admission mutation", "actor", "cancel", "denied", "disabled"} {
		t.Run(tc, func(t *testing.T) {
			t.Setenv("CLUSTERDESK_NODE_MAINTENANCE", fmt.Sprint(tc != "disabled"))
			writes, previews, reads := 0, 0, 0
			version := "1"
			action := "cordon"
			if tc == "evacuation" {
				action = "uncordon"
			}
			if tc == "uncordon" {
				action = tc
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if r.URL.Path != "/api/v1/nodes/worker" || r.Header.Get("Authorization") == "" {
					t.Error("unexpected request")
					w.WriteHeader(404)
					return
				}
				unscheduled := action == "uncordon"
				labels := map[string]string{"keep": "me"}
				var annotations map[string]string
				if tc == "evacuation" {
					annotations = map[string]string{"clusterdesk.local/evacuation-run": "run-1"}
				}
				if tc == "foreign" {
					labels["helm.sh/chart"] = "external"
				}
				if r.Method == "PATCH" {
					var patch map[string]any
					if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
						t.Error(err)
						return
					}
					want := fmt.Sprintf(`{"metadata":{"resourceVersion":"%s","uid":"u1"},"spec":{"unschedulable":%t}}`, version, !unscheduled)
					got, _ := json.Marshal(patch)
					if string(got) != want || r.Header.Get("Content-Type") != "application/merge-patch+json" {
						t.Errorf("unsafe patch %s", got)
					}
					if r.URL.Query().Get("dryRun") == "All" {
						previews++
					} else {
						writes++
					}
					if tc == "denied" {
						w.WriteHeader(403)
						fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","code":403,"reason":"Forbidden","message":"PRIVATE"}`)
						return
					}
					if tc == "admission mutation" {
						labels["injected"] = "yes"
					}
					unscheduled = !unscheduled
				} else {
					reads++
				}
				json.NewEncoder(w).Encode(map[string]any{"kind": "Node", "apiVersion": "v1", "metadata": map[string]any{"name": "worker", "uid": "u1", "resourceVersion": version, "labels": labels, "annotations": annotations}, "spec": map[string]any{"unschedulable": unscheduled}})
			}))
			defer upstream.Close()
			registry, _ := modules.New("")
			s := Server{Mode: "cluster", Writes: true, Modules: registry, Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}
			h := s.Handler()
			uid := "u1"
			if tc == "replaced" {
				uid = "old"
			}
			body := map[string]any{"name": "worker", "targetUid": uid, "operation": action}
			call := func(actor string, expected int) map[string]any {
				raw, _ := json.Marshal(body)
				r := httptest.NewRequest("POST", "/api/v1/operations/node-scheduling", strings.NewReader(string(raw)))
				r.Header.Set("Authorization", "Bearer "+actor)
				r.Header.Set("X-ClusterDesk-Request", "1")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != expected || strings.Contains(w.Body.String(), "PRIVATE") {
					t.Fatalf("wanted %d got %d %s", expected, w.Code, w.Body)
				}
				var out map[string]any
				json.Unmarshal(w.Body.Bytes(), &out)
				return out
			}
			switch tc {
			case "disabled":
				call("one", 403)
				if reads != 0 {
					t.Error("read despite gate")
				}
			case "denied":
				call("one", 403)
			case "evacuation", "foreign", "replaced", "admission mutation":
				call("one", 409)
			default:
				out := call("one", 200)
				if previews != 1 || writes != 0 || out["state"] != "review" {
					t.Fatal("invalid review")
				}
				body["confirm"] = map[string]any{"name": "worker", "token": out["token"], "expires": out["expires"]}
				switch tc {
				case "cancel": // No apply. The preview must be side-effect free.
				case "actor":
					call("two", 409)
				case "stale":
					version = "2"
					call("one", 409)
				default:
					if call("one", 202)["state"] != "accepted" || previews != 2 || writes != 1 {
						t.Fatal("expected one reviewed change")
					}
					events := s.Activity.list("", true)
					if len(events) != 2 || events[0].Resource != "worker" || events[0].Action != scheduleRoute+"/"+action+"/apply" || events[1].Action != scheduleRoute+"/"+action+"/review" {
						t.Fatal(events)
					}
					return
				}
			}
			if writes != 0 {
				t.Fatal("unexpected write")
			}
		})
	}
}
