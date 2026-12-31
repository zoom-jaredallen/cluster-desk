package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type stackSource struct {
	secret bool
	name   string
}

// An object can be referenced by multiple components. Record the outcome
// for each requested key on the first GET. Never cache the object or its
// values. Report failures in declaration order even across different objects.
func (q *stackRequest) configurationReferences() error {
	type check struct {
		source stackSource
		key    string
	}
	var order []check
	required := map[stackSource]map[string]error{}
	add := func(source stackSource, key string) {
		if required[source] == nil {
			required[source] = map[string]error{}
		}
		if _, exists := required[source][key]; exists {
			return
		}
		required[source][key] = nil
		order = append(order, check{source, key})
	}
	for _, component := range q.run.Draft.Components {
		d := component.Deployment
		if d.PullSecret != "" {
			add(stackSource{secret: true, name: d.PullSecret}, "")
		}
		for _, ref := range d.Environment {
			add(stackSource{secret: ref.Kind == "Secret", name: ref.Source}, ref.Key)
		}
	}
	checked := map[stackSource]bool{}
	for _, ref := range order {
		keys := required[ref.source]
		if !checked[ref.source] {
			if err := q.checkSource(ref.source, keys); err != nil {
				return err
			}
			checked[ref.source] = true
		}
		if err := keys[ref.key]; err != nil {
			return err
		}
	}
	return nil
}

func (q *stackRequest) checkSource(source stackSource, keys map[string]error) error {
	name := source.name
	if source.secret {
		if err := q.permit("", "secrets", "get", name); err != nil {
			return err
		}
		v, err := q.core.Secrets(q.ns).Get(q.ctx, name, meta.GetOptions{})
		if err != nil {
			return stackUpstream(err, "Cannot verify the selected Secret reference.")
		}
		if err := q.binding("secret/"+name, v, name); err != nil {
			return err
		}
		for key := range keys {
			keys[key] = checkStackSecret(v, key)
		}
		return nil
	}
	if err := q.permit("", "configmaps", "get", name); err != nil {
		return err
	}
	v, err := q.core.ConfigMaps(q.ns).Get(q.ctx, name, meta.GetOptions{})
	if err != nil {
		return stackUpstream(err, "Cannot verify the selected ConfigMap reference.")
	}
	if err := q.binding("config/"+name, v, name); err != nil {
		return err
	}
	for key := range keys {
		if _, ok := v.Data[key]; !ok {
			keys[key] = kube.E(422, "Select a key in an existing ConfigMap.")
		}
	}
	return nil
}

func checkStackSecret(v *core.Secret, key string) error {
	if key == "" {
		switch v.Type {
		case core.SecretTypeDockerConfigJson:
			key = core.DockerConfigJsonKey
		case core.SecretTypeDockercfg:
			key = core.DockerConfigKey
		default:
			return kube.E(422, "Select a valid existing pull Secret.")
		}
	}
	if _, ok := v.Data[key]; !ok || v.Type == core.SecretTypeServiceAccountToken {
		return kube.E(422, "Select an existing eligible Secret key.")
	}
	return nil
}
