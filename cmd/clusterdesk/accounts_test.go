package main

import (
	"bytes"
	"log"
	"strings"
	"testing"

	"clusterdesk.local/clusterdesk/internal/app"
)

func TestAccountStartupKeepsCodesOutOfLogs(t *testing.T) {
	t.Setenv("CLUSTERDESK_ROLES", "")
	t.Setenv("CLUSTERDESK_OPEN_SETUP", "")
	d, _, err := app.OpenDesk("", "", "")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var logs bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&logs)
	defer log.SetOutput(prev)
	for _, reset := range []string{"", "owner"} {
		logs.Reset()
		t.Setenv("CLUSTERDESK_RESET_ADMIN", reset)
		users, err := openAccounts(d)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(logs.String(), "cd-setup-") {
			t.Error("startup logged a credential")
		}
		if st := users.State(); !st.Required || st.Reset != reset || st.Access != "code" {
			t.Fatal("unexpected setup state")
		}
		code, err := users.Reissue()
		if err != nil || code == "" {
			t.Fatal("operator could not obtain a code")
		}
		if _, err = users.Setup(code, "owner", "velvet river lanterns"); err != nil {
			t.Fatal(err)
		}
		if users.State().Required {
			t.Fatal("setup still open")
		}
	}
}
