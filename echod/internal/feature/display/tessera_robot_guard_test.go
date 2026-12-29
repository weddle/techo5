//go:build !dot && !spot

package display

import (
	"image"
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraRobotSheetMatchesTile(t *testing.T) {
	d, _ := wakeRig(t, true)
	const all = `{"supported_features":8220}`
	for _, tc := range []struct{ state, attrs, run, other string }{
		{"idle", all, "vacuum.start", "vacuum.return_to_base"},
		{"docked", all, "vacuum.start", ""},
		{"cleaning", all, "vacuum.pause", "vacuum.return_to_base"},
		{"paused", all, "vacuum.start", "vacuum.return_to_base"},
		{"returning", all, "vacuum.stop", ""},
		{"error", all, "", "vacuum.return_to_base"},
		{"cleaning", `{"supported_features":12}`, "vacuum.pause", "vacuum.stop"},
		{"cleaning", `{"supported_features":8}`, "vacuum.stop", ""},
		{"docked", `{"supported_features":1}`, "vacuum.turn_on", ""},
		{"returning", `{"supported_features":2}`, "vacuum.turn_off", ""},
		{"unknown", all, "", ""},
		{"other", all, "", ""},
		{"idle", `{}`, "", ""},
		{"idle", `{"supported_features":"8220"}`, "", ""},
		{"idle", `{"supported_features":-1}`, "", ""},
		{"idle", `{"supported_features":8220.5}`, "", ""},
		{"idle", `{"supported_features":33562652}`, "", ""},
	} {
		l := tessOneControl("vacuum.robot", tc.state, tc.attrs, `{"controls":"buttons"}`, `{}`)
		tessera.Preview(l, 4, 2)
		if !d.tessSheet(&dashTile{entity: "vacuum.robot", tess: 1, tessRev: l.Rev}) {
			t.Fatalf("%s %s: missing card", tc.state, tc.attrs)
		}
		v := d.vacuumViewNow()
		if v == nil {
			t.Fatal("card retired")
		}
		run, _, _, _ := v.now.runService()
		if run != tc.run || v.now.secondService() != tc.other {
			t.Fatalf("%s %s: got %q %q", tc.state, tc.attrs, run, v.now.secondService())
		}
		var want []string
		for _, service := range []string{tc.run, tc.other} {
			switch service {
			case "vacuum.start", "vacuum.turn_on":
				want = append(want, "start")
			case "vacuum.stop", "vacuum.turn_off":
				want = append(want, "stop")
			case "vacuum.pause":
				want = append(want, "pause")
			case "vacuum.return_to_base":
				want = append(want, "dock")
			}
		}
		current, _ := tessera.Current()
		var got []string
		for _, k := range current.Pages[0].Tiles[0].Keys["buttons"] {
			got = append(got, k.ID)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%s %s: inline keys %v, want %v", tc.state, tc.attrs, got, want)
		}
	}
}

func TestTesseraRobotSheetRechecksDrawnAction(t *testing.T) {
	d, _ := wakeRig(t, true)
	calls := tessCalls(t)
	l := vacuumRoomsLayout()
	tessera.Preview(l, 4, 2)
	if !d.tessSheet(&dashTile{entity: "vacuum.robot", tess: 1, tessRev: l.Rev}) {
		t.Fatal("missing robot sheet")
	}
	report := func(state, attrs string) {
		l.Tiles[0].State = state
		l.Tiles[0].A = []byte(attrs)
		tessera.Preview(l, 4, 2)
	}
	draw := func(kind int, service string) image.Point {
		t.Helper()
		v := d.vacuumViewNow()
		if v == nil {
			t.Fatal("sheet closed")
		}
		d.r.draw(scene{now: time.Now(), phase: "idle", showDash: true, dashMode: config.DashboardTessera, dashVacuum: v, tessOn: true})
		for _, z := range d.r.vacuumZones {
			if z.kind == kind && z.id == service {
				return z.r.Min.Add(z.r.Max).Div(2)
			}
		}
		t.Fatalf("missing action %s", service)
		return image.Point{}
	}
	tap := func(p image.Point) {
		t.Helper()
		if !d.vacuumTap(p.X, p.Y) {
			t.Fatal("tap left the sheet")
		}
	}
	const all = `{"supported_features":32764}`
	const pauseStop = `{"supported_features":12}`
	start := draw(vacuumPartRun, "vacuum.start")
	for _, state := range []string{"error", "returning", "unknown"} {
		report(state, all)
		tap(start)
		if now := d.vacuumViewNow(); now == nil || now.now.spot() || len(now.now.rooms()) > 0 {
			t.Fatal("separate job allowed", state)
		}
	}
	report("docked", `{"supported_features":8192.5}`)
	tap(start)
	report("cleaning", all)
	dock := draw(vacuumPartDock, "vacuum.return_to_base")
	report("cleaning", pauseStop)
	tap(dock)
	stop := draw(vacuumPartDock, "vacuum.stop")
	report("cleaning", all)
	tap(stop)
	if len(calls()) != 0 {
		t.Fatal("stale control acted")
	}
	report("cleaning", pauseStop)
	tap(draw(vacuumPartDock, "vacuum.stop"))
	report("returning", all)
	tap(draw(vacuumPartRun, "vacuum.stop"))
	got := calls()
	if len(got) != 2 {
		t.Fatalf("stop calls %d", len(got))
	}
	for _, c := range got {
		if c.Service != "vacuum.stop" || c.Data["entity_id"] != "vacuum.robot" {
			t.Fatal("wrong stop action")
		}
	}
	report("docked", all)
	start = draw(vacuumPartRun, "vacuum.start")
	d.editVacuum("vacuum.robot", func(s *vacuumSheet) { s.picks = []string{"kitchen"} })
	tap(start)
	if len(calls()) != 2 {
		t.Fatal("a room selection started the whole robot")
	}
}

// Check a previously drawn speed against fresh sensor values without
// sending input. The sheet and its service guard share this list.
func TestTesseraRobotSheetCurrentSpeed(t *testing.T) {
	wakeRig(t, true)
	const attrs = `{"supported_features":32,"fan_speed_list":["low","high"]}`
	const mode = `{"mode":{"e":"select.robot","s":"cycle","o":["cycle"],"l":["Programme"],"r":"`
	s := vacuumSheet{entity: "vacuum.robot", opened: &sheetOrigin{tile: 1}}
	for _, tc := range []struct {
		role, attributes string
		allowed          bool
	}{
		{"v", attrs, true}, {"m", attrs, false}, {"a", attrs, false},
		{"b", attrs, true}, {"v", `{"supported_features":0,"fan_speed_list":["low"]}`, false},
		{"v", `{"supported_features":32}`, false},
	} {
		l := tessOneControl(s.entity, "docked", tc.attributes, `{}`, mode+tc.role+`"}}`)
		tessera.Preview(l, 4, 2)
		s.opened.rev = l.Rev
		now, ok := s.robotNow()
		if !ok || slices.Contains(now.speeds(), "low") != tc.allowed || now.options {
			t.Fatalf("role %s: stale speed or unexpected linked options", tc.role)
		}
		zones, card, screen := vacuumPartsOn(image.Pt(240, 240), &vacuumView{now: now})
		counts := checkDialog(t, screen, card, zones)
		if (counts[vacuumPartSpeed] > 0) != tc.allowed || counts[vacuumPartSpeedMore] != 0 {
			t.Fatalf("role %s: unexpected speed keys %v", tc.role, counts)
		}
	}
}
