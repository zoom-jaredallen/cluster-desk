package app

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	u "k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
)

const deliveryRelatedLimit = 20

var (
	deliveryOpaque   = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)
	deliveryRevision = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:@/+~-]{0,191}$`)
	deliveryRange    = regexp.MustCompile(`^[vV0-9xX*^~<>=!|][vV0-9A-Za-z*^~<>=!|., +\-]{0,95}$`)
)

func deliveryIdentityToken(value string) bool { return deliveryOpaque.MatchString(value) }

func deliveryString(o map[string]any, path ...string) string {
	value, _, _ := u.NestedString(o, path...)
	return value
}

func deliveryInt(o map[string]any, path ...string) *int {
	value, present, err := u.NestedInt64(o, path...)
	if err != nil || !present || int64(int(value)) != value {
		return nil
	}
	out := int(value)
	return &out
}

func deliveryBool(o map[string]any, path ...string) *bool {
	value, present, err := u.NestedBool(o, path...)
	if err != nil || !present {
		return nil
	}
	return &value
}

func deliverySlice(o map[string]any, path ...string) []any {
	value, _, _ := u.NestedFieldNoCopy(o, path...)
	items, _ := value.([]any)
	return items
}

func deliveryRevisionValue(o map[string]any, path ...string) string {
	value := deliveryString(o, path...)
	if !deliveryRevision.MatchString(value) || strings.Contains(value, "://") || strings.Contains(value, "//") {
		return ""
	}
	return value
}

func deliveryChoice(o map[string]any, choices []string, path ...string) string {
	if value := deliveryString(o, path...); slices.Contains(choices, value) {
		return value
	}
	return ""
}

var deliveryReasons = map[string]string{
	"ArtifactFailed":          "Open the source and check whether it produced a readable artifact for this revision.",
	"ArtifactOutdated":        "Check the source for the artifact it is currently fetching or packaging.",
	"AuthenticationFailed":    "Check the source's configured access and the referenced credentials in Kubernetes.",
	"BuildFailed":             "Check the manifest path and overlays in the selected source revision.",
	"ChartPullFailed":         "Check the chart selector and repository access on the source.",
	"DependencyNotReady":      "Open the dependencies and check their readiness at the current generation.",
	"FetchFailed":             "Check the source selector, repository access and controller connectivity.",
	"GitOperationFailed":      "Check the Git reference, repository access and controller connectivity.",
	"HealthCheckFailed":       "Open Rollouts or Logs to check the affected workloads.",
	"InstallFailed":           "Check release remediation settings and the affected workloads before changing the source.",
	"InvalidChartReference":   "Check the configured chart reference and whether the source produced an artifact.",
	"InvalidDependency":       "Check for a missing or cyclic dependency in the source configuration.",
	"PruneFailed":             "Check whether deletion is blocked by policy, permissions or finalizers.",
	"ReconciliationFailed":    "Check the source, dependencies and workloads managed by this controller.",
	"ReleaseFailed":           "Check release remediation settings and workload health.",
	"RemediationFailed":       "Check the release history and workloads before changing the chart or values.",
	"RetriesExceeded":         "Check failure counters and correct the underlying release problem in the source.",
	"RollbackFailed":          "Check release history, rollback policy and workloads before changing the source.",
	"StorageOperationFailed":  "Check source-controller storage and available space.",
	"TestFailed":              "Inspect the affected Helm test workloads and their logs.",
	"UpgradeFailed":           "Check release history, chart changes and the affected workloads.",
	"UninstallFailed":         "Check the affected workloads for blocking finalizers and release permissions.",
	"ValidationFailed":        "Check the affected manifests and Kubernetes admission requirements.",
	"VerificationError":       "Check the source signature configuration and verification policy.",
	"Progressing":             "",
	"ProgressingWithRetry":    "Flux is retrying. Check the source and affected workload health.",
	"ReconciliationSucceeded": "",
	"Succeeded":               "",
}

func deliveryItem(o *u.Unstructured) client.DeliveryItem {
	current := int(o.GetGeneration())
	observed := deliveryInt(o.Object, "status", "observedGeneration")
	if observed != nil && *observed <= 0 {
		observed = nil
	}
	item := client.DeliveryItem{
		Namespace: o.GetNamespace(), Kind: o.GetKind(), Name: o.GetName(), UID: string(o.GetUID()),
		ResourceVersion: o.GetResourceVersion(), Generation: current, ObservedGeneration: observed, Health: "unknown",
	}
	if o.GetDeletionTimestamp() != nil {
		item.Health = "terminating"
		return item
	}
	if suspended := deliveryBool(o.Object, "spec", "suspend"); suspended != nil && *suspended {
		item.Health = "suspended"
		item.Guidance = "Check the source configuration before resuming reconciliation."
		return item
	}
	if deliveryPassiveHelmRepo(o) {
		item.Guidance = "OCI HelmRepositories store connection settings. Inspect the chart or OCIRepository for artifact status."
		return item
	}
	conditions := deliverySlice(o.Object, "status", "conditions")
	var ready, stalled, reconciling map[string]any
	stale := observed != nil && *observed != current
	for _, raw := range conditions {
		condition, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		kind := deliveryString(condition, "type")
		if kind != "Ready" && kind != "Stalled" && kind != "Reconciling" {
			continue
		}
		generation := deliveryInt(condition, "observedGeneration")
		if generation == nil || *generation == 0 {
			generation = observed
		}
		if generation == nil || *generation != current {
			stale = stale || generation != nil
			continue
		}
		switch kind {
		case "Ready":
			ready = condition
		case "Stalled":
			if deliveryString(condition, "status") == "True" {
				stalled = condition
			}
		case "Reconciling":
			if deliveryString(condition, "status") == "True" {
				reconciling = condition
			}
		}
	}
	var condition map[string]any
	readyReason := deliveryString(ready, "reason")
	progressing := readyReason == "Progressing" || readyReason == "ProgressingWithRetry"
	switch {
	case stalled != nil:
		item.Health, condition = "failed", stalled
	case deliveryString(ready, "status") == "False" && !progressing:
		item.Health, condition = "failed", ready
	case reconciling != nil:
		item.Health, condition = "reconciling", reconciling
	case progressing:
		item.Health, condition = "reconciling", ready
	case deliveryString(ready, "status") == "True":
		item.Health, condition = "ready", ready
	case stale:
		item.Health = "stale"
		item.Guidance = "Refresh after the controller observes this generation."
	}
	reason := deliveryString(condition, "reason")
	if guidance, ok := deliveryReasons[reason]; ok {
		item.Reason, item.Guidance = reason, guidance
	}
	if item.Health == "failed" && item.Guidance == "" {
		item.Guidance = "Check the source and dependencies, then inspect the affected workloads and controller logs."
	}
	return item
}

func deliveryPassiveHelmRepo(o *u.Unstructured) bool {
	return o.GetKind() == "HelmRepository" && deliveryString(o.Object, "spec", "type") == "oci"
}

func deliveryReference(kind, ns, name string) *client.DeliveryReference {
	if !slices.Contains([]string{"GitRepository", "HelmRepository", "OCIRepository", "HelmChart", "ExternalArtifact", "Bucket", "Kustomization", "HelmRelease"}, kind) ||
		!kube.Label(ns) || !storageValidName(name) {
		return nil
	}
	return &client.DeliveryReference{Kind: kind, Namespace: ns, Name: name}
}

func deliveryRef(o *u.Unstructured, data map[string]any, kind string, fields ...string) *client.DeliveryReference {
	m, _, _ := u.NestedFieldNoCopy(data, fields...)
	ref, ok := m.(map[string]any)
	if !ok {
		return nil
	}
	if kind == "" {
		kind = deliveryString(ref, "kind")
	}
	ns := deliveryString(ref, "namespace")
	if ns == "" {
		ns = o.GetNamespace()
	}
	return deliveryReference(kind, ns, deliveryString(ref, "name"))
}

func deliveryRemote(o *u.Unstructured) bool {
	_, found, err := u.NestedFieldNoCopy(o.Object, "spec", "kubeConfig")
	return found || err != nil
}

func deliveryObserve(o *u.Unstructured) client.DeliveryDetail {
	out := client.DeliveryDetail{
		Remote: deliveryRemote(o), Item: deliveryItem(o), Dependencies: []client.DeliveryReference{}, RequestState: "none",
	}
	annotations, _, annotationErr := u.NestedStringMap(o.Object, "metadata", "annotations")
	requested := annotations[deliveryRequestedAt]
	handled, _, handledErr := u.NestedString(o.Object, "status", "lastHandledReconcileAt")
	out.RequestedAt, out.HandledAt = deliveryTimestamp(requested), deliveryTimestamp(handled)
	switch {
	case annotationErr != nil || handledErr != nil:
		out.RequestState = "unknown"
	case requested != "" && requested == handled:
		out.RequestState = "handled"
	case requested != "":
		out.RequestState = "pending"
	}
	switch o.GetKind() {
	case "Kustomization":
		out.Source = deliveryRef(o, o.Object, "", "spec", "sourceRef")
		out.TargetNamespace = deliveryTargetNamespace(o.Object)
		out.Attempted = deliveryRevisionValue(o.Object, "status", "lastAttemptedRevision")
		out.Applied = deliveryRevisionValue(o.Object, "status", "lastAppliedRevision")
		if out.Applied != "" {
			out.AppliedBasis = "Last artifact applied by kustomize-controller"
		}
	case "HelmRelease":
		if _, hasChartRef, _ := u.NestedFieldNoCopy(o.Object, "spec", "chartRef"); hasChartRef {
			out.Source = deliveryRef(o, o.Object, "", "spec", "chartRef")
		} else {
			out.Source = deliveryRef(o, o.Object, "", "spec", "chart", "spec", "sourceRef")
			ns, name, ok := strings.Cut(deliveryString(o.Object, "status", "helmChart"), "/")
			if ok {
				out.Chart = deliveryReference("HelmChart", ns, name)
			}
		}
		out.TargetNamespace = deliveryTargetNamespace(o.Object)
		out.Attempted = deliveryRevisionValue(o.Object, "status", "lastAttemptedRevision")
		out.Helm = deliveryHelm(o.Object)
		// A failed latest release can coexist with an older deployed snapshot.
		// Only Helm history explicitly marked deployed is eligible.
		for _, entry := range out.Helm.History {
			if entry.Status == "deployed" && entry.ChartVersion != "" {
				if out.Applied != "" {
					out.Applied, out.AppliedBasis = "", ""
					break
				}
				out.Applied, out.AppliedBasis = entry.ChartVersion, "Chart version in the controller’s deployed Helm history"
			}
		}
	case "HelmChart":
		out.Source = deliveryRef(o, o.Object, "", "spec", "sourceRef")
		out.Artifact = deliveryRevisionValue(o.Object, "status", "artifact", "revision")
	default:
		out.Artifact = deliveryRevisionValue(o.Object, "status", "artifact", "revision")
	}
	if o.GetKind() == "Kustomization" || o.GetKind() == "HelmRelease" {
		for i, raw := range deliverySlice(o.Object, "spec", "dependsOn") {
			if i >= deliveryRelatedLimit {
				out.DependenciesTruncated = true
				break
			}
			if ref := deliveryRef(o, map[string]any{"ref": raw}, o.GetKind(), "ref"); ref != nil {
				out.Dependencies = append(out.Dependencies, *ref)
			}
		}
	}
	return out
}

func deliveryTargetNamespace(o map[string]any) string {
	ns := deliveryString(o, "spec", "targetNamespace")
	if !kube.Label(ns) {
		return ""
	}
	return ns
}

func deliveryDesired(out *client.DeliveryDetail, o, source, chart *u.Unstructured) {
	switch o.GetKind() {
	case "Kustomization", "HelmRelease":
		if chart == nil && out.Chart == nil {
			chart = source
		}
		if chart != nil && deliveryItem(chart).Health == "ready" && (o.GetKind() == "Kustomization" || chart.GetKind() != "HelmRepository") {
			if revision := deliveryRevisionValue(chart.Object, "status", "artifact", "revision"); revision != "" {
				out.Desired, out.DesiredBasis = revision, "Latest artifact reported ready by "+chart.GetKind()
				return
			}
		}
		if o.GetKind() == "HelmRelease" && out.Source != nil && out.Source.Kind == "HelmRepository" {
			deliverySetRange(out, o.Object, "spec", "chart", "spec", "version")
		}
	case "HelmChart":
		if out.Source != nil && out.Source.Kind == "HelmRepository" {
			deliverySetRange(out, o.Object, "spec", "version")
		}
	case "GitRepository":
		deliveryDesiredRef(out, o, []string{"commit", "name", "semver", "tag", "branch"})
	case "OCIRepository":
		deliveryDesiredRef(out, o, []string{"digest", "semver", "tag"})
	}
}

func deliverySetRange(out *client.DeliveryDetail, o map[string]any, path ...string) {
	if value := deliveryString(o, path...); deliveryRange.MatchString(value) {
		out.Desired, out.DesiredBasis = value, "Configured chart version selector"
	}
}

func deliveryDesiredRef(out *client.DeliveryDetail, o *u.Unstructured, selectors []string) {
	for _, selector := range selectors {
		field := deliveryString(o.Object, "spec", "ref", selector)
		if field == "" {
			continue
		}
		if selector == "semver" && deliveryRange.MatchString(field) || deliveryRevisionValue(o.Object, "spec", "ref", selector) != "" {
			out.Desired, out.DesiredBasis = field, "Configured "+selector+" selector"
		}
		return
	}
}

func deliveryHelm(o map[string]any) *client.DeliveryHelm {
	snapshot := &client.DeliveryHelm{
		History:         []client.DeliveryHistoryEntry{},
		Failures:        deliveryInt(o, "status", "failures"),
		InstallFailures: deliveryInt(o, "status", "installFailures"), UpgradeFailures: deliveryInt(o, "status", "upgradeFailures"),
		InstallRetries: deliveryInt(o, "spec", "install", "remediation", "retries"), UpgradeRetries: deliveryInt(o, "spec", "upgrade", "remediation", "retries"),
		InstallStrategy:      deliveryChoice(o, []string{"RemediateOnFailure", "RetryOnFailure"}, "spec", "install", "strategy", "name"),
		UpgradeStrategy:      deliveryChoice(o, []string{"RemediateOnFailure", "RetryOnFailure"}, "spec", "upgrade", "strategy", "name"),
		UpgradeRemediation:   deliveryChoice(o, []string{"rollback", "uninstall"}, "spec", "upgrade", "remediation", "strategy"),
		RemediateLastInstall: deliveryBool(o, "spec", "install", "remediation", "remediateLastFailure"),
		RemediateLastUpgrade: deliveryBool(o, "spec", "upgrade", "remediation", "remediateLastFailure"),
		DriftMode:            deliveryChoice(o, []string{"disabled", "warn", "enabled"}, "spec", "driftDetection", "mode"),
	}
	if raw := deliveryString(o, "spec", "driftDetection", "mode"); snapshot.DriftMode == "" {
		snapshot.DriftMode = "disabled"
		if raw != "" {
			snapshot.DriftMode = "unknown"
		}
	}
	for i, raw := range deliverySlice(o, "status", "history") {
		if i >= deliveryRelatedLimit {
			snapshot.HistoryTruncated = true
			break
		}
		entry, ok := raw.(map[string]any)
		version := deliveryInt(entry, "version")
		if !ok || version == nil || *version <= 0 {
			continue
		}
		snapshot.History = append(snapshot.History, client.DeliveryHistoryEntry{
			Version: *version, ChartVersion: deliveryRevisionValue(entry, "chartVersion"),
			Status:       deliveryChoice(entry, []string{"deployed", "failed", "superseded", "uninstalled", "uninstalling", "pending-install", "pending-upgrade", "pending-rollback", "unknown"}, "status"),
			Action:       deliveryChoice(entry, []string{"install", "upgrade", "rollback", "uninstall"}, "action"),
			LastDeployed: deliveryTimestamp(deliveryString(entry, "lastDeployed")),
		})
	}
	return snapshot
}

func deliveryTimestamp(value string) string {
	if len(value) > 64 {
		return ""
	}
	if at, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return diagnosticStamp(at)
	}
	// Flux CLI uses Unix seconds. Do not echo arbitrary annotation values.
	if len(value) == 10 {
		if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds > 0 {
			return diagnosticStamp(time.Unix(seconds, 0))
		}
	}
	return ""
}
