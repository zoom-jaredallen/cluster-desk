package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

const lhTransferTimeout = 30 * time.Minute
const lhDownloadLimit = 256 << 20
const lhUploadLimit = 8 << 30

// A bundle contains data from outside the storage namespace. Only its creator
// may retrieve it, on this host process, during the short collection window.
type lhBundle struct {
	node  string
	until time.Time
}

var lhBundles = struct {
	sync.Mutex
	entries map[string]lhBundle
}{entries: map[string]lhBundle{}}

func lhBundleAccess(key, node string) string {
	lhBundles.Lock()
	defer lhBundles.Unlock()
	now := time.Now()
	for k, b := range lhBundles.entries {
		if !now.Before(b.until) {
			delete(lhBundles.entries, k)
		}
	}
	if node != "" && kube.Name(node) && len(lhBundles.entries) < 256 {
		lhBundles.entries[key] = lhBundle{node, now.Add(30 * time.Minute)}
	}
	return lhBundles.entries[key].node
}

// Use a fixed cluster service only for explicitly configured managed hosts.
// This transport must never inherit the Kubernetes token, cookies, client
// certificates, proxy configuration or redirect behavior.
var lhServiceTransport = &http.Transport{
	DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	ResponseHeaderTimeout: 90 * time.Second, IdleConnTimeout: 30 * time.Second, MaxIdleConnsPerHost: 4,
}

func (s *Server) lhService() bool {
	return s.Mode == "managed" && os.Getenv("CLUSTERDESK_LONGHORN_SERVICE") == "true"
}
func (s *Server) lhClient(h *http.Client) http.Client {
	c := *h
	if s.lhService() {
		c = http.Client{Transport: lhServiceTransport, Timeout: lhTransferTimeout}
	}
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return c
}
func (s *Server) lhEndpoint(q longhornRequest, path string) string {
	if s.lhService() {
		return "http://longhorn-backend." + q.providerNamespace + ".svc:9500/v1/" + path
	}
	return s.Cluster.Base + "/api/v1/namespaces/" + q.providerNamespace + "/services/http:longhorn-backend:9500/proxy/v1/" + path
}

// Cancelling a client request alone cannot interrupt a blocked read from
// the uploading browser or write to the downloading browser. Only shorten
// the socket deadline on cancellation, and join before reusing the writer.
func lhInterruptIO(ctx context.Context, w http.ResponseWriter, download bool) func() {
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		rc := http.NewResponseController(w)
		if download {
			_ = rc.SetWriteDeadline(time.Now())
		} else {
			_ = rc.SetReadDeadline(time.Now())
		}
	})
	return func() {
		if !stop() {
			<-done
		}
	}
}

func lhDecode(w http.ResponseWriter, r *http.Request, in *client.LonghornIntent) error {
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		defer lhInterruptIO(r.Context(), w, false)()
		if err := decodeLimit(w, r, in, 32<<10); err != nil {
			return err
		}
		if in.Action == "upload" && in.Confirm != nil {
			return kube.E(400, "Choose an image file.")
		}
		return nil
	}
	header := r.Header.Get("X-ClusterDesk-Longhorn")
	decoder := json.NewDecoder(strings.NewReader(header))
	decoder.DisallowUnknownFields()
	if len(header) > 4096 || decoder.Decode(in) != nil || decoder.Decode(new(any)) != io.EOF || in.Action != "upload" || in.Confirm == nil || r.ContentLength <= 0 || r.ContentLength > lhUploadLimit || in.Values["bytes"] != strconv.FormatInt(r.ContentLength, 10) {
		return kube.E(400, "The file size must match the reviewed upload.")
	}
	return nil
}

func (s *Server) lhTransfer(w http.ResponseWriter, r *http.Request, h *http.Client, p *lhPlan, in client.LonghornIntent) error {
	defer lhInterruptIO(p.ctx, w, in.Action == "download")()
	c := s.lhClient(h)
	endpoint := s.lhEndpoint(p.longhornRequest, p.path)
	request, err := http.NewRequestWithContext(p.ctx, p.method, endpoint, nil)
	if err != nil {
		return kube.E(500, "Could not prepare the transfer.")
	}
	if in.Action == "upload" {
		// Frame the request without buffering a disk image or accepting multipart
		// fields from the caller. The manager checks the pending upload state.
		var frame bytes.Buffer
		writer := multipart.NewWriter(&frame)
		if _, err = writer.CreateFormFile("chunk", "blob"); err != nil {
			return err
		}
		head := frame.Len()
		if err = writer.Close(); err != nil {
			return err
		}
		request.Header.Set("Content-Type", writer.FormDataContentType())
		request.ContentLength = int64(frame.Len()) + r.ContentLength
		request.Body = io.NopCloser(io.MultiReader(bytes.NewReader(frame.Bytes()[:head]), io.LimitReader(r.Body, r.ContentLength), bytes.NewReader(frame.Bytes()[head:])))
	}
	response, err := c.Do(request)
	if err != nil {
		return kube.E(502, "Transfer interrupted. Verify the resource state before retrying.")
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return kube.E(502, "The provider rejected the transfer. Verify readiness and permissions.")
	}
	if in.Action == "upload" {
		storageOutput(w, 202, client.StorageChangeResult{State: "accepted", Name: in.Name, Namespace: p.providerNamespace, Impact: []string{"Verify the image checksum before use."}})
		return nil
	}
	if response.ContentLength > lhDownloadLimit || response.ContentLength == 0 || response.StatusCode != 200 {
		return kube.E(413, "The download must be nonempty and no larger than 256 MiB.")
	}
	ext := ".img"
	if strings.HasPrefix(p.path, "supportbundles/") {
		ext = ".zip"
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+in.Name+ext+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if response.ContentLength > 0 {
		w.Header().Set("Content-Length", strconv.FormatInt(response.ContentLength, 10))
	}
	// Never append a JSON error to a partial archive or present a truncated image.
	written, err := io.Copy(w, io.LimitReader(response.Body, lhDownloadLimit+1))
	if err != nil || written == 0 || written > lhDownloadLimit || response.ContentLength > 0 && written != response.ContentLength {
		panic(http.ErrAbortHandler)
	}
	return nil
}
