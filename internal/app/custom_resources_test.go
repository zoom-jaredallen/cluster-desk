package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	auth "k8s.io/api/authorization/v1"
)

const resourceDirectory = "/api/v1/operations/custom-resource-types?namespace=lab"
const resourceRoute = "/api/v1/namespaces/lab/custom-resources/"

type resourceFixture struct {
	t                                                                                          *testing.T
	handler                                                                                    http.Handler
	deny, cluster, unconfirmed, single, wrongFormat, wrongNS, expired, conditions, unsupported bool
	instanceCalls                                                                              int
}

func newResourceFixture(t *testing.T, rules string) *resourceFixture {
	t.Helper()
	f := &resourceFixture{t: t, conditions: strings.Contains(rules, ":conditions")}
	upstream := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(upstream.Close)
	reg, err := modules.New("")
	if err != nil {
		t.Fatal(err)
	}
	allowed, err := kube.ParseCustomResources(rules)
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "cluster", Modules: reg, CustomResources: allowed, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	f.handler = s.Handler()
	return f
}
func (f *resourceFixture) read(path string, code int) map[string]any {
	f.t.Helper()
	return f.call("GET", path, "caller", code)
}
func (f *resourceFixture) call(method, path, actor string, code int) map[string]any {
	f.t.Helper()
	r := httptest.NewRequest(method, path, nil)
	r.Header.Set("Authorization", "Bearer "+actor)
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	if w.Code != code || strings.Contains(w.Body.String(), "PRIVATE") {
		f.t.Fatalf("got %d, want %d, %s", w.Code, code, w.Body.String())
	}
	var data map[string]any
	if code == 200 && json.Unmarshal(w.Body.Bytes(), &data) != nil {
		f.t.Fatal("invalid API response")
	}
	return data
}
func (f *resourceFixture) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Header.Get("Authorization") != "Bearer caller" {
		f.t.Error("wrong upstream caller")
	}
	if r.URL.Path == "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews" && r.Method == "POST" {
		var review auth.SelfSubjectAccessReview
		if json.NewDecoder(r.Body).Decode(&review) != nil {
			f.t.Error("invalid review")
			return
		}
		attr := review.Spec.ResourceAttributes
		if attr.Verb != "get" && attr.Verb != "list" {
			f.t.Error("unexpected permission probe")
		}
		allowed := !f.deny
		if attr.Resource == "customresourcedefinitions" {
			allowed = !f.unconfirmed
			if attr.Namespace != "" || attr.Group != "apiextensions.k8s.io" {
				f.t.Error("invalid CRD scope")
			}
		} else if attr.Namespace != "lab" || attr.Group != "garden.test" || attr.Resource != "widgets" {
			f.t.Error("invalid resource scope")
		}
		fmt.Fprintf(w, `{"apiVersion":"authorization.k8s.io/v1","kind":"SelfSubjectAccessReview","status":{"allowed":%t}}`, allowed)
		return
	}
	if r.Method != "GET" {
		f.t.Errorf("unexpected %s", r.Method)
		http.Error(w, "PRIVATE", 405)
		return
	}
	switch r.URL.Path {
	case "/apis/garden.test":
		beta := `{"groupVersion":"garden.test/v1beta1","version":"v1beta1"},`
		if f.single {
			beta = ""
		}
		fmt.Fprintf(w, `{"name":"garden.test","versions":[%s{"groupVersion":"garden.test/v1","version":"v1"}],"preferredVersion":{"groupVersion":"garden.test/v1","version":"v1"}}`, beta)
	case "/apis/broken.test":
		http.Error(w, `{"message":"PRIVATE"}`, 503)
	case "/apis/garden.test/v1", "/apis/garden.test/v1beta1":
		fmt.Fprintf(w, `{"groupVersion":%q,"resources":[{"name":"widgets/status","kind":"Widget","namespaced":true,"verbs":["get","list"]},{"name":"widgets","kind":"Widget","namespaced":%t,"verbs":["list","get"]}]}`, strings.TrimPrefix(r.URL.Path, "/apis/"), !f.cluster)
	case "/apis/apiextensions.k8s.io/v1/customresourcedefinitions/widgets.garden.test":
		if f.unconfirmed {
			f.t.Error("denied CRD was read")
		}
		fmt.Fprint(w, `{"apiVersion":"apiextensions.k8s.io/v1","kind":"CustomResourceDefinition","metadata":{"name":"widgets.garden.test","uid":"test-definition"},"spec":{"group":"garden.test","names":{"plural":"widgets","kind":"Widget","listKind":"WidgetCollection"},"scope":"Namespaced","versions":[{"name":"v1","served":true},{"name":"v1beta1","served":true}],"extra":"PRIVATE"}}`)
	case "/apis/garden.test/v1/namespaces/lab/widgets", "/apis/garden.test/v1/namespaces/lab/widgets/relay-0":
		f.instances(w, r)
	default:
		f.t.Errorf("unexpected upstream path %s", r.URL.Path)
		http.Error(w, "PRIVATE", 404)
	}
}

func (f *resourceFixture) instances(w http.ResponseWriter, r *http.Request) {
	f.instanceCalls++
	list := strings.HasSuffix(r.URL.Path, "/widgets")
	kind, version := "PartialObjectMetadata", "meta.k8s.io/v1"
	if f.conditions || f.wrongFormat {
		kind, version = "Widget", "garden.test/v1"
	}
	accept := "application/json"
	if !f.conditions {
		accept += ";as=PartialObjectMetadata"
		if list {
			accept += "List"
		}
		accept += ";g=meta.k8s.io;v=v1"
	}
	if r.Header.Get("Accept") != accept {
		f.t.Errorf("unexpected Accept %s", r.Header.Get("Accept"))
	}
	if f.unsupported {
		http.Error(w, `{"message":"PRIVATE"}`, 406)
		return
	}
	if f.expired {
		http.Error(w, `{"message":"PRIVATE"}`, 410)
		return
	}
	ns := "lab"
	if f.wrongNS {
		ns = "other"
	}
	row := func(n int) string {
		return fmt.Sprintf(`{"kind":%q,"apiVersion":%q,"metadata":{"namespace":%q,"name":"relay-%d","uid":"uid-%d","creationTimestamp":"2026-12-01T00:00:00Z","labels":{"trace":"PRIVATE"},"annotations":{"trace":"PRIVATE"},"managedFields":["PRIVATE"]},"spec":{"payload":"PRIVATE"},"status":{"extra":"PRIVATE","conditions":[{"type":"Ready","status":"True","lastTransitionTime":"2026-12-01T00:01:00Z","message":"PRIVATE","reason":"PRIVATE"},{"type":"PRIVATE","status":"True"},{"type":"Healthy","status":"PRIVATE"}]}}`, kind, version, ns, n, n)
	}
	if !list {
		fmt.Fprint(w, row(0))
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	start, _ := strconv.Atoi(strings.TrimPrefix(q.Get("continue"), "PRIVATE-"))
	if limit < 1 || limit > 100 {
		f.t.Errorf("invalid page limit %d", limit)
		return
	}
	end := min(start+limit, 500)
	next := ""
	if end < 500 {
		next = fmt.Sprintf("PRIVATE-%d", end)
	}
	rows := []string{}
	for n := start; n < end; n++ {
		rows = append(rows, row(n))
	}
	listKind := kind + "List"
	if f.conditions {
		listKind = "WidgetCollection"
	}
	fmt.Fprintf(w, `{"kind":"%s","apiVersion":%q,"metadata":{"continue":%q,"remainingItemCount":%d},"items":[%s]}`, listKind, version, next, 500-end, strings.Join(rows, ","))
}

func TestCustomResourcesDirectoryAndPages(t *testing.T) {
	f := newResourceFixture(t, "widgets.garden.test,toys.broken.test")
	data := f.read(resourceDirectory, 200)
	if len(data["warnings"].([]any)) == 0 || len(data["items"].([]any)) != 1 {
		t.Fatal("partial discovery lost")
	}
	item := data["items"].([]any)[0].(map[string]any)
	if item["preferredVersion"] != "v1" || item["confirmed"] != true || len(item["versions"].([]any)) != 2 {
		t.Fatal("incorrect served versions")
	}
	path := resourceRoute + item["typeId"].(string)
	cursor := ""
	for i := 0; i < 5; i++ {
		page := f.read(path+"?version=v1&limit=100"+cursor, 200)
		rows := page["items"].([]any)
		if len(rows) != 100 || rows[0].(map[string]any)["name"] != fmt.Sprintf("relay-%d", 100*i) || len(rows[0].(map[string]any)["conditions"].([]any)) != 0 {
			t.Fatal("incorrect metadata page")
		}
		if i == 0 && page["total"] != float64(500) {
			t.Fatal("missing count")
		}
		if i < 4 {
			cursor = "&cursor=" + page["nextCursor"].(string)
		} else if page["nextCursor"] != nil {
			t.Fatal("unexpected extra page")
		}
	}
	f.read(path+"/relay-0?version=v1&uid=uid-0", 200)
	f.read(path+"/relay-0?version=v1&uid=replaced", 409)
	f.expired = true
	f.read(path+"?version=v1&limit=100"+cursor, 410)
	f.expired = false
	f.read(path+"?version=v1&limit=100"+cursor+"xx", 400)
	f.read(path+"?version=v1beta1&limit=100"+cursor, 400)
	f.single = true
	f.read(path+"?version=v1beta1", 409)
	if f.instanceCalls != 8 {
		t.Fatalf("unexpected instance reads %d", f.instanceCalls)
	}
}

func TestCustomResourcesScopeAndNegotiation(t *testing.T) {
	f := newResourceFixture(t, "widgets.garden.test")
	f.unconfirmed = true
	data := f.read(resourceDirectory, 200)
	item := data["items"].([]any)[0].(map[string]any)
	if item["confirmed"] != false || len(data["warnings"].([]any)) == 0 {
		t.Fatal("missing definition coverage warning")
	}
	path := resourceRoute + item["typeId"].(string)
	f.read(path+"?version=v1&limit=0", 400)
	f.read(path+"?version=v1&limit=101", 400)
	f.read(path+"?version=v1&version=v2", 400)
	f.read(path+"?version=v1%2Fstatus", 400)
	f.read(path+"?version=v1&namespace=other", 400)
	f.read(path+"/relay-0%2Fstatus?version=v1&uid=uid-0", 400)
	f.read(resourceRoute+"forged?version=v1", 409)
	f.read(strings.Replace(path, "/lab/", "/other/", 1)+"?version=v1", 409)
	f.call("GET", path+"?version=v1", "other", 409)
	f.call("DELETE", path+"/relay-0", "caller", 404)
	f.deny = true
	if len(f.read(resourceDirectory, 200)["items"].([]any)) != 0 {
		t.Fatal("denied mapping disclosed")
	}
	f.read(path+"?version=v1", 403)
	f.deny = false
	f.cluster = true
	if len(f.read(resourceDirectory, 200)["items"].([]any)) != 0 {
		t.Fatal("cluster resource disclosed")
	}
	f.read(path+"?version=v1", 409)
	f.cluster = false
	f.wrongFormat = true
	f.read(path+"?version=v1", 406)
	f.wrongFormat = false
	f.unsupported = true
	f.read(path+"?version=v1", 406)
	f.unsupported = false
	f.wrongNS = true
	f.read(path+"?version=v1", 502)
	if f.instanceCalls != 3 {
		t.Fatal("read escaped a guard or silently retried")
	}
}

func TestCustomResourcesApprovedConditions(t *testing.T) {
	f := newResourceFixture(t, "widgets.garden.test:conditions")
	item := f.read(resourceDirectory, 200)["items"].([]any)[0].(map[string]any)
	path := resourceRoute + item["typeId"].(string)
	f.read(path+"?version=v1", 200)
	row := f.read(path+"/relay-0?version=v1&uid=uid-0", 200)["item"].(map[string]any)
	conditions := row["conditions"].([]any)
	if len(conditions) != 1 || conditions[0].(map[string]any)["type"] != "Ready" {
		t.Fatal("unexpected conditions")
	}
}

func TestCustomResourcesIndependentViewerAndManagedScope(t *testing.T) {
	reg, err := modules.NewVerified("../../examples/modules", "../../examples/module-trust/example.pem")
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "managed", Modules: reg, Managed: &Managed{namespaces: []string{"lab"}}}
	d := kube.CustomResourceDefinition{CustomResourceRule: kube.CustomResourceRule{Group: "velero.io", Resource: "backups"}, Kind: "Backup", Versions: []string{"v1"}}
	r := httptest.NewRequest("GET", resourceDirectory, nil)
	if _, err := s.customResourceScope(r, "lab"); err == nil {
		t.Fatal("default discovery was enabled")
	}
	if s.customViewer(d, "v1") != "velero-backups" || s.customViewer(d, "v2") != "" {
		t.Fatal("incorrect signed viewer mapping")
	}
	s.CustomResources = []kube.CustomResourceRule{d.CustomResourceRule}
	if _, err := s.customResourceScope(r, "other"); err == nil {
		t.Fatal("managed scope bypass")
	}
	if err := reg.Disable("velero-backups"); err != nil {
		t.Fatal(err)
	}
	if s.customViewer(d, "v1") != "" {
		t.Fatal("disabled viewer offered")
	}
	s.Modules, err = modules.New("../../examples/modules")
	if err != nil {
		t.Fatal(err)
	}
	if s.customViewer(d, "v1") != "" {
		t.Fatal("unsigned viewer offered")
	}
}
