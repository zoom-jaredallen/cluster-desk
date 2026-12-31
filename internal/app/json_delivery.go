package app

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"sync/atomic"
)

// A committed HTTP decision and a delivered body are independent. Do not
// retry the operation, change Activity or start another response on failure.
var jsonFailures deliveryObserver
var bodyFailures = deliveryObserver{raw: true}

type deliveryObserver struct {
	encode, write, canceled atomic.Uint64
	raw                     bool
}

func (o *deliveryObserver) send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		o.record(w.Header().Get("X-Request-ID"), status, err)
	}
}

// Only the transport can identify a canceled write. A closed socket without
// a cancellation cause remains a write failure. Never stringify the error.
func (o *deliveryObserver) record(id string, status int, err error) {
	var unsupported *json.UnsupportedTypeError
	var value *json.UnsupportedValueError
	var marshal *json.MarshalerError
	cause, counter := "write", &o.write
	switch {
	case errors.As(err, &marshal) || errors.As(err, &unsupported) || errors.As(err, &value):
		cause, counter = "encode", &o.encode
	case errors.Is(err, context.Canceled):
		cause, counter = "canceled", &o.canceled
	}
	// Count each failure once. Sample the first and powers of two per cause
	// to bound log volume during an outage, without a per-client registry.
	count := counter.Add(1)
	if count&(count-1) != 0 {
		return
	}
	var raw [16]byte
	if len(id) != 32 {
		id = "-"
	} else if _, err := hex.Decode(raw[:], []byte(id)); err != nil {
		id = "-"
	}
	event := "json_delivery"
	if o.raw {
		event = "body_delivery"
	}
	log.Printf("%s cause=%s status=%d count=%d requestId=%s", event, cause, status, count, id)
}

// writeBody finishes an already successful non-streaming response. Once
// Write has started, a new error response would append to the old body.
// Do not log payloads, URLs, filenames, upstream text or socket errors.
func (o *deliveryObserver) writeBody(w http.ResponseWriter, body []byte) {
	n, err := w.Write(body)
	if err == nil && n != len(body) {
		err = io.ErrShortWrite
	}
	if err != nil {
		o.record(w.Header().Get("X-Request-ID"), http.StatusOK, err)
	}
}
