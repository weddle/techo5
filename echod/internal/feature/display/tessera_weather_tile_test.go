//go:build !dot && !spot

package display

import (
	"hash/crc32"
	"image"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// A weather scene can move behind the tile without ever moving through
// a digit, the location name or the condition on a different frame.
func TestTesseraWeatherSceneType(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	animated := weatherAnimation.Load()
	t.Cleanup(func() { weatherAnimation.Store(animated) })
	weatherAnimation.Store(true)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 960, 800)))
	p := r.tessPalette()
	at := time.Date(2026, 12, 29, 14, 35, 0, 0, time.UTC)
	tile := tessera.Placed{Name: "West", Value: "22°F · Snowy", Entity: "weather.west", State: "snowy", Icon: "weather-snowy", Face: &tessera.Face{Kind: "sky"}}
	for _, size := range []image.Point{{104, 81}, {303, 233}, {618, 233}, {132, 660}} {
		b := image.Rectangle{Max: size}.Add(image.Pt(14, 13))
		plan := planSky(b)
		fields := []image.Rectangle{plan.title, plan.reading, plan.condition, plan.scene}
		for i, f := range fields {
			if f.Empty() || !f.In(b) {
				t.Fatalf("%v invalid region %v", size, f)
			}
			for _, prev := range fields[:i] {
				if f.Overlaps(prev) {
					t.Fatalf("%v overlaps %v", f, prev)
				}
			}
		}
		frame := func(v tessera.Placed, now time.Time) [4]uint32 {
			clear(r.dst.Pix)
			r.tessSky(b, v, p, now)
			var sums [4]uint32
			for i, f := range fields {
				for y := f.Min.Y; y < f.Max.Y; y++ {
					start := r.dst.PixOffset(f.Min.X, y)
					sums[i] = crc32.Update(sums[i], crc32.IEEETable, r.dst.Pix[start:start+4*f.Dx()])
				}
			}
			return sums
		}
		original := frame(tile, at)
		later := frame(tile, at.Add(time.Second))
		if !slices.Equal(original[:3], later[:3]) || original[3] == later[3] {
			t.Errorf("%v moving type or still snow", size)
		}
		other := tile
		other.Icon = ""
		if frame(other, at) != original {
			t.Errorf("%v duplicate weather glyph", size)
		}
		other.Name = "East"
		if frame(other, at)[0] == original[0] {
			t.Errorf("%v missing name", size)
		}
		other.Value = "17°C · Rainy"
		updated := frame(other, at)
		if updated[1] == original[1] || updated[2] == original[2] {
			t.Errorf("%v temperature or condition missing", size)
		}
	}
	for _, condition := range []string{"snowy", "cloudy", "sunny", "rainy", "fog", "lightning"} {
		for _, when := range []artTime{artDawn, artDay, artDusk, artNight} {
			top, low := artKey{when: when, cond: artCondFor(condition)}.skyColors()
			top, low = skyBackdrop(top), skyBackdrop(low)
			for j := range 21 {
				if colorContrast(lerp(top, low, float64(j)/20), rgb(0xffffff)) < 4.5 {
					t.Errorf("low text contrast for %s at %v", condition, when)
				}
			}
		}
	}
}

func TestTesseraWeatherNoIsolatedHourGap(t *testing.T) {
	tile := tessera.Placed{Hourly: true}
	for _, name := range []string{"01:56", "02:56", "03:56", "04:56", "05:56", "06:56"} {
		tile.Days = append(tile.Days, tessera.Day{Name: name, HasHigh: true})
	}
	for _, twentyFour := range []bool{true, false} {
		tile.Clock24h = twentyFour
		for _, width := range []int{492, 572, 736} {
			got := hourMarks(image.Rect(0, 0, width, 254), tile)
			if !slices.Equal(got, []int{0, 1, 2, 3, 4, 5}) {
				t.Errorf("24h=%t width=%d marks=%v", twentyFour, width, got)
			}
		}
	}
}

func TestTesseraWeatherHourlyAxis(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	b := image.Rect(4, 4, 382, 210)
	tile := tessera.Placed{Clock24h: true, Hourly: true, Icon: "weather-cloudy"}
	for i, name := range []string{"21:30", "22:30", "23:30", "00:30", "01:30", "02:30"} {
		tile.Days = append(tile.Days, tessera.Day{Name: name, Condition: "cloudy", High: float64(i + 51), HasHigh: true})
	}
	marks := hourMarks(b, tile)
	if !slices.Equal(marks, []int{0, 3, 5}) {
		t.Fatalf("time marks %v", marks)
	}
	tile.Clock24h = false
	if tessForecastLabel(tile.Days[marks[1]], tile) != "12:30 AM" {
		t.Fatal("overnight labels must keep minutes")
	}
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 390, 218)))
	p := r.tessPalette()
	chart := func() uint32 {
		clear(r.dst.Pix)
		if !r.tessHourChart(b, tile, p, p.card) {
			t.Fatal("missing hourly plot")
		}
		return crc32.ChecksumIEEE(r.dst.Pix)
	}
	first := chart()
	tile.Days[1].High = 54
	if chart() == first {
		t.Fatal("thinned labels must not discard intermediate readings")
	}
	for _, bad := range []string{"", "22:00", "21:30", "invalid"} {
		tile.Days[1].Name = bad
		if hourMarks(b, tile) != nil {
			t.Error("invented hours for malformed series")
		}
	}
	tile.Days[1].Name = "22:30"
	tile.Days[1].HasHigh = false
	if hourMarks(b, tile) != nil {
		t.Error("invented temperature for missing sample")
	}
}

func TestTesseraWeatherCurrentAndMissingForecast(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 640, 480)))
	p := r.tessPalette()
	b := image.Rect(8, 8, 626, 462)
	tile := tessera.Placed{Entity: "weather.home", Rows: 2, Cols: 2, Name: "West", Value: "13°C · Partly cloudy", Icon: "weather-partly-cloudy", Weather: &tessera.WeatherCard{}}
	render := func() uint32 {
		clear(r.dst.Pix)
		if !r.tessWeatherTile(b, tile, p, p.card) {
			t.Fatal("no weather tile")
		}
		return crc32.ChecksumIEEE(r.dst.Pix)
	}
	standard := render()
	tile.Display = "forecast"
	if render() != standard {
		t.Error("missing forecast must still show current reading")
	}
	tile.Display = ""
	day := tessera.Day{Name: "Mo", HasHigh: true, HasLow: true, High: 15, Low: 6}
	tile.Days = []tessera.Day{day}
	tile.Weather.Daily = tile.Days
	if render() != standard {
		t.Error("standard tile became a forecast")
	}
	tile.Icon = ""
	if render() == standard {
		t.Error("hidden icon ignored")
	}
	tile.Display = "hourly"
	tile.Hourly = true
	tile.Rows = 1
	tile.Days = nil
	b.Max.Y = 241
	for i, tm := range []string{"21:30", "22:30", "23:30"} {
		tile.Days = append(tile.Days, tessera.Day{Name: tm, HasHigh: true, High: float64(i)})
	}
	withRange := render()
	tile.Weather.Daily = nil
	if render() == withRange {
		t.Error("current high and low not tied to supplied daily pair")
	}
}

func TestTesseraWeatherWatchAndHiddenConditions(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 640, 260)))
	p := r.tessPalette()
	b := image.Rect(4, 4, 622, 237)
	tile := tessera.Placed{Entity: "weather.demo", Name: "Outdoor", Icon: "weather-sunny", Face: &tessera.Face{Kind: "watch"}}
	frame := func(name, reading string) (uint32, uint32) {
		tile.Name, tile.Value = name, reading
		clear(r.dst.Pix)
		if zones, ok := r.tessFace(b, tile, p, p.card, time.Time{}); !ok || len(zones) != 0 {
			t.Fatal("weather watch did not render cleanly")
		}
		parts := r.dst.PixOffset(0, 102)
		return crc32.ChecksumIEEE(r.dst.Pix[:parts]), crc32.ChecksumIEEE(r.dst.Pix[parts:])
	}
	head, bottom := frame("Outdoor", "13,5°C · Sunny")
	if h, v := frame("Garden", "13,5°C · Partly cloudy"); h == head || v != bottom {
		t.Fatal("name or condition changed large temperature")
	}
	if _, v := frame("Outdoor", "35,5°F · Sunny"); v == bottom {
		t.Fatal("lost reading")
	}
	if h, v := frame("Outdoor", "Snowy"); h == head || v == bottom {
		t.Fatal("lost condition-only reading")
	}
	tile.Days = []tessera.Day{{Name: "Mo", Condition: "rainy", HasHigh: true, High: -10, HasLow: true, Low: -12}}
	columns := func() uint32 {
		clear(r.dst.Pix)
		r.tessForecastColumns(b, tile, p, p.card)
		return crc32.ChecksumIEEE(r.dst.Pix)
	}
	shown := columns()
	tile.Icon = ""
	hidden := columns()
	tile.Days[0].Condition = "cloudy"
	if hidden == shown || columns() != hidden {
		t.Fatal("hidden icon affected forecast")
	}
}
