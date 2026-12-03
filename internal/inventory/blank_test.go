package inventory

import (
	"encoding/json"
	"testing"
)

func TestBlankOriginAndRequestedMode(t *testing.T) {
	var d object
	if err := json.Unmarshal([]byte(`{"metadata":{"annotations":{"clusterdesk.local/format":"ISO"}},"spec":{"source":{"blank":{}},"storage":{"volumeMode":"Block"}},"status":{"phase":"WaitForFirstConsumer"}}`), &d); err != nil {
		t.Fatal(err)
	}
	got := projectDisks([]object{d})[0]
	if !got.Blank || got.Format != "" || got.Phase != "WaitForFirstConsumer" || got.VolumeMode != "Block" {
		t.Fatal(got)
	}
}
