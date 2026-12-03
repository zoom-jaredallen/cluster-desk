package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestNamespacedPagesUseCallerAndPreserveCursor(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer reader" {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes":
			if r.URL.Query().Get("limit") != "1" {
				t.Error("page limit lost")
			}
			switch r.URL.Query().Get("continue") {
			case "":
				fmt.Fprint(w, `{"metadata":{"continue":"next+/="},"items":[{"metadata":{"name":"boot","namespace":"lab"}}]}`)
			case "next+/=":
				w.WriteHeader(410)
			default:
				t.Error("cursor changed")
			}
		case "/apis/kubevirt.io/v1/namespaces/lab/virtualmachines":
			fmt.Fprint(w, `{"items":[{"metadata":{"name":"edge","namespace":"lab","uid":"vm"},"status":{"printableStatus":"Running"}}]}`)
		default:
			w.WriteHeader(403)
		}
	}))
	defer upstream.Close()
	handler := (&Server{Mode: "cluster", Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}).Handler()
	request := func(path, token string, status int, out any) {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/namespaces/lab/"+path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var disks client.DiskPage
	request("disks?limit=1", "reader", 200, &disks)
	if disks.Cursor != "next+/=" || len(disks.Items) != 1 || disks.Items[0].Name != "boot" {
		t.Fatal(disks)
	}
	request("disks?limit=1&cursor=next%2B%2F%3D", "reader", 410, nil)
	request("disks?limit=1&cursor=next%2B%2F%3D", "other", 403, nil)
	request("vms?limit=101", "reader", 400, nil)
	var vms client.VMPage
	request("vms", "reader", 200, &vms)
	if len(vms.Items) != 1 || len(vms.Warnings) != 2 || vms.Items[0].HostArch != "" {
		t.Fatal(vms)
	}
}
