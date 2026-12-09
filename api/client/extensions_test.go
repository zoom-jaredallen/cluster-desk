package client_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
)

func extensionAPI(t *testing.T, handler http.HandlerFunc) *client.Client {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	c, err := client.New(srv.URL, "test-subject", srv.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestExtensionClientReadsAndReviews(t *testing.T) {
	in := client.ExtensionRequest{Action: "review", Revision: "rev", Manifest: "{\n  \"name\": \"backups\"\n}\n", Signature: "signed="}
	api := extensionAPI(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-subject" || r.Header.Get("Accept") != "application/json" {
			t.Error("missing caller or JSON accept header")
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/capabilities":
			io.WriteString(w, `{"modules":["backups"]}`)
		case "GET /api/v1/extensions":
			io.WriteString(w, `{"revision":"rev","signer":"fingerprint","canReview":true,"items":[{"name":"backups","version":"2.0.0","verified":true,"enabled":true}]}`)
		case "POST /api/v1/extensions/review":
			if r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-ClusterDesk-Request") != "1" {
				t.Error("missing JSON or request guard header")
			}
			var submitted client.ExtensionRequest
			if err := json.NewDecoder(r.Body).Decode(&submitted); err != nil || submitted != in {
				t.Error("review did not preserve signed text and revision")
			}
			io.WriteString(w, `{"action":"review","revision":"next","candidate":{"name":"backups"},"configMap":"config","values":"values"}`)
		default:
			t.Errorf("unexpected endpoint %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	ctx := context.Background()
	capabilities, err := api.Capabilities(ctx)
	if err != nil || len(capabilities.Modules) != 1 || capabilities.Modules[0] != "backups" {
		t.Fatalf("capabilities=%+v err=%v", capabilities, err)
	}
	extensions, err := api.Extensions(ctx)
	if err != nil || extensions.Revision != "rev" || !extensions.CanReview || len(extensions.Items) != 1 || !extensions.Items[0].Verified {
		t.Fatalf("extensions=%+v err=%v", extensions, err)
	}
	review, err := api.ReviewExtension(ctx, in)
	if err != nil || review.Revision != "next" || review.ConfigMap != "config" || review.Values != "values" || review.Candidate == nil || review.Candidate.Name != "backups" {
		t.Fatalf("review=%+v err=%v", review, err)
	}
}

func TestExtensionReviewSafeErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"stale", http.StatusConflict, "private request contents"},
		{"oversized", http.StatusOK, strings.Repeat("s", client.MaxResponseBytes+1)},
		{"malformed", http.StatusOK, "private invalid JSON"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := extensionAPI(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			})
			_, err := api.ReviewExtension(context.Background(), client.ExtensionRequest{Action: "remove", Revision: "rev", Name: "backups"})
			if err == nil || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "test-subject") {
				t.Fatalf("unsafe or missing error: %v", err)
			}
			if tc.status == http.StatusConflict {
				var status *client.HTTPError
				if !errors.As(err, &status) || status.Status != tc.status {
					t.Fatalf("lost review status: %v", err)
				}
			}
		})
	}
}

func TestExtensionReviewCancellation(t *testing.T) {
	started, canceled := make(chan struct{}), make(chan struct{})
	api := extensionAPI(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		<-r.Context().Done()
		close(canceled)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := make(chan error, 1)
	go func() {
		_, err := api.ReviewExtension(ctx, client.ExtensionRequest{Action: "remove", Revision: "rev", Name: "backups"})
		result <- err
	}()
	select {
	case <-started:
		cancel()
	case <-ctx.Done():
		t.Fatal("review did not reach the server")
	}
	if err := <-result; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got %v", err)
	}
	select {
	case <-canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("cancellation did not reach the server")
	}
}

func TestExtensionReviewRejectsInvalidManifestUTF8(t *testing.T) {
	api := extensionAPI(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("invalid signed text reached the server")
		io.WriteString(w, `{"action":"review"}`)
	})
	_, err := api.ReviewExtension(context.Background(), client.ExtensionRequest{Action: "review", Revision: "rev", Manifest: string([]byte{0xff}), Signature: "signed="})
	if err == nil {
		t.Fatal("expected invalid signed text to be rejected")
	}
}

type cancelOnEOF struct{ cancel context.CancelFunc }

func (c cancelOnEOF) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		r.Body.Close()
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(c)}, nil
}

func (c cancelOnEOF) Read([]byte) (int, error) {
	c.cancel()
	return 0, io.EOF
}

// A canceled handler can finish with an empty 200 before the transport
// observes cancellation. A clean EOF must still preserve the caller's error.
func TestExtensionReviewCancellationAtEOF(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	api, err := client.New("https://example.invalid", "", cancelOnEOF{cancel})
	if err != nil {
		t.Fatal(err)
	}
	_, err = api.ReviewExtension(ctx, client.ExtensionRequest{Action: "remove", Revision: "rev", Name: "backups"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation at EOF, got %v", err)
	}
}
