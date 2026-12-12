package app

import (
	"bufio"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestWorkloadWatchScope(t *testing.T) {
	reg, err := modules.New("")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	s := Server{Mode: "managed", Managed: &Managed{namespaces: []string{"lab"}}, Modules: reg}
	s.registerWatch(mux)
	for _, query := range []string{"topic=workloads", "topic=workloads&namespace=other", "topic=secrets"} {
		r := httptest.NewRequest("GET", "/api/v1/events?"+query, nil)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		if w.Code != 403 && w.Code != 400 {
			t.Fatalf("unexpected scope %s: %d", query, w.Code)
		}
	}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/namespaces/lab/") {
			t.Errorf("unscoped upstream: %s", r.URL.Path)
		}
		if r.URL.Path != "/api/v1/namespaces/lab/pods" {
			http.Error(w, "denied", 403)
			return
		}
		if r.URL.Query().Get("watch") != "true" {
			fmt.Fprint(w, `{"metadata":{"resourceVersion":"42"}}`)
			return
		}
		fmt.Fprintln(w, `{"type":"MODIFIED","object":{"metadata":{"name":"private-name","resourceVersion":"43"}}}`)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer up.Close()
	s.Cluster = &kube.Connection{Base: up.URL, Transport: up.Client().Transport}
	api := httptest.NewServer(mux)
	defer api.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", api.URL+"/api/v1/events?topic=workloads&namespace=lab", nil)
	res, err := api.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	scanner := bufio.NewScanner(res.Body)
	for scanner.Scan() {
		if line := scanner.Text(); strings.HasPrefix(line, "data: ") {
			if line != `data: {"resources":["Pod"]}` {
				t.Fatal(line)
			}
			return
		}
	}
	t.Fatalf("no workload invalidation: %v", scanner.Err())
}

func TestWatchEndpoint(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer alice" {
			http.Error(w, "deny", 403)
			return
		}
		if r.URL.Path != "/apis/kubevirt.io/v1/namespaces/lab/virtualmachines" {
			http.NotFound(w, r)
			return
		}
		if r.URL.Query().Get("watch") != "true" {
			fmt.Fprint(w, `{"metadata":{"resourceVersion":"4"}}`)
			return
		}
		fmt.Fprintln(w, `{"type":"MODIFIED","object":{"metadata":{"name":"private-name","resourceVersion":"5"}}}`)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer upstream.Close()
	mux := http.NewServeMux()
	s := Server{Mode: "cluster", Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	s.registerWatch(mux)
	api := httptest.NewServer(mux)
	defer api.Close()
	denied, e := api.Client().Get(api.URL + "/api/v1/events")
	if e != nil {
		t.Fatal(e)
	}
	denied.Body.Close()
	if denied.StatusCode != 401 {
		t.Fatal(denied.StatusCode)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "GET", api.URL+"/api/v1/events?namespace=lab", nil)
	if e != nil {
		t.Fatal(e)
	}
	req.Header.Set("Authorization", "Bearer alice")
	authorized, e := api.Client().Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer authorized.Body.Close()
	if authorized.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("unexpected response %+v", authorized)
	}
	scanner := bufio.NewScanner(authorized.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data: ") {
			if line != `data: {"resources":["vms"]}` {
				t.Fatalf("unexpected resource data %q", line)
			}
			return
		}
	}
	t.Fatalf("no invalidation event: %v", scanner.Err())
}
