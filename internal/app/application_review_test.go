package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestApplicationConfirmation(t *testing.T) {
	for _, mode := range []string{"accepted", "denied", "lost"} {
		t.Run(mode, func(t *testing.T) {
			f := applicationFixture(t)
			archive := []byte("offline test")
			f.pkg.Lock.ArchiveDigest = "sha256:" + deskDigest(archive)
			f.pkg.Template.Spec.Distribution.ArchiveDigest = f.pkg.Lock.ArchiveDigest
			dir := t.TempDir()
			f.approve(t, dir)
			var flags plannerFlags
			var override atomic.Bool
			var calls, writes atomic.Int32
			var owner *u.Unstructured
			var mu sync.Mutex
			upstream := plannerUpstream(t, &flags, &calls, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.Method == "POST" {
					writes.Add(1)
					if mode == "denied" {
						w.WriteHeader(403)
						fmt.Fprint(w, `{"kind":"Status","status":"Failure","reason":"Forbidden","code":403}`)
						return
					}
					owner = &u.Unstructured{}
					if err := json.NewDecoder(r.Body).Decode(owner); err != nil {
						t.Error(err)
						return
					}
					owner.SetUID("owned")
					if driver, _, _ := u.NestedString(owner.Object, "spec", "driver"); driver != "secret" {
						t.Error("review K3s default Helm storage driver explicitly")
					}
					if mode == "lost" {
						w.WriteHeader(500)
						return
					}
					w.WriteHeader(201)
					json.NewEncoder(w).Encode(owner)
					return
				}
				if strings.Contains(r.URL.Path, "helmchartconfigs") {
					if override.Load() {
						fmt.Fprint(w, `{"kind":"HelmChartConfig","apiVersion":"helm.cattle.io/v1"}`)
						return
					}
				} else if owner != nil {
					json.NewEncoder(w).Encode(owner)
					return
				}
				w.WriteHeader(404)
				fmt.Fprint(w, `{"kind":"Status","status":"Failure","reason":"NotFound","code":404}`)
			})
			defer upstream.Close()
			path := filepath.Join(t.TempDir(), "journal")
			open := func() *Server {
				desk, activity, err := OpenDesk(path, "", "")
				if err != nil {
					t.Fatal(err)
				}
				return &Server{ClusterName: "fixture", Cluster: &kube.Connection{Base: upstream.URL}, Mode: "local", Writes: true, ApplicationPolicyDir: dir, Desk: desk, Activity: activity}
			}
			s := open()
			engine := &installationEngine{server: s, resolver: f}
			prepared, err := s.prepareApplication(t.Context(), kube.NewClients(upstream.URL, upstream.Client()), f, "media", f.in)
			if err != nil || prepared.assessment.PlanDigest == "" {
				t.Fatal(err, prepared.assessment.Blockers)
			}
			invoke := func(body any, confirm bool, want int, dst any) {
				t.Helper()
				data, _ := json.Marshal(body)
				req := httptest.NewRequest("POST", "/change", bytes.NewReader(data))
				req.SetPathValue("ns", "media")
				w := httptest.NewRecorder()
				err := engine.change(confirm)(w, req, upstream.Client())
				if err != nil {
					fail(w, err)
				}
				if w.Code != want || dst != nil && json.Unmarshal(w.Body.Bytes(), dst) != nil {
					t.Fatalf("expected %d got %d %s", want, w.Code, w.Body.String())
				}
			}
			request := client.ApplicationReviewRequest{Intent: f.in, PlanDigest: prepared.assessment.PlanDigest}
			invoke(request, false, 503, nil)
			engine.qualify = func(context.Context, *kube.Clients, preparedApplication, client.ApplicationIntent) (controllerInput, error) {
				return controllerInput{archive, "docker.io/rancher/klipper-helm@sha256:" + strings.Repeat("a", 64)}, nil
			}
			override.Store(true)
			invoke(request, false, 409, nil)
			override.Store(false)
			var review client.ApplicationReview
			invoke(request, false, 200, &review)
			if review.ReviewToken == "" || len(review.Objects) != 3 || len(review.RetainClaims) != 2 {
				t.Fatal("incomplete review")
			}
			in := client.ApplicationConfirmation{Intent: f.in, ConfirmationName: f.in.Name, PlanDigest: request.PlanDigest, ReviewToken: review.ReviewToken, IdempotencyKey: deskID()}
			forged := in
			forged.PlanDigest = "sha256:" + strings.Repeat("f", 64)
			invoke(forged, true, 409, nil)
			forged = in
			forged.Intent.Access = []client.ApplicationAccess{{Endpoint: "web", Audience: "public"}}
			invoke(forged, true, 409, nil)
			flags.replaced.Store(true)
			invoke(in, true, 409, nil)
			flags.replaced.Store(false)
			f.root = "replaced"
			engine.resolver = f
			invoke(in, true, 409, nil)
			f.root = "root"
			f.grant.Signer = "revoked"
			engine.resolver = f
			invoke(in, true, 409, nil)
			f.grant.Signer = "authorized"
			engine.resolver = f
			if writes.Load() != 0 {
				t.Fatal("write before valid confirmation")
			}
			var op client.ApplicationOperation
			invoke(in, true, 202, &op)
			if writes.Load() != 1 || op.Id == "" {
				t.Fatal("no acceptance")
			}
			if mode == "denied" && op.State != "denied" || mode == "lost" && op.State != "unknown" || mode == "accepted" && op.State != "reconciling" {
				t.Fatal(op.State)
			}
			if err := s.Desk.Close(); err != nil {
				t.Fatal(err)
			}
			engine = &installationEngine{server: open(), resolver: f}
			defer engine.server.Desk.Close()
			var retry client.ApplicationOperation
			invoke(in, true, 202, &retry)
			if op.Id != retry.Id || writes.Load() != 1 {
				t.Fatal("redispatch after restart")
			}
			if mode == "denied" {
				engine.qualify = func(context.Context, *kube.Clients, preparedApplication, client.ApplicationIntent) (controllerInput, error) {
					return controllerInput{archive, "docker.io/rancher/klipper-helm@sha256:" + strings.Repeat("a", 64)}, nil
				}
				invoke(request, false, 409, nil)
				request.RecoverOperation = op.Id
				invoke(request, false, 200, &review)
				in.RecoverOperation = op.Id
				in.IdempotencyKey = deskID()
				in.ReviewToken = review.ReviewToken
				invoke(in, true, 202, &retry)
				if retry.Id == op.Id || writes.Load() != 2 {
					t.Fatal("explicit recovery failed")
				}
				return
			}
			observe := func(state string) {
				t.Helper()
				req := httptest.NewRequest("GET", "/operations/"+op.Id, nil)
				req.SetPathValue("ns", "media")
				req.SetPathValue("id", op.Id)
				w := httptest.NewRecorder()
				err := engine.read(w, req, upstream.Client())
				var current client.ApplicationOperation
				if err != nil || json.Unmarshal(w.Body.Bytes(), &current) != nil || current.State != state || current.UID != "owned" {
					t.Fatal(err, w.Body.String())
				}
			}
			engine.server.Writes = false
			observe("reconciling")
			checkBlocked := func(uid string) {
				t.Helper()
				req := httptest.NewRequest("GET", "/operations/"+op.Id+"/update-plan?uid="+uid, nil)
				req.SetPathValue("ns", "media")
				req.SetPathValue("id", op.Id)
				before := writes.Load()
				w := httptest.NewRecorder()
				if err := engine.updatePlan(w, req, upstream.Client()); err == nil || writes.Load() != before || w.Body.Len() != 0 || w.Header().Get("Cache-Control") != "private, no-store" {
					t.Fatal("unverified update escaped the read boundary")
				}
			}
			checkBlocked("")
			checkBlocked("wrong-owner")
			checkBlocked("owned")
			override.Store(true)
			observe("investigate")
			checkBlocked("owned")
			override.Store(false)
			mu.Lock()
			owner.SetUID("replaced")
			mu.Unlock()
			observe("investigate")
		})
	}
}
