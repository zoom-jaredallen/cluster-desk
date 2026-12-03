package app

import (
	"net/http"

	"clusterdesk.local/clusterdesk/internal/catalog"
)

func (s *Server) catalogPlan(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	p, err := catalog.Preview(r.Context(), c, s.Cluster.Base, r.PathValue("package"))
	if err != nil {
		return err
	}
	output(w, 200, p)
	return nil
}
