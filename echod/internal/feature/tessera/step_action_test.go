package tessera

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestTesseraHelperStepActions(t *testing.T) {
	now := time.Now()
	for _, service := range []string{
		"input_number.increment", "input_number.decrement",
		"input_select.select_next", "input_select.select_previous", "input_select.select_first", "input_select.select_last",
		"select.select_next", "select.select_previous", "select.select_first", "select.select_last",
	} {
		t.Run(service, func(t *testing.T) {
			got := calls(t)
			prefix, _, _ := strings.Cut(service, ".")
			entity := prefix + ".demo"
			// The real option can be outside the short list sent to the screen.
			state, a := "Mode 23", `{"options":["Mode 1","Mode 2"]}`
			if prefix == "input_number" {
				state, a = "2.25", `{"min":0,"max":10,"step":0.25}`
			}
			s := screenOf(t, [5]string{entity, state, a, `{"tap":"action","act":{ "s": "` + service + `" }}`, ""})
			before := s.View(now).Pages[0].Tiles[0]
			if !before.Taps || before.Passive || before.Toggle || before.Detail || s.Tap(0, entity, now) {
				t.Fatal("expected a direct step")
			}
			c := got()
			if len(c) != 1 || c[0].Service != service || !c[0].Secret || len(c[0].Data) != 1 || c[0].Data["entity_id"] != entity || len(c[0].Templates) != 0 {
				t.Fatal("wrong service, target or payload")
			}
			if p := s.View(now.Add(time.Second)).Pages[0].Tiles[0]; p.Value != before.Value || p.State != before.State || len(s.held) != 0 {
				t.Fatal("predicted a value ahead of HA")
			}
			s.Tap(0, prefix+".other", now)
			l := s.recv.Layout()
			l.Tiles[0].State = "unavailable"
			s.recv.Restore(l)
			s.Tap(0, entity, now)
			if len(got()) != 1 {
				t.Fatal("target or availability changed")
			}
		})
	}
}

func TestTesseraHelperStepActionsFailClosed(t *testing.T) {
	now := time.Now()
	got := calls(t)
	reject := func(entity, state, o string) {
		t.Helper()
		s := screenOf(t, [5]string{entity, state, `{}`, o, ""})
		p := s.View(now).Pages[0].Tiles[0]
		if p.Taps || !p.Passive || p.Toggle || s.Tap(0, entity, now) || len(got()) != 0 {
			t.Fatal("unsupported helper step became actionable")
		}
	}
	for _, act := range []string{
		`{"s":"select.select_next","t":[["cycle","{{ \"false\" | from_json }}"]]}`,
		`{"s":"select.select_next","t":[["cycle","{{ \"true\" | from_json }}"]]}`,
		`{"s":"select.select_next","d":[["cycle","false"]]}`,
		`{"s":"select.select_next","t":[["cycle","{{ 1 == 2 }}"]]}`,
		`{"s":"select.select_next","t":[["cycle","{{ \"0\" | from_json }}"]]}`,
		`{"s":"select.select_first","d":[["entity_id","select.other"]]}`,
		`{"s":"select.select_last","d":[["option","Mode 2"]]}`,
		`{"s":"select.select_first","target":"select.other"}`,
		`{"s":"select.select_previous","t":null}`,
		`{"s":"select.select_next","d":[["device_id","other"]],"d":[]}`,
		`{"s":"select.select_next","s":"select.select_last"}`,
		`{"S":"select.select_first"}`,
		`{"s":"input_select.select_last"}`,
		`{"s":"select.next"}`,
		`{"s":"select.{{ step }}"}`,
	} {
		reject("select.demo", "Mode 1", `{"tap":"action","act":`+act+`}`)
	}
	const inc = `{"tap":"action","act":{"s":"input_number.increment"}}`
	for _, state := range []string{"", "unknown", "unavailable", "Infinity", "NaN", "mode"} {
		reject("input_number.demo", state, inc)
	}
	reject("input_number.a,input_number.b", "1", inc)
	reject("number.demo", "1", `{"tap":"action","act":{"s":"number.increment"}}`)
	reject("input_number.demo", "2", `{"tap":"action","act":{"s":"input_number.decrement","t":[["step","{{ \"5\" | from_json }}"]]}}`)
	reject("switch.demo", "on", inc)
	reject("select.demo", "Mode 1", `{"tap":"none","act":{"s":"select.select_previous"}}`)
	reject("select.demo", "Mode 1", `{"tap":"action","bt":"e","bk":"0","act":{"s":"select.select_previous"}}`)
	reject("select.demo", "Mode 1", `{"tap":"action","ask":true,"act":{"s":"select.select_previous"}}`)
}

func TestTesseraHelperStepAfterReplacement(t *testing.T) {
	now := time.Now()
	got := calls(t)
	s := screenOf(t, [5]string{"select.demo", "day", `{}`, `{"tap":"action","act":{"s":"select.select_last"}}`, ""})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	if !Touchable(0, "select.demo", rev1) {
		t.Fatal("valid tap unexpectedly blocked")
	}
	l := s.recv.Layout()
	l.Rev = "cafe1234cafe1234"
	l.Tiles[0].O = json.RawMessage(`{"tap":"action","act":{"s":"select.select_first"}}`)
	s.recv.Restore(l)
	if Touchable(0, "select.demo", rev1) {
		t.Fatal("stale revision retained an active target")
	}
	l.Tiles[0].Entity = "select.other"
	s.recv.Restore(l)
	s.Tap(0, "select.demo", now)
	if len(got()) != 0 {
		t.Fatal("old entity retargeted to replacement")
	}
}
