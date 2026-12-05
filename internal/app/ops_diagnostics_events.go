package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

func (s *Server) diagnosticEvents(w http.ResponseWriter, r *http.Request, h *http.Client) error {
	access, err := s.operationsAccess(r, r.URL.Query().Get("namespace"))
	if err != nil {
		return err
	}
	api, err := kube.NewClients(s.Cluster.Base, h).CoreV1()
	if err != nil {
		return diagnosticReadError(err, "Could not open the event inventory.")
	}
	events := diagnosticEventList(r.Context(), api, access, nil)
	return diagnosticOutput(r.Context(), w, client.OperationEventList{State: events.state, Items: events.items})
}

func diagnosticEventList(ctx context.Context, api coreclient.CoreV1Interface, access diagnosticAccess, pod *core.Pod) diagnosticList[client.OperationEvent] {
	options := meta.ListOptions{}
	if pod != nil {
		options.FieldSelector = fields.OneTermEqualSelector("involvedObject.uid", string(pod.UID)).String()
	}
	read := diagnosticRead(ctx, access.scopes, options, func(ns string, opts meta.ListOptions) ([]eventEntry, string, error) {
		page, err := api.Events(ns).List(ctx, opts)
		if err != nil {
			return nil, "", err
		}
		if page.Items == nil || len(page.Items) > diagnosticPageSize {
			return nil, "", kube.E(502, "Invalid event inventory page.")
		}
		for i := range page.Items {
			e := &page.Items[i]
			ref := e.InvolvedObject
			if !kube.Label(e.Namespace) || ns != "" && ns != e.Namespace || ref.Namespace != "" && ref.Namespace != e.Namespace ||
				!diagnosticIdentity(e, e.Namespace, "") {
				return nil, "", kube.E(502, "Unexpected event identity or scope.")
			}
		}
		return projectEventPage(page.Items, pod), page.Continue, nil
	})
	entries := read.items
	slices.SortFunc(entries, func(a, b eventEntry) int {
		if c := b.at.Compare(a.at); c != 0 {
			return c
		}
		return strings.Compare(a.event.UID, b.event.UID)
	})
	out := diagnosticList[client.OperationEvent]{items: []client.OperationEvent{}, state: read.state}
	if pod != nil && len(entries) > 50 {
		entries, out.state = entries[:50], "partial"
	}
	for _, e := range entries {
		out.items = append(out.items, e.event)
	}
	return out
}

type eventEntry struct {
	event client.OperationEvent
	at    time.Time
}

func projectEventPage(items []core.Event, pod *core.Pod) []eventEntry {
	entries := make([]eventEntry, 0, len(items))
	for i := range items {
		e := &items[i]
		ref := e.InvolvedObject
		if pod != nil && (ref.UID != pod.UID || ref.Name != pod.Name || ref.Namespace != pod.Namespace || ref.Kind != "Pod" || ref.APIVersion != "v1") {
			continue
		}
		at, count := diagnosticEventTime(e)
		item := client.OperationEvent{
			UID: string(e.UID), Namespace: e.Namespace, Type: "Unknown", Source: "Kubernetes",
			ObservedAt: diagnosticStamp(at), Count: count, Codes: []string{},
		}
		if ref.UID != "" && storageValidName(ref.Name) {
			switch ref.Kind {
			case "Pod", "Node", "Deployment", "ReplicaSet", "StatefulSet", "DaemonSet", "Job", "CronJob", "PersistentVolumeClaim", "Service", "PodDisruptionBudget":
				item.ObjectKind, item.ObjectName, item.ObjectUID = ref.Kind, ref.Name, string(ref.UID)
			}
		}
		if e.Type == core.EventTypeNormal || e.Type == core.EventTypeWarning {
			item.Type = e.Type
		}
		diagnosticEventSummary(e, &item)
		entries = append(entries, eventEntry{item, at})
	}
	return entries
}

func diagnosticEventTime(e *core.Event) (time.Time, int) {
	if e.Series != nil {
		return e.Series.LastObservedTime.Time, max(1, int(e.Series.Count))
	}
	for _, at := range []time.Time{e.LastTimestamp.Time, e.EventTime.Time, e.FirstTimestamp.Time, e.CreationTimestamp.Time} {
		if !at.IsZero() {
			return at, max(1, int(e.Count))
		}
	}
	return time.Time{}, max(1, int(e.Count))
}

func diagnosticEventSummary(e *core.Event, out *client.OperationEvent) {
	controller := e.ReportingController
	if controller == "" {
		controller = e.Source.Component
	}
	scheduler := controller == "default-scheduler" || controller == "kubernetes.io/kube-scheduler"
	if scheduler && out.ObjectKind == "Pod" {
		out.Source = "Scheduler"
		switch e.Reason {
		case "FailedScheduling":
			out.Summary = "Scheduler could not place the pod."
			text := strings.ToLower(e.Message)
			for _, rule := range []struct{ token, code string }{
				{"insufficient cpu", "insufficient-cpu"},
				{"insufficient memory", "insufficient-memory"},
				{"insufficient ephemeral-storage", "insufficient-ephemeral-storage"},
				{"too many pods", "pod-slots"},
				{"node affinity/selector", "node-affinity"},
				{"untolerated taint", "taint"},
				{"node(s) were unschedulable", "cordoned"},
				{"unbound immediate persistentvolumeclaims", "storage"},
				{"volume node affinity conflict", "storage"},
				{"didn't have free ports", "host-ports"},
				{"pod topology spread constraints", "topology"},
			} {
				if strings.Contains(text, rule.token) && !slices.Contains(out.Codes, rule.code) {
					out.Codes = append(out.Codes, rule.code)
				}
			}
			return
		case "Scheduled":
			out.Summary = "Scheduler assigned the pod to a node."
			return
		}
	}
	switch e.Reason {
	case "FailedMount", "FailedAttachVolume", "FailedMapVolume":
		out.Summary = "Kubernetes reported a volume setup problem. Check the pod's storage claims and node."
	case "BackOff", "FailedToRetrieveImagePullSecret", "ErrImagePull", "ImagePullBackOff":
		out.Summary = "Kubernetes reported a retry or image retrieval problem. Check container status for the affected pod."
	case "Unhealthy":
		out.Summary = "Kubernetes reported an unsuccessful health probe."
	case "FailedCreate":
		out.Summary = "A controller reported a create failure. Check the workload and its namespace policies."
	case "Preempted", "Evicted":
		out.Summary = "Kubernetes reported a pod disruption."
	case "NodeNotReady":
		out.Summary = "Kubernetes reported a node became unready."
	default:
		out.Summary = "Kubernetes recorded an event."
	}
}
