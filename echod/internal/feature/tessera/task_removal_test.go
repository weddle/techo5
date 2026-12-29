package tessera

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

var deletableTodo = strings.Replace(demoTodo, `"a":{}`, `"a":{"supported_features":7}`, 1)

func TestTesseraTaskRemovalNeedsFreshConfirmation(t *testing.T) {
	for _, action := range []string{"remove", "clear"} {
		t.Run(action, func(t *testing.T) {
			managerPeer(t)
			events, direct := taskEvents(t), calls(t)
			s, g := taskActions(t, strings.Replace(deletableTodo, `"d":1`, `"d":23`, 1))
			card := func() *Panel { return s.View(time.Now()).Panel }
			edit := func(key string) { EditTask(0, noteList, rev1, key, g) }
			ask := func() string {
				t.Helper()
				if action == "clear" {
					key := card().Tile.Face.Document.ClearTaskKey()
					if key == "" {
						t.Fatal("no clear control")
					}
					edit(key)
				} else {
					OpenTaskMenu(0, noteList, rev1, "edit:untick:3", g)
					row := card().Task
					if row == nil || row.Name != "Call" || row.Remove == "" || row.Rename == "" || row.Confirm != "" {
						t.Fatal("wrong row menu")
					}
					edit(row.Remove)
				}
				q := card().Task
				if q == nil || q.Confirm == "" || action == "remove" && q.Name != "Call" || action == "clear" && (q.Completed != 23 || q.Name != noteList) {
					t.Fatal("missing confirmation scope")
				}
				if b, _ := json.Marshal(card()); strings.Contains(string(b), q.Confirm) || strings.Contains(q.Confirm, q.Name) {
					t.Fatal("serialized key or private title in control")
				}
				return q.Confirm
			}
			edit("edit:remove:3")
			edit("edit:clear")
			old := ask()
			edit("edit:cancel")
			edit(old)
			next := ask()
			if old == next {
				t.Fatal("reused expired key")
			}
			edit(old)
			PanelNav(0, noteList, rev1, "panel-close")
			if !PanelOpen() {
				OpenPanel(0, noteList, rev1)
			}
			key := ask()
			Task(0, noteList, rev1, key, g)
			EditTask(0, noteList, rev1, key, g+1)
			if len(events()) != 0 || card().Task == nil {
				t.Fatal("confirmation bypass")
			}
			edit(key)
			edit(key)
			if len(events()) != 1 || len(direct()) != 0 || card().Task != nil || len(card().Tile.Face.Document.Rows) != 2 {
				t.Fatal("wrong effect or optimistic deletion")
			}
			got := events()[0].Data
			n, size := "", 6
			if action == "remove" {
				n, size = "3", 7
			}
			if got["a"] != action || got["n"] != n || got["i"] != "0" || got["entity"] != noteList || got["session"] != session || got["rev"] != rev1 || got["inbox"] != managerInbox || len(got) != size {
				t.Fatal("wrong manager fields")
			}
		})
	}
}

func TestTesseraTaskRemovalPermissions(t *testing.T) {
	managerPeer(t)
	for _, tc := range []struct {
		name, from, to        string
		remove, clear, rename bool
	}{
		{"delete", `"f":31`, `"f":12`, true, true, false},
		{"no clear", `"f":31`, `"f":4`, true, false, false},
		{"update", `"f":31`, `"f":18`, false, false, true},
		{"create", `"f":31`, `"f":1`, false, false, false},
		{"readonly", `"f":31`, `"f":0`, false, false, false},
		{"missing total", `"d":1,`, "", false, false, true},
		{"invalid total", `"d":1`, `"d":-1`, false, false, true},
		{"too many", `"d":1`, `"d":1000001`, false, false, true},
		{"mismatch", `"d":1`, `"d":0`, false, false, true},
		{"hidden", `,[3,1,"Call"]`, "", true, false, true},
		{"clipped", "Shop", "Shop…", false, true, false},
		{"ambiguous", "Call", "Shop", false, true, true},
		{"duplicate handle", "[3,1", "[8,1", false, false, false},
		{"missing backend", `"a":{"supported_features":7}`, `"a":{}`, false, false, true},
		{"no backend delete", `"a":{"supported_features":7}`, `"a":{"supported_features":5}`, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := taskEvents(t)
			s, g := taskActions(t, strings.Replace(deletableTodo, tc.from, tc.to, 1))
			doc := s.View(time.Now()).Panel.Tile.Face.Document
			if (doc.ClearTaskKey() != "") != tc.clear {
				t.Fatal("wrong clear permission")
			}
			OpenTaskMenu(0, noteList, rev1, doc.TaskRow(doc.Rows[0]), g)
			row := s.View(time.Now()).Panel.Task
			if (row != nil && row.Remove != "") != tc.remove || (row != nil && row.Rename != "") != tc.rename || (row != nil) != (tc.remove || tc.rename) {
				t.Fatal("wrong row actions")
			}
			EditTask(0, noteList, rev1, "edit:remove:8", g)
			EditTask(0, noteList, rev1, "edit:clear:1", g)
			EditTask(0, noteList, rev1, "edit:save", g)
			if len(events()) != 0 {
				t.Fatal("unconfirmed action")
			}
		})
	}
}

func TestTesseraTaskRemovalExpiresWithItsSource(t *testing.T) {
	for _, action := range []string{"remove", "clear"} {
		for _, change := range []string{"cancel", "back", "dismiss", "disabled", "peer", "aged", "feed", "hello", "title", "permission", "same count", "count", "done", "waiting", "partial", "replaced twice", "unscoped"} {
			t.Run(action+"/"+change, func(t *testing.T) {
				leave := managerPeer(t)
				events, direct := taskEvents(t), calls(t)
				s, g := taskActions(t, deletableTodo)
				panel := func() *Panel { return s.View(time.Now()).Panel }
				edit := func(key string) { EditTask(0, noteList, rev1, key, g) }
				if action == "clear" {
					edit(panel().Tile.Face.Document.ClearTaskKey())
				} else {
					OpenTaskMenu(0, noteList, rev1, "edit:tick:8", g)
					edit(panel().Task.Remove)
				}
				offer := panel().Task
				if offer == nil || offer.Confirm == "" {
					t.Fatal("not armed")
				}
				switch change {
				case "cancel":
					edit("edit:cancel")
				case "back":
					PanelNav(0, noteList, rev1, "panel-close")
				case "dismiss":
					CancelPending()
				case "disabled":
					s.recv.managerEnabled(false)
				case "peer":
					leave()
					managerPeer(t)
				case "aged":
					s.recv.with(func(*Layout) { s.recv.manager.seen = time.Now().Add(-2 * managerGrace) })
				case "feed":
					s.recv.with(func(*Layout) { s.recv.feed.until = time.Now().Add(-time.Second) })
				case "hello":
					hello(t, s.recv)
				case "unscoped":
					Edit(0, noteList, rev1, offer.Confirm)
				default:
					const report = `"op":"state","i":0,"entity":"todo.notes","state":"1","a":{"supported_features":7},"x":{"todo":{"v":1,"f":31,"n":1,"d":1,"i":[[8,0,"Shop"],[3,1,"Call"]]}}`
					pair := map[string][2]string{
						"title": {"Shop", "Store"}, "permission": {`"f":31`, `"f":0`}, "same count": {"[3,1", "[9,1"}, "count": {`"d":1`, `"d":2`},
						"done": {"[8,0", "[8,1"}, "waiting": {`"v":1`, `"v":1,"w":1`}, "partial": {`"a":{"supported_features":7},`, ""}, "replaced twice": {"Shop", "Store"},
					}[change]
					if a := s.recv.Receive(packet(5, rev1, strings.Replace(report, pair[0], pair[1], 1))); a.Status != StatusSynced {
						t.Fatal("state rejected")
					}
					if change == "replaced twice" {
						s.recv.Receive(packet(6, rev1, report))
					}
				}
				if change != "unscoped" {
					edit(offer.Confirm)
				}
				if len(events()) != 0 || len(direct()) != 0 {
					t.Fatal("stale or unscoped removal")
				}
				if p := panel(); change != "unscoped" && p != nil && p.Task != nil {
					t.Fatal("stale task retained")
				}
			})
		}
	}
}

func TestTesseraTaskRemovalOnlyFromCurrentReports(t *testing.T) {
	managerPeer(t)
	for _, test := range []string{"feed", "waiting check", "view only", "watch", "unavailable", "unknown", "opt out"} {
		t.Run(test, func(t *testing.T) {
			sent := taskEvents(t)
			fixture := deletableTodo
			switch test {
			case "view only":
				fixture = strings.Replace(fixture, `"size":"square"`, `"tap":"none"`, 1)
			case "watch":
				fixture = strings.Replace(fixture, `"size":"square"`, `"display":"watch"`, 1)
			case "unavailable", "unknown":
				fixture = strings.Replace(fixture, `"state":"1"`, `"state":"`+test+`"`, 1)
			}
			s := inputFixture(t, test != "opt out", fixture)
			tile := s.View(time.Now()).Pages[0].Tiles[0]
			g, _, _ := tile.TaskAccess()
			OpenPanel(0, noteList, rev1)
			expected := 0
			if test == "feed" || test == "waiting check" {
				clearKey := tile.Face.Document.ClearTaskKey()
				if clearKey == "" {
					t.Fatal("missing initial offer")
				}
				if test == "feed" {
					EditTask(0, noteList, rev1, clearKey, g)
					s.recv.with(func(*Layout) { s.recv.feed.until = time.Now().Add(-time.Second) })
					if a := s.recv.Receive(packet(5, rev1, `"op":"ping"`)); a.Status != StatusSynced {
						t.Fatal("ping failed")
					}
				} else {
					EditTask(0, noteList, rev1, "edit:tick:8", g)
					expected = 1
				}
				EditTask(0, noteList, rev1, clearKey, g)
			}
			OpenTaskMenu(0, noteList, rev1, "edit:tick:8", g)
			if p := s.View(time.Now()).Panel; p != nil {
				if p.Task != nil && (p.Task.Confirm != "" || p.Task.Remove != "") {
					t.Fatal("ineligible deletion menu")
				}
				if p.Tile.Face.Document.ClearTaskKey() != "" {
					t.Fatal("ineligible clear")
				}
			}
			if len(sent()) != expected {
				t.Fatal("unexpected request")
			}
		})
	}
}
