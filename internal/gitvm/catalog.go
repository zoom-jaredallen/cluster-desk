package gitvm

import (
	"strings"

	"go.yaml.in/yaml/v3"
)

// DirectControllerFile rejects overlays and generated inputs. The only
// writable target is the exact curated file in the owning source root.
func DirectControllerFile(content string) bool {
	n, err := parse(content)
	if err != nil || text(n, "kind") != "Kustomization" || text(n, "apiVersion") != "kustomize.config.k8s.io/v1beta1" || len(n.Content) != 6 {
		return false
	}
	res := field(n, "resources")
	if res.Kind != yaml.SequenceNode || len(res.Content) != 1 {
		return false
	}
	file := res.Content[0]
	return file.Kind == yaml.ScalarNode && strings.TrimPrefix(file.Value, "./") == "cert-manager.yaml"
}
