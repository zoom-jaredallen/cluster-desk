package storage

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	cdi "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

func TestProfileUploadPreflight(t *testing.T) {
	for _, tc := range []struct {
		title, sets string
		code        int
		want        bool
	}{
		{"missing", "[]", 200, false},
		{"access absent", `[{"volumeMode":"Filesystem"}]`, 200, false},
		{"volume absent", `[{"accessModes":["ReadWriteOnce"]}]`, 200, false},
		{"read only", `[{"accessModes":["ReadOnlyMany"],"volumeMode":"Filesystem"}]`, 200, false},
		{"denied", "[]", 403, false},
		{"writable", `[{"accessModes":["ReadWriteMany"],"volumeMode":"Block"}]`, 200, true},
	} {
		t.Run(tc.title, func(t *testing.T) {
			writes := 0
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method + " " + r.URL.Path {
				case "GET /apis/cdi.kubevirt.io/v1beta1/storageprofiles/local":
					w.WriteHeader(tc.code)
					io.WriteString(w, `{"metadata":{"name":"local"},"status":{"claimPropertySets":`+tc.sets+`}}`)
				case "POST /apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes":
					writes++
					var d struct {
						Spec struct {
							Storage struct {
								VolumeMode  string
								AccessModes []string
							}
						}
					}
					if json.NewDecoder(r.Body).Decode(&d) != nil || d.Spec.Storage.VolumeMode != "Block" || strings.Join(d.Spec.Storage.AccessModes, ",") != "ReadWriteMany" {
						t.Error("missing effective defaults")
					}
					io.WriteString(w, `{"metadata":{"uid":"new"}}`)
				default:
					t.Errorf("unexpected %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer api.Close()
			id, err := Start(context.Background(), api.Client(), api.URL, "lab", Create{Name: "disk", Format: "ISO", StorageClass: "local", CapacityGiB: 1})
			if (err == nil) != tc.want || (writes == 1) != tc.want || (id == "new") != tc.want {
				t.Fatalf("writes=%d err=%v", writes, err)
			}
		})
	}
}

func TestInvalidUploadClaimReportsSafeCause(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"metadata":{"uid":"one","annotations":{"clusterdesk.local/format":"QCOW2"}},"spec":{"source":{"upload":{}},"storage":{"storageClassName":"local"}},"status":{"conditions":[{"type":"Bound","status":"False","reason":"ErrClaimNotValid","message":"no accessMode specified in StorageProfile local https://private.invalid/secret"}]}}`)
	}))
	defer api.Close()
	state, err := State(context.Background(), api.Client(), api.URL, "lab", "disk")
	if err != nil || !state.CanDiscard || !strings.Contains(state.Guidance, "accessMode") || !strings.Contains(state.Guidance, "local") || strings.Contains(state.Guidance, "private.invalid") {
		t.Fatalf("%+v %v", state, err)
	}
	b, _ := json.Marshal(state)
	if !strings.Contains(string(b), `"blockedReason":"ErrClaimNotValid"`) {
		t.Fatal("UI would keep polling")
	}
}

func TestProfileDiscovery(t *testing.T) {
	for _, deny := range []bool{false, true} {
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path != "/apis/cdi.kubevirt.io/v1beta1/storageprofiles" || r.Method != "GET" {
				t.Error("unexpected request")
				w.WriteHeader(404)
				return
			}
			if r.URL.Query().Get("continue") == "" {
				io.WriteString(w, `{"metadata":{"continue":"next"},"items":[{"metadata":{"name":"other"}}]}`)
				return
			}
			if deny {
				w.WriteHeader(403)
				return
			}
			io.WriteString(w, `{"items":[{"metadata":{"name":"local"},"status":{"conditions":[{"type":"Recognized","status":"False"}],"claimPropertySets":[{"volumeMode":"Filesystem","accessModes":["ReadWriteOnce"]}]}}]}`)
		}))
		classes := []StorageClassInfo{{Name: "local"}, {Name: "unknown"}}
		AddUploadDefaults(context.Background(), api.Client(), api.URL, classes)
		api.Close()
		a, b := classes[0].UploadDefaults, classes[1].UploadDefaults
		if deny {
			if a.State != "unavailable" || b.State != "unavailable" {
				t.Fatalf("partial discovery leaked %+v %+v", a, b)
			}
		} else if a.State != "ready" || a.VolumeMode != "Filesystem" || len(a.AccessModes) != 1 || b.State != "missing" {
			t.Fatalf("unexpected defaults %+v %+v", a, b)
		}
	}
}

func TestResolveSingleClass(t *testing.T) {
	for _, n := range []int{0, 1, 2} {
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/apis/storage.k8s.io/v1/storageclasses":
				var items []any
				for _, name := range []string{"a", "b"}[:n] {
					items = append(items, object{"metadata": object{"name": name, "annotations": object{"storageclass.kubernetes.io/is-default-class": "true"}}})
				}
				json.NewEncoder(w).Encode(object{"items": items})
			case "/apis/cdi.kubevirt.io/v1beta1/storageprofiles/a":
				io.WriteString(w, `{"metadata":{"name":"a"},"status":{"claimPropertySets":[{"volumeMode":"Filesystem","accessModes":["ReadWriteOnce"]}]}}`)
			default:
				t.Error("unexpected request")
				w.WriteHeader(404)
			}
		}))
		s, _ := requestedStorage("disk", 1, "", "")
		err := resolveUploadDefaults(context.Background(), api.Client(), api.URL, s)
		api.Close()
		if n == 1 {
			if err != nil || s.StorageClassName == nil || *s.StorageClassName != "a" || s.VolumeMode == nil || *s.VolumeMode != "Filesystem" || len(s.AccessModes) != 1 {
				t.Fatalf("default not pinned %+v %v", s, err)
			}
		} else if !hasCode(err, 409) {
			t.Fatalf("expected conflict, got %v", err)
		}
	}
}

func TestInvalidClaimRecoveryGuards(t *testing.T) {
	var d cdi.DataVolume
	if err := json.Unmarshal([]byte(`{"metadata":{"annotations":{"clusterdesk.local/format":"ISO"}},"spec":{"source":{"upload":{}}},"status":{"conditions":[{"type":"Bound","status":"False","reason":"ErrClaimNotValid"}]}}`), &d); err != nil {
		t.Fatal(err)
	}
	d.Labels = map[string]string{"kustomize.toolkit.fluxcd.io/name": "owner"}
	if discardable(&d) {
		t.Fatal("Flux-owned target was discardable")
	}
	d.Labels = nil
	d.Status.Conditions[0].Status = "True"
	if blockedReason(&d) != "" || discardable(&d) {
		t.Fatal("inactive condition was actionable")
	}
	d.Status.Conditions[0].Status = "False"
	d.Status.Phase = cdi.UploadReady
	if blockedReason(&d) != "" {
		t.Fatal("stale condition blocked a ready upload")
	}
}
