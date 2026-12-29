//go:build !dot && !spot

package display

import (
	"image"
	"image/color"
	"math"
	"strconv"

	"github.com/HuskerMinion/techo5/echod/internal/feature/tessera"
)

// Keep quantities and probabilities separate. Older packets can carry
// precipitation without a unit. Show that amount beside a drop, never
// assume millimetres or inches. Use one bar scale across all detail pages.
func tessRainPeak(t tessera.Placed) float64 {
	days := t.Days
	if t.Weather != nil {
		if t.Hourly && len(t.Weather.Hours) > 0 {
			days = t.Weather.Hours
		}
		if !t.Hourly && len(t.Weather.Daily) > 0 {
			days = t.Weather.Daily
		}
	}
	peak := -1.0
	for _, d := range days {
		if d.HasRain && d.Rain >= 0 && !math.IsInf(d.Rain, 0) {
			peak = max(peak, d.Rain)
		}
	}
	return peak
}

func (r *paint) tessRainValue(b image.Rectangle, d tessera.Day, t tessera.Placed, ink color.RGBA) {
	if !d.HasRain || d.Rain < 0 || math.IsInf(d.Rain, 0) || math.IsNaN(d.Rain) || b.Dy() < 16 {
		return
	}
	suffix := ""
	if t.Weather != nil && t.Weather.RainUnit != "" {
		suffix = " " + t.Weather.RainUnit
	}
	text := t.Numbers.Label(strconv.FormatFloat(d.Rain, 'f', -1, 64), suffix)
	px := min(28, b.Dy()*3/4)
	if suffix == "" {
		if t.Icon == "" || b.Dx() < 44 {
			return
		}
		drop := min(22, b.Dx()/4, b.Dy())
		px = min(px, (b.Dx()-drop)/2)
		at := b
		at.Min.X += max(0, (b.Dx()-drop-2*px)/2)
		at.Max.X = at.Min.X + drop
		r.tessKeyIcon("water", at, drop, ink)
		b.Min.X = at.Max.X
		r.tessLabel(b, text, px, false, ink, false)
		return
	}
	if b.Dx() < 52 {
		px = min(px, 14)
	}
	r.tessLine(b, text, px, false, ink)
}

func (r *paint) tessRainBar(b image.Rectangle, d tessera.Day, peak float64, ink color.RGBA) {
	if !d.HasRain || !(d.Rain > 0) || d.Rain > peak || b.Empty() {
		return
	}
	b.Max.Y = b.Min.Y + max(1, int(math.Round(d.Rain/peak*float64(b.Dy()))))
	r.fillRect(b, ink)
}

// Rain is the lowest strip on a daily chart or a compact hourly page.
// Save the time, temperature and glyph first on the shortest cards.
func (r *paint) tessRainStrip(b image.Rectangle, t tessera.Placed, p dashPal, card color.RGBA) image.Rectangle {
	peak := tessRainPeak(t)
	if peak < 0 || b.Dy() < 91 {
		return b
	}
	h := min(72, max(24, b.Dy()/6))
	if b.Dy() < 106 {
		h = 20
	}
	ink := tessLegible(rainInk(), card, p)
	rain := b
	b.Max.Y -= h
	rain.Min.Y = b.Max.Y
	bar := min(h/3, h-16)
	r.fillRect(image.Rect(b.Min.X, b.Max.Y, b.Max.X, b.Max.Y+1), lerp(card, p.sub, .25))
	for i, d := range t.Days {
		x := b.Min.X + b.Dx()*i/len(t.Days)
		right := b.Min.X + b.Dx()*(i+1)/len(t.Days)
		gap := max(1, (right-x)/24)
		r.tessRainBar(image.Rect(x+gap, rain.Min.Y, right-gap, rain.Min.Y+bar), d, peak, ink)
		r.tessRainValue(image.Rect(x+1, rain.Min.Y+bar, right-1, rain.Max.Y), d, t, ink)
	}
	return b
}
