//go:build !dot && !spot

package tessera

import (
	"strings"
	"testing"
)

func TestTesseraPlayerMute(t *testing.T) {
	leave := keyedLampPeer(t, 1)
	got := calls(t)
	const ready = `"entity":"media_player.den","state":"playing","a":{"supported_features":8,"volume_level":0.0,"is_volume_muted":false}`
	const muted = `"entity":"media_player.den","state":"paused","a":{"supported_features":8,"volume_level":0.6,"is_volume_muted":true}`
	s := inputFixture(t, true, ready)
	p := playerDetails(t)
	scope := p.Controls.Scope
	if p.Muted || !p.Controls.HasMute {
		t.Fatal("silence is independent of mute")
	}
	send := func(scope uint64, target int) bool {
		return PlayerControl(0, libraryPlayer, rev1, scope, "mute", target)
	}
	if send(scope, 0) || send(scope, 2) || send(scope, -1) || PlayerControl(0, "media_player.office", rev1, scope, "mute", 1) || len(got()) != 0 {
		t.Fatal("invalid or redundant request accepted")
	}
	if !send(scope, 1) {
		t.Fatal("mute missing")
	}
	if a := s.recv.Receive(packet(5, rev1, `"op":"state","i":0,`+muted)); a.Status != StatusSynced {
		t.Fatal(a.Status)
	}
	after := playerDetails(t)
	if !after.Muted || !after.Controls.HasMute || send(scope, 1) || !send(after.Controls.Scope, 0) {
		t.Fatal("stale or unmute")
	}
	leave()
	keyedLampPeer(t, 2)
	if send(after.Controls.Scope, 0) || len(got()) != 2 {
		t.Fatal("reconnected speaker accepted a stale request")
	}
	for i, want := range []string{"{{ true }}", "{{ false }}"} {
		c := got()[i]
		if c.Service != "media_player.volume_mute" || c.Data["entity_id"] != libraryPlayer || c.Templates["is_volume_muted"] != want || len(c.Data) != 1 || len(c.Templates) != 1 || !c.Secret || c.Reply == nil {
			t.Fatal("unexpected mute parameters")
		}
	}
}

func TestTesseraPlayerMuteNeedsCurrentBoolean(t *testing.T) {
	keyedLampPeer(t, 1)
	got := calls(t)
	const body = `"entity":"media_player.den","state":"playing","a":{"supported_features":1032,"is_volume_muted":true}`
	for _, tc := range []struct{ old, replacement string }{
		{`,"is_volume_muted":true`, ``}, {`true`, `null`}, {`true`, `1`}, {`true`, `"true"`},
		{`1032`, `1024`}, {`1032`, `1032.5`}, {`"supported_features":1032`, `"mf":1032`},
		{"playing", "unavailable"}, {"playing", "off"}, {"playing", "standby"}, {"playing", "unknown"},
	} {
		s := inputFixture(t, true, strings.Replace(body, tc.old, tc.replacement, 1))
		if p, ok := CurrentPlayer(0, libraryPlayer, rev1); ok && p.Media.Controls != nil && p.Media.Controls.HasMute {
			t.Fatal("unexpected control", tc)
		}
		if PlayerControl(0, libraryPlayer, rev1, s.recv.active.Tiles[0].playerFrame, "mute", 0) {
			t.Fatal("unexpected command", tc)
		}
	}
	s := inputFixture(t, false, body)
	if PlayerControl(0, libraryPlayer, rev1, s.recv.active.Tiles[0].playerFrame, "mute", 0) || len(got()) != 0 {
		t.Fatal("missing grant")
	}
}
