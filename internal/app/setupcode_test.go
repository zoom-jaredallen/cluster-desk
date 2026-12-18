package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func TestWelcomePathServesTheApplication(t *testing.T) {
	files := fstest.MapFS{"index.html": {Data: []byte("<html>desk</html>")}}
	for _, p := range []string{"/welcome", "/"} {
		w := httptest.NewRecorder()
		assets(files, nil).ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != 200 || !strings.Contains(w.Body.String(), "desk") {
			t.Fatalf("%s: %d %q", p, w.Code, w.Body.String())
		}
	}
	w := httptest.NewRecorder()
	assets(files, nil).ServeHTTP(w, httptest.NewRequest("GET", "/welcome/extra", nil))
	if w.Code != http.StatusNotFound {
		t.Fatal("unexpected path served", w.Code)
	}
}

type fakeIssuer struct{ codes []string }

func (f *fakeIssuer) Reissue() (string, error) {
	c := f.codes[0]
	f.codes = f.codes[1:]
	return c, nil
}

func TestSetupSocketIssuesALinkToThePodOnly(t *testing.T) {
	dir, err := os.MkdirTemp("", "cd")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "setup.sock")
	// A stale socket from a previous container is replaced.
	if err := os.WriteFile(sock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ready := make(chan error, 1)
	go func() {
		ready <- ServeSetupSocket(ctx, sock, &fakeIssuer{[]string{"cd-setup-AAAA-BBBB-CCCC-DDDD", ""}})
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if fi, e := os.Stat(sock); e == nil && fi.Mode()&os.ModeSocket != 0 {
			if fi.Mode().Perm() != 0o600 {
				t.Fatal("socket mode", fi.Mode().Perm())
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("socket not ready")
		}
		time.Sleep(10 * time.Millisecond)
	}
	msg, err := SetupLink(sock, "https://pi5.example.test/")
	if err != nil || msg != "https://pi5.example.test/welcome#code=cd-setup-AAAA-BBBB-CCCC-DDDD" {
		t.Fatal(msg, err)
	}
	if _, err := SetupLink(sock, "https://pi5.example.test"); err != ErrSetupComplete {
		t.Fatal("closed setup", err)
	}
	cancel()
	if err := <-ready; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(sock); !os.IsNotExist(err) {
		t.Fatal("socket left behind", err)
	}
}
