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

func TestTesseraWeatherHourlyShallowTile(t *testing.T) {
	// The page bar can leave a two-row tile just short of a chart.
	tile := tessera.Placed{Hourly: true}
	for i := range 48 {
		h := 14 + i
		tile.Days = append(tile.Days, tessera.Day{Name: fmt.Sprintf("%02d:00", h%24), HourOffset: h, HasOffset: true, HasHigh: true, High: float64(i)})
	}
	for _, size := range []image.Point{{231, 209}, {352, 209}, {259, 206}} {
		box := image.Rectangle{Max: size}.Add(image.Pt(5, 27))
		for _, n := range []int{6, 48} {
			v := tile
			v.Days = v.Days[:n]
			plan := planTessForecast(box, v)
			marks := hourMarks(plan.data, v)
			if plan.down || plan.side || len(marks) < 2 || marks[0] != 0 || marks[len(marks)-1] != n-1 {
				t.Errorf("%v: lost %d-hour chart in %+v", size, n, plan)
			}
			if plan.now.Dy() < 56 || plan.data.Min.Y-plan.now.Max.Y < 8 || !plan.data.In(box) || !plan.now.In(box) {
				t.Errorf("%v: crowded reading or chart in %+v", size, plan)
			}
		}
	}

	box := image.Rect(0, 0, 231, 209)
	columns := func(b image.Rectangle, heading int) {
		t.Helper()
		plan := planTessForecast(b, tile)
		if plan.count == 0 || len(hourMarks(plan.data, tile)) != 0 || plan.now.Dy() != heading {
			t.Errorf("expected unchanged columns in %v, got %+v", b, plan)
		}
	}
	columns(image.Rect(0, 0, 231, 185), 55)
	columns(image.Rect(0, 0, 189, 205), 62)
	tile.Days[5].HasHigh = false
	columns(box, 63)
	tile.Days[5].HasHigh = true
	tile.Days[9].HourOffset++
	columns(box, 63)
	tile.Days = tile.Days[:8]
	for i := range tile.Days {
		tile.Days[i].HasOffset = false
		tile.Days[i].HasChance = true
	}
	columns(box, 63)
}
