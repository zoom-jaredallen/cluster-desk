// Run independently of the retiring console, in the enrolled release namespace.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	su "clusterdesk.local/clusterdesk/internal/selfupdate"
	"github.com/blang/semver/v4"
	"helm.sh/helm/v3/pkg/action"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/release"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/cli-runtime/pkg/genericclioptions"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

type worker struct {
	name, ns, uid, repo string
	store               su.Store
	feed                su.Cache
	helm                action.Configuration
	client              kubernetes.Interface
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	src, e := su.NewSource(os.Getenv("FEED"), os.Getenv("CHANNEL"), os.Getenv("PUBLIC_KEY"))
	if e != nil {
		log.Fatal("invalid release channel")
	}
	w := &worker{name: os.Getenv("RELEASE"), ns: os.Getenv("NAMESPACE"), uid: os.Getenv("NAMESPACE_UID"), repo: os.Getenv("REPOSITORY")}
	w.feed.Source = src
	cfg, e := rest.InClusterConfig()
	if e != nil || w.uid == "" || w.repo == "" {
		log.Fatal("missing enrollment")
	}
	cfg.Timeout = 12 * time.Second
	w.client = kubernetes.NewForConfigOrDie(cfg)
	w.store = su.Store{Client: w.client.CoreV1().ConfigMaps(w.ns), Name: w.name + "-updates"}
	flags := genericclioptions.NewConfigFlags(true)
	flags.Namespace = &w.ns
	flags.WrapConfigFn = func(*rest.Config) *rest.Config { return rest.CopyConfig(cfg) }
	if w.helm.Init(flags, w.ns, "secret", func(string, ...interface{}) {}) != nil {
		log.Fatal("Helm initialization failed")
	}
	for ctx.Err() == nil {
		delay := w.tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}
func (w *worker) inspect(ctx context.Context) (su.Plan, *release.Release, error) {
	p := su.Plan{Release: w.name, Namespace: w.ns, NamespaceUID: w.uid}
	ns, e := w.client.CoreV1().Namespaces().Get(ctx, w.ns, meta.GetOptions{})
	if e != nil || string(ns.UID) != w.uid {
		return p, nil, blocked
	}
	rel, e := w.helm.Releases.Last(w.name)
	if e != nil || rel.Namespace != w.ns || rel.Info == nil || rel.Info.Status != release.StatusDeployed || rel.Chart == nil || rel.Chart.Metadata == nil || rel.Chart.Metadata.Name != "cluster-desk" || len(rel.Hooks) > 0 {
		return p, nil, blocked
	}
	d, e := w.client.AppsV1().Deployments(w.ns).Get(ctx, w.name, meta.GetOptions{})
	if e != nil || len(d.OwnerReferences) > 0 || d.Annotations["meta.helm.sh/release-name"] != w.name || d.Annotations["meta.helm.sh/release-namespace"] != w.ns || d.Labels["app.kubernetes.io/managed-by"] != "Helm" || d.Status.ReadyReplicas != 1 || d.Status.UpdatedReplicas != 1 || d.Status.ObservedGeneration != d.Generation {
		return p, nil, blocked
	}
	for _, m := range []map[string]string{d.Labels, d.Annotations, ns.Labels} {
		for k := range m {
			if strings.Contains(k, "toolkit.fluxcd.io") || strings.Contains(k, "argocd") || strings.Contains(k, "helm.cattle.io") {
				return p, nil, blocked
			}
		}
	}
	spec := d.Spec.Template.Spec
	if len(spec.Containers) != 1 || spec.ServiceAccountName != w.name || d.Spec.Strategy.Type != "Recreate" {
		return p, nil, blocked
	}
	c := spec.Containers[0]
	if c.Name != "cluster-desk" || c.ReadinessProbe == nil || c.ReadinessProbe.HTTPGet == nil || c.ReadinessProbe.HTTPGet.Path != "/readyz" {
		return p, nil, blocked
	}
	digest, ok := strings.CutPrefix(c.Image, w.repo+"@")
	if !ok {
		return p, nil, blocked
	}
	g := guard{w.name, w.ns, w.repo, digest, digest, rel.Manifest}
	if _, e = g.normalize(rel.Manifest, digest); e != nil {
		return p, nil, blocked
	}
	claim := ""
	for _, v := range spec.Volumes {
		if v.PersistentVolumeClaim != nil {
			pvc, e := w.client.CoreV1().PersistentVolumeClaims(w.ns).Get(ctx, v.PersistentVolumeClaim.ClaimName, meta.GetOptions{})
			if e != nil || pvc.Status.Phase != "Bound" || pvc.DeletionTimestamp != nil || claim != "" {
				return p, nil, blocked
			}
			claim = string(pvc.UID)
		}
	}
	if claim == "" {
		return p, nil, blocked
	}
	p.ClaimUID = claim
	p.DeploymentUID = string(d.UID)
	p.Revision = rel.Version
	p.Installed = rel.Chart.Metadata.AppVersion
	b, e := json.Marshal([]any{d.UID, d.Spec, claim, rel.Manifest, rel.Config})
	p.Identity = su.Hash(b)
	return p, rel, e
}
func (w *worker) verified(ctx context.Context, target su.Release, revision int, plan su.Plan) bool {
	p, _, e := w.inspect(ctx)
	if e != nil || p.ClaimUID != plan.ClaimUID || p.DeploymentUID != plan.DeploymentUID || p.Revision != revision || p.Installed != target.Version {
		return false
	}
	pods, e := w.client.CoreV1().Pods(w.ns).List(ctx, meta.ListOptions{LabelSelector: "app.kubernetes.io/name=cluster-desk,app.kubernetes.io/instance=" + w.name, Limit: 3})
	if e != nil || len(pods.Items) != 1 || len(pods.Items[0].Spec.Containers) != 1 {
		return false
	}
	pod := pods.Items[0]
	for _, cs := range pod.Status.ContainerStatuses {
		if cs.Name == "cluster-desk" && cs.Ready && pod.DeletionTimestamp == nil && pod.Spec.Containers[0].Image == w.repo+"@"+target.Index {
			for _, id := range []string{target.Index, target.AMD64, target.ARM64} {
				if strings.HasSuffix(cs.ImageID, id) {
					return true
				}
			}
		}
	}
	return false
}
func (w *worker) confirm(ctx context.Context, r su.Record, target su.Release, delta int) bool {
	q := r.Request
	for end := time.Now().Add(60 * time.Second); time.Now().Before(end); {
		live, err := w.store.Read(ctx)
		if err == nil {
			if live.Request.ID != q.ID {
				return false
			}
			if live.Request.Running == target.Version && w.verified(ctx, target, q.Plan.Revision+delta, q.Plan) {
				return true
			}
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(3 * time.Second):
		}
	}
	return false
}
func (w *worker) preflight(ctx context.Context, r su.Record) (func() error, su.Release, su.Release, error) {
	var old, target su.Release
	q := r.Request
	if e := w.feed.Revalidate(ctx); e != nil {
		return nil, old, target, blocked
	}
	snap := w.feed.Snapshot()
	if snap.Stale || snap.Feed.Revision != q.FeedRevision || snap.Feed.Revision < r.Status.Floor {
		return nil, old, target, blocked
	}
	for _, rel := range snap.Feed.Releases {
		if rel.Version == q.Plan.Installed && !rel.Withdrawn {
			old = rel
		}
	}
	next := snap.Feed.Next(q.Plan.Installed)
	if old.Index == "" || next == nil || next.Protocol != su.Protocol || !next.Rollback || next.Version != q.Target || next.Chart != q.Chart || next.Index != q.Index {
		return nil, old, target, blocked
	}
	target = *next
	version, e := w.client.Discovery().ServerVersion()
	if e != nil {
		return nil, old, target, blocked
	}
	kv, e := semver.ParseTolerant(version.GitVersion)
	if e != nil || kv.LT(semver.MustParse(target.MinimumKubernetes)) {
		return nil, old, target, blocked
	}
	if _, e = w.feed.Chart(ctx, old); e != nil {
		return nil, old, target, blocked
	}
	b, e := w.feed.Chart(ctx, target)
	if e != nil {
		return nil, old, target, blocked
	}
	chart, e := loader.LoadArchive(bytes.NewReader(b))
	if e != nil || chart.Metadata.Name != "cluster-desk" || chart.Metadata.Version != q.Target || chart.Metadata.AppVersion != q.Target || len(chart.CRDObjects()) != 0 {
		return nil, old, target, blocked
	}
	p, rel, e := w.inspect(ctx)
	if e != nil || p != q.Plan || !w.verified(ctx, old, p.Revision, p) {
		return nil, old, target, blocked
	}
	// Helm may retain the in-memory release across a dry run. Each
	// render gets a private copy, including nested overrides.
	original, err := json.Marshal(rel.Config)
	if err != nil {
		return nil, old, target, blocked
	}
	image, ok := rel.Config["image"].(map[string]any)
	if !ok || image["repository"] != w.repo || image["digest"] != old.Index {
		return nil, old, target, blocked
	}
	run := func(dry bool) error {
		var values map[string]any
		if e := json.Unmarshal(original, &values); e != nil {
			return e
		}
		values["image"].(map[string]any)["digest"] = q.Index
		up := action.NewUpgrade(&w.helm)
		up.DisableHooks = true
		up.DryRun = dry
		up.Wait = true
		up.Timeout = 3 * time.Minute
		up.MaxHistory = 0
		up.PostRenderer = guard{w.name, w.ns, w.repo, old.Index, target.Index, rel.Manifest}
		result, err := up.RunWithContext(ctx, w.name, chart, values)
		if err != nil || result.Version != p.Revision+1 || len(result.Hooks) > 0 {
			return blocked
		}
		return nil
	}
	if e = run(true); e != nil {
		return nil, old, target, blocked
	}
	return func() error {
		live, _, err := w.inspect(ctx)
		if err != nil || live != q.Plan || !time.Now().Before(q.Expires) {
			return blocked
		}
		return run(false)
	}, old, target, nil
}

var backupFile = regexp.MustCompile(`^desk-[0-9]{8}T[0-9]{6}Z-[0-9a-f]{32}\.cdesk$`)

func (w *worker) tick(ctx context.Context) time.Duration {
	const idle = 15 * time.Second
	r, e := w.store.Read(ctx)
	if e != nil {
		return idle
	}
	q := r.Request
	if !r.Status.Active(q) {
		if time.Since(r.Status.Observed) < time.Minute {
			return idle
		}
		p, _, err := w.inspect(ctx)
		if err != nil {
			p = su.Plan{}
		}
		r.Status.Plan = p
		r.Status.Observed = time.Now()
		_ = w.store.Report(ctx, r)
		return idle
	}
	if r.Status.ID == q.ID && r.Status.Phase == "recovery" {
		return idle
	}
	report := func(phase string) bool {
		r.Status.ID = q.ID
		r.Status.Phase = phase
		if !r.Status.Active(q) {
			r.Status.Observed = time.Time{}
		}
		if w.store.Report(ctx, r) != nil {
			return false
		}
		current, err := w.store.Read(ctx)
		if err != nil || current.Request.ID != q.ID || current.Status.ID != q.ID || current.Status.Phase != phase {
			return false
		}
		r = current
		return true
	}
	// A restarted worker must never replay an uncertain Helm write.
	if r.Status.ID == q.ID && r.Status.Phase != "backup" {
		if w.feed.Revalidate(ctx) == nil {
			snap := w.feed.Snapshot()
			for _, v := range snap.Feed.Releases {
				if snap.Feed.Revision < r.Status.Floor || v.Withdrawn {
					continue
				}
				if v.Version == q.Target && v.Index == q.Index && w.confirm(ctx, r, v, 1) {
					report("complete")
					return idle
				}
				if v.Version == q.Plan.Installed && w.confirm(ctx, r, v, 2) {
					report("restored")
					return idle
				}
			}
		}
		report("recovery")
		return idle
	}
	if time.Now().After(q.Expires) || q.Expires.After(time.Now().Add(6*time.Minute)) || r.Status.Plan != q.Plan || q.Backup == "failed" {
		report("blocked")
		return idle
	}
	if r.Status.ID == q.ID && q.Backup == "" {
		return 4 * time.Second
	}
	run, old, next, err := w.preflight(ctx, r)
	if err != nil {
		report("blocked")
		return idle
	}
	r.Status.Floor = q.FeedRevision
	if r.Status.ID != q.ID {
		if q.Backup != "" {
			report("blocked")
			return idle
		}
		report("backup")
		return 4 * time.Second
	}
	if !backupFile.MatchString(q.Backup) || q.Running != "" {
		report("blocked")
		return idle
	}
	if !report("updating") {
		return idle
	}
	err = run()
	if !report("verifying") {
		return idle
	}
	if ctx.Err() != nil {
		return idle
	}
	if err == nil && w.confirm(ctx, r, next, 1) {
		report("complete")
		return idle
	}
	last, e := w.helm.Releases.Last(w.name)
	if e == nil && last.Version == q.Plan.Revision {
		report("blocked")
		return idle
	}
	if e != nil || last.Version != q.Plan.Revision+1 || last.Info == nil || last.Info.Status.IsPending() || last.Chart == nil || last.Chart.Metadata == nil || last.Chart.Metadata.AppVersion != q.Target || !next.Rollback {
		report("recovery")
		return idle
	}
	// Refuse rollback across an independent change to release history.
	prior, e := w.helm.Releases.Get(w.name, q.Plan.Revision)
	if e != nil || prior.Chart == nil || prior.Chart.Metadata == nil || prior.Chart.Metadata.AppVersion != old.Version {
		report("recovery")
		return idle
	}
	fence := guard{w.name, w.ns, w.repo, old.Index, next.Index, prior.Manifest}
	if _, e = fence.Run(bytes.NewBufferString(last.Manifest)); e != nil {
		report("recovery")
		return idle
	}
	if !report("rollback") {
		return idle
	}
	rollback := action.NewRollback(&w.helm)
	rollback.Version = q.Plan.Revision
	rollback.Wait = true
	rollback.Timeout = 3 * time.Minute
	rollback.DisableHooks = true
	rollback.MaxHistory = 0
	if rollback.Run(w.name) == nil && w.confirm(ctx, r, old, 2) {
		report("restored")
	} else {
		report("recovery")
	}
	return idle
}
