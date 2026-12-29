package tessera

import (
	"testing"
	"time"
)

// The history response never authorizes a service. The key must use an
// operation already available on this exact tile, with a current link.
func TestTesseraHistorySwitchAuthority(t *testing.T) {
	managerPeer(t)
	for _, tc := range []struct{ domain, state, option, service string }{
		{"switch", "off", `{"controls":"toggle"}`, "switch.turn_on"},
		{"input_boolean", "on", `{"controls":"toggle","tap":"detail"}`, "input_boolean.turn_off"},
		{"switch", "on", `{"controls":"toggle"}`, "switch.turn_off"},
		{"input_boolean", "off", `{"controls":"toggle"}`, "input_boolean.turn_on"},
		{"switch", "on", `{}`, "switch.toggle"},
		{"switch", "off", `{"tap":"toggle"}`, "switch.toggle"},
		{"input_boolean", "off", `{"display":"watch","tap":"detail"}`, ""},
		{"input_boolean", "off", `{"display":"watch"}`, "input_boolean.toggle"},
		{"switch", "on", `{"tap":"detail"}`, ""},
		{"switch", "off", `{"tap":"none","controls":"toggle"}`, ""},
		{"switch", "off", `{"tap":"action","act":{"s":"switch.turn_on"}}`, ""},
		{"switch", "off", `{"bk":"5","bt":"e","controls":"toggle"}`, ""},
		{"switch", "on", `{"ask":true,"controls":"toggle"}`, ""},
		{"switch", "on", `{"guard":"confirm","controls":"toggle"}`, ""},
		{"switch", "unknown", `{"controls":"toggle"}`, ""},
		{"switch", "unavailable", `{}`, ""},
		{"input_boolean", "starting", `{}`, ""},
		{"binary_sensor", "off", `{"controls":"toggle"}`, ""},
	} {
		entity := tc.domain + ".demo"
		s := inputFixture(t, true, `"entity":"`+entity+`","state":"`+tc.state+`","a":{},"o":`+tc.option)
		got := recordActions(s)
		OpenPanel(0, entity, rev1)
		now := time.Now()
		card := s.View(now).Panel
		if tc.service == "" {
			if card != nil && card.HistorySwitch != "" {
				t.Errorf("%s %s: unexpected switch", tc.state, tc.option)
			}
			for _, id := range []string{"history-power-on", "history-power-off", "history-toggle-on", "history-toggle-off"} {
				s.Control(0, entity, id, now)
			}
			if len(got()) != 0 {
				t.Errorf("%s %s: disabled switch sent a command", tc.state, tc.option)
			}
			continue
		}
		if card == nil || card.History == nil || card.HistorySwitch == "" {
			t.Errorf("%s %s: no switch", tc.state, tc.option)
			continue
		}
		s.Control(0, entity, "power", now)
		s.Control(0, entity, tc.service, now)
		if len(got()) != 0 {
			t.Fatal("raw or inline key used inside history")
		}
		s.Control(0, entity, card.HistorySwitch, now)
		if c := got(); len(c) != 1 || c[0].Service != tc.service || len(c[0].Data) != 1 || c[0].Data["entity_id"] != entity || len(c[0].Templates) != 0 {
			t.Errorf("%s %s: expected just %s", tc.state, tc.option, tc.service)
		}
		if p := s.View(now).Panel; p == nil || p.HistorySwitch != "" {
			t.Error("pending action offered another switch")
		}
	}
}

func TestTesseraHistorySwitchDisabledKey(t *testing.T) {
	managerPeer(t)
	s := inputFixture(t, true, `"entity":"switch.demo","state":"on","a":{},"o":{"controls":"toggle"}`)
	tile, _, _, _ := s.tile(0, "switch.demo", time.Now())
	o := tileOptions(tile)
	p := describe(tile, o, screenLang())
	if p.historySwitch == nil || p.TapService == "" {
		t.Fatal("need both an inline and a body operation")
	}
	p.Keys["toggle"][0].Disabled = true
	if p.historyPower(tile, o) != nil {
		t.Fatal("disabled control fell back to a body toggle")
	}
}

func TestTesseraHistorySwitchRechecksPanel(t *testing.T) {
	managerPeer(t)
	const entity = "switch.porch"
	const fixture = `"entity":"switch.porch","state":"off","a":{},"o":{"controls":"toggle"}`
	if s := inputFixture(t, false, fixture); OpenPanel(0, entity, rev1) || s.View(time.Now()).Panel != nil {
		t.Fatal("history without opt-in")
	}
	for _, change := range []string{"closed", "stale", "unlinked", "disabled", "state", "expired", "feed", "wrong tile"} {
		s := inputFixture(t, true, fixture)
		now := time.Now()
		if !OpenPanel(0, entity, rev1) {
			t.Fatal("history refused")
		}
		id := s.View(now).Panel.HistorySwitch
		if id == "" {
			t.Fatal("missing current switch")
		}
		got := recordActions(s)
		switch change {
		case "closed":
			PanelNav(0, entity, rev1, "panel-close")
		case "stale":
			s.recv.with(func(l *Layout) { l.Rev = rev2 })
		case "unlinked":
			s.recv.with(func(l *Layout) { l.Tiles[0].linked = false })
		case "disabled":
			s.recv.with(func(l *Layout) { l.Tiles[0].State = "unavailable" })
		case "state":
			s.recv.with(func(l *Layout) { l.Tiles[0].State = "on" })
		case "expired":
			s.recv.with(func(l *Layout) { s.recv.manager.seen = time.Time{} })
		case "feed":
			s.recv.with(func(l *Layout) { s.recv.feed.until = time.Time{} })
		case "wrong tile":
			s.recv.with(func(l *Layout) { l.Tiles[0].Entity = "switch.replacement" })
		}
		s.Control(0, entity, id, now)
		if len(got()) != 0 {
			t.Errorf("%s sent an old key", change)
		}
		if panel := s.View(now).Panel; panel != nil && panel.HistorySwitch == id {
			t.Errorf("%s kept an old key", change)
		}
	}
}
