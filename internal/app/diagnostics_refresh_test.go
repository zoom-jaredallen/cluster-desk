package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

// Count actual upstream requests, including full reads forced by the server
// when the browser has not yet seen a change to the guest.
func TestVMOverviewEventCadence(t *testing.T) {
	var calls, events int
	var denyMetrics, warning bool
	vmStatus, instance, pod := "Running", "instance", "pod"
	var vmExtra, instanceExtra string
	transport := evidenceTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		status := 200
		var body string
		switch {
		case strings.HasSuffix(r.URL.Path, "/virtualmachines/guest"):
			body = fmt.Sprintf(`{"metadata":{"uid":"vm"},"status":{"printableStatus":%q%s}}`, vmStatus, vmExtra)
		case strings.HasSuffix(r.URL.Path, "/virtualmachineinstances/guest"):
			body = fmt.Sprintf(`{"metadata":{"uid":%q,"ownerReferences":[{"uid":"vm","controller":true,"kind":"VirtualMachine","apiVersion":"kubevirt.io/v1"}]},"status":{"phase":"Running","nodeName":"edge"%s}}`, instance, instanceExtra)
		case strings.HasSuffix(r.URL.Path, "/pods"):
			body = fmt.Sprintf(`{"items":[{"metadata":{"uid":%q,"name":"launcher","ownerReferences":[{"uid":%q,"controller":true,"kind":"VirtualMachineInstance","apiVersion":"kubevirt.io/v1"}]},"status":{"phase":"Running"}}]}`, pod, instance)
		case strings.HasSuffix(r.URL.Path, "/pods/launcher"):
			body = fmt.Sprintf(`{"containers":[{"usage":{"cpu":"%dm","memory":"1Mi"}}]}`, calls)
			if denyMetrics {
				status = 403
				body = "{}"
			}
		case strings.HasSuffix(r.URL.Path, "/events"):
			events++
			body = `{"items":[]}`
			if warning && r.URL.Query().Get("fieldSelector") == "involvedObject.uid=vm" {
				body = `{"items":[{"involvedObject":{"uid":"vm"},"type":"Warning","message":"Check guest"}]}`
			}
		default:
			t.Fatalf("unexpected read %s", r.URL)
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	h := (&Server{Mode: "cluster", Cluster: &kube.Connection{Base: "https://cluster.test", Transport: transport}}).Handler()
	read := func(rev string, wantEvents int) client.VMDiagnostics {
		t.Helper()
		before := events
		r := httptest.NewRequest("GET", "/api/v1/namespaces/lab/vms/guest/diagnostics?uid=vm&eventRevision="+rev, nil)
		r.Header.Set("Authorization", "Bearer reader")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var d client.VMDiagnostics
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &d) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		deferred := d.EventsDeferred != nil && *d.EventsDeferred
		if events-before != wantEvents || deferred != (wantEvents == 0) || deferred && d.EventRevision != rev {
			t.Fatalf("events=%d, expected %d, deferred=%t, report=%+v", events-before, wantEvents, deferred, d)
		}
		return d
	}
	first := read("", 3)
	rev := first.EventRevision
	if rev == "" || calls != 7 {
		t.Fatalf("initial read: %d, %+v", calls, first)
	}
	for range 3 {
		d := read(rev, 0)
		if *d.Launchers[0].CPUCores == *first.Launchers[0].CPUCores {
			t.Fatal("metrics were reused")
		}
	}
	read("", 3)
	if calls-7 != 19 {
		t.Fatalf("four overview ticks used %d reads", calls-7)
	}
	instance = "replaced"
	read(rev, 3)
	instance = "instance"
	pod = "replaced"
	read(rev, 3)
	pod = "pod"
	vmStatus = "Starting"
	read(rev, 3)
	vmStatus = "Running"
	for _, change := range []string{`,"migrationState":{"migrationUID":"moving"}`, `,"conditions":[{"type":"Ready","status":"False"}]`} {
		instanceExtra = change
		if read(rev, 3).EventRevision != "" {
			t.Fatal("unstable guest eligible for deferral")
		}
	}
	instanceExtra = ""
	vmExtra = `,"startFailure":{"lastFailedVMIUID":"failed"}`
	read(rev, 4)
	vmExtra = ""
	denyMetrics = true
	if denied := read(rev, 3); denied.EventRevision != "" || len(denied.Warnings) == 0 {
		t.Fatal("metrics denial not shown")
	}
	denyMetrics = false
	warning = true
	if d := read("", 3); d.EventRevision != "" || len(d.Events) != 1 {
		t.Fatal("warning was deferred")
	}
}
