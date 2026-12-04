package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"encoding/json"
	"errors"
	"fmt"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func testNamespace(name string) *u.Unstructured {
	return &u.Unstructured{Object: object{"apiVersion": "v1", "kind": "Namespace", "metadata": object{"name": name, "uid": "uid-one", "resourceVersion": "3"}, "status": object{"phase": "Active"}}}
}
func TestNamespaceOwnership(t *testing.T) {
	for _, name := range []string{"default", "kube-system", "kube-public", "flux-system", "cluster-desk", "cert-manager", "kubevirt", "cdi", "longhorn-system"} {
		if v := namespaceSummary(testNamespace(name), true, false, false); len(v.Actions) > 0 {
			t.Fatal(name, v)
		}
	}
	o := testNamespace("lab-tools")
	if v := namespaceSummary(o, true, false, false); !slices.Contains(v.Actions, "adopt") {
		t.Fatal(v)
	}
	for _, v := range []bool{false, true} {
		if len(namespaceSummary(o, v, true, false).Actions) != 0 || len(namespaceSummary(o, v, false, true).Actions) != 0 {
			t.Fatal("protected or enrolled")
		}
	}
	o.SetLabels(map[string]string{"team": "media"})
	fields := adoptionFields(o, "operator")
	if fields["metadata/labels"].(map[string]string)["team"] != "media" {
		t.Fatal("lost labels")
	}
	o.SetLabels(fields["metadata/labels"].(map[string]string))
	o.SetAnnotations(fields["metadata/annotations"].(map[string]string))
	if !slices.Contains(namespaceSummary(o, true, false, false).Actions, "delete") {
		t.Fatal("adoption missing")
	}
	o.SetUID("uid-two")
	if len(namespaceSummary(o, true, false, false).Actions) > 0 {
		t.Fatal("reused name")
	}
	o.SetUID("uid-one")
	o.SetLabels(map[string]string{ownerKey: "true", "kustomize.toolkit.fluxcd.io/name": "owner"})
	if len(namespaceSummary(o, true, false, false).Actions) > 0 {
		t.Fatal("external owner")
	}
}

func TestNamespaceImpactAndAdoptionRequests(t *testing.T) {
	t.Setenv("CLUSTERDESK_NAMESPACE_ADOPTION", "true")
	var blocked, unavailable, changed bool
	var writes int
	o := testNamespace("media")
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "selfsubjectaccessreviews"):
			fmt.Fprint(w, `{"status":{"allowed":true}}`)
		case strings.HasSuffix(path, "kustomizations"):
			if unavailable {
				http.Error(w, "unavailable", 403)
				return
			}
			if blocked {
				fmt.Fprint(w, `{"apiVersion":"v1","kind":"List","items":[{"status":{"inventory":{"entries":[{"id":"_media__Namespace"}]}}}]}`)
				return
			}
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"List","items":[]}`)
		case strings.HasSuffix(path, "/pods") && changed:
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"List","items":[{"metadata":{"uid":"new-pod"}}]}`)
		case path == "/api/v1/namespaces" && r.Method == "POST":
			var v u.Unstructured
			json.NewDecoder(r.Body).Decode(&v.Object)
			if v.GetName() != "production" || v.GetAnnotations()[namespaceCreator] == "" {
				t.Error("missing creator or arbitrary name")
			}
			writes++
			json.NewEncoder(w).Encode(o)
		case path == "/api/v1/namespaces/media":
			if r.Method == "PATCH" {
				var ops []object
				json.NewDecoder(r.Body).Decode(&ops)
				if len(ops) != 4 || ops[0]["value"] != "uid-one" || ops[1]["value"] != "3" {
					t.Error("missing patch guards")
					return
				}
				for _, op := range ops[2:] {
					o.Object["metadata"].(object)[strings.TrimPrefix(op["path"].(string), "/metadata/")] = op["value"]
				}
				writes++
			}
			if r.Method == "DELETE" {
				var opts meta.DeleteOptions
				json.NewDecoder(r.Body).Decode(&opts)
				if opts.Preconditions == nil || string(*opts.Preconditions.UID) != "uid-one" || *opts.Preconditions.ResourceVersion != "3" {
					t.Error("delete preconditions")
				}
				writes++
				fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","status":"Success"}`)
				return
			}
			json.NewEncoder(w).Encode(o)
		default:
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"List","items":[]}`)
		}
	}))
	defer upstream.Close()
	s := Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	call := func(method, body string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "http://localhost/api/v1/managed-namespaces?name=media", strings.NewReader(body))
		w := httptest.NewRecorder()
		err := s.platform(w, r, upstream.Client())
		code := w.Code
		if err != nil {
			var e *kube.Error
			if !errors.As(err, &e) {
				t.Fatal(err)
			}
			code = e.Code
		}
		if code != want {
			t.Fatalf("wanted %d got %d %v", want, code, err)
		}
		return w.Body.String()
	}
	call("POST", `{"action":"create","name":"production"}`, 202)
	call("POST", `{"action":"create","name":"kube-system"}`, 400)
	adopt := `{"action":"adopt","name":"media","confirmName":"media","uid":"uid-one","resourceVersion":"3","acknowledgeOwnership":true}`
	call("POST", strings.Replace(adopt, "uid-one", "stale", 1), 409)
	call("POST", strings.Replace(adopt, "true", "false", 1), 400)
	blocked = true
	call("POST", adopt, 403)
	blocked = false
	unavailable = true
	call("POST", adopt, 403)
	unavailable = false
	call("POST", adopt, 202)
	var result client.ManagedList
	if err := json.Unmarshal([]byte(call("GET", "", 200)), &result); err != nil {
		t.Fatal(err)
	}
	v := result.Items[0]
	if v.ReviewToken == "" || v.AdoptedBy != "local" {
		t.Fatal(v)
	}
	del := `{"action":"delete","name":"media","confirmName":"media","uid":"uid-one","resourceVersion":"3","reviewToken":"` + v.ReviewToken + `"}`
	changed = true
	call("POST", del, 409)
	changed = false
	call("POST", del, 202)
	if writes != 3 {
		t.Fatal(writes)
	}
}

func TestNamespaceScopeNamesOnly(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/namespaces" || r.Method != "GET" || r.URL.Query().Get("limit") == "" {
			t.Error("unexpected directory request", r.URL)
			w.WriteHeader(403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		name, next := "alpha", "page2"
		if r.URL.Query().Get("continue") == "page2" {
			name, next = "beta", ""
		}
		fmt.Fprintf(w, `{"apiVersion":"v1","kind":"NamespaceList","metadata":{"continue":%q},"items":[{"metadata":{"name":%q,"annotations":{"example":"omit-me"}}}]}`, next, name)
	}))
	defer upstream.Close()
	s := Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	r := httptest.NewRequest("GET", "/api/v1/managed-namespaces?view=scope", nil)
	w := httptest.NewRecorder()
	if err := s.platform(w, r, upstream.Client()); err != nil {
		t.Fatal(err)
	}
	var list client.ManagedList
	if json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Items) != 2 || list.Items[1].Name != "beta" || strings.Contains(w.Body.String(), "omit-me") {
		t.Fatal(w.Body.String())
	}
}
