package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func toolSession(t *testing.T, handler http.HandlerFunc) *mcp.ClientSession {
	t.Helper()
	upstream := httptest.NewServer(handler)
	t.Cleanup(upstream.Close)
	api, err := newBackend(upstream.URL, "", "lab")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	srv, cli := mcp.NewInMemoryTransports()
	server, err := newServer(api).Connect(ctx, srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { server.Close() })
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, cli, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { session.Close() })
	return session
}

func toolResult(t *testing.T, s *mcp.ClientSession, tool string, args any, wantError bool) string {
	t.Helper()
	result, err := s.CallTool(context.Background(), &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", tool, err)
	}
	body := result.Content[0].(*mcp.TextContent).Text
	if result.IsError != wantError {
		t.Fatalf("%s: %s", tool, body)
	}
	return body
}

func TestMCPModuleDiscoveryAndCapabilities(t *testing.T) {
	s := toolSession(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected upstream method: %s", r.Method)
		}
		switch r.URL.Path {
		case "/api/v1/capabilities":
			io.WriteString(w, `{"modules":["workloads","disabled","backups","gitops"],"features":["vms"],"writable":true}`)
		case "/api/v1/extensions":
			io.WriteString(w, `{"revision":"private-revision","signer":"test-fingerprint","canReview":true,"offers":[{"manifest":"private-offer-content","signature":"private-offer-signature"}],"items":[{"name":"backups","version":"1.2.3","apiVersion":"clusterdesk.local/v2","enabled":true,"verified":true,"digest":"sha256:test","permissions":[{"group":"example.org","version":"v1","resource":"backups","kind":"Backup","verb":"list","columns":{"Phase":"status.phase"}}]},{"name":"disabled","enabled":false}]}`)
		case "/api/v1/modules/backups/capabilities":
			if r.URL.Query().Get("namespace") != "lab" {
				t.Error("capability review omitted namespace")
			}
			io.WriteString(w, `{"module":"backups","namespace":"lab","resources":[{"group":"example.org","version":"v1","resource":"backups","kind":"Backup","verb":"list","state":"denied","reason":"Kubernetes denies listing this resource in the selected scope."}]}`)
		default:
			t.Errorf("unexpected upstream request: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	args := map[string]string{"namespace": "lab"}
	body := toolResult(t, s, "list_modules", args, false)
	for _, want := range []string{"backups", "workloads", "gitops", "test-fingerprint", "1.2.3", `"verified":true`} {
		if !strings.Contains(strings.ReplaceAll(body, " ", ""), want) {
			t.Fatalf("discovery missing %q: %s", want, body)
		}
	}
	for _, missing := range []string{"disabled", "private-revision", "canReview", "writable", "vms", "private-offer-content", "private-offer-signature"} {
		if strings.Contains(body, missing) {
			t.Fatalf("discovery exposed %q: %s", missing, body)
		}
	}
	args["module"] = "backups"
	body = toolResult(t, s, "get_module_capabilities", args, false)
	for _, want := range []string{"backups", "list", "denied", "status.phase", "lab"} {
		if !strings.Contains(body, want) {
			t.Fatalf("capabilities missing %q: %s", want, body)
		}
	}
	tools, err := s.ListTools(context.Background(), nil)
	if err != nil || len(tools.Tools) != 8 {
		t.Fatalf("tools=%+v err=%v", tools, err)
	}
	for _, tool := range tools.Tools {
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Fatalf("%s must be read-only", tool.Name)
		}
	}
}

func TestMCPModuleResourceCursorAndScope(t *testing.T) {
	var calls atomic.Int32
	s := toolSession(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet || r.URL.Query().Get("namespace") != "lab" || r.URL.Path != "/api/v1/modules/gitops" {
			t.Errorf("unexpected upstream request: %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		io.WriteString(w, `{"module":"gitops","items":[{"kind":"Kustomization","name":"same","namespace":"lab","fields":{"Revision":"main@sha1:abcd"}},{"kind":"HelmRelease","name":"same","namespace":"lab","fields":{"Ready":"True"},"uid":"priv-uid","detail":"raw detail","spec":{"token":"priv-secret"}},{"kind":"HelmRelease","name":"hidden","namespace":"other"}],"warnings":["GitRepository: access denied"]}`)
	})
	args := map[string]any{"namespace": "lab", "module": "gitops", "limit": 1}
	for i, kind := range []string{"HelmRelease", "Kustomization"} {
		body := toolResult(t, s, "list_module_resources", args, false)
		var page struct {
			Items     []struct{ Name, Kind string }
			Warnings  []string
			NextAfter string
		}
		if err := json.Unmarshal([]byte(body), &page); err != nil || len(page.Items) != 1 || page.Items[0].Name != "same" || page.Items[0].Kind != kind || len(page.Warnings) != 1 || page.Warnings[0] != "GitRepository: access denied" {
			t.Fatalf("page %d: %s (%v)", i, body, err)
		}
		for _, bad := range []string{"hidden", "priv-uid", "raw detail", "priv-secret", "other"} {
			if strings.Contains(body, bad) {
				t.Fatalf("page exposed %q: %s", bad, body)
			}
		}
		if i == 0 && page.NextAfter == "" || i == 1 && page.NextAfter != "" {
			t.Fatalf("page %d cursor: %q", i, page.NextAfter)
		}
		if i == 0 {
			args["after"] = page.NextAfter
		}
	}
	args["module"] = "workloads"
	toolResult(t, s, "list_module_resources", args, true)
	args["module"], args["namespace"] = "gitops", "other"
	toolResult(t, s, "list_module_resources", args, true)
	toolResult(t, s, "get_module_capabilities", map[string]string{"namespace": "other", "module": "gitops"}, true)
	toolResult(t, s, "list_modules", map[string]string{"namespace": "other"}, true)
	args["namespace"], args["after"] = "lab", "../invalid"
	toolResult(t, s, "list_module_resources", args, true)
	if got := calls.Load(); got != 2 {
		t.Fatalf("invalid inputs triggered upstream requests: got %d", got)
	}
}

func TestMCPModuleCompatibilityAndErrors(t *testing.T) {
	s := toolSession(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/capabilities":
			io.WriteString(w, `{"modules":["workloads","custom"]}`)
		case "/api/v1/extensions":
			w.WriteHeader(http.StatusNotFound)
		case "/api/v1/modules/workloads":
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, "private reason")
		default:
			t.Errorf("unexpected upstream request: %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	body := toolResult(t, s, "list_modules", map[string]string{"namespace": "lab"}, false)
	if !strings.Contains(body, "workloads") || !strings.Contains(body, "custom") || !strings.Contains(body, "trust metadata") {
		t.Fatalf("older server discovery: %s", body)
	}
	body = toolResult(t, s, "list_module_resources", map[string]string{"namespace": "lab", "module": "workloads"}, true)
	if !strings.Contains(body, "403") || strings.Contains(body, "private reason") {
		t.Fatalf("unsafe permission failure: %s", body)
	}
}

func TestMCPModuleCancellation(t *testing.T) {
	started, canceled := make(chan struct{}), make(chan struct{})
	s := toolSession(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
		close(canceled)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.CallTool(ctx, &mcp.CallToolParams{Name: "list_module_resources", Arguments: map[string]string{"namespace": "lab", "module": "workloads"}})
	}()
	select {
	case <-started:
		cancel()
	case <-done:
		t.Fatal("module call ended before contacting Cluster Desk")
	case <-ctx.Done():
		t.Fatal("module call did not contact Cluster Desk")
	}
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("cancellation did not reach the Cluster Desk request")
	}
	<-done
}

func TestMCPModuleCursorPreservesIdenticalIdentityTies(t *testing.T) {
	s := toolSession(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"module":"custom","items":[{"kind":"Backup","name":"nightly","namespace":"lab","uid":"the-same-uid","fields":{"Revision":"v1"}},{"kind":"Backup","name":"nightly","namespace":"lab","uid":"the-same-uid","fields":{"Revision":"v2"}}]}`)
	})
	args := map[string]any{"namespace": "lab", "module": "custom", "limit": 1}
	for _, revision := range []string{"v1", "v2"} {
		body := toolResult(t, s, "list_module_resources", args, false)
		var page struct {
			Items     []struct{ Fields map[string]string }
			NextAfter string
		}
		if err := json.Unmarshal([]byte(body), &page); err != nil || len(page.Items) != 1 || page.Items[0].Fields["Revision"] != revision {
			t.Fatalf("expected projection %s, got %s", revision, body)
		}
		if revision == "v1" && page.NextAfter == "" || revision == "v2" && page.NextAfter != "" {
			t.Fatalf("incorrect cursor for projection %s: %s", revision, body)
		}
		args["after"] = page.NextAfter
	}
}

func TestMCPModulePageLimit(t *testing.T) {
	var calls atomic.Int32
	s := toolSession(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		io.WriteString(w, `{"module":"custom","items":[{"kind":"Backup","name":"nightly","namespace":"lab","fields":{"Phase":"`+strings.Repeat("x", maxResult)+`"}}]}`)
	})
	args := map[string]any{"namespace": "lab", "module": "custom", "limit": 101}
	toolResult(t, s, "list_module_resources", args, true)
	if calls.Load() != 0 {
		t.Fatal("invalid limit reached the backend")
	}
	args["limit"] = 1
	body := toolResult(t, s, "list_module_resources", args, true)
	if !strings.Contains(body, "48 KiB") || len(body) >= maxResult {
		t.Fatalf("oversized payload did not produce a bounded error, length %d", len(body))
	}
}

func TestLongObjectNamesSurviveModulePaging(t *testing.T) {
	name := strings.Repeat("a", 253)
	s := toolSession(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"module":"workloads","items":[{"kind":"Deployment","name":"`+name+`","namespace":"lab","fields":{}},{"kind":"Deployment","name":"last","namespace":"lab"}]}`)
	})
	args := map[string]any{"module": "workloads", "namespace": "lab", "limit": 1}
	for _, want := range []string{name, "last"} {
		var page modulePage
		if err := json.Unmarshal([]byte(toolResult(t, s, "list_module_resources", args, false)), &page); err != nil || len(page.Items) != 1 || page.Items[0].Name != want {
			t.Fatalf("missing object on page: %v %+v", err, page)
		}
		args["after"] = page.NextAfter
	}
}
