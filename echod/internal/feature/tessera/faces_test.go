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
	if timer == nil || timer.End != 0 || timer.Remaining != 242 || timer.Duration != 600 || durationSeconds("1:60:00") != 0 {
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
