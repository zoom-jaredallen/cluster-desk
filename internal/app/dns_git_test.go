package app

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog/externaldns"
	"clusterdesk.local/clusterdesk/internal/gitvm"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
)

// Detached Git maintenance can still be writing objects when t.TempDir
// removes the disposable repository. Keep this setting local to fixture commands.
func fixtureGitEnv(dir string) []string {
	return []string{
		"HOME=" + dir, "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false",
	}
}

// Exercise the production GraphQL client against a temporary Git repository.
// The Kubernetes endpoint models a ready Flux source and its applied inventory.
func TestDNSGitLifecycle(t *testing.T) {
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, e := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("CLUSTERDESK_GIT_CERTIFICATE", string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})))
	pkg, e := externaldns.Load()
	if e != nil {
		t.Fatal(e)
	}
	for _, provider := range []string{"unifi", "route53", "cloudflare"} {
		t.Run(provider, func(t *testing.T) {
			dir := t.TempDir()
			run := func(program string, args ...string) string {
				t.Helper()
				cmd := exec.Command(program, args...)
				cmd.Dir = dir
				cmd.Env = fixtureGitEnv(dir)
				out, e := cmd.CombinedOutput()
				if e != nil {
					t.Fatalf("%s failed: %v", program, e)
				}
				return strings.TrimSpace(string(out))
			}
			write := func(path, text string) {
				if !gitvm.SafePath(path) || !strings.HasPrefix(path, "apps/") || strings.Contains(text, "fixture-key") {
					t.Fatal("unsafe change")
				}
				if e := os.WriteFile(filepath.Join(dir, path), []byte(text), 0600); e != nil {
					t.Fatal(e)
				}
			}
			run("git", "init", "-q", "-b", "main")
			if run("git", "config", "--bool", "--default=true", "maintenance.auto") != "false" {
				t.Fatal("fixture must disable background Git maintenance before writing objects")
			}
			if e := os.Mkdir(filepath.Join(dir, "apps"), 0700); e != nil {
				t.Fatal(e)
			}
			write("apps/kustomization.yaml", "resources:\n  - base.yaml\n")
			write("apps/base.yaml", "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: unrelated\n")
			commit := func() string {
				run("git", "add", "apps")
				run("git", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "-qm", "DNS")
				return run("git", "rev-parse", "HEAD")
			}
			head := commit()
			g := gitvm.Git{Repo: "org/dns", Branch: "main", Token: "github_pat_fixture_only", Transport: gitMock(func(r *http.Request) (*http.Response, error) {
				var request struct {
					Variables struct {
						File  string
						Input struct {
							ExpectedHeadOid string
							FileChanges     struct {
								Additions []struct{ Path, Contents string }
							}
						}
					}
				}
				if json.NewDecoder(r.Body).Decode(&request) != nil {
					t.Fatal("graph request")
				}
				v := request.Variables
				result := fmt.Sprintf(`{"repository":{"ref":{"target":{"oid":%q}}}}`, head)
				if v.File != "" {
					if !strings.HasPrefix(v.File, head+":apps/") {
						t.Fatal("unpinned read")
					}
					raw, e := os.ReadFile(filepath.Join(dir, strings.SplitN(v.File, ":", 2)[1]))
					result = `{"repository":{"object":null}}`
					if e == nil {
						val, _ := json.Marshal(string(raw))
						result = `{"repository":{"object":{"text":` + string(val) + `}}}`
					}
				} else if v.Input.ExpectedHeadOid != "" {
					if v.Input.ExpectedHeadOid != head {
						t.Fatal("stale branch")
					}
					for _, change := range v.Input.FileChanges.Additions {
						raw, e := base64.StdEncoding.DecodeString(change.Contents)
						if e != nil {
							t.Fatal(e)
						}
						write(change.Path, string(raw))
					}
					head = commit()
					result = fmt.Sprintf(`{"createCommitOnBranch":{"commit":{"oid":%q}}}`, head)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":` + result + `}`))}, nil
			})}
			const ns = "cd-dns-test"
			const owner = "owned"
			const ready = `"conditions":[{"type":"Ready","status":"True","observedGeneration":1}]`
			live := map[string]*u.Unstructured{}
			inventory := "[]"
			cluster := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case strings.HasSuffix(r.URL.Path, "/selfsubjectaccessreviews"):
					fmt.Fprint(w, `{"status":{"allowed":true}}`)
				case strings.HasSuffix(r.URL.Path, "/kustomizations/apps"):
					fmt.Fprintf(w, `{"apiVersion":"kustomize.toolkit.fluxcd.io/v1","kind":"Kustomization","metadata":{"name":"apps","namespace":"flux","uid":"ks","resourceVersion":"1","generation":1},"spec":{"prune":true,"path":"./apps","sourceRef":{"kind":"GitRepository","name":"repo"}},"status":{%s,"lastAppliedRevision":"main@sha1:%s","inventory":{"entries":%s}}}`, ready, head, inventory)
				case strings.HasSuffix(r.URL.Path, "/gitrepositories/repo"):
					fmt.Fprintf(w, `{"apiVersion":"source.toolkit.fluxcd.io/v1","kind":"GitRepository","metadata":{"name":"repo","namespace":"flux","uid":"src","resourceVersion":"1","generation":1},"spec":{"url":"https://github.com/org/dns","ref":{"branch":"main"}},"status":{%s,"artifact":{"revision":"main@sha1:%s"}}}`, ready, head)
				case strings.HasSuffix(r.URL.Path, "/sealedsecrets.bitnami.com"):
					fmt.Fprint(w, `{"kind":"CustomResourceDefinition","apiVersion":"apiextensions.k8s.io/v1"}`)
				case r.URL.Path == "/api/v1/namespaces" && r.Method == "POST":
					fmt.Fprint(w, `{"metadata":{"uid":"fixture"}}`)
				case strings.HasSuffix(r.URL.Path, "/"+dnsRegistryName) && r.Method == "PUT":
					raw, _ := io.ReadAll(r.Body)
					if bytes.Contains(raw, []byte("fixture-key")) {
						t.Error("plaintext registry")
					}
					w.Write(raw)
				case r.Method != "GET":
					t.Error("direct write to Git resources")
					w.WriteHeader(403)
				default:
					obj := live[strings.Split(r.URL.Path, "/"+ns+"/")[1]]
					if obj == nil {
						w.WriteHeader(404)
						return
					}
					json.NewEncoder(w).Encode(obj)
				}
			}))
			defer cluster.Close()
			c := kube.NewClients(cluster.URL, cluster.Client())
			d := dnsRegistry{cm: &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Name: dnsRegistryName, Namespace: coreNS, UID: "id", ResourceVersion: "4"}, Data: map[string]string{}}}
			in := client.DNSSetupInput{Id: "test", Zone: "desk.test", Host: "console.desk.test", Target: "Z123", Provider: provider, Secret: "fixture-key-one", Flux: "flux/apps", Resolver: "10.0.0.1"}
			if provider == "cloudflare" {
				in.Host = ""
				in.Target = strings.Repeat("a", 32)
				in.Account = strings.Repeat("b", 32)
			}
			if provider == "route53" {
				in.Host = ""
				in.AccessKey = "AKIA0000000000000001"
			}
			b, e := dnsProfile(in, []client.DNSProviderChoice{{Id: in.Target, Name: in.Zone, Account: in.Account}}, owner)
			if e != nil {
				t.Fatal(e)
			}
			m := dnsManaged{Profile: client.DNSManagedProfile{Id: b.ID, Flux: in.Flux, Zone: b.Zone, Provider: provider}, Target: in.Target, Active: "provider", UIDs: map[string]types.UID{}}
			for _, action := range []string{"connect", "rotate", "rollback", "retire", "remove", "remove"} {
				p := dnsSetupPlan{}
				in.Action = action
				if action == "rotate" {
					in.Secret = "fixture-key-two"
				}
				objs, e := pkg.Render(provider, ns, b.Zone, owner, in.Host, in.Target)
				if e != nil {
					t.Fatal(e)
				}
				before := head
				finishing := m.Profile.Phase == "removing"
				info := client.GitConnection{Configured: true, Path: "apps/github.yaml", Repository: g.Repo, Branch: g.Branch}
				if e = p.planDNSGit(t.Context(), c, d, b, m, objs, in, info, g); e != nil {
					t.Fatal(action, e)
				}
				if head != before {
					t.Fatal("commit during review")
				}
				if e = p.apply(); e != nil {
					t.Fatal(action, e)
				}
				if finishing {
					if before != head || d.cm.Data["managed.test"] != "" {
						t.Fatal("prune verification")
					}
					break
				}
				m = dnsManaged{}
				if head == before || json.Unmarshal([]byte(d.cm.Data["managed.test"]), &m) != nil || m.Profile.Commit != head {
					t.Fatal(action, "missing commit")
				}
				if os.Getenv("DESK_DNS_KUSTOMIZE") == "1" {
					output := run("k3s", "kubectl", "kustomize", "apps")
					if strings.Contains(output, "kind: Deployment") != (action != "remove") || strings.Contains(output, "fixture-key") {
						t.Fatal("invalid kustomization")
					}
				}
				raw, e := os.ReadFile(filepath.Join(dir, "apps/cd-dns-test.yaml"))
				if e != nil {
					t.Fatal(e)
				}
				if provider == "cloudflare" && (action == "connect" || action == "rotate") {
					if !bytes.Contains(raw, []byte("CF_API_TOKEN")) || bytes.Contains(raw, []byte(in.Secret)) {
						t.Fatal("invalid Cloudflare sealed credential")
					}
					prior, err := externaldns.Release(externaldns.OnboardingDigest)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := probesFor(prior, b, m); err == nil {
						t.Fatal("Cloudflare was unavailable in 1.1.0")
					}
				} else if action == "connect" || action == "rotate" {
					// Test with the actual multi-document Git writer, including its final newline.
					old, err := externaldns.Previous()
					if err != nil {
						t.Fatal(err)
					}
					currentProbes, err := probesFor(pkg, b, m)
					if err != nil {
						t.Fatal(err)
					}
					priorProbes, err := probesFor(old, b, m)
					if err != nil {
						t.Fatal(err)
					}
					rolled, err := priorProbes.manifest(string(raw), ns)
					if err != nil || strings.Contains(rolled, "startupProbe") {
						t.Fatalf("rollback render: %v", err)
					}
					restored, err := currentProbes.manifest(rolled, ns)
					if err != nil || restored != string(raw) {
						t.Fatal("version round trip changed the registered Git file")
					}
				}
				live = map[string]*u.Unstructured{}
				entries := []map[string]string{}
				if action != "remove" {
					for _, doc := range strings.Split(string(raw), "\n---\n") {
						var o u.Unstructured
						if json.Unmarshal([]byte(doc), &o) != nil {
							t.Fatal("invalid document")
						}
						gv := o.GroupVersionKind()
						if gv.Kind == "Secret" {
							t.Fatal("plaintext secret")
						}
						if gv.Kind == "Deployment" {
							if !strings.Contains(doc, `"name":"`+m.Active+`"`) {
								t.Fatal("wrong credential reference")
							}
							o.SetGeneration(1)
							o.Object["status"] = map[string]any{"observedGeneration": 1, "availableReplicas": 1, "replicas": 1, "updatedReplicas": 1}
						}
						labels := o.GetLabels()
						if labels == nil {
							labels = map[string]string{}
						}
						labels[fluxLabel+"name"] = "apps"
						labels[fluxLabel+"namespace"] = "flux"
						o.SetLabels(labels)
						o.SetUID("fixture")
						o.SetResourceVersion("5")
						live[dnsObjectGVR(&o).Resource+"/"+o.GetName()] = &o
						entries = append(entries, map[string]string{"id": ns + "_" + o.GetName() + "_" + gv.Group + "_" + gv.Kind, "v": gv.Version})
					}
				}
				data, _ := json.Marshal(entries)
				inventory = string(data)
			}
		})
	}
}
