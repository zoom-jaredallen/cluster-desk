package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"encoding/json"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	virt "kubevirt.io/api/core/v1"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const samplePublic = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIAABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4f"

func TestSSHLibraryAndGuest(t *testing.T) {
	var cm *core.ConfigMap
	var secret *core.Secret
	vm := virt.VirtualMachine{ObjectMeta: meta.ObjectMeta{Name: "guest", Namespace: "lab", UID: "original", ResourceVersion: "7"}, Spec: virt.VirtualMachineSpec{Template: &virt.VirtualMachineInstanceTemplateSpec{}}}
	var instance *virt.VirtualMachineInstance
	shared := false
	allowed := true
	writes := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer caller" {
			t.Error("wrong identity")
		}
		w.Header().Set("Content-Type", "application/json")
		decode := func(v any) {
			if err := json.NewDecoder(r.Body).Decode(v); err != nil {
				t.Error(err)
			}
		}
		send := func(v any) { json.NewEncoder(w).Encode(v) }
		path := r.Method + " " + r.URL.Path
		const k = "/apis/kubevirt.io/v1/namespaces/lab/"
		const a = "/api/v1/namespaces/lab/"
		switch path {
		case "GET " + a + "configmaps/" + libraryName:
			if cm == nil {
				w.WriteHeader(404)
				return
			}
			send(cm)
		case "POST " + a + "configmaps":
			writes++
			decode(&cm)
			cm.ResourceVersion = "2"
			send(cm)
		case "PATCH " + a + "configmaps/" + libraryName:
			var ops []struct {
				Op, Path string
				Value    json.RawMessage
			}
			decode(&ops)
			if len(ops) != 2 || ops[0].Op != "test" || string(ops[0].Value) != `"2"` || ops[1].Path != "/data" {
				t.Error("expected guarded library patch")
				return
			}
			json.Unmarshal(ops[1].Value, &cm.Data)
			cm.ResourceVersion = "3"
			send(cm)
		case "GET " + k + "virtualmachines":
			items := []virt.VirtualMachine{vm}
			if shared {
				other := vm
				other.UID = "clone"
				other.Name = "clone"
				items = append(items, other)
			}
			send(virt.VirtualMachineList{Items: items})
		case "GET " + k + "virtualmachineinstances":
			send(virt.VirtualMachineInstanceList{Items: []virt.VirtualMachineInstance{*instance}})
		case "GET " + k + "virtualmachines/guest":
			send(vm)
		case "GET " + k + "virtualmachineinstances/guest":
			if instance == nil {
				w.WriteHeader(404)
				return
			}
			send(instance)
		case "POST /apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
			send(map[string]any{"status": map[string]bool{"allowed": allowed}})
		case "POST " + a + "secrets":
			writes++
			decode(&secret)
			secret.Name = sourcePrefix + "test"
			secret.ResourceVersion = "8"
			send(secret)
		case "GET " + a + "secrets/" + sourcePrefix + "test":
			send(secret)
		case "PATCH " + a + "secrets/" + sourcePrefix + "test":
			writes++
			var ops []struct {
				Op, Path string
				Value    json.RawMessage
			}
			decode(&ops)
			if len(ops) != 2 || ops[0].Path != "/metadata/resourceVersion" || string(ops[0].Value) != "\"8\"" || ops[1].Path != "/data" {
				t.Error("expected guarded secret patch")
				return
			}
			secret.Data = nil
			json.Unmarshal(ops[1].Value, &secret.Data)
			secret.ResourceVersion = "9"
			send(secret)
		case "PATCH " + k + "virtualmachines/guest":
			writes++
			var ops []struct {
				Op, Path string
				Value    json.RawMessage
			}
			decode(&ops)
			if len(ops) != 3 || ops[0].Op != "test" || string(ops[0].Value) != "\"original\"" || ops[1].Op != "test" || string(ops[1].Value) != "\"7\"" || ops[2].Path != "/spec/template/spec/accessCredentials" {
				t.Error("expected guarded targeted patch")
				return
			}
			json.Unmarshal(ops[2].Value, &vm.Spec.Template.Spec.AccessCredentials)
			vm.ResourceVersion = "10"
			send(vm)
		default:
			t.Errorf("unexpected request %s", path)
			w.WriteHeader(500)
		}
	}))
	defer upstream.Close()
	server := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	h := server.Handler()
	call := func(method, path string, in any, status int) string {
		t.Helper()
		body, _ := json.Marshal(in)
		req := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(string(body)))
		req.Header.Set("Authorization", "Bearer caller")
		req.Header.Set("X-ClusterDesk-Request", "1")
		req.Header.Set("X-ClusterDesk-VM-UID", "original")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != status {
			t.Fatalf("%s %s got %d want %d: %s", method, path, w.Code, status, w.Body.String())
		}
		return w.Body.String()
	}
	const library = "namespaces/lab/ssh-keys"
	const access = "namespaces/lab/vms/guest/ssh-access"
	input := client.SSHKeyInput{Name: "Laptop", Source: "Imported"}
	for _, bad := range []string{"-----BEGIN PRIVATE KEY-----", "broken", samplePublic + "\n" + samplePublic, "restrict " + samplePublic} {
		input.PublicKey = bad
		call("POST", library, input, 400)
	}
	input.PublicKey = samplePublic + " discard-comment"
	if strings.Contains(call("POST", library, input, 201), "discard-comment") {
		t.Fatal("retained comment")
	}
	input.Name = "Another"
	call("POST", library, input, 409)
	_, fp, _, _ := publicLine(samplePublic)
	change := client.SSHChange{Version: "7", Account: "ubuntu", Fingerprints: []string{fp}, Confirmed: true}
	allowed = false
	call("PATCH", access, change, 403)
	allowed = true
	change.Confirmed = false
	call("PATCH", access, change, 400)
	change.Confirmed = true
	change.Version = "stale"
	call("PATCH", access, change, 409)
	change.Version = "7"
	if writes != 1 {
		t.Fatal("unexpected preflight write")
	}
	call("PATCH", access, change, 204)
	if writes != 3 || string(secret.Data["key-00.pub"]) != samplePublic {
		t.Fatal("wrong public source")
	}
	if got := call("GET", access, nil, 200); !strings.Contains(got, "Next start") || !strings.Contains(got, fp) {
		t.Fatal(got)
	}
	if got := call("GET", "ssh-keys?namespace=lab&usage=true", nil, 200); !strings.Contains(got, `"assignments":["guest"]`) {
		t.Fatal(got)
	}
	instance = &virt.VirtualMachineInstance{ObjectMeta: meta.ObjectMeta{Name: "guest", OwnerReferences: secret.OwnerReferences}, Status: virt.VirtualMachineInstanceStatus{Phase: virt.Running, Conditions: []virt.VirtualMachineInstanceCondition{{Type: virt.VirtualMachineInstanceAgentConnected, Status: core.ConditionTrue}}}}
	if got := call("GET", access, nil, 200); !strings.Contains(got, "Restart required") {
		t.Fatal(got)
	}
	instance.Spec.AccessCredentials = vm.Spec.Template.Spec.AccessCredentials
	if got := call("GET", access, nil, 200); !strings.Contains(got, "Live update") {
		t.Fatal(got)
	}
	change.Version = "10"
	call("PATCH", access, change, 409)
	// Rotate to a second illustrative wire-format public key.
	input.PublicKey = strings.TrimSuffix(samplePublic, "4f") + "4g"
	call("POST", library, input, 201)
	_, next, _, err := publicLine(input.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	change.Fingerprints = []string{next}
	change.Revision = "8"
	shared = true
	call("PATCH", access, change, 409)
	shared = false
	call("PATCH", access, change, 204)
	if writes != 4 || len(secret.Data) != 1 || string(secret.Data["key-00.pub"]) != input.PublicKey {
		t.Fatal("live update should only write the owned source")
	}
	change.Revision = "9"
	instance.Status.Conditions = nil
	call("PATCH", access, change, 409)
	instance = nil
	secret.OwnerReferences[0].UID = "other"
	call("PATCH", access, change, 409)
	if writes != 4 {
		t.Fatal("changed incompatible source")
	}
}
func TestSSHManagedScope(t *testing.T) {
	s := Server{Mode: "managed", Writes: true, Managed: &Managed{namespaces: []string{"lab"}}}
	for _, role := range []string{"operator", "viewer", "administrator"} {
		r := httptest.NewRequest("PATCH", "/", nil)
		r = r.WithContext(context.WithValue(r.Context(), principalKey{}, principal{role: role}))
		r.SetPathValue("ns", "lab")
		if s.permitWrite(r, "PATCH /api/v1/namespaces/{ns}/vms/{name}/ssh-access") != (role == "administrator") || s.sshScope(r, "other") == nil || (s.sshScope(r, "lab") == nil) != (role == "administrator") {
			t.Fatal(role)
		}
	}
}

func TestSSHLibraryNameRoundTrip(t *testing.T) {
	for _, names := range [][2]string{{"İstanbul", "istanbul"}, {"istanbul", "İstanbul"}, {"Σ", "ς"}, {"k", "K"}, {"laptop", "LAPTOP"}} {
		t.Run(strings.Join(names[:], "-"), func(t *testing.T) {
			var cm core.ConfigMap
			writes := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch r.Method {
				case "GET":
					if cm.ResourceVersion == "" {
						w.WriteHeader(404)
						return
					}
				case "POST":
					if err := json.NewDecoder(r.Body).Decode(&cm); err != nil {
						t.Error(err)
					}
					cm.ResourceVersion = "1"
					writes++
				case "PATCH":
					var ops []struct{ Value json.RawMessage }
					if err := json.NewDecoder(r.Body).Decode(&ops); err != nil || len(ops) != 2 {
						t.Error("bad patch")
						w.WriteHeader(400)
						return
					}
					if err := json.Unmarshal(ops[1].Value, &cm.Data); err != nil {
						t.Error(err)
					}
					writes++
				default:
					t.Error(r.Method)
					w.WriteHeader(400)
					return
				}
				json.NewEncoder(w).Encode(cm)
			}))
			defer upstream.Close()
			s := Server{Mode: "cluster", Writes: true, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
			h := s.Handler()
			add := func(name, key string, status int) {
				t.Helper()
				body, _ := json.Marshal(client.SSHKeyInput{Name: name, Source: "Imported", PublicKey: key})
				r := httptest.NewRequest("POST", "/api/v1/namespaces/lab/ssh-keys", strings.NewReader(string(body)))
				r.Header.Set("Authorization", "Bearer caller")
				r.Header.Set("X-ClusterDesk-Request", "1")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != status {
					t.Fatalf("add %q: %d, want %d", name, w.Code, status)
				}
			}
			add(names[0], samplePublic, 201)
			count := 2
			if strings.EqualFold(names[0], names[1]) {
				count = 1
				add(names[1], strings.TrimSuffix(samplePublic, "4f")+"4g", 409)
			} else {
				add(names[1], strings.TrimSuffix(samplePublic, "4f")+"4g", 201)
			}
			r := httptest.NewRequest("GET", "/api/v1/ssh-keys?namespace=lab", nil)
			r.Header.Set("Authorization", "Bearer caller")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			var library client.SSHLibrary
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &library) != nil || len(library.Items) != count || writes != count {
				t.Fatalf("after %d writes, read returned %d with %d entries, want %d", writes, w.Code, len(library.Items), count)
			}
			add("third", strings.TrimSuffix(samplePublic, "4f")+"4h", 201)
		})
	}
}
