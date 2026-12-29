package tessera

import (
	"encoding/json"
	"testing"
	"time"
)

func TestComfortClimateRange(t *testing.T) {
	const entity = "climate.room"
	const a = `{"target_temp_low":18.5,"target_temp_high":24.5,"temperature":21,"min_temp":10,"max_temp":32,"target_temp_step":0.5,"supported_features":959,"hvac_modes":["off","heat","heat_cool","cool","auto","fan_only","dry"],"fan_modes":["auto","low","high"],"fan_mode":"low","swing_modes":["off","on"],"swing_mode":"on"}`
	got := calls(t)
	s := screenOf(t, [5]string{entity, "heat_cool", a, `{"controls":"setpoint"}`, ""})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	now := time.Now()
	press := func(key string) { s.Control(0, entity, key, now) }
	press("range:low:up")
	press("fan:high")
	s.adjust(0, entity, "temperature", 25, now)
	if !OpenPanel(0, entity, rev1) {
		t.Fatal("no climate panel")
	}
	p := s.View(now).Panel.Tile
	if p.Level != nil || p.Comfort.Low == nil || p.Comfort.High == nil || p.Comfort.Power != "comfort:off" || len(p.Comfort.Rows) != 3 {
		t.Fatal("ambiguous dual target or missing controls")
	}
	for _, key := range []string{"up", "down", "range:high:up", "fan:HIGH", "fan:low", "swing:missing", "mode:unknown", "comfort:on", "preset:missing"} {
		press(key)
	}
	if len(got()) != 0 {
		t.Fatal("invalid or absent controls dispatched")
	}
	press("range:low:up")
	press("range:low:up")
	PanelNav(0, entity, rev1, "panel-high")
	press("range:low:down")
	press("range:high:down")
	if c := got(); len(c) != 3 || c[0].Service != "climate.set_temperature" || c[0].Templates["target_temp_low"] != "{{ 19 }}" ||
		c[1].Templates["target_temp_low"] != "{{ 19.5 }}" || c[2].Templates["target_temp_low"] != "{{ 19.5 }}" || c[2].Templates["target_temp_high"] != "{{ 24 }}" || len(c[2].Templates) != 2 {
		t.Fatalf("incorrect range service %v", c)
	}
	press("fan:high")
	press("swing:off")
	press("mode:cool")
	if c := got(); len(c) != 6 || c[3].Service != "climate.set_fan_mode" || c[3].Data["fan_mode"] != "high" ||
		c[4].Service != "climate.set_swing_mode" || c[4].Data["swing_mode"] != "off" ||
		c[5].Service != "climate.set_hvac_mode" || c[5].Data["hvac_mode"] != "cool" {
		t.Fatalf("mode services %v", c)
	}
	s.recv.with(func(l *Layout) {
		l.Tiles[0].A = json.RawMessage(`{"supported_features":2,"target_temp_low":22,"target_temp_high":22,"min_temp":12,"max_temp":33}`)
	})
	press("range:high:down")
	press("fan:high")
	press("comfort:off")
	s.recv.with(func(l *Layout) { l.Tiles[0].State = "unavailable" })
	press("range:high:up")
	if len(got()) != 6 || s.View(now).Panel != nil {
		t.Fatal("a stale or crossing range reached the device")
	}
}

func TestComfortClimateFeatures(t *testing.T) {
	got := calls(t)
	s := screenOf(t,
		[5]string{"climate.temp", "heat", `{"supported_features":1,"temperature":70,"temperature_unit":"°F","target_temp_step":1,"min_temp":55,"max_temp":84,"hvac_modes":["heat","off","cool","bad","{{ unsafe }}"]}`, `{}`, ""},
		[5]string{"climate.none", "heat", `{"supported_features":0,"temperature":20,"fan_mode":"on","fan_modes":["off","on"]}`, `{}`, ""},
		[5]string{"climate.off", "off", `{"supported_features":257,"temperature":20,"hvac_modes":["heat","cool"]}`, `{}`, ""},
		[5]string{"climate.bad", "heat_cool", `{"supported_features":2,"target_temp_low":28,"target_temp_high":22,"min_temp":15,"max_temp":33}`, `{}`, ""},
	)
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	now := time.Now()
	if !OpenPanel(0, "climate.temp", rev1) {
		t.Fatal("no thermostat")
	}
	if p := s.View(now).Panel.Tile; p.Comfort.Power != "comfort:mode-off" || len(p.Modes) != 3 || len(p.Comfort.Rows[0].Choices) != 2 {
		t.Fatal("unverified mode or power")
	}
	s.Control(0, "climate.temp", "up", now)
	s.Control(0, "climate.temp", "comfort:mode-off", now)
	for i, id := range []string{"climate.none", "climate.off", "climate.bad"} {
		if !OpenPanel(i+1, id, rev1) {
			t.Fatal("missing status card")
		}
		p := s.View(now).Panel.Tile
		if p.Level != nil || p.Comfort.Low != nil || p.Comfort.High != nil {
			t.Error("invalid target")
		}
		for _, key := range []string{"fan:off", "range:low:down", "up", "comfort:on"} {
			s.Control(i+1, id, key, now)
		}
	}
	if c := got(); len(c) != 3 || c[0].Templates["temperature"] != "{{ 71 }}" || c[1].Service != "climate.set_hvac_mode" || c[1].Data["hvac_mode"] != "off" || c[2].Service != "climate.turn_on" {
		t.Fatalf("controls %v", c)
	}
}
