package tessera

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTesseraStructuredCards(t *testing.T) {
	raw := func(s string) json.RawMessage { return []byte(s) }
	agenda := agendaOf(raw(`{"cal":{"d":[2026,12,29],"e":[[900,930,0,0,"Practice"],[-60,120,5,0,"private title"],[80,20,0,0,"invalid"]],"m":2}}`))
	if agenda == nil || len(agenda.Events) != 2 || agenda.More != 2 || agenda.Events[0].Title != "Practice" ||
		!agenda.Events[1].Private || !agenda.Events[1].AllDay || agenda.Events[1].Title != "" {
		t.Fatalf("calendar %+v", agenda)
	}
	meter := meterOf(Tile{State: "642", O: raw(`{"min":400,"max":1600,"segments":3,"thresholds":[800,1200],"colors":[65280,16776960,16711680]}`)})
	if meter == nil || meter.Value != 642 || meter.Min != 400 || meter.Max != 1600 || len(meter.Limits) != 2 || meter.Limits[1] != 1200 || meter.Colors[2].R != 255 {
		t.Fatalf("meter %+v", meter)
	}
	for _, bad := range []string{"NaN", "-Inf", "unknown", ""} {
		if meterOf(Tile{State: bad, O: raw("{}")}) != nil {
			t.Fatal("invalid reading shown as a number")
		}
	}
	timer := faceOf(Tile{Entity: "timer.tea", State: "paused", X: raw(`{"dur":"0:10:00","rem":"0:04:02","end":2000000000}`)}, options{})
	if timer == nil || timer.End != 0 || timer.Remaining != 242 || timer.Duration != 600 {
		t.Fatal("paused timer changed with time")
	}
	power := faceOf(Tile{Entity: "screen.energy", X: raw(`{"h":2,"p":[0,480,0,0,0,480]}`)}, options{})
	if power.Power == nil || power.Power.Watts[5] != 480 {
		t.Fatal("power flow lost its load")
	}
	for _, entity := range []string{"screen.energy_today", "screen.solar_today"} {
		energy := func(series string) *EnergyDay {
			return faceOf(Tile{Entity: entity, X: raw(`{"et":{"k":["solar"],"s":[[` + series + `]],"u":0}}`)}, options{}).Energy
		}
		if energy("null,null") != nil || energy("0,null") == nil {
			t.Fatal("missing samples conflated with measured zero")
		}
	}
	hours := hours(raw(`{"hours":[{"t":"08:00","c":"cloudy","h":42},{"t":"09:00","c":"clear-night","h":0}]}`))
	if len(hours) != 2 || hours[0].Name != "08:00" || hours[0].HasLow || !hours[1].HasHigh || hours[1].High != 0 {
		t.Fatalf("hourly %+v", hours)
	}
}

func TestEnergyDaySamples(t *testing.T) {
	for _, raw := range []string{
		`{}`, `{"et":{"k":["grid"],"s":[],"u":0}}`,
		`{"et":{"k":["grid"],"s":[[null,null]],"u":0}}`,
		`{"et":{"k":["grid"],"s":[[1,0]]}}`,
		`{"et":{"k":["grid"],"s":[[-1,null]],"u":1}}`,
		`{"et":{"k":["grid"],"s":[[1,0]],"u":-1}}`,
	} {
		tile := Tile{Entity: "screen.energy_today", State: "ok", X: json.RawMessage(raw)}
		if f := faceOf(tile, options{}); f.Energy != nil || !f.NoReadings {
			t.Errorf("day with invalid samples showed a total %q", raw)
		}
		tile.State = "unknown"
		if faceOf(tile, options{}).NoReadings {
			t.Error("unknown state replaced by empty status")
		}
	}
}

func TestEnergyPowerSamples(t *testing.T) {
	for _, readings := range []string{"0,null,0,0,0,0", "0,480,0,0,0,null", "0,480,0,0,0", "0,-1,0,0,0,0"} {
		tile := Tile{Entity: "screen.energy", X: json.RawMessage(`{"h":3,"p":[` + readings + `]}`)}
		var q energyQuery
		if faceOf(tile, options{}).Power != nil || q.source(tile, "solar") {
			t.Errorf("accepted incomplete readings %q", readings)
		}
	}
	if p := powerOf(json.RawMessage(`{"h":2,"p":[0,0,0,0,0,0]}`)); p == nil || p.Watts[1] != 0 || p.Watts[5] != 0 {
		t.Fatal("lost a measured zero")
	}
}

func TestTesseraTimerFields(t *testing.T) {
	for _, tc := range []struct {
		state, extras string
		end           int64
		remaining     int
	}{
		{"idle", `{"dur":"0:07:00","end":2000000000,"rem":"0:02:09"}`, 0, 420},
		{"idle", `{"dur":"12:07:00"}`, 0, 43620},
		{"active", `{"dur":"0:07:00","end":2000000000}`, 2000000000, 0},
		{"paused", `{"rem":"0:02:09","end":2000000000}`, 0, 129},
		{"paused", `{"rem":"0:00:00"}`, 0, 0},
		{"active", `{"rem":"0:00:32","end":253402300800}`, 0, 32},
		{"idle", `{"rem":"0:03:00"}`, 0, -1},
		{"idle", `{"dur":"+1:02:03"}`, 0, -1},
		{"idle", `{"dur":"0:7:0"}`, 0, -1},
		{"idle", `{"dur":"0:60:00"}`, 0, -1},
		{"idle", `{"dur":"0:00:00"}`, 0, -1},
		{"paused", `{"rem":"oops","dur":"0:07:00"}`, 0, -1},
		{"unavailable", `{"dur":"0:07:00"}`, 0, -1},
	} {
		f := faceOf(Tile{Entity: "timer.tea", State: tc.state, X: json.RawMessage(tc.extras)}, options{})
		if tc.remaining < 0 {
			if f != nil {
				t.Errorf("%s %s invented a reading", tc.state, tc.extras)
			}
		} else if f == nil || f.Kind != "timer" || f.End != tc.end || f.Remaining != tc.remaining {
			t.Errorf("%s %s gave %+v", tc.state, tc.extras, f)
		}
	}
	tile := placedTile(0, 0, "", "timer.tea", "idle", `{}`)
	tile.X = json.RawMessage(`{"dur":"0:07:00"}`)
	tile.O = json.RawMessage(`{"icon":"none","sub":"text:Tea time"}`)
	p := Place(&Layout{Begin: Begin{Pages: 1}, Pages: []Page{{}}, Tiles: []Tile{tile}}, 4, 3).Pages[0].Tiles[0]
	if p.Icon != "" || p.Value != "Tea time" || p.Face != nil {
		t.Errorf("explicit timer labels overwritten: %q %q %+v", p.Icon, p.Value, p.Face)
	}
}

func TestTesseraTimerWaitsForReportedTime(t *testing.T) {
	s := inputFixture(t, false, `"entity":"timer.tea","state":"active","a":{},"x":{"dur":"0:07:00","rem":"0:07:00","end":2000000000}`)
	got := recordActions(s)
	now := time.Now()
	s.Tap(0, "timer.tea", now)
	if p := s.View(now).Pages[0].Tiles[0]; p.State != "paused" || p.Feedback != ActionPending || p.Face != nil {
		t.Error("pause preview reused the running timer's duration")
	}
	s.recv.Receive(packet(5, rev1, `"op":"state","i":0,"entity":"timer.tea","state":"paused","a":{},"x":{"rem":"0:02:09"}`))
	if p := s.View(now).Pages[0].Tiles[0]; p.Feedback != ActionNone || p.Face == nil || p.Face.Remaining != 129 {
		t.Error("did not show the reported remaining time")
	}
	s.recv.Receive(packet(6, rev1, `"op":"state","i":0,"entity":"timer.tea","state":"idle","a":{}`))
	if p := s.View(now).Pages[0].Tiles[0]; p.Face != nil || len(got()) != 1 || got()[0].Service != "timer.pause" {
		t.Error("stale time or unexpected call")
	}
}

func TestTesseraDocumentRows(t *testing.T) {
	md := templateDocument([]byte(`{"md":{"v":1,"r":[["h",[[0,"Garden"]]],["li",[[1,"Soil"],[0," "],[2,"ready"]]],["th",[[[0,"Day"]],[[0,"Rain"]]]],["t",[[[0,"Tue"]],[[0,"0%"]]]],["future",[]]]}}`))
	if md.Failed || len(md.Rows) != 4 || md.Rows[1].Cells[0][2].Tone != 2 || md.Rows[3].Cells[1][0].Text != "0%" {
		t.Fatalf("rows: %+v", md)
	}
	if !templateDocument(nil).Waiting || !templateDocument([]byte(`{"md":{"v":2,"r":[]}}`)).Failed {
		t.Fatal("unknown document version")
	}
	bad := templateDocument([]byte(`{"md":{"v":1,"e":"private expression"}}`))
	if !bad.Failed || len(bad.Rows) != 0 {
		t.Fatal("template error shown verbatim")
	}
	tasks := todoDocument([]byte(`{"todo":{"v":1,"n":2,"d":1,"i":[[1,2,"Refill jar",-1],[2,0,"Buy fruit",2],[3,1,"Call library"],[4]]}}`))
	if len(tasks.Rows) != 3 || tasks.Rows[0].Kind != "late" || *tasks.Rows[1].Due != 2 || tasks.Rows[2].Kind != "done" {
		t.Fatalf("todo %+v", tasks)
	}
	if !todoDocument([]byte(`{"todo":{"v":1,"w":1}}`)).Waiting {
		t.Fatal("waiting list shown as empty")
	}
}

func TestTesseraTextPrivacyAndExactValue(t *testing.T) {
	for _, entity := range []string{"input_text.note", "text.note"} {
		for _, c := range []struct{ a, state, want string }{
			{`{"mode":"text"}`, "on", "on"}, {`{"mode":"text"}`, "lower_CASE", "lower_CASE"}, {`{"mode":"text"}`, "", ""},
			{`{"mode":"password"}`, "private", "••••"}, {`{}`, "private", "••••"}, {`{"mode":"password"}`, "unavailable", "unavailable"},
		} {
			s := screenOf(t, [5]string{entity, c.state, c.a, `{}`, ""})
			p := s.View(time.Now()).Pages[0].Tiles[0]
			if p.State != c.want || p.Gone != (c.want == "unavailable") || !p.Gone && p.Value != c.want {
				t.Fatalf("unexpected state/value %q %q", p.State, p.Value)
			}
			if b, _ := json.Marshal(p); strings.Contains(string(b), "private") {
				t.Fatal("private value in view")
			}
		}
	}
}

func TestTesseraReadOnlyPanel(t *testing.T) {
	got := calls(t)
	s := screenOf(t, [5]string{"screen.text", "ok", `{}`, `{}`, `{"md":{"v":1,"r":[["h",[[1,"Overview"]]]]}}`})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	if !s.Tap(0, "screen.text", time.Now()) || !OpenPanel(0, "screen.text", rev1) {
		t.Fatal("no detail panel")
	}
	PanelNav(0, "screen.text", rev1, "panel-next")
	if p := s.View(time.Now()).Panel; p == nil || p.Page != 1 || p.Tile.Face.Document.Rows[0].Kind != "h" {
		t.Fatal("panel missing document")
	}
	PanelNav(0, "screen.text", rev1, "panel-close")
	if PanelOpen() || len(got()) != 0 {
		t.Fatal("reading a template had side effects")
	}
}
