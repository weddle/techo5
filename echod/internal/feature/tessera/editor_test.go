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

func TestTesseraEditorCapitalAndSigns(t *testing.T) {
	const id = "input_text.note"
	got := calls(t)
	s := inputFixture(t, false, `"entity":"input_text.note","state":"","a":{"mode":"text","min":2,"max":5},"o":{}`)
	if !OpenPanel(0, id, rev1) {
		t.Fatal("no helper panel")
	}
	editor := func() *Editor { return s.View(time.Now()).Panel.Editor }
	editKeys(id, "start")
	if !editor().Shifted {
		t.Error("empty helper did not start with capitals")
	}
	editKeys(id, "sym", "signs", "sym")
	if editor().Symbols || !editor().Shifted {
		t.Error("browsing symbols consumed shift")
	}
	editKeys(id, "key:İ", "save")
	if editor().Shifted || editor().Valid || len(got()) != 0 {
		t.Fatal("one-shot shift or minimum failed")
	}
	editKeys(id, "del")
	if !editor().Shifted {
		t.Error("erasing the last letter did not restore shift")
	}
	editKeys(id, "shift", "key:a", "sym", "key::", `key:"`, "signs", "key:=", "key:€", "key:£")
	e := editor()
	if e.Value != `a:"=€` || e.Cursor != len(e.Value) || !e.Valid || len(got()) != 0 {
		t.Fatal("wrong punctuation, character limit or early save")
	}
	editKeys(id, "save", "save")
	if c := got(); len(c) != 1 || c[0].Service != "input_text.set_value" || c[0].Data["entity_id"] != id || c[0].Data["value"] != e.Value || !c[0].Secret {
		t.Fatal("wrong helper save")
	}
}

func TestTesseraTaskKeyboardReset(t *testing.T) {
	managerPeer(t)
	got, direct := taskEvents(t), calls(t)
	s, grant := taskActions(t, taskListFixture)
	edit := func(key string) { EditTask(0, noteList, rev1, "edit:"+key, grant) }
	editor := func() *Editor { return s.View(time.Now()).Panel.Editor }
	edit("start")
	if !editor().Shifted || len(editor().TaskSuggestions()) == 0 {
		t.Error("missing initial capital or suggestions")
	}
	edit("sym")
	edit("signs")
	edit("key:°")
	edit("key:\n")
	edit("key:☃")
	if e := editor(); e.Value != "°" || e.Shifted || !e.Valid || len(got()) != 0 {
		t.Fatal("wrong signs input or implicit add")
	}
	EditTask(0, noteList, rev1, "edit:save", grant+1)
	if len(got()) != 0 {
		t.Fatal("stale grant added a task")
	}
	edit("save")
	edit("save")
	if e := editor(); !e.Shifted || e.Symbols || e.Valid || e.Value != "" || len(got()) != 1 || got()[0].Data["t"] != "°" || len(direct()) != 0 {
		t.Fatal("next task did not start fresh after one explicit add")
	}
}

func TestTesseraEditorMarkBoundaries(t *testing.T) {
	d := draft{rules: taskTitleRules()}
	d.key("edit:signs", false)
	d.key("edit:key:€", false)
	d.key("edit:sym", false)
	d.key("edit:key:€", false)
	if d.Value != "" || d.Signs {
		t.Fatal("accepted a sign outside its page")
	}
	d.key("edit:signs", false)
	for _, bad := range []string{"€£", "ñ", "☃", "\x00", "\xff", "\n"} {
		d.key("edit:key:"+bad, false)
	}
	if d.Value != "" {
		t.Fatal("accepted an unoffered mark")
	}
	d.Value = strings.Repeat("a", taskTitleBytes-len("€"))
	d.Cursor = len(d.Value)
	d.key("edit:key:€", false)
	if !d.Valid || d.Cursor != taskTitleBytes {
		t.Fatal("expected the whole mark at the task byte limit")
	}
	d.key("edit:key:£", false)
	if d.Valid {
		t.Fatal("allowed a task over its byte limit")
	}
	d.key("edit:signs", false)
	if d.Signs || !d.Symbols {
		t.Fatal("signs did not return to digits")
	}
}
