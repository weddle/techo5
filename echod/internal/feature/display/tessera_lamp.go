//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"slices"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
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
	if t.Lamp.Dim && slices.Contains(t.Controls, "brightness") && t.Level != nil {
		return ""
	}
	return t.Value
}

// A Glow tile already has a level control filling the card. Its label
// and percentage move together with the same value the drag will commit.
// Two clipped draws keep both halves legible when the edge crosses a glyph.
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
	} else if level < 0 || t.Lamp != nil && !t.Lamp.Dim {
		level = 100
	}
	edge := box.Min.X + (box.Dx()*min(100, max(0, level))+50)/100
	fill, ok := tessLightColor(t)
	if !ok {
		fill = p.active
	}
	fill = lerp(fill, rgb(0xffffff), .18)
	dark := rgb(0x161719)
	for i := 0; i < 6 && colorContrast(fill, dark) < 6; i++ {
		fill = lerp(fill, rgb(0xffffff), .16)
	}
	rad := r.cardRadius(box, p.rad)
	r.roundFillClip(box, rad, edge, fill)
	pad := min(36, max(5, min(box.Dx(), box.Dy())/14))
	b := box.Inset(pad)
	if b.Empty() {
		return
	}
	head := tessBand(b, 0, 36)
	rest := tessBand(b, 38, 100)
	if value == "" {
		head = b
	}
	full := r.dst
	paintWords := func(clip image.Rectangle, ink, badge color.RGBA) {
		if clip.Empty() {
			return
		}
		r.dst = full.SubImage(clip).(*image.RGBA)
		name := head
		if t.Icon != "" && head.Dx() >= 82 {
			d := min(r.s(46), head.Dy(), head.Dx()/3)
			y := head.Min.Y + (head.Dy()-d)/2
			at := image.Rect(head.Min.X, y, head.Min.X+d, y+d)
			r.roundFill(at, float64(d)/2, badge, badge)
			r.tessKeyIcon(t.Icon, at, d*7/10, ink)
			name.Min.X = at.Max.X + max(3, d/5)
		}
		px := max(14, min(40, r.s(18), name.Dy()*3/4))
		// A tall lamp has room for two words beside the bulb. Use the
		// ordinary name layout without taking space from the live level.
		wrap := false
		if t.Lamp != nil && box.Dy() > box.Dx()*3/2 && name.Dy() >= 48 {
			face := r.textFacePx(true, px)
			wrap = face != nil && r.width(face, t.Name) > name.Dx()
		}
		if wrap {
			r.tessEntityWords(name, tessera.Placed{Name: t.Name, Labels: t.Labels}, px, false, ink, ink)
		} else {
			r.tessLabel(name, t.Name, px, true, ink, false)
		}
		if value != "" {
			r.tessLabel(rest, value, min(200, rest.Dy(), rest.Dx()*2/3), false, ink, false)
		}
		r.dst = full
	}
	paintWords(image.Rect(box.Min.X, box.Min.Y, edge, box.Max.Y), dark, lerp(fill, rgb(0xffffff), .56))
	paintWords(image.Rect(edge, box.Min.Y, box.Max.X, box.Max.Y), p.text, lerp(card, p.text, .14))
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
	r.tessKeyIcon(t.Icon, face, side*3/5, ink)
}
