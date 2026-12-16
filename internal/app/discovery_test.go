package app

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/modules"
	"clusterdesk.local/clusterdesk/sdk/marketplace"
)

func TestApplicationDiscoveryReadOnly(t *testing.T) {
	var calls atomic.Int32
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer up.Close()
	s := Server{Mode: "cluster", Cluster: &kube.Connection{Base: up.URL, Transport: http.DefaultTransport}}
	h := s.Handler()
	const path = "/api/v1/marketplace/applications"
	for _, tc := range []struct {
		method, query string
		auth          bool
		want          int
	}{
		{"GET", "", false, 401}, {"GET", "", true, 200}, {"GET", "?limit=101", true, 400},
		{"GET", "?q=one&q=two", true, 400}, {"GET", "?cursor=bad", true, 409},
		{"GET", "/lab/example/test/versions/1.0.0", true, 400},
		{"POST", "", true, 404},
	} {
		req := httptest.NewRequest(tc.method, path+tc.query, nil)
		req.Header.Set("X-ClusterDesk-Request", "1")
		if tc.auth {
			req.Header.Set("Authorization", "Bearer fixture")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.want {
			t.Errorf("%s %s: %d %s", tc.method, tc.query, w.Code, w.Body.String())
		}
		if tc.want == 200 && !strings.Contains(w.Body.String(), "unavailable") {
			t.Error("missing explanation")
		}
	}
	if calls.Load() != 0 {
		t.Fatal("cluster call during discovery")
	}
}

func TestApplicationSearchScale(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, x []byte) {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, x, 0600); err != nil {
			t.Fatal(err)
		}
	}
	encode := func(v any) []byte {
		b, e := json.Marshal(v)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	sum := func(b []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(b)) }
	policy := marketplace.Policy{APIVersion: marketplace.Version, Revoked: []string{}}
	for _, repo := range []string{"official", "private"} {
		pub, key, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		policy.Grants = append(policy.Grants, marketplace.Grant{Publisher: repo, Repository: repo, PublicKey: base64.StdEncoding.EncodeToString(pub), Kinds: []string{"application"}, MinimumRevision: 1})
		root := catalog.ApplicationRoot{APIVersion: catalog.ApplicationRootVersion, Publisher: repo, Repository: repo, Revision: 1, MinHost: "1.0.0"}
		for shard := range 5 {
			rows := []catalog.Listing{}
			for i := range 100 {
				id := fmt.Sprintf("app-%04d", 100*shard+i)
				l := catalog.Listing{ID: id, Title: strings.Repeat("Long title ", 9) + id, Categories: []string{"Media"}}
				for j := 3; j > 0; j-- {
					v := fmt.Sprintf("%d.0.0", j)
					l.Versions = append(l.Versions, client.ApplicationVersion{Version: v, Digest: sum([]byte(id + v))})
				}
				rows = append(rows, l)
			}
			b := encode(rows)
			h := sum(b)
			root.Shards = append(root.Shards, catalog.Shard{Digest: h, Count: len(rows), Size: len(b)})
			write("blobs/sha256/"+h[7:], b)
		}
		b := encode(root)
		write("applications/"+repo+"/root.json", b)
		write("applications/"+repo+"/root.json.sig", []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, b))))
	}
	write("policy", encode(policy))
	start := time.Now()
	registry, err := modules.NewWithPublishers("", "", filepath.Join(dir, "policy"), dir)
	if err != nil {
		t.Fatal(err)
	}
	var hits atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer upstream.Close()
	server := Server{Mode: "local", Modules: registry, Cluster: &kube.Connection{Base: upstream.URL, Transport: http.DefaultTransport}}
	api := httptest.NewServer(server.Handler())
	defer api.Close()
	const path = "/api/v1/marketplace/applications"
	sample := func(q string, want int) int {
		res, e := api.Client().Get(api.URL + path + q)
		if e != nil {
			t.Fatal(e)
		}
		defer res.Body.Close()
		raw, e := io.ReadAll(res.Body)
		var page client.ApplicationPage
		if e != nil || res.StatusCode != 200 || len(raw) > 128<<10 || json.Unmarshal(raw, &page) != nil || len(page.Items) != want {
			t.Fatalf("unexpected page status=%d items=%d warnings=%v", res.StatusCode, len(page.Items), page.Warnings)
		}
		return len(raw)
	}
	n := sample("", 25)
	cold := time.Since(start)
	var first, search []time.Duration
	for i := range 100 {
		start = time.Now()
		sample("", 25)
		first = append(first, time.Since(start))
		start = time.Now()
		sample(fmt.Sprintf("?category=Media&q=app-%04d", i), 2)
		search = append(search, time.Since(start))
	}
	slices.Sort(first)
	slices.Sort(search)
	t.Logf("cold %v bytes %d first p95 %v search p95 %v upstream calls %d", cold, n, first[94], search[94], hits.Load())
	if hits.Load() != 0 {
		t.Fatal("unexpected cluster access")
	}
	for _, anonymous := range []bool{true, false} {
		identity := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/apis/authentication.k8s.io/v1/selfsubjectreviews" {
				t.Error("unexpected request")
			}
			if !anonymous {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"apiVersion":"authentication.k8s.io/v1","kind":"SelfSubjectReview","status":{"userInfo":{"username":"system:anonymous"}}}`)
		}))
		secured := Server{Mode: "cluster", Modules: registry, Cluster: &kube.Connection{Base: identity.URL, Transport: http.DefaultTransport}}
		h := secured.Handler()
		for _, suffix := range []string{"", "/official/official/app-0000/versions/3.0.0?digest=" + sum([]byte("app-00003.0.0"))} {
			req := httptest.NewRequest("GET", path+suffix, nil)
			req.Header.Set("Authorization", "Bearer fixture")
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != 401 {
				t.Errorf("identity gate: %d", w.Code)
			}
		}
		identity.Close()
	}
}
