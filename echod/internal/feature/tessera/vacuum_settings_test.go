package tessera

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const robotOptions = `{"mode":{"e":"select.demo_cleaning_mode","s":"vac_and_mop","o":["vacuum","vac_and_mop","mop"],"l":["Vacuum","Vac & mop","Mop"],"r":"vbm"},"water":{"e":"select.demo_mop_intensity","s":"standard","o":["mild","standard","intense"],"l":["Mild","Standard","Intense"]}}`

func TestTesseraLinkedVacuumSettings(t *testing.T) {
	s := liveRobot(t, "rooms", "docked", true)
	update := func(x string) { s.recv.with(func(l *Layout) { l.Tiles[0].X = json.RawMessage(x) }) }
	update(robotOptions)
	now := time.Now()
	v := func() View { return s.View(now) }
	panel := func() *Panel { return v().Panel }
	hit := func(k string) {
		now = now.Add(time.Second)
		s.Control(0, "vacuum.demo", k, now)
	}
	log := calls(t)
	m := v().Pages[0].Tiles[0].VacuumSettings
	if len(m) != 6 || !m[1].Active || !m[4].Active || m[5].Label != "Intense" {
		t.Fatal("incomplete cleaning choices")
	}
	hit(m[0].Key)
	hit(m[0].Key)
	if len(log()) != 0 || !OpenPanel(0, "vacuum.demo", rev1) {
		t.Fatal("options available outside the panel or missing option panel")
	}
	hit(m[1].Key)
	hit(m[0].Key)
	if p := panel(); p == nil || !p.Tile.ConfirmPress || p.Tile.Selected != m[0].Key || len(log()) > 0 {
		t.Fatal("expected confirmation of vacuum-only")
	}
	hit(m[4].Key) // current option cancels
	hit(m[0].Key)
	hit(m[5].Key)
	if len(log()) != 0 {
		t.Fatal("a different option consumed the previous confirmation")
	}
	hit(m[5].Key)
	hit(m[2].Key)
	hit(m[2].Key)
	c := log()
	if len(c) != 2 || c[0].Data["entity_id"] != "select.demo_mop_intensity" || c[0].Data["option"] != "intense" || c[1].Data["entity_id"] != "select.demo_cleaning_mode" || c[1].Data["option"] != "mop" {
		t.Fatalf("unexpected options %+v", c)
	}
	for _, v := range c {
		if !v.Secret || v.Service != "select.select_option" {
			t.Fatal("unrelated operation or public data")
		}
	}
	hit(m[3].Key)
	update(strings.Replace(robotOptions, `"s":"vac_and_mop"`, `"s":"vacuum"`, 1))
	hit(m[3].Key)
	if p := panel(); p == nil || len(p.Tile.VacuumSettings) != 3 || len(log()) != 2 {
		t.Fatal("vacuum-only retained water options")
	}
	update(robotOptions)
	hit(m[0].Key)
	s.recv.managerEnabled(false)
	hit(m[0].Key)
	if panel() != nil || len(log()) != 2 || len(v().Pages[0].Tiles[0].VacuumSettings) > 0 {
		t.Fatal("settings survived disabled manager")
	}
}

func TestTesseraRobotSettingsValidateSource(t *testing.T) {
	s := liveRobot(t, "buttons", "docked", true)
	for _, replace := range [][2]string{
		{"select.demo_cleaning_mode", "button.execute"}, {"select.demo_cleaning_mode", "select.one,select.two"},
		{`"s":"vac_and_mop"`, `"s":"unknown"`}, {"vbm", "v?"}, {"vbm", "vxy"},
		{`"o":["vacuum"`, `"o":["{{ value }}"`}, {`"o":["vacuum"`, `"o":["mop"`},
		{`"l":["Vacuum",`, `"l":[`},
	} {
		s.recv.with(func(l *Layout) {
			l.Tiles[0].X = json.RawMessage(strings.Replace(robotOptions, replace[0], replace[1], 1))
		})
		if OpenPanel(0, "vacuum.demo", rev1) {
			t.Fatal("accepted malformed robot selection")
		}
	}
	s.recv.with(func(l *Layout) { l.Tiles[0].X = json.RawMessage(robotOptions); l.Tiles[0].State = "cleaning" })
	if OpenPanel(0, "vacuum.demo", rev1) {
		t.Fatal("robot settings opened during active run")
	}
}

// The device reports fan choices even while mopping. Its own attributes
// can also carry a fallback list, which must obey the same mode.
func TestVacuumSheetSuctionByMode(t *testing.T) {
	s := liveRobot(t, "buttons", "docked", true)
	const fan = `"fan":{"o":["low","high"],"l":["Quiet","Powerful"]}`
	const fields = `{"supported_features":32,"fan_speed_list":["fallback"],"techo5_fan_speeds":["fake"],"techo5_fan_words":["Fake"]}`
	for _, tc := range []struct {
		name, mode, roles, state string
		speeds, water            bool
	}{
		{"both", "mix", "abmv", "docked", true, true},
		{"mop", "wet", "abmv", "docked", false, true},
		{"auto", "smart", "abmv", "docked", false, false},
		{"dry", "dry", "abmv", "docked", true, false},
		{"mopping now", "wet", "abmv", "cleaning", false, false},
		{"vacuuming now", "dry", "abmv", "cleaning", true, false},
		{"unmatched", "other", "abmv", "docked", false, false},
		{"missing role", "dry", "abm", "docked", false, false},
		{"invalid role", "dry", "ab?v", "docked", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := `{"mode":{"e":"select.mode","s":"` + tc.mode + `","o":["smart","mix","wet","dry"],"l":["Auto","Both","Mop","Vacuum"],"r":"` + tc.roles + `"},` + fan + `,"water":{"e":"select.water","s":"mid","o":["mid"],"l":["Medium"]}}`
			s.recv.with(func(l *Layout) {
				robot := &l.Tiles[0]
				robot.A, robot.X, robot.State = json.RawMessage(fields), json.RawMessage(x), tc.state
			})
			_, a, ok := SheetEntity(0, "vacuum.demo", rev1)
			if !ok {
				t.Fatal("lost the vacuum card")
			}
			if tc.speeds {
				speeds, _ := a["techo5_fan_speeds"].([]any)
				words, _ := a["techo5_fan_words"].([]any)
				if len(speeds) != 2 || speeds[0] != "low" || len(words) != 2 || words[0] != "Quiet" {
					t.Fatal("lost fan choices or translated labels")
				}
			} else if a["techo5_fan_speeds"] != nil || a["techo5_fan_words"] != nil || a["fan_speed_list"] != nil {
				t.Fatal("the mode left a speed source available")
			}
			choices := s.View(time.Now()).Pages[0].Tiles[0].VacuumSettings
			if (len(choices) == 5) != tc.water {
				t.Fatal("unexpected water choices")
			}
		})
	}
}

// A direct fan command uses the robot, never the mode select. Disabling
// linked edits must neither hide its own supported speeds nor free it
// from the current mode. A stale report cannot keep those speeds alive.
func TestVacuumSheetSpeedScope(t *testing.T) {
	s := liveRobot(t, "buttons", "docked", false)
	update := func(seq int, mode string) {
		t.Helper()
		body := `"op":"state","i":0,"entity":"vacuum.demo","state":"docked","a":{"supported_features":32,"fan_speed_list":["low"]}`
		if mode != "" {
			body += `,"x":` + strings.Replace(robotOptions, `"s":"vac_and_mop"`, `"s":"`+mode+`"`, 1)
		}
		if a := s.recv.Receive(packet(seq, rev1, body)); a.Status != StatusSynced {
			t.Fatal(a.Status)
		}
	}
	check := func(speeds bool) {
		t.Helper()
		_, a, ok := SheetEntity(0, "vacuum.demo", rev1)
		if !ok || (a["fan_speed_list"] != nil) != speeds || a["techo5_vacuum_options"] != false {
			t.Fatalf("expected speed availability %v without linked options", speeds)
		}
	}
	update(5, "vacuum")
	check(true)
	update(6, "mop")
	check(false)
	update(7, "") // a legacy row with only the robot's speed list
	check(true)
	update(8, "vac_and_mop")
	check(true)
	if _, _, ok := SheetEntity(0, "vacuum.demo", "other"); ok {
		t.Fatal("accepted another layout")
	}
	s.recv.with(func(l *Layout) { s.recv.feed.lost = true })
	check(false)
	s.recv.with(func(l *Layout) { l.Tiles[0].O = json.RawMessage(`{"tap":"none"}`) })
	if _, _, ok := SheetEntity(0, "vacuum.demo", rev1); ok {
		t.Fatal("opened a view-only vacuum")
	}
}

func TestVacuumSheetModeSummary(t *testing.T) {
	s := liveRobot(t, "buttons", "docked", true)
	const mode = `"mode":{"e":"select.cycle","s":"custom","o":["custom"],"l":["Adaptive"],"r":"a"}`
	const fan = `,"fan":{"o":["quiet"]}`
	const water = `,"water":{"e":"select.wet","s":"mid","o":["mid"],"l":["Medium"]}`
	for _, tc := range []struct {
		x, label string
		auto     bool
	}{
		{mode + fan + water, "Adaptive", true},
		{mode + fan, "Adaptive", false},
		{mode + water, "Adaptive", false},
		{mode + fan + strings.Replace(water, "select.wet", "select.cycle", 1), "Adaptive", false},
		{strings.Replace(mode, `"r":"a"`, `"r":"m"`, 1) + fan + water, "Adaptive", false},
		{strings.Replace(mode, "custom", "other", 1), "", false},
		{"", "", false},
	} {
		s.recv.with(func(l *Layout) {
			l.Tiles[0].X = json.RawMessage("{" + tc.x + "}")
			l.Tiles[0].A = json.RawMessage(`{"supported_features":32,"techo5_vacuum_mode":"Fake","techo5_vacuum_auto":true}`)
		})
		_, a, ok := SheetEntity(0, "vacuum.demo", rev1)
		label, _ := a["techo5_vacuum_mode"].(string)
		if !ok || label != tc.label || (a["techo5_vacuum_auto"] == true) != tc.auto {
			t.Fatalf("unexpected mode %q or automatic levels %v", label, a["techo5_vacuum_auto"])
		}
	}
}
