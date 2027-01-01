package kube

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"path"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
	cdi "kubevirt.io/client-go/containerizeddataimporter/typed/core/v1beta1"
	upload "kubevirt.io/client-go/containerizeddataimporter/typed/upload/v1beta1"
	clone "kubevirt.io/client-go/kubevirt/typed/clone/v1beta1"
	core "kubevirt.io/client-go/kubevirt/typed/core/v1"
	sizing "kubevirt.io/client-go/kubevirt/typed/instancetype/v1beta1"
	pool "kubevirt.io/client-go/kubevirt/typed/pool/v1beta1"
	snapshot "kubevirt.io/client-go/kubevirt/typed/snapshot/v1beta1"
)

// Reuse the caller's transport (including local Unix sockets and cluster TLS).
// Never cache a client across callers or fall back to the pod's identity.
func sdk(base string, c *http.Client) (*rest.Config, *http.Client) {
	return sdkWithLimit(base, c, 16<<20)
}
func sdkWithLimit(base string, c *http.Client, limit int64) (*rest.Config, *http.Client) {
	client := *c
	next := client.Transport
	if next == nil {
		next = http.DefaultTransport
	}
	client.Transport = sdkTransport{next, limit}
	// Admission warnings can contain user data. Never send them to process logs.
	return &rest.Config{WarningHandlerWithContext: rest.NoWarnings{}, Host: base, QPS: -1, ContentConfig: rest.ContentConfig{ContentType: "application/json", AcceptContentTypes: "application/json"}}, &client
}

type sdkTransport struct {
	next  http.RoundTripper
	limit int64
}

func (t sdkTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	// KubeVirt action subresources can return an empty 202 and reject JSON-only Accept.
	if r.Method == http.MethodPut {
		switch path.Base(r.URL.Path) {
		case "start", "stop", "restart", "pause", "unpause", "migrate", "addvolume", "removevolume":
			r = r.Clone(r.Context())
			r.Header.Set("Accept", "*/*")
			r.Header.Set("Content-Type", "application/json")
		}
	}
	res, err := t.next.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	// Preserve the same bounded errors as the projection client. In particular
	// do not replay a mutation when an upstream status includes Retry-After.
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		defer res.Body.Close()
		return nil, responseError(res)
	}
	// Match client-go DoRaw for streamed GETs as well.
	if r.Method == http.MethodGet && res.StatusCode > http.StatusPartialContent {
		res.Body.Close()
		return nil, E(502, "Unexpected Kubernetes read status.")
	}
	res.Body = http.MaxBytesReader(nil, res.Body, t.limit)
	return res, nil
}

// SDKError unwraps transport errors so existing HTTP status handling still applies.
func SDKError(err error) error {
	var status *Error
	if errors.As(err, &status) {
		return status
	}
	return err
}

func Core(base string, c *http.Client) (*core.KubevirtV1Client, error) {
	return core.NewForConfigAndClient(sdk(base, c))
}
func InstanceTypes(base string, c *http.Client) (*sizing.InstancetypeV1beta1Client, error) {
	return sizing.NewForConfigAndClient(sdk(base, c))
}

func Pools(base string, c *http.Client) (*pool.PoolV1beta1Client, error) {
	return pool.NewForConfigAndClient(sdk(base, c))
}
func Snapshots(base string, c *http.Client) (*snapshot.SnapshotV1beta1Client, error) {
	return snapshot.NewForConfigAndClient(sdk(base, c))
}
func Clones(base string, c *http.Client) (*clone.CloneV1beta1Client, error) {
	return clone.NewForConfigAndClient(sdk(base, c))
}
func CDI(base string, c *http.Client) (*cdi.CdiV1beta1Client, error) {
	return cdi.NewForConfigAndClient(sdk(base, c))
}
func Upload(base string, c *http.Client) (*upload.UploadV1beta1Client, error) {
	return upload.NewForConfigAndClient(sdk(base, c))
}

// ReadVM retains unknown fields used by the disk and network patch guards.
func ReadVM(ctx context.Context, c *http.Client, base, ns, name string, out any) error {
	k, err := Core(base, c)
	if err != nil {
		return err
	}
	data, err := k.RESTClient().Get().Namespace(ns).Resource("virtualmachines").Name(name).DoRaw(ctx)
	if err != nil {
		return SDKError(err)
	}
	return json.Unmarshal(data, out)
}

func CheckInstance(ctx context.Context, c *http.Client, base, ns, name string) error {
	k, err := Core(base, c)
	if err != nil {
		return err
	}
	_, err = k.VirtualMachineInstances(ns).Get(ctx, name, metav1.GetOptions{})
	return SDKError(err)
}

func PatchVM(ctx context.Context, c *http.Client, base, ns, name string, kind types.PatchType, patch any) error {
	k, err := Core(base, c)
	if err != nil {
		return err
	}
	data, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	_, err = k.VirtualMachines(ns).Patch(ctx, name, kind, data, metav1.PatchOptions{})
	return SDKError(err)
}

// IsNotFound accepts native API errors and the transport's wrapped HTTP errors.
func IsNotFound(err error) bool {
	var status *Error
	if errors.As(err, &status) {
		return status.Code == http.StatusNotFound
	}
	return apierrors.IsNotFound(err)
}
