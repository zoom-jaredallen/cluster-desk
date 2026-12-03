// clusterdesk-mcp exposes read-only Cluster Desk operations to a local MCP client.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	maxBody   = 4 << 20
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
	base, token, namespace string
	client                 *http.Client
}

func newBackend(base, token, namespace string) (*backend, error) {
	u, err := url.Parse(base)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return nil, errors.New("CLUSTERDESK_URL must be an HTTP(S) origin")
	}
	host := u.Hostname()
	if u.Scheme != "https" && !(u.Scheme == "http" && (host == "localhost" || net.ParseIP(host).IsLoopback()) && token == "") {
		return nil, errors.New("use HTTPS for non-loopback origins and bearer tokens")
	}
	if namespace != "" && !validNamespace(namespace) {
		return nil, errors.New("invalid CLUSTERDESK_NAMESPACE")
	}
	return &backend{base: strings.TrimRight(base, "/"), token: token, namespace: namespace, client: &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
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
type apiResponse struct {
	VMs      []item   `json:"vms"`
	Disks    []item   `json:"disks"`
	Items    []item   `json:"items"`
	Warnings []string `json:"warnings"`
}

func (b *backend) fetch(ctx context.Context, kind, ns string) ([]item, []string, error) {
	if !validNamespace(ns) || (b.namespace != "" && b.namespace != ns) {
		return nil, nil, errors.New("invalid or disallowed namespace")
	}
	path := "/api/v1/inventory"
	if kind == "certificate" {
		path = "/api/v1/modules/certificates"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, b.base+path+"?namespace="+url.QueryEscape(ns), nil)
	if err != nil {
		return nil, nil, err
	}
	if b.token != "" {
		req.Header.Set("Authorization", "Bearer "+b.token)
	}
	resp, err := b.client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("contact Cluster Desk: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, fmt.Errorf("Cluster Desk returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > maxBody {
		return nil, nil, errors.New("inventory exceeds 4 MiB limit")
	}
	var snapshot apiResponse
	if err := json.Unmarshal(data, &snapshot); err != nil {
		return nil, nil, errors.New("invalid Cluster Desk inventory response")
	}
	items := snapshot.VMs
	switch kind {
	case "disk":
		items = snapshot.Disks
	case "certificate":
		items = snapshot.Items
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
			visible = append(visible, v)
		}
	}
	sort.Slice(visible, func(i, j int) bool { return visible[i].Name < visible[j].Name })
	warnings := snapshot.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return visible, warnings, nil
}
func bounded(result output) (output, error) {
	encoded, err := json.Marshal(result)
	if err != nil {
		return output{}, err
	}
	if len(encoded) > maxResult {
		return output{}, errors.New("tool output exceeds 48 KiB; retry with a smaller limit")
	}
	return result, nil
}
func (b *backend) list(ctx context.Context, kind string, in listInput) (output, error) {
	if in.After != "" && !validName(in.After) {
		return output{}, errors.New("invalid after cursor")
	}
	if in.Limit == 0 {
		in.Limit = 25
	}
	if in.Limit < 1 || in.Limit > maxItems {
		return output{}, errors.New("limit must be between 1 and 100")
	}
	items, warnings, err := b.fetch(ctx, kind, in.Namespace)
	if err != nil {
		return output{}, err
	}
	start := sort.Search(len(items), func(i int) bool { return items[i].Name > in.After })
	page := items[start:]
	result := output{Items: page, Warnings: warnings}
	if len(page) > in.Limit {
		result.Items = page[:in.Limit]
		result.NextAfter = result.Items[in.Limit-1].Name
	}
	return bounded(result)
}
func (b *backend) get(ctx context.Context, kind string, in namedInput) (output, error) {
	if !validName(in.Name) {
		return output{}, errors.New("invalid resource name")
	}
	items, warnings, err := b.fetch(ctx, kind, in.Namespace)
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
	return server
}
func main() {
	base := os.Getenv("CLUSTERDESK_URL")
	if base == "" {
		base = "http://127.0.0.1:8077"
	}
	api, err := newBackend(base, os.Getenv("CLUSTERDESK_TOKEN"), os.Getenv("CLUSTERDESK_NAMESPACE"))
	if err != nil {
		log.Fatal(err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := newServer(api).Run(ctx, &mcp.StdioTransport{}); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
