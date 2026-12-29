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

func TestTesseraPlayerGroupPaging(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	l := tessOneControl("media_player.den", "playing", tessTrackFixture, `{}`, `{}`)
	tessera.Preview(l, 4, 3)
	defer tessera.Preview(nil, 0, 0)
	view := tessera.Place(l, 4, 3)
	m := &mediaSheet{opened: &sheetOrigin{tile: 1, rev: l.Rev}, entity: "media_player.den", options: true, volume: -1}
	m.lists = dashboard.MediaLists{
		MusicAssistant: true, Target: m.entity, Group: m.entity,
		Speakers:  []dashboard.Speaker{{Name: "Office", Entity: "media_player.office", Volume: .6}, {Name: "Patio", Entity: "media_player.patio", Volume: .4}},
		Favorites: []dashboard.MediaChoice{{Name: "Evening"}, {Name: "Morning"}},
	}
	m.grouped = map[string]bool{"media_player.office": true}
	d := &Display{r: newRenderer(image.NewRGBA(image.Rect(0, 0, 240, 240))), dashMedia: m}
	var asked []dashboard.Action
	oldTap, oldSlide := sheetTap, sliderTap
	sheetTap = func(a dashboard.Action) { asked = append(asked, a) }
	sliderTap = sheetTap
	defer func() { sheetTap, sliderTap = oldTap, oldSlide }()
	draw := func() { d.r.tessPlayer(&mediaView{sheet: *d.dashMedia}, view, 0, time.Time{}) }
	key := func(kind, index int) (int, int) {
		t.Helper()
		return libMiddle(libFind(t, d.r.mediaZones, kind, index))
	}
	draw()
	if d.r.mediaPages != 2 || d.r.mediaSpeakerPages != 2 {
		t.Fatal("expected one speaker and favorite per page")
	}
	sx, sy := key(mediaPartSpeaker, 0)
	x, y := key(mediaPartSpeakerTurn, 1)
	edge := playerZone(t, d, mediaPartSpeaker).r.Min.Y
	for gap := playerZone(t, d, mediaPartSpeakerTurn).r.Max.Y; gap < edge; gap++ {
		d.tessTap(x, gap)
	}
	if len(asked) != 0 || d.dashMedia.speakerPage != 0 {
		t.Fatal("gap between the two controls was active")
	}
	// A canceled press on the pager cannot grab the speaker beneath it.
	d.tessHold(x, y)
	d.tessMove(sx, sy)
	d.tessRelease(sx, sy)
	d.tessHold(x, y)
	d.tessRelease(x, y)
	draw()
	d.tessTap(key(mediaPartFavoriteTurn, 1))
	draw()
	if len(asked) != 0 || d.dashMedia.speakerPage != 1 || d.dashMedia.page != 1 {
		t.Fatal("could not page independently of group volume", asked)
	}
	key(mediaPartSpeaker, 1)
	key(mediaPartFavorite, 1)

	// A hold begun on the second page must not join or remove a
	// different speaker when the first page has replaced it.
	d.tessHold(sx, sy)
	d.tessTap(key(mediaPartSpeakerTurn, 0))
	draw()
	d.tessRelease(sx, sy)
	d.tessTap(key(mediaPartFavoriteTurn, 0))
	draw()
	if len(asked) != 0 || d.dashMedia.speakerPage != 0 || d.dashMedia.page != 0 {
		t.Fatal("stale press acted on replacement page", asked)
	}
	d.tessHold(sx, sy)
	d.tessMove(sx+64, sy)
	d.tessRelease(sx+64, sy)
	if len(asked) != 1 || asked[0].Service != "media_player.volume_set" || asked[0].Entity != "media_player.office" || d.dashMedia.speakerPage != 0 {
		t.Fatal("grouped volume gesture no longer independent", asked)
	}
}
