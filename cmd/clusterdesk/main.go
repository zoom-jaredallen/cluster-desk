package main

import (
	"clusterdesk.local/clusterdesk/internal/accounts"
	"clusterdesk.local/clusterdesk/internal/app"
	"clusterdesk.local/clusterdesk/internal/auth"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/storage"
	"clusterdesk.local/clusterdesk/web"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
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
	if len(os.Args) == 2 && os.Args[1] == "setup-code" {
		return printSetupLink()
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
	builtIn := false
	switch os.Getenv("CLUSTERDESK_AUTH") {
	case "", "ingress":
	case "accounts":
		builtIn = true
	default:
		return fmt.Errorf("CLUSTERDESK_AUTH must be ingress or accounts")
	}
	oidc := os.Getenv("CLUSTERDESK_OIDC_ISSUER") != "" || os.Getenv("CLUSTERDESK_OIDC_CLIENT_ID") != "" || os.Getenv("CLUSTERDESK_OIDC_CLIENT_SECRET") != ""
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
		if builtIn {
			// The browser signs in to Cluster Desk. TLS may end at the ingress.
			if os.Getenv("CLUSTERDESK_PUBLIC_URL") == "" || os.Getenv("CLUSTERDESK_DATABASE") == "" || oidc || viewerUser != "" {
				return fmt.Errorf("built-in accounts require an HTTPS public URL, a persistent database and no OIDC or proxy viewer")
			}
			managed, err = app.NewManagedAccounts(os.Getenv("CLUSTERDESK_WRITE_NAMESPACES"))
			if err != nil {
				return err
			}
			conn, err = kube.Workload()
			break
		}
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
		log.Print("proxy-viewer mode is deprecated and will be removed. Use managed mode with built-in accounts and a viewer account.")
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
	var users *accounts.Service
	if builtIn && managed != nil {
		if users, err = openAccounts(desk); err != nil {
			return err
		}
	}
	signer := os.Getenv("CLUSTERDESK_CDI_SIGNER_NAMESPACE")
	if signer != "" && (managed == nil || !kube.Label(signer) || proxy == nil || os.Getenv("CLUSTERDESK_UPLOAD_CA") != "") {
		return fmt.Errorf("live CDI signer requires managed mode, a namespace, a proxy URL and no static CA")
	}
	gateways, err := app.ParseGateways(os.Getenv("CLUSTERDESK_GUEST_GATEWAYS"))
	if err != nil {
		return err
	}
	routes, err := app.ParseApplicationRoutes(os.Getenv("CLUSTERDESK_APPLICATION_ROUTES"))
	if err != nil {
		return err
	}
	s := &app.Server{ApplicationRoutes: routes, ApplicationQualificationKey: os.Getenv("CLUSTERDESK_APPLICATION_QUALIFICATION_KEY"), ApplicationPolicyDir: os.Getenv("CLUSTERDESK_APPLICATION_POLICY_DIR"), ClusterName: clusterName, Desk: desk, Gateways: gateways, Managed: managed, Activity: activity, SignerNamespace: signer, Cluster: conn, Mode: *mode, ViewerUser: viewerUser, Writes: *writes, PublicURL: public, Sessions: sessions, Accounts: users, Proxy: proxy, Modules: reg, Files: assets}
	s.RouteProbes, err = app.ParseRouteProbes(os.Getenv("CLUSTERDESK_ROUTE_PROBES"))
	if err != nil {
		return err
	}
	s.NamespaceProfileDir = os.Getenv("CLUSTERDESK_NAMESPACE_PROFILE_DIR")
	s.CustomResources, err = kube.ParseCustomResources(os.Getenv("CLUSTERDESK_CUSTOM_RESOURCES"))
	if err != nil {
		return fmt.Errorf("custom resource selection: %w", err)
	}
	s.ImageRegistryDir = os.Getenv("CLUSTERDESK_IMAGE_REGISTRY_DIR")
	if err := s.ConfigureUpdates(); err != nil {
		return err
	}
	workers, stopWorkers := context.WithCancel(ctx)
	if socket := os.Getenv("CLUSTERDESK_INSTALLER_SOCKET"); socket != "" {
		if !filepath.IsAbs(socket) || !*writes || (*mode != "local" && *mode != "managed") {
			stopWorkers()
			return fmt.Errorf("installer requires an absolute private socket path and write-enabled local or managed mode")
		}
		s.Installer = app.NewInstaller(workers, socket)
		defer s.Installer.Wait()
	}
	if os.Getenv("CLUSTERDESK_PREVIEW") != "off" {
		reg.SubscribePreview(workers, os.Getenv("CLUSTERDESK_PREVIEW_CACHE"))
		s.PreviewEquivalent = os.Getenv("CLUSTERDESK_PREVIEW_EQUIVALENT") == "true"
	}
	s.RunDesk(workers)
	if users != nil {
		go func() {
			if err := app.ServeSetupSocket(workers, setupSocket(), users); err != nil {
				log.Printf("setup-code is unavailable: %v", err)
			}
		}()
	}
	defer func() { stopWorkers(); desk.Wait() }()
	logLoadedExtensions(reg)
	return app.Listen(ctx, s.Handler(), *addr, os.Getenv("CLUSTERDESK_TLS_CERT"), os.Getenv("CLUSTERDESK_TLS_KEY"), managed != nil && users == nil)
}

// openAccounts prepares built-in accounts. CLUSTERDESK_ROLES seeds extra
// accounts at first setup. CLUSTERDESK_RESET_ADMIN opens a password reset.
func openAccounts(desk *app.Desk) (*accounts.Service, error) {
	imports := map[string]string{}
	if raw := os.Getenv("CLUSTERDESK_ROLES"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &imports); err != nil {
			return nil, fmt.Errorf("CLUSTERDESK_ROLES must map usernames to roles")
		}
	}
	users, err := accounts.New(desk.Store(), imports)
	if err != nil {
		return nil, err
	}
	reset := os.Getenv("CLUSTERDESK_RESET_ADMIN")
	// Quickstart: whoever opens the public URL first creates the administrator,
	// without a code, until the window closes. Each start opens a new window
	// while no account exists, so a restart or reboot reactivates setup.
	if raw := os.Getenv("CLUSTERDESK_OPEN_SETUP"); raw != "" && reset == "" {
		window, err := time.ParseDuration(raw)
		if err != nil || window < time.Minute || window > 24*time.Hour {
			return nil, fmt.Errorf("CLUSTERDESK_OPEN_SETUP must be a duration from 1m to 24h")
		}
		if users.State().Required {
			users.OpenSetup(window)
			log.Printf("Setup is open for %s at %s. Restart Cluster Desk to reopen it after that.", window, os.Getenv("CLUSTERDESK_PUBLIC_URL"))
			time.AfterFunc(window, func() {
				if users.State().Required {
					log.Print("Setup timed out. Restart Cluster Desk to open it again.")
				}
			})
		}
		return users, nil
	}
	token, err := users.Prepare(reset)
	if err != nil {
		return nil, err
	}
	if reset != "" {
		log.Printf("CLUSTERDESK_RESET_ADMIN is set. Remove it after resetting the password for %q.", reset)
	}
	// Only the operator's private setup-code invocation may display a credential.
	if token != "" {
		log.Print("Account setup or reset pending. Run /clusterdesk setup-code in the pod for a one-time link.")
	}
	return users, nil
}

// setupSocket sits beside the database, the only writable path in the pod.
func setupSocket() string {
	return filepath.Join(filepath.Dir(os.Getenv("CLUSTERDESK_DATABASE")), "setup.sock")
}

// printSetupLink runs inside the container, for example through kubectl exec,
// and prints a fresh one-time welcome link.
func printSetupLink() error {
	link, err := app.SetupLink(setupSocket(), os.Getenv("CLUSTERDESK_PUBLIC_URL"))
	if errors.Is(err, app.ErrSetupComplete) {
		fmt.Printf("Setup is already complete. Sign in at %s\n", os.Getenv("CLUSTERDESK_PUBLIC_URL"))
		return nil
	}
	if err != nil {
		return err
	}
	fmt.Printf("Open this link to create your account. It works once, for 30 minutes:\n\n  %s\n", link)
	return nil
}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}
