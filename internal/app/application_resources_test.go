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
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	core "k8s.io/api/core/v1"
)

func TestProvisionedSecret(t *testing.T) {
	ctx := context.Background()
	var calls int
	var password []byte
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/namespaces/media/secrets" {
			t.Errorf("unexpected resource access")
			w.WriteHeader(400)
			return
		}
		calls++
		var secret core.Secret
		if json.NewDecoder(r.Body).Decode(&secret) != nil || secret.Immutable == nil || !*secret.Immutable || secret.Name != "admin" || string(secret.Data["admin-user"]) != "admin" || len(secret.Data["admin-password"]) < 32 {
			t.Error("invalid secret")
		}
		password = secret.Data["admin-password"]
		secret.UID = "secret-uid"
		secret.ResourceVersion = "7"
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(secret)
	}))
	defer up.Close()
	api, err := kube.NewClients(up.URL, up.Client()).CoreV1()
	if err != nil {
		t.Fatal(err)
	}
	desk, activity, err := OpenDesk(filepath.Join(t.TempDir(), "desk.db"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	f := applicationFixture(t)
	g := f.grant
	g.Attachments = map[string]applicationAttachment{"keys": {Kind: "Secret", Name: "admin", UID: "create", Revision: "create", Keys: []string{"admin-user", "admin-password"}}}
	g.Provision = map[string]applicationResourceRule{"keys": {Kind: "Secret", Name: "admin"}}
	scope := applicationScope{Cluster: g.Cluster, Namespace: g.Namespace, NamespaceUID: g.NamespaceUID, Actor: "admin", Mode: "local"}
	s := &Server{Activity: activity}
	if _, ok := s.bindProvisioned(g); ok {
		t.Fatal("uncreated resource")
	}
	for range 2 {
		if err := s.createResource(ctx, api, scope, g, "keys", client.ApplicationVolumeOption{}); err != nil {
			t.Fatal(err)
		}
	}
	bound, ok := s.bindProvisioned(g)
	if !ok || calls != 1 || bound.Attachments["keys"].UID != "secret-uid" || bound.Attachments["keys"].Revision != "7" || g.Attachments["keys"].UID != "create" {
		t.Fatal("lost or unpinned resource")
	}
	raw, _ := json.Marshal(bound)
	if bytes.Contains(raw, password) {
		t.Fatal("secret disclosure")
	}
	g.NamespaceUID = "replacement"
	if _, ok := s.bindProvisioned(g); ok {
		t.Fatal("cross-namespace reuse")
	}
}

func TestProvisioningPolicy(t *testing.T) {
	f := applicationFixture(t)
	p, _ := f.pkg.Template.Profile(f.in.Profile)
	g := f.grant
	g.ClaimUIDs["config"] = "create"
	rule := applicationResourceRule{Kind: "PersistentVolumeClaim", Name: "settings", Volumes: []applicationVolumeRule{{Class: applicationDelayedClaim{Class: "ssd", ClassUID: "disk", Provisioner: "lab.local/ssd"}, SizeGi: 8}}}
	g.Provision = map[string]applicationResourceRule{"config": rule}
	if !g.validProvision(p) {
		t.Fatal("explicit writable volume")
	}
	rule.Name = "default"
	rule.Volumes[0].Class.ClassUID = ""
	g.Provision["config"] = rule
	if g.validProvision(p) {
		t.Fatal("unbound class")
	}
	g.Provision = map[string]applicationResourceRule{"media": rule}
	if g.validProvision(p) {
		t.Fatal("read only volume")
	}
	g.Provision = map[string]applicationResourceRule{"keys": {Kind: "Secret", Name: "admin"}}
	g.Attachments = map[string]applicationAttachment{"keys": {Kind: "Secret", Name: "admin", UID: "create", Revision: "create", Keys: []string{"admin-password"}}}
	if g.validProvision(p) {
		t.Fatal("undeclared secret")
	}
	p.Credentials = []a.Credential{{ID: "keys", Sources: []string{"existingSecret"}, RequiredKeys: []string{"admin-password"}, RetainOnUninstall: true}}
	g.ClaimUIDs["config"] = "settings"
	if !g.validProvision(p) {
		t.Fatal("credential binding")
	}
	g.Reconciler = "flux"
	if g.validProvision(p) {
		t.Fatal("unexpected controller")
	}
}

func TestSignedResourceReview(t *testing.T) {
	var occupied, changed atomic.Bool
	var created atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/version":
			fmt.Fprint(w, `{"gitVersion":"v1.37.3+k3s1"}`)
		case "/api", "/apis":
			items := `{"metadata":{},"versions":[{"version":"v1","freshness":"Current","resources":[{"responseKind":{"kind":"Service"}}]}]}`
			if r.URL.Path == "/apis" {
				items = `{"metadata":{"name":"apps"},"versions":[{"version":"v1","freshness":"Current","resources":[{"responseKind":{"kind":"Deployment"}}]}]},{"metadata":{"name":"helm.cattle.io"},"versions":[{"version":"v1","freshness":"Current","resources":[{"responseKind":{"kind":"HelmChart"}}]}]}`
			}
			fmt.Fprintf(w, `{"kind":"APIGroupDiscoveryList","apiVersion":"apidiscovery.k8s.io/v2","items":[%s]}`, items)
		case "/api/v1/namespaces/media":
			fmt.Fprint(w, `{"metadata":{"name":"media","uid":"ns"},"status":{"phase":"Active"}}`)
		case "/apis/storage.k8s.io/v1/storageclasses/ssd":
			uid := "disk"
			if changed.Load() {
				uid = "replacement"
			}
			fmt.Fprintf(w, `{"kind":"StorageClass","apiVersion":"storage.k8s.io/v1","metadata":{"name":"ssd","uid":"%s","resourceVersion":"2"},"provisioner":"lab.local/ssd","volumeBindingMode":"WaitForFirstConsumer"}`, uid)
		case "/api/v1/namespaces/media/persistentvolumeclaims/settings":
			if occupied.Load() {
				fmt.Fprint(w, `{"metadata":{"name":"settings","uid":"foreign"}}`)
				return
			}
			if created.Load() > 0 {
				fmt.Fprint(w, `{"kind":"PersistentVolumeClaim","apiVersion":"v1","metadata":{"name":"settings","namespace":"media","uid":"allocated","resourceVersion":"11"},"spec":{"storageClassName":"ssd","resources":{"requests":{"storage":"8Gi"}}}}`)
				return
			}
			w.WriteHeader(404)
			fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","reason":"NotFound","code":404}`)
		case "/api/v1/namespaces/media/persistentvolumeclaims":
			var pvc core.PersistentVolumeClaim
			created.Add(1)
			if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&pvc) != nil || pvc.Name != "settings" || pvc.Spec.StorageClassName == nil || *pvc.Spec.StorageClassName != "ssd" || pvc.Spec.Resources.Requests.Storage().String() != "8Gi" {
				t.Error("invalid volume")
			}
			pvc.UID = "allocated"
			pvc.ResourceVersion = "10"
			json.NewEncoder(w).Encode(pvc)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer up.Close()
	f := applicationFixture(t)
	archive := []byte("chart")
	f.pkg.Lock.ArchiveDigest = "sha256:" + deskDigest(archive)
	f.grant.ClaimUIDs["config"] = "create"
	class := applicationDelayedClaim{Class: "ssd", ClassUID: "disk", Provisioner: "lab.local/ssd"}
	f.grant.Provision = map[string]applicationResourceRule{"config": {Kind: "PersistentVolumeClaim", Name: "settings", Volumes: []applicationVolumeRule{{Class: class, SizeGi: 8, Delayed: true}, {Class: class, SizeGi: 12, Delayed: true}}}}
	dir := t.TempDir()
	f.approve(t, dir)
	desk, activity, err := OpenDesk(filepath.Join(t.TempDir(), "journal"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	s := &Server{ClusterName: "fixture", Cluster: &kube.Connection{Base: up.URL}, Mode: "local", Writes: true, ApplicationPolicyDir: dir, Desk: desk, Activity: activity}
	engine := installationEngine{server: s, resolver: f}
	snapshot, err := installationCapabilities(context.Background(), kube.NewClients(up.URL, up.Client()))
	if err != nil {
		t.Fatal(err)
	}
	_, source, _ := f.Resolve(context.Background(), catalog.ApplicationIdentity{Digest: f.in.Package.Digest})
	p := preparedApplication{source: source, grant: f.grant, archiveDigest: f.pkg.Lock.ArchiveDigest, values: []byte("{}"), render: f.render}
	stageQualification(t, s, p, f.in, archive, snapshot, "sha256:"+strings.Repeat("f", 64))
	in := client.ApplicationResourceRequest{Intent: f.in, Volumes: []client.ApplicationVolumeOption{}}
	delete(in.Intent.Answers, "config")
	run := func(want bool) client.ApplicationResourceReview {
		t.Helper()
		raw, _ := json.Marshal(in)
		req := httptest.NewRequest("POST", "/api/v1/namespaces/media/management/app-installs/resources", bytes.NewReader(raw))
		req.SetPathValue("ns", "media")
		w := httptest.NewRecorder()
		err := engine.resources(w, req, up.Client())
		if (err == nil) != want {
			t.Fatalf("want %v, got %v", want, err)
		}
		var result client.ApplicationResourceReview
		if want && json.Unmarshal(w.Body.Bytes(), &result) != nil {
			t.Fatal("invalid response")
		}
		return result
	}
	occupied.Store(true)
	run(false)
	occupied.Store(false)
	review := run(true)
	if len(review.Resources) != 1 || len(review.Resources[0].Options) != 2 || review.ReviewToken == "" || created.Load() != 0 {
		t.Fatal("bad review")
	}
	in.ReviewToken = review.ReviewToken
	in.Volumes = []client.ApplicationVolumeOption{review.Resources[0].Options[1]}
	run(false)
	in.Volumes = review.Volumes
	changed.Store(true)
	run(false)
	changed.Store(false)
	if created.Load() != 0 {
		t.Fatal("review drift wrote a volume")
	}
	got := run(true)
	if created.Load() != 1 || got.Resources[0].UID != "allocated" {
		t.Fatal("missing claim UID")
	}
	run(false)
	in.ReviewToken = ""
	if run(true).Resources[0].UID != "allocated" || created.Load() != 1 {
		t.Fatal("retry lost claim")
	}
	occupied.Store(true)
	run(false)
	occupied.Store(false)
	p.grant, _ = s.bindProvisioned(f.grant)
	if p.grant.Delayed["config"] != class || p.grant.ClaimUIDs["config"] != "allocated" {
		t.Fatal("not bound to creation")
	}
	if _, _, err = s.qualifiedInput(p, f.in, snapshot); err != nil {
		t.Fatal(err)
	}
	p.grant.ClaimUIDs["config"] = "another"
	if _, _, err = s.qualifiedInput(p, f.in, snapshot); err == nil {
		t.Fatal("changed UID accepted")
	}
}
