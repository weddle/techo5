//go:build !dot && !spot

package tessera

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/component"
)

func TestTesseraSpeakerBoundEvents(t *testing.T) {
	managerPeer(t)
	var got []component.Event
	defer component.Fire.Listen(func(e component.Event) { got = append(got, e) })()
	direct := calls(t)
	for _, test := range []struct {
		action           SpeakerAction
		index, level     int
		name, op, volume string
	}{
		{SpeakerJoin, 2, 0, "Patio", "join", ""},
		{SpeakerLeave, 0, 0, "Den", "leave", ""},
		{SpeakerVolume, 1, 0, "Study", "volume", "0"},
		{SpeakerVolume, 0, 100, "Den", "volume", "100"},
		{SpeakerPick, 2, 0, "Patio", "pick", ""},
	} {
		body := speakerPacket
		if test.action == SpeakerPick {
			body = strings.Replace(body, "[3,3,2]", "[3,3,0]", 1)
		}
		// Even when the displayed state belongs to a different player, the
		// event must still name only the tile's original player and row.
		body = strings.Replace(body, `"lb":1`, `"lb":1,"ct":"media_player.remote"`, 1)
		inputFixture(t, true, body)
		p, _ := CurrentPlayer(0, libraryPlayer, rev1)
		m := p.Media.Outputs
		if m == nil || len(m.Rows) != 3 {
			t.Fatal("no live row")
		}
		m.Rows[test.index].Name = "Invalid"
		got = nil
		ok := SpeakerControl(0, libraryPlayer, rev1, m.Scope, test.index, test.action, test.level)
		want := map[string]string{"inbox": managerInbox, "entity": libraryPlayer, "op": test.op, "speaker": test.name, "session": session, "rev": rev1}
		if test.volume != "" {
			want["volume"] = test.volume
		}
		if !ok || len(got) != 1 || got[0].Name != "esphome.screen_speaker" || !maps.Equal(got[0].Data, want) || len(direct()) != 0 {
			t.Fatalf("%s: unexpected route: %v", test.op, got)
		}
	}
}

func TestTesseraSpeakerAuthorization(t *testing.T) {
	direct := calls(t)
	defer component.Fire.Listen(func(e component.Event) { t.Errorf("unexpected event %v", e) })()
	check := func(s *Screen) {
		t.Helper()
		p, ok := CurrentPlayer(0, libraryPlayer, rev1)
		if ok && p.Media.Outputs != nil || SpeakerControl(0, libraryPlayer, rev1, s.recv.active.Tiles[0].playerFrame, 2, SpeakerJoin, 0) {
			t.Fatal("unauthorized menu")
		}
	}
	check(inputFixture(t, true, speakerPacket))
	managerPeer(t)
	check(inputFixture(t, false, speakerPacket))
	for _, option := range []string{`"tap":"none"`, `"display":"watch"`, `"display":"favorite"`, `"tap":"toggle"`, `"ask":true`, `"bt":"e","bk":"5"`} {
		check(inputFixture(t, true, strings.Replace(speakerPacket, `"size":"full"`, option, 1)))
	}
	for _, invalid := range []string{"unknown", "unavailable", ""} {
		check(inputFixture(t, true, strings.Replace(speakerPacket, "playing", invalid, 1)))
	}
	s := inputFixture(t, true, speakerPacket)
	scope := playerDetails(t).Outputs.Scope
	if SpeakerControl(1, libraryPlayer, rev1, scope, 2, SpeakerJoin, 0) ||
		SpeakerControl(0, "media_player.study", rev1, scope, 2, SpeakerJoin, 0) ||
		SpeakerControl(0, libraryPlayer, rev2, scope, 2, SpeakerJoin, 0) ||
		SpeakerControl(0, libraryPlayer, rev1, 0, 2, SpeakerJoin, 0) {
		t.Fatal("wrong frame accepted")
	}
	for _, bad := range []struct {
		index  int
		action SpeakerAction
		level  int
	}{
		{-1, SpeakerVolume, 3}, {3, SpeakerPick, 0}, {0, SpeakerJoin, 0}, {2, SpeakerPick, 0}, {2, SpeakerLeave, 0}, {0, SpeakerPick, 0}, {2, SpeakerVolume, 50}, {1, SpeakerVolume, -1}, {1, SpeakerVolume, 101}, {1, SpeakerVolume, 56}, {2, SpeakerJoin, 3}, {2, 0, 0},
	} {
		if SpeakerControl(0, libraryPlayer, rev1, scope, bad.index, bad.action, bad.level) {
			t.Fatalf("wrong operation %+v", bad)
		}
	}
	s.recv.manager.seen = time.Now().Add(-2 * managerGrace)
	check(s)
	if len(direct()) != 0 {
		t.Fatal("unexpected direct services")
	}
}

func TestTesseraSpeakerStaleRows(t *testing.T) {
	managerPeer(t)
	defer component.Fire.Listen(func(e component.Event) { t.Errorf("unexpected manager callback %s", e.Name) })()
	var state map[string]any
	if json.Unmarshal([]byte("{"+speakerPacket+"}"), &state) != nil {
		t.Fatal("malformed test player")
	}
	delete(state, "o")
	b, _ := json.Marshal(state)
	body := string(b[1 : len(b)-1])
	for _, msg := range []string{
		`"op":"state","i":0,` + strings.Replace(body, `"Patio"`, `"Desk"`, 1),
		`"op":"state","i":0,"entity":"media_player.den","state":"idle"`,
		`"op":"begin","inbox":"text.synthetic_tile_settings","pages":1,"tiles":1,"home":0,"keepalive":120`,
	} {
		s := inputFixture(t, true, speakerPacket)
		scope := playerDetails(t).Outputs.Scope
		if s.recv.Receive(packet(5, rev1, msg)).Status != StatusSynced {
			t.Fatal("update rejected")
		}
		if SpeakerControl(0, libraryPlayer, rev1, scope, 2, SpeakerJoin, 0) || PlayerControl(0, libraryPlayer, rev1, scope, "source", 1) {
			t.Fatal("stale choice accepted")
		}
	}
}

func TestTesseraSpeakerInputRoute(t *testing.T) {
	managerPeer(t)
	defer component.Fire.Listen(func(e component.Event) { t.Errorf("input sent to manager: %s", e.Name) })()
	got := calls(t)
	inputFixture(t, true, speakerPacket)
	c := playerDetails(t).Controls
	c.Sources[1] = "Study"
	if PlayerControl(0, libraryPlayer, rev1, c.Scope, "source", 2) || !PlayerControl(0, libraryPlayer, rev1, c.Scope, "source", 1) {
		t.Fatal("wrong input controls")
	}
	if len(got()) != 1 || got()[0].Service != "media_player.select_source" || !got()[0].Secret || !maps.Equal(got()[0].Data, map[string]string{"entity_id": libraryPlayer, "source": "HDMI"}) {
		t.Fatal("input used another destination")
	}
}
