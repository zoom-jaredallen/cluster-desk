package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/accounts"
	"clusterdesk.local/clusterdesk/internal/kube"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestHelmSummaryEvidence(t *testing.T) {
	yes := object{"type": "Ready", "status": "True"}
	no := object{"type": "Ready", "status": "False", "reason": "InstallFailed"}
	for _, tc := range []struct {
		name       string
		generation int64
		conditions []any
		want       string
	}{
		{"positive", 1, []any{yes}, "Ready"},
		{"absent", 0, []any{yes}, "Reconciling"},
		{"duplicate", 1, []any{yes, yes}, "Unknown"},
		{"conflict", 1, []any{no, yes}, "Unknown"},
		{"malformed", 1, []any{yes, nil}, "Unknown"},
		{"stale", 1, []any{object{"type": "Ready", "status": "True", "observedGeneration": int64(2)}}, "Reconciling"},
		{"false reason", 1, []any{object{"type": "Ready", "status": "False", "reason": "Ready"}}, "Unknown"},
		{"failure", 1, []any{no}, "InstallFailed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := &u.Unstructured{Object: object{"status": object{"observedGeneration": tc.generation, "conditions": tc.conditions}}}
			o.SetGeneration(tc.generation)
			var v client.ManagedItem
			helmSummary(o, &v, false)
			if v.Status != tc.want {
				t.Errorf("got %q, want %q", v.Status, tc.want)
			}
		})
	}
}

func TestMarketInventoryReads(t *testing.T) {
	const charts = "/apis/helm.cattle.io/v1/namespaces/lab/helmcharts"
	const deps = "/apis/apps/v1/namespaces/lab/deployments"
	for _, tc := range []struct {
		name         string
		count, reads int
		fail         bool
	}{
		{"bulk", 100, 2, false}, {"pages", 2, 4, false}, {"forbidden", 2, 4, false}, {"foreign", 2, 2, false}, {"loop", 2, 3, true}, {"detail", 1, 2, false}, {"partial", 1, 2, false},
		{"late denial", 2, 3, true}, {"null items", 2, 2, true}, {"wrong namespace", 2, 2, true}, {"duplicate release", 2, 1, true}, {"duplicate deployment", 2, 2, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var releases, deployments []object
			for i := range tc.count {
				name := fmt.Sprintf("desk-web-%d", i)
				in := client.ManagedChange{Name: name, Chart: "nginx", Version: "1.1.0", Data: map[string]string{"size": "small", "service": "ClusterIP"}}
				releases = append(releases, object{"apiVersion": "helm.cattle.io/v1", "kind": "HelmChart", "metadata": object{"name": name, "namespace": "lab", "uid": name, "labels": object{ownerKey: "true", marketLabel: in.Chart}, "annotations": object{marketLabel: marketRecord(in)}}, "spec": marketSpec("lab", in, true)})
				annotations := object{"meta.helm.sh/release-name": name, "meta.helm.sh/release-namespace": "lab"}
				if tc.name == "foreign" && i == 0 {
					delete(annotations, "meta.helm.sh/release-name")
				}
				deployments = append(deployments, object{
					"apiVersion": "apps/v1", "kind": "Deployment", "metadata": object{"name": name, "namespace": "lab", "uid": "d-" + name, "generation": 1, "annotations": annotations},
					"spec":   object{"replicas": 1, "template": object{"metadata": object{"labels": object{"desk-revision": marketRevision(in), "desk-app": name}}}},
					"status": object{"observedGeneration": 1, "replicas": 1, "updatedReplicas": 1, "availableReplicas": 1, "readyReplicas": 1}})
			}
			switch tc.name {
			case "partial":
				deployments[0]["status"].(object)["unavailableReplicas"] = "malformed"
			case "wrong namespace":
				deployments[0]["metadata"].(object)["namespace"] = "elsewhere"
			case "duplicate release":
				releases[1] = releases[0]
			case "duplicate deployment":
				deployments[1] = deployments[0]
			}
			var reads atomic.Int32
			up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				enc := json.NewEncoder(w)
				page := func(kind, version string, items []object) {
					q := r.URL.Query()
					if q.Get("limit") != "100" {
						t.Error("missing read bound")
					}
					next := ""
					if tc.name == "null items" && kind == "HelmChartList" {
						if q.Get("continue") == "" {
							next = "next"
						} else {
							items = nil
						}
					}
					if tc.name == "pages" {
						if q.Get("continue") == "" {
							next = "next"
							items = items[:1]
						} else {
							items = items[1:]
						}
					}
					if (tc.name == "loop" || tc.name == "late denial") && kind == "DeploymentList" {
						next = "loop"
					}
					enc.Encode(object{"apiVersion": version, "kind": kind, "metadata": object{"continue": next}, "items": items})
				}
				switch path := r.URL.Path; {
				case strings.HasSuffix(path, "/ingresses/desk-web-0-web"), strings.HasSuffix(path, "/pods"):
					if tc.name == "partial" && strings.HasSuffix(path, "/pods") {
						t.Error("queried pods from partial Deployment")
					}
					w.WriteHeader(404)
					return
				case path == charts:
					if r.URL.Query().Get("labelSelector") != marketLabel {
						t.Error("missing release selector")
					}
					page("HelmChartList", "helm.cattle.io/v1", releases)
				case path == charts+"/desk-web-0":
					enc.Encode(releases[0])
				case path == deps:
					if tc.name == "forbidden" || tc.name == "late denial" && r.URL.Query().Get("continue") != "" {
						w.WriteHeader(403)
					} else {
						page("DeploymentList", "apps/v1", deployments)
					}
				case strings.HasPrefix(path, deps+"/desk-web-"):
					for i := range deployments {
						if path == fmt.Sprintf("%s/desk-web-%d", deps, i) {
							enc.Encode(deployments[i])
							break
						}
					}
				default:
					t.Error(path)
					w.WriteHeader(404)
				}
				reads.Add(1)
			}))
			defer up.Close()
			d, err := kube.NewClients(up.URL, up.Client()).Dynamic()
			if err != nil {
				t.Fatal(err)
			}
			s := Server{Mode: "managed", Accounts: &accounts.Service{}, Cluster: &kube.Connection{Base: up.URL}}
			rec := httptest.NewRecorder()
			url := "/"
			if tc.name == "detail" || tc.name == "partial" {
				url += "?name=desk-web-0&uid=desk-web-0"
			}
			err = s.marketApps(rec, httptest.NewRequest("GET", url, nil), d, "lab", up.Client())
			if int(reads.Load()) != tc.reads {
				t.Errorf("got %d inventory reads, want %d", reads.Load(), tc.reads)
			}
			if tc.fail {
				if err == nil || rec.Body.Len() != 0 {
					t.Fatal("published incomplete list")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var out client.ManagedList
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Items) != tc.count {
				t.Fatalf("items=%d err=%v", len(out.Items), err)
			}
			for i, item := range out.Items {
				if tc.name == "partial" {
					if item.Status != "Unknown" || item.Runtime == nil || item.Runtime.Reason != "Workload details unavailable" {
						t.Errorf("used partial response: %+v", item.Runtime)
					}
					continue
				}
				if (item.Status == "Ready") != (tc.name != "foreign" || i != 0) {
					t.Fatalf("item %d %s", i, item.Status)
				}
			}
		})
	}
}
