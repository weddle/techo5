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
				if z.index != n || z.player != m.opened || !z.r.In(body) || z.r.Dx() > 500 || z.r.Dy() > 180 {
					t.Errorf("%v misplaced folder %+v", sz, z)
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
