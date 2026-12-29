//go:build !dot && !spot

package display

import (
	"fmt"
	"hash/crc32"
	"image"
	"math"
	"path/filepath"
	"slices"
	"testing"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Two complete cycles. Labelling just the two endpoints and the middle
// gives the same rounded low three times, hiding both overnight highs.
func TestTesseraWeatherHourlyPeaks(t *testing.T) {
	tile := tessera.Placed{Hourly: true, Icon: "weather-cloudy"}
	for i := range 48 {
		hour := i + 14
		temp := 55 + 10*math.Cos(float64(i-11)*math.Pi/12)
		tile.Days = append(tile.Days, tessera.Day{Name: fmt.Sprintf("%02d:00", hour%24), HourOffset: hour, HasOffset: true, HasHigh: true, High: temp, Condition: "cloudy"})
	}
	for _, h24 := range []bool{true, false} {
		tile.Clock24h = h24
		for _, size := range []image.Point{{183, 123}, {212, 125}, {237, 156}, {370, 214}, {551, 278}, {1180, 450}} {
			marks := hourMarks(image.Rectangle{Max: size}, tile)
			if !slices.IsSorted(marks) || len(slices.Compact(slices.Clone(marks))) != len(marks) {
				t.Fatalf("out of order or duplicate labels %v", marks)
			}
			for _, i := range []int{0, 11, 23, 35, 47} {
				if !slices.Contains(marks, i) {
					t.Errorf("24h=%t, size=%v, missing hour %d in %v", h24, size, i, marks)
				}
			}
		}
	}
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	b := image.Rect(0, 0, 370, 214)
	r := newRenderer(image.NewRGBA(b))
	p := r.tessPalette()
	draw := func() uint32 {
		clear(r.dst.Pix)
		if !r.tessHourChart(b, tile, p, p.card) {
			t.Fatal("missing chart")
		}
		return crc32.ChecksumIEEE(r.dst.Pix)
	}
	before := draw()
	tile.Days[43].High -= 1
	if draw() == before {
		t.Error("unlabelled second day reading did not reach the curve")
	}
	shown := draw()
	tile.Icon = ""
	hidden := draw()
	if shown == hidden {
		t.Error("forecast icons missing")
	}
	tile.Days[35].Condition = "sunny"
	if draw() != hidden {
		t.Error("condition visible with icons hidden")
	}
	for _, delta := range []int{-1, 1} {
		tile.Days[29].HourOffset += delta
		if hourMarks(b, tile) != nil {
			t.Error("chart crossed a repeated or missing hour")
		}
		tile.Days[29].HourOffset -= delta
	}
}

func TestTesseraWeatherHourlyDayHeadings(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "cfg"))
	t.Cleanup(func() { _ = config.Set().Screen().Language("") })
	if err := config.Set().Screen().Language("fr"); err != nil {
		t.Fatal(err)
	}
	for offset, want := range map[int]string{-1: "hier", 0: "Aujourd'hui", 23: "Aujourd'hui", 24: "Demain", 47: "Demain", 48: "dans 2 jours"} {
		if got := tessHourHeading(tessera.Day{HourOffset: offset, HasOffset: true}); got != want {
			t.Errorf("offset %d got %q, want %q", offset, got, want)
		}
	}
	if got := tessHourHeading(tessera.Day{Name: "00:00"}); got != "" {
		t.Errorf("unanchored time got a day %q", got)
	}
}
