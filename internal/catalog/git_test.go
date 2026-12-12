package catalog

import (
	"strings"
	"testing"
)

func TestGitPinsRoundTrip(t *testing.T) {
	idx, err := currentIndex()
	if err != nil {
		t.Fatal(err)
	}
	current := idx.manifest
	previous, before, after, err := GitPins(current, "rollback")
	if err != nil || !strings.Contains(previous, previousDigest) || strings.Contains(previous, idx.Entries[0].ChartDigest) || strings.Count(before, "sha256:") != 6 || strings.Count(after, "sha256:") != 6 {
		t.Fatal(err, before, after)
	}
	for _, image := range idx.Entries[0].Images {
		if strings.Contains(previous, image.Digest) {
			t.Error("unchanged image pin")
		}
	}
	got, a, b, err := GitPins(previous, "upgrade")
	if err != nil || got != current || a != after || b != before {
		t.Fatal("upgrade did not restore the signed original", err)
	}
	for _, tc := range [][2]string{{current, "upgrade"}, {previous, "rollback"}, {current, "remove"}, {current + "# private contents", "rollback"}, {strings.Replace(current, idx.Entries[0].Images[3].Digest, "stale", 1), "rollback"}} {
		if next, a, b, e := GitPins(tc[0], tc[1]); e == nil || next+a+b != "" || strings.Contains(e.Error(), "private contents") {
			t.Fatal("accepted or exposed an unreviewed manifest")
		}
	}
}
