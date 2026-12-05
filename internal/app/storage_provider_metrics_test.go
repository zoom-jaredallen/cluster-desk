package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
)

func longhornMetricsKubernetes(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case longhornTestGroup:
			longhornTestDiscovery(w)
		case longhornTestPath + "/volumes/pvc-1":
			fmt.Fprint(w, longhornTestVolume)
		case "/api/v1/namespaces/lab/persistentvolumeclaims/data":
			fmt.Fprint(w, longhornTestPVC)
		case "/api/v1/persistentvolumes/pv-1":
			fmt.Fprint(w, longhornTestPV)
		default:
			t.Errorf("unexpected Kubernetes request %s", r.URL)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestLonghornMetricsUseBoundedQueriesAndPreserveObservedZero(t *testing.T) {
	up := longhornMetricsKubernetes(t)
	var requests atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.Method != http.MethodPost || r.URL.Path != "/prom/api/v1/query_range" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected Prometheus request: %s %s", r.Method, r.URL)
		}
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		query := r.Form.Get("query")
		match := false
		for _, metric := range longhornMetricQueries {
			if query == "max by (node) ("+metric.metric+`{volume="pvc-1",pvc="data",pvc_namespace="lab"})` {
				match = true
			}
		}
		start, _ := strconv.ParseInt(r.Form.Get("start"), 10, 64)
		end, _ := strconv.ParseInt(r.Form.Get("end"), 10, 64)
		if !match || end-start != int64((6*time.Hour).Seconds()) || r.Form.Get("step") != "60" {
			t.Errorf("unexpected fixed range query: %v", r.Form)
		}
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(query, "write_iops") {
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
			return
		}
		fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"node":"node-a","private":"fixture-private"},"values":[[%d,"0"],[%d,"NaN"],[%d,"500"]]}]}}`, start, start+60, start+120)
	}))
	defer source.Close()
	t.Setenv("CLUSTERDESK_STORAGE_PROMETHEUS", source.URL+"/prom")
	path := longhornTestAPI + "/pvc-1/metrics?namespace=lab&uid=volume-1&window=6h"
	got := longhornTestRequest(up, "managed", "administrator", true, path)
	var report client.LonghornMetrics
	if err := json.Unmarshal(got.Body.Bytes(), &report); err != nil {
		t.Fatal(err)
	}
	if got.Code != 200 || report.State != "available" || requests.Load() != 6 || len(report.Series) != 5 || strings.Contains(got.Body.String(), "fixture-private") {
		t.Fatalf("unexpected history: %d %s", got.Code, got.Body)
	}
	for _, series := range report.Series {
		if series.Node != "node-a" || len(series.Samples) != 2 || series.Samples[0].Value != 0 || series.Samples[1].Value != 500 {
			t.Fatalf("unexpected projected samples: %+v", series)
		}
	}
}

func TestLonghornMetricsValidatesRequestBeforeQuerying(t *testing.T) {
	up := longhornMetricsKubernetes(t)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("request reached Prometheus: %s", r.URL)
		w.WriteHeader(500)
	}))
	defer source.Close()
	t.Setenv("CLUSTERDESK_STORAGE_PROMETHEUS", source.URL)
	base := longhornTestAPI + "/pvc-1/metrics?"
	for _, tt := range []struct {
		query string
		code  int
	}{
		{"uid=other", 409},
		{"uid=volume-1&query=up", 400},
		{"uid=volume-1&window=48h", 400},
		{"uid=volume-1&namespace=another", 404},
		{"uid=volume-1&uid=other", 400},
	} {
		got := longhornTestRequest(up, "local", "", false, base+tt.query)
		if got.Code != tt.code {
			t.Fatalf("%s: got %d %s", tt.query, got.Code, got.Body)
		}
	}
}

func TestLonghornMetricsRejectsRedirectsAndOversizedResponses(t *testing.T) {
	up := longhornMetricsKubernetes(t)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("followed redirect to %s", r.URL)
		w.WriteHeader(500)
	}))
	defer sink.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		if strings.Contains(r.Form.Get("query"), "latency") {
			http.Redirect(w, r, sink.URL, http.StatusTemporaryRedirect)
			return
		}
		fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[]}}`)
		fmt.Fprint(w, strings.Repeat(" ", longhornMetricsBytes+1))
	}))
	defer source.Close()
	t.Setenv("CLUSTERDESK_STORAGE_PROMETHEUS", source.URL)
	got := longhornTestRequest(up, "local", "", false, longhornTestAPI+"/pvc-1/metrics?uid=volume-1")
	if got.Code != 200 || !strings.Contains(got.Body.String(), `"state":"unavailable"`) {
		t.Fatalf("unexpected error projection: %d %s", got.Code, got.Body)
	}
}
