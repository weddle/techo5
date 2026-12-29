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
	lampPartMembers
	lampPartPage
	lampPartMember
	lampPartMemberPower
)

// Each opening owns a new color sheet. Hit zones only belong to that
// opening, even for two tiles of the same bulb, or after a page change.
type lampSession struct {
	owner *dashboard.LightColor
	ref   tessera.LampRef
	// Every subpage holds the original parent and the first row's
	// opaque roster token. A replacement list cannot inherit a touch.
	parent, first tessera.LampRef
	listing       bool
	page          int
	moving        int
	value         int
}

type lampView struct {
	lampSession
	tile       tessera.Placed
	members    []tessera.LampMember
	parentName string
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
	d.tessLamp = lampSession{owner: c, ref: ref, parent: ref}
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
	v := &lampView{lampSession: session, tile: p}
	if ok && session.ref == session.parent {
		v.members = session.parent.Members()
		if session.listing {
			ok = session.sameList(v.members)
		}
	} else if ok {
		parent, exists := session.parent.Read()
		v.parentName, ok = parent.Name, exists
	}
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
	s.lamp = v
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
		cancel = a.kind != b.kind || a.key != b.key || a.r != b.r || (b.lamp != nil && b.lamp != a.lamp) ||
			a.kind >= lampPartPage && a.value != b.value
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
	session := d.tessLamp
	ref := session.ref
	if !in || z.kind == colorPartDone && z.lamp == owner && !session.listing && ref == session.parent {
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
	if session.listing || z.kind == lampPartMembers || z.kind == colorPartDone {
		d.lampNavigate(session, z)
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

func (s lampSession) sameList(rows []tessera.LampMember) bool {
	return len(rows) > 0 && rows[0].Ref == s.first
}

// A list row opens one member with its own controls. Its separate
// power button acts on that member only, with the state the key showed.
func (d *Display) lampNavigate(s lampSession, z colorZone) {
	rows := s.parent.Members()
	if len(rows) == 0 || (s.listing || s.ref != s.parent) && !s.sameList(rows) {
		return
	}
	switch z.kind {
	case colorPartDone:
		if s.listing {
			s.listing, s.page, s.first = false, 0, tessera.LampRef{}
		} else {
			s.listing, s.ref = true, s.parent
		}
	case lampPartMembers:
		if s.ref != s.parent || s.listing {
			return
		}
		s.listing, s.first = true, rows[0].Ref
	case lampPartPage:
		if !s.listing || z.value < 0 || int(z.value) >= len(rows) {
			return
		}
		s.page = int(z.value)
	case lampPartMember, lampPartMemberPower:
		i := int(z.value)
		if !s.listing || i < 0 || i >= len(rows) || rows[i].Tile.Gone || rows[i].Ref == s.parent {
			return
		}
		if z.kind == lampPartMemberPower {
			if z.key == "on" || z.key == "off" {
				rows[i].Ref.Adjust(z.key, 0)
				d.wake()
			}
			return
		}
		s.listing, s.ref = false, rows[i].Ref
	default:
		return
	}
	d.mu.Lock()
	if d.dashColor == s.owner && d.tessLamp.owner == s.owner {
		// New owner for every transition, even between pages of
		// the same list. Never give a native sheet a member target.
		s.owner = &dashboard.LightColor{}
		s.moving, s.value = 0, 0
		d.dashColor, d.tessLamp = s.owner, s
	}
	d.mu.Unlock()
	d.wake()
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
