package tessera

import (
	"encoding/json"
	"testing"
)

func TestTesseraRejectsPartialAppearance(t *testing.T) {
	r, _, seq := committed(t)
	for _, fields := range []string{
		`"tiles":[{"name":"Oops"}]`, `"tiles":[{"i":0}]`, `"tiles":[{"i":null,"name":""}]`,
		`"pages":[{"title":""}]`, `"pages":[{"p":0}]`, `"pages":[{"p":null,"title":""}]`,
		`"pages":[{"p":0,"title":"X"},{"p":0,"title":"Y"}]`,
		`"tiles":[{"i":1,"name":"A"},{"i":1,"name":"B"}]`,
	} {
		seq++
		a := r.Receive(packet(seq, rev2, `"op":"appearance","base":"`+rev1+`","title":"Changed",`+fields))
		if a.Status == StatusSynced || r.Layout().Rev != rev1 || r.Layout().Begin.Title != "Kitchen" {
			t.Fatal(fields)
		}
	}
	seq++
	if a := r.Receive(packet(seq, rev2, `"op":"appearance","base":"`+rev1+`","pages":[{"p":0,"title":""}],"tiles":[{"i":0,"name":""}]`)); a.Status != StatusSynced || r.Layout().Pages[0].Title != "" || r.Layout().Tiles[0].Name != "" {
		t.Fatal("explicit empty name")
	}
}

func TestTesseraRejectsAmbiguousPlacement(t *testing.T) {
	for _, bad := range []string{`"slot":0`, `"slot":0,"state":null`, `"slot":0,"state":"on","a":[]`, `"state":"on"`, `"slot":-1,"state":"on"`, `"bar":1,"slot":0,"state":"on"`, `"slot":0,"state":"on","o":false`} {
		r, _, seq := committed(t)
		r.Receive(packet(seq+1, rev2, `"op":"begin","pages":1,"tiles":1`))
		a := r.Receive(packet(seq+2, rev2, `"op":"tile","i":0,"entity":"switch.bad",`+bad))
		if a.Status == StatusLoading || r.Layout().Rev != rev1 {
			t.Fatal(bad)
		}
	}
	r, _, _ := committed(t)
	l := r.Layout()
	l.Begin.Grid = []int{4, 2}
	if !r.validCells(l) {
		t.Fatal("valid layout")
	}
	for _, slot := range []int{0, 1, 2, 16, 128} {
		*l.Tiles[2].Slot = slot
		if r.validCells(l) {
			t.Fatalf("accepted slot %d", slot)
		}
	}
	l.Tiles[2] = Tile{Entity: "light.key", I: 2, In: new(int), K: json.RawMessage("0")}
	if r.validCells(l) {
		t.Fatal("key without a bedside clock")
	}
	l.Tiles[0].Entity = "screen.nightstand"
	if !r.validCells(l) {
		t.Fatal("valid bedside key")
	}
}

func TestTesseraRegridInvalidatesOverlaps(t *testing.T) {
	r, _, _ := committed(t)
	c := testCaps()
	c.columns, c.rows = 4, 2
	r.takes(c)
	if r.Layout() == nil {
		t.Fatal("lost valid layout")
	}
	c.columns = 2
	r.takes(c)
	if r.Layout() != nil {
		t.Fatal("wide tile over first column")
	}
}
