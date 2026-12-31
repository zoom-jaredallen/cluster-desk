package app

import (
	"context"
	"errors"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	gatewayv1 "sigs.k8s.io/gateway-api/apis/v1"
)

// A scaled-to-zero application or a suspended CronJob may have no Pods.
// Decode only the template from the caller's paginated workload responses.
type pkiTemplate struct {
	kube.ItemType   `json:",inline"`
	meta.ObjectMeta `json:"metadata"`
	Spec            struct {
		Template    core.PodTemplateSpec `json:"template"`
		JobTemplate struct {
			Spec struct {
				Template core.PodTemplateSpec `json:"template"`
			} `json:"spec"`
		} `json:"jobTemplate"`
	} `json:"spec"`
}

func pkiOtherConsumers(ctx context.Context, c *kube.Clients, ns, secret string, report *client.PKIReport) {
	for _, kind := range []struct{ group, resource, name string }{
		{"apps", "deployments", "Deployment"}, {"apps", "statefulsets", "StatefulSet"}, {"apps", "daemonsets", "DaemonSet"}, {"batch", "jobs", "Job"}, {"batch", "cronjobs", "CronJob"},
	} {
		gvr := schema.GroupVersionResource{Group: kind.group, Version: "v1", Resource: kind.resource}
		pkiCollect(ctx, report, kind.name+" templates", []string{ns}, func(_ string, o meta.ListOptions) ([]client.PKIRecord, string, error) {
			res := kube.PageResource{GroupVersionResource: gvr, Kind: kind.name}
			list, err := kube.ReadResourcePage[pkiTemplate](ctx, c, res, ns, kube.PageQuery{Continue: o.Continue, Limit: o.Limit})
			if err != nil {
				return nil, "", err
			}
			rows := []client.PKIRecord{}
			for i := range list.Items {
				item := &list.Items[i]
				if !item.ItemType.Matches(res) || !diagnosticIdentity(item, ns, item.Name) {
					return nil, "", pkiStale()
				}
				spec := item.Spec.Template.Spec
				if kind.name == "CronJob" {
					spec = item.Spec.JobTemplate.Spec.Template.Spec
				}
				if pkiMounts(&core.Pod{Spec: spec}, secret) {
					rows = append(rows, pkiRow(kind.name, item, "References Secret"))
				}
			}
			return rows, list.Continue, nil
		})
	}
	api, err := c.CertManagerV1()
	if err != nil {
		report.Warnings = append(report.Warnings, "Issuer references unavailable.")
	} else {
		pkiCollect(ctx, report, "Issuer signing references", []string{ns}, func(_ string, o meta.ListOptions) ([]client.PKIRecord, string, error) {
			list, err := api.Issuers(ns).List(ctx, o)
			if err != nil {
				return nil, "", err
			}
			if list.Items == nil {
				return nil, "", pkiStale()
			}
			rows := []client.PKIRecord{}
			for i := range list.Items {
				v := &list.Items[i]
				if v.Spec.CA != nil && v.Spec.CA.SecretName == secret {
					rows = append(rows, pkiRow("Issuer", v, "Signs with this Secret"))
				}
			}
			return rows, list.Continue, nil
		})
	}
	gvr := schema.GroupVersionResource{Group: "gateway.networking.k8s.io", Version: "v1", Resource: "gateways"}
	if _, err := c.Discover(ctx, gvr.GroupVersion()); err != nil {
		var e *kube.Error
		if !errors.As(err, &e) || e.Code != 404 {
			report.Warnings = append(report.Warnings, "Gateway discovery unavailable.")
		}
		return
	}
	pkiCollect(ctx, report, "Local Gateway listeners", []string{ns}, func(_ string, o meta.ListOptions) ([]client.PKIRecord, string, error) {
		res := kube.PageResource{GroupVersionResource: gvr, Kind: "Gateway"}
		type gatewayRow struct {
			kube.ItemType     `json:",inline"`
			gatewayv1.Gateway `json:",inline"`
		}
		list, err := kube.ReadResourcePage[gatewayRow](ctx, c, res, ns, kube.PageQuery{Continue: o.Continue, Limit: o.Limit})
		if err != nil {
			return nil, "", err
		}
		rows := []client.PKIRecord{}
		for i := range list.Items {
			v := &list.Items[i]
			if !v.ItemType.Matches(res) || !diagnosticIdentity(v, ns, v.Name) {
				return nil, "", pkiStale()
			}
			if pkiGatewayUses(&v.Gateway, secret) {
				rows = append(rows, pkiRow("Gateway", v, "References Secret"))
			}
		}
		return rows, list.Continue, nil
	})
}

func pkiGatewayUses(g *gatewayv1.Gateway, secret string) bool {
	for _, l := range g.Spec.Listeners {
		if l.TLS == nil {
			continue
		}
		for _, ref := range l.TLS.CertificateRefs {
			if string(ref.Name) == secret && (ref.Group == nil || *ref.Group == "") && (ref.Kind == nil || *ref.Kind == "Secret") && (ref.Namespace == nil || string(*ref.Namespace) == g.Namespace) {
				return true
			}
		}
	}
	return false
}
