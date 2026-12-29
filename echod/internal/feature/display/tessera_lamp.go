//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
	"github.com/HuskerMinion/techo5/echod/internal/lib/mdi"
)

// Brightness is a separate quantity from color. Keep the hue bright enough
// to see at 1%, even when the Glow fill has all but disappeared.
func lampLevel(t tessera.Placed, adj dashAdjusting) (int, bool) {
	if t.Level != nil && adj.entity == t.Entity && adj.kind == "brightness" {
		return int(math.Round(min(100, max(0, adj.value)))), true
	}
	if !t.On {
		return 0, false
	}
	return t.Lamp.Brightness, false
}

func lampWords(t tessera.Placed, adj dashAdjusting, width int) string {
	v, moving := lampLevel(t, adj)
	if !moving && !t.On && t.Lamp.Auto && t.Level != nil && slices.Contains(t.Controls, "brightness") {
		return "" // the inactive rail already says Off
	}
	if !moving && (!t.Lamp.Auto || !t.On) {
		return t.Value
	}
	level := ""
	if v >= 0 && t.Lamp.Dim && !slices.Contains(t.Controls, "brightness") {
		level = t.Numbers.Percent(v)
	}
	if k := t.Lamp.NowK; k > 0 && (width >= 108 || level == "") {
		white := t.Numbers.Label(strconv.Itoa(k), " K")
		if level == "" {
			return white
		}
		return level + " · " + white
	}
	if level != "" {
		return level
	}
	if v >= 0 && t.Lamp.Dim && slices.Contains(t.Controls, "brightness") && t.Level != nil {
		return ""
	}
	return t.Value
}

// A narrow highlight inside the measured level gives the lamp a soft
// edge without lighting any part of the unfilled track or its corners.
func (r *paint) tessGlowFill(box image.Rectangle, edge int, p dashPal, t tessera.Placed) color.RGBA {
	fill, ok := tessLightColor(t)
	if !ok {
		fill = lerp(p.active, rgb(0xffd4aa), .28)
	}
	white := rgb(0xffffff)
	fill = lerp(fill, white, .30)
	for i := 0; i < 6 && colorContrast(fill, rgb(0x141518)) < 5; i++ {
		fill = lerp(fill, white, .12)
	}
	rad := r.cardRadius(box, p.rad)
	r.roundFillClip(box, rad, edge, fill)
	w := min(88, box.Dx()/5, edge-box.Min.X)
	x0, y0, x1, y1 := rectF(box)
	for x := edge - w; x < edge; x++ {
		f := float64(x-edge+w+1) / float64(w)
		for y := box.Min.Y; y < box.Max.Y; y++ {
			a := .46 * f * f
			if float64(min(y-box.Min.Y, box.Max.Y-1-y)) < rad {
				a *= clamp01(.5 - rrDist(float64(x)+.5, float64(y)+.5, x0, y0, x1, y1, rad))
			}
			r.blendAt(x, y, white, a)
		}
	}
	return fill
}

// Give each label one ink. If the level passes beneath it on a dark
// card, shade just that label until it fits fully on the light side.
func (r *paint) tessGlow(box image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, adj dashAdjusting) {
	value := t.Value
	level, moving := 0, false
	if t.Lamp != nil {
		level, moving = lampLevel(t, adj)
		if moving || t.Lamp.Auto && t.On && t.Lamp.Dim && level >= 0 {
			value = t.Numbers.Percent(level)
		}
	} else if t.Level != nil {
		level = int(t.Level.Value)
		if t.Entity == adj.entity && adj.kind == "brightness" {
			level, moving = int(adj.value), true
		}
	}
	if !t.On && !moving {
		level = 0
	} else if t.Lamp != nil && !t.Lamp.Dim {
		level = 100
	}
	edge := box.Min.X + (box.Dx()*min(100, max(0, level))+50)/100
	fill := r.tessGlowFill(box, edge, p, t)
	pad := min(36, max(5, min(box.Dx(), box.Dy())/14))
	b := box.Inset(pad)
	if b.Empty() {
		return
	}
	inkFor := func(area image.Rectangle, word string, px int, bold bool) color.RGBA {
		if edge <= area.Min.X || colorContrast(fill, p.text) >= 4.5 {
			return p.text
		}
		width := area.Dx()
		if face := r.textFacePx(bold, px); face != nil {
			width = min(width, r.width(face, word)+3)
		}
		if edge >= area.Min.X+width {
			return rgb(0x141518)
		}
		c := readableOnTint(card, fill, p.text, .10)
		gap := min(pad/2, max(3, px/7))
		h := min(area.Dy(), px*4/3+gap*2)
		if bold && width == area.Dx() {
			h = area.Dy() // the name can wrap across the full heading
		}
		y := area.Min.Y + (area.Dy()-h)/2
		bg := image.Rect(area.Min.X-gap, y, area.Min.X+width+gap, y+h)
		r.roundFill(bg, float64(gap), c, c)
		return p.text
	}
	head := tessBand(b, 0, 36)
	if value == "" {
		head = b
	}
	if t.Icon != "" && head.Dx() >= 82 {
		d := min(max(r.s(46), 26), head.Dy(), head.Dx()/3)
		y := head.Min.Y + (head.Dy()-d)/2
		at := image.Rect(head.Min.X, y, head.Min.X+d, y+d)
		badge := lerp(card, p.text, .10)
		r.roundFill(at, float64(d)/2, badge, badge)
		glyph := p.sub
		if t.On || moving {
			glyph = p.active
		}
		r.tessKeyIcon(t.Icon, at, d*7/10, tessLegible(glyph, badge, p))
		head.Min.X = at.Max.X + max(3, d/5)
	}
	px := max(14, min(40, r.s(18), head.Dy()*3/4))
	title := inkFor(head, t.Name, px, true)
	// Allow a long name to wrap beside the bulb, above the live level.
	if face := r.textFacePx(true, px); head.Dy() >= 48 && face != nil && r.width(face, t.Name) > head.Dx() {
		r.tessEntityWords(head, tessera.Placed{Name: t.Name, Labels: t.Labels}, px, false, title, title)
	} else {
		r.tessLabel(head, t.Name, px, true, title, false)
	}
	if value != "" {
		rest := tessBand(b, 47, 100)
		px := min(128, rest.Dy(), max(32, rest.Dx()/4))
		r.tessLabel(rest, value, px, false, inkFor(rest, value, px, false), false)
	}
}

// The narrow arc is the active color scale. Its pip tracks the white
// temperature or hue. A switched-off lamp keeps a quiet, unlit badge.
func (r *paint) tessLampBadge(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) {
	n := min(b.Dx(), b.Dy())
	if n < 12 {
		return
	}
	ink := p.sub
	if t.On {
		ink = p.active
	}
	if n < 32 {
		r.tessKeyIcon(t.Icon, b, n, ink)
		return
	}
	l := t.Lamp
	dial := l != nil && t.On && !t.Passive && (l.White && l.NowK > 0 || l.Color && t.HS != nil && t.HS[1] > 0)
	center := b.Min.Add(b.Max).Div(2)
	x, y := float64(center.X), float64(center.Y)
	radius := float64(n) / 2
	if dial {
		ring := radius * .86
		stroke := math.Max(2, radius*.085)
		at := 0.
		white := l.White && l.NowK > 0
		if white {
			at = tessFrac(float64(l.NowK), float64(l.MinK), float64(l.MaxK))
		} else {
			at = t.HS[0] / 360
		}
		point := func(f float64) (float64, float64) {
			dy, dx := math.Sincos(math.Pi * (.75 + 1.5*f))
			return x + dx*ring, y + dy*ring
		}
		px, py := point(0)
		for i := 1; i <= 48; i++ {
			f := float64(i) / 48
			nx, ny := point(f)
			c := hueRGB(360 * f)
			if white {
				c = kelvinRGB(float64(l.MinK) + float64(l.MaxK-l.MinK)*f)
			}
			r.aaLine(px, py, nx, ny, stroke, lerp(c, p.text, .16))
			px, py = nx, ny
		}
		px, py = point(at)
		r.aaDisc(px, py, stroke*1.4, card)
		r.aaDisc(px, py, stroke, p.text)
		radius *= .69
	}
	side := int(radius) * 2
	face := image.Rectangle{Min: center.Sub(image.Pt(side/2, side/2)), Max: center.Add(image.Pt(side/2, side/2))}
	top, bottom := lerp(card, ink, .22), lerp(card, ink, .07)
	if t.On {
		top, bottom = lerp(card, ink, .36), lerp(card, ink, .10)
	}
	r.roundFill(face, float64(side)/2, top, bottom)
	if colorContrast(top, ink) < 2.4 {
		ink = tessLegible(ink, top, p)
	}
	size := side * 3 / 5
	if dial {
		size = lampDialSize(t.Icon, side)
	}
	r.tessKeyIcon(t.Icon, face, size, ink)
}

// Fit the ink inside the dial, leaving a pixel for rounding. A narrow
// lamp can use most of the disk. A square glyph needs its corners clear
// of the marker. Measure at one shared size before choosing a key face.
func lampDialSize(icon string, diameter int) int {
	const em = 48
	face := iconFacePx(em)
	g, ok := mdi.Rune(icon)
	if !ok || face == nil {
		return diameter * 3 / 5
	}
	b, _, ok := face.GlyphBounds(g)
	if !ok || b.Empty() {
		return diameter * 3 / 5
	}
	// mdiIconIn centers the em horizontally and the ink vertically.
	w := 2 * max(em/2-b.Min.X.Floor(), b.Max.X.Ceil()-em/2)
	span := math.Hypot(float64(w), float64((b.Max.Y - b.Min.Y).Ceil()))
	return min(diameter, int(float64((diameter-1)*em)/span))
}

// On a roomy tile put the lamp above its keys. Preset-only layouts
// have space for the current reading between the name and the swatches.
// A brightness row carries its own reading alongside the track.
func (r *paint) tessLampHeading(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, adj dashAdjusting) {
	t.Value = lampWords(t, adj, b.Dx())
	if !slices.Contains(t.Controls, "brightness") && slices.Contains(t.Controls, "presets") && t.Lamp.Auto && t.Value != "" {
		reading := t.Value
		t.Value = ""
		r.tessEntityRow(tessBand(b, 0, 44), t, p, card)
		r.tessLine(tessBand(b, 45, 96), reading, min(84, b.Dy()/3), true, p.text)
		return
	}
	if b.Dy() < 160 || t.Icon == "" {
		r.tessFullSummary(b, t, p, card)
		return
	}
	side := min(192, b.Dy()/2, b.Dx()/2)
	gap := max(5, side/12)
	b.Min.Y += side + gap
	first := r.tessEntityWords(b, t, min(44, max(20, side/4)), true, p.text, p.sub)
	x := b.Min.X + (b.Dx()-side)/2
	r.tessEntityBadge(image.Rect(x, first-gap-side, x+side, first-gap), t, p, card)
}

// Paint the reading outside the track so that even a one-percent fill
// has room for a thumb. A dimmer with no measured level is still usable.
func (r *paint) tessBrightnessBar(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, adj dashAdjusting) image.Rectangle {
	level, moving := lampLevel(t, adj)
	known := level >= 0 && (t.On || moving)
	text := "—"
	if known {
		text = t.Numbers.Percent(level)
	} else if !t.On && t.Lamp.Auto {
		text = t.Value
	}
	track, label := b, b
	if b.Dy() >= 58 {
		label, track = tessBand(b, 0, 58), tessBand(b, 58, 100)
	} else {
		label.Min.X = b.Max.X - min(b.Dx()/2, max(44, min(92, b.Dx()/3)))
		track.Max.X = label.Min.X - 2
	}
	r.tessOptionText(label, text, min(60, label.Dy()*3/4), true, p.text)
	thumb := float64(min(23, track.Dy()/2-1, track.Dx()/5))
	if thumb < 2 {
		return image.Rectangle{}
	}
	y := float64(track.Min.Y+track.Max.Y) / 2
	left, right := float64(track.Min.X)+thumb+1, float64(track.Max.X)-thumb-1
	r.aaLine(left, y, right, y, thumb*1.5, lerp(card, p.text, .22))
	// Keep the entire row as a target, but use the actual centers of
	// the handle at 0% and 100% for its inclusive travel.
	travel := image.Rect(int(left), track.Min.Y, int(right)+1, track.Max.Y)
	if !known {
		return travel
	}
	x := left + (right-left)*float64(level)/100
	r.aaLine(left, y, x, y, thumb*1.5, p.active)
	r.aaDisc(x, y, thumb, rgb(0x181a1d))
	r.aaDisc(x, y, thumb*.86, rgb(0xffffff))
	r.aaDisc(x, y, thumb*.61, p.active)
	return travel
}
