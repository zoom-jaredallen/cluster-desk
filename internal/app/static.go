package app

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

func acceptsGzip(header string) bool {
	for _, v := range strings.Split(header, ",") {
		parts := strings.Split(v, ";")
		if !strings.EqualFold(strings.TrimSpace(parts[0]), "gzip") {
			continue
		}
		for _, p := range parts[1:] {
			p = strings.TrimSpace(p)
			if strings.HasPrefix(p, "q=") {
				q, e := strconv.ParseFloat(strings.TrimPrefix(p, "q="), 64)
				return e == nil && q > 0
			}
		}
		return true
	}
	return false
}
func assets(files fs.FS, desk *Desk) http.Handler {
	serve := http.FileServerFS(files)
	entries := map[string]*htmlGzipMemo{"index.html": {}, "console.html": {}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			http.Error(w, "Method not allowed", 405)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		// /welcome is the first-run link printed by the chart. The code
		// follows in the URL fragment, which the browser never sends.
		if name == "welcome" {
			r = r.Clone(r.Context())
			r.URL.Path, name = "/", ""
		}
		if name == "" {
			name = "index.html"
		}
		if !fs.ValidPath(name) || strings.HasSuffix(name, ".gz") {
			http.NotFound(w, r)
			return
		}
		info, err := fs.Stat(files, name)
		if err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
		w.Header().Add("Vary", "Accept-Encoding")
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		compress := acceptsGzip(r.Header.Get("Accept-Encoding")) && r.Header.Get("Range") == ""
		if entry := entries[name]; desk != nil && entry != nil {
			entry.serveDeskHTML(w, r, files, desk, name, compress)
			return
		}
		if compress {
			if _, err := fs.Stat(files, name+".gz"); err == nil {
				dup := r.Clone(r.Context())
				dup.URL.Path = "/" + name + ".gz"
				w.Header().Set("Content-Encoding", "gzip")
				w.Header().Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
				serve.ServeHTTP(w, dup)
				return
			}
		}
		serve.ServeHTTP(w, r)
	})
}

// Each entry point retains only its latest public document. Both slices
// are immutable so a slow response can finish after a branding change.
type htmlGzipMemo struct {
	mu           sync.Mutex
	body, zipped []byte
}

func (m *htmlGzipMemo) compress(body []byte) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.zipped != nil && bytes.Equal(m.body, body) {
		return m.zipped
	}
	var buf bytes.Buffer
	writer, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	_, _ = writer.Write(body)
	_ = writer.Close()
	m.body, m.zipped = body, buf.Bytes()
	return m.zipped
}

// Only the name, active asset references and default palette may cross the
// sign-in boundary. Base64 keeps the JSON out of the HTML parser.
func (m *htmlGzipMemo) serveDeskHTML(w http.ResponseWriter, r *http.Request, files fs.FS, desk *Desk, name string, compress bool) {
	body, err := fs.ReadFile(files, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	a, err := desk.appearance()
	if err != nil {
		a = factoryAppearance()
	}
	payload, _ := json.Marshal(a.public(true))
	meta := `<head><meta name="desk-appearance" content="` + base64.StdEncoding.EncodeToString(payload) + `">`
	body = bytes.Replace(body, []byte("<head>"), []byte(meta), 1)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if compress {
		w.Header().Set("Content-Encoding", "gzip")
		if r.Method == "HEAD" {
			return
		}
		bodyFailures.writeBody(w, m.compress(body))
		return
	}
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
}

func (s *Server) brandAsset(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	digest := r.PathValue("digest")
	if len(digest) != 64 {
		http.NotFound(w, r)
		return
	}
	a, err := s.Desk.appearance()
	if err != nil {
		http.Error(w, "Branding unavailable", 503)
		return
	}
	for _, data := range []string{a.Logo, a.Icon} {
		if data == "" {
			continue
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		if err == nil && deskDigest(raw) == digest {
			w.Header().Set("Content-Type", "image/png")
			http.ServeContent(w, r, "image.png", time.Time{}, bytes.NewReader(raw))
			return
		}
	}
	http.NotFound(w, r)
}
