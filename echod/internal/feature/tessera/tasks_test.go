package tessera

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

const taskListFixture = `"entity":"todo.notes","state":"3","o":{"size":"square"},"x":{"todo":{"v":1,"f":31,"n":3,"d":1,"i":[[7,2,"First",-1],[4,0,"Second",0],[9,0,"Third",1],[5,1,"Previous"]],"s":["Café","Tulips","Tiny","{{ unsafe }}","Cut…"]}}`

func TestTesseraTaskFeedbackTracksAcknowledgedHandles(t *testing.T) {
	managerPeer(t)
	events := taskEvents(t)
	s := inputFixture(t, true, taskListFixture)
	const id = "todo.notes"
	if !OpenPanel(0, id, rev1) {
		t.Fatal("missing tasks")
	}
	editKeys(id, "tick:7", "tick:7", "tick:4")
	now := time.Now()
	pending := s.View(now).Panel.Tile.Face.Document
	if len(events()) != 2 || pending.OpenTasks != 1 || !pending.Rows[0].Checking || pending.Rows[0].Kind != "done" || pending.Rows[0].DoneSection || pending.Rows[0].TaskKey() != "" {
		t.Fatal("missing inline feedback or duplicate dispatch")
	}
	// HA reports the second edit first and moves it to the end.
	s.recv.with(func(l *Layout) {
		l.Tiles[0].State = "2"
		l.Tiles[0].X = json.RawMessage(`{"todo":{"v":1,"f":31,"n":2,"d":2,"i":[[7,2,"First",-1],[9,0,"Third",1],[5,1,"Previous"],[4,1,"Second"]]}}`)
	})
	rows := s.View(now.Add(time.Second)).Panel.Tile.Face.Document.Rows
	if rows[0].item != 7 || rows[1].item != 4 || rows[1].Checking || rows[1].DoneSection || rows[1].TaskKey() != "edit:untick:4" || !rows[0].Checking {
		t.Fatal("ack reordered the item under a finger or checked a different task")
	}
	rows = s.View(now.Add(taskStill)).Pages[0].Tiles[0].Face.Document.Rows
	if rows[0].item != 9 || rows[1].item != 7 || !rows[1].DoneSection || !rows[1].Checking {
		t.Fatal("batch remained pinned")
	}
	restored := s.View(now.Add(taskTimeout)).Panel.Tile.Face.Document
	if restored.OpenTasks != 2 || restored.Rows[0].Kind != "late" || restored.Rows[0].Checking || restored.Rows[0].TaskKey() != "edit:tick:7" || len(events()) != 2 {
		t.Fatal("unacknowledged task did not revert cleanly")
	}
}

func TestTesseraTaskFeedbackDropsOnStaleList(t *testing.T) {
	managerPeer(t)
	for _, tc := range []string{"rev", "lost", "denied", "new-item", "cancel"} {
		t.Run(tc, func(t *testing.T) {
			s := inputFixture(t, true, taskListFixture)
			p := s.View(time.Now()).Pages[0].Tiles[0]
			g, _, _ := p.TaskAccess()
			Task(0, p.Entity, rev1, "edit:tick:7", g)
			switch tc {
			case "lost":
				s.recv.managerEnabled(false)
			case "rev":
				s.recv.with(func(l *Layout) { l.Rev = "new" })
			case "cancel":
				CancelPending()
			case "denied":
				s.recv.with(func(l *Layout) { l.Tiles[0].X = json.RawMessage(`{"todo":{"v":1,"f":0,"i":[[7,0,"First"]]}}`) })
			case "new-item":
				s.recv.with(func(l *Layout) { l.Tiles[0].X = json.RawMessage(`{"todo":{"v":1,"f":31,"i":[[10,0,"Replacement"]]}}`) })
			}
			q := s.View(time.Now()).Pages[0].Tiles[0]
			if q.Face != nil && q.Face.Document != nil {
				for _, r := range q.Face.Document.Rows {
					if r.Checking {
						t.Fatal("stale check was carried into new list")
					}
				}
			}
		})
	}
}

func TestTesseraTaskSuggestionsArePrivateAndNeedAnExplicitAdd(t *testing.T) {
	managerPeer(t)
	got := taskEvents(t)
	s := inputFixture(t, true, taskListFixture)
	const id = "todo.notes"
	if !OpenPanel(0, id, rev1) {
		t.Fatal("missing tasks")
	}
	editKeys(id, "start", "key:t")
	e := s.View(time.Now()).Panel.Editor
	if e == nil {
		t.Fatal("missing editor")
	}
	choices := e.TaskSuggestions()
	if len(choices) != 2 || choices[0].Value != "edit:suggest:1" || choices[0].Label != "Tulips" || choices[1].Label != "Tiny" {
		t.Fatal("suggestions ignored prefix or order")
	}
	editKeys(id, "suggest:0", "suggest:-1", "suggest:999", "suggest:3")
	if s.View(time.Now()).Panel.Editor.Value != "t" {
		t.Fatal("unoffered suggestion applied")
	}
	editKeys(id, "del", "suggest:0")
	e = s.View(time.Now()).Panel.Editor
	if !e.Valid || e.Value != "Café" || e.Cursor != len(e.Value) || len(got()) != 0 {
		t.Fatal("suggestion changed the list without approval")
	}
	if b, _ := json.Marshal(s.View(time.Now()).Panel); strings.Contains(string(b), "Café") || strings.Contains(string(b), "Tulips") {
		t.Fatal("suggestions appeared in serialized panel")
	}
	editKeys(id, "save", "save")
	if c := got(); len(c) != 1 || c[0].Data["a"] != "add" || c[0].Data["t"] != "Café" {
		t.Fatal("bad suggestion add")
	}
	editKeys(id, "start", "suggest:1")
	s.recv.with(func(l *Layout) {
		l.Tiles[0].X = json.RawMessage(`{"todo":{"v":1,"f":31,"i":[[7,0,"First"]],"s":["Changed"]}}`)
	})
	editKeys(id, "save")
	if len(got()) != 1 || s.View(time.Now()).Panel.Editor != nil {
		t.Fatal("stale suggestion survived")
	}
}

func TestTesseraTaskListCountsRespectHiddenCompletedAndLimits(t *testing.T) {
	for _, tc := range []struct{ n, done, rows, more int }{{55, 44, 40, 15}, {3, 17, 3, 0}, {0, 5, 0, 0}, {60, 0, 42, 20}} {
		var rows []string
		for i := 0; i < tc.rows; i++ {
			rows = append(rows, fmt.Sprintf(`[%d,0,"Item"]`, i+1))
		}
		raw := fmt.Sprintf(`{"todo":{"v":1,"f":31,"n":%d,"d":%d,"i":[%s]}}`, tc.n, tc.done, strings.Join(rows, ","))
		d := todoDocument([]byte(raw))
		if d.MoreTasks != tc.more || len(d.Rows) > 40 || d.OpenTasks != tc.n || (tc.rows > 40 && d.todoInput().tick) {
			t.Fatal("wrong task count or permission")
		}
	}
	if !todoDocument([]byte(`{"todo":{"v":1,"e":"synthetic error"}}`)).Failed {
		t.Error("error became an empty list")
	}
}
