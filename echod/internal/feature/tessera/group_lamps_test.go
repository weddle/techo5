//go:build !dot && !spot

package tessera

import (
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
	"github.com/HuskerMinion/techo5/echod/internal/lib/hapeers"
)

const lampRoster = `[{"e":"light.reading","n":"Reading","s":1,"d":1,"c":2,"b":60,"h":28,"sa":66,"k":2700,"lo":2000,"hi":6500},
{"e":"light.desk","n":"Desk","s":1,"d":1,"c":1,"b":80,"h":210,"sa":65},
{"e":"light.porch","n":"Porch"},{"e":"light.lost","n":"Spare","u":1}]`

func keyedLampPeer(t *testing.T, n byte) func() {
	t.Helper()
	left := hapeers.Default.Joined(&net.TCPAddr{IP: net.IPv4(192, 0, 2, n)})
	t.Cleanup(left)
	return left
}

func lampParent() LampRef { return LampRef{Index: 0, Entity: "light.room", Rev: rev1} }

func lampReceiver(t *testing.T) *Receiver {
	t.Helper()
	r, _ := newTestReceiver(t)
	r.takes(capabilities(grid{columns: 4, rows: 2}))
	old := current.Swap(newScreen(r, grid{columns: 4, rows: 2}))
	t.Cleanup(func() { current.Store(old) })
	return r
}

func sendLamps(t *testing.T, r *Receiver, options, lamps string) {
	t.Helper()
	hello(t, r)
	for n, body := range []string{
		`"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":1,"home":0`,
		`"op":"page","p":0,"title":"Home"`,
		`"op":"tile","i":0,"slot":0,"entity":"light.room","name":"Room","state":"on","a":{"brightness":160},"o":` + options + `,"x":{"s":"Warm","lamps":` + lamps + `}`,
		`"op":"commit"`,
	} {
		a := r.Receive(packet(n+1, rev1, body))
		if n < 3 && a.Status != StatusLoading || n == 3 && a.Status != StatusSynced {
			t.Fatalf("lamp packet %d: %s", n+1, a.Status)
		}
	}
}

func TestGroupLampsOptInAndPrivacy(t *testing.T) {
	r := lampReceiver(t)
	if hello(t, r).GroupLamps != 0 {
		t.Fatal("advertised by default")
	}
	r.managerEnabled(true)
	if hello(t, r).GroupLamps != 0 {
		t.Fatal("advertised without a keyed connection")
	}
	keyedLampPeer(t, 1)
	r.managerEnabled(false)
	sendLamps(t, r, `{}`, lampRoster)
	if len(lampParent().Members()) != 0 || hello(t, r).GroupLamps != 0 {
		t.Fatal("member controls without permission")
	}
	r.managerEnabled(true)
	if hello(t, r).GroupLamps != 1 {
		t.Fatal("did not advertise to one keyed peer")
	}
	sendLamps(t, r, `{}`, lampRoster)
	m := lampParent().Members()
	if len(m) != 4 {
		t.Fatal("missing member list")
	}
	check := func(l *Layout) {
		t.Helper()
		b, err := json.Marshal(l)
		if err != nil || strings.Contains(string(b), "light.reading") || strings.Contains(string(b), "Reading") || !strings.Contains(string(b), `"s":"Warm"`) || l.Tiles[0].lamps != nil {
			t.Error("roster persisted or unrelated subtitle lost")
		}
	}
	check(r.Layout())
	check(r.active.forDisk())
	cached := r.Layout()
	cached.Tiles[0].X = json.RawMessage(`{"s":"Warm","lamps":` + lampRoster + `}`)
	check(cached.forDisk())
	r.Restore(cached)
	check(r.Layout())
	if len(lampParent().Members()) != 0 || m[0].Ref.Adjust("off", 0) {
		t.Fatal("cache rearmed a member")
	}
	sendLamps(t, r, `{}`, lampRoster)
	if len(lampParent().Members()) != 4 || m[0].Ref.Adjust("off", 0) {
		t.Fatal("new session retained stale member")
	}
	r.managerEnabled(false)
	if r.active.Tiles[0].lamps != nil || len(lampParent().Members()) != 0 {
		t.Fatal("disable retained a group")
	}
}

func TestGroupLampsActionScope(t *testing.T) {
	keyedLampPeer(t, 1)
	r := lampReceiver(t)
	r.managerEnabled(true)
	sendLamps(t, r, `{"controls":"brightness"}`, lampRoster)
	m := lampParent().Members()
	got := calls(t)
	if len(m) != 4 || m[0].Tile.HS != nil || m[0].Tile.Lamp.NowK != 2700 || m[1].Tile.HS == nil || !m[3].Tile.Gone || !m[3].Tile.Passive {
		t.Fatalf("bad controls %+v", m)
	}
	for i, op := range []struct {
		n                  int
		kind               string
		value              int
		service, key, want string
	}{
		{0, "white", 3200, "light.turn_on", "color_temp_kelvin", "{{ 3200 }}"},
		{1, "brightness", 53, "light.turn_on", "brightness_pct", "{{ 53 }}"},
		{1, "hue", 140, "light.turn_on", "hs_color", "{{ [140,65] }}"},
		{1, "saturation", 44, "light.turn_on", "hs_color", "{{ [210,44] }}"},
		{2, "on", 0, "light.turn_on", "", ""},
		{0, "off", 0, "light.turn_off", "", ""},
		{1, "brightness", 0, "light.turn_off", "", ""},
	} {
		member := m[op.n]
		if !member.Ref.Adjust(op.kind, op.value) || len(got()) != i+1 {
			t.Fatalf("call %d", i)
		}
		c := got()[i]
		if !c.Secret || c.Reply == nil || c.MinVersion == "" || c.Service != op.service || len(c.Data) != 1 || c.Data["entity_id"] != member.Tile.Entity ||
			c.Templates[op.key] != op.want || len(c.Templates) > 1 || op.key == "" && len(c.Templates) > 0 {
			t.Fatalf("bad member action %d %+v", i, c)
		}
		c.Reply(nil, component.ErrNoAnswer)
		if len(got()) != i+1 {
			t.Error("denial retried")
		}
	}
	if p, ok := lampParent().Read(); !ok || !p.On || p.Lamp.Brightness != 63 {
		t.Error("wrote a member wish to the parent")
	}
	if m[0].Ref.Adjust("white", 6501) || m[0].Ref.Adjust("hue", 10) || m[1].Ref.Adjust("white", 3000) ||
		m[2].Ref.Adjust("brightness", 22) || m[2].Ref.Adjust("preset:0", 0) || m[3].Ref.Adjust("on", 0) ||
		len(m[0].Ref.Members()) != 0 || len(got()) != 7 {
		t.Fatal("unsupported controls allowed")
	}
	for _, ref := range []LampRef{m[0].Ref, m[1].Ref} {
		ref.Entity = "light.other"
		if ref.Adjust("off", 0) {
			t.Error("wrong parent")
		}
		ref.Entity = "light.room"
		ref.Rev = rev2
		if ref.Adjust("off", 0) {
			t.Error("wrong revision")
		}
	}
}

func TestGroupLampsStaleMember(t *testing.T) {
	keyedLampPeer(t, 1)
	r := lampReceiver(t)
	r.managerEnabled(true)
	got := calls(t)
	for _, op := range []string{"replace", "remove", "range", "partial", "expire", "appearance", "reconnect", "disable", "pending", "peer", "same-peer", "wrong-parent"} {
		sendLamps(t, r, `{}`, lampRoster)
		ref := lampParent().Members()[0].Ref
		state := func(n int, lamps string) {
			a := r.Receive(packet(n, rev1, `"op":"state","i":0,"entity":"light.room","state":"on","a":{},"x":{"lamps":`+lamps+`}`))
			if a.Status != StatusSynced {
				t.Fatal("state rejected", a.Status)
			}
		}
		state(5, strings.Replace(lampRoster, `"b":60`, `"b":55`, 1))
		if p, ok := ref.Read(); !ok || p.Lamp.Brightness != 55 {
			t.Error("member state did not refresh")
		}
		switch op {
		case "replace":
			state(6, strings.Replace(lampRoster, "light.reading", "light.other", 1))
		case "remove":
			state(6, "[]")
			state(7, lampRoster)
		case "range":
			state(6, strings.Replace(lampRoster, "2000", "2400", 1))
		case "partial":
			r.Receive(packet(6, rev1, `"op":"state","i":0,"state":"on","x":{"lamps":`+lampRoster+`}`))
		case "expire":
			r.manager.seen = time.Now().Add(-2 * managerGrace)
			if ref.Adjust("off", 0) {
				t.Error("expired control")
			}
			r.Receive(packet(6, rev1, `"op":"ping"`))
			if len(lampParent().Members()) != 0 {
				t.Error("ping revived expired list")
			}
		case "appearance":
			r.Receive(packet(6, rev2, fmt.Sprintf(`"op":"appearance","base":%q,"title":"new"`, rev1)))
		case "reconnect":
			hello(t, r)
			if r.active.Tiles[0].lamps != nil {
				t.Fatal("hello retained members")
			}
		case "disable":
			r.managerEnabled(false)
			r.managerEnabled(true)
		case "pending":
			r.Receive(packet(6, rev2, `"op":"begin","pages":1,"tiles":1,"home":0`))
		case "peer":
			left := keyedLampPeer(t, 2)
			if len(lampParent().Members()) != 0 || ref.Adjust("off", 0) || hello(t, r).GroupLamps != 0 {
				t.Fatal("accepted ambiguous HA")
			}
			left()
		case "same-peer":
			keyedLampPeer(t, 1)()
		case "wrong-parent":
			r.Receive(packet(6, rev1, `"op":"state","i":0,"entity":"light.other","state":"on","a":{}`))
		}
		if _, ok := ref.Read(); ok || ref.Adjust("off", 0) || len(got()) > 0 {
			t.Fatalf("stale member accepted: %s", op)
		}
	}
}

func TestGroupLampsRejectInvalid(t *testing.T) {
	keyedLampPeer(t, 1)
	r := lampReceiver(t)
	r.managerEnabled(true)
	for _, o := range []string{`{"display":"watch"}`, `{"tap":"none"}`, `{"tap":"action"}`, `{"bk":"0","bt":"e"}`, `{"tap":"unknown"}`} {
		sendLamps(t, r, o, lampRoster)
		if len(lampParent().Members()) != 0 {
			t.Error("accepted passive or overridden tile", o)
		}
	}
	for _, bad := range []string{"light.room", "light.all", "light.desk", "cover.foo", "light.foo,light.bar", "light.other room", "light."} {
		sendLamps(t, r, `{}`, strings.Replace(lampRoster, "light.reading", bad, 1))
		if len(lampParent().Members()) != 0 {
			t.Error("accepted bad entity", bad)
		}
	}
	many := []string{}
	for i := range 25 {
		many = append(many, fmt.Sprintf(`{"e":"light.m%d","n":"Lamp %d"}`, i, i))
	}
	for _, bad := range []string{`[]`, `null`, `{}`, `[{"e":"light.x"}]`, `[{"e":"light.x","n":"X","u":2}]`,
		`[{"e":"light.x","n":"X","d":1,"c":4}]`, `[{"e":"light.x","n":"X","b":101}]`, "[" + strings.Join(many, ",") + "]"} {
		sendLamps(t, r, `{}`, bad)
		if len(lampParent().Members()) != 0 {
			t.Error("accepted malformed roster")
		}
	}
	sendLamps(t, r, `{}`, "["+strings.Join(many[:24], ",")+"]")
	if len(lampParent().Members()) != 24 {
		t.Error("sender-sized roster truncated")
	}
}

func TestGroupLampsDimmerScope(t *testing.T) {
	keyedLampPeer(t, 1)
	r := lampReceiver(t)
	r.managerEnabled(true)
	const roster = `[{"e":"light.a","n":"Desk","d":1,"s":1},{"e":"light.b","n":"Desk","d":1},{"e":"light.c","n":"Fixed"},{"e":"light.d","n":"Offline","u":1,"d":1}]`
	sendLamps(t, r, `{}`, roster)
	rows := lampParent().Members()
	if len(rows) != 4 || rows[0].Tile.Lamp.Brightness != -1 || rows[1].Tile.On {
		t.Fatal("missing and off levels must stay distinct")
	}
	got := calls(t)
	if !rows[1].Ref.Adjust("brightness", 1) || len(got()) != 1 {
		t.Fatal("off dimmer did not receive brightness")
	}
	c := got()[0]
	if !c.Secret || c.Reply == nil || c.Data["entity_id"] != "light.b" || c.Service != "light.turn_on" || c.Templates["brightness_pct"] != "{{ 1 }}" {
		t.Fatal("wrong member or service")
	}
	if rows[2].Ref.Adjust("brightness", 50) || rows[3].Ref.Adjust("brightness", 50) {
		t.Fatal("unsupported dimmer")
	}
	next := strings.Replace(roster, "light.b", "light.other", 1)
	a := r.Receive(packet(5, rev1, `"op":"state","i":0,"entity":"light.room","state":"on","a":{},"x":{"lamps":`+next+`}`))
	now := lampParent().Members()
	if a.Status != StatusSynced || len(now) != 4 || now[0].Ref == rows[0].Ref || rows[1].Ref.Adjust("brightness", 70) {
		t.Fatal("replacement inherited a level")
	}
	r.managerEnabled(false)
	if now[1].Ref.Adjust("brightness", 70) || len(got()) != 1 {
		t.Fatal("revocation did not silence the roster")
	}
}
