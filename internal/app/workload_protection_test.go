package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"clusterdesk.local/clusterdesk/internal/state"
	"encoding/json"
	"fmt"
	"maps"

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
	netv1 "k8s.io/api/networking/v1"
	"k8s.io/apimachinery/pkg/types"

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
	var missingSource bool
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
		case path == "/apis/apps/v1/namespaces/lab/deployments":
			send(apps.DeploymentList{TypeMeta: meta.TypeMeta{Kind: "DeploymentList", APIVersion: "apps/v1"}, Items: []apps.Deployment{}})
		case path == "/apis/apps/v1/namespaces/lab/deployments/notes":
			if missingSource {
				rolloutFixtureError(w, 404, "NotFound")
				return
			}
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
	t.Run("F13-B archived recovery after source loss still requires the original actor, point, identity and a separate destination", func(t *testing.T) {
		mu.Lock()
		missingSource = true
		mu.Unlock()
		defer func() { mu.Lock(); missingSource = false; mu.Unlock() }()
		body := protectionRequest{Action: "verify", Name: "notes", UID: "notes-id", RequestID: strings.Repeat("8", 32), Point: strings.Repeat("c", 32), DestinationName: "private", DestinationNamespace: "lab"}
		directory := configRequest[protectionReport](t, h, "GET", api, "owner", nil, 200)
		if len(directory.Workloads) != 1 || directory.Workloads[0].UID != "notes-id" || directory.Workloads[0].State != "archived" {
			t.Fatalf("missing retained point %+v", directory.Workloads)
		}
		hidden := configRequest[protectionReport](t, h, "GET", api, "other", nil, 200)
		if len(hidden.Workloads) != 0 {
			t.Fatal("foreign archive exposed")
		}
		report := configRequest[protectionReport](t, h, "GET", get, "owner", nil, 200)
		if report.LatestBackup == nil || report.LatestBackup.ID != body.Point || report.State != "unknown" || len(report.BackupBlockers) == 0 {
			t.Fatal("unexpected recovery options")
		}
		configRequest[map[string]any](t, h, "GET", get, "other", nil, 404)
		// The valid archived point reaches destination validation even after source deletion.
		configRequest[map[string]any](t, h, "POST", api+"/review", "owner", body, 400)
		configRequest[map[string]any](t, h, "POST", api+"/review", "other", body, 404)
		body.UID = "replacement"
		configRequest[map[string]any](t, h, "POST", api+"/review", "owner", body, 404)
		body.UID = "notes-id"
		body.Action = "backup"
		configRequest[map[string]any](t, h, "POST", api+"/review", "owner", body, 404)
	})
	t.Run("F13-C reconcile an expired Job before a new backup", func(t *testing.T) {
		abandoned := protectionRequest{Action: "backup", Name: "notes", UID: "notes-id", RequestID: strings.Repeat("e", 32), Repository: "desk-repo-default"}
		review := configRequest[protectionReview](t, h, "POST", api+"/review", "owner", abandoned, 200)
		apply := protectionConfirmation{RequestID: abandoned.RequestID, ReviewID: review.ReviewID, Confirm: review.Confirm}
		configRequest[map[string]any](t, h, "POST", api+"/apply", "owner", apply, 502)
		mu.Lock()
		job = nil
		mu.Unlock()
		// The next operation reconciles the missed receipt without requiring a GET.
		fresh := abandoned
		fresh.RequestID = strings.Repeat("f", 32)
		review = configRequest[protectionReview](t, h, "POST", api+"/review", "owner", fresh, 200)
		apply = protectionConfirmation{RequestID: fresh.RequestID, ReviewID: review.ReviewID, Confirm: review.Confirm}
		configRequest[map[string]any](t, h, "POST", api+"/apply", "owner", apply, 502)
		receipt := configRequest[protectionItem](t, h, "GET", api+"/operations/"+abandoned.RequestID, "owner", nil, 200)
		if receipt.State != "failed" {
			t.Fatalf("expired Job remains nonterminal: %+v", receipt)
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
	mutated = app.DeepCopy()
	mutated.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet.Path = "/different"
	if protectionPrivateMatches(app, mutated) {
		t.Fatal("admitted probe replacement was accepted")
	}
	mutated = app.DeepCopy()
	mutated.Spec.Template.Spec.Volumes[0].PersistentVolumeClaim = nil
	mutated.Spec.Template.Spec.Volumes[0].EmptyDir = &core.EmptyDirVolumeSource{}
	if protectionPrivateMatches(app, mutated) {
		t.Fatal("admitted volume replacement was accepted")
	}
	d.Spec.Template.Spec.Containers[0].Env = []core.EnvVar{{Name: "TOKEN", Value: "private-sentinel"}}
	p, err = buildProtectionPlan(protectionInput{Deployment: d, Claims: map[string]*core.PersistentVolumeClaim{c.Name: c}})
	raw, _ := json.Marshal(p.Manifest)
	if err != nil || p.Manifest.Pod != nil || strings.Contains(string(raw), "private-sentinel") {
		t.Fatalf("credential handling = %s, error %v", raw, err)
	}
}

func TestRestoreFreshTargetsReadinessReceipt(t *testing.T) {
	d, c := protectionFixture()
	plan, err := buildProtectionPlan(protectionInput{Deployment: d, NamespaceUID: "lab-id", Claims: map[string]*core.PersistentVolumeClaim{c.Name: c}})
	if err != nil {
		t.Fatal(err)
	}
	stage := protectionRecord{Manifest: plan.Manifest, Scope: applicationScope{Namespace: "lab", NamespaceUID: "lab-id"}, Request: protectionRequest{RequestID: strings.Repeat("a", 32), Action: "verify", DestinationName: "notes-drill", DestinationNamespace: "drill", StorageClass: "local-path"}, DestinationUID: "drill-id", ReviewID: "bytes-review", ClaimUID: "fresh-claim", Bytes: protectionBytes{Snapshot: strings.Repeat("a", 64), Tree: strings.Repeat("b", 64)}}
	rec := stage
	rec.Request.Action, rec.Request.RequestID, rec.ReviewID, rec.RestoredClaimOwner = "restore", strings.Repeat("b", 32), "startup-review", stage.ReviewID
	rec.State = "running"
	claim, _, _ := stage.destinationObjects()
	_, application, policy := rec.destinationObjects()
	admit := func(v meta.Object, uid types.UID) {
		v.SetUID(uid)
		v.SetResourceVersion("1")
		v.SetManagedFields([]meta.ManagedFieldsEntry{{Manager: protectionManager}})
	}
	admit(claim, "fresh-claim")
	admit(application, "private-deployment")
	admit(policy, "deny-policy")
	claim.Status.Phase, claim.Spec.VolumeName = core.ClaimBound, "fresh-volume"
	application.Generation = 1
	ready := apps.DeploymentStatus{ObservedGeneration: 1, Replicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1, AvailableReplicas: 1}
	hashLabels := maps.Clone(application.Spec.Template.Labels)
	hashLabels[apps.DefaultDeploymentUniqueLabelKey] = "98c794575"
	rs := &apps.ReplicaSet{
		ObjectMeta: meta.ObjectMeta{Namespace: "drill", Name: "notes-drill-98c794575", UID: "rehearsal-set", ResourceVersion: "2", OwnerReferences: []meta.OwnerReference{*meta.NewControllerRef(application, apps.SchemeGroupVersion.WithKind("Deployment"))}},
		Spec:       apps.ReplicaSetSpec{Replicas: ptr.To(int32(1)), Selector: &meta.LabelSelector{MatchLabels: hashLabels}, Template: *application.Spec.Template.DeepCopy()},
	}
	rs.Spec.Template.Labels = maps.Clone(hashLabels)
	pod := &core.Pod{
		ObjectMeta: meta.ObjectMeta{Namespace: "drill", Name: "notes-drill-98c794575-c29jg", UID: "rehearsal-pod", ResourceVersion: "4", Labels: hashLabels, OwnerReferences: []meta.OwnerReference{*meta.NewControllerRef(rs, apps.SchemeGroupVersion.WithKind("ReplicaSet"))}},
		Spec:       *application.Spec.Template.Spec.DeepCopy(),
		Status: core.PodStatus{Phase: core.PodRunning, Conditions: []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}},
			ContainerStatuses: []core.ContainerStatus{{Name: application.Spec.Template.Spec.Containers[0].Name, Ready: true, State: core.ContainerState{Running: &core.ContainerStateRunning{}}}}},
	}
	pod.Spec.NodeName = "worker"
	pod.Spec.ServiceAccountName = "default"
	pod.Spec.Containers[0].ReadinessProbe.SuccessThreshold = 1
	pod.Spec.Containers[0].ReadinessProbe.FailureThreshold = 3
	for _, tc := range []struct {
		name        string
		status      apps.DeploymentStatus
		state       string
		alter       func(*core.Pod, *apps.ReplicaSet)
		denyPodList bool
		hashService bool
		hashPolicy  bool
	}{
		{name: "F13-B bytes with application still pending", status: apps.DeploymentStatus{ObservedGeneration: 1, Replicas: 1, UpdatedReplicas: 1}, state: "running"},
		{name: "F13-B valid bytes with failed startup", status: apps.DeploymentStatus{ObservedGeneration: 1, Conditions: []apps.DeploymentCondition{{Type: apps.DeploymentProgressing, Status: core.ConditionFalse, Reason: "ProgressDeadlineExceeded"}}}, state: "failed"},
		{name: "F13-B independent HTTP readiness", status: ready, state: "complete"},
		{name: "F13-B Pod admission removed readiness probe", status: ready, state: "failed", alter: func(p *core.Pod, _ *apps.ReplicaSet) { p.Spec.Containers[0].ReadinessProbe = nil }},
		{name: "F13-B Pod admission changed readiness path", status: ready, state: "failed", alter: func(p *core.Pod, _ *apps.ReplicaSet) { p.Spec.Containers[0].ReadinessProbe.HTTPGet.Path = "/wrong" }},
		{name: "F13-B live Pod reports unready", status: ready, state: "running", alter: func(p *core.Pod, _ *apps.ReplicaSet) { p.Status.Conditions[0].Status = core.ConditionFalse }},
		{name: "F13-B selected Pod points to a replaced ReplicaSet", status: ready, state: "failed", alter: func(_ *core.Pod, r *apps.ReplicaSet) { r.UID = "replacement" }},
		{name: "F13-B selected ReplicaSet points to a replaced Deployment", status: ready, state: "failed", alter: func(_ *core.Pod, r *apps.ReplicaSet) { r.OwnerReferences[0].UID = "replacement" }},
		{name: "F13-B Pod admission added labels", status: ready, state: "failed", alter: func(p *core.Pod, _ *apps.ReplicaSet) { p.Labels["allow-external"] = "yes" }},
		{name: "F13-B ReplicaSet selector replaced", status: ready, state: "failed", alter: func(_ *core.Pod, r *apps.ReplicaSet) { delete(r.Spec.Selector.MatchLabels, protectionRehearsal) }},
		{name: "F13-B Pod admission added another volume", status: ready, state: "failed", alter: func(p *core.Pod, _ *apps.ReplicaSet) {
			p.Spec.Volumes = append(p.Spec.Volumes, core.Volume{Name: "injected", VolumeSource: core.VolumeSource{EmptyDir: &core.EmptyDirVolumeSource{}}})
		}},
		{name: "F13-B Service selects the controller-injected Pod hash", status: ready, state: "running", hashService: true},
		{name: "F13-B allow policy selects the controller-injected Pod hash", status: ready, state: "running", hashPolicy: true},
		{name: "F13-B Pod list denied", status: ready, state: "running", denyPodList: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := application.DeepCopy()
			app.Status = tc.status
			observedPod, observedSet := pod.DeepCopy(), rs.DeepCopy()
			if tc.alter != nil {
				tc.alter(observedPod, observedSet)
			}
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				var data any
				switch r.URL.Path {
				case "/api/v1/namespaces/drill":
					data = &core.Namespace{ObjectMeta: meta.ObjectMeta{Name: "drill", UID: "drill-id", Labels: map[string]string{protectionRehearsal: "true"}}}
				case "/apis/apps/v1/namespaces/drill/deployments/notes-drill":
					data = app
				case "/api/v1/namespaces/drill/persistentvolumeclaims/notes-drill-data":
					data = claim
				case "/apis/networking.k8s.io/v1/namespaces/drill/networkpolicies":
					policies := []netv1.NetworkPolicy{*policy}
					if tc.hashPolicy {
						policies = append(policies, netv1.NetworkPolicy{Spec: netv1.NetworkPolicySpec{PodSelector: meta.LabelSelector{MatchLabels: map[string]string{apps.DefaultDeploymentUniqueLabelKey: hashLabels[apps.DefaultDeploymentUniqueLabelKey]}}, Egress: []netv1.NetworkPolicyEgressRule{{}}}})
					}
					data = &netv1.NetworkPolicyList{Items: policies}
				case "/api/v1/namespaces/drill/services":
					services := []core.Service{}
					if tc.hashService {
						services = append(services, core.Service{Spec: core.ServiceSpec{Selector: map[string]string{apps.DefaultDeploymentUniqueLabelKey: hashLabels[apps.DefaultDeploymentUniqueLabelKey]}}})
					}
					data = &core.ServiceList{Items: services}
				case "/apis/networking.k8s.io/v1/namespaces/drill/networkpolicies/notes-drill":
					data = policy
				case "/api/v1/namespaces/drill/pods":
					if tc.denyPodList {
						rolloutFixtureError(w, 403, "Forbidden")
						return
					}
					if r.URL.Query().Get("labelSelector") != protectionRehearsal+"="+rec.Request.RequestID || r.URL.Query().Get("limit") != "2" {
						t.Errorf("unsafe Pod query %v", r.URL.Query())
					}
					data = &core.PodList{Items: []core.Pod{*observedPod}}
				case "/apis/apps/v1/namespaces/drill/replicasets/notes-drill-98c794575":
					data = observedSet

				default:
					t.Errorf("unexpected observation %s", r.URL.Path)
					rolloutFixtureError(w, 404, "NotFound")
					return
				}
				_ = json.NewEncoder(w).Encode(data)
			}))
			defer upstream.Close()
			attempt := rec
			attempt.observeProtection(t.Context(), kube.NewClients(upstream.URL, upstream.Client()))
			if attempt.State != tc.state || attempt.Bytes != stage.Bytes || (attempt.RehearsalPodUID == string(pod.UID)) != (tc.state == "complete") {
				t.Fatalf("unexpected receipt %s (%s)", attempt.State, attempt.Detail)
			}
		})
	}
}

func TestProtectionRetention(t *testing.T) {
	db, err := state.Open("")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := protectionNow()
	scope := applicationScope{Cluster: "cluster", Namespace: "lab", NamespaceUID: "live-ns", Actor: "operator"}
	deployment := protectionRef{Name: "notes", UID: "live-deployment"}
	makePoint := func(i int, action string, when time.Time) protectionRecord {
		return protectionRecord{Scope: scope, Manifest: protectionManifest{Workload: deployment, Claim: &protectionClaim{UID: "live-claim"}},
			Request: protectionRequest{RequestID: fmt.Sprintf("%032x", i), Action: action}, State: "complete", Created: when, Finished: when,
			Bytes: protectionBytes{Snapshot: strings.Repeat("a", 64), Tree: strings.Repeat("b", 64)}}
	}
	seed := func(rec protectionRecord) error {
		return db.Update(func(tx state.Tx) error {
			return putRecord(tx, state.Meta, protectionRecordKey(rec.Scope, rec.Request.RequestID), rec)
		})
	}
	origin := makePoint(1, "backup", now.Add(-5*time.Hour))
	bytes := makePoint(2, "verify", now.Add(-4*time.Hour))
	bytes.PointID = origin.Request.RequestID
	app := makePoint(3, "restore", now.Add(-3*time.Hour))
	app.PointID = bytes.Request.RequestID
	schedule := makePoint(4, "schedule", now.Add(-7*24*time.Hour))
	latest := makePoint(5, "scheduled-backup", now.Add(-time.Hour))
	for _, p := range []protectionRecord{origin, bytes, app, schedule, latest} {
		if err := seed(p); err != nil {
			t.Fatal(err)
		}
	}
	for i := 6; i <= protectionLimit; i++ {
		p := makePoint(i, "scheduled-backup", now.Add(time.Duration(i-2*protectionLimit)*time.Hour))
		if err := seed(p); err != nil {
			t.Fatal(err)
		}
	}
	suspend := makePoint(protectionLimit+1, "suspend", now)
	suspend.State = "review"
	suspend.Expires = now.Add(time.Minute)
	if err := protectionSave(db, suspend, true); err != nil {
		t.Fatal(err)
	}
	followup := makePoint(protectionLimit+2, "verify", now)
	followup.State = "review"
	followup.PointID = latest.Request.RequestID
	followup.Expires = now.Add(time.Minute)
	if err := protectionSave(db, followup, true); err != nil {
		t.Fatal(err)
	}
	rows, err := protectionRecords(db, scope, deployment.UID)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) >= protectionLimit {
		t.Fatalf("journal exceeded limit with %d terminal records", len(rows))
	}
	for _, p := range []protectionRecord{origin, bytes, app, schedule, latest} {
		if _, err := protectionLoad(db, scope, p.Request.RequestID, true); err != nil {
			t.Fatalf("dropped required %s: %v", p.Request.Action, err)
		}
	}
}

func TestProtectionVerifiedFreshness(t *testing.T) {
	db, err := state.Open("")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s := &Server{Desk: &Desk{db: db}, Cluster: &kube.Connection{Base: "cluster"}}
	now := protectionNow()
	for _, tc := range []struct {
		name         string
		point, ready time.Duration
		generation   int64
		eligible     bool
	}{
		{"current revision and recent backup", -time.Hour, -time.Minute, 8, true},
		{"old backup with recent readiness", -8 * 24 * time.Hour, -time.Minute, 8, false},
		{"recent backup of an older rollout", -time.Hour, -time.Minute, 7, false},
		{"rehearsal too old", -8 * 24 * time.Hour, -8 * 24 * time.Hour, 8, false},
		{"legacy receipt without live Pod proof", -time.Hour, -time.Minute, 8, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := protectionRecord{Scope: applicationScope{Cluster: "cluster", Namespace: "lab", NamespaceUID: "ns"}, Request: protectionRequest{Action: "restore", RequestID: strings.Repeat("a", 32)}, State: "complete", RehearsalPodUID: "rehearsal-pod", Manifest: protectionManifest{Workload: protectionRef{UID: "deployment"}, Claim: &protectionClaim{UID: "claim"}},
				SourceGeneration: tc.generation, PointAt: now.Add(tc.point), Finished: now.Add(tc.ready), Bytes: protectionBytes{Snapshot: strings.Repeat("a", 64), Tree: strings.Repeat("b", 64)}}
			if tc.name == "legacy receipt without live Pod proof" {
				rec.RehearsalPodUID = ""
			}
			if err := protectionSave(db, rec, false); err != nil {
				t.Fatal(err)
			}
			decision := s.protectionFor("ns", "deployment", 8, 2)
			if got := decision.verified(t.Context(), "claim"); got != tc.eligible {
				t.Fatalf("verified = %t, want %t", got, tc.eligible)
			}
			if decision.verified(t.Context(), "other") {
				t.Fatal("unrelated claim accepted")
			}
		})
	}
}
