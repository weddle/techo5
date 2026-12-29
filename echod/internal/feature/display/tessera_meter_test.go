//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// The labels must read as the limits of the scale. A marker for 642 ppm
// belongs a fifth of the way from 400 to 1600, including in a full tile.
func TestTesseraMeterTape(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	white := color.RGBA{255, 255, 255, 255}
	p := dashPal{sub: white, text: white, card: color.RGBA{A: 255}, accent: color.RGBA{G: 255, A: 255}}
	for _, size := range []image.Point{{274, 203}, {588, 445}, {1218, 691}} {
		b := image.Rectangle{Max: size}.Add(image.Pt(17, 13))
		img := image.NewRGBA(image.Rectangle{Max: b.Max.Add(b.Min)})
		r := newRenderer(img)
		m := &tessera.Meter{Min: 400, Max: 1600, Value: 642}
		tile := tessera.Placed{Value: "642 ppm", Face: &tessera.Face{Kind: "meter", Style: "tape", Meter: m}}
		r.tessMeter(b, tile, p, p.card)
		// Locate the first and last ticks, both captions and the marker
		// independently, so the test also catches a displaced ruler.
		center := func(area image.Rectangle, marker bool) (left, right int) {
			left, right = area.Max.X, area.Min.X-1
			for y := area.Min.Y; y < area.Max.Y; y++ {
				for x := area.Min.X; x < area.Max.X; x++ {
					c := img.RGBAAt(x, y)
					if c.G > 80 && marker == (int(c.G)-int(c.R) > 50) {
						left = min(left, x)
						right = max(right, x)
					}
				}
			}
			if left > right {
				t.Fatalf("missing ink in %v", area)
			}
			return left, right
		}
		scale := tessBand(b, 70, 82)
		first, last := center(scale, false)
		a, z := center(scale, true)
		if want := float64(first) + float64(last-first)*242/1200; math.Abs(float64(a+z)/2-want) > 2 {
			t.Fatalf("marker at %d..%d, want %.1f", a, z, want)
		}
		captions := tessBand(b, 85, 100)
		for side, endpoint := range []int{first, last} {
			region := captions
			if side == 0 {
				region.Max.X -= region.Dx() / 2
			} else {
				region.Min.X += region.Dx() / 2
			}
			l, r := center(region, false)
			if abs((l+r)/2-endpoint) > 4 {
				t.Errorf("%v label at %d..%d, tick at %d", size, l, r, endpoint)
			}
		}
	}
}
