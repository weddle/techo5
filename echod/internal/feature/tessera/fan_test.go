package tessera

import (
	"encoding/json"
	"testing"
	"time"
)

func TestFanCardGates(t *testing.T) {
	got := calls(t)
	const entity = "fan.den"
	const attrs = `{"supported_features":63,"percentage":45,"percentage_step":5,"direction":"reverse","oscillating":true,"preset_mode":"Normal","preset_modes":["Normal","Quiet","Duplicate","Duplicate","{{ unsafe }}"]}`
	s := screenOf(t, [5]string{entity, "on", attrs, `{"tap":"detail","inline":"none"}`, ""})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	now := time.Now()
	press := func(key string) { s.Control(0, entity, key, now) }
	press("fan:off")
	press("fan:direction:forward")
	if OpenPanel(0, entity, "old") || !OpenPanel(0, entity, rev1) {
		t.Fatal("panel revision check failed")
	}
	p := s.View(now).Panel
	if p == nil || p.Tile.Fan == nil || len(p.Tile.Fan.Presets) != 2 || p.Tile.Fan.Power != "fan:off" || p.Tile.Fan.Percentage != 45 {
		t.Fatal("missing current fan data")
	}
	for _, key := range []string{"fan:on", "fan:direction:reverse", "fan:direction:other", "fan:oscillate:on", "fan:preset:Normal", "fan:preset:quiet", "fan:preset:Duplicate", "fan:preset:{{ unsafe }}"} {
		press(key)
	}
	if len(got()) != 0 {
		t.Fatal("unavailable, ambiguous or current operation dispatched")
	}
	press("fan:direction:forward")
	press("fan:oscillate:off")
	press("fan:preset:Quiet")
	s.adjust(0, entity, "percentage", 53, now)
	c := got()
	if len(c) != 4 || c[0].Service != "fan.set_direction" || c[0].Data["direction"] != "forward" ||
		c[1].Service != "fan.oscillate" || c[1].Templates["oscillating"] != "{{ false }}" ||
		c[2].Service != "fan.set_preset_mode" || !c[2].Secret || c[2].Data["preset_mode"] != "Quiet" ||
		c[3].Service != "fan.set_percentage" || c[3].Templates["percentage"] != "{{ 55 }}" {
		t.Fatalf("fan actions %v", c)
	}
	for _, call := range c {
		if call.Data["entity_id"] != entity {
			t.Error("wrong target")
		}
	}
	// A manager update can remove capabilities and values between draw and touch.
	s.recv.with(func(l *Layout) { l.Tiles[0].A = json.RawMessage(`{"percentage":40,"supported_features":32}`) })
	for _, key := range []string{"fan:off", "fan:direction:forward", "fan:oscillate:off", "fan:preset:Quiet"} {
		press(key)
	}
	s.adjust(0, entity, "percentage", 60, now)
	if len(got()) != 4 {
		t.Error("stale fan action")
	}
	s.recv.with(func(l *Layout) { l.Tiles[0].A = json.RawMessage(attrs); l.Tiles[0].State = "unavailable" })
	press("fan:off")
	s.adjust(0, entity, "percentage", 60, now)
	if len(got()) != 4 || s.View(now).Panel != nil {
		t.Error("unavailable fan remained actionable")
	}
}

func TestFanCardMissingAttributes(t *testing.T) {
	for _, tc := range []struct {
		state, raw    string
		panel, slider bool
	}{
		{"on", `{"supported_features":63,"percentage":65}`, true, true},
		{"on", `{"supported_features":63}`, true, false},
		{"on", `{"percentage":75}`, true, true},
		{"on", `{"supported_features":0,"percentage":65}`, true, false},
		{"off", `{"supported_features":1,"percentage":65}`, true, true},
		{"on", `{"percentage":150}`, true, false},
		{"on", `{"percentage":45,"percentage_step":-1}`, true, false},
		{"on", `{"supported_features":"bad","percentage":1}`, false, false},
		{"on", `{"supported_features":-1,"percentage":1}`, false, false},
		{"unknown", `{"percentage":35}`, false, false},
	} {
		tile := Tile{Entity: "fan.demo", State: tc.state, A: json.RawMessage(tc.raw)}
		p := describe(tile, options{Tap: "detail"}, "en")
		if (p.Fan != nil) != tc.panel || (p.Level != nil) != tc.slider {
			t.Errorf("%s %s panel or slider", tc.state, tc.raw)
		}
		if f := p.Fan; f != nil && (f.Direction != "" || f.Oscillating != nil || len(f.Presets) > 0 || !p.On && f.Percentage > 0) {
			t.Errorf("fabricated fan values for %s", tc.raw)
		}
		if off := describe(tile, options{Tap: "none"}, "en"); off.Fan != nil || off.Level != nil {
			t.Error("disabled tile retained fan controls")
		}
	}
}
