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
