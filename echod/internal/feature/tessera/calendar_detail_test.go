//go:build !dot && !spot

package tessera

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

const eventTile = `"entity":"calendar.demo","state":"off","x":{"cal":{"d":[2026,12,29,1],"a":1,"c":[[46,"Blue"]],"e":[[-30,5,0,0,"Music…","Hall"]]}}`
const answerEvent = `"op":"calendar_event","c":0,"s":-30,"e":5,"t":"Music recital","p":"Hall","n":"Synthetic notes"`

func openEvent(t *testing.T, s *Screen) string {
	t.Helper()
	if !OpenPanel(0, "calendar.demo", rev1) {
		t.Fatal("no calendar")
	}
	return s.View(time.Now()).Panel.Tile.Face.Agenda.EventKey(0)
}

func TestTesseraCalendarRetiresWithFeed(t *testing.T) {
	managerPeer(t)
	s := inputFixture(t, false, eventTile)
	openEvent(t, s)
	now := time.Now()
	before := s.View(now)
	end := s.recv.feed.until
	offline := s.View(end)
	if end.Before(now) || before.Pages[0].Tiles[0].Face.Agenda.Offline || before.Panel.Tile.Face.Agenda.Offline {
		t.Fatal("expiry changed an earlier frame")
	}
	if offline.Panel == nil || !offline.Pages[0].Tiles[0].Face.Agenda.Offline || !offline.Panel.Tile.Face.Agenda.Offline {
		t.Fatal("cached schedule still advertised live")
	}
	s.recv.noteReading("ping", end)
	if s.View(end).Panel.Tile.Face.Agenda.Offline {
		t.Fatal("fresh feed did not restore the calendar")
	}
}

func TestTesseraCalendarDetailUsesOneVisibleEvent(t *testing.T) {
	direct := calls(t)
	var events []component.Event
	defer component.Fire.Listen(func(e component.Event) { events = append(events, e) })()
	input := func(key string) { PanelNav(0, "calendar.demo", rev1, key) }
	r, _ := newTestReceiver(t)
	r.managerEnabled(true)
	if slices.Contains(hello(t, r).Features, "calendar_detail") {
		t.Fatal("compact events without a live link")
	}
	leave := keyedLampPeer(t, 31)
	if !slices.Contains(hello(t, r).Features, "calendar_detail") {
		t.Fatal("eligible link did not offer compact events")
	}
	s := inputFixture(t, true, eventTile)
	key := openEvent(t, s)
	if len(events) != 0 || key == "" {
		t.Fatal("detail must wait for tap")
	}
	input(key)
	if len(events) != 1 || events[0].Name != "esphome.screen_calendar" {
		t.Fatal("missing request")
	}
	d := events[0].Data
	if len(d) != 10 || d["view"] != "1" || d["inbox"] != managerInbox || d["entity"] != "calendar.demo" || d["c"] != "0" || d["i"] != "0" || d["day"] != "2026-12-29" || d["s"] != "-30" || d["e"] != "5" || d["session"] != session || d["rev"] != rev1 {
		t.Fatal("wrong request scope")
	}
	read := func() CalendarCursor { return s.View(time.Now()).Panel.Calendar }
	send := func(n, v int, body string) {
		if a := s.recv.Receive(packet(n, rev1, fmt.Sprintf(`"view":%d,`, v)+body)); a.Status != StatusSynced {
			t.Fatal(a)
		}
	}
	send(5, 2, answerEvent)
	send(6, 1, strings.Replace(answerEvent, `"e":5`, `"e":6`, 1))
	if !read().Loading || read().Detail != nil {
		t.Fatal("mismatched view or end")
	}
	send(7, 1, answerEvent)
	if e := read().Detail; e == nil || e.Title != "Music recital" || e.Note != "Synthetic notes" {
		t.Fatal("detail missing")
	}
	read().Detail.Note = "alias"
	b, _ := json.Marshal(s.recv.Layout())
	if strings.Contains(string(b), "Synthetic notes") || read().Detail.Note != "Synthetic notes" {
		t.Fatal("detail escaped the panel")
	}
	input("panel-cal-back")
	input(key)
	send(8, 1, answerEvent)
	if !read().Loading || read().Detail != nil {
		t.Fatal("old answer after reopening")
	}
	send(9, 2, strings.Replace(answerEvent, "Music recital", "Other event", 1))
	if !read().Missing || read().Detail != nil {
		t.Fatal("same time, different event")
	}
	input("panel-cal-back")
	input(key)
	if !s.View(time.Now().Add(eventWait + time.Second)).Panel.Calendar.Missing {
		t.Fatal("missing timeout")
	}
	send(10, 3, answerEvent)
	if read().Detail != nil {
		t.Fatal("late answer")
	}
	input("panel-cal-back")
	input(key)
	send(11, 4, answerEvent)
	leave()
	keyedLampPeer(t, 31)
	if s.View(time.Now()).Panel != nil {
		t.Fatal("detail after reconnect")
	}
	input("panel-close")
	if a := s.recv.Receive(packet(12, rev1, `"view":4,`+answerEvent)); a.Status != StatusResend {
		t.Fatal("accepted an earlier peer's event response")
	}
	if PanelOpen() || len(direct()) != 0 {
		t.Fatal("unexpected panel or service")
	}
}

func TestTesseraCalendarDoesNotQueryHiddenOrAmbiguousRows(t *testing.T) {
	keyedLampPeer(t, 32)
	asked := 0
	defer component.Fire.Listen(func(e component.Event) { asked++ })()
	tap := func(k string) { PanelNav(0, "calendar.demo", rev1, k) }
	for _, test := range []struct {
		tile           string
		linked, hidden bool
	}{
		{eventTile, false, false}, {eventTile, true, true},
		{strings.Replace(eventTile, `"a":1`, `"a":0`, 1), true, false},
		{strings.Replace(eventTile, `5,0,0,`, `5,4,0,`, 1), true, false},
		{strings.Replace(eventTile, `"Hall"]`, `"Hall"],[-30,5,0,0,"Other",""]`, 1), true, false},
	} {
		s := inputFixture(t, test.linked, test.tile)
		key := openEvent(t, s)
		if test.hidden {
			tap("panel-cal-menu")
			tap("panel-cal-source:0")
			tap("panel-cal-back")
		}
		if key == "" {
			key = "panel-cal-item:2026-12-29:0:0:-30:5"
		}
		tap(key)
		if asked != 0 || s.View(time.Now()).Panel.Calendar.Loading {
			t.Fatal("requested private, hidden, non-compact or ambiguous event")
		}
	}
}

func TestTesseraCalendarRetryRenewsOnlyQueryableEvents(t *testing.T) {
	managerPeer(t)
	var events []component.Event
	defer component.Fire.Listen(func(e component.Event) { events = append(events, e) })()
	for _, tc := range []struct {
		name    string
		manager bool
		tile    string
		renew   bool
	}{
		{"detail", true, eventTile, true},
		{"local", true, strings.Replace(eventTile, `"a":1`, `"a":0`, 1), false},
		{"manager off", false, eventTile, false},
		{"private", true, strings.Replace(eventTile, `5,0,0`, `5,4,0`, 1), false},
		{"empty", true, strings.Replace(eventTile, `[-30,5,0,0,"Music…","Hall"]`, "", 1), false},
		{"ambiguous", true, strings.Replace(eventTile, `"e":[`, `"e":[[-30,5,0,0,"Another"] ,`, 1), false},
		{"disabled", true, eventTile + `,"o":{"tap":"none"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events = nil
			s := inputFixture(t, tc.manager, tc.tile)
			r := s.recv
			hello(t, r)
			a := r.Receive(packet(1, rev1, `"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":1,"home":0,"keepalive":120`))
			if a.Applied == tc.renew || len(events) != 0 {
				t.Fatal("unexpected resume", a.Status)
			}
			if !tc.renew {
				return
			}
			for i, body := range []string{`"op":"page","p":0`, `"op":"tile","i":0,"slot":5,` + tc.tile, `"op":"commit"`} {
				if a := r.Receive(packet(i+2, rev1, body)); a.Applied != (i == 2) {
					t.Fatal("unexpected packet status", a.Status)
				}
			}
			key := openEvent(t, s)
			if len(events) != 0 {
				t.Fatal("retry sent a request without tapping an event")
			}
			PanelNav(0, "calendar.demo", rev1, key)
			if len(events) != 1 || events[0].Name != "esphome.screen_calendar" {
				t.Fatal("event lost its detail after retry")
			}
		})
	}
}
