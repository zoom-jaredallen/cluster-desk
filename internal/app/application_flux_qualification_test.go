package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
)

func TestSignedFluxQualification(t *testing.T) {
	f := applicationFixture(t)
	archive := []byte("verified layer")
	digest := "sha256:" + deskDigest(archive)
	pin := "sha256:" + strings.Repeat("a", 64)
	installer := "ghcr.io/fluxcd/helm-controller@" + pin
	f.grant.Reconciler = "flux"
	f.grant.InstallerRole = ""
	f.grant.Flux = &fluxProfile{Source: "chart", SourceUID: "source", Account: "installer", AccountUID: "account", URL: "oci://ghcr.io/example/chart", Manifest: pin, Archive: digest}
	_, src, _ := f.Resolve(t.Context(), catalog.ApplicationIdentity{Digest: f.in.Package.Digest})
	s := &Server{ApplicationPolicyDir: t.TempDir()}
	snap := installationSnapshot{Kubernetes: "v1.36.3+k3s1", Capabilities: pin, FluxControllers: pin}
	for _, test := range []string{"pinned", "git", "privileged", "wrong layer", "wrong signer format", "changed controllers", "unbound", "wrong image", "default account"} {
		t.Run(test, func(t *testing.T) {
			policy := *f.grant.Flux
			p := preparedApplication{source: src, grant: f.grant, archiveDigest: digest, values: []byte("{}"), render: f.render}
			p.grant.Flux = &policy
			snapshot := snap
			signed := []string{installer}
			switch test {
			case "git":
				policy.Git = true
			case "privileged":
				p.grant.InstallerRole = "cluster-admin"
			case "wrong layer":
				policy.Archive = pin
			case "wrong signer format":
				signed = nil
			case "unbound":
				snapshot.FluxControllers = ""
			case "wrong image":
				signed = []string{fixtureInstaller}
			case "default account":
				policy.Account = "default"
			}
			stageQualification(t, s, p, f.in, archive, snapshot, pin, signed...)
			if test == "changed controllers" {
				snapshot.FluxControllers = digest
			}
			got, proof, err := s.qualifiedInput(p, f.in, snapshot)
			if test == "pinned" {
				if err != nil || proof == "" || got.image != installer || string(got.archive) != string(archive) {
					t.Fatal(err)
				}
			} else if err == nil {
				t.Fatal("unexpected authorization")
			}
		})
	}
}

func TestFluxRejectsExcessInstallerRights(t *testing.T) {
	for _, mode := range []string{"scoped", "rbac", "foreign", "controller", "unknown"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req auth.SubjectAccessReview
				if r.Method != "POST" || !strings.HasSuffix(r.URL.Path, "/subjectaccessreviews") || json.NewDecoder(r.Body).Decode(&req) != nil || req.Spec.User != "system:serviceaccount:media:installer" {
					t.Error("unexpected request")
					w.WriteHeader(403)
					return
				}
				attr := req.Spec.ResourceAttributes
				allowed := mode == "rbac" && attr.Resource == "rolebindings" || mode == "foreign" && attr.Namespace == "kube-system" || mode == "controller" && attr.Resource == "helmreleases"
				w.Header().Set("Content-Type", "application/json")
				if mode == "unknown" {
					fmt.Fprint(w, `{"status":{"evaluationError":"unavailable"}}`)
					return
				}
				fmt.Fprintf(w, `{"status":{"allowed":%t}}`, allowed)
			}))
			defer server.Close()
			p := fluxProfile{Account: "installer"}
			err := p.checkScope(t.Context(), kube.NewClients(server.URL, server.Client()), "media")
			if (err == nil) != (mode == "scoped") {
				t.Fatal("unexpected installer scope", err)
			}
		})
	}
}
