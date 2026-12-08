package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestStorageRoutesUseCallerWithoutUploadProxy(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer operator" {
			w.WriteHeader(403)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes/boot":
			fmt.Fprint(w, `{"metadata":{"name":"boot","uid":"disk-id"}}`)
		case "GET /api/v1/namespaces/lab/persistentvolumeclaims/boot":
			w.WriteHeader(403)
		case "GET /apis/storage.k8s.io/v1/storageclasses":
			fmt.Fprint(w, `{"items":[{"metadata":{"name":"fast","annotations":{"storageclass.kubernetes.io/is-default-class":"true","unrelated":"private-value"}},"provisioner":"example.io","volumeBindingMode":"WaitForFirstConsumer","allowVolumeExpansion":true,"parameters":{"extra":"private-value"}}]}`)
		case "POST /apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes":
			fmt.Fprint(w, `{"metadata":{"uid":"new-id"}}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	server := Server{Mode: "cluster", Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}
	const create = "namespaces/lab/disks"
	const detach = "namespaces/lab/vms/demo/detachments"
	const valid = `{"name":"data","capacityGiB":20}`
	for _, tc := range []struct {
		path, body, token string
		writes            bool
		status            int
	}{
		{create + "/boot/boot-placement", "", "operator", false, 200},
		{create + "/boot/boot-placement", "", "reader", false, 403},
		{"storage-classes", "", "operator", false, 200},
		{"storage-classes", "", "reader", true, 403},
		{create, valid, "operator", false, 403},
		{create, valid, "reader", true, 403},
		{create, valid, "operator", true, 201},
		{create, `{"name":"data","capacityGiB":20,"source":{}}`, "operator", true, 400},
		{detach, "{}", "operator", false, 403},
		{detach, "{}", "operator", true, 400},
	} {
		server.Writes = tc.writes
		method := "GET"
		if tc.body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "/api/v1/"+tc.path, strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+tc.token)
		r.Header.Set("X-ClusterDesk-Request", "1")
		w := httptest.NewRecorder()
		server.Handler().ServeHTTP(w, r)
		body := w.Body.String()
		if w.Code != tc.status || strings.Contains(body, "private-value") {
			t.Errorf("%+v: %d %s", tc, w.Code, body)
		}
		if tc.status == 200 && strings.HasSuffix(tc.path, "boot-placement") {
			if !strings.Contains(body, `"state":"unknown"`) || !strings.Contains(body, "disk-id") {
				t.Error(body)
			}
			continue
		}
		if tc.status == 200 && (!strings.Contains(body, `"isDefault":true`) || !strings.Contains(body, `"allowExpansion":true`) || !strings.Contains(body, "WaitForFirstConsumer")) {
			t.Error(body)
		}
		if tc.status == 201 && !strings.Contains(body, "new-id") {
			t.Error(body)
		}
	}
}
