package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMixedInventory(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("limit") == "" {
			t.Error("unbounded request")
		}
		var items, next string
		switch r.URL.Path {
		case "/api/v1/namespaces/lab/persistentvolumeclaims":
			items = `{"metadata":{"namespace":"lab"},"spec":{"storageClassName":"fast","resources":{"requests":{"storage":"1536Mi"}}},"status":{"phase":"Bound"}},{"metadata":{"namespace":"lab"},"status":{"phase":"Pending"}}`
		case "/api/v1/nodes":
			items = `{"metadata":{"name":"edge"},"status":{"nodeInfo":{"architecture":"arm64"},"allocatable":{"cpu":"3900m","memory":"8192Mi"}}}`
			if r.URL.Query().Get("continue") == "" {
				next = "next+/="
			} else {
				if r.URL.Query().Get("continue") != "next+/=" {
					t.Error("incorrect continue token")
				}
				items = `{"metadata":{"name":"desktop"},"status":{"nodeInfo":{"architecture":"amd64"}}}`
			}
		case "/apis/metrics.k8s.io/v1beta1/nodes":
			items = `{"metadata":{"name":"edge"},"usage":{"cpu":"250000000n","memory":"256Mi"}}`
		case "/apis/kubevirt.io/v1/namespaces/lab/virtualmachines":
			items = `{"metadata":{"name":"active","namespace":"lab","uid":"active-uid"},"spec":{"template":{"spec":{"architecture":"amd64","volumes":[{"dataVolume":{"name":"disk"}},{"persistentVolumeClaim":{"claimName":"disk"}}]}}},"status":{"printableStatus":"Running"}},{"metadata":{"name":"idle","namespace":"lab","uid":"new-uid"},"status":{"printableStatus":"Stopped"}}`
		case "/apis/kubevirt.io/v1/namespaces/lab/virtualmachineinstances":
			items = `{"metadata":{"name":"active","namespace":"lab","ownerReferences":[{"controller":true,"kind":"VirtualMachine","uid":"active-uid","name":"active","apiVersion":"kubevirt.io/v1"}]},"status":{"nodeName":"edge","phase":"Running"}},{"metadata":{"name":"idle","namespace":"lab","ownerReferences":[{"controller":true,"kind":"VirtualMachine","uid":"old-uid","name":"idle","apiVersion":"kubevirt.io/v1"}]},"status":{"nodeName":"desktop","phase":"Running"}}`
		case "/apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes":
			items = `{"metadata":{"name":"disk","namespace":"lab","annotations":{"clusterdesk.local/format":"iso"}},"spec":{"pvc":{"resources":{"requests":{"storage":"20Gi"}},"storageClassName":"local-path"}},"status":{"phase":"Succeeded"}}`
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		fmt.Fprintf(w, `{"metadata":{"continue":%q},"items":[%s]}`, next, items)
	}))
	defer server.Close()
	s, err := Read(context.Background(), server.Client(), server.URL, "lab")
	if err != nil {
		t.Fatal(err)
	}
	scrape, err := ReadMetrics(t.Context(), server.Client(), server.URL, "lab", func(string) bool { return true })
	if err != nil || Metrics(scrape) != Metrics(s) {
		t.Fatalf("metrics differ from inventory: %v", err)
	}
	if len(s.Warnings) != 0 || len(s.VMs) != 2 || len(s.Nodes) != 2 || len(s.Disks) != 1 {
		t.Fatalf("unexpected snapshot %+v", s)
	}
	n := s.Nodes[1]
	if n.Name != "edge" || *n.CPUCores != 3.9 || *n.MemoryGiB != 8 || *n.CPUUsedCores != 0.25 || *n.MemoryUsedGiB != .25 {
		t.Errorf("unexpected node %+v", n)
	}
	v := s.VMs[0]
	if v.GuestArch != "amd64" || v.HostArch != "arm64" || v.Node != "edge" || len(v.DiskNames) != 1 || v.DiskNames[0] != "disk" {
		t.Errorf("incorrect VM %+v", v)
	}
	if s.VMs[1].Node != "" || s.VMs[1].HostArch != "" {
		t.Errorf("stale VMI joined %+v", s.VMs[1])
	}
	if s.BoundStorage == nil || len(*s.BoundStorage) != 1 || (*s.BoundStorage)[0].Claims != 1 || *(*s.BoundStorage)[0].RequestedGiB != 1.5 {
		t.Fatal(s.BoundStorage)
	}
	if s.Disks[0].Format != "ISO" || s.Disks[0].Capacity != "20Gi" || s.Disks[0].StorageClass != "local-path" {
		t.Errorf("unexpected disk %+v", s.Disks[0])
	}
}

func TestMigrationUsesObservedInstancePlacement(t *testing.T) {
	var vm, instance object
	if err := json.Unmarshal([]byte(`{
		"metadata":{"namespace":"lab","uid":"owner"},
		"spec":{"template":{"spec":{"architecture":"arm64"}}},
		"status":{"printableStatus":"Migrating"}
	}`), &vm); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{
		"metadata":{"namespace":"lab","uid":"live-instance","ownerReferences":[
			{"controller":true,"apiVersion":"kubevirt.io/v1","kind":"VirtualMachine","uid":"owner"}
		]},
		"status":{"phase":"Running","nodeName":"source","migrationState":{"targetNode":"destination"}}
	}`), &instance); err != nil {
		t.Fatal(err)
	}
	nodes := map[string]string{"source": "arm64", "destination": "arm64"}
	check := func(node, hostArch string) {
		t.Helper()
		row := projectVMs([]*object{&vm}, []*object{&instance}, nodes)[0]
		if (row.InstanceUID == "live-instance") != (node != "") {
			t.Fatal("unexpected console identity")
		}
		if row.Node != node || row.HostArch != hostArch || row.GuestArch != "arm64" {
			t.Fatalf("expected host %q (%s) and ARM64 guest, got %+v", node, hostArch, row)
		}
	}
	check("source", "arm64")
	instance.Status.NodeName = "destination"
	check("destination", "arm64")
	delete(nodes, "destination")
	check("destination", "")
	vm.Status.PrintableStatus = "Stopped"
	check("", "")
	if got := projectVMs([]*object{&vm}, []*object{&instance}, nodes)[0]; got.Status == "Stopped" {
		t.Fatal("still observed the instance")
	}
}

func TestPermissionsAndOptionalAPIs(t *testing.T) {
	for _, tc := range []struct {
		name                                 string
		nodeStatus, optionalStatus, wantCode int
	}{
		{"core only", 200, 404, 0}, {"deny everything", 403, 403, 403}, {"unauthenticated", 401, 401, 401}, {"restricted nodes", 403, 200, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				code := tc.optionalStatus
				if r.URL.Path == "/api/v1/nodes" {
					code = tc.nodeStatus
				}
				w.WriteHeader(code)
				fmt.Fprint(w, `{"items":[]}`)
			}))
			defer server.Close()
			s, err := Read(context.Background(), server.Client(), server.URL, "")
			if tc.wantCode == 0 {
				if err != nil || len(s.Warnings) == 0 {
					t.Fatalf("warnings=%v error=%v", s.Warnings, err)
				}
				return
			}
			var upstream *APIError
			if !errors.As(err, &upstream) || upstream.StatusCode != tc.wantCode {
				t.Fatalf("wrong error %v", err)
			}
		})
	}
}
func TestInvalidNamespace(t *testing.T) {
	_, err := Read(context.Background(), http.DefaultClient, "http://127.0.0.1", "../other")
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 400 {
		t.Fatalf("got %v", err)
	}
}

func TestWorkspaceProjection(t *testing.T) {
	var vm, instance object
	if err := json.Unmarshal([]byte(`{"metadata":{"name":"edge","namespace":"lab","uid":"v","labels":{"app.kubernetes.io/name":"gateway","unrelated":"private"}},"spec":{"template":{"spec":{"domain":{"cpu":{"cores":2,"sockets":2},"memory":{"guest":"4Gi"}}}}},"status":{"printableStatus":"Running","ready":true}}`), &vm); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"metadata":{"namespace":"lab","uid":"i","ownerReferences":[{"controller":true,"kind":"VirtualMachine","apiVersion":"kubevirt.io/v1","uid":"v"}]},"spec":{"domain":{"devices":{"autoattachGraphicsDevice":false,"autoattachSerialConsole":true}}},"status":{"interfaces":[{"name":"lan","ipAddress":"192.0.2.1","infoSource":"guest-agent"}]}}`), &instance); err != nil {
		t.Fatal(err)
	}
	row := projectVMs([]*object{&vm}, []*object{&instance}, nil)[0]
	if !row.GraphicsDisabled || row.SerialDisabled || row.Application != "gateway" || row.VCPUs != 4 || row.GuestMemory != "4Gi" || !row.Ready || len(row.Interfaces) != 1 || row.Interfaces[0].Address != "192.0.2.1" {
		t.Fatalf("missing inventory evidence %+v", row)
	}
	vm.Status.PrintableStatus = "Stopped"
	if got := projectVMs([]*object{&vm}, []*object{&instance}, nil)[0]; got.GraphicsDisabled || got.SerialDisabled || len(got.Interfaces) != 0 || got.InstanceUID != "" {
		t.Fatal("stale instance exposed")
	}
}

func TestHaltedGuestWaitingForDisk(t *testing.T) {
	var vm object
	vm.Spec.RunStrategy = "Halted"
	vm.Status.PrintableStatus = "Provisioning"
	check := func(want string) {
		t.Helper()
		if row := projectVMs([]*object{&vm}, nil, nil)[0]; row.Status != want {
			t.Fatal(row)
		}
	}
	check("Stopped")
	vm.Status.Created = true
	check("Provisioning")
	vm.Status.Created = false
	vm.Spec.RunStrategy = "Always"
	check("Provisioning")
}
