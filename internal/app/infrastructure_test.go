package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestInfrastructureDiscovery(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error(r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/virt-operator"):
			fmt.Fprint(w, `{"metadata":{"uid":"abc","generation":1,"labels":{"kustomize.toolkit.fluxcd.io/name":"ops"}},"status":{"observedGeneration":1,"availableReplicas":1,"updatedReplicas":1},"spec":{"replicas":1,"template":{"spec":{"containers":[{"image":"example:v1"}]}}}}`)
		case strings.HasSuffix(r.URL.Path, "/cdi-operator"):
			w.WriteHeader(403)
		default:
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	s := Server{Mode: "cluster", Cluster: &kube.Connection{Base: up.URL}}
	w := httptest.NewRecorder()
	if e := s.infrastructure(w, httptest.NewRequest("GET", "/", nil), up.Client()); e != nil {
		t.Fatal(e)
	}
	var out client.Infrastructure
	if e := json.Unmarshal(w.Body.Bytes(), &out); e != nil {
		t.Fatal(e)
	}
	byID := map[string]client.InfrastructurePackage{}
	for _, p := range out.Items {
		byID[p.Id] = p
	}
	v := byID["kubevirt"]
	if v.Owner != "Flux · ops" || v.State != "Available" || len(v.Dependencies) != 1 || byID["cdi"].State != "Access denied" || byID["longhorn"].State != "Not found" {
		t.Fatal(out)
	}
}

func TestInfrastructureStorageReview(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error(r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/volumes"):
			fmt.Fprint(w, `{"apiVersion":"longhorn.io/v1beta2","kind":"VolumeList","items":[{"metadata":{"name":"secret-volume"}}]}`)
		case strings.HasSuffix(r.URL.Path, "/backups"):
			w.WriteHeader(403)
		default:
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	s := Server{Mode: "cluster", Cluster: &kube.Connection{Base: up.URL}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.SetPathValue("package", "longhorn")
	if err := s.infrastructureReview(w, req, up.Client()); err != nil {
		t.Fatal(err)
	}
	body := w.Body.String()
	if !strings.Contains(body, "In use") || !strings.Contains(body, "Access denied") || strings.Contains(body, "secret-volume") {
		t.Fatal(body)
	}
}

func TestInfrastructureArchitecture(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error(r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/nodes") {
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"NodeList","items":[{"metadata":{"labels":{"kubevirt.io/schedulable":"true"}},"status":{"nodeInfo":{"architecture":"arm64","operatingSystem":"linux"},"conditions":[{"type":"Ready","status":"True"}],"allocatable":{"devices.kubevirt.io/kvm":"1k"}}},{"spec":{"unschedulable":true},"status":{"nodeInfo":{"architecture":"amd64","operatingSystem":"linux"},"conditions":[{"type":"Ready","status":"True"}]}}]}`)
			return
		}
		w.WriteHeader(404)
	}))
	defer up.Close()
	s := Server{Mode: "cluster", Cluster: &kube.Connection{Base: up.URL}}
	w := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/", nil)
	req.SetPathValue("package", "kubevirt")
	if err := s.infrastructureReview(w, req, up.Client()); err != nil {
		t.Fatal(err)
	}
	var out client.InfrastructureReview
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	states := map[string]string{}
	for _, c := range out.Checks {
		states[c.Name] = c.State
	}
	if states["ARM64"] != "KVM advertised" || states["AMD64"] != "No ready nodes" {
		t.Fatal(states)
	}
}
