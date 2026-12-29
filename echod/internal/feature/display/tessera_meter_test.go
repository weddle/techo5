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
		m := &tessera.Meter{Min: 400, Max: 1600, Value: 642, Colors: []color.RGBA{p.accent}}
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

// The bright cells run from left to right, or from bottom to top on a
// standing tile. Read a cross-section clear of the text in each layout.
func TestTesseraMeterCells(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	ink := rgb(0x27dddd)
	p := dashPal{card: rgb(0x111111), text: rgb(0xffffff), sub: rgb(0xbbbbbb), accent: rgb(0xffcc00)}
	m := &tessera.Meter{Min: -50, Max: 50, Colors: []color.RGBA{ink}}
	tile := tessera.Placed{Value: "25 °C", Name: "Desk", Face: &tessera.Face{Kind: "meter", Style: "bar", Meter: m}}
	for _, size := range []image.Point{{100, 80}, {140, 318}, {590, 445}, {1218, 691}} {
		b := image.Rectangle{Max: size}
		img := image.NewRGBA(b)
		r := newRenderer(img)
		vertical := size.Y > size.X
		length := size.X
		if vertical {
			length = size.Y
		}
		for _, value := range []float64{-50.1, -50, 0, 50, 50.1} {
			m.Value = value
			r.fillRect(b, p.card)
			r.tessMeter(b, tile, p, p.card)
			lit, dim := 0, 0
			gap := true
			for i := 0; i < length; i++ {
				x, y := i, size.Y*4/5
				if vertical {
					x, y = size.X*9/10, size.Y-1-i
				} else if size.Y >= 400 {
					y = size.Y / 2
				}
				col := img.RGBAAt(x, y)
				if col == p.card {
					gap = true
					continue
				}
				if !gap {
					continue
				}
				gap = false
				if col == ink {
					if dim > 0 {
						t.Fatalf("%v lit cells above a dim cell", size)
					}
					lit++
				} else {
					dim++
				}
			}
			total := lit + dim
			if total < 6 || total > 60 || value <= -50 && lit > 0 || value >= 50 && dim > 0 || value == 0 && abs(lit-dim) > 1 {
				t.Errorf("%v at %g: %d lit and %d dim", size, value, lit, dim)
			}
		}
	}
}

func TestTesseraMeterPointer(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	p := dashPal{card: rgb(0x111111), text: rgb(0xffffff), sub: rgb(0xbbbbbb), accent: rgb(0x44aeff)}
	custom := rgb(0x49dfcb)
	m := &tessera.Meter{Min: 0, Max: 100}
	tile := tessera.Placed{Value: "38 %", Name: "Humidity", Face: &tessera.Face{Kind: "meter", Style: "tape", Meter: m}}
	b := image.Rect(0, 0, 290, 195)
	img := image.NewRGBA(b)
	r := newRenderer(img)
	for _, tc := range []struct {
		value  float64
		limits []float64
		colors []color.RGBA
		want   color.RGBA
	}{
		{-0.1, nil, nil, rgb(0xff9800)}, {0, nil, nil, rgb(0xff9800)}, {100, nil, nil, rgb(0xff9800)}, {100.1, nil, nil, rgb(0xff9800)},
		{38, nil, []color.RGBA{custom}, custom},
		{39.99, []float64{40, 80}, nil, rgb(0x4caf50)},
		{40, []float64{40, 80}, nil, rgb(0xff9800)},
		{80, []float64{40, 80}, nil, rgb(0xf44336)},
		{80, []float64{80}, []color.RGBA{rgb(0xff9800), custom}, custom},
	} {
		m.Value, m.Limits, m.Colors = tc.value, tc.limits, tc.colors
		r.fillRect(b, p.card)
		r.tessMeter(b, tile, p, p.card)
		left, right := b.Max.X, -1
		for y := b.Dy() * 2 / 3; y < b.Max.Y; y++ {
			for x := 0; x < b.Max.X; x++ {
				col := img.RGBAAt(x, y)
				if col == tc.want {
					left = min(left, x)
					right = max(right, x)
				}
				if y > b.Dy()*87/100 && col != p.card {
					t.Fatalf("percentage has end labels at %d,%d", x, y)
				}
			}
		}
		if left > right || right-left > 8 || math.Abs(float64(left+right)/2-tessFrac(tc.value, 0, 100)*float64(b.Dx())) > 6 {
			t.Errorf("%g: pointer ink %v at %d..%d", tc.value, tc.want, left, right)
		}
	}
}

func TestTesseraMeterBarThresholds(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	p := dashPal{card: rgb(0x111111), text: rgb(0xffffff), sub: rgb(0xbbbbbb)}
	m := &tessera.Meter{Max: 100, Value: 50, Limits: []float64{20, 80}, Colors: []color.RGBA{rgb(0xf26f7c), rgb(0xeccb51), rgb(0x5eca84)}}
	tile := tessera.Placed{Value: "50%", Face: &tessera.Face{Kind: "meter", Style: "bar", Meter: m}}
	b := image.Rect(0, 0, 540, 180)
	r := newRenderer(image.NewRGBA(b))
	r.fillRect(b, p.card)
	r.tessMeter(b, tile, p, p.card)
	// A custom, reversed severity scale is visible even beyond the reading.
	var bands []color.RGBA
	for x := 0; x < b.Dx(); x++ {
		c := r.dst.RGBAAt(x, b.Dy()-1)
		if c != p.card && (len(bands) == 0 || bands[len(bands)-1] != c) {
			bands = append(bands, c)
		}
	}
	if len(bands) != 4 || bands[0] != m.Colors[0] || bands[1] != m.Colors[1] || bands[2].R <= bands[2].B || bands[2].R >= bands[1].R || bands[3].G <= bands[3].R || bands[3].G >= m.Colors[2].G {
		t.Errorf("bar lost its lit or dim color sequence: %v", bands)
	}
}
