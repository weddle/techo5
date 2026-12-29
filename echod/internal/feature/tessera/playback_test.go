package tessera

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func TestTesseraPlaybackMetadata(t *testing.T) {
	tile := Tile{Entity: "media_player.one", State: "playing", A: json.RawMessage(`{"media_title":"One · Two","volume_level":0.4,"supported_features":21}`), X: json.RawMessage(`{"artist":"Three","album":"Four","dur":85,"pos":30,"at":100}`)}
	p := describe(tile, options{Size: "full"}, "")
	if p.Media == nil || p.Media.Title != "One · Two" || p.Media.Artist != "Three" || p.Media.Album != "Four" || !p.Media.Play || !p.Media.Previous || p.Media.Next || !slices.Contains(p.Controls, "volume") || !slices.Contains(p.Controls, "playback") {
		t.Fatalf("player %+v, controls %v", p.Media, p.Controls)
	}
	for _, tc := range []struct {
		at      int64
		playing bool
		want    int
	}{{90, true, 30}, {110, true, 40}, {500, true, 85}, {500, false, 30}} {
		if got, ok := p.Media.Elapsed(time.Unix(tc.at, 0), tc.playing); !ok || got != tc.want {
			t.Fatalf("elapsed %d %t = %d %t", tc.at, tc.playing, got, ok)
		}
	}
	tile.State = "paused"
	p = describe(tile, options{Size: "square", Controls: "volume_playback"}, "")
	if p.Media.Play {
		t.Error("offered play to a pause-only device")
	}
	tile.X = nil
	p = describe(tile, options{Size: "full", Tap: "none"}, "")
	if _, ok := p.Media.Elapsed(time.Now(), false); ok || len(p.Controls) > 0 {
		t.Fatalf("inferred position or enabled a passive control %+v", p)
	}
	for _, display := range []string{"watch", "favorite"} {
		if got := describe(tile, options{Display: display, Size: "full"}, ""); got.Media != nil || len(got.Controls) > 0 {
			t.Errorf("implicit transport on %s", display)
		}
	}
	tile.State = "unavailable"
	p = describe(tile, options{Size: "full"}, "")
	if p.Media != nil || len(p.Controls) > 0 {
		t.Errorf("stale playback on unavailable player")
	}
}

func TestTesseraPlaybackWatch(t *testing.T) {
	tile := Tile{Entity: "media_player.den", State: "playing", A: json.RawMessage(`{"media_title":"Dawn"}`), X: json.RawMessage(`{"artist":"June","s":"Radio"}`)}
	o := options{Display: "watch", Size: "square"}
	for _, tc := range []struct{ state, sub, lang, want string }{
		{"playing", "", "", "Playing"},
		{"paused", "auto", "de", "Pausiert"},
		{"unknown", "", "", "—"},
		{"unavailable", "text:Custom", "", "Unavailable"},
		{"playing", "none", "", ""},
		{"playing", "text:Custom", "", "Custom"},
		{"playing", "attr:source", "", "Radio"},
	} {
		current := tile
		current.State, o.Sub = tc.state, tc.sub
		p := describe(current, o, tc.lang)
		if p.Value != tc.want || p.Media != nil || len(p.Controls) != 0 {
			t.Errorf("Watch %s sub %q: got %q, want %q without controls, player %v controls %v", tc.state, tc.sub, p.Value, tc.want, p.Media, p.Controls)
		}
	}
	o.Sub, o.Tap = "", "none"
	paused := pending{state: "paused"}.over(tile)
	if p := describe(paused, o, ""); p.Value != "Paused" || !p.Passive || p.Taps {
		t.Errorf("passive Watch in transition: value %q passive %v taps %v", p.Value, p.Passive, p.Taps)
	}
	if p := describe(tile, options{}, ""); p.Value != "Dawn · June" {
		t.Errorf("ordinary player lost its track line: %q", p.Value)
	}
}

func TestTesseraPlaybackFullCover(t *testing.T) {
	tile := Tile{Entity: "media_player.den", Slot: new(int), grant: 1, State: "playing", A: json.RawMessage(`{"media_title":"One","volume_level":0.5,"supported_features":53}`)}
	for _, tc := range []struct {
		extra string
		want  []string
	}{
		{"", []string{"playback", "volume"}},
		{`,"tap":"detail"`, []string{"playback", "volume"}},
		{`,"controls":"volume"`, []string{"volume"}},
		{`,"controls":"playback"`, []string{"playback"}},
		{`,"controls":"volume_playback"`, []string{"volume", "playback"}},
		{`,"controls":"none"`, nil},
		{`,"controls":"other"`, nil},
		{`,"inline":"slider"`, nil},
		{`,"tap":"toggle"`, nil},
		{`,"tap":"none"`, nil},
		{`,"tap":"none","controls":"volume_playback"`, nil},
		{`,"tap":"action","act":{"s":"media_player.turn_off"}`, nil},
		{`,"act":{"s":"media_player.turn_off"}`, nil},
		{`,"ask":true`, nil},
		{`,"bt":"e","bk":"0"`, nil},
		{`,"bh":"e","bk":"0"`, nil},
	} {
		tile.O = json.RawMessage(`{"display":"cover","size":"full"` + tc.extra + `}`)
		p := describe(tile, tileOptions(tile), "")
		if !slices.Equal(p.Controls, tc.want) {
			t.Errorf("%s gave %v, want %v", tile.O, p.Controls, tc.want)
		}
	}
	for _, display := range []string{"", "standard", "cover"} {
		o := options{Size: "full", Display: display}
		for _, state := range []string{"playing", "off", "standby", "unknown", "unavailable", ""} {
			tile.State = state
			p := describe(tile, o, "")
			if (len(p.Controls) > 0) != (state == "playing") {
				t.Fatalf("%q player in state %q offered %v", display, state, p.Controls)
			}
		}
	}
	tile.State = "paused"
	tile.A = json.RawMessage(`{"volume_level":0.5,"supported_features":16}`)
	o := options{Size: "full", Display: "cover"}
	if p := describe(tile, o, ""); p.Volume >= 0 || p.Media.Play || p.Media.Next || !p.Media.Previous {
		t.Fatal("ignored playback capabilities")
	}
	tile.Entity = "media_player.all"
	if p := describe(tile, o, ""); len(p.Controls) != 0 {
		t.Fatal("offered a broadcast control")
	}
}

func TestTesseraPlaybackUntimed(t *testing.T) {
	managerPeer(t)
	r, _ := newTestReceiver(t)
	hello(t, r)
	messages := layoutMessages(rev1)
	messages[3] = packet(4, rev1, `"op":"tile","i":0,"slot":0,"entity":"media_player.den","name":"Den","state":"playing","a":{"media_title":"Dawn","device_class":"speaker"}`)
	for _, message := range messages {
		r.Receive(message)
	}
	s := newScreen(r, grid{columns: 4, rows: 3})
	seq := len(messages)
	send := func(state, attributes, extra string) {
		t.Helper()
		seq++
		body := `"op":"state","i":0,"entity":"media_player.den","state":"` + state + `","a":{` + attributes + `},"x":{` + extra + `}`
		if answer := r.Receive(packet(seq, rev1, body)); answer.Status != StatusSynced {
			t.Fatal(answer.Status)
		}
	}
	at := r.active.Tiles[0].untimedAt
	later := at.Add(2 * time.Second)
	shows := func(now time.Time) bool { return s.View(now).Pages[0].Tiles[0].Media.Untimed(now) }
	if at.IsZero() || shows(later.Add(-time.Millisecond)) || !shows(later) || shows(r.feed.until) {
		t.Fatal("untimed status ignored metadata grace or feed expiry")
	}
	send("playing", `"media_title":"Dawn","volume_level":0.3`, `"pos":6`)
	if !r.active.Tiles[0].untimedAt.Equal(at) || !shows(later) {
		t.Fatal("a volume update restarted the grace period")
	}
	send("playing", `"media_title":"Dawn"`, `"dur":122,"pos":7`)
	if shows(later) {
		t.Fatal("late duration did not replace untimed status")
	}
	for _, tc := range []struct{ state, attrs string }{
		{"playing", `"device_class":"tv","media_title":"Film"`},
		{"playing", `"media_content_type":"video","media_title":"Clip"`},
		{"playing", `"device_class":"speaker"`},
		{"paused", `"media_title":"Dawn"`}, {"idle", `"media_title":"Dawn"`},
		{"buffering", `"media_title":"Dawn"`}, {"unavailable", `"media_title":"Dawn"`},
	} {
		send(tc.state, tc.attrs, "")
		if shows(later.Add(time.Minute)) {
			t.Fatal("false playing indication", tc)
		}
	}
	send("playing", `"media_title":"Dawn"`, "")
	send("playing", `"media_title":"Dawn"`, `"dur":120`)
	if shows(later.Add(time.Minute)) {
		t.Fatal("short metadata gap persisted")
	}
	send("playing", `"media_title":"Dawn"`, "")
	r.active.Tiles[0].untimedAt = at.Add(-time.Minute)
	send("playing", `"media_title":"Dusk"`, "")
	if shows(at) || !shows(later.Add(time.Minute)) || !r.active.forDisk().Tiles[0].untimedAt.IsZero() {
		t.Fatal("title or storage boundary inherited a running status")
	}
	hello(t, r)
	if !r.active.Tiles[0].untimedAt.IsZero() || shows(later.Add(time.Minute)) {
		t.Fatal("status survived reconnect")
	}
}

func TestTesseraFavoriteGlyph(t *testing.T) {
	tile := Tile{Entity: "media_player.den", State: "playing", A: json.RawMessage(`{"media_title":"Other song"}`)}
	for _, tc := range []struct{ display, icon, extra, want string }{
		{"favorite", `""`, `{"fi":"F0025","fk":"Album","fm":"portrait","pic":"other"}`, "album"},
		{"favorite", "", `{"fi":"F0025","fp":1}`, "album"},
		{"favorite", `"mdi:heart"`, `{"fi":"F0025"}`, "heart"},
		{"favorite", `"none"`, `{"fi":"F0025"}`, ""},
		{"favorite", "", `{"fi":"not-a-glyph"}`, "speaker"},
		{"favorite", "", `{"fi":["F0025"]}`, "speaker"},
		{"standard", "", `{"fi":"F0025"}`, "speaker"},
		{"standard", `"none"`, `{"fi":"F0025"}`, ""},
		{"watch", "", `{"fi":"F0025"}`, "speaker"},
	} {
		tile.Icon, tile.X = json.RawMessage(tc.icon), json.RawMessage(tc.extra)
		p := describe(tile, options{Display: tc.display}, "")
		if p.Icon != tc.want || p.Cover != "" || p.Taps && tc.display == "favorite" {
			t.Errorf("%s icon %s with %s gave icon %q, cover %q, taps %t", tc.display, tc.icon, tc.extra, p.Icon, p.Cover, p.Taps)
		}
	}
}
