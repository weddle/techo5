package tessera

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

const (
	presetState   = `{"brightness":128,"supported_features":4,"supported_color_modes":["hs","color_temp"],"min_color_temp_kelvin":2200,"max_color_temp_kelvin":6000}`
	presetOptions = `{"controls":"brightness_presets","preset_levels":true,"presets":[{"b":60,"k":3200},{"b":45,"h":220,"s":50},{"b":50},{"b":10,"fx":"Glow","rw":[["select.palette","Ocean"],["number.speed",10]]}]}`
	presetExtra   = `{"rows":[{"e":"select.palette","c":5,"s":"White"}],"nums":[{"e":"number.speed","lo":0,"hi":20,"st":2}]}`
	vacuumExtra   = `{"vc":{"rooms":[["kitchen","Kitchen",0,0]],"rt":[["button.vac_spot","Spot clean"],["switch.other","Other"],["button.invalid,button.other","Bad"],["button.vac_kitchen","Kitchen"]]}}`
)

func TestTesseraLightPresetsDoNotRequireManagerActions(t *testing.T) {
	s := screenOf(t, [5]string{"light.accent", "on", presetState, presetOptions, presetExtra})
	now := time.Now()
	p := s.View(now).Pages[0].Tiles[0]
	if !slices.Equal(p.Controls, []string{"brightness", "presets"}) || len(p.Presets) != 4 || !p.Presets[2].Selected || p.Presets[3].Enabled {
		t.Fatal("bad initial preset tile")
	}
	calls := calls(t)
	for i, key := range p.Presets {
		s.Control(0, p.Entity, key.ID, now)
		if i == 0 || i == 1 {
			next := s.View(now).Pages[0].Tiles[0]
			if !next.Presets[i].Selected || i == 0 && next.Kelvin != 3200 || i == 1 && (next.HS == nil || next.HS[0] != 220) {
				t.Errorf("stale color after preset %d", i)
			}
		}
	}
	c := calls()
	if len(c) != 3 || c[0].Templates["brightness_pct"] != "{{ 60 }}" || c[0].Templates["color_temp_kelvin"] != "{{ 3200 }}" || c[1].Templates["hs_color"] != "{{ [220,50] }}" || len(c[2].Templates) != 1 {
		t.Fatalf("preset fields %+v", c)
	}
	for _, call := range c {
		if !call.Secret || call.Service != "light.turn_on" || call.Data["entity_id"] != "light.accent" {
			t.Error("unexpected target or public action data")
		}
	}
}

func TestTesseraPresetRejectsPartialEffectsAndInvalidValues(t *testing.T) {
	log := calls(t)
	for _, item := range []string{
		`{"b":0}`, `{"b":50.5}`, `{"b":50,"k":500}`, `{"b":50,"k":2000}`, `{"b":60,"s":30}`,
		`{"b":30,"s":30,"h":361}`, `{"b":25,"k":3000,"s":50,"h":90}`, `{"b":40,"entity_id":"light.other"}`,
		`{"b":30,"fx":"{{ invalid }}"}`, `{"b":65,"rw":[["select.palette","Blue"]]}`,
	} {
		s := screenOf(t, [5]string{"light.test", "on", presetState, `{"controls":"presets","presets":[` + item + `]}`, presetExtra})
		s.Control(0, "light.test", "preset:0", time.Now())
	}
	if len(log()) != 0 {
		t.Error("malformed or unapproved preset sent a partial action")
	}
}

func linkedScreen(t *testing.T) *Screen {
	t.Helper()
	managerPeer(t)
	r, _ := newTestReceiver(t)
	r.managerEnabled(true)
	hello(t, r)
	for i, body := range linkedMessages() {
		a := r.Receive(packet(i+1, rev1, body))
		if a.Status != StatusLoading && a.Status != StatusSynced {
			t.Fatalf("link fixture failed packet %d: %s", i+1, a.Status)
		}
	}
	s := newScreen(r, grid{columns: 4, rows: 2})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	return s
}

func linkedMessages() []string {
	return []string{
		`"op":"begin","pages":1,"tiles":2,"inbox":"text.synthetic_tile_settings"`,
		`"op":"page","p":0,"title":"Home"`,
		`"op":"tile","i":0,"slot":0,"entity":"light.demo","state":"off","a":` + presetState + `,"o":` + presetOptions + `,"x":` + presetExtra,
		`"op":"tile","i":1,"slot":1,"entity":"vacuum.demo","state":"docked","a":{"supported_features":24592},"o":{"controls":"buttons"},"x":` + vacuumExtra,
		`"op":"commit"`,
	}
}

func TestTesseraManagerLinkedLightRows(t *testing.T) {
	s := linkedScreen(t)
	key := s.View(time.Now()).Pages[0].Tiles[0].Presets[3]
	if !key.Enabled {
		t.Fatal("valid linked preset disabled")
	}
	log := calls(t)
	for _, x := range []string{`{}`, `{"rows":[{"e":"select.palette","c":5}],"nums":[{"e":"number.other","lo":0,"hi":20,"st":2}]}`,
		`{"rows":[{"e":"select.palette","c":5}],"nums":[{"e":"number.speed","lo":0,"hi":5,"st":2}]}`,
		`{"rows":[{"e":"select.palette","c":5}],"nums":[{"e":"number.speed","lo":0,"hi":20,"st":3}]}`} {
		s.recv.with(func(l *Layout) { l.Tiles[0].X = json.RawMessage(x) })
		s.Control(0, "light.demo", key.ID, time.Now())
	}
	if len(log()) != 0 {
		t.Fatal("device row validation sent a partial preset")
	}
	s.recv.with(func(l *Layout) { l.Tiles[0].X = json.RawMessage(presetExtra) })
	s.Control(0, "light.demo", key.ID, time.Now())
	if c := log(); len(c) != 3 || c[0].Data["effect"] != "Glow" || c[1].Service != "select.select_option" || c[1].Data["entity_id"] != "select.palette" || c[1].Data["option"] != "Ocean" || c[2].Service != "number.set_value" || c[2].Templates["value"] != "{{ 10 }}" || c[2].Data["entity_id"] != "number.speed" {
		t.Errorf("linked effects: %+v", c)
	}
	s.recv.managerEnabled(false)
	s.Control(0, "light.demo", key.ID, time.Now())
	if len(log()) != 3 {
		t.Error("old preset survived manager revocation")
	}
}

func TestTesseraVacuumRoutinesRequireCurrentLinksAndConfirmation(t *testing.T) {
	s := linkedScreen(t)
	log := calls(t)
	now := time.Now()
	p := s.View(now).Pages[0].Tiles[1]
	keys := p.Keys["buttons"]
	if len(p.Choices) != 2 || len(keys) != 3 || keys[0].ID != "start" || keys[1].ID != "vacuum-rooms" || keys[2].ID != "vacuum-routines" || !OpenPanel(1, p.Entity, rev1) {
		t.Fatalf("missing room or routine shortcuts: %+v", p.Keys)
	}
	press := func(i int) {
		now = now.Add(time.Second)
		s.Control(1, p.Entity, "routine:"+p.Choices[i].Value, now)
	}
	press(0)
	if panel := s.View(now).Panel; panel == nil || !panel.Tile.ConfirmPress || panel.Tile.Selected != p.Choices[0].Value {
		t.Fatal("first routine not highlighted for confirmation")
	}
	press(1)
	if len(log()) != 0 {
		t.Error("a different routine consumed the first confirmation")
	}
	if panel := s.View(now).Panel; panel == nil || panel.Tile.Selected != p.Choices[1].Value {
		t.Error("confirmation still pointed at the previous routine")
	}
	press(1)
	if panel := s.View(now).Panel; panel == nil || panel.Tile.Selected != p.Selected || panel.Tile.ConfirmPress {
		t.Error("stale confirmation after a successful routine")
	}
	if c := log(); len(c) != 1 || c[0].Service != "button.press" || c[0].Data["entity_id"] != "button.vac_kitchen" {
		t.Errorf("routine did not press its named button: %+v", c)
	}
	press(0)
	s.recv.mu.Lock()
	s.recv.manager.seen = time.Now().Add(-managerGrace - time.Second)
	s.recv.mu.Unlock()
	press(0)
	if s.View(now).Panel != nil || PanelOpen() {
		t.Error("an expired manager link left a routine panel open")
	}
	if len(log()) != 1 {
		t.Fatal("expired routine fired")
	}
	s.recv.Receive(packet(6, rev1, `"op":"ping"`))
	if !OpenPanel(1, p.Entity, rev1) {
		t.Fatal("manager link did not renew")
	}
	press(0)
	press(0)
	if len(log()) != 1 {
		t.Fatal("a hit target from before expiry gained permission again")
	}
	hello(t, s.recv)
	s.recv.Receive(packet(1, rev1, `"op":"begin","pages":1,"tiles":2,"inbox":"text.synthetic_tile_settings"`))
	v := s.View(now)
	if v.Panel != nil || len(v.Pages[0].Tiles[1].Choices) != 0 || v.Pages[0].Tiles[0].Presets[3].Enabled {
		t.Fatal("reconnect trusted cached device associations")
	}
	for n, body := range linkedMessages()[1:] {
		a := s.recv.Receive(packet(n+2, rev1, body))
		if a.Status != StatusLoading && a.Status != StatusSynced {
			t.Fatal("link transaction was not renewed")
		}
	}
	if !OpenPanel(1, p.Entity, rev1) {
		t.Fatal("freshly supplied routines missing after reconnect")
	}
}

func TestTesseraFavoriteDoesNotBorrowAnotherTrack(t *testing.T) {
	s := screenOf(t, [5]string{"media_player.demo", "playing", `{"media_title":"Unrelated song","entity_picture":"/api/unrelated"}`, `{"display":"favorite"}`, `{"fk":"Playlist","fo":"Kitchen","pic":"unrelated"}`})
	p := s.View(time.Now()).Pages[0].Tiles[0]
	if p.On || p.Cover != "" || p.Value != "Playlist · Kitchen" {
		t.Error("unrelated song appeared on a favorite")
	}
	s.recv.with(func(l *Layout) { l.Tiles[0].X = json.RawMessage(`{"fp":1,"pic":"match"}`) })
	if p := s.View(time.Now()).Pages[0].Tiles[0]; !p.On || p.Cover != "match" {
		t.Error("a confirmed favorite lost its playing mark")
	}
}

func TestTesseraNamedLightPresets(t *testing.T) {
	s := linkedScreen(t)
	const light = `{"supported_features":4,"supported_color_modes":["hs"],"brightness":25,"effect":"Glow"}`
	const rows = `{"rows":[{"e":"select.palette","s":"Ocean","c":3}],"nums":[{"e":"number.speed","lo":0,"hi":20,"st":2,"v":10}]}`
	read := func(extra string) []Preset {
		raw, _, _, ok := s.tile(0, "light.demo", time.Now())
		if !ok {
			t.Fatal("no lamp")
		}
		raw.State, raw.A, raw.X = "on", json.RawMessage(light), json.RawMessage(extra)
		raw.O = json.RawMessage(`{"controls":"presets","presets":[{"b":10},{"b":10,"fx":"Glow","rw":[["select.palette","Ocean"],["number.speed",10]]},{"rw":[["select.palette","Ocean"]]},{"b":10,"fx":"Gold"}]}`)
		return lightPresets(raw, attrs(raw.A))
	}
	first := read(rows)
	if len(first) != 4 || !first[0].ShowLevel || first[0].Name() != "" || first[1].ShowLevel || !first[1].Selected || !first[2].Selected || first[3].Selected {
		t.Fatal("the active named presets should be distinct from a plain brightness")
	}
	if first[1].Name() != "Glow" || first[2].Name() != "Ocean" || first[3].Name() != "Gold" {
		t.Fatal("wrong effect or device preset name")
	}
	if next := read(`{"rows":[{"e":"select.palette","s":"Ocean","c":3}],"nums":[{"e":"number.speed","lo":0,"hi":20,"st":2}]}`); next[1].Selected || !next[2].Selected {
		t.Fatal("missing numeric reading treated as a match")
	}
	if second := read(presetExtra); second[1].Selected || second[2].Selected || second[1].ID != first[1].ID {
		t.Fatal("stale linked selection or changed control identity")
	}
	s.recv.managerEnabled(false)
	if last := read(rows); last[1].Name() != "" || last[2].Name() != "" || last[1].Enabled || last[2].Enabled || last[1].Selected || last[2].Selected {
		t.Fatal("retained a linked preset after revocation")
	}
}
