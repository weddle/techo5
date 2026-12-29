//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraLibraryCaption(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	for _, tc := range []struct {
		width, height    int
		name, page, want string
	}{
		{460, 57, playerMALibrary, "", "Music Assistant"},
		{460, 57, playerHAFolders, "", "Home Assistant"},
		{460, 57, playerHAFolders, "11–20 / 48", "Home Assistant · 11–20 / 48"},
		{105, 43, playerHAFolders, "11–20 / 48", "11–20 / 48"},
		{110, 43, playerMALibrary, "", ""},
	} {
		if got := r.libraryCaption(tc.width, tc.height, tc.name, tc.page); got != tc.want {
			t.Fatalf("%+v label %q", tc, got)
		}
	}
}

func TestTesseraLibrarySizes(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	items := libEntries("album", 10)
	for i := range items {
		items[i].Image = nil
	}
	base := libSheetWith(libAlbums, items, "media_player.den")
	base.playing = true
	album := newLibPage(libAlbum, items[0])
	album.loaded = true
	album.sections = []libSection{{word: -1, show: libShowTracks, kind: "track", entries: libEntries("track", 5)}}
	for _, sz := range []image.Point{{800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}, {240, 240}, {1920, 240}, {240, 1920}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		check := func(l librarySheet) {
			t.Helper()
			r.tessLibrary(&libraryView{sheet: l})
			for _, z := range r.libZones {
				if z.r.Empty() || !z.r.In(r.dst.Rect) {
					t.Fatalf("%v bad library target %+v", sz, z)
				}
			}
			if r.sNum != sz.X || r.sDen != drawnFor {
				t.Fatal("changed scale of surrounding dashboard")
			}
		}
		l := base
		l.categories = true
		check(l)
		for tab := range libTabs {
			z := libFind(t, r.libZones, libPartTab, tab)
			for _, other := range r.libZones {
				if other != z && z.r.Overlaps(other.r) {
					t.Fatal("overlapping categories")
				}
			}
		}
		check(base)
		libFind(t, r.libZones, libPartCategories, -1)
		libFind(t, r.libZones, libPartItem, 0)
		l = base
		l.stack = []libPage{album}
		check(l)
		libFind(t, r.libZones, libPartBack, -1)
		libFind(t, r.libZones, libPartPlay, -1)
		libFind(t, r.libZones, libPartShuffle, -1)
	}
}

func TestTesseraLibraryBack(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	fixture := tessOneControl("media_player.den", "playing", tessTrackFixture, `{}`, `{}`)
	tessera.Preview(fixture, 4, 3)
	defer tessera.Preview(nil, 0, 0)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	l := libSheetWith(libAlbums, nil, "media_player.den")
	m := &mediaSheet{opened: &sheetOrigin{tile: 1, rev: fixture.Rev}, entity: l.target}
	l.player, l.categories = m, true
	d := &Display{r: r, dashLibrary: &l}
	tap := func(kind, index int) {
		t.Helper()
		r.tessLibrary(&libraryView{sheet: *d.dashLibrary})
		if !d.libraryTap(libMiddle(libFind(t, r.libZones, kind, index))) {
			t.Fatal("library did not take tap")
		}
	}
	tap(libPartTab, libAlbums)
	if d.dashLibrary.categories {
		t.Fatal("failed to enter albums")
	}
	tap(libPartCategories, -1)
	if !d.dashLibrary.categories {
		t.Fatal("back skipped categories")
	}
	tap(libPartDone, -1)
	if d.dashLibrary != nil || d.dashMedia == nil || d.dashMedia.opened == m.opened || *d.dashMedia.opened != *m.opened {
		t.Fatal("expected a new opening of the same player")
	}
	d.dashLibrary = &l
	fixture.Rev = "abcdef0123456789"
	tessera.Preview(fixture, 4, 3)
	d.tessScene(&scene{})
	if d.dashLibrary != nil || d.dashMedia != nil {
		t.Fatal("stale player or library")
	}
}
