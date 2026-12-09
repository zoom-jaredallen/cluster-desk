package app

import (
	"testing"

	"clusterdesk.local/clusterdesk/api/client"
)

func TestProfileAppearance(t *testing.T) {
	p := client.DeskProfile{Columns: []string{}, Views: []client.SavedInventoryView{}, Favourites: []client.Favourite{{Name: "LAN", Url: "#/virtual-networks"}}}
	for _, theme := range []string{"", "system", "light", "dark", "auto", "DARK"} {
		p.Theme = theme
		if want := theme != "auto" && theme != "DARK"; validProfile(p) != want {
			t.Errorf("validProfile(%q) should be %v", theme, want)
		}
	}
}
