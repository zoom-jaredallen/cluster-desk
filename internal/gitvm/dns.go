package gitvm

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	seal "github.com/bitnami/sealed-secrets/pkg/crypto"
	"go.yaml.in/yaml/v3"
)

var dnsUnsafe = errors.New("Check the dedicated DNS file and a plain Kustomization with an unmodified resources list.")

// Seal each value with strict namespace/name scope. No Secret is serialized.
func SealDNS(cert, ns, name string, data map[string][]byte) (json.RawMessage, error) {
	key, e := PublicKey(cert)
	if e != nil {
		return nil, e
	}
	encrypted := map[string]string{}
	for k, v := range data {
		value, e := seal.HybridEncrypt(rand.Reader, key, v, []byte(ns+"/"+name))
		if e != nil {
			return nil, dnsUnsafe
		}
		encrypted[k] = base64.StdEncoding.EncodeToString(value)
	}
	metadata := map[string]string{"name": name, "namespace": ns}
	return json.Marshal(map[string]any{"apiVersion": "bitnami.com/v1alpha1", "kind": "SealedSecret", "metadata": metadata, "spec": map[string]any{"encryptedData": encrypted, "template": map[string]any{"metadata": metadata, "type": "Opaque", "immutable": true}}})
}

func DNSHash(raw string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(raw))) }

// DNSFile edits one resource line only. Validate the previous ciphertext and
// rendered workload together before replacing or pruning either.
func DNSFile(read Read, root, ns, hash string, remove bool) ([]Change, string, error) {
	name := ns + ".yaml"
	if !SafePath(root) || !segment.MatchString(ns) || !strings.HasPrefix(ns, "cd-dns-") {
		return nil, "", dnsUnsafe
	}
	file := path.Join(root, name)
	index := path.Join(root, "kustomization.yaml")
	raw, e := read(index)
	if e != nil {
		return nil, "", e
	}
	n, e := parse(raw)
	if e != nil {
		return nil, "", dnsUnsafe
	}
	for i := 0; i < len(n.Content); i += 2 {
		switch n.Content[i].Value {
		case "kind", "apiVersion", "resources":
		default:
			return nil, "", dnsUnsafe
		}
	}
	r, e := resources(n)
	if e != nil || len(r.Content) == 0 {
		return nil, "", dnsUnsafe
	}
	line := 0
	for _, entry := range r.Content {
		if entry.Kind != yaml.ScalarNode || entry.Tag != "!!str" || !SafePath(strings.TrimPrefix(entry.Value, "./")) {
			return nil, "", dnsUnsafe
		}
		if strings.TrimPrefix(entry.Value, "./") == name {
			if line != 0 || entry.Value != name {
				return nil, "", dnsUnsafe
			}
			line = entry.Line
		}
	}
	old, e := read(file)
	if hash == "" {
		if remove || line != 0 || e != errMissing {
			return nil, "", dnsUnsafe
		}
	} else if e != nil || line == 0 || DNSHash(old) != hash {
		return nil, "", dnsUnsafe
	}
	changes := []Change{{Path: file}}
	if !remove && hash != "" {
		return changes, old, nil
	}
	lines := strings.Split(raw, "\n")
	if remove {
		if len(r.Content) < 2 || strings.TrimSpace(lines[line-1]) != "- "+name {
			return nil, "", dnsUnsafe
		}
		lines = append(lines[:line-1], lines[line:]...)
		changes[0].Content = "# ExternalDNS profile removed.\n"
	} else {
		last := r.Content[len(r.Content)-1]
		row := lines[last.Line-1]
		if strings.TrimSpace(row) != "- "+last.Value {
			return nil, "", dnsUnsafe
		}
		lines[last.Line-1] += "\n" + row[:len(row)-len(strings.TrimLeft(row, " "))] + "- " + name
	}
	updated := strings.Join(lines, "\n")
	check, e := parse(updated)
	if e != nil || field(check, "resources").Kind != yaml.SequenceNode {
		return nil, "", dnsUnsafe
	}
	return append(changes, Change{Path: index, Content: updated}), old, nil
}
