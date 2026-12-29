//go:build !dot && !spot

package tessera

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const speakerPacket = `"entity":"media_player.den","state":"playing","a":{"supported_features":851967,"volume_level":0.31,"media_title":"Paper cranes"},"o":{"size":"full"},"x":{"dur":200,"pos":44,"artist":"Lake","pic":"abc123abc1","sh":1,"rp":"all","lb":1,"so":"Den + 1","sl":["Den","Study","Patio"],"sf":[3,3,2],"sv":[31,56,-1],"in":["Aux","HDMI"],"ic":"Aux"}`

func TestTesseraGroupPlayerUsesInputs(t *testing.T) {
	managerPeer(t)
	inputFixture(t, true, speakerPacket)
	c := playerDetails(t).Controls
	if !c.Seek || c.Repeat != "all" || !c.HasShuffle || c.Source != "Aux" || len(c.Sources) != 2 || c.Sources[1] != "HDMI" {
		t.Fatalf("group replaced controls or inputs: %+v", c)
	}
}

func TestTesseraFollowedPlayerHasNoDirectControls(t *testing.T) {
	managerPeer(t)
	direct := calls(t)
	for _, endpoint := range []string{`"media_player.study"`, `"media_player.all"`, `"media_player.den"`, `"light.den"`, `null`} {
		packet := strings.Replace(speakerPacket, `"lb":1`, `"lb":1,"ct":`+endpoint, 1)
		inputFixture(t, true, packet)
		p, ok := CurrentPlayer(0, libraryPlayer, rev1)
		if !ok || p.Media.Title != "Paper cranes" || p.Media.Artist != "Lake" || p.Media.Position != 44 {
			t.Fatal("lost followed state")
		}
		if !p.NoInline || !p.Media.Following || p.Media.Controls != nil || p.Media.Play || p.Media.Next || p.Media.Previous || p.Volume >= 0 || len(p.Controls) > 0 || p.Cover != "" || MediaKeys(0, libraryPlayer, "play") {
			t.Fatalf("direct controls on %s", endpoint)
		}
		if (PlayerBrowser(0, libraryPlayer, rev1) != nil) != (endpoint == `"media_player.study"`) {
			t.Fatalf("library with ambiguous followed output %s", endpoint)
		}
		Adjust(0, libraryPlayer, "volume", 55)
	}
	if len(direct()) != 0 {
		t.Fatal("sent a service to the wrong player")
	}
}

func TestTesseraSpeakerReport(t *testing.T) {
	managerPeer(t)
	s := inputFixture(t, true, speakerPacket)
	menu := playerDetails(t).Outputs
	if menu == nil || menu.Scope == 0 || menu.Title != "Den + 1" || len(menu.Rows) != 3 ||
		menu.Rows[0] != (Speaker{Name: "Den", Active: true, Level: 31, Change: SpeakerLeave}) ||
		menu.Rows[1] != (Speaker{Name: "Study", Active: true, Level: 56, Change: SpeakerLeave}) ||
		menu.Rows[2] != (Speaker{Name: "Patio", Level: -1, Change: SpeakerJoin}) {
		t.Fatalf("wrong manager choices: %+v", menu)
	}
	menu.Rows[0].Name = "Overwritten"
	if playerDetails(t).Outputs.Rows[0].Name != "Den" {
		t.Fatal("public row alias")
	}
	for _, obj := range []any{s.recv.Layout(), s.recv.active.forDisk(), s.View(time.Now())} {
		wire, err := json.Marshal(obj)
		if err != nil || strings.Contains(string(wire), "Study") || strings.Contains(string(wire), "HDMI") {
			t.Fatal("serialized manager rows")
		}
	}
	if !strings.Contains(string(s.recv.Layout().Tiles[0].X), "Lake") {
		t.Fatal("other metadata removed")
	}
}

func TestTesseraSpeakerNamesAndFlags(t *testing.T) {
	managerPeer(t)
	for _, tc := range []struct{ from, to string }{
		{`"Study"`, `"den"`}, {`"Study"`, `"Ｄｅｎ"`}, {`"Study"`, `"{{ danger }}"`}, {`"Study"`, `"Entry\u202ehidden"`},
		{`"Study"`, `"` + strings.Repeat("x", 45) + `"`},
		{`[3,3,2]`, `[3,null,2]`}, {`[3,3,2]`, `[3,4,2]`}, {`[3,3,2]`, `[3,3]`},
		{`[31,56,-1]`, `[31,56]`}, {`[31,56,-1]`, `[31,-2,-1]`}, {`[31,56,-1]`, `[31,56,10]`},
		{`[31,56,-1]`, `[31,null,-1]`}, {`[31,56,-1]`, `[31,101,-1]`},
	} {
		inputFixture(t, true, strings.Replace(speakerPacket, tc.from, tc.to, 1))
		p, ok := CurrentPlayer(0, libraryPlayer, rev1)
		if !ok || p.Media.Outputs != nil && len(p.Media.Outputs.Rows) != 0 || p.Media.Controls != nil && p.Media.Controls.Source == "Den + 1" {
			t.Fatalf("ambiguous report %v", tc)
		}
	}
	body := strings.Replace(speakerPacket, `,"sv":[31,56,-1]`, "", 1)
	inputFixture(t, true, strings.Replace(body, `[3,3,2]`, `[1,0,2]`, 1))
	m := playerDetails(t).Outputs
	if m.Rows[0].Change != 0 || m.Rows[1].Change != SpeakerPick || m.Rows[0].Level != -1 {
		t.Fatal(m)
	}
	inputFixture(t, true, strings.Replace(body, `[3,3,2]`, `[3,2,2]`, 1))
	if playerDetails(t).Outputs.Rows[0].Change != 0 {
		t.Fatal("last speaker can leave")
	}
	inputFixture(t, true, strings.Replace(speakerPacket, `"HDMI"`, `"aux"`, 1))
	p := playerDetails(t)
	if p.Outputs == nil || len(p.Controls.Sources) != 0 {
		t.Fatal("ambiguous input affected speakers or remained actionable")
	}
}

func TestTesseraSpeakerFollowedUpdates(t *testing.T) {
	managerPeer(t)
	followed := strings.Replace(speakerPacket, `"lb":1`, `"lb":1,"ct":"media_player.receiver"`, 1)
	s := inputFixture(t, true, followed)
	p, ok := CurrentPlayer(0, libraryPlayer, rev1)
	if !ok || p.Media.Outputs == nil || !p.Media.Following || !s.recv.Layout().Tiles[0].following {
		t.Fatal("lost readout")
	}
	copied, _ := json.Marshal(s.recv.Layout())
	if strings.Contains(string(copied), "media_player.receiver") {
		t.Fatal("disclosed endpoint")
	}
	tp := s.recv.active.Tiles[0]
	tp.instrument = &instrumentLink{peer: peerEpoch(), grant: 1, scope: 2}
	tp.grant = 1
	if tp.instrumentOf(tileOptions(tp), p) != nil || plan(tp, options{Tap: "toggle"}).active() {
		t.Fatal("other direct player controls available")
	}
	if s.recv.Receive(packet(5, rev1, `"op":"state","i":0,"state":"paused","x":{"pos":25}`)).Status != StatusSynced {
		t.Fatal("partial state")
	}
	p, ok = CurrentPlayer(0, libraryPlayer, rev1)
	if !ok || p.Media.Outputs != nil || !p.Media.Following || p.Volume >= 0 || p.Media.Play {
		t.Fatal("partial report rearmed actions")
	}
	full, _, _ := strings.Cut(speakerPacket, `,"o":`)
	if s.recv.Receive(packet(6, rev1, `"op":"state","i":0,`+full)).Status != StatusSynced {
		t.Fatal("complete state")
	}
	p, ok = CurrentPlayer(0, libraryPlayer, rev1)
	if !ok || p.Media.Following || p.Volume < 0 || !p.Media.Play || p.Media.Outputs != nil {
		t.Fatal("new full local report did not restore the tile")
	}
}
