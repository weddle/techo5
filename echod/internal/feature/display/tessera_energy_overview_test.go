//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraEnergyOverview(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "test.json"))
	report := &tessera.EnergyReport{EnergyDay: tessera.EnergyDay{Total: new(3.), Sources: []string{"grid"}, Series: [][]*float64{{new(3.), nil, nil, nil, nil, nil, nil}}}, Start: 1798416000, Count: 7, Totals: []float64{3}, Tabs: 5}
	list := &tessera.EnergyReport{Tracked: 2, Untracked: 1, Max: 1, Pages: 2, Rows: []tessera.EnergyRow{{Name: "Equipment 4", Value: 1}, {Name: "Workshop", Inside: 2, Value: .75}, {Name: "Charger", Value: .25}, {Name: "Other", Value: 0}}}
	for _, tc := range []struct {
		name string
		w, h int
		show bool
	}{
		{"wide", 1280, 800, true}, {"smallest", 800, 480, true}, {"tall", 800, 1280, true},
		{"square", 240, 240, false}, {"portrait", 240, 1920, false}, {"short", 1920, 240, false},
		{"waiting", 1280, 800, false}, {"empty", 1280, 800, false}, {"revoked", 1280, 800, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &tessera.EnergyView{Scope: 7, What: "usage", Span: "week", House: true, Tabs: 5, Report: report, Equipment: list}
			switch tc.name {
			case "waiting":
				a.Equipment = nil
			case "empty":
				a.Equipment = &tessera.EnergyReport{Pages: 1}
			case "revoked":
				a.Tabs = 1
			}
			p := tessera.Placed{Entity: "screen.energy_today", Name: "Energy", Clock24h: true}
			v := tessera.View{Rev: "r", Pages: []tessera.PageView{{Tiles: []tessera.Placed{p}}}, Panel: &tessera.Panel{Tile: p, Energy: a}}
			b := image.Rect(0, 0, tc.w, tc.h)
			r := newRenderer(image.NewRGBA(b))
			r.tesseraLayout(v, true, 0, dashAdjusting{}, time.Time{}, image.Rectangle{})
			keys, _ := r.dash()
			seen := map[string]image.Rectangle{}
			for _, z := range keys {
				if !z.r.In(b) || min(z.r.Dx(), z.r.Dy()) < 24 || !z.tessPanel || z.entity != p.Entity || z.tessRev != v.Rev {
					t.Fatalf("invalid panel target %s %v", z.ctl, z.r)
				}
				for id, prev := range seen {
					if prev.Overlaps(z.r) || id == z.ctl {
						t.Fatalf("%s collides with %s", z.ctl, id)
					}
				}
				seen[z.ctl] = z.r
			}
			chart := seen[historyCursor]
			if chart.Empty() || seen[a.Key("week")].Empty() || seen[a.Key("devices")].Empty() == a.Tab("devices") {
				t.Fatal("missing chart or permitted tab")
			}
			for _, k := range []string{"equipment:0", "equipment:1", "equipment:2", "equipment:3"} {
				row, ok := seen[a.Key(k)]
				if ok != tc.show || ok && (row.Min.X <= chart.Max.X || row.Dy() < 42) {
					t.Fatalf("bad equipment target %s %v, chart %v", k, row, chart)
				}
			}
		})
	}
}

func TestTesseraEnergyMix(t *testing.T) {
	d := &tessera.EnergyReport{
		EnergyDay: tessera.EnergyDay{Total: new(4.), Sources: []string{"solar", "return"}, Series: [][]*float64{{new(1.), new(0.), nil}, {new(1.), new(2.), nil}}, Forecast: []float64{9, 10, 11}},
		Totals:    []float64{1, 3},
	}
	a := &tessera.EnergyView{What: "solar", Report: d}
	v, sum := energyMix(a, -1)
	if sum != 4 || *v[0] != 1 || *v[1] != 3 || energyFraction(*v[0], sum) != "25%" {
		t.Fatal("forecast included in generation breakdown")
	}
	v, sum = energyMix(a, 0)
	if sum != 2 || energyFraction(*v[0], sum) != "50%" || energyFraction(*v[1], sum) != "50%" {
		t.Fatal("selected bucket still used period totals")
	}
	v, sum = energyMix(a, 1)
	if sum != 2 || energyFraction(*v[0], sum) != "0%" || energyFraction(*v[1], sum) != "100%" {
		t.Fatal("measured zero omitted")
	}
	v, sum = energyMix(a, 2)
	if sum != 0 || v[0] != nil || v[1] != nil || energyFraction(0, sum) != "" {
		t.Fatal("missing values rendered as zero")
	}
	d.Series[1] = []*float64{nil, nil, nil}
	v, sum = energyMix(a, -1)
	if sum != 0 || v[1] != nil || v[0] == nil {
		t.Fatal("partial breakdown treated as complete")
	}
	d.Series[1][0] = new(0.)
	if _, sum := energyMix(a, -1); sum != 0 {
		t.Fatal("mismatched sample windows")
	}
	d.Series[1][1] = new(0.)
	d.Totals = []float64{0, 0}
	if _, sum := energyMix(a, -1); sum != 0 {
		t.Fatal("zero source denominator")
	}
	d.Totals = []float64{1, 3}
	d.Total = new(0.)
	if _, sum := energyMix(a, -1); sum != 0 {
		t.Fatal("zero headline denominator")
	}
	d.Total = new(4.)
	d.Sources = []string{"grid", "grid"}
	a.What = "usage"
	if _, sum := energyMix(a, -1); sum != 0 {
		t.Fatal("duplicate sources counted")
	}
	if energyFraction(.001, 1) != "<1%" || energyFraction(.999, 1) != ">99%" || energyAmount(.001) != "0.001 kWh" {
		t.Fatal("tiny measured amounts rounded to zero or full scale")
	}
}
