package app

import (
	"context"
	"net/http"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
)

type applicationUpdates interface {
	UpdatePlan(context.Context, client.ApplicationOperation) (client.ApplicationUpdatePlan, error)
}

// A historical operation alone cannot identify a running installation.
// Reobserve the exact owner, controller configuration and managed inventory
// before comparing the signed packages. This endpoint never dispatches.
func (e *installationEngine) updatePlan(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	w.Header().Set("Cache-Control", "private, no-store")
	id := r.PathValue("id")
	uids := r.URL.Query()["uid"]
	if len(id) != 32 || !batchID.MatchString(id) || len(uids) != 1 || uids[0] == "" {
		return kube.E(400, "Specify the operation and controller identity")
	}
	k := kube.NewClients(e.server.Cluster.Base, c)
	scope, err := e.scope(r, k)
	if err != nil {
		return err
	}
	rows, err := readApplications(e.server.Activity.db, scope, "", id)
	if err != nil {
		return storeError(err)
	}
	if len(rows) != 1 {
		return kube.E(404, "Installation record unavailable")
	}
	rec := rows[0]
	if rec.Operation.UID != uids[0] || rec.Operation.State == "superseded" || rec.Operation.Namespace != scope.Namespace {
		return kube.E(409, "Release identity changed")
	}
	observed, err := observeApplication(r.Context(), k, rec)
	if err != nil {
		return err
	}
	op := observed.Operation
	if op.State != "endpointsReady" || op.UID != uids[0] {
		return kube.E(409, "Check the current controller and service before planning an update")
	}
	if observed.observedService != "" {
		op.PrivateService = observed.observedService
		op.PrivatePort = &observed.HTTPPort
	}
	source, ok := e.resolver.(applicationUpdates)
	if !ok {
		return kube.E(503, "Update comparison unavailable")
	}
	plan, err := source.UpdatePlan(r.Context(), op)
	if err != nil {
		return kube.E(409, "Refresh the signed catalog and verify both package versions")
	}
	output(w, 200, plan)
	return nil
}
