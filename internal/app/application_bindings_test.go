package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestApplicationAttachmentEvidence(t *testing.T) {
	yes := true
	ref := applicationAttachment{Kind: "Secret", Name: "auth", UID: "one", Revision: "2", Keys: []string{"pass"}}
	secret := core.Secret{ObjectMeta: meta.ObjectMeta{Namespace: "media", Name: "auth", UID: "one", ResourceVersion: "2"}, Type: core.SecretTypeOpaque, Immutable: &yes, Data: map[string][]byte{"pass": []byte("sensitive")}}
	for _, change := range []string{"valid", "missing", "extra", "rotated", "replaced", "mutable", "other", "denied", "token", "empty", "config"} {
		t.Run(change, func(t *testing.T) {
			obj := secret.DeepCopy()
			b := ref
			switch change {
			case "missing":
				delete(obj.Data, "pass")
			case "extra":
				obj.Data["unknown"] = []byte("sensitive")
			case "rotated":
				obj.ResourceVersion = "3"
			case "replaced":
				obj.UID = "two"
			case "mutable":
				obj.Immutable = nil
			case "other":
				obj.Namespace = "other"
			case "token":
				obj.Type = core.SecretTypeServiceAccountToken
			case "empty":
				obj.Data["pass"] = nil
			case "config":
				b.Kind = "ConfigMap"
			}
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api/v1/namespaces/media/"+strings.ToLower(b.Kind)+"s/auth" {
					t.Error("unexpected request")
				}
				w.Header().Set("Content-Type", "application/json")
				if change == "denied" {
					w.WriteHeader(403)
					return
				}
				if change == "config" {
					json.NewEncoder(w).Encode(core.ConfigMap{ObjectMeta: obj.ObjectMeta, Immutable: &yes, Data: map[string]string{"pass": "sensitive"}})
					return
				}
				json.NewEncoder(w).Encode(obj)
			}))
			defer backend.Close()
			api, _ := kube.NewClients(backend.URL, backend.Client()).CoreV1()
			ev := b.check(t.Context(), api, "media")
			if (ev.State == a.Satisfied) != (change == "valid" || change == "config") || change == "denied" && ev.State != a.Denied {
				t.Fatal(ev)
			}
			raw, _ := json.Marshal(ev)
			if strings.Contains(string(raw), "sensitive") {
				t.Fatal("leak")
			}
		})
	}
}
func TestApplicationAttachmentApproval(t *testing.T) {
	p := a.Profile{Credentials: []a.Credential{{ID: "acl", Sources: []string{"existingSecret"}, RequiredKeys: []string{"default"}, RetainOnUninstall: true}}, Permissions: a.Permissions{HostReads: []string{"secrets"}}}
	g := applicationApproval{Attachments: map[string]applicationAttachment{"acl": {Kind: "Secret", Name: "approved", UID: "one", Revision: "2", Keys: []string{"default"}}}}
	in := client.ApplicationIntent{Answers: map[string]client.ApplicationAnswer{}}
	if !g.permitsAttachments(in, p) || plannerIntent(in, g, p).Answers["acl"] != "approved" {
		t.Fatal("missing server binding")
	}
	in.Answers["acl"] = client.ApplicationAnswer{Name: "approved", UID: "one"}
	if g.permitsAttachments(in, p) {
		t.Fatal("browser shadowed attachment")
	}
	delete(in.Answers, "acl")
	delete(g.Attachments, "acl")
	if g.permitsAttachments(in, p) {
		t.Fatal("unapproved attachment")
	}
}
func TestApplicationConfigMapPreview(t *testing.T) {
	raw := []byte("apiVersion: v1\nkind: ConfigMap\nmetadata: {name: config}\ndata: {key: sensitive}\n")
	if s := applicationPreview(raw); !strings.Contains(s, "ConfigMap") || strings.Contains(s, "sensitive") {
		t.Fatal("invalid preview")
	}
	a1, e := runtimeFingerprints(raw)
	a2, _ := runtimeFingerprints([]byte(strings.Replace(string(raw), "sensitive", "changed", 1)))
	if e != nil || a1["ConfigMap/config"] == a2["ConfigMap/config"] {
		t.Fatal("undetected drift")
	}
}

func TestApplicationScheduleDrift(t *testing.T) {
	raw := []byte("apiVersion: batch/v1\nkind: CronJob\nmetadata: {name: updates}\nspec:\n  schedule: '0 1 * * *'\n  suspend: true\n  concurrencyPolicy: Forbid\n  jobTemplate:\n    spec:\n      activeDeadlineSeconds: 300\n      template:\n        spec:\n          restartPolicy: Never\n")
	if _, count, svc, ok := privateWorkload(raw); !ok || count != 1 || len(svc) != 0 {
		t.Fatal("suspended profile needs no Service")
	}
	want, e := runtimeFingerprints(raw)
	if e != nil || want["CronJob/updates"] == "" {
		t.Fatal(e)
	}
	for _, pair := range [][2]string{{"true", "false"}, {"0 1", "0 2"}, {"300", "301"}, {"Forbid", "Allow"}} {
		changed := []byte(strings.Replace(string(raw), pair[0], pair[1], 1))
		got, _ := runtimeFingerprints(changed)
		if got["CronJob/updates"] == want["CronJob/updates"] {
			t.Fatal("undetected schedule drift")
		}
	}
}

func TestApplicationCredentialProjection(t *testing.T) {
	raw := []byte("apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: worker}\nspec:\n  template:\n    spec:\n      containers:\n      - name: main\n        env:\n        - name: AUTH\n          valueFrom:\n            secretKeyRef: {name: private-name, key: private-key}\n")
	if s := applicationPreview(raw); !strings.Contains(s, "Deployment") || strings.Contains(s, "private-") || strings.Contains(s, "AUTH") {
		t.Fatal("unexpected preview")
	}
}

func TestApplicationRetainedAccount(t *testing.T) {
	no, yes := false, true
	ref := applicationAttachment{Kind: "ServiceAccount", Name: "broker", UID: "one", Revision: "7"}
	for _, change := range []string{"valid", "implicit", "enabled", "replaced", "rotated", "pull", "token", "owned", "denied"} {
		t.Run(change, func(t *testing.T) {
			obj := core.ServiceAccount{ObjectMeta: meta.ObjectMeta{Name: ref.Name, Namespace: "lab", UID: "one", ResourceVersion: "7"}, AutomountServiceAccountToken: &no}
			switch change {
			case "implicit":
				obj.AutomountServiceAccountToken = nil
			case "enabled":
				obj.AutomountServiceAccountToken = &yes
			case "replaced":
				obj.UID = "two"
			case "rotated":
				obj.ResourceVersion = "8"
			case "pull":
				obj.ImagePullSecrets = []core.LocalObjectReference{{Name: "pull"}}
			case "token":
				obj.Secrets = []core.ObjectReference{{Name: "token"}}
			case "owned":
				obj.OwnerReferences = []meta.OwnerReference{{Name: "other"}}
			}
			backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api/v1/namespaces/lab/serviceaccounts/broker" {
					t.Error("unexpected read")
				}
				w.Header().Set("Content-Type", "application/json")
				if change == "denied" {
					w.WriteHeader(403)
					return
				}
				json.NewEncoder(w).Encode(obj)
			}))
			defer backend.Close()
			api, _ := kube.NewClients(backend.URL, backend.Client()).CoreV1()
			ev := ref.check(t.Context(), api, "lab")
			if (ev.State == a.Satisfied) != (change == "valid") || change == "denied" && ev.State != a.Denied {
				t.Fatal(ev)
			}
		})
	}
}

func TestPrivateMQTTAccess(t *testing.T) {
	for _, mode := range []string{"valid", "unnamed", "public", "udp", "missing", "same", "account", "credentials", "ingress"} {
		t.Run(mode, func(t *testing.T) {
			p := a.Profile{Credentials: []a.Credential{{ID: "users"}}, Permissions: a.Permissions{ExistingServiceAccount: "private"}}
			for _, name := range []string{"client", "governing"} {
				p.Networking.Endpoints = append(p.Networking.Endpoints, a.Endpoint{Service: name, ApplicationProtocol: "tcp", Ports: []a.Port{{Transport: "TCP", ServicePort: 11883, ServicePortName: "mqtt"}}, Options: []a.Option{{Audience: "cluster", ServiceType: "ClusterIP", Route: "none"}}})
			}
			client, peer := &p.Networking.Endpoints[0], &p.Networking.Endpoints[1]
			client.ApplicationProtocol = "mqtt"
			switch mode {
			case "unnamed":
				client.Ports[0].ServicePortName = "metrics"
			case "public":
				peer.Options[0].ServiceType = "LoadBalancer"
			case "udp":
				peer.Ports[0].Transport = "UDP"
			case "missing":
				p.Networking.Endpoints = p.Networking.Endpoints[:1]
			case "same":
				peer.Service = client.Service
			case "account":
				p.Permissions.ExistingServiceAccount = ""
			case "credentials":
				p.Credentials = nil
			case "ingress":
				client.Options[0].Route = "ingress"
			}
			port := privateMQTTPort(p)
			if (mode == "valid" && port != 11883) || (mode != "valid" && port != 0) {
				t.Fatal(port)
			}
		})
	}
}
