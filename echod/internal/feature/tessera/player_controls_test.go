//go:build !dot && !spot

package tessera

import (
	"image/color"
	"strings"
	"testing"
	"time"
)

const playerWire = `"entity":"media_player.den","state":"playing","a":{"volume_level":0.36,"media_title":"Night Passage","supported_features":444471},"x":{"artist":"June Vale","album":"Meridian","dur":240,"pos":72,"pic":"abc123abc1","so":"Speaker","sl":["Speaker","TV input","Bluetooth"],"sh":0,"rp":"off","g":"112645,112645","lb":1}`

func playerDetails(t *testing.T) *Playback {
	t.Helper()
	p, ok := CurrentPlayer(0, libraryPlayer, rev1)
	if !ok || p.Media == nil || p.Media.Controls == nil {
		t.Fatal("no live player controls")
	}
	return p.Media
}

func TestTesseraPlayerBoundCommands(t *testing.T) {
	keyedLampPeer(t, 1)
	got := calls(t)
	inputFixture(t, true, playerWire)
	p := playerDetails(t)
	c := p.Controls
	if p.Tint[0] != (color.RGBA{R: 17, G: 38, B: 69, A: 255}) || p.Tint[1] != p.Tint[0] || !c.Seek || c.Step || c.Shuffle || !c.HasShuffle || c.Repeat != "off" || c.Source != "Speaker" || len(c.Sources) != 3 || p.Album != "Meridian" || p.Artist != "June Vale" {
		t.Fatal(p, c)
	}
	for _, tc := range []struct {
		key   string
		value int
	}{{"seek", -1}, {"seek", 241}, {"source", 0}, {"source", 3}, {"source", -1}, {"volume_up", 0}, {"play_media", 1}, {"", 0}} {
		if PlayerControl(0, libraryPlayer, rev1, c.Scope, tc.key, tc.value) {
			t.Fatalf("unexpected command %s", tc.key)
		}
	}
	if PlayerControl(0, libraryPlayer, "old", c.Scope, "shuffle", 0) || PlayerControl(0, "media_player.kitchen", rev1, c.Scope, "shuffle", 0) || PlayerControl(1, libraryPlayer, rev1, c.Scope, "shuffle", 0) || PlayerControl(0, libraryPlayer, rev1, 0, "shuffle", 0) || len(got()) != 0 {
		t.Fatal("player identity bypass")
	}
	c.Sources[2] = "edited"
	for i, tc := range []struct {
		key                           string
		value                         int
		action, field, data, template string
	}{
		{"seek", 128, "media_seek", "seek_position", "", "{{ 128 }}"},
		{"shuffle", 0, "shuffle_set", "shuffle", "", "{{ true }}"},
		{"repeat", 0, "repeat_set", "repeat", "all", ""},
		{"source", 2, "select_source", "source", "Bluetooth", ""},
	} {
		if !PlayerControl(0, libraryPlayer, rev1, c.Scope, tc.key, tc.value) || len(got()) != i+1 {
			t.Fatal(tc.key)
		}
		cmd := got()[i]
		if !cmd.Secret || cmd.Reply == nil || cmd.Service != "media_player."+tc.action || cmd.Data["entity_id"] != libraryPlayer || cmd.Data[tc.field] != tc.data || cmd.Templates[tc.field] != tc.template {
			t.Fatalf("misdirected %s", tc.key)
		}
	}
}
func TestTesseraPlayerStatusLimits(t *testing.T) {
	keyedLampPeer(t, 1)
	got := calls(t)
	for _, tc := range []struct{ replace, with string }{
		{`444471`, `1`}, {`444471`, `2.01`}, {`"dur":240`, `"dur":10000001`}, {`"pos":72`, `"pos":-1`}, {`"pos":72`, `"pos":241`}, {`"pos":72`, `"pos":null`}, {`"pos":72`, `"pos":2.5`}, {`"supported_features"`, `"mf"`},
	} {
		body := strings.Replace(playerWire, tc.replace, tc.with, 1)
		inputFixture(t, true, body)
		p, ok := CurrentPlayer(0, libraryPlayer, rev1)
		if !ok || p.Media.Controls != nil && p.Media.Controls.Seek {
			t.Fatal(tc)
		}
	}
	for _, tc := range []struct{ from, to, expect string }{
		{"off", "all", "one"}, {"off", "one", "off"},
	} {
		inputFixture(t, true, strings.Replace(playerWire, tc.from, tc.to, 1))
		c := playerDetails(t).Controls
		if !PlayerControl(0, libraryPlayer, rev1, c.Scope, "repeat", 0) || got()[len(got())-1].Data["repeat"] != tc.expect {
			t.Fatal(tc)
		}
	}
	inputFixture(t, true, strings.Replace(playerWire, "444471", "1024", 1))
	c := playerDetails(t).Controls
	if !c.Step || c.Seek || c.HasShuffle || c.Repeat != "" || c.Source != "" {
		t.Fatal(c)
	}
	for _, cmd := range []string{"volume_down", "volume_up"} {
		if !PlayerControl(0, libraryPlayer, rev1, c.Scope, cmd, 0) || got()[len(got())-1].Service != "media_player."+cmd {
			t.Fatal(cmd)
		}
	}
	for _, invalid := range []string{"-", "ffaaee", "001122,0011gg", "112233,4455667", "#112233,445566"} {
		if playerTint(invalid) != ([2]color.RGBA{}) {
			t.Fatalf("malformed tint %q", invalid)
		}
	}
}

func TestTesseraPlayerSourceIdentity(t *testing.T) {
	names := func(s string) map[string]any { return map[string]any{"so": "Speaker", "sl": []any{"Speaker", s}} }
	for _, valid := range []string{"TV input", "レコード", "Nächte", "📻 radio", strings.Repeat("A", 44)} {
		if got, list := playerSources(names(valid)); got != "Speaker" || len(list) != 2 || list[1] != valid {
			t.Fatalf("missing %q", valid)
		}
	}
	for _, bad := range []string{"", "speaker", "ＳＰＥＡＫＥＲ", "input\nother", "Foo  bar", " Foo", "{{x}}", "TV\u202e", "http://outside", strings.Repeat("a", 45), strings.Repeat("a", 46), strings.Repeat("a", 47), strings.Repeat("📻", 12), strings.Repeat("A", 49)} {
		if _, list := playerSources(names(bad)); list != nil {
			t.Fatalf("ambiguous %q", bad)
		}
	}
	for _, x := range []map[string]any{
		{"sl": []any{"aux", "TV"}}, {"so": "aux", "sl": []any{"aux", 1}}, {"so": "aux", "sl": []any{"aux"}}, {"so": "other", "sl": []any{"aux", "TV"}},
		{"so": "aux", "sl": []any{"aux", "Café", "Cafe\u0301"}}, {"so": "aux", "sl": []any{"aux", "TV", "TV"}},
	} {
		if _, list := playerSources(x); list != nil {
			t.Fatal("ambiguous selection")
		}
	}
}

func TestTesseraPlayerRejectsRedirectionAndStaleRelease(t *testing.T) {
	leave := keyedLampPeer(t, 1)
	got := calls(t)
	for _, extra := range []string{`"ct":"media_player.else"`, `"in":["one"]`, `"ic":0`, `"sf":1`, `"sv":0`, `"mf":444471`} {
		body := strings.Replace(playerWire, `"sh":0`, extra, 1)
		if strings.HasPrefix(extra, `"mf"`) {
			body = strings.Replace(body, `"supported_features":444471`, `"supported_features":1`, 1)
		}
		inputFixture(t, true, body)
		p, ok := CurrentPlayer(0, libraryPlayer, rev1)
		if !ok || p.Media.Controls != nil {
			t.Fatal(extra)
		}
	}
	inputFixture(t, false, playerWire)
	if p, ok := CurrentPlayer(0, libraryPlayer, rev1); !ok || p.Media.Controls != nil || !p.Media.Play || p.Volume != .36 {
		t.Fatal("legacy transport unavailable")
	}
	for _, options := range []string{`{"tap":"none"}`, `{"tap":"toggle"}`, `{"display":"watch"}`, `{"display":"favorite"}`} {
		inputFixture(t, true, playerWire+`,"o":`+options)
		if p, ok := CurrentPlayer(0, libraryPlayer, rev1); ok && p.Media.Controls != nil {
			t.Fatal(options)
		}
	}
	s := inputFixture(t, true, playerWire)
	c := playerDetails(t).Controls
	if copy := s.recv.active.forDisk().Tiles[0]; copy.playerFrame != 0 || copy.X != nil || copy.A != nil {
		t.Fatal("player frame saved")
	}
	for i, body := range []string{strings.Replace(playerWire, "Night Passage", "Different track", 1), `"entity":"media_player.den","state":"playing"`} {
		if status := s.recv.Receive(packet(i+5, rev1, `"op":"state","i":0,`+body)).Status; status != StatusSynced {
			t.Fatal(status)
		}
		if PlayerControl(0, libraryPlayer, rev1, c.Scope, "seek", 115) || PlayerControl(0, libraryPlayer, rev1, c.Scope, "source", 2) {
			t.Fatal("stale release")
		}
		if i == 0 {
			c = playerDetails(t).Controls
		} else if p, _ := CurrentPlayer(0, libraryPlayer, rev1); p.Media.Controls != nil {
			t.Fatal("partial state retained controls")
		}
	}
	s = inputFixture(t, true, playerWire)
	c = playerDetails(t).Controls
	s.recv.mu.Lock()
	s.recv.manager.seen = time.Now().Add(-2 * managerGrace)
	s.recv.mu.Unlock()
	if PlayerControl(0, libraryPlayer, rev1, c.Scope, "seek", 115) {
		t.Fatal("expired grant")
	}
	inputFixture(t, true, playerWire)
	c = playerDetails(t).Controls
	leave()
	keyedLampPeer(t, 1)
	if PlayerControl(0, libraryPlayer, rev1, c.Scope, "seek", 115) || len(got()) != 0 {
		t.Fatal("routed to replacement peer")
	}
}
