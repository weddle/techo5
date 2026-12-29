//go:build !dot && !spot

package tessera

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

const coverRoster = `[
{"e":"cover.east","n":"East","s":"open","dc":"blind","f":255,"p":53,"t":36},
{"e":"cover.west","n":"West","s":"closed","dc":"curtain","f":15,"p":0},
{"e":"cover.spare","n":"Spare","u":1,"dc":"blind","f":15},
{"e":"cover.door","n":"Entrance","s":"closed","dc":"door","f":255,"p":0,"t":15},
{"e":"cover.missing","n":"Mystery","s":"closed","f":255,"p":0},
{"e":"cover.none","n":"Fixed","s":"open","dc":"blind"},
{"e":"cover.tilt","n":"Slats","s":"open","dc":"blind","f":240,"t":45}]`

func coverMessage(dc, o, items string) string {
	return `"entity":"cover.room","name":"Room","state":"open","a":{"device_class":` + dc + `,"supported_features":255,"current_position":67,"current_tilt_position":44},` + o + `"x":{"covers":` + items + `}`
}

func sendCovers(t *testing.T, r *Receiver, dc, o, items string) {
	t.Helper()
	hello(t, r)
	for n, body := range []string{
		`"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":1,"home":0`,
		`"op":"page","p":0,"title":"Home"`,
		`"op":"tile","i":0,"slot":0,` + coverMessage(dc, `"o":`+o+`,`, items),
		`"op":"commit"`,
	} {
		a := r.Receive(packet(n+1, rev1, body))
		if n < 3 && a.Status != StatusLoading || n == 3 && a.Status != StatusSynced {
			t.Fatalf("packet %d: %s", n+1, a.Status)
		}
	}
}

func groupCoverPage(t *testing.T) *CoverPage {
	t.Helper()
	v, ok := Current()
	if !ok || v.Panel == nil || v.Panel.Covers == nil {
		t.Fatal("missing cover page")
	}
	return v.Panel.Covers
}

func coverFixture(t *testing.T) *Receiver {
	t.Helper()
	r := lampReceiver(t)
	r.managerEnabled(true)
	keyedLampPeer(t, 3)
	sendCovers(t, r, `"blind"`, `{}`, coverRoster)
	if !OpenPanel(0, "cover.room", rev1) {
		t.Fatal("no cover panel")
	}
	return r
}

func coverPress(scope uint64, key string, v float64) bool {
	return CoverControl(0, "cover.room", rev1, scope, key, v)
}

func TestGroupCoversPermissionsAndStorage(t *testing.T) {
	r := lampReceiver(t)
	has := func() bool { return slices.Contains(hello(t, r).Features, "group_covers") }
	if has() {
		t.Fatal("group enabled without permission")
	}
	r.managerEnabled(true)
	if has() {
		t.Fatal("group enabled without a connection")
	}
	keyedLampPeer(t, 1)
	if !has() {
		t.Fatal("no group when opted in on one keyed address")
	}
	leave := keyedLampPeer(t, 2)
	if has() {
		t.Fatal("group on ambiguous connections")
	}
	leave()
	sendCovers(t, r, `"blind"`, `{}`, coverRoster)
	saved := r.Layout()
	for _, l := range []*Layout{saved, r.active.forDisk()} {
		b, _ := json.Marshal(l)
		if l.Tiles[0].covers != nil || strings.Contains(string(b), "cover.east") {
			t.Fatal("retained a member list")
		}
	}
	saved.Tiles[0].X = json.RawMessage(`{"covers":` + coverRoster + `}`)
	r.Restore(saved)
	if r.active.Tiles[0].covers != nil || r.active.Tiles[0].X != nil {
		t.Fatal("restored members from storage")
	}
	r.managerEnabled(false)
	if has() {
		t.Fatal("off still advertises")
	}
	sendCovers(t, r, `"blind"`, `{}`, coverRoster)
	if r.active.Tiles[0].covers != nil || r.active.Tiles[0].X != nil {
		t.Fatal("accepted without permission")
	}
}

func TestGroupCoversNavigateAndAct(t *testing.T) {
	coverFixture(t)
	got := calls(t)
	parent := groupCoverPage(t)
	if !coverPress(parent.Scope, "panel-covers", 0) {
		t.Fatal("opening list failed")
	}
	list := groupCoverPage(t)
	if len(list.Rows) != 7 || list.Rows[1].Position != 0 || list.Rows[6].Position != -1 || !list.Rows[2].Gone {
		t.Fatal("lost member states")
	}
	for _, n := range []int{-1, 2, 3, 4, 5, 7} {
		if coverPress(list.Scope, fmt.Sprintf("cover-row:%d", n), 0) {
			t.Fatal("opened restricted or missing row", n)
		}
	}
	if coverPress(parent.Scope, "cover-row:0", 0) || !coverPress(list.Scope, "cover-row:0", 0) {
		t.Fatal("wrong list scope")
	}
	m := groupCoverPage(t)
	if m.Parent != "Room" || len(got()) != 0 {
		t.Fatal("navigation called a service")
	}
	Control(0, "cover.room", "open")
	Adjust(0, "cover.room", "position", 80)
	if len(got()) != 0 {
		t.Fatal("group control reached the parent")
	}
	for i, op := range []struct{ key, service, field string }{
		{"open", "open_cover", ""}, {"stop", "stop_cover", ""}, {"close", "close_cover", ""},
		{"position", "set_cover_position", "position"}, {"tilt", "set_cover_tilt_position", "tilt_position"},
		{"tilt-open", "open_cover_tilt", ""}, {"tilt-stop", "stop_cover_tilt", ""}, {"tilt-close", "close_cover_tilt", ""},
	} {
		if !coverPress(m.Scope, op.key, 62) || len(got()) != i+1 {
			t.Fatal("missing action", op.key)
		}
		c := got()[i]
		if !c.Secret || c.MinVersion == "" || c.Reply == nil || c.Service != "cover."+op.service || len(c.Data) != 1 || c.Data["entity_id"] != "cover.east" ||
			op.field == "" && len(c.Templates) != 0 || op.field != "" && c.Templates[op.field] != "{{ 62 }}" {
			t.Fatal("wrong command", c)
		}
		c.Reply(nil, component.ErrNoAnswer)
	}
	if coverPress(m.Scope, "toggle", 0) || coverPress(m.Scope, "position", 101) || coverPress(m.Scope, "tilt", math.NaN()) || coverPress(m.Scope, "position", math.Inf(1)) || coverPress(m.Scope, "panel-covers", 0) {
		t.Fatal("accepted unsupported action")
	}
	if !coverPress(m.Scope, "panel-close", 0) || coverPress(m.Scope, "open", 0) {
		t.Fatal("stale member on Back")
	}
	list = groupCoverPage(t)
	if !coverPress(list.Scope, "cover-row:1", 0) {
		t.Fatal("missing second member")
	}
	w := groupCoverPage(t)
	if coverPress(w.Scope, "close", 0) || coverPress(w.Scope, "tilt-open", 0) || coverPress(w.Scope, "tilt", 30) || coverPress(m.Scope, "stop", 0) {
		t.Fatal("stale or unsupported control")
	}
	if !coverPress(w.Scope, "open", 0) || len(got()) != 9 || got()[8].Data["entity_id"] != "cover.west" {
		t.Fatal("wrong second member")
	}
	coverPress(w.Scope, "panel-close", 0)
	coverPress(groupCoverPage(t).Scope, "panel-close", 0)
	if p := groupCoverPage(t); p.Rows != nil || p.Parent != "" || p.Scope == parent.Scope {
		t.Fatal("did not return to a fresh parent")
	}
}

func TestGroupCoversRevalidation(t *testing.T) {
	for _, kind := range []string{"hello", "expired", "peer", "disable", "replace", "class", "mode", "unavailable", "partial", "parent", "pending", "panel"} {
		t.Run(kind, func(t *testing.T) {
			r := coverFixture(t)
			got := calls(t)
			coverPress(groupCoverPage(t).Scope, "panel-covers", 0)
			coverPress(groupCoverPage(t).Scope, "cover-row:0", 0)
			id := groupCoverPage(t).Scope
			state := func(seq int, dc, items string) {
				if r.Receive(packet(seq, rev1, `"op":"state","i":0,`+coverMessage(dc, "", items))).Status != StatusSynced {
					t.Fatal("state rejected")
				}
			}
			state(5, `"blind"`, strings.Replace(coverRoster, `"p":53`, `"p":68`, 1))
			v, _ := Current()
			if v.Panel == nil || v.Panel.Tile.Level.Value != 68 || groupCoverPage(t).Scope != id {
				t.Fatal("did not refresh state")
			}
			switch kind {
			case "hello":
				hello(t, r)
			case "expired":
				r.manager.seen = time.Now().Add(-managerGrace - time.Second)
			case "peer":
				keyedLampPeer(t, 2)()
			case "disable":
				r.managerEnabled(false)
			case "replace":
				state(6, `"blind"`, strings.Replace(coverRoster, "cover.east", "cover.other", 1))
			case "class":
				state(6, `"blind"`, strings.Replace(coverRoster, `"dc":"blind"`, `"dc":"garage"`, 1))
			case "mode":
				state(6, `"blind"`, strings.Replace(coverRoster, `"f":255`, `"f":11`, 1))
			case "unavailable":
				state(6, `"blind"`, strings.Replace(coverRoster, `"s":"open"`, `"u":1`, 1))
			case "partial":
				r.Receive(packet(6, rev1, `"op":"state","i":0,"state":"closed"`))
			case "parent":
				state(6, `"gate"`, coverRoster)
			case "pending":
				r.Receive(packet(6, rev2, `"op":"begin","pages":1,"tiles":1,"home":0`))
			case "panel":
				PanelNav(0, "cover.room", rev1, "panel-close")
			}
			if coverPress(id, "position", 54) || coverPress(id, "open", 0) || coverPress(id, "stop", 0) || len(got()) != 0 {
				t.Fatal("stale controls")
			}
		})
	}
}

func TestGroupCoversRejectUnsafe(t *testing.T) {
	r := coverFixture(t)
	for _, bad := range []string{"cover.room", "cover.west", "cover.all", "cover.east,cover.west", "light.east", "cover."} {
		sendCovers(t, r, `"blind"`, `{}`, strings.Replace(coverRoster, "cover.east", bad, 1))
		if r.active.Tiles[0].covers != nil {
			t.Fatal("accepted unsafe target", bad)
		}
	}
	for _, o := range []string{`{"tap":"none"}`, `{"display":"watch"}`, `{"tap":"action"}`, `{"bk":"0","bt":"e"}`} {
		sendCovers(t, r, `"blind"`, o, coverRoster)
		if r.active.Tiles[0].covers != nil {
			t.Fatal("accepted passive or overridden tile", o)
		}
	}
	for _, dc := range []string{`"garage"`, `"door"`, `"gate"`, `"window"`, `"unknown"`, `""`} {
		sendCovers(t, r, dc, `{"cover_kind":"blind"}`, coverRoster)
		if !OpenPanel(0, "cover.room", rev1) {
			t.Fatal("no parent card")
		}
		coverPress(groupCoverPage(t).Scope, "panel-covers", 0)
		page := groupCoverPage(t)
		if len(page.Rows) == 0 || page.Rows[0].Enabled || page.Rows[0].PositionKey != "" || coverPress(page.Scope, "cover-row:0", 0) || coverPress(page.Scope, "cover-list:0:position", 55) {
			t.Fatal("access or untyped group can control members", dc)
		}
	}
}

func TestGroupCoversListActions(t *testing.T) {
	r := coverFixture(t)
	got := calls(t)
	// A button-only shade, a position-capable blind and a tilt-only
	// member have different grants on the same page.
	rows := strings.Replace(coverRoster, `"f":15,"p":0`, `"f":11,"p":0`, 1)
	state := func(seq int, items string) {
		if r.Receive(packet(seq, rev1, `"op":"state","i":0,`+coverMessage(`"blind"`, "", items))).Status != StatusSynced {
			t.Fatal("failed to update group")
		}
	}
	state(5, rows)
	if !OpenPanel(0, "cover.room", rev1) {
		t.Fatal("no parent")
	}
	parent := groupCoverPage(t)
	if coverPress(parent.Scope, "cover-list:0:position", 30) || !coverPress(parent.Scope, "panel-covers", 0) {
		t.Fatal("list action on the parent")
	}
	list := groupCoverPage(t)
	const pos = "cover-list:0:position"
	if list.Rows[0].PositionKey != pos || len(list.Rows[0].Motors) != 0 || list.Rows[1].PositionKey != "" {
		t.Fatal("position grant disagrees with list")
	}
	if keys := list.Rows[1].Motors; len(keys) != 3 || keys[0].ID != "cover-list:1:open" || keys[2].ID != "cover-list:1:close" || !keys[2].Disabled {
		t.Fatal("lost direction or endpoint", keys)
	}
	for i, row := range list.Rows[2:] {
		if len(row.Motors) != 0 || row.PositionKey != "" {
			t.Fatal("unexpected primary control", i+2)
		}
	}
	for _, bad := range []string{"open", "position", "slider", "cover-list:-1:open", "cover-list:1:close", "cover-list:1:position", "cover-list:0:open", "cover-list:0:tilt", "cover-list:2:position", "cover-list:3:open", "cover-list:4:open", "cover-list:5:position", "cover-list:6:tilt", "cover-list:6:tilt-open", "cover-list:7:open", "cover-list:1:open:close"} {
		if coverPress(list.Scope, bad, 50) {
			t.Errorf("accepted %q", bad)
		}
	}
	for _, bad := range []float64{-1, 101, math.NaN(), math.Inf(1)} {
		if coverPress(list.Scope, pos, bad) {
			t.Error("invalid value", bad)
		}
	}
	if len(got()) != 0 || !coverPress(list.Scope, pos, 62) || !coverPress(list.Scope, "cover-list:1:open", 0) || !coverPress(list.Scope, "cover-list:1:stop", 0) {
		t.Fatal("missing or wrong list controls")
	}
	c := got()
	if len(c) != 3 || !c[0].Secret || c[0].Service != "cover.set_cover_position" || c[0].Data["entity_id"] != "cover.east" || c[0].Templates["position"] != "{{ 62 }}" || c[1].Data["entity_id"] != "cover.west" || c[1].Service != "cover.open_cover" || c[2].Service != "cover.stop_cover" {
		t.Fatal("list targeted wrong member", c)
	}
	state(6, strings.Replace(rows, `"p":0`, `"p":100`, 1))
	if coverPress(list.Scope, "cover-list:1:open", 0) {
		t.Fatal("stale endpoint")
	}
	if !coverPress(list.Scope, "cover-row:0", 0) || coverPress(list.Scope, pos, 21) || coverPress(groupCoverPage(t).Scope, pos, 21) {
		t.Fatal("member accepted stale list control")
	}
	if !coverPress(groupCoverPage(t).Scope, "panel-close", 0) {
		t.Fatal("member lost Back")
	}
	list = groupCoverPage(t)
	state(7, strings.Replace(rows, "cover.east", "cover.replacement", 1))
	if coverPress(list.Scope, pos, 44) || len(got()) != 3 {
		t.Fatal("old row controlled replacement")
	}
}
