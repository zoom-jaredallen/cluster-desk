package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	apps "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	m "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func helmAccessMeta() m.ObjectMeta {
	return m.ObjectMeta{
		Name: "media", Namespace: "lab", UID: "u", ResourceVersion: "1",
		Labels: map[string]string{serviceManager: "Helm", "helm.sh/chart": "media-1"},
		Annotations: map[string]string{
			"meta.helm.sh/release-name":      "media",
			"meta.helm.sh/release-namespace": "lab",
		},
		ManagedFields: []m.ManagedFieldsEntry{{Manager: "helm"}},
	}
}

func TestHelmAccessMetadata(t *testing.T) {
	w := helmAccessMeta()
	if !externallyManaged(w) {
		t.Fatal("generic management must remain blocked")
	}
	if !applicationHelmOwner(w, "media") {
		t.Fatal("the verified Helm backend should be eligible for a separate Service")
	}
	for _, change := range []func(*m.ObjectMeta){
		func(w *m.ObjectMeta) { w.Annotations["meta.helm.sh/release-name"] = "other" },
		func(w *m.ObjectMeta) { w.Annotations["meta.helm.sh/release-namespace"] = "other" },
		func(w *m.ObjectMeta) { w.Labels["clusterdesk.local/protected"] = "" },
		func(w *m.ObjectMeta) { w.Annotations["argocd.argoproj.io/tracking-id"] = "x" },
		func(w *m.ObjectMeta) { w.Labels["helm.toolkit.fluxcd.io/name"] = "x" },
		func(w *m.ObjectMeta) { w.Annotations["helm.sh/hook"] = "pre-install" },
		func(w *m.ObjectMeta) { w.Labels["app.kubernetes.io/managed-by"] = "unknown" },
		func(w *m.ObjectMeta) { w.ManagedFields[0].Manager = "helm-controller" },
		func(w *m.ObjectMeta) { w.OwnerReferences = []m.OwnerReference{{Name: "other"}} },
		func(w *m.ObjectMeta) { now := m.Now(); w.DeletionTimestamp = &now },
	} {
		dirty := helmAccessMeta()
		change(&dirty)
		if applicationHelmOwner(dirty, "media") {
			t.Errorf("accepted conflicting source %+v", dirty)
		}
	}
	if !externallyManaged(w) || w.Labels["app.kubernetes.io/managed-by"] != "Helm" {
		t.Fatal("source metadata mutated")
	}
}

func TestApplicationAccessLifecycle(t *testing.T) {
	const ns = "lab"
	const core = "/api/v1/namespaces/lab/"
	const workloads = "/apis/apps/v1/namespaces/lab/"
	const chart = "/apis/helm.cattle.io/v1/namespaces/lab/"
	const path = core + "load-balancers"
	controller := true
	match := map[string]string{"app": "media"}
	owner := func(kind, name, uid string) []m.OwnerReference {
		return []m.OwnerReference{{APIVersion: "apps/v1", Kind: kind, Name: name, UID: types.UID(uid), Controller: &controller}}
	}
	meta := func(name, uid string) m.ObjectMeta {
		return m.ObjectMeta{Name: name, Namespace: ns, UID: types.UID(uid), ResourceVersion: "2"}
	}
	d := apps.Deployment{ObjectMeta: helmAccessMeta(), Status: apps.DeploymentStatus{Replicas: 1, UpdatedReplicas: 1, AvailableReplicas: 1}}
	d.Spec.Selector = &m.LabelSelector{MatchLabels: match}
	d.Spec.Template.Labels = match
	d.Spec.Template.Spec = v1.PodSpec{ServiceAccountName: "media", Containers: []v1.Container{{Name: "web", Image: "media"}}}
	rs := apps.ReplicaSet{ObjectMeta: meta("rs", "rs")}
	rs.OwnerReferences = owner("Deployment", "media", "u")
	rs.Spec.Template = d.Spec.Template
	pod := v1.Pod{ObjectMeta: meta("web", "pod"), Spec: d.Spec.Template.Spec}
	pod.Labels = map[string]string{"app": "media", "injected": "yes"}
	pod.OwnerReferences = owner("ReplicaSet", "rs", "rs")
	private := v1.Service{ObjectMeta: helmAccessMeta(), Spec: v1.ServiceSpec{Selector: match, Type: "ClusterIP", Ports: []v1.ServicePort{{Protocol: "TCP", Port: 80, TargetPort: intstr.FromInt(8096)}}}}
	private.UID = "svc"
	ep := discovery.EndpointSlice{ObjectMeta: meta("slice", "ep"), Endpoints: []discovery.Endpoint{{Addresses: []string{"10.0.0.1"}, Conditions: discovery.EndpointConditions{Ready: &controller}, TargetRef: &v1.ObjectReference{Kind: "Pod", Namespace: ns, UID: "pod", Name: "web"}}}}
	ep.OwnerReferences = owner("Service", "media", "svc")
	ep.OwnerReferences[0].APIVersion = "v1"
	admin := principal{actor: "owner", role: "administrator"}
	scope := applicationScope{"cluster", ns, "ns", admin.actor, "managed"}
	rec := newApplicationRecord(scope, client.ApplicationConfirmation{Intent: client.ApplicationIntent{Name: "media"}, IdempotencyKey: deskID()})
	rec.Operation.State, rec.Operation.UID = "endpointsReady", "release"
	rec.HTTPPort = 80
	rec.SpecDigest = a.Digest(map[string]any{"chart": "media"})
	rec.Objects = []string{"Deployment/media", "Service/media"}
	rec.Fingerprints = map[string]string{"Deployment/media": workloadFingerprint(d.Spec.Template, d.Spec.Selector, nil), "Service/media": serviceFingerprint(&private)}
	rec.UIDs = map[string]string{"Deployment/media": "u", "Service/media": "svc"}
	var created v1.Service
	var writes, deletes, policyReads int
	var replaceDuringAdmission bool
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		out := json.NewEncoder(w)
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/namespaces/lab":
			out.Encode(v1.Namespace{ObjectMeta: meta("lab", "ns"), Status: v1.NamespaceStatus{Phase: "Active"}})
		case "GET " + chart + "helmcharts/media":
			fmt.Fprintf(w, `{"kind":"HelmChart","apiVersion":"helm.cattle.io/v1","metadata":{"name":"media","namespace":"lab","uid":"release","annotations":{"marketplace.clusterdesk.local/operation":%q}},"spec":{"chart":"media"}}`, rec.Operation.Id)
		case "GET " + chart + "helmchartconfigs/media":
			w.WriteHeader(404)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","reason":"NotFound","code":404}`)
		case "GET " + workloads + "deployments":
			out.Encode(apps.DeploymentList{Items: []apps.Deployment{d}})
		case "GET " + workloads + "deployments/media":
			out.Encode(d)
		case "GET " + workloads + "replicasets":
			out.Encode(apps.ReplicaSetList{Items: []apps.ReplicaSet{rs}})
		case "GET " + workloads + "replicasets/rs":
			out.Encode(rs)
		case "GET " + core + "pods":
			out.Encode(v1.PodList{Items: []v1.Pod{pod}})
		case "GET " + core + "pods/web":
			out.Encode(pod)
		case "GET " + core + "services/media":
			out.Encode(private)
		case "GET " + core + "services/media-access":
			out.Encode(created)
		case "GET /apis/networking.k8s.io/v1/namespaces/lab/networkpolicies":
			policyReads++
			fmt.Fprint(w, `{"items":[{"metadata":{"namespace":"lab","name":"private"},"spec":{"podSelector":{"matchLabels":{"injected":"yes"}}}}]}`)
		case "GET /apis/discovery.k8s.io/v1/namespaces/lab/endpointslices":
			out.Encode(discovery.EndpointSliceList{Items: []discovery.EndpointSlice{ep}})
		case "POST " + core + "services":
			var v v1.Service
			if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
				t.Error(err)
			}
			if v.Name != "media-access" || v.Labels[serviceManager] != "cluster-desk" || v.Labels[accessRelease] != "media" ||
				len(v.OwnerReferences) != 1 || v.OwnerReferences[0].UID != "u" || v.OwnerReferences[0].Controller != nil ||
				len(v.Spec.Ports) != 1 || v.Spec.Ports[0].TargetPort.IntVal != 8096 {
				t.Error("incorrect independent service")
			}
			v.UID, v.ResourceVersion = "access", "3"
			if r.URL.Query().Get("dryRun") == "All" {
				if replaceDuringAdmission {
					private.UID = "replacement"
				}
			} else {
				writes++
				created = v
			}
			out.Encode(v)
		case "DELETE " + core + "services/media-access":
			var opts m.DeleteOptions
			if json.NewDecoder(r.Body).Decode(&opts) != nil || opts.Preconditions == nil || *opts.Preconditions.UID != "access" {
				t.Error("unsafe withdrawal")
			}
			if len(opts.DryRun) == 0 {
				deletes++
			}
			fmt.Fprint(w, `{"kind":"Status","status":"Success"}`)
		default:
			if r.Method != "GET" {
				t.Errorf("unexpected mutation %s %s", r.Method, r.URL.Path)
			}
			fmt.Fprint(w, `{"items":[]}`)
		}
	}))
	defer up.Close()
	desk, activity, err := OpenDesk(filepath.Join(t.TempDir(), "test"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	if _, won, err := acceptApplication(activity.db, rec); err != nil || !won {
		t.Fatal(err)
	}
	registry, err := modules.New("")
	if err != nil {
		t.Fatal(err)
	}
	s := Server{
		Mode: "managed", Managed: &Managed{namespaces: []string{ns}}, Writes: true,
		Modules: registry, ClusterName: "cluster", Desk: desk, Activity: activity,
		Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport},
	}
	t.Run("policy checks are scoped, opt-in and never journaled", func(t *testing.T) {
		read := func(who principal, query string) (client.ApplicationOperation, error) {
			req := httptest.NewRequest("GET", core+"management/app-installs/operations/"+rec.Operation.Id+query, nil)
			req = req.WithContext(context.WithValue(req.Context(), principalKey{}, who))
			req.SetPathValue("ns", ns)
			req.SetPathValue("id", rec.Operation.Id)
			w := httptest.NewRecorder()
			var got client.ApplicationOperation
			if err := (&installationEngine{server: &s}).read(w, req, up.Client()); err != nil {
				return got, err
			}
			return got, json.Unmarshal(w.Body.Bytes(), &got)
		}
		const check = "?checkNetworkPolicy=true"
		for _, who := range []principal{{actor: admin.actor, role: "operator"}, {actor: "another", role: admin.role}} {
			if _, err := read(who, check); err == nil || policyReads != 0 {
				t.Fatal("policy read across scope", err)
			}
		}
		op, err := read(admin, check)
		if err != nil || op.WebBackend == nil || op.WebBackend.NetworkPolicy != "noMatchingRule" || op.WebBackend.PolicyExample != "private" || policyReads != 1 {
			t.Fatal("expected policy matching actual pod", err, op.WebBackend)
		}
		op, err = read(admin, "")
		if err != nil || op.WebBackend == nil || op.WebBackend.NetworkPolicy != "" || policyReads != 1 {
			t.Fatal("unexpected default lookup", err)
		}
		rows, err := readApplications(activity.db, scope, "", rec.Operation.Id)
		if err != nil || len(rows) != 1 || rows[0].Operation.WebBackend != nil {
			t.Fatal("policy leaked into journal", err)
		}
	})
	caller := admin
	call := func(method string, in client.LBChange, code int) client.LBReview {
		t.Helper()
		data, _ := json.Marshal(in)
		r := httptest.NewRequest(method, path, bytes.NewReader(data))
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, caller))
		r.SetPathValue("ns", ns)
		if method != "POST" {
			r.SetPathValue("name", in.Name)
		}
		w := httptest.NewRecorder()
		err := s.lbChange(w, r, up.Client())
		if code != 200 {
			var ke *kube.Error
			if !errors.As(err, &ke) || ke.Code != code {
				t.Fatalf("want %d, got %v", code, err)
			}
			return client.LBReview{}
		}
		if err != nil {
			t.Fatal(err)
		}
		var out client.LBReview
		if err = json.Unmarshal(w.Body.Bytes(), &out); err != nil || out.Token == "" {
			t.Fatal("missing review", err)
		}
		return out
	}
	change := client.LBChange{
		ApplicationId: rec.Operation.Id, ServiceUID: "svc",
		Name: "media-access", Type: "NodePort",
		Target: &client.LBTarget{Kind: "Deployment", Name: "media", UID: "u", Version: "1"},
		Ports:  []client.LBPort{{Name: "http", Protocol: "TCP", Port: 80, Target: "8096"}},
	}
	caller = principal{actor: admin.actor, role: "operator"}
	call("POST", change, 403)
	caller = principal{actor: "other", role: admin.role}
	call("POST", change, 409)
	caller = admin
	s.Managed.namespaces = []string{"other"}
	call("POST", change, 403)
	s.Managed.namespaces = []string{ns}
	s.Writes = false
	call("POST", change, 403)
	s.Writes = true
	for _, mutate := range []func(*client.LBChange){
		func(c *client.LBChange) { c.ApplicationId = ""; c.ServiceUID = "" },
		func(c *client.LBChange) { c.ApplicationId = strings.Repeat("e", 32) },
		func(c *client.LBChange) { c.ServiceUID = "replacement" },
		func(c *client.LBChange) { c.Target.Version = "old" },
		func(c *client.LBChange) { c.Target.UID = "replaced" },
		func(c *client.LBChange) { c.Name = "media" },
		func(c *client.LBChange) { c.Type = "ClusterIP" },
		func(c *client.LBChange) { c.Ports[0].Target = "22" },
		func(c *client.LBChange) { c.Ports[0].Protocol = "UDP" },
		func(c *client.LBChange) { c.Ports[0].Port = 8081 },
		func(c *client.LBChange) { c.Ports = append(c.Ports, c.Ports[0]) },
	} {
		bad := change
		target := *change.Target
		bad.Target = &target
		bad.Ports = slices.Clone(change.Ports)
		mutate(&bad)
		call("POST", bad, 409)
	}
	call("DELETE", client.LBChange{Name: "media", UID: "svc", Version: "1"}, 409)
	confirm := func(method string, in client.LBChange) client.LBChange {
		t.Helper()
		review := call(method, in, 200)
		in.Token, in.Expires, in.ConfirmName = review.Token, &review.Expires, in.Name
		return in
	}
	tampered := confirm("POST", change)
	tampered.Type = "LoadBalancer"
	call("POST", tampered, 409)
	stale := confirm("POST", change)
	replaceDuringAdmission = true
	call("POST", stale, 409)
	private.UID = "svc"
	replaceDuringAdmission = false
	if writes != 0 {
		t.Fatal("stale backend was published")
	}
	for _, kind := range []string{"NodePort", "LoadBalancer"} {
		change.Type = kind
		if kind == "LoadBalancer" {
			// A host port can be occupied by the ingress controller on K3s.
			change.Ports[0].Port = 18080
			swapped := confirm("POST", change)
			swapped.Ports = slices.Clone(change.Ports)
			swapped.Ports[0].Port++
			call("POST", swapped, 409)
			swapped.Ports[0].Target = "22"
			swapped.Token, swapped.Expires, swapped.ConfirmName = "", nil, ""
			call("POST", swapped, 409)
		}
		call("POST", confirm("POST", change), 200)
		if created.Spec.Ports[0].Port != int32(change.Ports[0].Port) || created.Spec.Ports[0].TargetPort.IntVal != 8096 {
			t.Fatal("unexpected listener or backend port")
		}
		if string(created.Spec.Type) != kind {
			t.Fatal("wrong Service type")
		}
		edit := client.LBChange{Name: "media-access", UID: "access", Version: "3"}
		call("PATCH", edit, 409)
		call("DELETE", confirm("DELETE", edit), 200)
	}
	if writes != 2 || deletes != 2 {
		t.Fatal("unexpected write count", writes, deletes)
	}
}
