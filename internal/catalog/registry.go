package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const previewRepo = "zoom-jaredallen/cluster-desk-apps"
const previewBase = "https://ghcr.io/v2/" + previewRepo
const ociManifest = "application/vnd.oci.image.manifest.v1+json"

func registryRead(ctx context.Context, url, token string, limit int64) ([]byte, error) {
	c := http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		req.Header.Del("Authorization")
		if len(via) > 2 || !strings.HasPrefix(url, previewBase+"/blobs/") || req.URL.Scheme != "https" || req.URL.Host != "pkg-containers.githubusercontent.com" || req.URL.User != nil {
			return ErrSource
		}
		return nil
	}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, ErrSource
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if strings.Contains(url, "/manifests/") {
		req.Header.Set("Accept", ociManifest)
	}
	resp, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("registry request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("registry HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(data) == 0 || int64(len(data)) > limit {
		return nil, ErrSource
	}
	return data, nil
}

type registryReader func(context.Context, string, string, int64) ([]byte, error)

func fetchPreview(ctx context.Context) ([]byte, error) {
	return previewLayer(ctx, registryRead, nil)
}

// A nil layer is returned only after the caller confirms that the exact
// descriptor is already available from its verified snapshot.
func previewLayer(ctx context.Context, read registryReader, available func(string, int64) bool) ([]byte, error) {
	data, err := read(ctx, "https://ghcr.io/token?service=ghcr.io&scope=repository:"+previewRepo+":pull", "", 16<<10)
	if err != nil {
		return nil, err
	}
	var auth struct{ Token string }
	if json.Unmarshal(data, &auth) != nil || auth.Token == "" {
		return nil, ErrSource
	}
	data, err = read(ctx, previewBase+"/manifests/preview", auth.Token, 64<<10)
	if err != nil {
		return nil, err
	}
	var manifest struct {
		SchemaVersion           int
		MediaType, ArtifactType string
		Layers                  []struct {
			MediaType, Digest string
			Size              int64
		}
	}
	if json.Unmarshal(data, &manifest) != nil || manifest.SchemaVersion != 2 || manifest.MediaType != ociManifest || manifest.ArtifactType != "application/vnd.clusterdesk.catalog.v1" || len(manifest.Layers) != 1 {
		return nil, ErrSource
	}
	layer := manifest.Layers[0]
	if layer.MediaType != "application/vnd.clusterdesk.preview.v1+json" || !sumID.MatchString(layer.Digest) || layer.Size < 1 || layer.Size > previewLimit {
		return nil, ErrSource
	}
	if available != nil && available(layer.Digest, layer.Size) {
		return nil, nil
	}
	data, err = read(ctx, previewBase+"/blobs/"+layer.Digest, auth.Token, layer.Size)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != layer.Size || hash(data) != layer.Digest {
		return nil, ErrSource
	}
	return data, nil
}
