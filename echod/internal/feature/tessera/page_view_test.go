package tessera

import (
	"reflect"
	"slices"
	"testing"
	"time"
)

// Slot order deliberately differs from tile order. The second page uses
// the first page's weather, a bar-only reading and a bedside child.
func pageViewScreen(t *testing.T) (*Screen, func()) {
	t.Helper()
	r, _ := newTestReceiver(t)
	r.managerEnabled(true)
	leave := managerPeer(t)
	hello(t, r)
	for i, body := range []string{
		`"op":"begin","inbox":"text.demo","pages":2,"tiles":7,"home":1,"grid":[4,2],"clock_24h":true`,
		`"op":"page","p":0,"title":"Home","id":"0000000000000001","items":[{"k":"date"}]`,
		`"op":"page","p":1,"title":"Detail","id":"0000000000000002","excluded":true,"dock":false,"home_control":true,"items":[{"k":"clock"},{"k":"text","d":0,"t":"Sunny"},{"k":"text","d":5,"t":"32 W"}],"sections":[[0,0,2,1,"","Room","Lit"]]`,
		`"op":"tile","i":0,"slot":0,"entity":"weather.demo","state":"sunny"`,
		`"op":"tile","i":1,"slot":1,"entity":"alarm_control_panel.demo","state":"triggered"`,
		`"op":"tile","i":2,"slot":8,"entity":"switch.lamp","state":"off"`,
		`"op":"tile","i":3,"slot":9,"entity":"screen.nightstand","state":"ok"`,
		`"op":"tile","i":4,"in":3,"k":1,"entity":"lock.door","state":"locked"`,
		`"op":"tile","i":5,"bar":1,"entity":"sensor.power","name":"Meter","state":"32"`,
		`"op":"tile","i":6,"slot":2,` + taskListFixture,
		`"op":"commit"`,
	} {
		a := r.Receive(packet(i+1, rev1, body))
		if i < 10 && a.Status != StatusLoading || i == 10 && !a.Applied {
			t.Fatalf("packet %d: %s", i+1, a.Status)
		}
	}
	s := newScreen(r, grid{columns: 3, rows: 3})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	return s, leave
}

func TestCurrentPagePreservesOriginsAndNavigation(t *testing.T) {
	s, leave := pageViewScreen(t)
	calls := recordActions(s)
	now := time.Now()
	s.Tap(2, "switch.lamp", now)
	s.Tap(4, "lock.door", now)
	full, _ := Current()
	for i := range full.Pages {
		v, on := CurrentPage(i)
		if !on || v.Rev != rev1 || !v.Clock24h || v.Home != 1 || v.Columns != 4 || v.Rows != 2 || len(v.Pages) != 2 {
			t.Fatal("missing layout metadata")
		}
		if !reflect.DeepEqual(v.Pages[i], full.Pages[i]) {
			t.Fatalf("page %d differs from the full view", i)
		}
		if hidden := v.Pages[1-i]; len(hidden.Tiles)+len(hidden.Bar)+len(hidden.Sections) != 0 || hidden.ID != full.Pages[1-i].ID || hidden.Title != full.Pages[1-i].Title {
			t.Errorf("prepared hidden content or lost navigation on page %d", 1-i)
		}
		p := v.Pages[1]
		if !p.Excluded || !p.HomeControl || p.Dock == nil || *p.Dock {
			t.Fatal("detail navigation lost")
		}
		*p.Dock = true
	}
	p := full.Pages[1]
	if len(calls()) != 1 || p.Tiles[0].I != 2 || !p.Tiles[0].Feedback.provisional() || !p.Tiles[0].On {
		t.Fatal("page selection lost the pending action or repeated it")
	}
	if key := p.Tiles[1].Face.Keys[1]; key == nil || key.I != 4 || !key.Confirm {
		t.Fatal("bedside key lost its own target or confirmation")
	}
	if !slices.Equal(Entities("alarm_control_panel"), []string{"alarm_control_panel.demo"}) {
		t.Fatal("off-page alarm missing from global lookup")
	}
	if state, _, found := Entity("alarm_control_panel.demo"); !found || state != "triggered" {
		t.Fatal("off-page alarm is no longer readable")
	}
	for _, i := range []int{-1, len(full.Pages)} {
		if v, _ := CurrentPage(i); !reflect.DeepEqual(v, full) {
			t.Fatalf("page %d did not fall back to the full snapshot", i)
		}
	}
	leave()
	v, _ := CurrentPage(1)
	if !v.FeedStale || len(v.Pages[1].Bar) != 1 || v.Pages[1].Bar[0].Kind != "clock" || v.Pages[1].Tiles[1].Face.Keys[1].Confirm {
		t.Fatal("stale readings or confirmation survived a disconnect")
	}
}

func TestCurrentPageKeepsLinkedPanelsAndTaskFeedback(t *testing.T) {
	_, leave := pageViewScreen(t)
	v, _ := CurrentPage(1)
	bar := v.Pages[1].Bar
	weather, meter := bar[1].Link, bar[2].Link
	if weather == nil || !weather.Detail || !weather.Open(1) || !OpenPanel(weather.Tile, weather.Entity, v.Rev) {
		t.Fatal("cross-page detail not available")
	}
	if v, _ := CurrentPage(1); v.Panel == nil || v.Panel.Tile.I != 0 || v.Panel.Tile.Weather == nil {
		t.Fatal("hidden source dropped an open weather panel")
	}
	PanelNav(0, weather.Entity, rev1, "panel-close")
	if meter == nil || meter.Detail || !meter.Open(1) {
		t.Fatal("bar-only source lost its readout or gained a control")
	}
	if v, _ := CurrentPage(0); v.Panel == nil || v.Panel.Reading == nil || v.Panel.Tile.I != 5 || v.Panel.Tile.Value != "32 W" {
		t.Fatal("hidden readout disappeared")
	}
	CancelPending()
	events := taskEvents(t)
	v, _ = CurrentPage(0)
	tile := v.Pages[0].Tiles[2]
	grant, _, _ := tile.TaskAccess()
	Task(tile.I, tile.Entity, v.Rev, "edit:tick:7", grant)
	v, _ = CurrentPage(1)
	if len(events()) != 1 || len(v.Pages[0].Tiles) != 3 || !v.Pages[0].Tiles[2].Face.Document.Rows[0].Checking {
		t.Fatal("hidden task lost feedback")
	}
	leave()
	v, _ = CurrentPage(0)
	if v.Pages[0].Tiles[2].Face.Document.Rows[0].Checking || weather.Open(1) || meter.Open(1) {
		t.Fatal("retained a task or link across grant loss")
	}
}

func TestCurrentPageBeforeLayout(t *testing.T) {
	old := current.Swap(nil)
	t.Cleanup(func() { current.Store(old) })
	if _, on := CurrentPage(0); on {
		t.Fatal("reported a disabled receiver")
	}
	r, _ := newTestReceiver(t)
	current.Store(newScreen(r, grid{columns: 4, rows: 2}))
	if v, on := CurrentPage(0); !on || len(v.Pages) != 0 || v.Columns != 4 || v.Rows != 2 {
		t.Fatal("empty receiver lost its grid")
	}
}
