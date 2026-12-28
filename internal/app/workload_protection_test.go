package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"clusterdesk.local/clusterdesk/internal/state"
	"encoding/json"
	batch "k8s.io/api/batch/v1"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"testing"

	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
)

func protectionFixture() (*apps.Deployment, *core.PersistentVolumeClaim) {
	d := &apps.Deployment{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: "notes", UID: "notes-id", ResourceVersion: "7", Generation: 2}, Spec: apps.DeploymentSpec{
		Selector: &meta.LabelSelector{MatchLabels: map[string]string{"app": "notes"}},
		Template: core.PodTemplateSpec{ObjectMeta: meta.ObjectMeta{Labels: map[string]string{"app": "notes"}}, Spec: core.PodSpec{Containers: []core.Container{{Name: "web", Image: "example.test/notes@sha256:" + strings.Repeat("a", 64), VolumeMounts: []core.VolumeMount{{Name: "data", MountPath: "/data"}}, ReadinessProbe: &core.Probe{ProbeHandler: core.ProbeHandler{HTTPGet: &core.HTTPGetAction{Path: "/ready", Port: intstr.FromInt32(8080)}}}}}, Volumes: []core.Volume{{Name: "data", VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: "notes-data"}}}}}},
	}}
	c := &core.PersistentVolumeClaim{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: "notes-data", UID: "claim-id", ResourceVersion: "8"}, Spec: core.PersistentVolumeClaimSpec{StorageClassName: ptr.To("local-path"), VolumeName: "pvc-id", AccessModes: []core.PersistentVolumeAccessMode{core.ReadWriteOnce}, Resources: core.VolumeResourceRequirements{Requests: core.ResourceList{core.ResourceStorage: resource.MustParse("16Mi")}}}, Status: core.PersistentVolumeClaimStatus{Phase: core.ClaimBound}}
	return d, c
}

func TestProtectionCoverage(t *testing.T) {
	for _, tc := range []struct {
		name     string
		change   func(*apps.Deployment, *core.PersistentVolumeClaim)
		state    string
		eligible bool
	}{
		{"F13-A local-path", func(*apps.Deployment, *core.PersistentVolumeClaim) {}, "unprotected", true},
		{"F13-A CSI", func(_ *apps.Deployment, c *core.PersistentVolumeClaim) { c.Spec.StorageClassName = ptr.To("longhorn") }, "unprotected", true},
		{"F13-A raw block", func(_ *apps.Deployment, c *core.PersistentVolumeClaim) {
			c.Spec.VolumeMode = ptr.To(core.PersistentVolumeBlock)
		}, "partial", false},
		{"F13-A unreadable claim", func(_ *apps.Deployment, c *core.PersistentVolumeClaim) { c.UID = "" }, "unknown", false},
		{"F13-A multi claim", func(d *apps.Deployment, _ *core.PersistentVolumeClaim) {
			d.Spec.Template.Spec.Volumes = append(d.Spec.Template.Spec.Volumes, core.Volume{Name: "additional", VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: "second"}}})
		}, "partial", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, c := protectionFixture()
			tc.change(d, c)
			p, err := buildProtectionPlan(protectionInput{Deployment: d, Claims: map[string]*core.PersistentVolumeClaim{c.Name: c}})
			if err != nil || p.state() != tc.state || p.backupReady() != tc.eligible {
				t.Fatalf("plan=%+v error=%v, want state %s and eligibility %t", p, err, tc.state, tc.eligible)
			}
		})
	}
}

func TestProtectionResume(t *testing.T) {
	t.Setenv("CLUSTERDESK_WORKLOAD_PROTECTION", "true")
	d, c := protectionFixture()
	var job *batch.Job
	posts := 0
	var mu sync.Mutex
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		send := func(v any) { w.Header().Set("Content-Type", "application/json"); _ = json.NewEncoder(w).Encode(v) }
		path := r.URL.Path
		switch {
		case path == "/api/v1/namespaces/lab":
			send(map[string]any{"kind": "Namespace", "apiVersion": "v1", "metadata": map[string]string{"name": "lab", "uid": "lab-id", "resourceVersion": "1"}, "status": map[string]string{"phase": "Active"}})
		case path == "/apis/apps/v1/namespaces/lab/deployments/notes":
			send(d)
		case path == "/api/v1/namespaces/lab/persistentvolumeclaims/notes-data":
			send(c)
		case path == "/api/v1/namespaces/lab/services":
			send(&core.ServiceList{Items: []core.Service{}})
		case path == "/api/v1/namespaces/lab/secrets/desk-repo-default":
			if r.Header.Get("Accept") != "application/json;as=PartialObjectMetadata;g=meta.k8s.io;v=v1" {
				t.Error("repository read did not request metadata only")
			}
			send(meta.PartialObjectMetadata{TypeMeta: meta.TypeMeta{Kind: "PartialObjectMetadata", APIVersion: "meta.k8s.io/v1"}, ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: "desk-repo-default", UID: "repo-id", ResourceVersion: "1", Labels: map[string]string{repoLabel: "true"}, Annotations: map[string]string{"sentinel": "private-sentinel"}}})
		case path == "/api/v1/namespaces/lab/serviceaccounts/"+protectionReader:
			send(&core.ServiceAccount{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: protectionReader, UID: "service-id", ResourceVersion: "1"}})
		case strings.HasPrefix(path, "/apis/batch/v1/namespaces/lab/cronjobs/"):
			rolloutFixtureError(w, 404, "NotFound")
		case path == "/apis/batch/v1/namespaces/lab/jobs" && r.Method == "GET":
			send(&batch.JobList{Items: []batch.Job{}})
		case path == "/apis/batch/v1/namespaces/lab/jobs" && r.Method == "POST":
			var v batch.Job
			if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
				t.Error(err)
			}
			v.UID = "job-id"
			v.ResourceVersion = "2"
			v.ManagedFields = []meta.ManagedFieldsEntry{{Manager: protectionManager}}
			if r.URL.Query().Get("dryRun") == "All" {
				send(&v)
				return
			}
			posts++
			job = &v
			rolloutFixtureError(w, 502, "BadGateway")
		case strings.HasPrefix(path, "/apis/batch/v1/namespaces/lab/jobs/"):
			if job == nil {
				rolloutFixtureError(w, 404, "NotFound")
				return
			}
			send(job)
		case path == "/api/v1/namespaces/lab/pods":
			receipt := `{"snapshot":"` + strings.Repeat("a", 64) + `","tree":"` + strings.Repeat("b", 64) + `"}`
			send(&core.PodList{Items: []core.Pod{{ObjectMeta: meta.ObjectMeta{Namespace: "lab", Name: "worker", UID: "pod-id", ResourceVersion: "1", OwnerReferences: []meta.OwnerReference{{Kind: "Job", APIVersion: "batch/v1", Name: job.Name, UID: job.UID, Controller: ptr.To(true)}}}, Status: core.PodStatus{Phase: core.PodSucceeded, ContainerStatuses: []core.ContainerStatus{{Name: "protection", State: core.ContainerState{Terminated: &core.ContainerStateTerminated{Message: receipt}}}}}}}})
		default:
			t.Errorf("unexpected upstream request %s %s", r.Method, path)
			rolloutFixtureError(w, 404, "NotFound")
		}
	}))
	defer upstream.Close()
	path := filepath.Join(t.TempDir(), "protection.db")
	var db state.Store
	h := &configFixture{}
	defer func() { _ = db.Close() }()
	restart := func() {
		t.Helper()
		if db != nil {
			_ = db.Close()
		}
		var err error
		db, err = state.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		m, err := modules.New("")
		if err != nil {
			t.Fatal(err)
		}
		s := &Server{Mode: "cluster", Writes: true, Modules: m, Desk: &Desk{db: db, path: path}, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
		h.handler = s.Handler()
	}
	restart()
	api := protectionRoute
	get := api + "?name=notes&uid=notes-id"
	t.Run("F13-A partial and disabled", func(t *testing.T) {
		t.Setenv("CLUSTERDESK_WORKLOAD_PROTECTION", "false")
		data := configRequest[protectionReport](t, h, "GET", get, "owner", nil, 200)
		if data.State != "unprotected" || data.Writable || data.Policy.State != "none" {
			t.Fatalf("report = %+v", data)
		}
		configRequest[map[string]any](t, h, "POST", api+"/review", "owner", nil, 403)
		configRequest[map[string]any](t, h, "GET", api+"?name=notes&uid=replaced", "owner", nil, 409)
	})
	t.Run("F13-C resume after lost response and preserve receipt", func(t *testing.T) {
		id := strings.Repeat("c", 32)
		body := protectionRequest{Action: "backup", Name: "notes", UID: "notes-id", RequestID: id, Repository: "desk-repo-default"}
		review := configRequest[protectionReview](t, h, "POST", api+"/review", "owner", body, 200)
		apply := protectionConfirmation{RequestID: id, ReviewID: review.ReviewID, Confirm: review.Confirm}
		configRequest[map[string]any](t, h, "POST", api+"/apply", "other", apply, 404)
		configRequest[map[string]any](t, h, "POST", api+"/apply", "owner", apply, 502)
		restart()
		operation := configRequest[protectionItem](t, h, "POST", api+"/apply", "owner", apply, 200)
		if operation.State != "running" {
			t.Fatal(operation)
		}
		mu.Lock()
		job.Status.Conditions = []batch.JobCondition{{Type: batch.JobComplete, Status: core.ConditionTrue}}
		mu.Unlock()
		receipt := configRequest[protectionItem](t, h, "GET", api+"/operations/"+id, "owner", nil, 200)
		if receipt.State != "complete" || !snapshotID.MatchString(receipt.Snapshot) {
			t.Fatal(receipt)
		}
		mu.Lock()
		job = nil
		count := posts
		mu.Unlock()
		restart()
		data := configRequest[protectionReport](t, h, "GET", get, "owner", nil, 200)
		if count != 1 || data.LatestBackup == nil || data.LatestBackup.Snapshot != receipt.Snapshot {
			t.Fatalf("posts %d, report %+v", count, data)
		}
	})
	t.Run("F13-C explicit missed and suspended state", func(t *testing.T) {
		now := time.Date(2026, 12, 28, 4, 0, 0, 0, time.UTC)
		cron := &batch.CronJob{ObjectMeta: meta.ObjectMeta{CreationTimestamp: meta.NewTime(now.Add(-25 * time.Hour))}, Spec: batch.CronJobSpec{Schedule: "0 2 * * *"}}
		if got := protectionPolicyState(cron, now).State; got != "missed" {
			t.Fatal(got)
		}
		cron.Spec.Suspend = ptr.To(true)
		if got := protectionPolicyState(cron, now).State; got != "suspended" {
			t.Fatal(got)
		}
	})
}

func TestRestoreFreshTargets(t *testing.T) {
	d, c := protectionFixture()
	p, err := buildProtectionPlan(protectionInput{Deployment: d, NamespaceUID: "lab-id", Claims: map[string]*core.PersistentVolumeClaim{c.Name: c}})
	if err != nil || p.Manifest.Pod == nil {
		t.Fatalf("plan %+v, error %v", p, err)
	}
	rec := protectionRecord{Manifest: p.Manifest, Request: protectionRequest{RequestID: strings.Repeat("d", 32), DestinationName: "notes-drill", DestinationNamespace: "drill", StorageClass: "local-path"}}
	claim, app, policy := rec.destinationObjects()
	if claim.Namespace == c.Namespace || claim.Name == c.Name || claim.Spec.VolumeName != "" || claim.Spec.DataSource != nil || claim.Spec.DataSourceRef != nil || app.Spec.Template.Spec.Volumes[0].PersistentVolumeClaim.ClaimName != claim.Name ||
		*app.Spec.Template.Spec.AutomountServiceAccountToken || app.Spec.Template.Spec.HostNetwork || len(policy.Spec.PolicyTypes) != 2 || len(policy.Spec.Ingress)+len(policy.Spec.Egress) != 0 {
		t.Fatalf("invalid fresh-claim or private application profile: %v %v %v", claim, app, policy)
	}
	mutated := app.DeepCopy()
	mutated.Spec.Template.Spec.HostNetwork = true
	if protectionPrivateMatches(app, mutated) {
		t.Fatal("admitted host network was accepted")
	}
	d.Spec.Template.Spec.Containers[0].Env = []core.EnvVar{{Name: "TOKEN", Value: "private-sentinel"}}
	p, err = buildProtectionPlan(protectionInput{Deployment: d, Claims: map[string]*core.PersistentVolumeClaim{c.Name: c}})
	raw, _ := json.Marshal(p.Manifest)
	if err != nil || p.Manifest.Pod != nil || strings.Contains(string(raw), "private-sentinel") {
		t.Fatalf("credential handling = %s, error %v", raw, err)
	}
}
