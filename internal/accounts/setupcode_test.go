package accounts

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestOpenSetupNeedsNoCodeForThirtyMinutesPerStart(t *testing.T) {
	db := memory(t)
	s, c := service(t, db, nil)
	if st := s.State(); st.Access != "code" {
		t.Fatal("setup without a window must ask for a code", st)
	}
	s.OpenSetup(30 * time.Minute)
	if st := s.State(); !st.Required || st.Access != "open" {
		t.Fatal("open window", st)
	}
	c.advance(31 * time.Minute)
	if st := s.State(); st.Access != "expired" {
		t.Fatal("window must close", st)
	}
	if _, e := s.Setup("", "admin", good); !errors.Is(e, ErrSetupExpired) {
		t.Fatal("setup after the window", e)
	}
	// A restart opens a fresh window while no account exists.
	s2, c2 := service(t, db, nil)
	c2.t = c.t
	s2.OpenSetup(30 * time.Minute)
	r := check(s2.Setup("", "admin", good))(t)
	if r.Role != "administrator" {
		t.Fatal("role", r.Role)
	}
	if _, e := s2.Setup("", "second", good); !errors.Is(e, ErrSetupClosed) {
		t.Fatal("second open setup", e)
	}
	// After the first account, a restart opens nothing.
	s3, _ := service(t, db, nil)
	s3.OpenSetup(30 * time.Minute)
	if st := s3.State(); st.Required || st.Access != "" {
		t.Fatal("setup reopened with an account", st)
	}
}

func TestOpenSetupNeverResetsAPassword(t *testing.T) {
	s, _ := service(t, memory(t), nil)
	s.OpenSetup(30 * time.Minute)
	check(s.Setup("", "admin", good))(t)
	reset := check(s.Prepare("admin"))(t)
	if st := s.State(); st.Access != "code" || st.Reset != "admin" {
		t.Fatal("reset must ask for its code", st)
	}
	if _, e := s.Setup("", "admin", good+" 2"); !errors.Is(e, ErrToken) {
		t.Fatal("reset without its code", e)
	}
	check(s.Setup(reset, "admin", good+" 2"))(t)
}

func TestReissueReplacesTheOpenCode(t *testing.T) {
	s, _ := service(t, memory(t), nil)
	first := check(s.Prepare(""))(t)
	fresh := check(s.Reissue())(t)
	if !strings.HasPrefix(fresh, "cd-setup-") || fresh == first {
		t.Fatal("reissued code", fresh)
	}
	if _, e := s.Setup(first, "admin", good); !errors.Is(e, ErrToken) {
		t.Fatal("replaced code still works", e)
	}
	check(s.Setup(fresh, "admin", good))(t)
	if code := check(s.Reissue())(t); code != "" {
		t.Fatal("code issued after setup", code)
	}

	// A pending administrator reset keeps its target account.
	check(s.Prepare("admin"))(t)
	reset := check(s.Reissue())(t)
	if reset == "" || s.State().Reset != "admin" {
		t.Fatal("reset not reissued", s.State())
	}
	if _, e := s.Setup(reset, "other", good+" 2"); !errors.Is(e, ErrUsername) {
		t.Fatal("reset code reached another account", e)
	}
	check(s.Setup(reset, "admin", good+" 2"))(t)
}
