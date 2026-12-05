package catalog

import (
	_ "embed"

	"clusterdesk.local/clusterdesk/api/client"
)

// These are offers, never an installed trust root. Changing a single byte
// invalidates the detached signature. The integration test checks both offers
// against the separately distributed public.pem through the review endpoint.
const viewerSigner = "a20b19dfc8030cea4c31db4cc2b337fd80b0766a9c7f0e0a127b5e1c438a597e"

//go:embed viewers/flux-sources-1.0.0.json
var gitViewer string

//go:embed viewers/flux-sources-1.0.0.json.sig
var gitSignature string

//go:embed viewers/flux-sources-1.1.0.json
var sourcesViewer string

//go:embed viewers/flux-sources-1.1.0.json.sig
var sourcesSignature string

func ViewerOffers() []client.ExtensionOffer {
	return []client.ExtensionOffer{
		{Name: "flux-sources", Version: "1.1.0", Description: "Inspect readiness and refresh intervals for Flux Git and OCI repositories.", Manifest: sourcesViewer, Signature: sourcesSignature, Signer: viewerSigner},
		{Name: "flux-sources", Version: "1.0.0", Description: "Inspect readiness and refresh intervals for Flux Git repositories.", Manifest: gitViewer, Signature: gitSignature, Signer: viewerSigner},
	}
}
