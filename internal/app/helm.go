package app

import (
	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

const releaseAccount = "cluster-desk-helm"

var pinnedVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+([-+][0-9A-Za-z.-]+)?$`)

func field(m object, path ...string) string { v, _, _ := u.NestedString(m, path...); return v }
func helmSummary(o *u.Unstructured, v *client.ManagedItem, owned bool) {
	spec, _, _ := u.NestedMap(o.Object, "spec")
	chart, _, _ := u.NestedMap(spec, "chart", "spec")
	v.Chart = field(chart, "chart")
	v.Version = field(chart, "version")
	v.Source = field(chart, "sourceRef", "namespace") + "/" + field(chart, "sourceRef", "name")
	refs, _, _ := u.NestedSlice(spec, "valuesFrom")
	if len(refs) == 1 {
		m, _ := refs[0].(object)
		v.Values = field(m, "name")
	}
	v.Status = "Pending"
	conditions, _, _ := u.NestedSlice(o.Object, "status", "conditions")
	for _, row := range conditions {
		m, _ := row.(object)
		if field(m, "type") == "Ready" {
			v.Status = field(m, "reason")
			if field(m, "status") == "True" {
				v.Status = "Ready"
			}
		}
	}
	observed, _, _ := u.NestedInt64(o.Object, "status", "observedGeneration")
	if observed != o.GetGeneration() {
		v.Status = "Reconciling"
	}
	suspended, _, _ := u.NestedBool(spec, "suspend")
	if suspended {
		v.Status = "Suspended"
	}
	history, _, _ := u.NestedSlice(o.Object, "status", "history")
	if len(history) > 0 {
		latest, _ := history[0].(object)
		v.Detail = "Last recorded chart " + field(latest, "chartVersion") + " · " + field(latest, "status")
	}
	for _, row := range history {
		m, _ := row.(object)
		version := field(m, "chartVersion")
		if pinnedVersion.MatchString(version) && version != v.Version && !slices.Contains(v.History, version) {
			v.History = append(v.History, version)
		}
	}
	if !owned || field(spec, "serviceAccountName") != releaseAccount || field(spec, "releaseName") != o.GetName() || field(chart, "sourceRef", "kind") != "HelmRepository" || spec["kubeConfig"] != nil || spec["values"] != nil || len(refs) > 1 {
		v.Actions = []string{}
		v.Detail = "External release. Manage through its source."
		return
	}
	v.Actions = []string{"update", "delete"}
	if suspended {
		v.Actions = append(v.Actions, "resume")
	} else {
		v.Actions = append(v.Actions, "suspend")
		if os.Getenv("CLUSTERDESK_FLUX_RECONCILE") != "true" {
			v.Actions = append(v.Actions, "reconcile")
		}
		if len(v.History) > 0 {
			v.Actions = append(v.Actions, "rollback")
		}
	}
}
func helmFields(ns string, in client.ManagedChange, o *u.Unstructured) (object, error) {
	if len(in.Name) > 53 {
		return nil, kube.E(400, "Release names allow up to 53 characters.")
	}
	if o != nil {
		switch in.Action {
		case "suspend", "resume":
			return object{"spec/suspend": in.Action == "suspend"}, nil
		case "reconcile":
			if os.Getenv("CLUSTERDESK_FLUX_RECONCILE") == "true" {
				return nil, kube.E(409, "Review and request reconciliation in GitOps.")
			}
			a := o.GetAnnotations()
			if a == nil {
				a = map[string]string{}
			}
			a["reconcile.fluxcd.io/requestedAt"] = time.Now().UTC().Format(time.RFC3339Nano)
			return object{"metadata/annotations": a}, nil
		case "rollback":
			v := managedSummary("helmreleases", o, true)
			if !slices.Contains(v.History, in.Version) {
				return nil, kube.E(409, "Choose a retained chart version.")
			}
			return object{"spec/chart/spec/version": in.Version}, nil
		}
	}
	source, name, ok := strings.Cut(in.Source, "/")
	if !ok || source != "flux-system" && source != ns || !kube.Name(name) || !kube.Name(in.Chart) || !pinnedVersion.MatchString(in.Version) || in.Values != "" && !kube.Name(in.Values) {
		return nil, kube.E(400, "Check the repository, chart, exact version and optional values ConfigMap.")
	}
	refs := []any{}
	if in.Values != "" {
		refs = append(refs, object{"kind": "ConfigMap", "name": in.Values, "valuesKey": "values.yaml"})
	}
	if o != nil {
		v := managedSummary("helmreleases", o, true)
		if v.Chart != in.Chart || v.Source != in.Source {
			return nil, kube.E(400, "Keep the original chart and source.")
		}
		return object{"spec/chart/spec/version": in.Version, "spec/valuesFrom": refs}, nil
	}
	chart := object{"chart": in.Chart, "version": in.Version, "sourceRef": object{"kind": "HelmRepository", "namespace": source, "name": name}, "interval": "15m"}
	return object{"spec": object{"interval": "5m", "serviceAccountName": releaseAccount, "releaseName": in.Name, "targetNamespace": ns, "storageNamespace": ns, "chart": object{"spec": chart}, "valuesFrom": refs, "install": object{"crds": "Skip", "disableHooks": true}, "upgrade": object{"crds": "Skip", "disableHooks": true}, "uninstall": object{"disableHooks": true}}}, nil
}
