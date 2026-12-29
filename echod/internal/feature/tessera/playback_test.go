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
