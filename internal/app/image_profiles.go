package app

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/internal/kube"
	"k8s.io/apimachinery/pkg/util/validation"
)

// All referenced files come from the same administrator-mounted volume.
// Reload it on demand so profile removal or token rotation takes effect.
type imageProfileConfig struct {
	ID, Host, CAFile, TokenFile string
	Repositories, Namespaces    []string
}

func imageProfileFile(dir, key string) ([]byte, error) {
	invalid := kube.E(503, "Check the mounted image registry configuration.")
	if len(validation.IsConfigMapKey(key)) > 0 || strings.HasPrefix(key, ".") {
		return nil, invalid
	}
	f, err := os.Open(filepath.Join(dir, key))
	if err != nil {
		return nil, invalid
	}
	defer f.Close()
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
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&profiles) != nil || d.Decode(new(any)) != io.EOF || len(profiles) > 64 {
		return nil, invalid
	}
	seen := map[string]bool{}
	for _, p := range profiles {
		host, port, hasPort := strings.Cut(p.Host, ":")
		if !kube.Label(p.ID) || seen[p.ID] || len(validation.IsDNS1123Subdomain(host)) > 0 || hasPort && !validImagePort(port) || len(p.Repositories) == 0 || len(p.Namespaces) == 0 {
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
	if p.TokenFile != "" {
		token, err := imageProfileFile(dir, p.TokenFile)
		if err != nil {
			return src, err
		}
		src.token = strings.TrimSpace(string(token))
		if len(src.token) == 0 || len(src.token) > 8192 || strings.ContainsAny(src.token, " \t\r\n") {
			return src, invalid
		}
	}
	if p.CAFile != "" {
		ca, err := imageProfileFile(dir, p.CAFile)
		if err != nil {
			return src, err
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(ca) {
			return src, invalid
		}
		src.transport = &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10}
	}
	return src, nil
}
