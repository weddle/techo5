//go:build !dot && !spot

package tessera

import (
	"fmt"
	"strings"
	"testing"
)

func TestTesseraPlayerPower(t *testing.T) {
	keyedLampPeer(t, 1)
	got := calls(t)
	for _, tc := range []struct {
		state, extra string
		flags        int
		on, off      bool
	}{
		{"playing", "", 384, false, true}, {"idle", "", 384, false, true}, {"paused", "", 384, false, true},
		{"on", "", 384, false, true}, {"buffering", "", 384, false, true},
		{"off", "", 384, true, false}, {"standby", "", 384, true, false},
		{"playing", "", 128, false, false}, {"off", "", 256, false, false},
		{"unknown", "", 384, false, false}, {"unavailable", "", 384, false, false},
		{"idle", `,"assumed_state":true`, 384, true, true},
		{"off", `,"assumed_state":true`, 256, false, true},
		{"idle", `,"assumed_state":true`, 128, true, false},
		{"playing", `,"assumed_state":"true"`, 384, false, false},
	} {
		body := fmt.Sprintf(`"entity":"media_player.den","state":%q,"a":{"supported_features":%d%s}`, tc.state, tc.flags, tc.extra)
		s := inputFixture(t, true, body)
		frame := s.recv.active.Tiles[0].playerFrame
		for key, want := range map[string]bool{"turn_on": tc.on, "turn_off": tc.off} {
			n := len(got())
			if PlayerControl(0, libraryPlayer, rev1, frame, key, 0) != want || (len(got()) != n) != want {
				t.Errorf("%+v: wrong power authority for %s", tc, key)
				continue
			}
			if want {
				c := got()[n]
				if c.Service != "media_player."+key || !c.Secret || c.Reply == nil || c.Data["entity_id"] != libraryPlayer || len(c.Data) != 1 || len(c.Templates) != 0 {
					t.Fatal("power command left player scope")
				}
			}
		}
	}
}

func TestTesseraPlayerPowerAuthority(t *testing.T) {
	keyedLampPeer(t, 1)
	got := calls(t)
	const body = `"entity":"media_player.den","state":"off","a":{"supported_features":128}`
	send := func(scope uint64) bool { return PlayerControl(0, libraryPlayer, rev1, scope, "turn_on", 0) }
	for _, o := range []string{`"tap":"none"`, `"tap":"toggle"`, `"tap":"action","act":{"s":"media_player.turn_off"}`, `"ask":true`, `"display":"favorite"`, `"display":"watch"`, `"bh":"e","bk":"5"`} {
		s := inputFixture(t, true, body+`,"o":{`+o+`}`)
		if send(s.recv.active.Tiles[0].playerFrame) {
			t.Errorf("power on protected player %s", o)
		}
	}
	for _, bad := range []string{body + `,"x":{"ct":"media_player.studio"}`, strings.Replace(body, "supported_features", "mf", 1), strings.Replace(body, "128", "128.5", 1)} {
		s := inputFixture(t, true, bad)
		if send(s.recv.active.Tiles[0].playerFrame) {
			t.Fatal("wrong player or malformed features")
		}
	}
	unlinked := inputFixture(t, false, body)
	if send(unlinked.recv.active.Tiles[0].playerFrame) {
		t.Fatal("without manager grant")
	}
	s := inputFixture(t, true, body)
	scope := s.recv.active.Tiles[0].playerFrame
	if PlayerControl(0, libraryPlayer, "different", scope, "turn_on", 0) || PlayerControl(0, libraryPlayer, rev1, scope, "turn_on", 1) || PlayerControl(0, libraryPlayer, rev1, scope, "toggle", 0) {
		t.Fatal("wrong scope, value or inferred toggle")
	}
	if s.recv.Receive(packet(5, rev1, `"op":"state","i":0,`+body)).Status != StatusSynced || send(scope) || len(got()) != 0 {
		t.Fatal("outdated power control")
	}
}

func TestTesseraPlayerDormant(t *testing.T) {
	keyedLampPeer(t, 1)
	for _, state := range []string{"off", "standby", "unknown"} {
		body := strings.Replace(speakerPacket, "playing", state, 1)
		inputFixture(t, true, body)
		p, ok := CurrentPlayer(0, libraryPlayer, rev1)
		if !ok || p.Volume >= 0 || p.Media.Play || p.Media.Previous || p.Media.Next || p.Cover != "" || p.Media.Title != "" || MediaKeys(0, libraryPlayer, "play") {
			t.Errorf("%s inherited track or direct controls", state)
		}
	}
}

func TestTesseraPlayerReportedFeatures(t *testing.T) {
	keyedLampPeer(t, 1)
	for _, flags := range []string{"", `,"supported_features":null`, `,"supported_features":"53"`, `,"supported_features":53.5`, `,"supported_features":-1`, `,"mf":53`} {
		raw := `"entity":"media_player.den","state":"playing","a":{"volume_level":0.31` + flags + `},"o":{"controls":"volume_playback"}`
		inputFixture(t, true, raw)
		p, ok := CurrentPlayer(0, libraryPlayer, rev1)
		if !ok || p.Media.Play || p.Media.Previous || p.Media.Next || p.Volume >= 0 || p.Media.Controls != nil || MediaKeys(0, libraryPlayer, "prev") {
			t.Errorf("invalid report %s enabled controls", flags)
		}
	}
}

func TestTesseraPlayerTileKeys(t *testing.T) {
	keyedLampPeer(t, 1)
	got := calls(t)
	const active = `"entity":"media_player.den","state":"playing","a":{"supported_features":1416,"is_volume_muted":false}`
	for _, tc := range []struct {
		o             string
		power, volume bool
	}{
		{`{}`, false, false}, {`{"controls":"none","size":"full"}`, false, false}, {`{"size":"full"}`, true, true},
		{`{"controls":"playback"}`, true, false}, {`{"controls":"volume"}`, true, true},
		{`{"controls":"volume_playback"}`, true, true}, {`{"tap":"none","controls":"volume"}`, false, false},
		{`{"tap":"toggle","controls":"volume"}`, false, false}, {`{"controls":"volume","inline":"none"}`, false, false},
	} {
		s := inputFixture(t, true, active+`,"o":`+tc.o)
		scope := s.recv.active.Tiles[0].playerFrame
		for _, key := range []struct {
			action  string
			want    bool
			service string
		}{
			{"turn_off", tc.power, "turn_off"}, {"turn_on", false, ""}, {"mute", tc.volume, "volume_mute"}, {"unmute", false, ""}, {"volume_down", tc.volume, "volume_down"}, {"volume_up", tc.volume, "volume_up"}, {"source", false, ""},
		} {
			n := len(got())
			if PlayerControl(0, libraryPlayer, rev1, scope, "tile:"+key.action, 0) != key.want || (len(got()) > n) != key.want {
				t.Errorf("%s: unexpected authority for %s", tc.o, key.action)
				continue
			}
			if key.want {
				c := got()[n]
				if c.Data["entity_id"] != libraryPlayer || c.Service != "media_player."+key.service || key.action == "mute" && c.Templates["is_volume_muted"] != "{{ true }}" {
					t.Fatal("misdirected tile key")
				}
			}
		}
	}
}

func TestTesseraPlayerTileUnmute(t *testing.T) {
	keyedLampPeer(t, 1)
	got := calls(t)
	const muted = `"entity":"media_player.den","state":"paused","a":{"supported_features":8,"is_volume_muted":true}`
	s := inputFixture(t, true, muted+`,"o":{"controls":"volume"}`)
	scope := playerDetails(t).Controls.Scope
	send := func() bool { return PlayerControl(0, libraryPlayer, rev1, scope, "tile:unmute", 0) }
	if !send() || len(got()) != 1 || got()[0].Templates["is_volume_muted"] != "{{ false }}" {
		t.Fatal("unmute missing")
	}
	if s.recv.Receive(packet(5, rev1, `"op":"state","i":0,`+muted)).Status != StatusSynced || send() || len(got()) != 1 {
		t.Fatal("stale unmute accepted")
	}
}
