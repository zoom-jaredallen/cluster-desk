package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

const recoveryVMs = "/apis/kubevirt.io/v1/namespaces/lab/virtualmachines/"
const recoverySnapshots = "/apis/snapshot.kubevirt.io/v1beta1/namespaces/lab/virtualmachinesnapshots"
const recoveryClones = "/apis/clone.kubevirt.io/v1beta1/namespaces/lab/virtualmachineclones"
const savedSnapshot = `{"metadata":{"name":"saved","uid":"snap-id"},"spec":{"source":{"apiGroup":"kubevirt.io","kind":"VirtualMachine","name":"guest"}},"status":{"phase":"Succeeded","sourceUID":"original","readyToUse":true,"snapshotVolumes":{"excludedVolumes":["seed"]}}}`

func serveRecovery(t *testing.T, uid, body string, writes bool, upstream http.HandlerFunc) *httptest.ResponseRecorder {
	t.Helper()
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer caller" {
			t.Error("missing caller identity")
		}
		if r.Method == "GET" && r.URL.Path == recoveryVMs+"guest" {
			w.Write([]byte(editableGuest))
			return
		}
		upstream(w, r)
	}))
	defer api.Close()
	s := Server{Mode: "cluster", Writes: writes, Cluster: &kube.Connection{Base: api.URL, Transport: http.DefaultTransport}}
	method := "GET"
	if body != "" {
		method = "POST"
	}
	r := httptest.NewRequest(method, "/api/v1/namespaces/lab/vms/guest/recovery", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer caller")
	r.Header.Set("X-ClusterDesk-Request", "1")
	r.Header.Set("X-ClusterDesk-VM-UID", uid)
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

func TestRecoverySubmit(t *testing.T) {
	const restore = `{"action":"restore","name":"copy","snapshot":"saved","snapshotUID":"snap-id"}`
	clone := strings.Replace(restore, "restore", "clone", 1)
	for _, tc := range []struct {
		name, body, uid, replace, with string
		target, want                   int
	}{
		{"snapshot", `{"action":"snapshot","name":"saved"}`, "original", "", "", 404, 202},
		{"clone", clone, "original", "", "", 404, 202},
		{"restore", restore, "original", "", "", 404, 202},
		{"wrong VM", clone, "new", "", "", 404, 409},
		{"missing identity", clone, "", "", "", 404, 400},
		{"read only", clone, "original", "", "", 404, 403},
		{"occupied", clone, "original", "", "", 200, 409},
		{"cannot check target", restore, "original", "", "", 403, 403},
		{"same target", strings.Replace(restore, "copy", "guest", 1), "original", "", "", 404, 400},
		{"stale snapshot", restore, "original", "snap-id", "new", 404, 409},
		{"other VM identity", restore, "original", "original", "different", 404, 409},
		{"other source", restore, "original", "guest", "other", 404, 409},
		{"temporary clone snapshot", restore, "original", `"uid":"snap-id"`, `"uid":"snap-id","ownerReferences":[{"apiVersion":"clone.kubevirt.io/v1beta1","kind":"VirtualMachineClone","controller":true}]`, 404, 409},
		{"not ready", restore, "original", "true", "false", 404, 409},
		{"failed", restore, "original", "Succeeded", "Failed", 404, 409},
		{"deleting", restore, "original", `"uid"`, `"deletionTimestamp":"now","uid"`, 404, 409},
		{"bad name", strings.Replace(clone, "copy", "../copy", 1), "original", "", "", 404, 400},
		{"bad action", strings.Replace(clone, "clone", "delete", 1), "original", "", "", 404, 400},
		{"missing snapshot identity", `{"action":"restore","name":"copy","snapshot":"saved"}`, "original", "", "", 404, 400},
		{"temporary source forbidden", `{"action":"clone","name":"copy"}`, "original", "", "", 404, 409},
		{"arbitrary patches", `{"action":"clone","name":"copy","patches":[]}`, "original", "", "", 404, 400},
		{"denied create", clone, "original", "", "", 404, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			posts := 0
			w := serveRecovery(t, tc.uid, tc.body, tc.name != "read only", func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET " + recoveryVMs + "copy":
					w.WriteHeader(tc.target)
					w.Write([]byte("{}"))
				case "GET " + recoverySnapshots + "/saved":
					w.Write([]byte(strings.Replace(savedSnapshot, tc.replace, tc.with, 1)))
				case "POST " + recoverySnapshots, "POST " + recoveryClones:
					posts++
					if tc.name == "denied create" {
						w.WriteHeader(403)
						return
					}
					var obj struct {
						APIVersion, Kind string
						Metadata         struct {
							Name        string
							Annotations map[string]string
						}
						Spec struct {
							Source, Target struct{ APIGroup, Kind, Name string }
						}
					}
					if err := json.NewDecoder(r.Body).Decode(&obj); err != nil {
						t.Error(err)
					}
					if obj.Metadata.Annotations["clusterdesk.local/source-vm-uid"] != "original" {
						t.Error("operation lacks source identity")
					}
					source := obj.Spec.Source
					if tc.name != "snapshot" {
						if source.Kind != "VirtualMachineSnapshot" || source.APIGroup != "snapshot.kubevirt.io" || source.Name != "saved" {
							t.Errorf("snapshot source: %+v", source)
						}
					} else if source.Kind != "VirtualMachine" || source.APIGroup != "kubevirt.io" || source.Name != "guest" {
						t.Errorf("VM source: %+v", source)
					}
					if tc.name == "snapshot" {
						if r.URL.Path != recoverySnapshots || obj.Kind != "VirtualMachineSnapshot" || obj.APIVersion != "snapshot.kubevirt.io/v1beta1" || obj.Metadata.Name != "saved" || obj.Spec.Target.Name != "" {
							t.Errorf("snapshot: %+v", obj)
						}
					} else if r.URL.Path != recoveryClones || obj.Kind != "VirtualMachineClone" || obj.APIVersion != "clone.kubevirt.io/v1beta1" || obj.Spec.Target.Name != "copy" || obj.Spec.Target.APIGroup != "kubevirt.io" || obj.Spec.Target.Kind != "VirtualMachine" {
						t.Errorf("copy: %+v", obj)
					}
					w.WriteHeader(201)
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL)
				}
			})
			if w.Code != tc.want || (posts == 1) != (tc.want == 202 || tc.name == "denied create") || posts > 1 {
				t.Fatalf("status %d, %d writes, %s", w.Code, posts, w.Body)
			}
		})
	}
}

func TestRecoveryList(t *testing.T) {
	for _, code := range []int{200, 403, 404} {
		w := serveRecovery(t, "original", "", false, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case recoverySnapshots:
				w.Write([]byte(`{"items":[` + savedSnapshot + "," + strings.Replace(strings.Replace(savedSnapshot, "original", "old-id", 1), "saved", "unrelated", 1) + `]}`))
			case recoveryClones:
				w.WriteHeader(code)
				w.Write([]byte(`{"items":[{"metadata":{"name":"copy","uid":"op","annotations":{"clusterdesk.local/source-vm-uid":"original"}},"spec":{"source":{"kind":"VirtualMachineSnapshot","name":"saved"},"target":{"name":"copy"}},"status":{"phase":"Failed","conditions":[{"type":"Ready","status":"False","reason":"Storage failed"}]}}]}`))
			default:
				t.Errorf("unexpected %s", r.URL)
			}
		})
		body := w.Body.String()
		if w.Code != 200 || !strings.Contains(body, `"restorable":true`) || !strings.Contains(body, "seed") || strings.Contains(body, "unrelated") {
			t.Fatalf("snapshot listing %d %s", w.Code, body)
		}
		if code == 200 && (!strings.Contains(body, "Storage failed") || !strings.Contains(body, `"action":"restore"`)) {
			t.Fatal(body)
		}
		if code != 200 && !strings.Contains(body, "cloneIssue") {
			t.Fatal(body)
		}
	}
}

func TestRecoveryPendingAndPagination(t *testing.T) {
	pages := 0
	w := serveRecovery(t, "original", "", false, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case recoverySnapshots:
			pages++
			if pages == 1 {
				w.Write([]byte(`{"metadata":{"continue":"next+/="},"items":[]}`))
				return
			}
			if pages != 2 || r.URL.Query().Get("continue") != "next+/=" {
				t.Errorf("unexpected page %d %s", pages, r.URL)
			}
			w.Write([]byte(`{"items":[{"metadata":{"name":"waiting","uid":"pending","annotations":{"clusterdesk.local/source-vm-uid":"original"}},"spec":{"source":{"apiGroup":"kubevirt.io","kind":"VirtualMachine","name":"guest"}}}]}`))
		case recoveryClones:
			w.Write([]byte(`{"items":[]}`))
		default:
			t.Errorf("unexpected %s", r.URL)
		}
	})
	if w.Code != 200 || pages != 2 || !strings.Contains(w.Body.String(), `"phase":"Pending"`) || !strings.Contains(w.Body.String(), `"restorable":false`) {
		t.Fatal(w.Code, w.Body)
	}
}

func TestDisklessDirectClone(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET " + recoveryVMs + "guest":
			w.Write([]byte(`{"metadata":{"uid":"original"},"spec":{"template":{"spec":{"domain":{"devices":{}}}}}}`))
		case "GET " + recoveryVMs + "copy":
			w.WriteHeader(404)
		case "POST " + recoveryClones:
			w.WriteHeader(201)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	h := (&Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}).Handler()
	r := httptest.NewRequest("POST", "/api/v1/namespaces/lab/vms/guest/recovery", strings.NewReader(`{"action":"clone","name":"copy"}`))
	r.Header.Set("Authorization", "Bearer caller")
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-ClusterDesk-Request", "1")
	r.Header.Set("X-ClusterDesk-VM-UID", "original")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body.String())
	}
}
