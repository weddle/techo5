//go:build !dot && !spot

package display

import (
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
			r.tessBrowse(&f, m)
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
