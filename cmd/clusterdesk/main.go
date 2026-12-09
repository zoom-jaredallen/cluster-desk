package main

import (
	"clusterdesk.local/clusterdesk/internal/app"
	"clusterdesk.local/clusterdesk/internal/auth"
	"clusterdesk.local/clusterdesk/internal/kube"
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
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

func run() error {
	if len(os.Args) == 2 && os.Args[1] == "verify-scheduled" {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		return app.RunScheduledVerification(ctx)
	}
	mode := flag.String("mode", "local", "local (loopback kubeconfig), cluster (caller credentials), proxy-viewer (trusted ingress, read-only), or managed (mutual TLS ingress)")
	addr := flag.String("listen", "127.0.0.1:8077", "HTTP listen address")
	kc := flag.String("kubeconfig", "", "local kubectl kubeconfig")
	writes := flag.Bool("allow-writes", false, "enable authorized management operations including workload changes and terminals")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	clusterName := strings.TrimSpace(os.Getenv("CLUSTERDESK_CLUSTER_NAME"))
	if !utf8.ValidString(clusterName) || utf8.RuneCountInString(clusterName) > 80 || strings.IndexFunc(clusterName, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0 {
		return fmt.Errorf("CLUSTERDESK_CLUSTER_NAME must contain at most 80 printable characters")
	}
	viewerUser := os.Getenv("CLUSTERDESK_VIEWER_USER")
	var managed *app.Managed
	var conn *kube.Connection
	var err error
	switch *mode {
	case "local":
		host, _, e := net.SplitHostPort(*addr)
		if e != nil || !net.ParseIP(host).IsLoopback() {
			return fmt.Errorf("local mode requires a numeric loopback bind address")
		}
		// Keep the local proxy alive for outstanding requests until Listen drains.
		conn, err = kube.Local(context.WithoutCancel(ctx), *kc)
	case "cluster":
		conn, err = kube.Cluster()
	case "managed":
		if os.Getenv("CLUSTERDESK_TLS_CERT") == "" || os.Getenv("CLUSTERDESK_TLS_KEY") == "" || os.Getenv("CLUSTERDESK_PUBLIC_URL") == "" || os.Getenv("CLUSTERDESK_OIDC_ISSUER") != "" || os.Getenv("CLUSTERDESK_OIDC_CLIENT_ID") != "" || os.Getenv("CLUSTERDESK_OIDC_CLIENT_SECRET") != "" || viewerUser != "" {
			return fmt.Errorf("managed mode requires HTTPS and an exclusive ingress identity configuration")
		}
		managed, err = app.NewManaged(os.Getenv("CLUSTERDESK_INGRESS_CERT"), os.Getenv("CLUSTERDESK_ROLES"), os.Getenv("CLUSTERDESK_WRITE_NAMESPACES"))
		if err != nil {
			return err
		}
		conn, err = kube.Workload()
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
	reg, err := loadModules(*mode)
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
	desk, activity, err := app.OpenDesk(os.Getenv("CLUSTERDESK_DATABASE"), os.Getenv("CLUSTERDESK_ACTIVITY_FILE"), os.Getenv("CLUSTERDESK_BACKUP_KEY_FILE"))
	if err != nil {
		return err
	}
	defer desk.Close()
	if err := desk.ConfigureRemote(); err != nil {
		return err
	}
	signer := os.Getenv("CLUSTERDESK_CDI_SIGNER_NAMESPACE")
	if signer != "" && (managed == nil || !kube.Label(signer) || proxy == nil || os.Getenv("CLUSTERDESK_UPLOAD_CA") != "") {
		return fmt.Errorf("live CDI signer requires managed mode, a namespace, a proxy URL and no static CA")
	}
	gateways, err := app.ParseGateways(os.Getenv("CLUSTERDESK_GUEST_GATEWAYS"))
	if err != nil {
		return err
	}
	s := &app.Server{ClusterName: clusterName, Desk: desk, Gateways: gateways, Managed: managed, Activity: activity, SignerNamespace: signer, Cluster: conn, Mode: *mode, ViewerUser: viewerUser, Writes: *writes, PublicURL: public, Sessions: sessions, Proxy: proxy, Modules: reg, Files: assets}
	workers, stopWorkers := context.WithCancel(ctx)
	s.RunDesk(workers)
	defer func() { stopWorkers(); desk.Wait() }()
	logLoadedExtensions(reg)
	return app.Listen(ctx, s.Handler(), *addr, os.Getenv("CLUSTERDESK_TLS_CERT"), os.Getenv("CLUSTERDESK_TLS_KEY"), managed != nil)
}
func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
