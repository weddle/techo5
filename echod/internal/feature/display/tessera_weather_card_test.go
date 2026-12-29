//go:build !dot && !spot

package display

import (
	"fmt"
	"image"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraWeatherCard(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	got := tessCalls(t)
	const conditions = `{"temperature":-5.2,"temperature_unit":"°C","apparent_temperature":-10,"humidity":91,"wind_speed":5,"wind_speed_unit":"km/h"}`
	const daily = `"days":[{"d":"Mon","h":-2.3,"l":-7.1,"c":"snowy","p":42},{"d":"Tue","h":0,"c":"sunny"}]`
	const hours = `"hours":[{"t":"01:00","h":1},{"t":"02:00","h":2},{"t":"03:00","h":3},{"t":"04:00","h":4},{"t":"05:00","h":5}]`
	var week []string
	for i := range 48 {
		week = append(week, fmt.Sprintf(`{"o":%d,"h":%d,"r":0}`, 14+i, 46+5*i%11))
	}
	for _, tc := range []struct {
		x                    string
		switchable, extended bool
	}{
		{"{" + daily + "," + hours + "}", true, false},
		{"{" + daily + `,"hours":[` + strings.Join(week, ",") + `]}`, true, true},
		{"{" + daily + "}", false, false},
		{"{" + hours + "}", false, false},
		{"{}", false, false},
	} {
		for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}, {800, 1280}} {
			l := tessOneControl("weather.demo", "snowy", conditions, `{"display":"hourly","size":"wide"}`, tc.x)
			tessera.Preview(l, 4, 3)
			d := &Display{r: newRenderer(image.NewRGBA(image.Rectangle{Max: sz})), poke: make(chan struct{}, 1)}
			d.tessTapZone(&dashTile{entity: "weather.demo", tess: 1, tessRev: l.Rev})
			draw := func() map[string]image.Point {
				t.Helper()
				v, _ := tessera.Current()
				if v.Panel == nil {
					t.Fatalf("no panel for %v", sz)
				}
				d.r.tesseraPage(v, true, 0, dashAdjusting{}, time.Time{})
				zones, _ := d.r.dash()
				keys := map[string]image.Point{}
				for j, z := range zones {
					if !z.tessPanel || z.tessRev != l.Rev || !z.r.In(d.r.dst.Bounds()) || min(z.r.Dx(), z.r.Dy()) < 24 {
						t.Errorf("%v invalid %s key: %v", sz, z.ctl, z.r)
					}
					for _, other := range zones[:j] {
						if other.r.Overlaps(z.r) {
							t.Errorf("%v %s overlaps %s", sz, z.ctl, other.ctl)
						}
					}
					keys[z.ctl] = z.r.Min.Add(z.r.Max).Div(2)
				}
				return keys
			}
			keys := draw()
			tap := func(id string) {
				t.Helper()
				pt, ok := keys[id]
				if !ok {
					t.Fatalf("%v missing key %q", sz, id)
				}
				d.tessTap(pt.X, pt.Y)
			}
			if _, days := keys["panel-weather-days"]; days != tc.switchable {
				t.Error("incorrect daily switch")
			}
			if _, hours := keys["panel-weather-hours"]; hours != tc.switchable {
				t.Error("incorrect hourly switch")
			}
			if tc.switchable {
				if v, _ := tessera.Current(); v.Panel.Mode != "hours" {
					t.Error("did not open on hourly")
				}
				// All five short labels fit down the portrait display. The
				// extended sequence must still paginate at both extremes.
				_, next := keys["panel-next"]
				if next != (tc.extended || sz == image.Pt(240, 240)) {
					t.Fatalf("%v extended=%t unexpected next button %t", sz, tc.extended, next)
				}
				if next {
					tap("panel-next")
					keys = draw()
					if _, ok := keys["panel-prev"]; !ok {
						t.Error("missing earlier hours")
					}
				}
				tap("panel-weather-days")
				if v, _ := tessera.Current(); v.Panel.Mode != "days" || v.Panel.Page != 0 {
					t.Error("mode switch retained stale page")
				}
				keys = draw()
			}
			tap("panel-close")
			if tessera.PanelOpen() {
				t.Fatal("back did not dismiss weather")
			}
		}
	}
	if len(got()) != 0 {
		t.Fatal("weather panel sent actions")
	}
}
