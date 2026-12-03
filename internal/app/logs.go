package app

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
)

const logLimit = 128 << 10

// A GET on the pod log subresource is authorized independently by Kubernetes.
// Managed requests use the scoped service account. Keep upstream error bodies private.
func (s *Server) podLogs(slots chan struct{}) func(http.ResponseWriter, *http.Request, *http.Client) error {
	return func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		if s.Mode == "managed" && !s.permitWrite(r, "GET /api/v1/namespaces/{ns}/workloads/logs") {
			return kube.E(403, "Managed Pod logs require namespace administration access.")
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			return kube.E(429, "Log stream limit reached")
		}
		ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		defer cancel()
		q := url.Values{"follow": {"true"}, "tailLines": {"100"}, "timestamps": {"true"}, "limitBytes": {"131072"}}
		if r.URL.Query().Get("previous") == "1" {
			q.Set("previous", "true")
			q.Set("follow", "false")
		}
		if container := r.URL.Query().Get("container"); container != "" {
			if !kube.Label(container) {
				return kube.E(400, "Invalid container name")
			}
			q.Set("container", container)
		}
		path := s.Cluster.Base + "/api/v1/namespaces/" + r.PathValue("ns") + "/pods/" + r.PathValue("name") + "/log?" + q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, path, nil)
		if err != nil {
			return err
		}
		res, err := c.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			if res.StatusCode == http.StatusForbidden {
				return kube.E(403, "Access denied to pods/log")
			}
			if res.StatusCode < 400 {
				return kube.E(502, "Unexpected log service response")
			}
			return kube.E(res.StatusCode, "Pod logs unavailable")
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		stream := http.NewResponseController(w)
		defer stream.SetWriteDeadline(time.Time{})
		stream.SetWriteDeadline(time.Now().Add(45 * time.Second))
		w.WriteHeader(http.StatusOK)
		if err = stream.Flush(); err != nil {
			return nil
		}
		reader := io.LimitReader(res.Body, logLimit)
		buf := make([]byte, 4096)
		for ctx.Err() == nil {
			n, readErr := reader.Read(buf)
			if n > 0 {
				if _, err = w.Write(buf[:n]); err != nil {
					return nil
				}
				if stream.Flush() != nil {
					return nil
				}
			}
			if readErr != nil {
				return nil
			}
		}
		return nil
	}
}
