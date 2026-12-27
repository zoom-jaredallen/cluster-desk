package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type setupLab struct {
	mu                                    sync.Mutex
	t                                     *testing.T
	server                                *Server
	ns                                    *core.Namespace
	quota, other                          *core.ResourceQuota
	limits                                *core.LimitRange
	deny, dropQuota, failLimits, hasClass bool
	writes                                []string
	policyAttempts                        int
	flux                                  string
}

func newSetupLab(t *testing.T) *setupLab {
	t.Helper()
	t.Setenv("CLUSTERDESK_NAMESPACE_ADOPTION", "false")
	lab := &setupLab{t: t, server: deskFixture(t)}
	k := httptest.NewServer(lab)
	t.Cleanup(k.Close)
	lab.server.Cluster.Base = k.URL
	return lab
}

func (l *setupLab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	l.mu.Lock()
	defer l.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	dry := r.URL.Query().Get("dryRun") == "All"
	respond := func(v any) {
		if err := json.NewEncoder(w).Encode(v); err != nil {
			l.t.Error(err)
		}
	}
	reject := func(code int) {
		w.WriteHeader(code)
		fmt.Fprintf(w, `{"kind":"Status","apiVersion":"v1","code":%d,"message":"PRIVATE upstream detail"}`, code)
	}
	decode := func(v any) {
		if err := json.NewDecoder(r.Body).Decode(v); err != nil {
			l.t.Error(err)
		}
	}
	own := func(m *meta.ObjectMeta) {
		if r.URL.Query().Get("fieldManager") != policyFieldManager || m.Name != setupName || m.Namespace != "lab" || m.Annotations[setupAnnotation] == "" || m.Labels[policyManagedLabel] != "true" {
			l.t.Error("missing policy identity", m)
		}
		m.ManagedFields = []meta.ManagedFieldsEntry{{Manager: policyFieldManager, FieldsV1: &meta.FieldsV1{Raw: []byte(`{"f:metadata":{"f:labels":{"f:clusterdesk.local/policy-managed":{}}},"f:spec":{}}`)}}}
	}
	if r.Method != "GET" && r.URL.Query().Get("fieldValidation") != "Strict" && !strings.Contains(r.URL.Path, "selfsubjectaccessreviews") {
		l.t.Errorf("unexpected mutation %s", r.URL)
	}
	const root = "/api/v1/namespaces/lab"
	const rq = root + "/resourcequotas"
	const lr = root + "/limitranges"
	if r.Method != "GET" && (strings.HasPrefix(r.URL.Path, rq) || strings.HasPrefix(r.URL.Path, lr)) {
		l.policyAttempts++
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /apis/kustomize.toolkit.fluxcd.io":
		switch l.flux {
		case "":
			reject(404)
		case "undiscoverable":
			reject(403)
		default:
			fmt.Fprint(w, `{"kind":"APIGroup","apiVersion":"v1","name":"kustomize.toolkit.fluxcd.io","versions":[{"groupVersion":"kustomize.toolkit.fluxcd.io/v1","version":"v1"}]}`)
		}
	case "GET /apis/kustomize.toolkit.fluxcd.io/v1/kustomizations":
		switch l.flux {
		case "denied":
			reject(403)
		case "disappeared":
			reject(404)
		default:
			fmt.Fprintf(w, `{"apiVersion":"kustomize.toolkit.fluxcd.io/v1","kind":"KustomizationList","items":[{"apiVersion":"kustomize.toolkit.fluxcd.io/v1","kind":"Kustomization","metadata":{"name":"git","namespace":"flux","uid":"ks","resourceVersion":"1"},"status":{"inventory":{"entries":[{"id":%q,"v":"v1"}]}}}]}`, l.flux)
		}
	case "GET " + root:
		if l.ns == nil {
			reject(404)
			return
		}
		respond(l.ns)
	case "POST /api/v1/namespaces":
		var ns core.Namespace
		decode(&ns)
		if ns.Name != "lab" || ns.Annotations[namespaceCreator] != "owner" || ns.Labels[ownerKey] != "true" {
			l.t.Error("namespace provenance missing")
		}
		ns.UID = "lab-1"
		ns.ResourceVersion = "1"
		ns.Status.Phase = core.NamespaceActive
		if !dry {
			l.ns = &ns
			l.writes = append(l.writes, "namespace")
		}
		respond(ns)
	case "GET " + rq:
		list := core.ResourceQuotaList{Items: []core.ResourceQuota{}}
		if l.quota != nil {
			list.Items = append(list.Items, *l.quota)
		}
		if l.other != nil {
			list.Items = append(list.Items, *l.other)
		}
		respond(list)
	case "GET " + lr:
		list := core.LimitRangeList{Items: []core.LimitRange{}}
		if l.limits != nil {
			list.Items = append(list.Items, *l.limits)
		}
		respond(list)
	case "GET " + rq + "/" + setupName:
		if l.quota == nil {
			reject(404)
			return
		}
		respond(l.quota)
	case "GET " + lr + "/" + setupName:
		if l.limits == nil {
			reject(404)
			return
		}
		respond(l.limits)
	case "POST " + rq, "PATCH " + rq + "/" + setupName:
		if l.deny {
			reject(403)
			return
		}
		var rq core.ResourceQuota
		if r.Method == "PATCH" {
			rq = *l.quota.DeepCopy()
			var patch []struct{ Op, Path, Value string }
			decode(&patch)
			if len(patch) < 3 || patch[0].Op != "test" || patch[0].Value != string(rq.UID) || patch[1].Op != "test" || patch[1].Value != rq.ResourceVersion {
				l.t.Error("expected UID and resourceVersion tests", patch)
			}
			for _, op := range patch[2:] {
				if strings.HasPrefix(op.Path, "/spec/hard/") {
					name := strings.TrimPrefix(op.Path, "/spec/hard/")
					if strings.Contains(name, "/") {
						l.t.Error("unescaped key", name)
					}
					rq.Spec.Hard[core.ResourceName(strings.ReplaceAll(name, "~1", "/"))] = resource.MustParse(op.Value)
				} else if op.Path == "/metadata/annotations/clusterdesk.local~1namespace-setup" {
					rq.Annotations[setupAnnotation] = op.Value
				} else {
					l.t.Error("unsafe patch", op)
				}
			}
		} else {
			decode(&rq)
			rq.UID = "q-1"
		}
		rq.ResourceVersion = fmt.Sprint(2 + len(l.writes))
		own(&rq.ObjectMeta)
		rq.Status.Hard = rq.Spec.Hard.DeepCopy()
		rq.Status.Used = core.ResourceList{"requests.cpu": resource.MustParse("650m"), "services.loadbalancers": resource.MustParse("0")}
		if !dry {
			l.quota = &rq
			l.writes = append(l.writes, "quota")
			if l.dropQuota {
				l.dropQuota = false
				reject(504)
				return
			}
		}
		respond(rq)
	case "POST " + lr:
		var lr core.LimitRange
		decode(&lr)
		lr.UID = "lr-1"
		lr.ResourceVersion = "5"
		own(&lr.ObjectMeta)
		if !dry {
			if l.failLimits {
				l.failLimits = false
				reject(403)
				return
			}
			l.limits = &lr
			l.writes = append(l.writes, "defaults")
		}
		respond(lr)
	case "GET /apis/storage.k8s.io/v1/storageclasses/fast":
		if !l.hasClass {
			reject(404)
			return
		}
		fmt.Fprint(w, `{"apiVersion":"storage.k8s.io/v1","kind":"StorageClass","metadata":{"name":"fast","uid":"class-one","resourceVersion":"9"}}`)
	case "POST /apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), `"resource":"deployments"`) {
			l.t.Error(string(b))
		}
		fmt.Fprint(w, `{"apiVersion":"authorization.k8s.io/v1","kind":"SelfSubjectAccessReview","status":{"allowed":true}}`)
	default:
		l.t.Errorf("unexpected action %s %s", r.Method, r.URL)
		reject(500)
	}
}

func setupRequest() client.NamespaceSetupRequest {
	return client.NamespaceSetupRequest{Namespace: "lab", ProfileId: "development", Version: "v3"}
}

func setupRead(t *testing.T, h http.Handler, path string, in any, want string) client.NamespaceSetupResult {
	t.Helper()
	var out client.NamespaceSetupResult
	setupCall(t, h, "namespace-setups/"+path, in, 200, &out)
	if out.State != want {
		t.Fatalf("%s expected %q got %+v", path, want, out)
	}
	return out
}

func setupChange(t *testing.T, h http.Handler, in client.NamespaceSetupRequest, want string) client.NamespaceSetupResult {
	t.Helper()
	stage := "review"
	if in.UID == "" {
		stage = "create"
	}
	review := setupRead(t, h, "review", in, stage)
	if review.Expires == nil || len(review.Token) != 64 || review.RequestId == "" {
		t.Fatal(review)
	}
	in.Confirm = &client.NamespaceSetupConfirm{Name: in.Namespace, Expires: *review.Expires, Token: review.Token}
	out := setupRead(t, h, "apply", in, want)
	if out.RequestId != review.RequestId || out.Token != "" {
		t.Fatal(out)
	}
	return out
}

func TestNamespaceProfilesRecoveryAndRollback(t *testing.T) {
	lab := newSetupLab(t)
	lab.dropQuota = true
	lab.failLimits = true
	mux := setupRoutes(lab.server)
	in := setupRequest()
	created := setupChange(t, mux, in, "created")
	if created.UID != "lab-1" || !slices.Equal(lab.writes, []string{"namespace"}) {
		t.Fatal(created, lab.writes)
	}
	in.UID, in.RequestId = created.UID, created.RequestId
	setupChange(t, mux, in, "unconfirmed")
	// Reopen the on-disk journal to ensure recovery does not depend on a
	// particular HTTP handler, process-local signing key or review object.
	path := lab.server.Desk.path
	lab.server.Desk.Close()
	db, err := state.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	lab.server.Desk = &Desk{db: db, path: path}
	mux = setupRoutes(lab.server)
	observed := setupRead(t, mux, in.RequestId, nil, "incomplete")
	if observed.Steps[1].State != "verified" || observed.Steps[2].State != "pending" || observed.Rows[0].Remaining != "1350m" {
		t.Fatalf("%+v", observed)
	}
	setupChange(t, mux, in, "incomplete")
	verified := setupChange(t, mux, in, "verified")
	if verified.Rows[3].Enforced != "0" || verified.Rows[4].Configured != "100m" || verified.Rows[5].Configured != "128Mi" || verified.CanRollback || !slices.Equal(lab.writes, []string{"namespace", "quota", "defaults"}) {
		t.Fatalf("%+v %v", verified, lab.writes)
	}
	lab.other = &core.ResourceQuota{ObjectMeta: meta.ObjectMeta{Name: "unrelated", Namespace: "lab", UID: "other", ResourceVersion: "21"}, Spec: core.ResourceQuotaSpec{Hard: core.ResourceList{"pods": resource.MustParse("5")}}}
	lab.quota.Spec.Hard["count/widgets.example.com"] = resource.MustParse("13")
	in.RequestId = ""
	in.Overrides = map[string]string{"requests.storage": "40Gi"}
	changed := setupChange(t, mux, in, "verified")
	if !changed.CanRollback {
		t.Fatal(changed)
	}
	in.RequestId = changed.RequestId
	in.Rollback = policyBool(true)
	in.Overrides = nil
	restored := setupChange(t, mux, in, "restored")
	if restored.Rows[2].Configured != "20Gi" || restored.CanRollback || lab.other.UID != "other" || lab.other.ResourceVersion != "21" {
		t.Fatal(restored)
	}
	if amount := lab.quota.Spec.Hard["count/widgets.example.com"]; amount.Value() != 13 {
		t.Fatal(lab.quota)
	}
	lab.quota.Spec.Hard["requests.cpu"] = resource.MustParse("5")
	setupRead(t, mux, in.RequestId, nil, "drift")
	lab.ns.UID = "replacement"
	setupCall(t, mux, "namespace-setups/"+in.RequestId, nil, 409, nil)
}

func TestNamespaceProfilesPermissionsAndExport(t *testing.T) {
	t.Setenv("CLUSTERDESK_NAMESPACE_ADMIN", "true")
	lab := newSetupLab(t)
	lab.server.Mode = "managed"
	lab.server.Managed = &Managed{}
	mux := setupRoutes(lab.server)
	in := setupRequest()
	created := setupChange(t, mux, in, "incomplete")
	in.UID, in.RequestId = created.UID, created.RequestId
	setupRead(t, mux, "review", in, "incomplete")
	lab.server.Managed.namespaces = []string{"lab"}
	lab.deny = true
	denied := setupRead(t, mux, "review", in, "incomplete")
	if denied.Token != "" || len(lab.writes) != 1 {
		t.Fatal(denied, lab.writes)
	}
	lab.deny = false
	in.RequestId = ""
	lab.ns.Labels["clusterdesk.local/protected"] = "true"
	setupCall(t, mux, "namespace-setups/review", in, 403, nil)
	delete(lab.ns.Labels, "clusterdesk.local/protected")
	lab.ns.Labels["kustomize.toolkit.fluxcd.io/name"] = "PRIVATE"
	export := setupRead(t, mux, "review", in, "export")
	if !strings.Contains(export.Manifest, "kind: ResourceQuota") || !strings.Contains(export.Manifest, "kind: LimitRange") || strings.Contains(export.Manifest, policyManagedLabel) || export.Token != "" || len(lab.writes) != 1 {
		t.Fatal(export)
	}
	delete(lab.ns.Labels, "kustomize.toolkit.fluxcd.io/name")
	lab.other = &core.ResourceQuota{ObjectMeta: meta.ObjectMeta{Name: "vendor", Namespace: "lab", UID: "other", ResourceVersion: "1"}, Spec: core.ResourceQuotaSpec{Hard: core.ResourceList{"requests.cpu": resource.MustParse("2")}}}
	setupRead(t, mux, "review", in, "blocked")
	in.Overrides = map[string]string{"requests.memory": "-1"}
	setupCall(t, mux, "namespace-setups/review", in, 400, nil)
	in.Overrides = nil
	in.ProfileId = "quota-only"
	lab.other = nil
	verified := setupChange(t, mux, in, "verified")
	if len(verified.Steps) != 2 || lab.limits != nil {
		t.Fatal(verified)
	}
}

func TestNamespaceProfilesStorageRegistryAndRevision(t *testing.T) {
	lab := newSetupLab(t)
	lab.ns = setupOwnedNamespace()
	mux := setupRoutes(lab.server)
	in := setupRequest()
	in.UID = "lab-1"
	lab.server.NamespaceProfileDir = t.TempDir()
	file := filepath.Join(lab.server.NamespaceProfileDir, "profiles.json")
	config := `[{"id":"development","name":"Development","version":"v3","quota":{"fast.storageclass.storage.k8s.io/requests.storage":"4Gi"},"registryProfileIds":["images"]}]`
	deskOK(t, os.WriteFile(file, []byte(config), 0600))
	blocked := setupRead(t, mux, "review", in, "blocked")
	if !strings.Contains(blocked.Message, "StorageClass") {
		t.Fatal(blocked)
	}
	lab.hasClass = true
	blocked = setupRead(t, mux, "review", in, "blocked")
	if !strings.Contains(blocked.Message, "registry") {
		t.Fatal(blocked)
	}
	lab.server.ImageRegistryDir = t.TempDir()
	deskOK(t, os.WriteFile(filepath.Join(lab.server.ImageRegistryDir, "profiles.json"), []byte(`[{"id":"images","host":"registry.example.com","namespaces":["lab"],"repositories":["app"],"tokenFile":"PRIVATE"}]`), 0600))
	review := setupRead(t, mux, "review", in, "review")
	in.Confirm = &client.NamespaceSetupConfirm{Name: in.Namespace, Token: review.Token, Expires: *review.Expires}
	deskOK(t, os.WriteFile(file, []byte(strings.ReplaceAll(config, "4Gi", "8Gi")), 0600))
	setupCall(t, mux, "namespace-setups/apply", in, 409, nil)
	if len(lab.writes) != 0 {
		t.Fatal(lab.writes)
	}
	in.Confirm = nil
	setupChange(t, mux, in, "verified")
	in.Overrides = map[string]string{"fast.storageclass.storage.k8s.io/requests.storage": "1Gi"}
	setupChange(t, mux, in, "verified")
}

func TestNamespaceProfilesStaleAndRevokedAccess(t *testing.T) {
	t.Setenv("CLUSTERDESK_NAMESPACE_ADMIN", "false")
	lab := newSetupLab(t)
	lab.server.Mode = "managed"
	lab.server.Managed = &Managed{namespaces: []string{"lab"}}
	lab.ns = setupOwnedNamespace()
	mux := setupRoutes(lab.server)
	in := setupRequest()
	setupCall(t, mux, "namespace-setups/review", in, 403, nil)
	t.Setenv("CLUSTERDESK_NAMESPACE_ADMIN", "true")
	setupCall(t, mux, "namespace-setups/review", in, 409, nil)
	in.UID = "lab-1"
	review := setupRead(t, mux, "review", in, "review")
	setupCall(t, mux, "namespace-setups/"+review.RequestId, nil, 404, nil)
	in.Confirm = &client.NamespaceSetupConfirm{Name: "lab", Token: review.Token, Expires: *review.Expires}
	lab.ns.ResourceVersion = "2"
	setupCall(t, mux, "namespace-setups/apply", in, 409, nil)
	in.Confirm = nil
	verified := setupChange(t, mux, in, "verified")
	in.Overrides = map[string]string{"requests.storage": "16Gi"}
	review = setupRead(t, mux, "review", in, "review")
	in.Confirm = &client.NamespaceSetupConfirm{Name: "lab", Token: review.Token, Expires: *review.Expires}
	lab.quota.ResourceVersion = "17"
	setupCall(t, mux, "namespace-setups/apply", in, 409, nil)
	if !slices.Equal(lab.writes, []string{"quota", "defaults"}) {
		t.Fatal(lab.writes)
	}
	lab.server.Managed.namespaces = nil
	setupCall(t, mux, "namespace-setups/"+verified.RequestId, nil, 403, nil)
}

func setupOwnedNamespace() *core.Namespace {
	return &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: "lab", UID: "lab-1", ResourceVersion: "1", Labels: map[string]string{ownerKey: "true"}, Annotations: map[string]string{namespaceCreator: "owner"}}, Status: core.NamespaceStatus{Phase: core.NamespaceActive}}
}

func TestNamespaceProfilesOwnershipEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, flux, want string
		unclaimed        bool
	}{
		{"unclaimed", "", "blocked", true},
		{"flux without tracking labels", "_lab__Namespace", "export", true},
		{"flux with stale console ownership", "_lab__Namespace", "export", false},
		{"flux policy", "lab_cluster-desk-profile__ResourceQuota", "blocked", false},
		{"discovery denied", "undiscoverable", "blocked", false},
		{"inventory denied", "denied", "blocked", false},
		{"inventory missing after discovery", "disappeared", "blocked", false},
		{"absent optional controller", "", "review", false},
		{"other namespace", "_staging__Namespace", "review", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			lab := newSetupLab(t)
			lab.ns = setupOwnedNamespace()
			if tc.unclaimed {
				lab.ns.Labels = nil
				lab.ns.Annotations = nil
			}
			lab.flux = tc.flux
			in := setupRequest()
			in.UID = "lab-1"
			got := setupRead(t, setupRoutes(lab.server), "review", in, tc.want)
			if (got.Manifest != "") != (tc.want == "export") || tc.want != "review" && (got.Token != "" || lab.policyAttempts != 0) {
				t.Fatal(got, lab.policyAttempts)
			}
		})
	}
}

func TestNamespaceProfilesExportConflicts(t *testing.T) {
	lab := newSetupLab(t)
	lab.ns = setupOwnedNamespace()
	mux := setupRoutes(lab.server)
	in := setupRequest()
	in.UID = "lab-1"
	setupChange(t, mux, in, "verified")
	lab.ns.Labels["kustomize.toolkit.fluxcd.io/name"] = "external"
	lab.quota.Spec.Hard["pods"] = resource.MustParse("6")
	lab.quota.Spec.Scopes = []core.ResourceQuotaScope{core.ResourceQuotaScopeTerminating}
	lab.limits.Spec.Limits = append(lab.limits.Spec.Limits, core.LimitRangeItem{Type: core.LimitTypePod, Max: core.ResourceList{"memory": resource.MustParse("2Gi")}})
	prior := lab.policyAttempts
	for _, fixture := range []string{"scoped", "other keys", "other limits", "sibling"} {
		switch fixture {
		case "other keys":
			lab.quota.Spec.Scopes = nil
		case "other limits":
			lab.quota = nil
		case "sibling":
			lab.limits = nil
			lab.other = &core.ResourceQuota{ObjectMeta: meta.ObjectMeta{Name: "sibling", Namespace: "lab", UID: "other", ResourceVersion: "2"}, Spec: core.ResourceQuotaSpec{Hard: core.ResourceList{"requests.cpu": resource.MustParse("1")}}}
		}
		got := setupRead(t, mux, "review", in, "blocked")
		if got.Manifest != "" || got.Token != "" || lab.policyAttempts != prior {
			t.Fatal(fixture, got)
		}
	}
}

func TestNamespaceProfilesLastWriteRecovery(t *testing.T) {
	lab := newSetupLab(t)
	lab.ns = setupOwnedNamespace()
	mux := setupRoutes(lab.server)
	in := setupRequest()
	in.UID = "lab-1"
	in.ProfileId = "quota-only"
	setupChange(t, mux, in, "verified")
	lab.dropQuota = true
	in.Overrides = map[string]string{"requests.storage": "12Gi"}
	unknown := setupChange(t, mux, in, "unconfirmed")
	path := lab.server.Desk.path
	lab.server.Desk.Close()
	db, err := state.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	lab.server.Desk = &Desk{db: db, path: path}
	mux = setupRoutes(lab.server)
	// Simulate a second read that took its snapshot before the first one
	// completed. It must not overwrite a subsequent rollback.
	var pending setupReceipt
	deskOK(t, db.View(func(tx state.Tx) error {
		return json.Unmarshal(tx.Get(state.Meta, setupPrefix+unknown.RequestId), &pending)
	}))
	observed := setupRead(t, mux, unknown.RequestId, nil, "verified")
	if !observed.CanRollback || len(lab.writes) != 2 {
		t.Fatal(observed, lab.writes)
	}
	var saved setupReceipt
	deskOK(t, db.View(func(tx state.Tx) error {
		return json.Unmarshal(tx.Get(state.Meta, setupPrefix+unknown.RequestId), &saved)
	}))
	if !saved.Complete || saved.Verified[policyQuota].UID != "q-1" {
		t.Fatal(saved)
	}
	in.Rollback = policyBool(true)
	in.RequestId = unknown.RequestId
	setupChange(t, mux, in, "restored")
	stale := setupSession{namespaceSetups: &namespaceSetups{db: db}, rec: pending, in: pending.Intent, out: observed, ops: []setupOperation{{kind: policyQuota, before: saved.Verified[policyQuota]}}}
	if err := stale.finishReadback(); err != storageStaleReview {
		t.Fatalf("stale recovery replaced a newer journal entry: %v", err)
	}
	setupRead(t, mux, in.RequestId, nil, "restored")
	if q := lab.quota.Spec.Hard["requests.storage"]; q.Cmp(resource.MustParse("20Gi")) != 0 {
		t.Fatal(q)
	}
}

func TestNamespaceProfilesRollbackRequiresSameSetup(t *testing.T) {
	lab := newSetupLab(t)
	lab.ns = setupOwnedNamespace()
	mux := setupRoutes(lab.server)
	in := setupRequest()
	in.UID = "lab-1"
	in.ProfileId = "quota-only"
	setupChange(t, mux, in, "verified")
	in.Overrides = map[string]string{"requests.cpu": "3"}
	first := setupChange(t, mux, in, "verified")
	lab.quota.ResourceVersion = "8"
	if !setupRead(t, mux, first.RequestId, nil, "verified").CanRollback {
		t.Fatal("status-only change blocked rollback")
	}
	// Another setup can restore the same values after an intervening edit.
	lab.quota.Annotations[setupAnnotation] = "newer-setup"
	lab.quota.ResourceVersion = "10"
	in.RequestId = first.RequestId
	in.Rollback = policyBool(true)
	got := setupRead(t, mux, "review", in, "drift")
	if got.Token != "" || got.CanRollback {
		t.Fatal(got)
	}
}
