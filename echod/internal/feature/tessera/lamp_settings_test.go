//go:build !dot && !spot

package tessera

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

const lampWire = `"entity":"light.wall","state":"on","a":{"supported_color_modes":["color_temp","hs"],"brightness":112,"supported_features":4,"effect":"Aurora"},"x":{"s":"Wall","rows":[{"e":"select.palette","n":"Palette","s":"Sunrise","c":3}],"nums":[{"e":"number.speed","n":"Speed","lo":5,"hi":105,"st":5,"v":45},{"e":"number.intensity","n":"Intensity","lo":0,"hi":1,"st":0.2,"v":0.4}]}`

func lampSettingsParent() LampRef { return LampRef{Index: 0, Entity: "light.wall", Rev: rev1} }

func liveSettings(t *testing.T, ref LampRef) *LampSettings {
	t.Helper()
	a := ref.Settings()
	if a == nil || a.Scope == 0 {
		t.Fatal("no live settings")
	}
	return a
}

func TestTesseraLampSettings(t *testing.T) {
	keyedLampPeer(t, 1)
	ref := lampSettingsParent()
	s := inputFixture(t, true, lampWire)
	got := calls(t)
	menu := liveSettings(t, ref)
	if len(menu.Rows) != 4 || menu.Rows[0].Kind != "effect" || menu.Rows[1].Current != "Sunrise" || menu.Rows[2].Step != 5 || menu.Rows[3].Snap(.76) != .8 || menu.Rows[3].Snap(.3) != .4 {
		t.Fatal(menu)
	}
	data, _ := json.Marshal(menu)
	if strings.Contains(string(data), "select.") || strings.Contains(string(data), "number.") {
		t.Fatal("helper IDs leaked")
	}
	data, _ = json.Marshal(s.recv.Layout())
	if strings.Contains(string(data), "select.") || strings.Contains(string(data), "number.") {
		t.Fatal("helper IDs leaked to snapshot")
	}
	copy := s.recv.active.forDisk()
	data, _ = json.Marshal(copy)
	if strings.Contains(string(data), "select.") || strings.Contains(string(data), "number.") || !strings.Contains(string(data), `"s":"Wall"`) || copy.Tiles[0].lampScope != 0 {
		t.Fatal("helper links persisted")
	}
	for _, bad := range []float64{-.1, .4, .78, 2, math.NaN(), math.Inf(1)} {
		if ref.Number(menu.Scope, 3, bad) {
			t.Fatal("invalid or duplicate", bad)
		}
	}
	menu.Rows[3].entity = "number.changed"
	if ref.Number(menu.Scope, 1, 1) || ref.Number(menu.Scope, -1, 1) || ref.Number(menu.Scope, 4, 1) || ref.Number(0, 3, .8) || !ref.Number(menu.Scope, 3, .8) || !ref.Number(menu.Scope, 2, 75) || len(got()) != 2 {
		t.Fatal("number dispatch")
	}
	for i, a := range got() {
		if !a.Secret || a.Reply == nil || a.Service != "number.set_value" || a.Data["entity_id"] != []string{"number.intensity", "number.speed"}[i] || a.Templates["value"] != []string{"{{ 0.8 }}", "{{ 75 }}"}[i] {
			t.Fatal("wrong helper")
		}
	}
	updated := strings.Replace(lampWire, "number.speed", "number.other", 1)
	if s.recv.Receive(packet(5, rev1, `"op":"state","i":0,`+updated)).Status != StatusSynced || ref.Number(menu.Scope, 2, 75) || len(got()) != 2 {
		t.Fatal("stale number")
	}
	menu = liveSettings(t, ref)
	if s.recv.Receive(packet(6, rev1, `"op":"state","i":0,"entity":"light.wall","state":"off"`)).Status != StatusSynced || ref.Settings() != nil || ref.Number(menu.Scope, 3, .8) {
		t.Fatal("partial state retained rows")
	}
}

func TestTesseraLampSettingsBoundaries(t *testing.T) {
	leave := keyedLampPeer(t, 1)
	ref := lampSettingsParent()
	got := calls(t)
	inputFixture(t, false, lampWire)
	if ref.Settings() != nil {
		t.Fatal("manager disabled")
	}
	for _, o := range []string{`{"tap":"none"}`, `{"tap":"action"}`, `{"display":"watch"}`} {
		inputFixture(t, true, lampWire+`,"o":`+o)
		if ref.Settings() != nil {
			t.Fatal(o)
		}
	}
	for _, replace := range []struct{ from, to string }{
		{`"v":0.4`, `"v":null`}, {`"st":0.2`, `"st":0`}, {`"hi":1,`, `"hi":-1,`}, {`"v":0.4`, `"v":0.45`}, {"number.intensity", "number.all"}, {"number.intensity", "switch.other"}, {"select.palette", "select.all"}, {`"s":"Sunrise"`, `"s":"unavailable"`},
	} {
		inputFixture(t, true, strings.Replace(lampWire, replace.from, replace.to, 1))
		a := liveSettings(t, ref)
		if len(a.Rows) != 3 {
			t.Fatal(replace, a)
		}
	}
	inputFixture(t, true, strings.Replace(lampWire, "number.intensity", "number.speed", 1))
	if ref.Settings() != nil {
		t.Fatal("duplicate entity")
	}
	inputFixture(t, true, lampWire)
	menu := liveSettings(t, ref)
	for _, bad := range []LampRef{{0, "light.wall", "old", nil, 0, 0}, {1, "light.wall", rev1, nil, 0, 0}, {0, "light.other", rev1, nil, 0, 0}, {0, "light.wall", rev1, new(byte), 1, 0}} {
		if bad.Settings() != nil || bad.Number(menu.Scope, 2, 75) || bad.Options(menu.Scope, 0) != nil {
			t.Fatal("wrong parent")
		}
	}
	leave()
	keyedLampPeer(t, 1)
	if ref.Number(menu.Scope, 2, 75) || ref.Options(menu.Scope, 0) != nil || len(got()) != 0 {
		t.Fatal("replacement client acquired control")
	}
}

func TestTesseraLampPicker(t *testing.T) {
	keyedLampPeer(t, 1)
	ref := lampSettingsParent()
	got := calls(t)
	s := inputFixture(t, true, lampWire)
	menu := liveSettings(t, ref)
	var asks []component.Event
	defer component.Fire.Listen(func(e component.Event) { asks = append(asks, e) })()
	seq := 4
	send := func(view uint32, e string, i, n int, data string) {
		t.Helper()
		seq++
		msg := fmt.Sprintf(`"op":"options","view":%d,"e":%q,"i":%d,"n":%d,"o":%s`, view, e, i, n, data)
		if a := s.recv.Receive(packet(seq, rev1, msg)); a.Status != StatusSynced {
			t.Fatal(a.Status)
		}
	}
	p := ref.Options(menu.Scope, 0)
	first := p.Choices()
	if !first.Loading || len(asks) != 1 || asks[0].Name != "esphome.screen_options" {
		t.Fatal("missing picker request")
	}
	d := asks[0].Data
	if d["entity"] != ref.Entity || d["session"] != session || d["rev"] != ref.Rev || d["view"] != fmt.Sprint(first.ID) || d["page"] != "0" || d["inbox"] != managerInbox {
		t.Fatal("request scope")
	}
	send(first.ID+1, ref.Entity, 0, 1, `["wrong view"]`)
	send(first.ID, "light.other", 0, 1, `["wrong lamp"]`)
	send(first.ID, ref.Entity, 1, 2, `["wrong page"]`)
	if !p.Choices().Loading || len(asks) != 1 {
		t.Fatal("stale reply changed picker")
	}
	send(first.ID, ref.Entity, 0, 2, `["Solid","Aurora"]`)
	more := p.Choices()
	if !more.Loading || len(more.Names) > 0 || more.ID == first.ID || p.Confirm(more.ID, 0) || len(asks) != 2 || asks[1].Data["page"] != "1" {
		t.Fatal("partial answer became active")
	}
	send(more.ID, ref.Entity, 1, 2, `["Breeze","Moonlight"]`)
	answer := p.Choices()
	if len(answer.Names) != 4 || answer.Loading || p.Confirm(first.ID, 1) || p.Confirm(answer.ID, 4) || p.Confirm(answer.ID, -1) {
		t.Fatal(answer)
	}
	answer.Names[2] = "edited in display"
	if !p.Confirm(answer.ID, 2) || p.Confirm(answer.ID, 2) || len(got()) != 1 {
		t.Fatal("duplicate confirmation")
	}
	a := got()[0]
	if a.Service != "light.turn_on" || !a.Secret || a.Reply == nil || a.Data["effect"] != "Breeze" || a.Data["entity_id"] != ref.Entity || len(a.Data) != 2 {
		t.Fatal("effect replay")
	}
	q := ref.Options(menu.Scope, 1)
	send(q.Choices().ID, "select.palette", 0, 1, `["Sunrise","Haze","Rose"]`)
	qview := q.Choices()
	if !q.Confirm(qview.ID, 1) || len(got()) != 2 || got()[1].Data["option"] != "Haze" || got()[1].Service != "select.select_option" || got()[1].Data["entity_id"] != "select.palette" || !got()[1].Secret || got()[1].Reply == nil {
		t.Fatal("select replay")
	}
}

func TestTesseraLampPickerInvalidation(t *testing.T) {
	keyedLampPeer(t, 1)
	ref := lampSettingsParent()
	s := inputFixture(t, true, lampWire)
	a := liveSettings(t, ref)
	got := calls(t)
	seq := 4
	send := func(id uint32, body string) {
		seq++
		s.recv.Receive(packet(seq, rev1, fmt.Sprintf(`"op":"options","view":%d,"e":"select.palette","i":0,"n":1,"o":%s`, id, body)))
	}
	for _, body := range []string{`[]`, `["Sunrise"]`, `["Sunrise","Day","day"]`, `["Sunrise","A","lost…"]`, `["Sunrise","Night","{{secret}}"]`, `["missing","current","value"]`} {
		p := ref.Options(a.Scope, 1)
		send(p.Choices().ID, body)
		if !p.Choices().Failed || p.Confirm(p.Choices().ID, 0) {
			t.Fatal("invalid names accepted")
		}
	}
	const names = `["Sunrise","Haze","Rose"]`
	p := ref.Options(a.Scope, 1)
	old := p.Choices().ID
	q := ref.Options(a.Scope, 1)
	send(old, names)
	if !p.Choices().Failed || !q.Choices().Loading {
		t.Fatal("previous answer won")
	}
	id := q.Choices().ID
	q.Close()
	send(id, names)
	if q.Confirm(id, 2) {
		t.Fatal("closed picker")
	}
	q = ref.Options(a.Scope, 1)
	send(q.Choices().ID, names)
	id = q.Choices().ID
	s.recv.mu.Lock()
	q.until = time.Now().Add(-time.Second)
	s.recv.mu.Unlock()
	if q.Confirm(id, 1) || !q.Choices().Failed {
		t.Fatal("expired choice")
	}
	q = ref.Options(a.Scope, 1)
	send(q.Choices().ID, names)
	id = q.Choices().ID
	seq++
	s.recv.Receive(packet(seq, rev1, `"op":"state","i":0,`+strings.Replace(lampWire, "select.palette", "select.other", 1)))
	if q.Confirm(id, 1) || len(got()) != 0 {
		t.Fatal("changed helper")
	}
}

func TestTesseraLampSettingsGrant(t *testing.T) {
	keyedLampPeer(t, 1)
	s := inputFixture(t, true, lampWire)
	ref := lampSettingsParent()
	got := calls(t)
	original := liveSettings(t, ref).Scope
	p := ref.Options(original, 1)
	s.recv.Receive(packet(5, rev1, `"op":"begin","pages":1,"tiles":1,"home":0,"keepalive":120,"inbox":"text.synthetic_tile_settings"`))
	renewed := liveSettings(t, ref).Scope
	if renewed == original || !p.Choices().Failed || ref.Number(original, 2, 75) || ref.Options(original, 1) != nil {
		t.Fatal("gesture crossed a manager renewal")
	}
	p = ref.Options(renewed, 1)
	if !p.Choices().Loading {
		t.Fatal("missing options")
	}
	leave := keyedLampPeer(t, 2)
	if ref.Settings() != nil || !p.Choices().Failed || ref.Number(renewed, 2, 75) {
		t.Fatal("multiple peers")
	}
	leave()
	if ref.Settings() != nil || !p.Choices().Failed || ref.Number(renewed, 2, 75) || len(got()) != 0 {
		t.Fatal("revoked grant came back")
	}
}

func TestTesseraLampSettingsParentEffectOnly(t *testing.T) {
	keyedLampPeer(t, 1)
	for _, group := range []string{lampRoster, `[]`, `"malformed"`} {
		inputFixture(t, true, strings.Replace(lampWire, `"s":"Wall"`, `"lamps":`+group, 1))
		ref := lampSettingsParent()
		menu := liveSettings(t, ref)
		if len(menu.Rows) != 1 || menu.Rows[0].Kind != "effect" || ref.Options(menu.Scope, 1) != nil || ref.Number(menu.Scope, 2, 75) {
			t.Fatal("group exposed siblings")
		}
		for _, m := range ref.Members() {
			if m.Ref.Settings() != nil || m.Ref.Options(menu.Scope, 0) != nil || m.Ref.Number(menu.Scope, 2, 75) {
				t.Fatal("member acquired parent settings")
			}
		}
	}
}
