package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
)

const policyReadPath = "/api/v1/operations/limits"
const policyChangePath = "/api/v1/namespaces/lab/operations/limits/change"

func policyRequest(t *testing.T, s *Server, method, path, body, token, role string) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	s.registerLimits(func(pattern string, _ bool, handle func(http.ResponseWriter, *http.Request, *http.Client) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := handle(&activityWriter{ResponseWriter: w}, r, s.Cluster.Client(token)); err != nil {
				fail(w, err)
			}
		})
	})
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if role != "" {
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{actor: "worker", role: role}))
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestPolicyInventoryRetainsObservedHeadroomAndPartialState(t *testing.T) {
	const quota = `{"kind":"ResourceQuota","apiVersion":"v1","metadata":{"namespace":"lab","name":"budget","uid":"quota-one","resourceVersion":"17","annotations":{"hidden":"PRIVATE annotation"}},"spec":{"hard":{"requests.cpu":"3","requests.memory":"1Gi","pods":"5"}},"status":{"hard":{"requests.cpu":"2","pods":"5"},"used":{"requests.cpu":"1500m","pods":"6"}}}`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Query().Get("limit") != "100" {
			t.Errorf("unexpected list limit %s", r.URL.RawQuery)
		}
		switch r.URL.Path {
		case "/api/v1/namespaces/lab/resourcequotas":
			if r.URL.Query().Get("continue") == "next" {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","code":403,"reason":"Forbidden","message":"PRIVATE upstream denial"}`)
				return
			}
			fmt.Fprintf(w, `{"kind":"ResourceQuotaList","apiVersion":"v1","metadata":{"continue":"next"},"items":[%s]}`, quota)
		case "/api/v1/namespaces/lab/limitranges":
			fmt.Fprint(w, `{"kind":"LimitRangeList","apiVersion":"v1","items":[]}`)
		default:
			t.Errorf("unexpected read %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	s := &Server{Cluster: &kube.Connection{Base: upstream.URL}, Mode: "managed", Managed: &Managed{namespaces: []string{"lab"}}}
	got := policyRequest(t, s, "GET", policyReadPath, "", "", "viewer")
	var out struct {
		QuotaState, LimitRangeState string
		Items                       []struct {
			Quota []struct{ Resource, Hard, Enforced, Used, Headroom string }
		}
	}
	if err := json.Unmarshal(got.Body.Bytes(), &out); err != nil || got.Code != 200 || out.QuotaState != "partial" || out.LimitRangeState != "available" || len(out.Items) != 1 || strings.Contains(got.Body.String(), "PRIVATE") {
		t.Fatalf("expected partial quota observation, got %d %s (%v)", got.Code, got.Body, err)
	}
	if quota := out.Items[0].Quota; len(quota) != 3 || quota[0].Resource != "pods" || quota[0].Headroom != "0" || quota[1].Resource != "requests.cpu" || quota[1].Hard != "3" || quota[1].Enforced != "2" || quota[1].Headroom != "500m" || quota[2].Headroom != "" {
		t.Fatalf("unexpected quota observation %+v", quota)
	}
	if denied := policyRequest(t, s, "GET", policyReadPath+"?namespace=elsewhere", "", "", "viewer"); denied.Code != 403 {
		t.Fatalf("out-of-scope inventory returned %d", denied.Code)
	}
}

func TestPolicyReviewChecksActorAndNamespaceBeforeCreate(t *testing.T) {
	var uid atomic.Value
	uid.Store("original")
	var dryRuns, writes atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			t.Errorf("caller identity not forwarded")
		}
		switch r.URL.Path {
		case "/api/v1/namespaces/lab":
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"lab","uid":%q,"resourceVersion":"10"},"status":{"phase":"Active"}}`, uid.Load())
		case "/api/v1/namespaces/lab/resourcequotas/budget":
			w.WriteHeader(404)
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","reason":"NotFound","code":404}`)
		case "/api/v1/namespaces/lab/resourcequotas":
			if r.Method == http.MethodGet {
				fmt.Fprint(w, `{"apiVersion":"v1","kind":"ResourceQuotaList","items":[]}`)
				return
			}
			if r.Method != http.MethodPost || r.URL.Query().Get("fieldManager") != "cluster-desk-policy" {
				t.Errorf("unexpected write %s %s", r.Method, r.URL)
			}
			if r.URL.Query().Get("dryRun") == "All" {
				dryRuns.Add(1)
			} else {
				writes.Add(1)
			}
			var draft struct {
				Metadata struct{ Labels map[string]string }
				Spec     struct{ Hard map[string]string }
			}
			if err := json.NewDecoder(r.Body).Decode(&draft); err != nil || draft.Metadata.Labels["clusterdesk.local/policy-managed"] != "true" || draft.Spec.Hard["pods"] != "2" {
				t.Errorf("unexpected draft %+v (%v)", draft, err)
			}
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"ResourceQuota","metadata":{"name":"budget","namespace":"lab","uid":"created","resourceVersion":"19","labels":{"clusterdesk.local/policy-managed":"true"}},"spec":{"hard":{"pods":"2"}}}`)
		default:
			t.Errorf("unexpected call %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	s := &Server{Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}, Writes: true}
	const input = `{"kind":"ResourceQuota","action":"create","name":"budget","entries":[{"resource":"pods","value":"2"}]}`
	got := policyRequest(t, s, "POST", policyChangePath, input, "caller-one", "")
	var review struct {
		State, Token string
		Expires      int
	}
	if err := json.Unmarshal(got.Body.Bytes(), &review); err != nil || got.Code != 200 || review.State != "review" || len(review.Token) != 64 || dryRuns.Load() != 1 || writes.Load() != 0 {
		t.Fatalf("expected dry-run only, got %d %s (%v)", got.Code, got.Body, err)
	}
	confirm := fmt.Sprintf(`%s,"confirm":{"name":"budget","token":%q,"expires":%d}}`, strings.TrimSuffix(input, "}"), review.Token, review.Expires)
	if got := policyRequest(t, s, "POST", policyChangePath, confirm, "caller-two", ""); got.Code != 409 || writes.Load() != 0 {
		t.Fatalf("foreign confirmation returned %d", got.Code)
	}
	uid.Store("replacement")
	if got := policyRequest(t, s, "POST", policyChangePath, confirm, "caller-one", ""); got.Code != 409 || writes.Load() != 0 {
		t.Fatalf("confirmation survived namespace replacement: %d", got.Code)
	}
	uid.Store("original")
	if got := policyRequest(t, s, "POST", policyChangePath, confirm, "caller-one", ""); got.Code != 202 || writes.Load() != 1 {
		t.Fatalf("expected one confirmed write, got %d %s", got.Code, got.Body)
	}
}

func TestPolicyUpdateOnlyPatchesRequestedFieldAndRequiresProvenance(t *testing.T) {
	var external atomic.Bool
	var patches atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		const quota = `{"kind":"ResourceQuota","apiVersion":"v1","metadata":{"namespace":"lab","name":"budget","uid":"quota-one","resourceVersion":"17","labels":{"clusterdesk.local/policy-managed":"true"},"managedFields":[{"manager":%q,"operation":"Update","apiVersion":"v1","fieldsType":"FieldsV1","fieldsV1":{"f:metadata":{"f:labels":{"f:clusterdesk.local/policy-managed":{}}},"f:spec":{"f:hard":{"f:pods":{},"f:count/widgets.vendor.example":{}},"f:scopes":{}}}}]},"spec":{"hard":{"pods":%q,"count/widgets.vendor.example":"9"},"scopes":["NotTerminating"]}}`
		manager := "cluster-desk-policy"
		if external.Load() {
			manager = "helm-controller"
		}
		switch r.URL.Path {
		case "/api/v1/namespaces/lab":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"lab","uid":"lab-one","resourceVersion":"3"},"status":{"phase":"Active"}}`)
		case "/api/v1/namespaces/lab/resourcequotas":
			fmt.Fprintf(w, `{"apiVersion":"v1","kind":"ResourceQuotaList","items":[%s]}`, fmt.Sprintf(quota, manager, "5"))
		case "/api/v1/namespaces/lab/resourcequotas/budget":
			if r.Method != http.MethodPatch {
				fmt.Fprintf(w, quota, manager, "5")
				return
			}
			patches.Add(1)
			body, err := io.ReadAll(r.Body)
			const patch = `[{"op":"test","path":"/metadata/uid","value":"quota-one"},{"op":"test","path":"/metadata/resourceVersion","value":"17"},{"op":"add","path":"/spec/hard/pods","value":"3"}]`
			if err != nil || string(body) != patch || r.URL.Query().Get("dryRun") != "All" {
				t.Errorf("did not send a narrow preconditioned dry run: %s (%v)", body, err)
			}
			fmt.Fprintf(w, quota, manager, "3")
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	s := &Server{Cluster: &kube.Connection{Base: upstream.URL}, Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}}}
	const input = `{"kind":"ResourceQuota","action":"update","name":"budget","targetUid":"quota-one","targetRevision":"17","entries":[{"resource":"pods","value":"3"}]}`
	if got := policyRequest(t, s, "POST", policyChangePath, input, "", "operator"); got.Code != 403 || patches.Load() != 0 {
		t.Fatalf("operator review returned %d %s", got.Code, got.Body)
	}
	if got := policyRequest(t, s, "POST", policyChangePath, input, "", "administrator"); got.Code != 200 || patches.Load() != 1 {
		t.Fatalf("expected an update review, got %d %s", got.Code, got.Body)
	}
	external.Store(true)
	if got := policyRequest(t, s, "POST", policyChangePath, input, "", "administrator"); got.Code != 409 || patches.Load() != 1 {
		t.Fatalf("external quota review returned %d %s", got.Code, got.Body)
	}
}

func TestPolicyRejectsOutOfBoundsQuantitiesBeforeKubernetes(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("invalid quantity reached Kubernetes: %s", r.URL.Path)
		w.WriteHeader(500)
	}))
	defer upstream.Close()
	s := &Server{Writes: true, Mode: "local", Cluster: &kube.Connection{Base: upstream.URL}}
	for _, tc := range []struct{ resource, quantity string }{
		{"requests.cpu", "1e-2147483648"}, {"requests.cpu", "0.0001"}, {"requests.cpu", "1Gi"},
		{"requests.memory", "0.5"}, {"requests.memory", "9Ei"}, {"pods", "-1"}, {"pods", "100m"},
		{"pods", "18446744073709551616"}, {"count/widgets.vendor.example", "2"},
	} {
		t.Run(tc.resource+"/"+tc.quantity, func(t *testing.T) {
			input := fmt.Sprintf(`{"kind":"ResourceQuota","action":"create","name":"budget","entries":[{"resource":%q,"value":%q}]}`, tc.resource, tc.quantity)
			if got := policyRequest(t, s, "POST", policyChangePath, input, "", ""); got.Code != 400 {
				t.Fatalf("invalid quantity returned %d %s", got.Code, got.Body)
			}
		})
	}
}

func TestPolicyLimitRangeReviewDisplaysDerivedDefaults(t *testing.T) {
	const admitted = `{"apiVersion":"v1","kind":"LimitRange","metadata":{"name":"container-bounds","namespace":"lab","uid":"range-uid","resourceVersion":"20","labels":{"clusterdesk.local/policy-managed":"true"}},"spec":{"limits":[{"type":"Container","max":{"cpu":"400m"},"default":{"cpu":"400m"},"defaultRequest":{"cpu":"400m"}}]}}`
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/lab":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"lab","uid":"ns-one","resourceVersion":"10"},"status":{"phase":"Active"}}`)
		case "/api/v1/namespaces/lab/limitranges/container-bounds":
			w.WriteHeader(404)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","code":404,"reason":"NotFound"}`)
		case "/api/v1/namespaces/lab/limitranges":
			if r.Method == http.MethodGet {
				fmt.Fprint(w, `{"kind":"LimitRangeList","apiVersion":"v1","items":[]}`)
				return
			}
			if r.Method != http.MethodPost || r.URL.Query().Get("dryRun") != "All" {
				t.Errorf("expected a dry-run LimitRange create, got %s %s", r.Method, r.URL)
			}
			fmt.Fprint(w, admitted)
		default:
			t.Errorf("unexpected call %s", r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	s := &Server{Cluster: &kube.Connection{Base: upstream.URL}, Mode: "local", Writes: true}
	const input = `{"kind":"LimitRange","action":"create","name":"container-bounds","entries":[{"type":"Container","field":"max","resource":"cpu","value":"400m"}]}`
	got := policyRequest(t, s, "POST", policyChangePath, input, "", "")
	var review struct {
		Entries []struct{ Type, Field, Resource, Value string }
	}
	if err := json.Unmarshal(got.Body.Bytes(), &review); err != nil || got.Code != 200 || len(review.Entries) != 3 {
		t.Fatalf("expected preview of bound and both defaults, got %d %s (%v)", got.Code, got.Body, err)
	}
	for i, field := range []string{"default", "defaultRequest", "max"} {
		e := review.Entries[i]
		if e.Field != field || e.Type != "Container" || e.Resource != "cpu" || e.Value != "400m" {
			t.Fatalf("unexpected reviewed field %+v", e)
		}
	}
}

func TestPolicyDeleteRechecksAfterDryRunAndRedactsWriteFailure(t *testing.T) {
	const rangeItem = `{"apiVersion":"v1","kind":"LimitRange","metadata":{"name":"caps","namespace":"lab","uid":"range-one","resourceVersion":"20","labels":{"clusterdesk.local/policy-managed":"true"},"managedFields":[{"manager":"cluster-desk-policy","operation":"Update","apiVersion":"v1","fieldsType":"FieldsV1","fieldsV1":{"f:metadata":{"f:labels":{"f:clusterdesk.local/policy-managed":{}}}}}]},"spec":{"limits":[{"type":"Pod","max":{"cpu":"400m"}}]}}`
	var deleteFailure, replace atomic.Bool
	var persistent atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/namespaces/lab":
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Namespace","metadata":{"name":"lab","uid":"ns-one","resourceVersion":"10"},"status":{"phase":"Active"}}`)
		case "/api/v1/namespaces/lab/limitranges":
			fmt.Fprintf(w, `{"kind":"LimitRangeList","apiVersion":"v1","items":[%s]}`, rangeItem)
		case "/api/v1/namespaces/lab/limitranges/caps":
			if r.Method == http.MethodGet {
				item := rangeItem
				if replace.Load() {
					item = strings.Replace(item, "range-one", "range-two", 1)
				}
				fmt.Fprint(w, item)
				return
			}
			var options struct {
				DryRun            []string
				PropagationPolicy string
				Preconditions     struct{ UID, ResourceVersion string }
			}
			if err := json.NewDecoder(r.Body).Decode(&options); err != nil || r.Method != http.MethodDelete || options.PropagationPolicy != "Orphan" || options.Preconditions.UID != "range-one" || options.Preconditions.ResourceVersion != "20" {
				t.Errorf("unsafe deletion request: %+v %v", options, err)
			}
			if len(options.DryRun) == 1 && options.DryRun[0] == "All" {
				if !deleteFailure.Load() {
					replace.Store(true)
				}
			} else {
				persistent.Add(1)
				w.WriteHeader(500)
				fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","code":500,"reason":"InternalError","message":"PRIVATE write details"}`)
				return
			}
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","code":200,"status":"Success"}`)
		default:
			t.Errorf("unexpected call %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	s := &Server{Cluster: &kube.Connection{Base: upstream.URL}, Mode: "local", Writes: true}
	const input = `{"kind":"LimitRange","action":"delete","name":"caps","targetUid":"range-one","targetRevision":"20"}`
	deleteFailure.Store(true)
	got := policyRequest(t, s, "POST", policyChangePath, input, "", "")
	var review struct {
		Token   string
		Expires int
	}
	if err := json.Unmarshal(got.Body.Bytes(), &review); err != nil || got.Code != 200 || review.Token == "" || persistent.Load() != 0 {
		t.Fatalf("expected deletion review, got %d %s (%v)", got.Code, got.Body, err)
	}
	confirm := fmt.Sprintf(`%s,"confirm":{"name":"caps","token":%q,"expires":%d}}`, strings.TrimSuffix(input, "}"), review.Token, review.Expires)
	deleteFailure.Store(false)
	got = policyRequest(t, s, "POST", policyChangePath, confirm, "", "")
	if got.Code != 409 || persistent.Load() != 0 {
		t.Fatalf("deletion was not blocked after replacement during dry run: %d %s", got.Code, got.Body)
	}
	deleteFailure.Store(true)
	replace.Store(false)
	got = policyRequest(t, s, "POST", policyChangePath, confirm, "", "")
	if got.Code != 500 || persistent.Load() != 1 || strings.Contains(got.Body.String(), "PRIVATE") || strings.Contains(got.Body.String(), "accepted") {
		t.Fatalf("write failure was not handled safely: %d %s", got.Code, got.Body)
	}
}

func TestPolicyInventoryCancelsBothUpstreamReads(t *testing.T) {
	started, stopped := make(chan struct{}, 2), make(chan struct{}, 2)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
		stopped <- struct{}{}
	}))
	defer upstream.Close()
	s := &Server{Cluster: &kube.Connection{Base: upstream.URL}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	r := httptest.NewRequestWithContext(ctx, http.MethodGet, policyReadPath, nil)
	go func() { done <- s.readNamespacePolicies(httptest.NewRecorder(), r, upstream.Client()) }()
	for range 2 {
		select {
		case <-started:
		case <-ctx.Done():
			t.Fatal("both Kubernetes list calls did not start")
		}
	}
	cancel()
	if err := <-done; err != context.Canceled {
		t.Fatalf("expected cancellation, got %v", err)
	}
	for range 2 {
		select {
		case <-stopped:
		case <-time.After(time.Second):
			t.Fatal("Kubernetes list call did not stop on cancellation")
		}
	}
}
