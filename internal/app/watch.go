package app

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/watch"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// registerWatch provides authenticated, coalesced cache invalidations only.
// Inventory rows and all auth decisions are fetched anew by the regular API.
func (s *Server) registerWatch(mux *http.ServeMux) {
	slots := make(chan struct{}, 8)
	mux.HandleFunc("GET /api/v1/events", func(w http.ResponseWriter, r *http.Request) {
		token := s.Sessions.Token(r)
		if s.Mode != "local" && token == "" {
			fail(w, kube.E(401, "authenticate to watch inventory"))
			return
		}
		ns := r.URL.Query().Get("namespace")
		if ns != "" && !kube.Label(ns) {
			fail(w, kube.E(400, "invalid namespace"))
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			fail(w, kube.E(429, "inventory stream limit reached"))
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
		defer cancel()
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Accel-Buffering", "no")
		rc := http.NewResponseController(w)
		send := func(msg string) error {
			// A stalled browser has at most one fixed-size batch pending.
			_ = rc.SetWriteDeadline(time.Now().Add(5 * time.Second))
			defer rc.SetWriteDeadline(time.Time{})
			if _, e := io.WriteString(w, msg); e != nil {
				return e
			}
			return rc.Flush()
		}
		if send("retry: 10000\n: connected\n\n") != nil {
			return
		}
		sub := watch.SubscribeEnabled(ctx, s.Cluster.Client(token), s.Cluster.Base, ns, s.Modules.Enabled)
		tick := time.NewTicker(650 * time.Millisecond)
		defer tick.Stop()
		last := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-sub.Done:
				return
			case <-tick.C:
				if s.Mode != "local" && s.Sessions.Token(r) != token {
					return
				}
				select {
				case <-sub.Updates:
					names := sub.Drain()
					if len(names) == 0 {
						continue
					}
					data, _ := json.Marshal(map[string][]string{"resources": names})
					if send("event: invalidate\ndata: "+string(data)+"\n\n") != nil {
						return
					}
					last = time.Now()
				default:
					if time.Since(last) > 12*time.Second {
						if send(": keepalive\n\n") != nil {
							return
						}
						last = time.Now()
					}
				}
			}
		}
	})
}
