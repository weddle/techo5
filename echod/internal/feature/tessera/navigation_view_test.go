package tessera

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTesseraNavigationCaptions(t *testing.T) {
	l := &Layout{
		Begin: Begin{Pages: 3, Home: 1},
		Pages: []Page{{Title: "Hall"}, {Title: "Start"}, {Title: "Library", Excluded: true}},
	}
	for _, c := range []struct {
		entity, name, opts, state, want, sub, icon string
		tap                                        bool
	}{
		{"screen.settings", "Settings", "", "ok", "Settings", "Tap to open", "cog", true},
		{"screen.settings", "", `{"sub":"auto"}`, "ok", "Settings", "Tap to open", "cog", true},
		{"screen.settings", "Panel", `{"tap":"none"}`, "ok", "Panel", "", "cog", false},
		{"screen.settings", "Panel", `{"sub":"text:Quiet time"}`, "ok", "Panel", "Quiet time", "cog", true},
		{"screen.settings", "Panel", `{"icon":"none","sub":"none"}`, "ok", "Panel", "", "", true},
		{"screen.settings", "Panel", `{"sub":"text:Quiet time"}`, "unavailable", "Panel", "Unavailable", "cog", false},
		{"screen.page_1", "Library", "", "ok", "Library", "Page 1", "arrow-right", true},
		{"screen.page_2", "Home", "", "ok", "Home", "Page 2", "home", true},
		{"screen.page_2", "Main", `{"icon":"star","sub":"none"}`, "ok", "Main", "", "star", true},
		{"screen.page_3", "", "", "ok", "Library", "Page 3", "arrow-right", true},
		{"screen.page_3", "Study", `{"sub":"text:Look here","icon":"none"}`, "ok", "Study", "Look here", "", true},
		{"screen.page_3", "", `{"tap":"none"}`, "ok", "Page 3", "", "", false},
		{"screen.page_3", "Study", `{"tap":"none"}`, "ok", "Study", "", "", false},
		{"screen.page_3", "Study", `{"sub":"auto"}`, "unavailable", "Study", "Unavailable", "", false},
		{"screen.page_4", "Missing", "", "ok", "Missing", "Unavailable", "", false},
		{"screen.page_4", "", `{"sub":"none"}`, "ok", "Unavailable", "", "", false},
	} {
		l.Tiles = []Tile{{Slot: new(0), Entity: c.entity, Name: c.name, O: json.RawMessage(c.opts), State: c.state}}
		p := livePage(l, grid{columns: 2, rows: 2}, time.Now(), nil, 0, 0).Pages[0].Tiles[0]
		if p.Name != c.want || p.Value != c.sub || p.Icon != c.icon || p.Shortcut != c.tap || p.Taps != c.tap || p.Passive == c.tap {
			t.Errorf("%s %s %q: %q / %q, icon %q, taps %t, passive %t", c.entity, c.opts, c.state, p.Name, p.Value, p.Icon, p.Taps, p.Passive)
		}
	}
}

func TestTesseraNavigationAlternates(t *testing.T) {
	l := &Layout{Pages: []Page{{Title: "Hall"}, {Title: "Start"}}}
	for _, c := range []struct {
		entity, opts string
		grant        uint64
		cue, taps    bool
	}{
		{"screen.settings", `{"bk":"0","bt":"e"}`, 1, false, true},
		{"screen.settings", `{"bk":"0","bt":"e"}`, 0, false, false},
		{"screen.settings", `{"bk":"0","bh":"e"}`, 1, true, true},
		{"screen.settings", `{"tap":"detail"}`, 0, false, false},
		{"screen.settings", `{"display":"watch"}`, 0, false, true},
		{"screen.page_2", `{"bk":"0","bt":"home"}`, 1, false, true},
		{"screen.page_4", `{"bk":"0","bt":"home"}`, 1, false, true},
		{"screen.page_2", `{"tap":"none","sub":"auto"}`, 0, false, false},
		{"screen.page_2", `{"tap":"auto","sub":"none"}`, 0, true, true},
		{"screen.page_2", `{"tap":true}`, 0, false, false},
	} {
		l.Tiles = []Tile{{Slot: new(0), Entity: c.entity, Name: "My tile", O: json.RawMessage(c.opts), State: "ok"}}
		p := liveView(l, grid{columns: 2, rows: 2}, time.Now(), nil, c.grant).Pages[0].Tiles[0]
		if p.Shortcut != c.cue || p.Taps != c.taps || p.TapService != "" || (!c.cue && p.Value != "") {
			t.Errorf("%s %s grant=%d: shortcut=%t taps=%t line=%q", c.entity, c.opts, c.grant, p.Shortcut, p.Taps, p.Value)
		}
	}
}

func TestTesseraNavigationWords(t *testing.T) {
	v := View{Pages: []PageView{{Title: "Studio"}, {}}}
	for _, c := range []struct{ entity, name, lang, title, sub string }{
		{"screen.settings", "", "de", "Einstellungen", "Zum Öffnen tippen"},
		{"screen.page_1", "", "de", "Studio", "Seite 1"},
		{"screen.page_2", "Atelier", "es", "Atelier", "Página 2"},
		{"screen.page_2", "", "es", "Página 2", ""},
		{"screen.page_1", "Page 1", "en", "Page 1", ""},
	} {
		t1 := Tile{Entity: c.entity, State: "ok", Name: c.name}
		p := describe(t1, options{}, c.lang)
		p.showShortcut(t1, options{}, &v, c.lang)
		if p.Name != c.title || p.Value != c.sub {
			t.Errorf("%s: %q / %q", c.entity, p.Name, p.Value)
		}
	}
}
