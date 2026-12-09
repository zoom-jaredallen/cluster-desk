package storage

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
)

func TestGuestLAN(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/k8s.cni.cncf.io/v1/namespaces/lab/network-attachment-definitions/lan":
			io.WriteString(w, `{"apiVersion":"k8s.cni.cncf.io/v1","kind":"NetworkAttachmentDefinition","metadata":{"namespace":"lab","name":"lan","uid":"nad","resourceVersion":"17"},"spec":{"config":"{\"plugins\":[{\"type\":\"bridge\",\"bridge\":\"br0\",\"disableContainerInterface\":true}]}"}}`)
		case "/apis/kubevirt.io/v1/namespaces/lab/virtualmachines":
			io.WriteString(w, `{"items":[]}`)
		default:
			t.Errorf("unexpected %s", r.URL)
			w.WriteHeader(500)
		}
	}))
	defer api.Close()
	nic := client.GuestAdapter{Name: "lan", Attachment: "lan", UID: "nad", ResourceVersion: "17", MacAddress: "02:00:00:00:00:01", Model: "virtio"}
	in := guestRequest()
	in.NetworkPlan = &client.GuestNetworkPlan{Mode: "lan", Adapters: []client.GuestAdapter{nic}, Acknowledge: true, Dhcp: new(true)}
	verify := func() error { return in.verifyNetworks(context.Background(), api.Client(), api.URL, "lab", false) }
	if err := verify(); err != nil {
		t.Fatal(err)
	}
	guest := in.virtualMachine("lab", false, "").Spec.Template.Spec
	if len(guest.Networks) != 1 || guest.Networks[0].Multus == nil || guest.Networks[0].Multus.Default || guest.Networks[0].Multus.NetworkName != "lan" || guest.Domain.Devices.Interfaces[0].Bridge == nil || guest.Domain.Devices.Interfaces[0].MacAddress != nic.MacAddress {
		t.Fatal("incorrect LAN binding")
	}
	cloud := guest.Volumes[len(guest.Volumes)-1].CloudInitNoCloud
	if cloud == nil || !strings.Contains(cloud.NetworkData, nic.MacAddress) || !strings.Contains(cloud.NetworkData, "dhcp4") {
		t.Fatal(cloud)
	}
	in.NetworkPlan.Mode = "dual"
	if verify() == nil {
		t.Fatal("ambiguous DHCP")
	}
	in.NetworkPlan.Dhcp = nil
	if err := verify(); err != nil {
		t.Fatal(err)
	}
	guest = in.virtualMachine("lab", false, "").Spec.Template.Spec
	if len(guest.Networks) != 2 || guest.Networks[0].Pod == nil || guest.Domain.Devices.Interfaces[0].Masquerade == nil || guest.Networks[1].Multus == nil {
		t.Fatal("incorrect dual binding")
	}
	if guest.Domain.Devices.Interfaces[0].MacAddress == "" || guest.Domain.Devices.Interfaces[1].MacAddress != nic.MacAddress {
		t.Fatal("dual network must pin the pod MAC and preserve the requested LAN MAC")
	}
	in.NetworkPlan.Adapters = append(in.NetworkPlan.Adapters, nic)
	if verify() == nil {
		t.Fatal("duplicate")
	}
	in.NetworkPlan.Adapters = []client.GuestAdapter{nic}
	in.NetworkPlan.Adapters[0].ResourceVersion = "old"
	if verify() == nil {
		t.Fatal("stale")
	}
	in.NetworkPlan.Adapters[0] = nic
	in.NetworkPlan.Adapters[0].Attachment = "other/lan"
	if verify() == nil {
		t.Fatal("cross namespace")
	}
	in.NetworkPlan.Adapters[0] = nic
	in.NetworkPlan.Acknowledge = false
	if verify() == nil {
		t.Fatal("missing consent")
	}
}

// Even a halted VM on the next page can own a fixed DHCP reservation.
func TestNetworkGuards(t *testing.T) {
	for _, tc := range []struct {
		name, hosts string
		status      int
	}{
		{"existing MAC", "", 200}, {"host restriction", "worker-1", 200}, {"denied discovery", "", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, "/lan") {
					if tc.status != 200 {
						w.WriteHeader(tc.status)
						io.WriteString(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","code":403}`)
						return
					}
					io.WriteString(w, `{"apiVersion":"k8s.cni.cncf.io/v1","kind":"NetworkAttachmentDefinition","metadata":{"namespace":"lab","name":"lan","uid":"nad","resourceVersion":"17","annotations":{"clusterdesk.local/bridge-hosts":"`+tc.hosts+`"}},"spec":{"config":"{\"type\":\"bridge\",\"bridge\":\"br0\"}"}}`)
					return
				}
				if tc.hosts != "" || tc.status != 200 {
					t.Error("continued after rejection")
				}
				if r.URL.Query().Get("continue") == "" {
					io.WriteString(w, `{"metadata":{"continue":"next+"},"items":[]}`)
					return
				}
				if r.URL.Query().Get("continue") != "next+" {
					t.Error("invalid cursor")
				}
				io.WriteString(w, `{"items":[{"spec":{"template":{"spec":{"domain":{"devices":{"interfaces":[{"macAddress":"02:aa:00:00:00:01"}]}}}}}}]}`)
			}))
			defer api.Close()
			in := guestRequest()
			in.NetworkPlan = &client.GuestNetworkPlan{Mode: "lan", Acknowledge: true, Adapters: []client.GuestAdapter{{Name: "lan", Attachment: "lan", UID: "nad", ResourceVersion: "17", MacAddress: "02:AA:00:00:00:01"}}}
			err := in.verifyNetworks(context.Background(), api.Client(), api.URL, "lab", false)
			if err == nil || tc.name == "existing MAC" && !strings.Contains(err.Error(), "already uses") || tc.hosts != "" && !strings.Contains(err.Error(), "reviewed host") {
				t.Fatalf("unexpected result: %v", err)
			}
		})
	}
}

func TestPodNICIdentitySurvivesInstanceReplacement(t *testing.T) {
	in := guestRequest()
	addresses := map[string]bool{}
	for range 2 {
		vm := in.virtualMachine("lab", false, "")
		addr := vm.Spec.Template.Spec.Domain.Devices.Interfaces[0].MacAddress
		mac, err := net.ParseMAC(addr)
		if err != nil || len(mac) != 6 || mac[0]&3 != 2 || addresses[addr] {
			t.Fatalf("expected a fresh locally administered unicast address in the VM template, got %q", addr)
		}
		addresses[addr] = true
	}
}
