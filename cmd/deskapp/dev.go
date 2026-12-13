package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/internal/modules"
)

//go:embed preview
var developerAssets embed.FS

func runDev(args []string) error {
	flags := flag.NewFlagSet("dev", flag.ContinueOnError)
	port := flags.Uint("port", 0, "loopback port (0 selects a free port)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() > 1 || *port > 65535 {
		return errors.New("usage: deskapp dev [-port 0] [directory]")
	}
	dir := flags.Arg(0)
	if dir == "" {
		dir = "."
	}
	assets, err := fs.Sub(developerAssets, "preview/dist")
	if err != nil {
		return err
	}
	if _, err := fs.Stat(assets, "developer.html"); err != nil {
		return errors.New("preview assets missing. Run npm run build:developer in web and rebuild deskapp")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if _, err := root.Stat("package/app.json"); err != nil {
		return errors.New("expected package/app.json in the selected starter directory")
	}
	listener, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return err
	}
	host := listener.Addr().String()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	server := &http.Server{Handler: previewHandler(root, host, assets), ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16 << 10}
	fmt.Printf("Viewer preview at http://%s/\n", host)
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return server.Shutdown(ctx)
	}
}

// Only serve the compiled interface and projections. Never serve the working
// directory, even if a signing key or kubeconfig is beside the manifest.
func previewHandler(root *os.Root, host string, assets fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		origin, site := r.Header.Get("Origin"), r.Header.Get("Sec-Fetch-Site")
		if r.Host != host || origin != "" && origin != "http://"+host || site != "" && site != "same-origin" && site != "none" {
			http.Error(w, "Use the printed loopback address.", 403)
			return
		}
		if r.Method != http.MethodGet {
			h.Set("Allow", "GET")
			http.Error(w, "Read only", 405)
			return
		}
		if r.URL.Path == "/__deskapp/preview" {
			h.Set("Content-Type", "application/json")
			draft := localDraft(root, r.Header.Get("If-None-Match"))
			tag := fmt.Sprintf("%q", draft["revision"])
			h.Set("ETag", tag)
			if r.Header.Get("If-None-Match") == tag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			_ = json.NewEncoder(w).Encode(draft)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "developer.html"
		} else if !strings.HasPrefix(name, "assets/") || !fs.ValidPath(name) {
			http.NotFound(w, r)
			return
		}
		data, err := fs.ReadFile(assets, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
		_, _ = w.Write(data)
	})
}

func draftFile(root *os.Root, name string, limit int64) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("%s must be a regular file up to %d KiB", name, limit/1024)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, fmt.Errorf("cannot open %s", name)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, fmt.Errorf("cannot read %s within its size limit", name)
	}
	return data, nil
}

func localDraft(root *os.Root, previous string) map[string]any {
	fail := func(err error) map[string]any {
		return map[string]any{"error": err.Error(), "revision": fmt.Sprintf("%x", sha256.Sum256([]byte(err.Error())))}
	}
	data, err := draftFile(root, "package/app.json", 64<<10)
	if err != nil {
		return fail(err)
	}
	samples, err := draftFile(root, "samples.json", 1<<20)
	if err != nil {
		return fail(err)
	}
	h := sha256.New()
	h.Write(data)
	h.Write([]byte{0})
	h.Write(samples)
	revision := fmt.Sprintf("%x", h.Sum(nil))
	if previous == fmt.Sprintf("%q", revision) {
		return map[string]any{"revision": revision}
	}
	if err := modules.CheckDraft(data); err != nil {
		return fail(fmt.Errorf("package/app.json: %w", err))
	}
	result, err := modules.PreviewDraft(data, samples)
	if err != nil {
		return fail(fmt.Errorf("samples.json: %w", err))
	}
	return map[string]any{"manifest": json.RawMessage(data), "result": result, "revision": revision}
}
