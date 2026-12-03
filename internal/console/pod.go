package console

import (
	"context"
	"net/http"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	auth "k8s.io/api/authorization/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const podPrefix = "pod/"
const podProtocol = "v5.channel.k8s.io"

// IssuePod uses a separate ticket store from VM consoles. Bind the selected
// container instance as well as the Pod so restarts invalidate pending tickets.
func (s *Service) IssuePod(r *http.Request, token, ns, name, uid, container string) (string, error) {
	if !kube.Label(ns) || !kube.Name(name) || uid == "" || !kube.Label(container) {
		return "", kube.E(400, "Choose a running Pod and container.")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	b := bindRequest(r, token, ns, name, podPrefix+container)
	c := s.conn.Client(token)
	if err := s.authorize(ctx, c, b); err != nil {
		return "", err
	}
	pod, instance, err := s.identity(ctx, c, b)
	if err != nil {
		return "", err
	}
	if pod != uid {
		return "", kube.E(409, "Pod replaced. Refresh inventory.")
	}
	return s.issue(b, pod, instance)
}

func (s *Service) podAccess(ctx context.Context, c *http.Client, b binding) error {
	for _, verb := range []string{"get", "create"} {
		allowed, err := kube.Review(ctx, c, s.conn.Base, auth.ResourceAttributes{Namespace: b.namespace, Name: b.name, Version: "v1", Resource: "pods", Subresource: "exec", Verb: verb})
		if err != nil {
			return err
		}
		if !allowed {
			return kube.E(403, "Kubernetes denied terminal access.")
		}
	}
	return nil
}
func (s *Service) podIdentity(ctx context.Context, c *http.Client, b binding) (string, string, error) {
	clients := kube.NewClients(s.conn.Base, c)
	core, err := clients.CoreV1()
	if err != nil {
		return "", "", err
	}
	pod, err := core.Pods(b.namespace).Get(ctx, b.name, meta.GetOptions{})
	if err != nil {
		return "", "", kube.SDKError(err)
	}
	if pod.UID == "" || pod.DeletionTimestamp != nil || pod.Status.Phase != "Running" {
		return "", "", kube.E(409, "Select a running Pod.")
	}
	if pod.Spec.HostPID || pod.Spec.HostIPC || pod.Spec.HostNetwork || pod.Labels["kubevirt.io"] == "virt-launcher" || pod.Labels["kubevirt.io/domain"] != "" {
		return "", "", kube.E(403, "Terminals are unavailable for host or VM launcher Pods.")
	}
	for _, v := range pod.Spec.Volumes {
		if v.HostPath != nil {
			return "", "", kube.E(403, "Terminals are unavailable for host-mounted Pods.")
		}
	}
	name := strings.TrimPrefix(b.mode, podPrefix)
	for _, container := range pod.Spec.Containers {
		if container.Name != name {
			continue
		}
		sc := container.SecurityContext
		if sc != nil && sc.Privileged != nil && *sc.Privileged {
			return "", "", kube.E(403, "Terminals are unavailable for privileged containers.")
		}
		for _, status := range pod.Status.ContainerStatuses {
			if status.Name == name && status.State.Running != nil && status.ContainerID != "" {
				return string(pod.UID), status.ContainerID, nil
			}
		}
	}
	return "", "", kube.E(409, "The selected container is not running.")
}
