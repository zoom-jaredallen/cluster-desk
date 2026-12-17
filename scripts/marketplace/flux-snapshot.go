// Collect the expected controller binding offline. No cluster access, writes
// or signing keys. The server verifies ownership, readiness and running image
// IDs independently on review and again on confirmation.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"

	a "clusterdesk.local/clusterdesk/sdk/marketplace/application"
	apps "k8s.io/api/apps/v1"
)

func main() {
	helm := flag.String("helm-image", "", "reviewed running helm-controller image ID")
	source := flag.String("source-image", "", "reviewed running source-controller image ID")
	flag.Parse()
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 4<<20+1))
	var list apps.DeploymentList
	if err != nil || len(raw) > 4<<20 || json.Unmarshal(raw, &list) != nil || len(list.Items) != 2 {
		fmt.Fprintln(os.Stderr, "Supply the two Flux Deployments as a JSON list")
		os.Exit(1)
	}
	var ids []string
	for i, name := range []string{"helm-controller", "source-controller"} {
		id := []string{*helm, *source}[i]
		pattern := "^ghcr[.]io/fluxcd/" + name + "@sha256:[0-9a-f]{64}$"
		for _, d := range list.Items {
			if d.Name == name && d.Namespace == "flux-system" && d.UID != "" && d.DeletionTimestamp == nil && regexp.MustCompile(pattern).MatchString(id) {
				ids = append(ids, id, string(d.UID), a.Digest(d.Spec))
			}
		}
		if len(ids) != 3*(i+1) {
			fmt.Fprintln(os.Stderr, "Verify the Flux controller identity and image digest")
			os.Exit(1)
		}
	}
	fmt.Println(a.Digest(ids))
}
