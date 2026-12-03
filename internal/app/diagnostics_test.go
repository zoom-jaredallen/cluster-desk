package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/kube"
)

func TestVMDiagnosticsScopeAndEvidence(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer reader" {
			w.WriteHeader(403)
			return
		}
		switch r.URL.Path {
		case "/apis/kubevirt.io/v1/namespaces/lab/virtualmachines/guest":
			fmt.Fprint(w, `{"metadata":{"uid":"vm","annotations":{"private":"omit-me"}},"status":{"printableStatus":"Starting","startFailure":{"consecutiveFailCount":2,"lastFailedVMIUID":"old","retryAfterTimestamp":"2026-01-01T10:01:00Z"}}}`)
		case "/apis/kubevirt.io/v1/namespaces/lab/virtualmachineinstances/guest":
			fmt.Fprint(w, `{"metadata":{"uid":"instance","ownerReferences":[{"uid":"vm","controller":true,"kind":"VirtualMachine","apiVersion":"kubevirt.io/v1"}]},"status":{"nodeName":"edge","guestOSInfo":{"prettyName":"Debian"},"interfaces":[{"ipAddress":"10.1.2.3","ipAddresses":["10.1.2.3","::1"]}],"conditions":[{"type":"Synchronized","status":"False","reason":"SyncFailed","message":"Could not set register"}]}}`)
		case "/api/v1/namespaces/lab/pods":
			if r.URL.Query().Get("labelSelector") != "kubevirt.io/created-by=instance" {
				t.Error("missing launcher selector")
			}
			fmt.Fprint(w, `{"items":[{"metadata":{"name":"launcher","uid":"pod","ownerReferences":[{"uid":"instance","controller":true,"kind":"VirtualMachineInstance","apiVersion":"kubevirt.io/v1"}]}},{"metadata":{"name":"omit-me","uid":"foreign"}}]}`)
		case "/apis/metrics.k8s.io/v1beta1/namespaces/lab/pods/launcher":
			fmt.Fprint(w, `{"containers":[{"usage":{"cpu":"150m","memory":"64Mi"}},{"usage":{"cpu":"50m","memory":"1Mi"}}]}`)
		case "/api/v1/namespaces/lab/events":
			switch r.URL.Query().Get("fieldSelector") {
			case "involvedObject.uid=old":
				fmt.Fprint(w, `{"items":[{"involvedObject":{"uid":"old"},"reason":"Stopped","lastTimestamp":"2026-01-01T10:00:00Z","message":"Previous attempt"},{"involvedObject":{"uid":"other"},"message":"omit-me"}]}`)
			case "involvedObject.uid=pod":
				fmt.Fprint(w, `{"items":[{"involvedObject":{"uid":"pod"},"reason":"FailedScheduling","type":"Warning","series":{"count":4,"lastObservedTime":"2026-01-01T10:02:00Z"},"message":"No eligible nodes"}]}`)
			case "involvedObject.uid=vm", "involvedObject.uid=instance":
				fmt.Fprint(w, `{"items":[]}`)
			default:
				t.Error("unexpected event scope")
				w.WriteHeader(403)
			}
		default:
			t.Error(r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	h := (&Server{Mode: "cluster", Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}).Handler()
	for _, tc := range []struct {
		uid, token string
		code       int
	}{{"vm", "reader", 200}, {"wrong", "reader", 409}, {"", "reader", 400}, {"vm", "other", 403}} {
		r := httptest.NewRequest("GET", "/api/v1/namespaces/lab/vms/guest/diagnostics?uid="+tc.uid, nil)
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Errorf("got %d want %d: %s", w.Code, tc.code, w.Body.String())
			continue
		}
		if tc.code != 200 {
			continue
		}
		if strings.Contains(w.Body.String(), "omit-me") {
			t.Fatal("unrelated data returned")
		}
		var report struct {
			Failures   int
			GuestOS    string
			Addresses  []string
			Conditions []struct{ Reason string }
			Events     []struct {
				Reason string
				Count  int
			}
			Launchers []struct{ CPUCores, MemoryMiB float64 }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		if report.Failures != 2 || report.GuestOS != "Debian" || len(report.Addresses) != 2 || len(report.Conditions) != 1 || report.Conditions[0].Reason != "SyncFailed" || len(report.Events) != 2 || report.Events[0].Reason != "FailedScheduling" || report.Events[0].Count != 4 || len(report.Launchers) != 1 || report.Launchers[0].CPUCores != 0.2 || report.Launchers[0].MemoryMiB != 65 {
			t.Fatal(w.Body.String())
		}
	}
}

func TestDiagnosticsPartialVisibility(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/virtualmachines/guest"):
			fmt.Fprint(w, `{"metadata":{"uid":"vm"},"status":{"printableStatus":"Stopped"}}`)
		case strings.HasSuffix(r.URL.Path, "/virtualmachineinstances/guest"):
			fmt.Fprint(w, `{"metadata":{"uid":"other","ownerReferences":[{"apiVersion":"kubevirt.io/v1","controller":true,"kind":"VirtualMachine","uid":"replacement"}]},"status":{"nodeName":"foreign"}}`)
		case strings.HasSuffix(r.URL.Path, "/events"):
			w.WriteHeader(403)
		default:
			t.Errorf("unexpected read %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	h := (&Server{Mode: "cluster", Cluster: &kube.Connection{Base: upstream.URL, Transport: upstream.Client().Transport}}).Handler()
	r := httptest.NewRequest("GET", "/api/v1/namespaces/lab/vms/guest/diagnostics?uid=vm", nil)
	r.Header.Set("Authorization", "Bearer reader")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "Events: access denied") || !strings.Contains(body, "Stopped") || strings.Contains(body, "foreign") {
		t.Fatal(body)
	}
}
