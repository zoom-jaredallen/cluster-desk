// clusterdesk-mcp exposes read-only Cluster Desk operations to a local MCP client.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"syscall"

	"log"

	"clusterdesk.local/clusterdesk/api/client"
	"os"
	"os/signal"
	"regexp"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxBody   = client.MaxResponseBytes
	maxResult = 48 << 10
	maxItems  = 100
)

var dnsLabel = regexp.MustCompile("^[a-z0-9]([a-z0-9-]*[a-z0-9])?$")

func validNamespace(s string) bool { return len(s) <= 63 && dnsLabel.MatchString(s) }
func validName(s string) bool {
	if len(s) > 253 || s == "" {
		return false
	}
	for _, part := range strings.Split(s, ".") {
		if !validNamespace(part) {
			return false
		}
	}
	return true
}

type backend struct {
	namespace      string
	client         *client.Client
	cluster        string
	requireCluster bool
}

func newBackend(base, token, namespace string) (*backend, error) {
	if namespace != "" && !validNamespace(namespace) {
		return nil, errors.New("invalid CLUSTERDESK_NAMESPACE")
	}
	api, err := client.New(base, token, nil)
	if err != nil {
		return nil, err
	}
	return &backend{namespace: namespace, client: api, cluster: "local"}, nil
}

type listInput struct {
	Namespace string `json:"namespace" jsonschema:"Exact resource namespace"`
	Limit     int    `json:"limit,omitempty" jsonschema:"Maximum results from 1 to 100; default 25"`
	After     string `json:"after,omitempty" jsonschema:"Exclusive name cursor returned by a prior page"`
}
type namedInput struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type item struct {
	URI          string            `json:"uri"`
	Name         string            `json:"name"`
	Namespace    string            `json:"namespace"`
	Kind         string            `json:"kind,omitempty"`
	GuestArch    string            `json:"guestArch,omitempty"`
	HostArch     string            `json:"hostArch,omitempty"`
	Node         string            `json:"node,omitempty"`
	Status       string            `json:"status,omitempty"`
	Fields       map[string]string `json:"fields,omitempty"`
	Phase        string            `json:"phase,omitempty"`
	Capacity     string            `json:"capacity,omitempty"`
	StorageClass string            `json:"storageClass,omitempty"`
}
type output struct {
	Items     []item   `json:"items"`
	Warnings  []string `json:"warnings"`
	NextAfter string   `json:"nextAfter,omitempty"`
}

func (b *backend) checkScope(ctx context.Context, ns string) error {
	if !validNamespace(ns) || (b.namespace != "" && b.namespace != ns) {
		return errors.New("invalid or disallowed namespace")
	}
	if b.requireCluster {
		identity, err := b.client.Session(ctx)
		if err != nil {
			return err
		}
		if identity.Mode != "cluster" || !identity.Authenticated {
			return errors.New("remote MCP requires a caller-authenticated cluster backend")
		}
	}
	return nil
}

func (b *backend) fetch(ctx context.Context, kind, ns, name string) ([]item, []string, error) {
	if err := b.checkScope(ctx, ns); err != nil {
		return nil, nil, err
	}
	var items []item
	var warnings []string
	if kind == "certificate" {
		var result client.ModuleResult
		var err error
		if name != "" {
			result, err = b.client.Certificate(ctx, ns, name)
		} else {
			result, err = b.client.Module(ctx, ns, "certificates")
		}
		if err != nil {
			return nil, nil, err
		}
		if result.Items != nil {
			items = make([]item, 0, len(result.Items))
		}
		for _, c := range result.Items {
			items = append(items, item{Name: c.Name, Namespace: c.Namespace, Kind: c.Kind, Status: c.Status, Fields: c.Fields})
		}
		warnings = result.Warnings
	} else {
		result, err := b.client.Inventory(ctx, ns)
		if err != nil {
			return nil, nil, err
		}
		warnings = result.Warnings
		switch kind {
		case "disk":
			if result.Disks != nil {
				items = make([]item, 0, len(result.Disks))
			}
			for _, d := range result.Disks {
				items = append(items, item{Name: d.Name, Namespace: d.Namespace, Phase: d.Phase, Capacity: d.Capacity, StorageClass: d.StorageClass})
			}
		case "vm":
			if result.VMs != nil {
				items = make([]item, 0, len(result.VMs))
			}
			for _, v := range result.VMs {
				items = append(items, item{Name: v.Name, Namespace: v.Namespace, GuestArch: v.GuestArch, HostArch: v.HostArch, Node: v.Node, Status: v.Status})
			}
		}
	}
	if items == nil {
		return nil, nil, errors.New("Cluster Desk response is missing the expected resource list")
	}
	visible := make([]item, 0, len(items))
	for _, v := range items {
		if v.Namespace == ns && validName(v.Name) {
			if kind == "certificate" {
				fields := make(map[string]string)
				for _, key := range []string{"Issuer", "Ready", "Expires", "Renewal"} {
					if value, ok := v.Fields[key]; ok {
						fields[key] = value
					}
				}
				v.Fields = fields
			} else {
				v.Fields = nil
			}
			v.URI = "clusterdesk://" + b.cluster + "/" + ns + "/" + kind + "/" + v.Name
			visible = append(visible, v)
		}
	}
	sort.Slice(visible, func(i, j int) bool { return visible[i].Name < visible[j].Name })

	if warnings == nil {
		warnings = []string{}
	}
	return visible, warnings, nil
}
func bounded[T any](result T) (T, error) {
	var empty T
	encoded, err := json.Marshal(result)
	if err != nil {
		return empty, err
	}
	if len(encoded) > maxResult {
		return empty, errors.New("tool output exceeds 48 KiB; retry with a smaller limit")
	}
	return result, nil
}
func listLimit(limit int) (int, error) {
	if limit == 0 {
		return 25, nil
	}
	if limit < 1 || limit > maxItems {
		return 0, errors.New("limit must be between 1 and 100")
	}
	return limit, nil
}

func (b *backend) list(ctx context.Context, kind string, in listInput) (output, error) {
	if in.After != "" && !validName(in.After) {
		return output{}, errors.New("invalid after cursor")
	}
	limit, err := listLimit(in.Limit)
	if err != nil {
		return output{}, err
	}
	items, warnings, err := b.fetch(ctx, kind, in.Namespace, "")
	if err != nil {
		return output{}, err
	}
	start := sort.Search(len(items), func(i int) bool { return items[i].Name > in.After })
	page := items[start:]
	result := output{Items: page, Warnings: warnings}
	if len(page) > limit {
		result.Items = page[:limit]
		result.NextAfter = result.Items[limit-1].Name
	}
	return bounded(result)
}
func (b *backend) get(ctx context.Context, kind string, in namedInput) (output, error) {
	if !validName(in.Name) {
		return output{}, errors.New("invalid resource name")
	}
	items, warnings, err := b.fetch(ctx, kind, in.Namespace, in.Name)
	if err != nil {
		return output{}, err
	}
	for _, it := range items {
		if it.Name == in.Name {
			return bounded(output{Items: []item{it}, Warnings: warnings})
		}
	}
	return output{}, errors.New("resource is not visible in this namespace")
}

func newServer(api *backend) *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "clusterdesk-mcp", Version: "0.1.0"}, nil)
	for _, t := range []struct {
		name, kind, desc string
		named            bool
	}{
		{"list_vms", "vm", "List virtual machines visible to the operator in one namespace.", false},
		{"get_vm_placement", "vm", "Read configured guest architecture and observed host placement of one VM.", true},
		{"get_disk_status", "disk", "Read a CDI DataVolume's phase, capacity and storage class.", true},
		{"get_certificate_status", "certificate", "Read one certificate’s issuer, readiness and renewal status.", true},
		{"list_certificates", "certificate", "List cert-manager certificates visible in one namespace.", false},
	} {
		tool := &mcp.Tool{Name: t.name, Description: t.desc, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}
		if t.named {
			mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in namedInput) (*mcp.CallToolResult, output, error) {
				result, err := api.get(ctx, t.kind, in)
				return nil, result, err
			})
		} else {
			mcp.AddTool(server, tool, func(ctx context.Context, _ *mcp.CallToolRequest, in listInput) (*mcp.CallToolResult, output, error) {
				result, err := api.list(ctx, t.kind, in)
				return nil, result, err
			})
		}
	}
	addModuleTools(server, api)
	server.AddResourceTemplate(&mcp.ResourceTemplate{Name: "Cluster Desk resource", URITemplate: "clusterdesk://" + api.cluster + "/{namespace}/{kind}/{name}", MIMEType: "application/json"}, func(ctx context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		prefix := "clusterdesk://" + api.cluster + "/"
		uri := req.Params.URI
		parts := strings.Split(strings.TrimPrefix(uri, prefix), "/")
		if !strings.HasPrefix(uri, prefix) || len(parts) != 3 || (parts[1] != "vm" && parts[1] != "disk" && parts[1] != "certificate") {
			return nil, errors.New("invalid resource URI")
		}
		result, err := api.get(ctx, parts[1], namedInput{Namespace: parts[0], Name: parts[2]})
		if err != nil {
			return nil, err
		}
		data, err := json.Marshal(result)
		if err != nil {
			return nil, err
		}
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "application/json", Text: string(data)}}}, nil
	})
	return server
}
func main() {
	config := flag.String("remote-config", "", "Enable Streamable HTTP over TLS using the supplied JSON configuration")
	flag.Parse()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *config != "" {
		if err := serveRemote(ctx, *config); err != nil {
			log.Fatal(err)
		}
		return
	}
	base := os.Getenv("CLUSTERDESK_URL")
	if base == "" {
		base = "http://127.0.0.1:8077"
	}
	api, err := newBackend(base, os.Getenv("CLUSTERDESK_TOKEN"), os.Getenv("CLUSTERDESK_NAMESPACE"))
	if err != nil {
		log.Fatal(err)
	}
	if cluster := os.Getenv("CLUSTERDESK_CLUSTER_ID"); cluster != "" {
		if !validNamespace(cluster) {
			log.Fatal("invalid CLUSTERDESK_CLUSTER_ID")
		}
		api.cluster = cluster
	}
	if err := newServer(api).Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
