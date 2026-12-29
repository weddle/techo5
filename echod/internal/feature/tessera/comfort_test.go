package tessera

import (
	"encoding/json"
	"testing"
	"time"
)

func TestComfortTileReadings(t *testing.T) {
	const humid = `{"current_humidity":38,"humidity":45,"min_humidity":30,"max_humidity":80}`
	const heater = `{"current_temperature":118,"temperature":120,"operation_list":["eco","electric","off"]}`
	const heat = `{"temperature":70,"current_temperature":68,"hvac_action":"heating"}`
	for _, c := range []struct{ domain, state, attributes, sub, want string }{
		{"climate", "heat", heat, "", "Heat · 70° · Now 68°"},
		{"water_heater", "eco", heater, "auto", "Eco · 120° · Now 118°"},
		{"humidifier", "on", humid, "", "On · Now 38%"},
		{"humidifier", "off", humid, "", "Off · Now 38%"},
		{"humidifier", "on", `{"humidity":45}`, "", "On"},
		{"humidifier", "on", `{"current_humidity":0}`, "", "On · Now 0%"},
		{"humidifier", "on", `{"current_humidity":101}`, "", "On"},
		{"humidifier", "on", `{"current_humidity":-1}`, "", "On"},
		{"humidifier", "on", `{"current_humidity":"unknown"}`, "", "On"},
		{"climate", "heat", `{"current_temperature":null,"temperature":21}`, "", "Heat · 21°"},
		{"climate", "heat", `{"current_temperature":-300,"temperature":5000}`, "", "Heat"},
		{"climate", "heat", `{"min_temp":10,"max_temp":32,"temperature":99,"current_temperature":7}`, "", "Heat · Now 7°"},
		{"climate", "heat_cool", `{"target_temp_low":18,"target_temp_high":24,"temperature":21,"current_temperature":20}`, "", "Heat/Cool · 18–24° · Now 20°"},
		{"climate", "heat_cool", `{"target_temp_low":18,"temperature":21}`, "", "Heat/Cool"},
		{"climate", "heat_cool", `{"target_temp_low":24,"target_temp_high":18}`, "", "Heat/Cool"},
		{"water_heater", "eco", `{"current_temperature":0}`, "", "Eco · Now 0°"},
		{"water_heater", "off", heater, "", "Off · Now 118°"},
		{"water_heater", "unknown", heater, "show:now", "—"},
		{"climate", "off", heat, "show:target", "Off"},
		{"climate", "heat", heat, "show:action,target", "Heating · 70°"},
		{"climate", "heat", heat, "show:mode,now", "Heat · Now 68°"},
		{"water_heater", "eco", heater, "show:now", "Now 118°"},
		{"water_heater", "eco", heater, "show:", ""},
		{"climate", "heat", heat, "none", ""},
		{"humidifier", "on", humid, "text:Keep this", "Keep this"},
		{"water_heater", "eco", heater, "attr:custom", "Sender text"},
		{"humidifier", "unknown", humid, "", "—"},
		{"climate", "unavailable", heat, "text:Keep this", "Unavailable"},
		{"humidifier", "unavailable", humid, "", "Unavailable"},
	} {
		for _, display := range []string{"standard", "watch"} {
			tile := Tile{Entity: c.domain + ".room", State: c.state, A: json.RawMessage(c.attributes), X: json.RawMessage(`{"s":"Sender text"}`)}
			p := describe(tile, options{Display: display, Sub: c.sub}, "")
			if p.Value != c.want {
				t.Errorf("%s %s %q %s label %q, want %q", tile.Entity, c.state, c.sub, display, p.Value, c.want)
			}
		}
	}
}

func TestComfortReadingFormatAndIndependentTarget(t *testing.T) {
	f := Begin{Numbers: json.RawMessage(`"comma"`), PercentSpace: json.RawMessage("true")}.numberFormat()
	tile := Tile{Entity: "humidifier.room", State: "on", numbers: f, A: json.RawMessage(`{"current_humidity":38.5,"humidity":45,"min_humidity":30,"max_humidity":80}`)}
	p := describe(tile, options{Controls: "setpoint"}, "de")
	if p.Value != "An · Jetzt 38,5 %" || p.Level == nil || p.Level.Value != 45 {
		t.Fatalf("humidity %q, target %+v", p.Value, p.Level)
	}
	if got := f.words("de", "climate", "heat", map[string]any{"temperature": 21.5, "current_temperature": 20.5}); got != "Heizen · 21,5° · Jetzt 20,5°" {
		t.Errorf("temperature %q", got)
	}
}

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

func TestComfortWaterControls(t *testing.T) {
	got := calls(t)
	const h = "humidifier.office"
	const w = "water_heater.tank"
	const ha = `{"current_humidity":46,"supported_features":1,"humidity":50,"min_humidity":30,"max_humidity":80,"target_humidity_step":5,"available_modes":["normal","eco","Quiet Night","{{ bad }}","twice","twice"],"mode":"normal","action":"humidifying"}`
	const wa = `{"current_temperature":49.4,"temperature":53.5,"min_temp":40,"max_temp":70,"target_temp_step":0.5,"temperature_unit":"°C","supported_features":15,"operation_list":["off","eco","electric","gas","heat_pump","high_demand","Performance"],"away_mode":"off"}`
	s := screenOf(t, [5]string{h, "on", ha, `{"tap":"detail","inline":"none"}`, ""}, [5]string{w, "eco", wa, `{"tap":"detail","inline":"none"}`, ""})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	now := time.Now()
	s.Control(1, w, "away:on", now)
	if !OpenPanel(0, h, rev1) {
		t.Fatal("missing humidifier")
	}
	p := s.View(now).Panel.Tile
	if p.Comfort.Humidity == nil || *p.Comfort.Humidity != 46 || p.Level.Value != 50 || len(p.Choices) != 3 {
		t.Fatal("invalid humidity, target or choices")
	}
	for _, key := range []string{"mode:normal", "mode:twice", "mode:quiet night", "mode:{{ bad }}", "away:on", "comfort:on", "up", "mode:Quiet Night"} {
		s.Control(0, h, key, now)
	}
	s.adjust(0, h, "humidity", 98, now)
	s.Control(0, h, "comfort:off", now)
	if c := got(); len(c) != 4 || c[0].Service != "humidifier.set_humidity" || c[0].Templates["humidity"] != "{{ 55 }}" || c[1].Service != "humidifier.set_mode" ||
		c[1].Data["mode"] != "Quiet Night" || c[2].Templates["humidity"] != "{{ 80 }}" || c[3].Service != "humidifier.turn_off" {
		t.Fatalf("humidity actions %v", c)
	}
	if !OpenPanel(1, w, rev1) {
		t.Fatal("missing water heater")
	}
	for _, key := range []string{"mode:off", "mode:eco", "mode:performance", "away:off", "away:offence", "down", "away:on", "mode:Performance", "comfort:off"} {
		s.Control(1, w, key, now)
	}
	if c := got(); len(c) != 8 || c[4].Service != "water_heater.set_temperature" || c[4].Templates["temperature"] != "{{ 53 }}" ||
		c[5].Service != "water_heater.set_away_mode" || c[5].Templates["away_mode"] != "{{ true }}" ||
		c[6].Service != "water_heater.set_operation_mode" || c[6].Data["operation_mode"] != "Performance" || c[7].Service != "water_heater.turn_off" {
		t.Fatalf("heater actions %v", c)
	}
	s.recv.with(func(l *Layout) {
		l.Tiles[1].A = json.RawMessage(`{"supported_features":0,"away_mode":"off","temperature":48,"min_temp":40,"max_temp":60,"operation_list":["off","eco","gas"]}`)
	})
	for _, key := range []string{"up", "away:on", "mode:gas", "comfort:off", "comfort:mode-off"} {
		s.Control(1, w, key, now)
	}
	if len(got()) != 8 {
		t.Error("stale capabilities were used")
	}
	s.recv.with(func(l *Layout) {
		l.Tiles[1].A = json.RawMessage(`{"supported_features":2,"operation_list":["off","eco","gas"]}`)
	})
	s.Control(1, w, "comfort:mode-off", now)
	if c := got(); len(c) != 9 || c[8].Service != "water_heater.set_operation_mode" || c[8].Data["operation_mode"] != "off" {
		t.Error("missing heater fallback")
	}
}

func TestComfortWaterBounds(t *testing.T) {
	for _, raw := range []string{`{"humidity":36.5}`, `{"humidity":45,"target_humidity_step":0.5}`, `{"humidity":80,"max_humidity":68}`, `{"humidity":40,"min_humidity":"low"}`, `{"humidity":50,"max_humidity":101}`} {
		p := describe(Tile{Entity: "humidifier.office", State: "on", A: json.RawMessage(raw)}, options{Tap: "detail"}, "en")
		if p.Level != nil {
			t.Errorf("bad humidity target %s", raw)
		}
	}
	for _, d := range []string{"humidifier", "water_heater"} {
		for _, state := range []string{"unknown", "unavailable"} {
			p := describe(Tile{Entity: d + ".test", State: state, A: json.RawMessage(`{"humidity":45,"supported_features":15,"temperature":25}`)}, options{Tap: "detail"}, "en")
			if len(panelRows(p)) != 0 || p.Level != nil {
				t.Errorf("%s %s was actionable", d, state)
			}
		}
	}
}
