package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"golang.org/x/crypto/ssh"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	typed "k8s.io/client-go/kubernetes/typed/core/v1"
)

const libraryName = "clusterdesk-ssh-public-keys"
const sshLabel = "clusterdesk.local/ssh"
const bootFingerprint = "clusterdesk.local/first-boot-key"

func resourceMissing(err error) bool { var e *kube.Error; return errors.As(err, &e) && e.Code == 404 }
func (s *Server) sshScope(r *http.Request, ns string) error {
	if ns != "" && !kube.Label(ns) {
		return kube.E(400, "Invalid namespace")
	}
	if s.Mode == "proxy-viewer" || s.Mode == "managed" && (s.principal(r).role != "administrator" || ns != "" && !s.managesNamespace(r, ns)) {
		return kube.E(403, "SSH management requires administrator access in an enrolled namespace")
	}
	return nil
}

// Strip comments and refuse options, bundles and certificates. Only a freshly
// marshalled public line can leave the API or reach a guest.
func publicLine(raw string) (string, string, string, error) {
	invalid := kube.E(400, "Choose one OpenSSH public key without options or certificates")
	raw = strings.TrimSpace(raw)
	if len(raw) > 8192 || strings.ContainsAny(raw, "\r\n") {
		return "", "", "", invalid
	}
	k, _, opts, rest, err := ssh.ParseAuthorizedKey([]byte(raw))
	if err != nil || len(opts) > 0 || len(rest) > 0 || strings.Fields(raw)[0] != k.Type() {
		return "", "", "", invalid
	}
	if _, cert := k.(*ssh.Certificate); cert || k.Type() == "ssh-dss" {
		return "", "", "", invalid
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))), ssh.FingerprintSHA256(k), k.Type(), nil
}
func libraryKey(ns string, in client.SSHKeyInput, added string) (client.SSHKey, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" || len(name) > 96 || strings.IndexFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 || !slices.Contains([]string{"Imported", "Generated"}, in.Source) {
		return client.SSHKey{}, kube.E(400, "Choose a printable key name and valid source")
	}
	pub, fp, alg, err := publicLine(in.PublicKey)
	return client.SSHKey{Namespace: ns, Name: name, Source: in.Source, PublicKey: pub, Fingerprint: fp, Algorithm: alg, Added: added, Assignments: []string{}, FirstBoot: []string{}}, err
}

type storedKey struct {
	client.SSHKeyInput
	Added string
}

// Use the same simple Unicode folding as EqualFold on insertion and reload.
// Lowercasing alone conflates dotted I with i and misses final sigma.
func libraryNameKey(name string) string {
	return strings.Map(func(r rune) rune {
		key := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			key = min(key, next)
		}
		return key
	}, name)
}

func readLibrary(ctx context.Context, c typed.CoreV1Interface, ns string) (*core.ConfigMap, []client.SSHKey, error) {
	cm, err := c.ConfigMaps(ns).Get(ctx, libraryName, meta.GetOptions{})
	if resourceMissing(err) {
		return &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Name: libraryName, Namespace: ns, Labels: map[string]string{sshLabel: "library", ownerKey: "true"}}}, nil, nil
	}
	if err != nil {
		return nil, nil, kube.SDKError(err)
	}
	bad := kube.E(409, "The public key library is unmanaged or invalid. Check the namespace ConfigMap.")
	if cm.Labels[sshLabel] != "library" || cm.Labels[ownerKey] != "true" || len(cm.OwnerReferences) > 0 || cm.ResourceVersion == "" || len(cm.BinaryData) > 0 || len(cm.Data) != 1 || externallyManaged(cm.ObjectMeta) {
		return nil, nil, bad
	}
	var stored []storedKey
	if json.Unmarshal([]byte(cm.Data["keys.json"]), &stored) != nil {
		return nil, nil, bad
	}
	var keys []client.SSHKey
	names, fingerprints := map[string]bool{}, map[string]bool{}
	for _, entry := range stored {
		k, err := libraryKey(ns, entry.SSHKeyInput, entry.Added)
		_, dateErr := time.Parse(time.RFC3339, k.Added)
		name := libraryNameKey(k.Name)
		if err != nil || dateErr != nil || fingerprints[k.Fingerprint] || names[name] {
			return nil, nil, bad
		}
		fingerprints[k.Fingerprint] = true
		names[name] = true
		keys = append(keys, k)
	}
	return cm, keys, nil
}
func (s *Server) sshLibrary(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	ctx := r.Context()
	ns := r.PathValue("ns")
	if r.Method == "GET" {
		ns = r.URL.Query().Get("namespace")
	}
	if err := s.sshScope(r, ns); err != nil {
		return err
	}
	coreAPI, err := kube.NewClients(s.Cluster.Base, c).CoreV1()
	if err != nil {
		return err
	}
	if r.Method == "POST" {
		var in client.SSHKeyInput
		if err := decode(w, r, &in); err != nil {
			return err
		}
		k, err := libraryKey(ns, in, time.Now().UTC().Format(time.RFC3339))
		if err != nil {
			return err
		}
		cm, keys, err := readLibrary(ctx, coreAPI, ns)
		if err != nil {
			return err
		}
		name := libraryNameKey(k.Name)
		for _, other := range keys {
			if libraryNameKey(other.Name) == name || other.Fingerprint == k.Fingerprint {
				return kube.E(409, "This name or fingerprint already exists in this namespace")
			}
		}
		var stored []storedKey
		for _, item := range append(keys, k) {
			stored = append(stored, storedKey{client.SSHKeyInput{Name: item.Name, PublicKey: item.PublicKey, Source: item.Source}, item.Added})
		}
		data, _ := json.Marshal(stored)
		cm.Data = map[string]string{"keys.json": string(data)}
		if cm.ResourceVersion == "" {
			_, err = coreAPI.ConfigMaps(ns).Create(ctx, cm, meta.CreateOptions{})
		} else {
			patch, e := sshDataPatch(cm.ResourceVersion, cm.Data)
			if e != nil {
				return e
			}
			_, err = coreAPI.ConfigMaps(ns).Patch(ctx, cm.Name, types.JSONPatchType, patch, meta.PatchOptions{})
		}
		if err != nil {
			return kube.SDKError(err)
		}
		output(w, 201, k)
		return nil
	}
	scopes := []string{ns}
	if ns == "" {
		if s.Mode == "managed" && !s.allNamespaceAdmin(r) {
			scopes = s.Managed.namespaces
		} else {
			scopes = nil
			// Discover only library objects, never enumerate Secrets.
			opts := meta.ListOptions{LabelSelector: sshLabel + "=library", FieldSelector: "metadata.name=" + libraryName, Limit: 100}
			for {
				list, err := coreAPI.ConfigMaps("").List(ctx, opts)
				if err != nil {
					return kube.SDKError(err)
				}
				for _, cm := range list.Items {
					scopes = append(scopes, cm.Namespace)
				}
				opts.Continue = list.Continue
				if opts.Continue == "" {
					break
				}
			}
		}
	}
	out := client.SSHLibrary{Items: []client.SSHKey{}, Warnings: []string{}}
	for _, scope := range scopes {
		_, keys, err := readLibrary(ctx, coreAPI, scope)
		if err != nil {
			if ns != "" {
				return err
			}
			out.Warnings = append(out.Warnings, scope+" library unavailable. Select this namespace for details.")
			continue
		}
		if len(keys) > 0 && r.URL.Query().Get("usage") == "true" {
			if err := s.sshUsage(ctx, c, coreAPI, scope, keys); err != nil {
				out.Warnings = append(out.Warnings, scope+" has incomplete VM references. Refresh or check access before relying on assignment counts.")
			}
		}
		out.Items = append(out.Items, keys...)
	}
	output(w, 200, out)
	return nil
}

// Replace the complete reviewed set so removed public keys cannot survive a
// merge. Leave unrelated metadata alone and reject concurrent changes.
func sshDataPatch(version string, data any) ([]byte, error) {
	return json.Marshal([]map[string]any{
		{"op": "test", "path": "/metadata/resourceVersion", "value": version},
		{"op": "add", "path": "/data", "value": data},
	})
}
