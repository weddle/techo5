package tessera

import (
	"testing"
	"time"
)

func TestTesseraTimerPanelCommands(t *testing.T) {
	// A watch changes only the tile layout. Explicit view-only still wins.
	for _, tc := range []struct{ state, opts, key, service string }{
		{"active", `{"display":"watch"}`, "pause", "timer.pause"},
		{"paused", `{}`, "start", "timer.start"},
		{"paused", `{"tap":"detail"}`, "cancel", "timer.cancel"},
		{"idle", `{}`, "start", "timer.start"},
		{"active", `{"tap":"none","controls":"buttons"}`, "pause", ""},
		{"idle", `{"display":"watch","tap":"none"}`, "start", ""},
		{"unavailable", `{"controls":"buttons"}`, "cancel", ""},
		{"unknown", `{}`, "start", ""},
	} {
		s := inputFixture(t, false, `"entity":"timer.tea","state":"`+tc.state+`","a":{},"o":`+tc.opts)
		now := time.Now()
		tile := s.View(now).Pages[0].Tiles[0]
		if tile.Display == "watch" && len(tile.Controls) != 0 {
			t.Fatal("Watch exposed tile keys")
		}
		if OpenPanel(0, tile.Entity, rev1) != (tc.service != "") {
			t.Fatalf("%s %s: detail eligibility", tc.state, tc.opts)
		}
		got := recordActions(s)
		s.Control(0, tile.Entity, "finish", now)
		if tc.state == "idle" {
			s.Control(0, tile.Entity, "cancel", now)
		}
		if len(got()) != 0 {
			t.Fatal("unsupported key sent")
		}
		s.Control(0, tile.Entity, tc.key, now)
		if tc.service == "" {
			if len(got()) != 0 {
				t.Fatal("disabled operation sent")
			}
			continue
		}
		if c := got(); len(c) != 1 || c[0].Service != tc.service || len(c[0].Data) != 1 || c[0].Data["entity_id"] != tile.Entity || len(c[0].Templates) != 0 {
			t.Fatalf("%s %s: expected only %s", tc.state, tc.key, tc.service)
		}
	}
}
