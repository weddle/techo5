//go:build !dot && !spot

package display

import (
	"bytes"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraMeterRingTrace(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	ink := rgb(0x54dec1)
	p := dashPal{card: rgb(0x111111), text: rgb(0xffffff), sub: rgb(0xbbbbbb), accent: rgb(0xffff00)}
	tile := tessera.Placed{State: "20", Value: "20 °C", Name: "Hall", Icon: "thermometer", Face: &tessera.Face{Kind: "meter", Meter: &tessera.Meter{Value: 20, Max: 30, Colors: []color.RGBA{ink}}}}
	trace := []float64{18, 21, math.NaN(), math.NaN(), 22, 20}
	for _, size := range []image.Point{{270, 200}, {210, 420}, {385, 170}, {590, 445}, {1218, 691}} {
		b := image.Rectangle{Max: size}
		draw := func(samples []float64) *image.RGBA {
			img := image.NewRGBA(b)
			r := newRenderer(img)
			r.fillRect(b, p.card)
			tile.Graph = samples
			r.tessMeter(b, tile, p, p.card)
			return img
		}
		plain := draw(nil)
		for _, bad := range [][]float64{{2, math.NaN(), 4}, {-math.MaxFloat64, math.MaxFloat64}, {math.MaxFloat64, math.MaxFloat64}} {
			if !bytes.Equal(plain.Pix, draw(bad).Pix) {
				t.Errorf("%v reserved space for an unusable trace %v", size, bad)
			}
		}
		img := draw(trace)
		if size.X < 360 {
			if !bytes.Equal(plain.Pix, img.Pix) {
				t.Errorf("%v squeezed the reading for a trace", size)
			}
			continue
		}
		// Inspect two stretches of line with a soft fill, either side of a gap.
		for _, pct := range []int{56, 75, 94} {
			line, tint := false, false
			for y := 0; y < size.Y; y++ {
				switch img.RGBAAt(size.X*pct/100, y) {
				case ink:
					line = true
				case p.card:
				default:
					tint = true
				}
			}
			if line != (pct != 75) || tint != (pct != 75) {
				t.Errorf("%v at %d%%: line %v, fill %v", size, pct, line, tint)
			}
		}
	}
}
