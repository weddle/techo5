package tessera

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

const demoTodo = `"entity":"todo.notes","state":"1","a":{},"o":{"size":"square"},"x":{"todo":{"v":1,"f":31,"n":1,"d":1,"i":[[8,0,"Shop"],[3,1,"Call"]]}}`

func taskEvents(t *testing.T) func() []component.Event {
	t.Helper()
	var events []component.Event
	stop := component.Fire.Listen(func(e component.Event) {
		if e.Name == "esphome.screen_todo" {
			events = append(events, e)
		}
	})
	t.Cleanup(stop)
	return func() []component.Event { return events }
}

func TestTesseraTodoItemsAreManagerHandles(t *testing.T) {
	managerPeer(t)
	got := taskEvents(t)
	direct := calls(t)
	s := inputFixture(t, true, demoTodo)
	p := s.View(time.Now()).Pages[0].Tiles[0]
	grant, add, tick := p.TaskAccess()
	if grant == 0 || !add || !tick || p.Face.Document.Rows[0].TaskKey() != "edit:tick:8" || p.Face.Document.Rows[1].TaskKey() != "edit:untick:3" {
		t.Fatal("bad item permissions")
	}
	editKeys("todo.notes", "tick:8")
	Task(0, p.Entity, rev1, "edit:tick:8", grant+1)
	Task(0, p.Entity, rev1, "edit:tick:3", grant)
	if len(got()) != 0 {
		t.Fatal("ineligible check")
	}
	Task(0, p.Entity, rev1, "edit:tick:8", grant)
	Task(0, p.Entity, rev1, "edit:start", grant)
	if !PanelOpen() || s.View(time.Now()).Panel.Editor == nil {
		t.Fatal("add shortcut")
	}
	editKeys(p.Entity, "tick:8", "key:X", "key:y", "key:\n", "save", "save", "cancel", "untick:3", "tick:3", "remove:3", "clear", "rename:8")
	if len(direct()) != 0 || len(got()) != 3 {
		t.Fatal("unexpected action count")
	}
	for i, want := range []struct{ action, n, text string }{{"tick", "8", ""}, {"add", "", "Xy"}, {"untick", "3", ""}} {
		d := got()[i].Data
		if d["i"] != "0" || d["entity"] != p.Entity || d["a"] != want.action || d["n"] != want.n || d["t"] != want.text || d["inbox"] != managerInbox || d["session"] != session || d["rev"] != rev1 {
			t.Errorf("wrong event fields %d", i)
		}
	}
	s.recv.with(func(l *Layout) {
		l.Tiles[0].X = json.RawMessage(`{"todo":{"v":1,"f":31,"i":[[8,1,"Shop"],[4,1,"Other"]]}}`)
	})
	editKeys(p.Entity, "tick:8", "untick:3")
	if len(got()) != 3 {
		t.Error("stale task position or completion state")
	}
	editKeys(p.Entity, "start", "key:X")
	s.recv.managerEnabled(false)
	editKeys(p.Entity, "save", "tick:8", "untick:8")
	if len(got()) != 3 || s.View(time.Now()).Panel != nil {
		t.Error("stale grant")
	}
}

func TestTesseraTodoRejectsUnsafeInput(t *testing.T) {
	managerPeer(t)
	for _, tc := range []struct{ name, from, to string }{
		{"optout", "", ""}, {"view-only", `"size":"square"`, `"tap":"none"`}, {"flags", `"f":31`, `"f":0`}, {"duplicate", `[3,1`, `[8,1`}, {"bad-id", `[3,1`, `[-1,1`}, {"waiting", `"v":1`, `"v":1,"w":1`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := taskEvents(t)
			s := inputFixture(t, tc.name != "optout", strings.Replace(demoTodo, tc.from, tc.to, 1))
			p := s.View(time.Now()).Pages[0].Tiles[0]
			if _, a, b := p.TaskAccess(); a || b {
				t.Fatal("unexpected shortcuts")
			}
			OpenPanel(0, p.Entity, rev1)
			editKeys(p.Entity, "tick:8", "start", "key:a", "save")
			if len(got()) != 0 {
				t.Error("action on read-only list")
			}
		})
	}
	got := taskEvents(t)
	inputFixture(t, true, demoTodo)
	if !OpenPanel(0, "todo.notes", rev1) {
		t.Fatal("missing panel")
	}
	editKeys("todo.notes", "start", "key: ", "save", "key:{", "key:{", "save", "cancel", "start")
	if len(got()) != 0 {
		t.Error("submitted blank or template")
	}
	for i := 0; i < 121; i++ {
		editKeys("todo.notes", "key:a")
	}
	editKeys("todo.notes", "save")
	if len(got()) != 1 || len(got()[0].Data["t"]) != 120 {
		t.Error("wrong task length")
	}
}

func TestTesseraTaskTileShortcutsRespectSuppression(t *testing.T) {
	managerPeer(t)
	for _, tc := range []struct {
		name, options, icon string
		editable            bool
	}{
		{"single", `"size":"single"`, "format-list-checks", true},
		{"icon", `"size":"wide","icon":"home"`, "home", true},
		{"no shortcuts", `"size":"single","inline":"none","icon":"none"`, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sent := taskEvents(t)
			s := inputFixture(t, true, strings.Replace(demoTodo, `"size":"square"`, tc.options, 1))
			p := s.View(time.Now()).Pages[0].Tiles[0]
			grant, add, tick := p.TaskAccess()
			if grant == 0 || !add || !tick {
				t.Fatal("lost permission in focused card")
			}
			if p.Icon != tc.icon {
				t.Errorf("got badge %q, want %q", p.Icon, tc.icon)
			}
			Task(0, p.Entity, rev1, p.Face.Document.Rows[0].TaskKey(), grant)
			Task(0, p.Entity, rev1, "edit:start", grant)
			if (len(sent()) == 1) != tc.editable || PanelOpen() != tc.editable {
				t.Fatal("wrong inline task permissions")
			}
		})
	}
}
