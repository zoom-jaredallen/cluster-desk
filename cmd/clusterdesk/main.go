package main

import (
	"clusterdesk.local/clusterdesk/internal/app"
	"clusterdesk.local/clusterdesk/internal/auth"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"clusterdesk.local/clusterdesk/internal/storage"
	"clusterdesk.local/clusterdesk/web"
	"context"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func run() error {
	mode := flag.String("mode", "local", "local (loopback kubeconfig), cluster (caller credentials), or proxy-viewer (trusted ingress, read-only)")
	addr := flag.String("listen", "127.0.0.1:8077", "HTTP listen address")
	kc := flag.String("kubeconfig", "", "local kubectl kubeconfig")
	writes := flag.Bool("allow-writes", false, "enable disk creation, upload and stopped-VM attachment")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	viewerUser := os.Getenv("CLUSTERDESK_VIEWER_USER")
	var conn *kube.Connection
	var err error
	switch *mode {
	case "local":
		host, _, e := net.SplitHostPort(*addr)
		if e != nil || !net.ParseIP(host).IsLoopback() {
			return fmt.Errorf("local mode requires a numeric loopback bind address")
		}
		conn, err = kube.Local(ctx, *kc)
	case "cluster":
		conn, err = kube.Cluster()
	case "proxy-viewer":
		if *writes || viewerUser == "" || os.Getenv("CLUSTERDESK_PUBLIC_URL") == "" || os.Getenv("CLUSTERDESK_OIDC_ISSUER") != "" || os.Getenv("CLUSTERDESK_OIDC_CLIENT_ID") != "" || os.Getenv("CLUSTERDESK_OIDC_CLIENT_SECRET") != "" {
			return fmt.Errorf("proxy-viewer requires a viewer username, HTTPS public origin, writes disabled and no OIDC")
		}
		conn, err = kube.Viewer()
	default:
		return fmt.Errorf("unknown mode %q", *mode)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	public := os.Getenv("CLUSTERDESK_PUBLIC_URL")
	if err := app.ValidatePublic(public); err != nil {
		return err
	}
	var sessions *auth.Sessions
	if *mode == "cluster" {
		startup, stop := context.WithTimeout(ctx, 15*time.Second)
		sessions, err = auth.FromEnv(startup)
		stop()
		if err != nil {
			return err
		}
	}
	proxy, err := storage.NewProxy(os.Getenv("CLUSTERDESK_UPLOAD_PROXY"), os.Getenv("CLUSTERDESK_UPLOAD_CA"))
	if err != nil {
		return err
	}
	var reg *modules.Registry
	moduleDir := os.Getenv("CLUSTERDESK_MODULE_DIR")
	if key := os.Getenv("CLUSTERDESK_MODULE_PUBLIC_KEY"); key != "" {
		reg, err = modules.NewVerified(moduleDir, key)
	} else {
		reg, err = modules.New(moduleDir)
	}
	if err != nil {
		return err
	}
	if err := reg.Disable(os.Getenv("CLUSTERDESK_DISABLED_MODULES")); err != nil {
		return err
	}
	assets, err := fs.Sub(web.Assets, "dist")
	if err != nil {
		return err
	}
	s := &app.Server{Cluster: conn, Mode: *mode, ViewerUser: viewerUser, Writes: *writes, PublicURL: public, Sessions: sessions, Proxy: proxy, Modules: reg, Files: assets}
	return app.Listen(ctx, s.Handler(), *addr, os.Getenv("CLUSTERDESK_TLS_CERT"), os.Getenv("CLUSTERDESK_TLS_KEY"))
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
