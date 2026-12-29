package tessera

import (
	"encoding/json"
	"testing"
	"time"
)

func TestVacuumFloorPlacement(t *testing.T) {
	for _, kind := range []string{"floor", "floor_wood"} {
		t.Run(kind, func(t *testing.T) {
			s := liveRobot(t, kind, "cleaning", true)
			tile := func() Placed { return s.View(time.Now()).Pages[0].Tiles[0] }
			p := tile()
			v := p.Robot
			if v == nil || v.Kind != kind || v.Progress != 42 || v.Room != "Kitchen" || v.Battery != 72 || v.Area != "16.3 m²" {
				t.Fatalf("missing floor or reported status: %+v", v)
			}
			if e, m := RobotMap(p); e != "" || m != "" || v.MapEntity != "" || v.MapMark != "" || len(v.Rooms) != 0 {
				t.Fatal("illustration acquired a map or room picker")
			}
			s.recv.with(func(l *Layout) {
				ptr := &l.Tiles[0]
				ptr.A = json.RawMessage(`{"supported_features":8192,"battery_level":0}`)
				ptr.X = json.RawMessage(`{"bat":99,"chg":1,"vc":{"err":"old","pg":85}}`)
				ptr.State = "docked"
			})
			if v = tile().Robot; v == nil || v.Progress != -1 || !v.Charging || v.Battery != 0 || v.Error != "" {
				t.Fatalf("incorrect dock status: %+v", v)
			}
			s.recv.with(func(l *Layout) { l.Tiles[0].State = "unavailable" })
			p = tile()
			if !p.Gone || !p.Passive || p.Robot == nil || p.Robot.Battery != -1 || p.Robot.Charging || p.Robot.Error != "" || len(p.Keys) != 0 {
				t.Fatal("unavailable floor lost the scene or retained readings and keys")
			}
		})
	}
}

func TestVacuumFloorWithoutMap(t *testing.T) {
	tile := Tile{Entity: "vacuum.study", State: "idle", A: json.RawMessage(`{"supported_features":12468}`)}
	for _, o := range []options{{Controls: "floor", Size: "full"}, {Controls: "floor_wood", Size: "tall", Tap: "none"}} {
		p := describe(tile, o, "")
		if p.Robot == nil || p.Robot.Kind != o.Controls || p.Robot.Progress != -1 || p.Robot.Battery != -1 || p.Passive && len(p.Keys) != 0 {
			t.Errorf("unexpected floor for %+v: %+v", o, p.Robot)
		}
	}
	if p := describe(tile, options{Controls: "floor", Display: "watch"}, ""); p.Robot != nil {
		t.Fatal("floor overrode Watch")
	}
}

func TestVacuumFloorClockFollowsReports(t *testing.T) {
	s := liveRobot(t, "floor", "cleaning", false)
	now := time.Now()
	clock := func(at time.Time) *VacuumTile { return s.View(at).Pages[0].Tiles[0].Robot }
	start := clock(now)
	if start == nil || start.floor == nil {
		t.Fatal("missing active illustration")
	}
	at := start.floor.since
	if work, age := start.FloorTime(at.Add(5 * time.Second)); work != 5*time.Second || age != work {
		t.Fatal("cleaning did not advance")
	}
	report := func(seq int, state string) {
		body := `"op":"state","i":0,"entity":"vacuum.demo","state":"` + state + `","a":{"supported_features":8220}`
		if ack := s.recv.Receive(packet(seq, rev1, body)); ack.Status != StatusSynced {
			t.Fatal(ack.Status)
		}
	}
	report(5, "cleaning")
	if clock(now).floor != start.floor {
		t.Fatal("another cleaning report restarted the scene")
	}
	report(6, "paused")
	paused := clock(now)
	if paused.floor == nil || paused.floor.running || paused.floor.swept != paused.floor.since.Sub(at) {
		t.Fatal("pause forgot the lane")
	}
	if work, _ := paused.FloorTime(now.Add(time.Minute)); work != paused.floor.swept {
		t.Fatal("paused robot advanced")
	}
	report(7, "cleaning")
	if resumed := clock(now).floor; resumed == nil || !resumed.running || resumed.swept != paused.floor.swept {
		t.Fatal("resume lost elapsed cleaning")
	}
	if clock(s.recv.feed.until).floor != nil || clock(now).floor == nil {
		t.Fatal("a stale view must stay still without changing the live clock")
	}
	if stored := s.recv.active.clone(); stored.Tiles[0].floor != nil || stored.forDisk().Tiles[0].State != "unavailable" {
		t.Fatal("carried vacuum status into a saved layout")
	}
	report(8, "docked")
	if clock(now).floor != nil {
		t.Fatal("docking left a running clock")
	}
}
