//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraNavigationTiles(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	// A single cell on a five-column 1024×600 grid still reads across.
	b := image.Rect(12, 12, 203, 184)
	for _, c := range []struct {
		entity, opts string
		cue, active  bool
	}{
		{"screen.page_1", "{}", true, true},
		{"screen.page_1", `{"icon":"none","sub":"none"}`, true, true},
		{"screen.page_1", `{"tap":"none"}`, false, false},
		{"screen.page_9", "{}", false, false},
		{"screen.settings", "{}", false, true},
	} {
		layout := tessOneControl(c.entity, "ok", "{}", c.opts, "{}")
		tile := tessera.Place(layout, 4, 3).Pages[0].Tiles[0]
		tile.Name = "Desk"
		z := tessZone(b, tile, "rev")
		if z.r != b || (z.tess != 0) != c.active || z.ctl != "" || z.tessService != "" || z.tessGrant != 0 {
			t.Fatalf("%s %s: body %+v", c.entity, c.opts, z)
		}
		ink := inkBounds(215, 196, func(r *renderer) {
			p := r.tessPalette()
			r.tessSummary(b, tile, p, p.card, dashAdjusting{})
		})
		if ink.Empty() || !ink.In(b) || (ink.Max.X > b.Max.X-48) != c.cue {
			t.Errorf("%s %s: end chevron wanted %v, ink %v", c.entity, c.opts, c.cue, ink)
		}
	}
}

func TestTesseraNavigationStack(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	for _, entity := range []string{"screen.settings", "screen.page_1"} {
		layout := tessOneControl(entity, "ok", "{}", `{"size":"square"}`, "{}")
		tile := tessera.Place(layout, 4, 3).Pages[0].Tiles[0]
		tile.Name = "Desk"
		for _, size := range []image.Point{{618, 478}, {398, 331}, {200, 127}} {
			b := image.Rectangle{Max: size}.Add(image.Pt(8, 8))
			ink := inkBounds(size.X+16, size.Y+16, func(r *renderer) {
				p := r.tessPalette()
				r.tessSummary(b, tile, p, p.card, dashAdjusting{})
			})
			if ink.Empty() || !ink.In(b) || abs(ink.Min.X+ink.Max.X-b.Min.X-b.Max.X) > 12 || ink.Dy() < b.Dy()/3 {
				t.Errorf("%s: centered shortcut expected in %v, ink %v", entity, b, ink)
			}
		}
	}
}
