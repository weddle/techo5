package tessera

import (
	"testing"
	"time"
)

func openHelperDraft(t *testing.T, entity string) *Screen {
	t.Helper()
	s := inputFixture(t, false, `"entity":"`+entity+`","state":"sample","a":{"mode":"text"},"o":{}`)
	if !OpenPanel(0, entity, rev1) {
		t.Fatal("missing helper")
	}
	editKeys(entity, "start", "key:x")
	if p := s.View(time.Now()).Panel; p == nil || p.Editor == nil || !p.Editor.Valid {
		t.Fatal("missing valid draft")
	}
	return s
}

func TestPlainDraftSourceLoss(t *testing.T) {
	for _, entity := range []string{"text.note", "input_text.note"} {
		for _, change := range []string{"view", "save", "hold", "overlap", "other-remains"} {
			t.Run(entity+"/"+change, func(t *testing.T) {
				leave := managerPeer(t)
				direct := calls(t)
				s := openHelperDraft(t, entity)
				erase := HoldBackspace(0, entity, rev1)
				if erase == nil {
					t.Fatal("missing hold")
				}
				if change == "overlap" {
					other := overlapPeer(t)
					if p := s.View(time.Now()).Panel; p == nil || p.Editor == nil {
						t.Fatal("an unrelated peer erased the draft")
					}
					other()
					editKeys(entity, "save")
					if len(direct()) != 1 || direct()[0].Data["value"] != "samplex" {
						t.Fatal("current source lost its edit")
					}
					return
				}
				if change == "other-remains" {
					overlapPeer(t)
					leave()
				} else {
					leave()
					managerPeer(t) // Same address, before hello or ping.
				}
				switch change {
				case "view":
					if p := s.View(time.Now()).Panel; p != nil && (p.Editor != nil || p.CanEdit) {
						t.Error("stale input still visible")
					}
				case "save", "other-remains":
					editKeys(entity, "save")
				case "hold":
					if erase() {
						t.Error("held key crossed a lost source")
					}
				}
				editKeys(entity, "start", "key:y", "save")
				if len(direct()) != 0 {
					t.Errorf("emitted %d service calls after loss", len(direct()))
				}
				if s.panel != nil && s.panel.draft != nil {
					t.Fatal("lost source retained a draft")
				}
			})
		}
	}
}

func TestTaskDraftSourceLoss(t *testing.T) {
	for _, mode := range []string{"add", "rename"} {
		t.Run(mode, func(t *testing.T) {
			leave := managerPeer(t)
			events, direct := taskEvents(t), calls(t)
			s, g := taskActions(t, demoTodo)
			if mode == "rename" {
				OpenTaskMenu(0, noteList, rev1, "edit:tick:8", g)
				EditTask(0, noteList, rev1, "edit:rename:8", g)
			} else {
				EditTask(0, noteList, rev1, "edit:start", g)
			}
			EditTask(0, noteList, rev1, "edit:key:x", g)
			if p := s.View(time.Now()).Panel; p == nil || p.Editor == nil || !p.Editor.Valid {
				t.Fatal("missing valid task")
			}
			leave()
			managerPeer(t)
			EditTask(0, noteList, rev1, "edit:save", g)
			if len(events()) != 0 || len(direct()) != 0 {
				t.Fatal("stale task action")
			}
			if s.panel != nil && (s.panel.draft != nil || s.panel.task != nil) {
				t.Fatal("stale task text retained")
			}
			if p := s.View(time.Now()).Panel; p != nil && (p.Editor != nil || p.Task != nil || p.CanEdit) {
				t.Fatal("stale task input still visible")
			}
		})
	}
}

// A complete replacement can arrive before the next key or frame, even
// with identical entity, sender session, layout revision and field value.
func TestPlainDraftDoesNotFollowReplacement(t *testing.T) {
	for _, first := range []string{"view", "save"} {
		t.Run(first, func(t *testing.T) {
			const entity = "input_text.note"
			leave := managerPeer(t)
			direct := calls(t)
			s := openHelperDraft(t, entity)
			leave()
			managerPeer(t)
			for i, body := range []string{
				`"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":1,"home":0,"keepalive":120`,
				`"op":"page","p":0,"title":"Home"`,
				`"op":"tile","i":0,"slot":5,"entity":"input_text.note","state":"sample","a":{"mode":"text"},"o":{}`,
				`"op":"commit"`,
			} {
				a := s.recv.Receive(packet(i+5, rev1, body))
				if i < 3 && a.Status != StatusLoading || i == 3 && a.Status != StatusSynced {
					t.Fatalf("replacement packet %d: %s", i, a.Status)
				}
			}
			if first == "view" {
				if p := s.View(time.Now()).Panel; p == nil || !p.CanEdit || p.Editor != nil {
					t.Error("replacement inherited the draft or lost edit access")
				}
			}
			editKeys(entity, "save")
			if len(direct()) != 0 {
				t.Error("save crossed a replacement")
			}
			editKeys(entity, "start", "key:y", "save")
			if len(direct()) != 1 || direct()[0].Data["value"] != "sampley" {
				t.Error("fresh edit did not reach current source exactly once")
			}
		})
	}
}

func TestPlainDraftClearTransport(t *testing.T) {
	const entity = "text.note"
	direct := calls(t)
	s := openHelperDraft(t, entity)
	up := true
	s.recv.connected = func() bool { return up }
	if a := s.recv.Receive(packet(5, rev1, `"op":"begin","pages":1,"tiles":1,"home":0,"keepalive":120`)); a.Status != StatusSynced {
		t.Fatal("failed to bind clear transport")
	}
	editKeys(entity, "cancel", "start", "key:x")
	if p := s.View(time.Now().Add(6 * time.Minute)).Panel; p == nil || p.Editor == nil {
		t.Error("missed heartbeat alone cleared the draft")
	}
	up = false
	if p := s.View(time.Now()).Panel; p != nil && (p.Editor != nil || p.CanEdit) {
		t.Error("editing after confirmed disconnect")
	}
	up = true
	editKeys(entity, "save", "start", "key:y", "save")
	if len(direct()) != 0 {
		t.Error("transport alone revived stale input")
	}
}
