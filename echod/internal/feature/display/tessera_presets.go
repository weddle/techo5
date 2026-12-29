//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

func (r *paint) tessPresetKeys(a image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA) []dashTile {
	count := len(t.Presets)
	if count == 0 {
		return nil
	}
	gap := tessKeyGap(a, count)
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
			r.tessKeyIcon("lock-outline", at, width/2, ink)
		case p.Brightness == 0:
			r.tessKeyIcon("tune", at, width/2, ink)
		case p.ShowLevel:
			r.tessLine(at, strconv.Itoa(p.Brightness), min(width/2, 30), true, ink)
		}
		zones = append(zones, dashTile{r: at, entity: t.Entity, tess: t.I + 1, ctl: p.ID})
		x += width + gap
	}
	return zones
}
