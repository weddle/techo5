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
		name := p.Name()
		c := lerp(card, pal.sub, 0.4)
		switch {
		case !p.Enabled, name != "":
		case p.Kelvin > 0:
			c = kelvinRGB(float64(p.Kelvin))
		case p.Color:
			c = lerp(color.RGBA{255, 255, 255, 255}, hueRGB(float64(p.Hue)), float64(p.Saturation)/100)
		case p.Brightness > 0:
			c = lerp(card, pal.text, 0.25+float64(p.Brightness)*0.0075)
		}
		swatch := at
		if p.Selected {
			// A key can be exactly the color of this lamp's accent.
			// A contrasting ring and a gap keep the selection visible.
			r.roundFill(at, float64(width)/2, card, card)
			r.roundStroke(at, float64(width)/2, float64(max(2, width/20)), pal.text)
			swatch = at.Inset(max(3, width/10))
		} else if colorContrast(card, c) < 2 {
			r.roundFill(at, float64(width)/2, pal.sub, pal.sub)
			swatch = at.Inset(max(1, width/40))
		}
		if !swatch.Empty() {
			r.roundFill(swatch, float64(swatch.Dx())/2, c, c)
		}
		ink := color.RGBA{255, 255, 255, 255}
		if dark := (color.RGBA{0, 0, 0, 255}); colorContrast(c, dark) > colorContrast(c, ink) {
			ink = dark
		}
		switch {
		case !p.Enabled:
			r.tessKeyIcon("lock-outline", at, width/2, ink)
		case name != "":
			// A named effect may set the same level as a plain dimmer
			// preset. Give its name priority on small keys.
			text := swatch
			text.Min.X += width / 12
			text.Max.X -= width / 12
			if p.ShowLevel && p.Brightness > 0 && swatch.Dx() >= 50 {
				r.tessLine(tessBand(text, 51, 88), strconv.Itoa(p.Brightness), min(32, width/4), false, ink)
				text = tessBand(text, 12, 53)
			}
			if r.width(r.textFacePx(true, 14), name) > text.Dx() {
				letters := []rune(name)
				name = string(letters[:min(len(letters), 2)])
			}
			r.tessOptionText(text, name, min(44, swatch.Dx()/2), true, ink)
		case p.Brightness == 0 || !p.ShowLevel && p.Kelvin == 0 && !p.Color:
			r.tessKeyIcon("tune", at, width/2, ink)
		case p.ShowLevel:
			r.tessOptionText(swatch, strconv.Itoa(p.Brightness), min(swatch.Dx()/2, 52), true, ink)
		}
		zones = append(zones, dashTile{r: at, entity: t.Entity, tess: t.I + 1, ctl: p.ID})
		x += width + gap
	}
	return zones
}
