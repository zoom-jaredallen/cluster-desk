package app

import (
	"context"
	"slices"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	typed "k8s.io/client-go/kubernetes/typed/core/v1"
)

// Only the namespace operator supplies attachment identities. A publisher
// declares the keys it needs and cannot select a live object.
type applicationAttachment struct {
	Kind     string   `json:"kind"`
	Name     string   `json:"name"`
	UID      string   `json:"uid"`
	Revision string   `json:"resourceVersion"`
	Keys     []string `json:"keys"`
}

func (g applicationApproval) permitsAttachments(in client.ApplicationIntent, p a.Profile) bool {
	count := 0
	if name := p.Permissions.ExistingServiceAccount; name != "" {
		b := g.Attachments["service-account"]
		if _, submitted := in.Answers["service-account"]; submitted || b.Kind != "ServiceAccount" || b.Name != name || name == "default" || !kube.Label(name) || b.UID == "" || b.Revision == "" || len(b.Keys) != 0 || !slices.Contains(p.Permissions.HostReads, "serviceaccounts") {
			return false
		}
		count++
	}
	valid := func(id, kind, resource string, keys []string) bool {
		count++
		b := g.Attachments[id]
		_, submitted := in.Answers[id]
		return !submitted && b.Kind == kind && kube.Name(b.Name) && b.UID != "" && b.Revision != "" && len(keys) > 0 && slices.Equal(b.Keys, keys) && slices.Contains(p.Permissions.HostReads, resource)
	}
	for _, c := range p.Credentials {
		if !slices.Equal(c.Sources, []string{"existingSecret"}) || !c.RetainOnUninstall || !valid(c.ID, "Secret", "secrets", c.RequiredKeys) {
			return false
		}
	}
	for _, f := range p.Configuration.Inputs {
		if f.Type == "configMapRef" && (!f.Required || f.When != nil || !valid(f.ID, "ConfigMap", "configmaps", f.RequiredKeys)) {
			return false
		}
	}
	return count == len(g.Attachments)
}

// A named, caller-scoped GET is needed for key presence. Neither data,
// data hashes nor API error text may escape this function.
func (b applicationAttachment) check(ctx context.Context, api typed.CoreV1Interface, ns string) a.Evidence {
	bad := a.Evidence{State: a.Incompatible}
	if !kube.Name(b.Name) || b.UID == "" || b.Revision == "" || (b.Kind == "ServiceAccount") != (len(b.Keys) == 0) {
		return bad
	}
	var m meta.ObjectMeta
	switch b.Kind {
	case "ServiceAccount":
		if b.Name == "default" {
			return bad
		}
		v, e := api.ServiceAccounts(ns).Get(ctx, b.Name, meta.GetOptions{})
		if e != nil {
			return applicationDiscoveryFailure(e)
		}
		if v.AutomountServiceAccountToken == nil || *v.AutomountServiceAccountToken || len(v.Secrets)+len(v.ImagePullSecrets) > 0 {
			return bad
		}
		m = v.ObjectMeta
	case "Secret":
		v, e := api.Secrets(ns).Get(ctx, b.Name, meta.GetOptions{})
		if e != nil {
			return applicationDiscoveryFailure(e)
		}
		if v.Type != core.SecretTypeOpaque || v.Immutable == nil || !*v.Immutable || len(v.Data) != len(b.Keys) {
			return bad
		}
		for _, key := range b.Keys {
			if len(v.Data[key]) == 0 {
				return bad
			}
		}
		m = v.ObjectMeta
	case "ConfigMap":
		v, e := api.ConfigMaps(ns).Get(ctx, b.Name, meta.GetOptions{})
		if e != nil {
			return applicationDiscoveryFailure(e)
		}
		if v.Immutable == nil || !*v.Immutable || len(v.BinaryData) > 0 || len(v.Data) != len(b.Keys) {
			return bad
		}
		for _, key := range b.Keys {
			if v.Data[key] == "" {
				return bad
			}
		}
		m = v.ObjectMeta
	default:
		return bad
	}
	if m.Namespace != ns || m.Name != b.Name || string(m.UID) != b.UID || m.ResourceVersion != b.Revision || m.DeletionTimestamp != nil || len(m.OwnerReferences) > 0 {
		return bad
	}
	return a.Evidence{State: a.Satisfied, Identity: a.Digest(b)}
}

// The reviewed Valkey probe sends authenticated PING and requires PONG.
// Never execute chart commands in the server or treat an open port as login.
func authenticatedValkey(pod core.PodSpec, ref applicationAttachment) bool {
	if len(pod.Containers) != 1 || ref.Kind != "Secret" || !slices.Equal(ref.Keys, []string{"default"}) {
		return false
	}
	c := pod.Containers[0]
	if c.ReadinessProbe == nil || c.ReadinessProbe.Exec == nil || len(c.Env) != 1 {
		return false
	}
	cmd := c.ReadinessProbe.Exec.Command
	if len(cmd) != 3 || cmd[0] != "sh" || cmd[1] != "-c" || deskDigest([]byte(cmd[2])) != "159363bcd72d0a17de76184a4388bb2145d98779a54e29481fa9057f3ff961c3" {
		return false
	}
	e := c.Env[0]
	if e.Name != "VALKEY_PROBE_PASSWORD" || e.ValueFrom == nil {
		return false
	}
	s := e.ValueFrom.SecretKeyRef
	return s != nil && s.Name == ref.Name && s.Key == "default" && (s.Optional == nil || !*s.Optional)
}
