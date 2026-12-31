package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestDNSRegistryFailures(t *testing.T) {
	t.Setenv("CLUSTERDESK_DNS", "")
	for _, method := range []string{"GET", "POST", "PUT"} {
		for _, code := range []int{403, 409, 429, 503} {
			t.Run(fmt.Sprintf("%s/%d", method, code), func(t *testing.T) {
				up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.Method != method {
						t.Errorf("method %q", r.Method)
					}
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(code)
					fmt.Fprintf(w, `{"apiVersion":"v1","kind":"Status","code":%d,"message":"private-upstream-body"}`, code)
				}))
				defer up.Close()
				c := kube.NewClients(up.URL, up.Client())
				invoke := func(ctx context.Context) error {
					if method == "GET" {
						_, err := readDNSRegistry(ctx, c)
						return err
					}
					d := dnsRegistry{cm: &core.ConfigMap{ObjectMeta: meta.ObjectMeta{Name: dnsRegistryName, Namespace: coreNS}, Data: map[string]string{}}}
					if method == "PUT" {
						d.cm.UID = "uid"
						d.cm.ResourceVersion = "1"
					}
					return d.save(ctx, c)
				}
				err := invoke(t.Context())
				var status *kube.Error
				if !errors.As(err, &status) || status.Code != code || strings.Contains(err.Error(), "private-upstream-body") {
					t.Errorf("incorrect status or unsafe message for %d", code)
				}
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				if !errors.Is(invoke(ctx), context.Canceled) {
					t.Error("cancellation lost")
				}
				expired, stop := context.WithTimeout(t.Context(), 0)
				defer stop()
				if !errors.Is(invoke(expired), context.DeadlineExceeded) {
					t.Error("deadline lost")
				}
			})
		}
	}
}
