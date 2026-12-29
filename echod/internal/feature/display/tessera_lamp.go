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
		level = strconv.Itoa(v) + "%"
	}
	if k := t.Lamp.NowK; k > 0 && (width >= 108 || level == "") {
		white := strconv.Itoa(k) + " K"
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

func (r *paint) tessLampTile(box image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, adj dashAdjusting) {
	pad := min(36, max(6, min(box.Dx(), box.Dy())/13))
	b := box.Inset(pad)
	if t.Level != nil && !t.NoInline {
		v, _ := lampLevel(t, adj)
		h := min(10, max(3, pad/3))
		track := image.Rect(b.Min.X, b.Max.Y-h, b.Max.X, b.Max.Y)
		dim := lerp(card, p.text, .16)
		r.roundFill(track, float64(h)/2, dim, dim)
		if v > 0 {
			track.Max.X = track.Min.X + max(h, track.Dx()*v/100)
			r.roundFill(track, float64(h)/2, p.active, p.active)
		}
		b.Max.Y -= h + max(2, pad/2)
	}
	r.tessLampLabel(b, t, p, card, adj, true)
}

// The title also serves the tiles with inline controls. Give thin headers
// to the name, tall tiles a centered face and wide tiles a horizontal row.
func (r *paint) tessLampLabel(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, adj dashAdjusting, body bool) {
	if b.Empty() {
		return
	}
	w, h := b.Dx(), b.Dy()
	if w < 140 && h >= 53 && h < 94 {
		// A single cell on a dense page has room for the whole name
		// across the top, but loses half of it next to a large badge.
		r.tessLine(tessBand(b, 0, 42), t.Name, min(24, h/3), true, p.text)
		row := tessBand(b, 43, 100)
		side := min(row.Dy(), w/3)
		x := row.Min.X
		value := lampWords(t, adj, w-side)
		if value == "" {
			x += (w - side) / 2
		}
		y := row.Min.Y + (row.Dy()-side)/2
		r.tessLampBadge(image.Rect(x, y, x+side, y+side), t, p, card)
		row.Min.X += side
		r.tessLine(row, value, min(22, h/3), false, p.text)
		return
	}
	stack := h >= 86 && w < 2*h || h >= 140 && w < 3*h
	center := w*5 < h*6 || !body && stack
	switchHere := body && t.Toggle && !t.Passive && !center
	var badge image.Rectangle
	if stack {
		badge = tessBand(b, 0, 50)
		side := min(200, w, badge.Dy())
		if switchHere {
			side = min(side, w/2)
		}
		x := b.Min.X
		if center {
			x += (w - side) / 2
		}
		y := badge.Min.Y + (badge.Dy()-side)/2
		badge = image.Rect(x, y, x+side, y+side)
		b.Min.Y += h * 51 / 100
	} else if w >= 105 || body {
		side := min(144, h, w/4)
		y := b.Min.Y + (h-side)/2
		badge = image.Rect(b.Min.X, y, b.Min.X+side, y+side)
		b.Min.X += side + max(3, side/4)
		center = false
	}
	if switchHere && (stack || b.Dx() > 143) {
		height := min(44, max(14, min(h/4, w/9)))
		y := badge.Min.Y + (badge.Dy()-height)/2
		sw := image.Rect(b.Max.X-height*19/10, y, b.Max.X, y+height)
		if sw.Min.X > badge.Max.X+4 {
			r.tessSwitch(sw, t.On, card, p)
			if !stack {
				b.Max.X = sw.Min.X - height/2
			}
		}
	}
	if !badge.Empty() {
		r.tessLampBadge(badge, t, p, card)
	}
	namePx := min(60, max(16, min(b.Dx()/5, b.Dy()/2)))
	if !body {
		namePx = min(namePx, 40)
	}
	value := lampWords(t, adj, b.Dx())
	if value != "" && b.Dy() >= 33 {
		row := min(75, b.Dy()/2, max(18, namePx*5/4))
		mid := b.Min.Y + b.Dy()/2
		lower := image.Rect(b.Min.X, mid, b.Max.X, mid+row)
		ink := lerp(card, p.text, .76)
		if t.On && colorContrast(p.active, card) > 4.5 {
			ink = p.active
		}
		if t.Face != nil && t.Face.Kind == "glow" {
			ink = p.text
		}
		r.tessLabel(lower, value, max(14, namePx*3/4), false, ink, center)
		b.Min.Y, b.Max.Y = mid-row, mid
	}
	r.tessLabel(b, t.Name, namePx, true, p.text, center)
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
