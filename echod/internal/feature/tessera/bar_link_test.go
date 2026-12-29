package tessera

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTesseraHeaderLink(t *testing.T) {
	got := calls(t)
	r, _ := newTestReceiver(t)
	if slices.Contains(hello(t, r).Features, "bar_cards") {
		t.Fatal("offered by default")
	}
	r.managerEnabled(true)
	if slices.Contains(hello(t, r).Features, "bar_cards") {
		t.Fatal("offered without a manager")
	}
	leave := managerPeer(t)
	if !slices.Contains(hello(t, r).Features, "bar_cards") {
		t.Fatal("not offered for active manager")
	}
	seq := 0
	send := func(body string) {
		t.Helper()
		seq++
		a := r.Receive(packet(seq, rev1, body))
		if seq < 5 && a.Status != StatusLoading || seq >= 5 && a.Status != StatusSynced {
			t.Fatalf("packet %d: %s", seq, a.Status)
		}
	}
	send(`"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":2,"home":0,"keepalive":120`)
	send(`"op":"page","p":0,"title":"Home"`)
	send(`"op":"tile","i":0,"slot":0,"entity":"weather.demo","name":"Outside","state":"sunny","a":{"temperature":21}`)
	send(`"op":"tile","i":1,"bar":1,"entity":"sensor.demo","name":"Roof","state":"12547","a":{"unit_of_measurement":"W"}`)
	send(`"op":"commit"`)
	send(`"op":"bar","p":0,"items":[{"k":"text","t":"Expired","d":0,"x":123},{"k":"text","t":"Sunny","d":0},{"k":"text","t":"12.5 kW","d":1}]`)
	s := newScreen(r, grid{columns: 4, rows: 2})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	view := func() View { return s.View(time.Now()) }
	p := view().Pages[0]
	if len(p.Tiles) != 1 || len(p.Bar) != 2 {
		t.Fatalf("unexpected tiles or items %+v", p)
	}
	visible, hidden := p.Bar[0].Link, p.Bar[1].Link
	if visible == nil || !visible.Detail || visible.Tile != 0 || !visible.Open(0) || PanelOpen() {
		t.Fatal("visible link did not route to its normal detail")
	}
	if hidden == nil || hidden.Detail || hidden.Tile != 1 || hidden.Open(1) || !hidden.Open(0) {
		t.Fatal("missing read-only target")
	}
	if panel := view().Panel; panel == nil || panel.Reading == nil || panel.Tile.Name != "Roof" || panel.Tile.Value != "12.5 kW" || len(panel.Tile.Controls) != 0 {
		t.Fatalf("bad readout %+v", panel)
	}
	disk, _ := json.Marshal(r.Layout().forDisk())
	if strings.Contains(string(disk), "12547") || strings.Contains(string(disk), "12.5 kW") {
		t.Fatal("hidden state retained")
	}
	send(`"op":"bar_value","item":{"k":"text","t":"14.8 kW","d":1},"targets":[2]`)
	if v := view(); v.Panel == nil || v.Panel.Tile.Value != "14.8 kW" {
		t.Fatal("reading failed to follow its item")
	}
	send(`"op":"bar_value","item":{"k":"text","t":"Now sunny","d":0},"targets":[2]`)
	if view().Panel != nil || hidden.Open(0) {
		t.Fatal("replaced item reused its original target")
	}
	leave()
	if visible.Open(0) || len(got()) != 0 {
		t.Fatal("stale link or unexpected action")
	}
}

func TestTesseraHeaderPageBoundSheets(t *testing.T) {
	for _, entity := range []string{"media_player.radio", "vacuum.hall"} {
		t.Run(entity, func(t *testing.T) {
			got := calls(t)
			r, _ := newTestReceiver(t)
			r.managerEnabled(true)
			defer managerPeer(t)()
			hello(t, r)
			// The manager chooses the first tile for the entity across all
			// pages. A second copy here must not become a substitute target.
			const item = `"items":[{"k":"text","t":"Paused","d":0}]`
			for i, body := range []string{
				`"op":"begin","inbox":"text.synthetic_tile_settings","pages":2,"tiles":2,"home":0,"grid":[3,3]`,
				`"op":"page","p":0,"title":"Living room"`,
				`"op":"page","p":1,"title":"Kitchen"`,
				`"op":"tile","i":0,"slot":9,"entity":"` + entity + `","name":"Radio","state":"paused"`,
				`"op":"tile","i":1,"slot":0,"entity":"` + entity + `","name":"Other","state":"idle"`,
				`"op":"commit"`,
				`"op":"bar","p":0,` + item,
				`"op":"bar","p":1,` + item,
			} {
				a := r.Receive(packet(i+1, rev1, body))
				if i < 5 && a.Status != StatusLoading || i >= 5 && a.Status != StatusSynced {
					t.Fatalf("packet %d: %s", i+1, a.Status)
				}
			}
			s := newScreen(r, grid{columns: 4, rows: 2})
			old := current.Swap(s)
			t.Cleanup(func() { current.Store(old) })
			v := s.View(time.Now())
			first, second := v.Pages[0].Bar[0].Link, v.Pages[1].Bar[0].Link
			if second == nil || !second.Detail || second.Tile != 0 || !second.Open(1) || PanelOpen() {
				t.Fatal("the originating page lost its ordinary sheet")
			}
			if first == nil || first.Detail || first.Tile != 0 || first.Open(1) || !first.Open(0) {
				t.Fatal("expected a local reading on the other page")
			}
			for range 2 {
				p := s.View(time.Now()).Panel
				if p == nil || p.Reading == nil || p.Tile.Name != "Radio" || p.Tile.Value != "Paused" || len(p.Tile.Controls) != 0 || len(got()) != 0 {
					t.Fatal("reading disappeared, retargeted or acquired controls")
				}
			}
		})
	}
}

func TestTesseraHeaderLinkRejectsInvalidTargets(t *testing.T) {
	l := Layout{Rev: rev1, Pages: []Page{{Items: json.RawMessage(`[{"k":"clock","d":0},{"k":"text","t":"Label","d":-1},{"k":"text","t":"Label","d":23},{"k":"text","t":"Label","d":null},{"k":"text","t":"Label","d":"0"},{"k":"text","t":"Label","d":0}]`)}}, Tiles: []Tile{{Bar: 1, linked: true, State: "on"}}}
	for _, entity := range []string{"input_text.demo", "scene.demo", "alarm_control_panel.demo", "remote.demo", "screen.button", "button.test", "light.demo"} {
		l.Tiles[0].Entity = entity
		l.Tiles[0].O = json.RawMessage(`{}`)
		if entity == "light.demo" {
			l.Tiles[0].O = json.RawMessage(`{"tap":"none"}`)
		}
		items := liveView(&l, grid{columns: 4, rows: 3}, time.Now(), nil, 42).Pages[0].Bar
		if len(items) != 6 {
			t.Fatal("bad links hid ordinary readings")
		}
		for _, it := range items {
			if it.Link != nil {
				t.Fatalf("unexpected detail %s", entity)
			}
		}
	}
}

// After losing an acknowledgement, Screen Manager keeps acknowledged values.
// If begin resumes the old layout, it can send the bar again and no tile states.
func TestHeaderRetryNeedsCommittedTargets(t *testing.T) {
	managerPeer(t)
	for _, tc := range []struct {
		name            string
		enabled         bool
		placement, item string
		renew           bool
	}{
		{"visible", true, `"slot":0`, `{"k":"text","t":"42","d":0}`, true},
		{"bar only", true, `"bar":1`, `{"k":"text","t":"42","d":0}`, true},
		{"manager off", false, `"slot":0`, `{"k":"text","t":"42","d":0}`, false},
		{"opaque", true, `"slot":0`, `{"k":"text","t":"42"}`, false},
		{"unresolved", true, `"slot":0`, `{"k":"text","t":"42","d":1}`, false},
		{"clock", true, `"slot":0`, `{"k":"clock","d":0}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, saved := newTestReceiver(t)
			r.managerEnabled(tc.enabled)
			s := newScreen(r, grid{columns: 4, rows: 2})
			old := current.Swap(s)
			defer current.Store(old)
			link := func() *BarLink { return s.View(time.Now()).Pages[0].Bar[0].Link }
			begin := packet(1, rev1, `"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":1`)
			finish := func() {
				for n, body := range []string{
					`"op":"page","p":0,"items":[` + tc.item + `]`,
					`"op":"tile","entity":"sensor.demo","state":"42","a":{},"i":0,` + tc.placement,
					`"op":"commit"`,
				} {
					a := r.Receive(packet(n+2, rev1, body))
					if a.Applied != (n == 2) {
						t.Fatalf("packet %d status %s", n+2, a.Status)
					}
				}
			}
			hello(t, r)
			r.Receive(begin)
			finish()
			first := link()
			if (first != nil) != tc.renew {
				t.Fatal("initial link")
			}
			hello(t, r)
			if link() != nil {
				t.Fatal("new session inherited the old link")
			}
			if a := r.Receive(begin); a.Applied == tc.renew {
				t.Fatal("unexpected resume", a.Status)
			}
			if tc.renew {
				if link() != nil || first.Open(0) {
					t.Fatal("uncommitted link")
				}
				finish()
				if next := link(); next == nil || SameBar(next, first) || first.Open(0) || !next.Open(0) {
					t.Fatal("retry failed to replace the old link")
				}
			}
			if len(*saved) != 1 {
				t.Fatalf("layout written %d times", len(*saved))
			}
		})
	}
}

func TestHeaderTextUsesLinkedTilePrivacy(t *testing.T) {
	r, _ := newTestReceiver(t)
	managerPeer(t)
	r.managerEnabled(true)
	hello(t, r)
	seq := 0
	send := func(body string) {
		t.Helper()
		seq++
		a := r.Receive(packet(seq, rev1, body))
		if a.Status != StatusLoading && a.Status != StatusSynced {
			t.Fatal(seq, a.Status)
		}
	}
	send(`"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":3`)
	send(`"op":"page","p":0,"items":[{"k":"text","t":"SENTINEL","d":0,"i":"F060E"},{"k":"text","t":"SENTINEL","d":1},{"k":"text","t":"Ordinary","d":2},{"k":"text","t":"Unrelated"}]`)
	send(`"op":"tile","i":0,"slot":0,"entity":"text.demo","state":"SENTINEL","a":{}`)
	send(`"op":"tile","i":1,"bar":1,"entity":"input_text.password","state":"SENTINEL","a":{"mode":"password"}`)
	send(`"op":"tile","i":2,"bar":1,"entity":"input_text.normal","state":"Ordinary","a":{"mode":"text"}`)
	send(`"op":"commit"`)
	check := func(want ...string) {
		t.Helper()
		l := r.Layout()
		raw, _ := json.Marshal(l)
		if strings.Contains(string(raw), "SENTINEL") {
			t.Fatal("private text retained")
		}
		items := newScreen(r, grid{columns: 4, rows: 3}).View(time.Now()).Pages[0].Bar
		if len(items) != len(want) {
			t.Fatal("items shifted", len(items))
		}
		for i, item := range items {
			if item.Text != want[i] || item.Link != nil {
				t.Fatalf("item %d changed its label or became interactive", i)
			}
		}
	}
	check("••••", "••••", "Ordinary", "Unrelated")
	send(`"op":"bar_value","targets":[0,1],"item":{"k":"text","d":1,"t":"SENTINEL"}`)
	check("••••", "••••", "Ordinary", "Unrelated")
	send(`"op":"bar","p":0,"items":[{"k":"text","d":1,"t":"SENTINEL"},{"k":"text","d":1,"i":"F060E","t":""},{"k":"ago","d":1,"e":2500000},{"k":"text","d":2,"t":"Normal"}]`)
	check("••••", "", "", "Normal")
	send(`"op":"state","i":2,"entity":"input_text.normal","state":"SENTINEL","a":{}`)
	check("••••", "", "", "••••")
	send(`"op":"state","i":2,"entity":"input_text.normal","state":"Public","a":{"mode":"text"}`)
	check("••••", "", "", "••••")
	send(`"op":"bar_value","targets":[3],"item":{"k":"text","d":2,"t":"Public"}`)
	check("••••", "", "", "Public")
}

func TestHeaderCardsNeedLayoutForAppearanceChanges(t *testing.T) {
	caps := testCaps()
	caps.AppearanceUpdates, caps.BarValues = true, true
	r := NewReceiver(caps, nil)
	check := func(wantCards bool, wantAppearance int) {
		t.Helper()
		a := hello(t, r)
		if slices.Contains(a.Features, "bar_cards") != wantCards || a.AppearanceUpdates != wantAppearance || a.BarValues != 1 {
			t.Fatalf("cards %v, appearance %d, bar values %d", a.Features, a.AppearanceUpdates, a.BarValues)
		}
	}
	r.managerEnabled(true)
	check(false, 1)
	leave := managerPeer(t)
	check(true, 0)
	r.managerEnabled(false)
	check(false, 1)
	r.managerEnabled(true)
	check(true, 0)
	leave()
	check(false, 1)
}
