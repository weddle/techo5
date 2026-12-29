package tessera

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

const managerInbox = "text.synthetic_tile_settings"

func TestTesseraManagerButtonLabels(t *testing.T) {
	for _, title := range []string{"", "Study"} {
		for _, sub := range []string{"", "Reading"} {
			tile := Tile{Entity: "screen.button", Name: title, State: "ok", O: json.RawMessage(`{"icon":"F0210","bk":"0","bt":"e","sub":"text:` + sub + `"}`)}
			p := describe(tile, tileOptions(tile), "en")
			if p.Name != title || p.Value != sub || p.Button == nil || !p.Button.HasIcon {
				t.Fatalf("%q / %q became %q / %q", title, sub, p.Name, p.Value)
			}
		}
	}
}

func managerFixture(t *testing.T, r *Receiver, rev string) *Screen {
	t.Helper()
	answer := hello(t, r)
	if !slices.Contains(answer.Features, "button") || !slices.Contains(answer.Features, "tile_press") || slices.Contains(answer.Features, "media_library") {
		t.Fatalf("unexpected features %v", answer.Features)
	}
	for n, body := range []string{
		`"op":"begin","inbox":"text.synthetic_tile_settings","pages":2,"tiles":3,"home":0,"keepalive":120`,
		`"op":"page","p":0,"title":"Home"`,
		`"op":"page","p":1,"title":"More"`,
		`"op":"tile","i":0,"slot":3,"entity":"screen.button","name":"Lights","state":"ok","o":{"bk":"3","bt":"e+p1","bh":"e","ask":true,"kc":4298126,"al":"left","ts":"xl","is":"l","bold":true}`,
		`"op":"tile","i":1,"slot":7,"entity":"media_player.demo","state":"idle","o":{"display":"favorite"}`,
		`"op":"tile","i":2,"slot":8,"entity":"light.demo","state":"on","o":{"bk":"8","bt":"e"}`,
		`"op":"commit"`,
	} {
		a := r.Receive(packet(n+1, rev, body))
		if n < 6 && a.Status != StatusLoading || n == 6 && a.Status != StatusSynced {
			t.Fatalf("packet %d: %s", n+1, a.Status)
		}
	}
	return newScreen(r, grid{columns: 4, rows: 2})
}

func managerEvents(t *testing.T) func() []component.Event {
	t.Helper()
	var got []component.Event
	stop := component.Fire.Listen(func(e component.Event) {
		if e.Name == "esphome.screen_button" || e.Name == "esphome.screen_play" {
			got = append(got, e)
		}
	})
	t.Cleanup(stop)
	return func() []component.Event { return got }
}

func TestTesseraManagerRoutesStockPressPayloads(t *testing.T) {
	r, _ := newTestReceiver(t)
	if a := hello(t, r); slices.Contains(a.Features, "button") || slices.Contains(a.Features, "tile_press") {
		t.Error("callbacks advertised without permission")
	}
	r.managerEnabled(true)
	s := managerFixture(t, r, rev1)
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	got := managerEvents(t)
	services := calls(t)
	v := s.View(time.Now())
	key := v.Pages[0].Tiles[0]
	grant := key.PressGrant
	if grant == 0 || key.Passive || !key.Taps || key.Button == nil || key.Button.Align != "left" || !key.Button.Bold || key.Button.Size != "xl" || key.Button.IconSize != "l" || *key.Button.Color != 4298126 {
		t.Fatal("active button style or link wrong")
	}
	if local, handled := Press(0, key.Entity, rev1, grant, false); local != "" || !handled || len(got()) != 0 {
		t.Error("first tap performed an action")
	}
	if k := s.View(time.Now()).Pages[0].Tiles[0]; !k.Confirm || !k.ConfirmPress {
		t.Error("confirmation missing")
	}
	if local, handled := Press(0, key.Entity, rev1, grant, false); local != "1" || !handled {
		t.Error("combined page route lost")
	}
	Press(0, key.Entity, rev1, grant, true)
	Press(1, "media_player.demo", rev1, grant, false)
	Press(2, "light.demo", rev1, grant, false)
	e := got()
	if len(e) != 4 || len(services()) != 0 {
		t.Fatalf("got %d events and %d direct services", len(e), len(services()))
	}
	for i, extra := range []map[string]string{
		{"key": "3", "press": "tap"}, {"key": "3", "press": "hold"},
		{"entity": "media_player.demo", "tile": "1", "source": ""}, {"key": "8", "press": "tap"},
	} {
		want := "esphome.screen_button"
		if i == 2 {
			want = "esphome.screen_play"
		}
		extra["session"], extra["inbox"], extra["rev"] = session, managerInbox, rev1
		if e[i].Name != want || !maps.Equal(e[i].Data, extra) {
			t.Errorf("event %d has wrong name or fields", i)
		}
	}
}

func TestTesseraManagerRequiresCurrentLayoutAndSession(t *testing.T) {
	r, _ := newTestReceiver(t)
	r.managerEnabled(true)
	s := managerFixture(t, r, rev1)
	events := managerEvents(t)
	now := time.Now()
	grant := s.View(now).Pages[0].Tiles[1].PressGrant
	play := func(g uint64) { s.press(1, "media_player.demo", rev1, g, false, time.Now()) }
	assertIdle := func(stage string) {
		t.Helper()
		if n := len(events()); n != 0 {
			t.Fatalf("callback fired %s", stage)
		}
	}
	s.press(1, "media_player.demo", rev1, grant, false, now.Add(managerGrace+time.Second))
	s.press(1, "media_player.demo", rev2, grant, false, now)
	s.press(1, "media_player.other", rev1, grant, false, now)
	assertIdle("for an expired or different target")
	cached := r.Layout()
	r.Restore(cached)
	play(grant)
	hello(t, r)
	r.Receive(packet(1, rev1, `"op":"ping"`))
	play(grant)
	if p := s.View(time.Now()).Pages[0].Tiles[1]; p.PressGrant != 0 || !p.Passive {
		t.Fatal("ping armed a restored favorite")
	}
	assertIdle("before a matching begin")
	begin := `"op":"begin","inbox":"text.synthetic_tile_settings","pages":2,"tiles":3,"home":0`
	if a := r.Receive(packet(2, rev1, begin)); a.Status != StatusSynced {
		t.Fatalf("same layout: %s", a.Status)
	}
	next := s.View(time.Now()).Pages[0].Tiles[1].PressGrant
	if next == 0 || next == grant {
		t.Error("new link did not replace the stale grant")
	}
	play(grant)
	assertIdle("from an old frame")
	r.Receive(packet(3, rev2, begin))
	play(next)
	r.Receive(packet(4, rev2, `"op":"commit"`))
	r.Receive(packet(5, rev1, `"op":"ping"`))
	play(next)
	assertIdle("during an incomplete transaction")
	r.Receive(packet(6, rev1, begin))
	next = s.View(time.Now()).Pages[0].Tiles[1].PressGrant
	r.Receive(packet(7, rev2, `"op":"ping"`))
	r.Receive(packet(8, rev1, `"op":"ping"`))
	play(next)
	assertIdle("after resend")
	r.Receive(packet(9, rev1, begin))
	next = s.View(time.Now()).Pages[0].Tiles[1].PressGrant
	r.managerEnabled(false)
	play(next)
	if a := hello(t, r); slices.Contains(a.Features, "button") || slices.Contains(a.Features, "tile_press") {
		t.Error("opt-out kept capabilities")
	}
	r.managerEnabled(true)
	hello(t, r)
	if a := r.Receive(packet(1, rev1, begin)); a.Status != StatusLoading || a.Applied {
		t.Error("permission change did not require full layout")
	}
	play(next)
	assertIdle("after revocation and re-enabling")
}

func TestTesseraManagerRejectsMalformedPresses(t *testing.T) {
	r, _ := newTestReceiver(t)
	r.managerEnabled(true)
	s := managerFixture(t, r, rev1)
	events := managerEvents(t)
	services := calls(t)
	grant := s.View(time.Now()).Pages[0].Tiles[0].PressGrant
	change := func(options string) { r.with(func(l *Layout) { l.Tiles[2].O = json.RawMessage(options) }) }
	check := func() string {
		local, _ := s.press(2, "light.demo", rev1, grant, false, time.Now())
		return local
	}
	for _, opts := range []string{
		`{"bk":"9","bt":"e"}`, `{"bk":8,"bt":"e"}`, `{"bt":"e"}`, `{"bk":"8","bt":"p0"}`,
		`{"bk":"8","bt":"e+p3"}`, `{"bk":"8","bt":"e+toggle"}`, `{"bk":"8","bt":"e+custom"}`,
		`{"bk":"8","bt":"e+p1+home"}`, `{"bk":"8","bt":"p-2"}`, `{"bk":"8","bt":"e","tap":"none"}`,
		`{"bk":"8","bt":"none"}`, `{"bk":"8","bt":"e","ask":"yes"}`,
	} {
		change(opts)
		if local := check(); local != "" {
			t.Errorf("bad press returned %q", local)
		}
	}
	change(`{"bk":"8","bt":"e"}`)
	r.with(func(l *Layout) { slot := 8; l.Tiles[0].Slot = &slot })
	check()
	r.with(func(l *Layout) { slot := 3; l.Tiles[0].Slot = &slot; l.Begin.Inbox = "firmware-preview:example" })
	check()
	r.with(func(l *Layout) { l.Begin.Inbox = managerInbox; l.Tiles[2].State = "unavailable" })
	check()
	if len(events()) != 0 || len(services()) != 0 {
		t.Fatal("invalid press sent a command")
	}
	r.with(func(l *Layout) { l.Tiles[2].State = "on" })
	for name, want := range map[string]string{"home": "@home", "back": "@back", "settings": "settings", "standby": "standby", "card": "card", "p2": "2"} {
		change(fmt.Sprintf(`{"bk":"8","bt":%q}`, name))
		if local := check(); local != want {
			t.Errorf("local %s sent %s", name, local)
		}
	}
	change(`{"bk":"8","bt":"toggle"}`)
	check()
	if c := services(); len(c) != 1 || c[0].Service != "light.toggle" || c[0].Data["entity_id"] != "light.demo" || len(events()) != 0 {
		t.Error("local toggle targeted the wrong entity")
	}
}
