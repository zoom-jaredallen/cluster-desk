package app

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func BenchmarkWarmEntryGzip(b *testing.B) {
	desk, _, err := OpenDesk(b.TempDir()+"/desk", "", "")
	if err != nil {
		b.Fatal(err)
	}
	defer desk.Close()
	files := fstest.MapFS{
		"index.html":   {Data: []byte("<head></head>index")},
		"console.html": {Data: []byte("<head></head>console")},
	}
	h := assets(files, desk)
	index := httptest.NewRequest("GET", "/", nil)
	console := httptest.NewRequest("GET", "/console.html", nil)
	index.Header.Set("Accept-Encoding", "gzip")
	console.Header.Set("Accept-Encoding", "gzip")
	h.ServeHTTP(httptest.NewRecorder(), index)
	h.ServeHTTP(httptest.NewRecorder(), console)
	b.ReportAllocs()
	for b.Loop() {
		h.ServeHTTP(httptest.NewRecorder(), index)
		h.ServeHTTP(httptest.NewRecorder(), console)
	}
}

func TestEntryGzipReuse(t *testing.T) {
	var memo, other htmlGzipMemo
	body := []byte("<head></head>index")
	first := memo.compress(body)
	if warm := memo.compress(bytes.Clone(body)); &first[0] != &warm[0] {
		t.Fatal("recompressed identical document")
	}
	if cold := other.compress(body); &first[0] == &cold[0] {
		t.Fatal("shared result across handlers")
	}
	memo.compress([]byte("<head></head>other"))
	if next := memo.compress(body); &first[0] == &next[0] {
		t.Fatal("retained historical document")
	}
}

func TestEntryGzipDelivery(t *testing.T) {
	s := deskFixture(t)
	files := fstest.MapFS{"index.html": {Data: []byte("<head></head>index")}}
	h := assets(files, s.Desk)
	request := func(t *testing.T, method, encoding, span string, status int, gzipEncoded bool) []byte {
		t.Helper()
		r := httptest.NewRequest(method, "/", nil)
		r.Header.Set("Accept-Encoding", encoding)
		r.Header.Set("Range", span)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		wantEncoding := ""
		if gzipEncoded {
			wantEncoding = "gzip"
		}
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Vary") != "Accept-Encoding" || w.Header().Get("Content-Encoding") != wantEncoding {
			t.Fatal(method, w.Code, w.Header())
		}
		if !gzipEncoded || method == "HEAD" {
			return w.Body.Bytes()
		}
		reader, err := gzip.NewReader(w.Body)
		deskOK(t, err)
		defer reader.Close()
		body, err := io.ReadAll(reader)
		deskOK(t, err)
		return body
	}
	get := func(t *testing.T) []byte { return request(t, "GET", "gzip", "", 200, true) }
	first := get(t)
	if !bytes.Equal(first, request(t, "GET", "gzip;q=0", "", 200, false)) {
		t.Fatal("identity body differs")
	}
	if len(request(t, "HEAD", "gzip", "", 200, true)) != 0 || len(request(t, "HEAD", "", "", 200, false)) != 0 {
		t.Fatal("HEAD returned a body")
	}
	if !bytes.Equal(request(t, "GET", "gzip", "bytes=0-5", 206, false), []byte("<head>")) {
		t.Fatal("unexpected range")
	}
	publishAppearance(t, s.Handler(), appearanceDraft())
	changed := get(t)
	if bytes.Equal(first, changed) || !bytes.Equal(changed, request(t, "GET", "", "", 200, false)) {
		t.Fatal("stale branding")
	}
	files["index.html"].Data = []byte("<head></head>other")
	if !bytes.HasSuffix(get(t), []byte("other")) {
		t.Fatal("stale template")
	}
	for range 12 {
		t.Run("reader", func(t *testing.T) {
			t.Parallel()
			if !bytes.Equal(get(t), request(t, "GET", "", "", 200, false)) {
				t.Fatal("stale document")
			}
		})
	}
}
