package app

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
)

// Only list and launcher requests may share a live namespace identity.
// The handler owns the table and binds each read to the caller and write generation.
type namespaceCheckKey struct{}
type namespaceCheck struct {
	reads *activeReads[applicationScope]
	key   readScope
}

// A scoped launcher read must enforce the same live identity and release
// uniqueness as GET /namespaces/{ns}/management/app-installs, even when
// the journal contains no records for the selected namespace.
func (e *installationEngine) scopedInstallations(r *http.Request, k *kube.Clients, ns string) ([]applicationRecord, error) {
	request := r.Clone(r.Context())
	request.SetPathValue("ns", ns)
	scope, err := e.scope(request, k)
	if err != nil {
		return nil, err
	}
	rows, err := readApplications(e.server.Activity.db, scope, "", "")
	if err != nil {
		return nil, err
	}
	slices.SortFunc(rows, func(a, b applicationRecord) int {
		return cmp.Compare(a.Operation.Name, b.Operation.Name)
	})
	return rows, nil
}

// A journal listing is an observation, never authority to mutate a release.
// Read the store once, then check only relevant namespace identities outside
// the transaction. A replacement namespace must never inherit the old records.
func (e *installationEngine) accessibleApplications(r *http.Request, k *kube.Clients, include func(applicationRecord) bool) ([]applicationRecord, bool, error) {
	s := e.server
	if s.Mode != "local" && (s.Mode != "managed" || s.Managed == nil || s.principal(r).role != "administrator") {
		return nil, false, kube.E(403, "Application inventory is unavailable for this scope.")
	}
	if s.ClusterName == "" || s.Activity == nil || s.Activity.db == nil || s.Activity.path == "" {
		return nil, false, kube.E(503, "A persistent installation journal and cluster identity are required")
	}
	actor := s.principal(r).actor
	viewer := applicationScope{Cluster: s.ClusterName, Actor: actor, Mode: s.Mode}
	rows, err := currentApplications(s.Activity.db, viewer, func(rec applicationRecord) bool {
		scope := rec.Scope
		ns := scope.Namespace
		return scope.Actor == actor && scope.Cluster == s.ClusterName && scope.Mode == s.Mode &&
			rec.Operation.Namespace == ns && kube.Label(ns) && !reservedNamespace(ns) &&
			(s.Mode == "local" || s.managesNamespace(r, ns)) && (include == nil || include(rec))
	})
	if err != nil {
		return nil, false, storeError(err)
	}
	slices.SortFunc(rows, func(a, b applicationRecord) int {
		return cmp.Or(cmp.Compare(a.Scope.Namespace, b.Scope.Namespace), cmp.Compare(a.Operation.Name, b.Operation.Name))
	})
	type lookup struct {
		scope applicationScope
		err   error
	}
	checks := map[string]*lookup{}
	var group sync.WaitGroup
	slots := make(chan struct{}, 4)
	for _, row := range rows {
		ns := row.Scope.Namespace
		if checks[ns] != nil || len(checks) >= maxLauncherItems || r.Context().Err() != nil {
			continue
		}
		check := &lookup{}
		checks[ns] = check
		slots <- struct{}{}
		group.Go(func() {
			defer func() { <-slots }()
			request := r.Clone(r.Context())
			request.SetPathValue("ns", ns)
			check.scope, check.err = e.scope(request, k)
		})
	}
	group.Wait()
	partial := false
	verified := slices.DeleteFunc(rows, func(row applicationRecord) bool {
		check := checks[row.Scope.Namespace]
		if check != nil && check.err != nil && applicationDiscoveryFailure(check.err).State == a.Missing {
			return true // A deleted namespace has no current installations.
		}
		if check == nil || check.err != nil {
			partial = true
			return true
		}
		return check.scope != row.Scope
	})
	return verified, partial, nil
}

func (e *installationEngine) inventory(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	rows, partial, err := e.accessibleApplications(r.WithContext(ctx), kube.NewClients(e.server.Cluster.Base, c), nil)
	if err != nil {
		return err
	}
	output(w, 200, e.presentInstallations(rows, partial))
	return nil
}

func (e *installationEngine) presentInstallations(rows []applicationRecord, partial bool) *client.ApplicationOperations {
	out := client.ApplicationOperations{Items: make([]client.ApplicationOperation, 0, len(rows)), Partial: &partial}
	for _, row := range rows {
		out.Items = append(out.Items, row.inventoryOperation())
	}
	if e.server.Modules.ApplicationCatalogMounted() {
		e.server.Modules.ApplicationDiscovery().PresentInstallations(out.Items)
	}
	return &out
}

// The reviewed profile determines the label, never the destination. Service
// identities and private ports are available only on a live operation read.
func (row applicationRecord) inventoryOperation() client.ApplicationOperation {
	op := row.Operation
	if op.State == "endpointsReady" && op.UID != "" {
		op.AccessKind = "client"
		if row.HTTPPort > 0 && row.HTTPPort <= 65535 {
			op.AccessKind = "web"
		}
	}
	return op
}
