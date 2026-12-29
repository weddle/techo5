package tessera

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const noteList = "todo.notes"

func taskActions(t *testing.T, fixture string) (*Screen, uint64) {
	t.Helper()
	s := inputFixture(t, true, fixture)
	if !OpenPanel(0, noteList, rev1) {
		t.Fatal("no task panel")
	}
	grant, _, _ := s.View(time.Now()).Panel.Tile.TaskAccess()
	if grant == 0 {
		t.Fatal("no grant")
	}
	return s, grant
}

func TestTesseraTaskRenameNeedsMenuAndSave(t *testing.T) {
	managerPeer(t)
	sent, direct := taskEvents(t), calls(t)
	s, g := taskActions(t, strings.Replace(demoTodo, "Call", "Shop", 1))
	menu := func(key string) { OpenTaskMenu(0, noteList, rev1, key, g) }
	edit := func(key string) { EditTask(0, noteList, rev1, "edit:"+key, g) }
	card := func() *Panel { return s.View(time.Now()).Panel }
	edit("rename:3")
	edit("key:X")
	edit("save")
	edit("remove:3")
	edit("clear")
	menu("edit:remove:3")
	menu("edit:tick:3")
	if card().Editor != nil || card().Task != nil || len(sent()) != 0 {
		t.Fatal("menu bypass")
	}
	menu("edit:untick:3")
	offer := card().Task
	if offer == nil || offer.Name != "Shop" || offer.Rename != "edit:rename:3" || strings.Contains(offer.Rename, offer.Name) {
		t.Fatal("wrong target")
	}
	edit("tick:8") // stale row tap while the sheet has focus
	if card().Task != nil || len(sent()) != 0 {
		t.Fatal("tap through the menu")
	}
	menu("edit:untick:3")
	edit("rename:3")
	e := card().Editor
	if e == nil || e.Value != "Shop" || !e.Renaming || e.Valid || e.Cursor != 4 || len(e.TaskSuggestions()) != 0 {
		t.Fatal("wrong prefilling")
	}
	edit("save")
	edit("key:X")
	edit("suggest:0")
	if len(sent()) != 0 || !card().Editor.Valid {
		t.Fatal("edited without explicit save")
	}
	if b, _ := json.Marshal(card()); strings.Contains(string(b), "ShopX") {
		t.Fatal("serialized draft")
	}
	// Reordering duplicate titles is safe. Only the original completed
	// item's manager handle may be addressed.
	s.recv.with(func(l *Layout) {
		l.Tiles[0].X = json.RawMessage(`{"todo":{"v":1,"f":31,"n":2,"d":1,"i":[[8,0,"Shop"],[22,0,"New"],[3,1,"Shop"]]}}`)
	})
	EditTask(0, noteList, rev1, "edit:save", g+1)
	if len(sent()) != 0 || card().Editor == nil {
		t.Fatal("wrong grant accepted")
	}
	edit("save")
	edit("save")
	if card().Editor != nil || card().Task != nil || len(sent()) != 1 || len(direct()) != 0 {
		t.Fatal("wrong dispatch")
	}
	data := sent()[0].Data
	if data["a"] != "rename" || data["t"] != "ShopX" || data["n"] != "3" || data["entity"] != noteList || data["i"] != "0" || data["session"] != session || data["rev"] != rev1 || data["inbox"] != managerInbox || len(data) != 8 {
		t.Fatal("wrong manager message")
	}
	if card().Tile.Face.Document.Rows[2].Cells[0][0].Text != "Shop" {
		t.Fatal("unconfirmed title replaced the list")
	}
}

func TestTesseraTaskRenameBackAndPermissions(t *testing.T) {
	managerPeer(t)
	got := taskEvents(t)
	s, g := taskActions(t, strings.Replace(demoTodo, `"f":31`, `"f":16`, 1))
	card := func() *Panel { return s.View(time.Now()).Panel }
	if card().CanEdit || card().CanTick {
		t.Fatal("rename enabled unrelated permissions")
	}
	doc := card().Tile.Face.Document
	id := doc.TaskRow(doc.Rows[0])
	EditTask(0, noteList, rev1, id, g)
	OpenTaskMenu(0, noteList, rev1, id, g+1)
	if card().Editor != nil || card().Task != nil || len(got()) != 0 {
		t.Fatal("misrouted hit")
	}
	for _, tc := range []string{"close", "cancel", "editor", "editor-back", "valid"} {
		OpenTaskMenu(0, noteList, rev1, id, g)
		if card().Task == nil {
			t.Fatal("missing rename-only offer")
		}
		switch tc {
		case "close":
			PanelNav(0, noteList, rev1, "panel-close")
		case "cancel":
			editKeys(noteList, "cancel")
		case "editor":
			editKeys(noteList, "rename:8", "key:Y", "cancel", "save")
		case "editor-back":
			editKeys(noteList, "rename:8", "key:Y")
			PanelNav(0, noteList, rev1, "panel-close")
		case "valid":
			editKeys(noteList, "rename:8", "key:!", "save")
		}
		if p := card(); p == nil || p.Task != nil || p.Editor != nil {
			t.Fatal("nested back did not return to list")
		}
	}
	if len(got()) != 1 || got()[0].Data["t"] != "Shop!" || got()[0].Data["a"] != "rename" {
		t.Fatal("wrong restricted action")
	}
}

func TestTesseraTaskRenameRejectsStaleSelection(t *testing.T) {
	for _, tc := range []string{"closed", "gesture", "disabled", "old peer", "hello", "layout", "aged", "waiting", "lost permission", "changed title", "new item", "completed", "invalid", "draw"} {
		t.Run(tc, func(t *testing.T) {
			leave := managerPeer(t)
			sent, direct := taskEvents(t), calls(t)
			s, g := taskActions(t, demoTodo)
			OpenTaskMenu(0, noteList, rev1, "edit:tick:8", g)
			editKeys(noteList, "rename:8", "key:X")
			if p := s.View(time.Now()).Panel; p == nil || p.Editor == nil || !p.Editor.Valid {
				t.Fatal("rename not ready")
			}
			switch tc {
			case "closed":
				PanelNav(0, noteList, rev1, "panel-close")
			case "gesture":
				CancelPending()
			case "disabled":
				s.recv.managerEnabled(false)
			case "old peer":
				leave()
				managerPeer(t)
			case "hello":
				hello(t, s.recv)
			case "layout":
				s.recv.with(func(l *Layout) { l.Rev = "unrelated" })
			case "aged":
				s.recv.with(func(l *Layout) { s.recv.manager.seen = time.Now().Add(-2 * managerGrace) })
			default:
				extra := map[string]string{
					"waiting":         `{"todo":{"v":1,"w":1}}`,
					"lost permission": `{"todo":{"v":1,"f":15,"i":[[8,0,"Shop"]]}}`,
					"changed title":   `{"todo":{"v":1,"f":31,"i":[[8,0,"Different"]]}}`,
					"new item":        `{"todo":{"v":1,"f":31,"i":[[48,0,"Shop"]]}}`,
					"completed":       `{"todo":{"v":1,"f":31,"i":[[8,1,"Shop"]]}}`,
					"invalid":         `{"todo":{"v":1,"f":31,"i":[[8,0,"Shop"],[8,0,"Shop"]]}}`,
					"draw":            `{"todo":{"v":1,"f":31,"i":[]}}`,
				}
				s.recv.with(func(l *Layout) { l.Tiles[0].X = json.RawMessage(extra[tc]) })
				if tc == "draw" {
					s.View(time.Now())
				}
			}
			EditTask(0, noteList, rev1, "edit:save", g)
			if len(sent()) != 0 || len(direct()) != 0 {
				t.Fatal("stale write")
			}
			if p := s.View(time.Now()).Panel; p != nil && (p.Task != nil || p.Editor != nil) {
				t.Fatal("stale title retained")
			}
		})
	}
}

func TestTesseraTaskRenameRejectsUnsafeTitles(t *testing.T) {
	managerPeer(t)
	for _, tc := range []string{"pending", "no permission", "ellipsis", "long", "template", "control", "whitespace", "byte limit", "new template", "unchanged", "same again", "blank", "spaces"} {
		t.Run(tc, func(t *testing.T) {
			got := taskEvents(t)
			fixture := demoTodo
			if tc == "no permission" {
				fixture = strings.Replace(fixture, `"f":31`, `"f":15`, 1)
			}
			if text := map[string]string{"ellipsis": "Shop…", "long": strings.Repeat("ü", 33), "template": "{{example}}", "control": `Not\nOne`, "whitespace": "two  spaces"}[tc]; text != "" {
				fixture = strings.Replace(fixture, "Shop", text, 1)
			}
			s, g := taskActions(t, fixture)
			before := 0
			if tc == "pending" {
				editKeys(noteList, "tick:8")
				before = 1
			}
			OpenTaskMenu(0, noteList, rev1, "edit:tick:8", g)
			switch tc {
			case "byte limit", "new template", "unchanged", "same again", "blank", "spaces":
				editKeys(noteList, "rename:8")
				if tc == "byte limit" {
					for range 60 {
						_, choose := HoldLetter(0, noteList, rev1, "edit:key:e", "fr")
						choose('é')
					}
				}
				switch tc {
				case "new template":
					editKeys(noteList, "key:{", "key:{")
				case "same again":
					editKeys(noteList, "del", "key:p")
				case "blank", "spaces":
					editKeys(noteList, "del", "del", "del", "del")
					if tc == "spaces" {
						editKeys(noteList, "key: ", "key: ")
					}
				}
				editKeys(noteList, "save")
				if p := s.View(time.Now()).Panel; p.Editor == nil || p.Editor.Valid {
					t.Fatal("invalid save accepted")
				}
			default:
				if s.View(time.Now()).Panel.Task != nil {
					t.Fatal("unsafe row action")
				}
			}
			if len(got()) != before {
				t.Fatal("unexpected rename")
			}
		})
	}
}
