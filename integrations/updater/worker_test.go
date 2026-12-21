package main

import (
	"context"
	"crypto/ed25519"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	su "clusterdesk.local/clusterdesk/internal/selfupdate"
	"helm.sh/helm/v3/pkg/action"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/chartutil"
	"helm.sh/helm/v3/pkg/kube"
	"helm.sh/helm/v3/pkg/kube/fake"
	"helm.sh/helm/v3/pkg/storage"
	"helm.sh/helm/v3/pkg/storage/driver"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/version"
	discovery "k8s.io/client-go/discovery/fake"
	kubefake "k8s.io/client-go/kubernetes/fake"
)

// Full request handoff with an ephemeral TLS release origin, real signed chart
// bytes, Helm history and an isolated API double. No kubeconfig is consulted.
func TestWorkerHandoff(t *testing.T) {
	for _, scenario := range []string{"upgrade", "failed readiness", "backup expired", "worker interrupted"} {
		t.Run(scenario, func(t *testing.T) { exercise(t, scenario) })
	}
}

type failOnce struct {
	fake.PrintingKubeClient
	failed bool
}

func (f *failOnce) Wait(_ kube.ResourceList, _ time.Duration) error {
	if !f.failed {
		f.failed = true
		return errors.New("fixture readiness failure")
	}
	return nil
}
func exercise(t *testing.T, scenario string) {
	fail := scenario == "failed readiness"
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	old := "sha256:" + strings.Repeat("1", 64)
	next := "sha256:" + strings.Repeat("2", 64)
	cfg := action.Configuration{Releases: storage.Init(driver.NewMemory()), KubeClient: &fake.PrintingKubeClient{Out: io.Discard}, Capabilities: chartutil.DefaultCapabilities, Log: func(string, ...interface{}) {}}
	chart, e := loader.Load("../../deploy/chart")
	if e != nil {
		t.Fatal(e)
	}
	install := action.NewInstall(&cfg)
	install.ReleaseName = "desk"
	install.Namespace = "lab"
	if _, err := install.Run(chart, fixtureValues(old)); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	archive := func(v string) []byte {
		c, e := loader.Load("../../deploy/chart")
		if e != nil {
			t.Fatal(e)
		}
		c.Metadata.Version = v
		c.Metadata.AppVersion = v
		p, e := chartutil.Save(c, root)
		if e != nil {
			t.Fatal(e)
		}
		data, e := os.ReadFile(p)
		if e != nil {
			t.Fatal(e)
		}
		return data
	}
	a, b := archive(su.Current), archive("1.5.1")
	pub, key, _ := ed25519.GenerateKey(nil)
	v1 := su.Release{Version: su.Current, Index: old, ARM64: old, AMD64: old, Commit: strings.Repeat("a", 40), Chart: su.Hash(a), Protocol: 1, MinimumKubernetes: "1.30.0", Rollback: true}
	v2 := su.Release{Version: "1.5.1", From: []string{su.Current}, Index: next, ARM64: next, AMD64: next, Commit: strings.Repeat("b", 40), Chart: su.Hash(b), Protocol: 1, MinimumKubernetes: "1.30.0", Rollback: true}
	feed, _ := su.Sign(su.Feed{Channel: "preview", Revision: 5, Expires: time.Now().Add(time.Hour), Releases: []su.Release{v1, v2}}, key)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/preview.json":
			w.Write(feed)
		case "/cluster-desk-" + su.Current + ".tgz":
			w.Write(a)
		case "/cluster-desk-1.5.1.tgz":
			w.Write(b)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	source := su.Source{Channel: "preview", URL: srv.URL + "/preview.json", Key: pub, HTTP: srv.Client()}
	cm := func(name string) *core.ConfigMap {
		return &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: name, ResourceVersion: "1"}}
	}
	deploy := &apps.Deployment{ObjectMeta: meta.ObjectMeta{Name: "desk", Namespace: "lab", UID: "deploy", Labels: map[string]string{"app.kubernetes.io/managed-by": "Helm"}, Annotations: map[string]string{"meta.helm.sh/release-name": "desk", "meta.helm.sh/release-namespace": "lab"}}}
	deploy.Status.ReadyReplicas = 1
	deploy.Status.UpdatedReplicas = 1
	deploy.Spec.Strategy.Type = "Recreate"
	spec := &deploy.Spec.Template.Spec
	spec.ServiceAccountName = "desk"
	spec.Containers = []core.Container{{Name: "cluster-desk", Image: "repo@" + old, ReadinessProbe: &core.Probe{ProbeHandler: core.ProbeHandler{HTTPGet: &core.HTTPGetAction{Path: "/readyz"}}}}}
	spec.Volumes = []core.Volume{{VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: "data"}}}}
	pod := &core.Pod{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: "pod", Labels: map[string]string{"app.kubernetes.io/name": "cluster-desk", "app.kubernetes.io/instance": "desk"}}, Spec: *spec.DeepCopy()}
	pod.Status.ContainerStatuses = []core.ContainerStatus{{Name: "cluster-desk", Ready: true, ImageID: "repo@" + old}}
	api := kubefake.NewSimpleClientset(cm("desk-updates-request"), cm("desk-updates-status"), deploy, pod,
		&core.Namespace{ObjectMeta: meta.ObjectMeta{Name: "lab", UID: "uid"}},
		&core.PersistentVolumeClaim{ObjectMeta: meta.ObjectMeta{Name: "data", Namespace: "lab", UID: "claim"}, Status: core.PersistentVolumeClaimStatus{Phase: "Bound"}})
	api.Discovery().(*discovery.FakeDiscovery).FakedServerVersion = &version.Info{GitVersion: "v1.34.1+k3s1"}
	w := worker{name: "desk", ns: "lab", uid: "uid", repo: "repo", client: api, helm: cfg, store: su.Store{Client: api.CoreV1().ConfigMaps("lab"), Name: "desk-updates"}}
	w.feed.Source = source
	read := func() su.Record {
		r, e := w.store.Read(ctx)
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	w.tick(ctx)
	r := read()
	if r.Status.Plan.Identity == "" {
		t.Fatal("missing plan")
	}
	r.Request = su.Request{ID: "test", Target: v2.Version, Index: next, Chart: v2.Chart, FeedRevision: 5, Expires: time.Now().Add(time.Minute), Plan: r.Status.Plan}
	if e = w.store.Submit(ctx, r); e != nil {
		t.Fatal(e)
	}
	w.tick(ctx)
	r = read()
	if r.Status.Phase != "backup" {
		t.Fatalf("preflight: %s", r.Status.Phase)
	}
	w.tick(ctx)
	first, _ := cfg.Releases.Last("desk")
	if first.Version != 1 || first.Config["image"].(map[string]any)["digest"] != old {
		t.Fatal("mutated before backup")
	}
	if scenario == "backup expired" || scenario == "worker interrupted" {
		expected := "blocked"
		if scenario == "backup expired" {
			r.Request.Expires = time.Now().Add(-time.Minute)
			if err := w.store.Submit(ctx, r); err != nil {
				t.Fatal(err)
			}
		} else {
			// Simulate a worker lost after persisting its write intent. A replacement
			// without access to the channel must preserve state for manual recovery.
			expected = "recovery"
			r.Status.Phase = "updating"
			if err := w.store.Report(ctx, r); err != nil {
				t.Fatal(err)
			}
			srv.Close()
		}
		restarted := worker{name: w.name, ns: w.ns, uid: w.uid, repo: w.repo, client: api, helm: cfg, store: w.store}
		restarted.feed.Source = source
		restarted.tick(ctx)
		restarted.tick(ctx)
		if got := read().Status.Phase; got != expected {
			t.Fatalf("got %s, want %s", got, expected)
		}
		last, err := cfg.Releases.Last("desk")
		if err != nil || last.Version != 1 {
			t.Fatal("worker replayed an unconfirmed operation")
		}
		return
	}
	r.Request.Backup = "desk-20261221T000000Z-" + strings.Repeat("a", 32) + ".cdesk"
	if e = w.store.Submit(ctx, r); e != nil {
		t.Fatal(e)
	}
	watch, terminal, revision := "verifying", "complete", 2
	if fail {
		w.helm.KubeClient = &failOnce{PrintingKubeClient: fake.PrintingKubeClient{Out: io.Discard}}
		watch, terminal, revision = "rollback", "restored", 3
	}
	done := make(chan struct{})
	go func() { defer close(done); w.tick(ctx) }()
	for {
		r = read()
		if r.Status.Phase == watch {
			break
		}
		if r.Status.Phase != "backup" && r.Status.Phase != "updating" && r.Status.Phase != "verifying" {
			t.Fatal("unexpected worker phase", r.Status.Phase)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !fail {
		spec.Containers[0].Image = "repo@" + next
		pod.Spec.Containers[0].Image = "repo@" + next
		pod.Status.ContainerStatuses[0].ImageID = "repo@" + next
		if _, e = api.AppsV1().Deployments("lab").Update(ctx, deploy, meta.UpdateOptions{}); e != nil {
			t.Fatal(e)
		}
		if _, e = api.CoreV1().Pods("lab").Update(ctx, pod, meta.UpdateOptions{}); e != nil {
			t.Fatal(e)
		}
		r.Request.Running = v2.Version
	} else {
		r.Request.Running = v1.Version
	}
	if e = w.store.Submit(ctx, r); e != nil {
		t.Fatal(e)
	}
	<-done
	if got := read().Status.Phase; got != terminal {
		t.Fatal(got)
	}
	w.tick(ctx)
	last, _ := cfg.Releases.Last("desk")
	if last.Version != revision {
		t.Fatal("replayed operation")
	}
}
