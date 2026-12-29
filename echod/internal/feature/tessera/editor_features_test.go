//go:build !dot && !spot

package tessera

import (
	"slices"
	"testing"
)

func TestTesseraEditorHints(t *testing.T) {
	r, _ := newTestReceiver(t)
	check := func(display, manager bool) {
		t.Helper()
		a := hello(t, r)
		if a.Protocol != 2 || a.Session != session {
			t.Fatal("missing v2 session")
		}
		for _, name := range []string{"dock", "text_edit"} {
			if slices.Contains(a.Features, name) != display {
				t.Errorf("display=%t: wrong %s hint in %v", display, name, a.Features)
			}
		}
		for _, name := range []string{"button", "tile_press", "media_library", "calendar_detail", "bar_cards", "group_covers", "speaker_groups"} {
			if slices.Contains(a.Features, name) != manager {
				t.Errorf("manager=%t: wrong %s permission in %v", manager, name, a.Features)
			}
		}
		if (a.GroupLamps == 1) != manager {
			t.Errorf("manager=%t: group lamps %d", manager, a.GroupLamps)
		}
	}
	check(false, false) // A receiver without the display profile gains nothing.
	for _, g := range []grid{gridFor(false, false), gridFor(true, false), gridFor(false, true), gridForSize(240, 240), gridForSize(600, 1024)} {
		r.takes(capabilities(g))
		check(true, false)
	}
	r.managerEnabled(true)
	check(true, false) // No keyed connection.
	managerPeer(t)
	check(true, true)
	r.managerEnabled(false)
	check(true, false)
}

func TestTesseraEditorHintsRespectTileSettings(t *testing.T) {
	r, _ := newTestReceiver(t)
	r.takes(capabilities(gridFor(true, false)))
	hello(t, r)
	messages := layoutMessages(rev1)
	messages[3] = packet(4, rev1, `"op":"tile","i":0,"slot":0,"entity":"input_text.note","state":"sample","a":{"mode":"text"}`)
	messages[4] = packet(5, rev1, `"op":"tile","i":1,"slot":1,"entity":"text.private","state":"masked","a":{"mode":"password"}`)
	messages[5] = packet(6, rev1, `"op":"tile","i":2,"slot":2,"entity":"text.label","state":"sample","a":{"mode":"text"},"o":{"tap":"none"}`)
	for _, msg := range messages {
		r.Receive(msg)
	}
	l := r.active
	if l == nil || len(l.Pages) != 2 || len(l.Tiles) != 3 {
		t.Fatal("missing layout")
	}
	if p := l.Pages[1].navigation(); p.Dock == nil || *p.Dock {
		t.Fatal("hidden page added to Dock")
	}
	for i, tile := range l.Tiles {
		if editable := editableText(tile, tileOptions(tile)).max > 0; editable != (i == 0) {
			t.Errorf("tile %d editable=%t", i, editable)
		}
	}
	if l.Tiles[1].State != maskedText {
		t.Fatal("password field exposed")
	}
	if tile := r.Layout().Tiles[0]; editableText(tile, tileOptions(tile)).max > 0 {
		t.Fatal("copied layout retained editing rights")
	}
}
