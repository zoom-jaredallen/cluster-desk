package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"k8s.io/apimachinery/pkg/util/validation"
)

const missingTrustWarning = "Extension trust metadata is unavailable on this Cluster Desk server."

var resourceKind = regexp.MustCompile("^[A-Z][A-Za-z0-9]{0,62}$")

type namespaceInput struct {
	Namespace string `json:"namespace" jsonschema:"Exact resource namespace"`
}

type moduleInput struct {
	namespaceInput
	Module string `json:"module" jsonschema:"Enabled module name from list_modules"`
}

type modulePageInput struct {
	moduleInput
	Limit int    `json:"limit,omitempty" jsonschema:"Maximum results from 1 to 100; default 25"`
	After string `json:"after,omitempty" jsonschema:"Opaque nextAfter cursor returned for this module and namespace"`
}

type moduleSummary struct {
	Name       string `json:"name"`
	Source     string `json:"source"`
	Version    string `json:"version,omitempty"`
	APIVersion string `json:"apiVersion,omitempty"`
	Digest     string `json:"digest,omitempty"`
	Verified   bool   `json:"verified"`
}

type moduleDirectory struct {
	Namespace string          `json:"namespace"`
	Signer    string          `json:"signer,omitempty"`
	Items     []moduleSummary `json:"items"`
	Warnings  []string        `json:"warnings"`
}

type capabilityRow struct {
	client.ResourceCapability
	Columns map[string]string `json:"columns,omitempty"`
}

type moduleCapabilityReport struct {
	Namespace string          `json:"namespace"`
	Module    string          `json:"module"`
	Resources []capabilityRow `json:"resources"`
	Warnings  []string        `json:"warnings"`
}

type projectedItem struct {
	Name      string            `json:"name"`
	Namespace string            `json:"namespace"`
	Kind      string            `json:"kind"`
	Status    string            `json:"status"`
	Fields    map[string]string `json:"fields"`
}

type modulePage struct {
	Items     []projectedItem `json:"items"`
	Warnings  []string        `json:"warnings"`
	NextAfter string          `json:"nextAfter,omitempty"`
}

func (b *backend) extensionMetadata(ctx context.Context) (client.ExtensionInventory, []string, error) {
	extensions, err := b.client.Extensions(ctx)
	var status *client.HTTPError
	if errors.As(err, &status) && status.Status == http.StatusNotFound {
		return client.ExtensionInventory{}, []string{missingTrustWarning}, nil
	}
	return extensions, []string{}, err
}

func (b *backend) listModules(ctx context.Context, in namespaceInput) (moduleDirectory, error) {
	if err := b.checkScope(ctx, in.Namespace); err != nil {
		return moduleDirectory{}, err
	}
	capabilities, err := b.client.Capabilities(ctx)
	if err != nil {
		return moduleDirectory{}, err
	}
	extensions, warnings, err := b.extensionMetadata(ctx)
	if err != nil {
		return moduleDirectory{}, err
	}
	external := make(map[string]client.ExtensionInfo, len(extensions.Items))
	for _, ext := range extensions.Items {
		external[ext.Name] = ext
	}
	report := moduleDirectory{Namespace: in.Namespace, Signer: extensions.Signer, Items: []moduleSummary{}, Warnings: warnings}
	names := capabilities.Modules
	slices.Sort(names)
	for _, name := range slices.Compact(names) {
		if !validNamespace(name) {
			continue
		}
		row := moduleSummary{Name: name, Source: "unknown"}
		if ext, ok := external[name]; ok {
			if !ext.Enabled {
				continue
			}
			row = moduleSummary{Name: name, Source: "extension", Version: ext.Version, APIVersion: ext.ApiVersion, Digest: ext.Digest, Verified: ext.Verified}
		} else if name == "workloads" || name == "certificates" || name == "gitops" {
			row.Source = "builtin"
		}
		report.Items = append(report.Items, row)
	}
	return bounded(report)
}

func (b *backend) moduleCapabilities(ctx context.Context, in moduleInput) (moduleCapabilityReport, error) {
	if !validNamespace(in.Module) {
		return moduleCapabilityReport{}, errors.New("invalid module name")
	}
	if err := b.checkScope(ctx, in.Namespace); err != nil {
		return moduleCapabilityReport{}, err
	}
	upstream, err := b.client.ModuleCapabilities(ctx, in.Namespace, in.Module)
	if err != nil {
		return moduleCapabilityReport{}, err
	}
	if upstream.Module != in.Module || upstream.Namespace != in.Namespace || upstream.Resources == nil {
		return moduleCapabilityReport{}, errors.New("invalid Cluster Desk module capabilities response")
	}
	extensions, warnings, err := b.extensionMetadata(ctx)
	if err != nil {
		return moduleCapabilityReport{}, err
	}
	type resourceIdentity struct{ group, version, resource, kind string }
	columns := map[resourceIdentity]map[string]string{}
	for _, ext := range extensions.Items {
		if ext.Enabled && ext.Name == in.Module {
			for _, p := range ext.Permissions {
				if p.Verb == "list" {
					columns[resourceIdentity{p.Group, p.Version, p.Resource, p.Kind}] = p.Columns
				}
			}
		}
	}
	report := moduleCapabilityReport{Namespace: in.Namespace, Module: in.Module, Resources: []capabilityRow{}, Warnings: warnings}
	for _, res := range upstream.Resources {
		if res.Verb == "list" && resourceKind.MatchString(res.Kind) {
			report.Resources = append(report.Resources, capabilityRow{res, columns[resourceIdentity{res.Group, res.Version, res.Resource, res.Kind}]})
		}
	}
	return bounded(report)
}

// A cursor binds its position to a module and namespace. Ordinal disambiguates
// projections of resources that share a Kind and name within the module.
type moduleCursor struct {
	Module    string
	Namespace string
	Kind      string
	Name      string
	Ordinal   int
}

func parseModuleCursor(in modulePageInput) (moduleCursor, error) {
	if in.After == "" {
		return moduleCursor{}, nil
	}
	var cursor moduleCursor
	if len(in.After) <= 1024 {
		data, err := base64.RawURLEncoding.DecodeString(in.After)
		if err == nil && json.Unmarshal(data, &cursor) == nil && cursor.Module == in.Module && cursor.Namespace == in.Namespace &&
			resourceKind.MatchString(cursor.Kind) && len(validation.IsDNS1123Subdomain(cursor.Name)) == 0 && cursor.Ordinal >= 0 {
			return cursor, nil
		}
	}
	return moduleCursor{}, errors.New("invalid module inventory cursor")
}

func (b *backend) listModuleResources(ctx context.Context, in modulePageInput) (modulePage, error) {
	if !validNamespace(in.Module) {
		return modulePage{}, errors.New("invalid module name")
	}
	limit, err := listLimit(in.Limit)
	if err != nil {
		return modulePage{}, err
	}
	cursor, err := parseModuleCursor(in)
	if err != nil {
		return modulePage{}, err
	}
	if err := b.checkScope(ctx, in.Namespace); err != nil {
		return modulePage{}, err
	}
	upstream, err := b.client.Module(ctx, in.Namespace, in.Module)
	if err != nil {
		return modulePage{}, err
	}
	if upstream.Module != in.Module || upstream.Items == nil {
		return modulePage{}, errors.New("invalid Cluster Desk module inventory response")
	}
	items := upstream.Items[:0]
	for _, row := range upstream.Items {
		if row.Namespace == in.Namespace && len(validation.IsDNS1123Subdomain(row.Name)) == 0 && resourceKind.MatchString(row.Kind) {
			items = append(items, row)
		}
	}
	slices.SortStableFunc(items, func(a, b client.ModuleItem) int {
		if cmp := strings.Compare(a.Kind, b.Kind); cmp != 0 {
			return cmp
		}
		if cmp := strings.Compare(a.Name, b.Name); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.UID, b.UID)
	})
	result := modulePage{Items: []projectedItem{}, Warnings: upstream.Warnings}
	if result.Warnings == nil {
		result.Warnings = []string{}
	}
	last := moduleCursor{Module: in.Module, Namespace: in.Namespace}
	for i, row := range items {
		if row.Kind == last.Kind && row.Name == last.Name {
			last.Ordinal++
		} else {
			last.Kind, last.Name, last.Ordinal = row.Kind, row.Name, 0
		}
		if row.Kind < cursor.Kind || row.Kind == cursor.Kind && (row.Name < cursor.Name || row.Name == cursor.Name && last.Ordinal <= cursor.Ordinal) {
			continue
		}
		// The module REST endpoint selects and bounds projected fields. Keep
		// the tool payload to that projection and omit internal metadata.
		if row.Fields == nil {
			row.Fields = map[string]string{}
		}
		result.Items = append(result.Items, projectedItem{row.Name, row.Namespace, row.Kind, row.Status, row.Fields})
		if len(result.Items) == limit {
			if i+1 < len(items) {
				data, err := json.Marshal(last)
				if err != nil {
					return modulePage{}, err
				}
				result.NextAfter = base64.RawURLEncoding.EncodeToString(data)
			}
			break
		}
	}
	return bounded(result)
}

func addModuleTools(server *mcp.Server, api *backend) {
	mcp.AddTool(server, &mcp.Tool{Name: "list_modules", Description: "Discover enabled inventory modules and external viewer trust in the requested scope.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ *mcp.CallToolRequest, in namespaceInput) (*mcp.CallToolResult, moduleDirectory, error) {
			result, err := api.listModules(ctx, in)
			return nil, result, err
		})
	mcp.AddTool(server, &mcp.Tool{Name: "get_module_capabilities", Description: "Inspect resource API availability, effective list access, and declared extension columns in one namespace.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ *mcp.CallToolRequest, in moduleInput) (*mcp.CallToolResult, moduleCapabilityReport, error) {
			result, err := api.moduleCapabilities(ctx, in)
			return nil, result, err
		})
	mcp.AddTool(server, &mcp.Tool{Name: "list_module_resources", Description: "Page projected resources from an enabled module in one namespace. Reuse nextAfter as the after cursor.", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}},
		func(ctx context.Context, _ *mcp.CallToolRequest, in modulePageInput) (*mcp.CallToolResult, modulePage, error) {
			result, err := api.listModuleResources(ctx, in)
			return nil, result, err
		})
}
