//go:build !dot && !spot

package display

import (
	"fmt"
	"hash/crc32"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraWeatherHourlyPortraitRows(t *testing.T) {
	tile := tessera.Placed{Hourly: true, Clock24h: true}
	for i := range 48 {
		h := 14 + i
		tile.Days = append(tile.Days, tessera.Day{Name: fmt.Sprintf("%02d:00", h%24), HasOffset: true, HourOffset: h, HasHigh: true, High: float64(i)})
	}
	for _, tc := range []struct{ height, count int }{
		{688, 11}, {694, 11}, {1178, 22}, {680, 10},
	} {
		box := image.Rect(3, 27, 237, 27+tc.height)
		p := planTessForecast(box, tile)
		if !p.down || p.count != tc.count || p.data.Dy() < 44*tc.count || p.now.Dy() != 180 || p.data.Min.Y-p.now.Max.Y < 5 || box.Max.Y-p.data.Max.Y < 5 {
			t.Errorf("height %d: want %d complete rows below current conditions, got %+v", tc.height, tc.count, p)
		}
		short := tile
		short.Days = tile.Days[:6]
		q := planTessForecast(box, short)
		if q.count != 6 || q.now != p.now || q.data.Min.Y-q.now.Max.Y != 11 || box.Max.Y-q.data.Max.Y != 11 {
			t.Errorf("height %d: changed spacing for a short series: %+v", tc.height, q)
		}
	}
	// The taller clock face in a wide row needs the extra height.
	if p := planTessForecast(image.Rect(0, 0, 306, 612), tile); !p.down || p.count != 8 || p.data.Dy() != 388 {
		t.Errorf("compressed wide rows: %+v", p)
	}
}

func TestTesseraWeatherHourlyCompactRain(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	tile := tessera.Placed{Hourly: true, Icon: "weather-rainy", Name: "Weather", Value: "49°F · Rainy", Days: []tessera.Day{
		{Name: "14:00", Condition: "sunny", High: 46, HasHigh: true, HasRain: true, HasChance: true},
		{Name: "15:00", Condition: "cloudy", High: 51, HasHigh: true, HasRain: true, Rain: .2, HasChance: true, Chance: 4},
	}}
	box := image.Rect(3, 27, 237, 132)
	r := newRenderer(image.NewRGBA(box))
	pal := r.tessPalette()
	draw := func() uint32 {
		clear(r.dst.Pix)
		r.tessForecast(box, tile, pal, pal.card)
		return crc32.ChecksumIEEE(r.dst.Pix)
	}
	for i := range tile.Days {
		before := draw()
		tile.Days[i].Chance++
		if draw() == before {
			t.Errorf("hour %d missing precipitation chance", i)
		}
		tile.Days[i].Chance--
		tile.Days[i].Rain += .1
		if draw() == before {
			t.Errorf("hour %d missing rain amount", i)
		}
		tile.Days[i].Rain -= .1
	}
}

func TestTesseraWeatherWatchCompactCondition(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 480, 240)))
	pal := r.tessPalette()
	tile := tessera.Placed{Entity: "weather.test", Name: "Weather", State: "rainy", Face: &tessera.Face{Kind: "watch"}}
	for _, size := range []image.Point{{114, 104}, {311, 104}, {231, 102}} {
		box := image.Rectangle{Max: size}
		draw := func(value string) (uint32, uint32) {
			clear(r.dst.Pix)
			tile.Value = value
			if zones, ok := r.tessFace(box, tile, pal, pal.card, time.Time{}); !ok || len(zones) != 0 {
				t.Fatal("expected a read-only weather face")
			}
			split := r.dst.PixOffset(0, 38)
			return crc32.ChecksumIEEE(r.dst.Pix[:split]), crc32.ChecksumIEEE(r.dst.Pix[split:])
		}
		for _, icon := range []string{"weather-rainy", ""} {
			tile.Icon = icon
			head, temp := draw("68°F · Rainy")
			if h, v := draw("68°F · Sunny"); h == head || v != temp {
				t.Errorf("%v: lost condition or moved reading with icon %q", size, tile.Icon)
			}
		}
	}
}
