package tessera

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

const testLampAction = `"entity":"light.synthetic","state":"on","a":{"brightness":128}`

func recordActions(s *Screen) func() []component.Call {
	var calls []component.Call
	s.ask = func(c component.Call) { calls = append(calls, c) }
	return func() []component.Call { return calls }
}

func TestActionAuthorityAndTimeout(t *testing.T) {
	s := inputFixture(t, false, testLampAction)
	got := recordActions(s)
	now := time.Now()
	s.Tap(0, "light.synthetic", now)
	if calls := got(); len(calls) != 1 || calls[0].Service != "light.toggle" || calls[0].Reply == nil || calls[0].ResponseTemplate != "" {
		t.Fatal("missing action, duplicate or requested response data")
	}
	// An accepted service does not confirm the outcome.
	got()[0].Reply(nil, nil)
	for _, tc := range []struct {
		age  time.Duration
		want ActionFeedback
		on   bool
	}{
		{0, ActionPending, false}, {999 * time.Millisecond, ActionPending, false}, {time.Second, ActionWaiting, false},
		{9 * time.Second, ActionWaiting, false}, {10 * time.Second, ActionUnanswered, true}, {14 * time.Second, ActionNone, true},
	} {
		p := s.View(now.Add(tc.age)).Pages[0].Tiles[0]
		if p.Feedback != tc.want || p.On != tc.on {
			t.Fatalf("at %v after service acceptance got feedback %d, on=%v", tc.age, p.Feedback, p.On)
		}
	}
	if len(got()) != 1 {
		t.Fatal("timeout sent a second action")
	}
}

func TestActionFailureAndSupersession(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want ActionFeedback
	}{
		{component.ErrNoHomeAssistant, ActionOffline},
		{component.ErrNoAnswer, ActionUnanswered},
		{errors.New("private simulated refusal"), ActionRejected},
	} {
		s := inputFixture(t, false, testLampAction)
		got := recordActions(s)
		now := time.Now()
		s.SetLevel(0, "light.synthetic", 30, now)
		s.SetLevel(0, "light.synthetic", 70, now)
		if len(got()) != 2 {
			t.Fatal("different levels lost")
		}
		got()[0].Reply(nil, tc.err)
		if p := s.View(now).Pages[0].Tiles[0]; p.Feedback != ActionPending || p.Level == nil || p.Level.Value != 70 {
			t.Fatal("older response changed a newer level")
		}
		got()[1].Reply(json.RawMessage(`{"message":"private"}`), tc.err)
		p := s.View(now).Pages[0].Tiles[0]
		if p.Feedback != tc.want || p.Level == nil || p.Level.Value >= 52 || p.Level.Value < 49 {
			t.Fatalf("no rollback for %v", tc.want)
		}
		body, _ := json.Marshal(p)
		if strings.Contains(string(body), "private") {
			t.Fatal("display retained remote failure text")
		}
		if s.View(now.Add(6 * time.Second)).Pages[0].Tiles[0].Feedback != ActionNone || len(got()) != 2 {
			t.Fatal("persistent alert or retry")
		}
	}
}

func TestActionDoesNotOutliveReport(t *testing.T) {
	for _, end := range []string{"off", "unavailable", "hello", "dismiss", "peer"} {
		t.Run(end, func(t *testing.T) {
			s := inputFixture(t, false, testLampAction)
			got := recordActions(s)
			now := time.Now()
			s.Tap(0, "light.synthetic", now)
			switch end {
			case "hello":
				hello(t, s.recv)
			case "dismiss":
				CancelPending()
			case "peer":
				managerPeer(t)
			default:
				// The authoritative state can change twice between repaints.
				for i, v := range []string{end, "on"} {
					if a := s.recv.Receive(packet(5+i, rev1, fmt.Sprintf(`"op":"state","i":0,"entity":"light.synthetic","state":%q,"a":{"brightness":128}`, v))); a.Status != StatusSynced {
						t.Fatal(a.Status)
					}
				}
			}
			got()[0].Reply(nil, errors.New("late answer"))
			if p := s.View(now.Add(time.Second)).Pages[0].Tiles[0]; p.Feedback != ActionNone || !p.On || len(got()) != 1 {
				t.Fatal("retired request reappeared")
			}
		})
	}
}

func TestActionRangeReports(t *testing.T) {
	managerPeer(t)
	const entity = "climate.synthetic"
	attrs := func(low, high, current, bits int) string {
		return fmt.Sprintf(`"entity":"climate.synthetic","state":"heat_cool","a":{"target_temp_low":%d,"target_temp_high":%d,"current_temperature":%d,"min_temp":10,"max_temp":32,"target_temp_step":1,"supported_features":%d}`, low, high, current, bits)
	}
	s := inputFixture(t, false, attrs(18, 24, 20, 2)+`,"o":{"controls":"setpoint"}`)
	got := recordActions(s)
	now := time.Now()
	if !OpenPanel(0, entity, rev1) {
		t.Fatal("range panel unavailable")
	}
	s.Control(0, entity, "range:low:up", now)
	PanelNav(0, entity, rev1, "panel-high")
	s.Control(0, entity, "range:high:up", now)
	if len(got()) != 2 || got()[1].Templates["target_temp_low"] != "{{ 19 }}" || got()[1].Templates["target_temp_high"] != "{{ 25 }}" {
		t.Fatal("lost paired targets")
	}
	seq := 4
	state := func(low, high, current, bits int) {
		seq++
		if a := s.recv.Receive(packet(seq, rev1, `"op":"state","i":0,`+attrs(low, high, current, bits))); a.Status != StatusSynced {
			t.Fatal(a.Status)
		}
	}
	check := func(low, high, current int, feedback ActionFeedback) {
		t.Helper()
		v := s.View(now.Add(2 * time.Second))
		for _, p := range []Placed{v.Pages[0].Tiles[0], v.Panel.Tile} {
			c := p.Comfort
			if c == nil || c.Low == nil || c.High == nil || c.Current == nil || int(c.Low.Value) != low || int(c.High.Value) != high || int(*c.Current) != current || p.Feedback != feedback {
				t.Fatalf("range %d–%d with feedback %d lost", low, high, feedback)
			}
		}
	}
	state(18, 24, 21, 2)
	got()[0].Reply(nil, errors.New("late reply"))
	check(19, 25, 21, ActionWaiting)
	state(19, 24, 21, 2)
	check(19, 25, 21, ActionWaiting)
	state(19, 25, 22, 2)
	got()[1].Reply(nil, errors.New("too late"))
	check(19, 25, 22, ActionNone)
	s.Control(0, entity, "range:high:up", now)
	state(18, 23, 22, 2)
	check(18, 23, 22, ActionNone)
	s.Control(0, entity, "range:high:up", now)
	state(18, 23, 22, 0)
	if p := s.View(now).Pages[0].Tiles[0]; p.Feedback != ActionNone || p.Comfort != nil && p.Comfort.Low != nil {
		t.Fatal("range survived capability loss")
	}
}

func TestActionFailureDuringRepaint(t *testing.T) {
	s := inputFixture(t, false, testLampAction)
	var previous component.Call
	s.ask = func(c component.Call) { previous = c }
	for n := range 10 {
		now := time.Now()
		s.SetLevel(0, "light.synthetic", float64(n+10), now)
		wanted := s.View(now).Pages[0].Tiles[0].Level.Value
		done := make(chan struct{})
		go func(c component.Call) {
			c.Reply(nil, component.ErrNoAnswer)
			close(done)
		}(previous)
		p := s.View(now).Pages[0].Tiles[0]
		<-done
		if p.Level == nil || p.Feedback == ActionPending && p.Level.Value != wanted || p.Feedback == ActionUnanswered && p.Level.Value < 49 {
			t.Fatal("mixed feedback and state in a frame")
		}
	}
}

func TestActionCoverEndpointsFollowReports(t *testing.T) {
	const entity = "cover.slats"
	s := inputFixture(t, false, `"entity":"cover.slats","state":"open","a":{"device_class":"blind","current_position":50,"current_tilt_position":20,"supported_features":255},"o":{"controls":"position_tilt"}`)
	got := recordActions(s)
	now := time.Now()
	for i, tc := range []struct {
		kind  string
		v     float64
		state string
	}{{"position", 100, "opening"}, {"position", 0, "closing"}, {"tilt", 100, "open"}} {
		s.adjust(0, entity, tc.kind, tc.v, now)
		if len(got()) != i+1 {
			t.Fatal("missing or repeated action")
		}
		got()[i].Reply(nil, nil)
		p := s.View(now.Add(2 * time.Second)).Pages[0].Tiles[0]
		if p.CoverInfo == nil || p.CoverInfo.Position != 50 || p.Feedback != ActionWaiting || p.State != tc.state {
			t.Fatalf("assumed a motor report for %s: %s", tc.kind, p.State)
		}
		target := p.Level
		if tc.kind == "tilt" {
			target = p.Tilt
			if observed, ok := coverPercent(attrs(s.recv.Layout().Tiles[0].A), "current_tilt_position"); !ok || observed != 20 {
				t.Fatal("slat preview altered the report")
			}
		}
		if target == nil || target.Value != tc.v {
			t.Fatal("thumb lost destination")
		}
		for _, key := range p.Keys["buttons"] {
			if key.Disabled {
				t.Fatal("disabled a motor key before the endpoint was reported")
			}
		}
	}
	s.recv.Receive(packet(5, rev1, `"op":"state","i":0,"entity":"cover.slats","state":"open","a":{"device_class":"blind","current_position":50,"current_tilt_position":100,"supported_features":255}`))
	p := s.View(now.Add(3 * time.Second)).Pages[0].Tiles[0]
	if p.Feedback != ActionNone || p.CoverInfo == nil || p.CoverInfo.Tilt != 100 {
		t.Fatal("actual motor report did not win")
	}
}
