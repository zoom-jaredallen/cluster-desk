package app

import (
	"bytes"
	core "k8s.io/api/core/v1"
	"sigs.k8s.io/yaml"
	"testing"
)

func TestPrivateBrokerSources(t *testing.T) {
	refs := map[string]applicationAttachment{
		"service-account": {Kind: "ServiceAccount", Name: "broker"},
		"dashboard":       {Kind: "Secret", Name: "dashboard", Keys: []string{"EMQX_DASHBOARD__DEFAULT_PASSWORD", "EMQX_NODE__COOKIE"}},
		"users":           {Kind: "Secret", Name: "users", Keys: []string{"users.csv"}},
	}
	var pod core.PodSpec
	if err := yaml.UnmarshalStrict([]byte(`serviceAccountName: broker
volumes:
- name: mqtt-bootstrap
  secret: {secretName: users}
containers:
- name: emqx
  env: [{name: POD_NAME}, {name: EMQX_HOST}]
  envFrom:
  - configMapRef: {name: settings}
  - secretRef: {name: dashboard}
  volumeMounts:
  - {name: mqtt-bootstrap, mountPath: /etc/broker, readOnly: true}
`), &pod); err != nil {
		t.Fatal(err)
	}
	render := []byte(`kind: ConfigMap
metadata: {name: settings}
data:
  EMQX_NAME: emqx
  EMQX_AUTHENTICATION__1__BACKEND: built_in_database
  EMQX_AUTHENTICATION__1__BOOTSTRAP_FILE: /etc/broker/users.csv
  EMQX_AUTHENTICATION__1__BOOTSTRAP_TYPE: plain
  EMQX_AUTHENTICATION__1__MECHANISM: password_based
  EMQX_AUTHENTICATION__1__USER_ID_TYPE: username
  EMQX_CLUSTER__DISCOVERY_STRATEGY: manual
  EMQX_DASHBOARD__DEFAULT_USERNAME: admin
  EMQX_LISTENERS__SSL__DEFAULT__ENABLE: "false"
  EMQX_LISTENERS__WSS__DEFAULT__ENABLE: "false"
  EMQX_LISTENERS__WS__DEFAULT__ENABLE: "false"
  EMQX_RETAINER__BACKEND__STORAGE_TYPE: disc
---
kind: Service
metadata: {name: emqx}
spec:
  ports: [{port: 1883, protocol: TCP}, {port: 8883, protocol: TCP}, {port: 18083, protocol: TCP}]
---
kind: Service
metadata: {name: emqx-headless}
spec:
  ports: [{port: 1883, protocol: TCP}, {port: 8883, protocol: TCP}, {port: 18083, protocol: TCP}, {port: 4370, protocol: TCP}]
`)
	if !approvedBroker(pod, refs, render) {
		t.Fatal("expected reviewed configuration")
	}
	for _, change := range [][2]string{{"1883,", "1884,"}, {"4370,", "8083,"}, {"emqx-headless", "foreign"}, {"password_based", "anonymous"}, {"disc", "ram"}, {"data:\n", "data:\n  EMQX_DASHBOARD__DEFAULT_PASSWORD: public\n"}, {"settings", "foreign"}} {
		if approvedBroker(pod, refs, bytes.ReplaceAll(render, []byte(change[0]), []byte(change[1]))) {
			t.Error("unexpected render allowed", change[0])
		}
	}
	for _, change := range []string{"account", "source", "users", "command", "write", "sidecar"} {
		other := pod.DeepCopy()
		c := &other.Containers[0]
		switch change {
		case "account":
			other.ServiceAccountName = "default"
		case "source":
			c.EnvFrom[1].SecretRef.Name = "users"
		case "users":
			other.Volumes[0].Secret.SecretName = "dashboard"
		case "command":
			c.Command = []string{"other"}
		case "write":
			c.VolumeMounts[0].ReadOnly = false
		case "sidecar":
			other.Containers = append(other.Containers, core.Container{})
		}
		if approvedBroker(*other, refs, render) {
			t.Error("unexpected Pod allowed", change)
		}
	}
}
