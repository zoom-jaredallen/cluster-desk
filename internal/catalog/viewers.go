package catalog

import (
	"embed"
	"errors"
	"io/fs"
	"strings"
	"sync"

	"clusterdesk.local/clusterdesk/api/client"
	"clusterdesk.local/clusterdesk/sdk/viewer"
)

// These offers never establish trust for installation.
//
//go:embed viewers/*
var offers embed.FS

var verifiedOffers = sync.OnceValues(func() ([]client.ExtensionOffer, error) {
	pem, err := offers.ReadFile("viewers/public.pem")
	if err != nil {
		return nil, err
	}
	key, err := viewer.ParsePublicKey(pem)
	if err != nil {
		return nil, err
	}
	paths, err := fs.Glob(offers, "viewers/*.json")
	if err != nil {
		return nil, err
	}
	out := []client.ExtensionOffer{}
	for i := len(paths) - 1; i >= 0; i-- {
		path := paths[i]
		data, err := offers.ReadFile(path)
		if err != nil {
			return nil, err
		}
		sig, err := offers.ReadFile(path + ".sig")
		if err != nil {
			return nil, err
		}
		if err := viewer.Verify(data, string(sig), key); err != nil {
			return nil, err
		}
		report, err := viewer.Inspect(data)
		if err != nil || path != "viewers/"+report.Name+"-"+report.Version+".json" {
			return nil, errors.New("inconsistent viewer offer")
		}
		kinds := []string{}
		for _, req := range report.Requirements {
			kinds = append(kinds, req.Kind)
		}
		out = append(out, client.ExtensionOffer{Name: report.Name, Version: report.Version, Description: "Inspect " + strings.Join(kinds, ", ") + " resources.", Manifest: string(data), Signature: string(sig), Signer: viewer.Fingerprint(key)})
	}
	return out, nil
})

func ViewerOffers() []client.ExtensionOffer { v, _ := verifiedOffers(); return v }
