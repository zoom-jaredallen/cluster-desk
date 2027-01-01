package app

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	"k8s.io/apimachinery/pkg/util/validation"
	strict "sigs.k8s.io/json"
)

// All referenced files come from the same administrator-mounted volume.
// Reload it on demand so profile removal or token rotation takes effect.
type imageProfileConfig struct {
	ID           string   `json:"id"`
	Host         string   `json:"host"`
	CAFile       string   `json:"caFile,omitempty"`
	TokenFile    string   `json:"tokenFile,omitempty"`
	AuthEndpoint string   `json:"authEndpoint,omitempty"`
	AuthService  string   `json:"authService,omitempty"`
	Repositories []string `json:"repositories"`
	Namespaces   []string `json:"namespaces"`
}

var imageAuthPath = regexp.MustCompile(`^(/[A-Za-z0-9._-]+)+$`)
var imageAuthService = mustBoundedASCII(1, 253, `^[A-Za-z0-9._:-]+$`)

func validImageFileKey(key string) bool {
	return len(validation.IsConfigMapKey(key)) == 0 && !strings.HasPrefix(key, ".")
}

func imageProfileFile(dir, key string) ([]byte, error) {
	invalid := kube.E(503, "Check the mounted image registry configuration.")
	if !validImageFileKey(key) {
		return nil, invalid
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, invalid
	}
	defer root.Close()
	// Kubernetes mounts its Secret keys through relative symlinks. OpenRoot
	// allows those links while confining reads to the mounted directory.
	if info, err := root.Stat(key); err != nil || !info.Mode().IsRegular() {
		return nil, invalid
	}
	f, err := root.Open(key)
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, invalid
	}
	b, err := io.ReadAll(io.LimitReader(f, (256<<10)+1))
	if err != nil || len(b) == 0 || len(b) > 256<<10 {
		return nil, invalid
	}
	return b, nil
}
func (s *Server) imageProfiles(ns string) ([]imageProfileConfig, error) {
	if s.ImageRegistryDir == "" {
		return nil, nil
	}
	raw, err := imageProfileFile(s.ImageRegistryDir, "profiles.json")
	if err != nil {
		return nil, err
	}
	invalid := kube.E(503, "Check the image registry profile settings.")
	var profiles, visible []imageProfileConfig
	issues, err := strict.UnmarshalStrict(raw, &profiles)
	if err != nil || len(issues) != 0 || profiles == nil || len(profiles) > 64 {
		return nil, invalid
	}
	seen := map[string]bool{}
	for _, p := range profiles {
		if !kube.Label(p.ID) || seen[p.ID] || !validImageHost(p.Host) || len(p.Repositories) == 0 || len(p.Namespaces) == 0 ||
			p.CAFile != "" && !validImageFileKey(p.CAFile) || p.TokenFile != "" && !validImageFileKey(p.TokenFile) {
			return nil, invalid
		}
		if _, ok := p.authentication(); !ok {
			return nil, invalid
		}
		seen[p.ID] = true
		for _, name := range p.Namespaces {
			if !kube.Label(name) {
				return nil, invalid
			}
		}
		for _, repo := range p.Repositories {
			if len(repo) > 255 || !imageRepositoryPattern.MatchString(repo) {
				return nil, invalid
			}
		}
		if slices.Contains(p.Namespaces, ns) {
			visible = append(visible, p)
		}
	}
	return visible, nil
}

func validImageHost(authority string) bool {
	host, port, hasPort := strings.Cut(authority, ":")
	return len(validation.IsDNS1123Subdomain(host)) == 0 && (!hasPort || validImagePort(port))
}

func (p imageProfileConfig) authentication() (*url.URL, bool) {
	if p.AuthEndpoint == "" && p.AuthService == "" {
		return nil, true
	}
	if p.TokenFile != "" || len(p.AuthEndpoint) > 1024 || !imageAuthService.MatchString(p.AuthService) {
		return nil, false
	}
	u, err := url.Parse(p.AuthEndpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || !validImageHost(u.Host) ||
		!imageAuthPath.MatchString(u.Path) || u.Path != path.Clean(u.Path) || u.RawPath != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.String() != p.AuthEndpoint {
		return nil, false
	}
	return u, true
}

func validImagePort(value string) bool {
	n := 0
	if len(value) > 5 {
		return false
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int(c-'0')
	}
	return n > 0 && n < 65536
}
func (p imageProfileConfig) source(dir string) (imageSource, error) {
	src := imageSource{host: p.Host, repositories: p.Repositories, namespaces: p.Namespaces}
	invalid := kube.E(503, "Check the registry trust and read credentials.")
	endpoint, ok := p.authentication()
	if !ok || !validImageHost(p.Host) {
		return src, invalid
	}
	src.authEndpoint, src.authService = endpoint, p.AuthService
	if p.TokenFile != "" {
		token, err := imageProfileFile(dir, p.TokenFile)
		if err != nil {
			return src, err
		}
		src.token = strings.TrimSpace(string(token))
		if !validImageBearer(src.token) {
			return src, invalid
		}
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if p.CAFile != "" {
		ca, err := imageProfileFile(dir, p.CAFile)
		if err != nil {
			return src, err
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(ca) {
			return src, invalid
		}
		tlsConfig.RootCAs = roots
	}
	src.transport = &http.Transport{TLSClientConfig: tlsConfig, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10}
	return src, nil
}
