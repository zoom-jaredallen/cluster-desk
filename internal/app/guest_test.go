package app

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestGuestDetails(t *testing.T) {
	const instance = `{"metadata":{"uid":"instance","ownerReferences":[{"kind":"VirtualMachine","name":"guest","uid":"original","controller":true}]},"status":{"phase":"Running","conditions":[{"type":"AgentConnected","status":"True"}],"guestOSInfo":{"prettyName":"Cached OS","kernelRelease":"6.1"},"interfaces":[{"name":"default","interfaceName":"eth0","ipAddress":"10.0.0.1","ipAddresses":["10.0.0.1","::1"],"mac":"aa"}]}}`
	for _, tc := range []struct {
		name, replace, with string
		agentCode, want     int
		contains            string
	}{
		{"live", "", "", 200, 200, `"hostname":"inside"`},
		{"denied", "", "", 403, 200, `Access to guest agent details was denied`},
		{"unsupported", "", "", 404, 200, `"warning"`},
		{"offline", "True", "False", 0, 200, `"agent":"disconnected"`},
		{"stopped", "Running", "Succeeded", 0, 409, ""},
		{"another owner", "original", "replacement", 0, 409, ""},
		{"restarted", "second read", "replacement", 200, 409, ""},
		{"missing uid", "", "", 0, 400, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reads, calls := 0, 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer caller" {
					t.Errorf("wrong caller or method")
				}
				w.Header().Set("Content-Type", "application/json")
				switch r.URL.Path {
				case "/apis/kubevirt.io/v1/namespaces/lab/virtualmachineinstances/guest":
					reads++
					data := strings.Replace(instance, tc.replace, tc.with, 1)
					if tc.name == "restarted" && reads > 1 {
						data = strings.Replace(data, "instance", "other", 1)
					}
					w.Write([]byte(data))
				case "/apis/subresources.kubevirt.io/v1/namespaces/lab/virtualmachineinstances/guest/guestosinfo":
					calls++
					if tc.agentCode != 200 {
						if tc.agentCode == 0 {
							t.Error("unexpected guest call")
							return
						}
						http.Error(w, "private detail", tc.agentCode)
						return
					}
					w.Write([]byte(`{"hostname":"inside","os":{"prettyName":"Live OS"},"guestAgentVersion":"9","userList":[{"userName":"private detail"}]}`))
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
				}
			}))
			defer upstream.Close()
			s := Server{Mode: "cluster", Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
			r := httptest.NewRequest("GET", "/api/v1/namespaces/lab/vms/guest/guest", nil)
			r.Header.Set("Authorization", "Bearer caller")
			if tc.name != "missing uid" {
				r.Header.Set("X-ClusterDesk-VM-UID", "original")
			}
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			body := w.Body.String()
			if w.Code != tc.want || !strings.Contains(body, tc.contains) || strings.Contains(body, "private detail") || (calls == 0) != (tc.agentCode == 0) {
				t.Fatalf("status %d, calls %d, body %s", w.Code, calls, body)
			}
			if tc.want == 200 && (!strings.Contains(body, `"addresses":["10.0.0.1","::1"]`) || !strings.Contains(body, `"kernel":"6.1"`)) {
				t.Errorf("lost instance details %s", body)
			}
		})
	}
}
