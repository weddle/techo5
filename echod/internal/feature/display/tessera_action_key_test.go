//go:build !dot && !spot

package display

import (
	"hash/crc32"
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraActionKeyMeaning(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
	p := r.tessPalette()
	for _, size := range []image.Point{{44, 24}, {120, 60}, {208, 104}} {
		b := image.Rectangle{Max: size}
		draw := func(domain, state, control, id string) uint32 {
			clear(r.dst.Pix)
			l := tessOneControl(domain+".test", state, "{}", `{"controls":"`+control+`","size":"wide"}`, "")
			tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
			keys := r.tessControl(control, b, tile, p, p.card, dashAdjusting{}, 1)
			if len(keys) != 1 || keys[0].r != b || keys[0].ctl != id || keys[0].entity != tile.Entity {
				t.Fatalf("%v %s changed control: %+v", size, domain, keys)
			}
			return crc32.ChecksumIEEE(r.dst.Pix)
		}
		run := draw("automation", "on", "run", "run")
		press := draw("button", "unknown", "run", "run")
		scene := draw("scene", "unknown", "run", "run")
		if press == run || scene == run || scene == press {
			t.Errorf("%v identical button, scene or automation action", size)
		}
		for _, state := range []string{"off", "on"} {
			draw("switch", state, "toggle", "power")
			left, right := r.dst.RGBAAt(size.X/4, size.Y/2), r.dst.RGBAAt(size.X*3/4, size.Y/2)
			if state == "on" && (left != p.active || right != inkOn(p.active)) || state == "off" && (left != p.text || right == p.text) {
				t.Errorf("%v %s switch has no visible thumb", size, state)
			}
		}
	}
}
