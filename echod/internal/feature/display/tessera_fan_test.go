//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func TestTesseraFanCard(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	l := tessOneControl("fan.den", "on", `{"supported_features":1,"percentage":40}`, `{"tap":"detail","inline":"none"}`, "")
	tessera.Preview(l, 4, 3)
	got := tessCalls(t)
	r := newRenderer(image.NewRGBA(image.Rect(0, 0, 1280, 800)))
	d := &Display{r: r, poke: make(chan struct{}, 1)}
	find := func(ctl string) dashTile {
		t.Helper()
		v, _ := tessera.Current()
		r.tesseraPage(v, true, 0, d.dashAdjust, time.Now())
		zones, _ := r.dash()
		for _, z := range zones {
			if z.ctl == ctl {
				return z
			}
		}
		t.Fatalf("missing fan control %q", ctl)
		return dashTile{}
	}
	body := find("")
	d.tessTapZone(&body)
	if !tessera.PanelOpen() || d.dashFan != nil || len(got()) > 0 {
		t.Fatal("detail did not open the local fan card")
	}
	track := find("slider")
	if !track.tessVertical || track.adjust == nil || track.adjust.Kind != "percentage" || track.tessTrack.Empty() {
		t.Fatal("missing standing fader")
	}
	pt := track.r.Min.Add(track.r.Max).Div(2)
	d.tessHold(pt.X, pt.Y)
	d.tessMove(pt.X+70, pt.Y)
	d.tessRelease(pt.X+70, pt.Y)
	if len(got()) != 0 || !tessera.PanelOpen() {
		t.Fatal("horizontal drag sent a speed or changed pages")
	}
	d.tessHold(pt.X, pt.Y)
	d.tessMove(pt.X, track.tessTrack.Min.Y)
	if d.dashAdjust.value != 100 || len(got()) > 0 {
		t.Fatal("drag must preview without calling HA")
	}
	d.tessRelease(pt.X, track.tessTrack.Min.Y)
	if c := got(); len(c) != 1 || c[0].Service != "fan.set_percentage" || c[0].Templates["percentage"] != "{{ 100 }}" {
		t.Fatalf("speed dispatch %v", c)
	}
	off := find("fan:off")
	d.tessTapZone(&off)
	d.tessTapZone(&off)
	on := find("fan:on")
	d.tessTapZone(&on)
	if c := got(); len(c) != 3 || c[1].Service != "fan.turn_off" || c[2].Service != "fan.turn_on" {
		t.Fatalf("stale power target changed state %v", c)
	}
	quit := find("panel-close")
	d.tessTapZone(&quit)
	d.tessTapZone(&off)
	if tessera.PanelOpen() || len(got()) != 3 {
		t.Fatal("stale key dispatched after closing card")
	}
}

func TestTesseraFanCardSizes(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "state.json"))
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	const entity = "fan.den"
	l := tessOneControl(entity, "on", `{"supported_features":63,"percentage":8,"oscillating":false,"direction":"forward","preset_mode":"Quiet","preset_modes":["Quiet","Gentle","Strong","Night","Day","Away","Sleep","Normal","Turbo","Air"]}`, `{"tap":"detail"}`, "")
	tessera.Preview(l, 4, 3)
	if !tessera.OpenPanel(0, entity, l.Rev) {
		t.Fatal("no fan card")
	}
	for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {1280, 800}, {800, 480}, {960, 480}, {1024, 600}, {1920, 1080}, {600, 1024}, {768, 1280}, {800, 1280}} {
		bounds := image.Rectangle{Max: sz}
		r := newRenderer(image.NewRGBA(bounds))
		seen := map[string]bool{}
		v, _ := tessera.Current()
		for page := 0; page < 20; page++ {
			v.Panel.Page = page
			r.tesseraPage(v, true, 0, dashAdjusting{}, time.Now())
			zones, _ := r.dash()
			more := false
			for i, z := range zones {
				seen[z.ctl] = true
				more = more || z.ctl == "panel-next"
				if !z.tessPanel || !z.r.In(bounds) || min(z.r.Dx(), z.r.Dy()) < 24 {
					t.Errorf("bad fan target for %v %s %v", sz, z.ctl, z.r)
				}
				for _, earlier := range zones[:i] {
					if earlier.r.Overlaps(z.r) {
						t.Errorf("overlapping %s and %s on %v", earlier.ctl, z.ctl, sz)
					}
				}
			}
			if !more {
				break
			}
		}
		for _, id := range []string{"slider", "fan:off", "panel-close", "fan:oscillate:on", "fan:direction:forward", "fan:direction:reverse", "fan:preset:Quiet", "fan:preset:Air"} {
			if !seen[id] {
				t.Errorf("missing %s on %v", id, sz)
			}
		}
	}
}
