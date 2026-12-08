package app

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
)

type gitMock func(*http.Request) (*http.Response, error)

func (m gitMock) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }

func TestGitReviewBindsLiveSourceAndStorage(t *testing.T) {
	f := administrationFixture(t, true)
	f.resources[rtVM] = strings.Replace(f.resources[rtVM], `"team":"red"`, `"kustomize.toolkit.fluxcd.io/name":"apps","kustomize.toolkit.fluxcd.io/namespace":"flux"`, 1)
	f.resources[rtVM] = strings.Replace(f.resources[rtVM], `"running":false`, `"runStrategy":"Halted"`, 1)
	head := strings.Repeat("a", 40)
	rev := "main@sha1:" + head
	ready := `"conditions":[{"type":"Ready","status":"True","observedGeneration":1}]`
	k := "/apis/kustomize.toolkit.fluxcd.io/v1/namespaces/flux/kustomizations/apps"
	src := "/apis/source.toolkit.fluxcd.io/v1/namespaces/flux/gitrepositories/repo"
	f.resources[k] = `{"apiVersion":"kustomize.toolkit.fluxcd.io/v1","kind":"Kustomization","metadata":{"name":"apps","namespace":"flux","uid":"ks","resourceVersion":"1","generation":1},"spec":{"prune":true,"path":"./apps","sourceRef":{"kind":"GitRepository","name":"repo"}},"status":{` + ready + `,"lastAppliedRevision":"` + rev + `","inventory":{"entries":[{"id":"lab_guest_kubevirt.io_VirtualMachine","v":"v1"}]}}}`
	f.resources[src] = `{"apiVersion":"source.toolkit.fluxcd.io/v1","kind":"GitRepository","metadata":{"name":"repo","namespace":"flux","uid":"src","resourceVersion":"1","generation":1},"spec":{"url":"ssh://git@ssh.github.com:443/org/lab","ref":{"branch":"main"}},"status":{` + ready + `,"artifact":{"revision":"` + rev + `"}}}`
	allow := true
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/selfsubjectaccessreviews") {
			json.NewEncoder(w).Encode(map[string]any{"status": map[string]bool{"allowed": allow}})
			return
		}
		if r.Method != "GET" {
			t.Errorf("unexpected Kubernetes write %s", r.Method)
		}
		b, ok := f.resources[r.URL.Path]
		if !ok {
			w.WriteHeader(404)
			b = `{"message":"absent"}`
		}
		io.WriteString(w, b)
	}))
	defer api.Close()
	commits := 0
	g := gitvm.Git{Repo: "org/lab", Branch: "main", Token: "github_pat_example_only", Transport: gitMock(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		var data string
		switch {
		case bytes.Contains(b, []byte("createCommitOnBranch")):
			commits++
			data = `{"createCommitOnBranch":{"commit":{"oid":"` + strings.Repeat("b", 40) + `"}}}`
		case bytes.Contains(b, []byte("kustomization.yaml")):
			data = `{"repository":{"object":{"text":"namespace: lab\nresources:\n  - guest.yaml\n  - disk.yaml\n"}}}`
		case bytes.Contains(b, []byte("guest.yaml")):
			data = `{"repository":{"object":{"text":"apiVersion: kubevirt.io/v1\nkind: VirtualMachine\nmetadata: {name: guest}\nspec: {runStrategy: Halted}\n"}}}`
		default:
			data = `{"repository":{"ref":{"target":{"oid":"` + head + `"}}}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":` + data + `}`))}, nil
	})}
	s := Server{Cluster: &kube.Connection{Base: api.URL}}
	in := client.VMGitRequest{Action: "delete", File: "guest.yaml"}
	run := func(ok bool) client.VMGitChange {
		t.Helper()
		body, _ := json.Marshal(in)
		r := httptest.NewRequest("POST", "/", bytes.NewReader(body))
		r.SetPathValue("ns", "lab")
		r.SetPathValue("name", "guest")
		r.Header.Set("X-ClusterDesk-VM-UID", "vm")
		w := httptest.NewRecorder()
		err := s.reviewGit(w, r, api.Client(), g)
		if (err == nil) != ok {
			t.Fatalf("expected success %v, got %v", ok, err)
		}
		var out client.VMGitChange
		if ok && json.Unmarshal(w.Body.Bytes(), &out) != nil {
			t.Fatal("invalid review")
		}
		return out
	}
	out := run(true)
	if len(out.Disks) != 1 || out.Disks[0] != "data" || out.Review == "" || out.Commit != "" {
		t.Fatal(out)
	}
	in.Review = out.Review
	in.ConfirmName = "other"
	run(false)
	in.ConfirmName = "guest"
	allow = false
	run(false)
	allow = true
	for _, tc := range []struct{ p, from, to string }{
		{k, "lab_guest", "other_guest"}, {k, `"prune":true`, `"prune":false`}, {src, "org/lab", "org/other"}, {src, "observedGeneration\":1", "observedGeneration\":2"}, {rtVM, `"resourceVersion":"1"`, `"resourceVersion":"2"`}, {rtVM, `"volumes"`, `"volumesChanged"`},
	} {
		old := f.resources[tc.p]
		f.resources[tc.p] = strings.Replace(old, tc.from, tc.to, 1)
		run(false)
		f.resources[tc.p] = old
	}
	head = strings.Repeat("d", 40)
	run(false)
	head = strings.Repeat("a", 40)
	if commits != 0 || run(true).Commit == "" || commits != 1 {
		t.Fatal("unexpected commit count", commits)
	}
}
func TestGitCredentialAccess(t *testing.T) {
	for _, s := range []*Server{{Mode: "local"}, {Mode: "cluster", Writes: true}, {Mode: "managed", Writes: true, Managed: &Managed{}}} {
		r := httptest.NewRequest("POST", "/", nil)
		if s.gitConnection(httptest.NewRecorder(), r, nil) == nil || s.gitAdmin(r) {
			t.Fatal("credential access without administrator")
		}
	}
}
