package inventory

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type inventoryTransport func(*http.Request) (*http.Response, error)

func (f inventoryTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestInventoryMetricsBudget(t *testing.T) {
	for _, mode := range []string{"stall", "malformed", "missing", "outage", "unauthorized", "caller"} {
		t.Run(mode, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				client := &http.Client{Transport: inventoryTransport(func(r *http.Request) (*http.Response, error) {
					code, body := 200, `{"items":[]}`
					switch r.URL.Path {
					case "/api/v1/nodes":
						body = `{"items":[{"metadata":{"name":"pi"}}]}`
						if mode == "unauthorized" {
							code = 401
						}
					case "/apis/metrics.k8s.io/v1beta1/nodes":
						switch mode {
						case "caller":
							cancel()
							fallthrough
						case "stall", "unauthorized":
							<-r.Context().Done()
							return nil, r.Context().Err()
						case "malformed":
							body = "{"
						case "missing":
							body = "{}"
						case "outage":
							code = 502
						default:
							body = `{"items":[{"metadata":{"name":"pi"},"usage":{"cpu":"1"}}]}`
						}
					}
					return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}
				start := time.Now()
				got, err := Read(ctx, client, "https://test.invalid", "")
				t.Logf("elapsed %s, error %v", time.Since(start), err)
				switch mode {
				case "caller":
					if !errors.Is(err, context.Canceled) {
						t.Fatal(err)
					}
				case "unauthorized":
					var status *APIError
					if !errors.As(err, &status) || status.StatusCode != 401 || time.Since(start) > time.Second {
						t.Fatal("credential rejection lost or delayed")
					}
				default:
					if err != nil || len(got.Nodes) != 1 || len(got.WarningDetails) != 1 || got.WarningDetails[0].Cause != "unavailable" || time.Since(start) > 2*time.Second {
						t.Fatal("partial inventory unavailable")
					}
					mode = "recovered"
					got, err = Read(ctx, client, "https://test.invalid", "")
					if err != nil || len(got.Warnings) != 0 || len(got.Nodes) != 1 || got.Nodes[0].CPUUsedCores == nil {
						t.Fatal("refresh did not recover")
					}
				}
			})
		})
	}
}
