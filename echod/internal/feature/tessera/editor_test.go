package tessera

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func inputFixture(t *testing.T, manager bool, tile string) *Screen {
	t.Helper()
	r, _ := newTestReceiver(t)
	r.managerEnabled(manager)
	hello(t, r)
	for n, body := range []string{
		`"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":1,"home":0,"keepalive":120`,
		`"op":"page","p":0,"title":"Home"`,
		`"op":"tile","i":0,"slot":5,` + tile,
		`"op":"commit"`,
	} {
		a := r.Receive(packet(n+1, rev1, body))
		if n < 3 && a.Status != StatusLoading || n == 3 && a.Status != StatusSynced {
			t.Fatalf("input packet %d: %s", n+1, a.Status)
		}
	}
	s := newScreen(r, grid{columns: 4, rows: 2})
	old := current.Swap(s)
	t.Cleanup(func() { current.Store(old) })
	return s
}

func editKeys(entity string, keys ...string) {
	for _, key := range keys {
		Edit(0, entity, rev1, "edit:"+key)
	}
}

func TestTesseraPlainHelperEditIsExplicitAndPrivate(t *testing.T) {
	for _, domain := range []string{"input_text", "text"} {
		t.Run(domain, func(t *testing.T) {
			got := calls(t)
			entity := domain + ".note"
			s := inputFixture(t, false, `"entity":"`+entity+`","state":"Åé","a":{"mode":"text","min":2,"max":3},"o":{}`)
			editKeys(entity, "start", "key:x", "save")
			if len(got()) != 0 || !OpenPanel(0, entity, rev1) {
				t.Fatal("helper bypassed its panel")
			}
			editKeys(entity, "start", "key:b", "cancel", "save", "start", "del", "save")
			p := s.View(time.Now()).Panel
			if len(got()) != 0 || p == nil || !p.CanEdit || p.Editor == nil || p.Editor.Valid || p.Editor.Value != "Å" {
				t.Fatal("minimum or backspace")
			}
			editKeys(entity, "left", "key:a", "right", "key:b", "key:c")
			p = s.View(time.Now()).Panel
			if p.Editor == nil || !p.Editor.Valid || p.Editor.Value != "aÅb" || p.Tile.State != "Åé" || len(got()) != 0 {
				t.Fatal("edit escaped working copy or character limit")
			}
			if b, _ := json.Marshal(p); strings.Contains(string(b), "aÅb") {
				t.Fatal("draft entered serialized view")
			}
			editKeys(entity, "save", "save")
			if c := got(); len(c) != 1 || c[0].Service != domain+".set_value" || !c[0].Secret || len(c[0].Templates) > 0 || len(c[0].Data) != 2 || c[0].Data["entity_id"] != entity || c[0].Data["value"] != "aÅb" {
				t.Fatal("wrong target or payload")
			}
			if p = s.View(time.Now()).Panel; p.Editor != nil || p.Tile.State != "Åé" {
				t.Fatal("display should wait for HA")
			}
		})
	}
}

func TestTesseraHelperEditRejectsStaleOrPrivate(t *testing.T) {
	for _, tc := range []struct{ name, attrs, options string }{
		{"password", `{"mode":"password"}`, `{}`}, {"missing", `{}`, `{}`}, {"none", `{"mode":"text"}`, `{"tap":"none"}`}, {"watch", `{"mode":"text"}`, `{"display":"watch"}`},
		{"invalid", `{"mode":"text","min":8,"max":4}`, `{}`}, {"malformed", `{"mode":"text","max":1.5}`, `{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := calls(t)
			s := inputFixture(t, false, `"entity":"text.note","state":"sample","a":`+tc.attrs+`,"o":`+tc.options)
			OpenPanel(0, "text.note", rev1)
			editKeys("text.note", "start", "key:x", "save")
			if p := s.View(time.Now()).Panel; len(got()) > 0 || p != nil && (p.Editor != nil || p.CanEdit) {
				t.Fatal("unsafe field edited")
			}
		})
	}
	for _, tc := range []string{"rev", "mask", "state", "hello", "navigate", "template"} {
		t.Run(tc, func(t *testing.T) {
			got := calls(t)
			s := inputFixture(t, false, `"entity":"text.note","state":"sample","a":{"mode":"text"},"o":{}`)
			if !OpenPanel(0, "text.note", rev1) {
				t.Fatal("not opened")
			}
			editKeys("text.note", "start", "key:a")
			switch tc {
			case "rev":
				s.recv.with(func(l *Layout) { l.Rev = "changed" })
			case "mask":
				s.recv.Receive(packet(5, rev1, `"op":"state","i":0,"entity":"text.note","state":"secret","a":{"mode":"password"}`))
			case "state":
				s.recv.Receive(packet(5, rev1, `"op":"state","i":0,"entity":"text.note","state":"changed","a":{"mode":"text"}`))
			case "hello":
				hello(t, s.recv)
			case "navigate":
				CancelPending()
			case "template":
				editKeys("text.note", "key:{", "key:{", "key:1", "key:}", "key:}")
			}
			editKeys("text.note", "save")
			if len(got()) != 0 {
				t.Fatal("stale or unsafe save")
			}
			if p := s.View(time.Now()).Panel; tc != "template" && p != nil && (p.Editor != nil || p.Tile.State == "secret") {
				t.Fatal("unsafe draft retained")
			}
		})
	}
}
