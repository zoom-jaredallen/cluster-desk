package app

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
)

// Exercise the production UI against real review, profile, image and storage
// handlers. Keep this opt-in because Go-only builds do not require Chromium.
func TestAppearanceBrowser(t *testing.T) {
	if os.Getenv("CLUSTERDESK_BROWSER_TEST") != "1" {
		t.Skip("build web assets and enable CLUSTERDESK_BROWSER_TEST")
	}
	s := deskFixture(t)
	s.Files = os.DirFS("../../web/dist")
	server := httptest.NewServer(s.Handler())
	defer server.Close()
	cmd := exec.CommandContext(t.Context(), "node", "tests/appearance-publish.mjs", server.URL)
	cmd.Dir = "../../web"
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("appearance journey: %v\n%s", err, out)
	}
	t.Log(string(out))
}
