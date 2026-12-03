package console

import (
	"net/http/httptest"
	"testing"
)

func TestManagedTicketActor(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	a := bindRequest(WithActor(r, "first"), "", "lab", "guest", "vnc")
	b := bindRequest(WithActor(r, "second"), "", "lab", "guest", "vnc")
	if a == b || a == bind("", "lab", "guest", "vnc") {
		t.Fatal("missing actor separation")
	}
}
