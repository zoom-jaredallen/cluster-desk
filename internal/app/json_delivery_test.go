package app

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

type deliveryWriter struct {
	header                  http.Header
	headers, writes, status int
	err                     error
}

func (w *deliveryWriter) Header() http.Header { return w.header }

func (w *deliveryWriter) WriteHeader(code int) { w.headers++; w.status = code }

func (w *deliveryWriter) Write(b []byte) (int, error) {
	w.writes++
	if w.err != nil {
		return 0, w.err
	}
	return len(b), nil
}

func TestJSONDelivery(t *testing.T) {
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	const id = "1234567890abcdef1234567890abcdef"
	for _, tc := range []struct {
		name, id, cause string
		payload         any
		err             error
		writes          int
	}{
		{"write", id, "write", "sensitive payload", errors.New("sensitive writer error"), 1},
		{"encode", "", "encode", make(chan string), nil, 0},
		{"cancel", "sensitive header", "canceled", "sensitive payload", context.Canceled, 1},
		{"success", id, "", "ok", nil, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs.Reset()
			w := &deliveryWriter{header: make(http.Header), err: tc.err}
			w.Header().Set("X-Request-ID", tc.id)
			recorder := &activityWriter{ResponseWriter: w}
			var observer deliveryObserver
			observer.send(recorder, 201, tc.payload)
			if got := observer.encode.Load() + observer.write.Load() + observer.canceled.Load(); got != 0 && tc.cause == "" || got != 1 && tc.cause != "" {
				t.Fatalf("delivery signal count %d", got)
			}
			if recorder.status != 201 || w.status != 201 || w.headers != 1 || w.writes != tc.writes || w.Header().Get("X-Request-ID") != tc.id {
				t.Fatal("changed decision, headers or write count")
			}
			if tc.cause == "" {
				if logs.Len() != 0 {
					t.Fatal("success logged")
				}
				return
			}
			text := logs.String()
			if strings.Count(text, "json_delivery") != 1 || !strings.Contains(text, "cause="+tc.cause) || strings.Contains(text, "sensitive") || strings.Contains(text, id) != (tc.id == id) {
				t.Fatal("missing, duplicate or unsafe delivery event")
			}
		})
	}
}

func TestDeliveryPreservesEnvelope(t *testing.T) {
	w := httptest.NewRecorder()
	fail(w, context.DeadlineExceeded)
	if w.Code != 504 || w.Body.String() != "{\"code\":504,\"message\":\"Cluster request timed out\",\"requestId\":\"\",\"retryable\":true}\n" {
		t.Fatal("unexpected error envelope")
	}
}

func TestFailedDeliveryPreservesMutation(t *testing.T) {
	s := &Server{Mode: "local", Writes: true, Activity: &Activity{}, Cluster: &kube.Connection{}}
	mux := &apiExecutor{ServeMux: http.NewServeMux(), server: s, reviews: newReviews(), allowedMethods: map[string][]string{}}
	calls := 0
	existingRoutes(mux, false)("POST /api/v1/test", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		calls++
		output(w, 201, "done")
		return nil
	})
	r := httptest.NewRequest("POST", "http://localhost/api/v1/test", nil)
	r.Header.Set("X-ClusterDesk-Request", "1")
	w := &deliveryWriter{header: make(http.Header), err: errors.New("writer failed")}
	before := jsonFailures.write.Load()
	s.requestHandler(mux).ServeHTTP(w, r)
	if calls != 1 || w.headers != 1 || w.writes != 1 || jsonFailures.write.Load() != before+1 || mux.generation.Load() != 1 {
		t.Fatal("duplicate or missing operation, signal, header, invalidation or response")
	}
	if len(s.Activity.items) != 1 {
		t.Fatal("expected exactly one Activity entry")
	}
	a := s.Activity.items[0]
	if a.Status != 201 || a.Action != "POST /api/v1/test" || a.RequestID == "" || a.RequestID != w.header.Get("X-Request-ID") {
		t.Fatal("delivery changed Activity decision")
	}
}

func TestJSONDeliverySampling(t *testing.T) {
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	var observer deliveryObserver
	for range 256 {
		observer.record(strings.Repeat("x", 32), 502, errors.New("sensitive"))
	}
	if observer.write.Load() != 256 || strings.Count(logs.String(), "json_delivery") != 9 || strings.Contains(logs.String(), "sensitive") || strings.Contains(logs.String(), "xxx") {
		t.Fatal("failure accounting or log sampling drift")
	}
}

type upgradeSink struct {
	*httptest.ResponseRecorder
	conn net.Conn
}

func (w upgradeSink) Hijack() (net.Conn, *bufio.ReadWriter, error) { return w.conn, nil, nil }

func TestNonJSONResponsesBypassDelivery(t *testing.T) {
	before := jsonFailures.write.Load() + jsonFailures.encode.Load() + jsonFailures.canceled.Load()
	recorder := httptest.NewRecorder()
	w := &activityWriter{ResponseWriter: recorder}
	data := []byte{0, 255, 1, 10}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := http.NewResponseController(w).Flush(); err != nil || !recorder.Flushed || !bytes.Equal(recorder.Body.Bytes(), data) {
		t.Fatal("binary stream or flush changed")
	}
	client, server := net.Pipe()
	defer client.Close()
	defer server.Close()
	upgraded := &activityWriter{ResponseWriter: upgradeSink{httptest.NewRecorder(), server}}
	conn, _, err := http.NewResponseController(upgraded).Hijack()
	if err != nil || conn != server || upgraded.status != 101 {
		t.Fatal("protocol upgrade changed")
	}
	if before != jsonFailures.write.Load()+jsonFailures.encode.Load()+jsonFailures.canceled.Load() {
		t.Fatal("non-JSON delivery reported")
	}
}

func TestFleetDeliveryNeverStartsASecondResponse(t *testing.T) {
	w := &deliveryWriter{header: make(http.Header), err: errors.New("sensitive disconnect")}
	before := jsonFailures.write.Load()
	if err := fleetOutput(t.Context(), w, []string{"fixture"}); err != nil {
		fail(w, err) // normal handler error path
	}
	if w.writes != 1 || jsonFailures.write.Load() != before+1 {
		t.Fatalf("writes=%d, failures=%d", w.writes, jsonFailures.write.Load()-before)
	}
}

type shortDelivery struct{ *deliveryWriter }

func (w shortDelivery) Write(b []byte) (int, error) {
	w.writes++
	return len(b) - 1, nil
}

func TestBodyDeliveryShortWriteAndCancellation(t *testing.T) {
	var logs bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(previous)
	observer := deliveryObserver{raw: true}
	w := &deliveryWriter{header: make(http.Header)}
	w.header.Set("X-Request-ID", "private")
	observer.writeBody(shortDelivery{w}, []byte("private"))
	w.err = context.Canceled
	observer.writeBody(w, []byte("private"))
	if w.writes != 2 || w.headers != 0 || observer.write.Load() != 1 || observer.canceled.Load() != 1 ||
		strings.Count(logs.String(), "body_delivery") != 2 || strings.Contains(logs.String(), "private") {
		t.Fatal("incorrect raw response handling")
	}
}
