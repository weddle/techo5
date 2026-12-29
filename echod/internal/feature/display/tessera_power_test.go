//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

const houseFlow = `{"h":7,"p":[550,250,0,0,120,680],"c":64,"f":[430,0,120,250,0,0,0],"d":[{"e":"sensor.kitchen","n":"Kitchen","w":320},{"e":"sensor.heat","n":"Heat","w":234},{"e":"sensor.lights","n":"Lighting","w":78},{"e":"sensor.fan","n":"Air","w":48},{"e":"light.fake","n":"Other"}]}`

func TestTesseraEnergyFlow(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	at := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
	for _, tc := range []struct {
		option string
		moving bool
	}{{`{"size":"full"}`, true}, {`{"size":"full","flow":"dots"}`, true}, {`{"size":"full","flow":"lines"}`, false}} {
		l := tessOneControl("screen.energy", "ok", "{}", tc.option, houseFlow)
		tile := tessera.Place(l, 4, 3).Pages[0].Tiles[0]
		if tile.Face == nil || tile.Face.Power == nil || (tile.Face.Style != "lines") != tc.moving {
			t.Fatal("missing flow")
		}
		for _, sz := range []image.Point{{800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}, {192, 256}, {260, 220}, {1920, 240}, {240, 1920}, {240, 240}} {
			box := image.Rectangle{Max: sz}
			bounds := box.Inset(-2)
			r := newRenderer(image.NewRGBA(image.Rectangle{Max: bounds.Size()}))
			box = box.Add(image.Pt(2, 2))
			p := r.tessPalette()
			var keys []string
			var hits []image.Rectangle
			hit := func(b image.Rectangle, key string) {
				if !b.In(box) || min(b.Dx(), b.Dy()) < 30 {
					t.Errorf("%v %s outside %v", sz, key, b)
				}
				for _, other := range hits {
					if b.Overlaps(other) {
						t.Errorf("%v %s overlap", sz, key)
					}
				}
				keys = append(keys, key)
				hits = append(hits, b)
			}
			if !r.tessPowerDiagram(box, tile, p, p.card, at, hit) {
				if min(sz.X, sz.Y) > 240 || max(sz.X, sz.Y) >= 400 {
					t.Errorf("missing diagram at %v", sz)
				}
				continue
			}
			if !slices.Contains(keys, "solar") || !slices.Contains(keys, "storage") || !slices.Contains(keys, "devices") || slices.Contains(keys, "device:light.fake") {
				t.Fatalf("%v targets %v", sz, keys)
			}
			if !tc.moving || sz.X == 800 {
				before := bytes.Clone(r.dst.Pix)
				clear(r.dst.Pix)
				r.tessPowerDiagram(box, tile, p, p.card, at.Add(300*time.Millisecond), func(image.Rectangle, string) {})
				if bytes.Equal(before, r.dst.Pix) == tc.moving {
					t.Errorf("%v flow %s", sz, tc.option)
				}
			}
			for y := 0; y < sz.Y+4; y++ {
				for _, x := range []int{1, sz.X + 2} {
					if r.dst.RGBAAt(x, y).A != 0 {
						t.Fatalf("%v beyond x boundary at %d,%d", sz, x, y)
					}
				}
			}
			for x := 0; x < sz.X+4; x++ {
				for _, y := range []int{1, sz.Y + 2} {
					if r.dst.RGBAAt(x, y).A != 0 {
						t.Fatalf("%v beyond y boundary at %d,%d", sz, x, y)
					}
				}
			}
			if z := r.tessEnergy(box, tile, p, p.card, at); len(z) != 0 {
				t.Fatal("read-only energy tile exposed a control")
			}
		}
		tile.Face.Power.Flows[2] = nil
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, 800, 480)))
		p := r.tessPalette()
		if r.tessPowerDiagram(r.dst.Bounds(), tile, p, p.card, at, nil) {
			t.Fatal("inferred a route from partial data")
		}
	}
}
