package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	su "clusterdesk.local/clusterdesk/internal/selfupdate"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestConsoleUpdateBoundaries(t *testing.T) {
	s := deskFixture(t)
	h := s.Handler()
	var out client.ConsoleUpdate
	deskOK(t, json.Unmarshal(deskCall(t, h, "GET", "updates", nil, 200), &out))
	if out.State != "disabled" || out.Target != "" {
		t.Fatal(out)
	}
	deskCall(t, h, "POST", "updates/apply", map[string]string{"image": "unknown"}, 400)
	deskCall(t, h, "POST", "updates/check", nil, 403, "X-ClusterDesk-Request", "")
	deskCall(t, h, "POST", "updates/review", client.ConsoleReview{Target: "1.6.0"}, 409)
	s.Writes = false
	deskCall(t, h, "GET", "updates", nil, 403)
}

type operationMaps struct {
	mu   sync.Mutex
	data map[string]*core.ConfigMap
}

func (m *operationMaps) Get(_ context.Context, k string, _ meta.GetOptions) (*core.ConfigMap, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data[k] == nil {
		m.data[k] = &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Name: k, ResourceVersion: "1"}}
	}
	return m.data[k].DeepCopy(), nil
}
func (m *operationMaps) Update(_ context.Context, cm *core.ConfigMap, _ meta.UpdateOptions) (*core.ConfigMap, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data[cm.Name].ResourceVersion != cm.ResourceVersion {
		return nil, errors.New("conflict")
	}
	next, _ := strconv.Atoi(cm.ResourceVersion)
	cm.ResourceVersion = strconv.Itoa(next + 1)
	m.data[cm.Name] = cm.DeepCopy()
	return cm, nil
}

func TestConsoleUpdateConfirmation(t *testing.T) {
	s := deskFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	key, secret, _ := ed25519.GenerateKey(nil)
	digest := "sha256:" + strings.Repeat("1", 64)
	a := su.Release{Version: su.Current, Index: digest, AMD64: digest, ARM64: digest, Chart: digest, Commit: strings.Repeat("a", 40), MinimumKubernetes: "1.30.0", Protocol: 1, Rollback: true}
	b := a
	b.From = []string{a.Version}
	b.Version = "1.5.1"
	b.Index = "sha256:" + strings.Repeat("2", 64)
	raw, e := su.Sign(su.Feed{Revision: 4, Expires: time.Now().Add(time.Hour), Channel: "preview", Releases: []su.Release{a, b}}, secret)
	deskOK(t, e)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write(raw) }))
	defer srv.Close()
	u := &consoleUpdates{owner: "helm", release: "desk", namespace: "lab", image: digest, store: su.Store{Client: &operationMaps{data: map[string]*core.ConfigMap{}}, Name: "desk-updates"}, wake: make(chan struct{}, 1), cache: &su.Cache{Source: su.Source{URL: srv.URL, Channel: "preview", Key: key, HTTP: srv.Client()}}}
	s.Desk.updates = u
	h := s.Handler()
	deskOK(t, u.cache.Check(ctx))
	r, e := u.store.Read(ctx)
	deskOK(t, e)
	r.Status.Plan = su.Plan{Namespace: "lab", Release: "desk", NamespaceUID: "ns", Revision: 2, Installed: su.Current, Identity: "original"}
	r.Status.Observed = time.Now()
	deskOK(t, u.store.Report(ctx, r))
	review := func() client.ConsoleApply {
		var result client.ConsoleUpdate
		deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "updates/review", client.ConsoleReview{Target: b.Version}, 200), &result))
		return client.ConsoleApply{ReviewId: result.ReviewId, IdempotencyKey: deskID()}
	}
	stale := review()
	r, e = u.store.Read(ctx)
	deskOK(t, e)
	r.Status.Plan.Identity = "changed"
	deskOK(t, u.store.Report(ctx, r))
	deskCall(t, h, "POST", "updates/apply", stale, 409)
	first, second := review(), review()
	got := deskCall(t, h, "POST", "updates/apply", first, 202)
	deskCall(t, h, "POST", "updates/apply", second, 409)
	if string(deskCall(t, h, "POST", "updates/apply", first, 202)) != string(got) {
		t.Fatal("non-idempotent retry")
	}
	r, e = u.store.Read(ctx)
	deskOK(t, e)
	r.Status.ID = r.Request.ID
	r.Status.Phase = "backup"
	deskOK(t, u.store.Report(ctx, r))
	done := make(chan struct{})
	go func() { defer close(done); s.followUpdate(ctx, u) }()
	defer func() { cancel(); <-done }()
	for deadline := time.Now().Add(4 * time.Second); time.Now().Before(deadline); {
		r, e = u.store.Read(ctx)
		deskOK(t, e)
		if r.Request.Backup != "" {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if !backupName.MatchString(r.Request.Backup) {
		t.Fatalf("missing verified archive %q", r.Request.Backup)
	}
	files, e := os.ReadDir(s.Desk.dir())
	deskOK(t, e)
	if len(files) != 1 {
		t.Fatal("duplicate backup")
	}
	deskCall(t, h, "POST", "backups", nil, 409)
	deskCall(t, h, "GET", "updates/operations/"+r.Request.ID, nil, 200)
	deskCall(t, h, "GET", "updates/operations/wrong", nil, 404)
}
