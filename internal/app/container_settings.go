package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	kjson "sigs.k8s.io/json"
	"strings"
)

// Leaves accept scalars only. Kubernetes validates field types, quantities and
// references on admission. No unreviewed PodSpec or arbitrary patch is accepted.
type shape map[string]any

func fits(v, rule any) bool {
	switch allowed := rule.(type) {
	case shape:
		m, ok := v.(object)
		if !ok {
			return false
		}
		for k, x := range m {
			r, found := allowed[k]
			if !found || !fits(x, r) {
				return false
			}
		}
		return true
	case []any:
		list, ok := v.([]any)
		if !ok {
			return false
		}
		for _, x := range list {
			if !fits(x, allowed[0]) {
				return false
			}
		}
		return true
	default:
		switch v.(type) {
		case string, int64, float64, bool:
			return true
		}
	}
	return false
}
func settingsShape() shape {
	key := shape{"name": nil, "key": nil, "optional": nil}
	ref := shape{"name": nil, "optional": nil}
	probe := shape{"httpGet": shape{"path": nil, "port": nil, "scheme": nil}, "tcpSocket": shape{"port": nil}, "initialDelaySeconds": nil, "periodSeconds": nil, "timeoutSeconds": nil, "failureThreshold": nil, "successThreshold": nil}
	resources := shape{"cpu": nil, "memory": nil, "ephemeral-storage": nil}
	container := shape{
		"command": []any{nil}, "args": []any{nil}, "imagePullPolicy": nil, "workingDir": nil,
		"env":            []any{shape{"name": nil, "value": nil, "valueFrom": shape{"configMapKeyRef": key, "secretKeyRef": key}}},
		"envFrom":        []any{shape{"prefix": nil, "configMapRef": ref, "secretRef": ref}},
		"ports":          []any{shape{"name": nil, "containerPort": nil, "protocol": nil}},
		"readinessProbe": probe, "livenessProbe": probe, "startupProbe": probe,
		"resources":    shape{"requests": resources, "limits": resources},
		"volumeMounts": []any{shape{"name": nil, "mountPath": nil, "readOnly": nil, "subPath": nil}},
	}
	side := shape{"name": nil, "image": nil}
	for k, v := range container {
		side[k] = v
	}
	volume := shape{"name": nil, "emptyDir": shape{"sizeLimit": nil, "medium": nil}, "persistentVolumeClaim": shape{"claimName": nil, "readOnly": nil}, "configMap": ref, "secret": shape{"secretName": nil, "optional": nil}}
	return shape{"container": container, "sidecars": []any{side}, "volumes": []any{volume}, "imagePullSecrets": []any{shape{"name": nil}}}
}
func configurePod(pod object, name, raw string) error {
	invalid := kube.E(400, "Check the advanced JSON fields, container names and image references.")
	var settings object
	if errs, err := kjson.UnmarshalStrict([]byte(raw), &settings); err != nil || len(errs) > 0 || len(settings) == 0 || !fits(settings, settingsShape()) {
		return invalid
	}
	list, _ := pod["containers"].([]any)
	seen := map[string]bool{}
	var target object
	for _, v := range list {
		m, _ := v.(object)
		n := field(m, "name")
		seen[n] = true
		if n == name {
			target = m
		}
	}
	if target == nil {
		return invalid
	}
	sides, _ := settings["sidecars"].([]any)
	for _, v := range sides {
		m := v.(object)
		n := field(m, "name")
		if !kube.Label(n) || seen[n] || !validWorkImage(field(m, "image")) {
			return invalid
		}
		seen[n] = true
		m["securityContext"] = object{"allowPrivilegeEscalation": false, "capabilities": object{"drop": []any{"ALL"}}, "seccompProfile": object{"type": "RuntimeDefault"}}
		list = append(list, m)
	}
	additions, _ := settings["volumes"].([]any)
	volumes, _ := pod["volumes"].([]any)
	for _, v := range additions {
		m := v.(object)
		n := field(m, "name")
		if !kube.Label(n) || len(m) != 2 {
			return invalid
		}
		for _, old := range volumes {
			if field(old.(object), "name") == n {
				return kube.E(400, "Choose a new volume name or reuse the existing mount source.")
			}
		}
		volumes = append(volumes, m)
	}
	if len(additions) > 0 {
		pod["volumes"] = volumes
	}
	if refs, ok := settings["imagePullSecrets"]; ok {
		pod["imagePullSecrets"] = refs
	}
	changes, _ := settings["container"].(object)
	for key, value := range changes {
		target[key] = value
	}
	pod["containers"] = list
	return nil
}
func configureTemplate(o object, path []string, name, raw string) (string, object, error) {
	spec := o
	for _, key := range path {
		spec, _ = spec[key].(object)
	}
	if err := configurePod(spec, name, raw); err != nil {
		return "", nil, err
	}
	return "/" + strings.Join(path, "/"), spec, nil
}
