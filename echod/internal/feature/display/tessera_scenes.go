//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Keep each scene inside its own card. The gradients and rain come from
// TECHO5's native weather renderer, the condition and sunlight from this tile.
func tessLightAt(f *tessera.Face, now time.Time) artTime {
	rise, set, ok := tessDaylight(f)
	if !ok {
		return artTimeFor(now, time.Time{}, time.Time{}, false)
	}
	minutes := now.Hour()*60 + now.Minute()
	switch {
	case abs(minutes-rise) < 40:
		return artDawn
	case abs(minutes-set) < 40:
		return artDusk
	case tessIsDay(minutes, rise, set):
		return artDay
	default:
		return artNight
	}
}

// Keep the title, reading and description on a clear part of the sky.
// A narrow column has more space for the scene above the temperature.
type skyLayout struct {
	title, reading, condition, scene image.Rectangle
}

func planSky(box image.Rectangle) skyLayout {
	short := min(box.Dx(), box.Dy())
	a := box.Inset(max(2, min(32, short/15)))
	if a.Empty() {
		return skyLayout{}
	}
	p := skyLayout{title: a, reading: a, condition: a, scene: box}
	if box.Dy()*4 > box.Dx()*5 {
		// Leave the complete width to names and numbers on tall tiles.
		p.title.Max.Y = a.Min.Y + min(a.Dy()/4, max(32, short/3))
		p.condition.Min.Y = a.Max.Y - min(a.Dy()/4, max(24, short/4))
		p.reading.Max.Y = p.condition.Min.Y
		p.reading.Min.Y = p.reading.Max.Y - min(a.Dy()*2/5, short*2/3)
		p.scene.Min.Y = p.title.Max.Y + 1
		p.scene.Max.Y = p.reading.Min.Y - 1
	} else {
		edge := box.Min.X + min(box.Dx()*3/4, box.Dx()/3+short/2)
		if box.Dx() < 94 {
			edge = box.Max.X
		}
		p.title.Max.X = min(edge-2, a.Max.X)
		p.reading.Max.X, p.condition.Max.X = p.title.Max.X, p.title.Max.X
		line := min(a.Dy()/3, max(16, a.Dy()/6))
		p.title.Max.Y = a.Min.Y + line
		p.condition.Min.Y = a.Max.Y - line
		p.reading.Min.Y = p.title.Max.Y
		p.reading.Max.Y = p.condition.Min.Y
		p.scene.Min.X = edge
	}
	if a.Dy() < 48 {
		p.title, p.reading = a, a
		p.title.Max.Y = a.Min.Y + min(16, a.Dy()/2)
		p.reading.Min.Y = p.title.Max.Y
		p.scene, p.condition = image.Rectangle{}, image.Rectangle{}
	}
	if p.scene.Dx() < 16 || p.scene.Dy() < 16 {
		p.scene = image.Rectangle{}
	}
	return p
}

// Every row under the type is a quiet gradient, including on light skins.
// Do not brighten this area with moving flakes, the sun or a second glyph.
func skyBackdrop(c color.RGBA) color.RGBA {
	for colorContrast(rgb(0xffffff), c) < 4.7 {
		c = lerp(c, rgb(0x091932), .16)
	}
	return c
}

func (r *paint) tessSky(b image.Rectangle, t tessera.Placed, p dashPal, now time.Time) {
	k := artKey{when: tessLightAt(t.Face, now), cond: artCondFor(t.State)}
	if t.State == "clear-night" {
		k.when = artNight
	}
	plan := planSky(b)
	top, horizon := k.skyColors()
	// Give overcast conditions distinct, quiet gradients of their own.
	if t.State == "exceptional" {
		top = lerp(top, rgb(0x653c30), .78)
		horizon = lerp(horizon, rgb(0xa9602e), .8)
		if k.when == artNight {
			top, horizon = lerp(top, rgb(0x181222), .72), lerp(horizon, rgb(0x281625), .6)
		}
	} else if k.when != artNight {
		switch k.cond {
		case artRain:
			top = lerp(top, rgb(0x17334a), .68)
		case artSnow:
			top = lerp(top, rgb(0x415580), .48)
			horizon = lerp(horizon, rgb(0x9ec3db), .42)
		case artCloudy:
			top = lerp(top, rgb(0x17446f), .70)
			horizon = lerp(horizon, rgb(0x62a9dd), .6)
		}
	}
	top, horizon = skyBackdrop(top), skyBackdrop(horizon)
	white := rgb(0xffffff)
	r.roundFill(b, p.rad, top, horizon)
	if a := plan.scene; !a.Empty() && t.State != "" && t.State != "unknown" {
		r.clipped(a, func() {
			r.tessSkyArt(a, t, k, now)
			// Fade the weather into the untouched part of the gradient.
			// No extra surface or animation timer is needed.
			side := a.Min.X != b.Min.X
			fade := min(46, min(a.Dx(), a.Dy())/4)
			for y := a.Min.Y; y < a.Max.Y; y++ {
				base := lerp(top, horizon, float64(y-b.Min.Y)/float64(b.Dy()))
				if side {
					for i := range fade {
						r.blendAt(a.Min.X+i, y, base, 1-float64(i)/float64(fade))
					}
				} else if d := min(y-a.Min.Y, a.Max.Y-1-y); d < fade {
					for x := a.Min.X; x < a.Max.X; x++ {
						r.blendAt(x, y, base, 1-float64(d)/float64(fade))
					}
				}
			}
		})
		r.roundPicture(b, p.rad, p.bg)
	}
	reading, condition := weatherWords(t.Value)
	if reading == "" {
		reading, condition = condition, ""
	}
	title := plan.title
	if t.Icon != "" && !strings.HasPrefix(t.Icon, "weather-") && title.Dx() >= 106 {
		badge := title
		badge.Max.X = title.Min.X + min(50, title.Dy(), title.Dx()/4)
		r.tessKeyIcon(t.Icon, badge, badge.Dx()*4/5, white)
		title.Min.X = badge.Max.X + 4
	}
	size := min(44, max(14, min(b.Dx(), b.Dy())/10))
	t.Value = ""
	r.tessEntityWords(title, t, size, false, white, white)
	r.tessLabel(plan.reading, reading, 320, false, white, false)
	r.tessLabel(plan.condition, condition, max(12, size*9/10), false, white, false)
}

func (r *paint) tessSkyArt(a image.Rectangle, t tessera.Placed, k artKey, now time.Time) {
	fx := pictureFx(fxFor(t.State))
	cloud, speed := .52, 1.
	shower := false
	var drizzle, heat float64
	if air := t.Face.Air; air != nil {
		if air.Cloud != nil && *air.Cloud >= 0 && *air.Cloud <= 100 {
			cloud = *air.Cloud / 100
			shower = fx == fxRain && cloud < .6 && k.when != artNight
		}
		if air.Wind != nil {
			speed += clamp01(*air.Wind / 15)
		}
		if air.Rain != nil && fx == fxRain {
			if *air.Rain >= 8 {
				fx = fxPour
			} else if *air.Rain > 0 {
				// A trace of rain gives way to longer streaks by 1 mm/h.
				drizzle = clamp01((1 - *air.Rain) * 1.5)
			}
		}
		if t.State == "sunny" && k.when == artDay {
			if air.UV != nil {
				heat = clamp01((*air.UV - 5) / 4)
			}
			if air.Celsius != nil {
				heat = max(heat, clamp01((*air.Celsius-27)/8))
			}
		}
	}
	if !weatherAnimation.Load() {
		now = time.Unix(0, 0)
	}
	seconds := float64(now.UnixMilli()) / 1000
	w, h := float64(a.Dx()), float64(a.Dy())
	if !k.overcast() || shower {
		x, y := float64(a.Min.X)+w*.54, float64(a.Min.Y)+h*.32
		rad := min(92, min(w, h)*(.18+.035*heat))
		if h > w*2 {
			y = float64(a.Min.Y) + h*.44
		}
		bright := rgb(0xffe6ac)
		if k.when == artNight {
			r.stars(seconds, a)
			bright = rgb(0xdfebff)
		} else if heat > 0 {
			bright = lerp(bright, rgb(0xffbc39), heat)
			// Rotate only on existing frames. Keep the rays short enough
			// to fit between the disc and the top of the scene.
			for i := range 10 {
				s, c := math.Sincos(float64(i)*math.Pi/5 + seconds*.09)
				inner, outer := rad*1.13, rad*(1.3+.15*heat)
				r.fxLine(x+c*inner, y+s*inner, x+c*outer, y+s*outer, max(1, rad*.075), bright, .72+.24*heat)
			}
		}
		artGlow(r.dst, x, y, rad*2.5, bright, .64)
		r.aaDisc(x, y, rad, bright)
	}
	if k.cond != artClear {
		ink := rgb(0xffffff)
		if t.State == "exceptional" {
			ink = rgb(0xffcb87)
		}
		scale := min(42, min(w, h)*.14)
		mask := cloudShape(scale)
		for i := range 1 + int(4*cloud) {
			x := float64(a.Min.X) + wrap(rnd(i, 7)*w+seconds*speed*2, w+6*scale) - 3*scale
			y := float64(a.Min.Y) + h*(.2+.39*rnd(i, 4))
			blendMask(r.dst, mask, int(x)-mask.Rect.Dx()/2, int(y)-mask.Rect.Dy()/2, ink, .18+.16*rnd(i, 3))
		}
	}
	// No flashes on a page of interactive controls. Small drifting dots
	// also stay recognizable when only a sliver of sky fits in the cell.
	switch fx {
	case fxRain, fxPour:
		n := 15
		if fx == fxPour {
			n = 31
		}
		if drizzle > 0 {
			for i := range min(56, max(16, int(w*h/440))) {
				depth := rnd(i, 2)
				x := float64(a.Min.X) + rnd(i, 3)*w
				y := float64(a.Min.Y) + wrap(rnd(i, 1)*h+seconds*h*(.09+.08*depth), h)
				r.fxLine(x+.5, y, x, y+1+2*depth, 1+depth*.5, fxRainColor, drizzle*(.35+.4*depth))
			}
		}
		if drizzle < 1 {
			r.rain(seconds, a, n, 1, .5*(1-drizzle))
		}
	case fxSnow, fxSleet:
		for i := range min(60, max(10, int(w*h/500))) {
			depth := rnd(i, 2)
			x := float64(a.Min.X) + wrap(rnd(i, 1)*w+math.Sin(seconds*.6+rnd(i, 4)*6.28)*w*.08, w)
			y := float64(a.Min.Y) + wrap(rnd(i, 3)*h+seconds*h*(.04+.1*depth), h)
			r.fxLine(x, y, x, y, 1+depth*min(5, w/26), rgb(0xffffff), .35+.5*depth)
		}
		if fx == fxSleet {
			r.rain(seconds, a, 9, 1, .35)
		}
	default:
		r.sky(fx, now, a, image.Rectangle{})
	}
}

// Draw only in the reserved window, including while the slats are dragged.
func (r *paint) tessWindow(a image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, now time.Time, adj dashAdjusting) {
	f := t.Face
	c := f.Window
	if c == nil || a.Dx() < 20 || a.Dy() < 20 {
		return
	}
	x := float64(a.Min.X+a.Max.X) / 2
	ink := lerp(card, p.text, .65)
	sky, edge := artKey{when: tessLightAt(f, now)}.skyColors()
	if f.Style == "flat" {
		sky, edge = lerp(card, p.sub, .4), lerp(card, p.sub, .4)
	}
	r.roundFill(a, 3, sky, edge)
	r.aaLine(x, float64(a.Min.Y), x, float64(a.Max.Y), 2, ink)
	cloth := p.accent
	if tint, ok := swatches[c.Fabric]; ok {
		cloth = tint
	}
	if f.Style == "real" {
		cloth = lerp(cloth, card, .22)
	}
	position := c.Position
	tilt := c.Tilt
	if adj.entity == t.Entity {
		switch adj.kind {
		case "position":
			position = adj.value
		case "tilt":
			tilt = c.SlatOpening(adj.value)
		}
	}
	closed := 1 - clamp01(position/100)
	if c.Kind == "awning" {
		closed = 1 - closed
	}
	panel := func(box image.Rectangle) {
		if box.Empty() {
			return
		}
		folds := lerp(cloth, card, .30)
		if f.Style == "flat" {
			folds = cloth
		}
		r.roundFill(box, 1, cloth, folds)
		if c.Kind == "blind" && tilt >= 0 {
			step := max(3, a.Dy()/8)
			clear := int(float64(step-1) * clamp01(tilt/100))
			for y := box.Min.Y; y < box.Max.Y; y += step {
				r.fillRect(image.Rect(box.Min.X, y, box.Max.X, min(box.Max.Y, y+clear+1)), sky)
			}
		} else if f.Style == "real" || c.Kind == "curtain" {
			for x := box.Min.X; x < box.Max.X; x += max(4, a.Dx()/12) {
				r.fillRect(image.Rect(x, box.Min.Y, x+1, box.Max.Y), folds)
			}
		}
	}
	d := int(math.Round(closed * float64(a.Dx())))
	h := int(math.Round(closed * float64(a.Dy())))
	switch c.Closes {
	case "left":
		panel(image.Rect(a.Min.X, a.Min.Y, a.Min.X+d, a.Max.Y))
	case "right":
		panel(image.Rect(a.Max.X-d, a.Min.Y, a.Max.X, a.Max.Y))
	case "sides":
		panel(image.Rect(a.Min.X, a.Min.Y, a.Min.X+d/2, a.Max.Y))
		panel(image.Rect(a.Max.X-(d+1)/2, a.Min.Y, a.Max.X, a.Max.Y))
	case "bottom":
		panel(image.Rect(a.Min.X, a.Max.Y-h, a.Max.X, a.Max.Y))
	default:
		panel(image.Rect(a.Min.X, a.Min.Y, a.Max.X, a.Min.Y+h))
	}
	r.roundStroke(a, 3, 2, ink)
}
