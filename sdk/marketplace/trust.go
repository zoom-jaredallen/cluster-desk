package marketplace

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
)

// Grants are operator configuration, never read from a publisher index.
type Grant struct {
	Publisher       string   `json:"publisher"`
	Repository      string   `json:"repository"`
	PublicKey       string   `json:"publicKey"`
	Kinds           []string `json:"kinds"`
	MinimumRevision int      `json:"minimumRevision"`
	Viewers         []string `json:"viewers,omitempty"`
}
type Policy struct {
	APIVersion string   `json:"apiVersion"`
	Grants     []Grant  `json:"grants"`
	Revoked    []string `json:"revoked"`
}
type Authority struct {
	Grant
	Fingerprint string
	Key         ed25519.PublicKey
	Revoked     bool
}
type Store struct {
	authorities []Authority
	revoked     []string
}

func NewStore(data []byte) (*Store, error) {
	var p Policy
	if err := decode(data, &p); err != nil {
		return nil, err
	}
	if p.APIVersion != Version || len(p.Grants) > 64 || len(p.Revoked) > 128 {
		return nil, errors.New("invalid trust policy")
	}
	s := &Store{revoked: p.Revoked}
	for _, f := range p.Revoked {
		if !digest.MatchString("sha256:" + f) {
			return nil, errors.New("invalid revoked fingerprint")
		}
	}
	owners := map[string]string{}
	for _, g := range p.Grants {
		k, err := base64.StdEncoding.Strict().DecodeString(g.PublicKey)
		if err != nil || len(k) != ed25519.PublicKeySize || !id.MatchString(g.Publisher) || !id.MatchString(g.Repository) || !unique(g.Kinds, id) || len(g.Kinds) == 0 || g.MinimumRevision < 1 || g.MinimumRevision > 2147483647 || g.Viewers != nil && !unique(g.Viewers, id) {
			return nil, errors.New("invalid publisher grant")
		}
		for _, kind := range g.Kinds {
			if !validKind(kind) {
				return nil, errors.New("unknown package kind in grant")
			}
		}
		fp := Fingerprint(k)
		for _, a := range s.authorities {
			if a.Repository == g.Repository && (a.Publisher != g.Publisher || a.Fingerprint == fp || a.MinimumRevision != g.MinimumRevision) {
				return nil, errors.New("conflicting repository grants")
			}
		}
		for _, v := range g.Viewers {
			if !slices.Contains(g.Kinds, "viewer") || owners[v] != "" && owners[v] != g.Repository {
				return nil, errors.New("conflicting viewer ownership")
			}
			owners[v] = g.Repository
		}
		s.authorities = append(s.authorities, Authority{g, fp, k, slices.Contains(p.Revoked, fp)})
	}
	return s, nil
}
func (s *Store) Authorities() []Authority {
	if s == nil {
		return nil
	}
	out := slices.Clone(s.authorities)
	for i := range out {
		out[i].Key = slices.Clone(out[i].Key)
		out[i].Viewers = slices.Clone(out[i].Viewers)
		out[i].Kinds = slices.Clone(out[i].Kinds)
	}
	return out
}
func (s *Store) Revoked(fp string) bool { return s != nil && slices.Contains(s.revoked, fp) }
func (s *Store) Verify(b []byte, signature string) (Index, string, error) {
	x, e := Parse(b)
	if e != nil {
		return Index{}, "", e
	}
	if len(signature) > 256 {
		return Index{}, "", errors.New("invalid signature length")
	}
	sig, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(signature))
	if err == nil {
		for _, a := range s.Authorities() {
			if a.Revoked || a.Publisher != x.Publisher || a.Repository != x.Repository || x.Revision < a.MinimumRevision || !ed25519.Verify(a.Key, b, sig) {
				continue
			}
			for _, p := range x.Packages {
				if !slices.Contains(a.Kinds, p.Kind) {
					return Index{}, "", errors.New("package kind outside publisher grant")
				}
			}
			return x, a.Fingerprint, nil
		}
	}
	return Index{}, "", errors.New("check publisher, repository, minimum revision, revocation and signature")
}
