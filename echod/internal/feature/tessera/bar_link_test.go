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
