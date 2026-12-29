package tessera

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

const padFixture = `{"keys":["up","down","left","right","select","menu","home","play_pause","volume_up","volume_down",""]}`

func TestTesseraRemoteRequiresSuppliedCommands(t *testing.T) {
	tile := Tile{Entity: "remote.hub", State: "on", A: json.RawMessage(`{"supported_features":4,"activity_list":["Movie","Music"],"current_activity":"Movie"}`), X: json.RawMessage(padFixture)}
	p := describe(tile, options{Tap: "detail"}, "")
	if len(p.Commands) != 10 || len(p.Choices) != 0 || p.Value != "Movie" {
		t.Fatal("keypad should take priority over activities, preserving current activity display")
	}
	for i, key := range p.Commands {
		if key.Position != i {
			t.Errorf("keypad shifted at %d", i)
		}
	}
	for _, bad := range []string{`{"keys":["up","down"]}`, strings.Replace(padFixture, "up", "down", 1), strings.Replace(padFixture, "select", "DELETE", 1)} {
		if keys := remoteCommands(attrs(json.RawMessage(bad))["keys"]); len(keys) > 0 {
			t.Error("invalid pad accepted")
		}
	}
	for _, bad := range []string{"POWER_TOGGLE", "wipe", "{{ anything }}", "volume_down", "play", ""} {
		keys := remoteCommands(attrs(json.RawMessage(strings.Replace(padFixture, "volume_up", bad, 1)))["keys"])
		if len(keys) != 9 || keys[8].Position != 9 || keys[8].ID != "command:volume_down" {
			t.Fatal("invalid volume up accepted or volume down shifted")
		}
	}
	tile.State = "off"
	if q := describe(tile, options{Tap: "none"}, ""); !q.Passive || q.Icon != "remote-off" || q.Value == "Movie" || len(q.Commands) != 0 {
		t.Fatal("off or passive remote offered commands")
	}
	tile.State = "on"
	if q := describe(tile, options{Tap: "none"}, ""); q.Value != "Movie" || !q.Passive {
		t.Fatal("read-only activity missing")
	}
}

func TestTesseraRemotePreservesExactActivities(t *testing.T) {
	s := screenOf(t, [5]string{"remote.demo", "off", `{"supported_features":4,"activity_list":["Movie","Movie","movie"," Watch TV ","{{ nope }}","Pause"],"current_activity":"Pause"}`, `{"tap":"detail"}`, ""})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	got := calls(t)
	now := time.Now()
	rev := s.View(now).Rev
	s.Control(0, "remote.demo", "activity:movie", now)
	if len(got()) > 0 || !OpenPanel(0, "remote.demo", rev) {
		t.Fatal("remote activity outside panel")
	}
	panel := s.View(now).Panel
	if panel == nil || panel.Tile.Selected != "" || !slices.Equal(panel.Tile.Choices, []Choice{{"movie", "movie"}, {" Watch TV ", " Watch TV "}, {"Pause", "Pause"}}) {
		t.Fatal("duplicate, ambiguous or template activity visible, or old activity highlighted while off")
	}
	for _, act := range []string{"Movie", "Watch TV", "{{ nope }}", " Watch TV ", " Watch TV "} {
		s.Control(0, "remote.demo", "activity:"+act, now)
	}
	if c := got(); len(c) != 1 || !c[0].Secret || len(c[0].Templates) != 0 || c[0].Service != "remote.turn_on" || c[0].Data["entity_id"] != "remote.demo" || c[0].Data["activity"] != " Watch TV " {
		t.Fatal("wrong activity request")
	}
	if p := s.View(now).Panel.Tile; p.Selected != " Watch TV " || p.Value != p.Selected || !p.On {
		t.Fatal("activity selection not reflected")
	}
	if p := s.View(now.Add(pendingFor)).Panel.Tile; p.Selected != "" || p.On {
		t.Fatal("unanswered selection survived its expiry")
	}
	s.recv.with(func(l *Layout) { l.Tiles[0].A = json.RawMessage(`{"supported_features":4,"activity_list":["Movie"]}`) })
	s.Control(0, "remote.demo", "activity:movie", now)
	if len(got()) != 1 {
		t.Fatal("stale activity sent")
	}
}
