package console

import (
	"clusterdesk.local/clusterdesk/internal/kube"
	"context"
	"errors"
	"github.com/gorilla/websocket"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// Serve upgrades an authenticated, ticket-bound request. The router also checks
// the application's configured public origin (which may be behind ingress).
func (s *Service) Serve(w http.ResponseWriter, r *http.Request, token, ns, name, mode, key string) {
	w.Header().Set("Cache-Control", "no-store")
	if !websocket.IsWebSocketUpgrade(r) {
		http.Error(w, "expected WebSocket upgrade", 400)
		return
	}
	t, e := s.consume(key, bindRequest(r, token, ns, name, mode))
	if e != nil {
		reject(w, e)
		return
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		reject(w, kube.E(429, "all console slots are in use"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), sessionLifetime)
	defer cancel()
	c := s.conn.Client(token)
	handshake, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	if e = s.verify(handshake, c, t); e != nil {
		reject(w, e)
		return
	}
	upstream, e := s.connect(handshake, token, t.binding)
	if e != nil {
		reject(w, e)
		return
	}
	defer upstream.Close()
	// Validate again after upstream dial in case a same-named VM was recreated.
	vm, vmi, e := s.identity(handshake, c, t.binding)
	if e != nil {
		reject(w, e)
		return
	}
	if vm != t.target || vmi != t.instance {
		reject(w, kube.E(409, "console target changed"))
		return
	}
	stop()
	upgrade := websocket.Upgrader{Subprotocols: []string{"binary"}, HandshakeTimeout: 5 * time.Second}
	browser, e := upgrade.Upgrade(w, r, nil)
	if e != nil {
		return
	}
	defer browser.Close()
	relay(ctx, browser, upstream, strings.HasPrefix(mode, podPrefix), func() error {
		check, done := context.WithTimeout(ctx, 8*time.Second)
		defer done()
		return s.verify(check, c, t)
	})
}
func (s *Service) connect(ctx context.Context, token string, b binding) (*websocket.Conn, error) {
	tr, headers, e := s.conn.ConsoleTransport(token)
	if e != nil {
		return nil, e
	}
	u, e := url.Parse(s.conn.Base)
	if e != nil {
		return nil, e
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	default:
		return nil, errors.New("unsupported Kubernetes transport")
	}
	base := strings.TrimRight(u.Path, "/")
	protocol := upstreamProtocol
	if strings.HasPrefix(b.mode, podPrefix) {
		protocol = podProtocol
		u.Path = base + "/api/v1/namespaces/" + b.namespace + "/pods/" + b.name + "/exec"
		u.RawQuery = url.Values{"container": {strings.TrimPrefix(b.mode, podPrefix)}, "command": {"/bin/sh"}, "stdin": {"true"}, "stdout": {"true"}, "tty": {"true"}}.Encode()
	} else {
		u.Path = base + "/apis/subresources.kubevirt.io/v1/namespaces/" + b.namespace + "/virtualmachineinstances/" + b.name + "/" + subresource(b.mode)
	}
	d := websocket.Dialer{NetDialContext: tr.DialContext, TLSClientConfig: tr.TLSClientConfig, Proxy: tr.Proxy, HandshakeTimeout: 8 * time.Second, Subprotocols: []string{protocol}}
	conn, resp, e := d.DialContext(ctx, u.String(), headers)
	if e != nil {
		if resp != nil {
			resp.Body.Close()
			if resp.StatusCode == 401 || resp.StatusCode == 403 || resp.StatusCode == 404 {
				return nil, kube.E(resp.StatusCode, "Kubernetes denied or could not find the console")
			}
		}
		return nil, errors.New("opening Kubernetes console failed")
	}
	if conn.Subprotocol() != protocol {
		conn.Close()
		return nil, errors.New("unexpected Kubernetes console protocol")
	}
	return conn, nil
}
func relay(ctx context.Context, client, upstream *websocket.Conn, pod bool, recheck func() error) {
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	ended := make(chan struct{}, 2)
	copyFrames := func(dst, src *websocket.Conn) {
		defer func() { ended <- struct{}{} }()
		src.SetReadLimit(16 << 20)
		if pod && src == client {
			src.SetReadLimit(64 << 10)
		}
		buf := make([]byte, 32<<10)
		for {
			typ, input, e := src.NextReader()
			if e != nil || typ != websocket.BinaryMessage {
				return
			}
			if pod && src == client {
				frame, err := io.ReadAll(input)
				if err != nil || len(frame) < 2 || (frame[0] != 0 && frame[0] != 4) {
					return
				}
				if dst.SetWriteDeadline(time.Now().Add(15*time.Second)) != nil || dst.WriteMessage(websocket.BinaryMessage, frame) != nil {
					return
				}
				last.Store(time.Now().UnixNano())
				continue
			}
			last.Store(time.Now().UnixNano())
			_ = dst.SetWriteDeadline(time.Now().Add(15 * time.Second))
			out, e := dst.NextWriter(websocket.BinaryMessage)
			if e != nil {
				return
			}
			_, e = io.CopyBuffer(out, input, buf)
			ce := out.Close()
			if e != nil || ce != nil {
				return
			}
		}
	}
	go copyFrames(client, upstream)
	go copyFrames(upstream, client)
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	authAt := time.Now().Add(time.Minute)
	for {
		select {
		case <-ended:
			return
		case <-ctx.Done():
			return
		case now := <-tick.C:
			if now.Sub(time.Unix(0, last.Load())) > idleLifetime {
				return
			}
			if now.After(authAt) {
				if e := recheck(); e != nil {
					return
				}
				authAt = now.Add(time.Minute)
			}
		}
	}
}
