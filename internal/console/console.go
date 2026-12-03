// Package console relays native KubeVirt WebSocket console sessions. Only
// upstream connections use the caller's Kubernetes credential.
package console

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	virt "kubevirt.io/api/core/v1"
)

const (
	ticketLifetime   = 30 * time.Second
	sessionLifetime  = 10 * time.Minute
	idleLifetime     = 2 * time.Minute
	upstreamProtocol = "plain.kubevirt.io"
)

type binding struct {
	subject               [32]byte
	namespace, name, mode string
}
type ticket struct {
	binding binding
	vm, vmi string
	expires time.Time
}
type Service struct {
	conn    *kube.Connection
	mu      sync.Mutex
	tickets map[string]ticket
	slots   chan struct{}
}

func New(conn *kube.Connection) *Service {
	return &Service{conn: conn, tickets: map[string]ticket{}, slots: make(chan struct{}, 2)}
}

func subresource(mode string) string {
	switch mode {
	case "serial":
		return "console"
	case "vnc":
		return "vnc"
	}
	return ""
}
func bind(token, ns, name, mode string) binding {
	return binding{sha256.Sum256([]byte(token)), ns, name, mode}
}

type actorKey struct{}

// WithActor separates console tickets for humans sharing the managed workload identity.
func WithActor(r *http.Request, actor string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), actorKey{}, actor))
}
func bindRequest(r *http.Request, token, ns, name, mode string) binding {
	if actor, ok := r.Context().Value(actorKey{}).(string); ok {
		return bind("managed\x00"+actor, ns, name, mode)
	}
	return bind(token, ns, name, mode)
}

// Issue records only a credential fingerprint and the VM/VMI identities.
func (s *Service) Issue(r *http.Request, token, ns, name, mode string) (string, error) {
	if !kube.Label(ns) || !kube.Name(name) || subresource(mode) == "" {
		return "", kube.E(400, "invalid console target")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	c := s.conn.Client(token)
	b := bindRequest(r, token, ns, name, mode)
	if e := s.authorize(ctx, c, b); e != nil {
		return "", e
	}
	vm, vmi, e := s.identity(ctx, c, b)
	if e != nil {
		return "", e
	}
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.tickets {
		if !now.Before(v.expires) {
			delete(s.tickets, k)
		}
	}
	if len(s.tickets) >= 128 {
		return "", kube.E(429, "too many pending console sessions")
	}
	var raw [32]byte
	rand.Read(raw[:])
	key := base64.RawURLEncoding.EncodeToString(raw[:])
	s.tickets[key] = ticket{b, vm, vmi, now.Add(ticketLifetime)}
	return key, nil
}
func (s *Service) consume(key string, b binding) (ticket, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.tickets[key]
	if !ok || !time.Now().Before(t.expires) || t.binding != b {
		return ticket{}, kube.E(403, "invalid or expired console ticket")
	}
	delete(s.tickets, key)
	return t, nil
}
func (s *Service) authorize(ctx context.Context, c *http.Client, b binding) error {
	review := map[string]any{"apiVersion": "authorization.k8s.io/v1", "kind": "SelfSubjectAccessReview", "spec": map[string]any{"resourceAttributes": map[string]string{"group": "subresources.kubevirt.io", "version": "v1", "resource": "virtualmachineinstances", "subresource": subresource(b.mode), "namespace": b.namespace, "name": b.name, "verb": "get"}}}
	var response struct{ Status struct{ Allowed bool } }
	if e := kube.JSON(ctx, c, http.MethodPost, s.conn.Base+"/apis/authorization.k8s.io/v1/selfsubjectaccessreviews", "application/json", review, &response); e != nil {
		return e
	}
	if !response.Status.Allowed {
		return kube.E(403, "console access denied")
	}
	return nil
}
func (s *Service) identity(ctx context.Context, c *http.Client, b binding) (string, string, error) {
	core, err := kube.Core(s.conn.Base, c)
	if err != nil {
		return "", "", err
	}
	vm, err := core.VirtualMachines(b.namespace).Get(ctx, b.name, metav1.GetOptions{})
	if err != nil {
		return "", "", kube.SDKError(err)
	}
	vmi, err := core.VirtualMachineInstances(b.namespace).Get(ctx, b.name, metav1.GetOptions{})
	if err != nil {
		return "", "", kube.SDKError(err)
	}
	owner := metav1.GetControllerOf(vmi)
	if vm.UID != "" && vmi.UID != "" && vmi.Status.Phase == virt.Running && owner != nil && owner.Kind == "VirtualMachine" && strings.HasPrefix(owner.APIVersion, "kubevirt.io/") && owner.UID == vm.UID {
		return string(vm.UID), string(vmi.UID), nil
	}
	return "", "", kube.E(409, "VM has no matching running instance")
}
func (s *Service) verify(ctx context.Context, c *http.Client, t ticket) error {
	if e := s.authorize(ctx, c, t.binding); e != nil {
		return e
	}
	vm, vmi, e := s.identity(ctx, c, t.binding)
	if e != nil {
		return e
	}
	if vm != t.vm || vmi != t.vmi {
		return kube.E(409, "VM or instance was replaced; reopen its console")
	}
	return nil
}
func reject(w http.ResponseWriter, e error) {
	var api *kube.Error
	if errors.As(e, &api) {
		http.Error(w, api.Message, api.Code)
		return
	}
	http.Error(w, "console service unavailable", http.StatusBadGateway)
}
