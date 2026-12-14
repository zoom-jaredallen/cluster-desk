package kube

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"

	acme "github.com/cert-manager/cert-manager/pkg/client/clientset/versioned/typed/acme/v1"
	cm "github.com/cert-manager/cert-manager/pkg/client/clientset/versioned/typed/certmanager/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/dynamic"
	apps "k8s.io/client-go/kubernetes/typed/apps/v1"
	auth "k8s.io/client-go/kubernetes/typed/authorization/v1"
	batch "k8s.io/client-go/kubernetes/typed/batch/v1"
	core "k8s.io/client-go/kubernetes/typed/core/v1"
	slicesapi "k8s.io/client-go/kubernetes/typed/discovery/v1"
	networking "k8s.io/client-go/kubernetes/typed/networking/v1"
	"k8s.io/client-go/metadata"
	"k8s.io/client-go/rest"
)

// Clients belongs to one caller. The underlying transport pools connections.
// Construct only the API groups used by this request.
type Clients struct {
	Metadata      func() (metadata.Interface, error)
	certManager   func() (*cm.CertmanagerV1Client, error)
	acme          func() (*acme.AcmeV1Client, error)
	endpoints     func() (*slicesapi.DiscoveryV1Client, error)
	networking    func() (*networking.NetworkingV1Client, error)
	core          func() (*core.CoreV1Client, error)
	apps          func() (*apps.AppsV1Client, error)
	batch         func() (*batch.BatchV1Client, error)
	authorization func() (*auth.AuthorizationV1Client, error)
	dynamic       func() (*dynamic.DynamicClient, error)
	discovery     func() (*core.CoreV1Client, error)
	resources     sync.Map // schema.GroupVersion -> discoveryCall
}

type discoveryCall func() (*meta.APIResourceList, error)

func NewClients(base string, caller *http.Client) *Clients {
	cfg, c := sdkWithLimit(base, caller, 8<<20)
	return &Clients{
		Metadata:      sync.OnceValues(func() (metadata.Interface, error) { return metadata.NewForConfigAndClient(cfg, c) }),
		certManager:   sync.OnceValues(func() (*cm.CertmanagerV1Client, error) { return cm.NewForConfigAndClient(cfg, c) }),
		acme:          sync.OnceValues(func() (*acme.AcmeV1Client, error) { return acme.NewForConfigAndClient(cfg, c) }),
		endpoints:     sync.OnceValues(func() (*slicesapi.DiscoveryV1Client, error) { return slicesapi.NewForConfigAndClient(cfg, c) }),
		networking:    sync.OnceValues(func() (*networking.NetworkingV1Client, error) { return networking.NewForConfigAndClient(cfg, c) }),
		core:          sync.OnceValues(func() (*core.CoreV1Client, error) { return core.NewForConfigAndClient(cfg, c) }),
		apps:          sync.OnceValues(func() (*apps.AppsV1Client, error) { return apps.NewForConfigAndClient(cfg, c) }),
		batch:         sync.OnceValues(func() (*batch.BatchV1Client, error) { return batch.NewForConfigAndClient(cfg, c) }),
		authorization: sync.OnceValues(func() (*auth.AuthorizationV1Client, error) { return auth.NewForConfigAndClient(cfg, c) }),
		dynamic:       sync.OnceValues(func() (*dynamic.DynamicClient, error) { return dynamic.NewForConfigAndClient(cfg, c) }),
		discovery: sync.OnceValues(func() (*core.CoreV1Client, error) {
			return core.NewForConfigAndClient(sdkWithLimit(base, caller, 512<<10))
		}),
	}
}
func (c *Clients) CertManagerV1() (*cm.CertmanagerV1Client, error)       { return c.certManager() }
func (c *Clients) ACMEV1() (*acme.AcmeV1Client, error)                   { return c.acme() }
func (c *Clients) NetworkingV1() (*networking.NetworkingV1Client, error) { return c.networking() }
func (c *Clients) CoreV1() (*core.CoreV1Client, error)                   { return c.core() }
func (c *Clients) BatchV1() (*batch.BatchV1Client, error)                { return c.batch() }
func (c *Clients) AppsV1() (*apps.AppsV1Client, error)                   { return c.apps() }
func (c *Clients) AuthorizationV1() (*auth.AuthorizationV1Client, error) { return c.authorization() }
func (c *Clients) Dynamic() (*dynamic.DynamicClient, error)              { return c.dynamic() }

// Discover queries only the declared group/version. Keep the caller's deadline,
// including on aggregated APIs. Concurrent probes share a group response.
func (c *Clients) Discover(ctx context.Context, gv schema.GroupVersion) (*meta.APIResourceList, error) {
	load := discoveryCall(sync.OnceValues(func() (*meta.APIResourceList, error) { return c.discover(ctx, gv) }))
	actual, _ := c.resources.LoadOrStore(gv, load)
	return actual.(discoveryCall)()
}

func (c *Clients) discover(ctx context.Context, gv schema.GroupVersion) (*meta.APIResourceList, error) {
	api, err := c.discovery()
	if err != nil {
		return nil, err
	}
	prefix := "/apis/"
	if gv.Group == "" {
		prefix = "/api/"
	}
	data, err := api.RESTClient().Get().AbsPath(prefix + gv.String()).DoRaw(ctx)
	var list meta.APIResourceList
	if err == nil {
		err = json.Unmarshal(data, &list)
		if err == nil && (list.GroupVersion != gv.String() || list.APIResources == nil) {
			err = errors.New("incomplete Kubernetes discovery response")
		}
	}
	err = SDKError(err)

	return &list, err
}

// CheckList verifies the exact resource, scope and verb before using a module.
func (c *Clients) CheckList(ctx context.Context, gvr schema.GroupVersionResource, kind string) error {
	list, err := c.Discover(ctx, gvr.GroupVersion())
	if err != nil {
		return err
	}
	for _, r := range list.APIResources {
		if r.Name != gvr.Resource {
			continue
		}
		if !r.Namespaced || r.Kind != kind || !slices.Contains(r.Verbs, "list") {
			return E(422, "Resource does not match a listable namespaced API")
		}
		return nil
	}
	return E(404, "Resource is not served")
}

// ListPage uses typed group clients for built-ins. Decode the original JSON
// projection so omitted status values stay distinguishable from explicit zero.
// Extension resources use the dynamic client and never leave the module reader
// without projection.
func (c *Clients) ListPage(ctx context.Context, gvr schema.GroupVersionResource, ns, cursor string, limit int64, out any) error {
	var api rest.Interface
	switch gvr.GroupVersion().String() {
	case "v1":
		k, err := c.CoreV1()
		if err != nil {
			return err
		}
		api = k.RESTClient()
	case "apps/v1":
		k, err := c.AppsV1()
		if err != nil {
			return err
		}
		api = k.RESTClient()
	case "batch/v1":
		k, err := c.batch()
		if err != nil {
			return err
		}
		api = k.RESTClient()
	default:
		k, err := c.Dynamic()
		if err != nil {
			return err
		}
		page, err := k.Resource(gvr).Namespace(ns).List(ctx, meta.ListOptions{Limit: limit, Continue: cursor})
		if err != nil {
			return SDKError(err)
		}
		data, err := page.MarshalJSON()
		if err != nil {
			return err
		}
		return json.Unmarshal(data, out)
	}
	req := api.Get().NamespaceIfScoped(ns, ns != "").Resource(gvr.Resource).Param("limit", fmt.Sprint(limit))
	if cursor != "" {
		req.Param("continue", cursor)
	}
	data, err := req.DoRaw(ctx)
	if err != nil {
		return SDKError(err)
	}
	return json.Unmarshal(data, out)
}

func (c *Clients) DiscoveryV1() (*slicesapi.DiscoveryV1Client, error) { return c.endpoints() }

// ViewerPage uses the same bounded client-go transport as discovery. Request
// JSON so a viewer can discard unknown fields without an unstructured tree.
func (c *Clients) ViewerPage(ctx context.Context, gvr schema.GroupVersionResource, ns, token string, limit int64) ([]byte, error) {
	api, err := c.discovery()
	if err != nil {
		return nil, err
	}
	path := "/apis/" + gvr.Group + "/" + gvr.Version
	if ns != "" {
		path += "/namespaces/" + ns
	}
	req := api.RESTClient().Get().AbsPath(path+"/"+gvr.Resource).SetHeader("Accept", "application/json").Param("limit", fmt.Sprint(limit))
	if token != "" {
		req = req.Param("continue", token)
	}
	b, err := req.DoRaw(ctx)
	return b, SDKError(err)
}
