package accounts

import (
	"testing"
	"time"
)

func TestIncidentInboxSignInThrottled(t *testing.T) {
	clock := clock{time.Unix(1, 0)}
	svc := &Service{Now: clock.now, failures: map[string]*failure{}}
	for range 5 {
		_ = svc.fail("setup")
	}
	if svc.SignInThrottled() {
		t.Error("setup retry was treated as a password failure")
	}
	for range 3 {
		_ = svc.fail("u:example", "s:example")
	}
	if !svc.SignInThrottled() {
		t.Error("delay not detected")
	}
	clock.advance(time.Minute)
	if svc.SignInThrottled() {
		t.Error("expired delay shown as active")
	}
}
