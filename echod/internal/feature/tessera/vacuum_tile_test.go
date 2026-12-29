package tessera

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

const robotFacts = `{"bat":72,"room":"Kitchen","vc":{"map":{"e":"image.demo_floor","m":"2026-12-28T12:34:56+00:00"},"rooms":[["kitchen","Kitchen","F04DE",0],["dining","Dining","",0],["hall","Hall","F0769",1]],"floors":["Ground","Upstairs"],"rt":[["button.demo_floor","Ground floor"],["button.demo_spot","Spot clean"]],"pg":42,"ar":16.3}}`

func liveRobot(t *testing.T, kind, state string, enabled bool) *Screen {
	t.Helper()
	managerPeer(t)
	r, _ := newTestReceiver(t)
	r.managerEnabled(enabled)
	hello(t, r)
	for i, body := range []string{
		`"op":"begin","pages":1,"tiles":1,"inbox":"text.synthetic_tile_settings"`,
		`"op":"page","p":0,"title":"Home"`,
		`"op":"tile","i":0,"slot":0,"entity":"vacuum.demo","name":"Kitchen","state":"` + state + `","a":{"supported_features":28852},"o":{"size":"square","controls":"` + kind + `"},"x":` + robotFacts,
		`"op":"commit"`,
	} {
		if ack := r.Receive(packet(i+1, rev1, body)); ack.Status != StatusSynced && ack.Status != StatusLoading {
			t.Fatalf("bad tile fixture %d: %s", i+1, ack.Status)
		}
	}
	s := newScreen(r, grid{columns: 4, rows: 2})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	return s
}

func TestTesseraVacuumLargeFaces(t *testing.T) {
	s := liveRobot(t, "map_rooms", "cleaning", true)
	placed := func() Placed { return s.View(time.Now()).Pages[0].Tiles[0] }
	p := placed()
	v := p.Robot
	if v == nil || v.Kind != "map_rooms" || v.Battery != 72 || v.Room != "Kitchen" || v.Progress != 42 || v.Area != "16.3 m²" || len(v.Rooms) != 3 || v.Rooms[2].Floor != "Upstairs" || v.Rooms[0].Key != "" {
		t.Fatalf("incomplete robot reading: %+v", v)
	}
	if e, m := RobotMap(p); e != "image.demo_floor" || m == "" {
		t.Fatal("missing current map")
	}
	for _, bad := range []string{"https://not-a-map.invalid/x", "camera.a?query", "image.a/path", "image.demo,other", "image.", "sensor.x", "camera.a.b"} {
		s.recv.with(func(l *Layout) {
			l.Tiles[0].X = json.RawMessage(strings.Replace(robotFacts, "image.demo_floor", bad, 1))
		})
		if placed().Robot.MapEntity != "" {
			t.Error("unsafe map reference accepted")
		}
	}
	for _, mark := range []string{"o123456", "2026~", ""} {
		s.recv.with(func(l *Layout) {
			l.Tiles[0].X = json.RawMessage(strings.Replace(robotFacts, "2026-12-28T12:34:56+00:00", mark, 1))
		})
		if placed().Robot.MapEntity != "" {
			t.Error("manager-only picture replaced with generic map")
		}
	}
	s.recv.with(func(l *Layout) {
		tile := &l.Tiles[0]
		tile.State = "docked"
		tile.A = json.RawMessage(`{"supported_features":28852,"battery_level":94}`)
		tile.X = json.RawMessage(`{"chg":1,"vc":{"map":{"e":"camera.demo_map","m":"new"}}}`)
	})
	if e, _ := RobotMap(p); e != "" {
		t.Error("old frame gained access to replacement camera")
	}
	p = placed()
	if e, _ := RobotMap(p); e != "camera.demo_map" || p.Robot.Progress != -1 || p.Robot.Battery != 94 || !p.Robot.Charging {
		t.Fatal("docked state, charging or camera wrong")
	}
	if keys := p.Keys["buttons"]; len(keys) != 1 || keys[0].ID != "start" {
		t.Errorf("docked controls %+v", keys)
	}
	s.recv.managerEnabled(false)
	if e, _ := RobotMap(p); e != "" || placed().Robot.MapEntity != "" {
		t.Fatal("revoked map still active")
	}
}

func TestTesseraVacuumOrdersAndControls(t *testing.T) {
	s := liveRobot(t, "rooms", "docked", false)
	log := calls(t)
	p := func() Placed { return s.View(time.Now()).Pages[0].Tiles[0] }
	hit := func(id string) { s.Control(0, "vacuum.demo", id, time.Now()) }
	pick := func(i int) { hit(p().Robot.Rooms[i].Key) }
	if p().Robot.MapEntity != "" || len(p().Choices) != 0 {
		t.Fatal("linked actions offered without permission")
	}
	pick(2)
	pick(1)
	pick(0)
	pick(1)
	hit("start")
	hit("vacuum-clean:kitchen,hall")
	want := []string{"hall", "kitchen"}
	got := p()
	id := cleanKey(want)
	if !slices.Equal(got.Robot.Picked, want) || !slices.ContainsFunc(got.Keys["buttons"], func(k ControlKey) bool { return k.ID == id }) || len(log()) != 0 {
		t.Fatalf("wrong order or unintended start: %v", got.Robot.Picked)
	}
	hit(id)
	hit(id)
	if c := log(); len(c) != 1 || !c[0].Secret || c[0].Service != "vacuum.clean_area" || c[0].Data["entity_id"] != "vacuum.demo" || c[0].Templates["cleaning_area_id"] != `{{ ["hall","kitchen"] }}` {
		t.Fatalf("wrong ordered action %+v", c)
	}
	pick(1)
	if ids := TakeVacuumRooms(0, "vacuum.demo", rev1); !slices.Equal(ids, []string{"dining"}) || len(p().Robot.Picked) != 0 {
		t.Error("sheet did not consume picks")
	}
	pick(2)
	CancelPending()
	hit("vacuum-clean:hall")
	pick(2)
	s.recv.with(func(l *Layout) { l.Tiles[0].X = json.RawMessage(strings.ReplaceAll(robotFacts, "hall", "den")) })
	hit("vacuum-clean:hall")
	if len(log()) != 1 || len(p().Robot.Picked) != 0 {
		t.Error("stale room command changed the target")
	}
	pick(0)
	hello(t, s.recv)
	hit("vacuum-clean:kitchen")
	if len(log()) != 1 || p().Robot.Rooms[0].Key != "" {
		t.Error("previous connection's room selection still usable")
	}
}

func TestTesseraVacuumLargePermissionAndFailures(t *testing.T) {
	s := liveRobot(t, "routines", "docked", true)
	log := calls(t)
	now := time.Now()
	p := func() Placed { return s.View(now).Pages[0].Tiles[0] }
	hit := func(id string) {
		now = now.Add(time.Second)
		s.Control(0, "vacuum.demo", id, now)
	}
	target := "vacuum-routine:" + p().Choices[1].Value
	hit(target)
	if !p().ConfirmPress || len(log()) > 0 {
		t.Fatal("missing confirmation")
	}
	hit(target)
	if c := log(); len(c) != 1 || c[0].Service != "button.press" || c[0].Data["entity_id"] != "button.demo_spot" {
		t.Fatal("wrong routine")
	}
	for _, state := range []string{"cleaning", "error", "paused", "returning", "unknown"} {
		s.recv.with(func(l *Layout) { l.Tiles[0].State = state })
		hit(target)
		hit(target)
		if len(p().Choices) > 0 || len(log()) != 1 {
			t.Errorf("a routine was available in %s", state)
		}
	}
	s.recv.with(func(l *Layout) { l.Tiles[0].State = "docked" })
	s.recv.managerEnabled(false)
	hit(target)
	hit(target)
	if len(log()) != 1 {
		t.Fatal("stale routine ran")
	}
	s.recv.with(func(l *Layout) {
		tile := &l.Tiles[0]
		tile.O = json.RawMessage(`{"size":"square","controls":"map_rooms"}`)
		tile.A = json.RawMessage(`{"supported_features":0}`)
		tile.State = "error"
		tile.X = json.RawMessage(`{"vc":{"err":"Main brush jammed","unmapped":1}}`)
	})
	if v := p().Robot; v == nil || !v.Unmapped || v.Error != "Main brush jammed" || len(p().Keys["buttons"]) != 0 {
		t.Fatal("bad error or unsupported controls")
	}
	s.recv.with(func(l *Layout) {
		tile := &l.Tiles[0]
		tile.State = "docked"
		tile.A = json.RawMessage(`{"supported_features":16384}`)
		tile.X = json.RawMessage(`{"vc":{"rooms":[["a,b","No"],["{{ fake }}","No"],["ok","Valid"]]}}`)
	})
	if rooms := p().Robot.Rooms; len(rooms) != 1 || rooms[0].ID != "ok" {
		t.Errorf("invalid room IDs accepted: %+v", rooms)
	}
	hit("vacuum-pick:a,b::No")
	hit("vacuum-clean:a,b")
	hit("start")
	if len(log()) != 1 {
		t.Fatal("unsupported action sent")
	}
}

func TestTesseraRobotButtonRows(t *testing.T) {
	for _, state := range []struct{ state, want string }{
		{"docked", "start"}, {"idle", "start,dock"}, {"cleaning", "pause,dock"}, {"paused", "start,dock"}, {"returning", "stop"}, {"error", "dock"}, {"unknown", ""}, {"unavailable", ""},
	} {
		for _, kind := range []string{"buttons", "rooms", "map", "routines", "map_rooms", "floor", "floor_wood"} {
			o := options{Controls: kind}
			p := describe(Tile{Entity: "vacuum.demo", State: state.state, A: json.RawMessage(`{"supported_features":8220,"battery_level":70}`), X: json.RawMessage(`{"bat":99}`)}, o, "")
			var ids []string
			for _, k := range p.Keys["buttons"] {
				ids = append(ids, k.ID)
			}
			if strings.Join(ids, ",") != state.want {
				t.Errorf("%s %s got %v", kind, state.state, ids)
			}
			if state.state != "unknown" && state.state != "unavailable" && !strings.HasSuffix(p.Value, " · 70%") {
				t.Error("missing battery or fallback replacing native value")
			}
		}
	}
	tile := Tile{Entity: "vacuum.demo", State: "docked", X: json.RawMessage(`{"bat":0}`)}
	if p := describe(tile, options{Controls: "buttons"}, ""); !strings.HasSuffix(p.Value, " · 0%") || len(p.Keys["buttons"]) != 0 {
		t.Error("battery fallback missing or controls inferred")
	}
	if p := describe(tile, options{Sub: "text:Ready"}, ""); p.Value != "Ready" {
		t.Error("overrode an explicit subtitle")
	}
	for _, bad := range []string{`{"supported_features":"8192"}`, `{"supported_features":-1}`, `{"supported_features":8192.5}`} {
		tile.A = json.RawMessage(bad)
		if p := describe(tile, options{Controls: "buttons"}, ""); len(p.Keys["buttons"]) != 0 {
			t.Error("malformed flags enabled a start")
		}
	}
}

func TestTesseraRobotReturningCannotStart(t *testing.T) {
	s := screenOf(t, [5]string{"vacuum.demo", "docked", `{"supported_features":8220}`, `{"controls":"buttons"}`, ""})
	got := calls(t)
	s.recv.with(func(l *Layout) { l.Tiles[0].State = "returning" })
	for _, id := range []string{"start", "dock", "stop"} {
		s.Control(0, "vacuum.demo", id, time.Now())
	}
	if c := got(); len(c) != 1 || c[0].Service != "vacuum.stop" {
		t.Fatalf("unexpected return trip calls %+v", c)
	}
}

func TestTesseraRobotIdentityOptions(t *testing.T) {
	for _, kind := range []string{"buttons", "map", "map_rooms", "rooms", "routines"} {
		for _, tc := range []struct{ icon, sub, badge, value string }{
			{"", "", "robot-vacuum", "Docked · 84%"},
			{`"none"`, "none", "", ""},
			{`"mdi:home"`, "text:All set", "home", "All set"},
		} {
			raw := Tile{Entity: "vacuum.demo", Name: "Robot", State: "docked", Icon: json.RawMessage(tc.icon), A: json.RawMessage(`{"supported_features":28852}`), X: json.RawMessage(`{"bat":84,"chg":1}`), O: json.RawMessage(`{"size":"square","controls":"` + kind + `","sub":"` + tc.sub + `"}`)}
			p := describe(raw, tileOptions(raw), "en")
			if p.Icon != tc.badge || p.Value != tc.value || kind != "buttons" && (p.Robot == nil || p.Robot.CustomStatus != (tc.sub != "")) {
				t.Errorf("%s %q %q: badge %q, caption %q, robot %+v", kind, tc.icon, tc.sub, p.Icon, p.Value, p.Robot)
			}
		}
	}
}
