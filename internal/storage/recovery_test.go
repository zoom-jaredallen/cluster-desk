package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiscardOnlyReviewedIncompleteUpload(t *testing.T) {
	for _, tc := range []struct {
		uid, phase string
		ok         bool
	}{{"current", "Failed", true}, {"current", "Succeeded", false}, {"old", "UploadReady", false}, {"current", "UploadScheduled", false}} {
		deleted := false
		api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		}))
		err := Discard(context.Background(), api.Client(), api.URL, "lab", "disk", tc.uid)
		api.Close()
		if (err == nil) != tc.ok || deleted != tc.ok {
			t.Fatal(tc, err)
		}
	}
}
