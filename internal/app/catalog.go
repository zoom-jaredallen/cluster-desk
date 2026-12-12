package app

import (
	"net/http"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/catalog"
)

func (s *Server) catalogPlan(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	p, err := catalog.Preview(r.Context(), c, s.Cluster.Base, r.PathValue("package"))
	if err != nil {
		return err
	}
	var install *client.PackageInstallation
	if p.Package == "cert-manager" && s.canInstall(r) {
		install = s.installReview(r, c, p)
		p.MaintenanceAvailable = maintenanceEligible(p) && installerSocket(s.Installer.socket) && (install == nil || install.State == "review" || install.State == "ready")
	}
	output(w, 200, struct {
		catalog.Plan
		Installation *client.PackageInstallation `json:"installation,omitempty"`
	}{p, install})
	return nil
}
