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
