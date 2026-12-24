package modules

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/projection"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	selector "k8s.io/apimachinery/pkg/fields"
	"k8s.io/apimachinery/pkg/runtime/schema"
	strict "sigs.k8s.io/json"
)

type Result = projection.Result
type Item = projection.Item
type resourceObject = projection.Object

// Read lists typed summaries under the caller's transport and namespace. For
// external modules, discovery must confirm the named resource is namespaced.
func (r *Registry) Read(ctx context.Context, c *http.Client, base, namespace, name string) (Result, error) {
	return r.ReadKind(ctx, c, base, namespace, name, "")
}
func (r *Registry) ReadKind(ctx context.Context, c *http.Client, base, namespace, name, kind string) (Result, error) {
	return r.read(ctx, c, base, namespace, name, resourceFilter{kind: kind})
}

// ReadCertificate uses the same list permission and projection as the built-in
// viewer, without scanning the first 500 certificates to find a named one.
func (r *Registry) ReadCertificate(ctx context.Context, c *http.Client, base, namespace, name string) (Result, error) {
	if !kube.Label(namespace) || !kube.Name(name) {
		return Result{}, &APIError{400, "Invalid certificate namespace or name"}
	}
	return r.read(ctx, c, base, namespace, "certificates", resourceFilter{kind: "Certificate", name: name})
}

type resourceFilter struct {
	kind, name string
}

func (r *Registry) read(ctx context.Context, c *http.Client, base, namespace, name string, filter resourceFilter) (Result, error) {
	m, ok := r.modules[name]
	if !ok || !r.Enabled(name) {
		return Result{}, &APIError{404, "unknown module"}
	}
	if namespace != "" && (len(namespace) > 63 || !projection.DNSLabel.MatchString(namespace)) {
		return Result{}, &APIError{400, "invalid namespace"}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out := Result{Module: name, Items: []Item{}, Warnings: []string{}}
	available, denied := false, false
	clients := kube.NewClients(base, c)
	for _, res := range m.resources {
		if filter.kind != "" && filter.kind != res.Kind {
			continue
		}
		var err error
		if filter.name != "" {
			err = readCertificate(ctx, clients, namespace, filter.name, res, &out)
		} else {
			err = readResource(ctx, clients, namespace, res, m.viewer, &out)
		}
		code := 200
		if err != nil {
			var status *kube.Error
			if !errors.As(err, &status) {
				return Result{}, &APIError{502, "Could not read " + res.Kind + " from Kubernetes"}
			}
			code = status.Code
			if code == 422 {
				return Result{}, &APIError{422, "Module requires a listable namespaced API of the declared kind"}
			}
		}
		switch code {
		case 200:
			available = true
		case 401:
			return Result{}, &APIError{401, "Kubernetes rejected the credential"}
		case 403:
			denied = true
			out.Warnings = append(out.Warnings, res.Kind+": access denied")
		case 404:
			out.Warnings = append(out.Warnings, res.Kind+": API is not installed")
		case 503:
			out.Warnings = append(out.Warnings, res.Kind+": service unavailable")
		default:
			return Result{}, &APIError{502, fmt.Sprintf("%s: Kubernetes returned HTTP %d", res.Kind, code)}
		}
	}
	if !available && !denied && filter.kind != "" && len(out.Warnings) == 0 {
		return Result{}, &APIError{400, "Unknown resource kind"}
	}
	if !available && denied {
		return Result{}, &APIError{403, "access denied to requested resources"}
	}
	slices.SortFunc(out.Items, func(a, b Item) int {
		return strings.Compare(a.Namespace+"/"+a.Kind+"/"+a.Name, b.Namespace+"/"+b.Kind+"/"+b.Name)
	})
	return out, nil
}

func gvr(res resource) schema.GroupVersionResource {
	return schema.GroupVersionResource{Group: res.Group, Version: res.Version, Resource: res.Resource}
}
func readResource(ctx context.Context, c *kube.Clients, namespace string, res resource, viewer *viewerPackage, out *Result) error {
	if viewer != nil {
		if err := c.CheckList(ctx, gvr(res), res.Kind); err != nil {
			return err
		}
	}
	cursor := ""
	seen := map[string]bool{}
	var items []Item
	const limit = 500
	for {
		page, err := listPage(ctx, c, res, viewer != nil, namespace, cursor)
		if err != nil {
			return err
		}
		truncated := false
		for _, o := range page.Items {
			if o.Metadata.Namespace == "" || namespace != "" && o.Metadata.Namespace != namespace {
				continue
			}
			if len(items) == limit {
				truncated = true
				break
			}
			items = append(items, projection.Project(res, o, viewer != nil && viewer.APIVersion == manifestV2))
		}
		if len(items) >= limit || page.Metadata.Continue == "" {
			if truncated || page.Metadata.Continue != "" {
				out.Warnings = append(out.Warnings, fmt.Sprintf("%s: result limit of %d reached", res.Kind, limit))
			}
			break
		}
		cursor = page.Metadata.Continue
		if seen[cursor] || len(seen) >= 99 {
			return errors.New("invalid or excessive pagination")
		}
		seen[cursor] = true
	}
	out.Items = append(out.Items, items...)
	return nil
}

func readCertificate(ctx context.Context, c *kube.Clients, namespace, name string, res resource, out *Result) error {
	api, err := c.CertManagerV1()
	if err != nil {
		return err
	}
	// Decode the original list envelope so missing items stay distinct from
	// an empty result. Two rows are enough to detect an ignored selector.
	data, err := api.RESTClient().Get().Namespace(namespace).Resource(res.Resource).
		Param("fieldSelector", selector.OneTermEqualSelector("metadata.name", name).String()).
		Param("limit", "2").DoRaw(ctx)
	if err != nil {
		return kube.SDKError(err)
	}
	var page struct {
		meta.TypeMeta
		meta.ListMeta `json:"metadata"`
		Items         []struct {
			meta.TypeMeta
			projection.Object
		} `json:"items"`
	}
	version := gvr(res).GroupVersion().String()
	invalid, err := strict.UnmarshalStrict(data, &page, strict.DisallowDuplicateFields)
	if err != nil || len(invalid) != 0 || page.Kind != res.Kind+"List" || page.APIVersion != version ||
		page.Continue != "" || page.Items == nil || len(page.Items) > 1 {
		return errors.New("invalid certificate list")
	}
	for _, object := range page.Items {
		if object.Metadata.Namespace != namespace || object.Metadata.Name != name ||
			object.Kind != "" && object.Kind != res.Kind ||
			object.APIVersion != "" && object.APIVersion != version {
			return errors.New("unexpected certificate identity")
		}
		out.Items = append(out.Items, projection.Project(res, object.Object, true))
	}
	return nil
}
