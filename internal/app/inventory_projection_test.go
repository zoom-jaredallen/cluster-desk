package app

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func inventoryClient(reply func(*http.Request) (int, string)) *http.Client {
	return &http.Client{Transport: evidenceTransport(func(r *http.Request) (*http.Response, error) {
		code, body := reply(r)
		return &http.Response{StatusCode: code, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}

func TestTargetPodObservation(t *testing.T) {
	const page = `{"apiVersion":"v1","kind":"PodList","metadata":{"continue":"next"},"items":[
 {"metadata":{"name":"web","namespace":"lab","uid":"%d","labels":{"app":"web"},"deletionTimestamp":"2026-01-01T00:00:00Z","ownerReferences":[{"name":"rs","kind":"ReplicaSet","apiVersion":"apps/v1","uid":"owner","controller":true}]},"status":{"phase":"Running"}},
 {"metadata":{"namespace":"lab","name":"done"},"status":{"phase":"Succeeded"}},
 {"metadata":{"namespace":"lab","name":"failed"},"status":{"phase":"Failed"}}]}`
	var calls int
	last := `{"items":[{"metadata":{"namespace":"lab","name":"new","uid":"new"},"status":{"phase":"Pending"}}]}`
	status := 200
	h := inventoryClient(func(r *http.Request) (int, string) {
		calls++
		if r.URL.Path != "/api/v1/namespaces/lab/pods" || r.URL.Query().Get("limit") != "100" {
			t.Fatal(r.URL)
		}
		if r.URL.Query().Get("continue") == "next" {
			return status, last
		}
		return 200, fmt.Sprintf(page, calls)
	})
	s := Server{Cluster: &kube.Connection{Base: "https://cluster.invalid"}}
	observe := s.targetPods(t.Context(), h, "lab")
	for range 2 {
		got, err := observe()
		if err != nil || calls != 2 || len(got) != 2 || got[1].Name != "new" {
			t.Fatalf("pods=%v calls=%d err=%v", got, calls, err)
		}
		p := got[0]
		if p.Name != "web" || p.UID != "1" || p.Labels["app"] != "web" || p.DeletionTimestamp == nil ||
			len(p.OwnerReferences) != 1 || p.OwnerReferences[0].UID != "owner" || p.OwnerReferences[0].Controller == nil || !*p.OwnerReferences[0].Controller {
			t.Fatal(p)
		}
	}
	if got, err := s.targetPods(t.Context(), h, "lab")(); err != nil || len(got) != 2 || got[0].UID != "3" {
		t.Fatalf("stale review %v %v", got, err)
	}
	for _, last = range []string{
		`{}`,
		`{"kind":"ServiceList","apiVersion":"v1","items":[]}`,
		`{"items":[{"kind":"Secret","metadata":{"namespace":"lab"}}]}`,
		`{"items":[],"items":[]}`,
		`{"items":[{"metadata":{"namespace":"other"},"status":{"phase":"Failed"}}]}`,
		`{"items":[{"metadata":{"namespace":"lab"},"status":{"phase":5}}]}`,
	} {
		if got, err := s.targetPods(t.Context(), h, "lab")(); err == nil || got != nil {
			t.Fatalf("accepted invalid continuation %s: %v", last, got)
		}
	}
	status, last = 403, `{}`
	var upstream *kube.Error
	if got, err := s.targetPods(t.Context(), h, "lab")(); !errors.As(err, &upstream) || upstream.Code != 403 || got != nil {
		t.Fatalf("denied continuation %v %v", got, err)
	}
}

const searchDeployment = `{"apiVersion":"apps/v1","kind":"DeploymentList","metadata":{"continue":"next"},"items":[{"metadata":{"namespace":"lab","name":"web","uid":"deploy","resourceVersion":"42","generation":3},"spec":{"template":{"spec":{"containers":[{"name":"app","image":"registry.example/web:one"}]}}},"status":{"readyReplicas":1,"updatedReplicas":1,"availableReplicas":1,"observedGeneration":3}}]}`

func TestFleetDeploymentSearchFields(t *testing.T) {
	page := searchDeployment
	h := inventoryClient(func(*http.Request) (int, string) { return 200, page })
	clients := kube.NewClients("https://cluster.invalid", h)
	read := func(pos fleetSearchPosition) (fleetDeploymentProjection, error) {
		return fleetDeploymentRows(t.Context(), clients, "lab", map[string]string{"lab": "ns"}, "", pos)
	}
	out, err := read(fleetSearchPosition{})
	want := fleetApplication{Namespace: "lab", NamespaceUID: "ns", Name: "web", UID: "deploy", ResourceVersion: "42", Container: "app", Image: "registry.example/web:one", Ready: 1, Replicas: 1, Healthy: true}
	if err != nil || out.partial || out.next != "next" || len(out.applications) != 1 || out.applications[0] != want {
		t.Fatalf("default replicas %v %v", out, err)
	}
	pos := fleetSearchPosition{Snapshot: fleetStamp(out.applications)}
	for _, tc := range []struct{ old, new string }{
		{`"uid":"deploy"`, `"uid":"replacement"`},
		{`"resourceVersion":"42"`, `"resourceVersion":"43"`},
		{`"observedGeneration":3`, `"observedGeneration":2`},
	} {
		page = strings.Replace(searchDeployment, tc.old, tc.new, 1)
		var conflict *kube.Error
		if _, err := read(pos); !errors.As(err, &conflict) || conflict.Code != 409 {
			t.Fatalf("stale snapshot %s: %v", tc.new, err)
		}
	}
	page = strings.Replace(searchDeployment, `"template":`, `"replicas":0,"template":`, 1)
	page = strings.ReplaceAll(page, `Replicas":1`, `Replicas":0`)
	if out, err := read(fleetSearchPosition{}); err != nil || len(out.applications) != 1 || out.applications[0].Replicas != 0 || !out.applications[0].Healthy {
		t.Fatalf("zero replicas %v %v", out, err)
	}
	for _, page = range []string{
		strings.Replace(searchDeployment, `"containers":[`, `"containers":[{"name":"app","image":"registry.example/web:two"},`, 1),
		strings.Replace(searchDeployment, `"readyReplicas":1`, `"readyReplicas":"invalid"`, 1),
		strings.Replace(searchDeployment, `"namespace":"lab"`, `"namespace":"other"`, 1),
	} {
		if _, err := read(fleetSearchPosition{}); err == nil {
			t.Fatalf("accepted %s", page)
		}
	}
	page = searchDeployment
	if _, err := read(fleetSearchPosition{Cursor: "next"}); err == nil {
		t.Fatal("repeated cursor accepted")
	}
}

// Compare the same operation with and without a large container environment.
// Allow wire-buffer growth, but not a decoded name and value per variable.
func TestInventorySkipsContainerEnvironment(t *testing.T) {
	vars := make([]string, 256)
	for i := range vars {
		vars[i] = fmt.Sprintf(`{"name":"VAR_%d","value":"example"}`, i)
	}
	const url = "https://cluster.invalid"
	s := Server{Cluster: &kube.Connection{Base: url}}
	for _, tc := range []struct {
		name, plain string
		read        func(*http.Client) error
	}{
		{"network", `{"apiVersion":"v1","kind":"PodList","items":[{"metadata":{"namespace":"lab","name":"web","uid":"pod"},"spec":{"containers":[{"name":"app","image":"registry.example/web:one"}]}}]}`, func(h *http.Client) error {
			_, err := s.targetPods(t.Context(), h, "lab")()
			return err
		}},
		{"fleet", searchDeployment, func(h *http.Client) error {
			_, err := fleetDeploymentRows(t.Context(), kube.NewClients(url, h), "lab", map[string]string{"lab": "ns"}, "", fleetSearchPosition{})
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			measure := func(body string) float64 {
				h := inventoryClient(func(*http.Request) (int, string) { return 200, body })
				return testing.AllocsPerRun(5, func() {
					if err := tc.read(h); err != nil {
						t.Fatal(err)
					}
				})
			}
			rich := strings.Replace(tc.plain, `"image":`, `"env":[`+strings.Join(vars, ",")+`],"image":`, 1)
			if extra := measure(rich) - measure(tc.plain); extra > 64 {
				t.Fatalf("unused environment added %.0f allocations", extra)
			}
		})
	}
}

func TestFleetSearchRechecksNamespaceBeforeContinuation(t *testing.T) {
	for _, mode := range []string{"recreated", "revoked"} {
		t.Run(mode, func(t *testing.T) {
			namespaces, deployments := 0, 0
			h := inventoryClient(func(r *http.Request) (int, string) {
				switch r.URL.Path {
				case "/api/v1/namespaces/lab":
					namespaces++
					if namespaces > 1 && mode == "revoked" {
						return 403, `{}`
					}
					return 200, fmt.Sprintf(`{"kind":"Namespace","apiVersion":"v1","metadata":{"name":"lab","uid":"ns-%d","resourceVersion":"1"}}`, namespaces)
				case "/apis/apps/v1/namespaces/lab/deployments":
					deployments++
					return 200, searchDeployment
				default:
					t.Fatal(r.URL)
					return 500, ""
				}
			})
			api := kube.NewClients("https://cluster.invalid", h)
			scopes := []string{"lab"}
			first, pos, err := fleetSearch(t.Context(), api, scopes, "", fleetSearchPosition{})
			if err != nil || len(first.Applications) != 1 || pos == nil || pos.Cursor != "next" {
				t.Fatalf("first page %v %v %v", first, pos, err)
			}
			next, _, err := fleetSearch(t.Context(), api, scopes, "", *pos)
			want := 409
			if mode == "revoked" {
				want = 403
			}
			var problem *kube.Error
			if !errors.As(err, &problem) || problem.Code != want || deployments != 1 || namespaces != 2 || len(next.Applications) != 0 {
				t.Fatalf("namespace reads=%d deployment reads=%d err=%v next=%v", namespaces, deployments, err, next)
			}
		})
	}
}
