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
		{"wide", 1280, 800, true}, {"smallest", 800, 480, true}, {"square", 240, 240, false}, {"portrait", 240, 1920, false}, {"short", 1920, 240, false}, {"waiting", 1280, 800, false}, {"empty", 1280, 800, false}, {"revoked", 1280, 800, false},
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
