//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"slices"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Presets are valid on a single cell. Reserve the key row before fitting
// the name, including for a robot with room and routine shortcuts.
func (r *paint) tessCompactKeys(box image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA, adj dashAdjusting, rows []string) ([]dashTile, bool) {
	if t.Robot != nil && t.Rows > 1 {
		if zones, ok := r.tessRobot(box, t, pal, card); ok {
			return zones, true
		}
	}
	d := tesseraDomain(t.Entity)
	presets := slices.Contains(rows, "presets")
	buttons := (d == "timer" || d == "vacuum") && slices.Contains(rows, "buttons")
	if !presets && !buttons {
		return nil, false
	}
	b := box.Inset(min(r.s(12), max(1, min(box.Dy(), box.Dx())/12)))
	if b.Dy() < 8 || b.Dx() < 8 {
		return nil, true
	}
	gap := max(1, min(r.s(8), b.Dy()/12))
	header := b
	keys := b
	row := "buttons"
	if presets {
		row = "presets"
	}
	side := t.Rows == 1 && t.Cols >= 2 && b.Dx() > b.Dy()*2
	if side {
		header.Max.X = b.Min.X + b.Dx()*2/5 - gap
		keys.Min.X = header.Max.X + gap
		h := min(r.s(60), b.Dy()*2/3)
		keys.Min.Y += (keys.Dy() - h) / 2
		keys.Max.Y = keys.Min.Y + h
	} else {
		h := min(r.s(64), b.Dy()*2/5)
		keys.Min.Y = b.Max.Y - h
		header.Max.Y = keys.Min.Y - gap
	}
	var zones []dashTile
	if !side && presets && slices.Contains(rows, "brightness") && header.Dy() >= r.s(82) {
		level := header
		level.Min.Y = level.Max.Y - min(r.s(48), header.Dy()/2)
		header.Max.Y = level.Min.Y - gap
		zones = append(zones, r.tessControl("brightness", level, t, pal, card, adj, 1)...)
	}
	icon := min(header.Dx()/4, header.Dy(), r.s(46))
	if icon >= r.s(20) {
		ink := pal.sub
		if t.On {
			ink = pal.active
		}
		r.mdiIconIn(t.Icon, image.Rect(header.Min.X, header.Min.Y, header.Min.X+icon, header.Max.Y), 32, ink)
		header.Min.X += icon + gap
	}
	if t.Value != "" && header.Dy() >= r.s(42) {
		mid := header.Min.Y + header.Dy()/2
		r.tessLine(image.Rect(header.Min.X, mid, header.Max.X, header.Max.Y), t.Value, r.s(21), false, pal.sub)
		header.Max.Y = mid
	}
	r.tessLine(header, t.Name, r.s(26), true, pal.text)
	scale := min(1.0, float64(keys.Dx())/float64(max(1, r.s(175))))
	zones = append(zones, r.tessControl(row, keys, t, pal, card, adj, max(0.45, scale))...)
	return zones, true
}

func (r *paint) tessPresetKeys(a image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA) []dashTile {
	count := len(t.Presets)
	if count == 0 {
		return nil
	}
	gap := max(1, min(r.s(10), a.Dx()/(count*8)))
	width := min(a.Dy(), (a.Dx()-gap*(count-1))/count)
	if width < 2 {
		return nil
	}
	x := a.Min.X + (a.Dx()-count*width-gap*(count-1))/2
	y := a.Min.Y + (a.Dy()-width)/2
	var zones []dashTile
	for _, p := range t.Presets {
		at := image.Rect(x, y, x+width, y+width)
		c := lerp(card, pal.sub, 0.4)
		switch {
		case !p.Enabled:
		case p.Kelvin > 0:
			c = kelvinRGB(float64(p.Kelvin))
		case p.Color:
			c = lerp(color.RGBA{255, 255, 255, 255}, hueRGB(float64(p.Hue)), float64(p.Saturation)/100)
		case p.Brightness > 0:
			c = lerp(card, pal.text, 0.25+float64(p.Brightness)*0.0075)
		}
		r.roundFill(at, float64(width)/2, c, c)
		if p.Selected {
			r.roundStroke(at, float64(width)/2, max(1, r.sf(3)), pal.accent)
		} else if colorContrast(card, c) < 2 {
			r.roundStroke(at, float64(width)/2, max(1, r.sf(1)), pal.sub)
		}
		ink := color.RGBA{255, 255, 255, 255}
		if dark := (color.RGBA{0, 0, 0, 255}); colorContrast(c, dark) > colorContrast(c, ink) {
			ink = dark
		}
		switch {
		case !p.Enabled:
			r.mdiIconIn("lock-outline", at, 19, pal.sub)
		case p.Brightness == 0:
			r.mdiIconIn("tune", at, 22, ink)
		case p.ShowLevel:
			r.tessLine(at, strconv.Itoa(p.Brightness), min(width/2, r.s(20)), true, ink)
		}
		zones = append(zones, dashTile{r: at, entity: t.Entity, tess: t.I + 1, ctl: p.ID})
		x += width + gap
	}
	return zones
}
