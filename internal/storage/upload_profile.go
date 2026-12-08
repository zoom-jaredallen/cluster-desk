package storage

import (
	"context"
	"net/http"

	"clusterdesk.local/clusterdesk/internal/kube"
	core "k8s.io/api/core/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	cdi "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

// CDI uses the first property set for a claim with neither mode specified.
// Recognition describes the provisioner, not the usability of explicit defaults.
type UploadDefaults struct {
	State       string                            `json:"state"`
	VolumeMode  string                            `json:"volumeMode,omitempty"`
	AccessModes []core.PersistentVolumeAccessMode `json:"accessModes,omitempty"`
}

func uploadDefaults(p *cdi.StorageProfile) UploadDefaults {
	missing := UploadDefaults{State: "missing"}
	if p == nil || p.DeletionTimestamp != nil || len(p.Status.ClaimPropertySets) == 0 {
		return missing
	}
	first := p.Status.ClaimPropertySets[0]
	if first.VolumeMode == nil || (*first.VolumeMode != core.PersistentVolumeFilesystem && *first.VolumeMode != core.PersistentVolumeBlock) {
		return missing
	}
	writable := false
	for _, m := range first.AccessModes {
		switch m {
		case core.ReadWriteOnce, core.ReadWriteMany, core.ReadWriteOncePod:
			writable = true
		case core.ReadOnlyMany:
		default:
			return missing
		}
	}
	if !writable {
		return missing
	}
	return UploadDefaults{State: "ready", VolumeMode: string(*first.VolumeMode), AccessModes: first.AccessModes}
}

// Profile visibility is optional. A restricted caller can still create an
// explicit single-writer upload without cluster-wide discovery privileges.
func AddUploadDefaults(ctx context.Context, c *http.Client, base string, classes []StorageClassInfo) {
	if len(classes) == 0 {
		return
	}
	for i := range classes {
		classes[i].UploadDefaults = &UploadDefaults{State: "unavailable"}
	}
	api, err := kube.CDI(base, c)
	if err != nil {
		return
	}
	profiles := map[string]UploadDefaults{}
	opts := meta.ListOptions{Limit: 250}
	for {
		page, err := api.StorageProfiles().List(ctx, opts)
		if err != nil {
			return
		}
		for i := range page.Items {
			p := &page.Items[i]
			profiles[p.Name] = uploadDefaults(p)
		}
		if page.Continue == "" {
			break
		}
		if page.Continue == opts.Continue {
			return
		}
		opts.Continue = page.Continue
	}
	for i := range classes {
		d, ok := profiles[classes[i].Name]
		if !ok {
			d.State = "missing"
		}
		classes[i].UploadDefaults = &d
	}
}

// Resolve again on submission and pin the reviewed class and both modes in
// the DataVolume. Never create an unusable target and wait for a missing PVC.
func resolveUploadDefaults(ctx context.Context, c *http.Client, base string, s *cdi.StorageSpec) error {
	if s.VolumeMode != nil {
		return nil
	}
	if s.StorageClassName == nil {
		classes, err := StorageClasses(ctx, c, base)
		if err != nil {
			return kube.E(409, "Choose a storage class or an explicit volume mode. Cluster defaults could not be verified.")
		}
		name := ""
		for _, sc := range classes {
			if sc.IsDefault {
				if name != "" {
					return kube.E(409, "Multiple default storage classes exist. Select one for this upload.")
				}
				name = sc.Name
			}
		}
		if name == "" {
			return kube.E(409, "Select a storage class before using its CDI defaults.")
		}
		s.StorageClassName = &name
	}
	name := *s.StorageClassName
	api, err := kube.CDI(base, c)
	if err != nil {
		return err
	}
	p, err := api.StorageProfiles().Get(ctx, name, meta.GetOptions{})
	if err != nil || p.Name != name {
		return kube.E(409, "Cannot verify the CDI StorageProfile for "+name+". Choose an explicit filesystem or block mode supported by this class.")
	}
	d := uploadDefaults(p)
	if d.State != "ready" {
		return kube.E(409, "CDI StorageProfile "+name+" has no usable volume and writable access defaults. Choose an explicit mode or configure claimPropertySets.")
	}
	mode := core.PersistentVolumeMode(d.VolumeMode)
	s.VolumeMode = &mode
	s.AccessModes = d.AccessModes
	return nil
}
