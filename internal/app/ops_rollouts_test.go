package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const rolloutTestChange = "/api/v1/namespaces/lab/operations/rollouts/Deployment/web"
const rolloutTestDetail = "/api/v1/operations/rollouts/lab/Deployment/web"
const rolloutTestLegacy = "/api/v1/namespaces/lab/workloads/deployments/web/actions"
const rolloutTestRestart = `{"operation":"restart","targetUid":"deployment-one","targetGeneration":3}`
const rolloutTestRollback = `{"operation":"rollback","targetUid":"deployment-one","targetGeneration":3,"revisionName":"web-old","revisionUid":"old-replica","revisionVersion":"1"}`

func TestRolloutReviewAndLegacyBypass(t *testing.T) {
	fixture := newRolloutFixture(t)
	legacyReview := fixture.request("GET", strings.TrimSuffix(rolloutTestLegacy, "/actions"), "caller", "", 200)
	if !strings.Contains(legacyReview["reason"].(string), "ownership is unknown") {
		t.Fatal("missing autoscaler access must leave scaling unverified")
	}
	for _, verb := range []string{"rollback", "restart"} {
		for _, action := range legacyReview["actions"].([]any) {
			if action == verb || action == "scale" {
				t.Fatalf("legacy workload review advertised %s", action)
			}
		}
		legacy := fmt.Sprintf(`{"action":%q,"confirmName":"web","uid":"deployment-one","resourceVersion":"10","revisionUID":"old-replica@1"}`, verb)
		fixture.request("POST", rolloutTestLegacy, "caller", legacy, 409)
	}
	response := fixture.request("POST", rolloutTestChange, "caller", rolloutTestRestart, 200)
	if response["token"] == "" || fixture.dryRuns != 1 || fixture.writes != 0 {
		t.Fatalf("expected dry-run review without writes")
	}
	apply := rolloutConfirm(t, response, rolloutTestRestart)
	fixture.request("POST", rolloutTestChange, "other-caller", apply, 409)
	accepted := fixture.request("POST", rolloutTestChange, "caller", apply, 202)
	if accepted["state"] != "accepted" || fixture.writes != 1 || fixture.dryRuns != 2 {
		t.Fatalf("expected one preflight and one accepted write")
	}
	if strings.Count(fixture.patch, `"op":"test"`) != 2 || !strings.Contains(fixture.patch, `"path":"/spec/template/metadata/annotations/kubectl.kubernetes.io~1restartedAt"`) ||
		strings.Contains(fixture.patch, "PRIVATE") {
		t.Fatalf("restart patch widened beyond its preconditions and annotation")
	}
	fixture.request("POST", rolloutTestChange, "caller", apply, 409)
}

func TestRolloutDependencyAndAdmissionChecks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*rolloutFixture)
		status int
		writes int
	}{
		{"workload replaced", func(f *rolloutFixture) { f.uid = "replacement" }, 409, 0},
		{"role loses patch after review", func(f *rolloutFixture) { f.denied = true }, 403, 0},
		{"external ownership", func(f *rolloutFixture) { f.external = true }, 409, 0},
		{"duplicate revision", func(f *rolloutFixture) { f.duplicate = true }, 409, 0},
		{"revision replaced", func(f *rolloutFixture) { f.revisionUID = "replacement" }, 409, 0},
		{"revision changes after dry run", func(f *rolloutFixture) { f.changeAfterDryRun = true }, 409, 0},
		{"rejected admission", func(f *rolloutFixture) { f.denyWrite = true }, 422, 1},
		{"accepted write with changed result", func(f *rolloutFixture) { f.unverifiedResult = true }, 502, 1},
		{"valid rollback", func(f *rolloutFixture) {}, 202, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRolloutFixture(t)
			review := f.request("POST", rolloutTestChange, "caller", rolloutTestRollback, 200)
			tc.mutate(f)
			f.request("POST", rolloutTestChange, "caller", rolloutConfirm(t, review, rolloutTestRollback), tc.status)
			if f.writes != tc.writes {
				t.Fatalf("writes = %d, want %d", f.writes, tc.writes)
			}
			if tc.status == 202 && (!strings.Contains(f.patch, `"path":"/spec/template"`) || strings.Contains(f.patch, "pod-template-hash") ||
				!strings.Contains(f.patch, "futurePodField") || strings.Contains(f.patch, "replicas")) {
				t.Fatalf("rollback failed to preserve the raw template or tried to change the controller")
			}
		})
	}
}

func TestRolloutReadsOnlyVerifiedOwnedPodsAndRedactsErrors(t *testing.T) {
	f := newRolloutFixture(t)
	data := f.request("GET", rolloutTestDetail, "caller", "", 200)
	if data["historyState"] != "available" || data["podState"] != "available" {
		t.Fatalf("expected available history and pods")
	}
	raw, _ := json.Marshal(data)
	if !strings.Contains(string(raw), `"owned-pod"`) || strings.Contains(string(raw), "foreign-pod") ||
		!strings.Contains(string(raw), `"ImagePullBackOff"`) {
		t.Fatalf("unexpected owned pod observation")
	}
	f.denyHistory = true
	data = f.request("GET", rolloutTestDetail, "caller", "", 200)
	if data["historyState"] != "denied" || data["podState"] != "unavailable" {
		t.Fatalf("denied history looked like an empty owned pod inventory")
	}
	f.request("POST", rolloutTestChange, "caller", rolloutTestRollback, 403)
	f.request("POST", rolloutTestChange, "caller", `{"operation":"restart","targetUid":"deployment-one","targetGeneration":3,"revisionName":"web-old"}`, 400)
	f.request("GET", "/api/v1/operations/rollouts/lab/Job/web", "caller", "", 400)
}

func TestRolloutDirectorySeparatesDeniedSources(t *testing.T) {
	f := newRolloutFixture(t)
	data := f.request("GET", "/api/v1/operations/rollouts?namespace=lab", "caller", "", 200)
	raw, _ := json.Marshal(data)
	if data["state"] != "partial" || !strings.Contains(string(raw), `"kind":"StatefulSet","namespace":"lab","state":"denied"`) ||
		!strings.Contains(string(raw), `"health":"Failed"`) {
		t.Fatalf("expected a partial rollout inventory")
	}
}

func TestRolloutRejectsIneligibleConfirmation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		update func(map[string]any)
	}{
		{"different name", func(c map[string]any) { c["name"] = "someone-else" }},
		{"expired confirmation", func(c map[string]any) { c["expires"] = time.Now().Add(-time.Second).Unix() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newRolloutFixture(t)
			var body map[string]any
			review := f.request("POST", rolloutTestChange, "caller", rolloutTestRestart, 200)
			if err := json.Unmarshal([]byte(rolloutConfirm(t, review, rolloutTestRestart)), &body); err != nil {
				t.Fatal(err)
			}
			tc.update(body["confirm"].(map[string]any))
			draft, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			f.request("POST", rolloutTestChange, "caller", string(draft), 409)
			if f.dryRuns != 1 || f.writes != 0 {
				t.Fatal("invalid confirmation reached admission")
			}
		})
	}
}

func TestRolloutCancellationDuringDryRun(t *testing.T) {
	f := newRolloutFixture(t)
	review := f.request("POST", rolloutTestChange, "caller", rolloutTestRestart, 200)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	f.cancel = cancel
	r := httptest.NewRequest("POST", rolloutTestChange, strings.NewReader(rolloutConfirm(t, review, rolloutTestRestart))).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer caller")
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	if ctx.Err() == nil || w.Body.Len() != 0 || f.writes != 0 {
		t.Fatal("cancelled dry run reached a persistent write")
	}
}

func TestRolloutManagedScopeRequiresAdministrator(t *testing.T) {
	s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}}}
	for _, role := range []string{"viewer", "operator", "administrator"} {
		for _, namespace := range []string{"lab", "other"} {
			r := httptest.NewRequest("POST", "/", nil)
			r.SetPathValue("ns", namespace)
			r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{role: role}))
			if s.rolloutCanWrite(r) != (role == "administrator" && namespace == "lab") {
				t.Errorf("unexpected managed rollout grant to %s in %s", role, namespace)
			}
		}
	}
}

type rolloutFixture struct {
	cancel                                                                                   context.CancelFunc
	t                                                                                        *testing.T
	handler                                                                                  http.Handler
	uid, revisionUID, resourceVersion, patch                                                 string
	dryRuns, writes                                                                          int
	external, denied, duplicate, denyHistory, changeAfterDryRun, denyWrite, unverifiedResult bool
}

func newRolloutFixture(t *testing.T) *rolloutFixture {
	t.Helper()
	f := &rolloutFixture{t: t, uid: "deployment-one", revisionUID: "old-replica", resourceVersion: "10"}
	upstream := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(upstream.Close)
	reg, err := modules.New("")
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Mode: "cluster", Writes: true, Modules: reg, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	f.handler = s.Handler()
	return f
}

func (f *rolloutFixture) request(method, path, token, body string, status int) map[string]any {
	f.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	if w.Code != status || strings.Contains(w.Body.String(), "PRIVATE") {
		f.t.Fatalf("%s %s got %d, want %d. Response %s", method, path, w.Code, status, w.Body.String())
	}
	var data map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil {
		f.t.Fatalf("invalid JSON response: %v", err)
	}
	return data
}

func rolloutConfirm(t *testing.T, response map[string]any, input string) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"name": "web", "token": response["token"], "expires": response["expires"]})
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(input, "}") + `,"confirm":` + string(b) + "}"
}

func (f *rolloutFixture) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		f.t.Error("caller identity lost")
	}
	const apps = "/apis/apps/v1/namespaces/lab/"
	switch r.URL.Path {
	case "/apis/autoscaling/v2":
		rolloutFixtureError(w, 403, "Forbidden")
	case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
		fmt.Fprintf(w, `{"status":{"allowed":%t}}`, !f.denied)
	case apps + "deployments/web":
		f.serveDeployment(w, r)
	case apps + "deployments":
		w.Write([]byte(`{"kind":"DeploymentList","apiVersion":"apps/v1","items":[`))
		f.serveDeployment(w, r)
		w.Write([]byte("]}"))
	case apps + "statefulsets":
		rolloutFixtureError(w, 403, "Forbidden")
	case apps + "daemonsets":
		fmt.Fprint(w, `{"kind":"DaemonSetList","apiVersion":"apps/v1","items":[]}`)
	case apps + "replicasets", apps + "replicasets/web-old":
		if f.denyHistory {
			rolloutFixtureError(w, 403, "Forbidden")
			return
		}
		if r.URL.Path == apps+"replicasets/web-old" {
			fmt.Fprint(w, f.replica("web-old", f.revisionUID, "1", "old"))
			return
		}
		items := []string{f.replica("web-old", f.revisionUID, "1", "old"), f.replica("web-new", "new-replica", "2", "new")}
		if f.duplicate {
			items = append(items, f.replica("web-other", "other-replica", "1", "other"))
		}
		fmt.Fprint(w, `{"kind":"ReplicaSetList","apiVersion":"apps/v1","items":[`+strings.Join(items, ",")+"]}")
	case "/api/v1/namespaces/lab/pods":
		pod := func(name, ownerUID string) string {
			return fmt.Sprintf(`{"metadata":{"namespace":"lab","name":%q,"uid":%q,"resourceVersion":"4","labels":{"app":"web"},"ownerReferences":[{"apiVersion":"apps/v1","kind":"ReplicaSet","name":"web-new","uid":%q,"controller":true}]},"status":{"phase":"Pending","containerStatuses":[{"name":"app","state":{"waiting":{"reason":"ImagePullBackOff","message":"PRIVATE"}}}]}}`, name, "uid-"+name, ownerUID)
		}
		fmt.Fprint(w, `{"kind":"PodList","apiVersion":"v1","items":[`+pod("owned-pod", "new-replica")+","+pod("foreign-pod", "foreign-replica")+"]}")
	default:
		f.t.Errorf("unexpected upstream call %s %s", r.Method, r.URL.Path)
		rolloutFixtureError(w, 500, "InternalError")
	}
}

func rolloutFixtureError(w http.ResponseWriter, code int, reason string) {
	w.WriteHeader(code)
	fmt.Fprintf(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","code":%d,"reason":%q,"message":"PRIVATE upstream details"}`, code, reason)
}

func (f *rolloutFixture) replica(name, uid, number, image string) string {
	return fmt.Sprintf(`{"kind":"ReplicaSet","apiVersion":"apps/v1","metadata":{"namespace":"lab","name":%q,"uid":%q,"resourceVersion":"1","labels":{"app":"web","pod-template-hash":"hash"},"annotations":{"deployment.kubernetes.io/revision":%q},"ownerReferences":[{"apiVersion":"apps/v1","kind":"Deployment","name":"web","uid":%q,"controller":true}]},"spec":{"template":%s},"status":{"readyReplicas":1}}`, name, uid, number, f.uid, rolloutFixtureTemplate(image, true))
}

func rolloutFixtureTemplate(image string, hash bool) string {
	labels := `"app":"web"`
	if hash {
		labels += `,"pod-template-hash":"hash"`
	}
	return fmt.Sprintf(`{"metadata":{"labels":{%s},"annotations":{"some.example/custom":"PRIVATE annotation"}},"spec":{"containers":[{"name":"app","image":%q,"env":[{"name":"PRIVATE","value":"PRIVATE"}]}],"futurePodField":{"value":7}}}`, labels, image)
}

func (f *rolloutFixture) serveDeployment(w http.ResponseWriter, r *http.Request) {
	if f.cancel != nil && r.Method == http.MethodPatch {
		f.cancel()
		return
	}
	labels := `"app":"web"`
	if f.external {
		labels += `,"kustomize.toolkit.fluxcd.io/name":"PRIVATE"`
	}
	raw := fmt.Sprintf(`{"kind":"Deployment","apiVersion":"apps/v1","metadata":{"namespace":"lab","name":"web","uid":%q,"resourceVersion":%q,"generation":3,"labels":{%s},"annotations":{"deployment.kubernetes.io/revision":"2"}},"spec":{"selector":{"matchLabels":{"app":"web"}},"replicas":1,"template":%s,"futureControllerField":"preserve"},"status":{"observedGeneration":3,"replicas":1,"updatedReplicas":1,"conditions":[{"type":"Progressing","status":"False","reason":"ProgressDeadlineExceeded","message":"PRIVATE"}]}}`, f.uid, f.resourceVersion, labels, rolloutFixtureTemplate("new", false))
	if r.Method == http.MethodGet {
		fmt.Fprint(w, raw)
		return
	}
	dry := r.URL.Query().Get("dryRun") == "All"
	if dry {
		f.dryRuns++
	} else {
		f.writes++
		if f.denyWrite {
			rolloutFixtureError(w, 422, "Invalid")
			return
		}
	}
	var patch []struct {
		Op    string          `json:"op"`
		Path  string          `json:"path"`
		Value json.RawMessage `json:"value"`
	}
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		f.t.Error(err)
		return
	}
	encoded, _ := json.Marshal(patch)
	f.patch = string(encoded)
	last := patch[len(patch)-1]
	switch last.Path {
	case "/spec/template":
		raw = strings.Replace(raw, rolloutFixtureTemplate("new", false), string(last.Value), 1)
	case "/spec/template/metadata/annotations/kubectl.kubernetes.io~1restartedAt":
		raw = strings.Replace(raw, `"some.example/custom":"PRIVATE annotation"`, `"some.example/custom":"PRIVATE annotation","kubectl.kubernetes.io/restartedAt":`+string(last.Value), 1)
	}
	if !dry {
		raw = strings.Replace(raw, `"resourceVersion":"10"`, `"resourceVersion":"11"`, 1)
		f.resourceVersion = "11"
		if f.unverifiedResult {
			raw = strings.Replace(raw, `"futureControllerField":"preserve"`, `"futureControllerField":"unexpected"`, 1)
		}
	}
	if dry && f.changeAfterDryRun {
		f.revisionUID = "replacement"
	}
	fmt.Fprint(w, raw)
}

func TestDaemonAdmissionOnlyPermitsExactTemplateGenerationAdvance(t *testing.T) {
	const key = "deprecated.daemonset.template.generation"
	for _, tc := range []struct {
		kind, after, other string
		allow              bool
	}{
		{"DaemonSet", "2", "kept", true}, {"DaemonSet", "1", "kept", true},
		{"DaemonSet", "3", "kept", false}, {"DaemonSet", "2", "changed", false},
		{"StatefulSet", "2", "kept", false},
	} {
		wanted := &u.Unstructured{}
		wanted.SetKind(tc.kind)
		wanted.SetAnnotations(map[string]string{key: "1", "other": "kept"})
		got := wanted.DeepCopy()
		got.SetAnnotations(map[string]string{key: tc.after, "other": tc.other})
		if rolloutMetadataAdmitted(wanted, got) != tc.allow || wanted.GetAnnotations()[key] != "1" {
			t.Errorf("unexpected admission result for %+v", tc)
		}
	}
}

func TestOperationsIdentityAndScope(t *testing.T) {
	o := &u.Unstructured{}
	o.SetNamespace("lab")
	o.SetName(strings.Repeat("a", 70))
	o.SetUID("id")
	o.SetResourceVersion("1")
	if !diagnosticIdentity(o, "lab", o.GetName()) || !rolloutIdentity(o, "lab", o.GetName()) {
		t.Error("valid long name rejected")
	}
	s := Server{Mode: "managed", Managed: &Managed{namespaces: []string{"lab"}}, Cluster: &kube.Connection{Base: "https://invalid.invalid"}}
	r := httptest.NewRequest("GET", "/?namespace=other", nil)
	r.SetPathValue("ns", "other")
	r.SetPathValue("kind", "Deployment")
	r.SetPathValue("name", "web")
	h := &http.Client{Transport: (*rejectOperationsRead)(t)}
	for _, fn := range []func(http.ResponseWriter, *http.Request, *http.Client) error{s.rolloutDirectory, s.rolloutDetail} {
		err := fn(httptest.NewRecorder(), r, h)
		if e, ok := err.(*kube.Error); !ok || e.Code != 403 {
			t.Errorf("out-of-scope read: %v", err)
		}
	}
}

type rejectOperationsRead testing.T

func (t *rejectOperationsRead) RoundTrip(*http.Request) (*http.Response, error) {
	(*testing.T)(t).Fatal("out-of-scope request reached Kubernetes")
	return nil, nil
}

func TestRolloutRejectsStaleSelectionBeforeReview(t *testing.T) {
	f := newRolloutFixture(t)
	f.request("POST", rolloutTestChange, "caller", strings.Replace(rolloutTestRollback, `"revisionVersion":"1"`, `"revisionVersion":"old"`, 1), 409)
	f.request("POST", rolloutTestChange, "caller", strings.Replace(rolloutTestRestart, `"targetGeneration":3`, `"targetGeneration":2`, 1), 409)
	if f.dryRuns != 0 || f.writes != 0 {
		t.Fatal("stale selection reached admission")
	}
}
