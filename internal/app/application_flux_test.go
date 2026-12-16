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
	"sync/atomic"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func TestApplicationImmutableFlux(t *testing.T) {
	pin := "sha256:" + strings.Repeat("a", 64)
	archive := "sha256:" + strings.Repeat("b", 64)
	p := fluxProfile{Source: "pinned", SourceUID: "source", Account: "installer", AccountUID: "uid", URL: "oci://ghcr.io/fixture/chart", Manifest: pin, Archive: archive}
	obj := &u.Unstructured{Object: map[string]any{
		"metadata": map[string]any{"name": "pinned", "uid": "source", "generation": int64(2), "namespace": "media"},
		"spec":     map[string]any{"url": p.URL, "ref": map[string]any{"digest": pin}, "layerSelector": map[string]any{"operation": "copy", "mediaType": helmLayer}},
		"status":   map[string]any{"observedGeneration": int64(2), "conditions": []any{map[string]any{"type": "Ready", "status": "True", "observedGeneration": int64(2)}}, "artifact": map[string]any{"digest": archive, "revision": "1.0.0@" + pin}},
	}}
	if !p.matches(obj, "media") {
		t.Fatal("pinned chart failed")
	}
	for _, path := range []string{"spec.ref.digest", "spec.ref.tag", "spec.layerSelector.operation", "spec.url", "status.artifact.digest", "status.artifact.revision", "metadata.uid", "metadata.namespace", "status.observedGeneration"} {
		changed := obj.DeepCopy()
		if err := u.SetNestedField(changed.Object, "other", strings.Split(path, ".")...); err != nil {
			t.Fatal(err)
		}
		if p.matches(changed, "media") {
			t.Fatal("accepted drift", path)
		}
	}
	spec, err := p.release("media", "test", []byte(`{"enabled":true}`))
	if err != nil || spec["serviceAccountName"] != "installer" || spec["chart"] != nil || spec["valuesFrom"] != nil {
		t.Fatal("unexpected HelmRelease")
	}
	rec := applicationRecord{Scope: applicationScope{Namespace: "media"}, Flux: &p, SpecDigest: a.Digest(spec)}
	rec.Operation.Name = "test"
	rec.Operation.Id = "operation"
	release := controllerObject(rec, spec)
	release.SetUID("owner")
	release.SetGeneration(2)
	if inspectFluxRelease(rec, release).Operation.State != "reconciling" {
		t.Fatal("premature ready")
	}
	for _, kind := range []string{"Failed", "Stalled"} {
		release.Object["status"] = map[string]any{"conditions": []any{map[string]any{"type": kind, "status": "True", "observedGeneration": int64(2)}}}
		if inspectFluxRelease(rec, release).Operation.State != "failed" {
			t.Error("did not preserve failure", kind)
		}
	}
	release.Object["status"] = map[string]any{"observedGeneration": int64(2), "lastAttemptedRevisionDigest": "different", "conditions": []any{map[string]any{"type": "Ready", "status": "True", "observedGeneration": int64(2)}}}
	if inspectFluxRelease(rec, release).Operation.State != "investigate" {
		t.Fatal("unexpected controller bytes")
	}
}

func TestApplicationFluxHandoff(t *testing.T) {
	for _, git := range []bool{true, false} {
		t.Run(fmt.Sprintf("git=%v", git), func(t *testing.T) {
			f := applicationFixture(t)
			archive := []byte("immutable chart")
			pin := "sha256:" + strings.Repeat("a", 64)
			digest := "sha256:" + deskDigest(archive)
			f.pkg.Lock.ArchiveDigest = digest
			d := &f.pkg.Template.Spec.Distribution
			d.ArchiveDigest = digest
			d.Repository = "oci://ghcr.io/fixture"
			d.ManifestDigest = pin
			f.grant.Reconciler = "flux"
			f.grant.InstallerRole = ""
			policy := &fluxProfile{Source: "pinned", SourceUID: "source", Account: "installer", AccountUID: "installer-uid", URL: d.Repository + "/" + d.Name, Manifest: pin, Archive: digest, Git: git}
			f.grant.Flux = policy
			dir := t.TempDir()
			f.approve(t, dir)
			var flags plannerFlags
			var calls, writes atomic.Int32
			var deny atomic.Bool
			var owner atomic.Pointer[u.Unstructured]
			upstream := plannerUpstream(t, &flags, &calls, func(w http.ResponseWriter, r *http.Request) {
				switch {
				case strings.Contains(r.URL.Path, "/ocirepositories/"):
					fmt.Fprintf(w, `{"apiVersion":"source.toolkit.fluxcd.io/v1","kind":"OCIRepository","metadata":{"generation":2,"name":"pinned","namespace":"media","uid":"source"},"spec":{"url":%q,"ref":{"digest":%q},"layerSelector":{"mediaType":%q,"operation":"copy"}},"status":{"observedGeneration":2,"conditions":[{"type":"Ready","status":"True","observedGeneration":2}],"artifact":{"digest":%q,"revision":%q}}}`, policy.URL, pin, helmLayer, digest, pin)
				case strings.HasSuffix(r.URL.Path, "/serviceaccounts/installer"):
					fmt.Fprint(w, `{"metadata":{"name":"installer","uid":"installer-uid","resourceVersion":"5"}}`)
				case strings.HasSuffix(r.URL.Path, "/subjectaccessreviews"):
					fmt.Fprintf(w, `{"status":{"allowed":%t}}`, !deny.Load())
				case strings.HasSuffix(r.URL.Path, "/helmreleases") && r.Method == "POST":
					writes.Add(1)
					var release u.Unstructured
					if json.NewDecoder(r.Body).Decode(&release) != nil || release.GetKind() != "HelmRelease" {
						t.Error("bad release")
						return
					}
					release.SetUID("release-uid")
					owner.Store(&release)
					w.WriteHeader(201)
					json.NewEncoder(w).Encode(&release)
				case strings.HasSuffix(r.URL.Path, "/helmreleases/test"):
					if obj := owner.Load(); obj != nil {
						json.NewEncoder(w).Encode(obj)
						return
					}
					w.WriteHeader(404)
					fmt.Fprint(w, `{"kind":"Status","status":"Failure","reason":"NotFound","code":404}`)
				default:
					t.Errorf("unexpected upstream path %s", r.URL.Path)
					w.WriteHeader(500)
				}
			})
			defer upstream.Close()
			desk, activity, err := OpenDesk(filepath.Join(dir, "journal"), "", "")
			if err != nil {
				t.Fatal(err)
			}
			defer desk.Close()
			s := &Server{ClusterName: "fixture", Cluster: &kube.Connection{Base: upstream.URL}, Mode: "local", Writes: true, ApplicationPolicyDir: dir, Desk: desk, Activity: activity}
			engine := installationEngine{server: s, resolver: f, qualify: func(context.Context, *kube.Clients, preparedApplication, client.ApplicationIntent) (controllerInput, error) {
				return controllerInput{archive, "fixture-controller"}, nil
			}}
			c := upstream.Client()
			prepared, err := s.prepareApplication(t.Context(), kube.NewClients(upstream.URL, c), f, "media", f.in)
			if err != nil || prepared.assessment.PlanDigest == "" {
				t.Fatal(err, prepared.assessment.Blockers)
			}
			invoke := func(body any, confirm bool, dst any) error {
				b, _ := json.Marshal(body)
				req := httptest.NewRequest("POST", "/change", bytes.NewReader(b))
				req.SetPathValue("ns", "media")
				w := httptest.NewRecorder()
				if e := engine.change(confirm)(w, req, c); e != nil {
					return e
				}
				return json.Unmarshal(w.Body.Bytes(), dst)
			}
			var review client.ApplicationReview
			if err := invoke(client.ApplicationReviewRequest{Intent: f.in, PlanDigest: prepared.assessment.PlanDigest}, false, &review); err != nil {
				t.Fatal(err)
			}
			in := client.ApplicationConfirmation{Intent: f.in, PlanDigest: prepared.assessment.PlanDigest, ConfirmationName: f.in.Name, ReviewToken: review.ReviewToken, IdempotencyKey: deskID()}
			var op, retry client.ApplicationOperation
			deny.Store(true)
			if err := invoke(in, true, &op); err == nil || writes.Load() != 0 {
				t.Fatal("ignored installer denial")
			}
			deny.Store(false)
			if err := invoke(in, true, &op); err != nil {
				t.Fatal(err)
			}
			if err := invoke(in, true, &retry); err != nil || retry.Id != op.Id || op.Proposal != retry.Proposal {
				t.Fatal(err, "retry")
			}
			if git {
				if writes.Load() != 0 || op.State != "pendingGit" || op.Delivery != "git" || op.Proposal == "" {
					t.Fatal("Git handoff must not dispatch")
				}
				var release u.Unstructured
				if json.Unmarshal([]byte(op.Proposal), &release) != nil || release.GetAnnotations()[operationMarker] != op.Id {
					t.Fatal("missing operation marker")
				}
				release.SetUID("release-uid")
				owner.Store(&release)
				var replay client.ApplicationOperation
				if err := invoke(in, true, &replay); err != nil || replay.Id != op.Id || replay.UID != "release-uid" || writes.Load() != 0 {
					t.Fatal("replay after Git applied the release", err)
				}
			} else if writes.Load() != 1 || op.State != "reconciling" || op.Proposal != "" {
				t.Fatal("direct confirmation")
			}
			req := httptest.NewRequest("GET", "/read", nil)
			req.SetPathValue("ns", "media")
			req.SetPathValue("id", op.Id)
			w := httptest.NewRecorder()
			if err := engine.read(w, req, c); err != nil {
				t.Fatal(err)
			}
			var observed client.ApplicationOperation
			if json.Unmarshal(w.Body.Bytes(), &observed) != nil || observed.UID != "release-uid" || observed.State != "reconciling" || observed.Proposal != "" {
				t.Fatal("unverified handoff", w.Body.String())
			}
		})
	}
}
