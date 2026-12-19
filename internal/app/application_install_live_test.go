package app

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"clusterdesk.local/clusterdesk/sdk/marketplace"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Mount a signed root using a disposable publisher independent of the
// operator's qualification key. Resolve and reverify it on every request.
func signedPilot(t *testing.T, f *privateFixture, raw []byte) (*catalog.Discovery, fstest.MapFS, *modules.Registry) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	encode := func(v any) []byte {
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	pin := f.in.Package
	grant := marketplace.Grant{Publisher: pin.Publisher, Repository: pin.Repository, PublicKey: base64.StdEncoding.EncodeToString(pub), Kinds: []string{"application"}, MinimumRevision: 1}
	policy := encode(marketplace.Policy{APIVersion: marketplace.Version, Revoked: []string{}, Grants: []marketplace.Grant{grant}})
	trust, err := marketplace.NewStore(policy)
	if err != nil {
		t.Fatal(err)
	}
	metadata := f.pkg.Template.Metadata
	listing := catalog.Listing{ID: pin.Id, Title: metadata.Title, Categories: metadata.Categories, Versions: []client.ApplicationVersion{{Version: pin.Version, Digest: pin.Digest}}}
	data := encode([]catalog.Listing{listing})
	shard := catalog.Shard{Digest: "sha256:" + deskDigest(data), Count: 1, Size: len(data)}
	root := encode(catalog.ApplicationRoot{APIVersion: catalog.ApplicationRootVersion, Publisher: pin.Publisher, Repository: pin.Repository, Revision: 1, MinHost: "1.0.0", Shards: []catalog.Shard{shard}})
	path := "applications/" + pin.Repository + "/root.json"
	files := fstest.MapFS{
		path:                               {Data: root},
		path + ".sig":                      {Data: []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, root)))},
		"blobs/sha256/" + shard.Digest[7:]: {Data: data},
		"blobs/sha256/" + pin.Digest[7:]:   {Data: raw},
	}
	d := catalog.NewMountedDiscovery(nil, files, trust)
	_, source, err := d.Resolve(t.Context(), catalog.ApplicationIdentity{Publisher: pin.Publisher, Repository: pin.Repository, ID: pin.Id, Version: pin.Version, Digest: pin.Digest})
	if err != nil {
		t.Fatal("signed pilot resolution", err)
	}
	f.grant.Signer = source.Signer
	f.grant.Pin = pin
	// Also load the same signed files through the production directory loader.
	dir := t.TempDir()
	for name, file := range files {
		dst := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, file.Data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	policyFile := filepath.Join(t.TempDir(), "policy.json")
	if err := os.WriteFile(policyFile, policy, 0600); err != nil {
		t.Fatal(err)
	}
	registry, err := modules.NewWithPublishers("", "", policyFile, dir)
	if err != nil || !registry.ApplicationCatalogMounted() {
		t.Fatal("pilot mount", err)
	}
	return d, files, registry
}

// Exercise the server qualification and admission path with test-only trust.
// The harness owns the namespace, disposable PVCs, private proxy
// and UID-guarded teardown.
func TestIsolatedApplicationInstall(t *testing.T) {
	ns := os.Getenv("DESK_PLAN_TEST_NAMESPACE")
	socket := os.Getenv("DESK_PLAN_TEST_SOCKET")
	uid := os.Getenv("DESK_INSTALL_TEST_UID")
	if uid == "" || !strings.HasPrefix(ns, "cd-mkt-check-") || !kube.Label(ns) || socket == "" {
		t.Skip("requires an isolated, disposable installer fixture")
	}
	archive, err := os.ReadFile(filepath.Join(filepath.Dir(socket), "chart.tgz"))
	f := applicationFixture(t)
	expected := "13403bf87bf2e8fed4e637e63170c1145714af70ec8057252b5686ad83f6a8f4"
	healthPath := "http:test-jellyfin:service/proxy/health"
	profile := os.Getenv("DESK_INSTALL_TEST_PROFILE")
	// The historical Flux fixture is opt-in. Never infer delivery from
	// the app name or the presence of Flux APIs on a mixed cluster.
	controller := os.Getenv("DESK_INSTALL_TEST_CONTROLLER")
	legacyFlux := controller == "flux" && profile == "seerr"
	if !legacyFlux && (controller != "" && controller != "k3s" || os.Getenv("DESK_INSTALL_TEST_SOURCE_UID") != "") {
		t.Fatal("unexpected fixture controller or source")
	}
	// Browser qualification always pins the exact source package, including the
	// expected private service. Legacy fixtures retain their historical names.
	extra, expanded := map[string]struct{ digest, service string }{
		"grafana":                 {"a561e66020de803e0f8dce346c4e7841815023d111b3c8906b23e2cc11c51684", "grafana"},
		"headlamp":                {"1d1f59b8256219824762f926ed64b548896c3859be5bc0d7bc6934a27abb7fc5", "headlamp"},
		"victoria-logs-single":    {"2ce3b843ca9b15c28f400a36046a88343c273cca3b8b88ea3bd8ec0cfd666e84", "victoria-logs-single-server"},
		"victoria-metrics-single": {"816d5eb7108ac7c34d5408691de7833e7328e6f5d3b86d4507dc2281e7e334c8", "victoria-metrics-single-server"},
		"jellyfin":                {"98636bc8c23440983685f523918b8e13160d4e8c08c3470cf2980cca99ca4c73", "jellyfin"},
		"stirling-pdf":            {"ffb44c2ada3089930454d2aef8c49dac8b9c0850d3e29b355ae6a081602cb73a", "stirling-pdf-stirling-pdf-chart"},
	}[profile]
	expanded = expanded && os.Getenv("DESK_INSTALL_TEST_BROWSER") == "isolated"
	provision := expanded && profile == "grafana"
	browser := expanded || profile == "emqx" || profile == "renovate" || profile == "rustfs" || profile == "valkey" || profile == "seerr" || profile == "open-webui"
	var resolver *catalog.Discovery
	var registry *modules.Registry
	if profile != "" {
		var pin string
		if expanded {
			pin = extra.digest
			if profile == "jellyfin" && os.Getenv("DESK_TEST_JELLYFIN_NONROOT") == "1" {
				// Separate lab candidate. Do not qualify the root-running Preview package with this result.
				pin = "06a51f15443d3ecddc5aa8e5a172d1ff9285b89702f76606e64845a267b4a818"
			}
			expected = os.Getenv("DESK_INSTALL_TEST_RENDER")
			f.in.Name = profile
			f.in.Access = []client.ApplicationAccess{{Endpoint: "web", Audience: "cluster"}}
			healthPath = "http:" + extra.service + ":http"
			if profile != "jellyfin" {
				delete(f.in.Answers, "media")
				delete(f.grant.ClaimUIDs, "media")
			}
			if profile == "headlamp" {
				delete(f.in.Answers, "config")
				delete(f.grant.ClaimUIDs, "config")
			}
		} else {
			switch profile {
			case "emqx", "open-webui", "seerr", "valkey", "rustfs", "renovate":
				if os.Getenv("DESK_INSTALL_TEST_BROWSER") != "isolated" {
					t.Fatal("explicit browser fixture required")
				}
				delete(f.in.Answers, "media")
				delete(f.grant.ClaimUIDs, "media")
				f.in.Name = profile
				f.in.Access = []client.ApplicationAccess{{Endpoint: "web", Audience: "cluster"}}
				expected = os.Getenv("DESK_INSTALL_TEST_RENDER")
				if profile == "emqx" {
					pin = "db95ce3067840efc30e2364bda64dc37b11753b1b8a594fc63c27f68f1c6e42a"
					f.in.Access = []client.ApplicationAccess{{Endpoint: "broker", Audience: "cluster"}, {Endpoint: "discovery", Audience: "cluster"}}
				} else if profile == "renovate" {
					pin = "45b005d1c8b73bd1086b1a426c5dd22fe8a03143c33603a85e5716f5a465b185"
					f.in.Access = []client.ApplicationAccess{}
					delete(f.in.Answers, "config")
					delete(f.grant.ClaimUIDs, "config")
				} else if profile == "rustfs" {
					pin = "15dffdd9fbff2749dae3b1ff9bf6a9e7178fe436ff431ece9e059fbd14c9e2ba"
					f.in.Access[0].Endpoint = "s3"
					f.in.Answers["logs"] = client.ApplicationAnswer{Name: "logs"}
				} else if profile == "valkey" {
					pin = "9c6be81c7bc6e3fca4dd9f3b12f5e8d862342c52f48de423e39f517dc22adeac"
					f.in.Access[0].Endpoint = "database"
				} else if profile == "seerr" {
					pin = "70ed2d51d48124d73ae09dd9f50699f4e7a2e63eefaa12907921c2f9c2abf79d"
					if legacyFlux {
						pin = "d45bee10afe524bfc672dbd3c697a75bb6da8ba9f2574dbb90cba54a236faa28"
					}
					healthPath = "http:seerr-seerr-chart:http/proxy/api/v1/settings/public"
				} else {
					pin = "d13e39c77c66070b5234020722ac56d36e1b2f475e48b5ba91f5d8520013f5b3"
					healthPath = "http:open-webui:http/proxy/health"
				}
			case "jellyfin":
				pin = "98636bc8c23440983685f523918b8e13160d4e8c08c3470cf2980cca99ca4c73"
			case "stirling-pdf":
				pin = "ffb44c2ada3089930454d2aef8c49dac8b9c0850d3e29b355ae6a081602cb73a"
				expected = "6d406530045fb183c1201a54085c990fc536d4d4e77195203996f752321a30f3"
				delete(f.in.Answers, "media")
				delete(f.grant.ClaimUIDs, "media")
				healthPath = "http:test-stirling-pdf-chart:http/proxy/api/v1/info/status"
			case "plex":
				pin = "f8da000d06f848c0d11b836012f86bfaf8cb93802a9b934ac565fc61c8c48f75"
				expected = "f99efe99f6df9a1885a725d964a4c1ddd825ce569f005484dc9c76b815881436"
				healthPath = "http:test-plex-media-server:pms/proxy/identity"
			default:
				t.Fatal("unknown test application")
			}
		}
		raw, e := os.ReadFile(filepath.Join(filepath.Dir(socket), "package.json"))
		f.pkg = catalog.VerifiedApplication{}
		if e != nil || deskDigest(raw) != pin || a.Decode(raw, &f.pkg) != nil {
			t.Fatal("unexpected candidate input")
		}
		f.in.Package.Id = profile
		f.in.Package.Version = f.pkg.Template.Metadata.Version
		f.in.Package.Digest = "sha256:" + pin
		f.grant.Pin = f.in.Package
		f.in.Profile = f.pkg.Template.Spec.Deployment.Profiles[0].ID
		f.grant.Profile = f.in.Profile
		_, _, registry = signedPilot(t, &f, raw)
		resolver = registry.ApplicationDiscovery()
	} else {
		t.Fatal("choose a pinned pilot package")
	}
	if err != nil || "sha256:"+deskDigest(archive) != f.pkg.Lock.ArchiveDigest {
		t.Fatal("archive changed")
	}
	f.render, err = os.ReadFile(filepath.Join(filepath.Dir(socket), "render.yaml"))
	if err != nil || deskDigest(f.render) != expected {
		t.Fatal("private qualification render changed")
	}
	if !browser && (profile == "plex" || profile == "stirling-pdf") {
		// Only the three namespace fields of this exact deterministic
		// render vary across temporary targets.
		if bytes.Count(f.render, []byte("  namespace: media\n")) != 3 {
			t.Fatal("unexpected template namespaces")
		}
		f.render = bytes.ReplaceAll(f.render, []byte("  namespace: media\n"), []byte("  namespace: "+ns+"\n"))
	}
	f.grant.RenderDigest = "sha256:" + deskDigest(f.render)
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "unix", socket)
	}}
	defer transport.CloseIdleConnections()
	c := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	const base = "http://localhost"
	k := kube.NewClients(base, c)
	api, err := k.CoreV1()
	if err != nil {
		t.Fatal("client initialization")
	}
	domain, err := api.Namespaces().Get(t.Context(), ns, meta.GetOptions{})
	if err != nil || string(domain.UID) != uid || domain.Labels["marketplace.clusterdesk.local/fixture"] != "temporary" {
		t.Fatal("test target mismatch")
	}
	if legacyFlux {
		d := f.pkg.Template.Spec.Distribution
		f.grant.Reconciler = "flux"
		f.grant.InstallerRole = ""
		f.grant.Flux = &fluxProfile{Source: "verified", SourceUID: os.Getenv("DESK_INSTALL_TEST_SOURCE_UID"), Account: "installer", AccountUID: os.Getenv("DESK_INSTALL_TEST_ACCOUNT_UID"), URL: d.Repository + "/" + d.Name, Manifest: d.ManifestDigest, Archive: d.ArchiveDigest}
	}
	if raw := os.Getenv("DESK_INSTALL_TEST_PLACEMENT"); raw != "" {
		if !browser || json.Unmarshal([]byte(raw), &f.grant.Placement) != nil || f.grant.Placement == nil {
			t.Fatal("invalid isolated placement")
		}
	}
	f.grant.Namespace = ns
	f.grant.NamespaceUID = uid
	if profile == "emqx" {
		f.grant.Attachments = map[string]applicationAttachment{
			"service-account": {Kind: "ServiceAccount", Name: "emqx-private", UID: os.Getenv("DESK_INSTALL_TEST_ACCOUNT_UID"), Revision: os.Getenv("DESK_INSTALL_TEST_ACCOUNT_VERSION"), Keys: []string{}},
			"dashboard":       {Kind: "Secret", Name: "emqx-dashboard", UID: os.Getenv("DESK_INSTALL_TEST_SECRET_UID"), Revision: os.Getenv("DESK_INSTALL_TEST_SECRET_VERSION"), Keys: []string{"EMQX_DASHBOARD__DEFAULT_PASSWORD", "EMQX_NODE__COOKIE"}},
			"users":           {Kind: "Secret", Name: "emqx-users", UID: os.Getenv("DESK_INSTALL_TEST_USERS_UID"), Revision: os.Getenv("DESK_INSTALL_TEST_USERS_VERSION"), Keys: []string{"users.csv"}},
		}
	}
	if profile == "emqx" {
		active, err := a.PrivateInstallObjects(f.render)
		pod, count, _, ok := privateWorkload(active)
		if err != nil || !ok || count != 1 || !approvedBroker(pod.Spec, f.grant.Attachments, active) {
			t.Fatal("unreviewed broker settings")
		}
	}
	if profile == "renovate" {
		f.grant.Attachments = map[string]applicationAttachment{"repository": {Kind: "Secret", Name: "renovate-config", UID: os.Getenv("DESK_INSTALL_TEST_SECRET_UID"), Revision: os.Getenv("DESK_INSTALL_TEST_SECRET_VERSION"), Keys: []string{"config.json"}}}
	}
	if profile == "rustfs" {
		f.grant.Attachments = map[string]applicationAttachment{"keys": {Kind: "Secret", Name: "rustfs", UID: os.Getenv("DESK_INSTALL_TEST_SECRET_UID"), Revision: os.Getenv("DESK_INSTALL_TEST_SECRET_VERSION"), Keys: []string{"RUSTFS_ACCESS_KEY", "RUSTFS_SECRET_KEY"}}}
	}
	if profile == "valkey" {
		f.grant.Attachments = map[string]applicationAttachment{"acl": {Kind: "Secret", Name: "credentials", UID: os.Getenv("DESK_INSTALL_TEST_SECRET_UID"), Revision: os.Getenv("DESK_INSTALL_TEST_SECRET_VERSION"), Keys: []string{"default"}}}
	}
	class := applicationDelayedClaim{Class: "longhorn", ClassUID: os.Getenv("DESK_TEST_SSD_UID"), Provisioner: "driver.longhorn.io"}
	x86 := os.Getenv("DESK_TEST_X86_CLASS")
	if x86 != "" {
		if !strings.HasPrefix(x86, "cd-mkt-test-ssd-") || class.ClassUID == "" || f.grant.Placement == nil || f.grant.Placement.Architecture != "amd64" {
			t.Fatal("expected isolated AMD64 storage and placement")
		}
		class.Class, class.Provisioner = x86, "j4red4llen.com/x86-local-path"
		sc, err := class.class(t.Context(), k)
		if err != nil || !class.matches(sc) || sc.Labels["marketplace.clusterdesk.local/fixture"] != "temporary" ||
			sc.ReclaimPolicy == nil || *sc.ReclaimPolicy != core.PersistentVolumeReclaimDelete ||
			sc.Annotations["storageclass.kubernetes.io/is-default-class"] == "true" ||
			sc.Annotations["storageclass.beta.kubernetes.io/is-default-class"] == "true" {
			t.Fatal("expected temporary non-default AMD64 storage class")
		}
		f.grant.HelmTimeoutSeconds = 1200
	}
	if provision {
		if class.ClassUID == "" {
			t.Fatal("isolated SSD class required")
		}
		f.grant.ClaimUIDs["config"] = "create"
		f.grant.Attachments = map[string]applicationAttachment{"keys": {Kind: "Secret", Name: "admin", UID: "create", Revision: "create", Keys: []string{"admin-user", "admin-password"}}}
		f.grant.Provision = map[string]applicationResourceRule{
			"config": {Kind: "PersistentVolumeClaim", Name: "settings", Volumes: []applicationVolumeRule{{Class: class, Delayed: x86 != "", SizeGi: 1}, {Class: class, Delayed: x86 != "", SizeGi: 2}}},
			"keys":   {Kind: "Secret", Name: "admin"},
		}
	}
	for key, answer := range f.in.Answers {
		if provision {
			continue
		}
		pvc, err := api.PersistentVolumeClaims(ns).Get(t.Context(), answer.Name, meta.GetOptions{})
		if err != nil || pvc.Labels["marketplace.clusterdesk.local/fixture"] != "temporary" {
			t.Fatal("unexpected claim")
		}
		answer.UID = string(pvc.UID)
		f.in.Answers[key] = answer
		f.grant.ClaimUIDs[key] = answer.UID
		if x86 != "" && (pvc.Spec.StorageClassName == nil || *pvc.Spec.StorageClassName != x86) {
			t.Fatal("fixture volume uses a different storage class")
		}
		if x86 != "" && pvc.Status.Phase == core.ClaimPending {
			if f.grant.Delayed == nil {
				f.grant.Delayed = map[string]applicationDelayedClaim{}
			}
			f.grant.Delayed[key] = class
		} else if class := os.Getenv("DESK_INSTALL_DELAYED_CLASS_UID"); class != "" {
			if profile != "seerr" || legacyFlux || key != "config" || pvc.Status.Phase != core.ClaimPending {
				t.Fatal("unexpected delayed claim fixture")
			}
			f.grant.Delayed = map[string]applicationDelayedClaim{key: {Class: "local-path", ClassUID: class, Provisioner: "rancher.io/local-path"}}
			f.grant.HelmTimeoutSeconds = 1200
		}
	}
	f.grant.IntentDigest = a.Digest(plannerIntent(f.in, f.grant, f.pkg.Template.Spec.Deployment.Profiles[0]))
	dir := t.TempDir()
	f.approve(t, dir)
	desk, activity, err := OpenDesk(filepath.Join(dir, "operations"), "", "")
	if err != nil {
		t.Fatal("journal creation")
	}
	defer desk.Close()
	s := &Server{ClusterName: "fixture", Cluster: &kube.Connection{Base: base, Transport: transport}, Modules: registry, Mode: "local", Writes: true, ApplicationPolicyDir: dir, Desk: desk, Activity: activity}
	engine := installationEngine{server: s, resolver: resolver}
	var prepared preparedApplication
	if provision {
		// There are no objects to resolve before the browser approves creation.
		// Bind the offline chart input. The live planner verifies it again after creation.
		pin := f.in.Package
		_, source, e := resolver.Resolve(t.Context(), catalog.ApplicationIdentity{Publisher: pin.Publisher, Repository: pin.Repository, ID: pin.Id, Version: pin.Version, Digest: pin.Digest})
		if e != nil {
			t.Fatal(e)
		}
		values, e := os.ReadFile(filepath.Join(filepath.Dir(socket), "values.json"))
		if e != nil {
			t.Fatal(e)
		}
		prepared = preparedApplication{grant: f.grant, source: source, values: values, render: f.render, archiveDigest: f.pkg.Lock.ArchiveDigest}
	} else {
		prepared, err = s.prepareApplication(t.Context(), k, resolver, ns, f.in)
		if err != nil || prepared.assessment.PlanDigest == "" {
			t.Fatal("planner rejected controlled fixture", prepared.assessment.Blockers)
		}
	}
	version := "v1.37.3+k3s1"
	if browser {
		version = os.Getenv("DESK_INSTALL_TEST_KUBERNETES")
	}
	snapshot, err := installationCapabilities(t.Context(), k)
	if err != nil || snapshot.Kubernetes != version || snapshot.Capabilities != os.Getenv("DESK_INSTALL_TEST_CAPABILITIES") {
		t.Fatal("cluster differs from the isolated render", err)
	}
	if "sha256:"+deskDigest(prepared.values) != os.Getenv("DESK_INSTALL_TEST_VALUES") {
		t.Fatal("values differ from the isolated render")
	}
	renderer := os.Getenv("DESK_INSTALL_TEST_RENDERER")
	if !qualificationDigest.MatchString(renderer) {
		t.Fatal("missing isolated renderer identity")
	}
	var fluxInstaller []string
	if legacyFlux {
		var image string
		image, snapshot.FluxControllers, err = fluxControllers(t.Context(), k)
		if err != nil {
			t.Fatal(err)
		}
		fluxInstaller = []string{image}
	}
	stageQualification(t, s, prepared, f.in, archive, snapshot, renderer, fluxInstaller...)
	var op client.ApplicationOperation
	if browser {
		op = browserInstall(t, s, ns, f.in)
	} else {
		invoke := func(body any, confirm bool, dst any) {
			t.Helper()
			b, _ := json.Marshal(body)
			r := httptest.NewRequest("POST", "/change", bytes.NewReader(b))
			r.SetPathValue("ns", ns)
			w := httptest.NewRecorder()
			if err := engine.change(confirm)(w, r, c); err != nil || json.Unmarshal(w.Body.Bytes(), dst) != nil {
				t.Fatal("controller request rejected", err)
			}
		}
		var review client.ApplicationReview
		invoke(client.ApplicationReviewRequest{Intent: f.in, PlanDigest: prepared.assessment.PlanDigest}, false, &review)
		in := client.ApplicationConfirmation{Intent: f.in, ConfirmationName: f.in.Name, PlanDigest: review.Assessment.PlanDigest, ReviewToken: review.ReviewToken, IdempotencyKey: deskID()}
		var retry client.ApplicationOperation
		invoke(in, true, &op)
		invoke(in, true, &retry)
		if op.Id == "" || op.Id != retry.Id || op.UID == "" || op.State != "reconciling" {
			t.Fatal("check operation", op.State)
		}
		t.Log("one accepted owner after duplicate confirmation", review.ChartDigest, review.ValuesDigest)

	}
	// Match the operation view's read-only recheck. Disk contention can
	// time out a GET after the controller has already accepted the install.
	// Never replay the write or consider an unreadable operation ready.
	timeouts := 0
	for range 260 {
		req := httptest.NewRequest("GET", "/operations/"+op.Id, nil)
		req.SetPathValue("ns", ns)
		req.SetPathValue("id", op.Id)
		w := httptest.NewRecorder()
		if err := engine.read(w, req, c); err != nil {
			var timed net.Error
			if timeouts < 3 && errors.As(err, &timed) && timed.Timeout() && t.Context().Err() == nil {
				timeouts++
				t.Log("operation read timed out, rechecking the same identity")
				time.Sleep(time.Duration(timeouts) * time.Second)
				continue
			}
			t.Fatal("observe", err)
		}
		timeouts = 0
		var current client.ApplicationOperation
		if json.Unmarshal(w.Body.Bytes(), &current) != nil || current.UID != op.UID {
			t.Fatal("lost controller owner")
		}
		if current.State == "investigate" || current.State == "failed" {
			t.Fatal(current.NextCheck)
		}
		if profile == "renovate" && current.State == "suspended" {
			if current.PrivatePort != nil || current.PrivateService != "" || !strings.Contains(current.NextCheck, "No scheduled run") {
				t.Fatal("invalid scheduled handoff")
			}
			t.Log("suspended CronJob observed without claiming execution")
			return
		}
		if current.State == "endpointsReady" {
			if profile == "emqx" {
				if current.PrivatePort != nil || current.PrivateService != "" || !strings.Contains(current.NextCheck, "MQTT") {
					t.Fatal("unexpected MQTT handoff")
				}
				t.Log("client and discovery endpoints observed without claiming MQTT login")
				return
			}
			if profile == "rustfs" {
				if current.PrivatePort != nil || current.PrivateService != "" || !strings.Contains(current.NextCheck, "S3") {
					t.Fatal("unexpected S3 handoff")
				}
				t.Log("owned S3 endpoints, no browser handoff")
				return
			}
			if profile == "valkey" {
				if current.PrivatePort != nil || current.PrivateService != "" || !strings.Contains(current.NextCheck, "PING") {
					t.Fatal("unexpected TCP handoff")
				}
				t.Log("authenticated readiness and owned endpoints, no HTTP handoff")
				return
			}
			if current.PrivateService != strings.Split(healthPath, ":")[1] || current.PrivatePort == nil || *current.PrivatePort < 1 {
				t.Fatal("missing private access handoff")
			}
			t.Log("ready workload and owned service endpoints")
			reader := installationEngine{server: s, resolver: resolver}
			check := httptest.NewRequest("GET", "/operations/"+op.Id+"/update-plan?uid="+op.UID, nil)
			check.SetPathValue("ns", ns)
			check.SetPathValue("id", op.Id)
			response := httptest.NewRecorder()
			var comparison client.ApplicationUpdatePlan
			if err := reader.updatePlan(response, check, c); err != nil || json.Unmarshal(response.Body.Bytes(), &comparison) != nil || comparison.SourceRevision != 1 || comparison.Current.Summary.Digest != f.in.Package.Digest || comparison.Operation.UID != op.UID || comparison.Operation.PrivateService != current.PrivateService || comparison.Operation.Package != op.Package || comparison.Operation.PrivatePort == nil || *comparison.Operation.PrivatePort != *current.PrivatePort {
				t.Fatal("update comparison lost the installation", err)
			}
			t.Log("fresh update observation matched owner, package and service")
			if browser {
				// The isolated target has default-deny networking. The coordinator
				// probes via a dedicated client, outside the installation handlers.
				t.Log("private Service ready for independent connectivity checks")
				return
			}
			health, err := c.Get(base + "/api/v1/namespaces/" + ns + "/services/" + healthPath)
			if err == nil {
				health.Body.Close()
			}
			// The Plex chart has no readiness probe. Its endpoint may be
			// routable before the HTTP listener starts.
			if profile == "plex" && (err != nil || health.StatusCode == 502 || health.StatusCode == 503) {
				time.Sleep(2 * time.Second)
				continue
			}
			if err != nil {
				t.Fatal("health proxy unavailable")
			}
			t.Log("Kubernetes Service proxy health status", health.StatusCode)
			if health.StatusCode != 200 {
				t.Fatal("health check failed")
			}
			return
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatal("readiness deadline")
}

func TestSignedPilotRevalidatesPublisher(t *testing.T) {
	f := applicationFixture(t)
	raw, err := json.Marshal(f.pkg)
	if err != nil {
		t.Fatal(err)
	}
	f.in.Package.Digest = "sha256:" + deskDigest(raw)
	discovery, files, _ := signedPilot(t, &f, raw)
	op := client.ApplicationOperation{Package: f.in.Package, Profile: f.in.Profile}
	plan, err := discovery.UpdatePlan(t.Context(), op)
	if err != nil || plan.SourceRevision != 1 || plan.SourceDigest == "" || plan.Current.Summary.Digest != op.Package.Digest {
		t.Fatal("signed comparison failed", err)
	}
	delete(files, "applications/"+f.in.Package.Repository+"/root.json.sig")
	if _, err := discovery.UpdatePlan(t.Context(), op); err == nil {
		t.Fatal("stale trust after removing signature")
	}
}

// Restrict the browser bridge to the current fixture. Use the production
// session, publisher mount, request checks, access controls and journal.
func pilotRoutes(s *Server, ns string) http.Handler {
	handler := s.Handler()
	mux := http.NewServeMux()
	// Only expose the test namespace's claims. The setup screen initially
	// requests its suggested namespace before the test selects the fixture.
	mux.HandleFunc("GET /api/v1/storage/claims", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "namespace="+ns {
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	})
	for _, pattern := range []string{
		"GET /api/v1/session",
		// Only the isolated test server's fresh, single-fixture journal.
		"GET /api/v1/management/app-installs",
		"GET /api/v1/marketplace/applications",
		"GET /api/v1/marketplace/applications/{publisher}/{repo}/{id}/versions/{version}",
		planRoute, "POST " + installationBase + "/resources", "POST " + installationBase + "/review", "POST " + installationBase + "/confirm",
	} {
		mux.Handle(strings.Replace(pattern, "{ns}", ns, 1), handler)
	}
	return mux
}

func browserInstall(t *testing.T, s *Server, ns string, in client.ApplicationIntent) client.ApplicationOperation {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "cd-browser-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "app")

	mux := pilotRoutes(s, ns)
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go server.Serve(listener)
	defer server.Close()

	cmd := exec.CommandContext(t.Context(), "node", "--test", "--test-name-pattern=^Isolated signed Marketplace install$", "tests/browser.test.mjs")
	cmd.Dir = "../../web"
	cmd.Env = append(os.Environ(), "DESK_BROWSER_SOCKET="+socket, "DESK_BROWSER_NAMESPACE="+ns, "DESK_BROWSER_CLAIM="+in.Answers["config"].UID, "DESK_BROWSER_APP="+in.Name, "DESK_BROWSER_LOGS="+in.Answers["logs"].UID, "DESK_BROWSER_MEDIA="+in.Answers["media"].UID)
	if err := cmd.Run(); err != nil {
		t.Fatal("guided installation failed", err)
	}
	data, err := os.ReadFile(socket + ".operation")
	var op client.ApplicationOperation
	if err != nil || json.Unmarshal(data, &op) != nil || op.Id == "" || op.UID == "" || op.State != "reconciling" {
		t.Fatal("no accepted browser operation")
	}
	t.Log("browser confirmed one owner and found it in Installed and Apps after refresh")
	return op
}

func TestPilotRouteBoundary(t *testing.T) {
	f := applicationFixture(t)
	raw, err := json.Marshal(f.pkg)
	if err != nil {
		t.Fatal(err)
	}
	f.in.Package.Digest = "sha256:" + deskDigest(raw)
	_, _, registry := signedPilot(t, &f, raw)
	desk, activity, err := OpenDesk(filepath.Join(t.TempDir(), "state"), "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer desk.Close()
	ns := "cd-mkt-check-fixture"
	s := &Server{ClusterName: "fixture", Mode: "local", Cluster: &kube.Connection{Base: "http://localhost"}, Modules: registry, Writes: true, Desk: desk, Activity: activity}
	handler := pilotRoutes(s, ns)
	for _, test := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/api/v1/session", 200},
		{"GET", "/api/v1/marketplace/applications", 200},
		{"GET", "/api/v1/management/app-installs", 200},
		{"GET", "/api/v1/storage/claims", 404},
		{"GET", "/api/v1/storage/claims?namespace=other", 404},
		{"GET", "/api/v1/storage/claims?namespace=" + ns + "&namespace=other", 404},
		{"GET", "/api/v1/namespaces", 404},
		{"POST", "/api/v1/namespaces/other/management/app-installs/review", 404},
		{"POST", "/api/v1/namespaces/" + ns + "/management/app-installs/confirm", 403},
	} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(test.method, "http://localhost"+test.path, nil))
		if w.Code != test.status {
			t.Errorf("%s returned %d", test.path, w.Code)
		}
		if test.path == "/api/v1/session" {
			var session map[string]any
			if json.Unmarshal(w.Body.Bytes(), &session) != nil || session["applicationCatalog"] != true || session["applicationAdmin"] != true || session["persistentState"] != true || session["writable"] != true {
				t.Fatal("missing local session permissions")
			}
		}
	}
	s.Mode = "cluster"
	w := httptest.NewRecorder()
	pilotRoutes(s, ns).ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/api/v1/marketplace/applications", nil))
	if w.Code != 401 {
		t.Fatal("unauthenticated cluster request", w.Code)
	}
}
