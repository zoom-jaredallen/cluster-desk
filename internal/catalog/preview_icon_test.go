package catalog

import (
	"clusterdesk.local/clusterdesk/api/client"
	"testing"
)

func TestPreviewIconWithLocalApproval(t *testing.T) {
	for _, tc := range []struct{ label, published, local, want string }{
		{"published artwork wins", hash([]byte("published")), hash([]byte("local")), hash([]byte("published"))},
		{"local fallback", "", hash([]byte("local")), hash([]byte("local"))},
		{"empty local artwork", hash([]byte("published")), "", hash([]byte("published"))},
	} {
		t.Run(tc.label, func(t *testing.T) {
			row := client.ApplicationSummary{Id: "memos", Version: "1.0.0", Digest: hash([]byte("pkg")), IconDigest: tc.published, Publisher: "cluster-desk", Repository: "preview"}
			mirror := row
			mirror.IconDigest = tc.local
			mirror.Repository = "lab"
			mirror.Publisher = "cluster-desk-lab"
			host := NewDiscovery(nil)
			central := &source{rows: []client.ApplicationSummary{row}, history: map[string][]client.ApplicationVersion{"memos": {{Version: row.Version, Digest: row.Digest}}}}
			feed := previewFeed{host: host, source: central}
			local := &source{rows: []client.ApplicationSummary{mirror}}
			local.root.Publisher = mirror.Publisher
			feed.merge(&directoryState{sources: map[string]*source{"lab": local}})
			state := host.current()
			for _, repo := range []string{"preview", "lab"} {
				if got := state.sources[repo].rows[0].IconDigest; got != tc.want || state.icons[got] == nil {
					t.Fatalf("%s lost approved artwork, got %q", repo, got)
				}
			}
			if central.rows[0].IconDigest != tc.published || local.rows[0].IconDigest != tc.local {
				t.Fatal("merge mutated an input")
			}
		})
	}
}
