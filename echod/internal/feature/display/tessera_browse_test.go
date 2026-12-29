//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraBrowseLayout(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	m := mediaSheet{opened: &sheetOrigin{tile: 1, rev: "one"}}
	full := tessera.BrowsePage{ID: 4, Title: "A very long folder name in the music catalogue", Pages: 2, Count: 48}
	for range 40 {
		full.Items = append(full.Items, tessera.BrowseItem{Play: true, Expand: true, Title: "Play or open to show tracks", Icon: "album", Playing: true})
	}
	for _, sz := range []image.Point{{1280, 800}, {800, 480}, {960, 480}, {1024, 600}, {1920, 1080}, {600, 1024}, {240, 240}, {1920, 240}, {240, 1920}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		for _, f := range []tessera.BrowsePage{full, {ID: 5, Loading: true}, {ID: 6, Failed: true}, {ID: 7}} {
			r.tessBrowse(&f, m, nil)
			parts := map[int]bool{}
			for i, z := range r.mediaZones {
				parts[z.kind] = true
				if z.player != m.opened || z.id == "" || z.r.Empty() || !z.r.In(r.dst.Rect) || min(z.r.Dx(), z.r.Dy()) < 24 {
					t.Fatalf("%v bad browse key %+v", sz, z)
				}
				for _, other := range r.mediaZones[:i] {
					if z.r.Overlaps(other.r) {
						t.Fatalf("overlap %v %+v / %+v", sz, z, other)
					}
				}
			}
			if !parts[mediaPartBack] || parts[mediaPartRetry] != f.Failed || parts[mediaPartBrowse] != (len(f.Items) > 0) || parts[mediaPartExpand] != parts[mediaPartBrowse] || parts[mediaPartTurn] != parts[mediaPartBrowse] {
				t.Fatalf("%v wrong browser controls %v", sz, parts)
			}
		}
	}
}

func TestTesseraBrowseFallback(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	p := r.tessPalette()
	folder := tessera.BrowseItem{Expand: true}
	collection := tessera.BrowseItem{Play: true, Expand: true}
	track := tessera.BrowseItem{Play: true}
	f, a := browseMark(folder, p)
	q, b := browseMark(collection, p)
	s, c := browseMark(track, p)
	if f != "folder-music" || q != "playlist-music" || s != "music-note" || a == b || b == c || c == a {
		t.Fatal("folder, playable collection and track became indistinguishable")
	}
	if q == libIcon("queue") {
		t.Fatal("manager collection shown as the Music Assistant queue")
	}
	collection.Icon = "album"
	collection.Playing = true
	if icon, ink := browseMark(collection, p); icon != collection.Icon || ink != p.accent {
		t.Fatal("lost manager icon or current item")
	}
	if _, ink := browseMark(tessera.BrowseItem{}, p); ink != p.sub {
		t.Fatal("inactive content looks actionable")
	}
}

func TestTesseraBrowseNativePadding(t *testing.T) {
	// The manager and the native library have independent key number spaces.
	key := mediaZone{r: image.Rect(10, 10, 40, 40), kind: libPartCategories}
	if z, _, ok := mediaHit([]mediaZone{key}, image.Rect(0, 0, 100, 100), 9, 25, 3); !ok || z != key {
		t.Fatal("lost hit padding around the Music Assistant category key")
	}
}

func TestTesseraBrowseSplitTargets(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	m := mediaSheet{opened: &sheetOrigin{tile: 1, rev: "one"}}
	f := tessera.BrowsePage{ID: 9, Pages: 1, Count: 4, Items: []tessera.BrowseItem{
		{Title: "A longer album title with two lines", Play: true, Expand: true, Icon: "album", Playing: true},
		{Title: "Playlists", Expand: true, Icon: "playlist-music"},
		{Title: "Track", Play: true},
		{Title: "Unavailable"},
	}}
	for _, sz := range append(placeSizes, image.Pt(1920, 240), image.Pt(240, 1920)) {
		if cap := browseCapacity(sz.X, sz.Y); cap < 4 || cap > 48 {
			t.Fatal("page capacity", sz, cap)
		}
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		r.tessBrowse(&f, m, nil)
		checkPlayerLayout(t, r)
		var album, inside image.Rectangle
		var seen [4]int
		for _, z := range r.mediaZones {
			switch z.kind {
			case mediaPartBrowse:
				seen[z.index]++
				if z.index == 0 {
					album = z.r
				}
			case mediaPartExpand:
				if z.index != 0 {
					t.Fatal("extra expansion key")
				}
				inside = z.r
			case mediaPartBack:
				continue
			default:
				t.Fatal("unrelated action", z.kind)
			}
			mid := z.r.Min.Add(z.r.Max).Div(2)
			if hit, _, ok := r.mediaAt(mid.X, mid.Y); !ok || hit != z || hit.id != "9" || hit.player != m.opened {
				t.Fatal("wrong pointer target", sz, hit, z)
			}
		}
		if seen != [4]int{1, 1, 1, 0} || inside.Empty() || album.Max.X >= inside.Min.X {
			t.Fatal("missing primary or split target", sz, seen)
		}
		for x := album.Max.X; x < inside.Min.X; x++ {
			if z, _, _ := r.mediaAt(x, (inside.Min.Y+inside.Max.Y)/2); z.kind != mediaPartNone {
				t.Fatal("gap between Play and Open was active", sz, z)
			}
		}
		for _, status := range []tessera.BrowsePage{{Loading: true, Page: 1, Pages: 3}, {Failed: true, Page: 1, Pages: 3}} {
			r.tessBrowse(&status, m, nil)
			for _, z := range r.mediaZones {
				if z.kind != mediaPartBack && !(status.Failed && z.kind == mediaPartRetry) {
					t.Fatal("loading and failed pages have no playable shelf or navigation arrows")
				}
			}
		}
	}
}

// Four rows on a 240px square leave 41px for each item. The title and
// class icon alone cannot say whether tapping the title starts playback.
func TestTesseraBrowseCompactPlayMark(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	dst := image.NewRGBA(image.Rect(0, 0, 240, 240))
	r := newRenderer(dst)
	row := image.Rect(5, 53, 235, 94)
	album := tessera.BrowseItem{Expand: true, Icon: "album", Title: "Evening"}
	p := r.tessPalette()
	r.tessBrowseRow(row, album, p, false)
	album.Play = true
	step := image.Pt(0, 46)
	r.tessBrowseRow(row.Add(step), album, p, false)
	for y := row.Min.Y; y < row.Max.Y; y++ {
		for x := row.Min.X; x < row.Min.X+row.Dy(); x++ {
			if dst.RGBAAt(x, y) != dst.RGBAAt(x, y+step.Y) {
				return
			}
		}
	}
	t.Fatal("playable album has no mark distinguishing it from a folder")
}

func TestTesseraBrowsePosition(t *testing.T) {
	for _, tc := range []struct {
		page, pages, count, rows, first int
		want                            string
	}{
		{0, 1, 17, 17, 10, "11–17 / 17"},
		{0, 2, 48, 37, 0, "1–10 / 48"},
		{0, 2, 48, 37, 10, "11–20 / 48"},
		{0, 2, 48, 37, 30, "31–37 / 48"},
		{1, 2, 48, 11, 0, "38–47 / 48"},
		{1, 2, 48, 11, 10, "48 / 48"},
		{1, 3, 48, 15, 0, "2/3 · 1–10"},
		{1, 3, 48, 15, 10, "2/3 · 11–15"},
	} {
		f := &tessera.BrowsePage{Page: tc.page, Pages: tc.pages, Count: tc.count, First: tc.first, Items: make([]tessera.BrowseItem, tc.rows)}
		if got := browsePosition(f, 10); got != tc.want {
			t.Fatalf("%+v got %q", tc, got)
		}
	}
}

func TestTesseraBrowseHeaderAdvance(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, size := range []image.Point{{240, 240}, {800, 480}} {
		step := browseCapacity(size.X, size.Y)
		m := mediaSheet{opened: &sheetOrigin{tile: 1}}
		f := tessera.BrowsePage{ID: 1, Title: "A long album title that fills the header on a narrow display", Pages: 2, Count: 48, First: step, Items: make([]tessera.BrowseItem, 40)}
		dst := image.NewRGBA(image.Rectangle{Max: size})
		r := newRenderer(dst)
		pad, h := browseHeader(size.X, size.Y)
		// Both frames have the same title, arrows and manager packet.
		// Only the visible range changes when advancing one local screen.
		r.tessBrowse(&f, m, nil)
		header := dst.Pix[:(pad+h)*dst.Stride]
		before := bytes.Clone(header)
		f.First += step
		r.tessBrowse(&f, m, nil)
		if bytes.Equal(before, header) {
			t.Fatal("header did not reflect the new items", size)
		}
		checkPlayerLayout(t, r)
	}
}
