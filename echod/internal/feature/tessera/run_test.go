package tessera

import (
	"testing"
	"time"
)

func TestRunCardServices(t *testing.T) {
	for _, tc := range []struct{ entity, state, key, service string }{
		{"script.demo", "on", "run:stop", "script.turn_off"},
		{"script.demo", "off", "run:start", "script.turn_on"},
		{"scene.demo", "unknown", "run:activate", "scene.turn_on"},
		{"button.demo", "unknown", "run:press", "button.press"},
		{"input_button.demo", "2026-01-01T13:00:00Z", "run:press", "input_button.press"},
		{"automation.demo", "on", "run:disable", "automation.turn_off"},
		{"automation.demo", "off", "run:enable", "automation.turn_on"},
		{"automation.demo", "off", "run:trigger", "automation.trigger"},
	} {
		t.Run(tc.service, func(t *testing.T) {
			got := calls(t)
			s := screenOf(t, [5]string{tc.entity, tc.state, "{}", `{"tap":"detail"}`, ""})
			old := current.Swap(s)
			t.Cleanup(func() { current.Store(old) })
			now := time.Now()
			s.Control(0, tc.entity, tc.key, now)
			if !s.Tap(0, tc.entity, now) || !OpenPanel(0, tc.entity, rev1) {
				t.Fatal("detail not available")
			}
			s.Control(0, tc.entity, "run", now)
			s.Control(0, tc.entity, "power", now)
			if len(got()) != 0 {
				t.Fatal("opening detail or using an inline key in the panel called a service")
			}
			s.Control(0, tc.entity, tc.key, now)
			PanelNav(0, tc.entity, rev1, "panel-close")
			s.Control(0, tc.entity, tc.key, now)
			if c := got(); len(c) != 1 || c[0].Service != tc.service || c[0].Data["entity_id"] != tc.entity || len(c[0].Data) != 1 {
				t.Fatalf("unexpected calls %v", c)
			}
		})
	}
}

func TestRunCardStalePress(t *testing.T) {
	const entity = "script.demo"
	got := calls(t)
	s := screenOf(t, [5]string{entity, "on", "{}", "{}", ""})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	if !OpenPanel(0, entity, rev1) {
		t.Fatal("no hold card")
	}
	s.recv.with(func(l *Layout) { l.Tiles[0].State = "off" })
	s.Control(0, entity, "run:stop", time.Now())
	s.recv.with(func(l *Layout) { l.Tiles[0].State = "on" })
	s.Control(0, entity, "run:start", time.Now())
	s.recv.with(func(l *Layout) { l.Tiles[0].State = "unavailable" })
	s.Control(0, entity, "run:stop", time.Now())
	if len(got()) != 0 || s.View(time.Now()).Panel != nil {
		t.Fatal("stale release changed the script or kept unavailable controls")
	}
}

func TestRunCardGuardsAndLabels(t *testing.T) {
	for _, tc := range [][5]string{
		{"script.demo", "unknown", "{}", "{}", ""},
		{"automation.demo", "unknown", "{}", `{"tap":"run"}`, ""},
		{"scene.demo", "", "{}", "{}", ""},
		{"button.demo", "unavailable", "{}", "{}", ""},
		{"input_button.demo", "unknown", "{}", `{"tap":"none"}`, ""},
	} {
		s := screenOf(t, tc)
		p := s.View(time.Now()).Pages[0].Tiles[0]
		if p.Taps || len(panelRows(p)) > 0 {
			t.Errorf("passive %s has actions", p.Entity)
		}
	}
	zone := time.FixedZone("test", -7*3600)
	now := time.Date(2026, 1, 1, 14, 0, 0, 0, zone)
	p := Placed{}
	p.Run = &RunCard{Last: now.Unix()}
	if got := p.LastRun(now, "en"); got != "Last run 2:00 PM" {
		t.Errorf("12-hour time %q", got)
	}
	p.Clock24h = true
	p.Run.Last = now.AddDate(0, 0, -1).Unix()
	if got := p.LastRun(now, "en"); got != "Last run yesterday 14:00" {
		t.Errorf("new year %q", got)
	}
	p.Run.Last = 0
	if got := p.LastRun(now, "en"); got != "Never run" {
		t.Errorf("missing time %q", got)
	}
	s := screenOf(t, [5]string{"automation.demo", "on", "{}", `{"tap":"run"}`, `{"last":1767301200,"run":true}`},
		[5]string{"script.demo", "off", "{}", `{"sub":"text:Office"}`, `{"last":1767301200}`})
	v := s.View(now)
	if v.Pages[0].Tiles[0].Value != "Running" || v.Pages[0].Tiles[1].Value != "Office" {
		t.Fatal("ignored manager running flag or custom subtitle")
	}
}

func TestRunCardLiveSubtitleWithoutAManagerTime(t *testing.T) {
	s := screenOf(t,
		[5]string{"scene.demo", "unknown", "{}", "{}", ""},
		[5]string{"script.demo", "off", "{}", `{"tap":"none"}`, ""},
		[5]string{"button.demo", "unknown", "{}", `{"sub":"none"}`, ""},
		[5]string{"input_button.demo", "unknown", "{}", `{"tap":"none"}`, `{"last":1767301200}`},
		[5]string{"script.gone", "unavailable", "{}", "{}", ""},
		[5]string{"script.bad", "unknown", "{}", "{}", ""})
	now := time.Unix(1767301200, 0)
	tiles := s.View(now).Pages[0].Tiles
	for i, want := range []string{"Never run", "Never run", "", tiles[3].LastRun(now, "en"), "Unavailable", "—"} {
		p := tiles[i]
		if p.Value != want {
			t.Errorf("%s got %q want %q", p.Entity, p.Value, want)
		}
		if p.Passive && (len(p.Keys) > 0 || len(panelRows(p)) > 0) {
			t.Errorf("disabled %s acquired controls", p.Entity)
		}
	}
}
