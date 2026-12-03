package app

import (
	"clusterdesk.local/clusterdesk/internal/inventory"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGuestGateways(t *testing.T) {
	const valid = `[{"namespace":"lab","name":"guest","uid":"id","ssh":"https://access.example.org/#/client/abc","rdp":"https://desktop.example.org/guest"}]`
	links, err := ParseGateways(valid)
	if err != nil {
		t.Fatal(err)
	}
	v := []inventory.VM{{Namespace: "lab", Name: "guest", UID: "id", Status: "Running"}, {Namespace: "other", Name: "guest", UID: "id", Status: "Running"}, {Namespace: "lab", Name: "guest", UID: "replacement", Status: "Running"}, {Namespace: "lab", Name: "guest", UID: "id", Status: "Stopped"}}
	links.apply(v)
	if v[0].SSHGateway == "" || v[0].RDPGateway == "" {
		t.Fatal(v)
	}
	for _, vm := range v[1:] {
		if vm.SSHGateway != "" || vm.RDPGateway != "" {
			t.Fatal(vm)
		}
	}
	for _, value := range []string{"http://example.org", "https://user@example.org", "https://example.org/?token=value", "javascript:alert(1)", "https://example.org/#/client/id?token=value", "https://example.org/\\\\x", ""} {
		if _, err := ParseGateways(`[{"namespace":"lab","name":"guest","uid":"id","ssh":"` + value + `"}]`); err == nil {
			t.Error(value)
		}
	}
	for _, raw := range []string{`[{}]`, valid[:len(valid)-1] + "," + valid[1:], valid + " []", `[{"unknown":true}]`} {
		if _, err := ParseGateways(raw); err == nil {
			t.Error("invalid config accepted")
		}
	}
}

func TestGatewayInventoryRoutes(t *testing.T) {
	links, err := ParseGateways(`[{"namespace":"lab","name":"guest","uid":"id","ssh":"https://access.example.org/#/client/abc"}]`)
	if err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/virtualmachines") {
			io.WriteString(w, `{"items":[{"metadata":{"namespace":"lab","name":"guest","uid":"id"},"status":{"printableStatus":"Running"}}]}`)
			return
		}
		io.WriteString(w, `{"items":[]}`)
	}))
	defer upstream.Close()
	registry, err := modules.New("")
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "cluster", Gateways: links, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}, Modules: registry}
	h := s.Handler()
	for _, path := range []string{"/api/v1/inventory?namespace=lab", "/api/v1/namespaces/lab/vms"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Authorization", "Bearer caller")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"sshGateway":"https://access.example.org/#/client/abc"`) || strings.Contains(w.Body.String(), `"rdpGateway"`) {
			t.Error(path, w.Code, w.Body.String())
		}
	}
}
