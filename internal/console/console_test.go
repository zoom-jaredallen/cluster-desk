package console

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestTicketBridge(t *testing.T) {
	up := websocket.Upgrader{Subprotocols: []string{"plain.kubevirt.io"}}
	var replaced atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer user-a" {
			http.Error(w, "denied", 403)
			return
		}
		switch {
		case r.URL.Path == "/apis/authorization.k8s.io/v1/selfsubjectaccessreviews":
			w.Header().Set("Content-Type", "application/json")
			var review struct {
				Spec struct {
					ResourceAttributes struct{ Group, Verb, Resource, Subresource, Name, Namespace string }
				}
			}
			if e := json.NewDecoder(r.Body).Decode(&review); e != nil {
				t.Error(e)
			}
			a := review.Spec.ResourceAttributes
			if a.Group != "subresources.kubevirt.io" || a.Verb != "get" || a.Resource != "virtualmachineinstances" || a.Subresource != "vnc" || a.Name != "guest" || a.Namespace != "lab" {
				t.Errorf("wrong authz check %+v", a)
			}
			fmt.Fprint(w, `{"status":{"allowed":true}}`)
		case r.URL.Path == "/apis/kubevirt.io/v1/namespaces/lab/virtualmachines/guest":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"metadata":{"name":"guest","namespace":"lab","uid":"vm1"}}`)
		case r.URL.Path == "/apis/kubevirt.io/v1/namespaces/lab/virtualmachineinstances/guest":
			w.Header().Set("Content-Type", "application/json")
			uid := "vmi1"
			if replaced.Load() {
				uid = "vmi2"
			}
			fmt.Fprintf(w, `{"metadata":{"name":"guest","namespace":"lab","uid":"%s","ownerReferences":[{"name":"guest","uid":"vm1","controller":true,"kind":"VirtualMachine","apiVersion":"kubevirt.io/v1"}]},"status":{"phase":"Running"}}`, uid)
		case r.URL.Path == "/apis/subresources.kubevirt.io/v1/namespaces/lab/virtualmachineinstances/guest/vnc":
			c, e := up.Upgrade(w, r, nil)
			if e != nil {
				t.Error(e)
				return
			}
			defer c.Close()
			if c.Subprotocol() != "plain.kubevirt.io" {
				t.Error("unexpected upstream protocol")
			}
			typ, data, e := c.ReadMessage()
			if e == nil {
				_ = c.WriteMessage(typ, data)
			}
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer upstream.Close()
	s := New(&kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport})
	req := httptest.NewRequest("POST", "http://example.invalid", nil)
	mint := func() string {
		k, e := s.Issue(req, "user-a", "lab", "guest", "vnc")
		if e != nil {
			t.Fatal(e)
		}
		return k.Ticket
	}
	denied, e := s.Issue(req, "another-user", "lab", "guest", "vnc")
	if e == nil || denied.Ticket != "" {
		t.Fatal("minted ticket without authorization")
	}
	handler := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Serve(w, r, r.Header.Get("X-Test-User"), "lab", "guest", "vnc", r.URL.Query().Get("ticket"))
	}))
	defer handler.Close()
	dial := func(ticket, user string) (*websocket.Conn, *http.Response, error) {
		d := websocket.Dialer{Subprotocols: []string{"binary"}, HandshakeTimeout: 2 * time.Second}
		return d.Dial("ws"+strings.TrimPrefix(handler.URL, "http")+"?ticket="+ticket, http.Header{"X-Test-User": {user}})
	}
	assertDenied := func(ticket, user string, want int) {
		c, r, e := dial(ticket, user)
		if c != nil {
			c.Close()
		}
		if r != nil {
			defer r.Body.Close()
		}
		if e == nil || r == nil || r.StatusCode != want {
			t.Fatalf("expected %d got %v %v", want, r, e)
		}
	}
	assertDenied(mint(), "user-b", 403)
	k := mint()
	c, _, e := dial(k, "user-a")
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	if c.Subprotocol() != "binary" {
		t.Fatal("wrong browser protocol")
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	if e = c.WriteMessage(websocket.BinaryMessage, []byte("test")); e != nil {
		t.Fatal(e)
	}
	typ, data, e := c.ReadMessage()
	if e != nil || typ != websocket.BinaryMessage || string(data) != "test" {
		t.Fatalf("binary round trip %v %q %v", typ, data, e)
	}
	assertDenied(k, "user-a", 403)
	k = mint()
	replaced.Store(true)
	assertDenied(k, "user-a", 409)
	for _, tc := range []struct {
		vm, instance string
		ok           bool
	}{{"old", "vmi2", false}, {"vm1", "vmi1", false}, {"vm1", "vmi2", true}} {
		req.Header.Set("X-ClusterDesk-VM-UID", tc.vm)
		req.Header.Set("X-ClusterDesk-Instance-UID", tc.instance)
		grant, err := s.Issue(req, "user-a", "lab", "guest", "vnc")
		if tc.ok {
			if err != nil || grant.Ticket == "" || grant.UID != "vm1" || grant.InstanceUID != "vmi2" {
				t.Fatal("matching selection was not bound")
			}
		} else if err == nil || grant.Ticket != "" {
			t.Fatal("minted a ticket for a replacement")
		}
	}
}
