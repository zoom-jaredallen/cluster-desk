package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"crypto/sha256"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func registryHash(data string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(data))) }

func registryFixture(t *testing.T, handler http.HandlerFunc) imageSource {
	t.Helper()
	remote := httptest.NewTLSServer(handler)
	t.Cleanup(remote.Close)
	return imageSource{host: strings.TrimPrefix(remote.URL, "https://"), repositories: []string{"team/notes"}, namespaces: []string{"lab"}, transport: remote.Client().Transport, token: "fixture-read-only"}
}

func TestImageRegistryPlatforms(t *testing.T) {
	cfg := `{"architecture":"amd64","os":"linux"}`
	single := fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":"application/vnd.oci.image.config.v1+json","digest":"%s","size":%d},"layers":[{"digest":"%s"}]}`, registryHash(cfg), len(cfg), registryHash("layer"))
	desc := func(os, arch string) string {
		return fmt.Sprintf(`{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"%s","size":541,"platform":{"os":%q,"architecture":%q}}`, registryHash(os+arch), os, arch)
	}
	idx := func(parts ...string) string {
		return `{"schemaVersion":2,"mediaType":"application/vnd.oci.image.index.v1+json","manifests":[` + strings.Join(parts, ",") + "]}"
	}
	dual := idx(desc("linux", "arm64"), desc("linux", "amd64"), desc("windows", "amd64"))
	for _, tc := range []struct {
		name, body string
		want       []string
		calls      int32
	}{
		{"dual", dual, []string{"amd64", "arm64"}, 1},
		{"single", single, []string{"amd64"}, 2},
		{"amd", idx(desc("linux", "amd64")), []string{"amd64"}, 1},
		{"nonlinux", idx(desc("windows", "amd64")), []string{}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			source := registryFixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer fixture-read-only" {
					t.Error("unexpected request or credentials")
				}
				switch r.URL.Path {
				case "/v2/team/notes/manifests/current":
					fmt.Fprint(w, tc.body)
				case "/v2/team/notes/blobs/" + registryHash(cfg):
					fmt.Fprint(w, cfg)
				default:
					t.Error("unexpected metadata or layer access")
					w.WriteHeader(400)
				}
			})
			result, err := source.resolve(t.Context(), "lab", "team/notes", "current")
			if err != nil || result.digest != registryHash(tc.body) || !slices.Equal(result.platforms, tc.want) || calls.Load() != tc.calls {
				t.Fatalf("got %+v %v, calls %d", result, err, calls.Load())
			}
		})
	}
}

func TestImageRegistryIsolation(t *testing.T) {
	var calls atomic.Int32
	s := registryFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(403) })
	for _, in := range [][3]string{{"other", "team/notes", "v1"}, {"lab", "team/notes-bad", "v1"}, {"lab", "team/notes", "../other"}, {"lab", "team/notes", "sha256:bad"}, {"lab", "team/notes", "v1?token=bad"}} {
		if _, err := s.resolve(t.Context(), in[0], in[1], in[2]); err == nil {
			t.Error("accepted out of scope input")
		}
	}
	if calls.Load() != 0 {
		t.Fatal("unauthorized requests reached registry")
	}
	var leaked atomic.Bool
	foreign := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked.Store(true) }))
	defer foreign.Close()
	for _, tc := range []string{"redirect", "challenge", "denied", "oversize", "wrongDigest", "header", "canceled", "deadline"} {
		t.Run(tc, func(t *testing.T) {
			s := registryFixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch tc {
				case "redirect":
					http.Redirect(w, r, foreign.URL, 307)
				case "challenge":
					w.Header().Set("WWW-Authenticate", `Bearer realm="`+foreign.URL+`",service="bad"`)
					w.WriteHeader(401)
				case "denied":
					w.WriteHeader(403)
					fmt.Fprint(w, "fixture-read-only")
				case "oversize":
					fmt.Fprint(w, strings.Repeat(" ", 2<<20)+"{}")
				case "header":
					w.Header().Set("Docker-Content-Digest", registryHash("different"))
					fmt.Fprint(w, "{}")
				case "wrongDigest":
					fmt.Fprint(w, "{}")
				default:
					<-r.Context().Done()
				}
			})
			ref := "current"
			if tc == "wrongDigest" {
				ref = registryHash("expected")
			}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if tc == "canceled" {
				cancel()
			}
			_, err := s.resolve(ctx, "lab", "team/notes", ref)
			if err == nil || strings.Contains(err.Error(), "fixture-read-only") || leaked.Load() {
				t.Fatal("expected safe failure")
			}
			if tc == "canceled" && !errors.Is(err, context.Canceled) || tc == "deadline" && !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("lost cancellation: %v", err)
			}
		})
	}
}

func TestImageRegistryRoutes(t *testing.T) {
	var allowed atomic.Bool
	allowed.Store(true)
	cluster := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
			fmt.Fprintf(w, `{"apiVersion":"authorization.k8s.io/v1","kind":"SelfSubjectAccessReview","status":{"allowed":%t}}`, allowed.Load())
		case "/api/v1/nodes":
			w.WriteHeader(403)
		case "/apis/apps/v1/namespaces/lab/deployments":
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"DeploymentList","items":[]}`)
		default:
			t.Errorf("unexpected call %s", r.URL.Path)
			w.WriteHeader(403)
		}
	}))
	defer cluster.Close()
	dir := t.TempDir()
	srv := &Server{Mode: "local", Cluster: &kube.Connection{Base: cluster.URL}, ImageRegistryDir: dir}
	var calls atomic.Int32
	registry := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer fixture-read-only" {
			t.Error("missing token")
		}
		switch r.URL.Path {
		case "/v2/team/notes/tags/list":
			if r.URL.Query().Get("last") == "" {
				fmt.Fprint(w, `{"name":"team/notes","tags":["a","b"]}`)
			} else {
				fmt.Fprint(w, `{"name":"team/notes","tags":["b"]}`)
			}
		case "/v2/team/notes/manifests/a":
			fmt.Fprintf(w, `{"schemaVersion":2,"mediaType":"%s","manifests":[{"digest":"%s","mediaType":"%s","size":300,"platform":{"os":"linux","architecture":"arm64"}}]}`, ociIndex, registryHash("child"), ociImage)
		default:
			t.Errorf("unexpected registry request")
			w.WriteHeader(500)
		}
	}))
	defer registry.Close()
	write := func(key, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, key), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("ca.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: registry.Certificate().Raw})))
	write("token", "fixture-read-only")
	write("profiles.json", fmt.Sprintf(`[{"id":"lab","host":%q,"namespaces":["lab"],"repositories":["team/notes"],"caFile":"ca.pem","tokenFile":"token"},{"id":"private","host":"private.invalid","namespaces":["other"],"repositories":["hidden"]}]`, strings.TrimPrefix(registry.URL, "https://")))
	invoke := func(path, body string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "/api/v1/namespaces/lab/"+path, strings.NewReader(body))
		r.SetPathValue("ns", "lab")
		if strings.Contains(path, "/tags?") {
			r.SetPathValue("id", "lab")
		}
		if err := srv.imageRegistry(w, r, cluster.Client()); err != nil {
			fail(w, err)
		}
		data := w.Body.String()
		if w.Code != code || strings.Contains(data, "fixture-read-only") || strings.Contains(data, "hidden") {
			t.Fatalf("unexpected status or profile exposure, got %d wanted %d", w.Code, code)
		}
		return data
	}
	if !strings.Contains(invoke("image-registries", "", 200), "team/notes") {
		t.Fatal("missing allowed profile")
	}
	path := "image-registries/lab/tags?repository=team/notes&limit=1"
	var page client.ImageTags
	if json.Unmarshal([]byte(invoke(path, "", 200)), &page) != nil || page.Continue == "" || !slices.Equal(page.Tags, []string{"a"}) {
		t.Fatal("first page")
	}
	invoke(path+"&continue=bad", "", 400)
	if !strings.Contains(invoke(path+"&continue="+page.Continue, "", 200), `"b"`) {
		t.Fatal("next page")
	}
	const selection = `{"profile":"lab","repository":"team/notes","reference":"a"`
	if !strings.Contains(invoke("images/resolve", selection+"}", 200), "warnings") {
		t.Fatal("expected incomplete node coverage")
	}
	invoke("images/resolve", selection+`,"expectedDigest":"`+registryHash("old")+`"}`, 409)
	allowed.Store(false)
	invoke("images/resolve", selection+"}", 403)
	allowed.Store(true)
	write("profiles.json", "[]")
	invoke("images/resolve", selection+"}", 403)
	if calls.Load() != 4 {
		t.Fatalf("unexpected registry call count %d", calls.Load())
	}
}
