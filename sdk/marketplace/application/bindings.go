package application

import (
	"errors"
	"maps"
	"slices"

	core "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

// Keep chart-owned configuration separate from retained, operator-owned
// references. A whole-volume reference requires an exact live key set.
type attachmentKeys map[string]map[string]bool

func (b attachmentKeys) declare(kind string, name any, keys []string) bool {
	n, ok := name.(string)
	id := kind + "/" + n
	if !ok || len(validation.IsDNS1123Subdomain(n)) != 0 || len(keys) == 0 || b[id] != nil {
		return false
	}
	b[id] = map[string]bool{}
	for _, k := range keys {
		if len(validation.IsConfigMapKey(k)) != 0 {
			return false
		}
		b[id][k] = false
	}
	return true
}

func (inv inventory) attachments(p Profile, i Intent) (attachmentKeys, error) {
	invalid := errors.New("invalid or ambiguous attachment")
	b := attachmentKeys{}
	for name, keys := range inv.configs {
		if !b.declare("ConfigMap", name, keys) {
			return nil, invalid
		}
	}
	for _, c := range p.Credentials {
		if !slices.Equal(c.Sources, []string{"existingSecret"}) || !c.RetainOnUninstall || !b.declare("Secret", i.Answers[c.ID], c.RequiredKeys) {
			return nil, invalid
		}
	}
	for _, f := range p.Configuration.Inputs {
		if f.Type == "configMapRef" && (!f.Required || f.When != nil || !b.declare("ConfigMap", i.Answers[f.ID], f.RequiredKeys)) {
			return nil, invalid
		}
	}
	return b, nil
}

func (b attachmentKeys) use(id, key string) bool {
	keys := b[id]
	if _, ok := keys[key]; !ok {
		return false
	}
	keys[key] = true
	return true
}

func (b attachmentKeys) environment(e core.EnvVar) bool {
	if e.ValueFrom == nil {
		return true
	}
	v := *e.ValueFrom
	if ref := v.FieldRef; ref != nil {
		v.FieldRef = nil
		// Charts may omit the default v1 on the pod's own IP selector.
		ownIP := ref.FieldPath == "status.podIP" && (ref.APIVersion == "" || ref.APIVersion == "v1")
		ownName := ref.FieldPath == "metadata.name" && ref.APIVersion == "v1"
		return e.Value == "" && v == (core.EnvVarSource{}) && (ownName || ownIP)
	}
	s, c := v.SecretKeyRef, v.ConfigMapKeyRef
	v.SecretKeyRef = nil
	v.ConfigMapKeyRef = nil
	if v != (core.EnvVarSource{}) || e.Value != "" || (s == nil) == (c == nil) {
		return false
	}
	if s != nil {
		return (s.Optional == nil || !*s.Optional) && b.use("Secret/"+s.Name, s.Key)
	}
	return (c.Optional == nil || !*c.Optional) && b.use("ConfigMap/"+c.Name, c.Key)
}

func (b attachmentKeys) mount(v core.Volume, m core.VolumeMount) bool {
	var id string
	if s := v.Secret; s != nil {
		if !m.ReadOnly || s.Optional != nil && *s.Optional || m.SubPath != "" {
			return false
		}
		id = "Secret/" + s.SecretName
		if len(s.Items) > 0 {
			seen := map[string]bool{}
			for _, item := range s.Items {
				if item.Key != item.Path || seen[item.Key] || !b.use(id, item.Key) {
					return false
				}
				seen[item.Key] = true
			}
			return true
		}
	} else {
		c := v.ConfigMap
		if c.Optional != nil && *c.Optional || len(c.Items) > 0 {
			return false
		}
		id = "ConfigMap/" + c.Name
		if m.SubPath != "" {
			return b.use(id, m.SubPath)
		}
	}
	for k := range b[id] {
		b[id][k] = true
	}
	return len(b[id]) != 0
}

func (b attachmentKeys) complete() bool {
	for _, keys := range b {
		for used := range maps.Values(keys) {
			if !used {
				return false
			}
		}
	}
	return true
}

// envFrom imports every key. Require exact sources and reject key shadowing
// across all imports and explicitly declared environment variables.
func (b attachmentKeys) imports(c core.Container) bool {
	if len(c.EnvFrom) == 0 {
		return true
	}
	names := map[string]bool{}
	for _, e := range c.Env {
		names[e.Name] = true
	}
	for _, source := range c.EnvFrom {
		if source.Prefix != "" || (source.ConfigMapRef == nil) == (source.SecretRef == nil) {
			return false
		}
		var id string
		var optional *bool
		if ref := source.ConfigMapRef; ref != nil {
			id, optional = "ConfigMap/"+ref.Name, ref.Optional
		} else {
			id, optional = "Secret/"+source.SecretRef.Name, source.SecretRef.Optional
		}
		if len(b[id]) == 0 || optional != nil && *optional {
			return false
		}
		for key := range b[id] {
			if names[key] || len(validation.IsEnvVarName(key)) > 0 {
				return false
			}
			names[key] = true
			b[id][key] = true
		}
	}
	return true
}
