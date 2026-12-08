package gitvm

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	seal "github.com/bitnami/sealed-secrets/pkg/crypto"
	"path"
	"strings"
	"time"
)

const Secret = "cluster-desk-github"
const FileName = "cluster-desk-github-sealed.yaml"

func sealed(key *rsa.PublicKey, ns, token string) (string, error) {
	ciphertext, err := seal.HybridEncrypt(rand.Reader, key, []byte(token), []byte(ns+"/"+Secret))
	if err != nil {
		return "", unsafe
	}
	meta := map[string]string{"name": Secret, "namespace": ns}
	data := map[string]any{"apiVersion": "bitnami.com/v1alpha1", "kind": "SealedSecret", "metadata": meta, "spec": map[string]any{"encryptedData": map[string]string{"token": base64.StdEncoding.EncodeToString(ciphertext)}, "template": map[string]any{"metadata": meta, "type": "Opaque"}}}
	b, err := json.MarshalIndent(data, "", "  ")
	return string(b) + "\n", err
}
func PublicKey(cert string) (*rsa.PublicKey, error) {
	invalid := errors.New("Check the pinned Sealed Secrets controller certificate and its expiry.")
	block, _ := pem.Decode([]byte(cert))
	if block == nil {
		return nil, invalid
	}
	c, e := x509.ParseCertificate(block.Bytes)
	if e != nil || time.Now().Before(c.NotBefore) || time.Now().After(c.NotAfter) {
		return nil, invalid
	}
	key, ok := c.PublicKey.(*rsa.PublicKey)
	if !ok || key.N.BitLen() < 2048 {
		return nil, invalid
	}
	return key, nil
}

// Bootstrap and rotation use the newly supplied token, even if the old one expired.
func (g Git) Save(ctx context.Context, sha, dir, ns, cert string) (string, error) {
	key, e := PublicKey(cert)
	if e != nil {
		return "", e
	}
	if !SafePath(dir) || !segment.MatchString(ns) {
		return "", unsafe
	}
	p := path.Join(dir, "kustomization.yaml")
	s, e := g.File(ctx, sha, p)
	if e != nil {
		return "", e
	}
	n, e := parse(s)
	if e != nil {
		return "", e
	}
	r, e := resources(n)
	if e != nil || len(r.Content) == 0 {
		return "", unsafe
	}
	if nsValue := text(n, "namespace"); nsValue != "" && nsValue != ns {
		return "", unsafe
	}
	file := path.Join(dir, FileName)
	old, e := g.File(ctx, sha, file)
	count := 0
	for _, v := range r.Content {
		if strings.TrimPrefix(v.Value, "./") == FileName {
			count++
		}
	}
	var changes []Change
	switch {
	case e == errMissing && count == 0:
		last := r.Content[len(r.Content)-1]
		lines := strings.Split(s, "\n")
		line := lines[last.Line-1]
		if strings.TrimSpace(line) != "- "+last.Value {
			return "", unsafe
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " "))]
		lines[last.Line-1] += "\n" + indent + "- " + FileName
		updated := strings.Join(lines, "\n")
		check, err := parse(updated)
		if err != nil || len(field(check, "resources").Content) != len(r.Content)+1 {
			return "", unsafe
		}
		changes = append(changes, Change{Path: p, Content: updated})
	case e == nil && count == 1:
		obj, err := parse(old)
		// Rotate only our exact dedicated manifest. Never overwrite extra fields,
		// a different scope or another controller's template.
		if err != nil || len(obj.Content) != 8 || len(field(obj, "metadata").Content) != 4 || len(field(obj, "spec").Content) != 4 || text(obj, "kind") != "SealedSecret" || text(obj, "apiVersion") != "bitnami.com/v1alpha1" || text(field(obj, "metadata"), "name") != Secret || text(field(obj, "metadata"), "namespace") != ns {
			return "", unsafe
		}
		spec := field(obj, "spec")
		data, template := field(spec, "encryptedData"), field(spec, "template")
		meta := field(template, "metadata")
		if len(data.Content) != 2 || text(data, "token") == "" || len(template.Content) != 4 || text(template, "type") != "Opaque" || len(meta.Content) != 4 || text(meta, "name") != Secret || text(meta, "namespace") != ns {
			return "", unsafe
		}
	default:
		return "", unsafe
	}
	encrypted, e := sealed(key, ns, g.Token)
	if e != nil {
		return "", e
	}
	return g.Commit(ctx, sha, "Seal Cluster Desk GitHub access", append(changes, Change{Path: file, Content: encrypted})...)
}
