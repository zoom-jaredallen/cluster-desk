package app

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

const placementPath = "pools/workers/placement"
const observedPool = `{
	"metadata":{"name":"workers","namespace":"lab","uid":"pool","resourceVersion":"5"},
	"spec":{"replicas":3,"virtualMachineTemplate":{"spec":{"template":{"spec":{
		"architecture":"arm64","nodeSelector":{"node-group":"lab"},
		"domain":{"cpu":{"cores":2,"dedicatedCpuPlacement":true},"resources":{"requests":{"memory":"512Mi"}}}
	}}}}},
	"status":{"replicas":2,"readyReplicas":1,"conditions":[{"type":"ReplicaFailure","status":"True","message":"private condition"}]}
}`

func TestPoolPlacementObservesOwnedGuestsAndHeadroom(t *testing.T) {
	body := advancedCall(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("placement attempted a write: %s", r.Method)
		}
		if !strings.HasSuffix(r.URL.Path, "/workers") && r.URL.Query().Get("limit") != "100" {
			t.Errorf("placement list is not bounded: %s", r.URL)
		}
		switch r.URL.Path {
		case poolAPI + "/workers":
			io.WriteString(w, observedPool)
		case rtVirt + "virtualmachines":
			io.WriteString(w, `{"items":[
				{"metadata":{"namespace":"lab","name":"workers-0","uid":"vm-0","resourceVersion":"1","ownerReferences":[{"kind":"VirtualMachinePool","apiVersion":"pool.kubevirt.io/v1beta1","name":"workers","uid":"pool","controller":true}]}},
				{"metadata":{"namespace":"lab","name":"workers-1","uid":"vm-1","resourceVersion":"1","ownerReferences":[{"kind":"VirtualMachinePool","apiVersion":"pool.kubevirt.io/v1beta1","name":"workers","uid":"pool","controller":true}]}},
				{"metadata":{"namespace":"lab","name":"workers-2","uid":"foreign","resourceVersion":"1","ownerReferences":[{"kind":"VirtualMachinePool","apiVersion":"pool.kubevirt.io/v1beta1","name":"workers","uid":"old-pool","controller":true}]}}
			]}`)
		case rtVirt + "virtualmachineinstances":
			io.WriteString(w, `{"items":[
				{"metadata":{"namespace":"lab","name":"workers-0","uid":"vmi-0","resourceVersion":"1","ownerReferences":[{"kind":"VirtualMachine","apiVersion":"kubevirt.io/v1","name":"workers-0","uid":"vm-0","controller":true}]},"status":{"phase":"Running","nodeName":"pi5","conditions":[{"type":"Ready","status":"True"}]}},
				{"metadata":{"namespace":"lab","name":"workers-1","uid":"vmi-1","resourceVersion":"1","ownerReferences":[{"kind":"VirtualMachine","apiVersion":"kubevirt.io/v1","name":"workers-1","uid":"vm-1","controller":true}]},"status":{"phase":"Scheduling","conditions":[{"type":"Ready","status":"False"}]}},
				{"metadata":{"namespace":"lab","name":"workers-1","uid":"old-vmi","resourceVersion":"1","ownerReferences":[{"kind":"VirtualMachine","apiVersion":"kubevirt.io/v1","name":"workers-1","uid":"old-vm","controller":true}]},"status":{"phase":"Running","nodeName":"foreign-node"}}
			]}`)
		case rtCore + "pods":
			if r.URL.Query().Get("labelSelector") != "kubevirt.io=virt-launcher,kubevirt.io/created-by in (vmi-0,vmi-1)" {
				t.Error("launchers must be scoped to current instances", r.URL)
			}
			io.WriteString(w, `{"items":[
				{"metadata":{"namespace":"lab","name":"launcher-1","uid":"pod-1","resourceVersion":"1","labels":{"kubevirt.io":"virt-launcher","kubevirt.io/created-by":"vmi-1"},"ownerReferences":[{"kind":"VirtualMachineInstance","apiVersion":"kubevirt.io/v1","name":"workers-1","uid":"vmi-1","controller":true}]},"status":{"phase":"Pending","conditions":[{"type":"PodScheduled","status":"False","reason":"Unschedulable","message":"private scheduler error"}]}},
				{"metadata":{"namespace":"lab","name":"foreign-launcher","uid":"old-pod","resourceVersion":"1","labels":{"kubevirt.io":"virt-launcher","kubevirt.io/created-by":"vmi-0"},"ownerReferences":[{"kind":"VirtualMachineInstance","apiVersion":"kubevirt.io/v1","name":"workers-0","uid":"other","controller":true}]},"status":{"phase":"Failed"}}
			]}`)
		case "/api/v1/nodes":
			io.WriteString(w, `{"items":[
				{"metadata":{"name":"pi5","uid":"node-1","resourceVersion":"1","labels":{"kubernetes.io/arch":"arm64","kubevirt.io/schedulable":"true","kubevirt.io/cpumanager":"true","node-group":"lab"}},"status":{"allocatable":{"cpu":"4","memory":"4Gi","pods":"100"},"nodeInfo":{"architecture":"arm64","operatingSystem":"linux"},"conditions":[{"type":"Ready","status":"True"}]}},
				{"metadata":{"name":"pi4","uid":"node-2","resourceVersion":"1","labels":{"kubernetes.io/arch":"arm64","kubevirt.io/schedulable":"true","node-group":"lab"}},"status":{"nodeInfo":{"architecture":"arm64","operatingSystem":"linux"},"conditions":[{"type":"Ready","status":"True"}]}},
				{"metadata":{"name":"intel","uid":"node-3","resourceVersion":"1","labels":{"kubernetes.io/arch":"amd64","kubevirt.io/schedulable":"true"}},"status":{"nodeInfo":{"architecture":"amd64","operatingSystem":"linux"},"conditions":[{"type":"Ready","status":"True"}]}}
			]}`)
		case "/api/v1/pods":
			io.WriteString(w, `{"items":[
				{"metadata":{"name":"unrelated","uid":"pod","namespace":"elsewhere","resourceVersion":"1"},"spec":{"nodeName":"pi5","containers":[{"name":"work","resources":{"requests":{"cpu":"2500m","memory":"1Gi"}}}]},"status":{"phase":"Running"}},
				{"metadata":{"name":"done","uid":"old","namespace":"elsewhere","resourceVersion":"1"},"spec":{"nodeName":"pi5","containers":[{"name":"work","resources":{"requests":{"cpu":"1"}}}]},"status":{"phase":"Succeeded"}}
			]}`)
		default:
			t.Errorf("unexpected read: %s", r.URL)
			w.WriteHeader(404)
		}
	}, http.MethodGet, placementPath+"?uid=pool", "", http.StatusOK)
	var got client.PoolPlacement
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.ObservedAt == "" || got.MemberState != "available" || got.InstanceState != "available" || got.LauncherState != "available" || got.NodeState != "available" || got.UsageState != "available" || !got.Template.DedicatedCPU {
		t.Fatal(body)
	}
	if len(got.Members) != 2 || got.Members[0].UID != "vm-0" || got.Members[0].Node != "pi5" || got.Members[0].Readiness != "ready" || len(got.Members[0].Issues) != 0 || got.Members[1].Readiness != "not-ready" || len(got.Members[1].Issues) == 0 {
		t.Fatal(body)
	}
	if len(got.Nodes) != 3 || got.Nodes[0].Name != "intel" || got.Nodes[0].State != "excluded" || got.Nodes[1].Name != "pi4" || got.Nodes[1].State != "excluded" || got.Nodes[2].Name != "pi5" || got.Nodes[2].State != "excluded" || got.Nodes[2].Members != 1 || got.Nodes[2].Ready != 1 || got.Nodes[2].Resources[0].Name != "cpu" || got.Nodes[2].Resources[0].Headroom != "1500m" {
		t.Fatal(body)
	}
	for _, sensitive := range []string{"private condition", "private scheduler error", "foreign", "elsewhere", "unrelated"} {
		if strings.Contains(body, sensitive) {
			t.Errorf("unscoped data %q in %s", sensitive, body)
		}
	}
}

func TestPoolPlacementRejectsUnverifiedPool(t *testing.T) {
	for _, tc := range []struct {
		name, query    string
		upstream, want int
	}{
		{"missing UID", "", 0, 400},
		{"replacement", "?uid=old", 200, 409},
		{"denied", "?uid=pool", 403, 403},
		{"missing API or pool", "?uid=pool", 404, 404},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := advancedCall(t, func(w http.ResponseWriter, r *http.Request) {
				if tc.upstream == 0 || r.URL.Path != poolAPI+"/workers" {
					t.Errorf("unexpected read: %s", r.URL)
				}
				w.WriteHeader(tc.upstream)
				if tc.upstream == http.StatusOK {
					io.WriteString(w, observedPool)
				} else {
					io.WriteString(w, `{"message":"sensitive upstream failure"}`)
				}
			}, http.MethodGet, placementPath+tc.query, "", tc.want)
			if strings.Contains(body, "sensitive upstream failure") {
				t.Fatal(body)
			}
		})
	}
}

const placementMember = `{"metadata":{"namespace":"lab","name":"workers-0","uid":"vm-0","resourceVersion":"1","ownerReferences":[{"kind":"VirtualMachinePool","apiVersion":"pool.kubevirt.io/v1beta1","name":"workers","uid":"pool","controller":true}]}}`
const placementNode = `{"metadata":{"name":"pi5","uid":"node-1","resourceVersion":"1","labels":{"kubernetes.io/arch":"arm64","kubevirt.io/schedulable":"true","kubevirt.io/cpumanager":"true","node-group":"lab"}},"status":{"allocatable":{"cpu":"4","memory":"4Gi","pods":"100"},"nodeInfo":{"architecture":"arm64","operatingSystem":"linux"},"conditions":[{"type":"Ready","status":"True"}]}}`

func TestPoolPlacementKeepsPartialInventoryAndWithholdsHeadroom(t *testing.T) {
	body := advancedCall(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case poolAPI + "/workers":
			io.WriteString(w, observedPool)
		case rtVirt + "virtualmachines":
			if r.URL.Query().Get("continue") == "" {
				io.WriteString(w, `{"metadata":{"continue":"members"},"items":[`+placementMember+`]}`)
			} else {
				w.WriteHeader(403)
			}
		case rtVirt + "virtualmachineinstances":
			w.WriteHeader(404)
		case "/api/v1/nodes":
			io.WriteString(w, `{"items":[`+placementNode+`]}`)
		case "/api/v1/pods":
			if r.URL.Query().Get("continue") == "" {
				io.WriteString(w, `{"metadata":{"continue":"pods"},"items":[]}`)
			} else {
				w.WriteHeader(403)
			}
		default:
			t.Errorf("unexpected read: %s", r.URL)
			w.WriteHeader(404)
		}
	}, http.MethodGet, placementPath+"?uid=pool", "", http.StatusOK)
	var got client.PoolPlacement
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.MemberState != "partial" || got.InstanceState != "missing" || got.LauncherState != "not-needed" || got.UsageState != "partial" || len(got.Members) != 1 || got.Members[0].Readiness != "unknown" || len(got.Nodes) != 1 || got.Nodes[0].State != "unknown" || len(got.Nodes[0].Resources) == 0 {
		t.Fatal(body)
	}
	for _, resource := range got.Nodes[0].Resources {
		if resource.Headroom != "" || resource.Requested != "" {
			t.Fatal(body)
		}
	}
}

func TestPoolPlacementManagedScopeDoesNotReadGlobalPods(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case poolAPI + "/workers":
			io.WriteString(w, observedPool)
		case rtVirt + "virtualmachines":
			io.WriteString(w, `{"items":[]}`)
		case "/api/v1/nodes":
			io.WriteString(w, `{"items":[`+placementNode+`]}`)
		default:
			t.Errorf("unexpected read: %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	s := &Server{Mode: "managed", Managed: &Managed{namespaces: []string{"lab"}}, Cluster: &kube.Connection{Base: up.URL}}
	for _, ns := range []string{"lab", "other"} {
		r := httptest.NewRequest(http.MethodGet, "/api/v1/namespaces/"+ns+"/"+placementPath+"?uid=pool", nil)
		r.SetPathValue("ns", ns)
		r.SetPathValue("name", "workers")
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "test", role: "operator"}))
		w := httptest.NewRecorder()
		if err := s.poolPlacement(w, r, up.Client()); err != nil {
			fail(w, err)
		}
		if ns == "lab" {
			if w.Code != 200 || !strings.Contains(w.Body.String(), `"usageState":"denied"`) {
				t.Fatal(w.Code, w.Body)
			}
		} else if w.Code != 403 {
			t.Fatal(w.Code, w.Body)
		}
	}
}

func TestPoolPlacementCancelsOptionalReads(t *testing.T) {
	started := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case poolAPI + "/workers":
			io.WriteString(w, observedPool)
		case rtVirt + "virtualmachines":
			close(started)
			<-r.Context().Done()
		case "/api/v1/nodes":
			io.WriteString(w, `{"items":[]}`)
		default:
			t.Errorf("unexpected read: %s", r.URL)
			w.WriteHeader(404)
		}
	}))
	defer up.Close()
	s := Server{Mode: "cluster", Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	r := httptest.NewRequest(http.MethodGet, "/api/v1/namespaces/lab/"+placementPath+"?uid=pool", nil).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer caller")
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		s.Handler().ServeHTTP(w, r)
		close(done)
	}()
	select {
	case <-started:
		cancel()
	case <-ctx.Done():
		t.Fatal("placement did not reach the pending upstream read")
	}
	select {
	case <-done:
		if w.Body.Len() != 0 {
			t.Fatal("cancelled request returned a report", w.Body)
		}
	case <-time.After(time.Second):
		t.Fatal("placement did not stop after cancellation")
	}
}
