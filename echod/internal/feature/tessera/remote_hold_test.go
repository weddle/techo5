package tessera

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTesseraRemoteRepeatChecksOriginAndAllowedKeys(t *testing.T) {
	s := screenOf(t, [5]string{"remote.tv", "on", `{}`, `{"tap":"detail"}`, padFixture})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	got := calls(t)
	rev := s.View(time.Now()).Rev
	if HoldRemote(0, "remote.tv", rev, "command:up") != nil || !OpenPanel(0, "remote.tv", rev) {
		t.Fatal("hold without focused remote")
	}
	for _, id := range []string{"power", "activity:TV", "command:select", "command:home", "command:menu", "command:play_pause", "command:mute", "command:POWER", "command:UP"} {
		if HoldRemote(0, "remote.tv", rev, id) != nil {
			t.Errorf("unexpected repeating control %s", id)
		}
	}
	for _, id := range []string{"up", "down", "left", "right", "volume_up", "volume_down"} {
		if HoldRemote(0, "remote.tv", rev, "command:"+id) == nil {
			t.Errorf("missing held key %s", id)
		}
	}
	for _, change := range []string{"off", "unavailable", "new-map", "disabled", "revision"} {
		step := HoldRemote(0, "remote.tv", rev, "command:up")
		if step == nil {
			t.Fatal("could not start hold")
		}
		s.recv.with(func(l *Layout) {
			switch change {
			case "new-map":
				l.Tiles[0].X = json.RawMessage(strings.Replace(padFixture, "home", "menu", 1))
			case "revision":
				l.Rev = "other"
			case "disabled":
				l.Tiles[0].O = json.RawMessage(`{"tap":"none"}`)
			default:
				l.Tiles[0].State = change
			}
		})
		if step() || len(got()) > 0 {
			t.Errorf("held command after %s", change)
		}
		s.recv.with(func(l *Layout) {
			l.Rev = rev
			l.Tiles[0].State = "on"
			l.Tiles[0].X = json.RawMessage(padFixture)
			l.Tiles[0].O = json.RawMessage(`{"tap":"detail"}`)
		})
	}
}
