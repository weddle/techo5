//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
)

// A momentary key names its action. If the translated label does not fit,
// show the corresponding glyph instead of a clipped word.
func (r *paint) tessRunKey(b image.Rectangle, entity string, key, ink color.RGBA) {
	word, icon := tr("tessera_run"), "play"
	switch tesseraDomain(entity) {
	case "button", "input_button":
		word, icon = tr("tessera_press"), "gesture-tap-button"
	case "scene":
		word, icon = tr("tessera_activate"), "palette"
	}
	n := min(b.Dx(), b.Dy())
	r.roundFill(b, float64(n)/2, key, key)
	words := b
	words.Min.X += n / 6
	words.Max.X -= n / 6
	if f := r.textFacePx(true, 16); f != nil && r.width(f, word) <= words.Dx() && words.Dy() >= 18 {
		r.tessLine(words, word, min(38, max(14, b.Dy()*2/5)), true, ink)
	} else {
		r.tessKeyIcon(icon, b, n*2/3, ink)
	}
}

// The thumb position carries the state even on a monochrome theme.
// Use the existing hit target, including its full height on a narrow card.
func (r *paint) tessPowerKey(b image.Rectangle, on bool, p dashPal, key color.RGBA) {
	height := min(b.Dy(), b.Dx()*3/5)
	b.Min.Y += (b.Dy() - height) / 2
	b.Max.Y = b.Min.Y + height
	fill, thumb := key, p.text
	if on {
		fill = p.active
		thumb = inkOn(fill)
	}
	r.roundFill(b, float64(height)/2, fill, fill)
	if on {
		b.Min.X = b.Max.X - height
	} else {
		b.Max.X = b.Min.X + height
	}
	knob := b.Inset(max(1, height/10))
	r.roundFill(knob, float64(knob.Dx())/2, thumb, thumb)
}
