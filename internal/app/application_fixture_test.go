package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	starter "clusterdesk.local/clusterdesk/examples/marketplace"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	"k8s.io/apimachinery/pkg/api/resource"
)

type privateFixture struct {
	root   string
	pkg    catalog.VerifiedApplication
	in     client.ApplicationIntent
	grant  applicationApproval
	render []byte
}

func (f privateFixture) Resolve(_ context.Context, key catalog.ApplicationIdentity) (catalog.VerifiedApplication, catalog.ApplicationSource, error) {
	if key.Digest != f.in.Package.Digest {
		return catalog.VerifiedApplication{}, catalog.ApplicationSource{}, catalog.ErrDetail
	}
	return f.pkg, catalog.ApplicationSource{Signer: f.grant.Signer, RootRevision: 1, RootDigest: f.root}, nil
}
func applicationFixture(t *testing.T) privateFixture {
	t.Helper()
	var f privateFixture
	f.root = "root"
	var s a.Scenario
	for name, dest := range map[string]any{"scenario.json": &s, "chart.lock.json": &f.pkg.Lock, "template.yaml": &f.pkg.Template} {
		b, e := starter.Starter.ReadFile("jellyfin/" + name)
		if e != nil {
			t.Fatal(e)
		}
		if e = a.Decode(b, dest); e != nil {
			t.Fatal(e)
		}
	}
	f.render = []byte(strings.ReplaceAll(`apiVersion: v1
kind: ServiceAccount
metadata: {name: test}
automountServiceAccountToken: false
---
apiVersion: v1
kind: Service
metadata: {name: test}
spec:
  type: ClusterIP
  selector: {app: test}
  ports: [{name: service, port: 8096, targetPort: http, protocol: TCP}]
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: test}
spec:
  selector: {matchLabels: {app: test}}
  replicas: 1
  template:
    metadata: {labels: {app: test}}
    spec:
      serviceAccountName: test
      containers:
        - name: player
          image: IMAGE
          ports: [{name: http, containerPort: 8096, protocol: TCP}]
          resources: {requests: {cpu: 500m, memory: 512Mi}}
          volumeMounts:
            - {name: config, mountPath: /config}
            - {name: media, mountPath: /media, readOnly: true}
      volumes:
        - {name: config, persistentVolumeClaim: {claimName: settings}}
        - {name: media, persistentVolumeClaim: {claimName: library}}
`, "IMAGE", f.pkg.Lock.Images[0].Ref))
	var err error
	f.pkg.Report, err = a.Inspect(f.render, f.pkg.Template, s)
	if err != nil {
		t.Fatal(err)
	}
	f.pkg.Plan = a.Evaluate(f.pkg.Template, s)
	f.in = client.ApplicationIntent{Action: "install", Name: "test", Profile: "direct-play", Package: client.ApplicationPin{Publisher: "fixture", Repository: "pilot", Id: "jellyfin", Version: "1.0.0", Digest: a.Digest(f.pkg)}, Access: []client.ApplicationAccess{}, Answers: map[string]client.ApplicationAnswer{"config": {Name: "settings", UID: "settings"}, "media": {Name: "library", UID: "library"}}}
	f.grant = applicationApproval{InstallerRole: "cluster-admin", ClaimUIDs: map[string]string{"config": "settings", "media": "library"}, Pin: f.in.Package, Revision: "demo", Profile: "direct-play", Cluster: "fixture", Namespace: "media", NamespaceUID: "ns", Reconciler: "k3s", Signer: "authorized", IntentDigest: a.Digest(s.Intent), RenderDigest: fmt.Sprintf("sha256:%x", sha256.Sum256(f.render)), ValidUntil: time.Now().Add(time.Hour).Format(time.RFC3339)}
	return f
}
func (f privateFixture) approve(t *testing.T, dir string) {
	stem := filepath.Join(dir, a.Digest([]any{f.grant.Cluster, f.grant.Namespace, f.in.Package, f.in.Profile})[7:])
	b, err := json.Marshal(f.grant)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(stem+".json", b, 0600); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(stem+".yaml", f.render, 0600); err != nil {
		t.Fatal(err)
	}
}

type plannerFlags struct{ replaced, denied, quota, occupied, conflict atomic.Bool }

func plannerUpstream(t *testing.T, flags *plannerFlags, calls *atomic.Int32, controller http.HandlerFunc) *httptest.Server {
	replaced, denied, quota, occupied, conflict := &flags.replaced, &flags.denied, &flags.quota, &flags.occupied, &flags.conflict
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		path := r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		if controller != nil && (strings.Contains(path, "/helm.cattle.io/v1/namespaces/") || strings.Contains(path, "/helm.toolkit.fluxcd.io/v2/namespaces/") || strings.Contains(path, "/ocirepositories/") || strings.HasSuffix(path, "/serviceaccounts/installer") || strings.HasSuffix(path, "/subjectaccessreviews")) {
			controller(w, r)
			return
		}
		if strings.Contains(path, "secrets") || r.Method != "GET" && path != "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews" {
			t.Errorf("unexpected request %s", path)
		}
		switch {
		case occupied.Load() && path == "/api/v1/pods":
			fmt.Fprint(w, `{"items":[{"metadata":{"namespace":"media"},"spec":{"volumes":[{"name":"x","persistentVolumeClaim":{"claimName":"library"}}]}}]}`)
		case conflict.Load() && strings.HasSuffix(path, "/deployments/test"):
			fmt.Fprint(w, `{"apiVersion":"apps/v1","kind":"Deployment","metadata":{"name":"test","uid":"other"}}`)
		case path == "/version":
			fmt.Fprint(w, `{"gitVersion":"v1.37.3+k3s1"}`)
		case strings.HasSuffix(path, "/clusterroles/cluster-admin"):
			fmt.Fprint(w, `{"apiVersion":"rbac.authorization.k8s.io/v1","kind":"ClusterRole","metadata":{"uid":"role"},"rules":[{"apiGroups":["*"],"resources":["*"],"verbs":["*"]}]}`)
		case path == "/api/v1/namespaces/media":
			fmt.Fprint(w, `{"metadata":{"uid":"ns"},"status":{"phase":"Active"}}`)
		case path == "/apis/helm.toolkit.fluxcd.io/v2":
			fmt.Fprint(w, `{"groupVersion":"helm.toolkit.fluxcd.io/v2","resources":[{"name":"helmreleases","namespaced":true,"verbs":["create"]}]}`)
		case path == "/apis/helm.cattle.io/v1":
			fmt.Fprint(w, `{"groupVersion":"helm.cattle.io/v1","resources":[{"name":"helmcharts","namespaced":true,"verbs":["create"]}]}`)
		case path == "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
			fmt.Fprint(w, `{"status":{"allowed":true}}`)
		case strings.HasSuffix(path, "/helmreleases/test") || strings.Contains(path, "/serviceaccounts/") || strings.Contains(path, "/clusterrolebindings/") || strings.HasSuffix(path, "/deployments/test") || strings.HasSuffix(path, "/helmcharts/test") || strings.HasSuffix(path, "/services/test"):
			w.WriteHeader(404)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"NotFound","code":404}`)
		case strings.Contains(path, "/persistentvolumeclaims/"):
			name := filepath.Base(path)
			uid := name
			if denied.Load() {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"kind":"Status","status":"Failure","reason":"Forbidden","code":403}`)
				return
			}
			if replaced.Load() {
				uid = "replacement"
			}
			fmt.Fprintf(w, `{"metadata":{"name":%q,"uid":%q,"namespace":"media"},"spec":{"volumeName":%q},"status":{"phase":"Bound","accessModes":["ReadWriteOnce"]}}`, name, uid, name)
		case strings.Contains(path, "/persistentvolumes/"):
			name := filepath.Base(path)
			fmt.Fprintf(w, `{"metadata":{"uid":%q},"spec":{"claimRef":{"namespace":"media","name":%q,"uid":%q}},"status":{"phase":"Bound"}}`, name, name, name)
		case path == "/api/v1/nodes":
			fmt.Fprint(w, `{"items":[{"metadata":{"name":"node"},"status":{"conditions":[{"type":"Ready","status":"True"}],"nodeInfo":{"architecture":"arm64","operatingSystem":"linux"},"allocatable":{"cpu":"2","memory":"1Gi","pods":"10"}}}]}`)
		case quota.Load() && strings.HasSuffix(path, "/resourcequotas"):
			fmt.Fprint(w, `{"items":[{"spec":{"hard":{"requests.cpu":"100m"}},"status":{"hard":{"requests.cpu":"100m"},"used":{"requests.cpu":"0"}}}]}`)
		case path == "/api/v1/pods" || strings.HasSuffix(path, "/limitranges") || strings.HasSuffix(path, "/resourcequotas"):
			fmt.Fprint(w, `{"items":[]}`)
		default:
			t.Errorf("unexpected path %s", path)
			w.WriteHeader(404)
		}
	}))
}
func TestApplicationPrivatePlan(t *testing.T) {
	f := applicationFixture(t)
	dir := t.TempDir()
	var calls atomic.Int32
	var flags plannerFlags
	replaced, denied, quota, occupied, conflict := &flags.replaced, &flags.denied, &flags.quota, &flags.occupied, &flags.conflict
	upstream := plannerUpstream(t, &flags, &calls, nil)
	defer upstream.Close()
	s := &Server{ClusterName: "fixture", Cluster: &kube.Connection{Base: upstream.URL}, ApplicationPolicyDir: dir, Mode: "local", Writes: true}
	invoke := func(want string) client.ApplicationAssessment {
		t.Helper()
		b, _ := json.Marshal(f.in)
		req := httptest.NewRequest("POST", "/plan", bytes.NewReader(b))
		req.SetPathValue("ns", "media")
		w := httptest.NewRecorder()
		if err := s.applicationPlan(f)(w, req, upstream.Client()); err != nil {
			t.Fatal(err)
		}
		var out client.ApplicationAssessment
		if json.Unmarshal(w.Body.Bytes(), &out) != nil || out.State != want || (out.PlanDigest != "") != (want == "eligible") {
			t.Fatalf("want %s got %s", want, w.Body.String())
		}
		return out
	}
	invoke("blocked")
	if calls.Load() != 0 {
		t.Fatal("discovery without policy")
	}
	f.approve(t, dir)
	f.grant.Reconciler = "flux"
	f.approve(t, dir)
	invoke("unverified")
	f.grant.Reconciler = "k3s"
	f.approve(t, dir)
	first := invoke("eligible")
	if second := invoke("eligible"); first.PlanDigest != second.PlanDigest || len(first.Permissions) == 0 {
		t.Fatal("unstable plan or missing permissions")
	}
	replaced.Store(true)
	invoke("blocked")
	for k, v := range f.in.Answers {
		v.UID = "replacement"
		f.in.Answers[k] = v
	}
	invoke("blocked")
	for k, v := range f.in.Answers {
		v.UID = v.Name
		f.in.Answers[k] = v
	}
	replaced.Store(false)
	occupied.Store(true)
	invoke("blocked")
	occupied.Store(false)
	conflict.Store(true)
	invoke("blocked")
	conflict.Store(false)
	denied.Store(true)
	invoke("unverified")
	denied.Store(false)
	quota.Store(true)
	invoke("blocked")
	quota.Store(false)
	f.in.Access = []client.ApplicationAccess{{Endpoint: "web", Audience: "lan"}}
	invoke("unverified")
	f.in.Access = []client.ApplicationAccess{}
	delete(f.in.Answers, "media")
	invoke("needsInput")
}

func TestApplicationNativeTestHook(t *testing.T) {
	f := applicationFixture(t)
	dir := t.TempDir()
	var calls atomic.Int32
	api := plannerUpstream(t, &plannerFlags{}, &calls, nil)
	defer api.Close()
	s := &Server{ClusterName: "fixture", ApplicationPolicyDir: dir}
	k := kube.NewClients(api.URL, api.Client())
	const hook = `---
apiVersion: v1
kind: Pod
metadata:
  name: connection
  annotations: {helm.sh/hook: test}
spec:
  restartPolicy: Never
  containers:
    - {name: wget, image: busybox, command: [wget], args: ["test:8096"]}
`
	f.render = append(f.render, hook...)
	f.grant.RenderDigest = "sha256:" + deskDigest(f.render)
	f.approve(t, dir)
	prepared, err := s.prepareApplication(t.Context(), k, f, "media", f.in)
	if err != nil || prepared.assessment.State != "eligible" || !bytes.Equal(prepared.render, f.render) || bytes.Contains(prepared.installObjects, []byte("busybox")) {
		t.Fatal("expected full approved render and separate workload inventory", err, prepared.assessment.Blockers)
	}
	f.render = bytes.Replace(f.render, []byte("busybox"), []byte("changed"), 1)
	f.approve(t, dir)
	stale, err := s.prepareApplication(t.Context(), k, f, "media", f.in)
	if err != nil || stale.assessment.State != "unverified" || stale.assessment.PlanDigest != "" {
		t.Fatal("test hook drift must invalidate the signed render")
	}
}

func TestApplicationSizing(t *testing.T) {
	f := applicationFixture(t)
	pod, _, _, ok := privateWorkload(f.render)
	size := &a.Size{Scope: "pod", CPU: "500m", Memory: "512Mi", Storage: "2Gi"}
	if !ok || !fitsApplicationSize(pod, resource.MustParse("2Gi"), size) {
		t.Fatal("exact fit rejected")
	}
	if fitsApplicationSize(pod, resource.MustParse("1Gi"), size) {
		t.Fatal("storage below minimum")
	}
	size.Memory = "1Gi"
	if fitsApplicationSize(pod, resource.MustParse("2Gi"), size) {
		t.Fatal("requests below minimum")
	}
}
func TestApplicationCancellation(t *testing.T) {
	f := applicationFixture(t)
	req := httptest.NewRequest("POST", "/plan", nil)
	req.SetPathValue("ns", "media")
	b, _ := json.Marshal(f.in)
	req.Body = io.NopCloser(bytes.NewReader(b))
	ctx, cancel := context.WithCancel(req.Context())
	cancel()
	w := httptest.NewRecorder()
	s := Server{Mode: "local", Writes: true}
	if err := s.applicationPlan(f)(w, req.WithContext(ctx), http.DefaultClient); err != nil || !strings.Contains(w.Body.String(), "unverified") || strings.Contains(w.Body.String(), "planDigest") {
		t.Fatal(err, w.Body.String())
	}
}

func TestApplicationBoundScalar(t *testing.T) {
	f := applicationFixture(t)
	p := &f.pkg.Template.Spec.Deployment.Profiles[0]
	p.Configuration.Inputs = append(p.Configuration.Inputs, a.Input{ID: "quality", Type: "enum", Required: true, Label: "Playback", Help: "Preferred quality", Choices: []string{"original", "low"}, ValuesPath: []string{"playback", "quality"}})
	if err := f.pkg.Template.Validate(); err != nil {
		t.Fatal(err)
	}
	f.in.Answers["quality"] = client.ApplicationAnswer{Value: "original"}
	f.in.Package.Digest = a.Digest(f.pkg)
	f.grant.Pin = f.in.Package
	f.grant.IntentDigest = a.Digest(plannerIntent(f.in, f.grant, *p))
	dir := t.TempDir()
	f.approve(t, dir)
	up := plannerUpstream(t, &plannerFlags{}, &atomic.Int32{}, nil)
	defer up.Close()
	s := &Server{ClusterName: "fixture", Cluster: &kube.Connection{Base: up.URL}, ApplicationPolicyDir: dir, Mode: "local", Writes: true}
	plan := func() preparedApplication {
		result, err := s.prepareApplication(context.Background(), kube.NewClients(up.URL, up.Client()), f, "media", f.in)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	if got := plan(); got.assessment.State != "eligible" || !bytes.Contains(got.values, []byte(`"quality":"original"`)) || got.assessment.ManifestPreview == "" || got.assessment.HelmValuesJson != string(got.values) {
		t.Fatalf("approved scalar missing: %+v", got.assessment)
	}
	for _, bad := range []client.ApplicationAnswer{{Value: "low"}, {Value: "other"}, {Name: "original", UID: "uid"}} {
		f.in.Answers["quality"] = bad
		got := plan()
		if got.assessment.State == "eligible" || got.assessment.ManifestPreview != "" || got.assessment.HelmValuesJson != "" || len(got.values) > 0 {
			t.Fatal("different inputs reused render")
		}
	}
}

func TestIndependentApplicationVariant(t *testing.T) {
	f := applicationFixture(t)
	dir := t.TempDir()
	f.approve(t, dir)
	server := Server{ApplicationPolicyDir: dir, ClusterName: "fixture"}
	p := f.pkg.Template.Spec.Deployment.Profiles[0]
	p.Configuration.Inputs = append(p.Configuration.Inputs, a.Input{ID: "quality", Type: "enum", Choices: []string{"original", "low"}, ValuesPath: []string{"playback", "quality"}})
	f.in.Answers["quality"] = client.ApplicationAnswer{Value: "low"}
	alternate := f.grant
	alternate.Variant = true
	alternate.IntentDigest = a.Digest(plannerIntent(f.in, alternate, p))
	stem := filepath.Join(dir, applicationStem("fixture", "media", f.in)+"."+alternate.IntentDigest[7:])
	data, _ := json.Marshal(alternate)
	if err := os.WriteFile(stem+".json", data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stem+".yaml", f.render, 0600); err != nil {
		t.Fatal(err)
	}
	grant, _, ok := server.approvedRender("media", f.in, f.grant.Signer, p)
	if !ok || !grant.Variant || grant.IntentDigest != alternate.IntentDigest {
		t.Fatal("variant not selected")
	}
	f.in.Answers["quality"] = client.ApplicationAnswer{Value: "original"}
	grant, _, ok = server.approvedRender("media", f.in, f.grant.Signer, p)
	if !ok || grant.Variant || grant.IntentDigest == alternate.IntentDigest {
		t.Fatal("different values reused variant")
	}
}
