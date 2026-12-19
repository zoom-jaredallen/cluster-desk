//go:build dnspi

package app

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"clusterdesk.local/clusterdesk/web"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

// Only the lab build adds TLS trust and host aliases to the fixture pods.
// Leave container images, credentials, selectors, arguments and RBAC untouched.
type piDNSLab struct {
	http.RoundTripper
	ip, ca string
}

func (l piDNSLab) RoundTrip(r *http.Request) (*http.Response, error) {
	path := r.URL.Path
	if r.Method == "POST" && (path == "/apis/apps/v1/namespaces/cd-dns-qaunifi/deployments" || path == "/apis/apps/v1/namespaces/cd-dns-qacf/deployments" || path == "/apis/apps/v1/namespaces/cd-dns-qaaws/deployments") {
		var deployment apps.Deployment
		defer r.Body.Close()
		if json.NewDecoder(r.Body).Decode(&deployment) != nil {
			return nil, fmt.Errorf("unexpected deployment")
		}
		pod := &deployment.Spec.Template.Spec
		pod.HostAliases = []core.HostAlias{{IP: l.ip, Hostnames: []string{"console.desk.test", "api.ui.com", "api.cloudflare.com", "route53.amazonaws.com", "route53.us-east-1.amazonaws.com"}}}
		pod.Volumes = append(pod.Volumes, core.Volume{Name: "fixture", VolumeSource: core.VolumeSource{ConfigMap: &core.ConfigMapVolumeSource{LocalObjectReference: core.LocalObjectReference{Name: "dns-fixture"}}}})
		for i := range pod.Containers {
			container := &pod.Containers[i]
			container.VolumeMounts = append(container.VolumeMounts, core.VolumeMount{Name: "fixture", MountPath: "/fixture", ReadOnly: true})
			container.Env = append(container.Env, core.EnvVar{Name: "SSL_CERT_FILE", Value: "/fixture/ca.pem"}, core.EnvVar{Name: "AWS_CA_BUNDLE", Value: "/fixture/ca.pem"})
		}
		if r.URL.Query().Get("dryRun") == "" {
			client := kube.NewClients("https://127.0.0.1:6443", &http.Client{Transport: l.RoundTripper})
			api, e := client.CoreV1()
			if e != nil {
				return nil, e
			}
			_, e = api.ConfigMaps(deployment.Namespace).Create(r.Context(), &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Name: "dns-fixture"}, Data: map[string]string{"ca.pem": l.ca}}, meta.CreateOptions{})
			if e != nil {
				return nil, e
			}
		}
		raw, _ := json.Marshal(deployment)
		r = r.Clone(r.Context())
		r.Body = io.NopCloser(bytes.NewReader(raw))
		r.ContentLength = int64(len(raw))
	}
	return l.RoundTripper.RoundTrip(r)
}
func TestExternalDNSPi(t *testing.T) {
	if os.Getenv("DESK_PI_GATE") != "1" {
		t.Skip()
	}
	host, _ := os.Hostname()
	if runtime.GOARCH != "arm64" || host != "pi5" {
		t.Fatal("wrong host")
	}
	runDNSLab(t, host, "Pi 5 qualification")
}

// TestExternalDNSAMD64 is restricted to the disposable private CI worker.
// A hosted run must never substitute an ambient kubeconfig or a shared node.
func TestExternalDNSAMD64(t *testing.T) {
	if os.Getenv("DESK_AMD64_GATE") != "1" {
		t.Skip()
	}
	id, err := strconv.ParseUint(os.Getenv("GITHUB_RUN_ID"), 10, 64)
	if err != nil || id == 0 || runtime.GOOS != "linux" || runtime.GOARCH != "amd64" ||
		os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ARCH") != "X64" ||
		os.Getenv("GITHUB_REPOSITORY") != "zoom-jaredallen/cluster-desk-qualification" {
		t.Fatal("expected the isolated AMD64 qualification runner")
	}
	runDNSLab(t, fmt.Sprintf("dns-amd64-%d", id), "AMD64 qualification")
}

func runDNSLab(t *testing.T, node, title string) {
	t.Helper()
	read := func(name string) string {
		v, e := os.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		return strings.TrimSpace(string(v))
	}
	key, ip, ca := read("gate.key"), read("service"), read("ca.pem")
	if len(key) < 48 || net.ParseIP(ip) == nil || !net.ParseIP(ip).IsPrivate() {
		t.Fatal("invalid lab configuration")
	}
	raw, e := exec.Command("sudo", "-n", "k3s", "kubectl", "config", "view", "--minify", "--raw").Output()
	if e != nil {
		t.Fatal("cannot load local k3s")
	}
	cfg, e := clientcmd.RESTConfigFromKubeConfig(raw)
	if e != nil || cfg.Host != "https://127.0.0.1:6443" {
		t.Fatal("wrong API")
	}
	tr, e := rest.TransportFor(cfg)
	if e != nil {
		t.Fatal("invalid transport")
	}
	c := kube.NewClients(cfg.Host, &http.Client{Transport: tr})
	api, e := c.CoreV1()
	if e != nil {
		t.Fatal(e)
	}
	ns, e := api.Namespaces().Get(t.Context(), "kube-system", meta.GetOptions{})
	if e != nil || string(ns.UID) != read("cluster.uid") {
		t.Fatal("wrong cluster")
	}
	nodes, e := api.Nodes().List(t.Context(), meta.ListOptions{})
	if e != nil || len(nodes.Items) != 1 || nodes.Items[0].Name != node || nodes.Items[0].Status.NodeInfo.Architecture != runtime.GOARCH {
		t.Fatal("wrong qualification node or architecture")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM([]byte(ca)) {
		t.Fatal("missing CA")
	}
	fixture := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots}, DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", ip+":443")
	}}
	files, _ := fs.Sub(web.Assets, "dist")
	t.Setenv("CLUSTERDESK_DNS", "")
	reg, e := modules.New("")
	if e != nil {
		t.Fatal(e)
	}
	s := &Server{Modules: reg, Mode: "local", Writes: true, ClusterName: title, Files: files, Cluster: &kube.Connection{Base: cfg.Host, Transport: piDNSLab{tr, ip, ca}}, dnsProviderTransport: fixture}
	handler := s.Handler()
	server := http.Server{Addr: "127.0.0.1:18736", ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Gate") != key || r.Host != "127.0.0.1:18736" || r.Method != "GET" && r.URL.Path != dnsMarketPath && !strings.HasPrefix(r.URL.Path, "/api/v1/dns/") {
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	})}
	time.AfterFunc(30*time.Minute, func() { server.Close() })
	t.Log(title, "gate ready")
	if err := server.ListenAndServe(); err != http.ErrServerClosed {
		t.Fatal(err)
	}
}
