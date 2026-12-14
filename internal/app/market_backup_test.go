package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"

	"clusterdesk.local/clusterdesk/api/client"

	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"testing"
)

func TestMarketRecoveryProfile(t *testing.T) {
	for _, v := range []string{"nginx:1.1.0:small:0:desk-web", "pihole:1.0.0:standard:2:desk-dns", "home-assistant:1.1.0:standard:5:desk-home"} {
		if !recoveryProfile(v) {
			t.Fatal(v)
		}
	}
	for _, v := range []string{"nginx:latest:small:0:desk-web", "pihole:1.0.0:standard:0:desk-dns", "home-assistant:1.1.0:small:5:desk-home", "nginx:1.1.0:small:0:$(id)", "nginx:1.1.0:small:0:desk-web:extra"} {
		if recoveryProfile(v) {
			t.Fatal(v)
		}
	}
}

func TestMarketWorkerIsolation(t *testing.T) {
	for _, action := range []string{"backup", "schedule", "restore", "catalog", "initialize"} {
		plan := marketRecoveryPlan{Action: action, Source: "desk-repo-test", Claim: "desk-volume"}
		pod := plan.job("lab", "desk-test").Spec.Template.Spec
		worker := pod.Containers[0]
		if *pod.AutomountServiceAccountToken || !*worker.SecurityContext.ReadOnlyRootFilesystem || *worker.SecurityContext.AllowPrivilegeEscalation || !worker.VolumeMounts[0].ReadOnly || pod.Volumes[0].Secret.SecretName != plan.Source {
			t.Fatal(action)
		}
		if action == "catalog" || action == "initialize" {
			if len(pod.Volumes) != 2 {
				t.Fatal(action)
			}
			continue
		}
		if pod.Volumes[2].PersistentVolumeClaim.ReadOnly != (action != "restore") || worker.VolumeMounts[2].ReadOnly != (action != "restore") {
			t.Fatal(action)
		}
	}
}
func TestMarketScheduleOwnership(t *testing.T) {
	m := (marketRecoveryPlan{}).meta("lab", "desk-test-backup")
	if ownedSchedule(m) {
		t.Fatal("label alone")
	}
	m.ManagedFields = []meta.ManagedFieldsEntry{{Manager: "cluster-desk-recovery"}}
	if !ownedSchedule(m) {
		t.Fatal("owned schedule")
	}
	m.Labels["kustomize.toolkit.fluxcd.io/name"] = "lab"
	if ownedSchedule(m) {
		t.Fatal("Flux schedule")
	}
}
func TestMarketRecoveryReview(t *testing.T) {
	var version atomic.Int64
	var writes, previews int
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/secrets/desk-repo-default"):
			if !strings.Contains(r.Header.Get("Accept"), "PartialObjectMetadata") {
				t.Error("full secret request")
			}
			fmt.Fprintf(w, `{"apiVersion":"meta.k8s.io/v1","kind":"PartialObjectMetadata","metadata":{"uid":"repo","resourceVersion":"%d","name":"desk-repo-default","labels":{"clusterdesk.local/backup-repository":"true"}}}`, version.Load())
		case strings.HasSuffix(r.URL.Path, "/jobs") || strings.HasSuffix(r.URL.Path, "/persistentvolumeclaims"):
			if r.URL.Query().Get("dryRun") == "All" {
				previews++
			} else {
				writes++
			}
			fmt.Fprint(w, `{"metadata":{"name":"desk-test","uid":"created"}}`)
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	reg, _ := modules.New("")
	s := Server{Mode: "cluster", Writes: true, Modules: reg, Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}}
	h := s.Handler()
	in := client.ManagedChange{Name: "desk-test", ConfirmName: "desk-test", Action: "restore", Source: "desk-repo-default", Data: map[string]string{"snapshot": strings.Repeat("a", 64), "profile": "pihole:1.1.0:small:2:desk-test", "class": "local-path"}}
	post := func(code int) string {
		b, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", "/api/v1/namespaces/lab/management/marketbackups", strings.NewReader(string(b)))
		r.Header.Set("Authorization", "Bearer caller")
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		var res client.WorkloadResult
		json.Unmarshal(w.Body.Bytes(), &res)
		return res.ReviewToken
	}
	in.ReviewToken = post(202)
	if in.ReviewToken == "" || writes != 0 || previews != 2 {
		t.Fatal("missing dry run")
	}
	in.Data["class"] = "other"
	post(409)
	in.Data["class"] = "local-path"
	version.Store(1)
	post(409)
	if writes != 0 {
		t.Fatal("changed review was accepted")
	}
	in.ReviewToken = ""
	in.ReviewToken = post(202)
	post(202)
	if writes != 2 {
		t.Fatal(writes)
	}
}
