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

func TestTesseraForecastSpans(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	for _, ex := range []struct {
		w, h              int
		hourly, h24, down bool
		want              int
	}{
		{235, 185, true, true, false, 4}, {235, 185, false, true, false, 5},
		{235, 86, true, true, false, 3}, {235, 86, false, true, false, 4},
		{359, 185, true, true, false, 4}, {604, 432, true, false, false, 6},
		{979, 482, true, true, false, 6}, {1280, 800, false, false, false, 5},
		{104, 650, true, true, true, 6}, {132, 660, false, true, true, 5},
		{768, 1280, true, false, true, 6}, {68, 37, false, true, false, 0},
	} {
		tile := tessera.Placed{Clock24h: ex.h24, Hourly: ex.hourly, Icon: "weather-rainy", State: "rainy", Name: "Weather", Value: "68°F · Rainy"}
		for i := 0; i < 5 || i == 5 && ex.hourly; i++ {
			d := tessera.Day{Name: "Tu", Condition: "cloudy", High: float64(i + 1), HasHigh: true, HasLow: !ex.hourly, Low: float64(-i), HasChance: true, Chance: 50}
			if ex.hourly {
				d.Name = "12:30"
			}
			tile.Days = append(tile.Days, d)
		}
		b := image.Rect(8, 8, 8+ex.w, 8+ex.h)
		p := planTessForecast(b, tile)
		if p.count < ex.want || (ex.want == 0 && p.count != 0) || p.down != ex.down || !p.data.In(b) || !p.now.In(b) || p.now.Overlaps(p.data) {
			t.Errorf("%+v invalid plan %+v", ex, p)
			continue
		}
		im := image.NewRGBA(b.Inset(-8))
		r := newRenderer(im)
		pal := dashPal{text: color.RGBA{255, 255, 255, 255}, sub: color.RGBA{200, 200, 200, 255}, accent: color.RGBA{255, 200, 0, 255}, card: color.RGBA{30, 30, 30, 255}}
		r.tessForecast(b, tile, pal, pal.card)
		marks := make([]int, p.count)
		for y := 0; y < im.Bounds().Max.Y; y++ {
			for x := 0; x < im.Bounds().Max.X; x++ {
				if im.RGBAAt(x, y).A == 0 {
					continue
				}
				at := image.Pt(x, y)
				if !at.In(b) {
					t.Fatalf("%+v: escaped tile at %v", ex, at)
				}
				if at.In(p.data) {
					index := (x - p.data.Min.X) * p.count / p.data.Dx()
					if p.down {
						index = (y - p.data.Min.Y) * p.count / p.data.Dy()
					}
					marks[index]++
				}
			}
		}
		for i, n := range marks {
			if n < 10 {
				t.Errorf("%+v: empty forecast cell %d", ex, i)
			}
		}
	}
}

func TestTesseraForecastValues(t *testing.T) {
	for input, want := range map[string]string{"00:00": "12 AM", "12:00": "12 PM", "13:15": "1:15 PM", "bad": "bad"} {
		d := tessera.Day{Name: input}
		if tessForecastLabel(d, tessera.Placed{Hourly: true}) != want || tessForecastLabel(d, tessera.Placed{Hourly: true, Clock24h: true}) != input || tessForecastLabel(d, tessera.Placed{}) != input {
			t.Errorf("time %s", input)
		}
	}
	if tessMeasure(-.1, true, "°") != "0°" || tessMeasure(-2.5, true, "°") != "-3°" || tessMeasure(0, true, "%") != "0%" || tessMeasure(1, false, "°") != "" || tessMeasure(math.NaN(), true, "°") != "" {
		t.Error("forecast value formatting")
	}
}
