package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	v1 "k8s.io/api/core/v1"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestLBWorkloadServiceLifecycle(t *testing.T) {
	const apps = "/apis/apps/v1/namespaces/lab/"
	const core = "/api/v1/namespaces/lab/"
	const routes = "/api/v1/namespaces/lab/load-balancers"
	const targetPath = "/api/v1/namespaces/lab/load-balancer-targets"
	var live v1.Service
	var extraDeployment, pods, sets string
	var denied, external, inject bool
	var dryRuns, writes int
	uid, version := "web-uid", "7"
	selector := `"selector":{"matchLabels":{"app":"web"}},"template":{"metadata":{"labels":{"app":"web"}}}`
	owner := func(kind, name, uid string) string {
		return fmt.Sprintf(`"ownerReferences":[{"kind":%q,"apiVersion":"apps/v1","name":%q,"uid":%q,"controller":true}]`, kind, name, uid)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer caller" {
			t.Error("request lost caller identity")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET " + apps + "deployments":
			tags := ""
			if external {
				tags = `,"annotations":{"meta.helm.sh/release-name":"foreign"}`
			}
			fmt.Fprintf(w, `{"items":[{"metadata":{"name":"web","namespace":"lab","uid":%q,"resourceVersion":%q%s},"spec":{"replicas":0,%s}}%s]}`, uid, version, tags, selector, extraDeployment)
		case "GET " + apps + "statefulsets":
			fmt.Fprint(w, `{"items":[{"metadata":{"name":"data","namespace":"lab","uid":"data-uid","resourceVersion":"8"},"spec":{"replicas":0,"selector":{"matchLabels":{"app":"data"}},"template":{"metadata":{"labels":{"app":"data"}}}}}]}`)
		case "GET " + apps + "replicasets":
			if denied {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			fmt.Fprintf(w, `{"items":[%s]}`, sets)
		case "GET " + core + "pods":
			fmt.Fprintf(w, `{"items":[%s]}`, pods)
		case "GET " + apps + "daemonsets", "GET " + core + "replicationcontrollers",
			"GET /apis/batch/v1/namespaces/lab/jobs", "GET /apis/batch/v1/namespaces/lab/cronjobs",
			"GET /apis/discovery.k8s.io/v1/namespaces/lab/endpointslices", "GET " + core + "events":
			fmt.Fprint(w, `{"items":[]}`)
		case "GET " + core + "services/web":
			json.NewEncoder(w).Encode(live)
		case "POST " + core + "services":
			var svc v1.Service
			if err := json.NewDecoder(r.Body).Decode(&svc); err != nil {
				t.Error(err)
			}
			if len(svc.OwnerReferences) != 1 || svc.OwnerReferences[0].APIVersion != "apps/v1" || svc.OwnerReferences[0].Kind != "Deployment" || svc.OwnerReferences[0].UID != "web-uid" || len(svc.Spec.Selector) != 1 || svc.Spec.Selector["app"] != "web" || svc.Labels[serviceManager] != "cluster-desk" {
				t.Errorf("unexpected Service binding: %+v", svc)
			}
			svc.UID, svc.ResourceVersion = "service", "21"
			if r.URL.Query().Get("dryRun") == "All" {
				dryRuns++
				if inject {
					pods = `{"metadata":{"name":"unexpected","namespace":"lab","uid":"foreign","labels":{"app":"web"}}}`
				}
			} else {
				writes++
				live = svc
			}
			json.NewEncoder(w).Encode(svc)
		case "DELETE " + core + "services/web":
			var options m.DeleteOptions
			if err := json.NewDecoder(r.Body).Decode(&options); err != nil {
				t.Error(err)
			}
			if options.Preconditions == nil || options.Preconditions.UID == nil || *options.Preconditions.UID != "service" || options.Preconditions.ResourceVersion == nil || *options.Preconditions.ResourceVersion != "21" {
				t.Errorf("expected UID and revision preconditions, got %+v", options.Preconditions)
			}
			if len(options.DryRun) > 0 {
				dryRuns++
			} else {
				writes++
			}
			fmt.Fprint(w, `{"status":"Success"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(upstream.Close)
	registry, err := modules.New("")
	if err != nil {
		t.Fatal(err)
	}
	if err := registry.Disable("vms"); err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "cluster", Writes: true, Modules: registry, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	mux := http.NewServeMux()
	for pattern, action := range map[string]func(http.ResponseWriter, *http.Request, *http.Client) error{
		"GET " + strings.Replace(targetPath, "/lab/", "/{ns}/", 1):            s.lbTargets,
		"POST " + strings.Replace(routes, "/lab/", "/{ns}/", 1):               s.lbChange,
		"GET " + strings.Replace(routes, "/lab/", "/{ns}/", 1) + "/{name}":    s.loadBalancers,
		"PATCH " + strings.Replace(routes, "/lab/", "/{ns}/", 1) + "/{name}":  s.lbChange,
		"DELETE " + strings.Replace(routes, "/lab/", "/{ns}/", 1) + "/{name}": s.lbChange,
	} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := action(w, r, s.Cluster.Client("caller")); err != nil {
				fail(w, err)
			}
		})
	}
	call := func(method, path string, body any, want int, result any) {
		t.Helper()
		var raw []byte
		if body != nil {
			raw, _ = json.Marshal(body)
		}
		r := httptest.NewRequest(method, path, bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer caller")
		r.Header.Set("Content-Type", "application/json")
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, r)
		if rr.Code != want {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, rr.Code, want, rr.Body)
		}
		if result != nil {
			if err := json.Unmarshal(rr.Body.Bytes(), result); err != nil {
				t.Fatal(err)
			}
		}
	}
	var targets client.LBTargets
	call("GET", targetPath, nil, 200, &targets)
	if len(targets.Items) != 2 || targets.Items[0].Kind != "Deployment" || targets.Items[0].Reason != "" || targets.Items[1].Kind != "StatefulSet" || targets.Items[1].Reason != "" {
		t.Fatalf("expected two eligible scaled-to-zero workloads: %+v", targets)
	}
	change := client.LBChange{Name: "web", Type: "ClusterIP", Ports: []client.LBPort{{Name: "http", Protocol: "TCP", Port: 80, Target: "8080"}}, Target: &targets.Items[0]}
	var review client.LBReview
	call("POST", routes, change, 200, &review)
	change.Token, change.Expires, change.ConfirmName = review.Token, &review.Expires, "web"
	version = "9"
	call("POST", routes, change, 409, nil)
	version = "7"
	inject = true
	call("POST", routes, change, 409, nil)
	inject = false
	pods = ""
	call("POST", routes, change, 200, nil)
	var service client.LBService
	call("GET", routes+"/web", nil, 200, &service)
	if !service.Editable || service.Status != "Scaled to zero" || service.Kind != "Deployment" {
		t.Fatalf("unexpected Service detail: %+v", service)
	}
	sets = fmt.Sprintf(`{"metadata":{"name":"web-rs","namespace":"lab","uid":"rs",%s},"spec":{"template":{"metadata":{"labels":{"app":"web"}}}}}`, owner("Deployment", "web", "web-uid"))
	pods = fmt.Sprintf(`{"metadata":{"name":"web-pod","namespace":"lab","uid":"pod","labels":{"app":"web"},%s},"status":{"phase":"Running"}}`, owner("ReplicaSet", "web-rs", "rs"))
	call("GET", routes+"/web", nil, 200, &service)
	if !service.Editable {
		t.Fatalf("controller-owned replacement Pod should be accepted: %+v", service)
	}
	pods = strings.Replace(pods, `"uid":"rs"`, `"uid":"stale-rs"`, 1)
	call("GET", routes+"/web", nil, 200, &service)
	if service.Editable || !service.Managed {
		t.Fatalf("matching Pod with a stale owner must prevent edits while allowing withdrawal: %+v", service)
	}
	change.Token, change.Expires, change.ConfirmName = "", nil, ""
	pods, sets = "", ""
	extraDeployment = fmt.Sprintf(`,{"metadata":{"name":"other","namespace":"lab","uid":"other","resourceVersion":"12"},"spec":{"replicas":0,%s}}`, selector)
	call("POST", routes, change, 409, nil)
	extraDeployment = ""
	denied = true
	call("POST", routes, change, 403, nil)
	call("GET", targetPath, nil, 200, &targets)
	if len(targets.Items) != 2 || targets.Items[0].Reason == "" || targets.Items[1].Reason == "" || len(targets.Warnings) != 1 || !strings.Contains(targets.Warnings[0], "denied") {
		t.Fatalf("partially read workloads must remain visible and disabled: %+v", targets)
	}
	denied = false
	external = true
	call("POST", routes, change, 409, nil)
	remove := client.LBChange{Name: "web", UID: "service", Version: "21"}
	call("DELETE", routes+"/web", remove, 409, nil)
	external = false
	uid = "replacement"
	call("DELETE", routes+"/web", remove, 409, nil)
	uid = "web-uid"
	call("DELETE", routes+"/web", remove, 200, &review)
	remove.Token, remove.Expires, remove.ConfirmName = review.Token, &review.Expires, "web"
	call("DELETE", routes+"/web", remove, 200, nil)
	if dryRuns != 5 || writes != 2 {
		t.Fatalf("got %d dry runs and %d writes, want 5 and 2", dryRuns, writes)
	}

	guest := change
	guest.Target = &client.LBTarget{Kind: "VirtualMachine", Name: "guest", UID: "guest", Version: "1"}
	call("POST", routes, guest, 404, nil)
	if err := registry.Disable("workloads"); err != nil {
		t.Fatal(err)
	}
	call("POST", routes, change, 404, nil)
	call("PATCH", routes+"/web", client.LBChange{Name: "web", UID: "service", Version: "21"}, 404, nil)
	call("DELETE", routes+"/web", remove, 404, nil)
	if dryRuns != 5 || writes != 2 {
		t.Fatal("disabled module sent upstream mutations")
	}
}

func TestLBStatefulSetRequiresExactPodOwner(t *testing.T) {
	match := map[string]string{"app": "queue"}
	controller := true
	a := lbInventory{
		namespace: "lab",
		statefulSets: map[string]lbWorkload{
			"queue": {
				ObjectMeta: m.ObjectMeta{Name: "queue", Namespace: "lab", UID: "queue", ResourceVersion: "1"},
				selector:   &m.LabelSelector{MatchLabels: match},
				template:   match,
				desired:    1,
			},
		},
		pods: []v1.Pod{
			{ObjectMeta: m.ObjectMeta{Name: "queue-0", Namespace: "lab", UID: "pod", Labels: match, OwnerReferences: []m.OwnerReference{
				{APIVersion: "apps/v1", Kind: "StatefulSet", Name: "queue", UID: "queue", Controller: &controller},
			}}},
			{ObjectMeta: m.ObjectMeta{Name: "queue-0", Namespace: "elsewhere", UID: "other", Labels: match}},
		},
	}
	b := a.binding("StatefulSet", "queue", false)
	if b.target.Reason != "" || len(b.members) != 1 {
		t.Fatalf("unexpected StatefulSet membership: %+v", b)
	}
	a.pods[0].OwnerReferences[0].APIVersion = "unrelated.example/v1"
	if b = a.binding("StatefulSet", "queue", false); b.target.Reason == "" {
		t.Fatal("wrong owner API version accepted")
	}
}
