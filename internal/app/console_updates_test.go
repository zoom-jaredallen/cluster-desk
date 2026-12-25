package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	su "clusterdesk.local/clusterdesk/internal/selfupdate"
	"clusterdesk.local/clusterdesk/internal/state"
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
	// Losing a submission receipt invalidates even a recent review.
	blind := review()
	task := lhTask{Scope: "private", ID: "other-operator", State: "Submitting", At: time.Now().Add(-time.Hour)}
	if !task.expire(time.Now()) {
		t.Fatal("fixture did not expire")
	}
	save := func() { deskOK(t, s.Desk.db.Update(func(tx state.Tx) error { return storeLHTask(tx, task) })) }
	save()
	deskCall(t, h, "POST", "updates/apply", blind, 409)
	var warning client.ConsoleUpdate
	deskOK(t, json.Unmarshal(deskCall(t, h, "POST", "updates/review", client.ConsoleReview{Target: b.Version}, 200), &warning))
	if !strings.Contains(warning.Reason, "Longhorn") || strings.Contains(warning.Reason, task.ID) || strings.Contains(warning.Reason, task.Scope) {
		t.Fatal("missing or unscoped disclosure")
	}
	// A replacement with the same count still needs another review.
	task.At = task.At.Add(time.Second)
	save()
	deskCall(t, h, "POST", "updates/apply", client.ConsoleApply{ReviewId: warning.ReviewId, IdempotencyKey: deskID()}, 409)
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

// Simulate an admission outage after the console has sealed its backup.
type withheldAcknowledgement struct {
	*operationMaps
	attempts chan string
}

func (m *withheldAcknowledgement) Update(ctx context.Context, cm *core.ConfigMap, opts meta.UpdateOptions) (*core.ConfigMap, error) {
	var req su.Request
	if cm.Name == "desk-updates-request" && json.Unmarshal([]byte(cm.Data["record"]), &req) == nil && req.Backup != "" {
		select {
		case m.attempts <- req.Backup:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return nil, errors.New("acknowledgement withheld")
	}
	return m.operationMaps.Update(ctx, cm, opts)
}

func TestConsoleUpdateBackupAcknowledgementRetry(t *testing.T) {
	s := deskFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	maps := &withheldAcknowledgement{operationMaps: &operationMaps{data: map[string]*core.ConfigMap{}}, attempts: make(chan string)}
	u := &consoleUpdates{store: su.Store{Client: maps, Name: "desk-updates"}, wake: make(chan struct{}, 1)}
	s.Desk.updates = u
	rec, err := u.store.Read(ctx)
	deskOK(t, err)
	rec.Request = su.Request{ID: "trial", Plan: su.Plan{Installed: su.Current}, Expires: time.Now().Add(5 * time.Minute)}
	rec.Status = su.Status{ID: "trial", Plan: rec.Request.Plan, Phase: "backup"}
	deskOK(t, u.store.Submit(ctx, rec))
	deskOK(t, u.store.Report(ctx, rec))
	done := make(chan struct{})
	go func() { defer close(done); s.followUpdate(ctx, u) }()
	defer func() { cancel(); <-done }()
	var first string
	for i := 0; i < 3; i++ {
		if i > 0 {
			u.wake <- struct{}{}
		}
		select {
		case name := <-maps.attempts:
			if !backupName.MatchString(name) || i > 0 && first != name {
				t.Fatal("retry produced a different backup")
			}
			first = name
		case <-time.After(4 * time.Second):
			t.Fatal("missing acknowledgement retry")
		}
	}
	files, err := s.Desk.files()
	deskOK(t, err)
	if len(files) != 1 {
		t.Fatalf("got %d archives for one operation", len(files))
	}

	// If the stored bytes change during the outage the worker must not
	// receive a success acknowledgement, even with an unchanged filename.
	path := s.Desk.dir() + "/" + first
	deskOK(t, os.WriteFile(path, make([]byte, files[0].Bytes), 0600))
	u.wake <- struct{}{}
	select {
	case name := <-maps.attempts:
		if name != "failed" {
			t.Fatal("acknowledged a corrupted backup")
		}
	case <-time.After(4 * time.Second):
		t.Fatal("missing backup failure")
	}
}

func TestLonghornUpgradeBarrier(t *testing.T) {
	s := deskFixture(t)
	task := lhTask{Scope: "scope", ID: "a", State: "Pending", At: time.Now().Add(-25 * time.Hour)}
	save := func() { deskOK(t, s.Desk.db.Update(func(tx state.Tx) error { return storeLHTask(tx, task) })) }
	save()
	if _, err := s.upgradeBackup(su.Request{}); err == nil {
		t.Fatal("active operation skipped")
	}
	if !task.expire(time.Now()) {
		t.Fatal("fixture did not expire")
	}
	save()
	if _, err := s.upgradeBackup(su.Request{}); err != nil {
		t.Fatal("acknowledged stale observation blocked backup", err)
	}
	for _, reason := range []string{lhInterrupted, lhMissingAck, "new receipt text"} {
		task.Unconfirmed = reason == "new receipt text"
		task.Reason = reason
		save()
		if _, err := s.upgradeBackup(su.Request{Binding: "old approval"}); err == nil {
			t.Fatal("unreviewed submission accepted")
		}
	}
}
