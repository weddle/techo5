//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
)

func TestTesseraLibraryBalance(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	entries := libEntries("album", 2)
	for i := range entries {
		entries[i].Image = nil
	}
	l := libSheetWith(libAlbums, entries, "media_player.den")
	for _, sz := range []image.Point{{1280, 800}, {1920, 1080}, {600, 1024}, {1920, 240}, {240, 1920}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		r.tessLibrary(&libraryView{sheet: l})
		a := libFind(t, r.libZones, libPartItem, 0).r
		b := libFind(t, r.libZones, libPartItem, 1).r
		view := libFind(t, r.libZones, libPartContent, -1).r
		both := a.Union(b)
		if sz.X >= 1280 && sz.Y >= 800 && a.Dy()-a.Dx() < 72 {
			t.Errorf("%v insufficient room for two captions and a ring: %v", sz, a)
		}
		if a.Overlaps(b) || !both.In(view) || abs(both.Min.X+both.Max.X-view.Min.X-view.Max.X) > 2 || abs(both.Min.Y+both.Max.Y-view.Min.Y-view.Max.Y) > 48 {
			t.Errorf("%v two albums offset in %v: %v", sz, view, both)
		}
	}
}

func TestTesseraLibraryHierarchy(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, sz := range []image.Point{{240, 240}, {1920, 240}, {240, 1920}, {600, 1024}, {1280, 800}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		l := libSheetWith(libAlbums, nil, "media_player.den")
		r.tessLibrary(&libraryView{sheet: l})
		search := libFind(t, r.libZones, libPartGoSearch, -1)
		if search.r.Dy() < 32 || !search.r.In(r.dst.Rect) {
			t.Errorf("%v search too small: %v", sz, search.r)
		}
		l.categories = true
		r.tessLibrary(&libraryView{sheet: l})
		for i := range libTabs {
			b := libFind(t, r.libZones, libPartTab, i).r
			if b.Dy() < 34 || b.Dx() < 66 || b.Dy() > 240 {
				t.Errorf("%v oversized or tiny category %d: %v", sz, i, b)
			}
		}
	}
}

func TestTesseraLibraryAlbumActions(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	album := libEntries("album", 1)[0]
	album.Image = nil
	for _, sz := range []image.Point{{240, 240}, {1920, 240}, {240, 1920}, {1280, 800}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		for _, target := range []string{"", "media_player.den"} {
			l := libSheetWith(libAlbums, nil, target)
			l.stack = []libPage{newLibPage(libAlbum, album)}
			r.tessLibrary(&libraryView{sheet: l})
			var play, shuffle image.Rectangle
			for _, z := range r.libZones {
				switch z.kind {
				case libPartPlay:
					play = z.r
				case libPartShuffle:
					shuffle = z.r
				}
			}
			if target == "" {
				if !play.Empty() || !shuffle.Empty() {
					t.Error("album actions available without a player", sz)
				}
			} else if play.Overlaps(shuffle) || min(play.Dx(), play.Dy(), shuffle.Dx(), shuffle.Dy()) < 32 {
				t.Error("missing or overlapping playback controls", sz, play, shuffle)
			}
		}
	}
}

// Six entries in a five-column view should finish three over three.
// Do not redistribute an unfinished first page while waiting for more.
func TestTesseraLibraryCompletedGrid(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	entries := libEntries("album", 6)
	for i := range entries {
		entries[i].Image = nil
	}
	l := libSheetWith(libAlbums, entries, "media_player.den")
	for _, more := range []bool{true, false} {
		l.current().more = more
		r.tessLibrary(&libraryView{sheet: l})
		row := libFind(t, r.libZones, libPartItem, 0).r
		first := 0
		for i := range entries {
			if libFind(t, r.libZones, libPartItem, i).r.Min.Y == row.Min.Y {
				first++
			}
		}
		if more && first != 5 || !more && first != 3 {
			t.Errorf("more=%v first row has %d entries", more, first)
		}
	}
}

func TestTesseraLibraryQueueRows(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	tracks := libEntries("track", 10)
	for i := range tracks {
		tracks[i].Image, tracks[i].Album = nil, nil
	}
	l := libSheetWith(libQueue, nil, "media_player.den")
	l.current().sections = []libSection{{word: -1, show: libShowTracks, kind: "track", entries: tracks}}
	for _, sz := range []image.Point{{1280, 800}, {800, 480}, {1920, 1080}, {240, 240}, {1920, 240}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		r.tessLibrary(&libraryView{sheet: l})
		view := libFind(t, r.libZones, libPartContent, -1).r
		height, last := 0, 0
		for _, z := range r.libZones {
			if z.kind != libPartItem {
				continue
			}
			if height == 0 {
				height = z.r.Dy()
			}
			if z.r.Dy() != height || !z.r.In(view) {
				t.Error("partial queue row", sz, z.r)
			}
			last = z.r.Max.Y
		}
		if height < 44 || last != view.Max.Y {
			t.Error("queue does not fit", sz, height, last, view)
		}
	}
}

func TestTesseraLibraryGridRows(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	albums := libEntries("album", 10)
	for i := range albums {
		albums[i].Image = nil
	}
	l := libSheetWith(libAlbums, albums, "media_player.den")
	for _, sz := range []image.Point{{1280, 720}, {720, 480}, {960, 640}, {640, 960}, {600, 1024}, {240, 240}, {240, 1920}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		r.tessLibrary(&libraryView{sheet: l})
		view := libFind(t, r.libZones, libPartContent, -1).r
		first := libFind(t, r.libZones, libPartItem, 0).r
		for _, z := range r.libZones {
			if z.kind == libPartItem && (!z.r.In(view) || z.r.Size() != first.Size() || z.r.Dy()-z.r.Dx() < 48) {
				t.Error("album missing part of cover or caption", sz, z.r)
			}
		}
	}
}
