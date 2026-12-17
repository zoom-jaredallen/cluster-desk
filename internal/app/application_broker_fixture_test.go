package app

import (
	"bufio"
	"bytes"
	"io"
	"maps"
	"slices"

	core "k8s.io/api/core/v1"
	kyaml "k8s.io/apimachinery/pkg/util/yaml"
	"sigs.k8s.io/yaml"
)

// The dashboard status probe cannot establish MQTT authentication. Require
// the reviewed bootstrap settings and both independent credential sources.
// The client login and retention test remains a separate qualification gate.
func approvedBroker(pod core.PodSpec, refs map[string]applicationAttachment, raw []byte) bool {
	dashboard, users, account := refs["dashboard"], refs["users"], refs["service-account"]
	if len(refs) != 3 || account.Kind != "ServiceAccount" || account.Name != pod.ServiceAccountName ||
		dashboard.Kind != "Secret" || users.Kind != "Secret" || dashboard.Name == users.Name ||
		!slices.Equal(dashboard.Keys, []string{"EMQX_DASHBOARD__DEFAULT_PASSWORD", "EMQX_NODE__COOKIE"}) ||
		!slices.Equal(users.Keys, []string{"users.csv"}) || len(pod.Containers) != 1 || len(pod.InitContainers) != 0 {
		return false
	}
	c := pod.Containers[0]
	if len(c.Command)+len(c.Args) != 0 || len(c.Env) != 2 || c.Env[0].Name != "POD_NAME" || c.Env[1].Name != "EMQX_HOST" ||
		len(c.EnvFrom) != 2 || c.EnvFrom[0].ConfigMapRef == nil || c.EnvFrom[1].SecretRef == nil || c.EnvFrom[1].SecretRef.Name != dashboard.Name {
		return false
	}
	if !slices.ContainsFunc(pod.Volumes, func(v core.Volume) bool {
		return v.Name == "mqtt-bootstrap" && v.Secret != nil && v.Secret.SecretName == users.Name
	}) || !slices.ContainsFunc(c.VolumeMounts, func(m core.VolumeMount) bool {
		return m.Name == "mqtt-bootstrap" && m.MountPath == "/etc/broker" && m.ReadOnly
	}) {
		return false
	}
	want := map[string]string{
		"EMQX_NAME":                              "emqx",
		"EMQX_AUTHENTICATION__1__BACKEND":        "built_in_database",
		"EMQX_AUTHENTICATION__1__BOOTSTRAP_FILE": "/etc/broker/users.csv",
		"EMQX_AUTHENTICATION__1__BOOTSTRAP_TYPE": "plain",
		"EMQX_AUTHENTICATION__1__MECHANISM":      "password_based",
		"EMQX_AUTHENTICATION__1__USER_ID_TYPE":   "username",
		"EMQX_CLUSTER__DISCOVERY_STRATEGY":       "manual",
		"EMQX_DASHBOARD__DEFAULT_USERNAME":       "admin",
		"EMQX_LISTENERS__SSL__DEFAULT__ENABLE":   "false",
		"EMQX_LISTENERS__WSS__DEFAULT__ENABLE":   "false",
		"EMQX_LISTENERS__WS__DEFAULT__ENABLE":    "false",
		"EMQX_RETAINER__BACKEND__STORAGE_TYPE":   "disc",
	}
	reader := kyaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(raw)))
	found := false
	services := map[string][]int32{"emqx": {1883, 8883, 18083}, "emqx-headless": {1883, 8883, 18083, 4370}}
	for {
		doc, err := reader.Read()
		if err == io.EOF {
			return found && len(services) == 0
		}
		var cm core.ConfigMap
		if err != nil || yaml.Unmarshal(doc, &cm) != nil {
			return false
		}
		if cm.Kind == "Service" {
			var svc core.Service
			if yaml.UnmarshalStrict(doc, &svc) != nil {
				return false
			}
			ports, ok := services[svc.Name]
			if !ok || len(ports) != len(svc.Spec.Ports) {
				return false
			}
			for i, p := range svc.Spec.Ports {
				if p.Protocol != core.ProtocolTCP || p.Port != ports[i] {
					return false
				}
			}
			delete(services, svc.Name)
			continue
		}
		if cm.Kind != "ConfigMap" {
			continue
		}
		if found || cm.Name != c.EnvFrom[0].ConfigMapRef.Name || !maps.Equal(cm.Data, want) {
			return false
		}
		found = true
	}
}
