package tessera

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestTesseraAccentChoices(t *testing.T) {
	for _, tt := range []struct{ letter, lang, prefix string }{
		{"a", "en", "áàâäãåæ"}, {"a", "de", "ä"}, {"n", "es", "ñ"}, {"z", "pl", "źż"}, {"İ", "tr", "I"}, {"i", "tr", "ı"}, {"g", "tr", "ğ"}, {"t", "ro", "ț"}, {"S", "fr", "ŚŠ"},
	} {
		if got := accentLetters(tt.letter, tt.lang); !strings.HasPrefix(got, tt.prefix) {
			t.Errorf("%s %s %q", tt.lang, tt.letter, got)
		}
	}
	for _, key := range []string{"", "á", "ab", "#", "\n", "$"} {
		if accentLetters(key, "en") != "" {
			t.Errorf("accepted %q", key)
		}
	}
}

func TestTesseraAccentRequiresCurrentDraftAndSave(t *testing.T) {
	const id = "input_text.note"
	got := calls(t)
	s := inputFixture(t, false, `"entity":"input_text.note","state":"Åb","a":{"mode":"text","max":3},"o":{}`)
	if !OpenPanel(0, id, rev1) {
		t.Fatal("panel")
	}
	hold := func(key string) func(rune) {
		t.Helper()
		_, put := HoldLetter(0, id, rev1, "edit:key:"+key, "en")
		if put == nil {
			t.Fatalf("no choices for %q", key)
		}
		return put
	}
	editKeys(id, "start")
	stale := hold("a")
	editKeys(id, "cancel", "start")
	stale('á')
	editKeys(id, "left")
	put := hold("e")
	put('ß') // not on this strip
	put('é')
	put('è')       // a release must not repeat
	hold("s")('ß') // beyond the helper's character count
	p := s.View(time.Now()).Panel.Editor
	if p.Value != "Åéb" || p.Cursor != len("Åé") || !p.Valid || len(got()) != 0 {
		t.Fatal("accent did not stay local at a rune boundary")
	}
	editKeys(id, "del", "shift")
	if _, insert := HoldLetter(0, id, rev1, "edit:key:e", "en"); insert != nil {
		t.Fatal("stale shift")
	}
	hold("E")('É')
	editKeys(id, "save")
	if c := got(); len(c) != 1 || !c[0].Secret || c[0].Data["value"] != "ÅÉb" {
		t.Fatal("invalid save")
	}
}

func TestTesseraAccentCanceledByNewState(t *testing.T) {
	const id = "text.note"
	got := calls(t)
	s := inputFixture(t, false, `"entity":"text.note","state":"Old","a":{"mode":"text"},"o":{}`)
	if !OpenPanel(0, id, rev1) {
		t.Fatal("panel")
	}
	editKeys(id, "start")
	_, put := HoldLetter(0, id, rev1, "edit:key:a", "en")
	if put == nil {
		t.Fatal("hold unavailable")
	}
	s.recv.with(func(l *Layout) { l.Tiles[0].State = "Updated" })
	put('ä')
	editKeys(id, "save")
	if s.View(time.Now()).Panel.Editor != nil || len(got()) != 0 {
		t.Fatal("stale edit survived")
	}
}

func TestTesseraAccentTodoByteLimit(t *testing.T) {
	d := draft{rules: textRules{todo: true, min: 1, max: 120}}
	for i := 0; i < 61; i++ {
		d.key("edit:key:ñ", true)
	}
	if len(d.Value) != 122 || d.Cursor != 122 || !utf8.ValidString(d.Value) || d.Valid {
		t.Fatal("to-do limit must count bytes without splitting UTF-8")
	}
	d.key("edit:del", false)
	if !d.Valid || d.Cursor != 120 {
		t.Fatal("deleting a letter did not restore the valid byte count")
	}
	d.key("edit:del", false)
	d.key("edit:key:ñ", false)
	d.key("edit:key:ab", true)
	if len(d.Value) != 118 {
		t.Fatal("accepted a multi-character or unoffered key")
	}
}
