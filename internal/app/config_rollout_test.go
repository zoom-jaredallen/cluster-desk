package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"clusterdesk.local/clusterdesk/internal/state"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

type configFixture struct {
	t                                                   *testing.T
	base, dbPath                                        string
	db                                                  state.Store
	handler                                             http.Handler
	mu                                                  sync.Mutex
	workloads                                           map[string]*u.Unstructured
	attempts                                            map[string]int
	writes                                              map[string]int
	denyMetadata, denyPods, loseWebResponse, failSecond bool
}

func newConfigFixture(t *testing.T) *configFixture {
	t.Helper()
	t.Setenv("CLUSTERDESK_CONFIG_ROLLOUTS", "true")
	f := &configFixture{t: t, dbPath: filepath.Join(t.TempDir(), "desk.db"), attempts: map[string]int{}, writes: map[string]int{}, workloads: map[string]*u.Unstructured{}}
	s := httptest.NewServer(http.HandlerFunc(f.serve))
	f.base = s.URL
	t.Cleanup(s.Close)
	t.Cleanup(func() { _ = f.db.Close() })
	f.restart()
	for _, name := range []string{"web", "api", "idle"} {
		var v u.Unstructured
		replicas := 1
		if name == "idle" {
			replicas = 0
		}
		if err := v.UnmarshalJSON([]byte(fmt.Sprintf(`{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":%q,"namespace":"lab","uid":%q,"resourceVersion":"10","generation":1},"spec":{"replicas":%d,"selector":{"matchLabels":{"app":%q}},"template":{"metadata":{"labels":{"app":%q}},"spec":{"containers":[{"name":"app","image":"example.test/demo:1","env":[{"name":"DB_TOKEN","valueFrom":{"secretKeyRef":{"name":"db-access","key":"token"}}},{"name":"UNCHANGED","value":"private-sentinel"}]}],"unknownField":"preserve"}}}}`, name, name+"-uid", replicas, name, name))); err != nil {
			t.Fatal(err)
		}
		f.workloads[name] = &v
	}
	return f
}

func (f *configFixture) restart() {
	f.t.Helper()
	if f.db != nil {
		if err := f.db.Close(); err != nil {
			f.t.Fatal(err)
		}
	}
	db, err := state.Open(f.dbPath)
	if err != nil {
		f.t.Fatal(err)
	}
	f.db = db
	m, err := modules.New("")
	if err != nil {
		f.t.Fatal(err)
	}
	s := &Server{Mode: "cluster", Writes: true, Modules: m, Desk: &Desk{db: db, path: f.dbPath}, Cluster: &kube.Connection{Base: f.base, Transport: http.DefaultTransport}}
	f.handler = s.Handler()
}

func (f *configFixture) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	path := r.URL.Path
	switch path {
	case "/api/v1/namespaces/lab":
		fmt.Fprint(w, `{"kind":"Namespace","apiVersion":"v1","metadata":{"name":"lab","uid":"namespace-one","resourceVersion":"1"},"status":{"phase":"Active"}}`)
	case "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
		fmt.Fprint(w, `{"kind":"SelfSubjectAccessReview","apiVersion":"authorization.k8s.io/v1","status":{"allowed":true}}`)
	case "/api/v1/namespaces/lab/configmaps/settings":
		if strings.Contains(r.Header.Get("Accept"), "PartialObjectMetadata") {
			fmt.Fprint(w, `{"kind":"PartialObjectMetadata","apiVersion":"meta.k8s.io/v1","metadata":{"name":"settings","namespace":"lab","uid":"cm-uid","resourceVersion":"21"}}`)
		} else {
			fmt.Fprint(w, `{"kind":"ConfigMap","apiVersion":"v1","metadata":{"name":"settings","namespace":"lab","uid":"cm-uid","resourceVersion":"21","labels":{"clusterdesk.local/managed":"true"},"annotations":{"clusterdesk.local/retain-config-history":"true"}},"data":{"theme":"dark"}}`)
		}
	case "/api/v1/namespaces/lab/secrets/db-access":
		if strings.Count(r.Header.Get("Accept"), "PartialObjectMetadata") != 1 || strings.Contains(r.Header.Get("Accept"), ",") {
			f.t.Error("request must ask only for metadata")
		}
		if f.denyMetadata {
			rolloutFixtureError(w, 403, "Forbidden")
			return
		}
		fmt.Fprint(w, `{"kind":"PartialObjectMetadata","apiVersion":"meta.k8s.io/v1","metadata":{"name":"db-access","namespace":"lab","uid":"secret-uid","resourceVersion":"18","annotations":{"note":"private-sentinel"}},"data":{"token":"private-sentinel"}}`)
	case "/apis/apps/v1/namespaces/lab/deployments":
		out := []*u.Unstructured{}
		for _, n := range []string{"web", "api", "idle"} {
			out = append(out, f.workloads[n])
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "DeploymentList", "apiVersion": "apps/v1", "items": out})
	case "/apis/apps/v1/namespaces/lab/statefulsets":
		fmt.Fprint(w, `{"kind":"StatefulSetList","apiVersion":"apps/v1","items":[]}`)
	case "/apis/apps/v1/namespaces/lab/daemonsets":
		fmt.Fprint(w, `{"kind":"DaemonSetList","apiVersion":"apps/v1","items":[]}`)
	case "/apis/apps/v1/namespaces/lab/replicasets":
		child := f.workloads["web"].DeepCopy()
		child.SetKind("ReplicaSet")
		child.SetName("web-v1")
		child.SetUID("rs-uid")
		child.SetOwnerReferences([]meta.OwnerReference{{APIVersion: "apps/v1", Kind: "Deployment", Name: "web", UID: "web-uid", Controller: new(true)}})
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "ReplicaSetList", "apiVersion": "apps/v1", "items": []*u.Unstructured{child}})
	case "/api/v1/namespaces/lab/pods":
		if f.denyPods {
			rolloutFixtureError(w, 403, "Forbidden")
			return
		}
		child := f.workloads["web"].DeepCopy()
		spec, _, _ := u.NestedMap(child.Object, "spec", "template", "spec")
		child.Object["spec"] = spec
		child.SetKind("Pod")
		child.SetAPIVersion("v1")
		child.SetName("web-v1-0")
		child.SetUID("pod-uid")
		child.SetOwnerReferences([]meta.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "web-v1", UID: "rs-uid", Controller: new(true)}})
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "PodList", "apiVersion": "v1", "items": []*u.Unstructured{child}})
	case "/apis/batch/v1/namespaces/lab/jobs":
		fmt.Fprint(w, `{"kind":"JobList","apiVersion":"batch/v1","items":[]}`)
	case "/apis/batch/v1/namespaces/lab/cronjobs":
		fmt.Fprint(w, `{"kind":"CronJobList","apiVersion":"batch/v1","items":[{"metadata":{"namespace":"lab","name":"nightly","uid":"cron-uid","resourceVersion":"1"},"spec":{"jobTemplate":{"spec":{"template":{"spec":{"containers":[{"name":"export","envFrom":[{"secretRef":{"name":"db-access"}}]}]}}}}}}]}`)
	default:
		if name, ok := strings.CutPrefix(path, "/apis/apps/v1/namespaces/lab/deployments/"); ok && f.workloads[name] != nil {
			if r.Method == "GET" {
				_ = json.NewEncoder(w).Encode(f.workloads[name])
				return
			}
			f.patch(w, r, name)
			return
		}
		f.t.Errorf("unexpected call %s %s", r.Method, path)
		rolloutFixtureError(w, 500, "InternalError")
	}
}

func (f *configFixture) patch(w http.ResponseWriter, r *http.Request, name string) {
	var patch []rolloutPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil || len(patch) != 4 {
		f.t.Errorf("expected preconditions and two annotation writes")
		rolloutFixtureError(w, 500, "InternalError")
		return
	}
	dry := r.URL.Query().Get("dryRun") == "All"
	if !dry {
		f.attempts[name]++
		if name == "api" && f.failSecond {
			rolloutFixtureError(w, 403, "Forbidden")
			return
		}
	}
	current := f.workloads[name]
	if patch[0].Op != "test" || patch[0].Value != string(current.GetUID()) || patch[1].Op != "test" || patch[1].Value != current.GetResourceVersion() {
		rolloutFixtureError(w, 422, "Invalid")
		return
	}
	next := current.DeepCopy()
	for _, p := range patch[2:] {
		path := strings.Split(strings.TrimPrefix(p.Path, "/"), "/")
		for i, k := range path {
			path[i] = strings.ReplaceAll(k, "~1", "/")
		}
		if err := u.SetNestedField(next.Object, p.Value, path...); err != nil {
			f.t.Error(err)
			rolloutFixtureError(w, 500, "InternalError")
			return
		}
	}
	if !dry {
		f.writes[name]++
		next.SetResourceVersion(strconv.Itoa(10 + f.writes[name]))
		generation := current.GetGeneration() + 1
		next.SetGeneration(generation)
		next.Object["status"] = map[string]any{"observedGeneration": generation, "replicas": int64(1), "updatedReplicas": int64(1), "readyReplicas": int64(1), "availableReplicas": int64(1)}
		f.workloads[name] = next
		if name == "web" && f.loseWebResponse {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				f.t.Error(err)
			} else {
				_ = conn.Close()
			}
			return
		}
	}
	_ = json.NewEncoder(w).Encode(next)
}

func configRequest[T any](t *testing.T, f *configFixture, method, path, actor string, body any, status int) T {
	t.Helper()
	raw, _ := json.Marshal(body)
	r := httptest.NewRequest(method, strings.ReplaceAll(path, "{ns}", "lab"), bytes.NewReader(raw))
	r.Header.Set("Authorization", "Bearer "+actor)
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	if w.Code != status || strings.Contains(w.Body.String(), "private-sentinel") || strings.Contains(w.Body.String(), "PRIVATE") {
		t.Fatalf("expected HTTP %d, got %d: %s", status, w.Code, w.Body.String())
	}
	var v T
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestConfigVisibility(t *testing.T) {
	f := newConfigFixture(t)
	path := configOperations + "config-consumers?kind=Secret&name=db-access"
	report := configRequest[client.ConfigConsumerReport](t, f, "GET", path+"&uid=secret-uid", "caller", nil, 200)
	if report.Coverage != "complete" || report.Reference.State != "present" || len(report.Consumers) != 4 {
		t.Fatalf("consumer coverage = %+v", report)
	}
	var names []string
	for _, c := range report.Consumers {
		names = append(names, c.Name+"="+c.State)
	}
	if !slices.Equal(names, []string{"nightly=future", "api=restart", "idle=future", "web=restart"}) {
		t.Fatalf("consumer state = %v", names)
	}
	configRequest[client.Error](t, f, "GET", path+"&uid=replaced", "caller", nil, 409)
	managed := &Server{Mode: "managed", Managed: &Managed{namespaces: []string{"another"}}}
	request := httptest.NewRequest("GET", strings.ReplaceAll(path, "{ns}", "lab"), nil)
	request.SetPathValue("ns", "lab")
	request = request.WithContext(context.WithValue(request.Context(), principalKey{}, principal{actor: "reader", role: "viewer"}))
	if err := managed.configConsumers(httptest.NewRecorder(), request, nil); err == nil {
		t.Fatal("a denied namespace must not reach Kubernetes")
	}
	f.mu.Lock()
	f.denyMetadata, f.denyPods = true, true
	f.mu.Unlock()
	report = configRequest[client.ConfigConsumerReport](t, f, "GET", path, "caller", nil, 200)
	if report.Coverage != "partial" || report.Reference.State != "unknown" || report.Consumers[1].Eligible {
		t.Fatalf("partial coverage = %+v", report)
	}
	report = configRequest[client.ConfigConsumerReport](t, f, "GET", configOperations+"config-consumers?kind=Deployment&name=web&uid=web-uid", "caller", nil, 200)
	if len(report.References) != 1 || report.References[0].State != "unknown" {
		t.Fatalf("Deployment references = %+v", report)
	}
}

func configFixtureReview(t *testing.T, f *configFixture, id string) client.ConfigRolloutApplyRequest {
	ref := client.ConfigReference{Kind: "Secret", Name: "db-access", UID: "secret-uid", ResourceVersion: "18", State: "present"}
	in := client.ConfigRolloutReviewRequest{Reference: ref, Targets: []client.ConfigRolloutTarget{{Name: "web", UID: "web-uid", ResourceVersion: "10"}, {Name: "api", UID: "api-uid", ResourceVersion: "10"}}, RequestId: id}
	review := configRequest[client.ConfigRollout](t, f, "POST", configRollouts+"review", "caller", in, 200)
	if review.State != "review" || review.Confirm != "lab" || review.ReviewId == "" || len(review.Steps) != 2 {
		t.Fatalf("review = %+v", review)
	}
	return client.ConfigRolloutApplyRequest{RequestId: id, ReviewId: review.ReviewId, Confirm: review.Confirm}
}

func TestConfigResume(t *testing.T) {
	f := newConfigFixture(t)
	in := configFixtureReview(t, f, strings.Repeat("1", 32))
	f.mu.Lock()
	f.loseWebResponse = true
	f.mu.Unlock()
	configRequest[client.Error](t, f, "POST", configRollouts+"apply", "other", in, 404)
	first := configRequest[client.ConfigRollout](t, f, "POST", configRollouts+"apply", "caller", in, 200)
	if first.Steps[0].State != "verified" || first.Steps[1].State != "pending" {
		t.Fatalf("lost response reconciliation = %+v", first)
	}
	f.restart()
	f.mu.Lock()
	f.failSecond = true
	f.mu.Unlock()
	second := configRequest[client.ConfigRollout](t, f, "POST", configRollouts+"apply", "caller", in, 200)
	if second.Steps[0].State != "verified" || second.Steps[1].State != "pending" {
		t.Fatalf("failed second restart = %+v", second)
	}
	f.mu.Lock()
	f.failSecond = false
	f.mu.Unlock()
	configRequest[client.ConfigRollout](t, f, "POST", configRollouts+"apply", "caller", in, 200)
	end := configRequest[client.ConfigRollout](t, f, "GET", configRollouts+in.RequestId, "caller", nil, 200)
	if end.State != "verified" {
		t.Fatalf("receipt = %+v", end)
	}
	configRequest[client.ConfigRollout](t, f, "POST", configRollouts+"apply", "caller", in, 200)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.writes["web"] != 1 || f.writes["api"] != 1 || f.attempts["web"] != 1 || f.attempts["api"] != 2 {
		t.Fatalf("duplicate rollout: writes %v and attempts %v", f.writes, f.attempts)
	}
}

func TestConfigResumeReplacement(t *testing.T) {
	f := newConfigFixture(t)
	in := configFixtureReview(t, f, strings.Repeat("2", 32))
	f.mu.Lock()
	f.workloads["web"].SetUID("replacement")
	f.mu.Unlock()
	result := configRequest[client.ConfigRollout](t, f, "POST", configRollouts+"apply", "caller", in, 200)
	if result.Steps[0].State != "blocked" {
		t.Fatalf("replacement = %+v", result)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.writes) != 0 {
		t.Fatalf("replacement caused writes: %v", f.writes)
	}
}

func TestConfigResumeExternalOwner(t *testing.T) {
	f := newConfigFixture(t)
	f.mu.Lock()
	f.workloads["web"].SetLabels(map[string]string{"kustomize.toolkit.fluxcd.io/name": "managed"})
	f.mu.Unlock()
	ref := client.ConfigReference{Kind: "Secret", Name: "db-access", UID: "secret-uid", ResourceVersion: "18", State: "present"}
	request := client.ConfigRolloutReviewRequest{Reference: ref, Targets: []client.ConfigRolloutTarget{{Name: "web", UID: "web-uid", ResourceVersion: "10"}}, RequestId: strings.Repeat("3", 32)}
	configRequest[client.Error](t, f, "POST", configRollouts+"review", "caller", request, 409)
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.attempts) != 0 {
		t.Fatal("external workload received a restart")
	}
}

func TestConfigMapHistoryOptIn(t *testing.T) {
	f := newConfigFixture(t)
	t.Setenv("CLUSTERDESK_CONFIGMAP_HISTORY", "true")
	s := &Server{Cluster: &kube.Connection{Base: f.base}, Desk: &Desk{db: f.db, path: f.dbPath}}
	makeMap := func(version, value string, annotated bool) *u.Unstructured {
		v := &u.Unstructured{}
		v.SetAPIVersion("v1")
		v.SetKind("ConfigMap")
		v.SetName("settings")
		v.SetNamespace("lab")
		v.SetUID("cm-uid")
		v.SetResourceVersion(version)
		v.SetLabels(map[string]string{ownerKey: "true"})
		if annotated {
			v.SetAnnotations(map[string]string{configHistoryOptIn: "true"})
		}
		if err := u.SetNestedStringMap(v.Object, map[string]string{"theme": value}, "data"); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before, after := makeMap("20", "light", true), makeMap("21", "dark", true)
	s.rememberConfigMapRevision(makeMap("19", "private-sentinel", false), before)
	s.rememberConfigMapRevision(before, after)
	path := configOperations + "config-revisions?name=settings&uid=cm-uid"
	report := configRequest[client.ConfigMapRevisionReport](t, f, "GET", path, "caller", nil, 200)
	if len(report.Revisions) != 1 || report.Revisions[0].Before != "20" || report.Revisions[0].After != "21" ||
		len(report.Revisions[0].Changes) != 1 || *report.Revisions[0].Changes[0].Before != "light" || *report.Revisions[0].Changes[0].After != "dark" {
		t.Fatalf("history comparison = %+v", report)
	}
	t.Setenv("CLUSTERDESK_CONFIGMAP_HISTORY", "false")
	configRequest[client.Error](t, f, "GET", path, "caller", nil, 403)
}

func TestConfigResumeOwnershipAndInFlight(t *testing.T) {
	for _, reason := range []string{"addon", "pending"} {
		t.Run(reason, func(t *testing.T) {
			f := newConfigFixture(t)
			ref := client.ConfigReference{Kind: "Secret", Name: "db-access", UID: "secret-uid", ResourceVersion: "18", State: "present"}
			f.mu.Lock()
			d := f.workloads["web"]
			if reason == "addon" {
				d.SetAnnotations(map[string]string{"objectset.rio.cattle.io/id": "test-addon"})
			} else if err := u.SetNestedStringMap(d.Object, map[string]string{configRestartAnnotation(ref): configRestartVersion(ref) + "/earlier-request"}, "spec", "template", "metadata", "annotations"); err != nil {
				t.Fatal(err)
			}
			f.mu.Unlock()
			request := client.ConfigRolloutReviewRequest{Reference: ref, Targets: []client.ConfigRolloutTarget{{Name: "web", UID: "web-uid", ResourceVersion: "10"}}, RequestId: strings.Repeat("b", 32)}
			configRequest[client.Error](t, f, "POST", configRollouts+"review", "caller", request, 409)
			report := configRequest[client.ConfigConsumerReport](t, f, "GET", configOperations+"config-consumers?kind=Deployment&name=web&uid=web-uid", "caller", nil, 200)
			if len(report.Consumers) != 1 || report.Consumers[0].Eligible {
				t.Fatal("review must not be offered")
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if len(f.attempts) > 0 {
				t.Fatal("restart reached patch")
			}
		})
	}
}

func TestConfigResumeJournalCapacity(t *testing.T) {
	f := newConfigFixture(t)
	ref := client.ConfigReference{Kind: "Secret", Name: "db-access", UID: "secret-uid", ResourceVersion: "18", State: "present"}
	request := client.ConfigRolloutReviewRequest{Reference: ref, Targets: []client.ConfigRolloutTarget{{Name: "web", UID: "web-uid", ResourceVersion: "10"}}, RequestId: strings.Repeat("1", 32)}
	review := configRequest[client.ConfigRollout](t, f, "POST", configRollouts+"review", "caller", request, 200)
	apply := client.ConfigRolloutApplyRequest{RequestId: request.RequestId, ReviewId: review.ReviewId, Confirm: review.Confirm}
	configRequest[client.ConfigRollout](t, f, "POST", configRollouts+"apply", "caller", apply, 200)
	var rec configRolloutRecord
	if err := f.db.View(func(tx state.Tx) error {
		return tx.EachPrefix(state.Meta, configRolloutPrefix, func(_ string, b []byte) error { return json.Unmarshal(b, &rec) })
	}); err != nil || rec.Steps[0].State != "submitted" {
		t.Fatal("Missing submitted record", err)
	}
	if err := f.db.Update(func(tx state.Tx) error {
		for i := 1; i < configRolloutLimit; i++ {
			rec.Request.RequestId = fmt.Sprintf("%032x", i)
			if err := putRecord(tx, state.Meta, configRolloutKey(rec.Scope, rec.Request.RequestId), rec); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	request.Targets = []client.ConfigRolloutTarget{{Name: "api", UID: "api-uid", ResourceVersion: "10"}}
	request.RequestId = strings.Repeat("2", 32)
	configRequest[client.ConfigRollout](t, f, "POST", configRollouts+"review", "caller", request, 200)
}

// CD-BUG-0035: only the ConfigMap provides file a. The Secret is used
// through a directory and must not qualify this Deployment for a restart.
func TestConfigProjectedDirectoryOnly(t *testing.T) {
	f := newConfigFixture(t)
	var spec map[string]any
	if err := json.Unmarshal([]byte(`{
		"containers":[{"name":"single","volumeMounts":[{"name":"both","mountPath":"/settings","subPath":"a"}]},
			{"name":"whole","volumeMounts":[{"name":"both","mountPath":"/settings"}]}],
		"volumes":[{"name":"both","projected":{"sources":[
			{"configMap":{"name":"settings","items":[{"key":"theme","path":"a"}]}},
			{"secret":{"name":"db-access","items":[{"key":"token","path":"b"}]}}]}}]
	}`), &spec); err != nil {
		t.Fatal(err)
	}
	if err := u.SetNestedField(f.workloads["web"].Object, spec, "spec", "template", "spec"); err != nil {
		t.Fatal(err)
	}
	report := configRequest[client.ConfigConsumerReport](t, f, "GET", configOperations+"config-consumers?kind=Secret&name=db-access", "caller", nil, 200)
	found := false
	for _, c := range report.Consumers {
		if c.UID == "web-uid" {
			found = true
			if c.Eligible || c.State != "refresh" || len(c.Uses) != 1 || c.Uses[0].Container != "whole" {
				t.Errorf("wrong consumer attribution: %+v", c)
			}
		}
	}
	if !found {
		t.Fatal("missing directory consumer")
	}
	in := client.ConfigRolloutReviewRequest{Reference: *report.Reference, Targets: []client.ConfigRolloutTarget{{Name: "web", UID: "web-uid", ResourceVersion: "10"}}, RequestId: strings.Repeat("7", 32)}
	// Avoid logging review material even if the request unexpectedly succeeds.
	raw, _ := json.Marshal(in)
	r := httptest.NewRequest("POST", "/api/v1/namespaces/lab/operations/config-rollouts/review", bytes.NewReader(raw))
	r.Header.Set("Authorization", "Bearer caller")
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	if w.Code != 409 {
		t.Errorf("restart review HTTP %d, want 409", w.Code)
	}
}
