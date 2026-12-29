//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraLargeTextBaselineGap(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1920, 1080)))
	for _, size := range []int{70, 100, 125, 150} {
		r.textSize = size
		sub := r.textFace(false, 20)
		for _, top := range []int{25, 40} {
			face := r.textFace(true, top)
			gap := tessBaselineGap(face, sub, 56)
			if gap < 56 || gap-sub.Metrics().Ascent.Ceil() <= face.Metrics().Descent.Ceil() {
				t.Fatalf("%d%%: adjacent lines overlap for size %d", size, top)
			}
		}
	}
}

func TestTesseraScaleFollowsSpan(t *testing.T) {
	for _, width := range []int{240, 800, 960, 1280, 1920} {
		r := &paint{sNum: width, sDen: drawnFor}
		single := r.tessScale(image.Rect(0, 0, 104, 81))
		square := r.tessScale(image.Rect(0, 0, 218, 172))
		if single < 240 || single > 81*drawnFor/118 || square <= single || square > 218*drawnFor/150 {
			t.Errorf("width %d: single %d, square %d", width, single, square)
		}
		if wide := r.tessScale(image.Rect(0, 0, 560, 81)); wide > 81*drawnFor/118 {
			t.Errorf("short row on width %d scales beyond its height: %d", width, wide)
		}
	}
}

func testTessGridView(cols, rows, offset int) tessera.View {
	clock := &tessera.Face{Kind: "screen.clock", Style: "analog"}
	x := 4.75
	energy := &tessera.EnergyDay{Total: &x, Series: [][]*float64{{&x, nil, &x}}}
	examples := []tessera.Placed{
		{Entity: "screen.clock", Face: clock},
		{Entity: "light.lamp", Name: "Reading lamp", Icon: "lightbulb", State: "on", On: true, Value: "On · 52%", Toggle: true, Taps: true},
		{Entity: "sensor.room", Name: "Humidity", Icon: "water", Value: "48%", Face: &tessera.Face{Kind: "meter", Meter: &tessera.Meter{Value: 48, Max: 100}}},
		{Entity: "screen.energy", Name: "Power", Face: &tessera.Face{Kind: "screen.energy", Power: &tessera.Power{Watts: []float64{750, 150, 0, 0, 0, 900}, Sources: 3}}},
		{Entity: "timer.tea", Name: "Tea", State: "active", Taps: true, Face: &tessera.Face{Kind: "timer", Duration: 300, Remaining: 124}},
		{Entity: "calendar.events", Name: "Calendar", Face: &tessera.Face{Kind: "agenda", Agenda: &tessera.Agenda{Year: 2026, Month: 6, Day: 10, Events: []tessera.Event{{Start: 900, End: 960, Title: "Practice"}}}}},
		{Entity: "sensor.air", Name: "Carbon dioxide", Value: "642 ppm", Face: &tessera.Face{Kind: "meter", Style: "tape", Meter: &tessera.Meter{Value: 642, Min: 400, Max: 1600}}},
		{Entity: "screen.energy_today", Name: "Today", Face: &tessera.Face{Kind: "screen.energy_today", Energy: energy}},
		{Entity: "media_player.desk", Name: "Studio", State: "playing", Icon: "speaker", Taps: true, Value: "Music", Controls: []string{"volume", "playback"}, Volume: .42},
		{Entity: "cover.shade", Name: "Shades", State: "open", Icon: "blinds", Taps: true, Value: "Open", Controls: []string{"buttons"}},
		{Entity: "sensor.outside", Name: "Weather", Icon: "weather-cloudy", Value: "42 °F", Face: &tessera.Face{Kind: "watch"}},
		{Entity: "screen.clock", Name: "Clock", Face: &tessera.Face{Kind: "screen.clock", Style: "flip"}},
	}
	v := tessera.View{Rev: "0123456789abcdef", Columns: cols, Rows: rows, Pages: make([]tessera.PageView, 8)}
	v.Pages[0].Title = "Overview"
	for i := 0; i < cols*rows; i++ {
		item := examples[(offset+i)%len(examples)]
		item.I, item.Row, item.Col, item.Cols, item.Rows = i, i/cols, i%cols, 1, 1
		v.Pages[0].Tiles = append(v.Pages[0].Tiles, item)
	}
	return v
}

func checkTessGrid(t *testing.T, r *renderer, v tessera.View) {
	t.Helper()
	r.tesseraPage(v, true, 0, dashAdjusting{}, time.Date(2026, 6, 10, 14, 35, 0, 0, time.UTC))
	zones, _ := r.dash()
	bounds := r.dst.Bounds()
	var boxes, ctl []dashTile
	for _, z := range zones {
		if z.r.Empty() || !z.r.In(bounds) {
			t.Fatalf("%v %dx%d: invalid target %v, %q", bounds, v.Columns, v.Rows, z.r, z.ctl)
		}
		if z.page > 0 || z.ctl != "" {
			ctl = append(ctl, z)
			continue
		}
		for _, old := range boxes {
			if old.r.Overlaps(z.r) {
				t.Fatalf("overlapping tiles %v and %v", old.r, z.r)
			}
		}
		boxes = append(boxes, z)
	}
	if len(boxes) != v.Columns*v.Rows {
		t.Fatalf("%d card targets, expected %d", len(boxes), v.Columns*v.Rows)
	}
	for j, z := range ctl {
		if z.page == 0 && (z.tess < 1 || z.tess > len(boxes) || !z.r.In(boxes[z.tess-1].r)) {
			t.Fatalf("%v %dx%d: %q outside its card, %v", bounds, v.Columns, v.Rows, z.ctl, z.r)
		}
		for _, old := range ctl[:j] {
			if z.r.Overlaps(old.r) {
				t.Fatalf("%v: %v %q overlaps %v %q", bounds, z.r, z.ctl, old.r, old.ctl)
			}
		}
		if z.page != 0 {
			for _, b := range boxes {
				if z.r.Overlaps(b.r) {
					t.Fatalf("page control %v overlaps card %v", z.r, b.r)
				}
			}
		}
	}
}

// All fixed rectangular screens, common Panel landscape/portrait sizes,
// the smallest and largest accepted canvases, and extreme aspect ratios.
func TestTesseraGridTargets(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	for _, c := range [][4]int{
		{800, 480, 4, 2}, {960, 480, 4, 2}, {1024, 600, 5, 3}, {1280, 800, 4, 3}, {1920, 1080, 5, 3},
		{800, 480, 6, 4}, {960, 480, 8, 4}, {1024, 600, 8, 5}, {1280, 800, 8, 5}, {1920, 1080, 8, 5},
		{768, 1280, 5, 8}, {800, 1280, 3, 4}, {1280, 768, 5, 3}, {1080, 1920, 5, 8},
		{240, 240, 2, 2}, {1920, 240, 8, 2}, {240, 1920, 2, 8}, {1920, 1920, 5, 5},
	} {
		r := newRenderer(image.NewRGBA(image.Rect(0, 0, c[0], c[1])))
		for off := 0; off < 12; off += c[2] * c[3] {
			checkTessGrid(t, r, testTessGridView(c[2], c[3], off))
		}
	}
}
