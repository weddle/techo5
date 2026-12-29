//go:build !dot && !spot

package display

import (
	"fmt"
	"hash/crc32"
	"image"
	"path/filepath"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraWeatherWeekTimeAxis(t *testing.T) {
	m := tessOneControl("weather.test", "cloudy", `{}`, `{"display":"hourly","size":"square"}`, `{"hours":[{"o":23,"h":13},{"o":24,"h":8},{"o":25,"h":7}]}`)
	tile := tessera.Place(m, 4, 3).Pages[0].Tiles[0]
	b := image.Rect(0, 0, 600, 220)
	if len(hourMarks(b, tile)) != 3 {
		t.Fatal("missing overnight curve")
	}
	for i, want := range []string{"11 PM", "12 AM", "1 AM"} {
		if got := tessForecastLabel(tile.Days[i], tile); got != want {
			t.Errorf("hour %d = %q, want %q", i, got, want)
		}
	}
	tile.Clock24h = true
	tile.Days[2].HourOffset += 24
	if tessHourDayMarker(tile.Days[0]) != "" || tessHourDayMarker(tile.Days[1]) != "+1" || tessHourDayMarker(tile.Days[2]) != "+2" {
		t.Fatal("wrong day marker at midnight")
	}
	if got := tessForecastLabel(tile.Days[2], tile); got != "01:00" || hourMarks(b, tile) != nil {
		t.Errorf("clock %q bridged a missing day", got)
	}
}

func TestTesseraWeatherWeekPrecipitation(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	m := tessOneControl("weather.test", "cloudy", `{"temperature":5,"temperature_unit":"°C","precipitation_unit":"mm"}`, `{"display":"forecast","size":"square"}`, `{"days":[{"w":6,"h":11,"l":7,"p":10,"r":0},{"w":0,"h":8,"l":3,"r":1.2},{"w":1,"h":9,"l":4,"r":3.4}],"hours":[{"o":23,"h":13,"r":0},{"o":24,"h":8,"r":1.2},{"o":25,"h":7,"r":3.4}]}`)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 960, 800)))
	pal := r.tessPalette()
	for _, hourly := range []bool{false, true} {
		tile := tessera.Place(m, 4, 3).Pages[0].Tiles[0]
		mode := "days"
		if hourly {
			tile.Hourly = true
			tile.Days = tile.Weather.Hours
			tile.Display = "hourly"
			mode = "hours"
		}
		for _, card := range []bool{false, true} {
			frame := func() uint32 {
				clear(r.dst.Pix)
				if card {
					c := tessInfo{paint: &r.paint, p: &tessera.Panel{Tile: tile, Mode: mode}, pal: pal, gap: 12}
					c.weatherCard()
				} else {
					r.tessForecast(r.dst.Bounds(), tile, pal, pal.card)
				}
				return crc32.ChecksumIEEE(r.dst.Pix)
			}
			for _, unit := range []string{"mm", ""} {
				tile.Weather.RainUnit = unit
				tile.Days[1].Rain = 1.2
				before := frame()
				tile.Days[1].Rain = .3
				if frame() == before {
					t.Errorf("missing rain %q on %s card=%t", unit, mode, card)
				}
			}
		}
	}
}

func TestTesseraWeatherWeekPaging(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	m := tessOneControl("weather.test", "rainy", `{"temperature":5,"temperature_unit":"°C","precipitation_unit":"mm"}`, `{"display":"hourly","size":"wide"}`, `{"days":[{"w":0,"h":5}],"hours":[{"o":23,"h":9,"r":0},{"o":24,"h":4,"r":0.3}]}`)
	tile := tessera.Place(m, 4, 3).Pages[0].Tiles[0]
	tile.Weather.Hours = make([]tessera.Day, 48)
	for i := range tile.Weather.Hours {
		tile.Weather.Hours[i] = tessera.Day{HasHigh: true, Name: fmt.Sprintf("%02d:00", i%24), HasOffset: true, HourOffset: i, HasRain: true, Rain: float64(i)}
	}
	for len(tile.Weather.Daily) < 7 {
		tile.Weather.Daily = append(tile.Weather.Daily, tile.Weather.Daily[0])
	}
	for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {480, 800}, {800, 480}, {1280, 800}} {
		r := newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		for _, mode := range []string{"hours", "days"} {
			for _, page := range []int{0, 999} {
				c := tessInfo{paint: &r.paint, p: &tessera.Panel{Tile: tile, Mode: mode, Page: page}, pal: r.tessPalette(), gap: max(5, min(20, min(sz.X, sz.Y)/52))}
				c.weatherCard()
				keys := map[string]bool{}
				for i, z := range c.zones {
					if !z.r.In(r.dst.Rect) || min(z.r.Dx(), z.r.Dy()) < 24 {
						t.Fatalf("invalid key %v on %v", z.r, sz)
					}
					for _, prev := range c.zones[:i] {
						if prev.r.Overlaps(z.r) {
							t.Fatalf("overlap on %v", sz)
						}
					}
					keys[z.ctl] = true
				}
				if !keys["panel-close"] || !keys["panel-weather-hours"] || !keys["panel-weather-days"] || mode == "hours" && (keys["panel-next"] != (page == 0) || keys["panel-prev"] != (page > 0)) {
					t.Errorf("%v %s page %d missing controls %v", sz, mode, page, keys)
				}
				if mode == "days" && sz.Y == 1920 && (keys["panel-next"] || keys["panel-prev"]) {
					t.Error("tall panel should fit all seven days")
				}
			}
		}
	}
}

func TestTesseraWeatherWeekEqualClockWidths(t *testing.T) {
	// At 69/70 and 83/84 pixels the clock would switch font sizes.
	for _, dimensions := range [][2]int{{556, 8}, {664, 8}, {1004, 12}} {
		width, n := dimensions[0], dimensions[1]
		b := image.Rect(13, 30, 13+width, 240)
		edge := b.Min.X
		for i := range n {
			cell := tessForecastColumn(b, i, n)
			if cell.Dx() != width/n || cell.Min.X < edge || cell.Min.X-edge > 1 || !cell.In(b) {
				t.Fatalf("width %d, column %d/%d at %v", width, i, n, cell)
			}
			edge = cell.Max.X
		}
		if b.Max.X-edge > 1 {
			t.Fatalf("unused space at %d", width)
		}
	}
}
