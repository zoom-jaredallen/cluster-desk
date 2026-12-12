package catalog

import (
	"encoding/json"
	"errors"
	"strings"
)

// GitPins is the direct-file counterpart of a reviewed Flux maintenance patch.
// Accept only the exact signed declaration or its known six-pin predecessor.
// Return only public pin summaries for the browser, never repository text.
func GitPins(file, action string) (next, before, after string, err error) {
	deny := errors.New("The Git file is not the direct curated cert-manager declaration at the reviewed version. Review the generated patches manually.")
	idx, e := currentIndex()
	if e != nil || idx.Entries[0].Version != "v1.21.3" || hash(previousValues) != "sha256:"+previousHash {
		return "", "", "", deny
	}
	entry := idx.Entries[0]
	type component struct{ Image Image }
	var old struct {
		Image                                            Image
		Webhook, Cainjector, StartupAPICheck, ACMESolver component
	}
	if json.Unmarshal(previousValues, &old) != nil || len(entry.Images) != 5 {
		return "", "", "", deny
	}
	byName := map[string]string{}
	for _, pin := range []Image{old.Image, old.Webhook.Image, old.Cainjector.Image, old.StartupAPICheck.Image, old.ACMESolver.Image} {
		byName[pin.Repository] = pin.Digest
	}
	previous := idx.manifest
	var currentPins, previousPins []string
	for _, image := range append([]Image{{Repository: "chart", Digest: entry.ChartDigest}}, entry.Images...) {
		target := byName[image.Repository]
		if image.Repository == "chart" {
			target = previousDigest
		}
		if target == "" || strings.Count(previous, image.Digest) != 1 {
			return "", "", "", deny
		}
		previous = strings.Replace(previous, image.Digest, target, 1)
		currentPins = append(currentPins, image.Repository+" "+image.Digest)
		previousPins = append(previousPins, image.Repository+" "+target)
	}
	currentSummary, previousSummary := strings.Join(currentPins, "\n"), strings.Join(previousPins, "\n")
	switch {
	case file == idx.manifest && action == "rollback":
		return previous, currentSummary, previousSummary, nil
	case file == previous && action == "upgrade":
		return idx.manifest, previousSummary, currentSummary, nil
	}
	return "", "", "", deny
}
