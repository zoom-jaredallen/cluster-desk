package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	v1 "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	virt "kubevirt.io/api/core/v1"
)

func TestGuestServiceLifecycle(t *testing.T) {
	const vm = `{"metadata":{"name":"guest","namespace":"lab","uid":"vm","resourceVersion":"42"},"status":{"printableStatus":"Running"},"spec":{"runStrategy":"Manual","template":{"spec":{"domain":{"devices":{}}}}}}`
	const instance = `{"metadata":{"name":"guest","namespace":"lab","uid":"current","ownerReferences":[{"kind":"VirtualMachine","apiVersion":"kubevirt.io/v1","name":"guest","uid":"vm","controller":true}]},"status":{"phase":"Running"},"spec":{"domain":{"devices":{"interfaces":[{"name":"default","masquerade":{}}]}},"networks":[{"name":"default","pod":{}}]}}`
	const publish = `{"name":"guest-ssh","resourceVersion":"42","instanceUID":"current","type":"ClusterIP","port":2222,"targetPort":22,"protocol":"TCP","confirmName":"guest","allowExternal":false}`
	const withdraw = `{"name":"guest-ssh","resourceVersion":"42","serviceUID":"svc","serviceVersion":"7","confirmName":"guest-ssh"}`
	const k = "/apis/kubevirt.io/v1/namespaces/lab/"
	const services = "/api/v1/namespaces/lab/services"
	var service v1.Service
	var creates, deletes, patches int
	var stopped, denyEndpoints, denyCreate, restricted, managed, labelled bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer caller" {
			t.Error("missing caller identity")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET " + k + "virtualmachines/guest":
			guest := vm
			if managed {
				guest = strings.Replace(guest, `"metadata":{`, `"metadata":{"labels":{"kustomize.toolkit.fluxcd.io/name":"guest","kustomize.toolkit.fluxcd.io/namespace":"flux-system"},`, 1)
			}
			if labelled {
				guest = strings.Replace(guest, `"template":{`, `"template":{"metadata":{"labels":{"clusterdesk.local/vm-uid":"vm"}},`, 1)
			}
			if stopped {
				guest = strings.Replace(guest, "Running", "Stopped", 1)
			}
			io.WriteString(w, guest)
		case "GET " + k + "virtualmachineinstances/guest":
			if stopped {
				w.WriteHeader(404)
				return
			}
			if restricted {
				io.WriteString(w, strings.Replace(instance, `"masquerade":{}`, `"masquerade":{},"ports":[{"port":443,"protocol":"TCP"}]`, 1))
				return
			}
			io.WriteString(w, instance)
		case "PATCH " + k + "virtualmachines/guest":
			patches++
			var patch map[string]any
			json.NewDecoder(r.Body).Decode(&patch)
			m := patch["metadata"].(map[string]any)
			if m["uid"] != "vm" || m["resourceVersion"] != "42" {
				t.Error("missing VM preconditions")
			}
			io.WriteString(w, `{"apiVersion":"kubevirt.io/v1","kind":"VirtualMachine"}`)
		case "POST " + services:
			if denyCreate {
				w.WriteHeader(403)
				return
			}
			creates++
			if err := json.NewDecoder(r.Body).Decode(&service); err != nil {
				t.Error(err)
			}
			service.UID = "svc"
			service.ResourceVersion = "7"
			service.Spec.ClusterIP = "10.0.0.2"
			json.NewEncoder(w).Encode(service)
		case "GET " + services:
			json.NewEncoder(w).Encode(v1.ServiceList{Items: []v1.Service{service}})
		case "GET " + services + "/guest-ssh":
			if service.UID == "" {
				w.WriteHeader(404)
				return
			}
			json.NewEncoder(w).Encode(service)
		case "GET /apis/discovery.k8s.io/v1/namespaces/lab/endpointslices":
			if r.URL.Query().Get("labelSelector") != "kubernetes.io/service-name in (guest-ssh)" {
				t.Error("expected scoped endpoint discovery")
			}
			if denyEndpoints {
				w.WriteHeader(403)
				return
			}
			io.WriteString(w, `{"items":[{"metadata":{"labels":{"kubernetes.io/service-name":"guest-ssh"},"ownerReferences":[{"kind":"Service","apiVersion":"v1","name":"guest-ssh","uid":"svc","controller":true}]},"endpoints":[{"conditions":{"ready":true}},{"conditions":{"ready":false}}]}]}`)
		case "DELETE " + services + "/guest-ssh":
			deletes++
			var o meta.DeleteOptions
			json.NewDecoder(r.Body).Decode(&o)
			if o.Preconditions == nil || *o.Preconditions.UID != "svc" || *o.Preconditions.ResourceVersion != "7" {
				t.Error("missing deletion preconditions")
			}
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	h := s.Handler()
	call := func(method, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/namespaces/lab/vms/guest/services", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer caller")
		r.Header.Set("X-ClusterDesk-Request", "1")
		r.Header.Set("X-ClusterDesk-VM-UID", "vm")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d %s want %d", method, body, w.Code, w.Body, want)
		}
		return w.Body.String()
	}
	call("POST", strings.Replace(publish, "42", "41", 1), 409)
	call("POST", strings.Replace(publish, "current", "old", 1), 409)
	call("POST", strings.Replace(publish, "ClusterIP", "NodePort", 1), 400)
	call("POST", strings.Replace(publish, "ClusterIP", "LoadBalancer", 1), 400)
	call("POST", strings.Replace(publish, "2222", "65536", 1), 400)
	call("POST", strings.Replace(publish, "guest-ssh", "other/ns", 1), 400)
	restricted = true
	call("POST", publish, 422)
	restricted = false
	managed = true
	call("POST", publish, 201)
	if creates != 1 || patches != 0 || service.Spec.Selector["kubevirt.io/created-by"] != "current" || service.OwnerReferences[0].UID != "current" || service.Spec.Ports[0].TargetPort.IntVal != 22 {
		t.Fatal("wrong live service", service)
	}
	if got := call("GET", "", 200); !strings.Contains(got, `"readyEndpoints":1`) || !strings.Contains(got, "10.0.0.2") {
		t.Fatal(got)
	}
	denyEndpoints = true
	if got := call("GET", "", 200); !strings.Contains(got, "endpointWarning") || strings.Contains(got, `"readyEndpoints":0`) {
		t.Fatal(got)
	}
	call("DELETE", strings.Replace(withdraw, `"7"`, `"8"`, 1), 409)
	original := service.DeepCopy()
	service.OwnerReferences = nil
	call("DELETE", withdraw, 409)
	service = *original.DeepCopy()
	service.Spec.Selector["kubevirt.io/created-by"] = "other"
	call("DELETE", withdraw, 409)
	service = *original.DeepCopy()
	service.Spec.Ports[0].Name = "unrelated"
	call("DELETE", withdraw, 409)
	service = *original.DeepCopy()
	service.Labels = nil
	call("DELETE", withdraw, 409)
	service = *original.DeepCopy()
	call("DELETE", withdraw, 202)
	if deletes != 1 {
		t.Fatal("unexpected deletes", deletes)
	}
	service = v1.Service{}
	stopped = true
	persistent := strings.Replace(publish, "current", "", 1)
	confirmed := strings.Replace(strings.Replace(persistent, "ClusterIP", "NodePort", 1), `"allowExternal":false`, `"allowExternal":true,"allowTemplateLabel":true`, 1)
	call("POST", confirmed, 409)
	if patches != 0 || creates != 1 {
		t.Fatalf("managed VM changed: patches %d creates %d", patches, creates)
	}
	labelled = true
	call("POST", confirmed, 201)
	if patches != 0 || creates != 2 {
		t.Fatalf("unexpected write for prelabelled guest: patches %d creates %d", patches, creates)
	}
	managed, labelled = false, false
	service = v1.Service{}
	call("POST", persistent, 400)
	call("POST", confirmed, 201)
	if patches != 1 || creates != 3 || service.OwnerReferences[0].UID != "vm" || service.Spec.Selector["clusterdesk.local/vm-uid"] != "vm" || service.Spec.Type != v1.ServiceTypeNodePort {
		t.Fatal("wrong persistent service", service)
	}

	service = v1.Service{}
	denyCreate = true
	if got := call("POST", strings.Replace(persistent, `"allowExternal":false`, `"allowExternal":false,"allowTemplateLabel":true`, 1), 403); !strings.Contains(got, "label was saved") {
		t.Fatal(got)
	}
}

func TestGuestServicePersistentIdentity(t *testing.T) {
	strategy := virt.RunStrategyHalted
	for _, tc := range []struct {
		name                     string
		id                       string
		external, blocked, patch bool
	}{
		{"standalone", "", false, false, true},
		{"protected template", "", true, true, false},
		{"protected with identity", "vm", true, false, false},
		{"mismatched identity", "other", false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			vm := virt.VirtualMachine{
				ObjectMeta: meta.ObjectMeta{Name: "guest", Namespace: "lab", UID: "vm", ResourceVersion: "1"},
				Spec:       virt.VirtualMachineSpec{RunStrategy: &strategy, Template: &virt.VirtualMachineInstanceTemplateSpec{}},
				Status:     virt.VirtualMachineStatus{PrintableStatus: "Stopped"},
			}
			vm.Spec.Template.ObjectMeta.Labels = map[string]string{serviceVMLabel: tc.id}
			if tc.external {
				vm.Spec.Template.ObjectMeta.Annotations = map[string]string{"clusterdesk.local/protected": "true"}
			}
			guest := guestServices{vm: vm, name: vm.Name}
			inventory := lbInventory{vms: map[string]*virt.VirtualMachine{vm.Name: &vm}}
			b := inventory.binding("VirtualMachine", vm.Name, true)
			if (guest.publishReason() != "") != tc.blocked || b.target.Reason != guest.publishReason() || (b.template != nil) != tc.patch {
				t.Fatalf("guest %q, LB %q, needs patch %t", guest.publishReason(), b.target.Reason, b.template != nil)
			}
		})
	}
}
