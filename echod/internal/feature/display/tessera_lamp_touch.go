//go:build !dot && !spot

package display

import (
	"math"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

const (
	lampPartBrightness = 200 + iota
	lampPartSaturation
	lampPartKey
)

// Each opening owns a new color sheet. Hit zones only belong to that
// opening, even for two tiles of the same bulb, or after a page change.
type lampSession struct {
	owner  *dashboard.LightColor
	ref    tessera.LampRef
	moving int
	value  int
}

type lampView struct {
	lampSession
	tile tessera.Placed
}

func (d *Display) openTessLamp(t *dashTile) {
	ref := tessera.LampRef{Index: t.tess - 1, Entity: t.entity, Rev: t.tessRev}
	p, ok := ref.Read()
	if !ok {
		return
	}
	l := p.Lamp
	c := &dashboard.LightColor{Entity: p.Entity, Name: p.Name, Kelvin: l.White, MinK: float64(l.MinK), MaxK: float64(l.MaxK), NowK: float64(l.NowK), Colors: l.Color}
	if p.HS != nil {
		c.NowHue, c.HasHue = p.HS[0], true
	}
	d.mu.Lock()
	d.dashColor = c
	d.tessLamp = lampSession{owner: c, ref: ref}
	d.mu.Unlock()
	d.wake()
}

func (d *Display) lampFrame(s *scene) {
	d.mu.Lock()
	session := d.tessLamp
	d.mu.Unlock()
	if session.owner != s.dashColor {
		return
	}
	p, ok := session.ref.Read()
	if !ok {
		d.mu.Lock()
		if d.dashColor == session.owner {
			d.dashColor = nil
			d.tessLamp = lampSession{}
		}
		d.mu.Unlock()
		s.dashColor = nil
		return
	}
	s.lamp = &lampView{lampSession: session, tile: p}
}

// A power key can change from On to Off between a press and its release.
// Do not turn a canceled press, a gap, or a stale preset into a different
// command. A slider keeps the range it showed at touch-down.
func (d *Display) keepLampKey(x, y int) {
	if d.r == nil {
		return
	}
	z, _ := d.r.colorAt(x, y)
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.dashColor != nil && d.dashColor == d.tessLamp.owner {
		if z.lamp == nil {
			z.lamp = d.dashColor
		}
		d.dashDrag.lampDown = z
	}
}

func (d *Display) cancelLampKey(x, y int) bool {
	d.mu.Lock()
	dr, c := d.dashDrag, d.dashColor
	d.mu.Unlock()
	a := dr.lampDown
	if a.lamp == nil {
		return false
	}
	cancel := c != a.lamp
	if !cancel && dr.slider == nil {
		b, _ := d.r.colorAt(x, y)
		cancel = a.kind != b.kind || a.key != b.key || a.r != b.r || (b.lamp != nil && b.lamp != a.lamp)
	}
	if cancel {
		d.mu.Lock()
		d.dashDrag = drawnDrag{}
		d.mu.Unlock()
	}
	return cancel
}

func (z colorZone) slider() sheetSlider {
	return sheetSlider{kind: z.kind, r: z.r, lo: z.lo, hi: z.hi, lamp: z.lamp, vertical: z.vertical}
}

func (d *Display) lampTap(owner *dashboard.LightColor, z colorZone, x, y int, in bool) bool {
	d.mu.Lock()
	if d.tessLamp.owner != owner || d.dashColor != owner {
		d.mu.Unlock()
		return z.lamp != nil
	}
	ref := d.tessLamp.ref
	if !in || z.kind == colorPartDone && z.lamp == owner {
		d.dashColor = nil
		d.tessLamp = lampSession{}
		d.mu.Unlock()
		d.wake()
		return true
	}
	d.mu.Unlock()
	if z.lamp != owner {
		return true
	}
	switch z.kind {
	case lampPartKey:
		ref.Adjust(z.key, 0)
		d.wake()
	case colorPartWhite, colorPartHue, lampPartSaturation, lampPartBrightness:
		s := z.slider()
		d.slideLamp(s, s.axis(x, y), true)
	}
	return true
}

// Preview locally during a drag. Exactly one action is sent on release.
func (d *Display) slideLamp(s sheetSlider, x int, final bool) {
	v := s.at(x)
	var kind string
	switch s.kind {
	case colorPartWhite:
		kind = "white"
		v = min(max(math.Round(v/kelvinSnap)*kelvinSnap, s.lo), s.hi)
		if x <= s.r.Min.X {
			v = s.lo
		} else if x >= s.r.Max.X-1 {
			v = s.hi
		}
	case colorPartHue:
		kind = "hue"
		v = hueAt(v / 360)
	case lampPartSaturation:
		kind = "saturation"
	case lampPartBrightness:
		kind = "brightness"
	default:
		return
	}
	value := int(math.Round(v))
	d.mu.Lock()
	if d.dashColor != s.lamp || d.tessLamp.owner != s.lamp {
		d.mu.Unlock()
		return
	}
	ref := d.tessLamp.ref
	d.tessLamp.moving, d.tessLamp.value = s.kind, value
	if final {
		d.tessLamp.moving = 0
	}
	d.mu.Unlock()
	if final {
		ref.Adjust(kind, value)
	}
	d.wake()
}
