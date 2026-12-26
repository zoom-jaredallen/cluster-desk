package app

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func imageTestInput() client.ImageDeploymentInput {
	port, target, workers := 80, 8080, true
	return client.ImageDeploymentInput{RequestId: "lab-test-1", Action: "create", Draft: client.ImageDeploymentDraftV1{
		Name: "demo", Namespace: "lab", Image: "example.org/app@" + registryHash("image"), Replicas: 2, Architecture: "arm64", WorkersOnly: &workers,
		CPURequest: "125m", MemoryRequest: "16Mi", CPULimit: "1", MemoryLimit: "1Gi", Ports: []int{target}, ServicePort: &port, TargetPort: &target,
		Environment: []client.ImageEnvironmentRef{{Name: "TITLE", Kind: "ConfigMap", Source: "config", Key: "title"}, {Name: "URL", Kind: "Secret", Source: "backend", Key: "url"}},
		Mounts:      []client.ImageClaimMount{{Claim: "data", MountPath: "/data"}}, Readiness: &client.ImageHTTPProbe{Port: target, Path: "/ready", PeriodSeconds: 5},
	}}
}

func TestImageDeploymentTolerations(t *testing.T) {
	d := imageTestInput().Draft
	d.Tolerations = []client.CapacityToleration{{Key: "lab.example/workload", Operator: "Equal", Value: "worker", Effect: "NoSchedule"}}
	dep, e := imageWorkload(d)
	if e != nil || len(dep.Spec.Template.Spec.Tolerations) != 1 {
		t.Fatal("missing worker toleration", e)
	}
	d.Tolerations[0].Operator = "Exists"
	if _, e := imageWorkload(d); e == nil {
		t.Fatal("accepted wildcard toleration")
	}
}

func TestImageDeploymentDraft(t *testing.T) {
	d := imageTestInput().Draft
	dep, err := imageWorkload(d)
	if err != nil {
		t.Fatal(err)
	}
	p := dep.Spec.Template.Spec
	if len(p.Containers) != 1 || p.AutomountServiceAccountToken == nil || *p.AutomountServiceAccountToken || p.NodeSelector["kubernetes.io/arch"] != "arm64" || len(p.Affinity.NodeAffinity.RequiredDuringSchedulingIgnoredDuringExecution.NodeSelectorTerms[0].MatchExpressions) != 2 || p.Containers[0].Env[1].ValueFrom.SecretKeyRef.Name != "backend" || p.Volumes[0].PersistentVolumeClaim.ClaimName != "data" {
		t.Fatal("unsafe deployment template")
	}
	for _, mutate := range []func(*client.ImageDeploymentDraftV1){
		func(d *client.ImageDeploymentDraftV1) { d.Image = "example.org/app:latest" },
		func(d *client.ImageDeploymentDraftV1) { d.Image = "example.org/app:latest@" + registryHash("image") },
		func(d *client.ImageDeploymentDraftV1) { d.Readiness.Port = 9090 },
		func(d *client.ImageDeploymentDraftV1) { d.Readiness.Path = "//example.org" },
		func(d *client.ImageDeploymentDraftV1) { d.Architecture = "x86" },
		func(d *client.ImageDeploymentDraftV1) { d.CPURequest = "2" },
		func(d *client.ImageDeploymentDraftV1) { d.MemoryRequest = "-200Mi" },
		func(d *client.ImageDeploymentDraftV1) { d.Ports = append(d.Ports, 8080) },
		func(d *client.ImageDeploymentDraftV1) {
			d.Mounts = append(d.Mounts, client.ImageClaimMount{Claim: "extra", MountPath: "/data/nested"})
		},
		func(d *client.ImageDeploymentDraftV1) { d.Environment[0].Source = "other/config" },
		func(d *client.ImageDeploymentDraftV1) { d.Environment[0].Kind = "ServiceAccount" },
		func(d *client.ImageDeploymentDraftV1) { d.TargetPort = nil },
		func(d *client.ImageDeploymentDraftV1) { d.PullSecret = "../unauthorized" },
	} {
		d := imageTestInput().Draft
		mutate(&d)
		if _, err := imageWorkload(d); err == nil {
			t.Fatalf("accepted invalid draft %+v", d)
		}
	}
}

type imageTestCluster struct {
	t                                     *testing.T
	server                                Server
	handler                               http.Handler
	claimUID, denied, drop                string
	collision, quota, dropBefore, foreign bool
	notReady, wrongIP                     bool
	dep                                   *apps.Deployment
	svc                                   *core.Service
	writes                                []string
	reads                                 int
}

func imageFixture(t *testing.T) *imageTestCluster {
	db, _ := state.Open("")
	t.Cleanup(func() { db.Close() })
	f := &imageTestCluster{t: t, claimUID: "pv1", server: Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: "https://fixture.invalid"}, Desk: &Desk{db: db}}}
	f.register()
	return f
}
func (f *imageTestCluster) register() {
	mux := http.NewServeMux()
	f.server.registerImageDeployments(func(pattern string, write bool, handler func(http.ResponseWriter, *http.Request, *http.Client) error) {
		if write != strings.HasPrefix(pattern, "POST") {
			f.t.Fatal("incorrect authorization gate")
		}
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handler(w, r, &http.Client{Transport: f}); err != nil {
				fail(w, err)
			}
		})
	})
	f.handler = mux
}
func (f *imageTestCluster) call(op string, in client.ImageDeploymentInput, code int) client.ImageDeploymentResult {
	f.t.Helper()
	var b bytes.Buffer
	json.NewEncoder(&b).Encode(in)
	method := "POST"
	if op == "status" {
		op = in.RequestId
		method = "GET"
		b.Reset()
	}
	r := httptest.NewRequest(method, "/api/v1/namespaces/lab/image-deployments/"+op, &b)
	if f.server.Mode == "managed" {
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "alice", role: "operator"}))
	}
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	if w.Code != code || strings.Contains(w.Body.String(), "PRIVATE-MARKER") {
		f.t.Fatalf("%s %s: got %d want %d %s", op, in.Action, w.Code, code, w.Body.String())
	}
	var result client.ImageDeploymentResult
	json.Unmarshal(w.Body.Bytes(), &result)
	return result
}
func (f *imageTestCluster) review(in client.ImageDeploymentInput) client.ImageDeploymentInput {
	f.t.Helper()
	in.ReviewId = f.call("review", in, 200).ReviewId
	if in.ReviewId == "" {
		f.t.Fatal("missing review")
	}
	in.Confirm = "lab/demo"
	return in
}

func (f *imageTestCluster) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	w.Header().Set("Content-Type", "application/json")
	obj := func(value any) (*http.Response, error) {
		json.NewEncoder(w).Encode(value)
		return w.Result(), nil
	}
	raw := func(format string, args ...any) (*http.Response, error) {
		fmt.Fprintf(w, format, args...)
		return w.Result(), nil
	}
	missing := func() (*http.Response, error) {
		w.WriteHeader(404)
		return raw(`{"kind":"Status","status":"Failure","reason":"NotFound","code":404}`)
	}
	f.reads++
	if strings.HasSuffix(r.URL.Path, "/selfsubjectaccessreviews") {
		var v struct {
			Spec struct {
				ResourceAttributes struct{ Resource, Verb string }
			}
		}
		json.NewDecoder(r.Body).Decode(&v)
		attr := v.Spec.ResourceAttributes
		return raw(`{"status":{"allowed":%t}}`, attr.Verb+" "+attr.Resource != f.denied)
	}
	if r.Method == "GET" {
		switch r.URL.Path {
		case "/api/v1/persistentvolumes/volume":
			return raw(`{"metadata":{"name":"volume","uid":"disk1","resourceVersion":"1"},"spec":{"claimRef":{"namespace":"lab","name":"data","uid":%q}},"status":{"phase":"Bound"}}`, f.claimUID)
		case "/api/v1/nodes":
			return raw(`{"items":[{"metadata":{"name":"arm","uid":"arm1","resourceVersion":"1","labels":{"kubernetes.io/arch":"arm64"}},"status":{"conditions":[{"type":"Ready","status":"True"}],"allocatable":{"cpu":"2","memory":"2Gi"}}},{"metadata":{"name":"amd","uid":"amd1","resourceVersion":"1","labels":{"kubernetes.io/arch":"amd64"}},"status":{"conditions":[{"type":"Ready","status":"True"}],"allocatable":{"cpu":"2","memory":"2Gi"}}}]}`)
		}
	}
	_, path, ok := strings.Cut(r.URL.Path, "/namespaces/lab")
	if !ok {
		f.t.Errorf("unexpected path %s", r.URL)
		return missing()
	}
	if r.Method == "GET" {
		switch path {
		case "":
			return raw(`{"metadata":{"name":"lab","uid":"ns1","resourceVersion":"1"},"status":{"phase":"Active"}}`)
		case "/configmaps/config":
			return raw(`{"metadata":{"name":"config","namespace":"lab","uid":"cm1","resourceVersion":"1"},"data":{"title":"PRIVATE-MARKER"}}`)
		case "/secrets/backend":
			return raw(`{"metadata":{"name":"backend","namespace":"lab","uid":"secret1","resourceVersion":"1"},"type":"Opaque","data":{"url":"UFJJVkFURS1NQVJLRVI="}}`)
		case "/persistentvolumeclaims/data":
			return raw(`{"metadata":{"name":"data","namespace":"lab","uid":%q,"resourceVersion":"1"},"spec":{"accessModes":["ReadWriteMany"],"volumeName":"volume"},"status":{"phase":"Bound"}}`, f.claimUID)
		case "/resourcequotas":
			if f.quota {
				return raw(`{"items":[{"metadata":{"name":"small","namespace":"lab","uid":"quota","resourceVersion":"1"},"spec":{"hard":{"requests.cpu":"200m"}},"status":{"hard":{"requests.cpu":"200m"},"used":{"requests.cpu":"0"}}}]}`)
			}
		case "/deployments/demo":
			if f.dep == nil {
				return missing()
			}
			return obj(f.dep)
		case "/deployments":
			if f.dep != nil {
				return obj(apps.DeploymentList{Items: []apps.Deployment{*f.dep}})
			}
		case "/services/demo":
			if f.svc == nil {
				return missing()
			}
			return obj(f.svc)
		case "/services":
			if f.svc != nil {
				return obj(core.ServiceList{Items: []core.Service{*f.svc}})
			}
			if f.collision {
				return raw(`{"items":[{"metadata":{"name":"elsewhere","namespace":"lab","uid":"existing","resourceVersion":"1"},"spec":{"selector":{"app.kubernetes.io/name":"demo"}}}]}`)
			}
		case "/replicasets":
			if f.dep != nil {
				return raw(`{"items":[{"metadata":{"name":"rs","namespace":"lab","uid":"rs1","resourceVersion":"1","ownerReferences":[{"apiVersion":"apps/v1","kind":"Deployment","name":"demo","uid":"deployment1","controller":true}]},"spec":{"template":{"metadata":{"labels":{"clusterdesk.local/workload":"deployment-demo"}}}}}]}`)
			}
		case "/pods":
			if f.dep != nil {
				ready := "True"
				if f.notReady {
					ready = "False"
				}
				pod := func(id int) string {
					ip := id
					if f.wrongIP {
						ip += 10
					}
					return fmt.Sprintf(`{"metadata":{"name":"pod%d","namespace":"lab","uid":"pod%d","resourceVersion":"1","labels":{"clusterdesk.local/workload":"deployment-demo"},"ownerReferences":[{"apiVersion":"apps/v1","kind":"ReplicaSet","name":"rs","uid":"rs1","controller":true}]},"status":{"phase":"Running","podIP":"10.0.0.%d","conditions":[{"type":"Ready","status":%q}]}}`, id, id, ip, ready)
				}
				return raw(`{"items":[%s,%s]}`, pod(1), pod(2))
			}
		case "/endpointslices":
			if f.svc != nil {
				uid := "pod2"
				if f.foreign {
					uid = "foreign"
				}
				return raw(`{"items":[{"metadata":{"name":"slice","namespace":"lab","uid":"s1","resourceVersion":"1","labels":{"kubernetes.io/service-name":"demo"},"ownerReferences":[{"apiVersion":"v1","kind":"Service","name":"demo","uid":"service1","controller":true}]},"ports":[{"port":8080,"protocol":"TCP"}],"endpoints":[{"addresses":["10.0.0.1"],"conditions":{"ready":true},"targetRef":{"kind":"Pod","namespace":"lab","name":"pod1","uid":"pod1"}},{"addresses":["10.0.0.2"],"conditions":{"ready":true},"targetRef":{"kind":"Pod","namespace":"lab","name":"pod2","uid":%q}}]}]}`, uid)
			}
		case "/ingresses", "/limitranges", "/statefulsets", "/daemonsets", "/replicationcontrollers", "/jobs", "/cronjobs":
		default:
			f.t.Errorf("unexpected GET %s", path)
		}
		return raw(`{"items":[]}`)
	}
	dry := r.URL.Query().Get("dryRun") == "All"
	var opts meta.DeleteOptions
	if r.Method == "DELETE" {
		json.NewDecoder(r.Body).Decode(&opts)
		dry = len(opts.DryRun) == 1 && opts.DryRun[0] == meta.DryRunAll
	}
	uncertain := func() (*http.Response, error) { f.drop = ""; return nil, fmt.Errorf("PRIVATE-MARKER") }
	if !dry {
		f.writes = append(f.writes, r.Method+" "+path)
		if f.dropBefore && f.drop == path {
			return uncertain()
		}
	}
	if r.Method == "DELETE" {
		if opts.Preconditions == nil || opts.Preconditions.UID == nil || opts.Preconditions.ResourceVersion == nil {
			f.t.Fatal("unguarded delete")
		}
		if !dry {
			switch path {
			case "/services/demo":
				f.svc = nil
			case "/deployments/demo":
				f.dep = nil
			default:
				f.t.Fatal("unexpected deletion")
			}
		}
		return raw(`{"kind":"Status","status":"Success"}`)
	}
	switch path {
	case "/deployments":
		dep := new(apps.Deployment)
		if err := json.NewDecoder(r.Body).Decode(dep); err != nil {
			f.t.Fatal(err)
		}
		if !dry {
			dep.UID, dep.ResourceVersion, dep.Generation = "deployment1", "1", 1
			f.dep = dep
			if f.drop == path {
				return uncertain()
			}
		}
		return obj(dep)
	case "/services":
		svc := new(core.Service)
		if err := json.NewDecoder(r.Body).Decode(svc); err != nil {
			f.t.Fatal(err)
		}
		if !dry {
			svc.UID, svc.ResourceVersion = "service1", "1"
			f.svc = svc
			if f.drop == path {
				return uncertain()
			}
		}
		return obj(svc)
	}
	f.t.Fatalf("unexpected %s %s", r.Method, path)
	return missing()
}

func TestImageDeploymentGuardrails(t *testing.T) {
	f := imageFixture(t)
	in := imageTestInput()
	f.server.Mode = "managed"
	f.server.Managed = &Managed{namespaces: []string{"lab"}}
	f.call("review", in, 403)
	f.call("apply", in, 403)
	f.server.Managed = &Managed{namespaces: []string{"elsewhere"}}
	f.call("review", in, 403)
	f.server.Mode = "proxy-viewer"
	f.call("apply", in, 403)
	f.server.Mode = "local"
	f.server.Writes = false
	f.call("apply", in, 403)
	f.server.Writes = true
	bad := imageTestInput()
	bad.Draft.Namespace = "other"
	f.call("review", bad, 400)
	if f.reads != 0 {
		t.Fatal("unauthorized request reached cluster")
	}
	f.denied = "create deployments"
	f.call("review", in, 403)
	f.denied = "get secrets"
	f.call("review", in, 403)
	f.denied = ""
	f.quota = true
	f.call("review", in, 409)
	f.quota = false
	f.collision = true
	f.call("review", in, 409)
	f.collision = false
	confirmed := f.review(in)
	f.claimUID = "replacement"
	f.call("apply", confirmed, 409)
	f.claimUID = "pv1"
	confirmed = f.review(in)
	confirmed.Confirm = "different/demo"
	f.call("apply", confirmed, 400)
	confirmed = f.review(in)
	confirmed.Draft.Image = "example.org/app@" + registryHash("changed")
	f.call("apply", confirmed, 409)
	if len(f.writes) != 0 {
		t.Fatal(f.writes)
	}
}

func TestImageDeploymentRecovery(t *testing.T) {
	f := imageFixture(t)
	in := imageTestInput()
	f.drop = "/deployments"
	confirmed := f.review(in)
	f.call("apply", confirmed, 200)
	f.register()
	out := f.call("status", in, 200)
	if out.DeploymentUID != "deployment1" || out.NextAction != "refresh" {
		t.Fatalf("%+v", out)
	}
	f.dep.Status = apps.DeploymentStatus{ObservedGeneration: 1, ReadyReplicas: 2, UpdatedReplicas: 2, AvailableReplicas: 2, Replicas: 2}
	if out = f.call("status", in, 200); out.NextAction != "resume" {
		t.Fatalf("%+v", out)
	}
	in.Draft = client.ImageDeploymentDraftV1{Name: "demo", Namespace: "lab"}
	in.Action = "resume"
	f.notReady = true
	f.call("review", in, 409)
	f.notReady = false
	confirmed = f.review(in)
	f.denied = "create services"
	f.call("apply", confirmed, 403)
	f.denied = ""
	if f.dep == nil || f.svc != nil {
		t.Fatal("denied publication damaged workload")
	}
	f.drop = "/services"
	f.dropBefore = true
	f.call("apply", f.review(in), 200)
	if out = f.call("status", in, 200); out.NextAction != "resume" {
		t.Fatalf("%+v", out)
	}
	f.drop = "/services"
	f.dropBefore = false
	f.call("apply", f.review(in), 200)
	if out = f.call("status", in, 200); out.ServiceUID != "service1" || out.NextAction != "withdraw" || out.ReadyEndpoints == nil || *out.ReadyEndpoints != 2 {
		t.Fatalf("%+v", out)
	}
	f.foreign = true
	f.call("status", in, 409)
	f.foreign = false
	f.wrongIP = true
	f.call("status", in, 409)
	f.wrongIP = false
	in.Action = "delete"
	f.call("review", in, 409)
	in.Action = "withdraw"
	confirmed = f.review(in)
	f.svc.UID = "replacement"
	f.call("apply", confirmed, 409)
	f.svc.UID = "service1"
	f.call("apply", f.review(in), 200)
	if out = f.call("status", in, 200); out.NextAction != "delete" || f.dep == nil {
		t.Fatalf("%+v", out)
	}
	in.Action = "delete"
	confirmed = f.review(in)
	f.dep.Labels["kustomize.toolkit.fluxcd.io/name"] = "managed"
	f.call("apply", confirmed, 409)
	delete(f.dep.Labels, "kustomize.toolkit.fluxcd.io/name")
	f.call("apply", f.review(in), 200)
	if out = f.call("status", in, 200); out.NextAction != "" || f.dep != nil || f.svc != nil {
		t.Fatalf("%+v", out)
	}
	if got := strings.Join(f.writes, ","); got != "POST /deployments,POST /services,POST /services,DELETE /services/demo,DELETE /deployments/demo" {
		t.Fatalf("unexpected changes %s", got)
	}
}

func TestImageDeploymentRegistryDrift(t *testing.T) {
	f := imageFixture(t)
	body := func(tag string) string {
		return fmt.Sprintf(`{"schemaVersion":2,"mediaType":"%s","manifests":[{"digest":"%s","mediaType":"%s","size":300,"platform":{"os":"linux","architecture":"arm64"}}]}`, ociIndex, registryHash(tag), ociImage)
	}
	var drift atomic.Bool
	reg := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/team/notes/manifests/current" {
			t.Error("unexpected registry request")
		}
		if drift.Load() {
			fmt.Fprint(w, body("replacement"))
			return
		}
		fmt.Fprint(w, body("pinned"))
	}))
	defer reg.Close()
	host := strings.TrimPrefix(reg.URL, "https://")
	dir := t.TempDir()
	f.server.ImageRegistryDir = dir
	for file, content := range map[string][]byte{
		"ca.pem":        pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: reg.Certificate().Raw}),
		"profiles.json": []byte(fmt.Sprintf(`[{"id":"lab","host":%q,"repositories":["team/notes"],"namespaces":["lab"],"caFile":"ca.pem"}]`, host)),
	} {
		if err := os.WriteFile(filepath.Join(dir, file), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	in := imageTestInput()
	digest := registryHash(body("pinned"))
	in.Draft.Image = host + "/team/notes@" + digest
	in.Draft.Selection = &client.ImageSelection{Profile: "lab", Repository: "team/notes", Reference: "current", ExpectedDigest: digest}
	in.Draft.Architecture = "amd64"
	f.denied = "list deployments"
	f.call("review", in, 403)
	f.denied = ""
	f.call("review", in, 409)
	in.Draft.Architecture = "arm64"
	confirmed := f.review(in)
	drift.Store(true)
	f.call("apply", confirmed, 409)
	if len(f.writes) > 0 {
		t.Fatal("mutable tag drift caused a write")
	}
}

func TestImageDeploymentReplayAndPrivacy(t *testing.T) {
	f := imageFixture(t)
	in := imageTestInput()
	in.Draft.Command = []string{"PRIVATE-MARKER"}
	in.Draft.Args = []string{"PRIVATE-MARKER"}
	in.Draft.ServicePort = nil
	in.Draft.TargetPort = nil
	confirmed := f.review(in)
	f.register() // server restart invalidates outstanding review tickets
	f.call("apply", confirmed, 409)
	confirmed = f.review(in)
	f.call("apply", confirmed, 200)
	f.call("apply", confirmed, 200)
	if len(f.writes) != 1 {
		t.Fatal("duplicate create")
	}
	other := in
	other.Draft.Replicas = 1
	f.call("review", other, 409)
	other = in
	other.RequestId = "another-request"
	f.call("review", other, 409)
	other = in
	other.Action = "delete"
	remove := f.review(other)
	f.dep.ResourceVersion = "2"
	f.call("apply", remove, 409)
	f.dep.UID = "replaced"
	f.call("status", in, 409)
	f.dep.UID = "deployment1"
	if err := f.server.Desk.db.Update(func(tx state.Tx) error {
		var key string
		var rec imageReceipt
		if err := tx.EachPrefix(state.Meta, imageReceiptPrefix, func(k string, raw []byte) error {
			for _, marker := range []string{"PRIVATE-MARKER", "backend", "config", "example.org", "UFJJVkFU"} {
				if bytes.Contains(raw, []byte(marker)) {
					t.Error("private input persisted")
				}
			}
			key = k
			return json.Unmarshal(raw, &rec)
		}); err != nil {
			return err
		}
		rec.Expires = time.Now().Add(-time.Minute)
		return putRecord(tx, state.Meta, key, rec)
	}); err != nil {
		t.Fatal(err)
	}
	f.call("status", in, 404)
	if len(f.writes) != 1 {
		t.Fatal("unexpected additional writes")
	}
}
