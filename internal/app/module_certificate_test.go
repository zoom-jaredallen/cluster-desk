package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
)

func TestModuleCertificateNamedRead(t *testing.T) {
	const leaf = `{"metadata":{"namespace":"lab","name":"leaf.example"},"spec":{"issuerRef":{"name":"ca"},"secretName":"hidden"},"status":{"conditions":[{"type":"Ready","status":"True","message":"hidden"}]}}`
	var lists atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lists.Add(1)
		if r.Method != "GET" || r.URL.Path != "/apis/cert-manager.io/v1/namespaces/lab/certificates" || r.Header.Get("Authorization") != "Bearer alice" {
			t.Errorf("unexpected upstream request %s %s", r.Method, r.URL)
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		q := r.URL.Query()
		var rows []string
		next := ""
		if selector := q.Get("fieldSelector"); selector != "" {
			if selector != "metadata.name=leaf.example" || q.Get("continue") != "" || q.Get("limit") == "" {
				t.Errorf("unexpected selector query: %v", q)
			}
			rows = []string{leaf}
		} else {
			page := 0
			if token := q.Get("continue"); token != "" {
				fmt.Sscan(token, &page)
			}
			if page == 5 {
				rows = []string{leaf}
			} else {
				for i := range 100 {
					rows = append(rows, fmt.Sprintf(`{"metadata":{"namespace":"lab","name":"cert-%03d"}}`, 100*page+i))
				}
				next = fmt.Sprint(page + 1)
			}
		}
		fmt.Fprintf(w, `{"kind":"CertificateList","apiVersion":"cert-manager.io/v1","metadata":{"continue":%q},"items":[%s]}`, next, strings.Join(rows, ","))
	}))
	defer up.Close()
	reg, err := modules.New("")
	if err != nil {
		t.Fatal(err)
	}
	h := (&Server{Mode: "cluster", Modules: reg, Cluster: &kube.Connection{Base: up.URL, Transport: up.Client().Transport}}).Handler()
	read := func(query string, status int, count int32) client.ModuleResult {
		t.Helper()
		r := httptest.NewRequest("GET", "/api/v1/modules/"+query, nil)
		r.Header.Set("Authorization", "Bearer alice")
		w := httptest.NewRecorder()
		lists.Store(0)
		h.ServeHTTP(w, r)
		if w.Code != status || lists.Load() != count || strings.Contains(w.Body.String(), "hidden") {
			t.Fatalf("%s returned HTTP %d, %d LISTs, want %d and %d", query, w.Code, lists.Load(), status, count)
		}
		var out client.ModuleResult
		if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	all := read("certificates?namespace=lab", 200, 5)
	if len(all.Items) != 500 || len(all.Warnings) != 1 {
		t.Fatal("unfiltered projection lost its cap or warning")
	}
	const exact = "certificates?namespace=lab&name=leaf.example"
	got := read(exact, 200, 1)
	if len(got.Items) != 1 || got.Items[0].Name != "leaf.example" || got.Items[0].Fields["Issuer"] != "ca" || len(got.Items[0].Fields) != 4 || len(got.Warnings) != 0 {
		t.Fatalf("%+v", got)
	}
	for _, q := range []string{
		"certificates?name=leaf", "certificates?namespace=lab&name=", "certificates?namespace=lab&name=a,b",
		"workloads?namespace=lab&name=pod", exact + "&name=other", exact + "&namespace=other",
		exact + "&page=viewer", exact + "&cursor=next", exact + "&kind=Pod",
	} {
		read(q, 400, 0)
	}
	if err := reg.Disable("certificates"); err != nil {
		t.Fatal(err)
	}
	read(exact, 404, 0)
}
