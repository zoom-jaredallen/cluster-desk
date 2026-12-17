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
	apps "k8s.io/api/apps/v1"
	auth "k8s.io/api/authorization/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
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

func TestFluxControllerBinding(t *testing.T) {
	for _, mode := range []string{"ready", "args", "pod-sidecar", "init", "token", "debug", "not-ready", "wrong-status", "foreign-owner", "mixed-revision", "scaled"} {
		t.Run(mode, func(t *testing.T) {
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				name := "helm-controller"
				if strings.Contains(r.URL.String(), "source-controller") {
					name = "source-controller"
				}
				bad := name == "source-controller"
				image := "ghcr.io/fluxcd/" + name + ":v1"
				spec := core.PodSpec{ServiceAccountName: name, Containers: []core.Container{{Name: "manager", Image: image, Args: []string{"--watch-all-namespaces=true"}}}}
				metaFor := func(n string) meta.ObjectMeta {
					return meta.ObjectMeta{Name: n, Namespace: "flux-system", UID: types.UID(n), Generation: 1}
				}
				one, two := int32(1), int32(2)
				dep := apps.Deployment{ObjectMeta: metaFor(name), Spec: apps.DeploymentSpec{Replicas: &one, Template: core.PodTemplateSpec{Spec: spec}}, Status: apps.DeploymentStatus{ObservedGeneration: 1, Replicas: 1, AvailableReplicas: 1, UpdatedReplicas: 1, ReadyReplicas: 1}}
				rs := apps.ReplicaSet{ObjectMeta: metaFor(name + "-rev"), Spec: apps.ReplicaSetSpec{Template: dep.Spec.Template}}
				rs.OwnerReferences = []meta.OwnerReference{*meta.NewControllerRef(&dep, apps.SchemeGroupVersion.WithKind("Deployment"))}
				pod := core.Pod{ObjectMeta: metaFor(name + "-pod"), Spec: *spec.DeepCopy(), Status: core.PodStatus{Phase: core.PodRunning, Conditions: []core.PodCondition{{Type: core.PodReady, Status: core.ConditionTrue}}, ContainerStatuses: []core.ContainerStatus{{Name: "manager", Ready: true, ImageID: "ghcr.io/fluxcd/" + name + "@sha256:" + strings.Repeat("b", 64), State: core.ContainerState{Running: &core.ContainerStateRunning{}}}}}}
				pod.OwnerReferences = []meta.OwnerReference{*meta.NewControllerRef(&rs, apps.SchemeGroupVersion.WithKind("ReplicaSet"))}
				if bad {
					switch mode {
					case "args":
						pod.Spec.Containers[0].Args = []string{"--changed"}
					case "token":
						pod.Spec.ServiceAccountName = "other"
					case "pod-sidecar":
						pod.Spec.Containers = append(pod.Spec.Containers, core.Container{})
					case "init":
						pod.Spec.InitContainers = []core.Container{{Name: "helper"}}
					case "debug":
						pod.Spec.EphemeralContainers = []core.EphemeralContainer{{}}
					case "not-ready":
						pod.Status.Conditions[0].Status = core.ConditionFalse
					case "wrong-status":
						pod.Status.ContainerStatuses[0].Name = "other"
					case "foreign-owner":
						rs.OwnerReferences[0].Kind = "Other"
					case "mixed-revision":
						rs.Spec.Template.Spec = *spec.DeepCopy()
						rs.Spec.Template.Spec.Containers[0].Image = "other"
					case "scaled":
						dep.Spec.Replicas = &two
					}
				}
				var result any
				switch {
				case strings.Contains(r.URL.Path, "/deployments/"):
					result = dep
				case strings.Contains(r.URL.Path, "/replicasets/"):
					result = rs
				case strings.HasSuffix(r.URL.Path, "/pods"):
					result = core.PodList{Items: []core.Pod{pod}}
				default:
					w.WriteHeader(404)
					return
				}
				if err := json.NewEncoder(w).Encode(result); err != nil {
					t.Error(err)
				}
			})
			upstream := httptest.NewServer(handler)
			defer upstream.Close()
			_, hash, err := fluxControllers(t.Context(), kube.NewClients(upstream.URL, upstream.Client()))
			if (err == nil) != (mode == "ready") || err == nil && !qualificationDigest.MatchString(hash) {
				t.Fatalf("%s: %v", mode, err)
			}
		})
	}
}
