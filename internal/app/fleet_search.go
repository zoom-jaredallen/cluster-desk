package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	apps "k8s.io/api/apps/v1"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	coreclient "k8s.io/client-go/kubernetes/typed/core/v1"
)

const (
	fleetSearchLimit      = 50
	fleetDeploymentPage   = 20
	fleetSearchScopeLimit = 4
	fleetNamespacePages   = 4
	fleetNamespacePage    = 100
)

var fleetDeployments = schema.GroupVersionResource{Group: "apps", Version: "v1", Resource: "deployments"}

type fleetSearchPosition struct {
	Scope      int    `json:"scope"`
	Cursor     string `json:"cursor,omitempty"`
	Offset     int    `json:"offset,omitempty"`
	Namespaces string `json:"namespaces,omitempty"`
	Snapshot   string `json:"snapshot,omitempty"`
	Incomplete bool   `json:"incomplete,omitempty"`
}

func (f *fleetReader) observe(s *Server, r *http.Request, h *http.Client, local fleetSite, kind string, query fleetQuery) (fleetObservation, error) {
	access, err := s.operationsAccess(r, query.namespace)
	if err != nil {
		return fleetObservation{}, err
	}
	clients := kube.NewClients(s.Cluster.Base, h)
	if kind == "summary" {
		if access.coverage != "cluster" || query.namespace != "" {
			return fleetObservation{State: "unknown", Partial: true, Message: "Cluster-wide evidence requires cluster-wide access."}, nil
		}
		return fleetSummary(r.Context(), clients)
	}
	if !s.Modules.Enabled("workloads") {
		return fleetObservation{}, kube.E(404, "Deployment inventory is disabled.")
	}
	binding := s.fleetCursorBinding(r, local, local, query, "search")
	var pos fleetSearchPosition
	if query.cursor != "" {
		if err := f.codec.open(query.cursor, binding, &pos); err != nil {
			return fleetObservation{}, err
		}
	}
	out, next, err := fleetSearch(r.Context(), clients, access.scopes, query.q, pos)
	if err != nil {
		return out, err
	}
	if next != nil {
		out.Cursor, err = f.codec.seal(*next, binding)
		if err != nil {
			return out, err
		}
		if len(out.Cursor) > fleetInnerCursorLimit {
			return fleetObservation{}, kube.E(502, "Deployment continuation exceeds the read limit.")
		}
		out.Partial = true
	}
	return out, nil
}

func fleetSearch(ctx context.Context, clients *kube.Clients, scopes []string, q string, pos fleetSearchPosition) (fleetObservation, *fleetSearchPosition, error) {
	out := fleetObservation{State: "ready"}
	if len(scopes) == 0 {
		return out, nil, kube.E(403, "This identity has no managed namespaces.")
	}
	if pos.Scope < 0 || pos.Scope >= len(scopes) || pos.Offset < 0 || pos.Offset > 8<<20 || len(pos.Cursor) > fleetKubeCursorLimit {
		return out, nil, kube.E(409, "The search scope changed. Start a new search.")
	}
	api, err := clients.CoreV1()
	if err != nil {
		return out, nil, err
	}
	var firstErr error
	readPage := false
	incomplete := pos.Incomplete
	for range fleetSearchScopeLimit {
		if ctx.Err() != nil || pos.Scope >= len(scopes) || len(out.Applications) == fleetSearchLimit {
			break
		}
		namespace := scopes[pos.Scope]
		uids, complete, err := fleetNamespaceUIDs(ctx, api, namespace)
		stamp := fleetStamp(uids)
		if pos.Namespaces != "" && (stamp != pos.Namespaces || err != nil) {
			var upstream *kube.Error
			if errors.As(kube.SDKError(err), &upstream) && upstream.Code != http.StatusNotFound {
				return out, nil, err
			}
			return out, nil, kube.E(409, "Namespace identity changed. Start a new search.")
		}
		var page fleetDeploymentProjection
		if err == nil {
			page, err = fleetDeploymentRows(ctx, clients, namespace, uids, q, pos)
		}
		if err != nil {
			if pos.Namespaces != "" {
				return out, nil, err
			}
			if firstErr == nil {
				firstErr = err
			}
			incomplete = true
		} else {
			readPage = true
			incomplete = incomplete || !complete || page.partial
			limit := fleetSearchLimit - len(out.Applications)
			if len(page.applications) > limit {
				out.Applications = append(out.Applications, page.applications[:limit]...)
				pos.Offset += limit
				pos.Namespaces = stamp
				// The same bounded upstream page can be read again only while its
				// identities and ordered projection have stayed unchanged.
				pos.Snapshot = page.stamp
				if pos.Snapshot == "" {
					pos.Snapshot = fleetStamp(page.applications)
				}
				break
			}
			out.Applications = append(out.Applications, page.applications...)
			if page.next != "" {
				pos = fleetSearchPosition{Scope: pos.Scope, Cursor: page.next, Namespaces: stamp}
				break
			}
		}
		pos = fleetSearchPosition{Scope: pos.Scope + 1}
	}
	if !readPage && firstErr != nil {
		return out, nil, firstErr
	}
	if !readPage && ctx.Err() != nil {
		return out, nil, ctx.Err()
	}
	out.ObservedAt = diagnosticStamp(time.Now())
	out.Partial = incomplete || ctx.Err() != nil
	if out.Partial {
		out.Message = "Some deployment evidence could not be verified."
	}
	if pos.Scope >= len(scopes) {
		return out, nil, nil
	}
	pos.Incomplete = incomplete
	return out, &pos, nil
}

func fleetNamespaceUIDs(ctx context.Context, api coreclient.CoreV1Interface, namespace string) (map[string]string, bool, error) {
	result := map[string]string{}
	valid := func(n *core.Namespace) bool {
		return kube.Label(n.Name) && diagnosticIdentity(n, "", namespace) && fleetIdentityField(string(n.UID)) && n.DeletionTimestamp == nil && n.Status.Phase != core.NamespaceTerminating
	}
	if namespace != "" {
		n, err := api.Namespaces().Get(ctx, namespace, meta.GetOptions{})
		if err != nil {
			return nil, false, err
		}
		if !valid(n) {
			return nil, false, kube.E(409, "Namespace identity is unavailable.")
		}
		result[n.Name] = string(n.UID)
		return result, true, nil
	}
	opts := meta.ListOptions{Limit: fleetNamespacePage}
	seen := map[string]bool{}
	for range fleetNamespacePages {
		page, err := api.Namespaces().List(ctx, opts)
		if err != nil {
			return nil, false, err
		}
		if page.Items == nil || len(page.Items) > fleetNamespacePage || seen[page.Continue] || len(page.Continue) > fleetKubeCursorLimit {
			return nil, false, kube.E(502, "Invalid namespace inventory page.")
		}
		for i := range page.Items {
			n := &page.Items[i]
			if !valid(n) || result[n.Name] != "" {
				return nil, false, kube.E(409, "Namespace inventory identity changed.")
			}
			result[n.Name] = string(n.UID)
		}
		if page.Continue == "" {
			return result, true, nil
		}
		seen[page.Continue], opts.Continue = true, page.Continue
	}
	return result, false, nil
}

// Only search results use this projection. Promotion reads the full object
// separately. Omitted replicas default to one while an explicit zero is valid.
type fleetDeployment struct {
	meta.ObjectMeta `json:"metadata"`
	Spec            struct {
		Replicas *int32 `json:"replicas"`
		Template struct {
			Spec struct {
				Containers []struct {
					Name  string `json:"name"`
					Image string `json:"image"`
				} `json:"containers"`
			} `json:"spec"`
		} `json:"template"`
	} `json:"spec"`
	Status apps.DeploymentStatus `json:"status"`
}

type fleetDeploymentProjection struct {
	applications []fleetApplication
	next, stamp  string
	partial      bool
}

func fleetDeploymentRows(ctx context.Context, clients *kube.Clients, namespace string, uids map[string]string, q string, pos fleetSearchPosition) (fleetDeploymentProjection, error) {
	var out fleetDeploymentProjection
	var list inventoryList[fleetDeployment]
	if err := clients.ListPage(ctx, fleetDeployments, namespace, pos.Cursor, fleetDeploymentPage, &list); err != nil {
		return out, err
	}
	if list.APIVersion != "apps/v1" || list.Kind != "DeploymentList" || list.Items == nil || len(list.Items) > fleetDeploymentPage ||
		len(list.Continue) > fleetKubeCursorLimit || list.Continue != "" && pos.Cursor == list.Continue {
		return out, kube.E(502, "Invalid Deployment inventory page.")
	}
	var rows []fleetApplication
	seen := map[string]bool{}
	for i := range list.Items {
		d := &list.Items[i]
		id := d.Namespace + "/" + d.Name
		if seen[id] || !kube.Label(d.Namespace) || namespace != "" && d.Namespace != namespace || !diagnosticIdentity(d, d.Namespace, "") {
			return out, kube.E(502, "Unexpected Deployment identity or scope.")
		}
		seen[id] = true
		nsUID := uids[d.Namespace]
		if nsUID == "" {
			out.partial = true
			continue
		}
		if d.DeletionTimestamp != nil {
			continue
		}
		var desired int32 = 1
		if d.Spec.Replicas != nil {
			desired = *d.Spec.Replicas
		}
		healthy := d.Generation > 0 && d.Status.ObservedGeneration >= d.Generation && d.Status.UpdatedReplicas == desired &&
			d.Status.AvailableReplicas >= desired && d.Status.ReadyReplicas >= desired
		containers := map[string]bool{}
		for _, container := range d.Spec.Template.Spec.Containers {
			row := fleetApplication{Namespace: d.Namespace, NamespaceUID: nsUID, Name: d.Name, UID: string(d.UID), ResourceVersion: d.ResourceVersion,
				Image: container.Image, Container: container.Name, Ready: d.Status.ReadyReplicas, Replicas: desired, Healthy: healthy}
			if containers[container.Name] {
				return out, kube.E(502, "Unexpected Deployment container identity.")
			}
			containers[container.Name] = true
			if !validFleetApplication(row) {
				out.partial = true
				continue
			}
			if matchFleetApplication(row, q) {
				rows = append(rows, row)
			}
		}
	}
	if pos.Snapshot != "" || len(rows) > fleetSearchLimit {
		out.stamp = fleetStamp(rows)
	}
	if pos.Offset > len(rows) || pos.Snapshot != "" && pos.Snapshot != out.stamp {
		return out, kube.E(409, "Deployment identities or revisions changed. Start a new search.")
	}
	out.applications, out.next = rows[pos.Offset:], list.Continue
	return out, nil
}

func fleetIdentityField(value string) bool {
	return len(value) > 0 && len(value) <= 128 && !strings.ContainsAny(value, "\x00\t\r\n /?#")
}

func validFleetApplication(app fleetApplication) bool {
	_, validImage := parseUpdateImage(app.Image)
	return kube.Label(app.Namespace) && kube.Name(app.Name) && kube.Label(app.Container) && fleetIdentityField(app.NamespaceUID) &&
		fleetIdentityField(app.UID) && fleetIdentityField(app.ResourceVersion) && validImage && app.Ready >= 0 && app.Replicas >= 0
}

func matchFleetApplication(app fleetApplication, q string) bool {
	return q == "" || strings.Contains(strings.ToLower(app.Namespace+"\n"+app.Name+"\n"+app.UID+"\n"+app.Container+"\n"+app.Image), q)
}

func fleetStamp(value any) string {
	data, _ := json.Marshal(value)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
