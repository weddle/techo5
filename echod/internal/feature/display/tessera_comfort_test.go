//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraComfortClimate(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	const id = "climate.room"
	l := tessOneControl(id, "heat_cool", `{"target_temp_low":18.5,"target_temp_high":24.5,"current_temperature":22,"current_humidity":48,"min_temp":10,"max_temp":32,"target_temp_step":0.5,"supported_features":958,"hvac_modes":["off","heat","heat_cool","cool","auto","fan_only","dry"],"fan_modes":["auto","low","high"],"fan_mode":"low","swing_modes":["off","on"],"swing_mode":"on"}`, `{}`, "")
	tessera.Preview(l, 4, 3)
	if !tessera.OpenPanel(0, id, l.Rev) {
		t.Fatal("missing climate panel")
	}
	checkComfortSizes(t, []string{"panel-close", "comfort:off", "panel-low", "panel-high", "range:low:down", "range:low:up", "mode:dry", "mode:heat", "fan:high", "swing:on"})
	got := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	tap := func(id string) {
		t.Helper()
		v, _ := tessera.Current()
		r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
		zones, _ := r.dash()
		for _, z := range zones {
			if z.ctl == id {
				pt := z.r.Min.Add(z.r.Max).Div(2)
				d.tessTap(pt.X, pt.Y)
				return
			}
		}
		t.Fatalf("missing control %s", id)
	}
	tap("panel-high")
	tap("range:high:down")
	tap("panel-low")
	tap("range:low:up")
	tap("swing:off")
	tap("panel-close")
	if c := got(); len(c) != 3 || c[1].Templates["target_temp_low"] != "{{ 19 }}" || c[1].Templates["target_temp_high"] != "{{ 24 }}" || c[2].Data["swing_mode"] != "off" || tessera.PanelOpen() {
		t.Fatalf("comfort commands %v", c)
	}
}

func checkComfortSizes(t *testing.T, want []string) {
	t.Helper()
	for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {1280, 800}, {800, 480}, {960, 480}, {1024, 600}, {1920, 1080}, {600, 1024}, {768, 1280}, {800, 1280}} {
		bounds := image.Rectangle{Max: sz}
		r := newRenderer(image.NewRGBA(bounds))
		seen := map[string]bool{}
		v, _ := tessera.Current()
		for page := 0; page < 30; page++ {
			v.Panel.Page = page
			r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
			zones, _ := r.dash()
			more := false
			for j, z := range zones {
				if !z.tessPanel || min(z.r.Dx(), z.r.Dy()) < 24 || !z.r.In(bounds) {
					t.Errorf("%v %s invalid size %v", sz, z.ctl, z.r)
				}
				for _, other := range zones[:j] {
					if z.r.Overlaps(other.r) {
						t.Errorf("%v %s overlaps %s", sz, z.ctl, other.ctl)
					}
				}
				seen[z.ctl] = true
				more = more || z.ctl == "panel-next"
			}
			if !more {
				break
			}
		}
		for _, id := range want {
			if !seen[id] {
				t.Errorf("%v missing %s", sz, id)
			}
		}
	}
}
