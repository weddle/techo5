//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraBrowseBalance(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	m := mediaSheet{opened: &sheetOrigin{tile: 1, rev: "music"}}
	for _, sz := range []image.Point{{800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}, {240, 240}, {240, 1920}, {1920, 240}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		pad, bar := browseHeader(sz.X, sz.Y)
		body := r.dst.Rect.Inset(pad)
		body.Min.Y += bar + pad
		root := tessera.BrowsePage{ID: 17, Title: "Music", Count: 8, Pages: 1}
		for range 8 {
			root.Items = append(root.Items, tessera.BrowseItem{Title: "Collection", Expand: true})
		}
		last := tessera.BrowsePage{ID: 18, Page: 1, Pages: 2, Count: 9, Items: root.Items[:1]}
		for _, page := range []tessera.BrowsePage{root, last} {
			r.tessBrowse(&page, m, nil)
			bounds := image.Rectangle{}
			n := 0
			for _, z := range r.mediaZones {
				if z.kind != mediaPartBrowse {
					continue
				}
				if z.index != n || z.player != m.opened || !z.r.In(body) || z.r.Dx() > 500 || z.r.Dy() > 260 {
					t.Errorf("%v misplaced folder %+v", sz, z)
				}
				if page.Count == 8 && sz.X >= 1280 && sz.Y >= 800 && z.r.Dy() < 210 {
					t.Errorf("%v undersized category %v", sz, z.r)
				}
				bounds = bounds.Union(z.r)
				n++
			}
			if n != min(len(page.Items), browseCapacity(sz.X, sz.Y)) {
				t.Fatal("missing folder", sz)
			}
			if abs(bounds.Min.X+bounds.Max.X-body.Min.X-body.Max.X) > 2 || abs(bounds.Min.Y+bounds.Max.Y-body.Min.Y-body.Max.Y) > 2 {
				t.Errorf("%v %d folders crowd one edge of %v: %v", sz, n, body, bounds)
			}
		}
	}
}

func TestTesseraBrowseSleeves(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	m := mediaSheet{opened: &sheetOrigin{tile: 1, rev: "music"}}
	page := tessera.BrowsePage{ID: 21, Title: "Albums", Count: 10, Pages: 1}
	for range 10 {
		page.Items = append(page.Items, tessera.BrowseItem{Title: "Album", Icon: "album", Pictured: true, Expand: true, Play: true})
	}
	page.Items[1].Play, page.Items[1].Expand = false, false
	for _, size := range []image.Point{{1280, 800}, {240, 240}, {240, 1920}, {1920, 240}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: size}))
		r.tessBrowse(&page, m, nil)
		checkPlayerLayout(t, r)
		n := 0
		for _, z := range r.mediaZones {
			switch z.kind {
			case mediaPartBack, mediaPartTurn:
				continue
			case mediaPartBrowse:
				if size.X == 1280 && z.r.Dy() < 180 {
					t.Error("picture flag lost the sleeve layout")
				}
			case mediaPartExpand:
			default:
				t.Fatal("extra action", z)
			}
			if z.id != "21" || z.player != m.opened || z.index == 1 {
				t.Fatal("unbound action", z)
			}
			n++
		}
		if n != (min(browseCapacity(size.X, size.Y), len(page.Items))-1)*2 {
			t.Error("lost an action or changed the page step", size, n)
		}
	}
}
