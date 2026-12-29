//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

var placeSizes = []image.Point{{1280, 800}, {240, 240}, {240, 320}, {320, 240}, {240, 640}, {640, 240}, {800, 480}, {960, 480}, {1024, 600}, {1920, 1080}, {600, 1024}, {1024, 1024}, {2560, 720}}

func TestTesseraPlacesGeometry(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "settings"))
	const rev = "studio"
	p := tessera.PageView{
		Sections: []tessera.Section{
			{Col: 0, Row: 0, Cols: 1, Rows: 3, Place: "widgets"},
			{Col: 1, Row: 1, Cols: 3, Rows: 2, Title: "Work", Summary: "12 W"},
			{Col: 1, Row: 0, Cols: 3, Rows: 1, Place: "console", Light: true},
		},
		Tiles: []tessera.Placed{
			{I: 1, Entity: "climate.room", Name: "Room", Value: "20°C", Taps: true, Detail: true, Col: 2, Row: 0, Cols: 2, Rows: 1},
			{I: 0, Entity: "light.room", Name: "Desk", Value: "60%", Taps: true, Toggle: true, Col: 1, Row: 0, Cols: 1, Rows: 1},
			{I: 2, Entity: "screen.clock", Name: "Time", Face: &tessera.Face{Kind: "screen.clock"}, Detail: true, Taps: true, Col: 0, Row: 0, Cols: 1, Rows: 1},
			{I: 3, Entity: "weather.outside", Name: "Outdoor", State: "sunny", Value: "72° · Sunny", Taps: true, Detail: true, Col: 0, Row: 1, Cols: 1, Rows: 1},
			{I: 4, Entity: "switch.manual", Name: "Manual", State: "off", Taps: true, Toggle: true, Col: 0, Row: 2, Cols: 1, Rows: 1},
		},
	}
	for _, size := range placeSizes {
		dst := image.NewRGBA(image.Rectangle{Max: size})
		r := newRenderer(dst)
		g := r.tessGrid(4, 3, 0)
		slots, empty := r.tessPlaces(g, p, r.tessPalette())
		if len(slots) != 5 || len(empty) != 2 || slots[1].box.Max.X != slots[0].box.Min.X || abs(slots[1].box.Dx()-slots[0].box.Dx()) > 1 || slots[4].box != g.box(0, 2, 1, 1) {
			t.Fatalf("%v seats %+v", size, slots)
		}
		v := tessera.View{Rev: rev, Pages: []tessera.PageView{p}, Columns: 4, Rows: 3}
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
		zones, _ := r.dash()
		for _, z := range zones {
			if !z.r.In(dst.Bounds()) || z.adjust != nil || z.ctl != "" && z.ctl != tessMore || z.entity == "switch.manual" {
				t.Errorf("unexpected gesture %v %+v", size, z)
			}
		}
		// A point in the reserved but empty console must not start Assist.
		v.Pages[0].Tiles = nil
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
		d := Display{r: r}
		x, y := g.box(1, 0, 3, 1).Min.X+3, g.top+5
		if z := d.tileAt(x, y); z == nil || z.ctl != "" || z.tess != 0 {
			t.Errorf("%v empty console", size)
		}
	}
}
