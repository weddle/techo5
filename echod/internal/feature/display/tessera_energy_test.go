//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraEnergyResponsive(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "test.json"))
	day := tessera.EnergyDay{Total: new(12.25), Sources: []string{"battery", "charge"}, Series: [][]*float64{{new(2.), new(3.), nil, nil, nil, nil, nil}, {nil, new(1.), new(2.), nil, nil, nil, nil}}, Current: 3}
	for _, sz := range []image.Point{{1280, 800}, {240, 240}, {240, 320}, {320, 240}, {240, 640}, {640, 240}, {800, 480}, {960, 480}, {1024, 600}, {1920, 1080}, {600, 1024}, {1024, 1024}, {2560, 720}} {
		frame := image.NewRGBA(image.Rectangle{Max: sz})
		r := newRenderer(frame)
		for _, what := range []string{"storage", "devices", "device", "retry"} {
			d := &tessera.EnergyReport{EnergyDay: day, Count: 7, Start: 1798502400, Offset: 3600, Tabs: 7, Totals: []float64{5, 3}, Flow: []float64{2, 1, 4, 1}, Percent: new(71.), Capacity: new(8.), Charge: []*float64{new(10.), new(33.), new(55.), nil, nil, nil, nil}}
			a := &tessera.EnergyView{What: what, Span: "week", Scope: 31, Tabs: 7, Report: d, House: what != "device", Back: 1}
			if what == "devices" {
				n := 4
				if sz.Y < 320 {
					n = 2
				}
				for i := range n {
					d.Rows = append(d.Rows, tessera.EnergyRow{Name: "Desktop computer with a long name", Inside: i, Value: 1, Color: i})
				}
				d.Max, d.Page, d.Pages = 2, 1, 3
			}
			if what == "retry" {
				a.TimedOut = true
				a.Report = nil
			}
			p := tessera.Placed{Entity: "screen.energy_today", Name: "Energy", Clock24h: true}
			v := tessera.View{Rev: "review", Pages: []tessera.PageView{{Tiles: []tessera.Placed{p}}}, Panel: &tessera.Panel{Tile: p, Energy: a}}
			r.tesseraPage(v, true, 0, dashAdjusting{entity: p.Entity, kind: historyCursor, value: .25}, time.Time{})
			zones, _ := r.dash()
			counts := map[string]int{}
			for i, z := range zones {
				if z.tessRev != v.Rev || !z.r.In(frame.Bounds()) || min(z.r.Dx(), z.r.Dy()) < 24 || !z.tessPanel || z.adjust != nil || z.entity != p.Entity || z.ctl != historyCursor && !strings.HasPrefix(z.ctl, "panel-energy:31:") {
					t.Errorf("%v %s unsafe target %q %v", sz, what, z.ctl, z.r)
				}
				for _, before := range zones[:i] {
					if z.r.Overlaps(before.r) {
						t.Errorf("%v %s overlaps %s", sz, z.ctl, before.ctl)
					}
				}
				counts[z.ctl]++
			}
			for _, key := range []string{"day", "week", "month", "year", "earlier", "later", "back"} {
				if counts[a.Key(key)] != 1 {
					t.Errorf("%v %s missing key %s", sz, what, key)
				}
			}
			if (counts[a.Key("usage")] == 1) != a.House || what == "retry" && counts[a.Key("retry")] != 1 || what == "devices" && (counts[a.Key("row:0")] != 1 || counts[a.Key("prev")] != 1 || counts[a.Key("next")] != 1) || (counts[historyCursor] == 1) != (what == "device" || what == "storage") {
				t.Errorf("%v %s controls %+v", sz, what, counts)
			}
		}
	}
}

func TestTesseraEnergyChart(t *testing.T) {
	day := &tessera.EnergyDay{Sources: []string{"solar", "grid"}, Series: [][]*float64{{new(1.), nil, new(0.), nil}, {new(2.), nil, nil, nil}}, Forecast: []float64{0, 0, 0, 4}, Current: 2}
	if out, _, known := energyBucket(day, 0, false); !known || out != 3 {
		t.Fatal("lost source")
	}
	if _, _, known := energyBucket(day, 1, false); known {
		t.Fatal("gap counted as zero")
	}
	if out, _, known := energyBucket(day, 2, false); !known || out != 0 {
		t.Fatal("zero lost")
	}
	day.Sources = []string{"battery", "charge"}
	if out, in, known := energyBucket(day, 0, true); !known || out != 1 || in != 2 {
		t.Fatal("charge mixed with discharge")
	}
	a := &tessera.EnergyView{Span: "day", Report: &tessera.EnergyReport{Start: 1798502400, Offset: 3600}}
	if energyDate(a, 2, true) != "03:00" {
		t.Fatal("receiver used its own timezone")
	}
}

func TestTesseraEnergyBucketPositions(t *testing.T) {
	// Clock changes affect the number of hours. Calendar months also
	// vary in length. A gap must never move the last bucket to the left.
	for _, n := range []int{23, 24, 25, 28, 29, 30, 31} {
		samples := make([]*float64, n)
		samples[0], samples[2], samples[n-1] = new(1.), new(0.), new(3.)
		day := &tessera.EnergyDay{Sources: []string{"grid"}, Series: [][]*float64{samples}, Current: n - 1}
		b := image.Rect(0, 0, 10*n, 30)
		r := newRenderer(image.NewRGBA(b))
		p := r.tessPalette()
		if peak := r.energyBars(b, day, p, p.card, false, -1, nil); peak != 3 {
			t.Errorf("%d buckets: peak=%v", n, peak)
		}
		for index, want := range map[int]int{0: 10, 1: 0, 2: 1, n - 2: 0, n - 1: 30} {
			x := index*10 + 5
			got := 0
			for y := range b.Dy() {
				if r.dst.RGBAAt(x, y).A != 0 {
					got++
				}
			}
			if got != want {
				t.Errorf("%d buckets: index %d painted %d rows, want %d", n, index, got, want)
			}
		}
	}
}
