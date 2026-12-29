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

func (r *paint) tessSky(b image.Rectangle, t tessera.Placed, p dashPal, now time.Time) {
	k := artKey{when: tessLightAt(t.Face, now), cond: artCondFor(t.State)}
	if t.State == "clear-night" {
		k.when = artNight
	}
	top, horizon := k.skyColors()
	fx := pictureFx(fxFor(t.State))
	cloud, speed := .52, 1.
	if a := t.Face.Air; a != nil {
		if a.Cloud != nil {
			cloud = clamp01(*a.Cloud / 100)
		}
		if a.Wind != nil {
			speed += clamp01(*a.Wind / 15)
		}
		if a.Rain != nil && *a.Rain >= 8 && fx == fxRain {
			fx = fxPour
		}
	}
	navy := color.RGBA{10, 22, 40, 255}
	white := color.RGBA{255, 255, 255, 255}
	bright := color.RGBA{255, 213, 131, 255}
	top, horizon = lerp(top, navy, .32), lerp(horizon, navy, .57)
	r.roundFill(b, p.rad, top, horizon)
	r.clipped(b, func() {
		seconds := float64(now.UnixMilli()) / 1000
		if !weatherAnimation.Load() {
			seconds = 0
		}
		if k.when == artNight && !k.overcast() {
			r.stars(seconds, b)
		}
		w, h := float64(b.Dx()), float64(b.Dy())
		x, y := float64(b.Min.X)+.75*w, float64(b.Min.Y)+.22*h
		if !k.overcast() {
			if k.when == artNight {
				bright = color.RGBA{223, 232, 255, 255}
			}
			rad := min(h, w) * .097
			artGlow(r.dst, x, y, rad*2.4, bright, .32)
			artDisc(r.dst, x, y, rad, bright, .98)
		}
		if k.cond != artClear {
			// A few soft clouds, moving at the ordinary dashboard frame rate.
			scale := min(42, min(w, h)*.105)
			mask := cloudShape(scale)
			for i := range 1 + int(4*cloud) {
				xx := float64(b.Min.X) + wrap(rnd(i, 7)*w+seconds*speed*2, w+6*scale) - 3*scale
				yy := float64(b.Min.Y) + h*(.09+.22*rnd(i, 4))
				blendMask(r.dst, mask, int(xx)-mask.Rect.Dx()/2, int(yy)-mask.Rect.Dy()/2, white, .20+.13*rnd(i, 3))
			}
		}
		// A dashboard with active controls must not flash during a storm.
		if fx != fxNone {
			switch fx {
			case fxRain, fxPour:
				drops := 24
				if fx == fxPour {
					drops = 46
				}
				r.rain(seconds, b, drops, 1, .42)
			case fxSnow, fxSleet:
				r.snow(seconds, b, 31, .58)
				if fx == fxSleet {
					r.rain(seconds, b, 18, 1, .3)
				}
			default:
				if !weatherAnimation.Load() {
					now = time.Unix(0, 0)
				}
				r.sky(fx, now, b, image.Rectangle{})
			}
		}
	})
	r.roundPicture(b, p.rad, p.bg)
	a := b.Inset(max(2, min(b.Dx(), b.Dy())/20))
	icon := tessBand(a, 0, 28)
	icon.Max.X = icon.Min.X + icon.Dx()/3
	r.mdiIconIn(t.Icon, icon, min(64, max(10, r.unscale(min(icon.Dx(), icon.Dy())))), white)
	reading, condition, _ := strings.Cut(t.Value, " · ")
	r.tessLine(tessBand(a, 27, 71), reading, 128, true, white)
	if condition == "" {
		condition = t.Name
	} else if a.Dx() > a.Dy()*2 && t.Name != "" {
		condition = t.Name + " · " + condition
	}
	r.tessLine(tessBand(a, 71, 100), condition, r.s(27), false, white)
}

func (r *paint) tessBackdrop(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA, now time.Time, adj dashAdjusting) {
	f := t.Face
	moving := t.Entity == adj.entity && t.Level != nil && t.Level.Kind == adj.kind
	if f.Kind == "glow" {
		if !t.On && !moving {
			return
		}
		light, ok := tessLightColor(t)
		if !ok {
			light = p.active
		}
		v := 1.
		if l := t.Level; l != nil && l.Kind == "brightness" {
			v = tessFrac(l.Value, l.Min, l.Max)
			if moving {
				v = tessFrac(adj.value, l.Min, l.Max)
			}
		}
		shade := lerp(card, light, .42)
		for colorContrast(shade, p.text) < 4.5 && shade != card {
			next := lerp(shade, card, .25)
			if next == shade {
				break
			}
			shade = next
		}
		edge := b.Min.X + int(v*float64(b.Dx()))
		rad := r.cardRadius(b, p.rad)
		r.roundFillClip(b, rad, edge, shade)
		if edge > b.Min.X && edge < b.Max.X {
			for x := 0; x < min(20, b.Max.X-edge); x++ {
				c := lerp(shade, card, 1-math.Exp(-float64(x+1)/5))
				r.fillRect(image.Rect(edge+x, b.Min.Y, edge+x+1, b.Max.Y), c)
			}
			r.roundPicture(b, rad, p.bg)
		}
		return
	}
	// Put the window over the title, clear of the badge and the buttons.
	a := tessBand(b, 8, 43)
	pad := min(a.Dy()/4, b.Dx()/15)
	a.Max.X -= pad
	a.Min.X = a.Max.X - min(b.Dx()*42/100, a.Dy()*2)
	r.tessWindow(a, t, p, card, now, adj)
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
