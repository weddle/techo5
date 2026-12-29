package tessera

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTesseraUnknownPower(t *testing.T) {
	now := time.Now()
	got := calls(t)
	for _, d := range []string{"light", "switch", "input_boolean", "fan", "siren", "humidifier", "automation"} {
		entity := d + ".desk"
		for _, state := range []string{"unknown", "", "unavailable"} {
			for _, o := range []string{`{"display":"watch"}`, `{"controls":"toggle"}`, `{"tap":"toggle"}`, `{"tap":"action","act":{"s":"` + d + `.turn_on"}}`} {
				s := screenOf(t, [5]string{entity, state, `{"brightness":128,"percentage":50,"humidity":45}`, o, ""})
				tile := s.View(now).Pages[0].Tiles[0]
				if !tile.Passive || tile.Taps || tile.Level != nil || len(tile.Controls) > 0 {
					t.Errorf("%s with state %q and %s offers controls", entity, state, o)
				}
				s.Tap(0, entity, now)
				s.Control(0, entity, "power", now)
				s.SetLevel(0, entity, 70, now)
			}
		}
	}
	if c := got(); len(c) != 0 {
		t.Errorf("sent %d actions without a power state, first %s", len(c), c[0].Service)
	}
}

func TestTesseraPowerStateRecovery(t *testing.T) {
	now := time.Now()
	got := calls(t)
	s := screenOf(t, [5]string{"light.desk", "off", `{"brightness":100}`, `{"controls":"toggle"}`, ""})
	s.Tap(0, "light.desk", now)
	// A state change invalidates the pending request and the previous key.
	s.recv.with(func(l *Layout) { l.Tiles[0].State = "unknown" })
	s.Control(0, "light.desk", "power", now)
	s.Tap(0, "light.desk", now)
	if p := s.View(now).Pages[0].Tiles[0]; !p.Passive || p.State != "unknown" || p.Gone {
		t.Error("unknown is neither a power state nor an unavailable entity")
	}
	s.recv.with(func(l *Layout) { l.Tiles[0].State = "on" })
	s.Control(0, "light.desk", "power", now)
	if c := got(); len(c) != 2 || c[0].Service != "light.toggle" || c[1].Service != "light.turn_off" {
		t.Errorf("expected just the original toggle and a new explicit off, got %d calls", len(c))
	}
}

func TestTesseraPowerPress(t *testing.T) {
	managerPeer(t)
	r, _ := newTestReceiver(t)
	r.managerEnabled(true)
	s := managerFixture(t, r, rev1)
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	got, events := calls(t), managerEvents(t)
	now := time.Now()
	grant := s.View(now).Pages[1].Tiles[0].PressGrant
	if grant == 0 {
		t.Fatal("no manager press")
	}
	r.with(func(l *Layout) {
		l.Tiles[2].State = "unknown"
		l.Tiles[2].O = json.RawMessage(`{"display":"watch","bk":"8","bt":"toggle","bh":"e"}`)
	})
	if p := s.View(now).Pages[1].Tiles[0]; !p.Passive || p.Taps {
		t.Error("unknown light retained a button action")
	}
	for _, hold := range []bool{false, true} {
		s.press(2, "light.demo", rev1, grant, hold, now)
	}
	if len(got()) != 0 || len(events()) != 0 {
		t.Error("unknown light dispatched a press")
	}
	r.with(func(l *Layout) { l.Tiles[2].State = "off" })
	for _, hold := range []bool{false, true} {
		s.press(2, "light.demo", rev1, grant, hold, now)
	}
	if c := got(); len(c) != 1 || c[0].Service != "light.toggle" || len(events()) != 1 {
		t.Error("power state did not restore press actions")
	}
}

func TestTesseraKnownActionWithUnknownState(t *testing.T) {
	for _, d := range []string{"button", "input_button", "scene", "remote", "cover", "select", "input_select"} {
		p := describe(Tile{Entity: d + ".room", State: "unknown"}, options{}, "en")
		if p.Passive || !p.Taps {
			t.Errorf("lost an available %s action", d)
		}
	}
}
