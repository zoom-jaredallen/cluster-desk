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
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	apps "k8s.io/api/apps/v1"
	v1 "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	netv1 "k8s.io/api/networking/v1"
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
	for _, n := range []int{1, 100} {
		t.Run(fmt.Sprintf("%d_workloads", n), func(t *testing.T) { exerciseApplicationAccess(t, n, false) })
	}
	t.Run("two_replicas", func(t *testing.T) { exerciseApplicationAccess(t, 1, true) })
}

func exerciseApplicationAccess(t *testing.T, numDeployments int, twoReplicas bool) {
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
	pods := []v1.Pod{pod}
	var extraReads int32
	if twoReplicas {
		n := int32(2)
		d.Spec.Replicas = &n
		d.Status = apps.DeploymentStatus{Replicas: n, UpdatedReplicas: n, AvailableReplicas: n}
		pods[0].Status.PodIPs = []v1.PodIP{{IP: "10.0.0.1"}}
		second := pod.DeepCopy()
		second.Name, second.UID = "web2", "pod2"
		second.Status.PodIPs = []v1.PodIP{{IP: "10.0.0.2"}}
		pods = append(pods, *second)
		backend := ep.Endpoints[0].DeepCopy()
		backend.Addresses = []string{"10.0.0.2"}
		backend.TargetRef.Name, backend.TargetRef.UID = second.Name, second.UID
		ep.Endpoints = append(ep.Endpoints, *backend)
		extraReads = 1
	}
	admin := principal{actor: "owner", role: "administrator"}
	scope := applicationScope{"cluster", ns, "ns", admin.actor, "managed"}
	rec := newApplicationRecord(scope, client.ApplicationConfirmation{Intent: client.ApplicationIntent{Name: "media"}, IdempotencyKey: deskID()})
	rec.Operation.State, rec.Operation.UID = "endpointsReady", "release"
	rec.HTTPPort = 80
	rec.SpecDigest = a.Digest(map[string]any{"chart": "media"})
	rec.Objects = []string{"Deployment/media", "Service/media"}
	rec.Fingerprints = map[string]string{"Deployment/media": workloadFingerprint(d.Spec.Template, d.Spec.Selector, d.Spec.Replicas), "Service/media": serviceFingerprint(&private)}
	rec.UIDs = map[string]string{"Deployment/media": "u", "Service/media": "svc"}
	deployments := []apps.Deployment{d}
	for i := 1; i < numDeployments; i++ {
		name := fmt.Sprintf("other-%d", i)
		unrelated := apps.Deployment{ObjectMeta: meta(name, name)}
		unrelated.Spec.Template.Labels = map[string]string{"app": name}
		deployments = append(deployments, unrelated)
	}
	var reads, repeatedOwners atomic.Int32
	checkReads := func(stage string, want int32) {
		t.Helper()
		n, dup := reads.Load(), repeatedOwners.Load()
		t.Logf("%s: %d reads, %d repeated owner GETs", stage, n, dup)
		if n != want || dup != 0 {
			t.Errorf("%s: want %d reads without repeated owner GETs", stage, want)
		}
	}
	var created v1.Service
	var writes, deletes, policyReads int
	var replaceDuringAdmission, partialOwners bool
	const np = "/apis/networking.k8s.io/v1/namespaces/lab/networkpolicies"
	base := netv1.NetworkPolicy{ObjectMeta: meta("private", "base"), Spec: netv1.NetworkPolicySpec{PodSelector: m.LabelSelector{MatchLabels: map[string]string{"injected": "yes"}}}}
	var rule netv1.NetworkPolicy
	var mutate, deny, drift bool
	var policyWrites, policyDeletes, dry int
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "GET" {
			reads.Add(1)
		}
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
			out.Encode(apps.DeploymentList{Items: deployments})
		case "GET " + workloads + "deployments/media":
			out.Encode(d)
		case "GET " + workloads + "replicasets":
			list := apps.ReplicaSetList{Items: []apps.ReplicaSet{rs}}
			if partialOwners {
				list.Continue = "stuck"
			}
			out.Encode(list)
		case "GET " + workloads + "replicasets/rs":
			repeatedOwners.Add(1)
			out.Encode(rs)
		case "GET " + core + "pods":
			out.Encode(v1.PodList{Items: pods})
		case "GET " + core + "pods/web":
			out.Encode(pods[0])
		case "GET " + core + "pods/web2":
			out.Encode(pods[1])
		case "GET " + core + "services/media":
			out.Encode(private)
		case "GET " + core + "services/media-access":
			out.Encode(created)
		case "GET " + np:
			policyReads++
			items := []netv1.NetworkPolicy{base}
			if rule.Name != "" {
				items = append(items, rule)
			}
			out.Encode(netv1.NetworkPolicyList{Items: items})
		case "POST " + np:
			var p netv1.NetworkPolicy
			if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
				t.Error(err)
			}
			if deny {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","reason":"Forbidden","message":"sensitive text","code":403}`)
				return
			}
			p.UID, p.ResourceVersion = "grant", "8"
			if r.URL.Query().Get("dryRun") == "All" {
				dry++
				if mutate {
					p.Spec.Ingress[0].From = nil
				}
				if drift {
					base.ResourceVersion = "4"
				}
			} else {
				policyWrites++
				rule = p
			}
			out.Encode(p)
		case "DELETE " + np + "/" + rule.Name:
			var opts m.DeleteOptions
			if json.NewDecoder(r.Body).Decode(&opts) != nil || opts.Preconditions == nil || *opts.Preconditions.UID != "grant" || *opts.Preconditions.ResourceVersion != "8" {
				t.Error("missing policy delete preconditions")
			}
			if len(opts.DryRun) == 0 {
				policyDeletes++
				rule = netv1.NetworkPolicy{}
			}
			fmt.Fprint(w, `{"kind":"Status","status":"Success"}`)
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
	t.Run("only reviewed changes to an already isolated app", func(t *testing.T) {
		engine := installationEngine{server: &s}
		who := admin
		in := client.ApplicationPolicyChange{Action: "create", Source: "192.0.2.25", UID: "u", ServiceUID: "svc", Version: "1"}
		call := func(code int) client.ApplicationPolicyReview {
			t.Helper()
			data, _ := json.Marshal(in)
			req := httptest.NewRequest("POST", core+"management/app-installs/operations/"+rec.Operation.Id+"/network-policy", bytes.NewReader(data))
			req = req.WithContext(context.WithValue(req.Context(), principalKey{}, who))
			req.SetPathValue("ns", ns)
			req.SetPathValue("id", rec.Operation.Id)
			w := httptest.NewRecorder()
			err := engine.policyChange(w, req, up.Client())
			if code != 200 {
				var ke *kube.Error
				if !errors.As(err, &ke) || ke.Code != code || strings.Contains(err.Error(), "sensitive text") {
					t.Fatalf("want %d, got %v", code, err)
				}
				return client.ApplicationPolicyReview{}
			}
			if err != nil {
				t.Fatal(err)
			}
			var review client.ApplicationPolicyReview
			if json.Unmarshal(w.Body.Bytes(), &review) != nil || review.Token == "" || review.Applied != (in.Token != "") || !strings.Contains(review.Yaml, "192.0.2.25/32") {
				t.Fatal("invalid review")
			}
			return review
		}
		confirm := func() {
			in.Token = ""
			in.Expires = nil
			in.ConfirmName = ""
			review := call(200)
			in.Token = review.Token
			in.ConfirmName = review.Name
			in.Expires = &review.Expires
		}
		who = principal{actor: admin.actor, role: "operator"}
		call(403)
		who = principal{actor: "another", role: admin.role}
		call(409)
		who = admin
		s.Writes = false
		call(403)
		s.Writes = true
		in.UID = "other"
		call(409)
		in.UID = "u"
		base.Spec.PodSelector.MatchLabels["injected"] = "no"
		call(409)
		base.Spec.PodSelector.MatchLabels["injected"] = "yes"
		if dry != 0 {
			t.Fatal("sent unverified policy to admission")
		}
		deny = true
		call(403)
		deny = false
		mutate = true
		call(409)
		mutate = false
		confirm()
		in.Source = "192.0.2.26"
		call(409)
		in.Source = "192.0.2.25"
		drift = true
		call(409)
		drift = false
		call(409)
		reads.Store(0)
		repeatedOwners.Store(0)
		confirm()
		checkReads("policy review", 16+extraReads)
		reads.Store(0)
		repeatedOwners.Store(0)
		if policyWrites != 0 {
			t.Fatal("review mutated policies")
		}
		call(200)
		checkReads("policy confirm", 32+2*extraReads)
		if policyWrites != 1 || len(rule.Spec.Ingress) != 1 || len(rule.Spec.Ingress[0].From) != 1 || rule.Spec.Ingress[0].Ports[0].Port.IntVal != 8096 || rule.Spec.PodSelector.MatchLabels["app"] != "media" || rule.OwnerReferences[0].UID != "u" {
			t.Fatal("incorrect grant")
		}
		call(409)
		in.Action = "delete"
		in.Token, in.Expires, in.ConfirmName = "", nil, ""
		// Removing the last policy would turn off ingress isolation.
		base.Spec.PodSelector.MatchLabels["injected"] = "no"
		call(409)
		base.Spec.PodSelector.MatchLabels["injected"] = "yes"
		rule.OwnerReferences[0].UID = "other"
		call(409)
		rule.OwnerReferences[0].UID = "u"
		rule.Spec.Ingress[0].Ports[0].Port.IntVal = 8080
		call(409)
		rule.Spec.Ingress[0].Ports[0].Port.IntVal = 8096
		confirm()
		rule.Labels["clusterdesk.local/protected"] = ""
		call(409)
		delete(rule.Labels, "clusterdesk.local/protected")
		rule.UID = "foreign"
		call(409)
		rule.UID = "grant"
		if policyDeletes != 0 {
			t.Fatal("unsafe deletion")
		}
		call(200)
		if policyDeletes != 1 || rule.Name != "" {
			t.Fatal("rule retained")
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
	old := confirm("POST", change)
	partialOwners = true
	call("POST", old, 502)
	partialOwners = false
	rs.UID = "different"
	call("POST", old, 409)
	rs.UID = "rs"
	if twoReplicas {
		pods[1].Labels["app"] = "other"
		call("POST", old, 409)
		pods[1].Labels["app"] = "media"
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
		reads.Store(0)
		repeatedOwners.Store(0)
		reviewed := confirm("POST", change)
		checkReads(kind+" review", 15+extraReads)
		reads.Store(0)
		repeatedOwners.Store(0)
		call("POST", reviewed, 200)
		checkReads(kind+" confirm", 30+2*extraReads)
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
