package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	policy "k8s.io/api/policy/v1"
	storage "k8s.io/api/storage/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type evacuationHTTPFixture struct {
	sourceReadUnavailable                                         bool
	omittedEndpoint                                               string
	storageAttached, storageDenied                                bool
	dropReturn                                                    bool
	t                                                             *testing.T
	mu                                                            sync.Mutex
	source, destination                                           core.Node
	pods                                                          []core.Pod
	readyEndpoints                                                bool
	namespaceAllowed, pdbAllowed, evictionServed, evictionAllowed bool
	evictCode, evictions, cordons, returns                        int
}

func newEvacuationHTTPFixture(t *testing.T) (*evacuationHTTPFixture, *Server, *http.Client, string) {
	t.Helper()
	t.Setenv("CLUSTERDESK_EVACUATIONS", "true")
	t.Setenv("CLUSTERDESK_NODE_MAINTENANCE", "true")
	f := &evacuationHTTPFixture{t: t, source: evacuationTestNode("source", "arm64", "4"), destination: evacuationTestNode("target", "arm64", "4"),
		namespaceAllowed: true, pdbAllowed: true, evictionServed: true, evictionAllowed: true, readyEndpoints: true}
	for _, name := range []string{"app-1", "app-2"} {
		f.pods = append(f.pods, evacuationControlledPod(name, "source"))
	}
	httpServer := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(httpServer.Close)
	dbPath := filepath.Join(t.TempDir(), "desk.db")
	s := &Server{Mode: "local", Writes: true, Cluster: &kube.Connection{Base: httpServer.URL}}
	f.openDesk(s, dbPath)
	t.Cleanup(func() { _ = s.Desk.Close() })
	return f, s, httpServer.Client(), dbPath
}

func (f *evacuationHTTPFixture) openDesk(s *Server, path string) {
	f.t.Helper()
	d, a, err := OpenDesk(path, "", "")
	if err != nil {
		f.t.Fatal(err)
	}
	s.Desk, s.Activity = d, a
}

func evacuationControlledPod(name, node string) core.Pod {
	pod := evacuationTestPod(name)
	pod.TypeMeta = meta.TypeMeta{APIVersion: "v1", Kind: "Pod"}
	pod.Labels = map[string]string{"app": "example"}
	pod.Spec.NodeName = node
	pod.OwnerReferences = []meta.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "app", UID: "owner", Controller: new(true)}}
	return pod
}

func (f *evacuationHTTPFixture) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	respond := func(v any) { w.Header().Set("Content-Type", "application/json"); _ = json.NewEncoder(w).Encode(v) }
	status := func(code int, reason meta.StatusReason) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		respond(meta.Status{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "Status"}, Status: "Failure", Code: int32(code), Reason: reason, Message: "private-upstream-content"})
	}
	path := r.URL.Path
	switch {
	case path == "/api/v1":
		res := []meta.APIResource{}
		if f.evictionServed {
			res = append(res, meta.APIResource{Name: "pods/eviction", Kind: "Eviction", Group: "policy", Version: "v1", Namespaced: true, Verbs: meta.Verbs{"create"}})
		}
		respond(&meta.APIResourceList{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "APIResourceList"}, GroupVersion: "v1", APIResources: res})
	case path == "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
		var ask struct {
			Spec struct {
				ResourceAttributes struct{ Resource, Subresource string }
			}
		}
		_ = json.NewDecoder(r.Body).Decode(&ask)
		allowed := ask.Spec.ResourceAttributes.Subresource != "eviction" || f.evictionAllowed
		respond(map[string]any{"apiVersion": "authorization.k8s.io/v1", "kind": "SelfSubjectAccessReview", "status": map[string]bool{"allowed": allowed}})
	case path == "/api/v1/nodes":
		respond(&core.NodeList{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "NodeList"}, Items: []core.Node{f.source, f.destination}})
	case path == "/api/v1/nodes/source":
		if f.sourceReadUnavailable {
			status(503, meta.StatusReasonServiceUnavailable)
			return
		}
		p := f.source.DeepCopy()
		p.TypeMeta = meta.TypeMeta{APIVersion: "v1", Kind: "Node"}
		if r.Method == "PATCH" {
			var change struct {
				Metadata struct {
					UID, ResourceVersion string
					Annotations          map[string]*string
				}
				Spec struct{ Unschedulable bool }
			}
			if err := json.NewDecoder(r.Body).Decode(&change); err != nil {
				f.t.Error(err)
				status(400, meta.StatusReasonBadRequest)
				return
			}
			if change.Metadata.UID != string(p.UID) || change.Metadata.ResourceVersion != p.ResourceVersion {
				status(409, meta.StatusReasonConflict)
				return
			}
			if p.Annotations == nil {
				p.Annotations = map[string]string{}
			}
			if marker := change.Metadata.Annotations[evacuationCordonAnnotation]; marker != nil {
				p.Annotations[evacuationCordonAnnotation] = *marker
			} else {
				delete(p.Annotations, evacuationCordonAnnotation)
			}
			p.Spec.Unschedulable = change.Spec.Unschedulable
			if r.URL.Query().Get("dryRun") == "" {
				p.ResourceVersion += "1"
				f.source = *p
				if p.Spec.Unschedulable {
					f.cordons++
				} else {
					f.returns++
					if f.dropReturn {
						status(500, meta.StatusReasonInternalError)
						return
					}
				}
			}
		}
		respond(p)
	case path == "/api/v1/nodes/target":
		p := f.destination.DeepCopy()
		p.TypeMeta = meta.TypeMeta{APIVersion: "v1", Kind: "Node"}
		respond(p)
	case path == "/api/v1/namespaces/test":
		if !f.namespaceAllowed {
			status(403, meta.StatusReasonForbidden)
			return
		}
		respond(&core.Namespace{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "Namespace"}, ObjectMeta: meta.ObjectMeta{Name: "test", UID: "namespace", ResourceVersion: "1"}, Status: core.NamespaceStatus{Phase: core.NamespaceActive}})
	case path == "/api/v1/pods" || path == "/api/v1/namespaces/test/pods":
		pods := []core.Pod{}
		for _, p := range f.pods {
			if r.URL.Query().Get("fieldSelector") == "spec.nodeName=source" && p.Spec.NodeName != "source" {
				continue
			}
			pods = append(pods, p)
		}
		respond(&core.PodList{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "PodList"}, Items: pods})
	case path == "/api/v1/namespaces/test/persistentvolumeclaims/data":
		respond(&core.PersistentVolumeClaim{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "PersistentVolumeClaim"}, ObjectMeta: meta.ObjectMeta{Name: "data", Namespace: "test", UID: "claim", ResourceVersion: "1"},
			Spec: core.PersistentVolumeClaimSpec{VolumeName: "pv"}, Status: core.PersistentVolumeClaimStatus{Phase: core.ClaimBound}})
	case path == "/api/v1/persistentvolumes/pv":
		respond(&core.PersistentVolume{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "PersistentVolume"}, ObjectMeta: meta.ObjectMeta{Name: "pv", UID: "pv-uid", ResourceVersion: "1"},
			Spec:   core.PersistentVolumeSpec{PersistentVolumeSource: core.PersistentVolumeSource{CSI: &core.CSIPersistentVolumeSource{Driver: longhornDriver, VolumeHandle: "disk"}}, ClaimRef: &core.ObjectReference{Namespace: "test", Name: "data", UID: "claim"}},
			Status: core.PersistentVolumeStatus{Phase: core.VolumeBound}})
	case path == "/apis/storage.k8s.io/v1/volumeattachments":
		node := "source"
		if f.storageAttached {
			node = "target"
		}
		respond(&storage.VolumeAttachmentList{TypeMeta: meta.TypeMeta{APIVersion: "storage.k8s.io/v1", Kind: "VolumeAttachmentList"}, Items: []storage.VolumeAttachment{{
			ObjectMeta: meta.ObjectMeta{Name: "mount", UID: "attach", ResourceVersion: "1"}, Spec: storage.VolumeAttachmentSpec{Attacher: longhornDriver, NodeName: node, Source: storage.VolumeAttachmentSource{PersistentVolumeName: new("pv")}},
			Status: storage.VolumeAttachmentStatus{Attached: true}}}})
	case path == "/apis/longhorn.io/v1beta2":
		respond(&meta.APIResourceList{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "APIResourceList"}, GroupVersion: "longhorn.io/v1beta2", APIResources: []meta.APIResource{{Name: "volumes", Kind: "Volume", Namespaced: true, Verbs: meta.Verbs{"get"}}}})
	case path == "/apis/longhorn.io/v1beta2/namespaces/longhorn-system/volumes/disk":
		if f.storageDenied {
			status(403, meta.StatusReasonForbidden)
			return
		}
		node := "source"
		if f.storageAttached {
			node = "target"
		}
		respond(map[string]any{"apiVersion": "longhorn.io/v1beta2", "kind": "Volume", "metadata": map[string]string{"name": "disk", "namespace": "longhorn-system", "uid": "longhorn-volume", "resourceVersion": "1"},
			"status": map[string]string{"robustness": "healthy", "state": "attached", "currentNodeID": node}})
	case path == "/apis/apps/v1/namespaces/test/replicasets/app":
		ready := 0
		for _, p := range f.pods {
			if evacuationReady(&p) {
				ready++
			}
		}
		respond(&apps.ReplicaSet{TypeMeta: meta.TypeMeta{APIVersion: "apps/v1", Kind: "ReplicaSet"},
			ObjectMeta: meta.ObjectMeta{Name: "app", Namespace: "test", UID: "owner", ResourceVersion: "2", Generation: 1},
			Spec:       apps.ReplicaSetSpec{Replicas: new(int32(2))}, Status: apps.ReplicaSetStatus{ObservedGeneration: 1, Replicas: int32(len(f.pods)), ReadyReplicas: int32(ready), AvailableReplicas: int32(ready)}})
	case path == "/apis/policy/v1/namespaces/test/poddisruptionbudgets":
		if !f.pdbAllowed {
			status(403, meta.StatusReasonForbidden)
			return
		}
		respond(&policy.PodDisruptionBudgetList{TypeMeta: meta.TypeMeta{APIVersion: "policy/v1", Kind: "PodDisruptionBudgetList"}, Items: []policy.PodDisruptionBudget{{
			ObjectMeta: meta.ObjectMeta{Name: "app", Namespace: "test", UID: "budget", ResourceVersion: "1", Generation: 1},
			Spec:       policy.PodDisruptionBudgetSpec{Selector: &meta.LabelSelector{MatchLabels: map[string]string{"app": "example"}}},
			Status:     policy.PodDisruptionBudgetStatus{ObservedGeneration: 1, DisruptionsAllowed: 1, CurrentHealthy: 2, DesiredHealthy: 1, ExpectedPods: 2},
		}}})
	case path == "/api/v1/namespaces/test/services" || path == "/api/v1/namespaces/test/services/app":
		svc := core.Service{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "Service"}, ObjectMeta: meta.ObjectMeta{Name: "app", Namespace: "test", UID: "service", ResourceVersion: "1"},
			Spec: core.ServiceSpec{Selector: map[string]string{"app": "example"}}}
		if strings.HasSuffix(path, "/app") {
			respond(&svc)
			return
		}
		respond(&core.ServiceList{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "ServiceList"}, Items: []core.Service{svc}})
	case path == "/apis/discovery.k8s.io/v1/namespaces/test/endpointslices":
		eps := []discovery.Endpoint{}
		for _, p := range f.pods {
			if p.Name != f.omittedEndpoint && (p.Spec.NodeName == "source" || f.readyEndpoints) {
				eps = append(eps, discovery.Endpoint{Addresses: []string{"10.0.0.1"}, TargetRef: &core.ObjectReference{APIVersion: "v1", Kind: "Pod", Namespace: "test", Name: p.Name, UID: p.UID}, Conditions: discovery.EndpointConditions{Ready: new(true)}})
			}
		}
		respond(&discovery.EndpointSliceList{TypeMeta: meta.TypeMeta{APIVersion: "discovery.k8s.io/v1", Kind: "EndpointSliceList"}, Items: []discovery.EndpointSlice{{
			ObjectMeta: meta.ObjectMeta{Name: "app-1", Namespace: "test", UID: "slice", ResourceVersion: "1", Labels: map[string]string{discovery.LabelServiceName: "app"},
				OwnerReferences: []meta.OwnerReference{{APIVersion: "v1", Kind: "Service", Name: "app", UID: "service", Controller: new(true)}}},
			Endpoints: eps}}})
	case strings.HasPrefix(path, "/api/v1/namespaces/test/pods/"):
		name := strings.TrimSuffix(strings.TrimPrefix(path, "/api/v1/namespaces/test/pods/"), "/eviction")
		index := slices.IndexFunc(f.pods, func(p core.Pod) bool { return p.Name == name })
		if index < 0 {
			status(404, meta.StatusReasonNotFound)
			return
		}
		pod := f.pods[index]
		if r.Method == "GET" {
			respond(&pod)
			return
		}
		if r.Method != "POST" || !strings.HasSuffix(path, "/eviction") {
			f.t.Error("unexpected pod mutation")
			status(405, meta.StatusReasonMethodNotAllowed)
			return
		}
		f.evictions++
		var eviction policy.Eviction
		if err := json.NewDecoder(r.Body).Decode(&eviction); err != nil {
			f.t.Error(err)
			status(400, meta.StatusReasonBadRequest)
			return
		}
		if eviction.APIVersion != "policy/v1" || eviction.Name != pod.Name || eviction.Namespace != pod.Namespace || !f.source.Spec.Unschedulable || eviction.DeleteOptions == nil ||
			eviction.DeleteOptions.Preconditions == nil || eviction.DeleteOptions.Preconditions.UID == nil || *eviction.DeleteOptions.Preconditions.UID != pod.UID ||
			eviction.DeleteOptions.Preconditions.ResourceVersion == nil || *eviction.DeleteOptions.Preconditions.ResourceVersion != pod.ResourceVersion {
			f.t.Errorf("unsafe eviction %+v", eviction)
			status(409, meta.StatusReasonConflict)
			return
		}
		if f.evictCode == 429 {
			status(429, meta.StatusReasonTooManyRequests)
			return
		}
		next := evacuationControlledPod(pod.Name+"-replacement", "target")
		next.Status.Conditions = nil
		f.pods[index] = next
		if f.evictCode == 500 {
			status(500, meta.StatusReasonInternalError)
			return
		}
		respond(&meta.Status{TypeMeta: meta.TypeMeta{APIVersion: "v1", Kind: "Status"}, Status: "Success"})
	default:
		f.t.Errorf("unexpected upstream request %s %s", r.Method, r.URL)
		status(404, meta.StatusReasonNotFound)
	}
}

func evacuationHTTP(t *testing.T, s *Server, h *http.Client, operation string, in *client.EvacuationRequest, out any, want int) {
	t.Helper()
	mux := http.NewServeMux()
	s.registerEvacuations(func(pattern string, _ bool, handler func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handler(w, r, h); err != nil {
				fail(w, err)
			}
		})
	})
	method := http.MethodGet
	var body []byte
	if in != nil {
		method = http.MethodPost
		body, _ = json.Marshal(in)
	}
	r := httptest.NewRequest(method, evacuationRoute+operation, bytes.NewReader(body))
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != want || strings.Contains(w.Body.String(), "private-upstream-content") {
		t.Fatalf("%s expected %d, got %d %s", operation, want, w.Code, w.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
	}
}

func (f *evacuationHTTPFixture) counts(wantEvictions, wantCordon, wantReturn int) {
	f.t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.evictions != wantEvictions || f.cordons != wantCordon || f.returns != wantReturn {
		f.t.Fatalf("evictions, cordons, returns %d/%d/%d, wanted %d/%d/%d", f.evictions, f.cordons, f.returns, wantEvictions, wantCordon, wantReturn)
	}
}

func evacuationHTTPReview(t *testing.T, s *Server, h *http.Client, in client.EvacuationRequest, allowed bool) client.EvacuationRequest {
	t.Helper()
	var review client.EvacuationReview
	evacuationHTTP(t, s, h, "review", &in, &review, 200)
	if review.Eligible != allowed || (review.Confirm != nil) != allowed {
		t.Fatalf("unexpected %s eligibility %+v", in.Action, review)
	}
	in.Confirm = review.Confirm
	return in
}

func TestEvacuationHTTP(t *testing.T) {
	t.Run("F14-A partial evidence and missing eviction API prevent writes", func(t *testing.T) {
		f, s, h, _ := newEvacuationHTTPFixture(t)
		f.pdbAllowed = false
		var preview client.EvacuationPreview
		evacuationHTTP(t, s, h, "preview?node=source&uid=source-uid", nil, &preview, 200)
		if preview.Coverage != "partial" || preview.Eligible || len(preview.Groups) == 0 {
			t.Fatalf("unexpected preview %+v", preview)
		}
		in := client.EvacuationRequest{Action: "start", Node: "source", UID: "source-uid", RequestId: "start-fixture-action"}
		evacuationHTTPReview(t, s, h, in, false)
		f.pdbAllowed = true
		f.evictionServed = false
		evacuationHTTP(t, s, h, "review", &in, nil, 409)
		f.evictionServed = true
		f.evictionAllowed = false
		evacuationHTTP(t, s, h, "review", &in, nil, 403)
		f.counts(0, 0, 0)
	})
	t.Run("F14-B serial PDB refusal and service readiness, F14-C lost response and restart", func(t *testing.T) {
		f, s, h, path := newEvacuationHTTPFixture(t)
		f.evictCode = 429
		in := client.EvacuationRequest{Action: "start", Node: "source", UID: "source-uid", RequestId: "start-fixture-action"}
		apply := evacuationHTTPReview(t, s, h, in, true)
		f.counts(0, 0, 0)
		var run client.EvacuationRun
		evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
		if run.Id == "" || run.Status != "paused" || !run.CordonOwned || run.Steps[0].Status != "paused" {
			t.Fatalf("expected durable paused receipt %+v", run)
		}
		f.counts(1, 1, 0)
		evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
		f.counts(1, 1, 0)

		resume := client.EvacuationRequest{Action: "resume", RunId: run.Id, Node: run.Node, UID: run.UID, RequestId: "resume-fixture-step-one"}
		f.evictCode = 500
		apply = evacuationHTTPReview(t, s, h, resume, true)
		evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
		if run.Steps[0].Status != "submitted" || run.Steps[1].Status != "pending" {
			t.Fatalf("lost response did not preserve exact original step: %+v", run)
		}
		f.counts(2, 1, 0)
		if err := s.Desk.Close(); err != nil {
			t.Fatal(err)
		}
		f.openDesk(s, path)
		evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
		if run.Steps[0].Replacement != "app-1-replacement" || run.Steps[0].Status != "waiting-for-replacement" {
			t.Fatalf("restart did not identify replacement %+v", run)
		}
		resume.RequestId = "resume-fixture-step-two"
		evacuationHTTPReview(t, s, h, resume, false)
		f.counts(2, 1, 0)
		f.pods[0].Status.Conditions = []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}}
		f.readyEndpoints = false
		evacuationHTTP(t, s, h, run.Id, nil, &run, 200)
		if run.Steps[0].Status != "waiting-for-replacement" || run.Findings[0].Code != "endpoint-pending" {
			t.Fatalf("advanced without a routable replacement %+v", run)
		}
		evacuationHTTPReview(t, s, h, resume, false)
		f.counts(2, 1, 0)

		f.readyEndpoints, f.evictCode = true, 0
		apply = evacuationHTTPReview(t, s, h, resume, true)
		evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
		if run.Steps[0].Status != "completed" || run.Steps[1].Status != "submitted" {
			t.Fatalf("second move was not serial %+v", run)
		}
		f.counts(3, 1, 0)
		f.pods[1].Status.Conditions = []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}}
		f.omittedEndpoint = run.Steps[0].Replacement
		evacuationHTTP(t, s, h, run.Id, nil, &run, 200)
		if run.Status != "paused" || run.Steps[1].Status != "completed" || len(run.Findings) != 1 || run.Findings[0].Code != "endpoint-pending" {
			t.Fatalf("the last replacement became ready while an earlier Service path was unready: %+v", run)
		}
		f.omittedEndpoint = ""
		resume.RequestId = "resume-fixture-final-check"
		apply = evacuationHTTPReview(t, s, h, resume, true)
		evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
		if run.Status != "ready-for-maintenance" || run.Steps[1].Status != "completed" {
			t.Fatalf("run never became ready %+v", run)
		}
		f.omittedEndpoint = run.Steps[0].Replacement
		evacuationHTTP(t, s, h, run.Id, nil, &run, 200)
		if run.Status != "paused" || len(run.Findings) != 1 || run.Findings[0].Code != "endpoint-pending" {
			t.Fatalf("already-ready run ignored a lost Service endpoint: %+v", run)
		}
		evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
		if run.Status != "paused" || len(run.Findings) != 1 || run.Findings[0].Code != "endpoint-pending" {
			t.Fatalf("an identical apply retry reported stale offline readiness: %+v", run)
		}
		f.omittedEndpoint = ""
		back := client.EvacuationRequest{Action: "return-to-service", RunId: run.Id, Node: run.Node, UID: run.UID, RequestId: "return-fixture-node"}
		apply = evacuationHTTPReview(t, s, h, back, true)
		evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
		if run.Status != "returned" || run.CordonOwned {
			t.Fatalf("return to service not verified %+v", run)
		}
		f.counts(3, 1, 1)
	})
	t.Run("F14-C existing cordon and stale node UID are preserved", func(t *testing.T) {
		f, s, h, _ := newEvacuationHTTPFixture(t)
		f.source.Spec.Unschedulable = true
		f.pods = nil
		in := client.EvacuationRequest{Action: "start", Node: "source", UID: "source-uid", RequestId: "start-fixture-existing"}
		apply := evacuationHTTPReview(t, s, h, in, true)
		var run client.EvacuationRun
		evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
		if !run.OriginallyCordoned || run.CordonOwned || run.Status != "ready-for-maintenance" {
			t.Fatalf("did not preserve existing cordon %+v", run)
		}
		f.counts(0, 0, 0)
		in = client.EvacuationRequest{Action: "return-to-service", RunId: run.Id, Node: run.Node, UID: run.UID, RequestId: "return-fixture-existing"}
		evacuationHTTPReview(t, s, h, in, false)
		f.source.UID = "new-node"
		evacuationHTTP(t, s, h, "review", &in, nil, 409)
		f.counts(0, 0, 0)
	})
}

func TestEvacuationLostReturn(t *testing.T) {
	f, s, h, _ := newEvacuationHTTPFixture(t)
	f.pods = nil
	start := client.EvacuationRequest{Action: "start", Node: "source", UID: "source-uid", RequestId: "start-fixture-no-pods"}
	apply := evacuationHTTPReview(t, s, h, start, true)
	var run client.EvacuationRun
	evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
	f.dropReturn = true
	back := client.EvacuationRequest{Action: "return-to-service", RunId: run.Id, Node: run.Node, UID: run.UID, RequestId: "return-fixture-lost"}
	apply = evacuationHTTPReview(t, s, h, back, true)
	evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
	if run.Status != "paused" {
		t.Fatalf("a lost return response was treated as confirmed: %+v", run)
	}
	evacuationHTTP(t, s, h, run.Id, nil, &run, 200)
	if run.Status != "returned" {
		t.Fatalf("return state was not reconciled: %+v", run)
	}
	start.RequestId = "start-fixture-next-run"
	evacuationHTTPReview(t, s, h, start, true)
	f.counts(0, 1, 1)
}

func TestEvacuationWriteGates(t *testing.T) {
	f, s, h, _ := newEvacuationHTTPFixture(t)
	in := client.EvacuationRequest{Action: "start", Node: "source", UID: "source-uid", RequestId: "start-fixture-disabled"}
	t.Setenv("CLUSTERDESK_EVACUATIONS", "false")
	var preview client.EvacuationPreview
	evacuationHTTP(t, s, h, "preview?node=source&uid=source-uid", nil, &preview, 200)
	if preview.WritesEnabled {
		t.Fatal("write gate was enabled")
	}
	evacuationHTTP(t, s, h, "review", &in, nil, 403)
	t.Setenv("CLUSTERDESK_EVACUATIONS", "true")
	s.Mode = "managed"
	s.Managed = &Managed{namespaces: []string{"test"}}
	evacuationHTTP(t, s, h, "preview?node=source&uid=source-uid", nil, nil, 403)
	evacuationHTTP(t, s, h, "review", &in, nil, 403)
	f.counts(0, 0, 0)
}

func TestEvacuationStoragePending(t *testing.T) {
	t.Run("F14-B waits for verified attachment on the live replacement node", func(t *testing.T) {
		f, s, h, _ := newEvacuationHTTPFixture(t)
		f.source.Spec.Unschedulable = true
		f.source.Annotations = map[string]string{evacuationCordonAnnotation: "run"}
		replacement := evacuationControlledPod("replacement", "target")
		replacement.Spec.Volumes = []core.Volume{{Name: "data", VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: "data"}}}}
		f.pods[0] = replacement
		rec := evacuationRecord{Run: client.EvacuationRun{Id: "run", Node: "source", UID: "source-uid", Status: "running"},
			Attempt: &evacuationAttempt{Index: 0, At: time.Now().Unix(), Before: []string{"app-1-uid", "app-2-uid"}},
			Moves: []evacuationMove{
				{Step: client.EvacuationStep{Namespace: "test", Name: "app-1", UID: "app-1-uid", Controller: "app", ControllerUid: "owner", Destination: "target", Status: "submitted"},
					NamespaceUID: "namespace", WorkloadUID: "owner", WorkloadGeneration: 1, PodControllerKind: "ReplicaSet", PodControllerName: "app", PodControllerUID: "owner", Lineage: setupDigest([]any{"owner", int64(1)}), DestinationUID: "target-uid",
					Volumes: []evacuationVolume{{Claim: "data", ClaimUID: "claim", Volume: "pv", VolumeUID: "pv-uid", Driver: longhornDriver, Handle: "disk", ProviderUID: "longhorn-volume", SingleWriter: true}}},
				{Step: client.EvacuationStep{UID: "app-2-uid", Status: "pending"}},
			},
		}
		proof := evidenceRecord(protectionNow(), "claim")
		proof.Scope = applicationScope{Cluster: s.Cluster.Base, Namespace: "test", NamespaceUID: "namespace"}
		proof.Manifest.Workload.UID = "owner"
		proof.SourceGeneration = 1
		proof.Request.RequestID = strings.Repeat("a", 32)
		if err := protectionSave(s.Desk.db, proof, false); err != nil {
			t.Fatal(err)
		}
		observe := func() {
			q, err := newEvacuationLive(context.Background(), s, h, "source", "source-uid")
			if err != nil {
				t.Fatal(err)
			}
			q.observe(&rec)
		}
		observe()
		if rec.nextPending() != -1 || rec.Moves[0].Step.Status != "waiting-for-storage" || rec.Run.Findings[0].Code != "storage-pending" {
			t.Fatalf("the next eviction bypassed missing destination attachment: %+v", rec)
		}
		f.storageDenied = true
		observe()
		if rec.nextPending() != -1 || rec.Moves[0].Step.Status != "waiting-for-storage" || rec.Run.Findings[0].Code != "longhorn-volume-denied" {
			t.Fatalf("provider denial was presented as safe: %+v", rec)
		}
		f.storageDenied, f.storageAttached = false, true
		observe()
		if rec.nextPending() != 1 || rec.Moves[0].Step.Status != "completed" || rec.Moves[0].ReplacementUID != string(replacement.UID) {
			t.Fatalf("verified replacement did not unblock the next move: %+v", rec)
		}
		f.counts(0, 0, 0)
	})
}

func TestEvacuationStopReplacedSource(t *testing.T) {
	f, s, h, _ := newEvacuationHTTPFixture(t)
	f.evictCode = 500
	start := client.EvacuationRequest{Action: "start", Node: "source", UID: "source-uid", RequestId: "start-fixture-retired"}
	apply := evacuationHTTPReview(t, s, h, start, true)
	var run client.EvacuationRun
	evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
	if !run.CordonOwned || run.Steps[0].Status != "submitted" {
		t.Fatalf("expected an in-flight owned evacuation: %+v", run)
	}
	f.sourceReadUnavailable = true
	stop := client.EvacuationRequest{Action: "stop", RunId: run.Id, Node: run.Node, UID: run.UID, RequestId: "stop-fixture-unavailable"}
	apply = evacuationHTTPReview(t, s, h, stop, true)
	evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
	active, err := s.evacuationActiveRun()
	if err != nil || active.Id != run.Id {
		t.Fatalf("unconfirmed absence cleared the active operation: %+v %v", active, err)
	}
	f.sourceReadUnavailable = false
	f.source.UID = "foreign-uid"
	f.source.Annotations = map[string]string{"unrelated": "preserve"}
	f.source.Spec.Unschedulable = true
	var preview client.EvacuationPreview
	evacuationHTTP(t, s, h, "preview?node=source&uid=foreign-uid", nil, &preview, 200)
	if preview.ActiveRunId != run.Id || preview.Eligible {
		t.Fatal("owner cannot rediscover prior run on replaced worker")
	}
	stop.RequestId = "stop-fixture-replaced"
	apply = evacuationHTTPReview(t, s, h, stop, true)
	evacuationHTTP(t, s, h, "apply", &apply, &run, 200)
	active, err = s.evacuationActiveRun()
	if err != nil || active.Id != "" || run.CordonOwned || run.Status != "stopped" || run.Steps[0].Status != "submitted" {
		t.Fatalf("verified replacement did not release ownership while preserving history: %+v %+v %v", run, active, err)
	}
	back := client.EvacuationRequest{Action: "return-to-service", RunId: run.Id, Node: run.Node, UID: run.UID, RequestId: "return-fixture-replaced"}
	evacuationHTTP(t, s, h, "review", &back, nil, 409)
	f.counts(1, 1, 0)
	if !f.source.Spec.Unschedulable || f.source.Annotations["unrelated"] != "preserve" {
		t.Fatal("the replacement node was changed")
	}
}

func TestEvacuationStoppedReplacementClosure(t *testing.T) {
	f, s, h, _ := newEvacuationHTTPFixture(t)
	f.pods = []core.Pod{evacuationControlledPod("successor", "target"), evacuationControlledPod("existing", "target")}
	id := deskID()
	f.source.Spec.Unschedulable = true
	f.source.Annotations = map[string]string{evacuationCordonAnnotation: id}
	rec := evacuationRecord{
		Scope: s.evacuationPrefix(),
		Run:   client.EvacuationRun{Id: id, Node: "source", UID: "source-uid", Owner: "local", CordonOwned: true, Status: "stopped"},
		Moves: []evacuationMove{{
			Step:         client.EvacuationStep{Namespace: "test", Kind: "Pod", Name: "original", UID: "original-uid", Controller: "app", ControllerUid: "owner", Status: "completed", Replacement: "vanished", Destination: "target"},
			NamespaceUID: "namespace", WorkloadUID: "owner", WorkloadGeneration: 1, PodControllerKind: "ReplicaSet", PodControllerName: "app", PodControllerUID: "owner",
			Lineage: setupDigest([]any{"owner", int64(1)}), ReplacementUID: "vanished-uid", DestinationUID: "target-uid",
			Services: []evacuationService{{Name: "app", UID: "service"}},
		}},
	}
	if err := s.evacuationSave(&rec, true); err != nil {
		t.Fatal(err)
	}
	resume := client.EvacuationRequest{Action: "resume", Node: "source", UID: "source-uid", RunId: id, RequestId: "resume-stopped-closure"}
	evacuationHTTPReview(t, s, h, resume, false)
	back := client.EvacuationRequest{Action: "return-to-service", Node: "source", UID: "source-uid", RunId: id, RequestId: "return-stopped-closure"}
	f.omittedEndpoint = "successor"
	evacuationHTTPReview(t, s, h, back, false)
	f.omittedEndpoint = ""
	f.pods[0].Spec.Volumes = []core.Volume{{Name: "unexpected", VolumeSource: core.VolumeSource{PersistentVolumeClaim: &core.PersistentVolumeClaimVolumeSource{ClaimName: "new-claim"}}}}
	evacuationHTTPReview(t, s, h, back, false)
	f.pods[0].Spec.Volumes = nil
	reviewed := evacuationHTTPReview(t, s, h, back, true)
	f.pods[0] = evacuationControlledPod("vanished", "target")
	f.pods[0].UID = "successor-changed-uid"
	evacuationHTTP(t, s, h, "apply", &reviewed, nil, 409)
	f.counts(0, 0, 0)
	reviewed = evacuationHTTPReview(t, s, h, back, true)
	var run client.EvacuationRun
	evacuationHTTP(t, s, h, "apply", &reviewed, &run, 200)
	if run.Status != "returned" || run.Steps[0].Replacement != "vanished" {
		t.Fatalf("stopped-run return rewrote the historical replacement or stayed blocked: %+v", run)
	}
	retained, err := s.evacuationLoad(id, "local")
	if err != nil || retained.Moves[0].ReplacementUID != "vanished-uid" {
		t.Fatalf("receipt did not retain the original replacement: %+v %v", retained, err)
	}
	f.counts(0, 0, 1)
}
