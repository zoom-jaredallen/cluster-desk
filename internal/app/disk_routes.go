package app

import (
	"context"
	"net/http"
	"time"

	"clusterdesk.local/clusterdesk/internal/kube"
	"clusterdesk.local/clusterdesk/internal/storage"
)

func (s *Server) registerDiskTransfers(diskRoute, vmDiskRoute registerAction) {
	slot := make(chan struct{}, 1)
	diskRoute("GET /api/v1/placement/nodes/{name}", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		result, err := storage.ReviewNode(r.Context(), c, s.Cluster.Base, r.PathValue("name"))
		if err == nil {
			output(w, 200, result)
		}
		return err
	})
	diskRoute("POST /api/v1/namespaces/{ns}/uploads/{name}/bind", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		var in storage.BindRequest
		if err := decode(w, r, &in); err != nil {
			return err
		}
		result, err := storage.BindUpload(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"), in)
		if err == nil {
			output(w, http.StatusAccepted, result)
		}
		return err
	})
	vmDiskRoute("GET /api/v1/namespaces/{ns}/disks/{name}/boot-placement", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		p, err := storage.DiskPlacement(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"))
		if err != nil {
			return err
		}
		output(w, 200, p)
		return nil
	})
	vmDiskRoute("POST /api/v1/namespaces/{ns}/vms", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		var in storage.VMCreate
		if err := decode(w, r, &in); err != nil {
			return err
		}
		ns := r.PathValue("ns")
		uid, err := storage.CreateVMWithUID(r.Context(), c, s.Cluster.Base, ns, in)
		if err != nil {
			return err
		}
		created(w, in.Name)
		output(w, 201, map[string]string{"name": in.Name, "namespace": ns, "uid": uid})
		return nil
	})
	diskRoute("POST /api/v1/namespaces/{ns}/uploads", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		var in storage.Create
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if s.Proxy == nil {
			return kube.E(503, "CDI upload proxy is not configured")
		}
		ns := r.PathValue("ns")
		uid, err := storage.Start(r.Context(), c, s.Cluster.Base, ns, in)
		if err != nil {
			return err
		}
		created(w, in.Name)
		output(w, 201, map[string]string{"name": in.Name, "namespace": ns, "uid": uid})
		return nil
	})
	diskRoute("GET /api/v1/namespaces/{ns}/uploads/{name}", false, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		s, err := storage.State(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"))
		if err == nil {
			output(w, 200, s)
		}
		return err
	})
	diskRoute("DELETE /api/v1/namespaces/{ns}/uploads/{name}", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			return kube.E(409, "Wait for the active transfer to finish")
		}
		if err := storage.Discard(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"), r.Header.Get("X-ClusterDesk-Disk-UID")); err != nil {
			return err
		}
		w.WriteHeader(http.StatusAccepted)
		return nil
	})
	diskRoute("POST /api/v1/namespaces/{ns}/uploads/{name}/content", true, s.uploadContent(slot))
	diskRoute("GET /api/v1/storage-classes", false, s.storageClasses)
	diskRoute("POST /api/v1/namespaces/{ns}/imports", true, s.importDisk)
	diskRoute("GET /api/v1/namespaces/{ns}/disks/{name}/management", false, s.manageDisk)
	diskRoute("PATCH /api/v1/namespaces/{ns}/disks/{name}/management", true, s.manageDisk)
	diskRoute("DELETE /api/v1/namespaces/{ns}/disks/{name}/management", true, s.manageDisk)
	diskRoute("POST /api/v1/namespaces/{ns}/disks/{name}/copies", true, s.manageDisk)
	diskRoute("POST /api/v1/namespaces/{ns}/disks", true, s.createBlank)
	vmDiskRoute("POST /api/v1/namespaces/{ns}/vms/{name}/detachments", true, s.detachDisk)
	vmDiskRoute("POST /api/v1/namespaces/{ns}/vms/{name}/attachments", true, func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		var in storage.Attachment
		if err := decode(w, r, &in); err != nil {
			return err
		}
		if err := storage.Attach(r.Context(), c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"), in); err != nil {
			return err
		}
		w.WriteHeader(204)
		return nil
	})
}

func (s *Server) uploadContent(slot chan struct{}) apiAction {
	return func(w http.ResponseWriter, r *http.Request, c *http.Client) error {
		select {
		case slot <- struct{}{}:
			defer func() { <-slot }()
		default:
			return kube.E(429, "Another transfer is active")
		}
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Hour)
		defer cancel()
		proxy := s.Proxy
		if s.SignerNamespace != "" {
			var err error
			proxy, err = proxy.WithSigner(ctx, c, s.Cluster.Base, s.SignerNamespace)
			if err != nil {
				return err
			}
			defer proxy.Client.CloseIdleConnections()
		}
		if err := proxy.Stream(ctx, c, s.Cluster.Base, r.PathValue("ns"), r.PathValue("name"), r.Header.Get("X-ClusterDesk-Disk-UID"), r.Body, r.ContentLength); err != nil {
			return err
		}
		output(w, 202, map[string]string{"status": "Accepted"})
		return nil
	}
}
