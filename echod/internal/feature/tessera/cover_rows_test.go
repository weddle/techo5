package tessera

import (
	"encoding/json"
	"testing"
	"time"
)

func TestCoverRowsEndpointKeys(t *testing.T) {
	now, got := time.Now(), calls(t)
	for _, tc := range []struct {
		state, a, id  string
		disabled, lit bool
	}{
		{"open", `{"current_position":100}`, "open", true, false},
		{"open", `{}`, "open", true, false},
		{"open", `{"current_position":42}`, "open", false, false},
		{"closed", `{"current_position":0}`, "close", true, false},
		{"closed", `{}`, "close", true, false},
		{"open", `{"assumed_state":true,"current_position":100}`, "open", false, false},
		{"closed", `{"assumed_state":true,"current_position":0}`, "close", false, false},
		{"closing", `{"current_position":100}`, "open", false, false},
		{"opening", `{"current_position":0}`, "close", false, false},
		{"opening", `{"current_position":55}`, "open", false, true},
		{"closing", `{"current_position":55}`, "close", false, true},
		{"unknown", `{}`, "open", false, false},
	} {
		a := attrs(json.RawMessage(tc.a))
		a["device_class"] = "shade"
		data, _ := json.Marshal(a)
		s := screenOf(t, [5]string{"cover.shade", tc.state, string(data), `{"controls":"buttons_tilt"}`, ""})
		keys := s.View(now).Pages[0].Tiles[0].Keys["buttons"]
		n := 0
		if tc.id == "close" {
			n = 2
		}
		if len(keys) != 3 || keys[n].ID != tc.id || keys[n].Disabled != tc.disabled || keys[n].Lit != tc.lit {
			t.Fatalf("%s %s: %+v", tc.state, tc.a, keys)
		}
		before := len(got())
		s.Control(0, "cover.shade", tc.id, now)
		if sent := got()[before:]; tc.disabled && len(sent) > 0 || !tc.disabled && (len(sent) != 1 || sent[0].Service != "cover."+tc.id+"_cover") {
			t.Errorf("%s %s %s: %+v", tc.state, tc.a, tc.id, sent)
		}
	}
}

func TestCoverRowsUseCurrentFeatureBits(t *testing.T) {
	now, got := time.Now(), calls(t)
	s := screenOf(t, [5]string{"cover.slats", "open", `{"current_tilt_position":35,"current_position":60,"supported_features":255}`, `{"controls":"buttons_tilt","tilt_open":"50"}`, ""})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	tile := func() Placed { return s.View(now).Pages[0].Tiles[0] }
	p := tile()
	if p.Tilt == nil || p.Tilt.Value != 35 || p.Face.Window.Tilt != 70 || len(p.Keys["tilt"]) != 0 || len(p.Keys["tilt-buttons"]) != 3 {
		t.Fatal("the combined row should draw a motor percentage and keep slat keys on the panel")
	}
	s.Control(0, p.Entity, "tilt-stop", now)
	if len(got()) != 0 || !OpenPanel(0, p.Entity, rev1) {
		t.Fatal("slat stop must be a panel action when a slider is visible")
	}
	s.Control(0, p.Entity, "tilt-stop", now)
	s.adjust(0, p.Entity, "tilt", 50, now)
	if c := got(); len(c) != 2 || c[0].Service != "cover.stop_cover_tilt" || c[1].Service != "cover.set_cover_tilt_position" || c[1].Templates["tilt_position"] != "{{ 50 }}" {
		t.Fatalf("unexpected slat calls: %+v", c)
	}
	if p := tile(); p.Tilt.Value != 50 || p.Face.Window.Tilt != 100 || !p.Keys["tilt-buttons"][0].Disabled {
		t.Fatal("a motor open at fifty percent should show its slats fully open")
	}
	PanelNav(0, p.Entity, rev1, "panel-close")
	set := func(a string) { s.recv.with(func(l *Layout) { l.Tiles[0].A = json.RawMessage(a) }) }
	set(`{"current_tilt_position":100,"supported_features":112}`)
	if p := tile(); p.Tilt != nil || p.Level != nil || len(p.Keys["tilt"]) != 3 || !p.Keys["tilt"][2].Disabled || p.Face.Window.Kind != "blind" {
		t.Fatal("key-only blind should expose its slats and respect a second closed end")
	}
	s.Control(0, p.Entity, "tilt-close", now)
	s.adjust(0, p.Entity, "tilt", 25, now)
	s.Control(0, p.Entity, "tilt-open", now)
	set(`{"current_tilt_position":50,"current_position":40,"supported_features":0}`)
	s.Control(0, p.Entity, "tilt-open", now)
	s.Control(0, p.Entity, "open", now)
	s.adjust(0, p.Entity, "position", 50, now)
	s.adjust(0, p.Entity, "tilt", 50, now)
	if !OpenPanel(0, p.Entity, rev1) {
		t.Fatal("zero supported features should still show the current readings")
	}
	card := s.View(now).Panel
	if card == nil || card.Tile.CoverInfo == nil || card.Tile.CoverInfo.Position != 40 || card.Tile.CoverInfo.Tilt != 50 ||
		card.Tile.Level != nil || card.Tile.Tilt != nil || len(card.Tile.Keys) != 0 {
		t.Fatal("display readings should not grant control")
	}
	PanelNav(0, p.Entity, rev1, "panel-close")
	set(`{"current_tilt_position":35}`)
	s.adjust(0, p.Entity, "tilt", 50, now)
	if c := got(); len(c) != 3 || c[2].Service != "cover.open_cover_tilt" {
		t.Fatalf("stale or unsupported controls sent an action: %+v", c)
	}
}

func TestCoverRowsProtectRealAccessCovers(t *testing.T) {
	now, got := time.Now(), calls(t)
	for _, class := range []string{"garage", "garage_door", "gate", "door"} {
		a := `{"device_class":"` + class + `","current_position":0,"current_tilt_position":35,"supported_features":255}`
		s := screenOf(t, [5]string{"cover.entry", "closed", a, `{"controls":"buttons_tilt","cover_kind":"blind"}`, ""})
		p := s.View(now).Pages[0].Tiles[0]
		if p.Tilt != nil || p.Level != nil || len(p.Keys["tilt"]) != 0 || len(p.Keys["tilt-buttons"]) != 0 {
			t.Fatal("a visual override must not enable access-cover sliders")
		}
		before := len(got())
		s.adjust(0, p.Entity, "tilt", 80, now)
		s.adjust(0, p.Entity, "position", 80, now)
		s.Control(0, p.Entity, "tilt-open", now)
		s.Control(0, p.Entity, "open", now)
		if len(got()) != before || !s.View(now).Pages[0].Tiles[0].Confirm {
			t.Fatal("first open did not wait for confirmation")
		}
		s.Control(0, p.Entity, "open", now.Add(time.Second))
		if c := got()[before:]; len(c) != 1 || c[0].Service != "cover.open_cover" {
			t.Fatalf("wrong confirmed call: %+v", c)
		}
	}
}

func TestCoverRowsFollowFabricDirection(t *testing.T) {
	for _, tc := range []struct{ kind, closes, open, close string }{
		{"blind", "", "arrow-up", "arrow-down"},
		{"blind", "bottom", "arrow-down", "arrow-up"},
		{"awning", "", "arrow-down", "arrow-up"},
		{"gate", "", "arrow-left", "arrow-right"},
		{"curtain", "right", "arrow-right", "arrow-left"},
		{"curtain", "", "arrow-expand-horizontal", "arrow-collapse-horizontal"},
	} {
		open, close := coverArrows(map[string]any{"device_class": tc.kind}, options{Closes: tc.closes})
		if open != tc.open || close != tc.close {
			t.Errorf("%s %s arrows %s and %s", tc.kind, tc.closes, open, close)
		}
	}
}

// A position in the header is never itself permission to move a cover.
func TestCoverReadings(t *testing.T) {
	for _, tc := range []struct {
		a, icon   string
		pos, tilt float64
		battery   int
	}{
		{`{"device_class":"garage","current_position":32,"current_tilt_position":12,"battery_level":19,"supported_features":255}`, "garage-open", 32, -1, 19},
		{`{"device_class":"blind","current_position":-1,"current_tilt_position":101,"battery_level":900,"supported_features":255}`, "blinds-open", -1, -1, -1},
		{`{"device_class":"curtain","current_position":55,"current_tilt_position":35,"supported_features":3,"battery_level":0}`, "curtains", 55, 35, 0},
		{`{"device_class":"gate","current_position":40,"supported_features":3}`, "gate-open", 40, -1, -1},
	} {
		s := screenOf(t, [5]string{"cover.test", "open", tc.a, `{"tilt_open":"50"}`, ""})
		p := s.View(time.Now()).Pages[0].Tiles[0]
		r := p.CoverInfo
		if p.Icon != tc.icon || r == nil || r.Tilt != tc.tilt || r.Position != tc.pos || r.Battery != tc.battery || p.Level != nil || p.Tilt != nil {
			t.Errorf("%s icon %s, readings %+v, unexpected controls %v %v", tc.icon, p.Icon, r, p.Level, p.Tilt)
		}
	}
	for _, raw := range []string{`{"supported_features":"4"}`, `{"supported_features":4.2}`, `{"supported_features":-1}`} {
		s := screenOf(t, [5]string{"cover.bad", "open", raw, `{"controls":"buttons"}`, ""})
		p := s.View(time.Now()).Pages[0].Tiles[0]
		if p.CoverInfo != nil || !p.Passive || len(panelRows(p)) != 0 {
			t.Error("malformed features exposed motor controls")
		}
	}
}

func TestCoverMissingClassAndFeatures(t *testing.T) {
	now, got := time.Now(), calls(t)
	const id = "cover.main"
	for _, a := range []string{`{"current_position":0}`, `{"device_class":"unknown","current_position":0}`} {
		before := len(got())
		s := screenOf(t, [5]string{id, "closed", a, `{"controls":"buttons_tilt","cover_kind":"blind","tap":"toggle"}`, ""})
		p := s.View(now).Pages[0].Tiles[0]
		s.adjust(0, id, "position", 60, now)
		s.Control(0, id, "open", now)
		if p.Level != nil || p.Tilt != nil || len(got()) != before || !s.View(now).Pages[0].Tiles[0].Confirm {
			t.Fatal("opened a classless cover")
		}
		s.Tap(0, id, now.Add(time.Second))
		if len(got()) != before {
			t.Fatal("open confirmation reused for toggle")
		}
		s.Tap(0, id, now.Add(2*time.Second))
		if c := got(); len(c) != before+1 || c[before].Service != "cover.toggle" {
			t.Fatal("confirmed toggle missing")
		}
	}
	for _, a := range []string{`{"device_class":"shade","current_position":50}`, `{"supported_features":4,"current_position":50}`} {
		s := screenOf(t, [5]string{id, "open", a, `{"controls":"position"}`, ""})
		if s.View(now).Pages[0].Tiles[0].Level == nil {
			t.Fatal("lost a declared slider or legacy shade")
		}
	}
}

func TestCoverStatusPanel(t *testing.T) {
	const id = "cover.blind"
	got := calls(t)
	for _, tc := range []struct {
		state, options string
		visible        bool
	}{
		{"closed", "{}", true},
		{"open", `{"tap":"detail"}`, true},
		{"unavailable", "{}", false},
		{"open", `{"tap":"none"}`, false},
		{"open", `{"tap":"toggle"}`, false},
		{"closed", `{"display":"watch"}`, false},
	} {
		s := screenOf(t, [5]string{id, tc.state, `{"device_class":"blind","supported_features":0}`, tc.options, ""})
		old := current.Swap(s)
		opened := OpenPanel(0, id, rev1)
		if opened != tc.visible {
			t.Errorf("status on %s %s: got %v", tc.state, tc.options, opened)
		}
		if opened {
			p := s.View(time.Now()).Panel
			if p == nil || p.Tile.State != tc.state || p.Tile.CoverInfo == nil || p.Tile.CoverInfo.Position != -1 || p.Tile.CoverInfo.Tilt != -1 || p.Tile.Level != nil || p.Tile.Tilt != nil || len(p.Tile.Keys) != 0 || len(p.Tile.Controls) != 1 || p.Tile.Controls[0] != "cover-status" {
				t.Errorf("unexpected status card: %+v", p)
			}
			for _, key := range []string{"open", "stop", "close", "tilt-open", "tilt-stop", "tilt-close"} {
				s.Control(0, id, key, time.Now())
			}
			s.adjust(0, id, "position", 50, time.Now())
			s.adjust(0, id, "tilt", 50, time.Now())
		}
		current.Store(old)
	}
	if len(got()) != 0 {
		t.Fatal("status card issued a command")
	}
}
