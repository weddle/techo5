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

// Check the plotted observations separately from the labels. A row of
// numbers alone doesn't show the range or trend across days.
func TestTesseraDailyCurve(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	l := tessOneControl("weather.outside", "rainy", `{"temperature":4,"temperature_unit":"°C"}`, `{"size":"full","display":"forecast"}`,
		`{"days":[{"d":"Tu","h":0,"l":-5,"p":0,"c":"cloudy"},{"d":"We","h":10,"l":1,"p":50,"c":"rainy"},{"d":"Th","h":4,"l":-10,"p":80,"c":"snowy"}]}`)
	// A full-page forecast on a one-cell grid is still a forecast.
	tile := tessera.Place(l, 1, 1).Pages[0].Tiles[0]
	for _, size := range []image.Point{{618, 480}, {392, 175}, {235, 86}, {454, 53}, {468, 765}, {230, 1890}} {
		b := image.Rectangle{Max: size}.Add(image.Pt(8, 8))
		r := newRenderer(image.NewRGBA(b.Inset(-8)))
		pal := r.tessPalette()
		plan := planTessForecast(b, tile)
		if plan.count != 3 {
			t.Fatalf("%v missing days %+v", size, plan)
		}
		data := plan.data
		// In narrow layouts each day occupies a row and a higher
		// temperature moves right instead of up.
		mark := func(index int, ink color.RGBA) int {
			along, across := data.Dx(), data.Dy()
			if plan.down {
				along, across = across, along
			}
			for d := -2; d <= 2; d++ {
				pos := (2*index+1)*along/12 + d
				for level := 0; level < across; level++ {
					pt := image.Pt(pos, data.Dy()-1-level)
					if plan.down {
						pt = image.Pt(level, pos)
					}
					pt = pt.Add(data.Min)
					if r.dst.RGBAAt(pt.X, pt.Y) == ink {
						return level
					}
				}
			}
			return -1
		}
		for _, bg := range []string{"", "purple"} {
			clear(r.dst.Pix)
			tile.Background = bg
			card, accent := pal.card, pal.accent
			if bg != "" {
				card = lerp(card, swatches[bg], .24)
				accent = swatches[bg]
			}
			if !r.tessWeatherTile(b, tile, pal, card) {
				t.Fatalf("%v dropped forecast", size)
			}
			var levels [6]int
			for i := range levels {
				levels[i] = mark(i, tessLegible(accent, card, pal))
			}
			if !(levels[2] > levels[4] && levels[4] > levels[0] && levels[0] > levels[1] && levels[3] > levels[1] && levels[1] > levels[5] && levels[5] >= 0) {
				t.Errorf("%v %s highs and lows do not share one temperature scale: %v", size, bg, levels)
			}
		}
	}
}

func TestTesseraDailyGaps(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 632, 446)))
	b := r.dst.Bounds()
	p := r.tessPalette()
	pair := tessera.Day{Name: "Tu", High: 6, Low: -2, HasHigh: true, HasLow: true}
	tile := tessera.Placed{Display: "forecast", Cols: 2, Rows: 2, Days: []tessera.Day{pair, pair, pair}}
	data := planTessForecast(b, tile).data
	// Look for a line through the middle day's high or low, including
	// the intervals on either side of the missing observation.
	plotted := func(sample int) bool {
		clear(r.dst.Pix)
		r.tessForecast(b, tile, p, p.card)
		for x := data.Min.X + sample*data.Dx()/6; x < data.Min.X+(sample+1)*data.Dx()/6; x++ {
			for y := data.Min.Y; y < data.Max.Y; y++ {
				if r.dst.RGBAAt(x, y) == p.accent {
					return true
				}
			}
		}
		return false
	}
	if !plotted(2) || !plotted(3) {
		t.Fatal("lost complete pair")
	}
	for _, bad := range []tessera.Day{{HasLow: true, Low: 0}, {HasLow: true, Low: 0, HasHigh: true, High: math.NaN()}, {HasLow: true, Low: 0, HasHigh: true, High: math.Inf(1)}} {
		tile.Days[1] = bad
		if plotted(2) || !plotted(3) {
			t.Errorf("missing high filled or actual zero low lost: %+v", bad)
		}
	}
	tile.Days[1] = tessera.Day{HasHigh: true, High: 0}
	if !plotted(2) || plotted(3) {
		t.Fatal("actual zero high lost or missing low filled")
	}
	tile.Days[1] = tessera.Day{Condition: "rainy"}
	if plotted(2) || plotted(3) {
		t.Fatal("bridged missing day")
	}
}

func TestTesseraDailyFlatRange(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	b := image.Rect(0, 0, 618, 478)
	r := newRenderer(image.NewRGBA(b))
	p := r.tessPalette()
	tile := tessera.Placed{Days: make([]tessera.Day, 7)}
	for i := range tile.Days {
		tile.Days[i] = tessera.Day{HasHigh: true, HasLow: true}
	}
	plan := planTessForecast(b, tile)
	if plan.count != len(tile.Days) {
		t.Fatal("room for a week, days lost")
	}
	if !r.tessDailyCurve(plan.data, tile, p, p.card, false) {
		t.Fatal("flat zero range hidden")
	}
	mid := plan.data.Min.Y + plan.data.Dy()/2
	for x := plan.data.Min.X + plan.data.Dx()/20; x < plan.data.Max.X-plan.data.Dx()/20; x++ {
		if r.dst.RGBAAt(x, mid) != p.accent {
			t.Fatalf("break in a complete flat series at %d", x)
		}
	}
	tile.Hourly = true
	if r.tessDailyCurve(plan.data, tile, p, p.card, false) {
		t.Fatal("rendered an hourly report as daily")
	}
}
