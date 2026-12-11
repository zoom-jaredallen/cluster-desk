package app

import (
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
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
func assets(files fs.FS) http.Handler {
	serve := http.FileServerFS(files)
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
		if acceptsGzip(r.Header.Get("Accept-Encoding")) && r.Header.Get("Range") == "" {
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
