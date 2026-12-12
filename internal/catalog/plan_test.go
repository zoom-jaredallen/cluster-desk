package catalog

import (
	"context"
	"encoding/base64"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestVerifiedCatalogRejectsTampering(t *testing.T) {
	files, _ := fs.Sub(bundled, "curated")
	keyText, _ := fs.ReadFile(files, "public.key")
	key, _ := base64.RawURLEncoding.DecodeString(strings.TrimSpace(string(keyText)))
	for _, name := range []string{"index.json", "index.sig", "values.json", "cert-manager.yaml"} {
		t.Run(name, func(t *testing.T) {
			contents := fstest.MapFS{}
			for _, file := range []string{"index.json", "index.sig", "values.json", "cert-manager.yaml"} {
				b, err := fs.ReadFile(files, file)
				if err != nil {
					t.Fatal(err)
				}
				contents[file] = &fstest.MapFile{Data: b}
			}
			contents[name] = &fstest.MapFile{Data: []byte("altered")}
			if _, err := verifiedIndex(contents, key); err == nil {
				t.Fatal("accepted modified " + name)
			}
		})
	}
}

const ready = `{"metadata":{"name":"flux-system","generation":2},"status":{"artifact":{"revision":"main@sha1:abc"},"lastAppliedRevision":"main@sha1:abc","conditions":[{"type":"Ready","status":"True","observedGeneration":2}]}}`

func discovery(gv string, resources ...string) string {
	var items []string
	for _, r := range resources {
		items = append(items, fmt.Sprintf(`{"name":%q}`, r))
	}
	return fmt.Sprintf(`{"groupVersion":%q,"resources":[%s]}`, strings.TrimPrefix(gv, "/apis/"), strings.Join(items, ","))
}
func fixture() map[string]string {
	return map[string]string{
		fluxSource: discovery(fluxSource, "gitrepositories", "ocirepositories"), fluxHelm: discovery(fluxHelm, "helmreleases"), fluxKustomize: discovery(fluxKustomize, "kustomizations"),
		fluxSource + defaultFlux + "/gitrepositories/flux-system": ready, fluxKustomize + defaultFlux + "/kustomizations/flux-system": ready,
		fluxHelm + "/helmreleases": `{"items":[]}`, "/version": `{"major":"1","minor":"34+"}`,
		"/api/v1/nodes": `{"items":[{"status":{"nodeInfo":{"operatingSystem":"linux","architecture":"arm64"}}},{"status":{"nodeInfo":{"operatingSystem":"linux","architecture":"amd64"}}}]}`,
	}
}
func fixtureServer(t *testing.T, paths map[string]string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected mutation", r.Method, r.URL.Path)
		}
		resp, ok := paths[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if resp == "forbidden" {
			w.WriteHeader(403)
			return
		}
		fmt.Fprint(w, resp)
	}))
	t.Cleanup(srv.Close)
	return srv
}
func TestGitOpsPlanIsStableAndPinned(t *testing.T) {
	srv := fixtureServer(t, fixture())
	first, err := Preview(context.Background(), srv.Client(), srv.URL, "cert-manager")
	if err != nil {
		t.Fatal(err)
	}
	again, err := Preview(context.Background(), srv.Client(), srv.URL, "cert-manager")
	if err != nil {
		t.Fatal(err)
	}
	if first.State != "review" || again.Manifest != first.Manifest || first.StandaloneAvailable || !strings.Contains(first.Manifest, first.Digest) {
		t.Fatal(first)
	}
	idx, _ := currentIndex()
	for _, image := range idx.Entries[0].Images {
		if !strings.Contains(first.Manifest, image.Digest) {
			t.Error("missing pin", image.Repository)
		}
	}
}
func TestPlanRejectsUnsafeInputs(t *testing.T) {
	for _, tc := range []struct{ name, path, response string }{
		{"arch", "/api/v1/nodes", `{"items":[{"status":{"nodeInfo":{"operatingSystem":"linux","architecture":"mips"}}}]}`},
		{"nodes truncated", "/api/v1/nodes", `{"metadata":{"continue":"next"},"items":[]}`},
		{"unserved OCI", fluxSource, discovery(fluxSource, "gitrepositories")},
		{"unsupported Kubernetes", "/version", `{"major":"1","minor":"32"}`},
		{"orphaned webhook", "/apis/admissionregistration.k8s.io/v1/validatingwebhookconfigurations/cert-manager-webhook", `{"metadata":{"name":"cert-manager-webhook"}}`},
		{"orphaned issuer API", "/apis/apiextensions.k8s.io/v1/customresourcedefinitions/issuers.cert-manager.io", `{"metadata":{"name":"issuers.cert-manager.io"}}`},
		{"orphaned injector", "/apis/apps/v1/namespaces/cert-manager/deployments/cert-manager-cainjector", `{"metadata":{"name":"cert-manager-cainjector"}}`},
		{"unreadable mutating webhook", "/apis/admissionregistration.k8s.io/v1/mutatingwebhookconfigurations/cert-manager-webhook", "forbidden"},
		{"orphaned source", fluxSource + defaultFlux + "/ocirepositories/cert-manager", ready},
		{"other owner", fluxHelm + "/helmreleases", `{"items":[{"metadata":{"name":"other"},"spec":{"releaseName":"cert-manager"}}]}`},
		{"unknown ownership", fluxHelm + "/helmreleases", "forbidden"},
		{"stale generation", fluxSource + defaultFlux + "/gitrepositories/flux-system", strings.Replace(ready, `"generation":2`, `"generation":3`, 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			paths := fixture()
			paths[tc.path] = tc.response
			srv := fixtureServer(t, paths)
			p, err := Preview(context.Background(), srv.Client(), srv.URL, "cert-manager")
			if err == nil && p.State != "blocked" || p.Manifest != "" || p.StandaloneAvailable {
				t.Fatal(p, err)
			}
		})
	}
}
func TestLifecycleReadsControllerOutcomes(t *testing.T) {
	for _, tc := range []struct{ id, path, response, state string }{
		{"flux", fluxKustomize + defaultFlux + "/kustomizations/flux-system", ready, "ready"},
		{"flux", fluxKustomize + defaultFlux + "/kustomizations/flux-system", strings.Replace(ready, `"lastAppliedRevision":"main@sha1:abc"`, `"lastAppliedRevision":"older"`, 1), "progressing"},
		{"cert-manager", fluxHelm + defaultFlux + "/helmreleases/cert-manager", strings.Replace(ready, `"status":"True"`, `"status":"False"`, 1), "failed"},
		{"cert-manager", fluxHelm + defaultFlux + "/helmreleases/cert-manager", strings.Replace(ready, `"generation":2`, `"generation":3`, 1), "progressing"},
	} {
		paths := fixture()
		paths[tc.path] = tc.response
		srv := fixtureServer(t, paths)
		p, err := Preview(context.Background(), srv.Client(), srv.URL, tc.id)
		if err != nil || p.State != tc.state || p.Manifest != "" {
			t.Fatal(p, err)
		}
	}
}
