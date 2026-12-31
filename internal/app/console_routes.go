package app

import (
	"context"
	"net/http"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/console"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/storage"
)

func (s *Server) registerSessions(vmRoute, work, operations registerAction) {
	consoles := console.New(s.Cluster)
	vmRoute("POST /api/v1/namespaces/{ns}/vms/{name}/consoles/{consoleMode}/tickets", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		ticket, err := consoles.Issue(r, s.Sessions.Token(r), r.PathValue("ns"), r.PathValue("name"), r.PathValue("consoleMode"))
		if err != nil {
			return err
		}
		w.Header().Set("Cache-Control", "no-store")
		output(w, 201, ticket)
		return nil
	})
	vmRoute("GET /api/v1/namespaces/{ns}/vms/{name}/consoles/{consoleMode}/stream", true, s.consoleStream(consoles, false))
	operations("GET /api/v1/launcher", false, s.launcher)
	for _, path := range []string{"/api/v1/namespaces/{ns}/management/{kind}", "/api/v1/managed-namespaces"} {
		work("GET "+path, false, s.platform)
		work("POST "+path, true, s.platform)
	}
	terminals := console.New(s.Cluster)
	work("POST /api/v1/namespaces/{ns}/pods/{name}/terminal/tickets", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		var in client.PodTerminalRequest
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if s.Mode == "local" {
			return kube.E(403, "The local kubectl proxy blocks Pod exec. Use an in-cluster installation.")
		}
		key, err := terminals.IssuePod(r, s.Sessions.Token(r), r.PathValue("ns"), r.PathValue("name"), in.UID, in.Container)
		if err != nil {
			return err
		}
		output(w, 201, client.PodTerminalTicket{Ticket: key})
		return nil
	})
	work("GET /api/v1/namespaces/{ns}/pods/{name}/terminal/stream", true, s.consoleStream(terminals, true))
	work("GET /api/v1/workload-placement/nodes/{name}", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		result, err := storage.ReviewWorkloadNode(r.Context(), c, s.Cluster.Base, r.PathValue("name"))
		if err == nil {
			output(w, 200, result)
		}
		return err
	})
	const workloads = "/api/v1/namespaces/{ns}/workloads/{kind}"
	work("GET "+workloads, false, s.workloads)
	work("POST "+workloads, true, s.workloads)
	work("GET "+workloads+"/{name}", false, s.workloads)
	work("POST "+workloads+"/{name}/actions", true, s.workloads)
	work("GET /api/v1/namespaces/{ns}/pods/{name}/logs", false, s.podLogs(make(chan struct{}, 8)))
}

func (s *Server) consoleStream(service *console.Service, pod bool) apiAction {
	return func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		expected := strings.TrimRight(s.PublicURL, "/")
		if expected == "" {
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			expected = scheme + "://" + r.Host
		}
		if r.Header.Get("Origin") != expected {
			return kube.E(403, "Console origin denied")
		}
		if s.Mode == "cluster" && r.Header.Get("Authorization") == "" {
			token := s.Sessions.Token(r)
			ctx, cancel := context.WithCancel(r.Context())
			defer cancel()
			go s.watchConsoleSession(ctx, cancel, r, token)
			r = r.WithContext(ctx)
		}
		mode := r.PathValue("consoleMode")
		if pod {
			mode = "pod/" + r.URL.Query().Get("container")
		}
		service.Serve(w, r, s.Sessions.Token(r), r.PathValue("ns"), r.PathValue("name"), mode, r.URL.Query().Get("ticket"))
		return nil
	}
}

func (s *Server) watchConsoleSession(ctx context.Context, cancel context.CancelFunc, originalRequest *http.Request, token string) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			if s.Sessions.Token(originalRequest) != token {
				cancel()
				return
			}
		}
	}
}
