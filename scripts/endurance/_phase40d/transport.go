// Private replay instrumentation only. Record numeric summaries for
// list, watch bootstrap and stream headers without paths or caller data.
package kube

import (
	"net/http"
	"net/http/httptrace"
	"os"
	"strconv"
	"sync/atomic"
	"time"
)

func TraceRead(c http.RoundTripper, r *http.Request, kind int) (*http.Response, error) {
	if !Replay.Load() {
		return c.RoundTrip(r)
	}
	var reused atomic.Bool
	tr := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { reused.Store(i.Reused) }}
	start := time.Now()
	resp, err := c.RoundTrip(r.WithContext(httptrace.WithClientTrace(r.Context(), tr)))
	var code, proto, unzipped, existing int
	if resp != nil {
		code = resp.StatusCode
		proto = resp.ProtoMajor
		if resp.Uncompressed {
			unzipped = 1
		}
	}
	if reused.Load() {
		existing = 1
	}
	var raw [128]byte
	b := append(raw[:0], "P40D"...)
	for _, n := range [...]int64{start.UnixMilli(), int64(kind), int64(code), int64(proto), int64(unzipped), int64(existing), time.Since(start).Microseconds()} {
		b = strconv.AppendInt(append(b, ' '), n, 10)
	}
	_, _ = os.Stderr.Write(append(b, '\n'))
	return resp, err
}

type WatchTrace struct {
	Base http.RoundTripper
	Kind int
}

func (w WatchTrace) RoundTrip(r *http.Request) (*http.Response, error) {
	base := w.Base
	if base == nil {
		base = http.DefaultTransport
	}
	return TraceRead(base, r, w.Kind)
}
