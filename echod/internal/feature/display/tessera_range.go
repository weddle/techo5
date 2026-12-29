//go:build !dot && !spot

package display

import (
	"image"
	"image/color"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// The middle of a range stepper switches between heat and cool, without
// changing the thermostat. Keep both the symbol and the exact value. A
// narrow row goes to the two-target card instead of truncating the number.
func (r *paint) tessClimateStep(a image.Rectangle, t tessera.Placed, pal dashPal, card color.RGBA, button func(image.Rectangle, string, bool, bool)) []dashTile {
	q := t.Comfort.Stepper
	if extra := a.Dx() - 7*a.Dy(); extra > 0 {
		a.Min.X += extra / 2
		a.Max.X -= extra / 2
	}
	gap := min(8, max(2, a.Dy()/12))
	edge := min(a.Dy()*3/2, max(tessMinKey, a.Dx()/4))
	middle := a
	middle.Min.X += edge + gap
	middle.Max.X -= edge + gap
	icon, shade := "fire", "orange"
	if q.Cooling {
		icon, shade = "snowflake", "blue"
	}
	label := t.Numbers.Label(comfortNumber(q.Target().Value), "°")
	// Measure before painting. Older compact screens sometimes have room
	// for both keys but too little to distinguish one endpoint from the other.
	for _, px := range [...]int{44, 40, 36, 32, 28, 24, 22, 20, 18, 16, 14, 12} {
		if px > a.Dy()*3/5 {
			continue
		}
		face := r.textFacePx(true, px)
		if face == nil {
			continue
		}
		h := face.Metrics().Ascent.Ceil() + face.Metrics().Descent.Ceil()
		width := r.width(face, label)
		symbol := max(14, px)
		spare := middle.Dx() - symbol - gap - width
		if spare < 2*gap || h > a.Dy() {
			continue
		}
		down := image.Rect(a.Min.X, a.Min.Y, middle.Min.X-gap, a.Max.Y)
		up := image.Rect(middle.Max.X+gap, a.Min.Y, a.Max.X, a.Max.Y)
		button(down, "minus", false, !q.CanStep(false))
		button(up, "plus", false, !q.CanStep(true))
		bg := lerp(card, swatches[shade], .18)
		r.roundFill(middle, float64(min(middle.Dx(), middle.Dy()))/2, bg, bg)
		x := middle.Min.X + spare/2
		r.tessKeyIcon(icon, image.Rect(x, middle.Min.Y, x+symbol, middle.Max.Y), symbol, tessLegible(swatches[shade], bg, pal))
		r.text(face, label, x+symbol+gap, middle.Min.Y+(middle.Dy()-h)/2+face.Metrics().Ascent.Ceil(), pal.text)
		zone := func(b image.Rectangle, id string) dashTile {
			return dashTile{r: b, entity: t.Entity, tess: t.I + 1, tessRange: q, ctl: id}
		}
		return []dashTile{zone(down, "range-down"), zone(middle, "range-switch"), zone(up, "range-up")}
	}
	return []dashTile{r.tessDisclosure(a, t, pal, card)}
}
