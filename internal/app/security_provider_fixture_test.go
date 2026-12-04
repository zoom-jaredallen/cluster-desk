package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
)

// Render disposable provider fixtures through the same policy compiler as a
// rollout. No cluster access is needed and existing files are never replaced.
func TestSecondaryProviderFixtures(t *testing.T) {
	dir := os.Getenv("CLUSTERDESK_PROVIDER_FIXTURES")
	if dir == "" {
		dir = t.TempDir()
	}
	web, reader := testGroup(), testGroup()
	reader.Id = "fedcba9876543210"
	reader.Name = "reader"
	targets := sgTargets{web.Id: {"lab": {"web"}}, reader.Id: {"lab": {"reader"}}}
	for _, direction := range []string{"Ingress", "Egress"} {
		g, peer := web, reader
		if direction == "Egress" {
			g, peer = reader, web
			g.Ingress = false
			g.Egress = true
		}
		for _, mode := range []string{"isolated", "peer"} {
			g.Rules = nil
			if mode == "peer" {
				g.Rules = []client.SGRule{{Direction: direction, Protocol: "TCP", Port: 8080, Peer: peer.Id}}
			}
			state := client.SGState{}
			policies := compileFor([]client.SGGroup{g}, targets, "qualification", &state, sgSecondary, "lab/lan")
			if len(policies) != 1 || len(state.Blockers) > 0 {
				t.Fatal(state)
			}
			for _, p := range policies {
				p.Kind = "MultiNetworkPolicy"
				p.APIVersion = sgMultiResource.GroupVersion().String()
				p.Annotations[sgFor] = "lan"
				p.Name = multiName(g.Id, "fixture")
				f, err := os.OpenFile(filepath.Join(dir, direction+"-"+mode+".json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
				if err != nil {
					t.Fatal(err)
				}
				err = json.NewEncoder(f).Encode(p)
				if e := f.Close(); e != nil {
					t.Fatal(e)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
