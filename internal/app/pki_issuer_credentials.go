package app

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"maps"
	"net/http"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

const (
	pkiCredentialPrefix = "clusterdesk-pki-"
	pkiCredentialLabel  = "clusterdesk.local/issuer-credential"
)

type pkiIssuerCredential struct {
	purpose, name, mode string
	keys                []string
}

type pkiCredentialBinding struct {
	Namespace, Name, UID, Version string
}

func pkiIssuerCredentials(cfg client.PKIIssuerConfig, creating bool) []pkiIssuerCredential {
	out := []pkiIssuerCredential{}
	add := func(purpose, raw, defaultKey, mode string) {
		if raw == "" {
			return
		}
		name, key := pkiRef(raw)
		if key == "" {
			key = defaultKey
		}
		keys := []string{key}
		switch mode {
		case "ca":
			keys = []string{"tls.crt", "tls.key"}
		case "tpp":
			keys = []string{"access-token"}
		}
		out = append(out, pkiIssuerCredential{purpose: purpose, name: name, mode: mode, keys: keys})
	}
	p := cfg.Settings
	switch cfg.Provider {
	case "ca":
		add("Signing CA", p["signingSecret"], "", "ca")
	case "acme":
		mode := "account"
		if p["reuseAccount"] != "true" {
			mode = "generated"
			if creating {
				mode = "new"
			}
		}
		add("ACME account key", p["accountKey"], "tls.key", mode)
		add("External account binding", p["eabSecret"], "", "")
		for _, solver := range cfg.Solvers {
			q := solver.Settings
			switch solver.Type {
			case "route53":
				add("Route 53 access key ID", q["accessKey"], "", "")
				add("Route 53 secret access key", q["secretAccessKey"], "", "")
			case "cloudflare":
				add("Cloudflare API token", q["apiToken"], "", "")
				add("Cloudflare API key", q["apiKey"], "", "")
			}
		}
	case "vault":
		add("Vault authentication token", p["tokenSecret"], "", "")
		add("Vault server CA", p["caSecret"], "ca.crt", "bundle")
	case "venafiCloud":
		add("Venafi API token", p["apiToken"], "api-key", "")
	case "venafiTPP":
		add("Venafi credentials", p["loginSecret"], "", "tpp")
		add("Venafi server CA", p["caSecret"], "ca.crt", "bundle")
	}
	return out
}

func pkiPublicBundle(data []byte) bool {
	if len(data) == 0 || len(data) > 1<<16 {
		return false
	}
	for count := 0; count < 16; count++ {
		data = bytes.TrimSpace(data)
		if !bytes.HasPrefix(data, []byte("-----BEGIN CERTIFICATE-----")) {
			return false
		}
		endMarker := []byte("-----END CERTIFICATE-----")
		end := bytes.Index(data, endMarker)
		if end < 0 {
			return false
		}
		end += len(endMarker)
		segment, rest := data[:end], data[end:]
		block, remainder := pem.Decode(segment)
		if len(remainder) > 0 || bytes.Count(segment, []byte("-----BEGIN")) != 1 || block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 {
			return false
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return false
		}
		if len(bytes.TrimSpace(rest)) == 0 {
			return true
		}
		data = rest
	}
	return false
}

func pkiTLSKeyPair(crt, key []byte) *x509.Certificate {
	if len(crt) > 1<<16 || len(key) > 1<<16 || !pkiPublicBundle(crt) {
		return nil
	}
	pair, err := tls.X509KeyPair(crt, key)
	if err != nil || pair.Leaf == nil {
		return nil
	}
	return pair.Leaf
}

func pkiCredentialInspect(ref pkiIssuerCredential, secret *core.Secret) (state, expiry string, keys []string) {
	keys = slices.Clone(ref.keys)
	if ref.mode == "new" {
		return "invalid", "", keys
	}
	if ref.mode == "tpp" && len(secret.Data["access-token"]) == 0 {
		keys = []string{"username", "password"}
	}
	for _, key := range keys {
		if key == "" || len(secret.Data[key]) == 0 {
			return "missingKey", "", keys
		}
	}
	switch ref.mode {
	case "ca":
		leaf := pkiTLSKeyPair(secret.Data["tls.crt"], secret.Data["tls.key"])
		if leaf == nil || !leaf.IsCA || !leaf.BasicConstraintsValid || leaf.KeyUsage&x509.KeyUsageCertSign == 0 ||
			time.Now().Before(leaf.NotBefore) || !time.Now().Before(leaf.NotAfter) {
			return "invalid", "", keys
		}
		expiry = leaf.NotAfter.UTC().Format(time.RFC3339)
	case "bundle":
		if !pkiPublicBundle(secret.Data[keys[0]]) {
			return "invalid", "", keys
		}
	case "generated", "account":
		block, _ := pem.Decode(secret.Data[keys[0]])
		if block == nil {
			return "invalid", "", keys
		}
		switch block.Type {
		case "RSA PRIVATE KEY":
			if _, err := x509.ParsePKCS1PrivateKey(block.Bytes); err != nil {
				return "invalid", "", keys
			}
		case "EC PRIVATE KEY":
			if _, err := x509.ParseECPrivateKey(block.Bytes); err != nil {
				return "invalid", "", keys
			}
		case "PRIVATE KEY":
			if _, err := x509.ParsePKCS8PrivateKey(block.Bytes); err != nil {
				return "invalid", "", keys
			}
		default:
			return "invalid", "", keys
		}
	}
	return "available", expiry, keys
}

func pkiCredentialRead(ctx context.Context, api coreclient.SecretInterface, ns, name string) (*core.Secret, error) {
	if !kube.Name(name) {
		return nil, kube.E(400, "Use a valid issuer credential Secret name.")
	}
	obj, err := api.Get(ctx, name, meta.GetOptions{})
	if err != nil {
		return nil, kube.SDKError(err)
	}
	if obj.Name != name || obj.Namespace != ns || obj.UID == "" || obj.ResourceVersion == "" || obj.DeletionTimestamp != nil {
		return nil, kube.E(409, "The Secret identity cannot be verified.")
	}
	return obj, nil
}

func (s *Server) pkiIssuerCredentialAllowed(r *http.Request, issuerScope, credentialNamespace string) bool {
	return kube.Label(credentialNamespace) && s.pkiIssuerCanManage(r, issuerScope) &&
		(s.Mode != "managed" || s.managesNamespace(r, credentialNamespace))
}

func pkiCredentialStates(ctx context.Context, c *kube.Clients, ns string, refs []pkiIssuerCredential, allow bool) []client.PKIIssuerCredentialRef {
	out := make([]client.PKIIssuerCredentialRef, 0, len(refs))
	var api coreclient.SecretInterface
	if len(refs) > 0 && allow && ns != "" {
		if k, err := c.CoreV1(); err == nil {
			api = k.Secrets(ns)
		}
	}
	for _, ref := range refs {
		keys := []string{}
		for _, key := range ref.keys {
			if key != "" {
				keys = append(keys, key)
			}
		}
		row := client.PKIIssuerCredentialRef{Purpose: ref.purpose, Name: ref.name, Keys: keys, State: "unverified"}
		if api != nil {
			secret, err := pkiCredentialRead(ctx, api, ns, ref.name)
			if resourceMissing(err) {
				row.State = "missing"
			} else if err == nil {
				row.State, row.NotAfter, row.Keys = pkiCredentialInspect(ref, secret)
			}
		}
		out = append(out, row)
	}
	return out
}

func pkiCheckCredentialBindings(ctx context.Context, c *kube.Clients, ns string, refs []pkiIssuerCredential) ([]pkiCredentialBinding, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	if ns == "" {
		return nil, kube.E(409, "Configure the cert-manager cluster resource namespace before using ClusterIssuer credentials.")
	}
	k, err := c.CoreV1()
	if err != nil {
		return nil, certError(err, "Issuer credential access is unavailable.")
	}
	api := k.Secrets(ns)
	out := make([]pkiCredentialBinding, 0, len(refs))
	for _, ref := range refs {
		binding := pkiCredentialBinding{Namespace: ns, Name: ref.name}
		obj, err := pkiCredentialRead(ctx, api, ns, ref.name)
		if resourceMissing(err) && (ref.mode == "new" || ref.mode == "generated") {
			out = append(out, binding)
			continue
		}
		if err != nil {
			return nil, certError(err, ref.purpose+" Secret could not be verified in "+ns+".")
		}
		binding.UID, binding.Version = string(obj.UID), obj.ResourceVersion
		state, _, _ := pkiCredentialInspect(ref, obj)
		if state != "available" {
			message := "Verify the " + ref.purpose + " Secret, required keys and material in " + ns + "."
			if ref.mode == "new" {
				message = "The ACME account key name is already occupied. Choose a new Secret name or explicitly reuse an existing ACME account."
			}
			return nil, kube.E(409, message)
		}
		out = append(out, binding)
	}
	return out, nil
}

func (s *Server) pkiIssuerCredentialChange(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	w.Header().Set("Cache-Control", "no-store")
	if os.Getenv("CLUSTERDESK_PKI_ISSUER_CREDENTIALS") != "true" {
		return kube.E(403, "Issuer credential writes are disabled.")
	}
	scope := r.PathValue("ns")
	ns := pkiCredentialNamespace(scope)
	if ns == "" {
		return kube.E(409, "Configure the cert-manager cluster resource namespace before managing ClusterIssuer credentials.")
	}
	if s.Mode == "managed" && !s.pkiIssuerCredentialAllowed(r, scope, ns) {
		return kube.E(403, "The issuer credential namespace is outside the current administrative scope.")
	}
	var in client.PKIIssuerCredentialChange
	if err := decodeLimit(w, r, &in, 160<<10); err != nil {
		return err
	}
	var typ core.SecretType
	switch in.Type {
	case "tls":
		typ = core.SecretTypeTLS
	case "opaque":
		typ = core.SecretTypeOpaque
	default:
		return kube.E(400, "Choose an opaque provider credential or a TLS key pair.")
	}
	if !kube.Name(in.Name) || !strings.HasPrefix(in.Name, pkiCredentialPrefix) || len(in.Name) <= len(pkiCredentialPrefix) ||
		(in.Action != "create" && in.Action != "rotate") || len(in.Values) < 1 || len(in.Values) > 16 {
		return kube.E(400, "Use a clusterdesk-pki- Secret name and one to sixteen credential keys.")
	}
	if in.Action == "rotate" && typ == core.SecretTypeTLS {
		return kube.E(409, "Create a separate TLS credential and use a parallel issuer for a signing key replacement.")
	}
	data := make(map[string][]byte, len(in.Values))
	for key, value := range in.Values {
		if !pkiSecretKey(key) || value == "" || len(value) > 1<<16 || typ == core.SecretTypeOpaque &&
			(strings.Contains(value, "PRIVATE KEY-----") || key == "tls.key" || key == "tls.crt") {
			return kube.E(400, "Use valid keys and nonempty values. TLS material requires the TLS key pair type.")
		}
		data[key] = []byte(value)
	}
	if typ == core.SecretTypeTLS && (len(data) != 2 || pkiTLSKeyPair(data["tls.crt"], data["tls.key"]) == nil) {
		return kube.E(400, "Supply matching PEM tls.crt and tls.key values.")
	}
	created(w, in.Name)
	confirm := in.Confirm
	in.Confirm = nil
	if a, ok := w.(*activityWriter); ok {
		a.scope = ns
		a.operation = in.Action
		a.action = "review"
		if confirm != nil {
			a.action = "apply"
		}
	}
	ctx := r.Context()
	c := kube.NewClients(s.Cluster.Base, h)
	binding := pkiIssuerBinding{
		Actor: s.principal(r).actor, Cluster: s.Cluster.Base, Kind: pkiIssuerScope(scope).kind + "Credential",
		Namespace: ns, Name: in.Name, Intent: in,
	}
	if err := pkiIssuerConfirmation(&binding, confirm); err != nil {
		return err
	}
	var err error
	binding.NamespaceUID, err = pkiIssuerNamespace(ctx, c, ns)
	if err != nil {
		return err
	}
	k, err := c.CoreV1()
	if err != nil {
		return certError(err, "Issuer credential access is unavailable.")
	}
	api := k.Secrets(ns)
	live, err := pkiCredentialRead(ctx, api, ns, in.Name)
	draft := &core.Secret{ObjectMeta: meta.ObjectMeta{
		Name: in.Name, Namespace: ns, Labels: map[string]string{certManagerLabel: "clusterdesk", pkiCredentialLabel: "true"},
	}, Type: typ, Data: data}
	if in.Action == "create" {
		if err == nil {
			return kube.E(409, "This Secret already exists. Select it by reference or use a new name.")
		}
		if !resourceMissing(err) {
			return certError(err, "Secret name availability could not be verified.")
		}
	} else {
		if err != nil {
			return certError(err, "The existing credential Secret could not be verified.")
		}
		if !pkiCredentialOwned(live) || !slices.ContainsFunc(live.ManagedFields, func(entry meta.ManagedFieldsEntry) bool {
			return entry.Manager == "clusterdesk-pki-credentials"
		}) || live.Type != typ || live.Immutable != nil && *live.Immutable ||
			!slices.Equal(slices.Sorted(maps.Keys(live.Data)), slices.Sorted(maps.Keys(data))) {
			return kube.E(409, "Use an existing Cluster Desk credential with matching type and keys, or create a replacement Secret.")
		}
		if reflect.DeepEqual(live.Data, data) {
			return kube.E(409, "Supply at least one replacement credential value.")
		}
		binding.TargetUID, binding.TargetVersion = string(live.UID), live.ResourceVersion
		draft = live.DeepCopy()
		draft.Data = data
	}
	if err := pkiIssuerVerifyReview(binding, confirm); err != nil {
		return err
	}
	if err := pkiCredentialPersist(ctx, api, draft, live, true); err != nil {
		return err
	}
	result := client.PKIIssuerCredentialResult{State: "review", Name: in.Name, Namespace: ns, Keys: slices.Sorted(maps.Keys(data))}
	if confirm == nil {
		result.Token, result.Expires = binding.token(), &binding.Expires
		output(w, http.StatusOK, result)
		return nil
	}
	binding.NamespaceUID, err = pkiIssuerNamespace(ctx, c, ns)
	if err != nil {
		return err
	}
	if err := pkiIssuerVerifyReview(binding, confirm); err != nil {
		return err
	}
	if err := pkiCredentialPersist(ctx, api, draft, live, false); err != nil {
		return err
	}
	result.State = "accepted"
	output(w, http.StatusAccepted, result)
	return nil
}

func pkiCredentialOwned(obj *core.Secret) bool {
	return obj != nil && obj.Labels[certManagerLabel] == "clusterdesk" && obj.Labels[pkiCredentialLabel] == "true" &&
		len(obj.OwnerReferences) == 0 && len(obj.Finalizers) == 0 && pkiOwner(obj) == "Direct" &&
		strings.HasPrefix(obj.Name, pkiCredentialPrefix)
}

func pkiCredentialPersist(ctx context.Context, api coreclient.SecretInterface, draft, live *core.Secret, review bool) error {
	var dry []string
	if review {
		dry = []string{meta.DryRunAll}
	}
	var got *core.Secret
	var err error
	if live == nil {
		got, err = api.Create(ctx, draft, meta.CreateOptions{DryRun: dry, FieldValidation: meta.FieldValidationStrict, FieldManager: "clusterdesk-pki-credentials"})
	} else {
		patch, _ := json.Marshal([]map[string]any{
			{"op": "test", "path": "/metadata/uid", "value": live.UID},
			{"op": "test", "path": "/metadata/resourceVersion", "value": live.ResourceVersion},
			{"op": "replace", "path": "/data", "value": draft.Data},
		})
		got, err = api.Patch(ctx, draft.Name, types.JSONPatchType, patch, meta.PatchOptions{DryRun: dry, FieldValidation: meta.FieldValidationStrict, FieldManager: "clusterdesk-pki-credentials"})
	}
	if err != nil {
		return certError(err, "Kubernetes did not admit the credential change. Check access, ownership and Secret policy.")
	}
	if !pkiCredentialOwned(got) || got.Name != draft.Name || got.Namespace != draft.Namespace ||
		got.Type != draft.Type || !reflect.DeepEqual(got.Immutable, draft.Immutable) ||
		!reflect.DeepEqual(got.Labels, draft.Labels) || !reflect.DeepEqual(got.Annotations, draft.Annotations) ||
		!reflect.DeepEqual(got.Data, draft.Data) || live != nil && got.UID != live.UID ||
		!review && (got.UID == "" || got.ResourceVersion == "") {
		return kube.E(409, "Admission changed the credential Secret. Inspect Secret policy before retrying.")
	}
	return nil
}
