package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestLonghornReviewedTransferDeadline(t *testing.T) {
	t.Setenv("CLUSTERDESK_LONGHORN_MANAGER", "true")
	t.Setenv("CLUSTERDESK_LONGHORN_OPERATIONS", "maintenance")
	t.Setenv("CLUSTERDESK_LONGHORN_DESTRUCTIVE", "true")
	t.Setenv("CLUSTERDESK_STORAGE_CLUSTER_ADMIN", "true")
	for _, tc := range []struct {
		name, action string
		want         int
	}{
		{"download", "download", 200},
		{"upload", "upload", 202},
		{"caller cancellation", "download", 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			transferCalls := 0
			action := tc.action
			caller := t.Context()
			var cancel context.CancelFunc
			if tc.name == "caller cancellation" {
				caller, cancel = context.WithTimeout(caller, time.Minute)
				defer cancel()
			}
			up := evidenceTransport(func(r *http.Request) (*http.Response, error) {
				deadline, ok := r.Context().Deadline()
				left := time.Until(deadline)
				if !ok || left <= 0 {
					t.Errorf("missing deadline for %s", r.URL)
				}
				var reply string
				switch r.URL.Path {
				case longhornTestGroup:
					reply = `{"groupVersion":"longhorn.io/v1beta2","resources":[{"name":"backingimages","kind":"BackingImage","namespaced":true,"verbs":["get"]}]}`
				case longhornTestPath + "/backingimages/image":
					reply = `{"apiVersion":"longhorn.io/v1beta2","kind":"BackingImage","metadata":{"name":"image","namespace":"longhorn-system","uid":"uid","resourceVersion":"1"},"spec":{"sourceType":"upload","checksum":"abc"},"status":{"size":512}}`
				default:
					if !strings.HasPrefix(r.URL.Path, "/api/v1/namespaces/longhorn-system/services/http:longhorn-backend:9500/proxy/v1/backingimages/image") {
						t.Fatalf("unexpected transfer %s", r.URL)
					}
					transferCalls++
					if cancel != nil {
						parent, _ := caller.Deadline()
						if !deadline.Equal(parent) {
							t.Errorf("transfer ignored the caller deadline")
						}
						cancel()
						if r.Context().Err() != context.Canceled {
							t.Error("manager request outlived its caller")
						}
						return nil, context.Canceled
					}
					if left < 29*time.Minute || left > 30*time.Minute {
						t.Errorf("transfer has %s remaining", left)
					}
					if r.Body != nil {
						io.Copy(io.Discard, r.Body)
						r.Body.Close()
					}
					reply = "disk"
				}
				if strings.HasPrefix(r.URL.Path, longhornTestGroup) && left > 30*time.Second {
					t.Errorf("review has %s remaining", left)
				}
				return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(reply)), ContentLength: int64(len(reply))}, nil
			})
			s := Server{Mode: "local", Writes: true, Desk: lhTestDesk(t, t.TempDir()+"/desk.db"), Cluster: &kube.Connection{Base: "https://" + deskID() + ".invalid", Transport: up}}
			handler := s.Handler()
			in := client.LonghornIntent{Action: action, Name: "image", UID: "uid", Revision: "1"}
			if action == "upload" {
				in.Values = map[string]string{"bytes": "512"}
			}
			send := func(ctx context.Context, want int) *httptest.ResponseRecorder {
				t.Helper()
				b, err := json.Marshal(in)
				if err != nil {
					t.Fatal(err)
				}
				req := httptest.NewRequestWithContext(ctx, "POST", "http://localhost"+lhPath+"backingimages", bytes.NewReader(b))
				if action == "upload" && in.Confirm != nil {
					req = httptest.NewRequestWithContext(ctx, "POST", "http://localhost"+lhPath+"backingimages", bytes.NewReader(make([]byte, 512)))
					req.Header.Set("Content-Type", "application/octet-stream")
					req.Header.Set("X-ClusterDesk-Longhorn", string(b))
				}
				req.Header.Set("X-ClusterDesk-Request", "1")
				w := httptest.NewRecorder()
				handler.ServeHTTP(w, req)
				if w.Code != want {
					t.Fatalf("got %d, expected %d %s", w.Code, want, w.Body)
				}
				return w
			}
			var review client.StorageChangeResult
			if err := json.Unmarshal(send(t.Context(), 200).Body.Bytes(), &review); err != nil || review.Expires == nil || transferCalls != 0 {
				t.Fatal("invalid preview", review, err)
			}
			in.Confirm = &client.StorageConfirm{Name: in.Name, Token: review.Token, Expires: *review.Expires}
			in.Revision = "stale"
			send(t.Context(), 409)
			if transferCalls != 0 {
				t.Fatal("stale transfer reached the manager")
			}
			in.Revision = "1"
			send(caller, tc.want)
			if transferCalls != 1 {
				t.Fatalf("%d transfer calls", transferCalls)
			}
		})
	}
}

func TestLonghornTransferJournalDeadline(t *testing.T) {
	now := time.Now()
	for _, action := range []string{"download", "upload", "expand"} {
		task := lhTask{State: "Submitting", Action: action, At: now}
		if got := task.expire(now.Add(20 * time.Minute)); got != (action == "expand") {
			t.Errorf("%s expired at 20 minutes = %t", action, got)
		}
		if action != "expand" && (!task.expire(now.Add(31*time.Minute)) || task.State != "Unknown" || !task.Unconfirmed) {
			t.Errorf("missing interrupted transfer %s", action)
		}
	}
}
