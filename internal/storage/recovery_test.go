package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDiscardOnlyReviewedIncompleteUpload(t *testing.T) {
	for _, tc := range []struct {
		uid, phase string
		ok         bool
	}{{"current", "Failed", true}, {"current", "Succeeded", false}, {"old", "UploadReady", false}, {"current", "UploadScheduled", false}} {
		deleted := false
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == "GET" {
				fmt.Fprintf(w, `{"metadata":{"uid":"current","resourceVersion":"9","annotations":{"clusterdesk.local/format":"ISO"}},"spec":{"source":{"upload":{}}},"status":{"phase":%q}}`, tc.phase)
				return
			}
			var options object
			if err := json.NewDecoder(r.Body).Decode(&options); err != nil {
				t.Error(err)
			}
			pre := group(options, "preconditions")
			if r.Method != "DELETE" || pre["uid"] != "current" || pre["resourceVersion"] != "9" {
				t.Error(options)
			}
			deleted = true
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","status":"Success"}`)
		}))
		err := Discard(context.Background(), api.Client(), api.URL, "lab", "disk", tc.uid)
		api.Close()
		if (err == nil) != tc.ok || deleted != tc.ok {
			t.Fatal(tc, err)
		}
	}
}

func TestDiscardPropagatesConcurrentChange(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/apis/cdi.kubevirt.io/v1beta1/namespaces/lab/datavolumes/disk" {
			t.Errorf("unexpected path %s", r.URL)
		}
		switch r.Method {
		case "GET":
			fmt.Fprint(w, `{"apiVersion":"cdi.kubevirt.io/v1beta1","kind":"DataVolume","metadata":{"uid":"current","resourceVersion":"9","annotations":{"clusterdesk.local/format":"ISO"}},"spec":{"source":{"upload":{}}},"status":{"phase":"Failed"}}`)
		case "DELETE":
			w.WriteHeader(http.StatusConflict)
			fmt.Fprint(w, `{"apiVersion":"v1","kind":"Status","status":"Failure","reason":"Conflict","message":"resource version changed","code":409}`)
		default:
			t.Errorf("unexpected method %s", r.Method)
		}
	}))
	defer api.Close()
	if err := Discard(context.Background(), api.Client(), api.URL, "lab", "disk", "current"); !hasCode(err, 409) {
		t.Fatalf("expected a conflict, got %v", err)
	}
}

func TestUnknownVolumeSourceCannotBeDiscarded(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method != "GET" {
			t.Errorf("unexpected %s", r.Method)
		}
		fmt.Fprint(w, `{"apiVersion":"cdi.kubevirt.io/v1beta1","kind":"DataVolume","metadata":{"uid":"current","resourceVersion":"9","annotations":{"clusterdesk.local/format":"ISO"}},"spec":{"source":{"futureSource":{}}},"status":{"phase":"Failed","conditions":[{"status":"False","message":"insufficient space at private-source"}]}}`)
	}))
	defer api.Close()
	state, err := State(context.Background(), api.Client(), api.URL, "lab", "disk")
	if err != nil || state.UID != "current" || state.CanDiscard || !strings.Contains(state.Guidance, "scratch space") || strings.Contains(state.Guidance, "private-source") {
		t.Fatalf("unexpected state %+v, %v", state, err)
	}
	if err := Discard(context.Background(), api.Client(), api.URL, "lab", "disk", "current"); !hasCode(err, 409) {
		t.Fatalf("expected refusal, got %v", err)
	}
}
