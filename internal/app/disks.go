package app

import (
	"net/http"

	"clusterdesk.local/clusterdesk/internal/storage"
)

func (s *Server) storageClasses(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	classes, err := storage.StorageClasses(r.Context(), c, s.Cluster.Base)
	if err == nil {
		if r.URL.Query().Get("profiles") == "true" {
			storage.AddUploadDefaults(r.Context(), c, s.Cluster.Base, classes)
		}
		output(w, http.StatusOK, map[string]any{"items": classes})
	}
	return err
}

func (s *Server) createBlank(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	var in storage.BlankCreate
	if err := decode(w, r, &in); err != nil {
		return err
	}
	ns := r.PathValue("ns")
	uid, err := storage.CreateBlank(r.Context(), c, s.Cluster.Base, ns, in)
	if err == nil {
		created(w, in.Name)
		output(w, http.StatusCreated, map[string]string{"namespace": ns, "name": in.Name, "uid": uid})
	}
	return err
}

func (s *Server) detachDisk(w http.ResponseWriter, r *http.Request, c *http.Client) error {
	var in storage.Detachment
	if err := decode(w, r, &in); err != nil {
		return err
	}
	if err := storage.Detach(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"), in); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
