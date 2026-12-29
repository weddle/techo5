//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraShortRobotGlyphs(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 142, 58)))
	pal := r.tessPalette()
	for _, tc := range []struct {
		height int
		show   bool
	}{{24, false}, {53, true}, {58, true}} {
		b := image.Rect(0, 0, 142, tc.height)
		draw := func(icon string) []byte {
			clear(r.dst.Pix)
			r.robotRoom(b, tessera.VacuumRoom{Name: "Kitchen", Icon: icon}, 0, pal, pal.card)
			return bytes.Clone(r.dst.Pix)
		}
		if bytes.Equal(draw("home"), draw("floor-plan")) == tc.show {
			t.Errorf("room height %d: expected glyph visible = %t", tc.height, tc.show)
		}
	}
}

func TestTesseraShortMapGlyph(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	box := inkBounds(142, 55, func(r *renderer) {
		r.robotMapPlaceholder(r.dst.Bounds(), r.tessPalette().sub)
	})
	if box.Dy() < 32 {
		t.Errorf("map placeholder lacks glyph above caption: %v", box)
	}
}
