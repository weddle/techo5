package tessera

import (
	"encoding/json"
	"testing"
)

func TestAgendaFocusFiltersBeforeRendering(t *testing.T) {
	raw := json.RawMessage(`{"cal":{"d":[2026,12,29,1],"r":[-1,14],"c":[[4352464,"Blue"],[16039242,"Red"]],"e":[[0,10,4,0,"Hidden","Private"],[60,90,2,1,"Visible","Meeting room"],[90,120,null,0,"Invalid"],[90,120,0,-1,"Invalid"]],"n":"not attributable"}}`)
	tile := Tile{Entity: "calendar.demo", State: "off", X: raw, O: json.RawMessage(`{"start_view":"week","week_start":"monday","hours":[8,18],"week_numbers":true}`)}
	view := describe(tile, tileOptions(tile), "en")
	a := faceOf(tile, tileOptions(tile)).Agenda
	if !view.Detail || len(a.Events) != 2 || len(a.Sources) != 2 || a.First != -1 || a.Last != 14 || !a.Settings.WeekNumbers || a.Settings.Hours != [2]int{8, 18} || a.Settings.StartView != "week" || a.Settings.WeekStart != "monday" {
		t.Fatal("calendar settings or event list lost")
	}
	if e := a.Events[0]; !e.Private || e.Title != "" || e.Location != "" || e.Note != "" || a.EventKey(0) != "" {
		t.Error("private event leaked")
	}
	if e := a.Events[1]; e.Title != "Visible" || e.Source != 1 || e.Location != "Meeting room" || e.Note != "" || !e.Tentative {
		t.Error("visible event decoded incorrectly")
	}
	key := a.EventKey(1)
	a.Events[1].Start++
	if key == "" || a.EventKey(1) == key {
		t.Error("stale event selection retained")
	}
	if b := agendaOf(json.RawMessage(`{"cal":{"d":[2026,2,29]}}`)); b != nil {
		t.Error("accepted a date that does not exist")
	}
	if b := agendaOf(json.RawMessage(`{"cal":{"d":[2026,12,30],"e":[[100,120,0,0,"Event"]],"n":"Note"}}`)); b.Events[0].Note != "Note" {
		t.Error("unambiguous note was lost")
	}
	for _, tap := range []string{"none", "action", "toggle", "other"} {
		if p := describe(tile, options{Tap: tap}, "en"); p.Taps || len(panelRows(p)) != 0 {
			t.Errorf("unexpected action on %q", tap)
		}
	}
}

func TestTesseraAvailabilityNeedsCompleteSnapshot(t *testing.T) {
	for _, test := range []struct {
		name, fields string
		partial      bool
	}{
		{"available", `"r":[-1,7],"e":[]`, false},
		{"missing date range", `"e":[]`, true},
		{"bad range", `"r":[1,0],"e":[]`, true},
		{"missing events", `"r":[0,1]`, true},
		{"dropped event", `"r":[0,1],"e":[[0,1,0,0,"Meeting"]],"m":1`, true},
		{"malformed event", `"r":[0,1],"e":[[1,1,0,0,"Meeting"]]`, true},
		{"current", `"r":[0,0],"e":[[0,1,0,0,"Meeting"]]`, false},
	} {
		a := agendaOf([]byte(`{"cal":{"d":[2026,12,29,1],` + test.fields + `}}`))
		if a == nil || a.Incomplete != test.partial {
			t.Errorf("%s: completeness check failed", test.name)
		}
	}
}
