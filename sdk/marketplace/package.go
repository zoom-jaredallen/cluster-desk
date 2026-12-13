// Package marketplace validates signed, declarative catalog metadata. No code
// or network operations are supplied by a publisher.
package marketplace

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	strict "sigs.k8s.io/json"
)

const Version = "marketplace.clusterdesk.local/v1"
const MaxBytes = 256 << 10

type Package struct {
	ID            string   `json:"id"`
	Kind          string   `json:"kind"`
	Version       string   `json:"version"`
	Title         string   `json:"title"`
	Architectures []string `json:"architectures"`
	MinHost       string   `json:"minHost"`
	Dependencies  []string `json:"dependencies"`
	Permissions   []string `json:"permissions"`
	MemoryMiB     int      `json:"memoryMiB"`
	CPUm          int      `json:"cpuM"`
	Artifact      string   `json:"artifact"`
	Digest        string   `json:"digest"`
}
type Index struct {
	APIVersion string    `json:"apiVersion"`
	Publisher  string    `json:"publisher"`
	Repository string    `json:"repository"`
	Revision   int       `json:"revision"`
	Packages   []Package `json:"packages"`
}

var id = regexp.MustCompile("^[a-z][a-z0-9-]{0,61}[a-z0-9]$|^[a-z]$")
var version = regexp.MustCompile(`^(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})\.(0|[1-9][0-9]{0,8})$`)
var digest = regexp.MustCompile("^sha256:[a-f0-9]{64}$")
var permission = regexp.MustCompile("^[a-z0-9][a-z0-9./:-]{0,126}$")

func decode(b []byte, out any) error {
	if len(b) > MaxBytes || !utf8.Valid(b) {
		return errors.New("expected UTF-8 JSON up to 256 KiB")
	}
	if issues, e := strict.UnmarshalStrict(b, out); e != nil || len(issues) > 0 {
		return errors.New("invalid JSON, field type, duplicate or unknown field")
	}
	return nil
}
func unique(values []string, re *regexp.Regexp) bool {
	if values == nil || len(values) > 64 {
		return false
	}
	seen := map[string]bool{}
	for _, v := range values {
		if !re.MatchString(v) || seen[v] {
			return false
		}
		seen[v] = true
	}
	return true
}
func (p Package) validate() error {
	if !id.MatchString(p.ID) || !version.MatchString(p.Version) || !version.MatchString(p.MinHost) || strings.TrimSpace(p.Title) == "" || len(p.Title) > 100 || strings.ContainsAny(p.Title, "\n\r\t") {
		return errors.New("invalid identity, title or numeric version")
	}
	if !validKind(p.Kind) {
		return errors.New("unsupported package kind")
	}
	if !unique(p.Architectures, id) || len(p.Architectures) == 0 {
		return errors.New("declare unique architectures")
	}
	for _, a := range p.Architectures {
		if a != "arm64" && a != "amd64" {
			return errors.New("unsupported architecture")
		}
	}
	if p.Kind == "vm-image" && len(p.Architectures) != 1 {
		return errors.New("each VM image must target one architecture")
	}
	if !unique(p.Dependencies, id) || slices.Contains(p.Dependencies, p.ID) || !unique(p.Permissions, permission) || p.CPUm < 0 || p.MemoryMiB < 0 || p.CPUm > 1<<30 || p.MemoryMiB > 1<<30 {
		return errors.New("invalid dependencies, permissions or resource requirements")
	}
	if p.Kind == "collection" && len(p.Dependencies) == 0 {
		return errors.New("empty collection")
	}
	u, e := url.Parse(p.Artifact)
	if e != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path == "" || (u.Scheme != "https" && u.Scheme != "oci") || !digest.MatchString(p.Digest) {
		return errors.New("expected credential-free HTTPS or OCI artifact and SHA-256 digest")
	}
	return nil
}
func Parse(b []byte) (Index, error) {
	var x Index
	if err := decode(b, &x); err != nil {
		return Index{}, err
	}
	if x.APIVersion != Version || !id.MatchString(x.Publisher) || !id.MatchString(x.Repository) || x.Revision < 1 || x.Revision > 2147483647 || len(x.Packages) < 1 || len(x.Packages) > 256 {
		return Index{}, errors.New("invalid index identity, revision or package count")
	}
	seen := map[string]bool{}
	for i, p := range x.Packages {
		if err := p.validate(); err != nil {
			return Index{}, fmt.Errorf("package %d: %w", i+1, err)
		}
		for _, arch := range p.Architectures {
			k := p.ID + "/" + p.Version + "/" + arch
			if seen[k] {
				return Index{}, errors.New("ambiguous package version for architecture")
			}
			seen[k] = true
		}
	}
	return x, nil
}
func Encode(x Index) ([]byte, error) {
	b, err := json.MarshalIndent(x, "", "  ")
	if err != nil {
		return nil, err
	}
	b = append(b, '\n')
	_, err = Parse(b)
	if err != nil {
		return nil, err
	}
	return b, nil
}
func Sign(b []byte, key ed25519.PrivateKey) (string, error) {
	if _, err := Parse(b); err != nil {
		return "", err
	}
	if len(key) != ed25519.PrivateKeySize {
		return "", errors.New("invalid signing key")
	}
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, b)), nil
}
func Fingerprint(k ed25519.PublicKey) string { h := sha256.Sum256(k); return hex.EncodeToString(h[:]) }

func validKind(k string) bool {
	return slices.Contains([]string{"vm-image", "application", "infrastructure", "extension", "viewer", "collection"}, k)
}
