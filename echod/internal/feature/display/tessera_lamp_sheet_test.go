//go:build !dot && !spot

package display

import (
	"encoding/json"
	"image"
	"path/filepath"
	"testing"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func lampRig(t *testing.T, w, h int) (*Display, *tessera.Layout) {
	t.Helper()
	l := sheetLayout()
	l.Tiles[0].A = json.RawMessage(`{"brightness":204,"hs_color":[210,65],"min_color_temp_kelvin":2222,"max_color_temp_kelvin":6478,"supported_color_modes":["rgb","color_temp"]}`)
	l.Tiles[0].O = json.RawMessage(`{"controls":"presets","presets":[{"b":70,"k":2700},{"b":80,"h":210,"s":65},{"b":45},{"b":100}]}`)
	tessera.Preview(l, 4, 2)
	t.Cleanup(func() { tessera.Preview(nil, 0, 0) })
	d := &Display{r: newRenderer(image.NewRGBA(image.Rect(0, 0, w, h))), poke: make(chan struct{}, 1)}
	d.tessDetail(&dashTile{entity: "light.desk", tess: 1, tessRev: l.Rev})
	if d.dashColor == nil {
		t.Fatal("no lamp controls")
	}
	return d, l
}

func lampRender(t *testing.T, d *Display) *lampView {
	t.Helper()
	s := scene{dashColor: d.dashColor, now: time.Now()}
	d.tessSheetViews(&s)
	if s.lamp == nil {
		t.Fatal("no lamp view")
	}
	d.r.tessLampSheet(s.lamp)
	return s.lamp
}

func TestTesseraLampSheetSizes(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config"))
	for _, sz := range []image.Point{{240, 240}, {240, 1920}, {1920, 240}, {800, 480}, {960, 480}, {1024, 600}, {1280, 800}, {1920, 1080}, {600, 1024}, {1920, 1920}} {
		d, l := lampRig(t, sz.X, sz.Y)
		for _, size := range []int{70, 100, 125, 150} {
			d.r.textSize = size
			lampRender(t, d)
			if !d.r.colorCard.In(d.r.dst.Rect) || len(d.r.colorZones) != 10 {
				t.Fatalf("%v: incomplete lamp sheet %v keys %d", sz, d.r.colorCard, len(d.r.colorZones))
			}
			for i, z := range d.r.colorZones {
				if !z.r.In(d.r.colorCard) || min(z.r.Dx(), z.r.Dy()) < 24 || z.lamp != d.dashColor {
					t.Errorf("%v key %d %v outside card, small or stale", sz, i, z.r)
				}
				for _, o := range d.r.colorZones[:i] {
					if z.r.Overlaps(o.r) {
						t.Errorf("%v: overlapping inputs %v %v", sz, z.r, o.r)
					}
				}
			}
		}
		l.Tiles[0].A = json.RawMessage(`{"supported_color_modes":["onoff"]}`)
		l.Tiles[0].O = json.RawMessage(`{}`)
		tessera.Preview(l, 4, 2)
		lampRender(t, d)
		if len(d.r.colorZones) != 2 {
			t.Errorf("switch received unsupported controls")
		}
	}
}

func TestTesseraLampDimmerAxisAndModeChange(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config"))
	d, l := lampRig(t, 1280, 800)
	got := tessCalls(t)
	l.Tiles[0].O = json.RawMessage(`{}`)
	l.Tiles[0].A = json.RawMessage(`{"supported_color_modes":["brightness"],"brightness":114}`)
	tessera.Preview(l, 4, 2)
	lampRender(t, d)
	z := d.r.colorZones[2]
	if !z.vertical || z.r.Dy() <= z.r.Dx() {
		t.Fatal("missing vertical dimmer")
	}
	x := z.r.Min.X + z.r.Dx()/2
	d.tessHold(x, z.r.Max.Y-3)
	d.tessMove(x, z.r.Min.Y)
	if len(got()) != 0 {
		t.Fatal("sent before release")
	}
	d.tessRelease(x, z.r.Min.Y)
	if c := got(); len(c) != 1 || c[0].Templates["brightness_pct"] != "{{ 100 }}" {
		t.Fatalf("wrong vertical release %+v", c)
	}
	d.tessTap(x, z.r.Max.Y-1)
	if c := got(); len(c) != 2 || c[1].Service != "light.turn_off" {
		t.Fatalf("wrong vertical tap %+v", c)
	}
	l.Tiles[0].A = json.RawMessage(`{"supported_color_modes":["color_temp","hs"],"color_temp_kelvin":2800}`)
	tessera.Preview(l, 4, 2)
	v := lampRender(t, d)
	before, _ := v.rows()
	for _, z := range d.r.colorZones {
		if z.kind == lampPartSaturation {
			t.Fatal("active saturation without hue")
		}
	}
	v.moving, v.value = colorPartHue, 210
	after, _ := v.rows()
	if len(before) != 4 || len(before) != len(after) {
		t.Fatal("controls moved during color edit")
	}
	for i := range before {
		if before[i].kind != after[i].kind {
			t.Fatal("controls rearranged")
		}
	}
}

func TestTesseraLampDragAndStalePress(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "config"))
	d, l := lampRig(t, 1280, 800)
	got := tessCalls(t)
	v := lampRender(t, d)
	var hue, white, power image.Rectangle
	for _, z := range d.r.colorZones {
		switch z.kind {
		case colorPartHue:
			hue = z.r
		case colorPartWhite:
			white = z.r
		case lampPartKey:
			if z.key == "off" {
				power = z.r
			}
		}
	}
	if hue.Empty() || white.Empty() || power.Empty() {
		t.Fatal("missing lamp controls")
	}
	y := hue.Min.Y + hue.Dy()/2
	x := hue.Min.X + (hue.Dx()-1)/2
	d.tessHold(hue.Min.X, y)
	d.tessMove(x, y)
	dragged := lampRender(t, d)
	_, preview := dragged.rows()
	if len(got()) != 0 || preview.HS == nil || preview.HS[0] != 180 || v.tile.HS[0] != 210 {
		t.Fatal("drag sent a request or mutated the incoming state")
	}
	d.tessRelease(x, y)
	if c := got(); len(c) != 1 || c[0].Templates["hs_color"] != "{{ [180,65] }}" {
		t.Fatalf("wrong hue on release %+v", c)
	}
	d.tessTap(white.Max.X-1, white.Min.Y+2)
	if c := got(); len(c) != 2 || c[1].Templates["color_temp_kelvin"] != "{{ 6478 }}" {
		t.Fatalf("wrong white endpoint %+v", c)
	}
	d.tessHold(power.Min.X+2, power.Min.Y+2)
	l.Tiles[0].State = "off"
	tessera.Preview(l, 4, 2)
	lampRender(t, d)
	d.tessRelease(power.Min.X+2, power.Min.Y+2)
	if len(got()) != 2 {
		t.Error("power key changed during touch")
	}
	old := d.dashColor
	l.Rev = "2222222222222222"
	tessera.Preview(l, 4, 2)
	d.slideLamp(sheetSlider{kind: colorPartWhite, r: white, lo: 2000, hi: 6500, lamp: old}, white.Min.X, true)
	s := scene{dashColor: old}
	d.tessSheetViews(&s)
	if d.dashColor != nil || s.lamp != nil || s.dashColor != nil || len(got()) != 2 {
		t.Error("stale lamp survived layout change")
	}
	d.dashColor = &dashboard.LightColor{Entity: "light.other"}
	d.slideLamp(sheetSlider{kind: colorPartWhite, r: white, lo: 2000, hi: 6500, lamp: old}, white.Min.X, true)
	if len(got()) != 2 {
		t.Error("a stale slider changed another lamp")
	}
}
