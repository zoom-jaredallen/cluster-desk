package modules

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

func trustFixture(t *testing.T) (string, ed25519.PrivateKey) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "public.pem")
	writePackageFile(t, path, string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
	return path, key
}

func writePackageFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func signed(key ed25519.PrivateKey, manifest string) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, []byte(manifest)))
}

func versioned(name, version string) string {
	m := strings.Replace(example, `"name":"backups"`, fmt.Sprintf(`"name":%q`, name), 1)
	return strings.Replace(m, `"apiVersion":"clusterdesk.local/v1"`, fmt.Sprintf(`"apiVersion":"clusterdesk.local/v2","version":%q`, version), 1)
}

func loadVerified(t *testing.T, dir, trust string) *Registry {
	t.Helper()
	reg, err := NewVerified(dir, trust)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func reviewPackage(t *testing.T, reg *Registry, key ed25519.PrivateKey, manifest string) client.ExtensionPlan {
	t.Helper()
	p, err := reg.Review(client.ExtensionRequest{Action: "review", Revision: reg.Extensions(true).Revision, Manifest: manifest, Signature: signed(key, manifest)})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func removePackage(t *testing.T, reg *Registry, name string) client.ExtensionPlan {
	t.Helper()
	p, err := reg.Review(client.ExtensionRequest{Action: "remove", Revision: reg.Extensions(true).Revision, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func exported(t *testing.T, p client.ExtensionPlan) corev1.ConfigMap {
	t.Helper()
	var cm corev1.ConfigMap
	if err := json.Unmarshal([]byte(p.ConfigMap), &cm); err != nil {
		t.Fatal(err)
	}
	var values map[string]string
	if err := json.Unmarshal([]byte(p.Values), &values); err != nil {
		t.Fatal(err)
	}
	if cm.APIVersion != "v1" || cm.Kind != "ConfigMap" || cm.Name == "" ||
		cm.Namespace != "" || cm.Immutable == nil || !*cm.Immutable ||
		!reflect.DeepEqual(values, map[string]string{"modulesConfigMap": cm.Name}) {
		t.Fatalf("invalid export or values reference: %v %v", cm.ObjectMeta, values)
	}
	return cm
}

func reloadExport(t *testing.T, p client.ExtensionPlan, trust, disabled string) *Registry {
	t.Helper()
	dir := ""
	if p.ConfigMap != "" {
		dir = t.TempDir()
		for file, data := range exported(t, p).Data {
			writePackageFile(t, filepath.Join(dir, file), data)
		}
	}
	r := loadVerified(t, dir, trust)
	if err := r.Disable(disabled); err != nil {
		t.Fatal(err)
	}
	if rev := r.Extensions(true).Revision; rev != p.Revision {
		t.Errorf("reloaded revision %s does not match planned revision %s", rev, p.Revision)
	}
	return r
}

func expectReviewError(t *testing.T, r *Registry, req client.ExtensionRequest, status int, hint string) {
	t.Helper()
	p, err := r.Review(req)
	var ae *APIError
	if !errors.As(err, &ae) || ae.StatusCode != status || !strings.Contains(strings.ToLower(ae.Message), hint) ||
		p.ConfigMap != "" || err != nil && strings.Contains(err.Error(), "DO-NOT-ECHO") {
		t.Fatalf("expected safe HTTP %d error about %q; got %v", status, hint, err)
	}
}

func TestVersionedStartupRequiresSignedUnambiguousPackage(t *testing.T) {
	trust, key := trustFixture(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "viewer.json")
	valid := versioned("backups", "0.9.10")
	writePackageFile(t, file, valid)
	if _, err := New(dir); err == nil {
		t.Error("v2 started without a trust anchor")
	}
	if _, err := NewVerified(dir, trust); err == nil {
		t.Error("v2 started without a detached signature")
	}
	for _, tc := range []struct{ name, manifest string }{
		{"leading zero", versioned("backups", "01.2.3")},
		{"overlong version", versioned("backups", strings.Repeat("1", 61)+".0.0")},
		{"missing version", strings.Replace(valid, `,"version":"0.9.10"`, "", 1)},
		{"newline in version", strings.Replace(valid, "0.9.10", `0.9.10\n`, 1)},
		{"version on legacy", strings.Replace(valid, "clusterdesk.local/v2", "clusterdesk.local/v1", 1)},
		{"null version on legacy", strings.Replace(example, `"resources":`, `"version":null,"resources":`, 1)},
		{"duplicate top level", strings.Replace(valid, `"name":`, `"name":"other","name":`, 1)},
		{"duplicate GVR field", strings.Replace(valid, `"group":`, `"group":"other.example.org","group":`, 1)},
		{"duplicate escaped column", strings.Replace(valid, `"Phase":`, `"\u0050hase":"condition.Ready","Phase":`, 1)},
		{"ambiguous case", strings.Replace(valid, `"name":`, `"Name":"other","name":`, 1)},
		{"arbitrary permissions", strings.Replace(valid, `"resources":`, `"verb":"get","resources":`, 1)},
		{"trailing JSON", valid + ` null`},
		{"invalid UTF-8", strings.Replace(valid, "Phase", "Phas\xff", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writePackageFile(t, file, tc.manifest)
			writePackageFile(t, file+".sig", signed(key, tc.manifest))
			if _, err := NewVerified(dir, trust); err == nil {
				t.Fatal("accepted signed invalid manifest")
			}
		})
	}
	writePackageFile(t, file, valid)
	writePackageFile(t, file+".sig", signed(key, valid)+"\n")
	loadVerified(t, dir, trust)
}

func TestExtensionLifecycleRoundTrip(t *testing.T) {
	trust, key := trustFixture(t)
	r := loadVerified(t, "", trust)
	initial := r.Extensions(true)
	if _, err := NewVerified("", ""); err == nil {
		t.Error("accepted trust-only without a key")
	}
	if initial.Signer != fmt.Sprintf("%x", sha256.Sum256(key.Public().(ed25519.PublicKey))) ||
		!initial.CanReview || initial.Items == nil || len(initial.Items) != 0 || r.Extensions(false).CanReview {
		t.Fatal("incorrect bootstrap inventory", initial)
	}

	manifest := versioned("backups", "1.9.0") + "\r\n"
	install := reviewPackage(t, r, key, manifest)
	if install.Action != "install" || install.Current != nil || install.Candidate == nil ||
		install.Candidate.Version != "1.9.0" || !install.Candidate.Verified || !install.Candidate.Enabled ||
		install.Candidate.Digest != fmt.Sprintf("%x", sha256.Sum256([]byte(manifest))) ||
		install.Signer != initial.Signer || install.Revision == initial.Revision ||
		len(install.Added) != 1 || len(install.Removed) != 0 || len(install.Retained) != 0 {
		t.Fatalf("install review has wrong metadata: %#v", install.Candidate)
	}
	permission := install.Added[0]
	if permission.Verb != "list" || permission.Group != "backup.example.org" || permission.Resource != "backups" ||
		permission.Version != "v1" || permission.Kind != "Backup" ||
		!reflect.DeepEqual(permission.Columns, map[string]string{"Phase": "status.phase", "Ready": "condition.Ready"}) {
		t.Fatalf("incorrect derived permission: %#v", permission)
	}
	cm := exported(t, install)
	if got := cm.Data["backups.json"]; got != manifest || cm.Data["backups.json.sig"] != signed(key, manifest) || len(cm.Data) != 2 {
		t.Fatal("export did not preserve exact package bytes")
	}
	if again := reviewPackage(t, r, key, manifest); !reflect.DeepEqual(again, install) || !reflect.DeepEqual(r.Extensions(true), initial) {
		t.Fatal("review is not deterministic and read-only")
	}

	loaded := reloadExport(t, install, trust, "")
	expectReviewError(t, loaded, client.ExtensionRequest{Action: "remove", Name: "backups", Revision: initial.Revision}, 409, "refresh")
	unchanged := reviewPackage(t, loaded, key, manifest)
	if unchanged.Action != "unchanged" || unchanged.Revision != install.Revision || len(unchanged.Added) != 0 || len(unchanged.Removed) != 0 {
		t.Fatal("same package should be unchanged")
	}
	expanded := strings.Replace(versioned("backups", "1.10.0"), `"Phase":"status.phase"`, `"Phase":"status.notAfter","Observed":"status.observedGeneration"`, 1)
	upgrade := reviewPackage(t, loaded, key, expanded)
	if upgrade.Action != "upgrade" || upgrade.Current == nil || upgrade.Current.Version != "1.9.0" ||
		len(upgrade.Added) != 1 || len(upgrade.Removed) != 1 ||
		!reflect.DeepEqual(upgrade.Added[0].Columns, map[string]string{"Phase": "status.notAfter", "Observed": "status.observedGeneration"}) ||
		!reflect.DeepEqual(upgrade.Removed[0].Columns, map[string]string{"Phase": "status.phase"}) ||
		exported(t, upgrade).Name == cm.Name {
		t.Fatal("projection delta or version ordering is wrong")
	}
	newer := reloadExport(t, upgrade, trust, "")
	rollback := reviewPackage(t, newer, key, manifest)
	if rollback.Action != "rollback" || rollback.Revision != install.Revision ||
		rollback.ConfigMap != install.ConfigMap || rollback.Values != install.Values {
		t.Fatal("rollback did not produce the prior content bundle")
	}
	removed := removePackage(t, newer, "backups")
	if removed.Action != "remove" || removed.Candidate != nil || removed.Current == nil ||
		len(removed.Removed) != 1 || removed.ConfigMap != "" ||
		removed.Revision != initial.Revision || removed.Signer != initial.Signer {
		t.Fatal("last removal did not return to trusted bootstrap")
	}
	var values map[string]string
	if err := json.Unmarshal([]byte(removed.Values), &values); err != nil ||
		!reflect.DeepEqual(values, map[string]string{"modulesConfigMap": ""}) {
		t.Fatalf("last removal must clear packages without changing trust: %s", removed.Values)
	}
	reloadExport(t, removed, trust, "")
}

func TestReviewPreservesDisabledSiblingsAndLegacyBytes(t *testing.T) {
	trust, key := trustFixture(t)
	dir := t.TempDir()
	legacy := example + "\r\n\t"
	sig := signed(key, legacy) + "\n"
	writePackageFile(t, filepath.Join(dir, "old-file.json"), legacy)
	writePackageFile(t, filepath.Join(dir, "old-file.json.sig"), sig)
	r := loadVerified(t, dir, trust)
	enabled := r.Extensions(true)
	if err := r.Disable("vms,backups"); err != nil {
		t.Fatal(err)
	}
	admin, reader := r.Extensions(true), r.Extensions(false)
	if admin.Revision == enabled.Revision || len(admin.Items) != 1 || admin.Items[0].Enabled ||
		!admin.Items[0].Verified || admin.Items[0].Version != "" || len(reader.Items) != 0 || reader.CanReview {
		t.Fatal("disabled viewer leakage or invalid profile/legacy inventory")
	}
	expectReviewError(t, r, client.ExtensionRequest{Action: "remove", Name: "backups", Revision: admin.Revision}, 409, "disabled")
	expectReviewError(t, r, client.ExtensionRequest{Action: "review", Revision: enabled.Revision}, 409, "refresh")
	p := reviewPackage(t, r, key, versioned("second", "2.0.0"))
	cm := exported(t, p)
	if len(cm.Data) != 4 || !reflect.DeepEqual(p.Retained, []string{"backups"}) ||
		cm.Data["backups.json"] != legacy || cm.Data["backups.json.sig"] != sig {
		t.Fatal("disabled legacy sibling was lost from export")
	}
	r2 := reloadExport(t, p, trust, "backups,vms")
	if got := r2.Extensions(false).Items; len(got) != 1 || got[0].Name != "second" {
		t.Fatal("disabled sibling leaked after reload")
	}
	p = removePackage(t, r2, "second")
	if !reflect.DeepEqual(p.Retained, []string{"backups"}) || p.Revision != admin.Revision ||
		len(exported(t, p).Data) != 2 {
		t.Fatal("removal lost sibling")
	}
	reloadExport(t, p, trust, "backups,vms")
	migrated := reviewPackage(t, r, key, versioned("backups", "1.0.0"))
	if migrated.Action != "upgrade" || migrated.Candidate == nil || migrated.Candidate.Enabled {
		t.Fatal("legacy migration did not preserve disabled profile")
	}
	r3 := reloadExport(t, migrated, trust, "backups,vms")
	expectReviewError(t, r3, client.ExtensionRequest{Action: "review", Revision: migrated.Revision, Manifest: example, Signature: signed(key, example)}, 409, "version")
	admin.Items[0].Permissions[0].Columns["Phase"] = "mutated"
	if r.Extensions(true).Items[0].Permissions[0].Columns["Phase"] != "status.phase" {
		t.Fatal("inventory caller could mutate registry")
	}
}

func TestReviewRejectsTamperingAndUnsafeInputs(t *testing.T) {
	trust, key := trustFixture(t)
	r := loadVerified(t, "", trust)
	p := reviewPackage(t, r, key, versioned("backups", "3.0.0"))
	loaded := reloadExport(t, p, trust, "")
	badField := strings.Replace(versioned("backups", "3.1.0"), "status.phase", "DO-NOT-ECHO", 1)
	unknown := strings.Replace(versioned("backups", "3.1.0"), `"resources":`, `"DO-NOT-ECHO":true,"resources":`, 1)
	conflict := versioned("backups", "3.0.0") + "\n"
	for _, tc := range []struct {
		name, action, manifest, signature, target, hint string
		status                                          int
	}{
		{"tamper", "review", conflict, signed(key, versioned("backups", "3.0.0")), "", "signature", 422},
		{"same version conflict", "review", conflict, signed(key, conflict), "", "version", 409},
		{"unsafe projection", "review", badField, signed(key, badField), "", "column", 422},
		{"unknown property", "review", unknown, signed(key, unknown), "", "json", 422},
		{"invalid base64", "review", conflict, "DO-NOT-ECHO", "", "signature", 422},
		{"missing pieces", "review", "", "", "", "manifest", 400},
		{"invalid mixed payload", "remove", conflict, "", "backups", "only", 400},
		{"invalid remove name", "remove", "", "", "DO-NOT-ECHO", "name", 400},
		{"missing viewer", "remove", "", "", "unknown", "viewer", 404},
		{"reserved built-in", "review", versioned("workloads", "1.0.0"), signed(key, versioned("workloads", "1.0.0")), "", "reserved", 422},
		{"manifest too large", "review", strings.Repeat(" ", 65537), "signature", "", "64", 413},
		{"unsupported action", "DO-NOT-ECHO", "", "", "", "action", 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			expectReviewError(t, loaded, client.ExtensionRequest{Action: tc.action, Revision: p.Revision, Manifest: tc.manifest, Signature: tc.signature, Name: tc.target}, tc.status, tc.hint)
		})
	}
	untrusted, err := custom(t, example)
	if err != nil {
		t.Fatal(err)
	}
	if inv := untrusted.Extensions(true); inv.CanReview || inv.Signer != "" || len(inv.Items) != 1 || inv.Items[0].Verified {
		t.Fatal("untrusted legacy inventory claims verification")
	}
	expectReviewError(t, untrusted, client.ExtensionRequest{Action: "remove", Revision: untrusted.Extensions(true).Revision, Name: "backups"}, 403, "trust")
}

func TestReviewBoundsCompleteBundle(t *testing.T) {
	trust, key := trustFixture(t)
	dir := t.TempDir()
	for i := range 16 {
		name := fmt.Sprintf("test-%d", i)
		m := versioned(name, "1.0.0")
		m += strings.Repeat(" ", (64<<10)-len(m)-64)
		path := filepath.Join(dir, name+".json")
		writePackageFile(t, path, m)
		writePackageFile(t, path+".sig", signed(key, m))
	}
	loaded := loadVerified(t, dir, trust)
	m := versioned("backups", "1.0.0")
	expectReviewError(t, loaded, client.ExtensionRequest{Action: "review", Revision: loaded.Extensions(true).Revision, Manifest: m, Signature: signed(key, m)}, 413, "configmap")
}

func TestVersionComponentsCompareWithoutIntegerLimit(t *testing.T) {
	trust, key := trustFixture(t)
	initial := loadVerified(t, "", trust)
	// A 60-digit component plus two single-digit components makes a
	// 64-character version. Both majors exceed machine integer bounds.
	old := strings.Repeat("1", 60) + ".0.0"
	newer := strings.Repeat("2", 60) + ".0.0"
	loaded := reloadExport(t, reviewPackage(t, initial, key, versioned("backups", old)), trust, "")
	p := reviewPackage(t, loaded, key, versioned("backups", newer))
	if p.Action != "upgrade" || p.Candidate.Version != newer {
		t.Fatal("large canonical package versions do not compare numerically")
	}
}

func TestLegacyReplacementAndResourceDeltas(t *testing.T) {
	trust, key := trustFixture(t)
	start := loadVerified(t, "", trust)
	install := reviewPackage(t, start, key, example)
	if install.Action != "install" || install.Candidate.Version != "" || !install.Candidate.Verified {
		t.Fatal("legacy installation must remain reviewable")
	}
	before := reloadExport(t, install, trust, "")
	rep := strings.NewReplacer("backup.example.org", "different.example.org", `"resource":"backups"`, `"resource":"restores"`, `"kind":"Backup"`, `"kind":"Restore"`).Replace(example)
	replace := reviewPackage(t, before, key, rep)
	if replace.Action != "replace" || len(replace.Added) != 1 || len(replace.Removed) != 1 ||
		replace.Added[0].Resource != "restores" || replace.Added[0].Group != "different.example.org" ||
		replace.Removed[0].Resource != "backups" || len(replace.Added[0].Columns) != 2 || len(replace.Removed[0].Columns) != 2 {
		t.Fatal("legacy replacement lost whole-resource changes")
	}
	reloadExport(t, replace, trust, "")
}

func TestRegistryBindsTrustAndAllPackagesToRevision(t *testing.T) {
	trust, key := trustFixture(t)
	otherTrust, otherKey := trustFixture(t)
	first, second := loadVerified(t, "", trust), loadVerified(t, "", otherTrust)
	if first.Extensions(true).Revision == second.Extensions(true).Revision {
		t.Fatal("signer change did not invalidate inventory revision")
	}
	m := versioned("backups", "1.0.0")
	expectReviewError(t, first, client.ExtensionRequest{Action: "review", Revision: first.Extensions(true).Revision, Manifest: m, Signature: signed(otherKey, m)}, 422, "signature")

	dir := t.TempDir()
	for i := range 32 {
		name := fmt.Sprintf("test-%d", i)
		text := versioned(name, "1.0.0")
		path := filepath.Join(dir, name+".json")
		writePackageFile(t, path, text)
		writePackageFile(t, path+".sig", signed(key, text))
	}
	full := loadVerified(t, dir, trust)
	expectReviewError(t, full, client.ExtensionRequest{Action: "review", Revision: full.Extensions(true).Revision, Manifest: m, Signature: signed(key, m)}, 413, "32")
	removal := removePackage(t, full, "test-9")
	if len(removal.Retained) != 31 || len(exported(t, removal).Data) != 62 {
		t.Fatal("package count limit blocked a valid removal")
	}
	loaded := reloadExport(t, removal, trust, "")
	reviewPackage(t, loaded, key, m)

	for _, tc := range []struct{ name, version string }{{"test-0", "2.0.0"}, {"backups", "1.0.0"}} {
		file := filepath.Join(dir, "z-extra.json")
		text := versioned(tc.name, tc.version)
		writePackageFile(t, file, text)
		writePackageFile(t, file+".sig", signed(key, text))
		if _, err := NewVerified(dir, trust); err == nil {
			t.Fatal("startup exceeded package count")
		}
	}
	// A duplicate viewer remains invalid below the package count limit.
	for _, path := range []string{"test-31.json", "z-extra.json"} {
		for _, suffix := range []string{"", ".sig"} {
			if err := os.Remove(filepath.Join(dir, path+suffix)); err != nil {
				t.Fatal(err)
			}
		}
	}
	duplicate := versioned("test-0", "2.0.0")
	writePackageFile(t, filepath.Join(dir, "another.json"), duplicate)
	writePackageFile(t, filepath.Join(dir, "another.json.sig"), signed(key, duplicate))
	if _, err := NewVerified(dir, trust); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("startup accepted concurrent versions of one viewer: %v", err)
	}
}

func TestVersionedReadCancelsDiscovery(t *testing.T) {
	trust, key := trustFixture(t)
	bootstrap := loadVerified(t, "", trust)
	r := reloadExport(t, reviewPackage(t, bootstrap, key, versioned("backups", "1.0.0")), trust, "")
	started := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path != "/apis/backup.example.org/v1" {
			t.Errorf("unexpected request to %s", req.URL.Path)
			http.NotFound(w, req)
			return
		}
		close(started)
		select {
		case <-req.Context().Done():
			close(cancelled)
		case <-release:
		}
	}))
	defer up.Close()
	defer close(release)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	read := make(chan error, 1)
	go func() {
		_, err := r.Read(ctx, up.Client(), up.URL, "lab", "backups")
		read <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("did not start discovery")
	}
	cancel()
	select {
	case <-cancelled:
	case <-time.After(2 * time.Second):
		t.Fatal("caller cancellation did not reach Kubernetes discovery")
	}
	select {
	case err := <-read:
		if err == nil {
			t.Fatal("cancelled read succeeded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled read did not return")
	}
}

func TestVersionedReadProjectsOnlyDeclaredFields(t *testing.T) {
	trust, key := trustFixture(t)
	dir := t.TempDir()
	m := strings.Replace(versioned("backups", "1.0.0"), `"Phase":"status.phase",`, "", 1)
	writePackageFile(t, filepath.Join(dir, "backups.json"), m)
	writePackageFile(t, filepath.Join(dir, "backups.json.sig"), signed(key, m))
	r := loadVerified(t, dir, trust)
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.URL.Path {
		case "/apis/backup.example.org/v1":
			fmt.Fprint(w, `{"groupVersion":"backup.example.org/v1","resources":[{"name":"backups","namespaced":true,"kind":"Backup","verbs":["list"]}]}`)
		case "/apis/backup.example.org/v1/namespaces/lab/backups":
			fmt.Fprint(w, `{"apiVersion":"backup.example.org/v1","kind":"BackupList","items":[{"metadata":{"name":"daily","namespace":"lab"},"status":{"phase":"DO-NOT-ECHO","conditions":[{"type":"Ready","status":"True"}]}},{"metadata":{"name":"other","namespace":"outside"}}]}`)
		default:
			t.Errorf("unexpected API path %s", req.URL.Path)
			http.NotFound(w, req)
		}
	}))
	defer up.Close()
	result, err := r.Read(t.Context(), up.Client(), up.URL, "lab", "backups")
	if err != nil || len(result.Items) != 1 || result.Items[0].Fields["Ready"] != "True" ||
		len(result.Items[0].Fields) != 1 || strings.Contains(result.Items[0].Status, "DO-NOT-ECHO") {
		t.Fatalf("read included fields or objects outside the declared projection: %+v %v", result, err)
	}
}

func TestLegacyImplicitStatusAppearsInUpgradeReview(t *testing.T) {
	trust, key := trustFixture(t)
	onlyInterval := func(m string) string {
		return strings.Replace(m, `"Phase":"status.phase","Ready":"condition.Ready"`, `"Interval":"spec.interval"`, 1)
	}
	base := loadVerified(t, "", trust)
	install := reviewPackage(t, base, key, onlyInterval(example))
	loaded := reloadExport(t, install, trust, "")
	upgrade := reviewPackage(t, loaded, key, onlyInterval(versioned("backups", "1.0.0")))
	implicit := map[string]string{"Status (legacy phase)": "status.phase", "Status (legacy readiness)": "condition.Ready"}
	if len(upgrade.Added) != 0 || len(upgrade.Removed) != 1 || !reflect.DeepEqual(upgrade.Removed[0].Columns, implicit) {
		t.Fatalf("missing implicit status removal: %+v", upgrade.Removed)
	}
	for title, path := range implicit {
		if loaded.Extensions(true).Items[0].Permissions[0].Columns[title] != path || upgrade.Current.Permissions[0].Columns[title] != path {
			t.Fatal("implicit legacy projection missing from inventory or audit input")
		}
	}
	declared := reviewPackage(t, base, key, example)
	if len(declared.Added[0].Columns) != 2 {
		t.Fatal("already declared fields must appear once")
	}
}

func TestCustomFieldsUseExactPaths(t *testing.T) {
	trust, key := trustFixture(t)
	for _, pkg := range []string{example, versioned("backups", "1.0.0")} {
		manifest := strings.Replace(pkg, `"Phase":"status.phase"`, `"Interval":"spec.interval"`, 1)
		base := loadVerified(t, "", trust)
		r := reloadExport(t, reviewPackage(t, base, key, manifest), trust, "")
		up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if req.URL.Path == "/apis/backup.example.org/v1" {
				fmt.Fprint(w, `{"groupVersion":"backup.example.org/v1","resources":[{"name":"backups","namespaced":true,"kind":"Backup","verbs":["list"]}]}`)
				return
			}
			fmt.Fprint(w, `{"apiVersion":"backup.example.org/v1","kind":"BackupList","items":[
 {"metadata":{"name":"case","namespace":"lab"},"spec":{"Interval":"private"},"status":{"conditions":[{"type":"Ready","Status":"True"}]}},
 {"metadata":{"name":"typed","namespace":"lab"},"spec":{"interval":"5m","replicas":{"unrelated":42}},"status":{"conditions":[{"type":"Ready","status":"True"}]}},
 {"metadata":{"name":"hidden","Namespace":"lab"},"spec":{"interval":"private"}}]}`)
		}))
		result, err := r.Read(t.Context(), up.Client(), up.URL, "lab", "backups")
		up.Close()
		if err != nil || len(result.Items) != 2 {
			t.Fatalf("unrelated fields or case variants affected inventory: %+v, %v", result, err)
		}
		for _, row := range result.Items {
			switch row.Name {
			case "case":
				if row.Fields["Interval"] != "" || row.Fields["Ready"] != "" || row.Status != "Unknown" {
					t.Fatalf("case-folded field escaped projection: %+v", row)
				}
			case "typed":
				if row.Fields["Interval"] != "5m" || row.Fields["Ready"] != "True" {
					t.Fatalf("lost exact fields: %+v", row)
				}
			default:
				t.Fatalf("unexpected namespace match: %+v", row)
			}
		}
	}
}

// Guard the mapping between exact Kubernetes JSON keys and the shared
// projection functions whenever the manifest vocabulary changes.
func TestCustomProjectionVocabulary(t *testing.T) {
	var item unstructured.Unstructured
	err := item.UnmarshalJSON([]byte(`{
 "apiVersion":"backup.example.org/v1","kind":"Backup",
 "metadata":{"name":"sample","namespace":"lab","uid":"u","generation":2,"creationTimestamp":"2026-01-01T00:00:00Z","ownerReferences":[{"controller":true,"kind":"Job","name":"daily"}]},
 "spec":{"replicas":2,"containers":[{"name":"worker"}],"interval":"5m","issuerRef":{"name":"issuer"}},
 "status":{"readyReplicas":0,"observedGeneration":1,"phase":"Active","conditions":[{"type":"Ready","status":"False"}],"notAfter":"expiry","renewalTime":"renew","lastAppliedRevision":"rev"}
 }`))
	if err != nil {
		t.Fatal(err)
	}
	o := customObject(item)
	want := map[string]string{
		"metadata.controller": "Job/daily", "metadata.creationTimestamp": "2026-01-01T00:00:00Z",
		"spec.replicas": "2", "spec.containerNames": "worker", "spec.interval": "5m", "spec.issuerRef.name": "issuer",
		"status.readyReplicas": "0", "status.observedGeneration": "1", "status.phase": "Active", "condition.Ready": "False",
		"status.notAfter": "expiry", "status.renewalTime": "renew", "status.lastAppliedRevision": "rev", "status.rollout": "Pending observation",
	}
	if o.Metadata.Name != "sample" || o.Metadata.Namespace != "lab" || o.Metadata.UID != "u" || len(want) != len(fields) {
		t.Fatal("incomplete identity or projection coverage")
	}
	for path, project := range fields {
		if got := project(o); got != want[path] {
			t.Errorf("%s: got %q, want %q", path, got, want[path])
		}
	}
}
