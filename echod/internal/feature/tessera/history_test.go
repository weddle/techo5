package tessera

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

const demoTimeline = `"kind":"timeline","start":10000,"end":13600,"off":0,"slots":96,"states":[["On","FFB300",1800],["Off","CFCFCF",1800]],"seg":[[0,0,0,1800,1800],[48,1,1800,3600,1800]],"words":[["on","On"],["off","Off"]],"active":0,"began":1`

func TestTesseraHistoryRequiresLivePanel(t *testing.T) {
	managerPeer(t)
	direct := calls(t)
	var got []map[string]string
	defer component.Fire.Listen(func(e component.Event) {
		if e.Name == "esphome.screen_history" {
			got = append(got, e.Data)
		}
	})()
	const entity = "sensor.demo"
	const tile = `"entity":"sensor.demo","state":"on","a":{},"o":{"history_hours":1}`
	off := inputFixture(t, false, tile)
	if OpenPanel(0, entity, rev1) || off.Tap(0, entity, time.Now()) || len(got) != 0 {
		t.Fatal("history enabled without opt-in")
	}
	s := inputFixture(t, true, tile)
	if OpenPanel(0, entity, "old") || !s.Tap(0, entity, time.Now()) || !OpenPanel(0, entity, rev1) {
		t.Fatal("history panel entry")
	}
	if len(got) != 1 || got[0]["hours"] != "1" || got[0]["rev"] != rev1 || got[0]["session"] != session || got[0]["entity"] != entity || got[0]["inbox"] != managerInbox || got[0]["view"] != "1" {
		t.Fatal("missing request identity")
	}
	send := func(seq, view int) {
		a := s.recv.Receive(packet(seq, rev1, fmt.Sprintf(`"op":"history","entity":"sensor.demo","hours":1,"view":%d,`+demoTimeline, view)))
		if a.Status != StatusSynced {
			t.Fatal("auxiliary reply forced a layout resend")
		}
	}
	send(5, 17)
	if h := s.View(time.Now()).Panel.History; !h.Loading {
		t.Fatal("wrong view took effect")
	}
	send(6, 1)
	if h := s.View(time.Now()).Panel.History; h.Loading || len(h.States) != 2 || len(h.Seg) != 2 || h.States[1].Name != "Off" {
		t.Fatal("missing timeline")
	}
	if len(s.recv.Layout().Tiles[0].History) != 0 {
		t.Error("panel data entered layout")
	}
	PanelNav(0, entity, rev1, "panel-history-6")
	PanelNav(0, entity, rev1, "panel-history-24")
	PanelNav(0, entity, rev1, "panel-history-168")
	PanelNav(0, entity, rev1, "panel-history-168")
	if len(got) != 3 || got[1]["hours"] != "24" || got[2]["hours"] != "168" || got[2]["view"] == got[1]["view"] {
		t.Fatal("wrong range request")
	}
	send(7, 1)
	if h := s.View(time.Now().Add(9 * time.Second)).Panel.History; !h.TimedOut || h.Loading {
		t.Error("missing timeout")
	}
	PanelNav(0, entity, rev1, "panel-close")
	send(8, 1)
	if PanelOpen() || len(direct()) != 0 {
		t.Fatal("late response reopened card or called a service")
	}
}

func TestTesseraHistoryEntryPolicy(t *testing.T) {
	for _, d := range []string{"sensor", "binary_sensor", "person", "switch", "input_boolean", "number", "input_number", "light"} {
		slot := 0
		raw := Tile{Entity: d + ".demo", Slot: &slot, State: "on", grant: 1}
		eligible := d != "light"
		p := plan(raw, options{})
		if p.detail != (d == "sensor" || d == "binary_sensor" || d == "number" || d == "input_number") || historyAllowed(raw, options{}) != eligible {
			t.Errorf("%s history entry", d)
		}
		if (d == "switch" || d == "input_boolean") && p.call.Service != d+".toggle" {
			t.Errorf("lost normal tap on %s", d)
		}
		if historyAllowed(raw, options{Tap: "none"}) || historyAllowed(raw, options{Tap: "action"}) {
			t.Errorf("%s ignored tap policy", d)
		}
	}
}

func TestTesseraHistoryBounds(t *testing.T) {
	timeline := `{"hours":1,` + demoTimeline + "}"
	line := `{"kind":"line","hours":1,"start":10000,"end":13600,"dom":[0,0],"values":[` + strings.Repeat("0,", 23) + "0]}"
	if h := decodeHistory([]byte(line)); h == nil || len(h.Values) != 24 || h.Dom[0] >= h.Dom[1] {
		t.Fatal("rounded flat history")
	}
	for _, bad := range []string{
		strings.Replace(line, `"dom":[0,0]`, `"dom":[2,0]`, 1),
		strings.Replace(line, "0,0,0,", "0,1,0,", 1),
		strings.Replace(line, "0,0,0,", "0,0,", 1),
		strings.Replace(timeline, "48,1,", "48,2,", 1),
		strings.Replace(timeline, "48,1,", "0,1,", 1),
		strings.Replace(timeline, `"slots":96`, `"slots":90000`, 1),
		strings.Replace(timeline, "CFCFCF", "bad", 1),
		strings.Replace(timeline, "13600", "13300", 1),
		strings.Repeat(" ", MaxMessage) + timeline,
	} {
		if decodeHistory([]byte(bad)) != nil {
			t.Error("invalid reply accepted")
		}
	}
}
