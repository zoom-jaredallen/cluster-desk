package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/app"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type authorizedTransport struct {
	token string
	next  http.RoundTripper
}

func (tr authorizedTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+tr.token)
	return tr.next.RoundTrip(r)
}

func TestRemoteParityAndAuthorization(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	var revoked atomic.Bool
	// The Kubernetes fixture enforces disjoint namespaced reads and lets the test revoke a live caller.
	k8s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sub := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer kube-")
		if sub != "alice" && sub != "bob" {
			t.Error("unexpected downstream credential")
			w.WriteHeader(401)
			return
		}
		if revoked.Load() {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /apis/cert-manager.io/v1/namespaces/" + sub + "/certificates":
			fmt.Fprintf(w, `{"apiVersion":"cert-manager.io/v1","kind":"CertificateList","items":[{"metadata":{"name":"leaf","namespace":%q},"spec":{"issuerRef":{"name":"ca"}},"status":{"conditions":[{"type":"Ready","status":"True"}]}}]}`, sub)
		case "GET /apis/velero.io/v1":
			io.WriteString(w, `{"apiVersion":"v1","kind":"APIResourceList","groupVersion":"velero.io/v1","resources":[{"name":"backups","namespaced":true,"kind":"Backup","verbs":["list"]}]}`)
		case "GET /apis/velero.io/v1/namespaces/" + sub + "/backups":
			fmt.Fprintf(w, `{"apiVersion":"velero.io/v1","kind":"BackupList","items":[{"metadata":{"name":%q,"namespace":%q},"spec":{"credential":"raw-backup-content"},"status":{"phase":"Completed","message":"raw-provider-message"}}]}`, "nightly-"+sub, sub)
		case "POST /apis/authentication.k8s.io/v1/selfsubjectreviews":
			fmt.Fprintf(w, `{"apiVersion":"authentication.k8s.io/v1","kind":"SelfSubjectReview","status":{"userInfo":{"username":%q}}}`, sub)
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer k8s.Close()
	reg, err := modules.NewVerified("../../examples/modules", "../../examples/module-trust/example.pem")
	if err != nil {
		t.Fatal(err)
	}
	service := &app.Server{Mode: "cluster", Modules: reg, Cluster: &kube.Connection{Base: k8s.URL, Transport: k8s.Client().Transport}}
	productionHandler := service.Handler()
	var localMode atomic.Bool
	desk := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if localMode.Load() && r.URL.Path == "/api/v1/session" {
			io.WriteString(w, `{"mode":"local","authenticated":true}`)
			return
		}
		productionHandler.ServeHTTP(w, r)
	}))
	defer desk.Close()
	remoteServer := httptest.NewUnstartedServer(nil)
	endpoint := "https://" + remoteServer.Listener.Addr().String() + "/mcp"
	issuer := httptest.NewUnstartedServer(nil)
	iss := "https://" + issuer.Listener.Addr().String()
	issuer.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, pw, _ := r.BasicAuth()
		if r.URL.Path != "/introspect" || r.Method != "POST" || id != "adapter" || pw != "secret" {
			w.WriteHeader(401)
			return
		}
		token := r.FormValue("token")
		claims := map[string]any{"active": true, "token_type": "Bearer", "sub": "alice", "iss": iss, "aud": endpoint, "exp": time.Now().Add(time.Hour).Unix(), "scope": readScope}
		switch token {
		case "mcp-alice":
		case "mcp-bob":
			claims["sub"] = "bob"
			claims["aud"] = []string{endpoint}
		case "kube-alice":
			claims["aud"] = "kubernetes"
		case "other-audience":
			claims["aud"] = []string{endpoint, "kubernetes"}
		case "other-issuer":
			claims["iss"] = "https://wrong.example"
		case "refresh":
			claims["token_type"] = "refresh_token"
		case "inactive":
			claims["active"] = false
		case "expired":
			claims["exp"] = time.Now().Add(-time.Minute).Unix()
		case "no-scope":
			claims["scope"] = "other"
		case "unmapped":
			claims["sub"] = "admin"
		default:
			w.WriteHeader(401)
			return
		}
		json.NewEncoder(w).Encode(claims)
	})
	issuer.StartTLS()
	defer issuer.Close()
	dir := t.TempDir()
	secret := func(name, value string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	config := remoteConfig{Resource: endpoint, Issuer: iss, IntrospectionURL: iss + "/introspect", ClientID: "adapter", ClientSecretFile: secret("client", "secret"), ClusterDeskURL: desk.URL, ClusterID: "lab", Subjects: map[string]binding{}}
	for _, sub := range []string{"alice", "bob"} {
		config.Subjects[sub] = binding{Namespace: sub, TokenFile: secret(sub, "kube-"+sub)}
	}
	handler, err := remoteHandler(config, desk.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	remoteServer.Config.Handler = handler
	remoteServer.StartTLS()
	defer remoteServer.Close()
	request := func(method, path, token, origin string) (int, string, string) {
		req, err := http.NewRequestWithContext(ctx, method, remoteServer.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := remoteServer.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp.StatusCode, string(data), resp.Header.Get("WWW-Authenticate")
	}
	for _, tc := range []struct {
		token  string
		status int
	}{{"", 401}, {"kube-alice", 401}, {"other-audience", 401}, {"other-issuer", 401}, {"inactive", 401}, {"expired", 401}, {"unmapped", 401}, {"refresh", 401}, {"no-scope", 403}} {
		code, body, challenge := request("POST", "/mcp", tc.token, "")
		if code != tc.status || !strings.Contains(challenge, "/.well-known/oauth-protected-resource/mcp") || (tc.token != "" && strings.Contains(body, tc.token)) {
			t.Fatalf("authorization status %d, challenge %s", code, challenge)
		}
	}
	if code, _, _ := request("POST", "/mcp", "mcp-bob", "https://elsewhere.example"); code != 403 {
		t.Fatalf("cross-origin status %d", code)
	}
	if code, body, _ := request("GET", "/.well-known/oauth-protected-resource/mcp", "", ""); code != 200 || !strings.Contains(body, endpoint) || !strings.Contains(body, readScope) {
		t.Fatal("incorrect OAuth resource metadata")
	}
	for _, sub := range []string{"alice", "bob"} {
		revoked.Store(false)
		t.Run(sub, func(t *testing.T) {
			external, err := client.New(desk.URL, "kube-"+sub, desk.Client().Transport)
			if err != nil {
				t.Fatal(err)
			}
			session, err := mcp.NewClient(&mcp.Implementation{Name: "external-mcp-client", Version: "1"}, nil).Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, HTTPClient: &http.Client{Transport: authorizedTransport{"mcp-" + sub, remoteServer.Client().Transport}}, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			call := func(ns string) *mcp.CallToolResult {
				result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "get_certificate_status", Arguments: map[string]string{"namespace": ns, "name": "leaf"}})
				if err != nil {
					t.Fatal(err)
				}
				return result
			}
			view, err := external.Module(ctx, sub, "certificates")
			if err != nil || len(view.Items) != 1 {
				t.Fatalf("REST inventory: %v, %v", view, err)
			}
			result := call(sub)
			var actual output
			if result.IsError || json.Unmarshal([]byte(result.Content[0].(*mcp.TextContent).Text), &actual) != nil || len(actual.Items) != 1 {
				t.Fatalf("MCP inventory: %+v", result)
			}
			row, projected := view.Items[0], actual.Items[0]
			if row.Name != projected.Name || row.Namespace != projected.Namespace || row.Status != projected.Status || row.Kind != projected.Kind || !reflect.DeepEqual(row.Fields, projected.Fields) || !reflect.DeepEqual(view.Warnings, actual.Warnings) {
				t.Fatal("REST and MCP projections differ")
			}
			resource, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: projected.URI})
			if err != nil || len(resource.Contents) != 1 || !strings.Contains(resource.Contents[0].Text, sub) {
				t.Fatalf("resource read: %v", err)
			}
			moduleCall := func(ns string) *mcp.CallToolResult {
				t.Helper()
				result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_module_resources", Arguments: map[string]string{"namespace": ns, "module": "velero-backups"}})
				if err != nil {
					t.Fatal(err)
				}
				return result
			}
			result = moduleCall(sub)
			projectedJSON := result.Content[0].(*mcp.TextContent).Text
			var backups modulePage
			if result.IsError || json.Unmarshal([]byte(projectedJSON), &backups) != nil || len(backups.Items) != 1 || backups.Items[0].Name != "nightly-"+sub ||
				backups.Items[0].Namespace != sub || backups.Items[0].Fields["Phase"] != "Completed" ||
				strings.Contains(projectedJSON, "raw-backup-content") || strings.Contains(projectedJSON, "raw-provider-message") {
				t.Fatalf("signed module projection: %s", projectedJSON)
			}
			directory, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "list_modules", Arguments: map[string]string{"namespace": sub}})
			if err != nil || directory.IsError || !strings.Contains(directory.Content[0].(*mcp.TextContent).Text, "velero-backups") {
				t.Fatalf("remote module directory: %v, %v", directory, err)
			}
			other := "alice"
			if sub == "alice" {
				other = "bob"
			}
			for _, ns := range []string{other, sub} {
				if ns == sub {
					revoked.Store(true)
				}
				_, err := external.Module(ctx, ns, "certificates")
				var denied *client.HTTPError
				if !errors.As(err, &denied) || denied.Status != 403 || !call(ns).IsError || !moduleCall(ns).IsError {
					t.Fatalf("expected both surfaces to deny access to %s", ns)
				}
			}
			revoked.Store(false)
			localMode.Store(true)
			if !call(sub).IsError || !moduleCall(sub).IsError {
				t.Fatal("remote profile accepted a local kubeconfig backend")
			}
			localMode.Store(false)
		})
	}
}
