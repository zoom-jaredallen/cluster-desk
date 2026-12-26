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
	"net/url"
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
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"DeploymentList","metadata":{"resourceVersion":"1"},"items":[]}`)
		default:
			t.Errorf("unexpected call %s", r.URL.Path)
			w.WriteHeader(403)
		}
	}))
	defer cluster.Close()
	dir := t.TempDir()
	srv := &Server{Mode: "managed", Managed: &Managed{namespaces: []string{"lab"}}, Cluster: &kube.Connection{Base: cluster.URL}, ImageRegistryDir: dir}
	var calls atomic.Int32
	registry := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer fixture-read-only" {
			t.Error("missing token")
		}
		switch r.URL.Path {
		case "/v2/team/notes/tags/list":
			if r.URL.Query().Get("last") == "" {
				w.Header().Set("Link", `</v2/team/notes/tags/list?n=1&last=a>; rel="next"`)
				fmt.Fprint(w, `{"name":"team/notes","tags":["a"]}`)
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
	actor, namespace := "alice", "lab"
	invoke := func(path, body string, code int) string {
		t.Helper()
		w := httptest.NewRecorder()
		method := "GET"
		if body != "" {
			method = "POST"
		}
		r := httptest.NewRequest(method, "/api/v1/namespaces/"+namespace+"/"+path, strings.NewReader(body))
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor, "viewer"}))
		r.SetPathValue("ns", namespace)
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
	actor = "other"
	invoke(path+"&continue="+page.Continue, "", 400)
	actor = "alice"
	invoke("image-registries/lab/tags?repository=team/notes/another&limit=1&continue="+page.Continue, "", 400)
	namespace = "other"
	invoke("image-registries", "", 403)
	namespace = "lab"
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

func TestImageRegistryAnonymousExchange(t *testing.T) {
	for _, mode := range []string{"approved", "issuer", "service", "scope", "duplicate", "revoked", "issuer-denied", "issuer-deadline", "redirect", "preissued", "anonymous"} {
		t.Run(mode, func(t *testing.T) {
			var exchanges, attempts, destinations atomic.Int32
			foreign := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { destinations.Add(1) }))
			defer foreign.Close()
			auth := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				exchanges.Add(1)
				q := r.URL.Query()
				if r.Method != "GET" || r.URL.Path != "/token" || len(q) != 2 || q.Get("service") != "registry.example" || q.Get("scope") != "repository:team/notes:pull" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
					t.Error("unexpected token endpoint request")
				}
				switch mode {
				case "redirect":
					http.Redirect(w, r, foreign.URL, 307)
					return
				case "issuer-denied":
					w.WriteHeader(403)
					fmt.Fprint(w, "temporary-reader")
					return
				case "issuer-deadline":
					<-r.Context().Done()
					return
				}
				fmt.Fprint(w, `{"access_token":"temporary-reader"}`)
			}))
			defer auth.Close()
			config := `{"os":"linux","architecture":"amd64"}`
			manifest := fmt.Sprintf(`{"schemaVersion":2,"mediaType":%q,"config":{"mediaType":"application/vnd.oci.image.config.v1+json","size":%d,"digest":%q,"urls":[%q]},"layers":[{"digest":%q,"urls":[%q]}]}`, ociImage, len(config), registryHash(config), foreign.URL, registryHash("layer"), foreign.URL)
			registry := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				attempts.Add(1)
				if mode == "anonymous" || r.Header.Get("Authorization") == "Bearer temporary-reader" && mode == "approved" {
					if mode == "anonymous" && r.Header.Get("Authorization") != "" {
						t.Error("unexpected anonymous credential")
					}
					switch r.URL.Path {
					case "/v2/team/notes/manifests/current":
						fmt.Fprint(w, manifest)
					case "/v2/team/notes/blobs/" + registryHash(config):
						fmt.Fprint(w, config)
					default:
						t.Error("unexpected registry metadata request")
						w.WriteHeader(400)
					}
					return
				}
				realm, service, scope := auth.URL+"/token", "registry.example", "repository:team/notes:pull"
				switch mode {
				case "issuer":
					realm = foreign.URL + "/token"
				case "service":
					service = "other.example"
				case "scope":
					scope += ",push"
				case "preissued":
					if r.Header.Get("Authorization") != "Bearer fixture-read-only" {
						t.Error("missing preissued reader")
					}
				}
				w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer scope=%q,realm=%q, service=%q`, scope, realm, service))
				if mode == "duplicate" {
					w.Header().Set("WWW-Authenticate", w.Header().Get("WWW-Authenticate")+`, service="registry.example"`)
				}
				w.WriteHeader(401)
			}))
			defer registry.Close()
			dir := t.TempDir()
			registryFile(t, dir, "ca.pem", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: registry.Certificate().Raw})))
			modeConfig := fmt.Sprintf(`,"authEndpoint":%q,"authService":"registry.example"`, auth.URL+"/token")
			if mode == "preissued" {
				registryFile(t, dir, "reader", "fixture-read-only")
				modeConfig = `,"tokenFile":"reader"`
			}
			if mode == "anonymous" {
				modeConfig = ""
			}
			registryFile(t, dir, "profiles.json", fmt.Sprintf(`[{"id":"public","host":%q,"namespaces":["lab"],"repositories":["team/notes"],"caFile":"ca.pem"%s}]`, strings.TrimPrefix(registry.URL, "https://"), modeConfig))
			srv := &Server{ImageRegistryDir: dir}
			profiles, err := srv.imageProfiles("lab")
			if err != nil || len(profiles) != 1 {
				t.Fatalf("profile load: %v", err)
			}
			source, err := profiles[0].source(dir)
			if err != nil {
				t.Fatal(err)
			}
			ctx := t.Context()
			if mode == "issuer-deadline" {
				deadline, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
				defer cancel()
				ctx = deadline
			}
			out, err := source.resolve(ctx, "lab", "team/notes", "current")
			if mode == "approved" || mode == "anonymous" {
				var wantExchanges int32
				if mode == "approved" {
					wantExchanges = 1
				}
				if err != nil || out.digest != registryHash(manifest) || !slices.Equal(out.platforms, []string{"amd64"}) || exchanges.Load() != wantExchanges || attempts.Load() != 2+wantExchanges || destinations.Load() != 0 {
					t.Fatalf("result %+v, error %v, exchanges %d, registry attempts %d", out, err, exchanges.Load(), attempts.Load())
				}
			} else {
				if err == nil || out.digest != "" || strings.Contains(err.Error(), "temporary-reader") || strings.Contains(err.Error(), "fixture-read-only") {
					t.Fatalf("expected safe denial, got %v", err)
				}
				wantExchanges := int32(0)
				if mode == "revoked" || mode == "redirect" || strings.HasPrefix(mode, "issuer-") {
					wantExchanges = 1
				}
				if exchanges.Load() != wantExchanges || destinations.Load() != 0 || attempts.Load() > 2 {
					t.Fatal("unexpected request while handling denial")
				}
				if mode == "issuer-deadline" && !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("lost token endpoint deadline: %v", err)
				}
			}
		})
	}
}

func TestImageRegistryInvalidProfiles(t *testing.T) {
	dir := t.TempDir()
	const base = `[{"id":"lab","host":"registry.example.org","namespaces":["lab"],"repositories":["team/notes"]`
	for _, extra := range []string{
		`,"host":"other.example"`,
		`,"Host":"other.example"`,
		`,"tokenFile":"../reader"`,
		`,"authEndpoint":"https://auth.example/token"`,
		`,"authEndpoint":"http://auth.example/token","authService":"service"`,
		`,"authEndpoint":"https://user@auth.example/token","authService":"service"`,
		`,"authEndpoint":"https://auth.example/token?scope=admin","authService":"service"`,
		`,"authEndpoint":"https://auth.example/../token","authService":"service"`,
		`,"authEndpoint":"https://auth.example/token#bad","authService":"service"`,
		`,"authEndpoint":"https://auth.example/token","authService":"service","tokenFile":"reader"`,
	} {
		registryFile(t, dir, "profiles.json", base+extra+"}]")
		if _, err := (&Server{ImageRegistryDir: dir}).imageProfiles("lab"); err == nil {
			t.Errorf("accepted invalid configuration %s", extra)
		}
	}
	registryFile(t, dir, "profiles.json", base+`,"tokenFile":"reader"}]`)
	other := t.TempDir()
	registryFile(t, other, "credential", "foreign-credential")
	if err := os.Symlink(filepath.Join(other, "credential"), filepath.Join(dir, "reader")); err != nil {
		t.Fatal(err)
	}
	profiles, err := (&Server{ImageRegistryDir: dir}).imageProfiles("lab")
	if err != nil || len(profiles) != 1 {
		t.Fatalf("could not load profile: %v", err)
	}
	if _, err := profiles[0].source(dir); err == nil {
		t.Fatal("accepted a reader file outside the configured directory")
	}
	if err := os.Remove(filepath.Join(dir, "reader")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(dir, "..revision"), 0700); err != nil {
		t.Fatal(err)
	}
	registryFile(t, filepath.Join(dir, "..revision"), "reader", "mounted-token")
	if err := os.Symlink("..revision", filepath.Join(dir, "..data")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("..data/reader", filepath.Join(dir, "reader")); err != nil {
		t.Fatal(err)
	}
	if source, err := profiles[0].source(dir); err != nil || source.token != "mounted-token" {
		t.Fatal("could not load a Kubernetes-mounted reader")
	}
}

func TestImageRegistryTagPages(t *testing.T) {
	for _, tc := range []struct{ name, tags, link string }{
		{"foreign-origin", `["b"]`, `<https://other.example/v2/team/notes/tags/list?n=2&last=b>; rel="next"`},
		{"foreign-repository", `["b"]`, `</v2/team/other/tags/list?n=2&last=b>; rel="next"`},
		{"unsafe-query", `["b"]`, `</v2/team/notes/tags/list?n=2&last=b&scope=other>; rel="next"`},
		{"forged-last", `["b"]`, `</v2/team/notes/tags/list?n=2&last=c>; rel="next"`},
		{"over-limit", `["b","c","d"]`, ""},
		{"lookahead-duplicate", `["b","b"]`, ""},
		{"reverse", `["b","A"]`, ""},
		{"oversized", `["b"],"extra":"` + strings.Repeat("x", 512<<10) + `"`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := registryFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if q := r.URL.Query(); r.URL.Path != "/v2/team/notes/tags/list" || q.Get("n") != "2" || q.Get("last") != "a" {
					t.Error("incorrect continuation request")
				}
				if tc.link != "" {
					w.Header().Set("Link", tc.link)
				}
				fmt.Fprintf(w, `{"name":"team/notes","tags":%s}`, tc.tags)
			})
			if page, next, err := s.tags(t.Context(), "team/notes", "a", 1); err == nil || next != "" || len(page.Tags) != 0 {
				t.Fatal("accepted invalid tag page")
			}
		})
	}
}

func TestImageRegistryObservationCoverage(t *testing.T) {
	image := "registry.example/team/notes@" + registryHash("image")
	deploy := func(namespace, name string) string {
		return fmt.Sprintf(`{"metadata":{"namespace":%q,"name":%q,"uid":%q,"resourceVersion":"1"},"spec":{"template":{"spec":{"initContainers":[{"image":%q}]}}}}`, namespace, name, name, image)
	}
	node := func(platform string) string {
		return fmt.Sprintf(`{"metadata":{"name":"worker","uid":"worker-uid","resourceVersion":"1","labels":{"kubernetes.io/arch":"amd64"}},"status":{"nodeInfo":%s,"images":[{"names":[%q]}]}}`, platform, image)
	}
	observedNode := node(`{"operatingSystem":"linux","architecture":"amd64"}`)
	for _, tc := range []struct {
		name, deployment, node, continuation, state string
		nodeStatus                                  int
		consumers, cached, count                    bool
	}{
		{"complete", deploy("lab", "visible"), observedNode, "", "complete", 200, true, true, true},
		{"partial-node-page", deploy("lab", "visible"), observedNode, "next", "complete", 200, true, true, false},
		{"incomplete-image", deploy("lab", "visible"), observedNode, "", "partial", 200, true, true, false},
		{"missing-node-platform", deploy("lab", "visible"), node(`{}`), "", "complete", 200, true, true, false},
		{"foreign-deployment", deploy("other", "invisible"), observedNode, "", "complete", 200, false, true, true},
		{"oversized-consumers", deploy("lab", "visible") + strings.Repeat(" ", 512<<10), observedNode, "", "complete", 200, false, true, true},
		{"too-many-consumers", strings.TrimSuffix(strings.Repeat(deploy("lab", "visible")+",", 101), ","), observedNode, "", "complete", 200, false, true, true},
		{"denied-nodes", deploy("lab", "visible"), "", "", "complete", 403, true, false, false},
		{"missing-node-api", deploy("lab", "visible"), "", "", "complete", 404, true, false, false},
		{"managed-viewer", deploy("lab", "visible"), "", "", "complete", 0, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Query().Encode() != (url.Values{"limit": {"100"}}).Encode() {
					t.Error("expected bounded reads")
				}
				switch req.URL.Path {
				case "/apis/apps/v1/namespaces/lab/deployments":
					fmt.Fprintf(w, `{"apiVersion":"apps/v1","kind":"DeploymentList","metadata":{"resourceVersion":"1"},"items":[%s]}`, tc.deployment)
				case "/api/v1/nodes":
					if tc.nodeStatus == 0 {
						t.Error("namespace actor requested cluster nodes")
						w.WriteHeader(403)
						return
					}
					w.WriteHeader(tc.nodeStatus)
					fmt.Fprintf(w, `{"apiVersion":"v1","kind":"NodeList","metadata":{"resourceVersion":"1","continue":%q},"items":[%s]}`, tc.continuation, tc.node)
				default:
					t.Errorf("unexpected projection request %s", req.URL.Path)
					w.WriteHeader(403)
				}
			}))
			defer upstream.Close()
			srv := &Server{Mode: "local", Cluster: &kube.Connection{Base: upstream.URL}}
			r := httptest.NewRequest("POST", "/api/v1/namespaces/lab/images/resolve", nil)
			if tc.nodeStatus == 0 {
				srv.Mode, srv.Managed = "managed", &Managed{namespaces: []string{"lab"}}
				r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{"alice", "viewer"}))
			}
			out := client.ImageResolution{Image: image, Platforms: []string{"amd64"}, State: tc.state}
			srv.imageObservations(r, upstream.Client(), "lab", &out)
			if (out.CompatibleNodes != nil) != tc.count || out.CompatibleNodes != nil && *out.CompatibleNodes != 1 ||
				(out.Consumers != nil) != tc.consumers || tc.consumers && !slices.Equal(out.Consumers, []string{"visible"}) ||
				(out.CachedOn != nil) != tc.cached || tc.cached && !slices.Equal(out.CachedOn, []string{"worker"}) ||
				(out.State == "complete") != (tc.name == "complete") {
				t.Fatalf("unexpected observation %+v", out)
			}
		})
	}
}

func registryFile(t *testing.T, dir, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}
