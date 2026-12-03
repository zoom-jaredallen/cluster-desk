package app

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestInstanceTypes(t *testing.T) {
	const root = "/apis/instancetype.kubevirt.io/v1beta1/"
	const item = `{"metadata":{"name":"small","namespace":"lab","uid":"uid","resourceVersion":"3","annotations":{"private":"hidden"}},"spec":{"cpu":{"guest":2},"memory":{"guest":"512Mi"},"nodeSelector":{"kubernetes.io/arch":"arm64"}}}`
	for _, denied := range []bool{false, true} {
		upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer caller" || r.Method != "GET" {
				t.Error("wrong caller or method")
			}
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case root + "namespaces/lab/virtualmachineinstancetypes":
				if r.URL.Query().Get("continue") == "" {
					io.WriteString(w, `{"metadata":{"continue":"a+b"},"items":[`+strings.Replace(item, "lab", "other", 1)+`]}`)
					return
				}
				if r.URL.Query().Get("continue") != "a+b" {
					t.Error("invalid continuation")
				}
				io.WriteString(w, `{"items":[`+item+`]}`)
			case root + "virtualmachineclusterinstancetypes":
				if denied {
					w.WriteHeader(403)
					return
				}
				io.WriteString(w, `{"items":[`+strings.Replace(item, `"namespace":"lab",`, "", 1)+`]}`)
			default:
				t.Errorf("unexpected path %s", r.URL)
				w.WriteHeader(404)
			}
		}))
		s := Server{Mode: "cluster", Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
		r := httptest.NewRequest("GET", "/api/v1/namespaces/lab/instance-types", nil)
		r.Header.Set("Authorization", "Bearer caller")
		w := httptest.NewRecorder()
		s.Handler().ServeHTTP(w, r)
		upstream.Close()
		var got struct {
			Items []struct {
				Scope, Name, UID, ResourceVersion, Memory, Architecture string
				CPU                                                     int
			}
			Warnings []string
		}
		if w.Code != 200 || strings.Contains(w.Body.String(), "hidden") || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		if denied && (len(got.Items) != 1 || len(got.Warnings) != 1) || !denied && (len(got.Items) != 2 || len(got.Warnings) != 0 || got.Items[1].Scope != "cluster") {
			t.Fatal(got)
		}
		first := got.Items[0]
		if first.Scope != "namespace" || first.Name != "small" || first.UID != "uid" || first.ResourceVersion != "3" || first.Memory != "512Mi" || first.CPU != 2 || first.Architecture != "arm64" {
			t.Fatal(got)
		}
	}
}
