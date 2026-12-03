package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestAllowedEndpoint(t *testing.T) {
	for _, tc := range []struct {
		base, token string
		ok          bool
	}{
		{"http://127.0.0.1:8080", "", true}, {"http://[::1]:8080", "", true}, {"http://localhost:8080", "", true},
		{"http://example.org", "", false}, {"https://desk.example.org", "kube-token", true}, {"http://localhost", "kube-token", false},
		{"https://bob:pw@cluster.example", "", false}, {"file:///etc/hosts", "", false}, {"http://localhost/?apikey=sensitive", "", false},
	} {
		_, err := newBackend(tc.base, tc.token, "")
		if (err == nil) != tc.ok {
			t.Errorf("endpoint %s: %v", tc.base, err)
		}
	}
}

func TestMCPTools(t *testing.T) {
	var paths []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if r.Method != "GET" || r.URL.Query().Get("namespace") != "lab" {
			t.Error("wrong request", r.Method, r.URL)
		}
		if r.URL.Path == "/api/v1/modules/certificates" {
			w.Write([]byte(`{"items":[{"name":"tls","namespace":"lab","kind":"Certificate","fields":{"Issuer":"local-ca","Unexpected":"hidden"}}],"warnings":[]}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"vms":[{"name":"test","namespace":"lab","hostArch":"arm64","guestArch":"arm64","node":"pi1"},{"name":"hidden","namespace":"admin"},{"name":"alpine","namespace":"lab"}],"disks":[{"name":"boot","namespace":"lab","phase":"Succeeded"}],"warnings":[]}`))
	}))
	defer upstream.Close()
	api, err := newBackend(upstream.URL, "", "lab")
	if err != nil {
		t.Fatal(err)
	}
	srv, cli := mcp.NewInMemoryTransports()
	ctx := context.Background()
	serverSession, err := newServer(api).Connect(ctx, srv, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer serverSession.Close()
	clientSession, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, cli, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer clientSession.Close()
	tools, err := clientSession.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 5 {
		t.Fatalf("tools=%v err=%v", tools, err)
	}
	for _, tc := range []struct {
		tool, args, expected string
		fail                 bool
	}{
		{"list_vms", `{"namespace":"lab","limit":1}`, "alpine", false},
		{"list_vms", `{"namespace":"lab","after":"alpine","limit":1}`, "test", false},
		{"get_vm_placement", `{"namespace":"lab","name":"test"}`, "pi1", false},
		{"get_disk_status", `{"namespace":"lab","name":"boot"}`, "Succeeded", false},
		{"list_certificates", `{"namespace":"lab"}`, "local-ca", false},
		{"get_vm_placement", `{"namespace":"lab","name":"missing"}`, "visible", true},
		{"list_vms", `{"namespace":"admin"}`, "namespace", true},
		{"get_disk_status", `{"namespace":"lab","name":"../name"}`, "name", true},
	} {
		result, err := clientSession.CallTool(ctx, &mcp.CallToolParams{Name: tc.tool, Arguments: json.RawMessage(tc.args)})
		if err != nil {
			t.Fatal(err)
		}
		text := result.Content[0].(*mcp.TextContent).Text
		if result.IsError != tc.fail || !strings.Contains(text, tc.expected) || strings.Contains(text, "hidden") {
			t.Fatalf("%s: %s", tc.tool, text)
		}
	}
	if len(paths) != 6 {
		t.Fatalf("unexpected requests %v", paths)
	}
}

func TestUpstreamFailureAndResponseLimit(t *testing.T) {
	for _, tc := range []struct {
		code, size int
		want       string
	}{{http.StatusForbidden, 0, "403"}, {http.StatusOK, maxBody + 1, "4 MiB"}} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(tc.code)
			if tc.size > 0 {
				io.CopyN(w, strings.NewReader(strings.Repeat("x", tc.size)), int64(tc.size))
			}
		}))
		api, err := newBackend(srv.URL, "", "")
		if err != nil {
			t.Fatal(err)
		}
		_, err = api.list(context.Background(), "vm", listInput{Namespace: "lab"})
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("expected %s, got %v", tc.want, err)
		}
	}
}
