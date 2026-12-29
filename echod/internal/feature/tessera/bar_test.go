package tessera

import (
	"encoding/json"
	"testing"
	"time"
)

func TestBarLivePositions(t *testing.T) {
	r, _, seq := committed(t)
	send := func(msg string) {
		seq++
		if a := r.Receive(packet(seq, rev1, msg)); a.Status != StatusSynced {
			t.Fatalf("bar state %s", a.Status)
		}
	}
	page := func(epoch int64) PageView {
		return view(r.Layout(), grid{columns: 4, rows: 3}, time.Unix(epoch, 0), nil).Pages[0]
	}
	// Expired and suppressed entries still own positions on the wire.
	send(`"op":"bar","p":0,"items":[{"k":"text","i":"F081C","t":"","c":"FFC107"},{"k":"ago","e":10,"x":20},{"k":"text","i":"none","t":"21,4 °C"},{"k":"analog"}]`)
	before := page(19)
	if !before.BarSet || len(before.Bar) != 4 || before.Bar[0].Icon == "" || before.Bar[0].Text != "" || before.Bar[1].At.Unix() != 10 || before.Bar[2].Icon != "" || before.Bar[2].Text != "21,4 °C" || before.Bar[3].Kind != "analog" {
		t.Fatal("bar fields or ordering lost")
	}
	after := page(20)
	if len(after.Bar) != 3 || after.Bar[1].Text != "21,4 °C" {
		t.Fatal("expired item still visible")
	}
	send(`"op":"bar_value","targets":[2],"item":{"k":"text","t":"23,2 °C"}`)
	if a := page(21); len(a.Bar) != 3 || a.Bar[1].Text != "23,2 °C" || before.Bar[2].Text != "21,4 °C" {
		t.Fatal("bar value retargeted or old view mutated")
	}
	// The manager omits an active-only item when it goes inactive.
	send(`"op":"bar","p":0,"items":[]`)
	if p := page(21); !p.BarSet || len(p.Bar) != 0 {
		t.Fatal("empty header restored a default")
	}
	send(`"op":"bar","p":0,"items":[{"k":"text","i":"none","t":""},{"k":"wifi"},{"k":"battery"},{"k":"text","t":123},{"k":"date"}]`)
	if p := page(21); !p.BarSet || len(p.Bar) != 1 || p.Bar[0].Kind != "date" {
		t.Fatal("invisible item occupied space or hid a valid neighbor")
	}
}

func TestBarMomentsStayOffDisk(t *testing.T) {
	const raw = `[{"k":"analog"},{"k":"ago","e":1777777777,"x":1888888888,"i":"F0521"},{"k":"text","t":"Private label"},{"k":"date"}]`
	layout := &Layout{Pages: []Page{{P: 0, Items: json.RawMessage(raw)}}}
	saved := layout.forDisk()
	if got := string(saved.Pages[0].Items); got != `[{"k":"analog"},{},{},{"k":"date"}]` || !saved.refresh || string(layout.Pages[0].Items) != raw {
		t.Fatal("live bar was cached or item positions changed")
	}
}
