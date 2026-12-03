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
func TestDiskClaimProjection(t *testing.T) {
	var d, p object
	json.Unmarshal([]byte(`{"metadata":{"name":"disk","namespace":"lab","uid":"123"},"spec":{"source":{"registry":{"url":"private"}}},"status":{"progress":"41.5%"}}`), &d)
	json.Unmarshal([]byte(`{"metadata":{"name":"disk","namespace":"lab","ownerReferences":[{"uid":"123","kind":"DataVolume","controller":true}]},"spec":{"resources":{"requests":{"storage":"12Gi"}}}}`), &p)
	disks := projectDisks([]object{d})
	attachClaims(disks, []object{p})
	if disks[0].ImageSource != "Registry image" || disks[0].TransferProgress != "41.5%" || disks[0].ClaimRequest != "12Gi" {
		t.Fatal(disks)
	}
	p.Metadata.OwnerReferences[0].UID = "other"
	d.Status.Progress = "private"
	disks = projectDisks([]object{d})
	attachClaims(disks, []object{p})
	if disks[0].TransferProgress != "" || disks[0].ClaimRequest != "" {
		t.Fatal(disks)
	}
}
