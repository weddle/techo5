package tessera

import (
	"testing"
	"time"
)

func TestTesseraBackspaceAtCursor(t *testing.T) {
	const id = "input_text.note"
	got := calls(t)
	s := inputFixture(t, false, `"entity":"input_text.note","state":"Å中çA","a":{"mode":"text","min":2},"o":{}`)
	if !OpenPanel(0, id, rev1) {
		t.Fatal("missing editor")
	}
	editKeys(id, "start", "left")
	step := HoldBackspace(0, id, rev1)
	if step == nil {
		t.Fatal("no repeat available")
	}
	for _, tc := range []struct {
		value       string
		more, valid bool
	}{
		{"Å中A", true, true}, {"ÅA", true, true}, {"A", false, false}, {"A", false, false},
	} {
		if more := step(); more != tc.more {
			t.Fatalf("repeat=%t", more)
		}
		p := s.View(time.Now()).Panel
		if p == nil || p.Editor == nil || p.Editor.Value != tc.value || p.Editor.Cursor != len(tc.value)-1 || p.Editor.Valid != tc.valid {
			t.Fatal("wrong UTF-8 cursor, validity or suffix")
		}
	}
	if HoldBackspace(0, id, rev1) != nil {
		t.Fatal("repeat at field boundary")
	}
	editKeys(id, "save")
	if len(got()) != 0 {
		t.Fatal("under-minimum field was submitted")
	}
}

func TestTesseraBackspaceExpiresWithDraft(t *testing.T) {
	const id = "text.note"
	for _, change := range []string{"cursor", "new draft", "new panel", "accent", "password", "unknown mode", "sender", "state", "page", "replacement", "save"} {
		t.Run(change, func(t *testing.T) {
			got := calls(t)
			const raw = `"entity":"text.note","state":"Café","a":{"mode":"text"},"o":{}`
			s := inputFixture(t, false, raw)
			start := func() {
				if !OpenPanel(0, id, rev1) {
					t.Fatal("text panel missing")
				}
				editKeys(id, "start")
			}
			start()
			for _, bad := range []func() bool{HoldBackspace(1, id, rev1), HoldBackspace(0, "text.other", rev1), HoldBackspace(0, id, "changed")} {
				if bad != nil {
					t.Fatal("invalid target")
				}
			}
			step := HoldBackspace(0, id, rev1)
			if step == nil || !step() {
				t.Fatal("missing first step")
			}
			want, calls := "Caf", 0
			switch change {
			case "cursor":
				editKeys(id, "left")
			case "new draft":
				editKeys(id, "cancel", "start")
				want = "Café"
			case "new panel":
				PanelNav(0, id, rev1, "panel-close")
				start()
				want = "Café"
			case "accent":
				_, choose := HoldLetter(0, id, rev1, "edit:key:a", "fr")
				if choose == nil || step() {
					t.Fatal("held backspace crossed accent picker")
				}
				choose('à')
				want = "Cafà"
			case "password":
				s.recv.Receive(packet(5, rev1, `"op":"state","i":0,"entity":"text.note","state":"masked","a":{"mode":"password"}`))
				want = ""
			case "unknown mode":
				s.recv.Receive(packet(5, rev1, `"op":"state","i":0,"entity":"text.note","state":"masked","a":{}`))
				want = ""
			case "state":
				s.recv.Receive(packet(5, rev1, `"op":"state","i":0,"entity":"text.note","state":"new","a":{"mode":"text"}`))
				want = ""
			case "sender":
				hello(t, s.recv)
				want = ""
			case "page":
				CancelPending()
				want = ""
			case "replacement":
				s = inputFixture(t, false, raw)
				start()
				want = "Café"
			case "save":
				editKeys(id, "save")
				calls = 1
				want = ""
			}
			if step() || len(got()) != calls {
				t.Fatal("late edit or accidental save")
			}
			p := s.View(time.Now()).Panel
			if want == "" {
				if p != nil && p.Editor != nil || HoldBackspace(0, id, rev1) != nil {
					t.Fatal("unavailable editor retained")
				}
			} else if p == nil || p.Editor == nil || p.Editor.Value != want {
				t.Fatal("stale callback changed draft")
			}
		})
	}
}

func TestTesseraBackspaceInTask(t *testing.T) {
	managerPeer(t)
	sent := taskEvents(t)
	s := inputFixture(t, true, demoTodo)
	const id = "todo.notes"
	if !OpenPanel(0, id, rev1) {
		t.Fatal("list unavailable")
	}
	editKeys(id, "start", "key:A")
	_, letter := HoldLetter(0, id, rev1, "edit:key:e", "fr")
	letter('é')
	step := HoldBackspace(0, id, rev1)
	if step == nil || !step() || step() || step() {
		t.Fatal("wrong stop boundary")
	}
	editKeys(id, "save")
	p := s.View(time.Now()).Panel
	if p == nil || p.Editor == nil || p.Editor.Value != "" || p.Editor.Valid || len(sent()) != 0 {
		t.Fatal("empty title dispatched")
	}
}
