//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraPlayerCard(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	l := tessOneControl("media_player.den", "playing", tessTrackFixture, `{}`, `{"artist":"Test","dur":120,"pos":30}`)
	v := tessera.Place(l, 4, 3)
	m := mediaView{sheet: mediaSheet{opened: &sheetOrigin{tile: 1, rev: l.Rev}, entity: "media_player.den", volume: -1}}
	for range 12 {
		m.sheet.lists.Speakers = append(m.sheet.lists.Speakers, dashboard.Speaker{Name: "Office", Entity: "media_player.office", Volume: .3})
		m.sheet.lists.Favorites = append(m.sheet.lists.Favorites, dashboard.MediaChoice{Name: "Sunday"})
	}
	m.sheet.lists.MusicAssistant = true
	m.sheet.lists.Target = m.sheet.entity
	m.sheet.lists.Group = m.sheet.entity
	for _, sz := range []image.Point{{1280, 800}, {800, 480}, {960, 480}, {1024, 600}, {1920, 1080}, {600, 1024}, {240, 240}, {1920, 240}, {240, 1920}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		for _, options := range []bool{false, true} {
			m.sheet.options = options
			r.tessPlayer(&m, v, 0, time.Time{})
			got := map[int]bool{}
			for i, z := range r.mediaZones {
				got[z.kind] = true
				if !z.r.In(r.dst.Rect) || z.r.Empty() || min(z.r.Dx(), z.r.Dy()) < tessMinKey {
					t.Errorf("%v bad media target %+v", sz, z)
				}
				if z.kind == mediaPartPage || z.kind == mediaPartSpeakerPage {
					continue
				}
				for _, other := range r.mediaZones[:i] {
					if z.r.Overlaps(other.r) {
						t.Errorf("%v media targets overlap %+v and %+v", sz, z, other)
					}
				}
			}
			if !got[mediaPartDone] || !got[mediaPartLibrary] || got[mediaPartOptions] == options || got[mediaPartPlay] == options || got[mediaPartSpeaker] != options || got[mediaPartFavorite] != options {
				t.Errorf("%v options %v zones %v", sz, options, got)
			}
		}
	}
}

func TestTesseraPlayerBoundToOpeningTile(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	l := tessOneControl("media_player.den", "playing", tessTrackFixture, `{}`, `{}`)
	tessera.Preview(l, 4, 3)
	defer tessera.Preview(nil, 0, 0)
	m := &mediaSheet{entity: l.Tiles[0].Entity, opened: &sheetOrigin{tile: 1, rev: l.Rev}, volume: -1}
	if !m.canUse(mediaPartVolume) || !m.canUse(mediaPartPlay) {
		t.Fatal("live controls unavailable")
	}
	l.Tiles[0].A = []byte(`{"supported_features":0,"volume_level":0.7}`)
	tessera.Preview(l, 4, 3)
	if m.canUse(mediaPartVolume) || m.canUse(mediaPartPlay) {
		t.Fatal("stale capabilities")
	}
	l.Rev = "1123456789abcdef"
	tessera.Preview(l, 4, 3)
	if m.canUse(mediaPartLibrary) {
		t.Fatal("accepted previous layout")
	}
	d := &Display{dashMedia: m}
	d.tessScene(&scene{})
	if d.dashMedia != nil {
		t.Fatal("stale player covers a different layout")
	}
}

func TestTesseraPlayerReopened(t *testing.T) {
	old := &sheetOrigin{tile: 2, rev: "one"}
	current := &sheetOrigin{tile: 2, rev: "one"}
	d := &Display{dashMedia: &mediaSheet{opened: current, entity: "media_player.den", loading: true, volume: -1}}
	d.mediaLoaded(old, dashboard.MediaLists{Target: "media_player.gone"}, nil)
	d.slideSheet(sheetSlider{player: old, kind: mediaPartVolume, lo: 0, hi: 1, r: image.Rect(0, 0, 100, 30)}, 50, true)
	if m := d.dashMedia; !m.loading || m.lists.Target != "" || m.volume != -1 {
		t.Fatal("a late response or gesture affected a newly opened player")
	}
	d.mediaLoaded(current, dashboard.MediaLists{Target: "media_player.den"}, nil)
	if m := d.dashMedia; m.loading || m.lists.Target != "media_player.den" {
		t.Fatal("new list lost")
	}
}
