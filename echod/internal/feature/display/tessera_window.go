//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"slices"
	"time"

	"github.com/HuskerMinion/techo5/echod/internal/feature/dashboard"
	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// The moving lower rail is the position control. An independent slat
// sample shows tilt even when the blind itself is fully raised. Reserve
// both hit boxes before painting so a narrow cell can fall back cleanly.
func (r *paint) tessWindowTile(box image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA, adj dashAdjusting, rows []string, now time.Time) ([]dashTile, bool) {
	keys := slices.Contains(rows, "buttons")
	position := slices.Contains(rows, "position")
	tilt := slices.Contains(rows, "tilt")
	if tilt && t.Tilt == nil || keys && len(t.Keys["buttons"]) == 0 || !keys && !position && !tilt {
		return nil, false // an independent set of tilt motor keys needs its own row
	}
	scale := min(150, max(90, r.s(75)), box.Dx()*100/270, box.Dy()*100/255)
	px := func(v int) int { return max(1, (scale*v+50)/100) }
	b := box.Inset(px(14))
	head := b
	head.Max.Y = head.Min.Y + max(36, px(60))
	b.Min.Y = head.Max.Y + px(10)
	bar := b
	if keys {
		h := max(tessMinKey, min(px(80), box.Dy()/6, b.Dx()/6))
		bar.Min.Y = bar.Max.Y - h
		b.Max.Y = bar.Min.Y - px(18)
		if bar.Dx() < len(t.Keys["buttons"])*(tessMinKey+px(8))-px(8) {
			return nil, false
		}
	}
	if b.Dy() < 56 || b.Dx() < 78 {
		return nil, false
	}
	main, sample := b, b
	if tilt && (keys || position) {
		sample.Min.X = b.Max.X - max(30, b.Dx()/4)
		main.Max.X = sample.Min.X - px(18)
		if main.Dx() < 46 {
			return nil, false
		}
	}

	w := t.Face.Window
	ink := swatches["purple"]
	if fabric, ok := swatches[w.Fabric]; ok {
		ink = fabric
	}
	accent := tessLegible(ink, card, pal)
	badge := accent
	if t.State == "closed" {
		badge = pal.sub
	}
	if head.Dx() >= head.Dy()+95 {
		icon := image.Rect(head.Min.X, head.Min.Y, head.Min.X+head.Dy(), head.Max.Y)
		base := lerp(card, badge, .2)
		r.roundFill(icon, float64(icon.Dy())/2, base, base)
		r.tessKeyIcon(t.Icon, icon, head.Dy()/2, tessLegible(badge, base, pal))
		head.Min.X = icon.Max.X + px(10)
	}
	line := t.Value
	if adj.entity == t.Entity && (adj.kind == "position" || adj.kind == "tilt") {
		line = tessLevelLabel(t, dashboard.Adjust{Kind: adj.kind}, adj.value)
	}
	title := head
	if line != "" {
		title.Max.Y = head.Min.Y + head.Dy()/2
		r.tessLabel(tessBand(head, 50, 100), line, max(14, px(18)), false, pal.sub, false)
	}
	r.tessLabel(title, t.Name, max(14, px(20)), true, pal.text, false)

	var zones []dashTile
	add := func(hit, track image.Rectangle, l *tessera.Level, reverse bool) {
		level := &dashboard.Adjust{Kind: l.Kind, Entity: t.Entity, Min: l.Min, Max: l.Max, Step: l.Step, Value: l.Value}
		zones = append(zones, dashTile{r: hit, ctl: "slider", tess: t.I + 1, entity: t.Entity, adjust: level, tessVertical: true, tessReverse: reverse, tessTrack: track})
	}
	opening, slats := w.Position, w.Tilt
	if adj.entity == t.Entity {
		switch adj.kind {
		case "position":
			opening = adj.value
		case "tilt":
			slats = w.SlatOpening(adj.value)
		}
	}
	if keys || position {
		// A device reporting a position is not necessarily a device
		// permitting it to be set. Respect guarded covers and inline:none.
		active := t.Level != nil && t.Level.Kind == "position" && (position || !t.NoInline)
		blind := w.Closes == "top" && (w.Kind == "blind" || slats >= 0)
		if blind {
			r.tessBlind(main, t.Face, card, ink, opening, slats, false, now)
		} else {
			pal.accent = ink
			r.tessWindow(main, t, pal, card, now, adj)
		}
		if active {
			reverse := w.Closes == "bottom" || w.Kind == "awning"
			track := r.tessWindowGrip(main, opening, reverse, !blind, false)
			add(main, track, t.Level, reverse)
		}
	}
	if tilt {
		v := t.Tilt.Value
		if adj.entity == t.Entity && adj.kind == "tilt" {
			v = adj.value
		}
		r.tessBlind(sample, t.Face, card, ink, 0, slats, true, now)
		// The handle follows raw travel. A 50%-open blind can have
		// matching visible slats at two different motor positions.
		add(sample, r.tessWindowGrip(sample, v, false, true, false), t.Tilt, false)
	}
	if keys {
		list := t.Keys["buttons"]
		gap := px(8)
		w := min((bar.Dx()-gap*(len(list)-1))/len(list), bar.Dy()*12/5)
		x := bar.Min.X + (bar.Dx()-len(list)*w-gap*(len(list)-1))/2
		for _, k := range list {
			key := image.Rect(x, bar.Min.Y, x+w, bar.Max.Y)
			base := lerp(card, accent, .19)
			id, fg := k.ID, tessLegible(accent, base, pal)
			if k.Disabled {
				id, fg = "disabled:"+id, lerp(base, fg, .4)
			} else if k.Lit {
				base, fg = accent, card
			}
			r.roundFill(key, float64(min(key.Dx(), key.Dy()))/2, base, base)
			r.tessKeyIcon(k.Icon, key, min(px(28), key.Dy()*2/3), fg)
			zones = append(zones, dashTile{r: key, entity: t.Entity, tess: t.I + 1, ctl: id})
			x += w + gap
		}
	}
	return zones, true
}

// Return precisely the screen interval traversed by the grip's centre.
func (r *paint) tessWindowGrip(b image.Rectangle, value float64, reverse, rail, moving bool) image.Rectangle {
	radius := min(28, max(8, min(b.Dx(), b.Dy())/11))
	track := b
	x := (b.Min.X + b.Max.X) / 2
	if rail {
		radius = min(23, max(6, b.Dy()/17), b.Dx()/7+1)
		x = b.Max.X - 2*radius
	}
	in := radius + max(1, radius/3)
	track.Min.Y += in
	track.Max.Y -= in
	if moving {
		return track
	}
	f := tessFrac(value, 0, 100)
	if !reverse {
		f = 1 - f
	}
	y := track.Min.Y + int(math.Round(float64(track.Dy()-1)*f))
	white, dark := color.RGBA{247, 247, 248, 255}, color.RGBA{57, 58, 68, 255}
	if rail {
		r.aaLine(float64(x), float64(track.Min.Y), float64(x), float64(track.Max.Y-1), float64(radius), color.RGBA{210, 207, 234, 255})
	}
	r.aaDisc(float64(x), float64(y+1), float64(radius+1), lerp(dark, white, .26))
	r.aaDisc(float64(x), float64(y), float64(radius), white)
	r.tessKeyIcon("unfold-more-horizontal", image.Rect(x-radius, y-radius, x+radius, y+radius), radius*3/2, dark)
	return track
}

// Draw directly at tile resolution. Natural light follows the sunrise and
// sunset sent for this tile, without fetching or caching picture assets.
func (r *paint) tessBlind(b image.Rectangle, f *tessera.Face, card, cloth color.RGBA, position, tilt float64, sample bool, now time.Time) {
	pane, frame := r.tessWindowPane(b, f, card, cloth, now)
	short := min(b.Dx(), b.Dy())
	edge, light := lerp(cloth, card, .28), lerp(cloth, color.RGBA{255, 255, 255, 255}, .14)
	if f.Style == "flat" {
		edge, light = cloth, cloth
	}
	// As the blind rises, blades collect beneath the last extended
	// slat. Keep the fabric clear of the opening and the side jambs.
	top := min(24, max(6, b.Dy()/12))
	step := min(40, max(4, short/8, b.Dy()/24))
	blade := max(2, int(float64(step)*(1-.87*clamp01(tilt/100))))
	y0 := b.Min.Y + top
	if sample {
		y0 = pane.Min.Y
	}
	end := y0 + int(math.Round(float64(pane.Max.Y-y0)*(1-clamp01(position/100))))
	lip := max(2, top/3)
	for y := y0; y < end; y += step {
		r.roundFill(image.Rect(pane.Min.X, y, pane.Max.X, min(end, y+blade)), 0, light, edge)
	}
	if sample {
		return
	}
	if end > y0 {
		for _, x := range []int{pane.Min.X + pane.Dx()/6, pane.Max.X - pane.Dx()/6} {
			for y := y0; y < end; y++ {
				r.blendAt(x, y, frame, .56)
			}
		}
		r.roundFill(image.Rect(pane.Min.X, max(y0, end-lip), pane.Max.X, end), 1, light, edge)
	}
	header := image.Rect(b.Min.X, b.Min.Y, b.Max.X, y0)
	r.roundFill(header, float64(top)/2, light, edge)
}

func (r *paint) tessWindowPane(b image.Rectangle, f *tessera.Face, card, cloth color.RGBA, now time.Time) (image.Rectangle, color.RGBA) {
	short := min(b.Dx(), b.Dy())
	rim := max(2, min(12, short/23))
	frame := lerp(card, color.RGBA{113, 115, 128, 255}, .54)
	r.fillRect(b, frame)
	pane := b.Inset(rim)
	if f.Style == "flat" {
		r.fillRect(pane, lerp(card, cloth, .18))
	} else {
		when := tessLightAt(f, now)
		high, low := artKey{when: when}.skyColors()
		light := color.RGBA{255, 242, 190, 255}
		green := color.RGBA{136, 172, 128, 255}
		if when == artNight {
			green = lerp(green, high, .75)
			light = color.RGBA{198, 214, 239, 255}
		} else {
			high, low = lerp(high, low, .36), lerp(low, light, .30)
		}
		r.roundFill(pane, 0, high, low)
		x0, y0, w, h := pane.Min.X, pane.Min.Y, pane.Dx(), pane.Dy()
		r.aaDisc(float64(x0+w*3/5), float64(y0+h/3), float64(short)/11, light)
		if w > 66 && when != artNight {
			g := max(2, short/22)
			x, y := x0+w/4, y0+h*2/5
			cloud := lerp(low, color.RGBA{255, 255, 255, 255}, .55)
			r.aaDisc(float64(x), float64(y), float64(g), cloud)
			r.roundFill(image.Rect(x-2*g, y, x+3*g, y+g), float64(g)/2, cloud, cloud)
		}
		// Two ridges keep a depth cue even at the bottom of a mostly
		// closed shade. Leave the sky visible between tilted slats.
		far := lerp(green, low, .32)
		for x := 0; x < w; x++ {
			u := float64(x) / float64(w)
			y := y0 + int(float64(h)*(.73-.04*math.Sin(7*u)))
			z := y0 + int(float64(h)*(.89-.09*math.Sin(3*u-.3)))
			r.fillRect(image.Rect(x0+x, y, x0+x+1, z), far)
			r.fillRect(image.Rect(x0+x, z, x0+x+1, pane.Max.Y), green)
		}
		for i := 1; w > h && i <= 2; i++ {
			x := x0 + i*w/3
			r.fillRect(image.Rect(x, y0, x+max(1, rim/2), pane.Max.Y), frame)
		}
	}
	return pane, frame
}
