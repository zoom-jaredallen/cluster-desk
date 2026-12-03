package storage

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/internal/kube"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
	cdi "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
)

// Require an explicit registry tag or digest. CDI fetches the source inside the
// cluster, so deployments must also control importer egress and redirects.
var registryImage = regexp.MustCompile(`^(/[a-z0-9]+([._-]+[a-z0-9]+)*)+(:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}|@sha256:[0-9a-f]{64})$`)

func imageSource(kind, raw string) (*cdi.DataVolumeSource, error) {
	invalid := kube.E(400, "Use a public HTTP(S) image URL or docker:// registry image with a tag or SHA-256 digest. Omit credentials, queries and fragments.")
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || strings.ContainsAny(raw, "?#\\ \t\r\n") || u.User != nil || !kube.Name(strings.ToLower(u.Hostname())) || strings.HasSuffix(u.Host, ":") || len(u.Path) < 2 {
		return nil, invalid
	}
	if port := u.Port(); port != "" {
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return nil, invalid
		}
	}
	switch {
	case kind == "http" && (u.Scheme == "https" || u.Scheme == "http"):
		return &cdi.DataVolumeSource{HTTP: &cdi.DataVolumeSourceHTTP{URL: raw}}, nil
	case kind == "registry" && u.Scheme == "docker" && registryImage.MatchString(u.EscapedPath()):
		return &cdi.DataVolumeSource{Registry: &cdi.DataVolumeSourceRegistry{URL: &raw}}, nil
	}
	return nil, invalid
}

func ImportImage(ctx context.Context, c *http.Client, base, ns string, in client.DiskImport) (string, error) {
	if !validFormat(in.Format) {
		return "", kube.E(400, "Choose a disk image or ISO")
	}
	source, err := imageSource(in.Source, in.Url)
	if err != nil {
		return "", err
	}
	return newImage(ctx, c, base, ns, BlankCreate{in.Name, in.CapacityGiB, in.StorageClass, in.VolumeMode}, source, in.Format)
}

func CopyImage(ctx context.Context, c *http.Client, base, ns, name, format string, in client.DiskCopy) (string, error) {
	source := &cdi.DataVolumeSource{PVC: &cdi.DataVolumeSourcePVC{Namespace: ns, Name: name}}
	return newImage(ctx, c, base, ns, BlankCreate{in.Name, in.CapacityGiB, in.StorageClass, in.VolumeMode}, source, format)
}

func newImage(ctx context.Context, c *http.Client, base, ns string, target BlankCreate, source *cdi.DataVolumeSource, format string) (string, error) {
	spec, err := requestedStorage(target.Name, target.CapacityGiB, target.StorageClass, target.VolumeMode)
	if err != nil {
		return "", err
	}
	annotations := map[string]string{"clusterdesk.local/image": "true"}
	if validFormat(format) {
		annotations["clusterdesk.local/format"] = format
	}
	return createVolume(ctx, c, base, &cdi.DataVolume{ObjectMeta: meta.ObjectMeta{Name: target.Name, Namespace: ns, Annotations: annotations}, Spec: cdi.DataVolumeSpec{Storage: spec, Source: source}})
}
