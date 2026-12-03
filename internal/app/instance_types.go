package app

import (
	"net/http"

	"clusterdesk.local/clusterdesk/internal/storage"
)

func (s *Server) instanceTypes(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	out, err := storage.InstanceTypes(r.Context(), c, s.Cluster.Base, r.PathValue("ns"))
	if err != nil {
		return err
	}
	output(w, http.StatusOK, out)
	return nil
}
