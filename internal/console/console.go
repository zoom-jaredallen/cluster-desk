// Package console relays authenticated VM and Pod terminal sessions. Only
// upstream connections use the caller's Kubernetes credential.
package console

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	auth "k8s.io/api/authorization/v1"
	"net/http"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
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
	binding          binding
	target, instance string
	expires          time.Time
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

// Issue pins a name-only legacy request on its first connection. Browsers
// also supply the inventory selection so a restart cannot retarget a tab.
func (s *Service) Issue(r *http.Request, token, ns, name, mode string) (client.ConsoleGrant, error) {
	var empty client.ConsoleGrant
	if !kube.Label(ns) || !kube.Name(name) || subresource(mode) == "" {
		return empty, kube.E(400, "Invalid console target.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	c := s.conn.Client(token)
	b := bindRequest(r, token, ns, name, mode)
	if err := s.authorize(ctx, c, b); err != nil {
		return empty, err
	}
	g, err := s.guest(ctx, c, b)
	if err != nil {
		return empty, err
	}
	for header, current := range map[string]string{"X-ClusterDesk-VM-UID": g.UID, "X-ClusterDesk-Instance-UID": g.InstanceUID} {
		values := r.Header.Values(header)
		if len(values) == 0 {
			continue
		}
		if len(values) != 1 || len(values[0]) == 0 || len(values[0]) > 128 {
			return empty, kube.E(400, "Invalid console identity.")
		}
		if values[0] != current {
			return empty, kube.E(409, "The VM or running instance changed. Select it again in Virtual machines.")
		}
	}
	g.Ticket, err = s.issue(b, g.UID, g.InstanceUID)
	if err != nil {
		return empty, err
	}
	return g, nil
}
func (s *Service) issue(b binding, vm, vmi string) (string, error) {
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
	if strings.HasPrefix(b.mode, podPrefix) {
		return s.podAccess(ctx, c, b)
	}
	allowed, err := kube.Review(ctx, c, s.conn.Base, auth.ResourceAttributes{Group: "subresources.kubevirt.io", Version: "v1", Resource: "virtualmachineinstances", Subresource: subresource(b.mode), Namespace: b.namespace, Name: b.name, Verb: "get"})
	if err != nil {
		return err
	}
	if !allowed {
		return kube.E(403, "console access denied")
	}
	return nil
}
func (s *Service) identity(ctx context.Context, c *http.Client, b binding) (string, string, error) {
	if strings.HasPrefix(b.mode, podPrefix) {
		return s.podIdentity(ctx, c, b)
	}
	g, err := s.guest(ctx, c, b)
	return g.UID, g.InstanceUID, err
}
func (s *Service) guest(ctx context.Context, c *http.Client, b binding) (client.ConsoleGrant, error) {
	var empty client.ConsoleGrant
	core, err := kube.Core(s.conn.Base, c)
	if err != nil {
		return empty, err
	}
	vm, err := core.VirtualMachines(b.namespace).Get(ctx, b.name, metav1.GetOptions{})
	if err != nil {
		return empty, kube.SDKError(err)
	}
	vmi, err := core.VirtualMachineInstances(b.namespace).Get(ctx, b.name, metav1.GetOptions{})
	if err != nil {
		return empty, kube.SDKError(err)
	}
	owner := metav1.GetControllerOf(vmi)
	if vm.DeletionTimestamp == nil && vmi.DeletionTimestamp == nil && vm.Name == b.name && vm.Namespace == b.namespace && vmi.Name == b.name && vmi.Namespace == b.namespace && vm.UID != "" && vmi.UID != "" && vmi.Status.Phase == virt.Running && owner != nil && owner.Name == b.name && owner.Kind == "VirtualMachine" && strings.HasPrefix(owner.APIVersion, "kubevirt.io/") && owner.UID == vm.UID {
		return client.ConsoleGrant{UID: string(vm.UID), InstanceUID: string(vmi.UID), Node: vmi.Status.NodeName, Architecture: vmi.Spec.Architecture}, nil
	}
	return empty, kube.E(409, "VM has no matching running instance")
}
func (s *Service) verify(ctx context.Context, c *http.Client, t ticket) error {
	if e := s.authorize(ctx, c, t.binding); e != nil {
		return e
	}
	vm, vmi, e := s.identity(ctx, c, t.binding)
	if e != nil {
		return e
	}
	if vm != t.target || vmi != t.instance {
		return kube.E(409, "Target changed. Reopen the session.")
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
