//go:build !dot && !spot

package display

import (
	"image"
	"math"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/mdi"
)

// The center key and the dial have separate paint and separate hit
// areas. The caption and surrounding space consume touches without
// opening a card or making a request. A lock uses only its status card.
func (r *paint) tessConsole(b image.Rectangle, t tessera.Placed, rev string, p dashPal, adj dashAdjusting) []dashTile {
	c := t.Instrument
	domain := tesseraDomain(t.Entity)
	lock := t.LockInfo() && t.PressGrant == 0 && t.Button == nil
	if domain == "lock" {
		// The key views the lock's status. Never offer an inline action.
		c = nil
		if lock {
			c = &tessera.Instrument{Button: "details", Icon: "eye-outline"}
		}
	}
	var zones []dashTile
	read := func(box image.Rectangle) {
		if t.Passive || t.Gone || t.PressGrant != 0 || min(box.Dx(), box.Dy()) < 24 {
			return
		}
		switch domain {
		case "light", "media_player", "climate", "cover", "vacuum":
			if t.Detail || domain == "light" && t.Toggle {
				zones = append(zones, dashTile{tess: t.I + 1, entity: t.Entity, tessRev: rev, r: box, ctl: tessMore})
			}
		}
	}
	caption := min(48, max(21, b.Dy()/5))
	size := min(b.Dx(), b.Dy()-caption)
	if c == nil || c.Scope == 0 && !lock || t.Gone || t.Passive || size < 92 {
		// A narrow panel should still say "65%" in full instead of
		// squeezing the whole subtitle ("On · 65%") into a single cell.
		if size < 92 && c != nil && c.Level != nil {
			t.Value = tessLevelLabel(t, dashboard.Adjust{Kind: c.Level.Kind}, c.Level.Value)
		}
		r.tessPlaceReading(b, t, p)
		if b.Dy() >= 46 && t.Value != "" && t.Value != t.Name {
			read(tessBand(b, 0, 60))
		}
		return zones
	}
	cx, cy := (b.Min.X+b.Max.X)/2, (b.Min.Y+b.Max.Y-caption)/2
	square := func(y, rad int) image.Rectangle {
		return image.Rect(cx-rad, y-rad, cx+rad, y+rad)
	}
	box := square(cy, size/2)
	label := image.Rect(b.Min.X, box.Max.Y, b.Max.X, box.Max.Y+caption)
	z := dashTile{tess: t.I + 1, entity: t.Entity, tessGrant: c.Scope, tessRev: rev}
	ink := tessSignal(t, p, p.bg)
	if color, ok := tessLightColor(t); ok {
		ink = tessLegible(color, p.bg, p)
	}
	key := square(cy-size/9, min(64, size*29/100))
	if l := c.Level; l != nil && l.Max > l.Min {
		a := &dashboard.Adjust{Entity: t.Entity, Kind: l.Kind, Value: l.Value, Min: l.Min, Max: l.Max, Step: l.Step}
		v := l.Value
		if adj.entity == a.Entity && adj.kind == a.Kind {
			v = adj.value
		}
		f := clamp01((v - l.Min) / (l.Max - l.Min))
		d := dialFor(box)
		start := -math.Pi/2 - consoleAngle
		r.aaRing(d.x, d.y, d.radius, d.stroke, start, start+2*consoleAngle, lerp(p.bg, p.sub, .28))
		if f > 0 {
			r.aaRing(d.x, d.y, d.radius, d.stroke, start, start+2*consoleAngle*f, ink)
		}
		x, y := d.point(f)
		r.aaDisc(x, y, d.stroke*.49, ink)
		r.aaDisc(x, y, d.stroke*.26, inkOn(ink))
		ring := z
		ring.ctl, ring.r, ring.tessTrack, ring.adjust = consoleArc, box, box, a
		zones = append(zones, ring)
		readout := box.Inset(size / 5)
		if c.Button != "" {
			key = square(cy+size*15/100, max(16, min(54, size*14/100)))
			readout.Max.Y = key.Min.Y
		} else if l.Kind == "temperature" && t.Comfort != nil && t.Comfort.Current != nil {
			now := tessBand(readout, 65, 100)
			measured := tessLevelLabel(t, *a, *t.Comfort.Current)
			if size >= 120 {
				measured = climateWord("now") + " " + measured
			}
			r.tessLine(now, measured, size/7, false, p.sub)
			readout.Max.Y = now.Min.Y
		}
		r.tessLine(readout, tessLevelLabel(t, *a, v), r.dialFont(readout, t, a, size/4), true, p.text)
		read(readout)
	} else {
		status := image.Rect(b.Min.X, key.Max.Y, b.Max.X, box.Max.Y)
		r.tessLine(status, t.Value, size/6, true, p.text)
	}
	r.tessLine(label, t.Name, min(38, caption*3/4), true, p.text)
	if _, ok := mdi.Rune(c.Icon); ok && c.Button != "" && r.iconFace(18) != nil {
		contrast := inkOn(ink)
		pressed := r.press.on && consoleKeyHit(key, r.press.at)
		fill := r.pressTinted(pressed, ink, contrast)
		r.aaDisc(float64(cx), float64(key.Min.Y+key.Max.Y)/2, float64(key.Dx())/2, fill)
		mark := key
		if c.Level == nil {
			action := ""
			switch c.Button {
			case "details":
				action = tr("web_tabs_status")
			case "start":
				action = tr("ui_start")
			case "stop":
				action = tr("stop")
			case "pause":
				action = vacuumWord("pause")
			}
			word := tessBand(key, 51, 84)
			word.Min.X, word.Max.X = key.Min.X+key.Dx()/9, key.Max.X-key.Dx()/9
			if face := r.textFacePx(true, 12); action != "" && face != nil && r.width(face, action) <= word.Dx() {
				mark = tessBand(key, 10, 51)
				r.tessLine(word, action, key.Dx()/5, true, contrast)
			}
		}
		r.tessKeyIcon(c.Icon, mark, key.Dx()*2/3, contrast)
		z.r, z.tessTrack, z.ctl = key, key, consoleKey+c.Button
		zones = append(zones, z)
	}
	return zones
}

// Leave enough room for three-digit percentages or fractional
// temperatures so dragging past 99% does not resize the readout.
func (r *paint) dialFont(b image.Rectangle, t tessera.Placed, a *dashboard.Adjust, limit int) int {
	sample := tessLevelLabel(t, *a, a.Max)
	if a.Kind == "temperature" {
		for _, v := range []float64{a.Min, a.Min + a.Step, a.Max - a.Step} {
			if s := tessLevelLabel(t, *a, v); len(s) > len(sample) {
				sample = s
			}
		}
	}
	for _, n := range [...]int{104, 88, 72, 60, 52, 46, 40, 36, 32, 28, 24, 22, 20, 18, 16, 14} {
		if n <= limit {
			if f := r.textFacePx(true, n); f != nil && r.width(f, sample) <= b.Dx() {
				return n
			}
		}
	}
	return 12
}

// A continuous sweep must stay on the track. Crossing the center,
// exiting the ring or jumping the open end cancels the whole gesture.
func dialStep(dr drawnDrag, at image.Point) (float64, bool) {
	if !dr.down || dr.held || dr.tile == nil || dr.tile.adjust == nil {
		return 0, false
	}
	d := dialFor(dr.tile.tessTrack)
	start, started := d.fraction(dr.at)
	if dr.sliding {
		start = dr.value
	}
	v, ok := d.fraction(at)
	return v, started && ok && math.Abs(v-start) <= .2
}

func dialValue(a *dashboard.Adjust, f float64) float64 {
	return min(a.Max, a.Snap(a.Min+f*(a.Max-a.Min)))
}

func (d *Display) tessDialMove(dr *drawnDrag, at image.Point) {
	f, ok := dialStep(*dr, at)
	if !ok {
		dr.down, dr.sliding, dr.moved = false, false, true
		d.dashAdjust = dashAdjusting{}
		return
	}
	if !dr.sliding {
		c := dialFor(dr.tile.tessTrack)
		start, _ := c.fraction(dr.at)
		if math.Abs(f-start)*2*consoleAngle*c.radius < max(9, c.stroke*.65) {
			return
		}
		d.press = pressState{}
	}
	dr.sliding, dr.moved, dr.value = true, true, f
	a := dr.tile.adjust
	d.dashAdjust = dashAdjusting{entity: a.Entity, kind: a.Kind, value: dialValue(a, f)}
}

func (d *Display) tessDialRelease(dr drawnDrag, at image.Point) {
	f, ok := dialStep(dr, at)
	t := dr.tile
	if !ok || !dr.sliding || !t.tessCurrent() || !t.sameTessZone(d.tileAt(dr.at.X, dr.at.Y)) || !t.sameTessZone(d.tileAt(at.X, at.Y)) {
		return
	}
	a := t.adjust
	tessera.ConsoleControl(t.tess-1, t.entity, t.tessRev, t.tessGrant, a.Kind, dialValue(a, f))
}
