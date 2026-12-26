package app

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/state"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	discovery "k8s.io/api/discovery/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func (q incidentReader) checks(s *Server, w http.ResponseWriter, r *http.Request, h *http.Client) []incidentCheck {
	checks := []incidentCheck{
		q.check("Pods", core.SchemeGroupVersion, "pods", "Pod", pendingIncident),
		q.check("Rollouts", apps.SchemeGroupVersion, "deployments", "Deployment", deploymentIncident),
		{"Services", q.serviceIncidents},
	}
	if s.Modules.Enabled("certificates") {
		checks = append(checks, q.check("Certificates", certGV, "certificates", "Certificate", q.certificateIncident))
	}
	if s.Modules.Enabled("vms") {
		checks = append(checks, q.check("Guests", schema.GroupVersion{Group: "kubevirt.io", Version: "v1"}, "virtualmachines", "VirtualMachine", guestIncident))
	}
	if s.Modules.Enabled("gitops") {
		for _, kind := range deliveryKinds {
			checks = append(checks, q.check("Flux · "+kind.name, kind.resource.GroupVersion(), kind.resource.Resource, kind.name, fluxIncident))
		}
	}
	if s.writable(r) && (s.Mode != "managed" || s.principal(r).role == "administrator") {
		checks = append(checks, incidentCheck{"Application backups", q.backupIncidents})
	}
	if r.URL.Query().Get("namespace") == "" && q.access.coverage == "cluster" {
		checks = append(checks, q.check("Nodes", core.SchemeGroupVersion, "nodes", "Node", nodeIncident))
		if s.accountsEnabled() && s.allNamespaceAdmin(r) {
			checks = append(checks, incidentCheck{"Sign-in", func() diagnosticList[client.Incident] {
				blocked := s.Accounts.SignInThrottled()
				return diagnosticList[client.Incident]{state: "available", items: []client.Incident{{
					Affected: q.localRef("Authentication", "sign-in"), Rule: "sign-in-delay", Severity: "warning", State: incidentState(blocked, !blocked),
					Reason: "Repeated password failures triggered a sign-in delay.", NextAction: "Review recent activity", RecoveryLink: "#/activity",
				}}}
			}})
		}
		if s.deskAdmin(r) {
			checks = append(checks, incidentCheck{"Desk backups", func() diagnosticList[client.Incident] { return q.deskIncidents(s.Desk) }})
		}
		if s.sharedObservability(r) {
			request, err := s.lhAccess(w, r, h)
			checks = append(checks, incidentCheck{"Longhorn", func() diagnosticList[client.Incident] {
				var result diagnosticList[client.Incident]
				if err == nil {
					ctx, cancel := context.WithTimeout(q.ctx, 4*time.Second)
					defer cancel()
					request.ctx = ctx
					err = request.list(longhornVolumes, "", func(o *u.Unstructured) error {
						ref := incidentRef(o)
						if !deliveryIdentityToken(ref.UID) || !deliveryIdentityToken(ref.ResourceVersion) {
							return errBadPage
						}
						health := projectLonghornVolume(o).Health
						sev := "warning"
						if health == "faulted" {
							sev = "critical"
						}
						result.items = append(result.items, client.Incident{Affected: ref, Rule: "volume-replicas", State: incidentState(health == "degraded" || health == "faulted", health == "healthy"), Severity: sev,
							Reason: "Longhorn reports reduced volume health.", NextAction: "Check volume replicas", RecoveryLink: "#/longhorn?" + url.Values{"volume": {ref.Name}, "identity": {ref.UID}}.Encode()})
						return nil
					})
				}
				result.state, _ = longhornReadState(err, len(result.items) > 0)
				return result
			}})
		}
	}
	return checks
}

func pendingIncident(o *u.Unstructured) client.Incident {
	ref := incidentRef(o)
	phase := deliveryString(o.Object, "status", "phase")
	failed := phase == "Pending" && o.GetDeletionTimestamp() == nil
	row := client.Incident{Affected: ref, Rule: "pending-pod", State: incidentState(failed, phase == "Running" || phase == "Succeeded"), Severity: "warning", Reason: "Pod is pending.", NextAction: "Diagnose pending pod", RecoveryLink: incidentLink("diagnostics", ref, "view", "pods", "scope", ref.Namespace, "pod", ref.Name)}
	if failed && incidentCondition(o, "PodScheduled") == "False" {
		row.Reason = "Pod is pending and has not been scheduled."
	}
	return row
}

func deploymentIncident(o *u.Unstructured) client.Incident {
	ref := incidentRef(o)
	var d apps.Deployment
	var status string
	if runtime.DefaultUnstructuredConverter.FromUnstructured(o.Object, &d) == nil && d.Generation > 0 {
		status = rolloutDeployment(&d).Health
	}
	return client.Incident{Affected: ref, Rule: "failed-rollout", State: incidentState(status == "Failed", status == "Ready" || status == "Scaled down"), Severity: "critical",
		Reason: "Deployment failed to roll out.", NextAction: "Inspect failed rollout", RecoveryLink: incidentLink("application-trace", ref, "kind", ref.Kind, "name", ref.Name)}
}

func (q incidentReader) certificateIncident(o *u.Unstructured) client.Incident {
	ref := incidentRef(o)
	row := client.Incident{Affected: ref, Rule: "certificate-expiry", State: "unknown", Severity: "info", Reason: "Certificate expires within 30 days.", NextAction: "Review renewal", RecoveryLink: incidentLink("certificates", ref, "scope", ref.Namespace, "certificate", ref.Name)}
	expiry, err := time.Parse(time.RFC3339, deliveryString(o.Object, "status", "notAfter"))
	if err != nil {
		return row
	}
	remaining := expiry.Sub(q.now)
	switch {
	case remaining <= 0:
		row.State, row.Severity, row.Reason = "active", "critical", "Certificate has expired."
	case remaining <= 7*24*time.Hour:
		row.State, row.Severity, row.Reason = "active", "warning", "Certificate expires within seven days."
	case remaining <= 30*24*time.Hour:
		row.State = "recommendation"
	case certSummary(o, q.now).Status == "ready":
		row.State = "resolved"
	}
	return row
}

func fluxIncident(o *u.Unstructured) client.Incident {
	ref := incidentRef(o)
	health := deliveryItem(o).Health
	return client.Incident{Affected: ref, Rule: "flux-failed", State: incidentState(health == "failed", health == "ready"), Severity: "warning", Reason: "Flux failed to reconcile the current generation.", NextAction: "Inspect Flux revision", RecoveryLink: incidentLink("gitops", ref, "kind", ref.Kind, "name", ref.Name, "scope", ref.Namespace)}
}

func guestIncident(o *u.Unstructured) client.Incident {
	ref := incidentRef(o)
	status := deliveryString(o.Object, "status", "printableStatus")
	failed := incidentCondition(o, "Failure") == "True"
	switch status {
	case "CrashLoopBackOff", "ErrorUnschedulable", "ErrImagePull", "ImagePullBackOff", "DataVolumeError", "ErrorPvcNotFound":
		failed = true
	}
	return client.Incident{Affected: ref, Rule: "guest-failed", State: incidentState(failed, status == "Running" && incidentCondition(o, "Ready") == "True"), Severity: "critical", Reason: "KubeVirt reports a guest failure.", NextAction: "Inspect guest events", RecoveryLink: incidentLink("vms", ref, "target", ref.Namespace, "vm", ref.Name, "pane", "Events")}
}

func nodeIncident(o *u.Unstructured) client.Incident {
	ref := incidentRef(o)
	var pressures []string
	known := true
	for _, key := range []string{"MemoryPressure", "DiskPressure", "PIDPressure"} {
		switch incidentCondition(o, key) {
		case "True":
			pressures = append(pressures, key)
		case "False":
		default:
			known = false
		}
	}
	return client.Incident{Affected: ref, Rule: "node-pressure", State: incidentState(len(pressures) > 0, known), Severity: "critical", Reason: "Node reports pressure (" + strings.Join(pressures, ", ") + ").", NextAction: "Inspect node conditions", RecoveryLink: incidentLink("diagnostics", ref, "view", "nodes", "node", ref.Name)}
}

func (q incidentReader) serviceIncidents() diagnosticList[client.Incident] {
	type availability struct{ ready, unknown bool }
	services := map[string]client.IncidentRef{}
	byUID := map[string]*availability{}
	var out diagnosticList[client.Incident]
	out.state = q.scan(core.SchemeGroupVersion.WithResource("services"), "Service", "", func(o *u.Unstructured) {
		selector, _, _ := u.NestedStringMap(o.Object, "spec", "selector")
		if len(selector) == 0 || o.GetDeletionTimestamp() != nil || deliveryString(o.Object, "spec", "type") == "ExternalName" {
			return
		}
		ref := incidentRef(o)
		services[ref.Namespace+"/"+ref.Name] = ref
		byUID[ref.UID] = &availability{}
	})
	if len(services) == 0 {
		return out
	}
	state := q.scan(discovery.SchemeGroupVersion.WithResource("endpointslices"), "EndpointSlice", "", func(o *u.Unstructured) {
		ref, ok := services[o.GetNamespace()+"/"+o.GetLabels()[discovery.LabelServiceName]]
		if !ok {
			return
		}
		a := byUID[ref.UID]
		owner := meta.GetControllerOf(o)
		if owner == nil || owner.APIVersion != "v1" || owner.Kind != "Service" || owner.Name != ref.Name || string(owner.UID) != ref.UID || o.GetDeletionTimestamp() != nil {
			a.unknown = true
			return
		}
		// The endpoint controller emits an explicit null slice for a Service
		// with no matches. A missing or malformed field remains inconclusive.
		if raw, present := o.Object["endpoints"]; present && raw == nil {
			return
		}
		endpoints, ok, err := u.NestedSlice(o.Object, "endpoints")
		if err != nil || !ok {
			a.unknown = true
			return
		}
		for _, raw := range endpoints {
			ep, _ := raw.(map[string]any)
			ready := deliveryBool(ep, "conditions", "ready")
			terminating := deliveryBool(ep, "conditions", "terminating")
			if ready == nil {
				a.unknown = true
				continue
			}
			if *ready && (terminating == nil || !*terminating) && len(deliverySlice(ep, "addresses")) > 0 {
				a.ready = true
			}
		}
	})
	if state != "available" {
		out.state = state
	}
	for _, ref := range services {
		a := byUID[ref.UID]
		if a.unknown && out.state == "available" {
			out.state = "partial"
		}
		out.items = append(out.items, client.Incident{Affected: ref, Rule: "no-ready-endpoints", State: incidentState(!a.ready && !a.unknown && state == "available", a.ready), Severity: "warning", Reason: "Service has no ready endpoints. Check for intentional scale-to-zero.", NextAction: "Check Service backends", RecoveryLink: incidentLink("application-trace", ref, "kind", ref.Kind, "name", ref.Name)})
	}
	return out
}

func (q incidentReader) localRef(kind, name string) client.IncidentRef {
	return client.IncidentRef{Group: "clusterdesk.local", Version: "v1", Kind: kind, Name: name, UID: q.cluster + "-" + name, ResourceVersion: q.now.Format(time.RFC3339Nano)}
}

func (q incidentReader) deskIncidents(d *Desk) diagnosticList[client.Incident] {
	out := diagnosticList[client.Incident]{state: "available"}
	add := func(name, reason string, failed, verified bool) {
		out.items = append(out.items, client.Incident{Affected: q.localRef("DeskBackup", name), Rule: name, Severity: "critical", State: incidentState(failed, verified), Reason: reason, NextAction: "Review backup status", RecoveryLink: "#/settings?section=backups"})
	}
	err := d.db.View(func(tx state.Tx) error {
		add("local-backup", "Cluster Desk could not complete a local backup.", len(tx.Get(state.Meta, "error")) > 0, len(tx.Get(state.Meta, "last")) > 0)
		return nil
	})
	if err != nil {
		return diagnosticList[client.Incident]{state: "unavailable"}
	}
	remote, err := d.remoteStatus()
	if err != nil {
		out.state = "partial"
	} else if remote != nil {
		add("remote-backup", "Cluster Desk reports a remote backup error.", remote.Error != "", remote.VerifiedAt != "")
	}
	return out
}
