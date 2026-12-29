//go:build !dot && !spot

package tessera

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

const rangeAttrs = `{"supported_features":2,"min_temp":10,"max_temp":32,"target_temp_step":0.5,"target_temp_low":18.5,"target_temp_high":24.5,"current_temperature":21,"hvac_modes":["heat_cool","heat","off"]}`

func TestClimateInlineRangeHello(t *testing.T) {
	r := NewReceiver(capabilities(grid{1280, 800, 4, 3}), nil)
	r.newID = func() string { return session }
	got := hello(t, r)
	if !slices.Contains(got.Features, "climate_range") || slices.Contains(got.Features, "tile_press") {
		t.Fatalf("range editing should not need manager actions: %v", got.Features)
	}
}

func TestClimateInlineRange(t *testing.T) {
	const id = "climate.demo"
	const body = `"entity":"climate.demo","state":"heat_cool","a":`
	s := inputFixture(t, false, body+rangeAttrs+`,"o":{"size":"wide","controls":"setpoint"}`)
	got := recordActions(s)
	chip := func() *ClimateStep {
		t.Helper()
		p := s.View(time.Now()).Pages[0].Tiles[0]
		if p.Comfort == nil || p.Level != nil {
			t.Fatal("unexpected scalar control")
		}
		return p.Comfort.Stepper
	}
	if chip() != nil {
		t.Fatal("offered an unconfirmed cached pair")
	}
	connected := true
	s.recv.connected = func() bool { return connected }
	s.recv.noteReading("commit", time.Now())
	q := chip()
	if q == nil || q.Cooling || q.Target().Value != 18.5 {
		t.Fatalf("initial state %+v", q)
	}
	hello(t, s.recv)
	q.Press(0, id, rev1, "range-up")
	if len(got()) != 0 {
		t.Fatal("old gesture survived a new hello")
	}
	if chip() != nil {
		t.Fatal("hello revived the old targets")
	}
	for n, msg := range []string{
		`"op":"begin","pages":1,"tiles":1,"home":0`,
		`"op":"page","p":0`,
		`"op":"tile","i":0,"slot":5,` + body + rangeAttrs + `,"o":{"size":"wide","controls":"setpoint"}`,
		`"op":"commit"`,
	} {
		a := s.recv.Receive(packet(n+1, rev1, msg))
		if n < 3 && a.Status != StatusLoading || n == 3 && a.Status != StatusSynced {
			t.Fatal(a.Status)
		}
	}
	q = chip()
	q.Press(0, id, rev1, "range-switch")
	q.Press(0, id, rev1, "range-up")
	q = chip()
	if !q.Cooling || q.Target().Value != 24.5 || len(got()) != 0 {
		t.Fatal("switching ends sent a command or accepted an old key")
	}
	q.Press(0, id, rev1, "range-down")
	q.Press(0, id, rev1, "range-down")
	if c := got(); len(c) != 1 || c[0].Service != "climate.set_temperature" || c[0].Data["entity_id"] != id || c[0].Templates["target_temp_low"] != "{{ 18.5 }}" || c[0].Templates["target_temp_high"] != "{{ 24 }}" || len(c[0].Templates) != 2 {
		t.Fatalf("wrong pair %v", c)
	}
	q = chip()
	if !OpenPanel(0, id, rev1) || s.View(time.Now()).Panel.Mode != "high" {
		t.Fatal("detail did not retain the selected end")
	}
	q.Press(0, id, rev1, "range-down")
	PanelNav(0, id, rev1, "panel-low")
	PanelNav(0, id, rev1, "panel-close")
	q = chip()
	if q.Cooling || len(got()) != 1 {
		t.Fatal("detail did not own touches or hand back the selected end")
	}
	seq := 4
	state := func(a string) {
		t.Helper()
		seq++
		if ans := s.recv.Receive(packet(seq, rev1, `"op":"state","i":0,`+body+a)); ans.Status != StatusSynced {
			t.Fatal(ans.Status)
		}
	}
	// The unselected endpoint moved externally. Never restore it with an old pair.
	newHigh := strings.Replace(rangeAttrs, "24.5", "25", 1)
	state(newHigh)
	q.Press(0, id, rev1, "range-up")
	q = chip()
	state(strings.Replace(newHigh, `"current_temperature":21`, `"current_temperature":22`, 1))
	q.Press(0, id, rev1, "range-up")
	if c := got(); len(c) != 2 || c[1].Templates["target_temp_low"] != "{{ 19 }}" || c[1].Templates["target_temp_high"] != "{{ 25 }}" {
		t.Fatalf("stale range or lost fresh reading %v", c)
	}
	q = chip()
	connected = false
	q.Press(0, id, rev1, "range-up")
	if chip() != nil {
		t.Fatal("source loss left controls active")
	}
	connected = true
	s.recv.noteReading("commit", time.Now())
	q.Press(0, id, rev1, "range-up")
	q = chip()
	state(strings.Replace(newHigh, `"supported_features":2`, `"supported_features":0`, 1))
	q.Press(0, id, rev1, "range-up")
	if chip() != nil || len(got()) != 2 {
		t.Fatal("expired source or lost capability still sent")
	}
}

func TestClimateInlineRangeEligibility(t *testing.T) {
	for _, tc := range []struct {
		state, attrs, opts string
		want               bool
	}{
		{"heat_cool", rangeAttrs, `{"controls":"setpoint_mode"}`, true},
		{"heat_cool", rangeAttrs, `{"controls":"setpoint","tap":"none"}`, false},
		{"heat_cool", rangeAttrs, `{"controls":"setpoint","display":"watch"}`, false},
		{"heat_cool", rangeAttrs, `{"controls":"setpoint","inline":"none"}`, false},
		{"heat_cool", rangeAttrs, `{"controls":"mode"}`, false},
		{"heat_cool", rangeAttrs, `{"controls":"none"}`, false},
		{"off", rangeAttrs, `{"controls":"setpoint"}`, false},
		{"unavailable", rangeAttrs, `{"controls":"setpoint"}`, false},
		{"heat_cool", strings.Replace(rangeAttrs, "18.5", "26", 1), `{"controls":"setpoint"}`, false},
		{"heat_cool", strings.Replace(rangeAttrs, `"supported_features":2,`, "", 1), `{"controls":"setpoint"}`, false},
		{"heat_cool", strings.Replace(rangeAttrs, `"target_temp_high":24.5`, `"target_temp_high":null`, 1), `{"controls":"setpoint"}`, false},
		{"heat_cool", strings.Replace(rangeAttrs, `"target_temp_step":0.5`, `"target_temp_step":0`, 1), `{"controls":"setpoint"}`, false},
	} {
		raw := Tile{Entity: "climate.demo", State: tc.state, A: json.RawMessage(tc.attrs), O: json.RawMessage(tc.opts)}
		p := describe(raw, tileOptions(raw), "")
		if (p.Comfort != nil && p.Comfort.Stepper != nil) != tc.want {
			t.Errorf("range eligibility %+v", tc)
		}
	}
}

func TestClimateInlineRangeLimits(t *testing.T) {
	q := ClimateStep{Low: Level{Min: 50, Max: 90, Value: 50, Step: 1}, High: Level{Min: 50, Max: 90, Value: 90, Step: 1}}
	if q.CanStep(false) || !q.CanStep(true) {
		t.Fatal("lower bound")
	}
	q.Cooling = true
	if !q.CanStep(false) || q.CanStep(true) {
		t.Fatal("upper bound")
	}
	q.High.Step = 3
	if q.CanStep(true) {
		t.Fatal("plus must not reduce 90 to 89 on a three-degree grid")
	}
	q.High.Step = 1
	q.Low.Value, q.High.Value = 70, 70
	if q.CanStep(false) || !q.CanStep(true) {
		t.Fatal("high passed low")
	}
	q.Cooling = false
	if q.CanStep(true) || !q.CanStep(false) {
		t.Fatal("low passed high")
	}
}

// Hold the local panel lock after the receiver has supplied the pair.
// A new hello must be able to retire that session before the frame finishes.
func TestClimatePageSessionDuringPanelWait(t *testing.T) {
	const id = "climate.demo"
	s := inputFixture(t, false, `"entity":"climate.demo","state":"heat_cool","a":`+rangeAttrs+`,"o":{"controls":"setpoint"}`)
	got := recordActions(s)
	r := s.recv
	r.connected = func() bool { return true }
	r.noteReading("commit", time.Now())
	session := r.touchSession.Load()
	waiting := make(chan struct{})
	r.connected = func() bool {
		select {
		case <-waiting:
		default:
			s.mu.Lock()
			close(waiting)
		}
		return true
	}
	view := make(chan View, 1)
	go func() { view <- s.view(time.Now(), 0) }()
	select {
	case <-waiting:
	case <-view:
		t.Fatal("view missed the feed check")
	}
	reconnected := make(chan struct{})
	go func() {
		hello(t, r)
		close(reconnected)
	}()
	select {
	case <-reconnected:
	case <-time.After(3 * time.Second):
		t.Error("a panel wait blocked the receiver")
	}
	s.mu.Unlock()
	v := <-view
	<-reconnected
	step := v.Pages[0].Tiles[0].Comfort.Stepper
	if r.touchSession.Load() == session || step == nil || step.session != session {
		t.Fatal("old pair acquired the new session")
	}
	step.Press(0, id, rev1, "range-up")
	if len(got()) != 0 {
		t.Fatal("stale pair dispatched a command")
	}
}
