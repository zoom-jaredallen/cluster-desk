package kube

import (
	snapshot "github.com/kubernetes-csi/external-snapshotter/client/v8/clientset/versioned/typed/volumesnapshot/v1"
	storage "k8s.io/client-go/kubernetes/typed/storage/v1"
	"net/http"
)

// Storage and CSISnapshots reuse the caller's transport and response limit.
func Storage(base string, c *http.Client) (*storage.StorageV1Client, error) {
	return storage.NewForConfigAndClient(sdkWithLimit(base, c, 8<<20))
}

func CSISnapshots(base string, c *http.Client) (*snapshot.SnapshotV1Client, error) {
	return snapshot.NewForConfigAndClient(sdkWithLimit(base, c, 8<<20))
}
