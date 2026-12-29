//go:build !dot && !spot

package display

import (
	"image"
	"path/filepath"
	"testing"
)

func lampZone(t *testing.T, d *Display, kind int) colorZone {
	t.Helper()
	for _, z := range d.r.colorZones {
		if z.kind == kind {
			return z
		}
	}
	t.Fatalf("missing lamp zone %d", kind)
	return colorZone{}
}

func TestTesseraLampLabelsAreReadOnly(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "settings"))
	d, _ := lampRig(t, 1280, 800)
	got := tessCalls(t)
	lampRender(t, d)
	back := lampZone(t, d, colorPartDone)
	pad := back.r.Min.Y - d.r.colorCard.Min.Y
	gap := pad / 2
	height := (d.r.colorCard.Max.Y - pad - back.r.Max.Y) / 4
	for i, kind := range []int{colorPartHue, lampPartSaturation, colorPartWhite, lampPartBrightness} {
		z := lampZone(t, d, kind)
		labelY := back.r.Max.Y + gap + i*height + height/4
		for _, x := range []int{z.r.Min.X + 18, z.r.Min.X + 95, z.r.Max.X - 50} {
			if hit, _ := d.r.colorAt(x, labelY); hit.kind != colorPartNone {
				t.Fatalf("label or reading starts slider %d at %d,%d", kind, x, labelY)
			}
			d.tessTap(x, labelY)
			d.tessHold(x, labelY)
			d.tessMove(x, z.r.Min.Y+2)
			d.tessRelease(x, z.r.Min.Y+2)
		}
	}
	if len(got()) != 0 {
		t.Fatal("caption changed a lamp")
	}
}

func TestTesseraLampSliderCancellation(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "settings"))
	d, _ := lampRig(t, 800, 480)
	got := tessCalls(t)
	v := lampRender(t, d)
	hue := lampZone(t, d, colorPartHue)
	white := lampZone(t, d, colorPartWhite)
	x, y := (hue.r.Min.X+hue.r.Max.X)/2, (hue.r.Min.Y+hue.r.Max.Y)/2
	otherY := (white.r.Min.Y + white.r.Max.Y) / 2
	for _, returnToTrack := range []bool{false, true} {
		d.tessHold(x, y)
		d.tessMove(x+36, y)
		if d.tessLamp.moving != colorPartHue {
			t.Fatal("missing drag preview")
		}
		if returnToTrack {
			d.tessMove(x, otherY)
			d.tessMove(x, y)
			d.tessRelease(x, y)
		} else {
			d.tessRelease(x, otherY)
		}
		if len(got()) != 0 || d.tessLamp.moving != 0 || d.dashDrag.down || d.dashColor == nil {
			t.Fatal("crossing sliders committed or retained a preview")
		}
	}
	d.tessHold(x, otherY)
	d.tessMove(x+38, otherY)
	v.tile.Lamp.MaxK = 5100
	d.r.tessLampSheet(v)
	d.tessRelease(x, otherY)
	if len(got()) != 0 || d.tessLamp.moving != 0 {
		t.Fatal("changed lamp range accepted a stale release")
	}
}

func TestTesseraLampThumbAndTrack(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "settings"))
	d, _ := lampRig(t, 800, 480)
	v := lampRender(t, d)
	presets := v.tile.Presets
	for _, sz := range append(placeSizes, image.Pt(1920, 240), image.Pt(240, 1920)) {
		d.r = newRenderer(image.NewRGBA(image.Rectangle{Max: sz}))
		for _, withPresets := range []bool{false, true} {
			v.tile.Presets = nil
			if withPresets {
				v.tile.Presets = presets
			}
			checkLampInputs(t, d.r, v)
			for _, row := range []int{colorPartHue, lampPartSaturation, colorPartWhite, lampPartBrightness} {
				z := lampZone(t, d, row)
				if z.r.Dy() < 32 || !z.r.In(z.hit) || !z.hit.In(d.r.colorCard) || z.r.Dx() < 48 {
					t.Fatal("small or clipped slider", sz, z.r, z.hit)
				}
				for _, other := range d.r.colorZones {
					if z.kind != other.kind && z.hit.Overlaps(other.r.Union(other.hit)) {
						t.Fatal("overlapping hit areas", sz, z.kind, other.kind)
					}
				}
				center := z.r.Min.Add(z.r.Max).Div(2)
				for _, x := range []int{z.hit.Min.X, z.r.Min.X, center.X, z.r.Max.X - 1, z.hit.Max.X - 1} {
					for _, y := range []int{z.r.Min.Y, center.Y, z.r.Max.Y - 1} {
						if hit, ok := d.r.colorAt(x, y); !ok || hit.kind != z.kind {
							t.Fatal("unreachable track or end cap", sz, z.kind, x, y)
						}
					}
				}
				if sz == image.Pt(240, 240) && withPresets {
					for _, x := range []int{d.r.colorCard.Min.X + 24, d.r.colorCard.Max.X - 30} {
						if hit, _ := d.r.colorAt(x, center.Y); hit.kind != colorPartNone {
							t.Fatal("compact icon or value accepted a tap", sz, x, hit.kind)
						}
					}
				}
			}
		}
	}
}

func TestTesseraLampCompactThumbRelease(t *testing.T) {
	useConfig(t, filepath.Join(t.TempDir(), "settings"))
	d, _ := lampRig(t, 240, 240)
	got := tessCalls(t)
	lampRender(t, d)
	z := lampZone(t, d, lampPartBrightness)
	// The lamp reports 80%. Start on the thumb's rim and reach the
	// right-hand cap without hitting the value printed next to it.
	x := z.r.Min.X + (z.r.Dx()-1)*80/100
	y := z.r.Min.Y + z.r.Dy()/2
	d.tessHold(x, y-6)
	d.tessMove(z.hit.Max.X-1, y)
	if d.tessLamp.moving != lampPartBrightness || d.tessLamp.value != 100 || len(got()) != 0 {
		t.Fatal("thumb drag failed to preview the endpoint")
	}
	d.tessRelease(z.hit.Max.X-1, y)
	if calls := got(); len(calls) != 1 || calls[0].Templates["brightness_pct"] != "{{ 100 }}" {
		t.Fatal("thumb release missed the end cap", calls)
	}
}
