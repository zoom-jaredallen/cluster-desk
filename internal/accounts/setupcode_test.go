package accounts

import (
	"errors"
	"strings"
	"testing"
	"time"
)

const chartCode = "cd-setup-7Q4M-X2KD-L8PW-3VNC"

func TestAdoptedChartCodeWorksOnceAndNeverReturns(t *testing.T) {
	db := memory(t)
	s, c := service(t, db, nil)
	if _, e := s.Adopt("not-a-sha256"); e == nil {
		t.Fatal("malformed hash adopted")
	}
	if !check(s.Adopt(digest(chartCode)))(t) {
		t.Fatal("first adoption refused")
	}
	// A restart adopts nothing and keeps the original expiry.
	c.advance(20 * time.Minute)
	s2, c2 := service(t, db, nil)
	c2.t = c.t
	if check(s2.Adopt(digest(chartCode)))(t) {
		t.Fatal("same chart code adopted twice")
	}
	c2.advance(11 * time.Minute)
	if _, e := s2.Setup(chartCode, "admin", good); !errors.Is(e, ErrToken) {
		t.Fatal("chart code outlived its first adoption", e)
	}

	s3, _ := service(t, memory(t), nil)
	check(s3.Adopt(digest(chartCode)))(t)
	r := check(s3.Setup(" "+chartCode+"\n", "admin", good))(t)
	if r.Role != "administrator" {
		t.Fatal("setup role", r.Role)
	}
	if check(s3.Adopt(digest("cd-setup-AAAA-BBBB-CCCC-DDDD")))(t) {
		t.Fatal("code adopted after setup closed")
	}
}

func TestReissueReplacesTheOpenCode(t *testing.T) {
	s, _ := service(t, memory(t), nil)
	check(s.Adopt(digest(chartCode)))(t)
	fresh := check(s.Reissue())(t)
	if !strings.HasPrefix(fresh, "cd-setup-") || fresh == chartCode {
		t.Fatal("reissued code", fresh)
	}
	if _, e := s.Setup(chartCode, "admin", good); !errors.Is(e, ErrToken) {
		t.Fatal("replaced chart code still works", e)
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
