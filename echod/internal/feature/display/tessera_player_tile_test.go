//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraPlayerInlineLayouts(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, tc := range []struct {
		size, controls string
		w, h           int
		vertical       bool
	}{
		{"wide", "playback", 618, 232, false}, {"wide", "volume_playback", 234, 110, false},
		{"square", "volume", 618, 478, false}, {"wide", "volume", 618, 232, false}, {"tall", "volume", 189, 428, false},
		{"square", "volume_playback", 618, 478, true}, {"square", "volume_playback", 392, 354, false},
		{"square", "volume_playback", 516, 432, true}, {"square", "volume_playback", 463, 385, false},
		{"square", "volume_playback", 234, 224, false}, {"3x2", "volume_playback", 520, 197, true},
		{"tall", "volume_playback", 116, 205, false}, {"full", "volume_playback", 234, 224, false},
		{"full", "volume_playback", 1890, 188, false}, {"full", "volume_playback", 234, 1880, false},
	} {
		b := image.Rect(0, 0, tc.w, tc.h)
		r := newRenderer(image.NewRGBA(b))
		l := tessOneControl("media_player.den", "playing", tessTrackFixture, `{"size":"`+tc.size+`","controls":"`+tc.controls+`"}`, `{"artist":"Example","album":"The city"}`)
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		c := &tessera.PlayerControls{Scope: 64, TilePower: true, TileVolume: true, TurnOff: true, HasMute: true, Step: true}
		tile.Media.Controls = c
		for _, muted := range []bool{false, true} {
			tile.Media.Muted = muted
			keys := r.tessTile(b, tile, r.tessPalette(), dashAdjusting{}, time.Time{})
			found := map[string]bool{}
			for i, k := range keys {
				if min(k.r.Dx(), k.r.Dy()) < tessMinKey || !k.r.In(b) {
					t.Fatalf("%+v small or clipped %s %v", tc, k.ctl, k.r)
				}
				for _, prior := range keys[:i] {
					if prior.r.Overlaps(k.r) {
						t.Fatalf("%+v overlap %s and %s", tc, prior.ctl, k.ctl)
					}
				}
				if k.ctl == "slider" && (k.tessVertical != tc.vertical || k.adjust == nil || k.adjust.Kind != "volume" || k.tessTrack.Empty()) {
					t.Fatalf("%+v volume direction or track", tc)
				}
				if k.ctl == "slider" && tc.size == "full" && tc.w == 234 && k.r.Dx() < 4*tessMinKey {
					t.Fatalf("%+v volume rail lost room to outer margins", tc)
				}
				if k.ctl == "tile:mute" || k.ctl == "tile:unmute" || k.ctl == "tile:turn_off" {
					if k.tessGrant != c.Scope || k.tess != 1 || k.entity != tile.Entity {
						t.Fatal("unscoped direct player key", k.ctl)
					}
				}
				found[k.ctl] = true
			}
			volume := tc.controls != "playback"
			if !found["tile:turn_off"] || found["slider"] != volume || found["tile:mute"] != (volume && !muted) ||
				found["tile:unmute"] != (volume && muted) || found["play"] != (tc.controls != "volume") {
				t.Errorf("%+v wrong controls: %v", tc, found)
			}
		}
	}
}

func TestTesseraPlayerTilePower(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	for _, state := range []string{"off", "standby"} {
		for _, size := range []string{"wide", "tall", "square", "full"} {
			l := tessOneControl("media_player.den", state, tessTrackFixture, `{"size":"`+size+`","controls":"volume_playback"}`, `{}`)
			tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
			c := &tessera.PlayerControls{Scope: 34, TurnOn: true}
			tile.Media.Controls = c
			for _, writable := range []bool{false, true} {
				c.TilePower = writable
				keys := r.tessTile(image.Rect(0, 0, 208, 132), tile, r.tessPalette(), dashAdjusting{}, time.Time{})
				if !writable && len(keys) != 0 || writable && (len(keys) != 1 || keys[0].ctl != "tile:turn_on" || keys[0].tessGrant != 34) {
					t.Fatalf("%s %s power keys %+v", state, size, keys)
				}
			}
		}
	}
}

func TestTesseraPlayerTileHandler(t *testing.T) {
	d, v := playerCardSetup(t)
	d.dashMedia = nil
	tile := v.Pages[0].Tiles[0]
	tile.Media.Controls = &tessera.PlayerControls{Scope: 17, TileVolume: true, HasMute: true}
	prior := playerControl
	t.Cleanup(func() { playerControl = prior })
	calls := 0
	playerControl = func(i int, entity, rev string, scope uint64, key string, value int) bool {
		if i != tile.I || entity != tile.Entity || rev != v.Rev || scope != 17 || key != "tile:mute" || value != 0 {
			t.Fatal("tile command lost its identity")
		}
		calls++
		return true
	}
	key := playerTileKey(tile, image.Rect(5, 5, 75, 75), "mute")
	key.tessRev = "older"
	d.tessTapZone(&key)
	if calls != 0 {
		t.Fatal("tap dispatched for an older layout")
	}
	key.tessRev = v.Rev
	d.tessTapZone(&key)
	if calls != 1 {
		t.Fatal("missing tile command")
	}
}
